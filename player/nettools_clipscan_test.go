package main

import (
	"errors"
	"testing"
)

// The clipboard host scan reads a host from the clipboard. Nothing copied, or
// something that is not a host, gives an empty host: the tile then opens the
// keyboard instead of showing a toast that leaves it doing nothing (Juka,
// 2026-12-13).
func TestNetToolsClipScanTarget(t *testing.T) {
	old := clipboardGetText
	t.Cleanup(func() { clipboardGetText = old })

	clipboardGetText = func() (string, error) { return "  \n\t ", nil }
	if text, host := netToolsClipScanTarget(); text != "" || host != "" {
		t.Errorf("empty clipboard: got text %q host %q, want both empty", text, host)
	}

	clipboardGetText = func() (string, error) { return "", errors.New("no clipboard") }
	if text, host := netToolsClipScanTarget(); text != "" || host != "" {
		t.Errorf("unreadable clipboard: got text %q host %q, want both empty", text, host)
	}

	// A URL cannot be scanned, but it seeds the field so it can be fixed.
	clipboardGetText = func() (string, error) { return "http://192.168.1.7/", nil }
	if text, host := netToolsClipScanTarget(); text != "http://192.168.1.7/" || host != "" {
		t.Errorf("URL on the clipboard: got text %q host %q", text, host)
	}

	clipboardGetText = func() (string, error) { return " 192.168.1.7 \n", nil }
	if _, host := netToolsClipScanTarget(); host != "192.168.1.7" {
		t.Errorf("a copied host: got %q, want 192.168.1.7", host)
	}

	clipboardGetText = func() (string, error) { return "192.168.1.7:8080", nil }
	if _, host := netToolsClipScanTarget(); host != "192.168.1.7" {
		t.Errorf("host:port: got %q, want the host alone", host)
	}
}
