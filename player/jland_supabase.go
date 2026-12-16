package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	jlandSupabaseURL = "https://wvihmqnijggycwvficea.supabase.co"
	jlandSupabaseKey = "sb_publishable_e070JwxiNVGUt4gRCWmjuw_NqSDrTTG"
)

var jlandSupabaseEnabled bool

func jlandSupabaseConnect() {
	go func() {
		req, err := http.NewRequest("GET", jlandSupabaseURL+"/rest/v1/jukaland_worlds?select=id&limit=1", nil)
		if err != nil {
			return
		}
		jlandSupabaseHeaders(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logWarn("jukaland", "supabase connect failed: %v", err)
			return
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			jlandSupabaseEnabled = true
			logInfo("jukaland", "supabase connected")
			if g := jlandRT.game; g != nil && g.World != nil {
				jlandSupabaseEnsureWorld(g.Seed, g.World.W, g.World.H)
			}
		} else {
			logWarn("jukaland", "supabase connect status %d", resp.StatusCode)
		}
	}()
}

func jlandSupabaseHeaders(req *http.Request) {
	req.Header.Set("apikey", jlandSupabaseKey)
	req.Header.Set("Authorization", "Bearer "+jlandSupabaseKey)
	req.Header.Set("Content-Type", "application/json")
}

func jlandSupabasePost(path string, body any, prefer string) {
	go func() {
		if !jlandSupabaseEnabled {
			return
		}
		b, err := json.Marshal(body)
		if err != nil {
			return
		}
		req, err := http.NewRequest("POST", jlandSupabaseURL+path, bytes.NewReader(b))
		if err != nil {
			return
		}
		jlandSupabaseHeaders(req)
		if prefer != "" {
			req.Header.Set("Prefer", prefer)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logWarn("jukaland", "supabase post %s failed: %v", path, err)
			return
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		if resp.StatusCode >= 400 {
			logWarn("jukaland", "supabase post %s status %d", path, resp.StatusCode)
		}
	}()
}

func jlandSupabaseDelete(path string) {
	go func() {
		if !jlandSupabaseEnabled {
			return
		}
		req, err := http.NewRequest("DELETE", jlandSupabaseURL+path, nil)
		if err != nil {
			return
		}
		jlandSupabaseHeaders(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logWarn("jukaland", "supabase delete %s failed: %v", path, err)
			return
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
	}()
}

func jlandSupabaseEnsureWorld(seed int64, w, h int) {
	jlandSupabasePost("/rest/v1/jukaland_worlds", map[string]any{
		"id": seed,
		"w":  w,
		"h":  h,
	}, "resolution=merge-duplicates,return=minimal")
}

func jlandSupabaseSaveTile(seed int64, x, y int, tile jlandTile) {
	jlandSupabasePost("/rest/v1/jukaland_blocks", map[string]any{
		"world_id": seed,
		"x":        x,
		"y":        y,
		"tile":     int(tile),
	}, "resolution=merge-duplicates,return=minimal")
}

func jlandSupabaseUpsertPlayer(seed int64, name string, x, y float64, facing int) {
	jlandSupabasePost("/rest/v1/jukaland_players", map[string]any{
		"id":         name,
		"world_id":   seed,
		"x":          x,
		"y":          y,
		"facing":     facing,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}, "resolution=merge-duplicates,return=minimal")
}

func jlandSupabaseRemovePlayer(name string) {
	jlandSupabaseDelete("/rest/v1/jukaland_players?id=eq." + url.QueryEscape(name))
}
