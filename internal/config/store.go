package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Store keeps the settings that are in use and saves the ones the page can
// change. The page writes to a small file next to the database, so the service
// needs no root rights and the file from the installer stays as it is.
type Store struct {
	mu       sync.Mutex
	cfg      Config
	path     string // file the page writes, may be empty
	original string // file from the installer, for the page to show
}

// Open reads the installer file first, then the page file, then the
// environment. Later values win.
func Open(configPath, settingsPath string) (*Store, error) {
	c := Default()
	if err := applyFile(&c, configPath); err != nil {
		return nil, err
	}
	if err := applyFile(&c, settingsPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := c.fromEnv(); err != nil {
		return nil, err
	}
	if err := c.check(); err != nil {
		return nil, err
	}
	return &Store{cfg: c, path: settingsPath, original: configPath}, nil
}

// Get returns a copy of the settings in use.
func (s *Store) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Paths returns the page file and the installer file, for the settings page.
func (s *Store) Paths() (settings, original string) {
	return s.path, s.original
}

// Alerts validates and saves the alert block.
func (s *Store) Alerts(a Alerts) error {
	if err := CheckAlerts(a); err != nil {
		return err
	}
	return s.save("alerts", a)
}

// Telegram validates and saves the Telegram block.
func (s *Store) Telegram(t Telegram) error {
	if err := CheckTelegram(t); err != nil {
		return err
	}
	return s.save("telegram", t)
}

// View is the part of the page the user can switch: the host name in the
// header and the interface shown first.
type View struct {
	ShowHostname bool   `json:"show_hostname"`
	Interface    string `json:"interface"`
}

// View validates and saves the view block. The two values go into the page
// file as plain keys, so a restart reads them as config keys.
func (s *Store) View(v View) error {
	if err := CheckInterface(v.Interface); err != nil {
		return err
	}
	if err := s.save("show_hostname", v.ShowHostname); err != nil {
		return err
	}
	return s.save("interface", v.Interface)
}

// PasswordHash saves a new bcrypt hash.
func (s *Store) PasswordHash(hash string) error {
	if hash == "" {
		return errors.New("password hash is empty")
	}
	return s.save("password_hash", hash)
}

// save writes one key into the page file and applies it to the settings in use.
func (s *Store) save(key string, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fields := map[string]json.RawMessage{}
	b, err := os.ReadFile(s.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &fields); err != nil {
			return fmt.Errorf("%s is not valid JSON: %v", s.path, err)
		}
	case errors.Is(err, os.ErrNotExist):
		fields = map[string]json.RawMessage{}
	default:
		return writeError(s.path, err)
	}

	value, err := json.Marshal(v)
	if err != nil {
		return err
	}
	fields[key] = value
	out, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')

	if err := writeAtomic(s.path, out); err != nil {
		return writeError(s.path, err)
	}

	// Apply the change to the copy in memory, but only after the write worked.
	next := s.cfg
	if err := applyKey(&next, key, value); err != nil {
		return err
	}
	if err := next.check(); err != nil {
		return err
	}
	s.cfg = next
	return nil
}

// applyKey puts one saved value back into the settings in memory.
func applyKey(c *Config, key string, value []byte) error {
	switch key {
	case "alerts":
		return json.Unmarshal(value, &c.Alerts)
	case "telegram":
		return json.Unmarshal(value, &c.Telegram)
	case "show_hostname":
		return json.Unmarshal(value, &c.ShowHostname)
	case "interface":
		return json.Unmarshal(value, &c.Interface)
	case "password_hash":
		return json.Unmarshal(value, &c.PasswordHash)
	}
	return nil
}

func writeError(path string, err error) error {
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("cannot write %s. On the server, run: sudo chown -R pulse:pulse %s",
			path, filepath.Dir(path))
	}
	return fmt.Errorf("cannot write %s: %v", path, err)
}

// writeAtomic writes a temporary file in the same folder, then renames it, so a
// reader never sees a half file.
func writeAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)

	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
