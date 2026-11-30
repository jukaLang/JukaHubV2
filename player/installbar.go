package main

// installbar.go — the "Installing tools" overlay shown while helper tools
// (ffmpeg / ffprobe / yt-dlp) are downloaded and installed. The download
// goroutine publishes progress through the installBar* helpers; the render
// loop draws the card once per frame via renderInstallBar.
//
// Visual language follows the toast/scene cards: rounded panel with a soft
// shadow, an accent glyph tile, a pill progress track with a glowing tip, and
// small secondary detail text (bytes done/total and speed).

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// install phases shown in the card.
const (
	installPhaseResolving = "Resolving download"
	installPhaseDownload  = "Downloading"
	installPhaseExtract   = "Installing"
	installPhaseVerify    = "Verifying"
	installPhaseDone      = "Ready"
	installPhaseError     = "Failed"
)

// installBarState is the single source of truth for the overlay. Writers are
// download goroutines; the reader is the render loop on the main thread.
type installBarState struct {
	mu      sync.Mutex
	visible bool
	tool    string
	// label replaces the default "Installing <tool>" title when the operation
	// is not an install of one named thing. A core update run, or the automatic
	// one that starts on its own, says what it is doing instead.
	label   string
	phase   string
	done    int64
	total   int64
	speed   float64 // smoothed bytes/sec
	lastAt  time.Time
	lastLen int64
	message string // error detail or status override
	endedAt time.Time
	animAt  time.Time // first show, for the slide/fade animation
	// retryable keeps a failed install on screen (with an A: retry hint) so a
	// dropped connection or an offline launch does not need an app restart.
	retryable bool
	// runCtx carries the cancellation for the operation this card shows. Each
	// installBarBegin* mints a fresh one and the B/X cancel path fires it, so
	// a download stopped from the card actually stops instead of running on
	// behind a dismissed screen. Flows that already own a richer context
	// (the Play path's loading-card cancel) keep theirs; the rest derive
	// their timeouts from installBarRunContext.
	runCtx    context.Context
	runCancel context.CancelFunc
	// source is the name of the scene the run was launched from. The activity
	// strip's chip tap focuses it, giving a background install a way back to
	// the page that started it without a hunt through menus.
	source string
	// gen numbers the runs: every begin mints the next one. A flow that can
	// overlap another (the helper-tool download runs outside the Patch lock)
	// checks it before it reports, so it never fails, finishes or hides a card
	// that now belongs to a different run.
	gen uint64
}

var installBar installBarState

// installBarBegin shows the card for a tool install.
func installBarBegin(tool string) {
	installBarBeginLabelled(tool, "")
}

// installBarBeginLabelled is installBarBegin with an explicit title. An empty
// label keeps the default wording, so every existing caller is unchanged.
func installBarBeginLabelled(tool, label string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBarBeginLocked(tool, label)
}

// installBarBeginRun is installBarBegin for a run that reports back later: it
// returns the run's number and token, read under the same lock the begin took.
// Reading them in a second call let a begin from another goroutine slip in
// between and hand this run the other one's identity.
func installBarBeginRun(tool string) (uint64, context.Context) {
	return installBarBeginRunLabelled(tool, "")
}

// installBarBeginRunLabelled is installBarBeginRun with the card's title: an
// update, a removal or a rollback ("Removing KOReader") is not "Installing".
func installBarBeginRunLabelled(tool, label string) (uint64, context.Context) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBarBeginLocked(tool, label)
	return installBar.gen, installBar.runCtx
}

// installBarBeginLocked starts a run; installBar.mu is held.
func installBarBeginLocked(tool, label string) {
	now := time.Now()
	// The previous run's token is freed here, not in installBarAbort: a run
	// that is no longer on screen but whose goroutine is still winding down
	// keeps a cancelled context, which is exactly where its own cleanup wants
	// to see it.
	if installBar.runCancel != nil {
		installBar.runCancel()
	}
	installBar.runCtx, installBar.runCancel = context.WithCancel(context.Background())
	installBar.gen++
	installBar.visible = true
	installBar.tool = tool
	installBar.label = label
	installBar.source = installSourceSceneName(appConfig)
	installBar.phase = installPhaseResolving
	installBar.done = 0
	installBar.total = 0
	installBar.speed = 0
	installBar.message = ""
	installBar.lastAt = now
	installBar.lastLen = 0
	installBar.endedAt = time.Time{}
	installBar.animAt = now
	installBar.retryable = false
	notifUpdateDownload(installLabelLocked(), 0, 0, 0)
}

// installSourceSceneName is the name of the scene that is up right now — the
// scene the caller of an installBarBegin is on, and the strip chip's tap target
// back to it. Empty when a run starts with no scene (early boot) or no config.
func installSourceSceneName(config *Config) string {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return ""
	}
	return config.Scenes[currentSceneIndex].Name
}

// installBarSource returns the source scene of the run the card is showing.
// Like the run token, it is read back through the card's lock.
func installBarSource() string {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	return installBar.source
}

// installBarPhase updates the status line ("Downloading", "Installing", ...).
func installBarPhase(phase string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if !installBar.visible {
		return
	}
	installBar.phase = phase
}

// installBarProgress reports download progress in bytes. total may be <= 0
// when the server did not send a Content-Length (indeterminate bar).
func installBarProgress(done, total int64) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBarProgressLocked(done, total)
}

// installBarUpdateRun changes one run's phase and progress together, without a
// retired download writing on the card that replaced it.
func installBarUpdateRun(gen uint64, phase string, done, total int64) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.gen != gen || !installBar.visible {
		return
	}
	installBar.phase = phase
	installBarProgressLocked(done, total)
}

// installLabelLocked is the notification row's title for the current run.
// installBar.mu is held by every caller.
func installLabelLocked() string {
	if label := strings.TrimSpace(installBar.label); label != "" {
		return label
	}
	if tool := strings.TrimSpace(installBar.tool); tool != "" {
		return "Installing " + tool
	}
	return "Downloading"
}

func installBarProgressLocked(done, total int64) {
	if !installBar.visible {
		return
	}
	now := time.Now()
	if dt := now.Sub(installBar.lastAt); dt >= 250*time.Millisecond {
		instant := float64(done-installBar.lastLen) / dt.Seconds()
		if installBar.speed == 0 {
			installBar.speed = instant
		} else {
			installBar.speed = 0.7*installBar.speed + 0.3*instant
		}
		installBar.lastAt = now
		installBar.lastLen = done
	}
	installBar.done = done
	installBar.total = total
	notifUpdateDownload(installLabelLocked(), done, total, installBar.speed)
}

// installBarResetProgress empties the bar for a second pass over the same
// bytes (unpacking the archive that was just downloaded), without the speed
// average reading the restart as a negative transfer rate.
func installBarResetProgress() {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBar.done = 0
	installBar.total = 0
	installBar.speed = 0
	installBar.lastLen = 0
	installBar.lastAt = time.Now()
}

// installBarTitle is the custom title of the running operation, or "" when the
// card should use its default wording. Read separately from the snapshot so the
// ten existing call sites of that keep their shape.
func installBarTitle() string {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	return installBar.label
}

// installBarProgressHook reports a multi-step operation's phase and detail
// through the card. It is what the core update passes (the page's and the
// automatic one) hand their runner, so a download started in the background
// still owns the visible progress bar on whatever screen is up.
func installBarProgressHook() func(phase, detail string) {
	return func(phase, detail string) {
		if phase != "" {
			installBarPhase(phase)
		}
		if detail != "" {
			installBarDetail(detail)
		}
	}
}

// installBarRelabel retitles the card on screen: a run that found more to do
// than it began with (RetroArch before a core, raget_ui.go) says so.
func installBarRelabel(label string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.visible {
		installBar.label = label
	}
}

// installBarDetail replaces the detail line (used for errors and notes).
func installBarDetail(msg string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBar.message = msg
}

// installBarDone marks the install successful; the card shows a check mark
// briefly and then hides itself.
func installBarDone() {
	label := installBarTitle()
	installBar.mu.Lock()
	installBarDoneLocked()
	installBar.mu.Unlock()
	eventWebhookNotify(appConfig, "install_finished", label)
}

// installBarDoneLocked is installBarDone with installBar.mu held.
func installBarDoneLocked() {
	installBar.phase = installPhaseDone
	installBar.message = ""
	installBar.endedAt = time.Now()
	installBar.retryable = false
	notifFinishDownload()
}

// installBarAbort hides the card at once. It is for a user cancel, not a
// failure: there is nothing to retry and nothing to report, and leaving the
// bar up would keep a cancelled download looking like work in progress.
func installBarAbort() {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBarAbortLocked()
}

// installBarAbortLocked is installBarAbort with installBar.mu held.
func installBarAbortLocked() {
	// The fields are cleared one by one: replacing the whole struct would copy
	// the mutex the caller is holding, and its deferred Unlock would then
	// unlock a different one.
	visible := installBar.visible
	installBar.source = ""
	if visible && installBar.runCancel != nil {
		// A user cancel kills the operation behind the card, so the download
		// goroutine sees the context stop instead of running on behind a
		// dismissed screen.
		installBar.runCancel()
	}
	installBar.visible = false
	installBar.tool = ""
	installBar.label = ""
	installBar.phase = ""
	installBar.done = 0
	installBar.total = 0
	installBar.speed = 0
	installBar.lastAt = time.Time{}
	installBar.lastLen = 0
	installBar.message = ""
	installBar.endedAt = time.Time{}
	installBar.retryable = false
	notifFinishDownload()
}

// installBarGeneration returns the number of the run the card belongs to.
func installBarGeneration() uint64 {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	return installBar.gen
}

// installBarAbortRun is installBarAbort for one run: it hides the card only
// while the card is still that run's. A run whose token a later begin retired
// used to call installBarAbort on its way out, and that cancelled the run that
// had just replaced it — on a first boot the core update and the tool download
// took each other down.
//
// The ownership check and the abort happen under one lock: checked and acted on
// in two calls, a begin from another goroutine could land in between and be
// the run that got hidden.
func installBarAbortRun(gen uint64) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.gen == gen {
		installBarAbortLocked()
	}
}

// installBarDoneRun is installBarDone for one run (see installBarAbortRun).
func installBarDoneRun(gen uint64) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.gen == gen {
		installBarDoneLocked()
	}
}

// installBarDoneRunDetail is installBarDoneRun with a completion sentence.
// Some runs (a verified component cached on the card) need no restart, so the
// generic "restart JukaHub" detail would be wrong for them.
func installBarDoneRunDetail(gen uint64, message string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.gen != gen {
		return
	}
	installBarDoneLocked()
	installBar.message = strings.TrimSpace(message)
}

// installBarFailRun is installBarFail for one run (see installBarAbortRun).
func installBarFailRun(gen uint64, reason string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.gen == gen {
		installBarFailLocked(reason)
	}
}

// installBarFail marks the install failed; the card shows the reason briefly.
func installBarFail(reason string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBarFailLocked(reason)
}

// installBarFailLocked is installBarFail with installBar.mu held.
func installBarFailLocked(reason string) {
	installBar.phase = installPhaseError
	installBar.message = reason
	installBar.endedAt = time.Now()
	installBar.retryable = false
	notifFinishDownload()
}

// installBarRunContext returns the cancellation context of the run the card is
// showing. Install flows that own no richer context (a Play preload keeps its
// own loading-card cancel) derive their request and timeout contexts from this
// one, so a cancel from the card or the activity strip reaches the transfer.
// With no run up — nothing begun, or a card a previous cancel already dropped
// (its token stays dead by design, for the winding-down goroutine) — it falls
// back to Background: a fresh operation must never inherit a retired token.
func installBarRunContext() context.Context {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.runCtx != nil && installBar.visible {
		return installBar.runCtx
	}
	return context.Background()
}

// installBarActive reports whether the card is showing an operation that is
// still working, rather than a settled one holding its last frame (Ready or
// the failure note). The activity strip draws an X only on the first.
func installBarActive() bool {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	return installBar.visible && installBar.endedAt.IsZero()
}

// installBarCancelActive cancels the run the card (and the strip's install
// chip) is showing and drops the card at once. It reports whether a working
// install was actually cancelled, so callers can decide between feedback and
// silence; a settled card has nothing to cancel.
func installBarCancelActive() bool {
	if !installBarActive() {
		return false
	}
	installBarAbort()
	return true
}

// installCardDetail trims a failure reason to what fits the card's detail
// row, so a long wrapped error cannot spill outside the panel.
func installCardDetail(reason string) string {
	const limit = 64
	r := strings.TrimSpace(reason)
	runes := []rune(r)
	if len(runes) <= limit {
		return r
	}
	return string(runes[:limit-1]) + "…"
}

// installBarFailRetry marks the install failed and keeps the card up with an
// "A: retry" hint so the user can redownload after reconnecting.
func installBarFailRetry(tool, reason string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBarFailRetryLocked(tool, reason)
}

// installBarFailRetryRun is installBarFailRetry for one run (see
// installBarAbortRun).
func installBarFailRetryRun(gen uint64, tool, reason string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.gen == gen {
		installBarFailRetryLocked(tool, reason)
	}
}

// installBarFailRetryLocked is installBarFailRetry with installBar.mu held.
func installBarFailRetryLocked(tool, reason string) {
	installBar.visible = true
	installBar.tool = tool
	installBar.phase = installPhaseError
	installBar.message = installCardDetail(reason)
	installBar.endedAt = time.Now()
	installBar.retryable = true
}

// installBarRetryPending reports the tool whose failed install can be retried
// right now (the card is on screen in its error state).
func installBarRetryPending() (string, bool) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if !installBar.visible || installBar.phase != installPhaseError || !installBar.retryable || installBar.tool == "" {
		return "", false
	}
	return installBar.tool, true
}

// installBarSnapshot returns the values the renderer needs.
func installBarSnapshot() (visible bool, tool, phase, detail string, done, total int64, speed float64, age time.Duration, ending bool) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if !installBar.visible {
		return false, "", "", "", 0, 0, 0, 0, false
	}
	// Auto-hide some time after the install settles. A retryable failure
	// stays long enough to read and act on.
	if !installBar.endedAt.IsZero() {
		hold := 2 * time.Second
		if installBar.phase == installPhaseError {
			hold = 4 * time.Second
			if installBar.retryable {
				hold = 20 * time.Second
			}
		}
		if time.Since(installBar.endedAt) > hold {
			installBar.visible = false
			return false, "", "", "", 0, 0, 0, 0, false
		}
	}
	age = time.Since(installBar.animAt)
	detail = installBar.message
	if detail == "" {
		if installBar.phase == installPhaseDownload && installBar.total > 0 {
			detail = fmt.Sprintf("%s of %s", formatInstallBytes(installBar.done), formatInstallBytes(installBar.total))
			if speedText := formatInstallSpeed(installBar.speed); speedText != "" {
				detail += " · " + speedText
			}
			if eta := formatInstallETA(installETA(installBar.done, installBar.total, installBar.speed)); eta != "" {
				detail += " · " + eta
			}
		} else if installBar.total > 0 {
			// An install can count files or bytes too; without this the bar
			// moved but the numbers under it said nothing.
			detail = fmt.Sprintf("%s of %s", formatInstallBytes(installBar.done), formatInstallBytes(installBar.total))
		}
	}
	return true, installBar.tool, installBar.phase, detail,
		installBar.done, installBar.total, installBar.speed, age, !installBar.endedAt.IsZero()
}

// formatInstallBytes renders byte counts compactly ("78.4 MB", "912.0 KB"):
// formatSize (clockformat.go), the one size format every screen shows.
func formatInstallBytes(n int64) string { return formatSize(n) }

// formatInstallSpeed renders a transfer rate ("3.2 MB/s").
func formatInstallSpeed(bps float64) string {
	if bps <= 0 {
		return ""
	}
	return formatInstallBytes(int64(bps)) + "/s"
}

// formatInstallPercent keeps small percentages informative: a download that
// has only begun reads 0.4%, not 0%, and a finished run reads a plain 100%.
func formatInstallPercent(done, total, percent int64) string {
	switch {
	case percent == 100:
		return "100%"
	case total <= 0:
		return ""
	}
	p := float64(done) * 100 / float64(total)
	if p > 100 {
		p = 100
	}
	if p > 0 && p < 10 {
		return fmt.Sprintf("%.1f%%", p)
	}
	return fmt.Sprintf("%.0f%%", p)
}

// installETA is how long the remaining bytes take at the measured rate.
func installETA(done, total int64, speed float64) time.Duration {
	if speed <= 0 || total <= done {
		return 0
	}
	return time.Duration(float64(total-done) / speed * float64(time.Second))
}

// formatElapsed is how long the card has been up ("12s elapsed").
func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds elapsed", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm elapsed", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh elapsed", int(d.Hours()))
}

// formatInstallETA renders a short remaining-time phrase.
func formatInstallETA(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds left", int(d.Seconds()+0.5))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm left", int(d.Minutes()+0.5))
	}
	return fmt.Sprintf("%dh left", int(d.Hours()+0.5))
}

// colorLuma is perceived brightness (0..255), used to keep the card legible.
func colorLuma(c sdl.Color) float64 {
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

// installHighlight picks the card's accent. It prefers the theme accent, but
// several themes use a very dark "info" colour that would make the tile and
// progress bar vanish against the panel; in that case it falls back to the
// primary text colour, and finally to a tone that contrasts the panel by
// construction. The result always stands out on ColorPanelRaised.
func installHighlight() sdl.Color {
	panel := ColorPanelRaised
	if math.Abs(colorLuma(accentColor)-colorLuma(panel)) >= 55 {
		return accentColor
	}
	if text := ColorTextPrimary(); math.Abs(colorLuma(text)-colorLuma(panel)) >= 55 {
		return text
	}
	if colorLuma(panel) > 128 {
		return sdl.Color{R: 24, G: 32, B: 48, A: 255}
	}
	return sdl.Color{R: 235, G: 241, B: 250, A: 255}
}

// installPhaseTint is the status colour for each install phase.
func installPhaseTint(phase string) sdl.Color {
	switch phase {
	case installPhaseDone:
		return ColorToastSuccess
	case installPhaseError:
		return ColorToastError
	}
	return ColorTextSecondary()
}

// renderInstallBar draws the installer banner at top-center. It renders
// nothing when no install is running and clears finished state by itself.
func renderInstallBar(renderer *sdl.Renderer, config *Config) {
	if renderer == nil {
		return
	}
	visible, tool, phase, detail, done, total, speed, age, _ := installBarSnapshot()
	label := installBarTitle()
	if !visible {
		return
	}

	font, _ := getCachedFont(config, "small")
	titleFont, _ := getCachedFont(config, "medium")
	if font == nil {
		return
	}
	if titleFont == nil {
		titleFont = font
	}

	// Ease-out slide-in from above. The card is drawn fully opaque: the text
	// cache is keyed by colour, so per-frame alpha ramps would churn it, and a
	// 140ms slide reads as a deliberate entrance on its own.
	slide := int32(0)
	if age < 240*time.Millisecond {
		t := float64(age) / float64(240*time.Millisecond)
		ease := 1 - (1-t)*(1-t)
		slide = int32(16 * (1 - ease))
	}

	const (
		cardW  = int32(560)
		padX   = int32(20)
		padY   = int32(18)
		tile   = int32(42)
		gap    = int32(14)
		barMin = int32(8)
	)

	titleH := int32(titleFont.Height())
	smallH := int32(font.Height())
	if titleH <= 0 {
		titleH = 22
	}
	if smallH <= 0 {
		smallH = 16
	}

	// Layout is measured from the fonts so it stays balanced on small screens.
	barY := padY + titleH + 16
	detailY := barY + barMin + 10
	cardH := detailY + smallH + padY

	x := (screenWidth - cardW) / 2
	barH := int32(HomeTopBarH)
	if screenHeight < 600 {
		barH = HomeTopBarHSmall
	}
	// Top-center, just below the status bar — a banner rather than a dialog, so
	// it never collides with the bottom-right toast stack or the footer hints.
	y := barH + 14 - slide

	drawLayer := func(offset int32, c sdl.Color) {
		fillRoundedRect(renderer, x+offset, y+offset*2, cardW, cardH, 16, c)
	}
	renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	// Soft drop shadow, then the panel, then a hairline border and accent
	// underline so the banner reads as a raised surface over the scene.
	drawLayer(2, ShadowFill(70))
	panel := ColorPanelRaised
	fillRoundedRect(renderer, x, y, cardW, cardH, 16, panel)
	strokeRoundedRect(renderer, x, y, cardW, cardH, 16, 1, ColorBorderDefault)
	highlight := installHighlight()
	renderer.SetDrawColor(highlight.R, highlight.G, highlight.B, 90)
	renderer.FillRect(&sdl.Rect{X: x + 16, Y: y + cardH - 2, W: cardW - 32, H: 1})

	// Accent glyph tile: download arrow while working, check when done. The
	// glyph colour is derived from the tile so it stays readable whichever
	// accent the active theme supplies.
	tileColor := highlight
	glyph := "↓"
	switch phase {
	case installPhaseDone:
		glyph = "✓"
		tileColor = ColorToastSuccess
	case installPhaseError:
		glyph = "!"
		tileColor = ColorToastError
	}
	tx := x + padX
	ty := y + padY
	fillRoundedRect(renderer, tx, ty, tile, tile, 12, tileColor)
	if gw, gh, _ := measureUIText(titleFont, glyph); gw > 0 && gh > 0 {
		renderText(renderer, config, titleFont, glyph, contrastText(tileColor),
			tx+(tile-int32(gw))/2, ty+(tile-int32(gh))/2)
	}

	// Title row: "Installing ffmpeg" + phase/target on the right. A labelled
	// card (a core update run) names the operation instead; its outcome is the
	// glyph and the phase tint, which is the same reading an install gets.
	textX := tx + tile + gap
	title := "Installing " + tool
	if label != "" {
		title = label
	} else {
		switch phase {
		case installPhaseDone:
			title = tool + " installed"
		case installPhaseError:
			title = "Could not install " + tool
		}
	}
	status := phase
	if speed > 0 && phase == installPhaseDownload {
		status = formatInstallSpeed(speed)
	}
	if phase == installPhaseError && installBar.retryable {
		status = hintLine(FooterHint{"A", "Retry"})
	}
	rowRight := x + cardW - padX
	statusW := int32(0)
	if status != "" {
		// Keep a long phase or transfer speed from covering the operation name.
		status = ellipsize(font, status, (rowRight-textX)/3)
		pw, _, _ := measureUIText(font, status)
		statusW = int32(pw)
	}
	titleW := rowRight - textX
	if statusW > 0 {
		titleW -= statusW + 12
	}
	if titleW > 0 {
		renderText(renderer, config, titleFont, ellipsize(titleFont, title, titleW), ColorTextPrimary(), textX, y+padY)
	}
	if statusW > 0 {
		renderText(renderer, config, font, status, installPhaseTint(phase),
			rowRight-statusW, y+padY+(titleH-smallH)/2+1)
	}

	// Progress pill with a bright travelling tip.
	barX := textX
	barW := cardW - (textX - x) - padX
	fillRoundedRect(renderer, barX, y+barY, barW, barMin, barMin/2, ColorTrack)

	frac := 0.0
	shimmer := true
	switch {
	case phase == installPhaseDone:
		frac, shimmer = 1.0, false
	case phase == installPhaseError:
		frac, shimmer = 0.0, false
	case total > 0:
		frac = float64(done) / float64(total)
		if frac > 1 {
			frac = 1
		}
		shimmer = false
	}
	fillColor := highlight
	if phase == installPhaseDone {
		fillColor = ColorToastSuccess
	}
	if !shimmer && frac > 0 {
		fillW := int32(float64(barW-4) * frac)
		if fillW < barMin {
			fillW = barMin
		}
		renderWithClip(renderer, barX, y+barY, barW, barMin, func(r *sdl.Renderer) {
			fillRoundedRect(r, barX+2, y+barY+2, fillW, barMin-4, (barMin-4)/2, fillColor)
			// Brighter cap at the moving tip.
			cap := fillColor
			cap.R = uint8(int(cap.R)/2 + 127)
			cap.G = uint8(int(cap.G)/2 + 127)
			cap.B = uint8(int(cap.B)/2 + 127)
			fillRoundedRect(r, barX+2+fillW-barMin+2, y+barY+2, barMin-2, barMin-4, (barMin-4)/2, cap)
		})
	}
	if shimmer {
		// Indeterminate: a soft shimmer travelling inside the track.
		span := barW / 3
		period := 1300 * time.Millisecond
		shift := int32(float64(barW+span) * (float64(age%period) / float64(period)))
		sc := highlight
		sc.A = 150
		renderWithClip(renderer, barX, y+barY, barW, barMin, func(r *sdl.Renderer) {
			fillRoundedRect(r, barX+2+shift-span, y+barY+2, span, barMin-4, (barMin-4)/2, sc)
		})
	}

	// Detail row: bytes (or message) on the left, percent on the right.
	detailColor := ColorTextSecondary()
	if detail == "" {
		switch phase {
		case installPhaseDownload:
			// With or without a Content-Length, say what is known: bytes
			// received and for how long the run has been going.
			detail = "Received " + formatInstallBytes(done) + " · " + formatElapsed(age)
		default:
			detail = "Preparing package"
		}
	}
	if phase == installPhaseDone && detail == "" {
		detail = "Ready — restart JukaHub to use it"
		detailColor = ColorTextSecondary()
	}
	detailW := rowRight - textX
	pct := ""
	switch phase {
	case installPhaseDone:
		pct = "100%"
	case installPhaseError:
	default:
		if total > 0 {
			pct = formatInstallPercent(done, total, int64(frac*100+0.5))
		}
	}
	if pct != "" {
		pw, _, _ := measureUIText(titleFont, pct)
		pctW := int32(pw)
		detailW -= pctW + 12
		renderText(renderer, config, titleFont, pct, highlight, rowRight-pctW, y+detailY-4)
	}
	if detailW > 0 {
		renderText(renderer, config, font, ellipsize(font, detail, detailW), detailColor, textX, y+detailY)
	}
}
