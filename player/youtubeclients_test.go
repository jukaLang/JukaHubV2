package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ytTestTable builds a table file from entry JSON strings.
func ytTestTable(entries ...string) string {
	return `{"format":1,"issued_at":"2026-11-20T10:00:00Z","clients":[` + strings.Join(entries, ",") + `]}`
}

// ytTestEntry builds one valid entry, overridable field by field.
func ytTestEntry(name, version, agent, id string, sdk int) string {
	return fmt.Sprintf(`{"name":%q,"version":%q,"client_id":%q,"user_agent":%q,"sdk":%d,"os_version":"11"}`,
		name, version, id, agent, sdk)
}

func TestParseYTClientTableKeepsTheFileOrder(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	data := ytTestTable(
		ytTestEntry("ANDROID_VR", "1.65.4", "com.google.android.apps.youtube.vr.oculus/1.65.4 gzip", "28", 32),
		ytTestEntry("ANDROID", "21.26.364", "com.google.android.youtube/21.26.364 (Linux; U; Android 11) gzip", "3", 30),
	)
	clients, err := parseYTClientTable([]byte(data), now)
	if err != nil {
		t.Fatalf("a valid table was refused: %v", err)
	}
	if len(clients) != 2 || clients[0].name != "ANDROID_VR" || clients[1].name != "ANDROID" {
		t.Fatalf("the file's order was not kept: %+v", clients)
	}
	first := clients[0]
	if first.version != "1.65.4" || first.id != "28" || first.sdk != 32 || first.osVersion != "11" {
		t.Fatalf("entry fields were not carried over: %+v", first)
	}
	if !strings.Contains(first.userAgent, "1.65.4") {
		t.Fatalf("the user agent was not carried over: %q", first.userAgent)
	}
}

func TestParseYTClientTableRejectsMalformedFiles(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	valid := ytTestEntry("ANDROID", "21.26.364", "com.google.android.youtube/21.26.364 gzip", "3", 30)
	future := `{"format":1,"issued_at":"2027-01-01T00:00:00Z","clients":[` + valid + `]}`
	seven := make([]string, 0, ytClientTableMaxClients+1)
	for i := 0; i < ytClientTableMaxClients+1; i++ {
		seven = append(seven, ytTestEntry(fmt.Sprintf("CLIENT_%d", i), "1.0.0", "agent/1.0.0", "1", 30))
	}
	cases := []struct {
		name string
		data string
	}{
		{"empty", ""},
		{"not json", "<html>"},
		{"wrong format", strings.Replace(ytTestTable(valid), `"format":1`, `"format":2`, 1)},
		{"no clients", `{"format":1,"clients":[]}`},
		{"too many clients", ytTestTable(seven...)},
		{"future issue date", future},
		{"lowercase name", ytTestTable(ytTestEntry("android", "21.26.364", "agent/1", "3", 30))},
		{"missing version", ytTestTable(ytTestEntry("ANDROID", "", "agent/1", "3", 30))},
		{"missing user agent", ytTestTable(ytTestEntry("ANDROID", "21.26.364", "", "3", 30))},
		{"non-numeric client id", ytTestTable(ytTestEntry("ANDROID", "21.26.364", "agent/1", "android", 30))},
		{"no sdk", ytTestTable(ytTestEntry("ANDROID", "21.26.364", "agent/1", "3", 0))},
		{"duplicate name", ytTestTable(valid, valid)},
	}
	for _, tc := range cases {
		if _, err := parseYTClientTable([]byte(tc.data), now); err == nil {
			t.Errorf("%s: a malformed table was accepted", tc.name)
		}
	}
}

func TestYTClientTableFetchChecksTheSignedHash(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	body := ytTestTable(ytTestEntry("ANDROID", "21.26.364", "com.google.android.youtube/21.26.364 gzip", "3", 30))
	sum := sha256.Sum256([]byte(body))
	right := hex.EncodeToString(sum[:])
	tampered := strings.Replace(body, "21.26.364", "99.99.999", 1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			http.NotFound(w, r)
		case "/html":
			fmt.Fprint(w, "<html>")
		default:
			fmt.Fprint(w, body)
		}
	}))
	defer server.Close()

	clients, _, err := ytClientTableFetch(t.Context(), server.Client(), server.URL+"/youtube-clients.json", right, now)
	if err != nil {
		t.Fatalf("a correctly hashed table was refused: %v", err)
	}
	if len(clients) != 1 || clients[0].name != "ANDROID" {
		t.Fatalf("the table was not read: %+v", clients)
	}

	wrong := sha256.Sum256([]byte(tampered))
	if _, _, err := ytClientTableFetch(t.Context(), server.Client(), server.URL+"/youtube-clients.json",
		hex.EncodeToString(wrong[:]), now); err == nil {
		t.Error("a table that does not match the signed hash was accepted")
	}
	if _, _, err := ytClientTableFetch(t.Context(), server.Client(), server.URL+"/missing", right, now); err == nil {
		t.Error("a 404 was accepted as a table")
	}
	htmlSum := sha256.Sum256([]byte("<html>"))
	if _, _, err := ytClientTableFetch(t.Context(), server.Client(), server.URL+"/html",
		hex.EncodeToString(htmlSum[:]), now); err == nil {
		t.Error("a correctly hashed but unreadable file was accepted")
	}
}

func TestYTClientTableInstalledTableIsUsedAheadOfBuiltIn(t *testing.T) {
	ytClientTableMu.Lock()
	saved := ytClientTableActive
	ytClientTableActive = nil
	ytClientTableMu.Unlock()
	defer func() {
		ytClientTableMu.Lock()
		ytClientTableActive = saved
		ytClientTableMu.Unlock()
	}()

	if got := ytActiveClients(); len(got) == 0 || got[0].name != ytNativeClients[0].name {
		t.Fatalf("with no table the built-in one should answer, got %+v", got)
	}
	ytClientTableInstall([]ytNativeClient{{name: "ANDROID_VR", version: "1.65.4", id: "28", userAgent: "agent/1.65.4", sdk: 32, osVersion: "11"}})
	if got := ytActiveClients(); len(got) != 1 || got[0].name != "ANDROID_VR" {
		t.Fatalf("the installed table was not used: %+v", got)
	}
	ytClientTableInstall(nil)
	if got := ytActiveClients(); len(got) != 1 || got[0].name != "ANDROID_VR" {
		t.Fatalf("an empty install replaced the table: %+v", got)
	}
}
