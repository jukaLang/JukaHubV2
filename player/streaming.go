package main

// streaming.go — start playback without downloading the whole file first.
//
// Videos used to be fully downloaded with yt-dlp before ffmpeg saw a single
// frame, which made waiting for a five-minute clip slow on the handheld's WiFi.
// ffmpeg can read HTTP(S) sources directly, so this resolves the page URL to a
// direct stream URL with `yt-dlp -g` (no media transfer) and hands that to the
// decoder. Resolutions are cached briefly because the signed media URLs expire
// after a few hours, and a background prefetch warms the cache for the
// highlighted card so pressing Play is instant.
//
// YouTube serves a different format list to each extractor client, and a client
// that works for one video can return nothing, or a refused URL, for the next.
// The methods below are tried in order until one yields a stream the CDN
// serves (streamstrategy.go); only then does playback fall back to downloading.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// streamResolutionTTL bounds how long a resolved direct URL is reused. The URLs
// are signed by the CDN and stop working after a few hours; a short window is
// plenty to cover prefetch -> play -> seek.
const streamResolutionTTL = 20 * time.Minute

// streamAttemptTimeout bounds a single extraction attempt. The helper is a
// frozen Python build, so even a successful run takes several seconds on the
// handheld; one hung attempt must not eat the whole playback budget.
const streamAttemptTimeout = 20 * time.Second

// streamResolveBudget is the total time spent resolving a source before the
// caller falls back to downloading.
const streamResolveBudget = 150 * time.Second

// streamFailureTTL is how long a failed prefetch is remembered. Only prefetch
// honours it: pressing Play always tries again, but scrolling a grid of
// unplayable cards must not spawn an extraction per card.
const streamFailureTTL = 3 * time.Minute

// streamUserAgent makes the extractor look like a desktop browser, which is
// what the CDN's signed media URLs are issued for.
const streamUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

type streamResolution struct {
	direct string
	at     time.Time
	// height is the playback ceiling this URL was resolved at. A cached URL
	// is only reused when the wanted ceiling matches, so switching the
	// Quality row re-resolves instead of reusing the old resolution.
	height int
}

var (
	resolvedStreamsMu sync.Mutex
	resolvedStreams   = map[string]streamResolution{}

	streamFailuresMu sync.Mutex
	streamFailures   = map[string]time.Time{}

	// streamAudios is the sound URL of a stream yt-dlp resolved as separate
	// picture and sound (streamURLsFromOutput): YouTube serves its picture and
	// its sound as two files now. The player's picture decoder reads the video
	// URL and its sound decoder reads this one. It is stored under both the
	// page URL and the video URL, which are the keys the player has.
	streamAudiosMu sync.Mutex
	streamAudios   = map[string]streamAudioURL{}
)

// streamAudioURL is one remembered sound URL and when it was resolved.
type streamAudioURL struct {
	url string
	at  time.Time
}

// rememberStreamAudio notes the sound URL of a stream resolved as separate
// picture and sound. pageURL may be empty (a resolution that did not know its
// page); videoURL is always the key the player looks the sound up with.
func rememberStreamAudio(pageURL, videoURL, audioURL string) {
	videoURL = strings.TrimSpace(videoURL)
	audioURL = strings.TrimSpace(audioURL)
	if videoURL == "" || audioURL == "" {
		return
	}
	if videoURL == audioURL {
		// One URL carries both: an older pair no longer describes this
		// picture, so it goes.
		forgetStreamAudio(pageURL, videoURL)
		return
	}
	entry := streamAudioURL{url: audioURL, at: time.Now()}
	streamAudiosMu.Lock()
	streamAudios[videoURL] = entry
	if page := strings.TrimSpace(pageURL); page != "" && page != videoURL {
		streamAudios[page] = entry
	}
	streamAudiosMu.Unlock()
}

// streamAudioFor is the sound URL of a stream whose picture is videoURL, or ""
// when one URL carries both (a muxed file, a local file, a typed site).
func streamAudioFor(videoURL string) string {
	key := strings.TrimSpace(videoURL)
	if key == "" {
		return ""
	}
	streamAudiosMu.Lock()
	defer streamAudiosMu.Unlock()
	entry, ok := streamAudios[key]
	if !ok || entry.url == "" {
		return ""
	}
	if time.Since(entry.at) > streamResolutionTTL {
		delete(streamAudios, key)
		return ""
	}
	return entry.url
}

// forgetStreamAudio drops the remembered sound of one page and its picture.
func forgetStreamAudio(pageURL, videoURL string) {
	streamAudiosMu.Lock()
	delete(streamAudios, strings.TrimSpace(pageURL))
	delete(streamAudios, strings.TrimSpace(videoURL))
	streamAudiosMu.Unlock()
}

// isDirectStreamURL reports whether ffmpeg can open a URL without yt-dlp.
func isDirectStreamURL(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	for _, scheme := range []string{"rtsp://", "rtmp://", "rtp://", "udp://", "mms://"} {
		if strings.HasPrefix(s, scheme) {
			return true
		}
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return false
	}
	// A media server, NAS or TV tuner on the home network serves the file
	// itself, whatever its address ends in (Media › Movies & TV's network
	// servers): yt-dlp has nothing to resolve there.
	if mediaLANStreamHost(s) {
		return true
	}
	// Strip query/fragment before looking at the extension: HLS manifests and
	// progressive files often carry signed query strings.
	cut := strings.IndexAny(s, "?#")
	path := s
	if cut >= 0 {
		path = s[:cut]
	}
	for _, ext := range []string{".m3u8", ".mp4", ".m4v", ".webm", ".mkv", ".mov", ".ts", ".m4a", ".mp3", ".aac", ".ogg"} {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return false
}

// streamResolutionKey normalizes a source URL for the cache.
func streamResolutionKey(url string) string {
	return strings.TrimSpace(url)
}

// cachedDirectStream returns any cached direct URL for a source, if still
// valid. Callers that only need to know "a stream URL exists" (the Play
// fast-start check, the bolt on remote cards) use this height-agnostic form.
func cachedDirectStream(url string) (string, bool) {
	return cachedDirectStreamFor(url, 0)
}

// cachedDirectStreamFor returns a cached direct URL for a source when it was
// resolved at exactly the wanted playback ceiling. height 0 accepts any entry.
func cachedDirectStreamFor(url string, height int) (string, bool) {
	key := streamResolutionKey(url)
	if key == "" {
		return "", false
	}
	resolvedStreamsMu.Lock()
	defer resolvedStreamsMu.Unlock()
	entry, ok := resolvedStreams[key]
	if !ok || entry.direct == "" {
		return "", false
	}
	if time.Since(entry.at) > streamResolutionTTL {
		delete(resolvedStreams, key)
		return "", false
	}
	if height > 0 && entry.height != height {
		return "", false
	}
	return entry.direct, true
}

// rememberDirectStream caches a resolved URL together with the playback
// ceiling it was resolved at.
func rememberDirectStream(url, direct string, height int) {
	key := streamResolutionKey(url)
	if key == "" || direct == "" {
		return
	}
	resolvedStreamsMu.Lock()
	resolvedStreams[key] = streamResolution{direct: direct, at: time.Now(), height: height}
	resolvedStreamsMu.Unlock()
	// A resolution means the video is playable again; drop any stale failure.
	streamFailuresMu.Lock()
	delete(streamFailures, key)
	streamFailuresMu.Unlock()
}

// forgetDirectStream drops a cached URL (e.g. after the CDN rejected it).
func forgetDirectStream(url string) {
	key := streamResolutionKey(url)
	resolvedStreamsMu.Lock()
	direct := resolvedStreams[key].direct
	delete(resolvedStreams, key)
	resolvedStreamsMu.Unlock()
	// The sound URL goes with its picture: a fresh resolve hands back both.
	forgetStreamAudio(key, direct)
}

// rememberStreamFailure notes that a source could not be resolved, so prefetch
// leaves it alone for a while.
func rememberStreamFailure(url string) {
	key := streamResolutionKey(url)
	if key == "" {
		return
	}
	streamFailuresMu.Lock()
	streamFailures[key] = time.Now()
	streamFailuresMu.Unlock()
}

// streamForgetFailures drops the prefetch failure memory after the extractor
// was updated (ytdlp_update.go): those failures were measured with the old one,
// and a card that was left out of preloading should be tried with the new one.
func streamForgetFailures() {
	streamFailuresMu.Lock()
	streamFailures = map[string]time.Time{}
	streamFailuresMu.Unlock()
}

// streamRecentlyFailed reports whether a prefetch of this source failed within
// streamFailureTTL.
func streamRecentlyFailed(url string) bool {
	return streamRecentlyFailedAt(url, time.Now())
}

func streamRecentlyFailedAt(url string, now time.Time) bool {
	key := streamResolutionKey(url)
	if key == "" {
		return false
	}
	streamFailuresMu.Lock()
	defer streamFailuresMu.Unlock()
	at, ok := streamFailures[key]
	if !ok {
		return false
	}
	if now.Sub(at) > streamFailureTTL {
		delete(streamFailures, key)
		return false
	}
	return true
}

// streamFormatSelector is the yt-dlp selector of the muxed attempts. It prefers
// a single file that carries picture and sound together; the pair attempt
// (streamPairSelector) is what today's YouTube usually answers.
func streamFormatSelector(maxHeight int) string {
	if maxHeight <= 0 {
		maxHeight = 720
	}
	// The first term asks for sound as well: a video-only MP4 often ranks
	// higher than the muxed 360p file, and picking it left the clip silent
	// (the same bug typed video sites had, fixed in siteStreamFormatSelector).
	return fmt.Sprintf("best[height<=%d][ext=mp4][acodec!=none]/best[height<=%d][vcodec!=none][acodec!=none]/best[height<=%d]",
		maxHeight, maxHeight, maxHeight)
}

// streamAttempt is one extraction method. Cheap ones lead: each is one helper
// process, and a cold start of the one-file binary is seconds by itself.
type streamAttempt struct {
	name string
	args []string
	// bare runs the helper without the QuickJS runtime even when one sits
	// beside it. The runtime makes yt-dlp run YouTube's JavaScript challenge,
	// which is several times slower (JH-BVK7BP).
	bare bool
	// timeout overrides streamAttemptTimeout; background preloads skip an
	// attempt that sets it.
	timeout time.Duration
}

// streamAttempts is the yt-dlp ladder, fastest first:
//
//  1. yt-dlp's JavaScript-free default client, separate picture and sound.
//  2. The same client's HLS copies, which keep serving where the plain https
//     ones are refused or cut off.
//  3. The Android and iOS apps' clients. YouTube wants a PO token for their
//     formats; formats=missing_pot lists them anyway, which still plays on
//     some networks, and the CDN check weeds out the ones that do not.
//  4. With a runtime installed, the clients that need JavaScript, which need
//     no PO token (tv) and also cover "made for kids" videos.
//
// android_vr is never asked: the CDN refuses its files (yt-dlp issue 17456).
func streamAttempts(maxHeight int, jsRuntime bool) []streamAttempt {
	if maxHeight <= 0 {
		maxHeight = 720
	}
	attempts := []streamAttempt{
		{
			name: "separate picture and sound",
			args: []string{"-f", streamPairSelector(maxHeight),
				"--extractor-args", "youtube:skip=hls,translated_subs"},
			bare: true,
		},
		{
			name: "HLS picture and sound",
			args: []string{"-f", ytdlJoinedFormat(maxHeight, "m3u8"),
				"--extractor-args", "youtube:skip=dash,translated_subs"},
			bare: true,
		},
		{
			name: "android and ios clients",
			args: []string{
				"--extractor-args", "youtube:player_client=android,ios;formats=missing_pot",
				"-f", streamPairSelector(maxHeight),
			},
			bare: true,
		},
	}
	if jsRuntime {
		attempts = append(attempts, streamAttempt{
			name: "javascript clients",
			args: []string{
				"--extractor-args", "youtube:player_client=default,tv,web_embedded",
				"-f", streamPairSelector(maxHeight),
			},
			timeout: streamJSAttemptTimeout,
		})
	}
	return attempts
}

// streamPairSelector picks what the player reads directly. It uses the shared
// download selector (ytdlJoinedFormat): progressive picture and sound first,
// then the muxed fallback, so AV1 is never picked. An HLS-first list was tried
// here (2026-12-15) and made YouTube plays resolve to HLS manifests instead;
// when the handheld's ffprobe could not describe the manifest the reachability
// check rejected it too, and the whole video was downloaded instead.
func streamPairSelector(maxHeight int) string {
	return ytdlJoinedFormat(maxHeight, "")
}

// yt-dlp reports when a format may first be fetched ("available_at": YouTube
// counts the pre-roll ad it would have shown). Its downloader sleeps until
// then; a URL only printed is handed over at once, and the CDN answers 403.
var (
	streamReadyMu sync.Mutex
	streamReady   = map[string]time.Time{}
)

// streamMaxReadyWait bounds that wait, so a wrong value cannot hang a play.
const streamMaxReadyWait = 30 * time.Second

var streamEpochPattern = lazyRegexp(`\d{9,}`)

// rememberStreamReadyAt reads the "available_at=" line of an extraction.
func rememberStreamReadyAt(videoURL, stdout string) {
	var latest int64
	for _, line := range strings.Split(stdout, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "available_at=")
		if !ok {
			continue
		}
		for _, match := range streamEpochPattern.FindAllString(value, -1) {
			if at, err := strconv.ParseInt(match, 10, 64); err == nil && at > latest {
				latest = at
			}
		}
	}
	streamReadyMu.Lock()
	defer streamReadyMu.Unlock()
	now := time.Now()
	for key, at := range streamReady {
		if now.After(at) {
			delete(streamReady, key)
		}
	}
	// The value is in whole seconds: one more covers the rounding.
	if at := time.Unix(latest+1, 0); latest > 0 && at.After(now) {
		streamReady[videoURL] = at
	}
}

// streamReadyWait is how long videoURL must still be left alone.
func streamReadyWait(videoURL string) time.Duration {
	streamReadyMu.Lock()
	defer streamReadyMu.Unlock()
	return max(0, min(time.Until(streamReady[videoURL]), streamMaxReadyWait))
}

// waitStreamReady sleeps until videoURL may be fetched; false means ctx ended.
func waitStreamReady(ctx context.Context, videoURL string) bool {
	wait := streamReadyWait(videoURL)
	if wait <= 0 {
		return true
	}
	logDebug("stream", "waiting %s before opening %s, as YouTube asks", wait.Round(time.Second), sanitizeLogURL(videoURL))
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// siteStreamFormatSelector is the yt-dlp selector for a typed site. It ranks
// formats that carry BOTH picture and sound first: the plain "best[ext=mp4]"
// ranking can pick a video-only MP4 on these sites, and ffmpeg's audio decoder
// then finds no stream, so the clip plays silent. The last two fallbacks keep
// a site that publishes no muxed format working — the download path can join
// separate streams with ffmpeg, which also keeps the sound.
func siteStreamFormatSelector(maxHeight int) string {
	h := maxHeight
	if h <= 0 {
		h = 720
	}
	muxed := fmt.Sprintf("best[height<=%d][vcodec!=none][acodec!=none]", h)
	return fmt.Sprintf("best[height<=%d][ext=mp4][vcodec!=none][acodec!=none]/%s/best[vcodec!=none][acodec!=none]/best[height<=%d]/best", h, muxed, h)
}

// siteStreamAttempts is the extraction path for everything that is not
// YouTube. The player-client arguments above only mean something to YouTube's
// extractor: yt-dlp ignores them elsewhere, so a typed site's watch link used to
// pay for three cold starts (about 2.8 s each, just unpacking the one-file
// binary) to ask for clients that do not exist. One neutral call gets the
// site's single file — with sound, when the site offers it; if it cannot, the
// caller falls through to the whole-file download, which still honours the
// height ceiling.
func siteStreamAttempts(maxHeight int) []streamAttempt {
	return []streamAttempt{{
		name: "site extractor",
		args: []string{"-f", siteStreamFormatSelector(maxHeight)},
		// Another site has no YouTube challenge to run.
		bare: true,
	}}
}

// sourceIsYouTube is the broad host check. It keeps the tuned player-client
// attempts for every YouTube link, including ones whose id does not match the
// native client's 11-character pattern, while every other host takes the
// one-call site path.
func sourceIsYouTube(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(lower, "youtube.com") || strings.Contains(lower, "youtu.be")
}

// ytDlpDownloadClients is the client list of the whole-file download's
// single-file attempt: android for the muxed format 18, then yt-dlp's
// defaults and web_embedded for a helper with a JavaScript runtime. It
// replaced "android,web;youtube:player_skip=webpage", whose second "youtube:"
// made player_skip an unknown argument and whose web client serves nothing
// muxed any more. Since November 2026 that attempt comes last: YouTube
// refuses format 18 without a PO token, and the download first joins the
// separate picture and sound yt-dlp's defaults offer (ytdownload.go).
const ytDlpDownloadClients = "youtube:player_client=android,default,web_embedded"

// playbackMaxHeight reads the playback resolution ceiling from the config.
func playbackMaxHeight(config *Config) int {
	if config == nil {
		return 720
	}
	res := strings.TrimSpace(config.Variables.PlaybackResolution)
	if res == "" || res == "best" {
		return 720
	}
	var h int
	if _, err := fmt.Sscanf(res, "%d", &h); err == nil && h > 0 {
		return h
	}
	return 720
}

// The per-video quality override (the Quality row in the player settings
// sheet). It pins one yt-dlp format ceiling to the video being played while the
// global playbackResolution keeps deciding the Auto step.
var (
	videoQualityMu     sync.Mutex
	videoQualityHeight int    // yt-dlp ceiling override; 0 = follow the global setting
	videoQualitySource string // page URL the override belongs to
)

// setVideoQualityOverride pins a ceiling to one video. The sheet edits the
// video on screen, so an override for another source (or height 0 = Auto)
// replaces whatever was stored.
func setVideoQualityOverride(source string, height int) {
	videoQualityMu.Lock()
	videoQualitySource = source
	videoQualityHeight = height
	videoQualityMu.Unlock()
}

// videoQualityOverrideFor returns the pinned ceiling for this source, or 0.
func videoQualityOverrideFor(source string) int {
	videoQualityMu.Lock()
	defer videoQualityMu.Unlock()
	if videoQualityHeight > 0 && source != "" && videoQualitySource == source {
		return videoQualityHeight
	}
	return 0
}

// syncVideoQualitySource forgets a previous video's override when playback of
// a different source starts, so a pin never leaks into the next video.
func syncVideoQualitySource(source string) {
	videoQualityMu.Lock()
	defer videoQualityMu.Unlock()
	if videoQualitySource != source {
		videoQualityHeight = 0
		videoQualitySource = source
	}
}

// effectivePlaybackMaxHeight picks the yt-dlp ceiling for one playback: the
// current video's per-video override when it matches this source, otherwise
// the global playbackResolution setting.
func effectivePlaybackMaxHeight(config *Config, source string) int {
	if h := videoQualityOverrideFor(source); h > 0 {
		return h
	}
	return playbackMaxHeight(config)
}

// The ceiling the stream on screen was actually started with. The Quality row
// writes its new ceiling before the re-resolve begins (the format selector reads
// it), so a switch that never reaches playback — cancelled with B, or failed
// while resolving — has to put this value back: otherwise the row keeps naming a
// ceiling the picture on screen is not using.
//
// It is committed by startEmbeddedPlayback, the one place every load ends up
// (Play, the quality switch, the temp-file fallback and a Watch Party stream),
// so it always describes a stream that really started.
var (
	videoPlayingQualitySource string
	videoPlayingQualityHeight int
	videoPlayingQualityKnown  bool
)

// commitVideoQualityPlayback records the ceiling a stream just started at.
func commitVideoQualityPlayback(source string, height int) {
	if strings.TrimSpace(source) == "" {
		return
	}
	videoQualityMu.Lock()
	videoPlayingQualitySource = source
	videoPlayingQualityHeight = height
	videoPlayingQualityKnown = true
	videoQualityMu.Unlock()
}

// playingVideoQuality reports the ceiling the streaming video was started at.
func playingVideoQuality(source string) (int, bool) {
	videoQualityMu.Lock()
	defer videoQualityMu.Unlock()
	if !videoPlayingQualityKnown || strings.TrimSpace(source) == "" || videoPlayingQualitySource != source {
		return 0, false
	}
	return videoPlayingQualityHeight, true
}

// revertVideoQualitySwitch puts the playing stream's ceiling back after a switch
// that did not end in playback. It leaves the override alone when a newer load
// has started since (that load owns the row now) or when the player has moved to
// a different source, so a late finish can never rewrite another video's row.
//
// fallback is the ceiling the switch replaced; it is used only when nothing is
// known about the playing stream (playback that started outside the player's
// own load path), which keeps the row at its last real value instead of guessing.
func revertVideoQualitySwitch(prepareSeq uint64, source string, fallback int) bool {
	source = strings.TrimSpace(source)
	if source == "" || strings.TrimSpace(playbackPageURL()) != source {
		return false
	}
	if !videoPrepareIsCurrent(prepareSeq) {
		return false
	}
	restore := fallback
	if h, ok := playingVideoQuality(source); ok {
		restore = h
	}
	setVideoQualityOverride(source, restore)
	logDebug("stream", "quality switch did not start playback; ceiling restored to %d for %s",
		restore, sanitizeLogURL(source))
	return true
}

// streamFailureReason picks the useful line out of yt-dlp's (noisy) stderr so a
// failed attempt explains itself in the log instead of only "exit status 1".
func streamFailureReason(stderr string) string {
	reason := ""
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		reason = line
		if strings.Contains(line, "ERROR:") {
			if i := strings.Index(line, "ERROR:"); i >= 0 {
				reason = strings.TrimSpace(line[i:])
			}
			break
		}
	}
	// The extractor is handed the decrypted YouTube API key in its own argument
	// list, and yt-dlp sometimes quotes back what it was given. This text is
	// capped and turned into an error message the log records, so it goes
	// through the same redactor the support bundle uses first.
	reason = redactDiagnosticText(reason)
	if len(reason) > 200 {
		reason = reason[:200] + "…"
	}
	return reason
}

// streamFailureFatal reports whether another extraction attempt is pointless
// because YouTube itself said the video cannot be played (as opposed to this
// client not offering a matching format).
func streamFailureFatal(reason string) bool {
	lower := strings.ToLower(reason)
	for _, marker := range []string{
		"video unavailable",
		"private video",
		"has been removed",
		"members-only",
		"age-restricted",
		"not a valid url",
		"unsupported url",
		"does not exist",
		"copyright",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// streamURLsFromOutput reads the URLs a `yt-dlp -g` call printed. One URL is a
// file that carries picture and sound together; two are the separate picture
// and sound a DASH stream offers, in yt-dlp's order (video first). Pure, so
// the parse can be tested without a helper.
func streamURLsFromOutput(stdout, stderr string) (video, audio string, err error) {
	var urls []string
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
			urls = append(urls, line)
		}
	}
	switch len(urls) {
	case 1:
		return urls[0], urls[0], nil
	case 2:
		return urls[0], urls[1], nil
	}
	return "", "", fmt.Errorf("got %d media URLs, want one stream or a picture and its sound (%s)",
		len(urls), streamFailureReason(stderr))
}

// ytDlpGetURL runs one `yt-dlp -g` attempt and returns the media URL of its
// picture. When the attempt printed two URLs, the sound one is remembered for
// the player (rememberStreamAudio).
// Stderr is captured rather than inherited: yt-dlp's errors are the only way to
// tell "no such format" from "network down", and the old code logged neither.
func ytDlpGetURL(ctx context.Context, ytDlpPath string, args []string) (string, error) {
	cmd := hiddenCommandContext(ctx, ytDlpPath, args...)
	cmd.Env = helperToolEnv(ytDlpPath)
	// The one-file helper runs the real yt-dlp as its child, and killing only
	// the process started here left that child extracting on: every attempt
	// that hit its 15 s bound, and every preload Play cancelled, kept a Python
	// process of tens of megabytes alive beside the decoder on a 1 GB device.
	// The run leads its own process group and a cancel stops all of it.
	processGroupConfigure(cmd)
	cmd.Cancel = func() error { return screenChildKill(cmd) }
	// A killed extractor must not keep Wait blocked on a pipe its child still
	// holds open: preload cancels these processes whenever the user presses Play.
	cmd.WaitDelay = 3 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr != nil {
		return "", streamExtractorRunError(ctx, runErr, stderr.String())
	}
	video, audio, err := streamURLsFromOutput(stdout.String(), stderr.String())
	if err != nil {
		return "", err
	}
	rememberStreamAudio("", video, audio)
	rememberStreamReadyAt(video, stdout.String())
	return video, nil
}

// streamExtractorRunError reports the context when JukaHub killed the helper
// for a cancel or timeout. A live context preserves a real process crash.
func streamExtractorRunError(ctx context.Context, runErr error, stderr string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fmt.Errorf("%w (%s)", runErr, streamFailureReason(stderr))
}

// ytDlpURLRunner runs one extraction and returns the media URL. It is a
// parameter so the attempt order can be tested without subprocesses.
type ytDlpURLRunner func(ctx context.Context, args []string) (string, error)

// ytNativeStreamFor is the native fast path. It is a variable so tests can
// stand it down without reaching YouTube.
var ytNativeStreamFor = youtubeNativeStream

// resolveDirectStream asks yt-dlp for a direct media URL, trying the client
// strategies in order: the first that answers gives the picture's URL, and the
// sound's when it came as a second one (streamAudios).
func resolveDirectStream(ctx context.Context, config *Config, ytDlpPath, source string, maxHeight int) (string, bool) {
	return resolveDirectStreamWithRunner(ctx, config, ytDlpPath, source, maxHeight,
		func(ctx context.Context, args []string) (string, error) {
			direct, err := ytDlpGetURL(ctx, ytDlpPath, args)
			if err != nil || !sourceIsYouTube(source) {
				return direct, err
			}
			if streamRefused(ctx, direct) {
				forgetStreamAudio("", direct)
				return "", errors.New("the video server refused the stream URL (HTTP 403)")
			}
			return direct, nil
		})
}

// streamRefused checks a picture URL and its sound. A URL refused inside the
// window yt-dlp reported (available_at) is asked once more after it.
func streamRefused(ctx context.Context, video string) bool {
	refused := func() bool {
		if streamURLRefusedFor(ctx, video) {
			return true
		}
		audio := streamAudioFor(video)
		return audio != "" && streamURLRefusedFor(ctx, audio)
	}
	if !refused() {
		return false
	}
	if streamReadyWait(video) <= 0 || !waitStreamReady(ctx, video) {
		return true
	}
	return refused()
}

// resolveDirectStreamWithRunner is the same resolution with an injected helper
// for tests of cancellation and failure recording.
func resolveDirectStreamWithRunner(ctx context.Context, config *Config, ytDlpPath, source string, maxHeight int, run ytDlpURLRunner) (string, bool) {
	if ytDlpPath == "" || source == "" {
		return "", false
	}
	// The default YouTube clients need a JavaScript runtime; a managed helper
	// without one gets the pinned QuickJS-NG started in the background here,
	// ready for a later attempt or play (JH-5KHFBS, JH-BVK7BP).
	ytdlpJSRuntimePrepare(ctx, config, ytDlpPath, source)
	// A QuickJS runtime next to the helper is named on the attempts that want
	// it (ytdownload.go); the first pair attempt runs without it because the
	// runtime makes the same extraction several times slower (JH-BVK7BP).
	// The user's own arguments come last and win over both.
	direct, err := resolveWithRunner(ctx, source, maxHeight,
		ytDlpExtraArgsSlice(config), ytDlpJSRuntimeArgs(ytDlpPath), run)
	if err == nil {
		// Remember the pair under the page too, so a forget of the page drops
		// its sound as well (forgetDirectStream).
		rememberStreamAudio(source, direct, streamAudioFor(direct))
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return "", false // Play or navigation cancelled this helper
		}
		logWarn("stream", "could not stream %s: %v", sanitizeLogURL(source), err)
		// The download that follows reports the failure; this is what it
		// reads when its own stderr does not explain it.
		noteStreamResolveFailure(source, err.Error())
		// A stale extractor is the usual reason a card resolves no stream and
		// every play falls through to a download (ytdlp_update.go). Start the
		// update here, before the download succeeds and the failure is gone.
		ytdlpNoteStreamFailure(config, source, err.Error())
		return "", false
	}
	return direct, true
}

// resolveWithRunner tries each strategy in turn. It stops early when YouTube
// says the video is unplayable, or when the caller's context expires.
// runtimeArgs is the QuickJS pair the helper should be told about
// ("--js-runtimes quickjs:…"), or nil when none is installed. An attempt marked
// bare leaves it out even when it is there.
func resolveWithRunner(ctx context.Context, source string, maxHeight int, extraArgs, runtimeArgs []string, run ytDlpURLRunner) (string, error) {
	base := []string{
		"--print", "urls",
		"--print", "available_at=%(requested_formats.:.available_at)s %(available_at)s",
		"--no-warnings",
		"--no-playlist",
		"--no-check-certificate",
		"--geo-bypass",
		"--user-agent", streamUserAgent,
	}
	attempts := streamAttempts(maxHeight, len(runtimeArgs) > 0)
	if !sourceIsYouTube(source) {
		attempts = siteStreamAttempts(maxHeight)
	}
	var lastErr error
	for _, attempt := range attempts {
		if ctx.Err() != nil {
			break
		}
		if streamMethodBenched(source, attempt.name) || (attempt.timeout > 0 && isStreamPrefetch(ctx)) {
			continue
		}
		// One capacity hint, not a sum of three: appending grows the slice for
		// the handful of extra arguments and no integer expression is needed.
		args := make([]string, 0, len(base))
		args = append(args, base...)
		args = append(args, attempt.args...)
		if !attempt.bare {
			args = append(args, runtimeArgs...)
		}
		// Config-provided args come last so a user's cookies or API key win
		// over the defaults above.
		args = append(args, extraArgs...)
		// "--" ends the option list: the source is always an operand, even
		// when it starts with a dash.
		args = append(args, "--", source)

		limit := streamAttemptTimeout
		if attempt.timeout > 0 {
			limit = attempt.timeout
		}
		attemptCtx, cancel := context.WithTimeout(ctx, limit)
		started := time.Now()
		direct, err := run(attemptCtx, args)
		took := time.Since(started).Round(100 * time.Millisecond)
		attemptErr := attemptCtx.Err()
		cancel()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr // the caller ended this resolution
		}
		if err == nil {
			logDebug("stream", "resolved %s with %s in %v", sanitizeLogURL(source), attempt.name, took)
			noteStreamMethod(source, attempt.name)
			return direct, nil
		}
		if attemptErr != nil {
			err = attemptErr // deadline's SIGKILL is a timeout, not a crash
		}
		lastErr = fmt.Errorf("%s: %w", attempt.name, err)
		logWarn("stream", "%s failed for %s after %v: %v", attempt.name, sanitizeLogURL(source), took, err)
		// "Video unavailable" can be one client's answer only (the default one
		// has no "made for kids" videos), so the other methods still get asked.
		if streamFailureFatal(err.Error()) && !strings.Contains(strings.ToLower(err.Error()), "video unavailable") {
			return "", lastErr
		}
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if lastErr == nil {
		lastErr = errors.New("every streaming method was refused")
	}
	return "", lastErr
} // streamableSource returns a URL ffmpeg can read directly, using the cache when
// possible. Direct stream links (RTSP, HLS, progressive files) are used as-is.
// resolveStreamSource resolves a source to a direct URL. Every entry point that
// needs a stream goes through here so prefetching benefits from the fast path.
//
// The fastest method leads: the native Android player call asks for the muxed
// MP4 (format 18, 360p) in one request, where a helper process takes seconds
// just to unpack on the handheld. It stays out of the way, and runs last
// instead, when the user picked a quality for this video (it only has 360p) or
// configured cookies (it does not send them).
func resolveStreamSource(ctx context.Context, config *Config, ytDlpPath, source string, height int) (string, bool) {
	nativeFirst := videoQualityOverrideFor(source) == 0 && len(ytDlpExtraArgsSlice(config)) == 0
	if nativeFirst {
		if direct, ok := resolveNativeStream(ctx, source, height); ok {
			return direct, true
		}
	}
	if direct, ok := resolveDirectStream(ctx, config, ytDlpPath, source, height); ok {
		return direct, true
	}
	if !nativeFirst {
		if direct, ok := resolveNativeStream(ctx, source, height); ok {
			return direct, true
		}
	}
	// Nothing left: the next play starts from the first method again.
	if ctx.Err() == nil && !isStreamPrefetch(ctx) {
		forgetStreamMethods(source)
	}
	return "", false
}

// resolveNativeStream is the native method: YouTube only, skipped once it has
// given this video a stream that would not play.
func resolveNativeStream(ctx context.Context, source string, height int) (string, bool) {
	id := youtubeVideoID(source)
	if id == "" || ctx.Err() != nil || streamMethodBenched(source, streamNativeMethod) || !ytNativeAllowed() {
		return "", false
	}
	direct, ok := ytNativeStreamFor(ctx, id, height)
	// Its own check reads the first kilobyte only; some URLs stop after 1 MiB.
	if !ok || streamURLRefusedFor(ctx, direct) {
		return "", false
	}
	forgetStreamAudio(source, direct)
	noteStreamMethod(source, streamNativeMethod)
	logDebug("stream", "resolved %s with %s", sanitizeLogURL(source), streamNativeMethod)
	return direct, true
}

func streamableSource(ctx context.Context, config *Config, ytDlpPath, source string) (string, bool) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", false
	}
	height := effectivePlaybackMaxHeight(config, source)
	if direct, ok := cachedDirectStreamFor(source, height); ok {
		return direct, true
	}
	if isDirectStreamURL(source) {
		rememberDirectStream(source, source, height)
		return source, true
	}
	if video, audio, _, ok := lunarxResolvePlayable(ctx, source, height); ok {
		rememberStreamAudio(source, video, audio)
		rememberDirectStream(source, video, height)
		return video, true
	}
	// Only the Lunar resolver can read these pages; yt-dlp cannot.
	if lunarxSourceURL(source) {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, streamResolveBudget)
	defer cancel()
	// If the card was already being prefetched, wait for that extraction
	// instead of killing it and paying for a second one: the prefetch job
	// writes its URL and probe here when it finishes.
	if direct, ok := waitPrefetchedStream(ctx, source, height); ok {
		return direct, true
	}
	// The native client answers in ~150 ms over a warm session where the
	// extractor needs ~4 s, and stands down after a refusal so a network where
	// YouTube's bot check fires pays for the attempt once, not on every play.
	direct, ok := resolveStreamSource(ctx, config, ytDlpPath, source, height)
	if !ok {
		return "", false
	}
	rememberDirectStream(source, direct, height)
	return direct, true
}

// probePlayableStream checks that ffprobe can read the stream and reports video
// dimensions. It is deliberately short: a stream that cannot describe itself in
// a few seconds is not worth waiting for, and downloading is the safe fallback.
// The probe result is cached, so the player's own probe of the same URL costs
// nothing instead of a second network round-trip.
func probePlayableStream(ctx context.Context, ffprobePath, url string) bool {
	if ffprobePath == "" {
		return false
	}
	if probePlayableStreamOnce(ctx, ffprobePath, url) {
		return true
	}
	// A refusal inside the window yt-dlp reported (available_at) is the CDN
	// saying "not yet": wait it out and ask once more. A URL that works at
	// once never pays the wait, which used to cost up to 30 s of every play
	// whose format carried one.
	if ctx.Err() != nil || streamReadyWait(url) <= 0 || !waitStreamReady(ctx, url) {
		return false
	}
	return probePlayableStreamOnce(ctx, ffprobePath, url)
}

func probePlayableStreamOnce(ctx context.Context, ffprobePath, url string) bool {
	if snap, ok := cachedProbe(url); ok {
		return snap.width > 0 && snap.height > 0
	}
	// A URL that a previous window already reached is not probed again: the
	// second ffprobe is a second of waiting before the first frame.
	if streamRecentlyReachable(url) {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	fields, err := ffprobeStream(ctx, ffprobePath, url)
	if err != nil {
		// ffprobe failing to describe a URL does not mean the decoder cannot
		// play it: the handheld's build rejected signed googlevideo links while
		// ffmpeg streamed them fine, so every preloaded card was thrown away and
		// the video was downloaded instead. Confirm the CDN accepts the URL
		// before giving up on streaming.
		if probeStreamReachable(ctx, url) {
			rememberStreamReachable(url)
			logWarn("stream", "ffprobe could not describe %s (%v); the CDN accepts it, streaming anyway", sanitizeLogURL(url), err)
			return true
		}
		logWarn("stream", "ffprobe rejected %s: %v", sanitizeLogURL(url), err)
		return false
	}
	if fields.width <= 0 || fields.height <= 0 {
		logDebug("stream", "ffprobe found no video stream in %s", sanitizeLogURL(url))
		return false
	}
	rememberProbe(url, fields)
	return true
}

// streamReachTTL mirrors the probe cache: a URL the CDN accepted stays trusted
// for the same short window.
const streamReachTTL = 2 * time.Minute

var (
	streamReachMu sync.Mutex
	streamReach   = map[string]time.Time{}
)

// streamRecentlyReachable reports whether the CDN answered for this URL.
func streamRecentlyReachable(url string) bool {
	key := streamResolutionKey(url)
	if key == "" {
		return false
	}
	streamReachMu.Lock()
	defer streamReachMu.Unlock()
	at, ok := streamReach[key]
	if !ok {
		return false
	}
	if time.Since(at) > streamReachTTL {
		delete(streamReach, key)
		return false
	}
	return true
}

// rememberStreamReachable notes that the CDN served a range of this URL.
func rememberStreamReachable(url string) {
	key := streamResolutionKey(url)
	if key == "" {
		return
	}
	streamReachMu.Lock()
	streamReach[key] = time.Now()
	streamReachMu.Unlock()
}

// probeStreamReachable fetches the first kilobyte of a resolved stream with the
// same client identity yt-dlp used. A 200/206 carrying a media type proves the
// signed URL is live even when ffprobe cannot open it.
func probeStreamReachable(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", streamUserAgent)
	req.Header.Set("Range", "bytes=0-1023")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	prefix, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return false
	}
	ctype := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.HasPrefix(ctype, "video/") || strings.HasPrefix(ctype, "audio/") ||
		strings.HasPrefix(ctype, "application/mp4") || strings.Contains(ctype, "octet-stream") {
		return true
	}
	// An HLS manifest is a valid live stream, not a media file: the CDN
	// answers with an Apple playlist type (or a bare #EXTM3U body).
	if mediaRelayIsPlaylistType(ctype) {
		return true
	}
	head := bytes.TrimPrefix(prefix, []byte(mediaRelayBOM))
	head = bytes.TrimLeft(head, " \t\r\n")
	return bytes.HasPrefix(head, []byte("#EXTM3U"))
}

// isHTTPMediaURL reports whether a source is fetched over HTTP(S), where the
// client identity matters to the CDN.
func isHTTPMediaURL(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// localPlayableFile only treats a real media file path as local. A page URL or
// an arbitrary filename from remote metadata must not become a filesystem read.
func localPlayableFile(source string) bool {
	if !filepath.IsAbs(source) || (!isMediaFile(source) && !isAudioFile(source)) {
		return false
	}
	info, err := statUserFile(source)
	return err == nil && info.Mode().IsRegular()
}

// tryStreamPlayback starts the embedded player on a direct stream. started is
// false when the caller should fall back to downloading the file with yt-dlp;
// cancelled is true when the user backed out while the stream was resolving, in
// which case falling back would start a download they just declined.
func tryStreamPlayback(ctx context.Context, config *Config, ytDlpPath, url string, startSec float64) (started, cancelled bool) {
	// A file on the SD card never needs a download round-trip.
	if localPlayableFile(url) {
		startEmbeddedPlayback(config, url, startSec, false)
		return true, false
	}
	_, wasCached := cachedDirectStream(url)
	direct, ok := streamableSource(ctx, config, ytDlpPath, url)
	if !ok {
		return false, ctx.Err() != nil
	}
	// A stream of this page — or two in a row of any — would not open a moment
	// ago (videorecover.go): the download is how it plays, so it goes there now
	// instead of after another failed attempt. A playlist stream is still
	// tried: a live one has no file to download.
	if mediaStreamSkipped(url, time.Now()) && !mediaIsHLS(direct) {
		reason := streamResolveFailure(url)
		if reason == "" {
			reason = "a recent stream of this or another YouTube video never opened"
		}
		logWarn("stream", "downloading %s instead of streaming: %s", sanitizeLogURL(url), reason)
		return false, false
	}
	ffprobePath := ""
	if config != nil {
		ffprobePath = getToolPath("ffprobe", config)
	}
	// A URL that will not open is replaced: first a fresh one if this one sat
	// in the cache and may have expired, then one from each remaining method.
	for tries := 0; !probePlayableStream(ctx, ffprobePath, direct); tries++ {
		forgetDirectStream(url)
		if ctx.Err() != nil || tries >= 6 {
			return false, ctx.Err() != nil
		}
		if !(wasCached && tries == 0) && !rejectStreamMethod(url) {
			return false, false
		}
		if direct, ok = streamableSource(ctx, config, ytDlpPath, url); !ok {
			return false, ctx.Err() != nil
		}
	}
	logDebug("stream", "playing %s directly (no download)", sanitizeLogURL(url))
	startEmbeddedPlayback(config, direct, startSec, false)
	return true, false
}

// videoStreamPreloaded reports whether Play on this source will start without
// waiting for yt-dlp: its stream URL is already resolved (the background
// prefetch followed the focus ring) or the source is playable as-is. The media
// lists draw a lightning bolt and tint the title for these.
func videoStreamPreloaded(url string) bool {
	url = strings.TrimSpace(url)
	if url == "" {
		return false
	}
	if isDirectStreamURL(url) {
		return true
	}
	// A page that will be downloaded first does not start at once, whatever
	// the cache holds (videorecover.go).
	if mediaStreamSkipped(url, time.Now()) {
		return false
	}
	_, ok := cachedDirectStream(url)
	return ok
}

// --- Preparing a video -------------------------------------------------------
//
// Pressing Play on a cold card spends seconds in yt-dlp before the decoder has
// anything to show. The media screens put up a modal spinner for that window and
// ignore navigation, so the handheld cannot scroll off the item the user just
// chose (the grid used to keep moving behind a black player). B cancels.

type videoPrepareState struct {
	active bool
	seq    uint64
	title  string
	cancel context.CancelFunc
}

var (
	videoPrepareMu sync.Mutex
	videoPrepare   videoPrepareState
)

// beginVideoPrepare starts (or replaces) the loading state and returns the
// context the resolution must honour plus a sequence number for finishing.
func beginVideoPrepare(title string) (uint64, context.Context) {
	return beginVideoPrepareSource(title, "")
}

// beginVideoPrepareSource is beginVideoPrepare for a known page: the in-flight
// prefetch job for that page is kept, because this play will join it instead of
// extracting the same video twice. Every other background job is cancelled so
// the pressed video has the handheld to itself.
func beginVideoPrepareSource(title, source string) (uint64, context.Context) {
	// The batch preload is cancelled here: the video the user is waiting for
	// must not share the handheld with a background extraction.
	cancelPrefetchWorkExcept(source)
	videoPrepareMu.Lock()
	if videoPrepare.cancel != nil {
		videoPrepare.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	videoPrepare.seq++
	videoPrepare.active = true
	videoPrepare.title = strings.TrimSpace(title)
	videoPrepare.cancel = cancel
	seq := videoPrepare.seq
	videoPrepareMu.Unlock()
	return seq, ctx
}

// beginVideoPrepareIfIdle starts the loading state only when no other load is
// running, so a background recovery (videorecover.go) cannot cancel a press
// the user just made. ok is false when a load is already active.
func beginVideoPrepareIfIdle(title string) (seq uint64, ctx context.Context, ok bool) {
	cancelPrefetchWork()
	videoPrepareMu.Lock()
	if videoPrepare.active {
		videoPrepareMu.Unlock()
		return 0, nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	videoPrepare.seq++
	videoPrepare.active = true
	videoPrepare.title = strings.TrimSpace(title)
	videoPrepare.cancel = cancel
	seq = videoPrepare.seq
	videoPrepareMu.Unlock()
	return seq, ctx, true
}

// finishVideoPrepare clears the loading state for this attempt. An older
// attempt finishing late must not clear a newer one's spinner.
func finishVideoPrepare(seq uint64) {
	videoPrepareMu.Lock()
	if videoPrepare.seq == seq {
		if videoPrepare.cancel != nil {
			videoPrepare.cancel()
		}
		videoPrepare = videoPrepareState{seq: seq}
	}
	videoPrepareMu.Unlock()
}

// videoPrepareIsCurrent reports whether seq is still the newest prepare, i.e.
// no other load has started since it did. A cancelled prepare keeps its
// sequence, so the attempt that cancelled it is still the current one; a newer
// play or quality switch bumps it and inherits everything the row shows.
func videoPrepareIsCurrent(seq uint64) bool {
	videoPrepareMu.Lock()
	defer videoPrepareMu.Unlock()
	return videoPrepare.seq == seq
}

// videoPrepareActive reports whether a video is being resolved.
func videoPrepareActive() bool {
	videoPrepareMu.Lock()
	defer videoPrepareMu.Unlock()
	return videoPrepare.active
}

// videoPrepareStatus returns the active state and the title being loaded.
func videoPrepareStatus() (bool, string) {
	videoPrepareMu.Lock()
	defer videoPrepareMu.Unlock()
	return videoPrepare.active, videoPrepare.title
}

// cancelVideoPrepare stops the pending resolution (B / Esc). It reports whether
// anything was in flight.
func cancelVideoPrepare() bool {
	videoPrepareMu.Lock()
	defer videoPrepareMu.Unlock()
	if !videoPrepare.active {
		return false
	}
	if videoPrepare.cancel != nil {
		videoPrepare.cancel()
	}
	videoPrepare = videoPrepareState{seq: videoPrepare.seq}
	return true
}

// cancelVideoPrepareSeq is cancelVideoPrepare for one prepare only: a newer
// load that began meanwhile is left alone (ytdownload_bg.go).
func cancelVideoPrepareSeq(seq uint64) bool {
	videoPrepareMu.Lock()
	defer videoPrepareMu.Unlock()
	if !videoPrepare.active || videoPrepare.seq != seq {
		return false
	}
	if videoPrepare.cancel != nil {
		videoPrepare.cancel()
	}
	videoPrepare = videoPrepareState{seq: seq}
	return true
}

// resolvePlaybackTools resolves the helper tools one load needs: yt-dlp to
// extract the stream, ffmpeg to decode it, and ffprobe for the duration/fps it
// can supply. Missing tools are downloaded here, which on a cold card is the
// slowest part of a first play — so the resolve honours ctx and stops when the
// user cancels, and it names the tool that was missing so the caller can say
// which one in its message.
func resolvePlaybackTools(ctx context.Context, config *Config) (ytDlpPath, missing string, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ytDlpPath, err = helperToolPathCtx(ctx, "yt-dlp", config)
	if err != nil {
		return "", "yt-dlp", err
	}
	if _, err := helperToolPathCtx(ctx, "ffmpeg", config); err != nil {
		return "", "ffmpeg", err
	}
	// ffprobe only supplies duration/fps; probeVideoInfo falls back to safe
	// defaults, so a missing ffprobe must not block playback.
	if _, err := helperToolPathCtx(ctx, "ffprobe", config); err != nil {
		logDebug("playback", "ffprobe unavailable, using defaults: %v", err)
	}
	return ytDlpPath, "", nil
}

// playbackOutcome is what one load attempt did. It replaces the pair of booleans
// resolveAndStartPlayback used to return: both read the same at a call site, and
// swapping them silently turned a cancelled load into a failed link, which is
// then painted red in the stream library.
type playbackOutcome int

const (
	// playbackNotTried means the link was never reached — the load was
	// cancelled, or the helper tools could not be resolved. It says nothing
	// about the link itself.
	playbackNotTried playbackOutcome = iota
	// playbackAttemptFailed means the link was tried and nothing played.
	playbackAttemptFailed
	// playbackStarted means the picture came back.
	playbackStarted
)

// Played reports whether anything reached the player.
func (o playbackOutcome) Played() bool { return o == playbackStarted }

// Tried reports whether the link itself was attempted, so a caller can tell a
// dead channel from a cancelled or misconfigured load.
func (o playbackOutcome) Tried() bool { return o != playbackNotTried }

// resolveAndStartPlayback is the work behind a load: resolve the tools under the
// caller's prepare context, stream the source where ffmpeg can read it directly,
// and fall back to downloading the file. It always clears the loading state it
// was handed — by sequence, so a slow older attempt cannot clear a newer one —
// and reports what became of the link.
//
// Callers begin the modal state before calling this and before resolving any
// tool, so the whole wait, tool download included, is modal from the press and B
// cancels all of it. Three callers exist and they must stay in step: Play
// (playVideoInfo), the quality switch, which re-resolves the same stream at a
// new ceiling, and a Watch Party room's video (partyLoadRemote), which opens
// the page the room's host played at the room's position.
func resolveAndStartPlayback(prepareSeq uint64, prepareCtx context.Context, config *Config, url string, startSec float64, logLabel string) playbackOutcome {
	// A file on the card (a download played from Media, a resumed Continue
	// card) needs the decoder only. Resolving yt-dlp first made a downloaded
	// video unplayable offline whenever the extractor was not installed yet.
	if mediaPageIsLocalFile(url) {
		if _, err := helperToolPathCtx(prepareCtx, "ffmpeg", config); err != nil {
			finishVideoPrepare(prepareSeq)
			if prepareCtx.Err() != nil {
				return playbackNotTried
			}
			logError("streaming", "%s: ffmpeg unavailable: %v", logLabel, err)
			showToast(toolUnavailableMessage("ffmpeg", err), ToastError())
			return playbackNotTried
		}
		finishVideoPrepare(prepareSeq)
		if prepareCtx.Err() != nil {
			return playbackNotTried
		}
		startEmbeddedPlayback(config, url, startSec, false)
		return playbackStarted
	}
	// With CC on, a YouTube video's captions start now, beside the resolve,
	// so the first line comes with the first frame (videocaptions.go).
	subtitlePrefetchStart(config, url)
	var ytDlpPath, missing string
	var err error
	if (isDirectStreamURL(url) || lunarxSourceURL(url)) && !toolPathRunnable(getToolPath("yt-dlp", config)) {
		// A direct stream (a home media server, a free film through the
		// proxy, a live channel) needs only ffmpeg: yt-dlp would only be the
		// download fallback, and fetching it first kept a home server's film
		// from playing without the internet.
		missing = "ffmpeg"
		_, err = helperToolPathCtx(prepareCtx, "ffmpeg", config)
	} else {
		ytDlpPath, missing, err = resolvePlaybackTools(prepareCtx, config)
	}
	if err != nil {
		finishVideoPrepare(prepareSeq)
		if prepareCtx.Err() != nil {
			logDebug("stream", "%s: load cancelled while resolving %s", logLabel, missing)
			return playbackNotTried
		}
		logError("streaming", "%s: %s unavailable: %v", logLabel, missing, err)
		showToast(toolUnavailableMessage(missing, err), ToastError())
		return playbackNotTried
	}
	if prepareCtx.Err() != nil {
		finishVideoPrepare(prepareSeq)
		logDebug("stream", "%s: load cancelled for %s", logLabel, sanitizeLogURL(url))
		return playbackNotTried
	}

	logDebug("streaming", "%s: url=%q yt-dlp=%q", logLabel, sanitizeLogURL(url), ytDlpPath)
	// Stream straight from the CDN when possible: ffmpeg reads the media URL
	// directly, so the first frame arrives without waiting for a full download.
	// Anything ffmpeg cannot open falls back to the download path.
	started, cancelled := tryStreamPlayback(prepareCtx, config, ytDlpPath, url, startSec)
	if cancelled {
		finishVideoPrepare(prepareSeq)
		logDebug("stream", "%s: preparation cancelled for %s", logLabel, sanitizeLogURL(url))
		return playbackNotTried
	}
	if started {
		finishVideoPrepare(prepareSeq)
		return playbackStarted
	}
	if ytDlpPath == "" {
		// A direct stream that did not open, with no yt-dlp to download it.
		finishVideoPrepare(prepareSeq)
		logDebug("stream", "%s: %s did not open and yt-dlp is not installed", logLabel, sanitizeLogURL(url))
		showToast("This video did not open — is its server still on?", ToastError())
		return playbackAttemptFailed
	}
	// Every streaming strategy failed: this is the slow path, and it is worth
	// saying so in the log next to the reasons logged above.
	logDebug("stream", "%s: no direct stream for %s; downloading the file instead", logLabel, sanitizeLogURL(url))
	// The card stays up for the download and is cleared by playWithTempFile once
	// the player overlay can report progress. The download honours prepareCtx, so
	// B does not leave a download running invisibly behind a screen the user
	// already left.
	// The download reports whether playback actually started. This used to
	// answer "did the context survive", so a failed or empty download counted
	// as a play: it entered the recently-played list, and the stream library
	// would have painted that channel green.
	if playWithTempFile(prepareCtx, config, ytDlpPath, url, startSec, prepareSeq) {
		return playbackStarted
	}
	if prepareCtx.Err() != nil {
		// B during the download, or a newer load: not the link's fault. (The
		// download's own time cap ends an attempt, not the prepare.)
		return playbackNotTried
	}
	return playbackAttemptFailed
}

// toolPathRunnable reports whether a resolved tool path is a real executable.
// getToolPath returns the bare name when the tool is not installed (so callers
// can report it), and running that bare name would fail on every card.
func toolPathRunnable(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false
	}
	if strings.ContainsAny(trimmed, `/\\`) {
		st, err := os.Stat(trimmed)
		return err == nil && !st.IsDir()
	}
	_, err := exec.LookPath(trimmed)
	return err == nil
}

// --- Preloading --------------------------------------------------------------
//
// Preloading resolves a window of cards ahead of the focus ring so the
// lightning-bolt marker means what it says: Play starts the video instead of
// waiting for an extractor.
//
// It runs a small pool of ONE JOB PER LINK: two extractors on a handheld, three
// elsewhere. A single process walking the whole window looks cheaper, but it
// makes the fourth card wait for the first three, and that queue is exactly
// where preloading stopped keeping up on a TrimUI. Per-link jobs mean each card
// is marked as soon as its own extraction finishes, in whatever order that is.
//
// The pool is hard-bounded so the app can never be buried in yt-dlp processes:
// at most prefetchWorkerCount() children exist at any moment across every
// window, each has a fixed budget, its process is killed when the context is
// cancelled, and a slot is only released when its child has really exited.
// Windows overlap so a new one is not stuck behind the previous window's
// budget, but a window never kills the extractions it already started: on the
// handheld those were routinely the cards that ended up being played. Pressing
// Play cancels every other card's job and keeps the one for the pressed card,
// so the play joins that extraction instead of starting a second yt-dlp.

const (
	// prefetchSettleDelay lets a burst of navigation finish before work starts;
	// resolving a window the user already scrolled past is pure waste.
	prefetchSettleDelay = 250 * time.Millisecond
	// prefetchRetryDelay is how long a queued window waits while the video the
	// user pressed Play on is still being resolved.
	prefetchRetryDelay = 400 * time.Millisecond
	// prefetchWindowMax bounds how many links one window may queue.
	prefetchWindowMax = 8
	// prefetchMemoryFloorMB keeps preloading off a device that is already tight
	// on RAM: yt-dlp needs tens of megabytes next to the decoder and the UI.
	prefetchMemoryFloorMB = 200
	// prefetchSingleWorkerMB is the free-memory band where only one extractor
	// runs, so a device with the decoder already loaded never runs two.
	prefetchSingleWorkerMB = 420
	// prefetchJobBudget bounds one link, including its retry attempts.
	prefetchJobBudget = 45 * time.Second
)

// prefetchMemoryOK reports whether there is room for a helper process next to
// the UI and the decoder. Non-Linux hosts always pass: the floor is about the
// handheld, not the dev machine.
func prefetchMemoryOK() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	return freeMemoryMB() >= prefetchMemoryFloorMB
}

// freeMemoryMB is the available RAM in MB, or a value that never blocks preload
// when /proc/meminfo cannot be read.
func freeMemoryMB() uint64 {
	info := readProcMeminfo()
	if info.MemTotal == 0 {
		return ^uint64(0)
	}
	return info.MemAvail / 1024
}

// prefetchWorkerCount is how many extractors may run at once. Handhelds get two:
// one keeps the focused card fast while the other works ahead, and two Python
// builds still fit beside the decoder on a 1 GB device.
func prefetchWorkerCount() int {
	limit := 3
	if IsTrimuiDevice() || P().IsHandheld() {
		limit = 2
	}
	if runtime.GOOS == "linux" && freeMemoryMB() < prefetchSingleWorkerMB && limit > 1 {
		limit = 1
	}
	return limit
}

var (
	prefetchMu         sync.Mutex
	prefetchPending    []string
	prefetchConfig     *Config
	prefetchGen        uint64
	prefetchWorkerOnce sync.Once
	prefetchWake       = make(chan struct{}, 1)

	// prefetchWindows holds the cancel func of every window still running.
	// Play cancels all of them; a newer window does not, because the
	// extractions already in flight are for the cards around the same focus
	// ring and killing them threw away the seconds spent on them.
	prefetchWindows   = map[uint64]context.CancelFunc{}
	prefetchWindowSeq uint64

	// prefetchSlotPool is one process-wide bound shared by every window, so
	// overlapping windows cannot double the number of yt-dlp children on a
	// handheld with 1 GB of RAM.
	prefetchSlots     chan struct{}
	prefetchSlotsOnce sync.Once

	// prefetchJobs holds one running job per source. Play joins the job for
	// the card it opens (waitPrefetchedStream) instead of cancelling it.
	prefetchJobs = map[string]*prefetchJob{}
)

// prefetchJob is one source being resolved in the background. done closes after
// the job has resolved, probed and cached its result (or failed).
type prefetchJob struct {
	source string
	cancel context.CancelFunc
	done   chan struct{}
}

func registerPrefetchJob(source string, cancel context.CancelFunc) *prefetchJob {
	job := &prefetchJob{source: source, cancel: cancel, done: make(chan struct{})}
	prefetchMu.Lock()
	prefetchJobs[source] = job
	prefetchMu.Unlock()
	return job
}

func unregisterPrefetchJob(job *prefetchJob) {
	if job == nil {
		return
	}
	prefetchMu.Lock()
	if prefetchJobs[job.source] == job {
		delete(prefetchJobs, job.source)
	}
	prefetchMu.Unlock()
}

// waitPrefetchedStream waits for an in-flight prefetch job of source and
// returns the URL it cached. A missing job costs nothing.
func waitPrefetchedStream(ctx context.Context, source string, height int) (string, bool) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", false
	}
	prefetchMu.Lock()
	job := prefetchJobs[source]
	prefetchMu.Unlock()
	if job == nil {
		return cachedDirectStreamFor(source, height)
	}
	logDebug("stream", "joining prefetch for %s", sanitizeLogURL(source))
	select {
	case <-job.done:
	case <-ctx.Done():
		return "", false
	}
	return cachedDirectStreamFor(source, height)
}

// prefetchWindowSize is how many cards ahead of the focus ring are resolved.
func prefetchWindowSize() int {
	if IsTrimuiDevice() || P().IsHandheld() {
		return 6
	}
	return prefetchWindowMax
}

// prefetchFirstResult warms the first search result, which is the card the focus
// ring starts on and therefore the most likely Play.
func prefetchFirstResult(config *Config, videos []VideoInfo) {
	prefetchVideos(config, videos, 0)
}

// prefetchFocusedResult warms the highlighted card and the window behind it.
func prefetchFocusedResult(config *Config, videos []VideoInfo) {
	prefetchVideos(config, videos, focusedResultIndex)
}

// prefetchVideos queues the focused card and the next few after it.
func prefetchVideos(config *Config, videos []VideoInfo, focus int) {
	if len(videos) == 0 {
		return
	}
	if focus < 0 {
		focus = 0
	}
	if focus >= len(videos) {
		focus = len(videos) - 1
	}
	// The window is added only while it fits inside the list, so focus+window
	// is never an unbounded sum; anything past the last card is the end.
	end := len(videos)
	if room := prefetchWindowSize(); room < end-focus {
		end = focus + room
	}
	var urls []string
	for _, v := range videos[focus:end] {
		if u := strings.TrimSpace(v.GetURL()); u != "" {
			urls = append(urls, u)
		}
	}
	prefetchSources(config, urls)
}

// prefetchTargets drops work that would not change a card: sources that are
// already resolved, that just failed, or that are local files. Direct URLs are
// cached on the way so they show the ready mark immediately.
func prefetchTargets(urls []string) []string {
	targets := make([]string, 0, len(urls))
	seen := make(map[string]bool, len(urls))
	now := time.Now()
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		if localPlayableFile(u) {
			continue // a file on the card needs no resolution
		}
		if isDirectStreamURL(u) {
			rememberDirectStream(u, u, 0)
			continue
		}
		if _, ok := cachedDirectStream(u); ok {
			continue
		}
		if streamRecentlyFailed(u) {
			continue
		}
		// It will be downloaded when played (videorecover.go): a stream URL
		// resolved for it now would never be used.
		if mediaStreamSkipped(u, now) {
			continue
		}
		targets = append(targets, u)
	}
	return targets
}

// prefetchSources queues a set of page URLs for background resolution. The
// newest window replaces the queue: the cards around the focus ring are the
// ones the user may actually play.
func prefetchSources(config *Config, urls []string) {
	targets := prefetchTargets(urls)
	if len(targets) == 0 {
		return
	}
	if len(targets) > prefetchWindowMax {
		targets = targets[:prefetchWindowMax]
	}
	prefetchMu.Lock()
	prefetchPending = targets
	prefetchConfig = config
	prefetchGen++
	prefetchMu.Unlock()
	ensurePrefetchWorker()
	select {
	case prefetchWake <- struct{}{}:
	default:
	}
}

func ensurePrefetchWorker() {
	prefetchWorkerOnce.Do(func() { go prefetchWorker() })
}

// prefetchWorker is the only place a window is started. It settles after a
// navigation burst, takes the newest queue, and resolves it with a bounded pool.
func prefetchWorker() {
	for range prefetchWake {
		time.Sleep(prefetchSettleDelay)
		// Never compete with the video the user is waiting for. The queued
		// window is left in place and retried: dropping it here is why the
		// Shorts feed had nothing resolved ahead of the one playing, so every
		// next press waited for yt-dlp again.
		if videoPrepareActive() {
			time.Sleep(prefetchRetryDelay)
			select {
			case prefetchWake <- struct{}{}:
			default:
			}
			continue
		}
		prefetchMu.Lock()
		batch := prefetchPending
		config := prefetchConfig
		gen := prefetchGen
		prefetchPending = nil
		prefetchMu.Unlock()
		if len(batch) == 0 {
			continue
		}
		// Windows overlap: a window waits on the shared slot pool, so the next
		// one can start while an older one's last extractions finish. With one
		// blocking loop the newest window queued behind the previous window's
		// 45 s budget, which is how preloading fell behind on the handheld.
		go prefetchResolveWindow(config, gen, batch)
	}
}

// prefetchSuperseded reports whether a newer window took over while this one was
// running. The newest window wins; old links are dropped rather than finished.
func prefetchSuperseded(gen uint64) bool {
	prefetchMu.Lock()
	defer prefetchMu.Unlock()
	return prefetchGen != gen
}

// registerPrefetchWindow records a running window's cancel func and returns its
// id.
func registerPrefetchWindow(cancel context.CancelFunc) uint64 {
	prefetchMu.Lock()
	defer prefetchMu.Unlock()
	prefetchWindowSeq++
	prefetchWindows[prefetchWindowSeq] = cancel
	return prefetchWindowSeq
}

// unregisterPrefetchWindow forgets a window that finished on its own.
func unregisterPrefetchWindow(id uint64) {
	prefetchMu.Lock()
	delete(prefetchWindows, id)
	prefetchMu.Unlock()
}

// cancelPrefetchWork stops every running window and every child process in it,
// freeing the CPU and the helper processes for the video the user just asked
// for. It is called when playback starts.
func cancelPrefetchWork() {
	cancelPrefetchWorkExcept("")
}

// cancelPrefetchWorkExcept cancels every prefetch window and every running job
// except keepSource, whose result the play that just started will join. The
// windows still stop dispatching, and every other child is killed at once.
func cancelPrefetchWorkExcept(keepSource string) {
	keepSource = strings.TrimSpace(keepSource)
	prefetchMu.Lock()
	draining := make([]context.CancelFunc, 0, len(prefetchWindows))
	for id, cancel := range prefetchWindows {
		draining = append(draining, cancel)
		delete(prefetchWindows, id)
	}
	jobs := make([]context.CancelFunc, 0, len(prefetchJobs))
	for source, job := range prefetchJobs {
		if keepSource != "" && source == keepSource {
			continue
		}
		jobs = append(jobs, job.cancel)
	}
	prefetchMu.Unlock()
	for _, cancel := range draining {
		cancel()
	}
	for _, cancel := range jobs {
		cancel()
	}
}

// prefetchSlotPool returns the shared child-process budget, sized once from the
// device's memory and handheld status.
func prefetchSlotPool() chan struct{} {
	prefetchSlotsOnce.Do(func() {
		prefetchSlots = make(chan struct{}, prefetchWorkerCount())
	})
	return prefetchSlots
}

// prefetchResolveWindow resolves one window with the shared child budget. Each
// link gets its own yt-dlp, so a card is marked the moment its extraction lands
// instead of after the whole window.
func prefetchResolveWindow(config *Config, gen uint64, sources []string) {
	if !prefetchMemoryOK() {
		logDebug("stream", "preload skipped: low memory (%d MB free)", freeMemoryMB())
		return
	}
	ytDlpPath := ""
	ffprobePath := ""
	if config != nil {
		ytDlpPath = getToolPath("yt-dlp", config)
		ffprobePath = getToolPath("ffprobe", config)
	}
	if !toolPathRunnable(ytDlpPath) {
		return
	}
	// A missing ffprobe must not reject every card: with no probe the result is
	// cached as-is, which is what the player falls back to anyway.
	if !toolPathRunnable(ffprobePath) {
		ffprobePath = ""
	}
	prefetchResolveWindowWith(gen, sources, func(ctx context.Context, source string) bool {
		return prefetchResolveOne(ctx, config, ytDlpPath, ffprobePath, source)
	})
}

// prefetchResolveWindowWith is the window's scheduling core, with the resolver
// injected so the cancellation rules can be tested without subprocesses.
func prefetchResolveWindowWith(gen uint64, sources []string, resolve func(context.Context, string) bool) {
	if len(sources) == 0 || resolve == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	windowID := registerPrefetchWindow(cancel)
	defer func() {
		cancel()
		unregisterPrefetchWindow(windowID)
	}()

	slots := prefetchSlotPool()
	var wg sync.WaitGroup
	var resolved int32
	queue := sources

dispatch:
	for len(queue) > 0 {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break dispatch
		}
		if ctx.Err() != nil {
			<-slots
			break
		}
		// Play outranks the rest of this queue; it cancels the context and the
		// jobs below notice within one extraction attempt.
		if videoPrepareActive() {
			<-slots
			break dispatch
		}
		// A newer window took over: stop queueing this window's remaining
		// cards, but let the extractions already running finish. They are for
		// the cards around the same focus ring, and cancelling them is what
		// threw away every window's last results.
		if prefetchSuperseded(gen) {
			<-slots
			break dispatch
		}
		source := queue[0]
		queue = queue[1:]
		if _, ok := cachedDirectStream(source); ok {
			<-slots
			continue
		}
		prefetchMu.Lock()
		_, inFlight := prefetchJobs[source]
		prefetchMu.Unlock()
		if inFlight {
			// Another window is already resolving this card; starting a
			// second helper would only compete with it and duplicate the work.
			<-slots
			continue
		}
		jobCtx, jobCancel := context.WithCancel(context.Background())
		job := registerPrefetchJob(source, jobCancel)
		wg.Add(1)
		go func(source string, ctx context.Context, job *prefetchJob, cancel context.CancelFunc) {
			defer wg.Done()
			defer func() { <-slots }()
			defer func() {
				cancel()
				unregisterPrefetchJob(job)
				close(job.done)
			}()
			if resolve(ctx, source) {
				atomic.AddInt32(&resolved, 1)
			}
		}(source, jobCtx, job, jobCancel)
	}

	// Wait for the jobs already running instead of killing them. Cancelling
	// first ended every window by killing its last prefetchWorkerCount()
	// extractions — on the handheld the card the user was about to play was
	// routinely one of them, so preloading never marked anything. Each job is
	// bounded by prefetchJobBudget and by ctx, so this cannot hang the pool.
	wg.Wait()
	cancel()

	if n := atomic.LoadInt32(&resolved); n > 0 {
		logDebug("stream", "preloaded %d/%s", n, pluralizeCount(len(sources), "card", "cards"))
	}
}

// prefetchResolveOne resolves, checks and caches one link. It never records a
// failure for a cancelled job: a cancelled extraction says nothing about the
// video, and remembering it would hide the card for a whole cooldown.
func prefetchResolveOne(ctx context.Context, config *Config, ytDlpPath, ffprobePath, source string) bool {
	jobCtx, cancel := context.WithTimeout(context.WithValue(ctx, streamPrefetchKey{}, true), prefetchJobBudget)
	defer cancel()

	direct, ok := resolveStreamSource(jobCtx, config, ytDlpPath, source, effectivePlaybackMaxHeight(config, source))
	if ctx.Err() != nil {
		return false // superseded or Play: leave the cache alone
	}
	if !ok || direct == "" {
		rememberStreamFailure(source)
		return false
	}
	// Probing here is what makes Play immediate: the player would otherwise
	// spend the first seconds of the "instant" start waiting for ffprobe.
	if ffprobePath != "" && !probePlayableStream(jobCtx, ffprobePath, direct) {
		if ctx.Err() == nil {
			rememberStreamFailure(source)
		}
		return false
	} // Same ceiling the player will look this source up with.
	rememberDirectStream(source, direct, effectivePlaybackMaxHeight(config, source))
	return true
}
