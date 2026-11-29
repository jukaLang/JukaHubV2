package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestKodiEndpoint(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"192.168.1.5", "http://192.168.1.5/jsonrpc"},
		{"http://box:8080/", "http://box:8080/jsonrpc"},
		{"https://box/jsonrpc", "https://box/jsonrpc"},
		{"http://box/jsonrpc?x=1#y", "http://box/jsonrpc"},
	} {
		got, err := kodiEndpoint(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("endpoint(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	if _, err := kodiEndpoint("   "); err == nil {
		t.Fatal("an empty address was accepted")
	}
}

func TestKodiRequestAndReply(t *testing.T) {
	body := kodiRequest(7, "Application.SetVolume", map[string]interface{}{"volume": 42})
	var req struct {
		Version string                 `json:"jsonrpc"`
		ID      int                    `json:"id"`
		Method  string                 `json:"method"`
		Params  map[string]interface{} `json:"params"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	if req.Version != "2.0" || req.ID != 7 || req.Method != "Application.SetVolume" || req.Params["volume"] != float64(42) {
		t.Fatalf("request = %+v", req)
	}
	if got := kodiRequest(1, "JSONRPC.Ping", nil); !strings.Contains(string(got), `"params":{}`) {
		t.Fatalf("nil params = %s", got)
	}

	result, err := kodiDecodeReply([]byte(`{"result":"pong","id":1}`), 1)
	if err != nil || string(result) != `"pong"` {
		t.Fatalf("result = %s, %v", result, err)
	}
	for _, reply := range []string{
		`{"error":{"code":-32601,"message":"Method not found"},"id":1}`,
		`{"result":"pong","id":2}`,
		`{"result":null}`,
		`not-json`,
	} {
		if _, err := kodiDecodeReply([]byte(reply), 1); err == nil {
			t.Fatalf("bad reply %s was accepted", reply)
		}
	}
}

func TestKodiCommand(t *testing.T) {
	method, params, err := kodiCommand("volume", "55")
	if err != nil || method != "Application.SetVolume" || params["volume"] != 55 {
		t.Fatalf("volume = %q, %v, %v", method, params, err)
	}
	if _, _, err := kodiCommand("volume", "101"); err == nil {
		t.Fatal("volume above 100 was accepted")
	}
	if _, _, err := kodiCommand("seek", "back"); err == nil {
		t.Fatal("a non-numeric seek was accepted")
	}
	if _, _, err := kodiCommand("explode", ""); err == nil {
		t.Fatal("an unknown verb was accepted")
	}
	if method, _, err := kodiCommand(" NExT ", ""); err != nil || method != "Player.GoTo" {
		t.Fatalf("next = %q, %v", method, err)
	}
}

func TestKodiCallAgainstLocalServer(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		user, _, _ := r.BasicAuth()
		gotAuth = user
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"result":"pong","id":1}`)
	}))
	defer server.Close()

	endpoint, err := kodiEndpoint(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	result, err := kodiCall(context.Background(), server.Client(), endpoint, "kodi", "secret", "JSONRPC.Ping", nil)
	if err != nil || string(result) != `"pong"` {
		t.Fatalf("call = %s, %v", result, err)
	}
	if gotPath != "/jsonrpc" || gotAuth != "kodi" || !strings.Contains(gotBody, `"method":"JSONRPC.Ping"`) {
		t.Fatalf("request = %q, %q, %q", gotPath, gotAuth, gotBody)
	}
}

func TestKodiNowPlaying(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(body), "GetActivePlayers") {
			_, _ = io.WriteString(w, `{"result":[{"playerid":1}],"id":1}`)
			return
		}
		if strings.Contains(string(body), "GetItem") {
			_, _ = io.WriteString(w, `{"result":{"item":{"title":"A song","artist":["Band"]}},"id":1}`)
			return
		}
		_, _ = io.WriteString(w, `{"result":{},"id":1}`)
	}))
	defer server.Close()

	endpoint, err := kodiEndpoint(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	label, err := kodiNowPlaying(context.Background(), server.Client(), endpoint, "", "")
	if err != nil || label != "A song — Band" {
		t.Fatalf("now playing = %q, %v", label, err)
	}
}
