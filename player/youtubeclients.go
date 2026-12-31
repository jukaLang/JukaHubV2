package main

// youtubeclients.go — the YouTube client table as data (backlog MED-24).
//
// The table in youtubenative.go ages: YouTube starts gating a client version
// and the fix used to be a new app build. This makes it data. A release can
// carry youtube-clients.json and list it in the signed release.json beside the
// archives (tools/sign-release takes any -asset); the app checks for it at
// most once a day, in the background, and verifies the download against the
// hash that signed manifest states. A table that is missing, unsigned, too
// old or malformed is logged and ignored, so the built-in table keeps
// answering. The file's array order is the order clients are tried in.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// ytClientTableAsset is the release asset holding the table.
	ytClientTableAsset = "youtube-clients.json"
	// ytClientTableFormat is the schema version of that file.
	ytClientTableFormat = 1
	// ytClientTableLimit bounds the file: two clients take about 600 bytes, so
	// anything near this size is not the table and is refused unread.
	ytClientTableLimit = 32 << 10
	// ytClientTableEvery is how often a release is checked for a newer table.
	ytClientTableEvery = 24 * time.Hour
	// ytClientTableKeep is how long a verified table stays cached. A release
	// can be days old; the daily check replaces the copy long before this.
	ytClientTableKeep = 30 * 24 * time.Hour
	// ytClientTableMaxClients bounds how many identities one file may name.
	ytClientTableMaxClients = 6
)

// Cache keys, in the shared cache the cooldowns use.
const (
	ytClientTableCacheKey = "youtube-clients"
	ytClientTableCheckKey = "youtube-clients.checked"
)

// ytClientTableFile is youtube-clients.json. Field order matters only for the
// reader; the signature is the release manifest's, not the file's own.
type ytClientTableFile struct {
	Format   int                  `json:"format"`
	IssuedAt string               `json:"issued_at,omitempty"`
	Clients  []ytClientTableEntry `json:"clients"`
}

// ytClientTableEntry is one identity in the file. ClientID is the numeric
// X-YouTube-Client-Name header value.
type ytClientTableEntry struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	ClientID  string `json:"client_id"`
	UserAgent string `json:"user_agent"`
	SDK       int    `json:"sdk"`
	OSVersion string `json:"os_version"`
}

// parseYTClientTable reads a table file and checks every field the player call
// sends, so a malformed entry is refused here rather than becoming an empty
// header on the wire. now rejects a file dated in the future, which would
// otherwise let a bad clock pin itself.
func parseYTClientTable(data []byte, now time.Time) ([]ytNativeClient, error) {
	if len(data) == 0 {
		return nil, errors.New("client table is empty")
	}
	if len(data) > ytClientTableLimit {
		return nil, fmt.Errorf("client table is larger than %d bytes", ytClientTableLimit)
	}
	var file ytClientTableFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("client table unreadable: %w", err)
	}
	if file.Format != ytClientTableFormat {
		return nil, fmt.Errorf("client table format %d not supported", file.Format)
	}
	if file.IssuedAt != "" {
		if t, err := time.Parse(time.RFC3339, file.IssuedAt); err == nil && t.After(now) {
			return nil, errors.New("client table issued in the future")
		}
	}
	if len(file.Clients) == 0 {
		return nil, errors.New("client table lists no clients")
	}
	if len(file.Clients) > ytClientTableMaxClients {
		return nil, fmt.Errorf("client table lists %d clients, at most %d are used", len(file.Clients), ytClientTableMaxClients)
	}
	seen := make(map[string]bool, len(file.Clients))
	clients := make([]ytNativeClient, 0, len(file.Clients))
	for i, entry := range file.Clients {
		client, err := ytClientTableClient(entry)
		if err != nil {
			return nil, fmt.Errorf("client table entry %d: %w", i+1, err)
		}
		if seen[client.name] {
			return nil, fmt.Errorf("client table names %s twice", client.name)
		}
		seen[client.name] = true
		clients = append(clients, client)
	}
	return clients, nil
}

// ytClientTableClient validates and converts one entry. The name is the
// cooldown key and the header value at once, so it stays a plain uppercase
// token; the user agent carries the version separately.
func ytClientTableClient(entry ytClientTableEntry) (ytNativeClient, error) {
	name := strings.TrimSpace(entry.Name)
	if !ytClientNameValid(name) {
		return ytNativeClient{}, fmt.Errorf("client name %q is not an uppercase token", entry.Name)
	}
	version := strings.TrimSpace(entry.Version)
	if version == "" || len(version) > 32 {
		return ytNativeClient{}, fmt.Errorf("%s has no usable version", name)
	}
	id := strings.TrimSpace(entry.ClientID)
	if id == "" || len(id) > 4 || strings.Trim(id, "0123456789") != "" {
		return ytNativeClient{}, fmt.Errorf("%s has no numeric client id", name)
	}
	agent := strings.TrimSpace(entry.UserAgent)
	if agent == "" || len(agent) > 256 {
		return ytNativeClient{}, fmt.Errorf("%s has no usable user agent", name)
	}
	if entry.SDK <= 0 || entry.SDK > 99 {
		return ytNativeClient{}, fmt.Errorf("%s has androidSdkVersion %d outside 1-99", name, entry.SDK)
	}
	osVersion := strings.TrimSpace(entry.OSVersion)
	if osVersion == "" || len(osVersion) > 16 {
		return ytNativeClient{}, fmt.Errorf("%s has no usable osVersion", name)
	}
	return ytNativeClient{
		name:      name,
		version:   version,
		id:        id,
		userAgent: agent,
		sdk:       entry.SDK,
		osVersion: osVersion,
	}, nil
}

// ytClientNameValid accepts the uppercase token names the table has always
// used (ANDROID, ANDROID_VR).
func ytClientNameValid(name string) bool {
	if name == "" || len(name) > 24 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

var (
	ytClientTableMu      sync.Mutex
	ytClientTableActive  []ytNativeClient
	ytClientTableStarted bool
	// ytClientTableOff keeps the test suite off the release and the real cache;
	// the table's own tests call the parsing and fetch functions directly.
	ytClientTableOff bool
)

// ytActiveClients returns the table the player call, the caption fetch and the
// stream check walk: the verified downloaded table once one is adopted, else
// the built-in one.
func ytActiveClients() []ytNativeClient {
	ytClientTableMu.Lock()
	defer ytClientTableMu.Unlock()
	if len(ytClientTableActive) == 0 {
		return ytNativeClients
	}
	return ytClientTableActive
}

// ytClientTableInstall adopts a verified table for the rest of the run.
func ytClientTableInstall(clients []ytNativeClient) {
	if len(clients) == 0 {
		return
	}
	ytClientTableMu.Lock()
	ytClientTableActive = clients
	ytClientTableMu.Unlock()
}

// ytClientTableEnsure starts the table's one load per run. It has to stay
// cheap: ytNativeAllowed is on the play path, so the cache read and the
// network fetch happen in a goroutine and the table in hand answers until it
// returns.
func ytClientTableEnsure() {
	if ytClientTableOff {
		return
	}
	ytClientTableMu.Lock()
	if ytClientTableStarted {
		ytClientTableMu.Unlock()
		return
	}
	ytClientTableStarted = true
	ytClientTableMu.Unlock()
	go ytClientTableLoad()
}

// ytClientTableLoad uses the cached table at once, then goes to the release
// when the daily check is due.
func ytClientTableLoad() {
	if clients, ok := ytClientTableCached(); ok {
		ytClientTableInstall(clients)
	}
	if !ytClientTableDue() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ytClientTableRefresh(ctx)
}

// ytClientTableRefresh looks for a table on the newest release and adopts it
// when the signed manifest vouches for it. Every refusal is one log line: this
// path must never cost a play, and the built-in table is a valid answer.
func ytClientTableRefresh(ctx context.Context) {
	defer ytClientTableNoteCheck(time.Now())
	rel, err := FetchLatestJukaHubRelease(ctx)
	if err != nil {
		logDebug("stream", "YouTube client table: no release to read it from: %v", err)
		return
	}
	asset, ok := upchFindAsset(rel, ytClientTableAsset)
	if !ok {
		logDebug("stream", "YouTube client table: release %s publishes none; the built-in table stays", rel.TagName)
		return
	}
	sha, size, err := signedReleaseTarget(ctx, ytClient(), rel, ytClientTableAsset)
	if err != nil {
		logDebug("stream", "YouTube client table ignored: the release does not vouch for it: %v", err)
		return
	}
	if size > ytClientTableLimit {
		logDebug("stream", "YouTube client table ignored: %d bytes is larger than %d", size, ytClientTableLimit)
		return
	}
	clients, raw, err := ytClientTableFetch(ctx, ytClient(), asset.BrowserDownloadURL, sha, time.Now())
	if err != nil {
		logDebug("stream", "YouTube client table ignored: %v", err)
		return
	}
	ytClientTableInstall(clients)
	ytClientTableCache(raw)
	logInfo("stream", "YouTube client table from release %s: %d clients, %s %s first",
		rel.TagName, len(clients), clients[0].name, clients[0].version)
}

// ytClientTableFetch downloads the table and checks it against the sha256 the
// signed release manifest states. HTTPS alone proves nothing here: the same
// account that uploads the file serves it.
func ytClientTableFetch(ctx context.Context, client *http.Client, raw, wantSHA string, now time.Time) ([]ytNativeClient, []byte, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "JukaHub/"+versionString(nil))
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("fetching the client table: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("HTTP %d from the client table", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, ytClientTableLimit+1))
	if err != nil {
		return nil, nil, fmt.Errorf("reading the client table: %w", err)
	}
	if len(data) > ytClientTableLimit {
		return nil, nil, fmt.Errorf("client table is larger than %d bytes", ytClientTableLimit)
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(wantSHA)) {
		return nil, nil, errors.New("client table does not match the hash in the signed release")
	}
	clients, err := parseYTClientTable(data, now)
	if err != nil {
		return nil, nil, err
	}
	return clients, data, nil
}

// ytClientTableDue reports whether the release may be checked again. A missing
// or unreadable cache allows the check: ytClientTableStarted already keeps it
// to one per run.
func ytClientTableDue() bool {
	db, err := openSharedCache("jukahub.cache")
	if err != nil {
		return true
	}
	data, err := cacheGet(db, ytClientTableCheckKey)
	if err != nil || len(data) == 0 {
		return true
	}
	return false
}

// ytClientTableNoteCheck records the check so the next play inside a day does
// not ask again, whether the release had a table or not.
func ytClientTableNoteCheck(now time.Time) {
	db, err := openSharedCache("jukahub.cache")
	if err != nil {
		return
	}
	if err := cacheSet(db, ytClientTableCheckKey, []byte(now.UTC().Format(time.RFC3339)), ytClientTableEvery); err != nil {
		logDebug("stream", "YouTube client table check stamp failed: %v", err)
	}
}

// ytClientTableCached returns the last verified table, re-checked on every
// load: the cache is a file on the card and may have been edited since.
func ytClientTableCached() ([]ytNativeClient, bool) {
	db, err := openSharedCache("jukahub.cache")
	if err != nil {
		return nil, false
	}
	raw, err := cacheGet(db, ytClientTableCacheKey)
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	clients, err := parseYTClientTable(raw, time.Now())
	if err != nil {
		logDebug("stream", "cached YouTube client table ignored: %v", err)
		return nil, false
	}
	return clients, true
}

// ytClientTableCache keeps a verified table for the next start.
func ytClientTableCache(raw []byte) {
	db, err := openSharedCache("jukahub.cache")
	if err != nil {
		return
	}
	if err := cacheSet(db, ytClientTableCacheKey, raw, ytClientTableKeep); err != nil {
		logDebug("stream", "YouTube client table cache write failed: %v", err)
	}
}
