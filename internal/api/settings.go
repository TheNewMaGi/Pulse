package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pulse/internal/config"
	"pulse/internal/report"
	"pulse/internal/telegram"
)

// settings JSON shapes. A secret that is already saved is never sent back: the
// page shows "saved" and an empty field keeps the old value.

type smtpJSON struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	From        string `json:"from"`
	To          string `json:"to"`
	PasswordSet bool   `json:"password_set"`
}

type alertsJSON struct {
	CPUPercent      float64  `json:"cpu_percent"`
	RAMPercent      float64  `json:"ram_percent"`
	DiskPercent     float64  `json:"disk_percent"`
	IfaceDown       bool     `json:"iface_down"`
	CooldownMinutes int      `json:"cooldown_minutes"`
	WebhookURL      string   `json:"webhook_url"`
	SMTP            smtpJSON `json:"smtp"`
}

type telegramJSON struct {
	ChatID       string `json:"chat_id"`
	EveryMinutes int    `json:"every_minutes"`
	TokenSet     bool   `json:"token_set"`
	Ready        bool   `json:"ready"`
}

type viewJSON struct {
	ShowHostname bool   `json:"show_hostname"`
	Interface    string `json:"interface"`
}

type serverJSON struct {
	Bind          string `json:"bind"`
	SampleSeconds int    `json:"sample_seconds"`
	User          string `json:"user"`
	RawHours      int    `json:"raw_hours"`
	FiveMinDays   int    `json:"five_min_days"`
	HourlyDays    int    `json:"hourly_days"`
	ShowHostname  bool   `json:"show_hostname"`
	Interface     string `json:"interface"`
	SettingsFile  string `json:"settings_file"`
	ConfigFile    string `json:"config_file"`
}

type alertsPayload struct {
	CPUPercent      float64 `json:"cpu_percent"`
	RAMPercent      float64 `json:"ram_percent"`
	DiskPercent     float64 `json:"disk_percent"`
	IfaceDown       bool    `json:"iface_down"`
	CooldownMinutes int     `json:"cooldown_minutes"`
	WebhookURL      string  `json:"webhook_url"`
	SMTP            struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"` // empty keeps the saved one
		From     string `json:"from"`
		To       string `json:"to"`
	} `json:"smtp"`
}

type telegramPayload struct {
	BotToken     string `json:"bot_token"` // empty keeps the saved one
	ChatID       string `json:"chat_id"`
	EveryMinutes int    `json:"every_minutes"`
}

type passwordPayload struct {
	Current string `json:"current"`
	New     string `json:"new"`
}

// settingsBody is the answer for GET and for every save, so the page can redraw
// the form from one shape.
func (a *API) settingsBody() map[string]any {
	cfg := a.set.Get()
	al, tg := cfg.Alerts, cfg.Telegram
	settingsFile, configFile := a.set.Paths()
	return map[string]any{
		"alerts": alertsJSON{
			CPUPercent:      al.CPUPercent,
			RAMPercent:      al.RAMPercent,
			DiskPercent:     al.DiskPercent,
			IfaceDown:       al.IfaceDown,
			CooldownMinutes: al.CooldownMinutes,
			WebhookURL:      al.WebhookURL,
			SMTP: smtpJSON{
				Host: al.SMTP.Host, Port: al.SMTP.Port, User: al.SMTP.User,
				From: al.SMTP.From, To: al.SMTP.To,
				PasswordSet: al.SMTP.Password != "",
			},
		},
		"view": viewJSON{ShowHostname: cfg.ShowHostname, Interface: cfg.Interface},
		"telegram": telegramJSON{
			ChatID: tg.ChatID, EveryMinutes: tg.EveryMinutes,
			TokenSet: tg.BotToken != "", Ready: tg.Enabled(),
		},
		"server": serverJSON{
			Bind: cfg.Bind, SampleSeconds: cfg.SampleSeconds, User: cfg.User,
			ShowHostname: cfg.ShowHostname, Interface: cfg.Interface,
			RawHours: cfg.RawHours, FiveMinDays: cfg.FiveMinDays, HourlyDays: cfg.HourlyDays,
			SettingsFile: settingsFile, ConfigFile: configFile,
		},
	}
}

func (a *API) settingsGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.settingsBody())
}

func (a *API) settingsAlerts(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	var p alertsPayload
	if !decode(w, r, &p) {
		return
	}
	old := a.set.Get().Alerts
	sm := config.SMTP{
		Host: strings.TrimSpace(p.SMTP.Host), Port: p.SMTP.Port,
		User: strings.TrimSpace(p.SMTP.User), From: strings.TrimSpace(p.SMTP.From),
		To:       strings.TrimSpace(p.SMTP.To),
		Password: old.SMTP.Password,
	}
	if p.SMTP.Password != "" {
		sm.Password = p.SMTP.Password
	}
	if sm.Port == 0 {
		sm.Port = 587
	}
	err := a.set.Alerts(config.Alerts{
		CPUPercent:      p.CPUPercent,
		RAMPercent:      p.RAMPercent,
		DiskPercent:     p.DiskPercent,
		IfaceDown:       p.IfaceDown,
		CooldownMinutes: p.CooldownMinutes,
		WebhookURL:      strings.TrimSpace(p.WebhookURL),
		SMTP:            sm,
	})
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a.settingsBody())
}

func (a *API) settingsView(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	var p viewJSON
	if !decode(w, r, &p) {
		return
	}
	if err := a.set.View(config.View{
		ShowHostname: p.ShowHostname,
		Interface:    strings.TrimSpace(p.Interface),
	}); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a.settingsBody())
}

func (a *API) settingsTelegram(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	var p telegramPayload
	if !decode(w, r, &p) {
		return
	}
	old := a.set.Get().Telegram
	t := config.Telegram{
		BotToken:     old.BotToken,
		ChatID:       strings.TrimSpace(p.ChatID),
		EveryMinutes: p.EveryMinutes,
	}
	if v := strings.TrimSpace(p.BotToken); v != "" {
		t.BotToken = v
	}
	if err := a.set.Telegram(t); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a.settingsBody())
}

// telegramTest sends one message now, so a wrong token shows at once.
func (a *API) telegramTest(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	var p telegramPayload
	if !decode(w, r, &p) {
		return
	}
	old := a.set.Get().Telegram
	token, chat := old.BotToken, strings.TrimSpace(p.ChatID)
	if v := strings.TrimSpace(p.BotToken); v != "" {
		token = v
	}
	if chat == "" {
		chat = old.ChatID
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	err := telegram.Send(ctx, token, chat, report.Text(report.Collect(a.host, a.set.Get().Interface, a.col, a.st)))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) settingsPassword(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	var p passwordPayload
	if !decode(w, r, &p) {
		return
	}
	if bcrypt.CompareHashAndPassword(a.auth.hashBytes(), []byte(p.Current)) != nil {
		fail(w, http.StatusBadRequest, "the current password is wrong")
		return
	}
	if len(p.New) < 8 {
		fail(w, http.StatusBadRequest, "the new password needs at least 8 characters")
		return
	}
	if len(p.New) > 72 {
		fail(w, http.StatusBadRequest, "the new password is longer than 72 bytes")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(p.New), bcrypt.DefaultCost)
	if err != nil {
		fail(w, http.StatusInternalServerError, "could not hash the password")
		return
	}
	if err := a.set.PasswordHash(string(hash)); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.auth.setHash(string(hash))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// guard stops a form post from another site. The page always sends the header.
func guard(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("X-Pulse") != "1" {
		fail(w, http.StatusBadRequest, "missing X-Pulse header")
		return false
	}
	return true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "the JSON body is not valid")
		return false
	}
	return true
}
