package main

// The JukaLand Supabase upserts: without on_conflict PostgREST runs a plain
// insert and every repeat save answers 409 (JH-CW33PZ — players 409ing every
// two seconds). Each request must carry the merge-duplicates Prefer and the
// table's unique key in on_conflict.

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestJlandSupabaseUpsertsCarryOnConflict(t *testing.T) {
	type hit struct {
		uri    string
		prefer string
	}
	hits := make(chan hit, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits <- hit{r.URL.RequestURI(), r.Header.Get("Prefer")}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	oldBase := jlandSupabaseBase
	jlandSupabaseBase = server.URL
	defer func() { jlandSupabaseBase = oldBase }()
	jlandSupabaseEnabled.Store(true)
	defer jlandSupabaseEnabled.Store(false)

	wait := func(wantURI string) {
		t.Helper()
		select {
		case h := <-hits:
			if h.uri != wantURI {
				t.Errorf("request URI = %q, want %q", h.uri, wantURI)
			}
			if h.prefer != "resolution=merge-duplicates,return=minimal" {
				t.Errorf("Prefer = %q, want %q", h.prefer, "resolution=merge-duplicates,return=minimal")
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no request reached the fake for %s", wantURI)
		}
	}

	jlandSupabaseEnsureWorld(7, 64, 48)
	wait("/rest/v1/jukaland_worlds?on_conflict=id")
	jlandSupabaseSaveTile(7, 3, 4, jlandTile(2))
	wait("/rest/v1/jukaland_blocks?on_conflict=world_id,x,y")
	jlandSupabaseUpsertPlayer(7, "ana", 1.5, 2.5, 1)
	wait("/rest/v1/jukaland_players?on_conflict=id")
}
