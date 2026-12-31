package main

// artwork_launchbox.go — box art from the LaunchBox Games Database, and the
// order the cover sources are asked in.
//
// The libretro thumbnail server names covers after No-Intro titles, so a game
// it does not carry (a hack, a homebrew, a rare release, a translation) kept a
// blank card however often the fetch ran. The LaunchBox Games Database
// (gamesdb.launchbox-app.com) is a large, community-kept collection with a
// front box for most retail games. It is now the second automatic source: a
// game the thumbnail server has nothing for (os.ErrNotExist from
// fetchROMArtworkFor) is looked up there before it is filed as a miss. Choose
// cover (artwork_choose.go) also gets a "Search LaunchBox…" row: a title typed
// on the keyboard, the matches listed with their picture, and the one picked
// saved the way any chosen cover is.
//
// LaunchBox has no public JSON API, so this reads the public website the way
// a browser does, defensively: the search page (/games/results/<title>) for
// links to /games/details/<id>-<slug> with the platform named near each, and
// a game's image page (/games/images/<id>) for pictures on
// images.launchbox-app.com captioned "Box - Front (<region>)". Only those two
// hosts are asked; pages are capped at launchBoxPageMax, pictures at
// artworkImageMaxBytes; at most one request a second (launchBoxGate); a title
// LaunchBox has no cover for is not asked again for launchBoxMissTTL
// (launchBoxMisses, data/game-art/.launchbox-missing.json; deleting the
// game-art folder starts it over). A picture is stored as the PNG the game-art
// folder keeps, at most the size the library draws (artworkAsCoverPNG).
//
// The order (fetchROMCoverAllSources): ScreenScraper first when the user has
// signed in (artwork_screenscraper.go), then the libretro thumbnails, then
// LaunchBox. The extra sources are asked only for the public thumbnail
// server's address: a test or a mirror never reaches them.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// launchBoxSite is the Games Database's website.
	launchBoxSite = "https://gamesdb.launchbox-app.com"
	// launchBoxImageHost serves its pictures.
	launchBoxImageHost = "images.launchbox-app.com"
	// launchBoxPageMax bounds one page of HTML.
	launchBoxPageMax = 3 << 20
	// launchBoxTimeout bounds one request.
	launchBoxTimeout = 25 * time.Second
	// launchBoxGap is the least time between two requests.
	launchBoxGap = time.Second
	// launchBoxMissTTL is how long a title without a cover is not asked again.
	launchBoxMissTTL = 30 * 24 * time.Hour
	// launchBoxMissFile is the not-found cache, beside the covers.
	launchBoxMissFile = ".launchbox-missing.json"
	// launchBoxMaxResults bounds the matches the Choose cover search lists.
	launchBoxMaxResults = 12
	// launchBoxSearchMax bounds what one search page's results are read for:
	// the site lays out up to 100 cards on a page, and an exact match can sit
	// behind many fuzzy ones.
	launchBoxSearchMax = 100
	// launchBoxTitleMax bounds a search title.
	launchBoxTitleMax = 120
	// launchBoxPictureMaxBytes bounds one front box picture. LaunchBox's full
	// scans can be larger than the thumbnail server's PNGs (a 2460 x 1716 PNG
	// is 12 MB); the cover is scaled down before it is kept.
	launchBoxPictureMaxBytes = 16 << 20
)

// launchBoxPlatforms names each libretro collection's LaunchBox platform.
var launchBoxPlatforms = map[string]string{
	"Nintendo - Nintendo Entertainment System":       "Nintendo Entertainment System",
	"Nintendo - Family Computer Disk System":         "Nintendo Famicom Disk System",
	"Nintendo - Super Nintendo Entertainment System": "Super Nintendo Entertainment System",
	"Nintendo - Game Boy":                            "Nintendo Game Boy",
	"Nintendo - Game Boy Color":                      "Nintendo Game Boy Color",
	"Nintendo - Game Boy Advance":                    "Nintendo Game Boy Advance",
	"Nintendo - Nintendo 64":                         "Nintendo 64",
	"Nintendo - Nintendo DS":                         "Nintendo DS",
	"Nintendo - Nintendo 3DS":                        "Nintendo 3DS",
	"Nintendo - GameCube":                            "Nintendo GameCube",
	"Nintendo - Wii":                                 "Nintendo Wii",
	"Nintendo - Virtual Boy":                         "Nintendo Virtual Boy",
	"Nintendo - Pokemon Mini":                        "Nintendo Pokemon Mini",
	"Sega - Mega Drive - Genesis":                    "Sega Genesis",
	"Sega - Master System - Mark III":                "Sega Master System",
	"Sega - Game Gear":                               "Sega Game Gear",
	"Sega - Mega-CD - Sega CD":                       "Sega CD",
	"Sega - 32X":                                     "Sega 32X",
	"Sega - Saturn":                                  "Sega Saturn",
	"Sega - Dreamcast":                               "Sega Dreamcast",
	"Sega - SG-1000":                                 "Sega SG-1000",
	"Sony - PlayStation":                             "Sony Playstation",
	"Sony - PlayStation 2":                           "Sony Playstation 2",
	"Sony - PlayStation Portable":                    "Sony PSP",
	"NEC - PC Engine - TurboGrafx 16":                "NEC TurboGrafx-16",
	"NEC - PC Engine CD - TurboGrafx-CD":             "NEC TurboGrafx-CD",
	"SNK - Neo Geo":                                  "SNK Neo Geo AES",
	"SNK - Neo Geo CD":                               "SNK Neo Geo CD",
	"SNK - Neo Geo Pocket":                           "SNK Neo Geo Pocket",
	"SNK - Neo Geo Pocket Color":                     "SNK Neo Geo Pocket Color",
	"Atari - 2600":                                   "Atari 2600",
	"Atari - 5200":                                   "Atari 5200",
	"Atari - 7800":                                   "Atari 7800",
	"Atari - Jaguar":                                 "Atari Jaguar",
	"Atari - Lynx":                                   "Atari Lynx",
	"Bandai - WonderSwan":                            "WonderSwan",
	"Bandai - WonderSwan Color":                      "WonderSwan Color",
	"Microsoft - Xbox":                               "Microsoft Xbox",
	"Microsoft - Xbox 360":                           "Microsoft Xbox 360",
	"MAME":                                           "Arcade",
	"FBNeo - Arcade Games":                           "Arcade",
	"Coleco - ColecoVision":                          "ColecoVision",
	"GCE - Vectrex":                                  "GCE Vectrex",
	"Mattel - Intellivision":                         "Mattel Intellivision",
}

// launchBoxOtherPlatforms are platforms whose names begin with one above
// ("Sony Playstation 3", "Nintendo DSi"): known, so a result on them is not
// taken for the shorter one.
var launchBoxOtherPlatforms = []string{
	"Sony Playstation 3", "Sony Playstation 4", "Sony Playstation 5", "Sony Playstation Vita",
	"Sony PSP Minis", "Nintendo DSi", "Nintendo Wii U", "Nintendo Switch", "Nintendo 64DD",
	"Microsoft Xbox One", "Microsoft Xbox Series X/S", "Sega CD 32X", "SNK Neo Geo MVS",
	"Sega Genesis 32X", "Windows", "MS-DOS",
}

// launchBoxResult is one match of a search.
type launchBoxResult struct {
	ID       string // the database's game id
	Title    string
	Platform string // "" when the page did not say
	Thumb    string // a picture of it on the image host, "" when none
}

// launchBoxImage is one front box on a game's image page.
type launchBoxImage struct {
	URL    string
	Region string // as captioned: "North America", "Europe", "Japan", "World" …
}

// ── Requests ────────────────────────────────────────────────────────────────

// launchBoxGate spaces the requests: at most one every launchBoxGap, from
// every goroutine together (the cover fetch runs several workers).
var launchBoxGate struct {
	sync.Mutex
	last time.Time
}

// launchBoxGet fetches one page or picture. A 404 is os.ErrNotExist; another
// failure is returned as is (not a miss). A busy or failing server, or a
// dropped connection, is tried again a few times before giving up.
func launchBoxGet(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || (u.Host != "gamesdb.launchbox-app.com" && u.Host != launchBoxImageHost) {
		return nil, fmt.Errorf("launchbox: refusing %q", rawURL)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var lastErr error
	var retryAfter time.Duration
	for attempt := 0; attempt < artworkRequestAttempts; attempt++ {
		if attempt > 0 {
			if err := artworkSleepCtx(ctx, artworkRetryWait(attempt, retryAfter)); err != nil {
				return nil, err
			}
		}
		launchBoxGate.Lock()
		if wait := launchBoxGap - time.Since(launchBoxGate.last); !launchBoxGate.last.IsZero() && wait > 0 {
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				launchBoxGate.Unlock()
				return nil, ctx.Err()
			case <-t.C:
			}
		}
		launchBoxGate.last = time.Now()
		launchBoxGate.Unlock()

		rctx, cancel := context.WithTimeout(ctx, launchBoxTimeout)
		req, err := http.NewRequestWithContext(rctx, http.MethodGet, u.String(), nil)
		if err != nil {
			cancel()
			return nil, err
		}
		req.Header.Set("User-Agent", "JukaHub")
		req.Header.Set("Accept", "text/html,application/xhtml+xml,image/*,*/*;q=0.8")
		resp, err := artworkHTTPClient().Do(req)
		if err != nil {
			cancel()
			lastErr = err
			if ctx.Err() != nil || !artworkRetryableNetErr(err) || attempt+1 >= artworkRequestAttempts {
				return nil, err
			}
			retryAfter = 0
			continue
		}
		retryAfter = artworkRetryAfter(resp.Header)
		if resp.StatusCode == http.StatusNotFound {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			cancel()
			return nil, os.ErrNotExist
		}
		if resp.StatusCode != http.StatusOK {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			cancel()
			lastErr = fmt.Errorf("launchbox returned %d", resp.StatusCode)
			if artworkRetryableStatus(resp.StatusCode) && attempt+1 < artworkRequestAttempts {
				continue
			}
			return nil, lastErr
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		resp.Body.Close()
		cancel()
		if rerr != nil {
			lastErr = rerr
			if ctx.Err() != nil || !artworkRetryableNetErr(rerr) || attempt+1 >= artworkRequestAttempts {
				return nil, rerr
			}
			retryAfter = 0
			continue
		}
		if int64(len(data)) > limit {
			return nil, errArtworkTooBig
		}
		return data, nil
	}
	if lastErr == nil {
		lastErr = errors.New("launchbox: request failed")
	}
	return nil, lastErr
}

// launchBoxSearchTitle is a title written for the site's search: punctuation
// is turned into spaces because LaunchBox reads a hyphen as "without this
// word" ("pokemon - red version" found every Pokémon game except Red), and
// its search route is matched on lower-case words.
func launchBoxSearchTitle(title string) string {
	var b strings.Builder
	for _, r := range title {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '&':
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	title = strings.Join(strings.Fields(b.String()), " ")
	if runes := []rune(title); len(runes) > launchBoxTitleMax {
		title = strings.TrimSpace(string(runes[:launchBoxTitleMax]))
	}
	return title
}

// launchBoxSearch lists the database's games titled like title.
func launchBoxSearch(ctx context.Context, title string) ([]launchBoxResult, error) {
	title = launchBoxSearchTitle(title)
	if title == "" {
		return nil, os.ErrNotExist
	}
	esc := url.PathEscape(strings.ToLower(title))
	page, err := launchBoxGet(ctx, launchBoxSite+"/games/results/"+esc+"?searchText="+url.QueryEscape(title), launchBoxPageMax)
	if err != nil {
		return nil, err
	}
	results := parseLaunchBoxResults(page)
	if len(results) == 0 && !launchBoxPageLooksLikeSearch(page) {
		// A challenge or error page is not "no results": do not remember it
		// as a month-long miss.
		return nil, fmt.Errorf("%w (search)", errLaunchBoxUnexpectedPage)
	}
	return results, nil
}

// launchBoxFronts lists a game's front boxes, best first for romTags (the
// ROM's region tags).
func launchBoxFronts(ctx context.Context, id string, romTags []string) ([]launchBoxImage, error) {
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return nil, os.ErrNotExist
	}
	page, err := launchBoxGet(ctx, launchBoxSite+"/games/images/"+id, launchBoxPageMax)
	if err != nil {
		return nil, err
	}
	imgs := parseLaunchBoxImages(page)
	if len(imgs) == 0 && !launchBoxPageLooksLikeImages(page) {
		return nil, fmt.Errorf("%w (images)", errLaunchBoxUnexpectedPage)
	}
	launchBoxSortRegions(imgs, romTags)
	return imgs, nil
}

// launchBoxPageLooksLikeSearch and launchBoxPageLooksLikeImages tell the
// site's own pages from a proxy or challenge page that also answered 200.
func launchBoxPageLooksLikeSearch(page []byte) bool {
	s := string(page)
	return strings.Contains(s, "cardsContainer") || strings.Contains(s, "gameCardsContainer") || strings.Contains(s, "games/details/")
}

func launchBoxPageLooksLikeImages(page []byte) bool {
	s := string(page)
	return strings.Contains(s, "games-images-section") || strings.Contains(s, "imageContainerGrid") || strings.Contains(s, "Box - Front")
}

// launchBoxPicture downloads a picture from the image host as a cover PNG.
func launchBoxPicture(ctx context.Context, rawURL string) ([]byte, error) {
	data, err := launchBoxGet(ctx, rawURL, launchBoxPictureMaxBytes)
	if errors.Is(err, errArtworkTooBig) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	return artworkAsCoverPNG(ctx, data)
}

// artworkAsCoverPNG is a downloaded picture as the PNG the game-art folder
// keeps: a PNG no larger than the library draws as it is, anything else
// (JPEG, a bigger PNG, WebP) decoded, scaled to libraryArtDecodeMaxEdge and
// encoded. Not a picture is os.ErrNotExist; a web page, a picture cut short
// or a corrupt picture is another error, so the game is not filed as a miss.
// Off the render thread.
func artworkAsCoverPNG(ctx context.Context, data []byte) ([]byte, error) {
	if artworkIsPNG(data) {
		if !artworkPNGComplete(data) {
			return nil, fmt.Errorf("the picture is cut short")
		}
		if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err == nil && max(cfg.Width, cfg.Height) <= libraryArtDecodeMaxEdge {
			return data, nil
		}
	} else if !artworkIsJPEG(data) && !artworkIsWebP(data) {
		if artworkLooksLikeMarkup(data) {
			return nil, fmt.Errorf("the picture server sent a web page, not a picture")
		}
		return nil, os.ErrNotExist
	}
	pic, err := artChooseDecodeBytes(ctx, data)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if artworkLooksLikeMarkup(data) {
			return nil, fmt.Errorf("the picture server sent a web page, not a picture")
		}
		if artworkIsPNG(data) || artworkIsJPEG(data) || artworkIsWebP(data) {
			return nil, fmt.Errorf("the picture could not be read: %v", err)
		}
		return nil, os.ErrNotExist
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, pic); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ── Reading the pages ───────────────────────────────────────────────────────

var (
	launchBoxDetailsRe   = lazyRegexp(`/games/details/([0-9]{1,10})(-[A-Za-z0-9-]{0,200})?`)
	launchBoxImageRe     = lazyRegexp(`(?i)https://images\.launchbox-app\.com/[A-Za-z0-9_./-]{1,200}\.(?:jpg|jpeg|png|webp)`)
	launchBoxTagRe       = lazyRegexp(`(?s)<[^>]{0,1000}>`) // RE2 counts stop at 1000
	launchBoxTitleRe     = lazyRegexp(`(?is)<(h[1-6]|strong|b)\b[^>]{0,400}>(.{1,400}?)</(?:h[1-6]|strong|b)>`)
	launchBoxAttrRe      = lazyRegexp(`(?i)\b(?:title|alt|data-title|aria-label)="([^"]{1,300})"`)
	launchBoxPlatformPRe = lazyRegexp(`(?is)<p\b[^>]{0,400}>(.{1,400}?)</p>`)
)

// errLaunchBoxUnexpectedPage is a 200 answer that is not a LaunchBox page
// (a proxy, a challenge or an error page): a network problem, not a miss.
var errLaunchBoxUnexpectedPage = errors.New("launchbox sent an unexpected page")

// launchBoxText is a piece of HTML as plain text: tags dropped, entities
// decoded, spaces folded.
func launchBoxText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(launchBoxTagRe.ReplaceAllString(s, " "))), " ")
}

// parseLaunchBoxResults reads a search page: each link to a game's details
// starts a result that runs to the next one. Its title is the first heading
// or bold text in it, else a title attribute, else the link's slug; its
// platform the card's own platform line, else the longest platform name its
// text holds; its picture the first from the image host.
func parseLaunchBoxResults(page []byte) []launchBoxResult {
	text := string(page)
	locs := launchBoxDetailsRe.FindAllStringSubmatchIndex(text, -1)
	var out []launchBoxResult
	seen := map[string]bool{}
	for i, loc := range locs {
		id := text[loc[2]:loc[3]]
		if seen[id] {
			continue
		}
		end := len(text)
		for _, next := range locs[i+1:] {
			if next[0] >= loc[0]+6000 {
				break // past the block's cap: no quadratic scan of a hostile page
			}
			if text[next[2]:next[3]] != id {
				end = next[0]
				break
			}
		}
		start := loc[0]
		end = min(end, start+6000)
		block := text[start:end]
		r := launchBoxResult{ID: id}
		if m := launchBoxTitleRe.FindStringSubmatch(block); m != nil {
			r.Title = launchBoxText(m[2])
		}
		if r.Title == "" {
			if m := launchBoxAttrRe.FindStringSubmatch(block); m != nil {
				r.Title = launchBoxText(m[1])
			}
		}
		if r.Title == "" && loc[4] >= 0 {
			r.Title = strings.TrimSpace(strings.ReplaceAll(text[loc[4]+1:loc[5]], "-", " "))
		}
		if r.Title == "" {
			continue
		}
		r.Platform = launchBoxPlatformFromBlock(block)
		if img := launchBoxImageRe.FindString(block); img != "" {
			r.Thumb = img
		}
		seen[id] = true
		out = append(out, r)
		if len(out) >= launchBoxSearchMax {
			break
		}
	}
	return out
}

// launchBoxPlatformFromBlock reads a search result's platform: the first
// paragraph that is exactly a platform name (the card's own platform line),
// else the longest platform named anywhere in the block.
func launchBoxPlatformFromBlock(block string) string {
	for _, p := range launchBoxPlatformPRe.FindAllStringSubmatch(block, 4) {
		if name := launchBoxPlatformExact(launchBoxText(p[1])); name != "" {
			return name
		}
	}
	return launchBoxPlatformIn(launchBoxText(block))
}

// launchBoxPlatformExact reports the known platform whose whole name is text.
func launchBoxPlatformExact(text string) string {
	norm := strings.ToLower(strings.Join(strings.Fields(text), " "))
	if norm == "" {
		return ""
	}
	best := ""
	check := func(name string) {
		if len(name) > len(best) && strings.ToLower(name) == norm {
			best = name
		}
	}
	for _, name := range launchBoxPlatforms {
		check(name)
	}
	for _, name := range launchBoxOtherPlatforms {
		check(name)
	}
	return best
}

// launchBoxPlatformIn is the longest known platform name text holds as whole
// words, "" for none.
func launchBoxPlatformIn(text string) string {
	lower := strings.ToLower(text)
	best := ""
	check := func(name string) {
		if len(name) <= len(best) {
			return
		}
		n := strings.ToLower(name)
		for from := 0; from < len(lower); {
			i := strings.Index(lower[from:], n)
			if i < 0 {
				return
			}
			i += from
			after := i + len(n)
			if (i == 0 || !launchBoxWordByte(lower[i-1])) && (after >= len(lower) || !launchBoxWordByte(lower[after])) {
				best = name
				return
			}
			from = i + 1
		}
	}
	for _, name := range launchBoxPlatforms {
		check(name)
	}
	for _, name := range launchBoxOtherPlatforms {
		check(name)
	}
	return best
}

func launchBoxWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

// launchBoxFrontRe is a front box's caption and its region: "Box - Front
// (North America)"; the reconstructed and fan-art variants are other types
// (parseLaunchBoxImages leaves them out). launchBoxCaptionRe finds a caption
// as text.
var (
	launchBoxFrontRe   = lazyRegexp(`Box - Front(?: Image)?(?: \(([^)]{1,60})\))?`)
	launchBoxCaptionRe = lazyRegexp(`Box - Front[^<"]{0,80}`)
)

// launchBoxFrontRegion reads a front-box caption's region, "" for none, and
// reports whether the text is a front box at all (not reconstructed art or a
// fan-art caption). Every "Box - Front" match is checked, because the tile's
// data-title often says "Box - Front Image (North America)" while its visible
// caption says "Box - Front (North America) - 800 x 1146".
func launchBoxFrontRegion(s string) (string, bool) {
	if strings.Contains(s, "Fanart - Box - Front") || strings.Contains(s, "Box - Front Reconstructed") {
		return "", false
	}
	matches := launchBoxFrontRe.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return "", false
	}
	for _, m := range matches {
		if region := strings.TrimSpace(m[1]); region != "" {
			return region, true
		}
	}
	return "", true
}

// parseLaunchBoxImages reads a game's image page for its front boxes. A tile
// holds a link to the full-size picture, a preview image inside it, and a
// caption ("Box - Front (North America)"). Each tile gives the link's picture
// once, with the caption's region; the preview image right after a link is
// skipped instead of being taken as a second, small cover. A page laid out
// some other way falls back to the picture nearest each caption.
func parseLaunchBoxImages(page []byte) []launchBoxImage {
	text := string(page)
	var out []launchBoxImage
	seen := map[string]bool{}
	add := func(u, region string, ok bool) {
		if !ok || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, launchBoxImage{URL: u, Region: strings.TrimSpace(region)})
	}
	locs := launchBoxImageRe.FindAllStringIndex(text, 4000) // bounded work on any page
	prevEnd := -1
	prevHref := false
	for _, loc := range locs {
		from := max(0, loc[0]-1200)
		tagStart := loc[0]
		if rel := strings.LastIndexByte(text[from:loc[0]], '<'); rel >= 0 {
			tagStart = from + rel
		}
		prefix := strings.ToLower(text[tagStart:loc[0]])
		isSrc := strings.Contains(prefix, "src=")
		isHref := strings.Contains(prefix, "href=")
		if isSrc && !isHref && prevHref && prevEnd >= 0 && loc[0]-prevEnd <= 6000 {
			// The preview image inside the link whose full picture came just
			// before: the full picture is the cover.
			prevHref = false
			prevEnd = loc[1]
			continue
		}
		end := min(len(text), loc[1]+3000)
		for _, marker := range []string{`href="https://images.launchbox-app.com/`, `href='https://images.launchbox-app.com/`} {
			if i := strings.Index(text[loc[1]:end], marker); i >= 0 {
				end = min(end, loc[1]+i)
			}
		}
		field := html.UnescapeString(text[tagStart:end])
		region, ok := launchBoxFrontRegion(field)
		add(text[loc[0]:loc[1]], region, ok)
		prevEnd = loc[1]
		prevHref = isHref
	}
	if len(out) > 0 {
		return out
	}
	for _, c := range launchBoxCaptionRe.FindAllStringIndex(text, 200) {
		best, dist := "", 1<<30
		for _, loc := range locs {
			d := loc[0] - c[0]
			if d < 0 {
				d = c[0] - loc[1]
			}
			if d >= 0 && d < dist && d < 1500 {
				best, dist = text[loc[0]:loc[1]], d
			}
		}
		if best != "" {
			from := max(0, c[0]-24)
			region, ok := launchBoxFrontRegion(html.UnescapeString(text[from:c[1]]))
			add(best, region, ok)
		}
	}
	return out
}

// launchBoxRegionTags maps a caption's region to the ROM tags that want it.
var launchBoxRegionTags = map[string][]string{
	"north america": {"usa", "canada"}, "united states": {"usa"}, "usa": {"usa"},
	"europe": {"europe"}, "united kingdom": {"uk", "europe"}, "japan": {"japan"},
	"world": {"world"}, "france": {"france"}, "germany": {"germany"}, "spain": {"spain"},
	"italy": {"italy"}, "korea": {"korea"}, "brazil": {"brazil"}, "australia": {"australia"},
}

// launchBoxSortRegions puts the front boxes the ROM's region wants first,
// then North America, World, Europe, Japan, then the rest (stable).
func launchBoxSortRegions(imgs []launchBoxImage, romTags []string) {
	want := map[string]bool{}
	for _, t := range romTags {
		want[strings.ToLower(t)] = true
	}
	rank := func(region string) int {
		r := strings.ToLower(region)
		for _, t := range launchBoxRegionTags[r] {
			if want[t] {
				return 0
			}
		}
		switch r {
		case "north america", "united states", "usa":
			return 1
		case "world", "":
			return 2
		case "europe":
			return 3
		case "japan":
			return 4
		}
		return 5
	}
	sort.SliceStable(imgs, func(a, b int) bool { return rank(imgs[a].Region) < rank(imgs[b].Region) })
}

// ── The automatic source ────────────────────────────────────────────────────

// artworkSourceMissVersion is the not-found files' layout, bumped when the
// way a source answers changes: an old file is ignored once, so titles it
// filed as missing get a fresh look.
const artworkSourceMissVersion = 3

// artworkSourceMissStore is the on-disk shape of a source's not-found cache.
type artworkSourceMissStore struct {
	Version int                  `json:"version"`
	Missing map[string]time.Time `json:"missing"`
}

// artworkSourceMisses is a source's not-found cache: lookup keys with the time
// the source had nothing, in a small JSON file beside the covers. A wrong
// clock only costs a lookup asked again. Any goroutine.
type artworkSourceMisses struct {
	mu     sync.Mutex
	file   string
	loaded bool
	m      map[string]time.Time
	dirty  int
}

func (c *artworkSourceMisses) path() string {
	dir := romArtworkDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, c.file)
}

func (c *artworkSourceMisses) loadLocked() {
	if c.loaded {
		return
	}
	c.loaded = true
	c.m = map[string]time.Time{}
	path := c.path()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 4<<20 {
		return
	}
	var stored artworkSourceMissStore
	if json.Unmarshal(raw, &stored) == nil && stored.Version == artworkSourceMissVersion {
		for k, at := range stored.Missing {
			if len(c.m) < 20000 {
				c.m[k] = at
			}
		}
	}
}

// recent reports a lookup the source had nothing for within ttl.
func (c *artworkSourceMisses) recent(key string, ttl time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	at, ok := c.m[key]
	if !ok {
		return false
	}
	age := time.Since(at)
	return age >= 0 && age < ttl
}

// note remembers a miss; forget drops one. Every 20 changes reach the card
// (flush writes the rest at the end of a fetch).
func (c *artworkSourceMisses) note(key string, miss bool) {
	c.mu.Lock()
	c.loadLocked()
	if miss {
		c.m[key] = time.Now()
	} else if _, ok := c.m[key]; ok {
		delete(c.m, key)
	} else {
		c.mu.Unlock()
		return
	}
	c.dirty++
	save := c.dirty >= 20
	c.mu.Unlock()
	if save {
		c.flush()
	}
}

// forgetPrefix drops every miss under a console prefix ("Collection/"), so a
// reset asks that source again instead of keeping its old answer. Off the
// render thread, with no fetch running (artmanager.go).
func (c *artworkSourceMisses) forgetPrefix(prefix string) {
	c.mu.Lock()
	c.loadLocked()
	changed := false
	for key := range c.m {
		if strings.HasPrefix(key, prefix) {
			delete(c.m, key)
			changed = true
		}
	}
	if changed {
		c.dirty++
	}
	c.mu.Unlock()
	if changed {
		c.flush()
	}
}

// flush writes the cache when it changed, dropping entries long expired.
func (c *artworkSourceMisses) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dirty == 0 {
		return
	}
	c.dirty = 0
	path := c.path()
	if path == "" {
		return
	}
	kept := make(map[string]time.Time, len(c.m))
	for k, at := range c.m {
		if age := time.Since(at); age < 4*launchBoxMissTTL {
			kept[k] = at
		}
	}
	raw, err := json.Marshal(artworkSourceMissStore{Version: artworkSourceMissVersion, Missing: kept})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	if err := AtomicWrite(path, raw, 0o644); err != nil {
		logWarn("art", "cannot save %s: %v", filepath.Base(path), err)
	}
}

// launchBoxMisses is LaunchBox's not-found cache.
var launchBoxMisses = &artworkSourceMisses{file: launchBoxMissFile}

// launchBoxMatch picks the result for a title on platform: the exact title
// among the platform's results, else the closest (artwork_closest.go). When no
// result names any platform (the page changed), only an exact title counts.
func launchBoxMatch(results []launchBoxResult, platform, title string) (launchBoxResult, bool) {
	var cands []launchBoxResult
	named := false
	for _, r := range results {
		if r.Platform != "" {
			named = true
		}
		if strings.EqualFold(r.Platform, platform) {
			cands = append(cands, r)
		}
	}
	if !named {
		cands = results
	}
	if len(cands) == 0 {
		return launchBoxResult{}, false
	}
	names := make([]string, len(cands))
	for i, r := range cands {
		names[i] = r.Title
	}
	idx := newArtworkIndex(names)
	name, ok := idx.match(title)
	if !ok && named {
		name, ok = idx.closest(title)
	}
	if !ok {
		return launchBoxResult{}, false
	}
	for _, r := range cands {
		if r.Title == name {
			return r, true
		}
	}
	return launchBoxResult{}, false
}

// fetchLaunchBoxCover finds a game's front box on LaunchBox: os.ErrNotExist
// when LaunchBox has none (remembered for launchBoxMissTTL), another error
// when it could not be asked.
func fetchLaunchBoxCover(ctx context.Context, rom scannedROM, stem string) ([]byte, error) {
	platform := launchBoxPlatforms[strings.TrimSpace(rom.Collection)]
	lookup := artworkLookupName(stem)
	if bare, numbered := artworkStripReleaseNumber(lookup); numbered {
		lookup = bare
	}
	title := artworkStripBareVersion(stripArtworkTagGroups(lookup))
	if platform == "" || strings.TrimSpace(title) == "" {
		return nil, os.ErrNotExist
	}
	// The miss belongs to the title asked for, not the file name: a versioned
	// name's old miss must not hide the stripped title's fresh search.
	key := rom.Collection + "/" + title
	if launchBoxMisses.recent(key, launchBoxMissTTL) {
		return nil, os.ErrNotExist
	}
	results, err := launchBoxSearch(ctx, title)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// A 404 on the search route is not an answer that the game is
			// unknown: keep it out of the month-long miss cache.
			return nil, errors.New("launchbox search returned 404")
		}
		return nil, err
	}
	pick, ok := launchBoxMatch(results, platform, title)
	if !ok {
		launchBoxMisses.note(key, true)
		return nil, os.ErrNotExist
	}
	data, err := launchBoxCoverFor(ctx, pick, artworkTags(stem))
	switch {
	case err == nil:
		logInfo("art", "%s: cover from LaunchBox (%s, game %s)", stem, pick.Title, pick.ID)
		launchBoxMisses.note(key, false)
		return data, nil
	case errors.Is(err, os.ErrNotExist):
		launchBoxMisses.note(key, true)
	}
	return nil, err
}

// launchBoxCoverFor downloads a result's front box: the image page's best
// region, else the search's picture of it. A failed front or image page is
// skipped for the next one; only when every picture answered "not found" is
// the result a miss to remember.
func launchBoxCoverFor(ctx context.Context, r launchBoxResult, romTags []string) ([]byte, error) {
	var firstErr error
	fronts, err := launchBoxFronts(ctx, r.ID, romTags)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		firstErr = err
	}
	for i, img := range fronts {
		if i >= 3 {
			break
		}
		data, err := launchBoxPicture(ctx, img.URL)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if r.Thumb != "" {
		data, err := launchBoxPicture(ctx, r.Thumb)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, os.ErrNotExist
}

// ── The order of the sources ────────────────────────────────────────────────

// fetchROMCoverAllSources is fetchROMArtworkFor with the other sources around
// it: ScreenScraper first when the user signed in, then the libretro
// thumbnails, then LaunchBox for a game they have no cover for. Its errors
// mean what fetchROMArtworkFor's do: os.ErrNotExist is a real miss, anything
// else a source that could not be asked.
func fetchROMCoverAllSources(ctx context.Context, client *http.Client, baseURL string, rom scannedROM, stem string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	_, public := artworkPlainBase(strings.TrimRight(baseURL, "/"))
	// sourceErr holds a temporary failure (offline, busy, a server error, a
	// page that was not the site's). When every source misses but one of them
	// only failed to answer, the game is left unanswered instead of being
	// remembered as "not found" for weeks.
	var sourceErr error
	if public {
		data, err := fetchScreenScraperCover(ctx, rom, stem)
		if err == nil {
			return data, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A refused sign-in or a quota/backoff hold is ScreenScraper being
		// unavailable on purpose: the other sources still answer for the
		// game, and a miss they all agree on is filed. A real transport or
		// parse failure is kept out of the miss cache.
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errScreenScraperHeld) && screenScraperHold() == "" {
			sourceErr = err
		}
	}
	// Then by the disc's own ID, which no file name can mislead.
	if public {
		data, err := fetchDiscIDCover(ctx, client, rom)
		if err == nil {
			return data, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !errors.Is(err, os.ErrNotExist) {
			logDebug("art", "%s: disc ID source: %v", stem, err)
		}
	}
	// The thumbnail server's exact titles next. Its closest guess waits until
	// every other source has had the chance to name the game exactly.
	first := ctx
	if public {
		first = context.WithValue(ctx, artworkExactOnlyKey{}, true)
	}
	data, err := fetchROMArtworkFor(first, client, baseURL, rom, stem)
	if err == nil {
		return data, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !public {
		return nil, err
	}
	if !errors.Is(err, os.ErrNotExist) {
		// A broken thumbnail server does not stop LaunchBox from answering.
		logDebug("art", "%s: thumbnail server: %v; asking LaunchBox", stem, err)
		if sourceErr == nil {
			sourceErr = err
		}
	}
	data, lbErr := fetchLaunchBoxCover(ctx, rom, stem)
	if lbErr == nil {
		return data, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !errors.Is(lbErr, os.ErrNotExist) {
		logDebug("art", "%s: LaunchBox: %v", stem, lbErr)
		if sourceErr == nil {
			sourceErr = lbErr
		}
	}
	data, wikiErr := fetchWikipediaCover(ctx, client, rom, stem)
	if wikiErr == nil {
		return data, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !errors.Is(wikiErr, os.ErrNotExist) {
		logDebug("art", "%s: Wikipedia: %v", stem, wikiErr)
		if sourceErr == nil {
			sourceErr = wikiErr
		}
	}
	// Nothing names it exactly: now the thumbnail server's closest title.
	data, err = fetchROMArtworkFor(ctx, client, baseURL, rom, stem)
	if err == nil {
		return data, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !errors.Is(err, os.ErrNotExist) && sourceErr == nil {
		sourceErr = err
	}
	if sourceErr != nil {
		return nil, sourceErr
	}
	return nil, os.ErrNotExist
}

// artworkSourcesFlush writes the extra sources' not-found caches; the fetch
// loop calls it when it ends.
func artworkSourcesFlush() {
	launchBoxMisses.flush()
	wikipediaMisses.flush()
	screenScraperMisses.flush()
}
