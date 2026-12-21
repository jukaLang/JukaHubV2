package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseTelegramTarget(t *testing.T) {
	cases := []struct {
		in    string
		kind  string
		value string
		ok    bool
	}{
		{"@Durov", "username", "durov", true},
		{"durov", "username", "durov", true},
		{"t.me/Telegram", "username", "telegram", true},
		{"https://t.me/telegram", "username", "telegram", true},
		{"http://t.me/telegram/", "username", "telegram", true},
		{"t.me/s/telegram", "username", "telegram", true},
		{"t.me/+AbCdEfGh123", "invite", "AbCdEfGh123", true},
		{"https://t.me/joinchat/AbCdEfGh123", "invite", "AbCdEfGh123", true},
		{"tg://resolve?domain=telegram", "username", "telegram", true},
		{"tg://join?invite=AbCdEfGh123", "invite", "AbCdEfGh123", true},
		{"", "", "", false},
		{"@ab", "", "", false},
		{"t.me/", "", "", false},
		{"hello world", "", "", false},
		{"t.me/+", "", "", false},
		{"https://example.com/foo", "", "", false},
	}
	for _, tc := range cases {
		kind, value, ok := parseTelegramTarget(tc.in)
		if ok != tc.ok || kind != tc.kind || value != tc.value {
			t.Errorf("parseTelegramTarget(%q) = %q, %q, %v; want %q, %q, %v", tc.in, kind, value, ok, tc.kind, tc.value, tc.ok)
		}
	}
}

func TestCleanTelegramPhone(t *testing.T) {
	cases := map[string]string{
		"+1 (555) 123-4567": "+15551234567",
		"15551234567":       "+15551234567",
		"+44 7700 900123":   "+447700900123",
		"":                  "",
		"abc":               "",
	}
	for in, want := range cases {
		if got := cleanTelegramPhone(in); got != want {
			t.Errorf("cleanTelegramPhone(%q) = %q, want %q", in, got, want)
		}
	}
	if !telegramPhoneValid("+15551234567") {
		t.Error("valid phone rejected")
	}
	if telegramPhoneValid("123") {
		t.Error("short phone accepted")
	}
}

func TestTelegramFileStorageRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "telegram-session.json")
	old := telegramSessionPathOverride
	telegramSessionPathOverride = path
	defer func() { telegramSessionPathOverride = old }()

	store := telegramFileStorage{path: path}
	ctx := context.Background()
	if data, err := store.LoadSession(ctx); err != nil || data != nil {
		t.Fatalf("LoadSession on missing file = %q, %v; want nil, nil", data, err)
	}
	want := []byte(`{"version":"test"}`)
	if err := store.StoreSession(ctx, want); err != nil {
		t.Fatalf("StoreSession: %v", err)
	}
	got, err := store.LoadSession(ctx)
	if err != nil || string(got) != string(want) {
		t.Fatalf("LoadSession = %q, %v; want %q, nil", got, err, want)
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Fatalf("session file not written: %v", err)
	}
	if telegramSessionPath() != path {
		t.Fatalf("telegramSessionPath = %q, want %q", telegramSessionPath(), path)
	}
}
