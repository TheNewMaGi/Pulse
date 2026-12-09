// Package alert sends a message when a value passes a limit. Each alert stays
// quiet for the cooldown time, so a busy hour does not flood the mailbox.
package alert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/smtp"
	"strconv"
	"strings"
	"sync"
	"time"

	"pulse/internal/collect"
	"pulse/internal/config"
)

type Notifier struct {
	cfg    config.Alerts
	host   string
	client *http.Client

	mu   sync.Mutex
	last map[string]time.Time
}

func New(cfg config.Alerts, host string) *Notifier {
	if cfg.CooldownMinutes <= 0 {
		cfg.CooldownMinutes = 30
	}
	return &Notifier{
		cfg:    cfg,
		host:   host,
		client: &http.Client{Timeout: 10 * time.Second},
		last:   map[string]time.Time{},
	}
}

// Update swaps in new limits from the settings page. The cooldown map stays, so
// a saved form does not make the same alert fire again.
func (n *Notifier) Update(cfg config.Alerts) {
	if cfg.CooldownMinutes <= 0 {
		cfg.CooldownMinutes = 30
	}
	n.mu.Lock()
	n.cfg = cfg
	n.mu.Unlock()
}

// Enabled reports whether any output is configured.
func (n *Notifier) Enabled() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.cfg.WebhookURL != "" || n.cfg.SMTP.Host != ""
}

// Check compares one sample with the limits.
func (n *Notifier) Check(s collect.Sample, disk collect.Disk, ifaces []collect.Iface) {
	n.mu.Lock()
	cfg := n.cfg
	n.mu.Unlock()
	if cfg.WebhookURL == "" && cfg.SMTP.Host == "" {
		return
	}
	now := time.Now()
	if cfg.CPUPercent > 0 && s.CPU >= cfg.CPUPercent {
		n.fire("cpu", now, fmt.Sprintf("CPU is %.0f%%, limit %.0f%%", s.CPU, cfg.CPUPercent))
	}
	if cfg.RAMPercent > 0 && s.RAM >= cfg.RAMPercent {
		n.fire("ram", now, fmt.Sprintf("Memory is %.0f%%, limit %.0f%%", s.RAM, cfg.RAMPercent))
	}
	if cfg.DiskPercent > 0 && disk.TotalBytes > 0 && disk.Percent >= cfg.DiskPercent {
		n.fire("disk", now, fmt.Sprintf("Disk %s is %.0f%% full, limit %.0f%%", disk.Path, disk.Percent, cfg.DiskPercent))
	}
	if cfg.IfaceDown {
		for _, i := range ifaces {
			if !i.Up {
				n.fire("iface:"+i.Name, now, fmt.Sprintf("Interface %s is down", i.Name))
			}
		}
	}
}

// fire sends one message unless the same alert was sent inside the cooldown.
func (n *Notifier) fire(key string, now time.Time, text string) {
	n.mu.Lock()
	cfg := n.cfg
	if at, ok := n.last[key]; ok && now.Sub(at) < time.Duration(cfg.CooldownMinutes)*time.Minute {
		n.mu.Unlock()
		return
	}
	n.last[key] = now
	n.mu.Unlock()

	msg := fmt.Sprintf("Pulse on %s: %s", n.host, text)
	go func() {
		if cfg.WebhookURL != "" {
			if err := n.webhook(cfg.WebhookURL, key, msg); err != nil {
				log.Printf("alert webhook: %v", err)
			}
		}
		if cfg.SMTP.Host != "" {
			if err := n.mail(cfg.SMTP, msg); err != nil {
				log.Printf("alert mail: %v", err)
			}
		}
	}()
}

func (n *Notifier) webhook(url, key, msg string) error {
	body, err := json.Marshal(map[string]string{
		"text":  msg,
		"host":  n.host,
		"alert": key,
	})
	if err != nil {
		return err
	}
	resp, err := n.client.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook answered %s", resp.Status)
	}
	return nil
}

func (n *Notifier) mail(c config.SMTP, msg string) error {
	to := c.To
	if to == "" {
		return fmt.Errorf("smtp.to is empty")
	}
	from := c.From
	if from == "" {
		from = c.User
	}
	port := c.Port
	if port == 0 {
		port = 587
	}
	addr := c.Host + ":" + strconv.Itoa(port)
	var auth smtp.Auth
	if c.User != "" {
		auth = smtp.PlainAuth("", c.User, c.Password, c.Host)
	}
	var b strings.Builder
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("Subject: Pulse alert: " + n.host + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n\r\n")
	b.WriteString(msg + "\r\n")
	return smtp.SendMail(addr, auth, from, []string{to}, []byte(b.String()))
}
