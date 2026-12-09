// Package config loads the service settings from a JSON file and the
// environment. Environment values win over the file.
package config

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Bind           string   `json:"bind"`           // listen host, or host:port
	Port           int      `json:"port"`           // port; wins over the port in bind
	DBFile         string   `json:"db_file"`        // SQLite file
	WebDir         string   `json:"web_dir"`        // folder with index.html, empty = no UI
	SampleSeconds  int      `json:"sample_seconds"` // metric interval
	User           string   `json:"user"`           // admin user name
	PasswordHash   string   `json:"password_hash"`  // bcrypt hash, see -hash-password
	SessionHours   int      `json:"session_hours"`  // login lifetime
	Interface      string   `json:"interface"`      // interface the page shows first
	ShowHostname   bool     `json:"show_hostname"`  // show the host name in the header
	IgnorePrefixes []string `json:"ignore_interfaces"`
	RawHours       int      `json:"raw_hours"` // keep 5 s samples this long
	FiveMinDays    int      `json:"five_min_days"`
	HourlyDays     int      `json:"hourly_days"`
	Alerts         Alerts   `json:"alerts"`
	Telegram       Telegram `json:"telegram"`
}

// Telegram sends a short report to one chat on a timer. A timer of 0 is off.
type Telegram struct {
	BotToken     string `json:"bot_token"`
	ChatID       string `json:"chat_id"`
	EveryMinutes int    `json:"every_minutes"`
}

// Enabled reports whether a full set of Telegram settings is present.
func (t Telegram) Enabled() bool {
	return t.BotToken != "" && t.ChatID != "" && t.EveryMinutes > 0
}

// Alerts sets the limits and where a message goes. A limit of 0 is off.
type Alerts struct {
	CPUPercent      float64 `json:"cpu_percent"`
	RAMPercent      float64 `json:"ram_percent"`
	DiskPercent     float64 `json:"disk_percent"`
	IfaceDown       bool    `json:"iface_down"`
	CooldownMinutes int     `json:"cooldown_minutes"`
	WebhookURL      string  `json:"webhook_url"`
	SMTP            SMTP    `json:"smtp"`
}

type SMTP struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	From     string `json:"from"`
	To       string `json:"to"`
}

func Default() Config {
	return Config{
		Bind:          "0.0.0.0:8080",
		DBFile:        "pulse.db",
		WebDir:        "web",
		SampleSeconds: 2,
		User:          "admin",
		SessionHours:  168,
		Interface:     "eth0",
		ShowHostname:  true,
		IgnorePrefixes: []string{
			"lo", "docker", "veth", "br-", "virbr", "vnet", "tap", "tun",
		},
		RawHours:    24,
		FiveMinDays: 7,
		HourlyDays:  45,
		Alerts:      Alerts{CooldownMinutes: 30, SMTP: SMTP{Port: 587}},
		Telegram:    Telegram{EveryMinutes: 30},
	}
}

// Load reads path if it is set. A missing file is an error only when the
// caller named it explicitly.
func Load(path string) (Config, error) {
	c := Default()
	if err := applyFile(&c, path); err != nil {
		return c, err
	}
	if err := c.fromEnv(); err != nil {
		return c, err
	}
	if err := c.check(); err != nil {
		return c, err
	}
	return c, nil
}

// applyFile reads one JSON file into c. An empty path does nothing. A key that
// is not in the file keeps the value c already has, so files can be stacked.
func applyFile(c *Config, path string) error {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, c)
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
	if v := os.Getenv("PULSE_PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return errors.New("PULSE_PORT must be a number")
		}
		c.Port = n
	}
	if v := os.Getenv("PULSE_SAMPLE_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return errors.New("PULSE_SAMPLE_SECONDS must be a number")
		}
		c.SampleSeconds = n
	}
	return nil
}

// normalise turns bind and port into one host:port address. A port in the file
// wins over a port inside bind.
func (c *Config) normalise() error {
	c.Bind = strings.TrimSpace(c.Bind)
	if c.Port == 0 {
		if _, _, err := net.SplitHostPort(c.Bind); err != nil {
			return errors.New("bind needs a port, or set port")
		}
		return nil
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	host, _, err := net.SplitHostPort(c.Bind)
	if err != nil {
		host = c.Bind // bind is a bare host, such as 0.0.0.0
	}
	if host == "" {
		host = "0.0.0.0"
	}
	c.Bind = net.JoinHostPort(host, strconv.Itoa(c.Port))
	return nil
}

func (c *Config) check() error {
	if err := c.normalise(); err != nil {
		return err
	}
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
	if err := CheckInterface(c.Interface); err != nil {
		return err
	}
	if c.RawHours < 1 || c.FiveMinDays < 1 || c.HourlyDays < 1 {
		return errors.New("retention values must be at least 1")
	}
	if err := CheckAlerts(c.Alerts); err != nil {
		return err
	}
	return CheckTelegram(c.Telegram)
}

// CheckInterface allows an empty name (then the first interface is used) and a
// plain Linux interface name.
func CheckInterface(name string) error {
	if name == "" {
		return nil
	}
	if len(name) > 64 {
		return errors.New("interface is longer than 64 characters")
	}
	for _, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '_' || r == '-' || r == '.' || r == ':'
		if !ok {
			return errors.New("interface has a character that is not allowed")
		}
	}
	return nil
}

// CheckAlerts rejects limits outside 0 to 100 and a cooldown that is not usable.
func CheckAlerts(a Alerts) error {
	for _, v := range []float64{a.CPUPercent, a.RAMPercent, a.DiskPercent} {
		if v < 0 || v > 100 {
			return errors.New("alert limits must be between 0 and 100")
		}
	}
	if a.CooldownMinutes != 0 && (a.CooldownMinutes < 1 || a.CooldownMinutes > 1440) {
		return errors.New("cooldown_minutes must be between 1 and 1440")
	}
	if a.SMTP.Port != 0 && (a.SMTP.Port < 1 || a.SMTP.Port > 65535) {
		return errors.New("smtp port must be between 1 and 65535")
	}
	return nil
}

// CheckTelegram rejects a timer outside 0 to 1440 minutes, and a chat id that is
// missing while a token is set.
func CheckTelegram(t Telegram) error {
	if t.EveryMinutes < 0 || t.EveryMinutes > 1440 {
		return errors.New("telegram every_minutes must be between 0 and 1440")
	}
	if t.BotToken != "" && t.ChatID == "" {
		return errors.New("telegram chat_id is empty")
	}
	if t.ChatID != "" && t.BotToken == "" {
		return errors.New("telegram bot_token is empty")
	}
	return nil
}
