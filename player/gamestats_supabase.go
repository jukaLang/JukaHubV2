package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

const (
	gameStatsSupabaseURL = "https://wvihmqnijggycwvficea.supabase.co"
	gameStatsSupabaseKey = "sb_publishable_e070JwxiNVGUt4gRCWmjuw_NqSDrTTG"
)

// gameStatsSupabaseBase is the URL the requests go to; tests point it at a
// local server.
var gameStatsSupabaseBase = gameStatsSupabaseURL

// gameStatsSupabaseEnabled is set by the connect worker and read by the post
// workers, so it is atomic. The review sync (game_reviews.go) sets it too when
// a request reaches Supabase.
var gameStatsSupabaseEnabled atomic.Bool

func gameStatsSupabaseConnect() {
	go func() {
		req, err := http.NewRequest("GET", gameStatsSupabaseBase+"/rest/v1/game_stats?select=game&limit=1", nil)
		if err != nil {
			return
		}
		gameStatsSupabaseHeaders(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logWarn("gamestats", "supabase connect failed: %v", err)
			return
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			gameStatsSupabaseEnabled.Store(true)
			logInfo("gamestats", "supabase connected")
		} else {
			logWarn("gamestats", "supabase connect status %d", resp.StatusCode)
		}
	}()
}

func gameStatsSupabaseHeaders(req *http.Request) {
	req.Header.Set("apikey", gameStatsSupabaseKey)
	req.Header.Set("Authorization", "Bearer "+gameStatsSupabaseKey)
	req.Header.Set("Content-Type", "application/json")
}

func gameStatsSupabasePost(path string, body any, prefer string) {
	go func() {
		if !gameStatsSupabaseEnabled.Load() {
			return
		}
		b, err := json.Marshal(body)
		if err != nil {
			return
		}
		req, err := http.NewRequest("POST", gameStatsSupabaseBase+path, bytes.NewReader(b))
		if err != nil {
			return
		}
		gameStatsSupabaseHeaders(req)
		if prefer != "" {
			req.Header.Set("Prefer", prefer)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logWarn("gamestats", "supabase post %s failed: %v", path, err)
			return
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		if resp.StatusCode >= 400 {
			logWarn("gamestats", "supabase post %s status %d", path, resp.StatusCode)
		}
	}()
}

func gameStatsSupabasePatch(path string, body any) {
	go func() {
		if !gameStatsSupabaseEnabled.Load() {
			return
		}
		b, err := json.Marshal(body)
		if err != nil {
			return
		}
		req, err := http.NewRequest("PATCH", gameStatsSupabaseBase+path, bytes.NewReader(b))
		if err != nil {
			return
		}
		gameStatsSupabaseHeaders(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logWarn("gamestats", "supabase patch %s failed: %v", path, err)
			return
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		if resp.StatusCode >= 400 {
			logWarn("gamestats", "supabase patch %s status %d", path, resp.StatusCode)
		}
	}()
}

// gameStatsRecordPlay increments the play count for a game on Supabase.
func gameStatsRecordPlay(game string) {
	if game == "" {
		return
	}
	gameStatsSupabasePost("/rest/v1/game_stats", map[string]any{
		"game":      game,
		"plays":     1,
		"last_play": time.Now().UTC().Format(time.RFC3339),
	}, "resolution=merge-duplicates,return=minimal")
}

// gameStatsUpsert stores a rating, description, and device compatibility note.
func gameStatsUpsert(game, description string, rating int, deviceCompat string) {
	if game == "" {
		return
	}
	gameStatsSupabasePost("/rest/v1/game_stats", map[string]any{
		"game":          game,
		"description":   description,
		"rating":        rating,
		"device_compat": deviceCompat,
		"updated_at":    time.Now().UTC().Format(time.RFC3339),
	}, "resolution=merge-duplicates,return=minimal")
}
