// Package config loads the service settings from a JSON file and the
// environment. Environment values win over the file.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
)

type Config struct {
	Bind           string   `json:"bind"`            // listen address, e.g. 127.0.0.1:8080
	DBFile         string   `json:"db_file"`         // SQLite file
	WebDir         string   `json:"web_dir"`         // folder with index.html, empty = no UI
	SampleSeconds  int      `json:"sample_seconds"`  // metric interval
	User           string   `json:"user"`            // admin user name
	PasswordHash   string   `json:"password_hash"`   // bcrypt hash, see -hash-password
	SessionHours   int      `json:"session_hours"`   // login lifetime
	IgnorePrefixes []string `json:"ignore_interfaces"`
	RawHours       int      `json:"raw_hours"`    // keep 5 s samples this long
	FiveMinDays    int      `json:"five_min_days"`
	HourlyDays     int      `json:"hourly_days"`
}

func Default() Config {
	return Config{
		Bind:          "127.0.0.1:8080",
		DBFile:        "pulse.db",
		WebDir:        "web",
		SampleSeconds: 2,
		User:          "admin",
		SessionHours:  168,
		IgnorePrefixes: []string{
			"lo", "docker", "veth", "br-", "virbr", "vnet", "tap", "tun",
		},
		RawHours:    24,
		FiveMinDays: 7,
		HourlyDays:  45,
	}
}

// Load reads path if it is set. A missing file is an error only when the
// caller named it explicitly.
func Load(path string) (Config, error) {
	c := Default()
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return c, err
		}
		if err := json.Unmarshal(b, &c); err != nil {
			return c, err
		}
	}
	if err := c.fromEnv(); err != nil {
		return c, err
	}
	if err := c.check(); err != nil {
		return c, err
	}
	return c, nil
}

func (c *Config) fromEnv() error {
	set := func(key string, dst *string) {
		if v := os.Getenv(key); v != "" {
			*dst = v
		}
	}
	set("PULSE_BIND", &c.Bind)
	set("PULSE_DB_FILE", &c.DBFile)
	set("PULSE_WEB_DIR", &c.WebDir)
	if v := os.Getenv("PULSE_SAMPLE_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return errors.New("PULSE_SAMPLE_SECONDS must be a number")
		}
		c.SampleSeconds = n
	}
	return nil
}

func (c *Config) check() error {
	if c.Bind == "" {
		return errors.New("bind must not be empty")
	}
	if c.DBFile == "" {
		return errors.New("db_file must not be empty")
	}
	if c.SampleSeconds < 1 {
		return errors.New("sample_seconds must be at least 1")
	}
	if c.User == "" {
		return errors.New("user must not be empty")
	}
	if c.PasswordHash == "" {
		return errors.New("password_hash is not set; run: pulse -hash-password")
	}
	if c.SessionHours < 1 {
		return errors.New("session_hours must be at least 1")
	}
	if c.RawHours < 1 || c.FiveMinDays < 1 || c.HourlyDays < 1 {
		return errors.New("retention values must be at least 1")
	}
	return nil
}
