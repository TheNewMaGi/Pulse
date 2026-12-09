// Package telegram sends one plain text message to one chat through the
// Telegram bot API. The token never goes into a log line.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// apiBase is a variable so a test can point it at a local server.
var apiBase = "https://api.telegram.org"

var client = &http.Client{Timeout: 15 * time.Second}

type answer struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
}

// Send posts one message. An empty token or chat id is an error.
func Send(ctx context.Context, token, chat, text string) error {
	token, chat = strings.TrimSpace(token), strings.TrimSpace(chat)
	if token == "" || chat == "" {
		return fmt.Errorf("bot token or chat id is empty")
	}
	body, err := json.Marshal(map[string]any{
		"chat_id":                  chat,
		"text":                     text,
		"disable_web_page_preview": true,
	})
	if err != nil {
		return err
	}
	url := apiBase + "/bot" + token + "/sendMessage"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telegram: %s", hide(err.Error(), token))
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("telegram: %s", hide(err.Error(), token))
	}
	defer resp.Body.Close()

	var a answer
	_ = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&a)
	if resp.StatusCode != http.StatusOK || !a.OK {
		if a.Description != "" {
			return fmt.Errorf("telegram: %s", hide(a.Description, token))
		}
		return fmt.Errorf("telegram answered %s", resp.Status)
	}
	return nil
}

// hide removes the token from a text, because an error often holds the URL.
func hide(s, token string) string {
	if token == "" {
		return s
	}
	return strings.ReplaceAll(s, token, "***")
}
