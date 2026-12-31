package main

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	jlandSupabaseURL = "https://wvihmqnijggycwvficea.supabase.co"
	jlandSupabaseKey = "sb_publishable_e070JwxiNVGUt4gRCWmjuw_NqSDrTTG"
)

// jlandSupabaseBase is the REST root every request goes to. A variable so a
// test can point the client at a local fake (castGoRelayDial does the same for
// the relay).
var jlandSupabaseBase = jlandSupabaseURL

// jlandSupabaseEnabled is set by the connect worker and read by the post and
// delete workers, so it is atomic (one writer, several readers).
var jlandSupabaseEnabled atomic.Bool

// jlandSupabaseTrying keeps one connect worker in flight at a time, so a
// retry after a failed start does not stack up.
var jlandSupabaseTrying atomic.Bool

// jlandSharedWorldSeed is the id the shared world is created under when the
// community table has no world row yet. Everyone who connects lands here, so
// there is always one world to meet in.
const jlandSharedWorldSeed int64 = 1

// jlandCloudWorld is one row of jukaland_worlds: the seed and size of a world
// the community can share.
type jlandCloudWorld struct {
	ID int64 `json:"id"`
	W  int   `json:"w"`
	H  int   `json:"h"`
}

func jlandSupabaseConnect() {
	if jlandSupabaseEnabled.Load() || !jlandSupabaseTrying.CompareAndSwap(false, true) {
		return
	}
	// The game belongs to the main thread: read the world facts the worker
	// needs here, before the goroutine starts, so no worker touches
	// main-thread state (the world can be replaced while it runs).
	var (
		w, h int
	)
	if g := jlandRT.game; g != nil && g.World != nil {
		w, h = g.World.W, g.World.H
	}
	go func() {
		defer jlandSupabaseTrying.Store(false)
		client := &http.Client{Timeout: 6 * time.Second}
		req, err := http.NewRequest(http.MethodGet, jlandSupabaseBase+"/rest/v1/jukaland_worlds?select=id,w,h&order=id.asc&limit=1", nil)
		if err != nil {
			return
		}
		jlandSupabaseHeaders(req)
		resp, err := client.Do(req)
		if err != nil {
			logWarn("jukaland", "supabase connect failed: %v", err)
			return
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			logWarn("jukaland", "supabase connect status %d", resp.StatusCode)
			return
		}
		var worlds []jlandCloudWorld
		_ = json.Unmarshal(data, &worlds)
		world := jlandCloudWorld{ID: jlandSharedWorldSeed, W: jlandWorldW, H: jlandWorldH}
		if w >= 32 && h >= 24 && w <= 2048 && h <= 512 {
			world.W, world.H = w, h
		}
		if len(worlds) > 0 && worlds[0].ID != 0 &&
			worlds[0].W >= 32 && worlds[0].H >= 24 && worlds[0].W <= 2048 && worlds[0].H <= 512 {
			world = worlds[0]
		}
		jlandSupabaseEnabled.Store(true)
		logInfo("jukaland", "supabase connected")
		jlandSupabaseEnsureWorld(world.ID, world.W, world.H)
		jlandCloudFetchShared(world, true)
	}()
}

func jlandSupabaseHeaders(req *http.Request) {
	req.Header.Set("apikey", jlandSupabaseKey)
	req.Header.Set("Authorization", "Bearer "+jlandSupabaseKey)
	req.Header.Set("Content-Type", "application/json")
}

func jlandSupabasePost(path string, body any, prefer string) {
	if !jlandSupabaseEnabled.Load() {
		return
	}
	go func() {
		if !jlandSupabaseEnabled.Load() {
			return
		}
		b, err := json.Marshal(body)
		if err != nil {
			return
		}
		req, err := http.NewRequest("POST", jlandSupabaseBase+path, bytes.NewReader(b))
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
	if !jlandSupabaseEnabled.Load() {
		return
	}
	go func() {
		if !jlandSupabaseEnabled.Load() {
			return
		}
		req, err := http.NewRequest("DELETE", jlandSupabaseBase+path, nil)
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
	// on_conflict names the key merge-duplicates merges on: without it PostgREST
	// runs a plain insert, and a world that is already there answers 409 instead
	// of updating (JH-CW33PZ).
	jlandSupabasePost("/rest/v1/jukaland_worlds?on_conflict=id", map[string]any{
		"id": seed,
		"w":  w,
		"h":  h,
	}, "resolution=merge-duplicates,return=minimal")
}

func jlandSupabaseSaveTile(seed int64, x, y int, tile jlandTile) {
	if !jlandSupabaseEnabled.Load() {
		return
	}
	// The same on_conflict the world upsert needs: a tile saved twice is an
	// update, not a conflict (JH-CW33PZ).
	jlandSupabasePost("/rest/v1/jukaland_blocks?on_conflict=world_id,x,y", map[string]any{
		"world_id": seed,
		"x":        x,
		"y":        y,
		"tile":     int(tile),
	}, "resolution=merge-duplicates,return=minimal")
}

func jlandSupabaseUpsertPlayer(seed int64, name string, x, y float64, facing int) {
	if !jlandSupabaseEnabled.Load() {
		return
	}
	// on_conflict names the key merge-duplicates merges on: without it PostgREST
	// runs a plain insert, so a player the world already knows answered 409 on
	// every presence save — one every two seconds, for as long as the session
	// ran (JH-CW33PZ). The request below probed the live table's unique keys
	// with an empty body: id is the one that exists.
	jlandSupabasePost("/rest/v1/jukaland_players?on_conflict=id", map[string]any{
		"id":         name,
		"world_id":   seed,
		"x":          x,
		"y":          y,
		"facing":     facing,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}, "resolution=merge-duplicates,return=minimal")
}

func jlandSupabaseRemovePlayer(name string) {
	if !jlandSupabaseEnabled.Load() {
		return
	}
	jlandSupabaseDelete("/rest/v1/jukaland_players?id=eq." + url.QueryEscape(name))
}

// ── Seeing the other people in the world ──────────────────────────────────
//
// Every player upserts their position into jukaland_players every couple of
// seconds. Reading the same table back for this world is what lets people
// who are standing in the same world see each other, even without hosting a
// session; a row whose device has gone quiet drops out after the presence TTL.

// jlandCloudPresenceTTL is how long a player read from the community
// presence table stays in the world after their last update.
const jlandCloudPresenceTTL = 12 * time.Second

// jlandCloudRoster is the last player list read from the community presence
// table for the world on screen. A worker fills it; the main thread reads a
// copy.
var jlandCloudRoster struct {
	mu       sync.Mutex
	seed     int64
	fetching bool
	players  []jlandNetPlayer
	selfName string
	selfSeed int64
}

// jlandSupabaseFetchPlayers reads the other people standing in this world
// from the community presence table. Positions come off the network, so they
// are clamped to the world before anything draws them.
func jlandSupabaseFetchPlayers(seed int64, self string, w, h int) {
	if !jlandSupabaseEnabled.Load() {
		return
	}
	self = strings.TrimSpace(self)
	jlandCloudRoster.mu.Lock()
	if jlandCloudRoster.seed != seed {
		jlandCloudRoster.seed = seed
		jlandCloudRoster.players = nil
	}
	if jlandCloudRoster.fetching {
		jlandCloudRoster.mu.Unlock()
		return
	}
	jlandCloudRoster.fetching = true
	jlandCloudRoster.mu.Unlock()

	go func() {
		defer func() {
			jlandCloudRoster.mu.Lock()
			jlandCloudRoster.fetching = false
			jlandCloudRoster.mu.Unlock()
		}()
		if !jlandSupabaseEnabled.Load() {
			return
		}
		q := url.Values{}
		q.Set("world_id", "eq."+strconv.FormatInt(seed, 10))
		q.Set("select", "id,x,y,facing,updated_at")
		q.Set("order", "updated_at.desc")
		q.Set("limit", "100")
		req, err := http.NewRequest(http.MethodGet, jlandSupabaseBase+"/rest/v1/jukaland_players?"+q.Encode(), nil)
		if err != nil {
			return
		}
		jlandSupabaseHeaders(req)
		resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return
		}
		var rows []struct {
			ID        string  `json:"id"`
			X         float64 `json:"x"`
			Y         float64 `json:"y"`
			Facing    int     `json:"facing"`
			UpdatedAt string  `json:"updated_at"`
		}
		if err := json.Unmarshal(data, &rows); err != nil {
			return
		}
		// Compare the row timestamps with the server's clock (the Date
		// header) rather than this device's, so a handheld with a wrong
		// clock still sees everyone who is really there.
		now := time.Now()
		if date := resp.Header.Get("Date"); date != "" {
			if t, err := time.Parse(http.TimeFormat, date); err == nil {
				now = t
			}
		}
		fetchedAt := time.Now().UnixMilli()
		out := make([]jlandNetPlayer, 0, len(rows))
		for _, row := range rows {
			name := partyCleanLabel(strings.Join(strings.Fields(row.ID), " "), jlandChatNameLimit)
			if name == "" || (self != "" && strings.EqualFold(name, self)) {
				continue
			}
			if row.UpdatedAt != "" {
				if t, err := time.Parse(time.RFC3339Nano, row.UpdatedAt); err == nil && now.Sub(t) > jlandCloudPresenceTTL {
					continue
				}
			}
			facing := 0
			switch {
			case row.Facing < 0:
				facing = -1
			case row.Facing > 0:
				facing = 1
			}
			out = append(out, jlandNetPlayer{
				ID:     "cloud:" + name,
				Name:   name,
				X:      jlandNetCoord(row.X, float64(w)),
				Y:      jlandNetCoord(row.Y, float64(h+2)),
				Facing: facing,
				Seen:   fetchedAt,
			})
		}
		jlandCloudRoster.mu.Lock()
		if jlandCloudRoster.seed == seed {
			jlandCloudRoster.players = out
		}
		jlandCloudRoster.mu.Unlock()
	}()
}

// jlandCloudPlayers is a copy of the community players still fresh in this
// world.
func jlandCloudPlayers() []jlandNetPlayer {
	jlandCloudRoster.mu.Lock()
	defer jlandCloudRoster.mu.Unlock()
	if len(jlandCloudRoster.players) == 0 {
		return nil
	}
	now := time.Now().UnixMilli()
	ttl := jlandCloudPresenceTTL.Milliseconds()
	out := make([]jlandNetPlayer, 0, len(jlandCloudRoster.players))
	for _, p := range jlandCloudRoster.players {
		if p.Seen > 0 && now-p.Seen > ttl {
			continue
		}
		out = append(out, p)
	}
	return out
}

// jlandCloudClear forgets the community players for the world being left, so
// switching worlds never leaves a ghost from the old one behind.
func jlandCloudClear() {
	jlandCloudRoster.mu.Lock()
	jlandCloudRoster.players = nil
	jlandCloudRoster.mu.Unlock()
}

// jlandPresenceName is the name this device is known by in the community
// tables. It matches the session's device name, falling back to the chat
// display name when the user has not set one.
func jlandPresenceName(config *Config) string {
	if name := strings.TrimSpace(userName(config)); name != "" {
		return partyCleanLabel(strings.Join(strings.Fields(name), " "), jlandChatNameLimit)
	}
	return jlandDeviceName(config)
}

// jlandCloudSyncSelf uploads this player's position for the world on screen
// and reads the other players back. A changed name removes the old row so a
// renamed player never leaves a second copy of themselves behind.
func jlandCloudSyncSelf(config *Config, g *jlandGame) {
	if g == nil || g.World == nil || !jlandSupabaseEnabled.Load() {
		return
	}
	name := jlandPresenceName(config)
	jlandCloudRoster.mu.Lock()
	old := jlandCloudRoster.selfName
	jlandCloudRoster.selfName = name
	jlandCloudRoster.selfSeed = g.Seed
	jlandCloudRoster.mu.Unlock()
	if old != "" && old != name {
		jlandSupabaseRemovePlayer(old)
	}
	jlandSupabaseUpsertPlayer(g.Seed, name, g.P.X, g.P.Y, g.P.Facing)
	jlandSupabaseFetchPlayers(g.Seed, name, g.World.W, g.World.H)
}

// jlandCloudRemoveSelf takes this player out of the community presence table
// when they leave JukaLand.
func jlandCloudRemoveSelf() {
	jlandCloudRoster.mu.Lock()
	name := jlandCloudRoster.selfName
	jlandCloudRoster.mu.Unlock()
	if name == "" {
		name = jlandPresenceName(appConfig)
	}
	if name != "" {
		jlandSupabaseRemovePlayer(name)
	}
}

// ── The shared world ──────────────────────────────────────────────────────
//
// The first row of jukaland_worlds names the world everyone shares. Its
// blocks live in jukaland_blocks under that world id, and its players live in
// jukaland_players, so a player who opens JukaLand lands in the same place as
// everyone else and sees the same builds and the same people.

// jlandCloudBlock is one block change read from jukaland_blocks.
type jlandCloudBlock struct {
	X, Y      int
	Tile      int
	UpdatedAt time.Time
}

// jlandCloudSync is the shared world and its block edits as last read from
// the community tables. A worker fills it; the main thread applies it.
var jlandCloudSync struct {
	mu          sync.Mutex
	world       jlandCloudWorld
	haveWorld   bool
	fullLoaded  bool
	blocks      []jlandCloudBlock
	cursor      time.Time
	haveCursor  bool
	fetching    bool
	fetchBlocks bool
}

// jlandCloudFetchShared reads the shared world's block changes. full loads
// every block (the first time the world is opened); otherwise only rows newer
// than the last cursor are fetched.
func jlandCloudFetchShared(world jlandCloudWorld, full bool) {
	if !jlandSupabaseEnabled.Load() || world.ID == 0 {
		return
	}
	jlandCloudSync.mu.Lock()
	if jlandCloudSync.fetching {
		jlandCloudSync.mu.Unlock()
		return
	}
	if full || jlandCloudSync.world.ID != world.ID {
		jlandCloudSync.cursor = time.Time{}
		jlandCloudSync.haveCursor = false
		jlandCloudSync.fullLoaded = false
	}
	jlandCloudSync.world = world
	jlandCloudSync.haveWorld = true
	jlandCloudSync.fetching = true
	cursor, haveCursor := jlandCloudSync.cursor, jlandCloudSync.haveCursor
	jlandCloudSync.mu.Unlock()

	go func() {
		defer func() {
			jlandCloudSync.mu.Lock()
			jlandCloudSync.fetching = false
			jlandCloudSync.mu.Unlock()
		}()
		client := &http.Client{Timeout: 8 * time.Second}
		blocks := make([]jlandCloudBlock, 0)
		filter := cursor
		if !haveCursor || full {
			filter = time.Time{}
		}
		maxAt := filter
		dateHdr := ""
		for page := 0; page < 100; page++ {
			q := url.Values{}
			q.Set("world_id", "eq."+strconv.FormatInt(world.ID, 10))
			q.Set("select", "x,y,tile,updated_at")
			q.Set("order", "updated_at.asc")
			q.Set("limit", "1000")
			q.Set("offset", strconv.Itoa(page*1000))
			if !filter.IsZero() {
				q.Set("updated_at", "gt."+filter.UTC().Format(time.RFC3339Nano))
			}
			req, err := http.NewRequest(http.MethodGet, jlandSupabaseBase+"/rest/v1/jukaland_blocks?"+q.Encode(), nil)
			if err != nil {
				return
			}
			jlandSupabaseHeaders(req)
			resp, err := client.Do(req)
			if err != nil {
				return
			}
			dateHdr = resp.Header.Get("Date")
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return
			}
			var rows []struct {
				X         int    `json:"x"`
				Y         int    `json:"y"`
				Tile      int    `json:"tile"`
				UpdatedAt string `json:"updated_at"`
			}
			if err := json.Unmarshal(data, &rows); err != nil {
				return
			}
			for _, r := range rows {
				at := time.Time{}
				if r.UpdatedAt != "" {
					if t, err := time.Parse(time.RFC3339Nano, r.UpdatedAt); err == nil {
						at = t
					}
				}
				if at.After(maxAt) {
					maxAt = at
				}
				blocks = append(blocks, jlandCloudBlock{X: r.X, Y: r.Y, Tile: r.Tile, UpdatedAt: at})
			}
			if len(rows) < 1000 {
				break
			}
		}
		if maxAt.IsZero() {
			if dateHdr != "" {
				if t, err := time.Parse(http.TimeFormat, dateHdr); err == nil {
					maxAt = t
				}
			}
			if maxAt.IsZero() {
				maxAt = time.Now().UTC()
			}
		}
		jlandCloudSync.mu.Lock()
		if jlandCloudSync.world.ID == world.ID {
			if full {
				jlandCloudSync.blocks = blocks
				jlandCloudSync.fullLoaded = true
			} else if len(blocks) > 0 {
				jlandCloudSync.blocks = append(jlandCloudSync.blocks, blocks...)
			}
			jlandCloudSync.cursor = maxAt
			jlandCloudSync.haveCursor = true
		}
		jlandCloudSync.mu.Unlock()
	}()
}

// jlandCloudSharedActive reports whether the community shared world has been
// found and is being kept in sync.
func jlandCloudSharedActive() bool {
	if !jlandSupabaseEnabled.Load() {
		return false
	}
	jlandCloudSync.mu.Lock()
	defer jlandCloudSync.mu.Unlock()
	return jlandCloudSync.haveWorld && jlandCloudSync.world.ID != 0
}

// jlandCloudSyncTick asks for new block edits from the shared world, at most
// once every few seconds. A full load that failed is tried again here, so a
// momentary network drop does not leave this device out of the world. Main
// thread.
func jlandCloudSyncTick(g *jlandGame) {
	if !jlandSupabaseEnabled.Load() || jlandNet.active() {
		return
	}
	jlandCloudSync.mu.Lock()
	world, have := jlandCloudSync.world, jlandCloudSync.haveWorld
	fetching, fullLoaded := jlandCloudSync.fetching, jlandCloudSync.fullLoaded
	jlandCloudSync.mu.Unlock()
	if !have || fetching {
		return
	}
	if !fullLoaded {
		jlandCloudFetchShared(world, true)
		return
	}
	if g == nil || g.World == nil || g.Seed != world.ID || g.World.W != world.W || g.World.H != world.H {
		return
	}
	jlandCloudFetchShared(world, false)
}

// jlandCloudTile turns a tile from the network into one this world can hold.
// Air is a valid edit (a broken block); bedrock is never taken.
func jlandCloudTile(t int) (jlandTile, bool) {
	if t <= int(jlandAir) {
		return jlandAir, true
	}
	return jlandNetTile(t)
}

// jlandSharedClock puts every player in the shared world on the same part of
// the day and night cycle.
func jlandSharedClock() float64 {
	if jlandDayLength <= 0 {
		return 0
	}
	c := math.Mod(float64(time.Now().UnixNano())/1e9, jlandDayLength)
	if c < 0 {
		c += jlandDayLength
	}
	return c
}

// jlandCloudNewGame builds the shared world from its seed and applies the
// block edits that came with it.
func jlandCloudNewGame(world jlandCloudWorld, blocks []jlandCloudBlock) *jlandGame {
	if world.ID == 0 || world.W < 32 || world.H < 24 || world.W > 2048 || world.H > 512 {
		return nil
	}
	w := jlandGenerate(world.ID, world.W, world.H)
	if w == nil {
		return nil
	}
	tiles := make([]byte, len(w.Tiles))
	for i, t := range w.Tiles {
		tiles[i] = byte(t)
	}
	surface := make([]byte, len(w.Surface))
	for i, v := range w.Surface {
		surface[i] = byte(v)
	}
	state := &JukaLandState{
		Version: jlandSaveVersion,
		Seed:    world.ID,
		W:       world.W,
		H:       world.H,
		Tiles:   tiles,
		Surface: surface,
		Clock:   jlandSharedClock(),
		Health:  jlandMaxHearts,
	}
	g := jlandFromState(state)
	if g == nil {
		return nil
	}
	for _, b := range blocks {
		if b.X < 0 || b.Y < 0 || b.X >= g.World.W || b.Y >= g.World.H {
			continue
		}
		t, ok := jlandCloudTile(b.Tile)
		if !ok {
			continue
		}
		g.World.set(b.X, b.Y, t)
	}
	g.dirty = true
	return g
}

// jlandCloudApply hands the main loop what the community tables have for the
// shared world: it switches the player into that world the first time, and
// folds in block edits from other players after that.
func jlandCloudApply(g *jlandGame, config *Config) *jlandGame {
	if !jlandSupabaseEnabled.Load() {
		return g
	}
	jlandCloudSync.mu.Lock()
	world := jlandCloudSync.world
	haveWorld := jlandCloudSync.haveWorld
	fullLoaded := jlandCloudSync.fullLoaded
	blocks := jlandCloudSync.blocks
	jlandCloudSync.blocks = nil
	jlandCloudSync.mu.Unlock()
	if !haveWorld {
		return g
	}
	if !fullLoaded {
		// Wait for the first complete read of the shared world before
		// switching to it or folding edits in.
		if len(blocks) > 0 {
			jlandCloudSync.mu.Lock()
			jlandCloudSync.blocks = append(blocks, jlandCloudSync.blocks...)
			jlandCloudSync.mu.Unlock()
		}
		return g
	}
	if jlandNet.active() {
		// A session owns the world while it is up; keep what came in and
		// apply it after the session ends.
		jlandCloudSync.mu.Lock()
		if len(blocks) > 0 {
			jlandCloudSync.blocks = append(blocks, jlandCloudSync.blocks...)
		}
		jlandCloudSync.mu.Unlock()
		return g
	}
	needSwitch := haveWorld && (g == nil || g.World == nil || g.Seed != world.ID ||
		g.World.W != world.W || g.World.H != world.H)
	if needSwitch {
		next := jlandCloudNewGame(world, blocks)
		if next == nil {
			jlandCloudSync.mu.Lock()
			jlandCloudSync.blocks = append(blocks, jlandCloudSync.blocks...)
			jlandCloudSync.mu.Unlock()
			return g
		}
		if g != nil && g.World != nil {
			jlandArchiveCurrent(config)
		}
		wasPaused := jlandRT.paused
		jlandNetInstallWorld(next)
		jlandRT.paused = wasPaused
		jlandCloudClear()
		jlandCloudRoster.mu.Lock()
		jlandCloudRoster.selfSeed = world.ID
		jlandCloudRoster.mu.Unlock()
		jlandRT.lastPlayerSync = 0
		jlandRT.lastCloudSync = 0
		next.dirty = true
		jlandPersist(config)
		ShowToast("Joined the shared JukaLand world", ToastKindInfo)
		return next
	}
	if g == nil || g.World == nil {
		return g
	}
	// Everyone in the shared world sees the same day and night.
	g.Clock = jlandSharedClock()
	changed := false
	for _, b := range blocks {
		if b.X < 0 || b.Y < 0 || b.X >= g.World.W || b.Y >= g.World.H {
			continue
		}
		t, ok := jlandCloudTile(b.Tile)
		if !ok {
			continue
		}
		if g.World.at(b.X, b.Y) == t {
			continue
		}
		g.World.set(b.X, b.Y, t)
		changed = true
	}
	if changed {
		g.dirty = true
	}
	return g
}
