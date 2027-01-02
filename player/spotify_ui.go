package main

// spotify_ui.go — the Spotify screen.
//
// Reachable from the Main tab, Home search, the Start menu and the Apps
// launcher. Search uses a free Spotify Web API app (optional, set up on the
// screen); the built-in picks and any pasted Spotify track, album, playlist or
// artist link are read from Spotify's embed page. Playback goes through
// JukaHub's music player as Spotify's 30-second preview MP3s.

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const spotifySceneName = "Spotify"

type spotifyPageKind int

const (
	spotifyPageRoot spotifyPageKind = iota
	spotifyPageCollection
	spotifyPageSearch
)

type spotifyPlaylistPick struct {
	id    string
	title string
	sub   string
}

var spotifyBuiltinPlaylists = [...]spotifyPlaylistPick{
	{"37i9dQZF1DXcBWIGoYBM5M", "Today's Top Hits", "The biggest songs right now"},
	{"37i9dQZF1DX0XUsuxWHRQd", "RapCaviar", "Hip-hop's hottest tracks"},
	{"37i9dQZF1DWXRqgorJj26U", "Rock Classics", "Rock legends and anthems"},
	{"37i9dQZF1DX4WYpdgoIcn6", "Chill Hits", "Chill vibes for any moment"},
	{"37i9dQZF1DX4UtSsGT1Sbe", "All Out 80s", "The decade that never gets old"},
	{"37i9dQZF1DWWQRwui0ExPn", "lofi beats", "Beats to relax and study to"},
}

type spotifyPage struct {
	kind       spotifyPageKind
	ref        spotifyRef
	linkRaw    string
	query      string
	title      string
	subtitle   string
	loading    bool
	err        string
	ctx        context.Context
	loadGen    int
	collection spotifyCollection
	results    []spotifySearchResult
}

var spotifyUI struct {
	pages     []*spotifyPage
	nav       tbxNav
	visit     tbxVisit
	lastQuery string
}

func spotifyRootPage() *spotifyPage {
	if len(spotifyUI.pages) == 0 {
		spotifyUI.pages = []*spotifyPage{{kind: spotifyPageRoot, title: "Spotify", subtitle: "Music from Spotify"}}
	}
	return spotifyUI.pages[0]
}

func spotifyActivePage() *spotifyPage {
	if len(spotifyUI.pages) == 0 {
		return nil
	}
	return spotifyUI.pages[len(spotifyUI.pages)-1]
}

func spotifyPushPage(p *spotifyPage) {
	if p == nil {
		return
	}
	spotifyRootPage()
	spotifyUI.pages = append(spotifyUI.pages, p)
	spotifyUI.nav.focus = ""
	spotifyUI.nav.scroll = 0
}

func spotifyPopPage() bool {
	if len(spotifyUI.pages) <= 1 {
		return false
	}
	spotifyUI.pages = spotifyUI.pages[:len(spotifyUI.pages)-1]
	spotifyUI.nav.focus = ""
	spotifyUI.nav.scroll = 0
	return true
}

// spotifyOpenScreen opens the Spotify screen. Cross-area contract: the Main
// tab card, Home search and the Start menu call it.
func spotifyOpenScreen(config *Config) {
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return
	}
	spotifyUI.pages = []*spotifyPage{{kind: spotifyPageRoot, title: "Spotify", subtitle: "Music from Spotify"}}
	spotifyUI.nav.focus = ""
	spotifyUI.nav.scroll = 0
	if !tbxOpenScene(config, spotifySceneName) {
		ShowToast("Spotify is not available in this configuration", ToastKindWarning)
	}
}

type spotifyScene struct{ sceneBase }

func (spotifyScene) render(r *sdl.Renderer, c *Config) bool {
	spotifyRender(r, c)
	return true
}

func (spotifyScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return tbxDispatch(c, tbxKeyAction(e), spotifySceneAction)
}

func (spotifyScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), spotifySceneAction)
}

func init() { registerScene(spotifyScene{sceneBase{name: spotifySceneName}}) }

// ── Loading ───────────────────────────────────────────────────────────────

func spotifyCollectionSubtitle(col spotifyCollection) string {
	sub := strings.TrimSpace(col.Subtitle)
	if sub == "" {
		sub = spotifyKindLabel(col.Kind)
	}
	preview := "30-second previews"
	if len(col.Tracks) == 1 || strings.EqualFold(col.Kind, "track") {
		preview = "30-second preview"
	}
	return sub + " · " + preview
}

func spotifyTrackLine(t spotifyTrack) string {
	if s := strings.TrimSpace(t.Subtitle); s != "" {
		return s
	}
	return "Spotify track"
}

func spotifyFormatDuration(ms int) string {
	if ms <= 0 {
		return ""
	}
	secs := ms / 1000
	return fmt.Sprintf("%d:%02d", secs/60, secs%60)
}

func spotifyResultIcon(kind string) string {
	switch strings.ToLower(kind) {
	case "artist":
		return "user"
	case "album", "playlist":
		return "list"
	}
	return "music"
}

func spotifyResultPill(r spotifySearchResult) string {
	if strings.EqualFold(r.Kind, "track") {
		return "Play"
	}
	return "Open"
}

func spotifyOnVisit() {
	spotifyRootPage()
	p := spotifyActivePage()
	if p != nil && p.loading && p.ctx != sceneWorkContext() {
		spotifyRestartPage(p)
	}
}

func spotifyRestartPage(p *spotifyPage) {
	if p == nil {
		return
	}
	switch p.kind {
	case spotifyPageCollection:
		if strings.TrimSpace(p.linkRaw) != "" {
			spotifyLoadLinkPage(p)
		} else if p.ref.ID != "" {
			spotifyLoadCollectionPage(p)
		}
	case spotifyPageSearch:
		if strings.TrimSpace(p.query) != "" {
			spotifyRunSearch(p)
		}
	}
}

func spotifyStartCollectionPage(kind, id, title string) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	id = strings.TrimSpace(id)
	if !(spotifyRef{Kind: kind, ID: id}).valid() {
		ShowToast("That is not a Spotify track, album, playlist or artist link", ToastKindWarning)
		return
	}
	if strings.TrimSpace(title) == "" {
		title = spotifyKindLabel(kind)
	}
	p := &spotifyPage{
		kind:     spotifyPageCollection,
		ref:      spotifyRef{Kind: kind, ID: id},
		title:    title,
		subtitle: "Loading…",
	}
	spotifyPushPage(p)
	spotifyLoadCollectionPage(p)
}

func spotifyStartLink(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	p := &spotifyPage{
		kind:     spotifyPageCollection,
		linkRaw:  raw,
		title:    "Spotify link",
		subtitle: "Loading…",
	}
	spotifyPushPage(p)
	spotifyLoadLinkPage(p)
}

func spotifyStartSearch(query string) {
	query = strings.TrimSpace(query)
	if query == "" {
		return
	}
	spotifyUI.lastQuery = query
	if p := spotifyActivePage(); p != nil && p.kind == spotifyPageSearch {
		p.query = query
		p.results = nil
		p.err = ""
		p.title = "Spotify search"
		spotifyUI.nav.focus = ""
		spotifyUI.nav.scroll = 0
		spotifyRunSearch(p)
		return
	}
	p := &spotifyPage{kind: spotifyPageSearch, query: query, title: "Spotify search"}
	spotifyPushPage(p)
	spotifyRunSearch(p)
}

func spotifyLoadCollectionPage(p *spotifyPage) {
	if p == nil {
		return
	}
	p.loading = true
	p.err = ""
	p.ctx = sceneWorkContext()
	ctx := p.ctx
	p.loadGen++
	gen := p.loadGen
	ref := p.ref
	go func() {
		col, err := spotifyFetchEmbed(ctx, ref.Kind, ref.ID)
		tbxPost(func() {
			if ctx.Err() != nil || p.loadGen != gen {
				return
			}
			p.loading = false
			p.ctx = nil
			if err != nil {
				p.err = spotifyErrorText(err)
				return
			}
			p.collection = col
			p.err = ""
			if strings.TrimSpace(col.Title) != "" {
				p.title = col.Title
			}
			p.subtitle = spotifyCollectionSubtitle(col)
			if spotifyActivePage() == p && len(col.Tracks) > 0 {
				spotifyUI.nav.focus = "track:0"
				spotifyUI.nav.scroll = 0
			}
		})
	}()
}

func spotifyLoadLinkPage(p *spotifyPage) {
	if p == nil {
		return
	}
	p.loading = true
	p.err = ""
	p.ctx = sceneWorkContext()
	ctx := p.ctx
	p.loadGen++
	gen := p.loadGen
	raw := p.linkRaw
	go func() {
		ref, err := spotifyResolveRef(ctx, raw)
		var col spotifyCollection
		if err == nil {
			col, err = spotifyFetchEmbed(ctx, ref.Kind, ref.ID)
		}
		tbxPost(func() {
			if ctx.Err() != nil || p.loadGen != gen {
				return
			}
			p.loading = false
			p.ctx = nil
			if err != nil {
				p.err = spotifyErrorText(err)
				return
			}
			p.ref = ref
			p.collection = col
			p.err = ""
			if strings.TrimSpace(col.Title) != "" {
				p.title = col.Title
			}
			p.subtitle = spotifyCollectionSubtitle(col)
			if spotifyActivePage() == p && len(col.Tracks) > 0 {
				spotifyUI.nav.focus = "track:0"
				spotifyUI.nav.scroll = 0
			}
		})
	}()
}

func spotifyRunSearch(p *spotifyPage) {
	if p == nil {
		return
	}
	p.loadGen++
	gen := p.loadGen
	clientID, clientSecret := spotifyClient()
	if clientID == "" || clientSecret == "" {
		p.loading = false
		p.ctx = nil
		p.err = "Set up your Spotify API app first"
		return
	}
	p.loading = true
	p.err = ""
	p.ctx = sceneWorkContext()
	ctx := p.ctx
	query := p.query
	go func() {
		results, err := spotifySearch(ctx, clientID, clientSecret, query)
		tbxPost(func() {
			if ctx.Err() != nil || p.loadGen != gen {
				return
			}
			p.loading = false
			p.ctx = nil
			if err != nil {
				p.err = spotifyErrorText(err)
				return
			}
			p.results = results
			p.err = ""
			if spotifyActivePage() == p && len(results) > 0 {
				spotifyUI.nav.focus = "sr:0"
				spotifyUI.nav.scroll = 0
			}
		})
	}()
}

// ── Playback ──────────────────────────────────────────────────────────────

func spotifyConfigOrApp(config *Config) *Config {
	if config != nil {
		return config
	}
	return appConfig
}

// spotifyPreviewQueue turns a Spotify collection into the music player's
// queue: only tracks with a preview URL are queued, and start is the selected
// track's index in that filtered queue (-1 when it has no preview).
func spotifyPreviewQueue(col spotifyCollection, selected int) ([]musicTrack, int) {
	tracks := make([]musicTrack, 0, len(col.Tracks))
	start := -1
	for i, t := range col.Tracks {
		preview := strings.TrimSpace(t.PreviewURL)
		if preview == "" {
			continue
		}
		if i == selected {
			start = len(tracks)
		}
		name := strings.TrimSpace(t.Title)
		if sub := strings.TrimSpace(t.Subtitle); sub != "" {
			name += " — " + sub
		}
		if name == "" {
			name = "Spotify preview"
		}
		tracks = append(tracks, musicTrack{
			Path:     preview,
			Name:     name,
			Duration: spotifyPreviewSec,
		})
	}
	return tracks, start
}

func spotifyPlayCollection(config *Config, col spotifyCollection, selected int) bool {
	config = spotifyConfigOrApp(config)
	if config == nil {
		return false
	}
	tracks, start := spotifyPreviewQueue(col, selected)
	if start < 0 || len(tracks) == 0 {
		return false
	}
	if !musicPlayPlaylist(tracks, start) {
		return false
	}
	openMusicPlayerScene(config)
	musicPlayTrack(start)
	return true
}

func spotifyActivateSearchResult(config *Config, r spotifySearchResult) {
	kind := strings.ToLower(strings.TrimSpace(r.Kind))
	switch kind {
	case "track":
		if strings.TrimSpace(r.PreviewURL) != "" {
			col := spotifyCollection{
				Kind: "track", ID: r.ID, Title: r.Title, Subtitle: r.Subtitle,
				URL: spotifyItemURL("track", r.ID),
				Tracks: []spotifyTrack{{
					ID: r.ID, Title: r.Title, Subtitle: r.Subtitle,
					DurationMs: r.DurationMs, PreviewURL: r.PreviewURL, Playable: true,
				}},
			}
			if !spotifyPlayCollection(config, col, 0) {
				PlayErrorSound()
				ShowToast("Spotify has no preview for this track", ToastKindWarning)
			}
			return
		}
		ShowToast("Loading preview…", ToastKindInfo)
		ctx := sceneWorkContext()
		go func() {
			col, err := spotifyFetchEmbed(ctx, "track", r.ID)
			if err != nil {
				if ctx.Err() == nil {
					tbxPost(func() {
						PlayErrorSound()
						ShowToast("Could not load preview: "+spotifyErrorText(err), ToastKindWarning)
					})
				}
				return
			}
			tbxPost(func() {
				if ctx.Err() != nil {
					return
				}
				if len(col.Tracks) == 0 || strings.TrimSpace(col.Tracks[0].PreviewURL) == "" {
					PlayErrorSound()
					ShowToast("Spotify has no preview for this track", ToastKindWarning)
					return
				}
				if !spotifyPlayCollection(config, col, 0) {
					PlayErrorSound()
					ShowToast("Spotify has no preview for this track", ToastKindWarning)
				}
			})
		}()
	case "album", "playlist", "artist":
		spotifyStartCollectionPage(kind, r.ID, r.Title)
	default:
		ShowToast("Spotify cannot open that result", ToastKindWarning)
	}
}

func spotifyOpenInSpotify(col spotifyCollection) {
	link := strings.TrimSpace(col.URL)
	if link == "" && col.Kind != "" && col.ID != "" {
		link = spotifyItemURL(col.Kind, col.ID)
	}
	if link == "" {
		return
	}
	if err := openExternalURL(link); err != nil {
		PlayErrorSound()
		ShowToast("Could not open Spotify", ToastKindWarning)
	}
}

// ── Prompts ───────────────────────────────────────────────────────────────

func spotifyPromptSetup() {
	seed, _ := spotifyClient()
	osPromptOpen("Spotify Client ID", "Client ID from developer.spotify.com", "Next", seed, 120, func(text string) {
		id, err := spotifyCleanCredential(text, "Spotify Client ID")
		if err != nil {
			ShowToast(err.Error(), ToastKindWarning)
			return
		}
		spotifyPromptClientSecret(id)
	})
}

func spotifyPromptClientSecret(clientID string) {
	osPromptOpenSecret("Spotify Client secret", "Your app's Client secret", "Save", 120, func(text string) {
		secret, err := spotifyCleanCredential(text, "Spotify Client secret")
		if err != nil {
			ShowToast(err.Error(), ToastKindWarning)
			return
		}
		if err := spotifySaveClient(clientID, secret); err != nil {
			PlayErrorSound()
			ShowToast("Could not save Spotify setup: "+err.Error(), ToastKindWarning)
			return
		}
		PlayActivateSound()
		ShowToast("Spotify search is ready", ToastKindSuccess)
		spotifyPromptSearch()
	})
}

func spotifyPromptSearch() {
	seed := spotifyUI.lastQuery
	if p := spotifyActivePage(); p != nil && p.kind == spotifyPageSearch {
		seed = p.query
	}
	osPromptOpen("Search Spotify", "Song, album, artist or playlist", "Search", seed, 80, func(text string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		spotifyStartSearch(text)
	})
}

func spotifyPromptLink() {
	osPromptOpen("Open a Spotify link", "Paste a track, album, playlist or artist link", "Open", "", 300, func(text string) {
		raw := strings.TrimSpace(text)
		if raw == "" {
			return
		}
		if _, ok := spotifyFindLink(raw); !ok && spotifyFindShortLink(raw) == "" {
			PlayErrorSound()
			ShowToast("Paste a Spotify track, album, playlist or artist link", ToastKindWarning)
			return
		}
		spotifyStartLink(raw)
	})
}

// ── Input ─────────────────────────────────────────────────────────────────

func spotifyActivate(config *Config, id string) {
	p := spotifyActivePage()
	switch {
	case id == "search":
		PlayActivateSound()
		if spotifySearchReady() {
			spotifyPromptSearch()
		} else {
			spotifyPromptSetup()
		}
	case id == "link":
		PlayActivateSound()
		spotifyPromptLink()
	case id == "setup":
		PlayActivateSound()
		spotifyPromptSetup()
	case strings.HasPrefix(id, "pl:"):
		i, err := strconv.Atoi(id[3:])
		if err != nil || i < 0 || i >= len(spotifyBuiltinPlaylists) {
			return
		}
		PlayActivateSound()
		pl := spotifyBuiltinPlaylists[i]
		spotifyStartCollectionPage("playlist", pl.id, pl.title)
	case id == "retry":
		PlayActivateSound()
		spotifyRestartPage(p)
	case id == "searchagain":
		PlayActivateSound()
		spotifyPromptSearch()
	case id == "open":
		if p == nil {
			return
		}
		PlayActivateSound()
		spotifyOpenInSpotify(p.collection)
	case strings.HasPrefix(id, "track:"):
		i, err := strconv.Atoi(id[6:])
		if err != nil || p == nil || i < 0 || i >= len(p.collection.Tracks) {
			return
		}
		t := p.collection.Tracks[i]
		if strings.TrimSpace(t.PreviewURL) == "" {
			PlayErrorSound()
			ShowToast("Spotify has no preview for this track", ToastKindWarning)
			return
		}
		PlayActivateSound()
		if !spotifyPlayCollection(config, p.collection, i) {
			PlayErrorSound()
			ShowToast("Spotify has no preview for this track", ToastKindWarning)
		}
	case strings.HasPrefix(id, "sr:"):
		i, err := strconv.Atoi(id[3:])
		if err != nil || p == nil || i < 0 || i >= len(p.results) {
			return
		}
		PlayActivateSound()
		spotifyActivateSearchResult(config, p.results[i])
	}
}

func spotifySceneAction(config *Config, act tbxAction) bool {
	nav := &spotifyUI.nav
	switch act {
	case tbxActConfirm:
		if nav.focus == "" {
			return false
		}
		spotifyActivate(config, nav.focus)
		return true
	case tbxActY:
		p := spotifyActivePage()
		if p == nil || p.kind == spotifyPageRoot {
			return false
		}
		if p.loading && p.ctx == sceneWorkContext() {
			return true
		}
		PlayActivateSound()
		if p.kind == spotifyPageSearch {
			if strings.TrimSpace(p.query) != "" {
				spotifyRunSearch(p)
			} else {
				spotifyPromptSearch()
			}
		} else {
			spotifyRestartPage(p)
		}
		return true
	case tbxActBack:
		if spotifyPopPage() {
			PlayBackSound()
			return true
		}
		return false
	}
	return tbxNavAction(nav, act)
}

func spotifySceneClick(mx, my int32, config *Config) bool {
	it, ok := spotifyUI.nav.hit(mx, my)
	if !ok {
		return false
	}
	spotifyUI.nav.focus = it.id
	spotifyActivate(config, it.id)
	return true
}

func spotifyActiveNav() *tbxNav {
	return &spotifyUI.nav
}

func spotifySceneHints() []FooterHint {
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}}
	p := spotifyActivePage()
	switch {
	case p == nil || p.kind == spotifyPageRoot:
		hints = append(hints, FooterHint{Button: "A", Label: "Select"})
	case p.err != "":
		hints = append(hints, FooterHint{Button: "A", Label: "Retry"}, FooterHint{Button: "Y", Label: "Reload"})
	case p.loading:
		// Back is the only action while the first answer is on its way.
	case p.kind == spotifyPageSearch:
		hints = append(hints, FooterHint{Button: "A", Label: "Select"}, FooterHint{Button: "Y", Label: "Search"})
	default:
		label := "Select"
		switch {
		case strings.HasPrefix(spotifyUI.nav.focus, "track:"):
			label = "Play"
		case spotifyUI.nav.focus == "open":
			label = "Open"
		}
		hints = append(hints, FooterHint{Button: "A", Label: label}, FooterHint{Button: "Y", Label: "Reload"})
	}
	return append(hints, FooterHint{Button: "B", Label: "Back"})
}

// ── Drawing ───────────────────────────────────────────────────────────────

func spotifyRender(renderer *sdl.Renderer, config *Config) {
	if spotifyUI.visit.begin() {
		spotifyOnVisit()
	}
	p := spotifyActivePage()
	if p == nil {
		spotifyRootPage()
		p = spotifyActivePage()
	}
	title, subtitle, status, statusColor := "Spotify", "Music from Spotify — 30-second previews", "", ColorTextMuted()
	switch p.kind {
	case spotifyPageRoot:
		if !IsOnline() {
			status, statusColor = "Offline", ColorToastWarn
		}
	case spotifyPageCollection:
		if strings.TrimSpace(p.title) != "" {
			title = p.title
		}
		switch {
		case p.loading:
			subtitle = "Loading from Spotify…"
			status = "Loading…"
		case p.err != "":
			subtitle = "Could not load from Spotify"
		default:
			subtitle = spotifyCollectionSubtitle(p.collection)
			status = spotifyTrackCount(len(p.collection.Tracks))
			if len(p.collection.Tracks) > 0 {
				statusColor = ToastSuccessInk()
			}
		}
	case spotifyPageSearch:
		title = "Spotify search"
		switch {
		case p.loading:
			subtitle = "Searching for \"" + p.query + "\"…"
			status = "Searching…"
		case p.err != "":
			subtitle = "Search failed"
		case strings.TrimSpace(p.query) != "":
			subtitle = "Results for \"" + p.query + "\" · 30-second previews"
			if len(p.results) > 0 {
				status, statusColor = strconv.Itoa(len(p.results))+" results", ToastSuccessInk()
			}
		default:
			subtitle = "Search songs, albums, artists and playlists"
		}
	}
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	header := tbxHeader(title, subtitle, "spotify", status, statusColor)
	frame := tbxBeginFrame(renderer, config, header)
	body := frame.bodyRect()
	nav := &spotifyUI.nav
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	top := body.Y - nav.scroll
	rowH := tbxRowHeight(fonts)
	y := int32(0)
	row := 0
	drawRow := func(id string, spec tbxRowSpec) {
		rect := sdl.Rect{X: body.X, Y: y, W: body.W, H: rowH}
		screen := rect
		screen.Y += top
		if screen.Y+screen.H >= body.Y && screen.Y <= body.Y+body.H {
			tbxDrawRow(renderer, config, fonts, screen, spec, nav.focused(id))
		}
		nav.add(id, rect, row, false)
		row++
		y += rowH + 8
	}
	drawSection := func(label, icon string) {
		screen := sdl.Rect{X: body.X, Y: top + y, W: body.W, H: tbxSectionHeight}
		if screen.Y+screen.H >= body.Y && screen.Y <= body.Y+body.H {
			tbxDrawSection(renderer, config, label, icon, screen.X, screen.Y, screen.W)
		}
		y += tbxSectionHeight
	}
	empty := func(icon, emptyTitle, text string) {
		tbxDrawEmpty(renderer, config, sdl.Rect{X: body.X, Y: top + y, W: body.W, H: 180}, icon, emptyTitle, text)
		y += 180
	}

	switch p.kind {
	case spotifyPageRoot:
		searchSub, searchPill := "Find songs, albums, artists and playlists", "Search"
		if !spotifySearchReady() {
			searchSub, searchPill = "Set up a free Spotify API app to search", "Set up"
		}
		drawRow("search", tbxRowSpec{icon: "search", title: "Search Spotify", subtitle: searchSub, pill: searchPill, tone: tbxToneAccent})
		drawRow("link", tbxRowSpec{icon: "link", title: "Paste a Spotify link", subtitle: "Play a track, album, playlist or artist", pill: "Open", tone: tbxToneAccent})
		drawSection("Spotify picks", "music")
		for i, pl := range spotifyBuiltinPlaylists {
			drawRow("pl:"+strconv.Itoa(i), tbxRowSpec{icon: "music", title: pl.title, subtitle: pl.sub, pill: "Open", tone: tbxToneNeutral})
		}
		if spotifySearchReady() {
			drawSection("Search setup", "settings")
			drawRow("setup", tbxRowSpec{icon: "settings", title: "Spotify API app", subtitle: "Client ID saved · change or replace it", pill: "Change", tone: tbxToneNeutral})
		}
	case spotifyPageCollection:
		switch {
		case p.err != "":
			drawRow("retry", tbxRowSpec{icon: "warning", title: "Could not load from Spotify", subtitle: p.err, pill: "Retry", tone: tbxToneWarn})
		case p.loading && len(p.collection.Tracks) == 0:
			empty("spotify", "Loading from Spotify…", "Fetching the track list and previews")
		case len(p.collection.Tracks) == 0:
			empty("music", "Nothing to play", "Spotify did not list any tracks here")
		default:
			for i, t := range p.collection.Tracks {
				spec := tbxRowSpec{icon: "music", title: t.Title, subtitle: spotifyTrackLine(t), note: spotifyFormatDuration(t.DurationMs)}
				if strings.TrimSpace(t.PreviewURL) != "" {
					spec.pill, spec.tone = "Play", tbxToneAccent
				} else {
					spec.pill, spec.tone = "No preview", tbxToneNeutral
					spec.dim = true
				}
				drawRow("track:"+strconv.Itoa(i), spec)
			}
		}
		if p.err == "" && !p.loading && (p.collection.URL != "" || p.collection.ID != "") {
			drawRow("open", tbxRowSpec{icon: "link", title: "Open in Spotify", subtitle: "Full songs in the Spotify app or browser", pill: "Open", tone: tbxToneNeutral})
		}
	case spotifyPageSearch:
		drawRow("searchagain", tbxRowSpec{icon: "search", title: "Search again", subtitle: "Find another song, album, artist or playlist", pill: "Type", tone: tbxToneAccent})
		switch {
		case p.err != "":
			drawRow("retry", tbxRowSpec{icon: "warning", title: "Search failed", subtitle: p.err, pill: "Retry", tone: tbxToneWarn})
		case p.loading:
			empty("search", "Searching Spotify…", "Looking for \""+p.query+"\"")
		case len(p.results) == 0:
			empty("search", "No results", "Spotify found nothing for \""+p.query+"\"")
		default:
			for i, r := range p.results {
				spec := tbxRowSpec{icon: spotifyResultIcon(r.Kind), title: r.Title, subtitle: r.Subtitle, pill: spotifyResultPill(r), tone: tbxToneAccent}
				if strings.EqualFold(r.Kind, "track") {
					spec.note = spotifyFormatDuration(r.DurationMs)
				}
				drawRow("sr:"+strconv.Itoa(i), spec)
			}
		}
	}

	nav.extend(y)
	tbxUnclip(renderer)
	nav.end()
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	tbxEndFrame(renderer, config)
}

func spotifyTrackCount(n int) string {
	if n == 1 {
		return "1 track"
	}
	return strconv.Itoa(n) + " tracks"
}
