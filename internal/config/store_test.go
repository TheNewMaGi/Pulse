package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "config.json")
	body := `{
  "bind": "127.0.0.1",
  "port": 8090,
  "sample_seconds": 2,
  "user": "admin",
  "password_hash": "hash",
  "raw_hours": 24,
  "five_min_days": 7,
  "hourly_days": 45,
  "alerts": {"disk_percent": 90, "cooldown_minutes": 30}
}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStoreSavesAndReloads(t *testing.T) {
	dir := t.TempDir()
	original := writeConfig(t, dir)
	settings := filepath.Join(dir, "settings.json")

	s, err := Open(original, settings)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got := s.Get().Alerts.DiskPercent; got != 90 {
		t.Fatalf("disk limit from the installer file = %v, want 90", got)
	}

	if err := s.Telegram(Telegram{BotToken: "123:abc", ChatID: "-100", EveryMinutes: 30}); err != nil {
		t.Fatalf("save telegram: %v", err)
	}
	if got := s.Get().Telegram.ChatID; got != "-100" {
		t.Fatalf("chat id in memory = %q", got)
	}

	// A restart reads the page file over the installer file.
	s2, err := Open(original, settings)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := s2.Get().Telegram; !got.Enabled() || got.EveryMinutes != 30 {
		t.Fatalf("telegram after restart = %+v", got)
	}
	if got := s2.Get().Alerts.DiskPercent; got != 90 {
		t.Fatalf("disk limit after restart = %v", got)
	}

	// The file from the installer is not changed.
	b, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "telegram") {
		t.Fatal("the installer file was written to")
	}

	info, err := os.Stat(settings)
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no POSIX file modes, so only Linux is checked here.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("settings file mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestStoreKeepsBothBlocks(t *testing.T) {
	dir := t.TempDir()
	original := writeConfig(t, dir)
	settings := filepath.Join(dir, "settings.json")
	s, err := Open(original, settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Alerts(Alerts{CPUPercent: 80, CooldownMinutes: 10}); err != nil {
		t.Fatalf("save alerts: %v", err)
	}
	if err := s.Telegram(Telegram{BotToken: "t", ChatID: "1", EveryMinutes: 5}); err != nil {
		t.Fatalf("save telegram: %v", err)
	}
	s2, err := Open(original, settings)
	if err != nil {
		t.Fatal(err)
	}
	if s2.Get().Alerts.CPUPercent != 80 || s2.Get().Telegram.EveryMinutes != 5 {
		t.Fatalf("blocks lost: %+v", s2.Get())
	}
}

func TestStoreRejectsBadValues(t *testing.T) {
	dir := t.TempDir()
	original := writeConfig(t, dir)
	settings := filepath.Join(dir, "settings.json")
	s, err := Open(original, settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Alerts(Alerts{CPUPercent: 150, CooldownMinutes: 30}); err == nil {
		t.Fatal("a limit of 150 was accepted")
	}
	if err := s.Telegram(Telegram{BotToken: "t", ChatID: "", EveryMinutes: 30}); err == nil {
		t.Fatal("a token without a chat id was accepted")
	}
	if _, err := os.Stat(settings); !os.IsNotExist(err) {
		t.Fatal("a bad value was written to the file")
	}
}

func TestStoreView(t *testing.T) {
	dir := t.TempDir()
	original := writeConfig(t, dir)
	settings := filepath.Join(dir, "settings.json")
	s, err := Open(original, settings)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Get().ShowHostname || s.Get().Interface != "eth0" {
		t.Fatalf("defaults = host %v, iface %q", s.Get().ShowHostname, s.Get().Interface)
	}
	if err := s.View(View{ShowHostname: false, Interface: "ens4"}); err != nil {
		t.Fatalf("save view: %v", err)
	}
	if err := s.View(View{Interface: "bad name"}); err == nil {
		t.Fatal("an interface name with a space was accepted")
	}
	s2, err := Open(original, settings)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Get(); got.ShowHostname || got.Interface != "ens4" {
		t.Fatalf("view after restart = %+v", got)
	}
}

func TestStorePassword(t *testing.T) {
	dir := t.TempDir()
	original := writeConfig(t, dir)
	settings := filepath.Join(dir, "settings.json")
	s, err := Open(original, settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PasswordHash("new-hash"); err != nil {
		t.Fatalf("save hash: %v", err)
	}
	s2, err := Open(original, settings)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Get().PasswordHash; got != "new-hash" {
		t.Fatalf("hash after restart = %q", got)
	}
}
