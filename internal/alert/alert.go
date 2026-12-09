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

// Enabled reports whether any output is configured.
func (n *Notifier) Enabled() bool {
	return n.cfg.WebhookURL != "" || n.cfg.SMTP.Host != ""
}

// Check compares one sample with the limits.
func (n *Notifier) Check(s collect.Sample, disk collect.Disk, ifaces []collect.Iface) {
	if !n.Enabled() {
		return
	}
	now := time.Now()
	if n.cfg.CPUPercent > 0 && s.CPU >= n.cfg.CPUPercent {
		n.fire("cpu", now, fmt.Sprintf("CPU is %.0f%%, limit %.0f%%", s.CPU, n.cfg.CPUPercent))
	}
	if n.cfg.RAMPercent > 0 && s.RAM >= n.cfg.RAMPercent {
		n.fire("ram", now, fmt.Sprintf("Memory is %.0f%%, limit %.0f%%", s.RAM, n.cfg.RAMPercent))
	}
	if n.cfg.DiskPercent > 0 && disk.TotalBytes > 0 && disk.Percent >= n.cfg.DiskPercent {
		n.fire("disk", now, fmt.Sprintf("Disk %s is %.0f%% full, limit %.0f%%", disk.Path, disk.Percent, n.cfg.DiskPercent))
	}
	if n.cfg.IfaceDown {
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
	if at, ok := n.last[key]; ok && now.Sub(at) < time.Duration(n.cfg.CooldownMinutes)*time.Minute {
		n.mu.Unlock()
		return
	}
	n.last[key] = now
	n.mu.Unlock()

	msg := fmt.Sprintf("Pulse on %s: %s", n.host, text)
	go func() {
		if n.cfg.WebhookURL != "" {
			if err := n.webhook(key, msg); err != nil {
				log.Printf("alert webhook: %v", err)
			}
		}
		if n.cfg.SMTP.Host != "" {
			if err := n.mail(msg); err != nil {
				log.Printf("alert mail: %v", err)
			}
		}
	}()
}

func (n *Notifier) webhook(key, msg string) error {
	body, err := json.Marshal(map[string]string{
		"text":  msg,
		"host":  n.host,
		"alert": key,
	})
	if err != nil {
		return err
	}
	resp, err := n.client.Post(n.cfg.WebhookURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook answered %s", resp.Status)
	}
	return nil
}

func (n *Notifier) mail(msg string) error {
	to := n.cfg.SMTP.To
	if to == "" {
		return fmt.Errorf("smtp.to is empty")
	}
	from := n.cfg.SMTP.From
	if from == "" {
		from = n.cfg.SMTP.User
	}
	port := n.cfg.SMTP.Port
	if port == 0 {
		port = 587
	}
	addr := n.cfg.SMTP.Host + ":" + strconv.Itoa(port)
	var auth smtp.Auth
	if n.cfg.SMTP.User != "" {
		auth = smtp.PlainAuth("", n.cfg.SMTP.User, n.cfg.SMTP.Password, n.cfg.SMTP.Host)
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
