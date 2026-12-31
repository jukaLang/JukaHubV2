package main

// downloads.go — offline music downloads for the audio player.
//
// JukaHub streams YouTube, which needs the network the whole time. This file is
// the other half: a small, deliberate queue that saves audio onto the SD card so
// the audio player keeps working on a train, on a plane, or with Wi-Fi off.
//
// Up to downloadMaxWorkers tracks download at once. The device has 1 GB of
// shared RAM and a standalone yt-dlp is a heavy child, so the pool is small:
// two files share the wait without starving the UI. Pausing cancels every
// yt-dlp in flight; each row goes back to the queue and keeps its partial file
// so resuming continues instead of starting over.
//
// Everything a test needs is a plain function of plain values: the queue walk,
// the progress parser, the storage split and the file naming. Only the runner
// touches the network, and it is swappable.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// downloadQueueLimit is how many finished tracks the panel keeps. The files stay
// on the card; only the rows are forgotten, so a week of listening cannot turn
// the list into a second file manager.
const downloadQueueLimit = 20

// downloadMaxWorkers is how many files the queue fetches at once. Two is
// deliberate: a handheld's Wi-Fi and SD card are both slow, and one more
// transfer rarely helps, but a small batch (an album) no longer waits for
// each file to finish before the next starts.
const downloadMaxWorkers = 2

// downloadStatus is one row's lifecycle. Queued covers both "waiting" and
// "paused" because the queue is the same list either way.
type downloadStatus int

const (
	downloadQueued downloadStatus = iota
	downloadActive
	downloadDone
	downloadFailed
)

// downloadKind is what a row saves. Audio is the long-standing m4a path; video
// is an MP4 merged by the bundled ffmpeg so the embedded player can decode it.
// The zero value is audio, so rows written before the split stay valid.
type downloadKind int

const (
	downloadKindAudio downloadKind = iota
	downloadKindVideo
	// downloadKindFile is a browser save. It uses the same row shape in the
	// Downloads panel, but its transfer is the browser's own HTTP save
	// (browser_download.go), not a yt-dlp job in this queue.
	downloadKindFile
)

// label is what the panel and the toasts call the row.
func (k downloadKind) label() string {
	switch k {
	case downloadKindVideo:
		return "Video"
	case downloadKindFile:
		return "File"
	}
	return "Audio"
}

// downloadItem is one track or video the user asked to keep. Fields are only
// written under downloads.mu; the panel reads copies (see downloadsSnapshot).
type downloadItem struct {
	ID     int64
	URL    string
	Kind   downloadKind
	Title  string // empty until yt-dlp reports the real title
	Source string // uploader / channel, may stay empty
	Status downloadStatus
	// Paused holds one row back while the rest of the queue keeps working
	// (the panel's Cancel on a running row, A on a paused one). It is the
	// row's own pause; downloads.paused stops every row at once.
	Paused bool
	// Priority marks a queued row as high priority: it jumps ahead of the
	// other waiting rows when the worker picks the next transfer. It only
	// affects queued rows; a running transfer finishes first.
	Priority bool

	Done  int64   // bytes written so far
	Total int64   // bytes expected, 0 while unknown
	Speed float64 // bytes per second, 0 when unknown

	Err  string // failure detail for a failed row
	Path string // file on the card once the row is done
	// Dest is where a file was filed when it is not Downloads ("Roms/GBA").
	Dest string

	// libraryID is set on a row made from the Downloads library rather than
	// the queue: a file saved in an earlier run. A plays it, X removes it.
	libraryID string

	added    time.Time
	finished time.Time

	// subLang is the subtitle language a video row saves beside its file,
	// read from Settings when the row was queued (videosubs.go).
	subLang string
	// ytExtra is the user's extra yt-dlp arguments (the cookies file), read
	// when the row was queued, on the thread that owns the config: the worker
	// passes it to the transfer and to the subtitle step instead of reading
	// the custom map while Settings may be writing it. (The helper's path is
	// still looked up from the config on the worker, as every helper run in
	// the app does.)
	ytExtra []string
	// height is a video row's picture ceiling (the playback quality), read
	// when it was queued for the same reason; 0 for a track.
	height int
	// partBase, partDone and partTotal follow yt-dlp's parts: a video comes
	// as a picture stream and a sound stream, each counted from 0, and the
	// row adds the finished ones (partBase) to the one under way instead of
	// jumping back to 0% (downloadsApplyProgress).
	partBase, partDone, partTotal int64
}

// displayTitle is what a row shows before metadata arrives.
func (it downloadItem) displayTitle() string {
	if title := strings.TrimSpace(it.Title); title != "" {
		return title
	}
	if it.Kind == downloadKindFile {
		if u, err := url.Parse(it.URL); err == nil && u.Host != "" {
			return u.Host
		}
		return "File"
	}
	if it.Status == downloadActive || it.Status == downloadQueued {
		return "Resolving link…"
	}
	// A failed row can fail before any title arrived, so name the host instead
	// of leaving the row anonymous.
	if u, err := url.Parse(it.URL); err == nil && u.Host != "" {
		return u.Host
	}
	return "Track"
}

// percent is the row's progress as 0..1. A row with no Content-Length reports 0
// so the UI draws an indeterminate bar instead of a fake one.
func (it downloadItem) percent() float64 {
	if it.Status == downloadDone {
		return 1
	}
	if it.Total <= 0 || it.Done <= 0 {
		return 0
	}
	p := float64(it.Done) / float64(it.Total)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

// downloadJob is everything the runner needs, copied out of the item so the
// runner never reaches into the queue.
type downloadJob struct {
	ID   int64
	URL  string
	Kind downloadKind
	Dir  string
	// Extra is the row's yt-dlp extra arguments as read when it was queued;
	// nil reads them from the config instead (a job made without a row).
	Extra []string
	// Height is a video's picture ceiling as read when it was queued; 0
	// reads it from the config instead.
	Height int
}

// downloadResult is what a finished job hands back.
type downloadResult struct {
	Path   string
	Title  string
	Source string
}

// downloadProgress is one progress callback. Title/Source arrive once, before
// the transfer starts; the counters arrive repeatedly.
type downloadProgress struct {
	Title   string
	Source  string
	Percent float64
	Done    int64
	Total   int64
	Speed   float64
}

// downloadRunner performs one job. Tests swap it so the queue can be exercised
// without a network, a binary or a card.
var downloadRunner = runQueuedDownload

// Device limits. The handheld writes to a shared SD card over a slow bus, so a
// transfer that goes quiet is far more common than one that fails outright:
// yt-dlp can sit on a stalled socket indefinitely with no error to report.
const (
	// downloadStallTimeout is how long a job may produce no output at all
	// before it is cancelled with an explanation. Normal yt-dlp runs print a
	// progress line every second or two even at 20 KB/s.
	downloadStallTimeout = 60 * time.Second
	// downloadStallCheck is the watchdog's tick.
	downloadStallCheck = 5 * time.Second
	// downloadsMinFreeBytes is the space a download may start with. Small
	// enough to allow an ordinary track on a nearly full card, large enough
	// that the row fails at the start instead of at 99%.
	downloadsMinFreeBytes = 64 << 20
	// downloadProgressInterval coalesces progress callbacks: yt-dlp can print
	// several lines a second, and re-rendering the queue that often costs more
	// on the device than the numbers are worth.
	downloadProgressInterval = 150 * time.Millisecond
)

// downloadsRequireSpace refuses a job before it starts when the card cannot
// hold a download. free is injected so the check is testable, and a platform
// that cannot report free space (Windows) does not block the job.
func downloadsRequireSpace(dir string, free func(string) (int64, error)) error {
	available, err := free(dir)
	if err != nil || available <= 0 {
		return nil
	}
	if available < downloadsMinFreeBytes {
		return fmt.Errorf("not enough space on the card: %s free, a download needs at least %s",
			formatBytes(uint64(available)), formatBytes(downloadsMinFreeBytes))
	}
	return nil
}

// downloadsCleanStaging removes a finished job's staging folder. A failed or
// paused job keeps it, which is what lets Resume continue with --continue
// instead of starting the whole track again on the device's slow card.
func downloadsCleanStaging(partDir string, err error) {
	if err != nil || strings.TrimSpace(partDir) == "" {
		return
	}
	os.RemoveAll(partDir)
}

// downloadMinimumBytes is the size below which a "finished" file is almost
// certainly an error page or an empty container rather than media. Video is
// larger because a merged MP4 has an index and an audio track.
func downloadMinimumBytes(kind downloadKind) int64 {
	if kind == downloadKindVideo {
		return 64 << 10
	}
	return 16 << 10
}

// downloadsValidateSavedFile rejects the tiny files the download row used to
// report as saved. The file is removed again so the queue does not keep a row
// that cannot play.
func downloadsValidateSavedFile(path string, kind downloadKind) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("the saved file disappeared: %w", err)
	}
	if info.Size() < downloadMinimumBytes(kind) {
		os.Remove(path)
		return fmt.Errorf("the source returned only %s — that is not playable media", formatBytes(uint64(info.Size())))
	}
	return nil
}

// downloadQueue is the whole queue. Every field is read and written under mu.
type downloadQueue struct {
	mu     sync.Mutex
	items  []*downloadItem
	nextID int64
	paused bool
	// workers counts the live workers, not a single running flag: up to
	// downloadMaxWorkers queued files are fetched at once. cancels is per
	// job, so removing or pausing one row never stops a different transfer.
	workers       int
	cancels       map[int64]context.CancelFunc
	sidecarCancel context.CancelFunc
	// sidecars are the saved videos whose subtitles are still to be fetched
	// (downloadsSaveSubtitles). They wait until no transfer is queued, so a
	// download never waits behind a subtitle fetch; sidecarID is the row
	// whose subtitles are being fetched now, 0 while none is, and cancel is
	// that step's then. sidecarPath is that row's file, so a library delete
	// can stop the step even after the row was trimmed from the list, and
	// sidecarDropped says a removal stopped it: the worker does not put it back.
	sidecars       []downloadItem
	sidecarID      int64
	sidecarPath    string
	sidecarDropped bool
}

// The answers a second press on a save gets, wherever it was pressed: the
// player sheet, Media or the results list.
const (
	dlAlreadySavedNotice  = "Already in your downloads"
	dlAlreadyQueuedNotice = "Already downloading — it will be in Media → Downloads"
)

// errDownloadAlreadyQueued refuses a row for a page that is already waiting or
// downloading as the same kind: a second press would save the file twice.
var errDownloadAlreadyQueued = errors.New("already downloading — it will be in Media → Downloads")

var downloads downloadQueue

// ── Locations ────────────────────────────────────────────────────────────────

// downloadsRootOverride redirects the download folder for tests, so a queue
// test never touches the real card.
var downloadsRootOverride string

// downloadsRoot is the app-owned folder for saved media. It lives next to the
// config instead of in /tmp: on the handheld that is the SD card, and the app
// owns the folder so removing a row can never reach the user's own music.
func downloadsRoot() string {
	if dir := strings.TrimSpace(downloadsRootOverride); dir != "" {
		return dir
	}
	if dir, err := P().DataDir(); err == nil && strings.TrimSpace(dir) != "" {
		return filepath.Join(dir, "downloads")
	}
	return "downloads"
}

// downloadsMusicDir is the one folder every saved track lands in, so the audio
// player can play the whole queue as a playlist.
func downloadsMusicDir() string { return filepath.Join(downloadsRoot(), "music") }

// downloadsVideoDir is the matching folder for saved videos. Keeping the two
// apart matters: the audio player treats "music" as a playlist, and a video
// beside the tracks would show up there as an unplayable row.
func downloadsVideoDir() string { return filepath.Join(downloadsRoot(), "video") }

// downloadsDirForKind picks the folder a row lands in.
func downloadsDirForKind(k downloadKind) string {
	if k == downloadKindVideo {
		return downloadsVideoDir()
	}
	return downloadsMusicDir()
}

// downloadsStagingSweep clears orphaned staging folders once per launch, just
// before the first job is queued (see downloadEnqueueKind).
var downloadsStagingSweep sync.Once

func downloadsPartDir(id int64) string {
	return filepath.Join(downloadsRoot(), ".partial", strconv.FormatInt(id, 10))
}

// ── Queue ────────────────────────────────────────────────────────────────────

// validateDownloadURL accepts only a plain http(s) link. The URL is pasted into
// a yt-dlp argument, so whitespace, control bytes and other schemes are refused
// rather than escaped.
func validateDownloadURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("paste a link first")
	}
	if len(raw) > 2000 {
		return errors.New("that link is too long")
	}
	if strings.IndexFunc(raw, func(r rune) bool { return r < 0x21 || r == 0x7f }) >= 0 {
		return errors.New("that link has spaces or control characters")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("that is not a valid link")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("only http(s) links can be downloaded")
	}
	if u.Host == "" {
		return errors.New("that link has no address")
	}
	return nil
}

// downloadEnqueue adds an audio link to the queue and starts the worker. It is
// the path the Downloads panel's "Add a link" row uses.
func downloadEnqueue(raw string) (downloadItem, error) {
	return downloadEnqueueKind(raw, downloadKindAudio)
}

// downloadEnqueueKind adds a link to the queue with the row's media kind and
// starts the worker.
func downloadEnqueueKind(raw string, kind downloadKind) (downloadItem, error) {
	clean := strings.TrimSpace(raw)
	if err := validateDownloadURL(clean); err != nil {
		return downloadItem{}, err
	}
	// Staging folders are named by job id, and ids restart with every launch
	// while the queue itself is not kept. A folder a failed or paused job left
	// behind was taken over by the next launch's job with the same id: that
	// job adopted the old file under its own title, then deleted the folder
	// holding its real download. Before a launch's first job nothing in
	// .partial belongs to a live job, so it is cleared then.
	downloadsStagingSweep.Do(func() {
		_ = os.RemoveAll(filepath.Join(downloadsRoot(), ".partial"))
	})
	// A video comes with its subtitles when it has any. The language and the
	// user's extra yt-dlp arguments are read here, on the thread that owns
	// the config (every caller is a press on the render thread); the worker
	// only ever uses these copies. The arguments are kept as a non-nil slice,
	// so "no extra arguments" is not mistaken for "not read yet".
	subLang, height := "", 0
	if kind == downloadKindVideo {
		subLang, _ = subtitleLanguage(appConfig)
		height = effectivePlaybackMaxHeight(appConfig, clean)
	}
	extra := append([]string{}, ytDlpExtraArgsSlice(appConfig)...)
	downloads.mu.Lock()
	if downloads.hasLocked(clean, kind) {
		downloads.mu.Unlock()
		return downloadItem{}, errDownloadAlreadyQueued
	}
	downloads.nextID++
	it := &downloadItem{ID: downloads.nextID, URL: clean, Kind: kind, Status: downloadQueued, added: time.Now(),
		subLang: subLang, ytExtra: extra, height: height}
	downloads.items = append(downloads.items, it)
	downloads.trimLocked()
	snapshot := *it
	yield := downloads.yieldSidecarLocked()
	downloads.mu.Unlock()
	if yield != nil {
		yield()
	}
	downloadsKick()
	return snapshot, nil
}

// downloadsHas reports a row for the page that is still waiting or downloading
// as the same kind. A YouTube video's watch?v=, youtu.be/ and shorts/ links
// count as one page (dlLibraryKey).
func downloadsHas(raw string, kind downloadKind) bool {
	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	return downloads.hasLocked(raw, kind)
}

func (d *downloadQueue) hasLocked(raw string, kind downloadKind) bool {
	key := dlLibraryKey(raw)
	if key == "" {
		return false
	}
	for _, it := range d.items {
		if it.Kind == kind && (it.Status == downloadQueued || it.Status == downloadActive) && dlLibraryKey(it.URL) == key {
			return true
		}
	}
	return false
}

// yieldSidecarLocked returns the cancel of a running subtitle step, so a row
// that was just queued (or retried) starts at once instead of waiting for it;
// the worker puts the step back and runs it when the queue is idle again.
// nil while no subtitle step runs.
func (d *downloadQueue) yieldSidecarLocked() context.CancelFunc {
	if d.sidecarID == 0 {
		return nil
	}
	return d.sidecarCancel
}

// dropSidecarLocked forgets the waiting subtitle step of a row that is gone.
func (d *downloadQueue) dropSidecarLocked(id int64) {
	kept := d.sidecars[:0]
	for _, s := range d.sidecars {
		if s.ID != id {
			kept = append(kept, s)
		}
	}
	d.sidecars = kept
}

// downloadsSnapshot copies the queue for the render thread, newest section
// first: active, queued, failed, then saved with the most recent on top.
func downloadsSnapshot() []downloadItem {
	downloads.mu.Lock()
	items := make([]downloadItem, 0, len(downloads.items))
	for _, it := range downloads.items {
		items = append(items, *it)
	}
	downloads.mu.Unlock()
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := downloadSortRank(items[i].Status), downloadSortRank(items[j].Status)
		if ri != rj {
			return ri < rj
		}
		// High-priority queued rows come first within the queued section.
		if items[i].Status == downloadQueued && items[i].Priority != items[j].Priority {
			return items[i].Priority
		}
		if items[i].Status == downloadDone && !items[i].finished.Equal(items[j].finished) {
			return items[i].finished.After(items[j].finished)
		}
		return items[i].ID < items[j].ID
	})
	return items
}

// downloadMergeLibrary adds the saved files of the Downloads library to the
// transfer list. The queue forgets its rows when the app exits, while the
// files stay on the card; without this merge the Downloads panel's Saved tab
// was empty after every restart even though Media → Downloads still had them. A
// queue row for the same file wins, so one file is never listed twice.
func downloadMergeLibrary(items []downloadItem, lib []dlLibraryEntry) []downloadItem {
	if len(lib) == 0 {
		return items
	}
	have := make(map[string]bool, len(items))
	for _, it := range items {
		if strings.TrimSpace(it.Path) != "" {
			have[dlPathKey(it.Path)] = true
		}
	}
	out := append([]downloadItem(nil), items...)
	for _, e := range lib {
		path := strings.TrimSpace(e.Path)
		if path == "" || have[dlPathKey(path)] {
			continue
		}
		have[dlPathKey(path)] = true
		kind := downloadKindAudio
		if e.Video {
			kind = downloadKindVideo
		}
		out = append(out, downloadItem{
			URL:       strings.TrimSpace(e.Source),
			Kind:      kind,
			Title:     dlFirstNonEmpty(e.Title, dlTitleFromFile(path)),
			Source:    e.Channel,
			Status:    downloadDone,
			Done:      e.Size,
			Total:     e.Size,
			Path:      path,
			added:     e.Added,
			finished:  e.Added,
			libraryID: e.ID,
		})
	}
	return out
}

// downloadSortRank orders the sections the way the panel lists them.
func downloadSortRank(s downloadStatus) int {
	switch s {
	case downloadActive:
		return 0
	case downloadQueued:
		return 1
	case downloadFailed:
		return 2
	}
	return 3
}

// downloadCounts is the header summary: how many rows are in each section.
func downloadCounts(items []downloadItem) (active, queued, failed, done int) {
	for _, it := range items {
		switch it.Status {
		case downloadActive:
			active++
		case downloadQueued:
			queued++
		case downloadFailed:
			failed++
		case downloadDone:
			done++
		}
	}
	return
}

// downloadsPaused reports whether the user paused the whole queue.
func downloadsPaused() bool {
	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	return downloads.paused
}

// downloadSetPaused pauses or resumes the queue. Pausing cancels the running
// yt-dlp; its row goes back to queued and keeps its partial file.
func downloadSetPaused(paused bool) {
	downloads.mu.Lock()
	downloads.paused = paused
	var cancels []context.CancelFunc
	if paused {
		for _, cancel := range downloads.cancels {
			cancels = append(cancels, cancel)
		}
		if downloads.sidecarCancel != nil {
			cancels = append(cancels, downloads.sidecarCancel)
		}
	}
	downloads.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if !paused {
		downloadsKick()
	}
}

// downloadSetPriority marks a queued row as high priority (or clears it). Only
// queued rows can be prioritised; running, failed or saved rows are left alone.
// It returns false when the row cannot be found or is not queued. A change
// kicks the worker so a newly prioritised row starts at once.
func downloadSetPriority(id int64, priority bool) bool {
	downloads.mu.Lock()
	it := downloads.findLocked(id)
	if it == nil || it.Status != downloadQueued || it.Paused {
		downloads.mu.Unlock()
		return false
	}
	if it.Priority == priority {
		downloads.mu.Unlock()
		return false
	}
	it.Priority = priority
	downloads.mu.Unlock()
	downloadsKick()
	return true
}

// downloadPauseRow holds one row back (paused) or lets it go again. Pausing a
// running row cancels its transfer: the worker puts the row back in the queue
// and its partial file stays, so a later start continues where it stopped.
// The other rows are not touched. False when the row cannot be paused or was
// already in that state.
func downloadPauseRow(id int64, paused bool) bool {
	downloads.mu.Lock()
	it := downloads.findLocked(id)
	if it == nil || (it.Status != downloadQueued && it.Status != downloadActive) || it.Paused == paused {
		downloads.mu.Unlock()
		return false
	}
	it.Paused = paused
	var cancel context.CancelFunc
	if paused && it.Status == downloadActive {
		cancel = downloads.cancels[id]
	}
	downloads.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if !paused {
		downloadsKick()
	}
	return true
}

// downloadRequeueLocked puts a row back in the queue with no message and no
// numbers from its last attempt. The caller holds downloads.mu. Restart and
// retry both start here, so the two cannot reset a row differently.
func downloadRequeueLocked(it *downloadItem) {
	it.Status = downloadQueued
	it.Paused = false
	it.Err = ""
	it.Done, it.Total, it.Speed = 0, 0, 0
	it.partBase, it.partDone, it.partTotal = 0, 0, 0
}

// downloadRestartRow starts a row again from the beginning of its work. A
// running row is cancelled — its partial file stays, and yt-dlp continues it —
// and a failed or finished-with-error row drops its message and its old
// numbers. It is the panel's answer to a row that looks stuck.
func downloadRestartRow(id int64) bool {
	downloads.mu.Lock()
	it := downloads.findLocked(id)
	if it == nil {
		downloads.mu.Unlock()
		return false
	}
	it.Paused = false
	switch it.Status {
	case downloadActive:
		cancel := downloads.cancels[id]
		downloads.mu.Unlock()
		if cancel == nil {
			return false
		}
		// The worker reads the cancel as a pause, puts the row back in the
		// queue, and picks it up again: this row is not paused.
		cancel()
		downloadsKick()
		return true
	case downloadQueued, downloadFailed:
		downloadRequeueLocked(it)
		downloads.mu.Unlock()
		downloadsKick()
		return true
	}
	downloads.mu.Unlock()
	return false
}

// downloadRetry puts a failed row back at the end of the queue.
func downloadRetry(id int64) bool {
	downloads.mu.Lock()
	it := downloads.findLocked(id)
	if it == nil || it.Status != downloadFailed {
		downloads.mu.Unlock()
		return false
	}
	// The page may have been queued again since this row failed: a retry must
	// not fetch it a second time (this row, still failed, does not count).
	if downloads.hasLocked(it.URL, it.Kind) {
		downloads.mu.Unlock()
		return false
	}
	downloadRequeueLocked(it)
	yield := downloads.yieldSidecarLocked()
	downloads.mu.Unlock()
	if yield != nil {
		yield()
	}
	downloadsKick()
	return true
}

// downloadRetryAllFailed retries every failed row with one call: media rows go
// back through downloadRetry and browser saves through browserDownloadRetry. It
// returns how many rows it restarted. A failed row whose page is already
// waiting again is skipped, as a single retry skips it.
func downloadRetryAllFailed() int {
	n := 0
	for _, it := range downloadsSnapshot() {
		if it.Status == downloadFailed && downloadRetry(it.ID) {
			n++
		}
	}
	for _, it := range browserDownloadsSnapshot() {
		if it.Status == downloadFailed && browserDownloadRetry(it.ID) {
			n++
		}
	}
	return n
}

// downloadRemove drops a row, cancels it when it is the running one (its
// transfer, or the subtitle step of a video that just landed), and deletes the
// saved file. Only files inside the app's own download folder are ever
// deleted: a row always ends up there, but a renamed or moved download must
// not turn X into an arbitrary file delete.
func downloadRemove(id int64) bool {
	downloads.mu.Lock()
	idx := -1
	for i, it := range downloads.items {
		if it.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		downloads.mu.Unlock()
		return false
	}
	it := downloads.items[idx]
	cancel := downloadsCancelForLocked(id)
	active := it.Status == downloadActive || it.ID == downloads.sidecarID
	if it.ID == downloads.sidecarID {
		downloads.sidecarDropped = true
	}
	path := it.Path
	downloads.items = append(downloads.items[:idx], downloads.items[idx+1:]...)
	downloads.dropSidecarLocked(id)
	downloads.mu.Unlock()

	if active && cancel != nil {
		cancel()
	}
	os.RemoveAll(downloadsPartDir(id))
	// Both saved folders live under the app's own root; nothing outside it is
	// ever deleted. A video's subtitle files go with it.
	if path != "" && isPathWithin(path, downloadsRoot()) {
		if err := os.Remove(path); err == nil || os.IsNotExist(err) {
			removeSubtitleSidecars(path)
			// The library filed this file when it landed. X must drop that
			// row too, or the next redraw puts it back with no file.
			dlLibraryForgetPath(path)
		}
	}
	return true
}

// dlCancelTransfer is Media's cancel. It removes a row that has not finished
// (stopping it when it is the running one) and reports done for a row that
// finished meanwhile, which it leaves alone: the details sheet that asked can
// be older than the transfer, and a cancel must never delete the file that
// just landed in the library. The status check and the removal happen under
// one lock, so the worker cannot finish the row in between.
func dlCancelTransfer(id int64) (removed, done bool) {
	downloads.mu.Lock()
	idx := -1
	for i, it := range downloads.items {
		if it.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		downloads.mu.Unlock()
		return false, false
	}
	it := downloads.items[idx]
	if it.Status == downloadDone {
		downloads.mu.Unlock()
		return false, true
	}
	cancel := downloadsCancelForLocked(id)
	active := it.Status == downloadActive
	downloads.items = append(downloads.items[:idx], downloads.items[idx+1:]...)
	downloads.mu.Unlock()

	if active && cancel != nil {
		cancel()
	}
	// Nothing was saved yet: the staging folder is all there is to clean.
	os.RemoveAll(downloadsPartDir(id))
	return true, false
}

// dlForgetQueuePath drops the saved rows that point at a file the Downloads
// library just deleted, so the queue panel cannot offer to play it, and stops
// the subtitle step of such a row (running or waiting): its video is gone.
func dlForgetQueuePath(path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	key := dlPathKey(path)
	var stop context.CancelFunc
	downloads.mu.Lock()
	kept := downloads.items[:0]
	for _, it := range downloads.items {
		if it.Status == downloadDone && it.Path != "" && dlPathKey(it.Path) == key {
			downloads.dropSidecarLocked(it.ID)
			continue
		}
		kept = append(kept, it)
	}
	downloads.items = kept
	// The file's subtitle step goes too — waiting or running — even when its
	// row was already trimmed from the list.
	waiting := downloads.sidecars[:0]
	for _, s := range downloads.sidecars {
		if s.Path != "" && dlPathKey(s.Path) == key {
			continue
		}
		waiting = append(waiting, s)
	}
	downloads.sidecars = waiting
	if downloads.sidecarID != 0 && downloads.sidecarPath != "" && dlPathKey(downloads.sidecarPath) == key {
		stop = downloads.sidecarCancel
		downloads.sidecarDropped = true
	}
	downloads.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// downloadFocused returns one row's copy, for the UI's Play/Retry paths.
func downloadFocused(id int64) (downloadItem, bool) {
	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	if it := downloads.findLocked(id); it != nil {
		return *it, true
	}
	return downloadItem{}, false
}

func (d *downloadQueue) findLocked(id int64) *downloadItem {
	for _, it := range d.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// trimLocked keeps the list bounded: finished rows are dropped oldest-first, so
// the songs saved most recently are the ones still listed.
func (d *downloadQueue) trimLocked() {
	done := 0
	for _, it := range d.items {
		if it.Status == downloadDone {
			done++
		}
	}
	drop := done - downloadQueueLimit
	kept := d.items[:0]
	for _, it := range d.items {
		if it.Status == downloadDone && drop > 0 {
			drop--
			continue
		}
		kept = append(kept, it)
	}
	d.items = kept
}

// downloadsCancelForLocked is the cancel for a job or its subtitle step.
// downloads.mu must be held.
func downloadsCancelForLocked(id int64) context.CancelFunc {
	if id != 0 && id == downloads.sidecarID {
		return downloads.sidecarCancel
	}
	return downloads.cancels[id]
}

// downloadsKick fills the worker pool up to downloadMaxWorkers. A paused
// queue starts none; each worker decrements the count on its way out.
func downloadsKick() {
	downloads.mu.Lock()
	if downloads.paused {
		downloads.mu.Unlock()
		return
	}
	want := downloadMaxWorkers - downloads.workers
	if want <= 0 {
		downloads.mu.Unlock()
		return
	}
	downloads.workers += want
	downloads.mu.Unlock()
	for i := 0; i < want; i++ {
		go downloadsWorker()
	}
}

func downloadsWorker() {
	defer func() {
		downloads.mu.Lock()
		downloads.workers--
		// Two idle workers can both see an empty queue and leave at the same
		// instant, stranding a subtitle step that was queued as the last video
		// landed. The last one out starts a single worker for those steps.
		restart := downloads.workers == 0 && !downloads.paused && len(downloads.sidecars) > 0
		if restart {
			downloads.workers = 1
		}
		downloads.mu.Unlock()
		if restart {
			go downloadsWorker()
		}
	}()
	for {
		downloads.mu.Lock()
		if downloads.paused {
			downloads.mu.Unlock()
			return
		}
		item := downloads.nextQueuedLocked()
		if item == nil {
			// The queue is dry. Only the last remaining worker runs subtitle
			// steps, one at a time, so a transfer never waits behind one.
			if downloads.workers > 1 {
				downloads.mu.Unlock()
				return
			}
			sub, ok := downloads.nextSidecarLocked()
			if !ok {
				downloads.mu.Unlock()
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), downloadSidecarTimeout)
			downloads.sidecarCancel = cancel
			downloads.sidecarID = sub.ID
			downloads.sidecarPath = sub.Path
			downloads.sidecarDropped = false
			downloads.mu.Unlock()
			err := downloadsSaveSubtitles(ctx, sub)
			downloads.mu.Lock()
			downloads.sidecarCancel = nil
			downloads.sidecarID = 0
			downloads.sidecarPath = ""
			// Cut short by a pause or by a row queued meanwhile — not by its
			// own deadline, and not by removing the row or deleting its file —
			// the step waits for the next idle moment again. A row trimmed
			// from the list (more than downloadQueueLimit saved) still wants
			// its subtitles while its file is there.
			if err != nil && errors.Is(ctx.Err(), context.Canceled) && !downloads.sidecarDropped &&
				(downloads.findLocked(sub.ID) != nil || regularFile(sub.Path)) {
				downloads.sidecars = append([]downloadItem{sub}, downloads.sidecars...)
			}
			downloads.sidecarDropped = false
			downloads.mu.Unlock()
			cancel()
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		if downloads.cancels == nil {
			downloads.cancels = map[int64]context.CancelFunc{}
		}
		downloads.cancels[item.ID] = cancel
		item.Status = downloadActive
		item.Err = ""
		item.Speed = 0
		// A resumed run counts its parts afresh: yt-dlp skips the ones it
		// finished and says so with no progress line.
		item.partBase, item.partDone, item.partTotal = 0, 0, 0
		job := downloadJob{
			ID:     item.ID,
			URL:    item.URL,
			Kind:   item.Kind,
			Dir:    downloadsDirForKind(item.Kind),
			Extra:  item.ytExtra,
			Height: item.height,
		}
		downloads.mu.Unlock()

		// Progress is coalesced: the queue redraws on a change, and yt-dlp can
		// print several lines a second that would cost more than they show.
		var lastProgress time.Time
		res, err := downloadRunner(ctx, job, func(p downloadProgress) {
			now := time.Now()
			complete := p.Total > 0 && p.Done >= p.Total
			if !lastProgress.IsZero() && !complete && now.Sub(lastProgress) < downloadProgressInterval {
				return
			}
			lastProgress = now
			downloadsApplyProgress(job.ID, p)
		})
		cancel()

		downloads.mu.Lock()
		delete(downloads.cancels, job.ID)
		cur := downloads.findLocked(job.ID)
		if cur == nil {
			// Removed while it ran: the runner cleaned its own staging folder.
			downloads.mu.Unlock()
			continue
		}
		justSaved, justFailed := false, false
		var saved downloadItem
		switch {
		case err != nil && (errors.Is(err, context.Canceled) || downloads.paused):
			// A pause is not a failure: the row waits for Resume.
			cur.Status = downloadQueued
			cur.Speed = 0
		case err != nil:
			cur.Status = downloadFailed
			cur.Speed = 0
			cur.Err = downloadFailureLine(err)
			justFailed = true
		default:
			cur.Status = downloadDone
			cur.Path = res.Path
			cur.Speed = 0
			cur.finished = time.Now()
			if cur.Total > 0 {
				cur.Done = cur.Total
			}
			if res.Title != "" {
				cur.Title = res.Title
			}
			if res.Source != "" {
				cur.Source = res.Source
			}
			justSaved = true
			saved = *cur
			// Its subtitles come once nothing else is queued.
			if cur.Kind == downloadKindVideo && downloadSidecarWanted(*cur) {
				downloads.sidecars = append(downloads.sidecars, *cur)
			}
		}
		title := cur.displayTitle()
		failLine, failID := cur.Err, cur.ID
		downloads.mu.Unlock()

		if justFailed {
			// Quietly in the bell, with a Retry (notifications_actions.go):
			// the Downloads screen shows the row too.
			notifPost(notifSpec{Message: "Download failed: " + title + " — " + failLine, Priority: notifWarning,
				Source: notifSrcDownloads, Key: "download-" + strconv.FormatInt(failID, 10),
				Action: notifAction{Label: "Retry", Kind: notifActDownloadRetry, Arg: strconv.FormatInt(failID, 10)}})
		}
		if justSaved {
			trophyEvent(tkDownload)
			if st, err := os.Stat(saved.Path); err == nil { // the file, not yt-dlp's estimate
				trophyEventN(tkDownloadMB, st.Size()>>20)
			}
			// The confirmation, kept in the bell with an Open.
			notifPost(notifSpec{Message: "Saved " + title, Priority: notifSuccess, Source: notifSrcDownloads,
				Key: "download-" + strconv.FormatInt(saved.ID, 10), Toast: true, Read: true,
				Action: notifAction{Label: "Open", Kind: notifActOpenFile, Arg: saved.Path}})
			noteAwayDownloadSaved(title)
			// The queue forgets its rows on exit; the library keeps the file
			// listed, with its artwork, for offline play (dl_library.go).
			dlLibraryNoteSaved(saved)
		}
	}
}

// downloadSidecarTimeout bounds the subtitle step after a video lands.
const downloadSidecarTimeout = 2 * time.Minute

// downloadSubtitleSaver is the subtitle step; tests swap it.
var downloadSubtitleSaver = subtitleSaveSidecar

// downloadSidecarsOn reports whether saved videos get the subtitle step. The
// queue's tests leave the library and the network alone (dlLibraryFilingOff);
// a test of the step itself swaps this.
var downloadSidecarsOn = func() bool { return !dlLibraryFilingOff.Load() }

// downloadSidecarWanted reports a saved video row whose subtitles should be
// fetched: a language to ask for and a file to put them beside.
func downloadSidecarWanted(it downloadItem) bool {
	return downloadSubtitleSaver != nil && downloadSidecarsOn() && it.subLang != "" && strings.TrimSpace(it.Path) != ""
}

// nextSidecarLocked takes the first waiting subtitle step whose row is still
// listed with the same file, or whose row was only trimmed from the list (more
// than downloadQueueLimit saved in one go) while its file is still on the card.
// A removal drops its step itself (dropSidecarLocked, dlForgetQueuePath), so a
// step found here without its row is a trimmed one.
func (d *downloadQueue) nextSidecarLocked() (downloadItem, bool) {
	for len(d.sidecars) > 0 {
		sub := d.sidecars[0]
		d.sidecars = d.sidecars[1:]
		cur := d.findLocked(sub.ID)
		if cur != nil && cur.Status == downloadDone && cur.Path == sub.Path {
			return sub, true
		}
		if cur == nil && regularFile(sub.Path) {
			return sub, true
		}
	}
	return downloadItem{}, false
}

// downloadsSaveSubtitles fetches a saved video's subtitles and saves them
// beside it (videosubs.go). The worker runs it when no transfer is queued —
// whatever happens here, the video is in the library already — under its own
// deadline; Pause, a row queued meanwhile and removing the row cancel ctx.
func downloadsSaveSubtitles(ctx context.Context, it downloadItem) error {
	if downloadSubtitleSaver == nil {
		return errors.New("no subtitle step")
	}
	r := subtitleRequest{config: appConfig, page: it.URL, lang: it.subLang, extra: it.ytExtra}
	path, err := downloadSubtitleSaver(ctx, r, it.Path)
	if err != nil {
		if ctx.Err() == nil {
			logDebug("downloads", "no subtitles saved beside %s: %v", filepath.Base(it.Path), err)
		}
		return err
	}
	logDebug("downloads", "subtitles saved beside %s: %s", filepath.Base(it.Path), filepath.Base(path))
	return nil
}

// nextQueuedLocked returns the first waiting row that is not held back, or nil
// when the queue is dry. High-priority rows jump ahead of the others; a
// running transfer is never interrupted.
func (d *downloadQueue) nextQueuedLocked() *downloadItem {
	var first *downloadItem
	for _, it := range d.items {
		if it.Status != downloadQueued || it.Paused {
			continue
		}
		if it.Priority {
			return it
		}
		if first == nil {
			first = it
		}
	}
	return first
}

func downloadsApplyProgress(id int64, p downloadProgress) {
	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	it := downloads.findLocked(id)
	if it == nil || it.Status != downloadActive {
		return
	}
	if title := strings.TrimSpace(p.Title); title != "" {
		it.Title = title
	}
	if source := strings.TrimSpace(p.Source); source != "" && source != "NA" {
		it.Source = source
	}
	downloadPartsApply(it, p)
	if p.Speed > 0 {
		it.Speed = p.Speed
	}
}

// downloadPartsApply moves a row's counters by one progress line. yt-dlp
// counts each part of a video — the picture, then the sound — from 0: a line
// that starts low again after a part that was nearly whole is the next part,
// whose size is added on (partBase), so two videos downloading side by side
// each fill one bar instead of reaching 100% and starting over. Pure on it.
func downloadPartsApply(it *downloadItem, p downloadProgress) {
	switch {
	case p.Total > 0:
		done := p.Done
		if done <= 0 && p.Percent > 0 {
			done = int64(p.Percent * float64(p.Total))
		}
		if it.partTotal > 0 && it.partDone*10 >= it.partTotal*9 && done*2 < it.partDone {
			it.partBase += it.partTotal
		}
		it.partTotal, it.partDone = p.Total, done
		it.Total = it.partBase + p.Total
		if done > 0 {
			it.Done = it.partBase + done
		}
	case p.Done > 0:
		it.Done = it.partBase + p.Done
	case p.Percent > 0 && it.partTotal > 0:
		it.partDone = int64(p.Percent * float64(it.partTotal))
		it.Done = it.partBase + it.partDone
	}
}

// ── yt-dlp ───────────────────────────────────────────────────────────────────

// downloadUserAgent is the identity yt-dlp asks for. It matches the streaming
// path so a link that streams also downloads.
const downloadUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

// runQueuedDownload picks the command line for the row's kind. Both kinds share
// the same staging, progress parsing and adoption; only yt-dlp's flags differ.
func runQueuedDownload(ctx context.Context, job downloadJob, onProgress func(downloadProgress)) (downloadResult, error) {
	if job.Kind == downloadKindVideo {
		return runVideoDownload(ctx, job, onProgress)
	}
	return runAudioDownload(ctx, job, onProgress)
}

// runAudioDownload saves one track as m4a.
func runAudioDownload(ctx context.Context, job downloadJob, onProgress func(downloadProgress)) (downloadResult, error) {
	return runYTDLPDownload(ctx, job, onProgress, downloadArgs(downloadsPartDir(job.ID), job, appConfig))
}

// runVideoDownload saves one video as an MP4 the embedded player can decode.
func runVideoDownload(ctx context.Context, job downloadJob, onProgress func(downloadProgress)) (downloadResult, error) {
	return runYTDLPDownload(ctx, job, onProgress, videoDownloadArgs(downloadsPartDir(job.ID), job, appConfig))
}

// runYTDLPDownload is the transfer both kinds share. The download goes into a
// private staging folder first: yt-dlp names its output after the video title
// and picks the extension itself, so the finished file is moved into place once
// its name and size are known.
func runYTDLPDownload(ctx context.Context, job downloadJob, onProgress func(downloadProgress), args []string) (downloadResult, error) {
	ytDlp, err := helperToolPath("yt-dlp", appConfig)
	if err != nil || strings.TrimSpace(ytDlp) == "" {
		return downloadResult{}, errors.New("yt-dlp is not installed yet — open Media tools and retry")
	}
	partDir := downloadsPartDir(job.ID)
	if err := os.MkdirAll(partDir, 0o755); err != nil {
		return downloadResult{}, fmt.Errorf("cannot write to the SD card: %w", err)
	}
	// Refuse before the transfer starts when the card is nearly full. The row
	// used to fail at the end, after the user had waited for the whole file.
	if err := downloadsRequireSpace(downloadsRoot(), freeBytes); err != nil {
		return downloadResult{}, err
	}
	if err := os.MkdirAll(job.Dir, 0o755); err != nil {
		return downloadResult{}, fmt.Errorf("cannot create the download folder: %w", err)
	}

	// The watchdog cancels a transfer that stops producing output. yt-dlp can
	// wait on a dead socket forever, and the row used to sit at "Downloading"
	// with no progress until the app was restarted.
	//
	// runCtx is the run's own context: the watchdog and the end of the run
	// cancel it. Whether the queue stopped the job (Pause, Remove) is asked of
	// ctx, the worker's. It used to be one shadowed ctx, cancelled on every
	// way out before it was asked — so every finished download read as
	// paused, went back into the queue and ran again, and never reached
	// "Saved".
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var lastOutput atomic.Int64
	lastOutput.Store(time.Now().UnixNano())
	touch := func() { lastOutput.Store(time.Now().UnixNano()) }
	var stalled atomic.Bool
	// spoke is set by the first line yt-dlp prints. --print keeps it quiet
	// until the title, so unpacking the one-file helper and the extraction
	// (slower still with a JavaScript runtime) get the download-to-play's
	// longer first-line allowance (ytdlQuietAfter).
	var spoke atomic.Bool
	watchdogDone := make(chan struct{})
	go func() {
		defer close(watchdogDone)
		ticker := time.NewTicker(downloadStallCheck)
		defer ticker.Stop()
		prev := time.Now()
		staged, stagedAt := downloadsStagingActivity(partDir)
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				now := time.Now()
				gap := now.Sub(prev)
				prev = now
				// --print makes yt-dlp quiet, so while ffmpeg joins the picture
				// and the sound (or converts the track) it prints nothing for as
				// long as that takes — minutes for a long video on the card.
				// The staging folder growing is output too: those joins were
				// killed as "no data for 60 s" at the very end.
				// A join's last pass (moving the index to the front) rewrites
				// the file in place at the same size, so a newer write counts
				// as well.
				if size, at := downloadsStagingActivity(partDir); size != staged || at != stagedAt {
					staged, stagedAt = size, at
					touch()
				}
				// A gap far longer than a tick means this app was paused (a
				// game took the handheld) and nobody read the helper meanwhile:
				// the silence is ours, not the source's.
				if gap > ytdlPausedGap {
					touch()
				}
				limit := downloadStallTimeout
				if !spoke.Load() {
					limit = ytdlQuietAfter
				}
				last := time.Unix(0, lastOutput.Load())
				if now.Sub(last) >= limit {
					stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()

	// Options may go in any order; the page stays last.
	args = append(downloadToolArgs(ytDlp, appConfig), args...)
	cmd := hiddenCommandContext(runCtx, ytDlp, args...)
	cmd.Env = helperToolEnv(ytDlp)
	// The one-file yt-dlp runs the real one as its child. Killing only the
	// first (what CommandContext does) left the child downloading — and
	// holding stdout open, so the reader below never reached the end and the
	// row sat at "Downloading" for good after a pause or a stall. The run
	// leads its own process group and a cancel stops all of it, as the
	// download-to-play attempts do (ytdownload.go ytdlRunAttempt).
	processGroupConfigure(cmd)
	cmd.Cancel = func() error { return screenChildKill(cmd) }
	cmd.WaitDelay = 3 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	var stderr textTail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		cancel()
		<-watchdogDone
		return downloadResult{}, err
	}

	var res downloadResult
	scanned := make(chan struct{})
	go func() {
		defer close(scanned)
		// Read to the end whatever happens, so the helper never blocks on a
		// pipe nobody empties (a line past the scanner's limit stops Scan).
		defer func() { _, _ = io.Copy(io.Discard, pr) }()
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			line := sc.Text()
			touch()
			spoke.Store(true)
			if strings.HasPrefix(strings.TrimSpace(line), "[") {
				if p, ok := parseDownloadLine(line); ok {
					onProgress(p)
				}
				continue
			}
			text := strings.TrimSpace(line)
			if text == "" || text == "NA" {
				continue
			}
			// Two --print calls: the title arrives first, the uploader second.
			if res.Title == "" {
				res.Title = text
				onProgress(downloadProgress{Title: text})
				continue
			}
			if res.Source == "" {
				res.Source = text
				onProgress(downloadProgress{Source: text})
			}
		}
	}()
	waitErr := cmd.Wait()
	_ = pw.Close()
	<-scanned
	cancel()
	<-watchdogDone

	// A stall that raced a clean exit lost: the file is whole.
	if stalled.Load() && waitErr != nil {
		logWarn("downloads", "%s stopped: no output for %d s", sanitizeLogURL(job.URL), int(downloadStallTimeout.Seconds()))
		return res, fmt.Errorf("no data for %d s — the source stopped responding; the partial file is kept for Resume", int(downloadStallTimeout.Seconds()))
	}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if waitErr != nil {
		return res, downloadHelperFailure(job, stderr.buf.String(), waitErr)
	}

	path, err := adoptDownloadedFile(partDir, job.Dir, res.Title)
	if err != nil {
		return res, err
	}
	if err := downloadsValidateSavedFile(path, job.Kind); err != nil {
		return res, err
	}
	// Only a finished job clears its staging folder. A pause or a failure keeps
	// it, so Resume continues with --continue instead of starting over.
	downloadsCleanStaging(partDir, nil)
	res.Path = path
	return res, nil
}

// downloadsStagingActivity is the staging folder's total size and its newest
// write (Unix nanoseconds): either changing means a transfer, a join or a
// conversion is still at work there (runYTDLPDownload's watchdog).
func downloadsStagingActivity(root string) (size, newest int64) {
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			size += info.Size()
			if t := info.ModTime().UnixNano(); t > newest {
				newest = t
			}
		}
		return nil
	})
	return size, newest
}

// downloadHelperFailure is the error a failed yt-dlp run leaves on its row.
// The whole stderr goes to the log (the row used to fail with nothing logged
// at all), and a YouTube failure that a newer yt-dlp is the usual fix for —
// a 403, no format, the bot check — starts the same update a failed play or
// search does (ytdlp_update.go), and the row says so.
func downloadHelperFailure(job downloadJob, stderr string, waitErr error) error {
	text := strings.TrimSpace(ytdlErrorText(stderr))
	logWarn("downloads", "%s %s failed: %v: %s", strings.ToLower(job.Kind.label()), sanitizeLogURL(job.URL), waitErr,
		strings.ReplaceAll(text, "\n", " | "))
	if youtubeVideoID(job.URL) != "" && text != "" {
		kind := classifyYouTubeFailure(text)
		if kind.wantsHelperUpdate() {
			update := requestYtDlpUpdate(appConfig, ytdlpTriggerFailure, nil)
			return errors.New(youTubeFailureMessage(kind, text, update))
		}
	}
	// The ERROR lines when there are any (the row shows the first one that is
	// not a WARNING: downloadFailureLine), else the last few lines. The bare
	// last line used to be the "no JavaScript runtime" warning as often as
	// not.
	if text != "" {
		if hint := classifyOtherDownloadFailure(text); hint != "" {
			return errors.New(hint + " (" + text + ")")
		}
		return errors.New(text)
	}
	return waitErr
}

// classifyOtherDownloadFailure turns a site's raw yt-dlp error into an
// actionable line for a non-YouTube link. It keeps the original text too, so
// nothing is hidden from the person who can act on it.
func classifyOtherDownloadFailure(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "sign in") || strings.Contains(lower, "login") ||
		strings.Contains(lower, "cookies") || strings.Contains(lower, "age confirmation"):
		return "This site needs a login or cookies — add them in the yt-dlp extra arguments"
	case strings.Contains(lower, "geoblock") || strings.Contains(lower, "not available in your country"):
		return "This video is blocked in your region"
	case strings.Contains(lower, "private video") || strings.Contains(lower, "video unavailable") ||
		strings.Contains(lower, "video is unavailable") || strings.Contains(lower, "removed"):
		return "The video is private, unavailable or was removed"
	case strings.Contains(lower, "no formats") || strings.Contains(lower, "format"):
		return "No playable format was offered for this link"
	case strings.Contains(lower, "403") || strings.Contains(lower, "forbidden"):
		return "The site refused the request — try again on another network"
	}
	return ""
}

// downloadArgs is the yt-dlp command line for one saved track. It is a pure
// function so the flags can be asserted without a binary.
//
// Two flags are load-bearing: --print implies --quiet and --simulate, so
// --no-simulate is what actually downloads the file, and --progress is what
// keeps the progress bar coming in quiet mode. Without both, yt-dlp prints the
// title, exits, and the row fails with "no file".
func downloadArgs(partDir string, job downloadJob, config *Config) []string {
	args := []string{
		"-o", filepath.Join(partDir, "%(title).80s.%(ext)s"),
		"--no-playlist",
		"--no-check-certificate",
		"--geo-bypass",
		// One line per progress tick instead of carriage-return updates, so the
		// parser sees complete lines.
		"--newline",
		"--progress",
		// A live stream has no end: the queue would fetch it until the timeout
		// and leave no playable file. Finished broadcasts are not is_live.
		"--match-filter", "!is_live",
		// Resume a staged file after a pause or a dropped link instead of
		// re-downloading it from zero on the card.
		"--continue",
		"--no-simulate",
		"--print", "before_dl:%(title)s",
		"--print", "before_dl:%(uploader)s",
		"--extractor-args", ytDlpQueueClients,
		"-f", "bestaudio/best",
		"--extract-audio", "--audio-format", "m4a", "--audio-quality", "0",
	}
	args = append(args, downloadUserAgentArgs(job.URL)...)
	args = append(args, downloadJobExtra(job, config)...)
	// "--" ends the option list, so the queued link is always the operand.
	return append(args, "--", job.URL)
}

// downloadJobExtra is the user's extra yt-dlp arguments for a job: the copy
// its row took when it was queued, or the config's when there is none.
func downloadJobExtra(job downloadJob, config *Config) []string {
	if job.Extra != nil {
		return job.Extra
	}
	return ytDlpExtraArgsSlice(config)
}

// downloadUserAgentArgs names a desktop browser for another site, whose CDN
// may refuse yt-dlp's own name. Never for YouTube: each of its clients
// announces the identity its media URLs are issued for, and overriding it is
// one more way to be refused (HTTP 403) — the download-to-play stopped doing
// it in the 11-11 rewrite (ytdlArgs), the queue had kept it.
func downloadUserAgentArgs(page string) []string {
	if youtubeVideoID(page) != "" {
		return nil
	}
	return []string{"--user-agent", downloadUserAgent}
}

// downloadToolArgs are the flags that depend on what is installed beside
// yt-dlp, added to either kind's command line when the run starts: the
// QuickJS runtime YouTube's challenges and full format list need
// (ytDlpJSRuntimeArgs), and JukaHub's own ffmpeg for the join or the m4a
// conversion — yt-dlp only looks on PATH, where a firmware copy may be found
// first or nothing at all.
func downloadToolArgs(ytDlp string, config *Config) []string {
	args := ytDlpJSRuntimeArgs(ytDlp)
	if ffmpeg := getToolPath("ffmpeg", config); filepath.IsAbs(ffmpeg) && toolPathRunnable(ffmpeg) {
		args = append(args, "--ffmpeg-location", ffmpeg)
	}
	return args
}

// downloadJobHeight is a video job's picture ceiling: the copy its row took
// when it was queued, or the config's when there is none.
func downloadJobHeight(job downloadJob, config *Config) int {
	if job.Height > 0 {
		return job.Height
	}
	return effectivePlaybackMaxHeight(config, job.URL)
}

// videoDownloadArgs is the yt-dlp command line for one saved video. It asks
// for the best video plus its best audio and merges them into an MP4 with the
// bundled ffmpeg (the player already requires it); a source that only offers a
// pre-muxed file falls back to that instead.
func videoDownloadArgs(partDir string, job downloadJob, config *Config) []string {
	args := []string{
		"-o", filepath.Join(partDir, "%(title).80s.%(ext)s"),
		"--no-playlist",
		"--no-check-certificate",
		"--geo-bypass",
		"--newline",
		"--progress",
		// A livestream has no file to save; skip it rather than filling the
		// card until the run's timeout.
		"--match-filter", "!is_live",
		// Resume the staged streams after an interruption instead of pulling
		// several hundred megabytes again on the handheld's card.
		"--continue",
		"--no-simulate",
		"--print", "before_dl:%(title)s",
		"--print", "before_dl:%(uploader)s",
		"--extractor-args", ytDlpQueueClients,
		// Video and audio arrive as separate streams on YouTube, so the two
		// halves are merged rather than downloaded as video-only
		// (videoDownloadFormat).
		"-f", videoDownloadFormat(downloadJobHeight(job, config), IsTrimuiDevice() || P().IsHandheld()),
		"--merge-output-format", "mp4",
	}
	args = append(args, downloadUserAgentArgs(job.URL)...)
	args = append(args, downloadJobExtra(job, config)...)
	// "--" ends the option list, so the queued link is always the operand.
	return append(args, "--", job.URL)
}

// videoDownloadFormat is the queue's format selector for a video. H.264 and
// AAC at the playback ceiling come first, the same list the download-to-play
// uses (ytdlJoinedFormat): plain "bv*+ba/b" took the biggest picture there was
// — often a 4K AV1 stream that is slow to fetch and join on the handheld and
// that its firmware's ffmpeg cannot decode at all. When nothing at or below
// the ceiling exists, a PC still takes the best of anything; the handheld
// takes the best that is not AV1 (a stream whose codec the site does not name
// still counts), since a file it cannot play is no better than none. Pure.
func videoDownloadFormat(height int, handheld bool) string {
	format := ytdlJoinedFormat(height, "")
	if handheld {
		// Prefer a decodable stream, but accept the best progressive file as
		// a last resort: a site with only one combined format still downloads.
		return format + "/bv*[vcodec!^=?av01]+ba/b[vcodec!^=?av01]/b"
	}
	return format + "/bv*+ba/b"
}

// parseDownloadLine reads one yt-dlp progress line:
//
//	[download]  12.3% of   4.10MiB at    1.20MiB/s ETA 00:03
//
// It reports false for lines that carry no progress so the caller can ignore
// extractor chatter.
func parseDownloadLine(line string) (downloadProgress, bool) {
	if !strings.Contains(line, "[download]") {
		return downloadProgress{}, false
	}
	fields := strings.Fields(line)
	p := downloadProgress{}
	found := false
	for i, f := range fields {
		switch {
		case strings.HasSuffix(f, "%"):
			if v, err := strconv.ParseFloat(strings.TrimSuffix(f, "%"), 64); err == nil {
				p.Percent = v / 100
				found = true
			}
		case f == "of" && i+1 < len(fields):
			if n, ok := parseDownloadSize(fields[i+1]); ok {
				p.Total = n
				found = true
			}
		case f == "at" && i+1 < len(fields):
			if n, ok := parseDownloadSize(fields[i+1]); ok {
				p.Speed = float64(n)
				found = true
			}
		}
	}
	if p.Percent > 0 && p.Total > 0 {
		p.Done = int64(p.Percent * float64(p.Total))
	}
	return p, found
}

// parseDownloadSize turns "4.10MiB", "850.5KiB/s" or "1.2GB" into bytes.
func parseDownloadSize(tok string) (int64, bool) {
	tok = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(tok), "/s"))
	if tok == "" {
		return 0, false
	}
	units := []struct {
		suffix string
		mult   float64
	}{
		{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"KB", 1e3}, {"B", 1},
	}
	for _, u := range units {
		if !strings.HasSuffix(tok, u.suffix) {
			continue
		}
		num := strings.TrimSpace(strings.TrimSuffix(tok, u.suffix))
		f, err := strconv.ParseFloat(num, 64)
		if err != nil || f < 0 {
			return 0, false
		}
		return int64(f * u.mult), true
	}
	return 0, false
}

// adoptDownloadedFile moves the biggest finished file out of the staging folder
// and names it after the track. yt-dlp may leave a .part file behind when it
// was cancelled, so only complete files are considered.
func adoptDownloadedFile(partDir, dir, title string) (string, error) {
	entries, err := os.ReadDir(partDir)
	if err != nil {
		return "", err
	}
	var best string
	var bestSize int64 = -1
	for _, e := range entries {
		// yt-dlp's own bookkeeping (".ytdl" fragment state, the "x.temp.mp4"
		// of a join cut short) is never the download.
		if lower := strings.ToLower(e.Name()); e.IsDir() || strings.HasSuffix(lower, ".part") ||
			strings.HasSuffix(lower, ".ytdl") || strings.Contains(lower, ".temp.") {
			continue
		}
		info, err := e.Info()
		if err != nil || info.Size() <= 0 {
			continue
		}
		if info.Size() > bestSize {
			best, bestSize = e.Name(), info.Size()
		}
	}
	if best == "" {
		return "", errors.New("the download finished without a file")
	}
	ext := filepath.Ext(best)
	name := safeDownloadName(title)
	if name == "" {
		name = safeDownloadName(strings.TrimSuffix(best, ext))
	}
	if name == "" {
		name = "track"
	}
	// The staging folder can sit on a different mount from the music folder,
	// where a rename is not allowed; placeDownloadedFile copies then.
	return placeDownloadedFile(filepath.Join(partDir, best), dir, name, ext)
}

// placeDownloadedFile moves a finished file into dir as name+ext without ever
// replacing a file that is there. The name is claimed first with an exclusive
// create, so a download and an extraction finishing with the same title at
// the same moment become "Title.m4a" and "Title (2).m4a" instead of one
// replacing the other; the file is then renamed over its own placeholder, or
// copied into it when the folders sit on different mounts. A copy that fails
// leaves no partial file behind.
func placeDownloadedFile(src, dir, name, ext string) (string, error) {
	for tries := 0; tries < 50; tries++ {
		dest := uniqueDownloadPath(dir, name, ext)
		f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			if os.IsExist(err) {
				// Taken between the check and the claim: the next name.
				continue
			}
			return "", fmt.Errorf("cannot save into the %s folder: %w", filepath.Base(dir), err)
		}
		f.Close()
		if err := os.Rename(src, dest); err == nil {
			return dest, nil
		}
		if err := copyFile(src, dest); err != nil {
			os.Remove(dest)
			return "", err
		}
		os.Remove(src)
		return dest, nil
	}
	return "", fmt.Errorf("no free file name for %q", name)
}

// safeDownloadName reduces a title to a file name. It never returns a path: a
// title like "../../etc/passwd" becomes "etc_passwd", and the caller joins it
// to the music folder.
func safeDownloadName(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range title {
		switch {
		case r < 0x20 || r == 0x7f:
			continue
		case strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	name := strings.TrimSpace(b.String())
	name = strings.Trim(name, ". ")
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return ""
	}
	runes := []rune(name)
	if len(runes) > 100 {
		name = strings.TrimSpace(string(runes[:100]))
	}
	return name
}

// uniqueDownloadPath keeps a second copy of the same track from overwriting the
// first: "Song.m4a", "Song (2).m4a", …
func uniqueDownloadPath(dir, name, ext string) string {
	base := filepath.Join(dir, name+ext)
	if _, err := os.Stat(base); err != nil {
		return base
	}
	for i := 2; i < 1000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", name, i, ext))
		if _, err := os.Stat(candidate); err != nil {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d%s", name, time.Now().Unix(), ext))
}

// downloadFailureLine turns a yt-dlp error into one short line for the row.
func downloadFailureLine(err error) string {
	if err == nil {
		return ""
	}
	line := ""
	for _, candidate := range strings.Split(err.Error(), "\n") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || strings.HasPrefix(candidate, "WARNING") {
			continue
		}
		line = candidate
		break
	}
	line = strings.TrimPrefix(line, "ERROR: ")
	if line == "" {
		line = "Download failed"
	}
	if runes := []rune(line); len(runes) > 110 {
		line = string(runes[:110]) + "…"
	}
	return line
}

// textTail keeps the last few kilobytes of a child's stderr. yt-dlp can be
// chatty, and a failed row only needs the final line.
type textTail struct {
	buf strings.Builder
}

func (t *textTail) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if s := t.buf.String(); len(s) > 8*1024 {
		t.buf.Reset()
		t.buf.WriteString(s[len(s)-4*1024:])
	}
	return len(p), nil
}

func (t *textTail) lastLine() string {
	lines := strings.Split(t.buf.String(), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return strings.TrimPrefix(line, "ERROR: ")
		}
	}
	return ""
}

// ── Storage ──────────────────────────────────────────────────────────────────

// downloadStorage is the card as the panel shows it: total capacity, what is
// free, and how much of the used space is JukaHub's own saved music.
type downloadStorage struct {
	Total     int64
	Free      int64
	Used      int64
	Music     int64
	Other     int64
	Available bool
}

var downloadStorageCache struct {
	mu    sync.Mutex
	at    time.Time
	stats downloadStorage
	busy  bool // a background reading is under way
}

// downloadStorageRefresh is how long a reading is reused. Walking the download
// folder is cheap, but the panel redraws every frame.
const downloadStorageRefresh = 10 * time.Second

// downloadSpace reads the card. A filesystem without statfs (the development
// builds on Windows) reports Available=false and the panel says so instead of
// drawing a bar full of guesses.
func downloadSpace() downloadStorage {
	// The panel calls this from its draw. The walk of the download folder (one
	// lstat per saved track, seconds on a big library and a slow card) runs on
	// a goroutine; the draw keeps the last reading meanwhile, and before the
	// first one it shows the card's statfs alone.
	downloadStorageCache.mu.Lock()
	fresh := !downloadStorageCache.at.IsZero() && time.Since(downloadStorageCache.at) < downloadStorageRefresh
	stats, known := downloadStorageCache.stats, !downloadStorageCache.at.IsZero()
	if !fresh && !downloadStorageCache.busy {
		downloadStorageCache.busy = true
		go func() {
			next := downloadSpaceRead(true)
			downloadStorageCache.mu.Lock()
			downloadStorageCache.at = time.Now()
			downloadStorageCache.stats = next
			downloadStorageCache.busy = false
			downloadStorageCache.mu.Unlock()
		}()
	}
	downloadStorageCache.mu.Unlock()
	if known {
		return stats
	}
	return downloadSpaceRead(false)
}

// downloadSpaceRead takes one reading: statfs of the data card, and with walk
// the bytes under the download folder.
func downloadSpaceRead(walk bool) downloadStorage {
	stats := downloadStorage{}
	root, err := P().DataDir()
	if err == nil && strings.TrimSpace(root) != "" {
		if total, free, err := diskUsage(root); err == nil && total > 0 {
			stats.Total = total
			stats.Free = free
			stats.Used = total - free
			if stats.Used < 0 {
				stats.Used = 0
			}
			stats.Available = true
		}
	}
	if walk {
		stats.Music = dirBytes(downloadsRoot())
	}
	stats.Other = stats.Used - stats.Music
	if stats.Other < 0 {
		stats.Other = 0
	}
	return stats
}

// downloadSpaceShares splits the card into music / other / free fractions of
// the total, in that order. The three always add up to 1 so the bar ends flush
// with the card.
func downloadSpaceShares(s downloadStorage) [3]float64 {
	if s.Total <= 0 {
		return [3]float64{}
	}
	music := float64(s.Music) / float64(s.Total)
	other := float64(s.Other) / float64(s.Total)
	free := float64(s.Free) / float64(s.Total)
	for i, v := range []float64{music, other, free} {
		if v < 0 || v != v {
			if i == 0 {
				music = 0
			} else if i == 1 {
				other = 0
			} else {
				free = 0
			}
		}
	}
	sum := music + other + free
	if sum <= 0 {
		return [3]float64{}
	}
	if sum > 1 {
		music, other, free = music/sum, other/sum, free/sum
	}
	return [3]float64{music, other, free}
}

// downloadSpaceSummary is the card's one-line reading.
func downloadSpaceSummary(s downloadStorage) string {
	if !s.Available {
		return "Storage reading unavailable"
	}
	return humanBytes(s.Used) + " used · " + humanBytes(s.Free) + " free of " + humanBytes(s.Total)
}

// dirBytes sums the regular files under root. Missing folders are zero bytes,
// not an error, and symlinks are never followed out of the tree.
func dirBytes(root string) int64 {
	var total int64
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
