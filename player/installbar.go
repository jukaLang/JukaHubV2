package main

// installbar.go — the "Installing tools" overlay shown while helper tools
// (ffmpeg / ffprobe / yt-dlp) are downloaded and installed. The download
// goroutine publishes progress through the installBar* helpers; the render
// loop draws the card once per frame via renderInstallBar.
//
// Visual language follows the toast/scene cards: rounded panel with a soft
// shadow, an accent glyph tile, a pill progress track with a glowing tip, and
// small secondary detail text (bytes done/total and speed).
//
// Runs side by side. The card used to hold one run, and every begin retired
// the run before it — its token cancelled, its download stopped — so the
// stores made a second download wait ("another download is still running")
// and two downloads never showed at once. A flow that reports only through
// its run's number can now begin a parallel run (installBarBeginParallel):
// it works beside the others with its own row on the card, its own chip in
// the activity strip, its own live row in the notifications and its own
// token, and nothing but its own cancel stops it. Every other begin still
// takes the primary run, which the calls without a run number act on, so
// those flows behave exactly as before.

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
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

const (
	// installBarMaxParallel is how many runs may work at once before a
	// parallel begin waits: two transfers share the handheld's Wi-Fi and card
	// well, a third mostly slows the other two down.
	installBarMaxParallel = 2
	// installBarCardRowsMax is how many runs the card lists; the rest are a
	// "more" line (the strip names them all).
	installBarCardRowsMax = 3
	// installBarRetiredKeep bounds the list of retired run numbers.
	installBarRetiredKeep = 16
)

// installRun is one operation on the card: the primary run (embedded in
// installBarState, so installBar.tool is still the primary's tool) or a
// parallel one (installBar.parallel).
type installRun struct {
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
	// runCtx carries the cancellation for the operation this run shows. Each
	// begin mints a fresh one and the B/X cancel path fires it, so a download
	// stopped from the card actually stops instead of running on behind a
	// dismissed screen. Flows that already own a richer context (the Play
	// path's loading-card cancel) keep theirs; the rest derive their timeouts
	// from installBarRunContext.
	runCtx    context.Context
	runCancel context.CancelFunc
	// source is the name of the scene the run was launched from. The activity
	// strip's chip tap focuses it, giving a background install a way back to
	// the page that started it without a hunt through menus.
	source string
	// gen is the run's number: every begin mints the next one. A flow that can
	// overlap another (the helper-tool download runs outside the Patch lock)
	// checks it before it reports, so it never fails, finishes or hides a card
	// that now belongs to a different run.
	gen uint64
}

// installBarState is the single source of truth for the overlay. Writers are
// download goroutines; the reader is the render loop on the main thread.
type installBarState struct {
	mu sync.Mutex
	// installRun is the primary run: every begin but a parallel one takes it,
	// and the calls that carry no run number act on it.
	installRun
	// parallel are the runs begun with installBarBeginParallel, oldest first.
	parallel []installRun
	// seq is the last run number handed out (installBarNextGenLocked).
	seq uint64
	// retired are the latest runs whose token a later begin cancelled to
	// retire them rather than to stop them (installBarStopsRun).
	retired []uint64
}

var installBar installBarState

// installBarNextGenLocked hands out the next run number. installBar.mu held.
func installBarNextGenLocked() uint64 {
	if installBar.seq < installBar.gen {
		installBar.seq = installBar.gen
	}
	installBar.seq++
	return installBar.seq
}

// installRunNotifKey is a run's live row in the notification centre: one per
// run, so two downloads are two rows instead of one row that flips between
// them.
func installRunNotifKey(gen uint64) string {
	return notifDownloadKey + ":" + strconv.FormatUint(gen, 10)
}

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

// installBarBeginLocked starts the primary run; installBar.mu is held.
func installBarBeginLocked(tool, label string) {
	// The previous primary run's token is freed here, not in installBarAbort:
	// a run that is no longer on screen but whose goroutine is still winding
	// down keeps a cancelled context, which is exactly where its own cleanup
	// wants to see it. Its live notification row goes with it. Parallel runs
	// are not touched.
	if installBar.runCancel != nil {
		installBar.runCancel()
		installBarRetireLocked(installBar.gen)
	}
	if installBar.gen != 0 {
		notifFinishDownloadKey(installRunNotifKey(installBar.gen))
	}
	installBar.installRun.startLocked(installBarNextGenLocked(), tool, label)
}

// startLocked resets r for a fresh run numbered gen. installBar.mu held.
func (r *installRun) startLocked(gen uint64, tool, label string) {
	now := time.Now()
	r.runCtx, r.runCancel = context.WithCancel(context.Background())
	r.gen = gen
	r.visible = true
	r.tool = tool
	r.label = label
	r.source = installSourceSceneName(appConfig)
	r.phase = installPhaseResolving
	r.done = 0
	r.total = 0
	r.speed = 0
	r.message = ""
	r.lastAt = now
	r.lastLen = 0
	r.endedAt = time.Time{}
	r.animAt = now
	r.retryable = false
	notifUpdateDownloadKey(installRunNotifKey(r.gen), r.labelText(), 0, 0, 0)
}

// installBarRetireLocked records a run whose token a begin cancelled to retire
// it. installBar.mu held.
func installBarRetireLocked(gen uint64) {
	if gen == 0 {
		return
	}
	installBar.retired = append(installBar.retired, gen)
	if n := len(installBar.retired); n > installBarRetiredKeep {
		installBar.retired = append(installBar.retired[:0], installBar.retired[n-installBarRetiredKeep:]...)
	}
}

// installBarStopsRun reports whether run gen's token was cancelled to stop it
// (the player's cancel, a game taking the screen) rather than retired by a
// later begin, after which a transfer carries on without the card
// (mcRunContext). A parallel run is never retired.
func installBarStopsRun(gen uint64) bool {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	for _, g := range installBar.retired {
		if g == gen {
			return false
		}
	}
	return true
}

// installBarBeginParallelLocked is installBarBeginParallel with the lock held.
func installBarBeginParallelLocked(tool, label string) (uint64, context.Context) {
	var r installRun
	r.startLocked(installBarNextGenLocked(), tool, label)
	installBar.parallel = append(installBar.parallel, r)
	return r.gen, r.runCtx
}

// installBarWorkingLocked counts the runs still working, the primary one and
// the parallel ones. installBar.mu held.
func installBarWorkingLocked() int {
	n := 0
	if installBar.visible && installBar.endedAt.IsZero() {
		n++
	}
	for i := range installBar.parallel {
		if installBar.parallel[i].visible && installBar.parallel[i].endedAt.IsZero() {
			n++
		}
	}
	return n
}

// installBarAwaitParallel begins a parallel run once fewer than
// installBarMaxParallel runs are working, waiting up to limit for that;
// waiting runs once if it has to wait (a store row saying so). The check and
// the begin share one lock, so two flows can never both take the last place.
// ok is false when no room came in time.
func installBarAwaitParallel(tool, label string, limit time.Duration, waiting func()) (gen uint64, ctx context.Context, ok bool) {
	deadline := time.Now().Add(limit)
	told := false
	for {
		installBar.mu.Lock()
		if installBarWorkingLocked() < installBarMaxParallel {
			gen, ctx = installBarBeginParallelLocked(tool, label)
			installBar.mu.Unlock()
			return gen, ctx, true
		}
		installBar.mu.Unlock()
		if !time.Now().Before(deadline) {
			return 0, nil, false
		}
		if !told && waiting != nil {
			told = true
			waiting()
		}
		time.Sleep(time.Second)
	}
}

// installBarRunLocked finds run gen, primary or parallel, or nil.
// installBar.mu held.
func installBarRunLocked(gen uint64) *installRun {
	if installBar.gen == gen {
		return &installBar.installRun
	}
	for i := range installBar.parallel {
		if installBar.parallel[i].gen == gen {
			return &installBar.parallel[i]
		}
	}
	return nil
}

// installBarDropParallelLocked removes parallel run gen from the list.
// installBar.mu held.
func installBarDropParallelLocked(gen uint64) {
	kept := installBar.parallel[:0]
	for _, r := range installBar.parallel {
		if r.gen != gen {
			kept = append(kept, r)
		}
	}
	installBar.parallel = kept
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
	n := installBar.installRun.progressLocked(done, total)
	installBar.mu.Unlock()
	n.publish()
}

// installRunNotif is one progress report to put on the notification centre's
// live download row. It is taken under installBar.mu and sent after that lock
// is dropped, so the drawing thread never waits on the notification store.
type installRunNotif struct {
	key, label string
	gen        uint64
	done       int64
	total      int64
	speed      float64
}

func (n installRunNotif) publish() {
	if n.key == "" {
		return
	}
	notifUpdateDownloadKey(n.key, n.label, n.done, n.total, n.speed)
	// The run can finish or be cancelled between the report and this update,
	// which would put its removed row back for good.
	installBar.mu.Lock()
	r := installBarRunLocked(n.gen)
	over := r == nil || !r.visible || !r.endedAt.IsZero()
	installBar.mu.Unlock()
	if over {
		notifFinishDownloadKey(n.key)
	}
}

// installBarUpdateRun changes one run's phase and progress together, without a
// retired download writing on the card that replaced it.
func installBarUpdateRun(gen uint64, phase string, done, total int64) {
	installBar.mu.Lock()
	r := installBarRunLocked(gen)
	if r == nil || !r.visible {
		installBar.mu.Unlock()
		return
	}
	if phase != r.phase && done == 0 && total == 0 {
		// A new phase starts its own count: extraction does not inherit the
		// download's bytes, and its speed is not read as a negative transfer.
		r.done, r.total, r.speed, r.lastLen = 0, 0, 0, 0
		r.lastAt = time.Now()
	}
	if done > 0 || total > 0 {
		// Real progress replaces a phase's detail line with bytes and speed.
		r.message = ""
	}
	r.phase = phase
	n := r.progressLocked(done, total)
	installBar.mu.Unlock()
	n.publish()
}

// labelText is a run's title for its notification row and strip chip.
// installBar.mu held.
func (r *installRun) labelText() string {
	if label := strings.TrimSpace(r.label); label != "" {
		return label
	}
	if tool := strings.TrimSpace(r.tool); tool != "" {
		return "Installing " + tool
	}
	return "Downloading"
}

// progressLocked records a run's bytes and smooths its speed, and returns the
// notification update for the caller to send after it releases installBar.mu.
// installBar.mu held.
func (r *installRun) progressLocked(done, total int64) installRunNotif {
	if !r.visible {
		return installRunNotif{}
	}
	now := time.Now()
	if dt := now.Sub(r.lastAt); dt >= 250*time.Millisecond {
		instant := float64(done-r.lastLen) / dt.Seconds()
		if r.speed == 0 {
			r.speed = instant
		} else {
			r.speed = 0.7*r.speed + 0.3*instant
		}
		r.lastAt = now
		r.lastLen = done
	}
	r.done = done
	r.total = total
	return installRunNotif{key: installRunNotifKey(r.gen), gen: r.gen, label: r.labelText(), done: done, total: total, speed: r.speed}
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
	installBar.installRun.doneLocked()
}

// doneLocked settles a run as finished. installBar.mu held.
func (r *installRun) doneLocked() {
	r.phase = installPhaseDone
	r.message = ""
	r.endedAt = time.Now()
	r.retryable = false
	notifFinishDownloadKey(installRunNotifKey(r.gen))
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
	notifFinishDownloadKey(installRunNotifKey(installBar.gen))
}

// installBarAbortParallelLocked stops parallel run gen and drops its row.
// installBar.mu held.
func installBarAbortParallelLocked(gen uint64) {
	r := installBarRunLocked(gen)
	if r == nil || r == &installBar.installRun {
		return
	}
	if r.runCancel != nil {
		r.runCancel()
	}
	notifFinishDownloadKey(installRunNotifKey(gen))
	installBarDropParallelLocked(gen)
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
// took each other down. A parallel run drops its own row.
//
// The ownership check and the abort happen under one lock: checked and acted on
// in two calls, a begin from another goroutine could land in between and be
// the run that got hidden.
func installBarAbortRun(gen uint64) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if installBar.gen == gen {
		installBarAbortLocked()
		return
	}
	installBarAbortParallelLocked(gen)
}

// installBarDoneRun is installBarDone for one run (see installBarAbortRun).
func installBarDoneRun(gen uint64) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if r := installBarRunLocked(gen); r != nil {
		r.doneLocked()
	}
}

// installBarDoneRunDetail is installBarDoneRun with a completion sentence.
// Some runs (a verified component cached on the card) need no restart, so the
// generic "restart JukaHub" detail would be wrong for them.
func installBarDoneRunDetail(gen uint64, message string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	r := installBarRunLocked(gen)
	if r == nil {
		return
	}
	r.doneLocked()
	r.message = strings.TrimSpace(message)
}

// installBarFailRun is installBarFail for one run (see installBarAbortRun).
func installBarFailRun(gen uint64, reason string) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	if r := installBarRunLocked(gen); r != nil {
		r.failLocked(reason)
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
	installBar.installRun.failLocked(reason)
}

// failLocked settles a run as failed. installBar.mu held.
func (r *installRun) failLocked(reason string) {
	r.phase = installPhaseError
	r.message = reason
	r.endedAt = time.Now()
	r.retryable = false
	notifFinishDownloadKey(installRunNotifKey(r.gen))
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

// installBarActive reports whether the card's primary run is still working,
// rather than a settled one holding its last frame (Ready or the failure
// note). Parallel runs do not count: they never block a primary one
// (installBarAnyActive does count them).
func installBarActive() bool {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	return installBar.visible && installBar.endedAt.IsZero()
}

// installBarAnyActive reports whether any run, primary or parallel, is still
// working: what keeps the handheld from auto-sleeping under a download.
func installBarAnyActive() bool {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	return installBarWorkingLocked() > 0
}

// installBarCancelActive cancels the primary run the card is showing and
// drops it at once. It reports whether a working install was actually
// cancelled, so callers can decide between feedback and silence; a settled
// card has nothing to cancel.
func installBarCancelActive() bool {
	if !installBarActive() {
		return false
	}
	installBarAbort()
	return true
}

// installBarCancelRun cancels one working run, primary or parallel: a chip's
// X in the activity strip. It reports whether one was cancelled.
func installBarCancelRun(gen uint64) bool {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	r := installBarRunLocked(gen)
	if r == nil || !r.visible || !r.endedAt.IsZero() {
		return false
	}
	if r == &installBar.installRun {
		installBarAbortLocked()
		return true
	}
	installBarAbortParallelLocked(gen)
	return true
}

// installBarCancelAll cancels every working run, primary and parallel: a game
// taking the screen, the power-off. It reports whether one was cancelled.
func installBarCancelAll() bool {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	cancelled := false
	if installBar.visible && installBar.endedAt.IsZero() {
		installBarAbortLocked()
		cancelled = true
	}
	var stop []uint64
	for _, r := range installBar.parallel {
		if r.visible && r.endedAt.IsZero() {
			stop = append(stop, r.gen)
		}
	}
	for _, gen := range stop {
		installBarAbortParallelLocked(gen)
		cancelled = true
	}
	return cancelled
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
		return
	}
	if r := installBarRunLocked(gen); r != nil {
		// A parallel run has no retry on the A button (that is the primary
		// run's): it shows the failure like any other.
		r.failLocked(installCardDetail(reason))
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
	notifFinishDownloadKey(installRunNotifKey(installBar.gen))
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

// holdFor is how long a settled run stays on the card: long enough to read,
// and a retryable failure long enough to act on.
func (r *installRun) holdFor() time.Duration {
	if r.phase != installPhaseError {
		return 2 * time.Second
	}
	if r.retryable {
		return 20 * time.Second
	}
	return 4 * time.Second
}

// installBarPruneLocked hides the runs whose settled frame has been held long
// enough: the primary one goes invisible, a parallel one leaves the list.
// installBar.mu held.
func installBarPruneLocked(now time.Time) {
	if installBar.visible && !installBar.endedAt.IsZero() && now.Sub(installBar.endedAt) > installBar.installRun.holdFor() {
		installBar.visible = false
	}
	kept := installBar.parallel[:0]
	for _, r := range installBar.parallel {
		if !r.visible || (!r.endedAt.IsZero() && now.Sub(r.endedAt) > r.holdFor()) {
			continue
		}
		kept = append(kept, r)
	}
	installBar.parallel = kept
}

// detailLocked is a run's detail line: its message, or the bytes, speed and
// time left of a download. installBar.mu held.
func (r *installRun) detailLocked() string {
	if r.message != "" {
		return r.message
	}
	if r.phase == installPhaseDownload && r.total > 0 {
		detail := fmt.Sprintf("%s of %s", formatInstallBytes(r.done), formatInstallBytes(r.total))
		if speedText := formatInstallSpeed(r.speed); speedText != "" {
			detail += " · " + speedText
		}
		if eta := formatInstallETA(installETA(r.done, r.total, r.speed)); eta != "" {
			detail += " · " + eta
		}
		return detail
	}
	if r.total > 0 {
		// An install can count files or bytes too; without this the bar
		// moved but the numbers under it said nothing.
		return fmt.Sprintf("%s of %s", formatInstallBytes(r.done), formatInstallBytes(r.total))
	}
	return ""
}

// installBarSnapshot returns the values the renderer needs for the primary
// run.
func installBarSnapshot() (visible bool, tool, phase, detail string, done, total int64, speed float64, age time.Duration, ending bool) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	// Auto-hide some time after the install settles. A retryable failure
	// stays long enough to read and act on.
	installBarPruneLocked(time.Now())
	if !installBar.visible {
		return false, "", "", "", 0, 0, 0, 0, false
	}
	age = time.Since(installBar.animAt)
	detail = installBar.installRun.detailLocked()
	return true, installBar.tool, installBar.phase, detail,
		installBar.done, installBar.total, installBar.speed, age, !installBar.endedAt.IsZero()
}

// installRunView is one run as the card and the strip draw it.
type installRunView struct {
	gen       uint64
	tool      string
	label     string
	phase     string
	detail    string
	done      int64
	total     int64
	speed     float64
	age       time.Duration
	working   bool
	retryable bool
	source    string
}

// installBarRuns lists the runs on the card, the primary one first and the
// parallel ones in the order they began, hiding the settled ones whose frame
// has been held long enough.
func installBarRuns() []installRunView {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	now := time.Now()
	installBarPruneLocked(now)
	view := func(r *installRun) installRunView {
		return installRunView{
			gen: r.gen, tool: r.tool, label: r.label, phase: r.phase, detail: r.detailLocked(),
			done: r.done, total: r.total, speed: r.speed, age: now.Sub(r.animAt),
			working: r.endedAt.IsZero(), retryable: r.retryable, source: r.source,
		}
	}
	var out []installRunView
	if installBar.visible {
		out = append(out, view(&installBar.installRun))
	}
	for i := range installBar.parallel {
		out = append(out, view(&installBar.parallel[i]))
	}
	return out
}

// installBarAnyVisible reports whether the card shows any run: it needs every
// frame then (dirtyframe.go).
func installBarAnyVisible() bool {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	installBarPruneLocked(time.Now())
	return installBar.visible || len(installBar.parallel) > 0
}

// installBarRunFraction is how far the run for tool on the card is, primary
// or parallel; ok is false when no run of that name shows a size. A store
// draws it on the game's own card, once per row and frame, so it reads the
// runs in place.
func installBarRunFraction(tool string) (float64, bool) {
	installBar.mu.Lock()
	defer installBar.mu.Unlock()
	frac := func(r *installRun) (float64, bool) {
		if !r.visible || r.tool != tool || r.total <= 0 {
			return 0, false
		}
		return math.Min(float64(r.done)/float64(r.total), 1), true
	}
	if f, ok := frac(&installBar.installRun); ok {
		return f, true
	}
	for i := range installBar.parallel {
		if f, ok := frac(&installBar.parallel[i]); ok {
			return f, true
		}
	}
	return 0, false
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
	if c, ok := libraryConsoleAccentOverride(); ok &&
		math.Abs(colorLuma(c)-colorLuma(panel)) >= 55 {
		return c
	}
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

// installCardDrawnH is the height of the card the last frame drew, 0 when it
// drew none: the activity strip parks below a card that reaches its column.
// Main thread.
var installCardDrawnH int32

// installRunTitle is a run's title on the card: its label, or the default
// wording for its phase.
func installRunTitle(v installRunView) string {
	if v.label != "" {
		return v.label
	}
	switch v.phase {
	case installPhaseDone:
		return v.tool + " installed"
	case installPhaseError:
		return "Could not install " + v.tool
	}
	return "Installing " + v.tool
}

// installRunRowHeight is the height one run takes on the card.
func installRunRowHeight(titleFont, font *ttf.Font) int32 {
	titleH, smallH := int32(titleFont.Height()), int32(font.Height())
	if titleH <= 0 {
		titleH = 22
	}
	if smallH <= 0 {
		smallH = 16
	}
	return titleH + 16 + 8 + 10 + smallH
}

// renderInstallBar draws the installer banner at top-center: one card with a
// row for each run on it. It renders nothing when no install is running and
// clears finished state by itself.
func renderInstallBar(renderer *sdl.Renderer, config *Config) {
	installCardDrawnH = 0
	if renderer == nil {
		return
	}
	runs := installBarRuns()
	if len(runs) == 0 {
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

	// Ease-out slide-in from above, timed by the newest run. The card is drawn
	// fully opaque: the text cache is keyed by colour, so per-frame alpha ramps
	// would churn it, and a 140ms slide reads as a deliberate entrance on its
	// own.
	newest := runs[0].age
	for _, r := range runs[1:] {
		newest = min(newest, r.age)
	}
	slide := int32(0)
	if len(runs) == 1 && newest < 240*time.Millisecond {
		t := float64(newest) / float64(240*time.Millisecond)
		ease := 1 - (1-t)*(1-t)
		slide = int32(16 * (1 - ease))
	}

	const (
		cardW  = int32(560)
		padX   = int32(20)
		padY   = int32(18)
		rowGap = int32(14)
	)
	shown := runs
	more := 0
	if len(runs) > installBarCardRowsMax {
		shown, more = runs[:installBarCardRowsMax], len(runs)-installBarCardRowsMax
	}
	rowH := installRunRowHeight(titleFont, font)
	smallH := int32(font.Height())
	if smallH <= 0 {
		smallH = 16
	}
	cardH := padY*2 + int32(len(shown))*rowH + int32(len(shown)-1)*rowGap
	if more > 0 {
		cardH += rowGap/2 + smallH
	}

	x := (screenWidth - cardW) / 2
	barH := int32(HomeTopBarH)
	if screenHeight < 600 {
		barH = HomeTopBarHSmall
	}
	// Top-center, just below the status bar — a banner rather than a dialog, so
	// it never collides with the bottom-right toast stack or the footer hints.
	y := barH + 14 - slide
	installCardDrawnH = cardH

	renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	// Soft drop shadow, then the panel, then a hairline border and accent
	// underline so the banner reads as a raised surface over the scene.
	fillRoundedRect(renderer, x+2, y+4, cardW, cardH, 16, ShadowFill(70))
	fillRoundedRect(renderer, x, y, cardW, cardH, 16, ColorPanelRaised)
	strokeRoundedRect(renderer, x, y, cardW, cardH, 16, 1, ColorBorderDefault)
	highlight := installHighlight()
	renderer.SetDrawColor(highlight.R, highlight.G, highlight.B, 90)
	renderer.FillRect(&sdl.Rect{X: x + 16, Y: y + cardH - 2, W: cardW - 32, H: 1})

	rowY := y + padY
	for i, run := range shown {
		if i > 0 {
			// A hairline between two runs, so each reads as its own download.
			renderer.SetDrawColor(ColorBorderDefault.R, ColorBorderDefault.G, ColorBorderDefault.B, 160)
			renderer.FillRect(&sdl.Rect{X: x + padX, Y: rowY - rowGap/2, W: cardW - 2*padX, H: 1})
		}
		drawInstallRunRow(renderer, config, titleFont, font, run, x+padX, rowY, cardW-2*padX, len(runs) > 1)
		rowY += rowH + rowGap
	}
	if more > 0 {
		line := fmt.Sprintf("%d more running — see the strip on the right", more)
		renderText(renderer, config, font, ellipsize(font, line, cardW-2*padX), ColorTextTertiary(),
			x+padX, rowY-rowGap/2)
	}
}

// drawInstallRunRow draws one run at (x, y) in a row w wide: the glyph tile,
// the title with the phase or speed opposite, the progress pill and the
// detail with the percent. several says the card lists more than one run:
// the tile then shows the run's percent, so two downloads can be told apart
// at a glance.
func drawInstallRunRow(renderer *sdl.Renderer, config *Config, titleFont, font *ttf.Font, v installRunView, x, y, w int32, several bool) {
	const (
		tile   = int32(42)
		gap    = int32(14)
		barMin = int32(8)
	)
	titleH, smallH := int32(titleFont.Height()), int32(font.Height())
	if titleH <= 0 {
		titleH = 22
	}
	if smallH <= 0 {
		smallH = 16
	}
	barY := titleH + 16
	detailY := barY + barMin + 10
	highlight := installHighlight()

	// Accent glyph tile: download arrow while working, check when done. The
	// glyph colour is derived from the tile so it stays readable whichever
	// accent the active theme supplies.
	tileColor := highlight
	glyph := "↓"
	switch v.phase {
	case installPhaseDone:
		glyph = "✓"
		tileColor = ColorToastSuccess
	case installPhaseError:
		glyph = "!"
		tileColor = ColorToastError
	}
	frac := 0.0
	shimmer := true
	switch {
	case v.phase == installPhaseDone:
		frac, shimmer = 1.0, false
	case v.phase == installPhaseError:
		frac, shimmer = 0.0, false
	case v.total > 0:
		frac = math.Min(float64(v.done)/float64(v.total), 1)
		shimmer = false
	}
	fillRoundedRect(renderer, x, y, tile, tile, 12, tileColor)
	tileFont := titleFont
	if several && v.working && v.total > 0 {
		// Two downloads at once: each tile says how far its own is.
		glyph = fmt.Sprintf("%d%%", int(frac*100))
		if f := FontForRole(config, TypeCaption); f != nil {
			tileFont = f
		}
	}
	if gw, gh, _ := measureUIText(tileFont, glyph); gw > 0 && gh > 0 {
		renderText(renderer, config, tileFont, glyph, contrastText(tileColor),
			x+(tile-int32(gw))/2, y+(tile-int32(gh))/2)
	}

	// Title row: "Installing ffmpeg" + phase/target on the right. A labelled
	// run (a core update run) names the operation instead; its outcome is the
	// glyph and the phase tint, which is the same reading an install gets.
	textX := x + tile + gap
	title := installRunTitle(v)
	status := v.phase
	if v.speed > 0 && v.phase == installPhaseDownload {
		status = formatInstallSpeed(v.speed)
	}
	if v.phase == installPhaseError && v.retryable {
		status = hintLine(FooterHint{"A", "Retry"})
	}
	rowRight := x + w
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
		renderText(renderer, config, titleFont, ellipsize(titleFont, title, titleW), ColorTextPrimary(), textX, y)
	}
	if statusW > 0 {
		renderText(renderer, config, font, status, installPhaseTint(v.phase),
			rowRight-statusW, y+(titleH-smallH)/2+1)
	}

	// Progress pill with a bright travelling tip.
	barX := textX
	barW := rowRight - textX
	fillRoundedRect(renderer, barX, y+barY, barW, barMin, barMin/2, ColorTrack)
	fillColor := highlight
	if v.phase == installPhaseDone {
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
		shift := int32(float64(barW+span) * (float64(v.age%period) / float64(period)))
		sc := highlight
		sc.A = 150
		renderWithClip(renderer, barX, y+barY, barW, barMin, func(r *sdl.Renderer) {
			fillRoundedRect(r, barX+2+shift-span, y+barY+2, span, barMin-4, (barMin-4)/2, sc)
		})
	}

	// Detail row: bytes (or message) on the left, percent on the right.
	detail := v.detail
	if detail == "" {
		switch v.phase {
		case installPhaseDownload:
			// With or without a Content-Length, say what is known: bytes
			// received and for how long the run has been going.
			detail = "Received " + formatInstallBytes(v.done) + " · " + formatElapsed(v.age)
		case installPhaseDone:
			detail = "Ready"
		default:
			detail = "Preparing package"
		}
	}
	detailW := rowRight - textX
	pct := ""
	switch v.phase {
	case installPhaseDone:
		pct = "100%"
	case installPhaseError:
	default:
		if v.total > 0 {
			pct = formatInstallPercent(v.done, v.total, int64(frac*100+0.5))
		}
	}
	if pct != "" {
		pw, _, _ := measureUIText(titleFont, pct)
		pctW := int32(pw)
		detailW -= pctW + 12
		renderText(renderer, config, titleFont, pct, highlight, rowRight-pctW, y+detailY-4)
	}
	if detailW > 0 {
		renderText(renderer, config, font, ellipsize(font, detail, detailW), ColorTextSecondary(), textX, y+detailY)
	}
}
