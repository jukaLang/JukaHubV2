package main

// oldbits_playtime.go — the time played in OldBits games, from the sessions
// OldBits Hub itself records.
//
// Every OldBits game is started by OldBits Hub, not by a launcher JukaHub runs
// (oldbits_games.go). JukaHub therefore never sees the child process and its
// normal game-session credit (playtimeCreditGameGap) cannot attribute the time
// to the game. The Hub writes each finished game to its own folder:
//
//	<hub>/data/sessions/<start>-<game id>.txt
//
// with one "key=value" per line: game, version, start (unix seconds), end and
// rc. A Hub crash writes game=_hub; that is not a game and is skipped. The
// folder is read on a worker goroutine; the render thread credits the new
// sessions at the next playtime tick (oldBitsSessionsDrain), keyed by the
// OldBits console and the game's title, which is what the Games tile and the
// game page look up. The session file names already credited are kept in
// oldbits-sessions.json beside playtime.json, so a session is counted once.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// oldBitsSession is one finished game session read from the Hub's folder.
type oldBitsSession struct {
	Name  string // session file name, the key that keeps it counted once
	Game  string // the Hub's game id (the game's folder name)
	Title string // the name JukaHub shows for it
	Start int64  // unix seconds
	End   int64  // unix seconds
}

// oldBitsSessionsSeenDoc is oldbits-sessions.json's shape.
type oldBitsSessionsSeenDoc struct {
	Files []string `json:"files"`
}

// oldBitsSessionsSeenPath is a variable so a test can point it at a temporary
// folder. Empty means the Hub folder has no sessions or the data folder is
// unknown; the in-memory set still stops a double count in this run.
var oldBitsSessionsSeenPath = func() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "oldbits-sessions.json")
}

var oldBitsSessionsScanning atomic.Bool

var oldBitsSessionsPending struct {
	mu   sync.Mutex
	list []oldBitsSession
}

var oldBitsSessionsSeen struct {
	mu    sync.Mutex
	path  string
	names map[string]bool
}

// oldBitsSessionParse reads one Hub session file. ok is false for a Hub crash
// (game=_hub), a missing or bad time, or a session that did not run forward.
func oldBitsSessionParse(raw string) (game string, start, end int64, ok bool) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		switch strings.TrimSpace(key) {
		case "game":
			game = strings.TrimSpace(value)
		case "start":
			start, _ = strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		case "end":
			end, _ = strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		}
	}
	if game == "" || game == "_hub" || start <= 0 || end <= start {
		return "", 0, 0, false
	}
	return game, start, end, true
}

// oldBitsSessionsRead reads every Hub session file in hub/data/sessions off the
// render thread. The titles come from the Hub's own catalogue, as the Games
// rows do, with oldBitsGameTitle as the fallback.
func oldBitsSessionsRead(hub string) []oldBitsSession {
	dir := filepath.Join(hub, "data", "sessions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	titles := oldBitsCatalogTitlesForHub(hub)
	var out []oldBitsSession
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".txt") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		game, start, end, ok := oldBitsSessionParse(string(raw))
		if !ok {
			continue
		}
		title := titles[strings.ToLower(game)]
		if title == "" {
			title = oldBitsGameTitle(game)
		}
		if strings.TrimSpace(title) == "" {
			continue
		}
		out = append(out, oldBitsSession{Name: entry.Name(), Game: game, Title: title, Start: start, End: end})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// oldBitsSessionsKickAt reads the Hub's session folder for hub on a worker
// goroutine and queues what it finds for the next playtime tick. It returns at
// once. Only one read runs at a time; hub is captured here, on the calling
// thread, so the worker never reads the card's layout globals.
func oldBitsSessionsKickAt(hub string) {
	hub = strings.TrimSpace(hub)
	if hub == "" || !oldBitsSessionsScanning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer oldBitsSessionsScanning.Store(false)
		list := oldBitsSessionsRead(hub)
		if len(list) == 0 {
			return
		}
		oldBitsSessionsPending.mu.Lock()
		have := make(map[string]bool, len(oldBitsSessionsPending.list))
		for _, s := range oldBitsSessionsPending.list {
			have[s.Name] = true
		}
		for _, s := range list {
			if !have[s.Name] {
				oldBitsSessionsPending.list = append(oldBitsSessionsPending.list, s)
				have[s.Name] = true
			}
		}
		oldBitsSessionsPending.mu.Unlock()
		frameMarkDirty()
	}()
}

// oldBitsSessionsSeenLoad returns the session file names already credited,
// from the cache, the file on disk, or an empty set.
func oldBitsSessionsSeenLoad(path string) map[string]bool {
	oldBitsSessionsSeen.mu.Lock()
	defer oldBitsSessionsSeen.mu.Unlock()
	if oldBitsSessionsSeen.names != nil && oldBitsSessionsSeen.path == path {
		return oldBitsSessionsSeen.names
	}
	names := map[string]bool{}
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			var doc oldBitsSessionsSeenDoc
			if json.Unmarshal(raw, &doc) == nil {
				for _, name := range doc.Files {
					if name = strings.TrimSpace(name); name != "" {
						names[name] = true
					}
				}
			}
		}
	}
	oldBitsSessionsSeen.path, oldBitsSessionsSeen.names = path, names
	return names
}

// oldBitsSessionsSeenSave writes the counted session file names so the next
// run does not credit them again. Names whose session file is no longer on
// the card are dropped; live files are always kept, however many there are,
// because trimming them would credit those sessions again on the next read.
// A failed write is logged and the in-memory set still holds for this run.
func oldBitsSessionsSeenSave(path string, names, live map[string]bool) {
	if path == "" {
		return
	}
	list := make([]string, 0, len(names))
	for name := range names {
		if live != nil && !live[name] {
			continue
		}
		list = append(list, name)
	}
	sort.Strings(list)
	raw, err := json.Marshal(oldBitsSessionsSeenDoc{Files: list})
	if err != nil {
		return
	}
	if err := AtomicWrite(path, append(raw, '\n'), 0o644); err != nil {
		logWarn("oldbits", "cannot save counted Hub sessions: %v", err)
	}
}

// oldBitsSessionsCredit adds one Hub session to the playtime ledger under the
// OldBits console and the game's title. Render thread.
func oldBitsSessionsCredit(s oldBitsSession) {
	if !playtime.loaded {
		return
	}
	secs := s.End - s.Start
	if secs <= 0 {
		return
	}
	if max := int64(playtimeGameMaxSession / time.Second); secs > max {
		secs = max
	}
	title := strings.TrimSpace(s.Title)
	if title == "" {
		return
	}
	key := playtimeGameKey(oldBitsLibrarySystem, title)
	playtime.data = playtimeCleanData(playtime.data)
	d := &playtime.data
	start := time.Unix(s.Start, 0)
	end := time.Unix(s.End, 0)
	day := end.Format(wrappedDayKey)
	d.Games[key] += secs
	d.GameDays[day] += secs
	playtimeSessionNote("", oldBitsLibrarySystem, title, start, secs, day)
	playtimePeriodsCredit(key, day, secs)
	d.Total += secs
	d.Days[day] += secs
	playtimeRunNote(day, secs)
	trophyCountAdd(d, tkGameSecs, secs)
	trophySetAddValue(d, tkGameTitles, title)
	playtime.dirty = true
	playtime.rev++
	playtimeCheckAchievements()
}

// oldBitsSessionsDrain credits the sessions a worker read since the last tick.
// It runs on the render thread from playtimeTick, once the ledger is loaded;
// before that the sessions stay queued.
func oldBitsSessionsDrain() {
	oldBitsSessionsPending.mu.Lock()
	list := oldBitsSessionsPending.list
	oldBitsSessionsPending.list = nil
	oldBitsSessionsPending.mu.Unlock()
	if len(list) == 0 {
		return
	}
	if !playtime.loaded {
		oldBitsSessionsPending.mu.Lock()
		oldBitsSessionsPending.list = append(list, oldBitsSessionsPending.list...)
		oldBitsSessionsPending.mu.Unlock()
		return
	}
	path := oldBitsSessionsSeenPath()
	seen := oldBitsSessionsSeenLoad(path)
	live := make(map[string]bool, len(list))
	added := false
	for _, s := range list {
		live[s.Name] = true
		if seen[s.Name] {
			continue
		}
		seen[s.Name] = true
		added = true
		oldBitsSessionsCredit(s)
	}
	if added {
		oldBitsSessionsSeenSave(path, seen, live)
	}
}
