package main

// romdl.go — Get ROMs: search popular ROM sites and download straight into
// the console's Roms folder.
//
// Two sites answer directly, without an account:
//
//   - EdgeEmu (edgeemu.net): browse picks and search results, with direct
//     downloads — cartridge zips, GameCube .rvz, Saturn and Dreamcast .chd.
//   - Internet Archive (archive.org): its software library through the
//     advanced-search and metadata APIs. Each item's files are checked
//     against the console's extensions before it is offered.
//
// The other popular sites (Vimm's Lair, ROMSPedia, Retrostic, Emuparadise,
// CoolROM, Rom Hustler) open in the built-in browser, where a downloaded ROM
// or single-ROM zip is filed into the right Roms folder by romdlAdoptDownload.
//
// A download streams to a temporary file inside the console's folder, checks
// free space first, unpacks a single-ROM zip or 7z, and takes a free name so
// nothing is overwritten. The library rescans when one lands.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	xhtml "golang.org/x/net/html"
)

const (
	romdlSceneName = "GetROMs"
	romdlEntryName = "Get ROMs"
	romdlGlyph     = "download"

	// romdlUserAgent names JukaHub to EdgeEmu and the Internet Archive.
	romdlUserAgent = "JukaHub-GetROMs/1.0 (+https://jukalang.com)"
	// romdlMaxBytes is the largest file a download may write. It stays below
	// the 4 GB FAT32 limit so a card can hold the whole file.
	romdlMaxBytes = int64(4<<30) - (1 << 20)
	// romdlMinFreeBytes keeps the card from filling to the last block.
	romdlMinFreeBytes = int64(64 << 20)
	// romdlAnswerMax bounds one search or metadata answer.
	romdlAnswerMax = 4 << 20
	// romdlCacheTTL is how long a search's answer is reused.
	romdlCacheTTL = 10 * time.Minute
	// romdlMetaWorkers is how many Archive items are inspected at once.
	romdlMetaWorkers = 4
	// romdlArchiveRows is how many search hits are inspected for files.
	romdlArchiveRows = 14
	// romdlMaxResults keeps a list scannable and bounded.
	romdlMaxResults = 40
	// romdlArchiveTimeout bounds one Archive search and its metadata lookups.
	romdlArchiveTimeout = 25 * time.Second
	// romdlEdgeTimeout bounds one EdgeEmu page.
	romdlEdgeTimeout = 20 * time.Second
)

// romdlView modes.
const (
	romdlViewResults = iota
	romdlViewSites
)

// Direct-download sources.
const (
	romdlSrcAll = iota
	romdlSrcEdge
	romdlSrcArchive
)

var romdlSourceNames = [...]string{"All sites", "EdgeEmu", "Internet Archive"}

// romdlConsole is one console the downloader files games for. ID matches
// rommSystems, so the target folder is the same one the ROM manager and RomM
// use; Exts are the ROM extensions inside archives and Archive items.
type romdlConsole struct {
	ID    string
	Name  string
	Label string // the compact chip
	Glyph string
	Edge  string   // EdgeEmu browse slug, "" when EdgeEmu has no games for it
	Terms []string // words that name the console in an item's title/subject
	Exts  []string
}

// romdlConsoles are the consoles the downloader offers, in chip order.
var romdlConsoles = []romdlConsole{
	{ID: "gba", Name: "Game Boy Advance", Label: "GBA", Glyph: "emu-gba", Edge: "nintendo-gameboy-advance",
		Terms: []string{"gba", "game boy advance"}, Exts: []string{".gba"}},
	{ID: "gb", Name: "Game Boy", Label: "GB", Glyph: "emu-gb", Edge: "nintendo-gameboy",
		Terms: []string{"game boy", "gameboy"}, Exts: []string{".gb"}},
	{ID: "gbc", Name: "Game Boy Color", Label: "GBC", Glyph: "emu-gbc", Edge: "nintendo-gameboy-color",
		Terms: []string{"gbc", "game boy color", "gameboy color"}, Exts: []string{".gbc"}},
	{ID: "nes", Name: "NES", Label: "NES", Glyph: "emu-nes", Edge: "nintendo-nes",
		Terms: []string{"nes", "nintendo entertainment system", "famicom"}, Exts: []string{".nes", ".fds", ".unf", ".unif"}},
	{ID: "snes", Name: "SNES", Label: "SNES", Glyph: "emu-snes", Edge: "nintendo-snes",
		Terms: []string{"snes", "super nintendo"}, Exts: []string{".sfc", ".smc", ".swc", ".fig"}},
	{ID: "nds", Name: "Nintendo DS", Label: "DS", Glyph: "emu-nds", Edge: "nintendo-ds",
		Terms: []string{"nds", "nintendo ds"}, Exts: []string{".nds"}},
	{ID: "n64", Name: "Nintendo 64", Label: "N64", Glyph: "emu-n64", Edge: "nintendo-64",
		Terms: []string{"n64", "nintendo 64"}, Exts: []string{".n64", ".z64", ".v64"}},
	{ID: "md", Name: "Mega Drive", Label: "Mega Drive", Glyph: "emu-genesis", Edge: "sega-genesis",
		Terms: []string{"genesis", "mega drive", "megadrive"}, Exts: []string{".md", ".gen", ".smd", ".bin"}},
	{ID: "sms", Name: "Master System", Label: "Master System", Glyph: "emu-sms", Edge: "sega-sms",
		Terms: []string{"master system", "sms"}, Exts: []string{".sms"}},
	{ID: "gg", Name: "Game Gear", Label: "Game Gear", Glyph: "emu-gg", Edge: "sega-gamegear",
		Terms: []string{"game gear", "gamegear", "gg"}, Exts: []string{".gg"}},
	{ID: "pce", Name: "PC Engine", Label: "PC Engine", Glyph: "emu-pce", Edge: "nec-pc-engine-turbografx-16",
		Terms: []string{"pc engine", "turbografx", "turbo grafx"}, Exts: []string{".pce"}},
	{ID: "ps1", Name: "PlayStation", Label: "PS1", Glyph: "emu-ps1",
		Terms: []string{"playstation", "ps1", "psx"}, Exts: []string{".chd", ".pbp", ".iso", ".cue", ".bin", ".img", ".m3u", ".ccd", ".sub"}},
	{ID: "psp", Name: "PlayStation Portable", Label: "PSP", Glyph: "emu-psp",
		Terms: []string{"playstation portable", "psp"}, Exts: []string{".iso", ".cso", ".pbp", ".chd"}},
	{ID: "saturn", Name: "Saturn", Label: "Saturn", Glyph: "emu-saturn", Edge: "sega-saturn",
		Terms: []string{"sega saturn", "saturn"}, Exts: []string{".chd", ".cue", ".bin", ".iso", ".m3u"}},
	{ID: "dc", Name: "Dreamcast", Label: "Dreamcast", Glyph: "emu-dc", Edge: "sega-dreamcast",
		Terms: []string{"dreamcast"}, Exts: []string{".chd", ".cdi", ".gdi", ".cue", ".bin", ".m3u"}},
	{ID: "gc", Name: "GameCube", Label: "GameCube", Glyph: "emu-gc", Edge: "nintendo-gamecube",
		Terms: []string{"gamecube", "game cube"}, Exts: []string{".rvz", ".iso", ".gcz", ".ciso", ".wia", ".gcm", ".tgc", ".dol", ".elf", ".m3u"}},
}

// romdlEdgeSlugs maps EdgeEmu slugs that share a console with a row above.
var romdlEdgeSlugs = map[string]string{
	"nintendo-fds":                   "nes",
	"nec-pc-engine-supergrafx":       "pce",
	"nec-pc-engine-cd-turbografx-cd": "pce",
}

// romdlResult is one downloadable game.
type romdlResult struct {
	ID          string
	Source      string
	SourceID    string
	Title       string
	ConsoleID   string
	ConsoleName string
	Folder      string
	Glyph       string
	FileName    string
	Ext         string
	Size        int64
	SizeLabel   string
	URL         string
	PageURL     string
	NameHint    string
	Hash        string
	Extra       string
	Desc        string
}

func (r *romdlResult) subtitle() string {
	parts := []string{r.Source}
	if r.SizeLabel != "" {
		parts = append(parts, r.SizeLabel)
	}
	if r.ConsoleName != "" {
		parts = append(parts, r.ConsoleName)
	}
	return strings.Join(parts, " · ")
}

// romdlState is the screen's main-thread state.
type romdlState struct {
	visit tbxVisit
	nav   tbxNav

	console  int // -1 all, else index in romdlConsoles
	source   int
	viewMode int
	query    string
	// loadedQuery is the query the results below were fetched for; while
	// query differs (the player is typing) the list narrows locally.
	loadedQuery string

	results   []*romdlResult
	view      []*romdlResult
	byID      map[string]*romdlResult
	loading   bool
	loadErr   string
	loadNote  string
	loadGen   uint64
	loadedAt  time.Time
	loadedKey string

	dirty     bool
	lastFrame time.Time
	// embedded is true while the Games library's console page hosts the
	// downloader in its Download ROMs tab (game_library_tabs.go): leaving for
	// the browser or Wi-Fi then closes the library first.
	embedded bool
}

var romdl = romdlState{console: -1}

// ── Consoles ─────────────────────────────────────────────────────────────

func romdlConsoleByID(id string) (romdlConsole, bool) {
	for _, c := range romdlConsoles {
		if c.ID == id {
			return c, true
		}
	}
	return romdlConsole{}, false
}

func romdlConsoleByEdge(slug string) (romdlConsole, bool) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if id, ok := romdlEdgeSlugs[slug]; ok {
		return romdlConsoleByID(id)
	}
	for _, c := range romdlConsoles {
		if c.Edge != "" && c.Edge == slug {
			return c, true
		}
	}
	return romdlConsole{}, false
}

func romdlConsoleFolder(con romdlConsole) string {
	if sys, ok := rommSystemByID(con.ID); ok && sys.Folder != "" {
		return sys.Folder
	}
	return strings.ToUpper(con.ID)
}

func romdlExtIn(list []string, ext string) bool {
	for _, e := range list {
		if strings.EqualFold(e, ext) {
			return true
		}
	}
	return false
}

// romdlUniqueExtConsoles maps an extension only one console uses to it. A
// shared extension (.bin, .iso, .zip …) cannot say which console it is for.
var romdlUniqueExtConsoles = sync.OnceValue(func() map[string]romdlConsole {
	out := map[string]romdlConsole{}
	count := map[string]int{}
	for _, c := range romdlConsoles {
		for _, e := range c.Exts {
			e = strings.ToLower(e)
			count[e]++
			out[e] = c
		}
	}
	for e, n := range count {
		if n != 1 {
			delete(out, e)
		}
	}
	return out
})

func romdlConsoleByUniqueExt(ext string) (romdlConsole, bool) {
	c, ok := romdlUniqueExtConsoles()[strings.ToLower(ext)]
	return c, ok
}

// romdlTargetDir is the console's Roms folder: one the card already uses for
// it, else the firmware's own folder name under the first Roms root.
func romdlTargetDir(con romdlConsole) (string, error) {
	sys, ok := rommSystemByID(con.ID)
	if !ok {
		return "", errors.New("unknown console")
	}
	_, targets := rommDefaultRoots()
	root := strings.TrimSpace(targets.Roms)
	if root == "" {
		root = rommPickRomsRoot(romLibraryRoots())
	}
	if root == "" {
		return "", errors.New("there is no Roms folder on the card")
	}
	dir := rommTargetFolder(root, sys, rommListDirs(root))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", dir, err)
	}
	return dir, nil
}

// ── HTTP ─────────────────────────────────────────────────────────────────

// romdlClient is the downloader's HTTP client: https redirects only, the
// shared firmware-friendly transport.
func romdlClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: ytTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" {
				return errors.New("the site redirected to an insecure address")
			}
			return nil
		}}
}

func romdlReadAnswer(resp *http.Response, max int64) ([]byte, error) {
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > max {
		return nil, errors.New("the answer was too large")
	}
	return raw, nil
}

func romdlStatusError(site string, status int) error {
	switch status {
	case http.StatusNotFound:
		return fmt.Errorf("%s no longer has that page", site)
	case http.StatusForbidden, http.StatusUnauthorized:
		return fmt.Errorf("%s refused the request", site)
	case http.StatusTooManyRequests:
		return fmt.Errorf("%s asks to slow down — try again in a minute", site)
	}
	return fmt.Errorf("%s answered %d", site, status)
}

func romdlGet(ctx context.Context, client *http.Client, rawURL string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", romdlUserAgent)
	req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, romdlNetError(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, romdlStatusError(romdlHost(rawURL), resp.StatusCode)
	}
	return romdlReadAnswer(resp, max)
}

func romdlPostForm(ctx context.Context, client *http.Client, rawURL string, form url.Values, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", romdlUserAgent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, romdlNetError(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, romdlStatusError(romdlHost(rawURL), resp.StatusCode)
	}
	return romdlReadAnswer(resp, max)
}

func romdlHost(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "the site"
	}
	return strings.TrimPrefix(u.Host, "www.")
}

func romdlNetError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		if errors.Is(ue.Err, context.Canceled) {
			return context.Canceled
		}
		return ue.Err
	}
	return err
}

// ── EdgeEmu ──────────────────────────────────────────────────────────────

// romdlEdgeBrowse is EdgeEmu's 10 random picks for a console.
func romdlEdgeBrowse(ctx context.Context, client *http.Client, con romdlConsole) ([]*romdlResult, error) {
	if con.Edge == "" {
		return nil, nil
	}
	body, err := romdlGet(ctx, client, "https://edgeemu.net/browse/"+con.Edge, romdlAnswerMax)
	if err != nil {
		return nil, err
	}
	return romdlParseEdge(body), nil
}

// romdlEdgePicks merges picks from four popular consoles for the All view.
func romdlEdgePicks(ctx context.Context, client *http.Client) ([]*romdlResult, error) {
	ids := []string{"gba", "snes", "nes", "md"}
	var mu sync.Mutex
	var all []*romdlResult
	var firstErr error
	var wg sync.WaitGroup
	for _, id := range ids {
		con, ok := romdlConsoleByID(id)
		if !ok {
			continue
		}
		wg.Add(1)
		go func(con romdlConsole) {
			defer wg.Done()
			res, err := romdlEdgeBrowse(ctx, client, con)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			all = append(all, res...)
		}(con)
	}
	wg.Wait()
	if len(all) == 0 && firstErr != nil {
		return nil, firstErr
	}
	if len(all) > romdlMaxResults {
		all = all[:romdlMaxResults]
	}
	return all, nil
}

// romdlEdgeSearch runs EdgeEmu's search form. system=all when no console is
// picked; each hit still carries its own console in its download path.
func romdlEdgeSearch(ctx context.Context, client *http.Client, con *romdlConsole, query string) ([]*romdlResult, error) {
	form := url.Values{"search": {query}}
	if con != nil && con.Edge != "" {
		form.Set("system", con.Edge)
	} else if con == nil {
		form.Set("system", "all")
	} else {
		return nil, nil
	}
	body, err := romdlPostForm(ctx, client, "https://edgeemu.net/search.php", form, romdlAnswerMax)
	if err != nil {
		return nil, err
	}
	res := romdlParseEdge(body)
	if len(res) > 0 {
		return res, nil
	}
	// EdgeEmu matches the whole query as one phrase, so "pokemon emerald"
	// misses "Pokemon - Emerald Version". Retry with its longest word and
	// keep the rows that carry every word of the query.
	words := strings.Fields(romdlLuceneClean(query))
	if len(words) < 2 {
		return nil, nil
	}
	term := ""
	for _, w := range words {
		if len(w) > len(term) {
			term = w
		}
	}
	form.Set("search", term)
	body, err = romdlPostForm(ctx, client, "https://edgeemu.net/search.php", form, romdlAnswerMax)
	if err != nil {
		return nil, err
	}
	all := romdlParseEdge(body)
	var matched []*romdlResult
	for _, r := range all {
		low := strings.ToLower(r.Title + " " + r.FileName)
		ok := true
		for _, w := range words {
			if !strings.Contains(low, w) {
				ok = false
				break
			}
		}
		if ok {
			matched = append(matched, r)
		}
	}
	if len(matched) > 0 {
		return matched, nil
	}
	return all, nil
}

// romdlParseEdge reads EdgeEmu's browse and search pages: one <details> per
// game with data-name, a summary and a /download/<system>/<file> link.
func romdlParseEdge(body []byte) []*romdlResult {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	var out []*romdlResult
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "details" {
			if r := romdlEdgeDetail(n); r != nil {
				out = append(out, r)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}

func romdlEdgeDetail(details *xhtml.Node) *romdlResult {
	fileName := strings.TrimSpace(romdlAttr(details, "data-name"))
	var href, title string
	var paras []string
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "summary":
				if title == "" {
					title = romdlCleanText(romdlNodeText(n))
				}
				return
			case "a":
				if href == "" {
					if h := strings.TrimSpace(romdlAttr(n, "href")); strings.Contains(h, "/download/") {
						href = h
					}
				}
			case "p":
				if t := romdlCleanText(romdlNodeText(n)); t != "" {
					paras = append(paras, t)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(details)
	if href == "" {
		return nil
	}
	base, err := url.Parse("https://edgeemu.net")
	if err != nil {
		return nil
	}
	ref, err := url.Parse(href)
	if err != nil {
		return nil
	}
	full := base.ResolveReference(ref)
	segs := strings.Split(strings.Trim(full.Path, "/"), "/")
	if len(segs) < 3 || segs[0] != "download" {
		return nil
	}
	slug := strings.ToLower(segs[1])
	con, ok := romdlConsoleByEdge(slug)
	if !ok {
		return nil
	}
	if fileName == "" {
		fileName = path.Base(full.Path)
	}
	fileName = path.Base(strings.ReplaceAll(fileName, "\\", "/"))
	if fileName == "" || fileName == "." || fileName == "/" {
		return nil
	}
	ext := strings.ToLower(path.Ext(fileName))
	if title == "" {
		title = strings.TrimSuffix(fileName, path.Ext(fileName))
	}
	var sizeRaw, unpacked, hash, system string
	for _, p := range paras {
		low := strings.ToLower(p)
		switch {
		case strings.Contains(low, "unpacked size"):
			unpacked = romdlAfterColon(p)
		case strings.Contains(low, "hash"):
			hash = romdlAfterColon(p)
		case strings.Contains(low, "system"):
			system = romdlAfterColon(p)
		case strings.Contains(low, "download"):
			sizeRaw = romdlEdgeSizeToken(p)
		}
	}
	size := romdlParseSize(sizeRaw)
	extra := []string{}
	if unpacked != "" {
		extra = append(extra, "unpacked "+unpacked)
	}
	if system != "" {
		extra = append(extra, system)
	}
	return &romdlResult{
		ID:          "edge:" + full.String(),
		Source:      "EdgeEmu",
		SourceID:    "edge",
		Title:       title,
		ConsoleID:   con.ID,
		ConsoleName: con.Name,
		Folder:      romdlConsoleFolder(con),
		Glyph:       con.Glyph,
		FileName:    fileName,
		Ext:         ext,
		Size:        size,
		SizeLabel:   romdlSizeLabel(size, sizeRaw),
		URL:         full.String(),
		PageURL:     "https://edgeemu.net/browse/" + slug,
		NameHint:    strings.TrimSuffix(fileName, path.Ext(fileName)),
		Hash:        hash,
		Extra:       strings.Join(extra, " · "),
	}
}

func romdlAttr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func romdlNodeText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func romdlCleanText(s string) string {
	s = html.UnescapeString(s)
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func romdlAfterColon(s string) string {
	if i := strings.IndexByte(s, ':'); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return ""
}

// romdlEdgeSizeToken pulls "1.08m" out of "download (1.08m, 82 DLs)".
func romdlEdgeSizeToken(p string) string {
	i := strings.IndexByte(p, '(')
	if i < 0 {
		return ""
	}
	inner := p[i+1:]
	if j := strings.IndexByte(inner, ','); j >= 0 {
		inner = inner[:j]
	} else if j := strings.IndexByte(inner, ')'); j >= 0 {
		inner = inner[:j]
	}
	return strings.TrimSpace(inner)
}

func romdlParseSize(s string) int64 {
	s = strings.ToLower(strings.TrimSpace(s))
	i := 0
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == '.') {
		i++
	}
	if i == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0
	}
	unit := strings.TrimSpace(s[i:])
	mult := float64(1)
	switch {
	case strings.HasPrefix(unit, "t"):
		mult = 1 << 40
	case strings.HasPrefix(unit, "g"):
		mult = 1 << 30
	case strings.HasPrefix(unit, "m"):
		mult = 1 << 20
	case strings.HasPrefix(unit, "k"):
		mult = 1 << 10
	}
	return int64(f * mult)
}

func romdlSizeLabel(size int64, raw string) string {
	if size > 0 {
		return humanBytes(size)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return raw
}

// ── Internet Archive ─────────────────────────────────────────────────────

type romdlFlexStrings []string

// UnmarshalJSON accepts a string or an array of strings: Archive metadata
// uses both shapes for subject, creator and description.
func (s *romdlFlexStrings) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*s = nil
		return nil
	}
	if b[0] == '[' {
		var arr []string
		if err := json.Unmarshal(b, &arr); err == nil {
			*s = arr
			return nil
		}
		var anyArr []interface{}
		if err := json.Unmarshal(b, &anyArr); err != nil {
			*s = nil
			return nil
		}
		arr = arr[:0]
		for _, v := range anyArr {
			if str, ok := v.(string); ok {
				arr = append(arr, str)
			}
		}
		*s = arr
		return nil
	}
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*s = []string{one}
		return nil
	}
	var num float64
	if err := json.Unmarshal(b, &num); err == nil {
		*s = []string{strconv.FormatFloat(num, 'f', -1, 64)}
		return nil
	}
	*s = nil
	return nil
}

type romdlArchiveFile struct {
	Name   string `json:"name"`
	Size   string `json:"size"`
	Format string `json:"format"`
	MD5    string `json:"md5"`
	CRC32  string `json:"crc32"`
	Source string `json:"source"`
}

type romdlArchiveMeta struct {
	Metadata struct {
		Title       string           `json:"title"`
		Subject     romdlFlexStrings `json:"subject"`
		Creator     romdlFlexStrings `json:"creator"`
		Description romdlFlexStrings `json:"description"`
	} `json:"metadata"`
	Files []romdlArchiveFile `json:"files"`
}

type romdlArchiveSearchDoc struct {
	Identifier string `json:"identifier"`
	Title      string `json:"title"`
}

type romdlArchiveSearchAnswer struct {
	Response struct {
		Docs []romdlArchiveSearchDoc `json:"docs"`
	} `json:"response"`
}

// romdlLuceneClean keeps only what a title search needs, so punctuation in a
// game name cannot change the query's meaning.
func romdlLuceneClean(s string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) > 80 {
		out = strings.TrimSpace(out[:80])
	}
	return out
}

func romdlArchiveQuery(con *romdlConsole, query string) string {
	q := romdlLuceneClean(query)
	if q == "" {
		return ""
	}
	base := "mediatype:software AND (title:(" + q + ") OR identifier:(" + q + "))"
	if con == nil {
		return base
	}
	var ors []string
	for _, term := range con.Terms {
		t := romdlLuceneClean(term)
		if t == "" {
			continue
		}
		if strings.Contains(t, " ") {
			ors = append(ors, `title:("`+t+`")`, `subject:("`+t+`")`)
		} else {
			ors = append(ors, `title:(`+t+`)`, `subject:(`+t+`)`, `identifier:(`+t+`)`)
		}
	}
	if len(ors) == 0 {
		return base
	}
	return base + " AND (" + strings.Join(ors, " OR ") + ")"
}

func romdlArchiveSearchDocs(ctx context.Context, client *http.Client, q string) ([]romdlArchiveSearchDoc, error) {
	if q == "" {
		return nil, nil
	}
	v := url.Values{}
	v.Set("q", q)
	v.Add("fl[]", "identifier")
	v.Add("fl[]", "title")
	v.Set("rows", strconv.Itoa(romdlArchiveRows))
	v.Set("page", "1")
	v.Set("output", "json")
	v.Add("sort[]", "downloads desc")
	raw, err := romdlGet(ctx, client, "https://archive.org/advancedsearch.php?"+v.Encode(), romdlAnswerMax)
	if err != nil {
		return nil, err
	}
	var ans romdlArchiveSearchAnswer
	if err := json.Unmarshal(raw, &ans); err != nil {
		return nil, errors.New("the Archive's answer could not be read")
	}
	return ans.Response.Docs, nil
}

func romdlArchiveMetadata(ctx context.Context, client *http.Client, id string) (*romdlArchiveMeta, error) {
	raw, err := romdlGet(ctx, client, "https://archive.org/metadata/"+url.PathEscape(id), romdlAnswerMax)
	if err != nil {
		return nil, err
	}
	var m romdlArchiveMeta
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errors.New("the item's metadata could not be read")
	}
	return &m, nil
}

func romdlArchiveSearch(ctx context.Context, client *http.Client, con *romdlConsole, query string) ([]*romdlResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, nil
	}
	q := romdlArchiveQuery(con, query)
	docs, err := romdlArchiveSearchDocs(ctx, client, q)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 && con != nil {
		// Some items do not name their console in the title or subject; retry
		// without that filter and let the file extensions decide.
		docs, err = romdlArchiveSearchDocs(ctx, client, romdlArchiveQuery(nil, query))
		if err != nil {
			return nil, err
		}
	}
	if len(docs) == 0 {
		return nil, nil
	}
	out := make([]*romdlResult, len(docs))
	sem := make(chan struct{}, romdlMetaWorkers)
	var wg sync.WaitGroup
	for i, doc := range docs {
		wg.Add(1)
		go func(i int, doc romdlArchiveSearchDoc) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			out[i] = romdlArchiveResult(ctx, client, con, doc)
		}(i, doc)
	}
	wg.Wait()
	res := make([]*romdlResult, 0, len(out))
	seen := map[string]bool{}
	for _, r := range out {
		if r == nil || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		res = append(res, r)
		if len(res) >= romdlMaxResults {
			break
		}
	}
	return res, nil
}

func romdlArchiveResult(ctx context.Context, client *http.Client, con *romdlConsole, doc romdlArchiveSearchDoc) *romdlResult {
	if strings.TrimSpace(doc.Identifier) == "" {
		return nil
	}
	meta, err := romdlArchiveMetadata(ctx, client, doc.Identifier)
	if err != nil || meta == nil || len(meta.Files) == 0 {
		return nil
	}
	title := romdlCleanText(meta.Metadata.Title)
	if title == "" {
		title = romdlCleanText(doc.Title)
	}
	if title == "" {
		title = doc.Identifier
	}
	text := strings.Join([]string{
		doc.Identifier, doc.Title, meta.Metadata.Title,
		strings.Join(meta.Metadata.Subject, " "),
		strings.Join(meta.Metadata.Creator, " "),
	}, " ")
	var file romdlArchiveFile
	var picked romdlConsole
	ok := false
	if con != nil {
		picked = *con
		file, ok = romdlArchivePickFor(meta.Files, picked, text)
	} else {
		file, picked, ok = romdlArchivePickAny(meta.Files, text)
	}
	if !ok {
		return nil
	}
	size, _ := strconv.ParseInt(strings.TrimSpace(file.Size), 10, 64)
	if size > romdlMaxBytes {
		return nil
	}
	fileName := path.Base(strings.ReplaceAll(file.Name, "\\", "/"))
	ext := strings.ToLower(path.Ext(fileName))
	hint := strings.TrimSuffix(fileName, path.Ext(fileName))
	if hint == "" || !strings.ContainsAny(hint, " ()-") {
		if clean := romdlCleanName(title); clean != "" {
			hint = clean
		}
	}
	hash := ""
	if file.CRC32 != "" {
		hash = "CRC32 " + strings.ToUpper(file.CRC32)
	} else if file.MD5 != "" {
		hash = "MD5 " + strings.ToLower(file.MD5)
	}
	desc := ""
	if len(meta.Metadata.Description) > 0 {
		desc = romdlStripHTML(strings.Join(meta.Metadata.Description, " "))
	}
	page := "https://archive.org/details/" + url.PathEscape(doc.Identifier)
	download := "https://archive.org/download/" + url.PathEscape(doc.Identifier) + "/" + romdlEscapePath(file.Name)
	return &romdlResult{
		ID:          "ia:" + doc.Identifier + ":" + file.Name,
		Source:      "Internet Archive",
		SourceID:    "archive",
		Title:       title,
		ConsoleID:   picked.ID,
		ConsoleName: picked.Name,
		Folder:      romdlConsoleFolder(picked),
		Glyph:       picked.Glyph,
		FileName:    fileName,
		Ext:         ext,
		Size:        size,
		SizeLabel:   romdlSizeLabel(size, file.Size),
		URL:         download,
		PageURL:     page,
		NameHint:    hint,
		Hash:        hash,
		Extra:       "from archive.org",
		Desc:        desc,
	}
}

func romdlEscapePath(name string) string {
	parts := strings.Split(strings.ReplaceAll(name, "\\", "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

var romdlTagRe = regexp.MustCompile(`<[^>]*>`)

func romdlStripHTML(s string) string {
	s = romdlTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > 420 {
		s = strings.TrimSpace(string(r[:420])) + "…"
	}
	return s
}

func romdlArchiveJunk(name, ext string) bool {
	base := strings.ToLower(path.Base(strings.ReplaceAll(name, "\\", "/")))
	if base == "" || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "__") {
		return true
	}
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".svg", ".ico",
		".txt", ".nfo", ".xml", ".sqlite", ".torrent", ".pdf", ".doc", ".docx",
		".mp4", ".mp3", ".ogg", ".flac", ".wav", ".exe", ".dll", ".apk", ".ipa",
		".html", ".htm", ".css", ".js", ".json", ".md", ".rtf", ".dat", ".db",
		".sav", ".srm", ".state", ".cfg", ".ini", ".log", ".sfv":
		return true
	}
	for _, suffix := range []string{"_meta.xml", "_files.xml", "_meta.sqlite", "_archive.torrent", "_reviews.xml", "_thumb.jpg"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

// romdlTermInText matches term as a word or phrase, so "gb" does not match
// "gbc" and "nes" does not match "lines".
func romdlTermInText(low, term string) bool {
	if term == "" {
		return false
	}
	for from := 0; from < len(low); {
		i := strings.Index(low[from:], term)
		if i < 0 {
			return false
		}
		i += from
		beforeOK := i == 0 || !romdlAlnum(low[i-1])
		end := i + len(term)
		afterOK := end >= len(low) || !romdlAlnum(low[end])
		if beforeOK && afterOK {
			return true
		}
		from = i + 1
	}
	return false
}

func romdlAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func romdlConsoleFromText(text string) (romdlConsole, bool) {
	low := strings.ToLower(text)
	bestLen := 0
	var best romdlConsole
	for _, con := range romdlConsoles {
		for _, term := range con.Terms {
			if !romdlTermInText(low, term) {
				continue
			}
			if len(term) > bestLen {
				bestLen = len(term)
				best = con
			}
		}
	}
	return best, bestLen > 0
}

func romdlTextMentionsConsole(text string, con romdlConsole) bool {
	if c, ok := romdlConsoleFromText(text); ok && c.ID == con.ID {
		return true
	}
	low := strings.ToLower(text)
	for _, term := range con.Terms {
		if romdlTermInText(low, term) {
			return true
		}
	}
	return false
}

// romdlArchivePickFor chooses the best file of an item for a chosen console.
// A raw image beats an archive; a bare track or sheet is a last resort.
func romdlArchivePickFor(files []romdlArchiveFile, con romdlConsole, text string) (romdlArchiveFile, bool) {
	bestScore := 0
	var best romdlArchiveFile
	for _, f := range files {
		ext := strings.ToLower(path.Ext(f.Name))
		if ext == "" || romdlArchiveJunk(f.Name, ext) {
			continue
		}
		score := 0
		switch {
		case romdlExtIn(con.Exts, ext):
			score = 100
			switch ext {
			case ".zip", ".7z":
				score = 60
			case ".bin":
				if con.ID != "md" {
					score = 20
				}
			case ".cue", ".ccd", ".sub", ".img", ".m3u", ".gdi":
				score = 20
			case ".iso":
				if con.ID == "ps1" || con.ID == "saturn" || con.ID == "dc" {
					score = 80
				}
			}
		case ext == ".zip" || ext == ".7z":
			if romdlTextMentionsConsole(text, con) {
				score = 55
			}
		}
		if score > bestScore || (score == bestScore && score > 0 && (best.Name == "" || f.Name < best.Name)) {
			best, bestScore = f, score
		}
	}
	return best, bestScore > 0
}

// romdlArchivePickAny is romdlArchivePickFor when the console is All: the
// file's extension or the item's words say which console it belongs to.
func romdlArchivePickAny(files []romdlArchiveFile, text string) (romdlArchiveFile, romdlConsole, bool) {
	bestScore := 0
	var best romdlArchiveFile
	var bestCon romdlConsole
	for _, f := range files {
		ext := strings.ToLower(path.Ext(f.Name))
		if ext == "" || romdlArchiveJunk(f.Name, ext) {
			continue
		}
		var con romdlConsole
		ok := false
		score := 0
		if c, unique := romdlConsoleByUniqueExt(ext); unique {
			con, ok, score = c, true, 100
			if ext == ".bin" || ext == ".cue" || ext == ".gdi" || ext == ".m3u" || ext == ".ccd" || ext == ".sub" || ext == ".img" {
				score = 20
			}
		} else if ext == ".zip" || ext == ".7z" || ext == ".chd" || ext == ".iso" || ext == ".pbp" || ext == ".cso" {
			if c, found := romdlConsoleFromText(text); found {
				con, ok = c, true
				if ext == ".zip" || ext == ".7z" {
					score = 55
				} else {
					score = 60
				}
			}
		}
		if ok && (score > bestScore || (score == bestScore && (best.Name == "" || f.Name < best.Name))) {
			best, bestCon, bestScore = f, con, score
		}
	}
	return best, bestCon, bestScore > 0
}

// ── Search orchestration ─────────────────────────────────────────────────

type romdlCacheEntry struct {
	results []*romdlResult
	err     string
	at      time.Time
}

var romdlCache = map[string]romdlCacheEntry{}

func romdlCacheKey(con int, source int, query string) string {
	id := "all"
	if con >= 0 && con < len(romdlConsoles) {
		id = romdlConsoles[con].ID
	}
	return strconv.Itoa(source) + "|" + id + "|" + strings.ToLower(strings.TrimSpace(query))
}

// romdlLoad fetches the current console/source/query, or serves a fresh
// cached answer. force ignores the cache (the Try again button and a fresh
// Search submit).
func romdlLoad(force bool) {
	conIdx, source, query := romdl.console, romdl.source, strings.TrimSpace(romdl.query)
	key := romdlCacheKey(conIdx, source, query)
	if !force {
		if e, ok := romdlCache[key]; ok && time.Since(e.at) < romdlCacheTTL {
			romdlApplyLoaded(key, query, e.results, e.err, "")
			return
		}
	}
	romdl.loadGen++
	gen := romdl.loadGen
	romdl.loading = true
	romdl.loadErr = ""
	romdl.loadNote = ""
	romdl.loadedKey = key
	romdl.loadedAt = time.Now()
	romdl.dirty = true

	var con *romdlConsole
	if conIdx >= 0 && conIdx < len(romdlConsoles) {
		c := romdlConsoles[conIdx]
		con = &c
	}
	if !IsOnline() {
		if e, ok := romdlCache[key]; ok {
			romdlApplyLoaded(key, query, e.results, e.err, "Offline — showing saved results")
			return
		}
		romdlApplyLoaded(key, query, nil, "You are offline — connect to Wi-Fi and try again", "")
		return
	}

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("romdl", "search failed: %v", r)
				tbxPost(func() {
					if gen != romdl.loadGen {
						return
					}
					romdl.loading = false
					romdl.loadErr = "The search failed — try again"
					romdl.dirty = true
				})
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), romdlArchiveTimeout)
		defer cancel()
		edgeClient := romdlClient(romdlEdgeTimeout)
		archiveClient := romdlClient(romdlArchiveTimeout)

		var edgeRes, archiveRes []*romdlResult
		var edgeErr, archiveErr error
		var wg sync.WaitGroup
		wantEdge := source == romdlSrcAll || source == romdlSrcEdge
		wantArchive := source == romdlSrcAll || source == romdlSrcArchive
		if wantEdge {
			wg.Add(1)
			go func() {
				defer wg.Done()
				switch {
				case query != "":
					edgeRes, edgeErr = romdlEdgeSearch(ctx, edgeClient, con, query)
				case con == nil:
					edgeRes, edgeErr = romdlEdgePicks(ctx, edgeClient)
				case con.Edge == "":
					edgeRes, edgeErr = nil, nil
				default:
					edgeRes, edgeErr = romdlEdgeBrowse(ctx, edgeClient, *con)
				}
			}()
		}
		if wantArchive {
			wg.Add(1)
			go func() {
				defer wg.Done()
				archiveRes, archiveErr = romdlArchiveSearch(ctx, archiveClient, con, query)
			}()
		}
		wg.Wait()

		results := make([]*romdlResult, 0, len(edgeRes)+len(archiveRes))
		seen := map[string]bool{}
		add := func(list []*romdlResult) {
			for _, r := range list {
				if r == nil || seen[r.ID] {
					continue
				}
				seen[r.ID] = true
				results = append(results, r)
				if len(results) >= romdlMaxResults {
					return
				}
			}
		}
		if wantEdge {
			add(edgeRes)
		}
		if wantArchive && len(results) < romdlMaxResults {
			// Skip Archive duplicates of an EdgeEmu title (same console and
			// normalised name) so the list reads as one shelf, not two.
			have := map[string]bool{}
			for _, r := range results {
				have[romdlTitleKey(r)] = true
			}
			filtered := archiveRes[:0]
			for _, r := range archiveRes {
				if r != nil && !have[romdlTitleKey(r)] {
					filtered = append(filtered, r)
				}
			}
			add(filtered)
		}

		errText := ""
		note := ""
		switch {
		case wantEdge && wantArchive:
			if edgeErr != nil && archiveErr != nil {
				errText = romdlJoinErrors(edgeErr, archiveErr)
			} else if edgeErr != nil {
				note = "EdgeEmu could not be reached — showing Internet Archive"
			} else if archiveErr != nil {
				note = "Internet Archive could not be reached — showing EdgeEmu"
			}
		case wantEdge && edgeErr != nil:
			errText = firstLine(edgeErr.Error())
		case wantArchive && archiveErr != nil:
			errText = firstLine(archiveErr.Error())
		}
		if len(results) == 0 && con != nil && con.Edge == "" && source != romdlSrcArchive {
			if query == "" {
				note = "EdgeEmu has no " + con.Name + " games — press Search to look on Internet Archive"
			} else {
				note = "EdgeEmu has no " + con.Name + " games — switch source to Internet Archive or All sites"
			}
		}
		tbxPost(func() {
			if gen != romdl.loadGen {
				return
			}
			entry := romdlCacheEntry{results: results, at: time.Now()}
			if errText != "" {
				entry = romdlCacheEntry{err: errText, at: time.Now()}
			}
			romdlCache[key] = entry
			if len(romdlCache) > 24 {
				romdlCache = map[string]romdlCacheEntry{key: entry}
			}
			romdlApplyLoaded(key, query, results, errText, note)
		})
	}()
}

func romdlJoinErrors(a, b error) string {
	msgA, msgB := firstLine(a.Error()), firstLine(b.Error())
	if msgA == msgB {
		return msgA
	}
	return msgA + "; " + msgB
}

func romdlTitleKey(r *romdlResult) string {
	base := strings.ToLower(r.Title)
	if i := strings.IndexByte(base, '('); i > 0 {
		base = base[:i]
	}
	var b strings.Builder
	for _, c := range base {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
	}
	return r.ConsoleID + "|" + b.String()
}

// romdlApplyLoaded installs a search's answer on the main thread.
func romdlApplyLoaded(key, query string, results []*romdlResult, errText, note string) {
	romdl.loading = false
	romdl.loadedKey = key
	romdl.loadedQuery = query
	romdl.loadErr = errText
	romdl.loadNote = note
	romdl.loadedAt = time.Now()
	romdl.results = results
	romdl.byID = make(map[string]*romdlResult, len(results))
	for _, r := range results {
		romdl.byID[r.ID] = r
	}
	romdlRebuildView()
	romdl.dirty = true
	if romdl.nav.focus != "" && !romdlFocusExists(romdl.nav.focus) {
		romdl.nav.focus = ""
	}
}

func romdlFocusExists(id string) bool {
	if strings.HasPrefix(id, "r:") {
		_, ok := romdl.byID[id[2:]]
		return ok
	}
	return true
}

// romdlRebuildView narrows the loaded results by the typed query while it
// differs from the one they were fetched for. Main thread only, called when
// the query or the results change rather than on every frame.
func romdlRebuildView() {
	if romdl.query == "" || strings.EqualFold(strings.TrimSpace(romdl.query), strings.TrimSpace(romdl.loadedQuery)) {
		romdl.view = romdl.results
		return
	}
	words := strings.Fields(strings.ToLower(romdl.query))
	if len(words) == 0 {
		romdl.view = romdl.results
		return
	}
	out := make([]*romdlResult, 0, len(romdl.results))
	for _, r := range romdl.results {
		hay := strings.ToLower(r.Title + " " + r.FileName + " " + r.ConsoleName)
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if match {
			out = append(out, r)
		}
	}
	romdl.view = out
}

// romdlVisible is the list the screen shows.
func romdlVisible() []*romdlResult { return romdl.view }

func romdlStepConsole(dir int) {
	n := len(romdlConsoles) + 1
	cur := romdl.console + 1 // -1 -> 0 (All), 0 -> 1 (first console)
	next := (cur + dir + n) % n
	romdl.console = next - 1
	romdl.dirty = true
	romdlLoad(false)
	PlayNavSound()
}

func romdlSetQuery(text string) {
	if romdl.query == text {
		return
	}
	romdl.query = text
	romdlRebuildView()
	romdl.dirty = true
}

func romdlSearchSubmit() {
	romdl.query = strings.TrimSpace(romdl.query)
	romdl.dirty = true
	romdlLoad(true)
}

func romdlClearSearch() {
	if romdl.query == "" && romdl.loadedQuery == "" {
		return
	}
	romdl.query = ""
	romdl.loadedQuery = ""
	romdlRebuildView()
	romdl.dirty = true
	romdlLoad(false)
}

// ── Download jobs ────────────────────────────────────────────────────────

type romdlJobState int

const (
	romdlJobQueued romdlJobState = iota
	romdlJobWorking
	romdlJobDone
	romdlJobFailed
)

type romdlJob struct {
	ID     string
	Title  string
	Folder string
	State  romdlJobState
	Done   int64
	Total  int64
	Err    string
	Path   string
	res    romdlResult
}

var romdlJobs struct {
	mu      sync.Mutex
	byID    map[string]*romdlJob
	queue   []*romdlJob
	running bool
}

func romdlJobFor(id string) (romdlJob, bool) {
	romdlJobs.mu.Lock()
	defer romdlJobs.mu.Unlock()
	j, ok := romdlJobs.byID[id]
	if !ok {
		return romdlJob{}, false
	}
	return *j, true
}

func romdlActiveJobs() (n int, pct int, title string) {
	romdlJobs.mu.Lock()
	defer romdlJobs.mu.Unlock()
	for _, j := range romdlJobs.byID {
		if j.State != romdlJobQueued && j.State != romdlJobWorking {
			continue
		}
		n++
		if j.State == romdlJobWorking {
			title = j.Title
			if j.Total > 0 {
				pct = int(j.Done * 100 / j.Total)
			}
		}
	}
	return n, pct, title
}

func romdlEnqueue(res *romdlResult) {
	if res == nil {
		return
	}
	romdlJobs.mu.Lock()
	if romdlJobs.byID == nil {
		romdlJobs.byID = map[string]*romdlJob{}
	}
	if old := romdlJobs.byID[res.ID]; old != nil && (old.State == romdlJobQueued || old.State == romdlJobWorking) {
		romdlJobs.mu.Unlock()
		ShowToast("That game is already downloading", ToastKindInfo)
		return
	}
	job := &romdlJob{ID: res.ID, Title: res.Title, Folder: res.Folder, State: romdlJobQueued, res: *res}
	romdlJobs.byID[res.ID] = job
	romdlJobs.queue = append(romdlJobs.queue, job)
	start := !romdlJobs.running
	if start {
		romdlJobs.running = true
	}
	romdlJobs.mu.Unlock()
	PlayActivateSound()
	if start {
		ShowToast("Downloading "+res.Title+" — see the progress card", ToastKindInfo)
		go romdlWorker()
	} else {
		ShowToast("Queued: "+res.Title, ToastKindInfo)
	}
	romdl.dirty = true
}

func romdlWorker() {
	for {
		romdlJobs.mu.Lock()
		var job *romdlJob
		if len(romdlJobs.queue) > 0 {
			job = romdlJobs.queue[0]
			romdlJobs.queue = romdlJobs.queue[1:]
			job.State = romdlJobWorking
		}
		if job == nil {
			romdlJobs.running = false
			romdlJobs.mu.Unlock()
			return
		}
		romdlJobs.mu.Unlock()

		romdlRunJob(job)

		romdlJobs.mu.Lock()
		if job.State == romdlJobWorking {
			job.State = romdlJobFailed
			job.Err = "The download stopped"
		}
		romdlJobs.mu.Unlock()
		tbxPost(func() { romdl.dirty = true; requestFrameEvery(100) })
	}
}

func romdlJobFail(job *romdlJob, gen uint64, msg string, aborted bool) {
	romdlJobs.mu.Lock()
	job.State = romdlJobFailed
	job.Err = msg
	romdlJobs.mu.Unlock()
	if gen != 0 {
		if aborted {
			installBarAbortRun(gen)
		} else {
			installBarFailRun(gen, msg)
		}
	}
	tbxPost(func() {
		romdl.dirty = true
		if !aborted {
			ShowToast(msg, ToastKindWarning)
		}
	})
}

func romdlRunJob(job *romdlJob) {
	res := job.res
	con, ok := romdlConsoleByID(res.ConsoleID)
	if !ok {
		romdlJobFail(job, 0, "This console is not supported", true)
		return
	}
	dir, err := romdlTargetDir(con)
	if err != nil {
		romdlJobFail(job, 0, "Could not open the "+con.Name+" folder: "+firstLine(err.Error()), true)
		return
	}
	gen, runCtx := installBarBeginRun(romdlCleanName(res.NameHint))
	ctx, cancel := context.WithTimeout(runCtx, 60*time.Minute)
	defer cancel()

	client := romdlClient(0)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.URL, nil)
	if err != nil {
		romdlJobFail(job, gen, "That download address is not valid", false)
		return
	}
	req.Header.Set("User-Agent", romdlUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			romdlJobFail(job, gen, "Download cancelled", true)
			return
		}
		romdlJobFail(job, gen, "Could not reach "+res.Source+": "+firstLine(romdlNetError(err).Error()), false)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		romdlJobFail(job, gen, romdlStatusError(res.Source, resp.StatusCode).Error(), false)
		return
	}
	total := resp.ContentLength
	if total > romdlMaxBytes {
		romdlJobFail(job, gen, "That file is larger than 4 GB", false)
		return
	}
	if err := romdlCheckSpace(dir, total); err != nil {
		romdlJobFail(job, gen, err.Error(), false)
		return
	}
	tmp, err := os.CreateTemp(dir, ".jukahub-rom-*.part")
	if err != nil {
		romdlJobFail(job, gen, "Could not write to the card: "+firstLine(err.Error()), false)
		return
	}
	tmpName := tmp.Name()
	keepTemp := false
	defer func() {
		if !keepTemp {
			os.Remove(tmpName)
		}
	}()
	installBarUpdateRun(gen, installPhaseDownload, 0, total)
	romdlJobs.mu.Lock()
	job.Total = total
	romdlJobs.mu.Unlock()

	buf := make([]byte, 64<<10)
	var done int64
	lastReport := time.Time{}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			done += int64(n)
			if done > romdlMaxBytes {
				romdlJobFail(job, gen, "That file is larger than 4 GB", false)
				return
			}
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				romdlJobFail(job, gen, "Could not write to the card: "+firstLine(werr.Error()), false)
				return
			}
			romdlJobs.mu.Lock()
			job.Done = done
			romdlJobs.mu.Unlock()
			if time.Since(lastReport) >= 200*time.Millisecond {
				lastReport = time.Now()
				installBarUpdateRun(gen, installPhaseDownload, done, total)
				requestFrameEvery(100)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if ctx.Err() != nil {
				romdlJobFail(job, gen, "Download cancelled", true)
				return
			}
			romdlJobFail(job, gen, "The download was interrupted — try again", false)
			return
		}
	}
	if err := tmp.Sync(); err != nil {
		romdlJobFail(job, gen, "Could not write to the card: "+firstLine(err.Error()), false)
		return
	}
	if err := tmp.Close(); err != nil {
		romdlJobFail(job, gen, "Could not write to the card: "+firstLine(err.Error()), false)
		return
	}
	if total > 0 && done != total {
		romdlJobFail(job, gen, "The download stopped early — try again", false)
		return
	}
	installBarUpdateRun(gen, installPhaseExtract, done, done)
	final, err := romdlInstallFile(ctx, tmpName, res, con, dir)
	if err != nil {
		romdlJobFail(job, gen, firstLine(err.Error()), false)
		return
	}
	keepTemp = true
	os.Remove(tmpName)
	romdlJobs.mu.Lock()
	job.State = romdlJobDone
	job.Path = final
	job.Done = done
	romdlJobs.mu.Unlock()
	installBarDoneRun(gen)
	installBarDoneRunDetail(gen, "Saved in Roms/"+romdlConsoleFolder(con))
	tbxPost(func() {
		romdl.dirty = true
		refreshGameLibrary()
		ShowToast("Saved "+filepath.Base(final)+" in Roms/"+romdlConsoleFolder(con), ToastKindSuccess)
	})
}

func romdlCheckSpace(dir string, total int64) error {
	free, err := freeBytes(dir)
	if err != nil || free <= 0 {
		return nil
	}
	if free < romdlMinFreeBytes {
		return fmt.Errorf("not enough space: %s free", humanBytes(free))
	}
	if total > 0 && total > free-romdlMinFreeBytes {
		return fmt.Errorf("not enough space: needs %s, %s free", humanBytes(total), humanBytes(free))
	}
	return nil
}

// romdlCleanName turns a title into one safe file name on a FAT32 card and on
// Windows: no path separators, reserved characters or trailing dots.
func romdlCleanName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "game"
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	// A title that already ends in its ROM extension would get a second one.
	if c, ok := romdlConsoleByUniqueExt(strings.ToLower(ext)); ok && romdlExtIn(c.Exts, strings.ToLower(ext)) {
		name = stem
	} else if len(ext) > 5 || strings.ContainsAny(ext, " ()") {
		// The dot belonged to the title ("Dr. Mario"), not an extension.
		name = stem + ext
	}
	var b strings.Builder
	for _, r := range name {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte(' ')
		case '\n', '\r', '\t':
			b.WriteByte(' ')
		default:
			if r >= 0x20 && r != 0x7f {
				b.WriteRune(r)
			}
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	out = strings.TrimRight(out, ". ")
	runes := []rune(out)
	if len(runes) > 96 {
		out = strings.TrimSpace(string(runes[:96]))
	}
	if out == "" || out == "." || out == ".." {
		return "game"
	}
	base := strings.ToUpper(out)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		out = "_" + out
	}
	return out
}

// romdlInstallFile puts the downloaded temp file into the console's folder:
// a single-ROM zip or 7z is unpacked to the ROM itself, a multi-file archive
// or a disc image is kept as it is, and nothing is ever overwritten.
func romdlInstallFile(ctx context.Context, tmpPath string, res romdlResult, con romdlConsole, dir string) (string, error) {
	hint := romdlCleanName(res.NameHint)
	if hint == "" {
		hint = romdlCleanName(res.Title)
	}
	ext := strings.ToLower(res.Ext)
	switch ext {
	case ".zip":
		entry, err := romZipSingleEntry(tmpPath, con.Exts)
		if err != nil {
			return "", errors.New("the download is not a readable zip")
		}
		if entry != nil {
			entryExt := strings.ToLower(filepath.Ext(entry.Name))
			if entryExt == ".bin" && romdlExtIn(con.Exts, ".cue") {
				entry = nil
			} else {
				if err := romdlCheckSpace(dir, int64(entry.Size)); err != nil {
					return "", err
				}
				dest := rommFreeName(filepath.Join(dir, hint+entryExt), nil)
				if err := romdlZipExtractOne(tmpPath, entry.Name, dest); err != nil {
					return "", fmt.Errorf("could not unpack the zip: %w", err)
				}
				return dest, nil
			}
		}
		if !romdlZipHasROM(tmpPath, con) {
			return "", errors.New("the zip has no " + con.Name + " game file")
		}
		dest := rommFreeName(filepath.Join(dir, hint+".zip"), nil)
		final, err := rommMoveFile(tmpPath, dest)
		if err != nil {
			return "", fmt.Errorf("could not save the zip: %w", err)
		}
		return final, nil
	case ".7z":
		entry, err := romPackedSingleEntry(tmpPath, con.Exts)
		if err != nil {
			return "", errors.New("the download is not a readable 7z archive")
		}
		if entry != nil {
			entryExt := strings.ToLower(filepath.Ext(entry.Name))
			if !(entryExt == ".bin" && romdlExtIn(con.Exts, ".cue")) {
				if err := romdlCheckSpace(dir, int64(entry.Size)); err != nil {
					return "", err
				}
				stage, err := os.MkdirTemp(dir, ".jukahub-rom-unpack-*")
				if err != nil {
					return "", fmt.Errorf("could not unpack the 7z: %w", err)
				}
				defer os.RemoveAll(stage)
				var st feExtractStats
				if err := feExtract7z(ctx, tmpPath, stage, &st, nil); err == nil {
					src := filepath.Join(stage, filepath.Base(strings.ReplaceAll(entry.Name, "\\", "/")))
					if info, serr := os.Stat(src); serr == nil && info.Mode().IsRegular() {
						dest := rommFreeName(filepath.Join(dir, hint+entryExt), nil)
						final, merr := rommMoveFile(src, dest)
						if merr == nil {
							return final, nil
						}
					}
				}
			}
		}
		if !romdlArchiveHasROM(tmpPath, con) {
			return "", errors.New("the 7z has no " + con.Name + " game file")
		}
		dest := rommFreeName(filepath.Join(dir, hint+".7z"), nil)
		final, err := rommMoveFile(tmpPath, dest)
		if err != nil {
			return "", fmt.Errorf("could not save the 7z: %w", err)
		}
		return final, nil
	default:
		if ext == "" {
			ext = strings.ToLower(path.Ext(res.FileName))
		}
		dest := rommFreeName(filepath.Join(dir, hint+ext), nil)
		final, err := rommMoveFile(tmpPath, dest)
		if err != nil {
			return "", fmt.Errorf("could not save the game: %w", err)
		}
		return final, nil
	}
}

// romdlZipExtractOne writes one named zip entry to dest through a temporary
// file, bounded by the entry's declared size.
func romdlZipExtractOne(zipPath, entryName, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != entryName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		tmp := dest + ".part"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(tmp)
			return err
		}
		if err := os.Rename(tmp, dest); err != nil {
			os.Remove(tmp)
			return err
		}
		return nil
	}
	return fmt.Errorf("the zip has no entry %q", entryName)
}

func romdlZipHasROM(zipPath string, con romdlConsole) bool {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return false
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.UncompressedSize64 == 0 {
			continue
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		ext := strings.ToLower(filepath.Ext(name))
		if romdlExtIn(con.Exts, ext) && !romdlArchiveJunk(name, ext) {
			return true
		}
	}
	return false
}

func romdlArchiveHasROM(path string, con romdlConsole) bool {
	arc, err := sevenZipOpenFile(path)
	if err != nil {
		return false
	}
	for _, e := range arc.Entries {
		if e.Dir || e.Size == 0 {
			continue
		}
		name := strings.ReplaceAll(e.Name, "\\", "/")
		ext := strings.ToLower(filepath.Ext(name))
		if romdlExtIn(con.Exts, ext) && !romdlArchiveJunk(name, ext) {
			return true
		}
	}
	return false
}

// ── Browser downloads land in Roms ───────────────────────────────────────

// romdlAdoptDownload files a ROM the browser saved into its console's folder.
// A file with a console-only extension moves as it is; a zip or 7z that holds
// exactly one ROM is unpacked first. Anything else (a multi-ROM collection, an
// installer, a PDF) is left in Downloads and ok is false.
func romdlAdoptDownload(filePath string) (final, folder string, ok bool) {
	base := filepath.Base(filePath)
	ext := strings.ToLower(path.Ext(base))
	if con, unique := romdlConsoleByUniqueExt(ext); unique {
		dir, err := romdlTargetDir(con)
		if err != nil {
			return "", "", false
		}
		dst := rommFreeName(filepath.Join(dir, romdlCleanName(base)+ext), nil)
		final, err := rommMoveFile(filePath, dst)
		if err != nil {
			return "", "", false
		}
		return final, romdlConsoleFolder(con), true
	}
	switch ext {
	case ".zip":
		zr, err := zip.OpenReader(filePath)
		if err != nil {
			return "", "", false
		}
		var roms []*zip.File
		var con romdlConsole
		okCon := false
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || f.UncompressedSize64 == 0 {
				continue
			}
			name := strings.ReplaceAll(f.Name, "\\", "/")
			e := strings.ToLower(filepath.Ext(name))
			if romdlArchiveJunk(name, e) {
				continue
			}
			c, unique := romdlConsoleByUniqueExt(e)
			if !unique {
				// A non-ROM side file (installer, manual, another archive)
				// means this is not a single-ROM download.
				if !romdlExtIn([]string{".bin", ".cue", ".gdi", ".m3u", ".iso", ".chd", ".img"}, e) {
					roms = nil
					break
				}
				continue
			}
			if !okCon {
				con, okCon = c, true
			} else if c.ID != con.ID {
				roms = nil
				break
			}
			roms = append(roms, f)
		}
		zr.Close()
		if len(roms) != 1 || !okCon {
			return "", "", false
		}
		dir, err := romdlTargetDir(con)
		if err != nil {
			return "", "", false
		}
		entryExt := strings.ToLower(path.Ext(roms[0].Name))
		dest := rommFreeName(filepath.Join(dir, romdlCleanName(strings.TrimSuffix(base, path.Ext(base)))+entryExt), nil)
		if err := romdlZipExtractOne(filePath, roms[0].Name, dest); err != nil {
			os.Remove(dest)
			return "", "", false
		}
		_ = os.Remove(filePath)
		return dest, romdlConsoleFolder(con), true
	case ".7z":
		arc, err := sevenZipOpenFile(filePath)
		if err != nil {
			return "", "", false
		}
		var entry *sevenZipEntry
		var con romdlConsole
		okCon := false
		for i := range arc.Entries {
			e := &arc.Entries[i]
			if e.Dir || e.Size == 0 {
				continue
			}
			name := strings.ReplaceAll(e.Name, "\\", "/")
			ext := strings.ToLower(filepath.Ext(name))
			if romdlArchiveJunk(name, ext) {
				continue
			}
			c, unique := romdlConsoleByUniqueExt(ext)
			if !unique {
				entry = nil
				break
			}
			if !okCon {
				con, okCon = c, true
			} else if c.ID != con.ID {
				entry = nil
				break
			}
			if entry != nil {
				entry = nil
				break
			}
			entry = e
		}
		if entry == nil || !okCon {
			return "", "", false
		}
		dir, err := romdlTargetDir(con)
		if err != nil {
			return "", "", false
		}
		stage, err := os.MkdirTemp(dir, ".jukahub-rom-unpack-*")
		if err != nil {
			return "", "", false
		}
		defer os.RemoveAll(stage)
		var st feExtractStats
		if err := feExtract7z(context.Background(), filePath, stage, &st, nil); err != nil {
			return "", "", false
		}
		src := filepath.Join(stage, filepath.Base(strings.ReplaceAll(entry.Name, "\\", "/")))
		if info, err := os.Stat(src); err != nil || !info.Mode().IsRegular() {
			return "", "", false
		}
		entryExt := strings.ToLower(filepath.Ext(entry.Name))
		dest := rommFreeName(filepath.Join(dir, romdlCleanName(strings.TrimSuffix(base, path.Ext(base)))+entryExt), nil)
		final, err := rommMoveFile(src, dest)
		if err != nil {
			return "", "", false
		}
		_ = os.Remove(filePath)
		return final, romdlConsoleFolder(con), true
	}
	return "", "", false
}
