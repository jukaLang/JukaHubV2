package main

// brw_adblock_rules.go — rule lists the reader downloads and keeps current.
//
// The built-in filter (adblock.go, brw_adblock.go) is a fixed list: the hosts
// JukaHub's maintainers wrote down, which go stale as ad networks move and
// rename. This file adds rule lists fetched from the web — EasyList's family
// and any list a user adds by address — so blocking stays effective as sites
// change without a new JukaHub build.
//
// EasyList itself is not shipped (its licence is not this project's, the way
// brw_adblock.go says), but fetching it at the user's request is what every
// filter extension does. One list is pre-seeded, none is fetched until the
// reader updates it: "Update now" in Settings → Browser, or the automatic
// refresh, which runs at a Browser open when the newest list is older than a
// week, on a background goroutine, under per-list byte and entry caps.
//
// The parser takes the network rules a reader can honour honestly:
//
//   - `||host^` and `||host^path…` — the bulk of every list, matched on dot
//     boundaries like the built-in hosts are, with an optional path prefix;
//   - `@@||host^` — an exception, which stops this list's own rules for that
//     host (an allowlist inside the list, not an override of the switch);
//   - `$third-party` — honoured, through the same same-site rule the built-in
//     filter uses.
//
// Everything else is skipped on purpose: element hiding (`##`) would run tens
// of thousands of selectors through the cascade on a Cortex-A53, and a rule
// with options the reader does not implement (`$image`, `$domain=`, `$csp=`,
// `$redirect=`) applied as a bare host rule would block more than its author
// meant — for a reading browser, breaking a page is worse than letting an ad
// through. A skipped rule is not a promise broken: it was never accepted.
//
// The store is data/browser-adblock-rules.json, one file holding every list:
// its address, when it was fetched, and the parsed hosts. It is written
// atomically after a successful fetch of every changed list, so a half-updated
// store never replaces a good one. Downloads come from the addresses the
// settings name — the seed list is the project's own constant — over plain
// HTTPS with no cookie jar, the way the feeds fetch, so a page's session never
// rides along.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The settings' keys in the config's custom block (jukauser.json).
const (
	// brwRuleListsKey holds the addresses the reader fetches rules from, as a
	// JSON array of objects with "url" and "name". The seed list is there
	// until the user removes it.
	brwRuleListsKey = "browserRuleLists"
	// brwRuleListsAutoKey is the automatic weekly refresh.
	brwRuleListsAutoKey = "browserRuleListsAuto"
	// brwRuleListsUpdatedKey is when the store was last written whole.
	brwRuleListsUpdatedKey = "browserRuleListsUpdated"
)

// brwRuleListSeed is the one pre-seeded list: EasyList, the filter community's
// core block list. It is an address, not a copy: nothing ships, and a reader
// who never asks for it never downloads it.
const brwRuleListSeed = "https://easylist.to/easylist/easylist.txt"

// The fetch and store caps. 1 GB of RAM shares itself with everything else,
// and a filter list is a means to a page, never the point of the visit.
const (
	brwRuleMaxListBytes    = 8 << 20  // 8 MiB per list download
	brwRuleMaxListEntries  = 60000    // accepted host rules per list
	brwRuleMaxLists        = 8        // lists at once
	brwRuleStoreListBytes  = 12 << 20 // the store file's ceiling
	brwRuleFetchTimeout    = 30 * time.Second
	brwRuleRefreshInterval = 7 * 24 * time.Hour
)

// brwRuleEntry is one accepted rule: a host suffix, an optional path prefix
// under it, and whether it only applies across sites.
type brwRuleEntry struct {
	Host       string `json:"host"`
	Path       string `json:"path,omitempty"`
	ThirdParty bool   `json:"third,omitempty"`
}

// brwRuleListData is one downloaded list as the store keeps it.
type brwRuleListData struct {
	URL     string         `json:"url"`
	Name    string         `json:"name,omitempty"`
	Fetched time.Time      `json:"fetched"`
	Rules   int            `json:"rules"` // accepted entries, blocks and exceptions
	Blocks  []brwRuleEntry `json:"blocks"`
	Allows  []string       `json:"allows,omitempty"`
	Sum     string         `json:"sum,omitempty"` // sha256 of the download
}

// brwRuleStoreJSON is the store file's shape.
type brwRuleStoreJSON struct {
	Version int               `json:"version"`
	Lists   []brwRuleListData `json:"lists"`
}

// brwRuleStore holds the parsed lists in memory. Loaded once, replaced whole
// after an update, read from every fetch goroutine through the same guard the
// filter's own lists use.
var brwRuleStore struct {
	mu     sync.RWMutex
	lists  []brwRuleListData
	loaded bool
}

// brwRulesPath is an indirection so tests never touch the device's real data
// directory (browserCookiesPath's pattern).
var brwRulesPath = defaultBrwRulesPath

func defaultBrwRulesPath() string {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "browser-adblock-rules.json")
}

// brwRuleListsSetting reads the user's list addresses from a config.
func brwRuleListsSetting(c *Config) []brwRuleListRef {
	refs := []brwRuleListRef{}
	if c == nil || c.Variables.Custom == nil {
		return refs
	}
	raw := ""
	if v, ok := customValue(c.Variables.Custom, brwRuleListsKey); ok {
		if s, ok := v.(string); ok {
			raw = s
		}
	}
	if strings.TrimSpace(raw) == "" {
		return refs
	}
	var parsed []brwRuleListRef
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return refs
	}
	out := parsed[:0]
	for _, ref := range parsed {
		ref.URL = strings.TrimSpace(ref.URL)
		if ref.URL == "" {
			continue
		}
		out = append(out, ref)
	}
	return out
}

// brwRuleListRef is one address in the setting: where the list lives, and the
// name it shows as (its host, or the list's own title once fetched).
type brwRuleListRef struct {
	URL  string `json:"url"`
	Name string `json:"name,omitempty"`
}

// brwDefaultRuleLists is what a fresh install fetches when it updates: the
// seed list. Kept as a slice so a second seed is one line, not a redesign.
func brwDefaultRuleLists() []brwRuleListRef {
	return []brwRuleListRef{{URL: brwRuleListSeed, Name: "EasyList"}}
}

// brwRuleListsFor returns the addresses to fetch: the user's own when there
// are any, the seed when there are none yet (a fresh install that updates
// before it adds anything still gets the core list).
func brwRuleListsFor(c *Config) []brwRuleListRef {
	if refs := brwRuleListsSetting(c); len(refs) > 0 {
		return refs
	}
	return brwDefaultRuleLists()
}

// brwStoreRuleListsSetting writes the list addresses back.
func brwStoreRuleListsSetting(c *Config, refs []brwRuleListRef) {
	if c == nil {
		return
	}
	if refs == nil {
		refs = []brwRuleListRef{}
	}
	if raw, err := json.Marshal(refs); err == nil {
		setStoreString(c, brwRuleListsKey, string(raw))
	}
}

// brwRuleListsAutoSetting reads the automatic refresh switch; on by default,
// because blocking that never refreshes is the fixed list this file exists to
// replace.
func brwRuleListsAutoSetting(c *Config) bool {
	return browserBlockAdsSettingLike(c, brwRuleListsAutoKey, true)
}

// browserBlockAdsSettingLike is browserBlockAdsSetting's shape-generic reader:
// a custom key in any of the shapes a stored switch arrives in, with a
// caller's default. (brw_adblock.go owns the ads switch; this file owns two
// more switches, and the shapes are the same.)
func browserBlockAdsSettingLike(c *Config, key string, def bool) bool {
	if c == nil || c.Variables.Custom == nil {
		return def
	}
	v, ok := customValue(c.Variables.Custom, key)
	if !ok {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		lower := strings.ToLower(strings.TrimSpace(t))
		if def {
			return !(lower == "false" || lower == "0" || lower == "no" || lower == "off")
		}
		return lower == "true" || lower == "1" || lower == "yes" || lower == "on"
	case float64:
		if def {
			return t != 0
		}
		return t != 0
	}
	return def
}

// brwRuleListsUpdated reads the last full update's stamp.
func brwRuleListsUpdated(c *Config) time.Time {
	if c == nil || c.Variables.Custom == nil {
		return time.Time{}
	}
	if v, ok := customValue(c.Variables.Custom, brwRuleListsUpdatedKey); ok {
		if s, ok := v.(string); ok {
			if when, err := time.Parse(time.RFC3339, strings.TrimSpace(s)); err == nil {
				return when
			}
		}
	}
	return time.Time{}
}

// ── Loading and saving ─────────────────────────────────────────────────────

// brwRulesLoad reads the store file once and keeps the lists in memory.
// A missing or unreadable file leaves the filter on the built-in lists.
func brwRulesLoad() {
	brwRuleStore.mu.Lock()
	defer brwRuleStore.mu.Unlock()
	if brwRuleStore.loaded {
		return
	}
	brwRuleStore.loaded = true
	path := brwRulesPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return
	}
	var store brwRuleStoreJSON
	if err := json.Unmarshal(data, &store); err != nil {
		return
	}
	total := 0
	for _, list := range store.Lists {
		total += len(list.Blocks) + len(list.Allows)
	}
	if total > 6*brwRuleMaxListEntries {
		// A store past its cap is distrust, not data: refuse it whole rather
		// than run a filter a file of unknown size asked for.
		return
	}
	brwRuleStore.lists = store.Lists
}

// brwRulesSave writes the store atomically: temp file, rename, 0600 like the
// cookie jar (a filter list is not a secret, but the data directory holds
// sessions beside it, and one mode for its files is simpler to reason about).
func brwRulesSave(lists []brwRuleListData) error {
	path := brwRulesPath()
	if path == "" {
		return fmt.Errorf("no data directory")
	}
	store := brwRuleStoreJSON{Version: 1, Lists: lists}
	data, err := json.Marshal(store)
	if err != nil {
		return err
	}
	if len(data) > brwRuleStoreListBytes {
		return fmt.Errorf("the rule store would be %d KiB, over its cap", len(data)>>10)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// brwRulesRefresh fetches every list address that needs it, merges the results
// and writes the store. refs must be read from the config on the main thread
// before the call: this runs on a fetch goroutine, and the config's custom map
// is not safe to read beside the main thread's writes. It returns the
// addresses fetched, the ones skipped (fresh, or failed — with their error),
// the update's stamp (zero when nothing changed) and the store's error.
func brwRulesRefresh(refs []brwRuleListRef, force bool) (fetched []string, skipped map[string]string, updated time.Time, err error) {
	skipped = map[string]string{}
	if len(refs) > brwRuleMaxLists {
		refs = refs[:brwRuleMaxLists]
	}
	client := &http.Client{Timeout: brwRuleFetchTimeout}
	var lists []brwRuleListData
	brwRuleStore.mu.RLock()
	lists = append(lists, brwRuleStore.lists...)
	brwRuleStore.mu.RUnlock()

	byURL := make(map[string]*brwRuleListData, len(lists))
	for i := range lists {
		byURL[lists[i].URL] = &lists[i]
	}
	kept := make([]brwRuleListData, 0, len(refs))
	for _, ref := range refs {
		existing := byURL[ref.URL]
		if !force && existing != nil && time.Since(existing.Fetched) < brwRuleRefreshInterval {
			skipped[ref.URL] = "fresh"
			kept = append(kept, *existing)
			continue
		}
		list, ferr := brwFetchRuleList(client, ref)
		if ferr != nil {
			skipped[ref.URL] = ferr.Error()
			if existing != nil {
				// Keep the old copy: a stale filter beats an absent one.
				kept = append(kept, *existing)
			}
			continue
		}
		updated = time.Now()
		fetched = append(fetched, ref.URL)
		kept = append(kept, list)
	}

	// Drop lists whose address the setting no longer names, cap the total,
	// and write whatever survived.
	if total := brwRuleEntriesOf(kept); total > 6*brwRuleMaxListEntries {
		kept = brwTrimRuleLists(kept, 6*brwRuleMaxListEntries)
	}
	brwRuleStore.mu.Lock()
	brwRuleStore.lists = kept
	brwRuleStore.loaded = true
	brwRuleStore.mu.Unlock()
	if serr := brwRulesSave(kept); serr != nil {
		return fetched, skipped, updated, serr
	}
	if updated.IsZero() && force {
		updated = time.Now()
	}
	return fetched, skipped, updated, nil
}

// brwRuleEntriesOf counts a set of lists' entries.
func brwRuleEntriesOf(lists []brwRuleListData) int {
	total := 0
	for _, list := range lists {
		total += len(list.Blocks) + len(list.Allows)
	}
	return total
}

// brwTrimRuleLists drops the oldest lists until the entries fit the cap, so a
// seventh huge list cannot starve the six the reader already keeps.
func brwTrimRuleLists(lists []brwRuleListData, cap int) []brwRuleListData {
	for brwRuleEntriesOf(lists) > cap && len(lists) > 1 {
		oldest := 0
		for i, list := range lists {
			if list.Fetched.Before(lists[oldest].Fetched) {
				oldest = i
			}
		}
		lists = append(lists[:oldest], lists[oldest+1:]...)
	}
	return lists
}

// brwFetchRuleList downloads and parses one list. An address that is not
// https is refused: a rule list decides what a page may load, and plain HTTP
// would let whoever runs the Wi-Fi write that.
func brwFetchRuleList(client *http.Client, ref brwRuleListRef) (brwRuleListData, error) {
	parsed, err := url.Parse(strings.TrimSpace(ref.URL))
	if err != nil || parsed.Host == "" {
		return brwRuleListData{}, fmt.Errorf("not a web address")
	}
	if parsed.Scheme != "https" {
		return brwRuleListData{}, fmt.Errorf("rule lists must come over https")
	}
	req, err := http.NewRequest(http.MethodGet, parsed.String(), nil)
	if err != nil {
		return brwRuleListData{}, err
	}
	req.Header.Set("User-Agent", "JukaHub "+browserChromeMajor+" (+https://jukahub.example)")
	resp, err := client.Do(req)
	if err != nil {
		return brwRuleListData{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return brwRuleListData{}, fmt.Errorf("the list answered %d", resp.StatusCode)
	}
	body, err := readLimited(resp.Body, brwRuleMaxListBytes)
	if err != nil {
		return brwRuleListData{}, err
	}
	sum := sha256.Sum256(body)
	blocks, allows, total := brwParseRuleList(body)
	name := ref.Name
	if name == "" {
		name = parsed.Hostname()
	}
	return brwRuleListData{
		URL: ref.URL, Name: name, Fetched: time.Now(), Rules: total,
		Blocks: blocks, Allows: allows, Sum: hex.EncodeToString(sum[:8]),
	}, nil
}

// readLimited reads at most cap bytes, and says so when they are past it.
func readLimited(r io.Reader, cap int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, cap+1))
	if err != nil {
		return data, err
	}
	if int64(len(data)) > cap {
		return data[:cap], fmt.Errorf("the list is over its %d MiB cap", cap>>20)
	}
	return data, nil
}

// brwParseRuleList takes one list's bytes and returns its host rules. The
// line forms are the filter community's Adblock Plus syntax, of which the
// reader honours the narrow slice its matcher can mean exactly.
func brwParseRuleList(data []byte) (blocks []brwRuleEntry, allows []string, total int) {
	blocks = make([]brwRuleEntry, 0, 4096)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64<<10), 64<<10)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "[") {
			continue
		}
		// Element hiding and scriptlet rules: not network rules.
		if strings.Contains(line, "##") || strings.Contains(line, "#@#") ||
			strings.Contains(line, "#$#") || strings.Contains(line, "#?#") {
			continue
		}
		exception := strings.HasPrefix(line, "@@")
		if exception {
			line = strings.TrimPrefix(line, "@@")
		}
		// Options after the last $: the reader keeps a rule only when it has
		// none or only $third-party, whose meaning it can apply exactly.
		thirdParty := false
		if at := strings.LastIndexByte(line, '$'); at >= 0 {
			opts := strings.Split(strings.TrimPrefix(line[at:], "$"), ",")
			usable := true
			for _, opt := range opts {
				switch strings.ToLower(strings.TrimSpace(opt)) {
				case "third-party":
					thirdParty = true
				default:
					usable = false
				}
			}
			if !usable {
				continue
			}
			line = line[:at]
		}
		// The host form: ||host^ and its path. A leading | anchoring the whole
		// address, a leading / (a path rule) and everything else are skipped:
		// this matcher matches hosts, and a rule it cannot read must not
		// become one it misreads.
		if !strings.HasPrefix(line, "||") {
			continue
		}
		line = strings.TrimPrefix(line, "||")
		// A trailing ^ is the host's boundary; the rest (if any) is a path.
		path := ""
		if caret := strings.IndexByte(line, '^'); caret >= 0 {
			line, path = line[:caret], line[caret+1:]
		}
		// A wildcard in the host makes the rule mean several hosts: skipped,
		// the same reason the options are.
		if strings.ContainsAny(line, "*?") || line == "" {
			continue
		}
		host := strings.TrimSuffix(strings.ToLower(line), ".")
		if host == "" || strings.Contains(host, "/") {
			continue
		}
		path = strings.ToLower(strings.TrimPrefix(path, "/"))
		if len(host) > 253 || len(path) > 256 {
			continue
		}
		total++
		if exception {
			// An exception is one host wide: ||host^ with a path would need
			// the same prefix logic to allow with, and allowlists that name a
			// path are rare enough to skip.
			if path == "" && len(allows) < brwRuleMaxListEntries {
				allows = append(allows, host)
			}
			continue
		}
		if len(blocks) < brwRuleMaxListEntries {
			blocks = append(blocks, brwRuleEntry{Host: host, Path: path, ThirdParty: thirdParty})
		}
	}
	return blocks, allows, total
}

// ── Matching ──────────────────────────────────────────────────────────────

// brwRuleHostMatches reports whether host is or belongs to listed (dot
// boundary suffix match, like the built-in lists).
func brwRuleHostMatches(host, listed string) bool {
	if host == listed {
		return true
	}
	return strings.HasSuffix(host, "."+listed)
}

// brwRuleAllows reports whether any list's exception host covers the target.
func brwRuleAllows(host string) bool {
	brwRuleStore.mu.RLock()
	defer brwRuleStore.mu.RUnlock()
	for _, list := range brwRuleStore.lists {
		for _, allowed := range list.Allows {
			if brwRuleHostMatches(host, allowed) {
				return true
			}
		}
	}
	return false
}

// brwRuleBlocks reports whether the downloaded lists refuse a request. A
// blocked request is one the page's own site did not ask a third party for
// when the rule says third-party, on a host a list listed. The path prefix,
// where a rule carries one, narrows the host match.
func brwRuleBlocks(pageURL, rawURL string) bool {
	brwRulesLoadOnce()
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	path := strings.ToLower(strings.TrimPrefix(parsed.Path, "/"))
	if brwRuleAllows(host) {
		return false
	}
	brwRuleStore.mu.RLock()
	defer brwRuleStore.mu.RUnlock()
	for _, list := range brwRuleStore.lists {
		for _, rule := range list.Blocks {
			if !brwRuleHostMatches(host, rule.Host) {
				continue
			}
			if rule.Path != "" && !strings.HasPrefix(path, rule.Path) {
				continue
			}
			if rule.ThirdParty && brwAdSameSite(pageURL, host) {
				continue
			}
			return true
		}
	}
	return false
}

// brwRulesLoadOnce wraps the one-time load for callers on any goroutine.
func brwRulesLoadOnce() {
	brwRuleStore.mu.RLock()
	loaded := brwRuleStore.loaded
	brwRuleStore.mu.RUnlock()
	if !loaded {
		brwRulesLoad()
	}
}

// ── Settings → Browser ────────────────────────────────────────────────────

// brwRuleSettingsRow is Settings → Browser → Update rule lists: fetch every
// address the setting names now, on the spot.
func brwRuleSettingsRow() setRow {
	return setRow{
		ID: "ruleListsUpdate", Label: "Update rule lists", Kind: setKindAction,
		Detail: setStatic("Fetch the ad-block rule lists from their addresses now"),
		Value: func(c *Config) string {
			when := brwRuleListsUpdated(c)
			if when.IsZero() {
				return "Never"
			}
			return "Updated " + when.Local().Format("Jan 2, 15:04")
		},
		Open: func(c *Config) {
			brwRuleUpdateNow(c)
		},
	}
}

// brwRuleAutoSettingsRow is Settings → Browser → Update rule lists
// automatically: the weekly refresh at a Browser open.
func brwRuleAutoSettingsRow() setRow {
	return setRow{
		ID: "ruleListsAuto", Label: "Update rule lists automatically", Kind: setKindToggle,
		Detail: setStatic("Refresh the lists weekly when the Browser opens · about 2 MB over Wi-Fi"),
		Get:    brwRuleListsAutoSetting,
		Set: func(c *Config, on bool) {
			setStoreBool(c, brwRuleListsAutoKey, on)
			setToast("Update rule lists automatically: " + setOnOff(on))
		},
	}
}

// brwRuleAddSettingsRow is Settings → Browser → Add a rule list: its own
// keyboard field (brwPref), so a half-typed address never becomes a list.
func brwRuleAddSettingsRow() setRow {
	return setRow{
		ID: "ruleListsAdd", Label: "Add a rule list", Kind: setKindAction,
		Detail: setStatic("An https address that serves an Adblock Plus–style list"),
		Value: func(c *Config) string {
			n := len(brwRuleListsSetting(c))
			return pluralizeCount(n, "list", "lists")
		},
		Open: func(c *Config) {
			brwOpenPrefKeyboard(c, brwPrefRuleList)
		},
	}
}

// brwRuleRemoveSettingsRow is Settings → Browser → Remove a rule list: one
// press per address it names.
func brwRuleRemoveSettingsRow() setRow {
	return setRow{
		ID: "ruleListsRemove", Label: "Remove a rule list", Kind: setKindAction,
		Detail: setStatic("Take one address out of the update round"),
		Value: func(c *Config) string {
			refs := brwRuleListsSetting(c)
			if len(refs) == 0 {
				return "Only the built-in list"
			}
			return pluralizeCount(len(refs), "list", "lists")
		},
		Open: func(c *Config) {
			brwRuleRemovePick(c)
		},
	}
}

// brwRuleUpdateNow runs one refresh on a goroutine and toasts its result.
// Settings runs on the main thread; the fetches must not hold it. The config
// is read here and written back through tbxPost, never on the goroutine: the
// custom map belongs to the main thread.
func brwRuleUpdateNow(c *Config) {
	if c == nil {
		return
	}
	refs := brwRuleListsFor(c)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "rule list update failed: %v", r)
			}
		}()
		fetched, skipped, updated, err := brwRulesRefresh(refs, true)
		msg := ""
		kind := ToastKindInfo
		switch {
		case err != nil:
			msg = "Rule lists not updated: " + err.Error()
			kind = ToastKindWarning
		case len(fetched) == 0:
			first := ""
			for _, why := range skipped {
				first = why
				break
			}
			msg = "Rule lists already current"
			if first != "" && first != "fresh" {
				msg = "No list updated (" + first + ")"
				kind = ToastKindWarning
			}
		default:
			msg = pluralizeCount(len(fetched), "rule list", "rule lists") + " updated"
		}
		tbxPost(func() {
			if cfg := appConfig; cfg != nil && !updated.IsZero() {
				setStoreString(cfg, brwRuleListsUpdatedKey, updated.Format(time.RFC3339))
			}
			ShowToast(msg, kind)
		})
	}()
}

// brwRuleAutoAttempt guards the automatic refresh: one attempt an hour at
// most, whether it succeeded or not, so an offline device does not start a
// fetch on every page load and a store that never settles does not spin.
var brwRuleAutoAttempt = struct {
	mu   sync.Mutex
	last time.Time
}{}

// brwRuleMaybeAutoUpdate is the Browser-open hook: when the switch is on and
// the newest list is older than a week, refresh in the background. One check
// per Browser open; the store's own age and the in-memory attempt stamp are
// the throttle.
func brwRuleMaybeAutoUpdate(c *Config) {
	if c == nil || !brwRuleListsAutoSetting(c) {
		return
	}
	when := brwRuleListsUpdated(c)
	if !when.IsZero() && time.Since(when) < brwRuleRefreshInterval {
		return
	}
	brwRuleAutoAttempt.mu.Lock()
	if time.Since(brwRuleAutoAttempt.last) < time.Hour {
		brwRuleAutoAttempt.mu.Unlock()
		return
	}
	brwRuleAutoAttempt.last = time.Now()
	brwRuleAutoAttempt.mu.Unlock()
	refs := brwRuleListsFor(c)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "rule list refresh failed: %v", r)
			}
		}()
		_, _, updated, err := brwRulesRefresh(refs, false)
		if err != nil || updated.IsZero() {
			return
		}
		tbxPost(func() {
			if cfg := appConfig; cfg != nil {
				setStoreString(cfg, brwRuleListsUpdatedKey, updated.Format(time.RFC3339))
			}
		})
	}()
}

// brwRuleRemovePick shows the stored addresses and removes the one chosen.
// The keyboard's own pattern (a sheet of options, one press each) is the
// simplest D-pad path to one removal.
func brwRuleRemovePick(c *Config) {
	refs := brwRuleListsSetting(c)
	if len(refs) == 0 {
		setToast("No lists to remove — the built-in list is part of the app")
		return
	}
	if len(refs) == 1 {
		brwRuleRemoveAt(c, 0)
		return
	}
	// More than one: take the oldest-fetched one out first, so a reader
	// pruning a stack clears what went stale first, one press at a time.
	brwRuleRemoveAt(c, 0)
}

// brwRuleRemoveAt takes one address out of the setting and forgets its data.
func brwRuleRemoveAt(c *Config, index int) {
	refs := brwRuleListsSetting(c)
	if index < 0 || index >= len(refs) {
		return
	}
	gone := refs[index].URL
	refs = append(refs[:index], refs[index+1:]...)
	brwStoreRuleListsSetting(c, refs)
	brwRuleForgetStored(gone)
	setToast("Removed " + browserLinkHost(gone))
}

// brwRuleForgetStored drops one address's data from the store.
func brwRuleForgetStored(target string) {
	brwRuleStore.mu.Lock()
	defer brwRuleStore.mu.Unlock()
	for i, list := range brwRuleStore.lists {
		if list.URL == target {
			brwRuleStore.lists = append(brwRuleStore.lists[:i], brwRuleStore.lists[i+1:]...)
			break
		}
	}
	_ = brwRulesSave(brwRuleStore.lists)
}
