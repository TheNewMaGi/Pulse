package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSend(t *testing.T) {
	var got map[string]any
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()

	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()

	if err := Send(context.Background(), "123:abc", "42", "hello"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if path != "/bot123:abc/sendMessage" {
		t.Fatalf("path = %q", path)
	}
	if got["chat_id"] != "42" || got["text"] != "hello" {
		t.Fatalf("body = %v", got)
	}
}

func TestSendErrorHidesToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false,"description":"Unauthorized"}`))
	}))
	defer srv.Close()

	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()

	err := Send(context.Background(), "999:secret", "42", "hello")
	if err == nil {
		t.Fatal("a 401 was accepted")
	}
	if !strings.Contains(err.Error(), "Unauthorized") {
		t.Fatalf("error does not hold the reason: %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error holds the token: %v", err)
	}
}

func TestSendNeedsTokenAndChat(t *testing.T) {
	if err := Send(context.Background(), "", "42", "x"); err == nil {
		t.Fatal("an empty token was accepted")
	}
	if err := Send(context.Background(), "t", "", "x"); err == nil {
		t.Fatal("an empty chat id was accepted")
	}
}
