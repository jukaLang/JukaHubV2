package main

// media_hub.go — the Media screen (config scene "Tube"), drawn and driven in Go.
//
// The screen used to be the generic element renderer over a text field, four
// buttons and a one-column results list: no downloads, no history, nothing that
// worked offline, and a search that took a long time to say it could not reach
// the network. It is now a registered scene module (scene.go) laid out in
// Home's glass:
//
//   - a glass search bar — the on-screen keyboard edits the scene's own
//     search_query field, so a typed query (or a pasted link) runs through the
//     same search trigger, cache and paging as before — and a strip of tab
//     chips: For you, Trending, Shorts, Downloads, History, Favorites,
//     Library, and the Live TV and Podcasts shortcuts;
//   - For you is rows of cards: Continue watching, then a personal feed built
//     from what the user watches, saves, subscribes to and searches for
//     (Picked for you, Because you watched…, More from…), then Trending, the
//     downloads on the card and saved videos; every other tab is a grid of
//     thumbnail cards with the duration, a Downloaded badge and a watched-
//     progress bar; Downloads is a
//     list with sizes, dates, the storage limit and removal;
//   - Library is the films, shows and music already on the card, scanned in
//     the background and grouped into rows (media_hub_library.go, mlib.go);
//   - Y opens a details sheet: play, resume, download, favourite, Up Next,
//     Watch Party, copy link, remove the download; on Favorites, X removes
//     with an Undo bar (media_hub_favs.go);
//   - offline it says so at once, lands on Downloads and dials nothing; when
//     the connection comes back the online rows load by themselves.
//
// The scene's config elements stay as data: the input element is the
// keyboard's target, the searchresults element names the variable results
// land in, and the video element is the player every playback in the app draws
// into (sceneWithVideoElement). While a video is on screen this module draws
// that player itself.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// mediaHubSceneName is the config scene this module owns. The name stays
	// "Tube" so every config, achievement and shortcut keeps working; the
	// header calls it Media (sceneDisplayName).
	mediaHubSceneName = "Tube"
	// mediaTrendingVar holds the Trending list. It is runtime data, kept out of
	// jukauser.json (see init).
	mediaTrendingVar = "media_trending"
	// mediaResultsVar is the search results variable the scene's searchresults
	// element names; the keyboard's submit fills it.
	mediaResultsVar = "search_results"
	// mediaShortsVar is the Shorts feed the Shorts scene shares.
	mediaShortsVar = "shorts_list"
	// mediaSubsVar holds the latest uploads from subscribed channels.
	mediaSubsVar = "media_subs"
	// mediaRecentSearchKey keeps the last searches (persisted with the user
	// config like any other Custom value).
	mediaRecentSearchKey = "media_recent_searches"
	// mediaHubPageSize is one fetch: a grid row is four cards, and the native
	// search answers twenty per request, so one request fills five rows.
	mediaHubPageSize = 20
	// mediaRecentSearchMax bounds the recent-search chips.
	mediaRecentSearchMax = 8
	// mediaRowCards bounds a For you row: rows are a taste, the tabs are the lists.
	mediaRowCards = 12
	// mediaRebuildEvery refreshes progress bars and badges while on screen.
	mediaRebuildEvery = uint64(2000)
	// mediaQueuePollEvery is how often the Downloads tab re-reads the queue
	// while something is transferring.
	mediaQueuePollEvery = uint64(250)
	// mediaTrendingStale is how old the Trending list may be before entering
	// Media refreshes it.
	mediaTrendingStale = 30 * time.Minute
	// mediaSearchWait bounds the "Searching…" state when a search never
	// reports back (the search itself is bounded by mediaSearchTimeout).
	mediaSearchWait = 90 * time.Second
)

// mediaTab is one chip of the strip.
type mediaTab int

const (
	mediaTabForYou mediaTab = iota
	mediaTabSearch
	mediaTabTrending
	mediaTabShorts
	mediaTabDownloads
	mediaTabHistory
	mediaTabFavorites
	mediaTabLibrary
	mediaTabLiveTV
	mediaTabPodcasts
	mediaTabSubscriptions
	// mediaTabMovies is Movies & TV (media_movies.go). It is last in the
	// enum and second in the strip (mediaTabOrder).
	mediaTabMovies
	mediaTabCount
)

// mediaTabLabel and mediaTabIcon name a chip. Icons are canonical names drawn
// by DrawHomeIcon.
func mediaTabLabel(t mediaTab) string {
	switch t {
	case mediaTabSearch:
		return "Results"
	case mediaTabTrending:
		return "Trending"
	case mediaTabShorts:
		return "Shorts"
	case mediaTabDownloads:
		return "Downloads"
	case mediaTabHistory:
		return "History"
	case mediaTabFavorites:
		return "Favorites"
	case mediaTabLibrary:
		return "Library"
	case mediaTabLiveTV:
		return "Live TV"
	case mediaTabPodcasts:
		return "Podcasts"
	case mediaTabSubscriptions:
		return "Subscriptions"
	case mediaTabMovies:
		return "Movies & TV"
	}
	return "For you"
}

func mediaTabIcon(t mediaTab) string {
	switch t {
	case mediaTabSearch:
		return "search"
	case mediaTabTrending:
		return "sparkles"
	case mediaTabShorts:
		return "video"
	case mediaTabDownloads:
		return "download"
	case mediaTabHistory:
		return "clock"
	case mediaTabFavorites:
		return "heart"
	case mediaTabLibrary:
		return "grid"
	case mediaTabLiveTV:
		return "globe"
	case mediaTabPodcasts:
		return "mic"
	case mediaTabSubscriptions:
		return "heart"
	case mediaTabMovies:
		return "tv"
	}
	return "home"
}

// mediaTabShortcut reports a chip that opens another screen instead of a list.
func mediaTabShortcut(t mediaTab) bool { return t == mediaTabLiveTV || t == mediaTabPodcasts }

// mediaTabNeedsNetwork reports a tab whose list only exists online.
func mediaTabNeedsNetwork(t mediaTab) bool {
	switch t {
	case mediaTabTrending, mediaTabShorts, mediaTabLiveTV, mediaTabPodcasts, mediaTabSubscriptions:
		return true
	}
	return false
}

// mediaZone is where the D-pad focus is.
type mediaZone int

const (
	mediaZoneSearch mediaZone = iota
	mediaZoneTabs
	mediaZoneContent
)

// mediaRowKind names a For you row.
type mediaRowKind int

const (
	mediaRowContinue mediaRowKind = iota
	mediaRowRecentSearch
	mediaRowTrending
	mediaRowDownloads
	mediaRowSaved
	// The personalised For you rows (media_personalized.go).
	mediaRowPicked
	mediaRowBecause
	mediaRowChannel
	mediaRowTopic
	mediaRowTune
	// The Library's rows (media_hub_library.go).
	mediaRowLibContinue
	mediaRowLibRecent
	mediaRowLibMovies
	mediaRowLibShows
	mediaRowLibMusic
	// The Movies & TV rows (media_movies.go). mediaRowMtvFilms stays last:
	// the free collections' rows are mediaRowMtvFilms + their index.
	mediaRowMtvContinue
	mediaRowMtvRecent
	mediaRowMtvMovies
	mediaRowMtvShows
	mediaRowMtvNetwork
	mediaRowMtvSetup
	mediaRowMtvFilms
)

// mediaCardTitleMaxLines is how many lines a card's title may take: long video
// titles are the norm, so a card gives them two lines instead of cutting them
// to one.
const mediaCardTitleMaxLines = 2

// mediaCardTitleWrap is a card's title as last wrapped for drawing. Wrapping
// walks the text word by word, so it is kept per title and width instead of
// running every frame.
type mediaCardTitleWrap struct {
	title string
	w     int32
	lines [mediaCardTitleMaxLines]string
	n     int
	ready bool
}

// mediaCard is one thumbnail card, with every string it draws measured out of
// the frame loop: the strings are built when the list changes, never per frame.
type mediaCard struct {
	video VideoInfo
	title string
	meta  string
	// titleWrap caches the title wrapped to the card's width (mediaDrawCard
	// fills it; render thread only).
	titleWrap mediaCardTitleWrap
	// metaShort says the same thing in fewer glyphs, for a card too narrow
	// for meta (mediaCardLine). It drops nothing unless meta cannot be said
	// whole; "2 seasons · 2 eps · 1h 57m" for a narrow show card.
	metaShort string
	detail    string
	duration  string
	art       [2]string
	progress  float64

	downloaded bool
	favorite   bool
	vertical   bool

	// A library entry (plays from the card, works offline).
	libID     string
	path      string
	overLimit bool
	kept      bool

	// A live queue row on the Downloads tab.
	queueID     int64
	queueStatus downloadStatus
	queuePct    float64
	queued      bool

	// A Media Library card (media_hub_library.go): what it stands for, the
	// group or file behind it, the glyph its placeholder shows, and whether
	// its picture is shown whole (an album cover) rather than cropped.
	mlibKind   mlibCardKind
	mlibKey    string
	glyph      string
	artContain bool

	// A Movies & TV card (media_movies.go): what it stands for and the
	// item, folder, server or source behind it.
	mtvKind mtvCardKind
	mtvKey  string
}

// mediaRow is one For you row. empty is what a row without cards says
// ("Nothing here yet" when it is "").
type mediaRow struct {
	kind mediaRowKind
	// key tells two rows of the same kind apart when one is tied to a seed or
	// a channel ("because:<id>", "channel:<id>").
	key    string
	title  string
	cards  []mediaCard
	chips  []string
	focus  int
	scroll float64
	empty  string
}

// mediaSliceSig identifies a published result list without copying it.
type mediaSliceSig struct {
	n     int
	first *VideoInfo
}

// mediaBuildKey is everything the visible list is built from; a change of any
// part rebuilds it.
type mediaBuildKey struct {
	tab      mediaTab
	libGen   uint64
	favSig   [4]int64
	trending mediaSliceSig
	results  mediaSliceSig
	shorts   mediaSliceSig
	online   bool
	recent   int
	local    int
	queue    int64
	limit    int
	mlib     uint64
	mtv      uint64
	personal uint64
	feed     uint64
}

// mediaHitKind is what a drawn rect does when it is clicked.
type mediaHitKind int

const (
	mediaHitSearch mediaHitKind = iota
	mediaHitTab
	mediaHitCard
	mediaHitRecent
	mediaHitChip
	mediaHitSheetAction
	mediaHitSheetScrim
	mediaHitConfirm
	mediaHitStateAction
	// mediaHitRemove is the bin on a focused Favorites card, mediaHitUndo the
	// Undo bar's button (media_hub_favs.go).
	mediaHitRemove
	mediaHitUndo
)

// mediaHit is one clickable rect recorded while drawing, so a tap resolves what
// was actually painted.
type mediaHit struct {
	kind mediaHitKind
	a, b int
	rect sdl.Rect
}

// mediaSheetAction is one row of the details sheet.
type mediaSheetAction int

const (
	mediaActPlay mediaSheetAction = iota
	mediaActPlayStart
	mediaActDownload
	mediaActRemoveDownload
	mediaActFavorite
	mediaActUpNext
	mediaActParty
	mediaActCopy
	mediaActRetry
	mediaActCancelDownload
	// mediaActOpen opens a Library show, album or See all list.
	mediaActOpen
	// mediaActDownloadAudio saves a web video's sound as a track (yt-dlp).
	mediaActDownloadAudio
	// mediaActExtractAudio saves the sound of a video on the card as a track
	// (ffmpeg, mediaextract.go).
	mediaActExtractAudio
	// mediaActSubscribe toggles a YouTube channel subscription (no sign-in).
	mediaActSubscribe
	// mediaActNotInterested hides a video from the personalised picks and
	// mediaActDontRecommendChannel hides its channel from them
	// (media_personalized.go).
	mediaActNotInterested
	mediaActDontRecommendChannel
)

// mediaSheet is the details sheet for one card.
type mediaSheet struct {
	open    bool
	card    mediaCard
	actions []mediaSheetAction
	labels  []string
	focus   int
	lines   []string
	info    string
}

// mediaConfirmKind is what a confirmation does on OK.
type mediaConfirmKind int

const (
	mediaConfirmRemove mediaConfirmKind = iota
	mediaConfirmRemoveOldest
	// mediaConfirmFavDownload asks whether a removed favourite's download
	// goes too (media_hub_favs.go).
	mediaConfirmFavDownload
)

// mediaConfirm is the small modal that guards a deletion. cancel names the
// left button when it is not "Cancel".
type mediaConfirm struct {
	open   bool
	kind   mediaConfirmKind
	libID  string
	ids    []string
	title  string
	body   string
	ok     string
	cancel string
	focus  int // 0 = Cancel, 1 = OK
	freed  int64
	back   mediaZone
}

// mediaHub is the screen's state. It is only touched on the main thread.
var mediaHub = struct {
	tab      mediaTab
	tabs     [mediaTabCount]mediaTab
	tabN     int
	zone     mediaZone
	tabFocus int

	rows []mediaRow
	row  int

	cards []mediaCard
	index int
	// previewStart is when the focused card began showing its preview frames.
	// Zero means "no preview yet"; the art routine shows the poster instead.
	previewStart uint64
	scrollY      float64

	// chipFocus is the Downloads header chip under the ring, -1 on the list.
	chipFocus int
	chipN     int

	built   mediaBuildKey
	builtAt uint64
	queueAt uint64
	queueN  int64

	query         string
	searchGen     uint64
	searchPending bool
	searchAt      time.Time
	hasSearch     bool
	localResults  []dlLibraryEntry
	localSearch   bool
	recent        []string

	online        bool
	onlineKnown   bool
	backOnlineAt  uint64
	offlineLanded bool
	deferLoad     bool
	ytdlpChecked  bool

	sheet   mediaSheet
	confirm mediaConfirm

	hits []mediaHit

	playerShown  bool
	chromeHeld   bool
	freeAt       time.Time
	footer       []FooterHint
	footerKey    int
	playerElem   Element
	playerRect   sdl.Rect
	playerCanvas [2]int32
	downloadsN   int
	downloadsTag string
}{tab: mediaTabForYou, chipFocus: -1, footerKey: -1}

// mediaPlayOrigin is the scene a playback was started from, recorded where
// every Play routes through (ensureVideoScene). Media's own Back keeps a video
// it started floating over its browser; a file opened from Files returns there.
var mediaPlayOrigin struct {
	mu    sync.Mutex
	scene string
}

func init() {
	registerScene(mediaHubScene{sceneBase{name: mediaHubSceneName}})
	// Runtime lists, rebuilt every session: never written into jukauser.json.
	volatileCustomVars[mediaTrendingVar] = true
	mediaFreeBytes.Store(-1)
}

// mediaHubScene is the registry entry (scene.go).
type mediaHubScene struct{ sceneBase }

func (mediaHubScene) render(r *sdl.Renderer, c *Config) bool {
	mediaHubRender(r, c)
	return true
}

func (mediaHubScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return mediaHubHandleKey(e, c)
}

func (mediaHubScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return mediaHubHandleController(e, c)
}

// mediaHubOwnsScene reports whether a scene name is the Media screen.
func mediaHubOwnsScene(name string) bool { return name == mediaHubSceneName }

// mediaHubIsCurrent reports whether the Media screen is the scene on screen.
func mediaHubIsCurrent(config *Config) bool {
	return config != nil && currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) &&
		mediaHubOwnsScene(config.Scenes[currentSceneIndex].Name)
}

// mediaNotePlayOrigin records the scene a playback is being started from. It
// is called by ensureVideoScene, before it switches to the player scene.
func mediaNotePlayOrigin(config *Config) {
	name := ""
	if config != nil && currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) {
		name = config.Scenes[currentSceneIndex].Name
	}
	mediaPlayOrigin.mu.Lock()
	mediaPlayOrigin.scene = name
	mediaPlayOrigin.mu.Unlock()
}

// mediaForgetPlayOrigin clears the origin when playback ends, so a session
// started later without going through ensureVideoScene is not Media's.
func mediaForgetPlayOrigin() {
	mediaPlayOrigin.mu.Lock()
	mediaPlayOrigin.scene = ""
	mediaPlayOrigin.mu.Unlock()
}

// mediaHubOwnsPlayback reports whether the session on screen was started from
// the Media screen itself.
func mediaHubOwnsPlayback() bool {
	mediaPlayOrigin.mu.Lock()
	origin := mediaPlayOrigin.scene
	mediaPlayOrigin.mu.Unlock()
	return origin == mediaHubSceneName && playerPhase() != "idle"
}

// mediaHubPlayerOnScreen reports whether the Media scene is drawing the player
// right now: a session is live and it is not floating in the mini window.
func mediaHubPlayerOnScreen() bool {
	if playerPhase() == "idle" {
		return false
	}
	return !videoMiniActive() || videoFullscreen
}

// ── Entry points ─────────────────────────────────────────────────────────────

// mediaOpenDownloads opens Media on its Downloads view (cross-area contract:
// other areas call it with exactly this name — Home's search index and the
// Settings model do; the Start menu and the activity feed still open the
// transfer queue panel, openDownloadsPanel).
func mediaOpenDownloads(config *Config) {
	dlLibraryRefresh()
	mediaHubSelectTab(config, mediaTabDownloads, false)
	mediaHub.zone = mediaZoneContent
	mediaHub.chipFocus = -1
	if config == nil {
		return
	}
	idx := sceneIndexExact(config, mediaHubSceneName)
	if idx < 0 {
		// A config without the Media scene still has the queue panel.
		openDownloadsPanel()
		return
	}
	if idx != currentSceneIndex {
		changeSceneTo(config, idx)
	}
}

// mediaHubEnter runs when the Media scene becomes current (core.go's scene
// transition). Loads start here, never from the frame loop; offline nothing
// dials and the screen lands on Downloads.
func mediaHubEnter(config *Config) {
	dlSettingsSync(config)
	dlLibraryRefresh()
	mediaHubLoadRecentSearches(config)
	// Rebuild the taste profile on entry: content-block rules may have changed
	// in Settings while Media was away, and they are not part of the cheap
	// favorites/subscriptions/search input signature.
	mediaPersonal.haveInput = false
	mediaHub.online = IsOnline()
	mediaHub.onlineKnown = true
	mediaHub.ytdlpChecked = false
	mediaHub.deferLoad = false
	mediaHub.sheet = mediaSheet{}
	mediaHub.confirm = mediaConfirm{}
	mediaHub.builtAt = 0
	mediaHub.footerKey = -1
	// Only a search started from here on moves the screen to Results; one that
	// ran before Media was entered is not the user's current question.
	mediaSearchMu.Lock()
	mediaHub.searchGen = mediaSearchGen[mediaResultsVar]
	mediaSearchMu.Unlock()
	if mediaHub.tab == mediaTabLibrary {
		// The Library is all on the card: it opens offline as well.
		mlibEnterTab(config)
	}
	if mediaHub.tab == mediaTabMovies {
		// Home-network servers answer without the internet too.
		mtvEnterTab()
	}
	if !mediaHub.online {
		if mediaTabNeedsNetwork(mediaHub.tab) || mediaHub.tab == mediaTabForYou || mediaHub.tab == mediaTabSearch {
			mediaHubSelectTab(config, mediaTabDownloads, false)
			mediaHub.offlineLanded = true
		}
		mediaHub.zone = mediaZoneContent
		return
	}
	mediaHub.offlineLanded = false
	if videoPrepareActive() || playerPhase() != "idle" {
		// Media hosts every player in the app, so it is often entered just to
		// show a video (a file from Files, Home's Continue card): the rows load
		// once the browser itself is on screen, not behind the picture.
		mediaHub.deferLoad = true
		return
	}
	if mediaHubWantsTrending(mediaHub.tab) {
		mediaHubLoadTrending(config, false)
	}
	if mediaHub.tab == mediaTabShorts {
		mediaHubLoadShorts(config)
	}
	if mediaHub.tab == mediaTabSubscriptions {
		mediaHubLoadSubs(config)
	}
	if IsOnline() {
		go ytSubsCheckNew(config)
	}
	mediaHubCheckYtDlp(config)
}

// mediaHubReleaseMemory drops the lists built solely to draw the Media screen.
// The selected tab and search query stay; entry rebuilds cards from the saved
// results and library, including an offline local search.
func mediaHubReleaseMemory() {
	getThumbnailTextures().ClearKeys(mediaThumbKeys)
	clearThumbnailDataKeys(mediaThumbKeys)
	mediaThumbKeys = map[string]struct{}{}
	mediaHub.rows = nil
	mediaHub.cards = nil
	mediaHub.localResults = nil
	mediaHub.recent = nil
	mediaHub.hits = nil
	mediaHub.sheet = mediaSheet{}
	mediaHub.confirm = mediaConfirm{}
	mediaHub.footer = nil
	mediaHub.footerKey = -1
	mediaHub.playerElem = Element{}
	mediaHub.builtAt = 0
	mediaLibraryView.entries = nil
	mediaLibraryView.valid = false
	mediaLibraryView.loaded = false
	mediaThumbAsked = map[string]uint64{}
	mediaConfirmLinesCache.text = ""
	mediaConfirmLinesCache.lines = nil
}

// mediaHubTabShown is the tab on screen while Media is up, -1 while it is not.
// mediaHubTick writes it on the main loop; background work that must not read
// mediaHub itself (the search a yt-dlp update re-runs) reads it instead.
var mediaHubTabShown atomic.Int32

// mediaHubSearchRetryBlocked reports whether re-running the search behind the
// Results tab would take the screen from the user: Media is up on another
// tab, and a new search generation makes it switch to Results (mediaHubTick).
// On another screen — the legacy Tube scene, say — a re-run moves nothing.
func mediaHubSearchRetryBlocked() bool {
	shown := mediaHubTabShown.Load()
	return shown >= 0 && shown != int32(mediaTabSearch)
}

// mediaHubTick runs every frame from the main loop. It is a few comparisons
// unless the screen is up: connectivity changes, a finished search, and the
// settings mirror.
func mediaHubTick(config *Config) {
	if !mediaHubIsCurrent(config) {
		mediaHubTabShown.Store(-1)
		// Music's shelves share the index and keep its scan alive while
		// browsing. Other scenes stop it until the next library visit.
		musicBrowsing := musicShelf.open && config != nil && currentSceneIndex >= 0 &&
			currentSceneIndex < len(config.Scenes) && config.Scenes[currentSceneIndex].Name == "MusicPlayer"
		if mlibScanning.Load() && !musicBrowsing {
			mlibCancelScan()
		}
		return
	}
	mediaHubTabShown.Store(int32(mediaHub.tab))
	if transitionPhase != "none" {
		return
	}
	online := IsOnline()
	if !mediaHub.onlineKnown {
		mediaHub.online = online
		mediaHub.onlineKnown = true
	}
	if online != mediaHub.online {
		mediaHub.online = online
		mediaHub.builtAt = 0
		if online {
			// Back online: the rows that need the network load by themselves,
			// with no button to press.
			mediaHub.backOnlineAt = sdl.GetTicks64()
			if mediaHubWantsTrending(mediaHub.tab) {
				mediaHubLoadTrending(config, false)
			}
			if mediaHub.tab == mediaTabShorts {
				mediaHubLoadShorts(config)
			}
			mediaHubCheckYtDlp(config)
			if mediaHub.offlineLanded && mediaHub.tab == mediaTabDownloads && mediaHub.zone != mediaZoneContent {
				mediaHubSelectTab(config, mediaTabForYou, false)
			}
			mediaHub.offlineLanded = false
		}
	}
	// A search the keyboard started (vkTriggerSceneSearch) shows up as a new
	// generation of the results variable: follow it onto the Results tab.
	mediaSearchMu.Lock()
	gen := mediaSearchGen[mediaResultsVar]
	mediaSearchMu.Unlock()
	if gen != mediaHub.searchGen {
		mediaHub.searchGen = gen
		if !mediaHub.localSearch {
			mediaHub.hasSearch = true
			mediaHub.searchPending = true
			mediaHub.searchAt = time.Now()
			if q, ok := config.Variables.Custom["search_query"].(string); ok && strings.TrimSpace(q) != "" {
				mediaHub.query = strings.TrimSpace(q)
			}
			mediaHubSelectTab(config, mediaTabSearch, false)
		}
	}
	if mediaHub.searchPending {
		_, have := config.Variables.Custom[mediaResultsVar].([]VideoInfo)
		errVal, hasErr := config.Variables.Custom["search_error"]
		if have || (hasErr && errVal != nil) || time.Since(mediaHub.searchAt) > mediaSearchWait {
			mediaHub.searchPending = false
		}
	}
	if mediaHubPlayerOnScreen() {
		if !mediaHub.playerShown {
			mediaHub.playerShown = true
			mediaHub.sheet = mediaSheet{}
		}
	} else if mediaHub.playerShown {
		mediaHub.playerShown = false
		mediaHub.builtAt = 0
		// Where a library video was left feeds the Library's Continue
		// watching, beyond the player's twenty-entry recent list.
		go mlibSyncResume()
		mtvAfterPlayback()
	}
	if mediaHub.deferLoad && !mediaHubPlayerOnScreen() && !videoPrepareActive() {
		mediaHub.deferLoad = false
		if mediaHubWantsTrending(mediaHub.tab) {
			mediaHubLoadTrending(config, false)
		}
		if mediaHub.tab == mediaTabShorts {
			mediaHubLoadShorts(config)
		}
		mediaHubCheckYtDlp(config)
	}
	if frameCount%30 == 0 {
		dlSettingsSync(config)
	}
}

// ── Tabs ─────────────────────────────────────────────────────────────────────

// mediaTabOrder is the strip after the Results chip, a fixed array so building
// the strip every frame allocates nothing.
var mediaTabOrder = [...]mediaTab{mediaTabForYou, mediaTabMovies, mediaTabTrending, mediaTabShorts, mediaTabDownloads,
	mediaTabHistory, mediaTabFavorites, mediaTabSubscriptions, mediaTabLibrary, mediaTabLiveTV, mediaTabPodcasts}

// mediaHubTabs returns the chips in strip order. Results joins the strip once a
// search has run.
func mediaHubTabs() []mediaTab {
	n := 0
	if mediaHub.hasSearch {
		mediaHub.tabs[n] = mediaTabSearch
		n++
	}
	for _, t := range mediaTabOrder {
		// A hidden Shorts feed has no tab: the one screen whose whole point is
		// Shorts would open on nothing (contentblock.go).
		if t == mediaTabShorts && contentBlockShortsHidden() {
			continue
		}
		mediaHub.tabs[n] = t
		n++
	}
	mediaHub.tabN = n
	return mediaHub.tabs[:n]
}

// mediaHubTabIndex is a tab's position in the strip, or -1.
func mediaHubTabIndex(t mediaTab) int {
	for i, cur := range mediaHubTabs() {
		if cur == t {
			return i
		}
	}
	return -1
}

// mediaHubSelectTab shows a tab. sound is false for selections the code makes
// on the user's behalf (offline landing, a search starting).
func mediaHubSelectTab(config *Config, t mediaTab, sound bool) {
	if t == mediaTabSearch && !mediaHub.hasSearch {
		t = mediaTabForYou
	}
	if t == mediaTabShorts && contentBlockShortsHidden() {
		t = mediaTabForYou
	}
	changed := mediaHub.tab != t
	if changed {
		mediaHub.tab = t
		mediaHub.index = 0
		mediaHub.row = 0
		mediaHub.scrollY = 0
		mediaHub.chipFocus = -1
		mediaHub.builtAt = 0
		if sound {
			PlayNavSound()
		}
		if !mediaHubWantsTrending(t) && cancelMediaSearch(mediaTrendingVar) {
			// A refresh stopped mid-flight is still due when the user returns.
			mediaTrendingLoadedAt = time.Time{}
		}
	}
	if i := mediaHubTabIndex(t); i >= 0 {
		mediaHub.tabFocus = i
	}
	if t == mediaTabShorts && config != nil {
		if vids, _ := config.Variables.Custom[mediaShortsVar].([]VideoInfo); len(vids) == 0 {
			mediaHubLoadShorts(config)
		}
	}
	if t == mediaTabSubscriptions && changed && config != nil {
		mediaHubLoadSubs(config)
	}
	if t == mediaTabDownloads {
		dlLibraryEnsureLoaded()
		mediaHubRefreshFree()
	}
	if t == mediaTabLibrary && changed {
		mlibEnterTab(config)
	}
	if t == mediaTabMovies && changed {
		mtvEnterTab()
	}
	if changed && mediaHubWantsTrending(t) && config != nil && mediaHubIsCurrent(config) &&
		!mediaHub.deferLoad && !videoPrepareActive() && playerPhase() == "idle" {
		mediaHubLoadTrending(config, false)
	}
	if changed && config != nil && mediaHubIsCurrent(config) && !mediaHub.deferLoad {
		mediaHubCheckYtDlp(config)
	}
	if changed && config != nil {
		// Build the new tab now rather than at the next frame: the press that
		// chose it decides where the focus goes from the new tab's cards.
		mediaHubEnsureBuilt(config)
	}
}

// mediaHubStepTab moves the selection one data tab left or right, skipping the
// shortcut chips (they open other screens and are only pressed on purpose).
func mediaHubStepTab(config *Config, delta int) {
	tabs := mediaHubTabs()
	cur := mediaHubTabIndex(mediaHub.tab)
	for step := 0; step < len(tabs); step++ {
		cur += delta
		if cur < 0 || cur >= len(tabs) {
			return
		}
		if !mediaTabShortcut(tabs[cur]) {
			mediaHubSelectTab(config, tabs[cur], true)
			return
		}
	}
}

// mediaHubOpenShortcut opens the screen behind a shortcut chip.
func mediaHubOpenShortcut(config *Config, t mediaTab) {
	if config == nil {
		return
	}
	if !IsOnline() {
		ShowToast(offlineReasonFor(mediaTabLabel(t)), ToastKindWarning)
		return
	}
	PlayActivateSound()
	switch t {
	case mediaTabLiveTV:
		if idx := sceneIndexExact(config, "LiveTV"); idx >= 0 {
			changeSceneTo(config, idx)
			return
		}
		ShowToast("This build has no Live TV screen", ToastKindInfo)
	case mediaTabPodcasts:
		if idx := sceneIndexExact(config, "Podcasts"); idx >= 0 {
			changeSceneTo(config, idx)
			return
		}
		openPodcastPanel()
	}
}

// ── Loading ──────────────────────────────────────────────────────────────────

// mediaHubCommand builds a yt-dlp search command for query (a literal or the
// $search_query placeholder) with Media's page size. It is the command the
// native search path answers in-process (youtubesearch.go), so the extractor
// only runs when that fails.
func mediaHubCommand(config *Config, query string) string {
	base := fmt.Sprintf(`yt-dlp --flat-playlist --dump-single-json --default-search ytsearch --no-playlist --no-check-certificate --geo-bypass --skip-download --quiet --ignore-errors --playlist-start 1 --playlist-end %d "ytsearch%d:%s"`,
		mediaHubPageSize, mediaHubPageSize, query)
	if extra := ytDlpExtraArgs(config); extra != "" {
		return base + " " + extra
	}
	return base
}

// mediaTrendingLoadedAt is when the Trending list was last requested.
var mediaTrendingLoadedAt time.Time

// mediaHubWantsTrending reports whether the selected tab displays that feed.
func mediaHubWantsTrending(t mediaTab) bool {
	return t == mediaTabForYou || t == mediaTabTrending
}

// mediaHubCheckYtDlp checks the helper once per online Media visit, in the
// background; the updater itself bounds the checks to a few a day.
func mediaHubCheckYtDlp(config *Config) {
	if mediaHub.ytdlpChecked || config == nil || !IsOnline() {
		return
	}
	// Any Media visit asks: the helper is checked at most a few times a day
	// anyway (ytdlpRoutineCheckEvery), and a user who only opens their own
	// links must still get the newest extractor.
	mediaHub.ytdlpChecked = true
	go requestYtDlpUpdate(config, ytdlpTriggerRoutine, nil)
}

// mediaHubLoadTrending fetches the Trending list unless it is fresh. Never
// offline: the offline state is drawn instead.
func mediaHubLoadTrending(config *Config, force bool) {
	if config == nil || !IsOnline() {
		return
	}
	if vids, _ := config.Variables.Custom[mediaTrendingVar].([]VideoInfo); len(vids) > 0 && !force &&
		time.Since(mediaTrendingLoadedAt) < mediaTrendingStale {
		return
	}
	mediaTrendingLoadedAt = time.Now()
	// Show the last saved list immediately, then replace it with a fresh page.
	// The regular search path stops at a still-valid cache entry, even when
	// Media's shorter refresh interval says this list is due for an update.
	executeYouTubeSearchFresh(config, mediaHubCommand(config, "trending"), mediaTrendingVar, snapshotVars(config))
}

// mediaHubLoadShorts fetches the Shorts feed the Shorts scene also plays from.
func mediaHubLoadShorts(config *Config) {
	if config == nil || !IsOnline() || contentBlockShortsHidden() {
		return
	}
	fetchYouTubeShorts(config, mediaShortsVar, snapshotVars(config))
}

// mediaHubLoadSubs fetches the latest uploads from subscribed channels.
func mediaHubLoadSubs(config *Config) {
	if config == nil || !IsOnline() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytTubeTimeout*2)
		defer cancel()
		videos, newCount := ytSubsRefresh(ctx)
		tbxPost(func() {
			if config.Variables.Custom == nil {
				config.Variables.Custom = map[string]interface{}{}
			}
			config.Variables.Custom[mediaSubsVar] = videos
			mediaHub.builtAt = 0
			if mediaHub.tab == mediaTabSubscriptions {
				mediaHubEnsureBuilt(config)
			}
			if newCount > 0 && mediaHub.tab != mediaTabSubscriptions {
				if newCount == 1 {
					ShowToast("1 new video from your subscriptions", ToastKindInfo)
				} else {
					ShowToast(fmt.Sprintf("%d new videos from your subscriptions", newCount), ToastKindInfo)
				}
			}
		})
	}()
}

// mediaHubTabVar is the results variable behind a paged tab.
func mediaHubTabVar(t mediaTab) string {
	switch t {
	case mediaTabSearch:
		return mediaResultsVar
	case mediaTabTrending:
		return mediaTrendingVar
	case mediaTabSubscriptions:
		return mediaSubsVar
	}
	return ""
}

// mediaHubLoadMore appends the next page of the visible paged list. It is R2,
// PageDown, and what scrolling past the last row does.
func mediaHubLoadMore(config *Config, quiet bool) bool {
	if mediaHub.tab == mediaTabMovies {
		// A free collection's See all list pages on (media_movies.go).
		return mtvLoadMore(quiet)
	}
	resultVar := mediaHubTabVar(mediaHub.tab)
	if resultVar == "" || config == nil || (mediaHub.tab == mediaTabSearch && mediaHub.localSearch) {
		return false
	}
	if !IsOnline() {
		if !quiet {
			ShowToast(offlinePlainNotice, ToastKindWarning)
		}
		return false
	}
	state, ok := mediaPageState(resultVar)
	if !ok {
		return false
	}
	if vids, _ := config.Variables.Custom[resultVar].([]VideoInfo); len(vids) == 0 {
		return false
	}
	if state.done {
		if !quiet {
			ShowToast("No more results", ToastKindInfo)
		}
		return false
	}
	if mediaPageLoading(resultVar) {
		return true
	}
	next := state.page + 1
	command := buildMediaPageCommand(state.command, state.pageSize, next)
	markMediaPageRequested(resultVar, next)
	mediaExecutePage(config, command, resultVar, snapshotVars(config), true)
	return true
}

// ── Search ───────────────────────────────────────────────────────────────────

// mediaHubSearchInput returns the index of the scene's search field.
func mediaHubSearchInput(config *Config) (int, int) {
	if config == nil {
		return -1, -1
	}
	idx := sceneIndexExact(config, mediaHubSceneName)
	if idx < 0 {
		return -1, -1
	}
	for i, el := range config.Scenes[idx].Elements {
		if el.Type == "input" {
			return idx, i
		}
	}
	return idx, -1
}

// mediaHubOpenSearch opens the on-screen keyboard on the search field. The
// submit runs the scene's search trigger, which mediaHubInterceptSearch takes.
func mediaHubOpenSearch(config *Config) bool {
	sceneIdx, inputIdx := mediaHubSearchInput(config)
	if sceneIdx < 0 || inputIdx < 0 {
		ShowToast("This Media screen has no search field", ToastKindInfo)
		return false
	}
	PlayActivateSound()
	vkOpenSceneInput(config, sceneIdx, inputIdx)
	return true
}

// mediaHubSearchEditing reports whether the keyboard is typing the search field.
func mediaHubSearchEditing(config *Config) bool {
	sceneIdx, inputIdx := mediaHubSearchInput(config)
	return virtualKeyboardActive && inputIdx >= 0 && activeSceneIndex == sceneIdx && activeElementIndex == inputIdx
}

// mediaHubInterceptSearch takes the scene's search trigger while Media is on
// screen (runMediaSearchTrigger calls it first). A link plays, an offline query
// searches the downloads, and an online query runs with Media's page size.
func mediaHubInterceptSearch(config *Config, trigger string) bool {
	if !mediaHubIsCurrent(config) {
		return false
	}
	switch trigger {
	case "youtube_smart", "youtube_search":
		// Get the query first
		query := ""
		if v, ok := config.Variables.Custom["search_query"].(string); ok {
			query = strings.TrimSpace(v)
		}
		if query == "" {
			return true
		}
		mediaHubRunSearch(config, query)
		return true
	default:
		return false
	}
}

// mediaHubRunSearch runs one query from the search bar or a recent chip.
func mediaHubRunSearch(config *Config, query string) {
	query = strings.TrimSpace(query)
	if query == "" || config == nil {
		return
	}
	config.Variables.Custom["search_query"] = query
	mediaHubRememberSearch(config, query)
	if looksLikeStreamURL(query) {
		if !IsOnline() {
			ShowToast(offlinePlainNotice, ToastKindWarning)
			return
		}
		playVideoURL(config, query)
		return
	}
	trophyEvent(tkVideoSearch) // online, or offline through the downloads
	mediaHub.query = query
	mediaHub.hasSearch = true
	if !IsOnline() {
		// Offline the search bar searches what is on the card, and says so.
		mediaHub.localSearch = true
		mediaHub.localResults = mediaHubLocalSearch(query)
		mediaHub.searchPending = false
		mediaHub.builtAt = 0
		mediaHubSelectTab(config, mediaTabSearch, false)
		mediaHub.zone = mediaZoneContent
		return
	}
	mediaHub.localSearch = false
	delete(config.Variables.Custom, mediaResultsVar)
	delete(config.Variables.Custom, "search_error")
	mediaHub.searchPending = true
	mediaHub.searchAt = time.Now()
	// A typed search asks for what the site has now, so it is not answered from
	// the hour a fetched page would otherwise be reused (executeYouTubeSearchFresh).
	executeYouTubeSearchFresh(config, mediaHubCommand(config, "$search_query"), mediaResultsVar, snapshotVars(config))
	mediaHubSelectTab(config, mediaTabSearch, false)
	mediaHub.zone = mediaZoneContent
}

// mediaHubLocalSearch filters the downloads by title and channel.
func mediaHubLocalSearch(query string) []dlLibraryEntry {
	entries, _, _ := dlLibrarySnapshot()
	return mediaFilterLibrary(entries, query)
}

// mediaFilterLibrary is the offline search itself: the entries whose title or
// channel contains query, in library order.
func mediaFilterLibrary(entries []dlLibraryEntry, query string) []dlLibraryEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]dlLibraryEntry, 0, 8)
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Title), q) || strings.Contains(strings.ToLower(e.Channel), q) {
			out = append(out, e)
		}
	}
	return out
}

// mediaHubLoadRecentSearches reads the recent-search chips from the config.
func mediaHubLoadRecentSearches(config *Config) {
	if config == nil {
		return
	}
	mediaHub.recent = mediaParseRecentSearches(config.Variables.Custom[mediaRecentSearchKey])
}

// mediaParseRecentSearches accepts the list as it comes back from JSON
// ([]interface{}) or as the session wrote it ([]string).
func mediaParseRecentSearches(v interface{}) []string {
	out := make([]string, 0, mediaRecentSearchMax)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && len(out) < mediaRecentSearchMax {
			out = append(out, s)
		}
	}
	switch list := v.(type) {
	case []string:
		for _, s := range list {
			add(s)
		}
	case []interface{}:
		for _, item := range list {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	}
	return out
}

// mediaPushRecentSearch puts query first, without a repeat, within the cap.
func mediaPushRecentSearch(list []string, query string) []string {
	query = strings.TrimSpace(query)
	out := make([]string, 0, mediaRecentSearchMax)
	if query != "" {
		out = append(out, query)
	}
	for _, s := range list {
		if len(out) >= mediaRecentSearchMax {
			break
		}
		if !strings.EqualFold(strings.TrimSpace(s), query) && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// mediaHubRememberSearch records a query among the recent searches and saves it.
func mediaHubRememberSearch(config *Config, query string) {
	if incognitoOn(config) {
		return
	}
	if looksLikeStreamURL(query) {
		return
	}
	mediaHub.recent = mediaPushRecentSearch(mediaHub.recent, query)
	stored := make([]interface{}, 0, len(mediaHub.recent))
	for _, s := range mediaHub.recent {
		stored = append(stored, s)
	}
	config.Variables.Custom[mediaRecentSearchKey] = stored
	syncVariableOverrides(config)
}

// ── Building the lists ───────────────────────────────────────────────────────

// mediaSigOf identifies a published list.
func mediaSigOf(config *Config, key string) mediaSliceSig {
	vids, _ := config.Variables.Custom[key].([]VideoInfo)
	if len(vids) == 0 {
		return mediaSliceSig{}
	}
	return mediaSliceSig{n: len(vids), first: &vids[0]}
}

// mediaFavSignature changes whenever a favourite or a recent play is added or
// removed.
func mediaFavSignature() [4]int64 {
	favoritesMutex.Lock()
	defer favoritesMutex.Unlock()
	sig := [4]int64{int64(len(favoritesStore.Videos)), int64(len(favoritesStore.Recent))}
	if len(favoritesStore.Videos) > 0 {
		sig[2] = favoritesStore.Videos[0].Timestamp.UnixNano()
	}
	if len(favoritesStore.Recent) > 0 {
		sig[3] = favoritesStore.Recent[0].Timestamp.UnixNano()
	}
	return sig
}

// mediaHubBuildKey snapshots everything the visible list depends on.
func mediaHubBuildKey(config *Config) mediaBuildKey {
	if mediaHub.tab == mediaTabLibrary {
		// A feed result or favourite update cannot change the Library's
		// rows. Keep its first frame independent of online work settling.
		return mediaBuildKey{tab: mediaTabLibrary, libGen: dlLibraryGen(), mlib: mlibGen()}
	}
	if mediaHub.tab == mediaTabMovies {
		// Movies & TV is built from its own model (media_movies.go).
		return mediaBuildKey{tab: mediaTabMovies, online: IsOnline(), mtv: mtv.gen}
	}
	var personal, feed uint64
	if mediaHub.tab == mediaTabForYou {
		// mediaHubEnsureBuilt refreshed the signature before asking for the
		// key; hashing the subscriptions twice per frame is wasted work.
		if mediaPersonal.haveInput {
			personal = mediaPersonal.inputSig
		} else {
			personal = mediaTasteInputSig(config)
		}
		feed = mediaPersonal.gen
	}
	return mediaBuildKey{
		tab:      mediaHub.tab,
		libGen:   dlLibraryGen(),
		favSig:   mediaFavSignature(),
		trending: mediaSigOf(config, mediaTrendingVar),
		results:  mediaSigOf(config, mediaResultsVar),
		shorts:   mediaSigOf(config, mediaShortsVar),
		online:   IsOnline(),
		recent:   len(mediaHub.recent),
		local:    len(mediaHub.localResults),
		queue:    mediaHub.queueN,
		limit:    dlKeptLimitGBValue(),
		mlib:     mlibGen(),
		personal: personal,
		feed:     feed,
	}
}

// mediaHubEnsureBuilt rebuilds the visible list when its inputs changed. A
// live player also gets a periodic refresh so its progress bars keep moving;
// an idle list has no reason to copy and rebuild its cards every two seconds.
func mediaHubEnsureBuilt(config *Config) {
	now := sdl.GetTicks64()
	if mediaHub.tab == mediaTabForYou && !mediaHub.deferLoad {
		mediaPersonalMaybeRefresh(config)
	}
	if mediaHub.tab == mediaTabDownloads && now-mediaHub.queueAt >= mediaQueuePollEvery {
		mediaHub.queueAt = now
		mediaHub.queueN = mediaQueueSignature()
	}
	key := mediaHubBuildKey(config)
	// A video in the mini player can change a card's progress without changing
	// the list signature. All other changes are represented in the key.
	refreshProgress := mediaHub.tab != mediaTabLibrary && mediaHub.tab != mediaTabMovies && playerPhase() != "idle"
	if key == mediaHub.built && mediaHub.builtAt != 0 &&
		(!refreshProgress || now-mediaHub.builtAt < mediaRebuildEvery) {
		return
	}
	mediaHub.built = key
	mediaHub.builtAt = now
	if mediaHub.builtAt == 0 {
		mediaHub.builtAt = 1
	}
	mediaHubRebuild(config)
}

// mediaQueueSignature changes whenever the queue's rows or their progress do.
func mediaQueueSignature() int64 {
	items := downloadsSnapshot()
	var sig int64
	for _, it := range items {
		if it.Status == downloadDone {
			continue
		}
		sig = sig*31 + it.ID*7 + int64(it.Status)*3 + it.Done/65536
	}
	return sig + int64(len(items))
}

// mediaHubRebuild turns the data behind the visible tab into cards.
func mediaHubRebuild(config *Config) {
	// Library rows come from mlib's immutable model. Building a full card
	// context here would copy the downloads and all favourites just to draw
	// the Downloads tab's count, blocking the first Library frame.
	ctx := mediaCardContext{}
	if mediaHub.tab == mediaTabLibrary || mediaHub.tab == mediaTabMovies {
		ctx.libCount = dlLibraryCount()
	} else {
		ctx = mediaNewCardContext()
	}
	switch mediaHub.tab {
	case mediaTabForYou:
		// The ring stays on the same row: a row appearing above it (Continue
		// watching after a play) or a personal row refreshing must not move it.
		focusKind, focusKey, hadFocus := mediaRowContinue, "", false
		if mediaHub.row >= 0 && mediaHub.row < len(mediaHub.rows) {
			focusKind, focusKey, hadFocus = mediaHub.rows[mediaHub.row].kind, mediaHub.rows[mediaHub.row].key, true
		}
		mediaHub.rows = mediaHubBuildRows(config, ctx, mediaHub.rows)
		if hadFocus {
			for i := range mediaHub.rows {
				if mediaHub.rows[i].kind == focusKind && mediaHub.rows[i].key == focusKey {
					mediaHub.row = i
					break
				}
			}
		}
		mediaHub.cards = mediaHub.cards[:0]
	case mediaTabLibrary:
		if n := len(mlibNav.stack); n > 0 {
			mediaHub.cards = mlibDrillCards(mlibNav.stack[n-1])
			break
		}
		focusKind, hadFocus := mediaRowLibContinue, false
		if mediaHub.row >= 0 && mediaHub.row < len(mediaHub.rows) {
			focusKind, hadFocus = mediaHub.rows[mediaHub.row].kind, true
		}
		mediaHub.rows = mediaHubBuildLibraryRows(mediaHub.rows)
		if hadFocus {
			for i := range mediaHub.rows {
				if mediaHub.rows[i].kind == focusKind {
					mediaHub.row = i
					break
				}
			}
		}
		mediaHub.cards = mediaHub.cards[:0]
	case mediaTabMovies:
		if n := len(mtvNav.stack); n > 0 {
			mediaHub.cards = mtvDrillCards(mtvNav.stack[n-1])
			break
		}
		// In the rows, the ring stays on the same row when a row appears
		// above it (the server's rows arriving after the free films'). Before
		// the rows are entered it goes back to the top, so Down lands on the
		// first row that has loaded, not on the one that loaded first.
		focusKind, hadFocus := mediaRowMtvContinue, false
		if mediaHub.zone == mediaZoneContent && mediaHub.row >= 0 && mediaHub.row < len(mediaHub.rows) {
			focusKind, hadFocus = mediaHub.rows[mediaHub.row].kind, true
		}
		mediaHub.rows = mtvBuildRows(mediaHub.rows)
		if hadFocus {
			for i := range mediaHub.rows {
				if mediaHub.rows[i].kind == focusKind {
					mediaHub.row = i
					break
				}
			}
		} else {
			mediaHub.row = 0
		}
		mediaHub.cards = mediaHub.cards[:0]
	case mediaTabDownloads:
		mediaHub.cards = mediaHubBuildDownloads(ctx)
	default:
		mediaHub.cards = mediaHubBuildGrid(config, ctx, mediaHub.tab)
	}
	mediaHub.downloadsN = ctx.libCount
	mediaHub.downloadsTag = ""
	if ctx.libCount > 0 {
		mediaHub.downloadsTag = strconv.Itoa(ctx.libCount)
	}
	if mediaHub.index >= len(mediaHub.cards) {
		mediaHub.index = len(mediaHub.cards) - 1
	}
	if mediaHub.index < 0 {
		mediaHub.index = 0
	}
	if mediaHub.row >= len(mediaHub.rows) {
		mediaHub.row = len(mediaHub.rows) - 1
	}
	if mediaHub.row < 0 {
		mediaHub.row = 0
	}
	mediaHubSnapRow()
}

// mediaHubSnapRow keeps the For you ring on a row that has something to
// focus: the Trending row is listed (loading) before it has cards, and the
// ring must not sit on it where nothing is highlighted and A does nothing.
func mediaHubSnapRow() {
	if !mediaTabHasRows(mediaHub.tab) || len(mediaHub.rows) == 0 {
		return
	}
	if mediaHub.row >= 0 && mediaHub.row < len(mediaHub.rows) && mediaRowLen(mediaHub.rows[mediaHub.row]) > 0 {
		return
	}
	for i := range mediaHub.rows {
		if mediaRowLen(mediaHub.rows[i]) > 0 {
			mediaHub.row = i
			return
		}
	}
}

// mediaCardContext is what every card of one build is badged from, read once.
type mediaCardContext struct {
	downloaded map[string]bool
	favorite   map[string]bool
	position   map[string]float64
	byPath     map[string]int
	library    []dlLibraryEntry
	saved      FavoritesStore
	libLoaded  bool
	libCount   int
}

func mediaNewCardContext() mediaCardContext {
	ctx := mediaCardContext{
		favorite: map[string]bool{},
		position: map[string]float64{},
	}
	ctx.library, _, ctx.libLoaded = dlLibrarySnapshot()
	ctx.libCount = len(ctx.library)
	ctx.downloaded = make(map[string]bool, ctx.libCount)
	ctx.byPath = make(map[string]int, len(ctx.library))
	for i := range ctx.library {
		e := ctx.library[i]
		ctx.byPath[dlPathKey(e.Path)] = i
		if e.Video {
			if key := dlLibraryKey(e.Source); key != "" {
				ctx.downloaded[key] = true
			}
		}
	}
	ctx.saved = favoritesSnapshot()
	for _, it := range ctx.saved.Videos {
		if v, ok := it.Data.(VideoInfo); ok {
			ctx.favorite[strings.TrimSpace(v.GetURL())] = true
		}
	}
	for _, it := range ctx.saved.Recent {
		if v, ok := it.Data.(VideoInfo); ok && v.Position > 0 {
			ctx.position[strings.TrimSpace(v.GetURL())] = v.Position
		}
	}
	return ctx
}

// mediaCardFromVideo builds a card for a web video.
func mediaCardFromVideo(v VideoInfo, ctx mediaCardContext) mediaCard {
	url := strings.TrimSpace(v.GetURL())
	c := mediaCard{
		video: v,
		title: strings.TrimSpace(v.Title),
		meta:  resultMetaLine(v),
	}
	// The channel alone is what a narrow card keeps: it is the fact that says
	// who made the video, where a view count is the first thing to go.
	c.metaShort = dlFirstNonEmpty(v.Uploader, v.Channel)
	if c.title == "" {
		c.title = mediaTitleFromURL(url)
	}
	if v.Duration > 0 {
		c.duration = formatDuration(v.Duration)
	}
	if pos := v.Position; pos > 0 {
		c.progress = mediaProgressFraction(pos, v.Duration)
	} else if pos, ok := ctx.position[url]; ok {
		c.progress = mediaProgressFraction(pos, v.Duration)
	}
	// Use the thumbnail from yt-dlp metadata if available (works for any site).
	// Fall back to YouTube thumbnail URL derivation for YouTube videos.
	if strings.TrimSpace(v.Thumbnail) != "" {
		c.art[0] = strings.TrimSpace(v.Thumbnail)
		c.art[1] = ""
	} else {
		c.art[0] = webYouTubeThumbURL(url)
		c.art[1] = ""
	}
	c.downloaded = ctx.downloaded[dlLibraryKey(url)]
	c.favorite = ctx.favorite[url]
	return c
}

// mediaMarkLocal turns a card for a played file on this device into a local
// card: it plays from the path, and when the file is in the Downloads library
// it can be removed from here like any other download.
func mediaMarkLocal(c *mediaCard, ctx mediaCardContext) {
	c.path = c.video.GetURL()
	c.downloaded = true
	if i, ok := ctx.byPath[dlPathKey(c.path)]; ok {
		c.libID = ctx.library[i].ID
	}
}

// mediaProgressFraction is how far into a video the user got, 0 when unknown
// and when finished (a finished video starts over).
func mediaProgressFraction(pos, dur float64) float64 {
	if pos <= 0 || dur <= 0 {
		return 0
	}
	f := pos / dur
	if f >= 0.95 {
		return 0
	}
	return f
}

// mediaCardFromEntry builds a card for a file in the Downloads library.
func mediaCardFromEntry(e dlLibraryEntry, over map[string]bool, ctx mediaCardContext) mediaCard {
	c := mediaCard{
		title:      dlFirstNonEmpty(e.Title, dlTitleFromFile(e.Path)),
		libID:      e.ID,
		path:       e.Path,
		downloaded: true,
		kept:       e.Kept,
		overLimit:  over[e.ID],
	}
	c.video = VideoInfo{
		Title:     c.title,
		Uploader:  e.Channel,
		Channel:   e.Channel,
		Duration:  e.Duration,
		Thumbnail: e.Thumbnail,
		URL:       e.Path,
	}
	kind := "Audio"
	if e.Video {
		kind = "Video"
	}
	c.meta = dlFirstNonEmpty(e.Channel, kind)
	if e.Duration > 0 {
		c.duration = formatDuration(e.Duration)
	}
	parts := []string{humanBytes(e.Size)}
	if !e.Added.IsZero() {
		parts = append(parts, formatDate(nil, e.Added))
	}
	if e.Kept {
		parts = append(parts, "Kept after watching")
	}
	c.detail = strings.Join(parts, " · ")
	if pos, ok := ctx.position[strings.TrimSpace(e.Path)]; ok {
		c.progress = mediaProgressFraction(pos, e.Duration)
	}
	if e.ThumbFile != "" {
		c.art[0] = "file:" + e.ThumbFile
	}
	if e.Thumbnail != "" {
		c.art[1] = e.Thumbnail
	}
	return c
}

// mediaHubBuildRows builds For you. Rows keep their focus and scroll across a
// rebuild when they are still there.
func mediaHubBuildRows(config *Config, ctx mediaCardContext, prev []mediaRow) []mediaRow {
	rows := make([]mediaRow, 0, 5)
	snap := ctx.saved

	// The row is always there, even with nothing in progress: its empty text
	// explains where videos will appear instead of the section vanishing.
	continueRow := mediaRow{kind: mediaRowContinue, title: "Continue watching",
		empty: "Videos you start playing show here"}
	for _, it := range favoritesInProgress(snap.Recent) {
		if v, ok := it.Data.(VideoInfo); ok {
			c := mediaCardFromVideo(v, ctx)
			if mediaPageIsLocalPath(v.GetURL()) {
				mediaMarkLocal(&c, ctx)
			}
			continueRow.cards = append(continueRow.cards, c)
		}
		if len(continueRow.cards) >= mediaRowCards {
			break
		}
	}
	rows = append(rows, continueRow)
	rows = append(rows, mediaPersonalRows(config, ctx)...)
	// The searches are the user's own: a screenshot leaves the row out
	// (screenshotmode.go).
	if len(mediaHub.recent) > 0 && IsOnline() && !shotModeOn() {
		rows = append(rows, mediaRow{kind: mediaRowRecentSearch, title: "Search again",
			chips: append([]string(nil), mediaHub.recent...)})
	}
	if IsOnline() {
		row := mediaRow{kind: mediaRowTrending, title: "Trending now"}
		vids, _ := config.Variables.Custom[mediaTrendingVar].([]VideoInfo)
		for i, v := range vids {
			if i >= mediaRowCards {
				break
			}
			row.cards = append(row.cards, mediaCardFromVideo(v, ctx))
		}
		rows = append(rows, row)
	}
	if len(ctx.library) > 0 {
		row := mediaRow{kind: mediaRowDownloads, title: "On this device"}
		over, _ := dlOverLimit(ctx.library, dlKeptLimitBytes())
		for i, e := range ctx.library {
			if i >= mediaRowCards {
				break
			}
			row.cards = append(row.cards, mediaCardFromEntry(e, over, ctx))
		}
		rows = append(rows, row)
	}
	if len(snap.Videos) > 0 {
		row := mediaRow{kind: mediaRowSaved, title: "Saved videos"}
		for _, it := range snap.Videos {
			if v, ok := it.Data.(VideoInfo); ok {
				row.cards = append(row.cards, mediaCardFromVideo(v, ctx))
			}
			if len(row.cards) >= mediaRowCards {
				break
			}
		}
		rows = append(rows, row)
	}
	mediaCarryRowFocus(rows, prev)
	return rows
}

// mediaCarryRowFocus carries each row's focus and sideways scroll over from
// the row of the same kind in the previous build.
func mediaCarryRowFocus(rows, prev []mediaRow) {
	for i := range rows {
		for _, old := range prev {
			if old.kind != rows[i].kind || old.key != rows[i].key {
				continue
			}
			n := mediaRowLen(rows[i])
			rows[i].focus = old.focus
			if rows[i].focus >= n {
				rows[i].focus = n - 1
			}
			if rows[i].focus < 0 {
				rows[i].focus = 0
			}
			rows[i].scroll = old.scroll
			break
		}
	}
}

// mediaPageIsLocalPath reports a page URL that is a path on the card (a played
// download), without touching the disk.
func mediaPageIsLocalPath(page string) bool {
	page = strings.TrimSpace(page)
	return page != "" && !strings.Contains(page, "://")
}

// mediaHubBuildGrid builds a grid tab's cards.
func mediaHubBuildGrid(config *Config, ctx mediaCardContext, t mediaTab) []mediaCard {
	var cards []mediaCard
	switch t {
	case mediaTabSearch:
		if mediaHub.localSearch {
			// Searched again on every build: a download removed or added
			// since the query must not linger in (or miss from) the results.
			mediaHub.localResults = mediaFilterLibrary(ctx.library, mediaHub.query)
			over, _ := dlOverLimit(ctx.library, dlKeptLimitBytes())
			cards = make([]mediaCard, 0, len(mediaHub.localResults))
			for _, e := range mediaHub.localResults {
				cards = append(cards, mediaCardFromEntry(e, over, ctx))
			}
			return cards
		}
		vids, _ := config.Variables.Custom[mediaResultsVar].([]VideoInfo)
		cards = make([]mediaCard, 0, len(vids))
		for _, v := range vids {
			cards = append(cards, mediaCardFromVideo(v, ctx))
		}
	case mediaTabTrending:
		vids, _ := config.Variables.Custom[mediaTrendingVar].([]VideoInfo)
		cards = make([]mediaCard, 0, len(vids))
		for _, v := range vids {
			cards = append(cards, mediaCardFromVideo(v, ctx))
		}
	case mediaTabShorts:
		vids, _ := config.Variables.Custom[mediaShortsVar].([]VideoInfo)
		cards = make([]mediaCard, 0, len(vids))
		for _, v := range vids {
			c := mediaCardFromVideo(v, ctx)
			c.vertical = true
			cards = append(cards, c)
		}
	case mediaTabHistory:
		snap := ctx.saved
		cards = make([]mediaCard, 0, len(snap.Recent))
		for _, it := range snap.Recent {
			v, ok := it.Data.(VideoInfo)
			if !ok || it.Type != "video" {
				continue
			}
			c := mediaCardFromVideo(v, ctx)
			if mediaPageIsLocalPath(v.GetURL()) {
				mediaMarkLocal(&c, ctx)
			}
			if !it.Timestamp.IsZero() {
				c.detail = "Watched " + strings.ToLower(favoriteDateBucket(it.Timestamp))
			}
			cards = append(cards, c)
		}
	case mediaTabFavorites:
		snap := ctx.saved
		cards = make([]mediaCard, 0, len(snap.Videos))
		for _, it := range favoritesWithResume(snap.Videos, snap.Recent) {
			if v, ok := it.Data.(VideoInfo); ok {
				cards = append(cards, mediaCardFromVideo(v, ctx))
			}
		}
	case mediaTabSubscriptions:
		vids, _ := config.Variables.Custom[mediaSubsVar].([]VideoInfo)
		cards = make([]mediaCard, 0, len(vids))
		for _, v := range vids {
			cards = append(cards, mediaCardFromVideo(v, ctx))
		}
	}
	return cards
}

// mediaHubBuildDownloads builds the Downloads list: transfers first, then the
// files on the card.
func mediaHubBuildDownloads(ctx mediaCardContext) []mediaCard {
	items := downloadsSnapshot()
	cards := make([]mediaCard, 0, len(items)+len(ctx.library))
	for _, it := range items {
		if it.Status == downloadDone {
			continue
		}
		c := mediaCard{
			title:       it.displayTitle(),
			meta:        dlFirstNonEmpty(it.Source, it.Kind.label()),
			queueID:     it.ID,
			queueStatus: it.Status,
			queuePct:    it.percent(),
			queued:      true,
		}
		status, _ := downloadRowStatus(it)
		c.detail = status
		if it.Status == downloadFailed && it.Err != "" {
			c.detail = "Failed · " + it.Err
		}
		c.video = VideoInfo{Title: c.title, WebpageURL: it.URL}
		c.art[0] = webYouTubeThumbURL(it.URL)
		cards = append(cards, c)
	}
	over, _ := dlOverLimit(ctx.library, dlKeptLimitBytes())
	for _, e := range ctx.library {
		cards = append(cards, mediaCardFromEntry(e, over, ctx))
	}
	return cards
}

// mediaHubFocusedCard returns the card under the ring, if any.
func mediaHubFocusedCard() (mediaCard, bool) {
	if mediaHub.zone != mediaZoneContent {
		return mediaCard{}, false
	}
	if mediaTabHasRows(mediaHub.tab) {
		if mediaHub.row < 0 || mediaHub.row >= len(mediaHub.rows) {
			return mediaCard{}, false
		}
		row := mediaHub.rows[mediaHub.row]
		if row.focus < 0 || row.focus >= len(row.cards) {
			return mediaCard{}, false
		}
		return row.cards[row.focus], true
	}
	if mediaHub.tab == mediaTabDownloads && mediaHub.chipFocus >= 0 {
		return mediaCard{}, false
	}
	if mediaHub.index < 0 || mediaHub.index >= len(mediaHub.cards) {
		return mediaCard{}, false
	}
	return mediaHub.cards[mediaHub.index], true
}

// mediaHubFocusedList returns the list the focused card belongs to and its
// index, for the player's previous/next queue.
func mediaHubFocusedList() ([]mediaCard, int) {
	if mediaTabHasRows(mediaHub.tab) {
		if mediaHub.row >= 0 && mediaHub.row < len(mediaHub.rows) {
			return mediaHub.rows[mediaHub.row].cards, mediaHub.rows[mediaHub.row].focus
		}
		return nil, -1
	}
	return mediaHub.cards, mediaHub.index
}

// mediaHubWarmFocused resolves the stream behind the focused card and the few
// after it, so Play starts at once (the same preload the old grid ran).
func mediaHubWarmFocused(config *Config) {
	list, idx := mediaHubFocusedList()
	if len(list) == 0 || idx < 0 || idx >= len(list) || !IsOnline() {
		return
	}
	end := idx + 4
	if end > len(list) {
		end = len(list)
	}
	vids := make([]VideoInfo, 0, end-idx)
	for _, c := range list[idx:end] {
		// Movies & TV's videos play from their own address: nothing to resolve.
		if c.path == "" && !c.queued && c.mlibKind == mlibCardNone && c.mtvKind == mtvCardNone {
			vids = append(vids, c.video)
		}
	}
	if len(vids) > 0 {
		prefetchVideos(config, vids, 0)
	}
	// A YouTube card cycles its three preview frames while it is focused.
	if idx >= 0 && idx < len(list) {
		prefetchCardPreviewFrames(list[idx].video)
	}
	mediaHub.previewStart = uiClockMS()
}

// ── Actions ──────────────────────────────────────────────────────────────────

// mediaHubPlay plays a card: a file from the card when it has one (offline too),
// the stream otherwise. The list it came from becomes the player's queue, so
// L2/R2 step through it.
func mediaHubPlay(config *Config, card mediaCard, list []mediaCard, index int, fromStart bool) {
	if config == nil {
		return
	}
	if card.queued {
		mediaHubQueueAction(card)
		return
	}
	// A song, an album or a show from the Library plays its own way; a film
	// or an episode goes on as any file on the card does.
	if mlibPlayCard(config, card) {
		return
	}
	// Movies & TV's cards play, open or retry their own way — a home server
	// plays without the internet (media_movies.go).
	if mtvPlayCard(config, card, list, index, fromStart) {
		return
	}
	if mediaHub.tab == mediaTabShorts && card.vertical && card.path == "" {
		if !IsOnline() {
			ShowToast(offlinePlainNotice, ToastKindWarning)
			return
		}
		startShortAt(config, index)
		return
	}
	v := card.video
	local := card.path
	if local == "" && card.downloaded {
		if e, ok := dlLibraryFindSource(v.GetURL(), true); ok {
			local = e.Path
		}
	}
	if local != "" {
		if isAudioFile(local) {
			// A saved track (an "Audio only" download) plays in the music
			// player, the way the Downloads panel opens its saved tracks: the
			// picture decoder refuses a file with no video at all (JH-CW33PZ).
			openAudioPlayer(config, local)
			return
		}
		lv := VideoInfo{
			Title:     dlFirstNonEmpty(card.title, v.Title),
			Uploader:  dlFirstNonEmpty(v.Uploader, v.Channel),
			Channel:   dlFirstNonEmpty(v.Channel, v.Uploader),
			Duration:  v.Duration,
			Thumbnail: v.Thumbnail,
			URL:       local,
		}
		if !fromStart {
			lv.Position = favoriteResumePosition(local)
			if lv.Position <= 0 && card.mlibKind == mlibCardVideo {
				// The Library keeps where a file was left after the player's
				// recent list has forgotten it.
				lv.Position = mlibResumeAt(local)
			}
		}
		playVideoInfo(config, lv)
	} else {
		if !IsOnline() {
			ShowToast("Not connected — only downloaded videos play offline", ToastKindWarning)
			return
		}
		v.Position = 0
		if !fromStart {
			if card.progress > 0 && v.Duration > 0 {
				v.Position = card.progress * v.Duration
			} else {
				v.Position = favoriteResumePosition(v.GetURL())
			}
		}
		playVideoInfo(config, v)
	}
	// The visible list is the queue: playVideoInfo picked the scene's search
	// results, which may not be this list at all.
	if len(list) > 0 && index >= 0 && index < len(list) {
		vids := make([]VideoInfo, 0, len(list))
		at := -1
		for i, c := range list {
			// Transfers, songs and the Library's show and album cards are
			// not videos the player can step to.
			if c.queued || (c.mlibKind != mlibCardNone && c.mlibKind != mlibCardVideo) {
				continue
			}
			if i == index {
				at = len(vids)
			}
			if c.path != "" {
				vids = append(vids, VideoInfo{Title: c.title, Uploader: c.video.Uploader, Channel: c.video.Channel,
					Duration: c.video.Duration, Thumbnail: c.video.Thumbnail, URL: c.path})
			} else {
				vids = append(vids, c.video)
			}
		}
		if at >= 0 {
			playbackQueue = playbackQueueState{videos: vids, index: at}
		}
	}
}

// mediaHubQueueAction is A on a transfer row: retry a failure, resume a paused
// queue, or say what is happening.
func mediaHubQueueAction(card mediaCard) {
	switch card.queueStatus {
	case downloadFailed:
		if downloadRetry(card.queueID) {
			PlayActivateSound()
			ShowToast("Retrying "+card.title, ToastKindInfo)
		} else if it, ok := downloadFocused(card.queueID); ok && downloadsHas(it.URL, it.Kind) {
			// The page was queued again meanwhile; that row is the one to wait for.
			ShowToast(dlAlreadyQueuedNotice, ToastKindInfo)
		}
	case downloadQueued:
		if downloadsPaused() {
			downloadSetPaused(false)
			ShowToast("Resumed the queue", ToastKindInfo)
			return
		}
		ShowToast("Waiting for the current download", ToastKindInfo)
	default:
		ShowToast("Still downloading", ToastKindInfo)
	}
}

// mediaHubDownload queues a card's video for offline play.
func mediaHubDownload(card mediaCard) {
	url := strings.TrimSpace(card.video.GetURL())
	if url == "" || card.path != "" {
		return
	}
	if card.downloaded {
		ShowToast(dlAlreadySavedNotice, ToastKindInfo)
		return
	}
	if !IsOnline() {
		ShowToast(offlinePlainNotice, ToastKindWarning)
		return
	}
	dlRememberMeta(url, card.video)
	if _, err := downloadEnqueueKind(url, downloadKindVideo); err != nil {
		mediaHubEnqueueRefused(err)
		return
	}
	PlayActivateSound()
	ShowToast("Downloading — it will be in Downloads, ready offline", ToastKindSuccess)
	mediaHub.builtAt = 0
}

// mediaHubEnqueueRefused says why a download was not queued: a second press
// for a page already on its way is a note, anything else a warning.
func mediaHubEnqueueRefused(err error) {
	if errors.Is(err, errDownloadAlreadyQueued) {
		ShowToast(dlAlreadyQueuedNotice, ToastKindInfo)
		return
	}
	ShowToast(plainNetworkError(err), ToastKindWarning)
}

// mediaHubDownloadAudio queues a card's sound as a track for the music player:
// the m4a path the results list's Audio pill uses.
func mediaHubDownloadAudio(card mediaCard) {
	url := strings.TrimSpace(card.video.GetURL())
	if url == "" || card.path != "" {
		return
	}
	if _, ok := dlLibraryFindSource(url, false); ok {
		ShowToast(dlAlreadySavedNotice, ToastKindInfo)
		return
	}
	if !IsOnline() {
		ShowToast(offlinePlainNotice, ToastKindWarning)
		return
	}
	dlRememberMeta(url, card.video)
	if _, err := downloadEnqueueKind(url, downloadKindAudio); err != nil {
		mediaHubEnqueueRefused(err)
		return
	}
	PlayActivateSound()
	ShowToast("Saving the audio — it will be in Downloads and the music player", ToastKindSuccess)
	mediaHub.builtAt = 0
}

// mediaHubExtractAudio saves the sound of a card's video file as a track: the
// file itself for a card on the device, the downloaded copy for a web card
// that has one. It reports whether the extraction started, so the sheet stays
// open on a refusal.
func mediaHubExtractAudio(config *Config, card mediaCard) bool {
	path, page := card.path, ""
	if path == "" && card.downloaded {
		if e, ok := dlLibraryFindSource(card.video.GetURL(), true); ok {
			path, page = e.Path, e.Source
		}
	}
	if path == "" {
		ShowToast("Download the video first, then extract its audio", ToastKindInfo)
		return false
	}
	if !mediaExtractAudio(config, path, card.title, page) {
		return false
	}
	PlayActivateSound()
	return true
}

// mediaHubAudioSaved reports whether a card's page has its sound saved as a
// track already (downloaded with "Save audio only", or extracted). A card for
// a file on the device asks about the page the Downloads library has for it.
func mediaHubAudioSaved(card mediaCard) bool {
	page := strings.TrimSpace(card.video.GetURL())
	if card.path != "" {
		page = ""
		if e, ok := dlLibraryFindPath(card.path); ok {
			page = strings.TrimSpace(e.Source)
		}
	}
	if page == "" || !isNetworkSource(page) {
		return false
	}
	_, ok := dlLibraryFindSource(page, false)
	return ok
}

// mediaCardIsVideoFile reports a card for a video file on the device, the
// kind whose sound can be extracted.
func mediaCardIsVideoFile(card mediaCard) bool {
	if card.path == "" {
		return false
	}
	video, ok := mlibMediaKind(card.path)
	return ok && video
}

// mediaHubToggleFavorite saves a card's video, or removes it the way the
// Favorites tab does: with the Undo bar, and a question about its download.
func mediaHubToggleFavorite(card mediaCard) {
	v := card.video
	if card.path != "" {
		ShowToast("Downloads are already saved on this device", ToastKindInfo)
		return
	}
	url := strings.TrimSpace(v.GetURL())
	if url == "" {
		return
	}
	if favoriteVideoSaved(url) {
		if mediaHubRemoveFavorite(card) && mediaHub.tab != mediaTabFavorites && !mediaHub.confirm.open {
			// The Undo bar lives on the Favorites tab; elsewhere a toast says it.
			ShowToast("Removed from Favorites", ToastKindInfo)
		}
		return
	}
	addFavoriteVideo(v)
	saveFavorites()
	PlayActivateSound()
	ShowToast("Added to Favorites", ToastKindSuccess)
	mediaHub.builtAt = 0
}

// mediaHubToggleUpNext queues or unqueues a card after the current video.
func mediaHubToggleUpNext(card mediaCard) {
	queued, pos, err := upNextToggle(card.video)
	if err != nil {
		ShowToast(err.Error(), ToastKindWarning)
		return
	}
	PlayActivateSound()
	if queued {
		ShowToast(fmt.Sprintf("Up Next · #%d", pos), ToastKindSuccess)
	} else {
		ShowToast("Removed from Up Next", ToastKindInfo)
	}
}

// mediaHubShareToParty adds a card to the open Watch Party's queue. The request
// goes over the network, so it runs off the render thread.
func mediaHubShareToParty(card mediaCard) {
	url := strings.TrimSpace(card.video.GetURL())
	if url == "" || card.path != "" {
		return
	}
	title := card.title
	PlayActivateSound()
	go func() {
		if err := partyQueueURL(url, title); err != nil {
			ShowToast("Watch Party: "+plainNetworkError(err), ToastKindWarning)
			return
		}
		ShowToast("Added to the Watch Party queue", ToastKindSuccess)
	}()
}

// mediaHubCopyLink puts a card's page link on the clipboard.
func mediaHubCopyLink(card mediaCard) {
	link := strings.TrimSpace(card.video.GetURL())
	if card.path != "" {
		link = card.path
	}
	if link == "" {
		return
	}
	if err := copyTextToClipboard(link, "media"); err != nil {
		ShowToast("Could not copy the link", ToastKindWarning)
		return
	}
	PlayActivateSound()
	ShowToast("Link copied", ToastKindSuccess)
}

// mediaHubCancelTransfer cancels a transfer row. The card can be older than
// the transfer (an open details sheet): one that finished meanwhile is a file
// in the list now, and cancelling must never delete what just landed.
func mediaHubCancelTransfer(card mediaCard) {
	removed, done := dlCancelTransfer(card.queueID)
	switch {
	case removed:
		PlayBackSound()
		ShowToast("Download cancelled", ToastKindInfo)
	case done:
		ShowToast("That download already finished — it is in your list", ToastKindInfo)
	}
	mediaHub.builtAt = 0
}

// mediaHubAskRemove asks before deleting a download from the card. Only files
// the Downloads library lists can be removed here; any other file on the card
// (a video opened from Files) is Files' to manage.
func mediaHubAskRemove(card mediaCard) {
	if card.queued {
		mediaHubCancelTransfer(card)
		return
	}
	var entry dlLibraryEntry
	found := false
	switch {
	case card.libID != "":
		entry, found = dlLibraryFindID(card.libID)
	case card.path != "":
		entry, found = dlLibraryFindPath(card.path)
	case card.downloaded:
		entry, found = dlLibraryFindSource(card.video.GetURL(), true)
	}
	if !found {
		if card.path != "" {
			ShowToast("This file is not in Downloads — manage it in Files", ToastKindInfo)
		}
		return
	}
	id, size := entry.ID, entry.Size
	PlayNavSound()
	mediaHub.confirm = mediaConfirm{
		open:  true,
		kind:  mediaConfirmRemove,
		libID: id,
		title: "Remove this download?",
		body:  dlShortTitle(card.title, 60) + " — frees " + humanBytes(size) + " on the card.",
		ok:    "Remove",
		focus: 0, // Cancel first (UX-14): a second A by habit removes nothing
		freed: size,
		back:  mediaHub.zone,
	}
}

// mediaHubAskRemoveOldest asks before removing the kept videos over the limit.
func mediaHubAskRemoveOldest() {
	entries, _, _ := dlLibrarySnapshot()
	over, _ := dlOverLimit(entries, dlKeptLimitBytes())
	if len(over) == 0 {
		ShowToast("Watched videos are within your limit", ToastKindInfo)
		return
	}
	ids := make([]string, 0, len(over))
	var freed int64
	for _, e := range entries {
		if over[e.ID] {
			ids = append(ids, e.ID)
			freed += e.Size
		}
	}
	PlayNavSound()
	mediaHub.confirm = mediaConfirm{
		open:  true,
		kind:  mediaConfirmRemoveOldest,
		ids:   ids,
		title: fmt.Sprintf("Remove the %d oldest watched videos?", len(ids)),
		body:  "They are the ones over your " + dlKeptLimitLabel(dlKeptLimitGBValue()) + " limit; this frees " + humanBytes(freed) + ".",
		ok:    "Remove",
		focus: 0, // Cancel first (UX-14)
		freed: freed,
		back:  mediaHub.zone,
	}
}

// mediaHubConfirmAccept runs the confirmed deletion.
func mediaHubConfirmAccept() {
	c := mediaHub.confirm
	mediaHub.confirm = mediaConfirm{}
	mediaHub.zone = c.back
	switch c.kind {
	case mediaConfirmRemove:
		mediaHubStopIfPlaying(c.libID)
		if e, ok := dlLibraryRemove(c.libID); ok {
			PlayBackSound()
			ShowToast("Removed "+dlShortTitle(e.Title, 40)+" · freed "+humanBytes(e.Size), ToastKindSuccess)
		}
	case mediaConfirmRemoveOldest:
		var freed int64
		removed := 0
		for _, id := range c.ids {
			mediaHubStopIfPlaying(id)
			if e, ok := dlLibraryRemove(id); ok {
				freed += e.Size
				removed++
			}
		}
		if removed > 0 {
			PlayBackSound()
			ShowToast(fmt.Sprintf("Removed %d videos · freed %s", removed, humanBytes(freed)), ToastKindSuccess)
		}
	case mediaConfirmFavDownload:
		mediaHubStopIfPlaying(c.libID)
		if e, ok := dlLibraryRemove(c.libID); ok {
			PlayBackSound()
			ShowToast("Deleted the download · freed "+humanBytes(e.Size), ToastKindSuccess)
		}
		mediaFavUndoRestart()
	}
	mediaHub.sheet = mediaSheet{}
	mediaHub.builtAt = 0
	mediaHubRefreshFree()
}

// mediaHubConfirmCancel closes the confirmation without deleting anything. A
// removed favourite whose download was kept gets its whole Undo time back.
func mediaHubConfirmCancel() {
	kind := mediaHub.confirm.kind
	mediaHub.confirm = mediaConfirm{}
	PlayBackSound()
	if kind == mediaConfirmFavDownload {
		mediaFavUndoRestart()
	}
}

// mediaHubStopIfPlaying ends playback of a file that is about to be deleted.
func mediaHubStopIfPlaying(libID string) {
	entries, _, _ := dlLibrarySnapshot()
	for _, e := range entries {
		if e.ID != libID {
			continue
		}
		if s := playbackCurrentSession(); s != nil && samePlaybackSource(s.source, e.Path) {
			StopEmbeddedPlayback()
		}
		return
	}
}

// mediaFreeBytes is the card's last free-space reading (-1 = unknown), written
// by the reader goroutine.
var (
	mediaFreeBytes   atomic.Int64
	mediaFreeReading atomic.Bool
)

// mediaHubRefreshFree reads the card's free space off the render thread, at
// most every fifteen seconds.
func mediaHubRefreshFree() {
	if mediaFreeReading.Load() || (!mediaHub.freeAt.IsZero() && time.Since(mediaHub.freeAt) < 15*time.Second) {
		return
	}
	mediaFreeReading.Store(true)
	mediaHub.freeAt = time.Now()
	root := downloadsRoot()
	go func() {
		defer mediaFreeReading.Store(false)
		free, err := freeBytes(root)
		if err != nil || free <= 0 {
			free = -1
		}
		mediaFreeBytes.Store(free)
	}()
}

// mediaNoteFreed reads the free space again once a deletion has finished, so
// the Downloads header shows the space it just got back. It runs on the
// goroutine that deleted the file (dlDeleteEntryFiles), never on the render
// thread.
func mediaNoteFreed() {
	if free, err := freeBytes(downloadsRoot()); err == nil && free > 0 {
		mediaFreeBytes.Store(free)
	}
}

// ── Footer ───────────────────────────────────────────────────────────────────

// mediaHubFooterHints is the Tube footer (extras.go footerHints): what the pad
// does on the part of the screen that has the focus. The content row keeps
// X Search; it and the player's row have seven groups each, the longest rows
// the compact canvas must fit (media_hub_test.go measures every row).
func mediaHubFooterHints(base []FooterHint) []FooterHint {
	key := 0
	switch {
	case mediaHub.confirm.open:
		key = 1
	case mediaHub.sheet.open:
		key = 2
	case mediaHubPlayerOnScreen() && vcQueueHasList():
		key = 3
	case mediaHubPlayerOnScreen():
		// The player without a list to step through: no Prev / Next.
		key = 10
	case mediaHub.tab == mediaTabDownloads && mediaHub.zone == mediaZoneContent:
		key = 4
	case mediaHub.zone == mediaZoneSearch:
		key = 5
	case mediaHub.tab == mediaTabFavorites && mediaHub.zone == mediaZoneContent && mediaFavUndoActive():
		key = 7
	case mediaHub.tab == mediaTabFavorites && mediaHub.zone == mediaZoneContent:
		key = 6
	case mediaHub.tab == mediaTabLibrary:
		key = 8
	case mediaHub.tab == mediaTabMovies:
		key = 9
	}
	if key == mediaHub.footerKey && mediaHub.footer != nil {
		// Capacity is capped, so a caller that appends gets its own copy
		// instead of writing into the cached row.
		n := len(mediaHub.footer)
		return mediaHub.footer[:n:n]
	}
	var hints []FooterHint
	switch key {
	case 1:
		hints = []FooterHint{{Button: "D-Pad", Label: "Choose"}, {Button: "A", Label: "Confirm"}, {Button: "B", Label: "Cancel"}}
	case 2:
		hints = []FooterHint{{Button: "D-Pad", Label: "Choose"}, {Button: "A", Label: "Select"}, {Button: "B", Label: "Close"}}
	case 3, 10:
		hints = []FooterHint{
			{Button: "D-Pad", Label: "Controls"}, {Button: "A", Label: "Select"}, {Button: "B", Label: "Back"},
			// The second half of each badge is the keyboard's key in the
			// player (HandleVideoKeyInput); inputhints.go shows the half the
			// user can press.
			{Button: "X / C", Label: "Captions"}, {Button: "Y / S", Label: "Settings"},
			{Button: "L1/R1 / Shift+←→", Label: "Seek"},
		}
		if key == 3 {
			// Previous / next only name a job while the video came from a
			// list (vcQueueHasList); otherwise they only said "No list".
			hints = append(hints, FooterHint{Button: "L2/R2 / P/N", Label: "Prev / Next"})
		}
	case 4:
		hints = []FooterHint{
			{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Play"}, {Button: "B", Label: "Back"},
			{Button: "X", Label: "Remove"}, {Button: "Y", Label: "Details"}, {Button: "L1/R1", Label: "Tabs"},
		}
	case 5:
		hints = []FooterHint{
			{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Type"}, {Button: "B", Label: "Back"},
			{Button: "X", Label: "Search"}, {Button: "L1/R1", Label: "Tabs"},
		}
	case 6:
		hints = []FooterHint{
			{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Play"}, {Button: "B", Label: "Back"},
			{Button: "X", Label: "Remove"}, {Button: "Y", Label: "Details"}, {Button: "L1/R1", Label: "Tabs"},
		}
	case 7:
		hints = []FooterHint{
			{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Play"}, {Button: "B", Label: "Back"},
			{Button: "X", Label: "Remove"}, {Button: "Y", Label: "Undo"}, {Button: "L1/R1", Label: "Tabs"},
		}
	case 8:
		hints = []FooterHint{
			{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Open"}, {Button: "B", Label: "Back"},
			{Button: "X", Label: "Search"}, {Button: "Y", Label: "Details"}, {Button: "L1/R1", Label: "Tabs"},
		}
	case 9:
		hints = []FooterHint{
			{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Play / Open"}, {Button: "B", Label: "Back"},
			{Button: "Y", Label: "Details"}, {Button: "L1/R1", Label: "Tabs"}, {Button: "R2", Label: "More"},
		}
	default:
		hints = []FooterHint{
			{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Play"}, {Button: "B", Label: "Back"},
			{Button: "X", Label: "Search"}, {Button: "Y", Label: "Details"},
			{Button: "L1/R1", Label: "Tabs"}, {Button: "R2", Label: "More"},
		}
	}
	_ = base
	mediaHub.footer = hints
	mediaHub.footerKey = key
	n := len(hints)
	return hints[:n:n]
}
