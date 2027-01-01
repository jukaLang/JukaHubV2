package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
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

// jlandCloudChatRestBroken remembers that jukaland_chat is not there (the
// live project answers PGRST205 for it), so chat does not post to a missing
// table on every line; the live relay carries the conversation meanwhile.
var jlandCloudChatRestBroken atomic.Bool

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
		jlandCloudChatRestBroken.Store(false)
		logInfo("jukaland", "supabase connected")
		jlandSupabaseEnsureWorld(world.ID, world.W, world.H)
		jlandCloudFlushPending()
		jlandCloudFetchShared(world, true)
	}()
}

func jlandSupabaseHeaders(req *http.Request) {
	req.Header.Set("apikey", jlandSupabaseKey)
	req.Header.Set("Authorization", "Bearer "+jlandSupabaseKey)
	req.Header.Set("Content-Type", "application/json")
}

func jlandSupabasePost(path string, body any, prefer string) {
	jlandSupabasePostStatus(path, body, prefer, nil)
}

// jlandSupabasePostStatus is jlandSupabasePost with a status hook: onStatus
// sees the answer's status and reports whether it handled a 4xx quietly.
func jlandSupabasePostStatus(path string, body any, prefer string, onStatus func(status int) bool) {
	if !jlandSupabaseEnabled.Load() {
		return
	}
	b, err := json.Marshal(body)
	if err != nil {
		return
	}
	go func() {
		client := &http.Client{Timeout: 6 * time.Second}
		// Every upsert is merge-duplicates, so a retry after a network drop or
		// a server error cannot double-apply a change.
		for attempt := 0; attempt < 3; attempt++ {
			if !jlandSupabaseEnabled.Load() {
				return
			}
			if attempt > 0 {
				time.Sleep(time.Duration(attempt*attempt) * 300 * time.Millisecond)
			}
			req, err := http.NewRequest("POST", jlandSupabaseBase+path, bytes.NewReader(b))
			if err != nil {
				return
			}
			jlandSupabaseHeaders(req)
			if prefer != "" {
				req.Header.Set("Prefer", prefer)
			}
			resp, err := client.Do(req)
			if err != nil {
				logWarn("jukaland", "supabase post %s failed: %v", path, err)
				continue
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			status := resp.StatusCode
			quiet := false
			if onStatus != nil {
				quiet = onStatus(status)
			}
			if status >= 500 {
				logWarn("jukaland", "supabase post %s status %d", path, status)
				continue
			}
			if status >= 400 && !quiet {
				logWarn("jukaland", "supabase post %s status %d", path, status)
			}
			return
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
		jlandCloudQueueTile(seed, x, y, tile)
		return
	}
	jlandRealtimeSendEdit(seed, x, y, tile)
	// The same on_conflict the world upsert needs: a tile saved twice is an
	// update, not a conflict (JH-CW33PZ). updated_at goes with the row so a
	// cell edited a second time reads as newer than the cursor other devices
	// poll with; the server's trigger sets it from the server clock when that
	// is installed.
	jlandSupabasePost("/rest/v1/jukaland_blocks?on_conflict=world_id,x,y", map[string]any{
		"world_id":   seed,
		"x":          x,
		"y":          y,
		"tile":       int(tile),
		"updated_at": time.Now().UTC().Format(time.RFC3339Nano),
	}, "resolution=merge-duplicates,return=minimal")
}

// jlandPendingTile is one cell edited while the community service could not
// be reached.
type jlandPendingTile struct {
	World int64
	X, Y  int
}

// jlandCloudPendingLimit is how many offline edits are kept: the oldest are
// dropped first, so a long offline session keeps its newest builds.
const jlandCloudPendingLimit = 4096

// jlandCloudPending holds block edits made offline in the shared world. The
// connect worker uploads them once the service is back, so a short drop does
// not leave this device's builds out of everyone else's world. order records
// when each cell first went into the queue, oldest first, for eviction.
var jlandCloudPending struct {
	mu    sync.Mutex
	tiles map[jlandPendingTile]jlandTile
	order []jlandPendingTile
}

// jlandCloudQueueTile keeps an offline edit when it belongs to the shared
// world. A local world's edits are not uploaded.
func jlandCloudQueueTile(seed int64, x, y int, tile jlandTile) {
	jlandCloudSync.mu.Lock()
	shared := jlandCloudSync.haveWorld && jlandCloudSync.world.ID == seed
	jlandCloudSync.mu.Unlock()
	if !shared {
		return
	}
	key := jlandPendingTile{World: seed, X: x, Y: y}
	jlandCloudPending.mu.Lock()
	if jlandCloudPending.tiles == nil {
		jlandCloudPending.tiles = make(map[jlandPendingTile]jlandTile)
	}
	if _, seen := jlandCloudPending.tiles[key]; seen {
		// The cell is already queued: keep its place and store the newer value.
		jlandCloudPending.tiles[key] = tile
		jlandCloudPending.mu.Unlock()
		return
	}
	// Full: drop the oldest edits one by one until there is room.
	for len(jlandCloudPending.order) >= jlandCloudPendingLimit {
		oldest := jlandCloudPending.order[0]
		jlandCloudPending.order = jlandCloudPending.order[1:]
		delete(jlandCloudPending.tiles, oldest)
	}
	jlandCloudPending.tiles[key] = tile
	jlandCloudPending.order = append(jlandCloudPending.order, key)
	jlandCloudPending.mu.Unlock()
}

// jlandCloudFlushPending uploads the edits queued while offline.
func jlandCloudFlushPending() {
	jlandCloudPending.mu.Lock()
	tiles := jlandCloudPending.tiles
	jlandCloudPending.tiles = nil
	jlandCloudPending.order = nil
	jlandCloudPending.mu.Unlock()
	for k, t := range tiles {
		jlandSupabasePost("/rest/v1/jukaland_blocks?on_conflict=world_id,x,y", map[string]any{
			"world_id":   k.World,
			"x":          k.X,
			"y":          k.Y,
			"tile":       int(t),
			"updated_at": time.Now().UTC().Format(time.RFC3339Nano),
		}, "resolution=merge-duplicates,return=minimal")
	}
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
	ready    bool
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
		jlandCloudRoster.ready = false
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
			jlandCloudRoster.ready = true
		}
		jlandCloudRoster.mu.Unlock()
	}()
}

// jlandCloudPlayerScratch is the slice jlandCloudPlayers fills, reused so the
// three read-per-frame callers do not allocate. Its contents are valid until
// the next call; otherPlayers copies from it at once.
var jlandCloudPlayerScratch []jlandNetPlayer
var jlandCloudSeenScratch = make(map[string]bool, 16)

// jlandCloudPlayers is a copy of the other players in this world: the live
// channel's roster while its presence is up, and the REST table's fresh rows
// as the fallback when the socket is still opening or reconnecting.
func jlandCloudPlayers() []jlandNetPlayer {
	now := time.Now().UnixMilli()
	clear(jlandCloudSeenScratch)
	seen := jlandCloudSeenScratch
	out := jlandCloudPlayerScratch[:0]
	ownKey := ""
	jlandRealtime.mu.Lock()
	ownKey = jlandRealtime.key
	rtReady := jlandRealtime.ready
	for _, p := range jlandRealtime.roster {
		if p.Key == "" || (ownKey != "" && p.Key == ownKey) {
			continue
		}
		key := strings.ToLower(p.Name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, jlandNetPlayer{
			ID:     "cloud:" + p.Name,
			Name:   p.Name,
			X:      p.X,
			Y:      p.Y,
			Facing: p.Facing,
			Seen:   now,
		})
	}
	jlandRealtime.mu.Unlock()
	if !rtReady {
		// The live roster is authoritative while it is up: a player who left
		// the channel is gone at once, not kept alive by their last REST row.
		// Without it, fall back to the REST table's fresh rows.
		jlandCloudRoster.mu.Lock()
		self := strings.ToLower(strings.TrimSpace(jlandCloudRoster.selfName))
		ttl := jlandCloudPresenceTTL.Milliseconds()
		for _, p := range jlandCloudRoster.players {
			if p.Seen > 0 && now-p.Seen > ttl {
				continue
			}
			key := strings.ToLower(p.Name)
			if key == "" || key == self || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, p)
		}
		jlandCloudRoster.mu.Unlock()
	}
	jlandCloudPlayerScratch = out
	return out
}

// jlandCloudClear forgets the community players for the world being left, so
// switching worlds never leaves a ghost from the old one behind. The shared
// world's chat is read again when the world is opened again.
func jlandCloudClear() {
	jlandRealtimeStop()
	jlandCloudRoster.mu.Lock()
	jlandCloudRoster.seed = 0
	jlandCloudRoster.ready = false
	jlandCloudRoster.players = nil
	jlandCloudRoster.mu.Unlock()
	jlandCloudPresenceReset()
	jlandCloudChatClear()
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
	jlandCloudFetchChat(g.Seed)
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
				// gte, not gt: a row written in the same tick as the cursor
				// would otherwise be skipped forever. Re-reading the boundary
				// row is harmless because applying a tile twice is a no-op.
				q.Set("updated_at", "gte."+filter.UTC().Format(time.RFC3339Nano))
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

// ── Shared-world chat ─────────────────────────────────────────────────────
//
// The shared world also has one conversation, kept in jukaland_chat under the
// world id. Someone standing in the shared world without a session can still
// talk to everyone else in it: their line goes to the table and every device
// in the world reads it back with the blocks and players.

const (
	jlandCloudChatMax   = 120
	jlandCloudChatFirst = 20
	jlandCloudChatPoll  = 100
)

// jlandCloudChatMsg is one message in the shared world's chat. A line this
// device just sent, a line from the live channel, or a world notice has ID 0
// until the poll replaces a stored copy with its real row.
type jlandCloudChatMsg struct {
	ID      int64
	Name    string
	Text    string
	At      time.Time
	Notice  bool
	Bubbled bool
}

// jlandCloudChat is the shared world's chat as last read from jukaland_chat
// and the live channel. A worker fills the REST side; the main thread reads a
// copy and folds in what the live channel carried.
var jlandCloudChat struct {
	mu         sync.Mutex
	world      int64
	lines      []jlandCloudChatMsg
	cursor     int64
	haveCursor bool
	fetching   bool
}

// jlandCloudChatResetLocked clears the conversation when the world changes.
func jlandCloudChatResetLocked(world int64) {
	if jlandCloudChat.world == world {
		return
	}
	jlandCloudChat.world = world
	jlandCloudChat.lines = nil
	jlandCloudChat.cursor = 0
	jlandCloudChat.haveCursor = false
}

// jlandCloudWorldID is the id of the shared world this device is in, or 0.
func jlandCloudWorldID() int64 {
	jlandCloudSync.mu.Lock()
	defer jlandCloudSync.mu.Unlock()
	if !jlandCloudSync.haveWorld {
		return 0
	}
	return jlandCloudSync.world.ID
}

// jlandCloudChatClear forgets the shared world's chat for the world being left.
func jlandCloudChatClear() {
	jlandCloudChat.mu.Lock()
	jlandCloudChat.world = 0
	jlandCloudChat.lines = nil
	jlandCloudChat.cursor = 0
	jlandCloudChat.haveCursor = false
	jlandCloudChat.mu.Unlock()
}

// jlandCloudChatLines is a copy of the shared world's chat, oldest first.
func jlandCloudChatLines() []jlandCloudChatMsg {
	jlandCloudChat.mu.Lock()
	defer jlandCloudChat.mu.Unlock()
	if len(jlandCloudChat.lines) == 0 {
		return nil
	}
	return append([]jlandCloudChatMsg(nil), jlandCloudChat.lines...)
}

// jlandCloudChatCount is how many lines the shared world's chat holds.
func jlandCloudChatCount() int {
	jlandCloudChat.mu.Lock()
	defer jlandCloudChat.mu.Unlock()
	return len(jlandCloudChat.lines)
}

// jlandCloudFetchChat reads the shared world's chat. The first read takes the
// newest lines so a player lands in the recent conversation; later reads take
// only rows newer than the last id seen.
func jlandCloudFetchChat(world int64) {
	if !jlandSupabaseEnabled.Load() || world == 0 {
		return
	}
	jlandCloudChat.mu.Lock()
	if jlandCloudChat.fetching {
		jlandCloudChat.mu.Unlock()
		return
	}
	jlandCloudChatResetLocked(world)
	first := !jlandCloudChat.haveCursor
	cursor := jlandCloudChat.cursor
	jlandCloudChat.fetching = true
	jlandCloudChat.mu.Unlock()

	go func() {
		defer func() {
			jlandCloudChat.mu.Lock()
			jlandCloudChat.fetching = false
			jlandCloudChat.mu.Unlock()
		}()
		if !jlandSupabaseEnabled.Load() {
			return
		}
		q := url.Values{}
		q.Set("world_id", "eq."+strconv.FormatInt(world, 10))
		q.Set("select", "id,name,text,created_at")
		if first {
			q.Set("order", "id.desc")
			q.Set("limit", strconv.Itoa(jlandCloudChatFirst))
		} else {
			q.Set("id", "gt."+strconv.FormatInt(cursor, 10))
			q.Set("order", "id.asc")
			q.Set("limit", strconv.Itoa(jlandCloudChatPoll))
		}
		req, err := http.NewRequest(http.MethodGet, jlandSupabaseBase+"/rest/v1/jukaland_chat?"+q.Encode(), nil)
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
			ID        int64  `json:"id"`
			Name      string `json:"name"`
			Text      string `json:"text"`
			CreatedAt string `json:"created_at"`
		}
		if err := json.Unmarshal(data, &rows); err != nil {
			return
		}
		incoming := make([]jlandCloudChatMsg, 0, len(rows))
		for _, r := range rows {
			name := partyCleanLabel(strings.Join(strings.Fields(r.Name), " "), jlandChatNameLimit)
			text := partyCleanLabel(strings.Join(strings.Fields(r.Text), " "), jlandNetChatLimit)
			if name == "" || text == "" {
				continue
			}
			at := time.Now()
			if r.CreatedAt != "" {
				if t, err := time.Parse(time.RFC3339Nano, r.CreatedAt); err == nil {
					at = t
				}
			}
			incoming = append(incoming, jlandCloudChatMsg{ID: r.ID, Name: name, Text: text, At: at, Bubbled: first})
		}
		if first {
			// The query came newest first; the feed reads oldest first.
			for i, j := 0, len(incoming)-1; i < j; i, j = i+1, j-1 {
				incoming[i], incoming[j] = incoming[j], incoming[i]
			}
		}
		jlandCloudChat.mu.Lock()
		if jlandCloudChat.world == world {
			lines := jlandCloudChat.lines
			for _, m := range incoming {
				replaced := false
				// A line this device sent or the live channel already showed
				// is on screen; the stored copy takes its place instead of
				// repeating it.
				for i := len(lines) - 1; i >= 0 && i >= len(lines)-8; i-- {
					p := lines[i]
					if p.Notice || p.ID != 0 || p.Name != m.Name || p.Text != m.Text {
						continue
					}
					d := p.At.Sub(m.At)
					if d < 0 {
						d = -d
					}
					if d < 20*time.Second {
						m.Bubbled = p.Bubbled
						lines[i] = m
						replaced = true
						break
					}
				}
				if replaced || m.ID <= jlandCloudChat.cursor {
					continue
				}
				lines = append(lines, m)
			}
			if len(lines) > jlandCloudChatMax {
				lines = append([]jlandCloudChatMsg(nil), lines[len(lines)-jlandCloudChatMax:]...)
			}
			jlandCloudChat.lines = lines
			for _, m := range incoming {
				if m.ID > jlandCloudChat.cursor {
					jlandCloudChat.cursor = m.ID
				}
			}
			jlandCloudChat.haveCursor = true
		}
		jlandCloudChat.mu.Unlock()
	}()
}

// jlandCloudChatPost stores a chat line in jukaland_chat when the table is
// there. The live project does not have that table yet (it answers 404), so a
// 404 or 400 is remembered and later lines go only over the live channel
// instead of posting to a missing table every time.
func jlandCloudChatPost(body map[string]any) {
	if jlandCloudChatRestBroken.Load() {
		return
	}
	jlandSupabasePostStatus("/rest/v1/jukaland_chat", body, "return=minimal", func(status int) bool {
		if status == http.StatusNotFound || status == http.StatusBadRequest {
			if jlandCloudChatRestBroken.CompareAndSwap(false, true) {
				logInfo("jukaland", "shared chat table is unavailable; chat uses the live relay")
			}
			return true
		}
		return false
	})
}

// jlandCloudSay sends a line to the shared world's chat. The line shows at
// once and the live channel carries it to everyone else; the poll folds in a
// stored copy when the table has one, so the sender never waits on the network
// to see what they said. Main thread.
func jlandCloudSay(text string) error {
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if text == "" {
		return errors.New("type a message first")
	}
	if !jlandSupabaseEnabled.Load() {
		return errors.New("the shared world is not connected")
	}
	world := jlandCloudWorldID()
	name := jlandPresenceName(appConfig)
	if world == 0 || name == "" {
		return errors.New("the shared world is not connected")
	}
	jlandCloudChat.mu.Lock()
	jlandCloudChatResetLocked(world)
	jlandCloudChat.lines = append(jlandCloudChat.lines, jlandCloudChatMsg{Name: name, Text: text, At: time.Now(), Bubbled: true})
	if len(jlandCloudChat.lines) > jlandCloudChatMax {
		jlandCloudChat.lines = append([]jlandCloudChatMsg(nil), jlandCloudChat.lines[len(jlandCloudChat.lines)-jlandCloudChatMax:]...)
	}
	jlandCloudChat.mu.Unlock()
	jlandNetShowBubble("", name, text)
	jlandRealtimeSendChat(name, text)
	jlandCloudChatPost(map[string]any{
		"world_id": world,
		"name":     name,
		"text":     text,
	})
	return nil
}

// jlandCloudAppendChat folds a line that arrived on the live channel into the
// shared world's chat. Main thread.
func jlandCloudAppendChat(name, text string) {
	world := jlandCloudWorldID()
	if world == 0 {
		return
	}
	name = partyCleanLabel(strings.Join(strings.Fields(name), " "), jlandChatNameLimit)
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if name == "" || text == "" {
		return
	}
	now := time.Now()
	jlandCloudChat.mu.Lock()
	jlandCloudChatResetLocked(world)
	dup := false
	// The REST poll may already have shown this line (with a stored row id);
	// do not repeat it when the live copy arrives a moment later.
	for i := len(jlandCloudChat.lines) - 1; i >= 0 && i >= len(jlandCloudChat.lines)-8; i-- {
		p := jlandCloudChat.lines[i]
		if p.Notice || p.ID == 0 || p.Name != name || p.Text != text {
			continue
		}
		d := p.At.Sub(now)
		if d < 0 {
			d = -d
		}
		if d < 5*time.Second {
			dup = true
			break
		}
	}
	if !dup {
		jlandCloudChat.lines = append(jlandCloudChat.lines, jlandCloudChatMsg{Name: name, Text: text, At: now})
		if len(jlandCloudChat.lines) > jlandCloudChatMax {
			jlandCloudChat.lines = append([]jlandCloudChatMsg(nil), jlandCloudChat.lines[len(jlandCloudChat.lines)-jlandCloudChatMax:]...)
		}
	}
	jlandCloudChat.mu.Unlock()
}

// jlandCloudNotice adds the world's own news (the player count on joining,
// someone arriving or leaving) to the shared chat. Main thread.
func jlandCloudNotice(text string) {
	world := jlandCloudWorldID()
	if world == 0 {
		return
	}
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if text == "" {
		return
	}
	jlandCloudChat.mu.Lock()
	jlandCloudChatResetLocked(world)
	jlandCloudChat.lines = append(jlandCloudChat.lines, jlandCloudChatMsg{Name: "World", Text: text, At: time.Now(), Notice: true, Bubbled: true})
	if len(jlandCloudChat.lines) > jlandCloudChatMax {
		jlandCloudChat.lines = append([]jlandCloudChatMsg(nil), jlandCloudChat.lines[len(jlandCloudChat.lines)-jlandCloudChatMax:]...)
	}
	jlandCloudChat.mu.Unlock()
}

// jlandCloudChatHasOwnLine reports whether the shared chat already holds a
// line from this device, so the chat log does not show the Discord copy too.
func jlandCloudChatHasOwnLine(lines []jlandCloudChatMsg) bool {
	own := strings.ToLower(strings.TrimSpace(jlandPresenceName(appConfig)))
	sender := strings.ToLower(strings.TrimSpace(jlandChatSender()))
	for _, m := range lines {
		if m.Notice {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(m.Name))
		if name != "" && (name == own || name == sender) {
			return true
		}
	}
	return false
}

// jlandCloudChatBubbleTick puts a bubble above each character who said
// something new in the shared world's chat. Main thread.
func jlandCloudChatBubbleTick() {
	if !jlandCloudSharedActive() {
		return
	}
	own := strings.ToLower(strings.TrimSpace(jlandPresenceName(appConfig)))
	jlandCloudChat.mu.Lock()
	var fresh []jlandCloudChatMsg
	for i := range jlandCloudChat.lines {
		m := &jlandCloudChat.lines[i]
		if m.Bubbled {
			continue
		}
		m.Bubbled = true
		if m.Notice {
			continue
		}
		fresh = append(fresh, *m)
	}
	jlandCloudChat.mu.Unlock()
	for _, m := range fresh {
		if own != "" && strings.ToLower(m.Name) == own {
			continue
		}
		jlandNetShowBubble("", m.Name, m.Text)
	}
}

// ── Shared-world presence ─────────────────────────────────────────────────
//
// The live channel's roster says who is standing in the world right now. The
// main thread compares it with the last roster to name arrivals and departures
// in chat and, the first time, how many people are already there.

var jlandCloudPresence struct {
	world  int64
	set    bool
	rtSeen bool
	who    map[string]string
}

func jlandCloudPresenceReset() {
	jlandCloudPresence.world = 0
	jlandCloudPresence.set = false
	jlandCloudPresence.rtSeen = false
	jlandCloudPresence.who = nil
}

func jlandCloudPresenceReady(world int64) bool {
	if jlandRealtimeReadyFor(world) {
		return true
	}
	jlandCloudRoster.mu.Lock()
	defer jlandCloudRoster.mu.Unlock()
	return jlandCloudRoster.seed == world && jlandCloudRoster.ready
}

func jlandCloudWhoKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// jlandCloudPresenceTick updates the shared world's player count and announces
// anyone arriving or leaving in chat. It is silent until the roster is known,
// and the first roster names the count rather than treating everyone already
// there as having just arrived. Main thread.
func jlandCloudPresenceTick() {
	if !jlandCloudSharedActive() || jlandNet.active() {
		return
	}
	world := jlandCloudWorldID()
	if world == 0 || !jlandCloudPresenceReady(world) {
		return
	}
	players := jlandCloudPlayers()
	rtReady := jlandRealtimeReadyFor(world)
	if !rtReady && (!jlandCloudPresence.set || jlandCloudPresence.world != world) && jlandRealtimePending(world) {
		return
	}
	if rtReady && !jlandCloudPresence.rtSeen {
		// The live channel's first roster is the authoritative one: fold it in
		// without treating everyone already there as having just arrived, and
		// name the count if the REST fallback had not done so yet (or had a
		// different number).
		jlandCloudPresence.rtSeen = true
		who := make(map[string]string, len(players))
		for _, p := range players {
			if key := jlandCloudWhoKey(p.Name); key != "" {
				who[key] = p.Name
			}
		}
		prevSet := jlandCloudPresence.set && jlandCloudPresence.world == world
		prevCount := len(jlandCloudPresence.who)
		jlandCloudPresence.world, jlandCloudPresence.who, jlandCloudPresence.set = world, who, true
		if !prevSet || prevCount != len(who) {
			if count := jlandSessionCount(false, 1+len(who)); count != "" {
				jlandCloudNotice(count)
			}
		}
		return
	}
	if !jlandCloudPresence.set || jlandCloudPresence.world != world {
		who := make(map[string]string, len(players))
		for _, p := range players {
			if key := jlandCloudWhoKey(p.Name); key != "" {
				who[key] = p.Name
			}
		}
		jlandCloudPresence.world, jlandCloudPresence.who, jlandCloudPresence.set = world, who, true
		if count := jlandSessionCount(false, 1+len(who)); count != "" {
			jlandCloudNotice(count)
		}
		return
	}
	cur := make(map[string]string, len(players))
	var joined, left []string
	for _, p := range players {
		key := jlandCloudWhoKey(p.Name)
		if key == "" {
			continue
		}
		cur[key] = p.Name
		if _, ok := jlandCloudPresence.who[key]; !ok {
			joined = append(joined, p.Name)
		}
	}
	for key, name := range jlandCloudPresence.who {
		if _, ok := cur[key]; !ok {
			left = append(left, name)
		}
	}
	if len(joined) == 0 && len(left) == 0 {
		return
	}
	jlandCloudPresence.who = cur
	sort.Strings(joined)
	sort.Strings(left)
	for _, name := range joined {
		jlandCloudNotice(name + " joined the world")
		jlandPlaySfx(bootSfxJoin)
	}
	for _, name := range left {
		jlandCloudNotice(name + " left the world")
	}
}

// jlandCloudApplyRemoteEdit folds a block change that arrived on the live
// channel into the world on screen. Main thread.
func jlandCloudApplyRemoteEdit(g *jlandGame, ed jlandRealtimeEditEvent) {
	if g == nil || g.World == nil {
		return
	}
	world := jlandCloudWorldID()
	if world == 0 || g.Seed != world {
		return
	}
	if ed.X < 0 || ed.Y < 0 || ed.X >= g.World.W || ed.Y >= g.World.H {
		return
	}
	t, ok := jlandCloudTile(ed.Tile)
	if !ok {
		return
	}
	if g.World.at(ed.X, ed.Y) == t {
		return
	}
	g.World.set(ed.X, ed.Y, t)
	g.dirty = true
}
