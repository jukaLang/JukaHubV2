package main

// problems.go — one panel for the problems JukaHub already knows about.
//
// A card that is almost full, a failing card, no Wi-Fi, downloads that failed,
// a card write probe that did not read back and a clock that was never set are
// each reported somewhere of their own: a toast, a Home tile, the downloads
// panel, Settings. A person should not have to remember where. This panel
// collects them in one list, and every row is the button that fixes it or opens
// the screen where it is fixed (recoverycard.go draws the card and takes the
// presses, so the D-pad, the arrow keys, A/B and a tap all work as usual).
//
// The list is a pure function of problemEnv, so every combination is testable
// without a device, a network or a card.
//
// It is opened from Home's Main tab, where a "Problems" row appears only while
// there is a problem (hometabs_items.go); widgetsTick keeps that row's state in
// step (problemsTick).

import (
	"strings"
	"sync/atomic"
)

// problemEnv is everything the panel judges, gathered once when it opens. It is
// a value, which is what keeps the list testable.
type problemEnv struct {
	FreeBytes    int64
	FreeKnown    bool
	CardFindings []string
	ProbeFailed  bool
	Online       bool
	FailedSaves  int
	ClockOff     bool
	// WritersStopped: the card is under the guard's floor, so the background
	// writers (box art, thumbnails, update prefetch) are stopped.
	WritersStopped bool
}

// problemRow is one line of the panel: what is wrong, what the press does.
type problemRow struct {
	Icon   string
	Title  string
	Detail string
	Run    func(*Config)
}

// problemRows builds the panel's rows in the order they are shown. An empty
// list means JukaHub knows of nothing wrong.
func problemRows(env problemEnv) []problemRow {
	var rows []problemRow
	if env.FreeKnown && env.FreeBytes > 0 && (env.FreeBytes < cardSpaceFloorBytes || env.WritersStopped) {
		detail := "Only " + formatBytes(uint64(env.FreeBytes)) + " free — saves can fail."
		if env.WritersStopped {
			// The guard stopped them before its one-time warning; the panel keeps
			// that state visible until the card has room back (cardspace.go).
			detail = "Only " + formatBytes(uint64(env.FreeBytes)) + " free — saves can fail, and background work is paused " +
				"until there is room (box art, thumbnails, update prefetch)."
		}
		rows = append(rows, problemRow{
			Icon:   "disk",
			Title:  "Card almost full",
			Detail: detail + " Opens the trash, which frees space.",
			Run:    func(c *Config) { cardSpaceAskEmptyTrash(c) },
		})
	}
	if len(env.CardFindings) > 0 {
		detail := strings.Join(env.CardFindings, " ")
		rows = append(rows, problemRow{
			Icon:   "warning",
			Title:  "Card problem",
			Detail: detail + " Opens the card check.",
			Run:    problemOpenCardCheck,
		})
	}
	if env.ProbeFailed {
		rows = append(rows, problemRow{
			Icon:   "warning",
			Title:  "Card write check failed",
			Detail: "The card did not read back what it wrote — it may be failing. Checks it again.",
			Run: func(c *Config) {
				sdGuardrailForce()
				ShowToast("Card checked again", ToastKindInfo)
			},
		})
	}
	if !env.Online {
		rows = append(rows, problemRow{
			Icon:   "wifi",
			Title:  "No Wi-Fi",
			Detail: "Not connected — updates, artwork and streaming need a network. Opens the Wi-Fi page.",
			Run:    func(c *Config) { wifiScrOpen(c) },
		})
	}
	if env.FailedSaves > 0 {
		rows = append(rows, problemRow{
			Icon:   "download",
			Title:  pluralizeCount(env.FailedSaves, "download failed", "downloads failed"),
			Detail: "Files in the queue did not finish. Opens the downloads.",
			Run:    func(c *Config) { openDownloadsPanel() },
		})
	}
	if env.ClockOff {
		rows = append(rows, problemRow{
			Icon:   "clock",
			Title:  "The clock is wrong",
			Detail: "Downloads, logs and playtime use the wrong time. Opens Date & time.",
			Run:    func(c *Config) { dateTimeSettingsOpen(c) },
		})
	}
	return rows
}

// problemsEnvNow gathers the live state. It never measures the card: an unused
// probe file is the card check's job, not a panel's.
func problemsEnvNow() problemEnv {
	env := problemEnv{Online: IsOnline()}
	if free, known := cardSpaceReading(); known {
		env.FreeBytes, env.FreeKnown = free, true
	}
	if sd, ok := sdHealthKnown(); ok {
		env.CardFindings = sd.Findings
		env.ProbeFailed = sd.Probed && !sd.Verified
	}
	if _, _, failed, _ := downloadCounts(downloadsSnapshot()); failed > 0 {
		env.FailedSaves = failed
	}
	env.ClockOff = netTimeUnconfirmed() > 0
	env.WritersStopped = cardWritersStopped()
	return env
}

// problemsCount is how many problems the panel would list now.
func problemsCount(env problemEnv) int { return len(problemRows(env)) }

// problemsLastCount is the count the Home row was last built with, so a change
// can rebuild the Tabs Home.
var problemsLastCount atomic.Int32

// problemsTick is the once-a-second check behind Home's Problems row: the row
// appears and leaves with the count, without waiting for another change.
func problemsTick() {
	n := int32(problemsCount(problemsEnvNow()))
	if problemsLastCount.Swap(n) != n {
		homeTabsTouch()
	}
}

// problemsOpen shows the panel. With nothing wrong it says so instead of
// opening an empty card.
func problemsOpen(c *Config) {
	if c == nil {
		c = appConfig
	}
	rows := problemRows(problemsEnvNow())
	if len(rows) == 0 {
		ShowToast("No problems found", ToastKindSuccess)
		return
	}
	opts := make([]recoveryOption, 0, len(rows))
	for _, r := range rows {
		run := r.Run
		opts = append(opts, recoveryOption{
			icon: r.Icon, title: r.Title, detail: r.Detail,
			run: func(config *Config) { run(config) },
		})
	}
	recoveryCardShow(recoveryCardSpec{
		title:    "Problems",
		subtitle: pluralizeCount(len(rows), "problem", "problems") + " found",
		icon:     "warning",
		body: "These are the problems JukaHub knows about now. Each row opens the place that fixes it, " +
			"or asks you before it changes anything.",
		options:  opts,
		backText: "Close",
	})
}

// problemOpenCardCheck opens the SD-card health screen (features_scenes.go),
// making sure it exists on a config that has never built it.
func problemOpenCardCheck(c *Config) {
	if c == nil {
		c = appConfig
	}
	if c == nil {
		return
	}
	ensureSDGuardrailScene(c)
	setOpenScene("SDGuardrail")(c)
}

// homeTabsProblemsRow is the Tabs Home's "Problems" row, built only while
// something is wrong. It leaves by itself once the list is empty.
func homeTabsProblemsRow() (homeTabItem, bool) {
	env := problemsEnvNow()
	n := problemsCount(env)
	if n == 0 {
		return homeTabItem{}, false
	}
	return homeTabItem{
		Key: "x:problems", Title: "Problems",
		Sub:      pluralizeCount(n, "problem", "problems") + " found · check them",
		Glyph:    "warning",
		Activate: func(c *Config) { problemsOpen(c) },
	}, true
}
