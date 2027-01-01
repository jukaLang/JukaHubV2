package main

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// ──────────────────────────────────────────────────────────────────────
// Audio player
//
// The player is opened from the Files scene: picking an audio file starts a
// playlist made of every audio file in that folder. Playback decodes with the
// bundled ffmpeg into raw PCM and queues it on the SDL2 device the video
// player already uses (see QueueVideoAudio in sound.go). ffplay used to be
// spawned here, but the bundled ffplay is built against X11 and aborts on the
// handheld, so it was silent on the device.
// ──────────────────────────────────────────────────────────────────────

const (
	visualBars = 32
	visualMaxH = 120
)

// audioFileExtensions are the extensions the playlist accepts. Everything is
// decoded by the bundled ffmpeg, so the list is the set of containers that
// ffmpeg can demux on the handheld: lossless FLAC/WAV/AIFF, DSD (DSF/DFF,
// decoded to PCM) and the usual lossy formats.
var audioFileExtensions = []string{
	".mp3", ".wav", ".ogg", ".m4a", ".m4b", ".flac", ".aac", ".opus", ".wma",
	".aiff", ".aif", ".aifc", // AIFF / AIFF-C, including 24-bit files
	".dsf", ".dff", // DSD streams inside a DSF/DFF container
}

type musicTrack struct {
	Path     string
	Name     string
	Duration float64 // seconds, 0 until ffprobe answers
	// Podcast marks an episode queued from the Podcasts screen, so its
	// external chapters can be shown in the player and its saved copy can be
	// cleaned up after it plays to the end.
	Podcast    bool
	PodcastURL string
}

type musicState struct {
	tracks   []musicTrack
	current  int
	playing  bool
	paused   bool
	volume   float64
	position float64 // seconds into the current track
	duration float64 // seconds, 0 while unknown
	dir      string  // folder the playlist was built from
	bookKey  string  // nonempty when the playlist is one audiobook
	cursor   int     // highlighted playlist row

	// Playback modes and the play-next queue (see musiclibrary.go). The
	// repeat preference survives a restart; the queue does not.
	repeatMode musicRepeatMode
	shuffle    bool
	order      []int // shuffle permutation, rebuilt whenever the list changes
	orderPos   int
	queue      []string // absolute paths waiting to play next
	// MED-7 crossfade: the pre-decoded head of the next track, and the
	// offset a decode that mixed its tail tells the next one to start at.
	crossfade        *musicCrossfadeState
	crossfadeNext    int
	crossfadeOffset  float64
	crossfadeGen     int
	crossfadeLoading int // generation whose next head is being decoded
	queueLen         int // queue length cached for the status line

	// Long-form extras (audiobooks, podcasts).
	speed          float64   // listening speed, 0.75..2 (see audioSpeedSteps)
	sleepUntil     time.Time // zero when no sleep timer is armed
	sleepGen       int       // invalidates a timer armed before the last stop
	lyrics         []lyricLine
	showLyrics     bool
	visualizerFull bool
	lastSave       time.Time // last resume write, to keep SD card writes rare

	// Search panel, screen-off mode and auto-exit timer (musicfeatures.go).
	searchOpen  bool
	searchQuery string
	searchHits  []int
	searchSel   int
	screenOff   bool
	exitUntil   time.Time
	exitGen     int

	// volHold turns a held volume key into a track skip. It is only touched
	// on the event thread, so it needs no lock.
	volHold musicVolumeHold

	visualizer [visualBars]float64

	mu       sync.Mutex
	ready    bool
	gen      int       // bumps on every stop/start so stale decoders stay quiet
	proc     *exec.Cmd // running ffmpeg decoder
	pcmStart float64   // decode offset in seconds
	pcmBytes int64     // bytes decoded since pcmStart
	// pcmLead is what the previous track still had queued when this one
	// started gapless: the position counts from where the listener is.
	pcmLead int64
	rate    int32 // device sample rate of the running decoder
	failRun int   // tracks in a row that ended without any audio
	// mediaRate is the seconds of the track one second of the running
	// decoder's output holds: the speed times the tape speed (musicfx.go).
	mediaRate float64
	// liveURLs are the radio stations played this session (musicMarkLive):
	// Play / Pause is Play / Stop on them (music_transport.go).
	liveURLs map[string]bool
}

var music = musicState{current: -1, volume: 0.8}

// ──────────────────────────────────────────────────────────────────────
// Playlist helpers
// ──────────────────────────────────────────────────────────────────────

// isAudioFile reports whether a file name is handled by the audio player.
func isAudioFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, want := range audioFileExtensions {
		if ext == want {
			return true
		}
	}
	// Game soundtracks, tracker modules and one song of a soundtrack
	// ("x.nsf#3"), chiptune.go.
	return chiptuneIsFile(name)
}

// isAudioURL reports whether a remote URL points at an audio file. The query
// string is dropped first: podcast enclosures routinely end in .mp3?track=...
// and the extension test would otherwise miss them.
func isAudioURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	return isHTTPMediaURL(s) && isAudioFile(s)
}

// audioFilesIn lists the audio files of one folder, sorted by name.
func audioFilesIn(dir string) []FileEntry {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	entries, err := readUserDir(dir)
	if err != nil {
		return nil
	}
	var out []FileEntry
	for _, e := range entries {
		if !e.Type().IsRegular() || !isAudioFile(e.Name()) {
			continue
		}
		out = append(out, FileEntry{Name: e.Name(), Path: filepath.Join(dir, e.Name())})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func sameAudioPath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA == nil && errB == nil {
		return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
	}
	return strings.EqualFold(a, b)
}

// musicLoadPlaylist replaces the playlist with the audio files of dir and
// returns the index of startPath (0 when it is unknown or empty).
func musicLoadPlaylist(dir, startPath string) int {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	files := audioFilesIn(dir)
	tracks := make([]musicTrack, 0, len(files))
	start := 0
	for _, f := range files {
		if startPath != "" && sameAudioPath(f.Path, startPath) {
			start = len(tracks)
		}
		tracks = append(tracks, musicTrack{Path: f.Path, Name: f.Name})
	}
	// A soundtrack with many songs lists them one per row; one opened alone
	// plays as its own album (chiptune.go).
	tracks, start = chiptuneExpandTracks(tracks, start, startPath)

	music.mu.Lock()
	previousPath, previousPos, previousDur := "", 0.0, 0.0
	if music.current >= 0 && music.current < len(music.tracks) {
		previousPath = music.tracks[music.current].Path
		previousPos, previousDur = music.position, music.duration
	}
	prev := musicRetireDecoderLocked()
	// A new list starts with no failures behind it: a count left over from a
	// list where nothing played stopped this one at its first bad track.
	music.failRun = 0
	music.tracks = tracks
	music.dir = dir
	music.bookKey = ""
	music.cursor = start
	music.current = -1
	music.playing = false
	music.paused = false
	music.position = 0
	music.duration = 0
	music.ready = true
	// A new folder invalidates the shuffled walk and anything queued from the
	// previous list; the shuffle preference itself stays on.
	music.order = nil
	music.orderPos = 0
	music.queue = nil
	music.queueLen = 0
	music.mu.Unlock()
	musicKillDecoder(prev)
	musicRememberPosition(previousPath, previousPos, previousDur)
	musicHistoryEnd(previousPath, previousPos, previousDur, false)
	return start
}

// ──────────────────────────────────────────────────────────────────────
// Scene plumbing
// ──────────────────────────────────────────────────────────────────────

// ensureMusicScene returns the index of the audio player scene, adding it to
// the config when the user's jukaconfig.json predates the player.
func ensureMusicScene(config *Config) int {
	if config == nil {
		return -1
	}
	for i, scene := range config.Scenes {
		if scene.Name == "MusicPlayer" {
			return i
		}
	}
	config.Scenes = append(config.Scenes, SceneConfig{
		Name:        "MusicPlayer",
		Icon:        "~",
		Description: "Audio player",
		Background:  "#0B0F17",
	})
	return len(config.Scenes) - 1
}

func openMusicPlayerScene(config *Config) {
	idx := ensureMusicScene(config)
	if idx < 0 {
		return
	}
	if idx != currentSceneIndex {
		changeSceneTo(config, idx)
	}
}

// musicPlayPlaylist installs tracks as the queue and reports whether it did.
// It is the entry point for lists that do not live in a folder — a podcast
// show's episodes, for instance — and leaves the folder empty so the player's
// subtitle does not claim a directory that has nothing to do with the queue.
func musicPlayPlaylist(tracks []musicTrack, start int) bool {
	if len(tracks) == 0 {
		return false
	}
	if start < 0 || start >= len(tracks) {
		start = 0
	}
	// Soundtracks with many songs list them one per row (chiptune.go).
	tracks, start = chiptuneExpandTracks(tracks, start, "")
	music.mu.Lock()
	previousPath, previousPos, previousDur := "", 0.0, 0.0
	if music.current >= 0 && music.current < len(music.tracks) {
		previousPath = music.tracks[music.current].Path
		previousPos, previousDur = music.position, music.duration
	}
	prev := musicRetireDecoderLocked()
	// A new list starts with no failures behind it: a count left over from a
	// list where nothing played stopped this one at its first bad track.
	music.failRun = 0
	music.tracks = append([]musicTrack(nil), tracks...)
	music.dir = ""
	music.bookKey = ""
	music.cursor = start
	music.current = -1
	music.playing = false
	music.paused = false
	music.position = 0
	music.duration = 0
	music.ready = true
	music.order = nil
	music.orderPos = 0
	music.queue = nil
	music.queueLen = 0
	music.mu.Unlock()
	musicKillDecoder(prev)
	musicRememberPosition(previousPath, previousPos, previousDur)
	musicHistoryEnd(previousPath, previousPos, previousDur, false)
	musicShelf.open = false
	musicShelf.fromShelf = false
	// A new list starts with the pad on its rows; a station puts it on Play /
	// Stop afterwards (radioDirPlay, music_transport.go).
	musicCtl.focus = ""
	return true
}

// musicRetireDecoderLocked makes the running decoder stale and hands it back
// to be killed once the lock is released. A new playlist used to only clear
// the playing flag: the old decoder left its read loop with ffmpeg blocked on
// a full pipe, and both sat there until something else started.
func musicRetireDecoderLocked() *exec.Cmd {
	music.gen++
	prev := music.proc
	music.proc = nil
	return prev
}

// musicKillDecoder stops a decoder musicRetireDecoderLocked retired; its own
// goroutine reaps it.
func musicKillDecoder(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// openAudioPlayer starts the file at path and switches to the player, using
// every audio file in its folder as the playlist.
//
// A remote path is not a folder: podcast and radio URLs used to be walked with
// os.ReadDir on the URL's "directory", so an episode click reported "No audio
// files in https://..." and never played. Remote audio now becomes its own
// playlist (or the show's queue when the URL belongs to a subscription).
func openAudioPlayer(config *Config, path string) {
	musicShelf.open = false
	musicShelf.fromShelf = false
	if isHTTPMediaURL(path) {
		if !uiModeStreamOK(path) { // Kid mode: no podcasts or web audio (uimode.go)
			return
		}
		if show, idx, ok := podcastEpisodeLookup(path); ok {
			playPodcastEpisode(config, show, idx)
			return
		}
		tracks := []musicTrack{{Path: path, Name: podcastEpisodeTitleFromURL(path)}}
		musicPlayPlaylist(tracks, 0)
		// A saved channel (Continue, search) is a station: Play / Stop, the
		// pad on it as the player opens (music_transport.go).
		if radioDirSavedSet()[strings.TrimSpace(path)] {
			musicMarkLive(tracks)
		}
		openMusicPlayerScene(config)
		musicPlayTrack(0)
		return
	}
	dir := filepath.Dir(path)
	idx := musicLoadPlaylist(dir, path)
	if len(music.tracks) == 0 {
		showToast("No audio files in "+dir, ToastInfo())
		return
	}
	openMusicPlayerScene(config)
	musicPlayTrack(idx)
}

// openAudioPlayerBrowser opens the player for a folder. It only restarts
// playback when nothing from that folder is playing already.
func openAudioPlayerBrowser(config *Config, dir string) {
	musicShelf.open = false
	musicShelf.fromShelf = false
	if strings.TrimSpace(dir) == "" {
		dir = musicDefaultDir(config)
	}
	music.mu.Lock()
	alreadyPlaying := music.playing && sameAudioPath(music.dir, dir)
	music.mu.Unlock()
	if alreadyPlaying {
		openMusicPlayerScene(config)
		return
	}
	idx := musicLoadPlaylist(dir, "")
	if len(music.tracks) == 0 {
		showToast("No audio files in "+dir, ToastInfo())
		openMusicPlayerScene(config)
		return
	}
	openMusicPlayerScene(config)
	musicPlayTrack(idx)
}

// musicCurrentDir reports the folder the playlist was built from.
func musicCurrentDir() string {
	music.mu.Lock()
	defer music.mu.Unlock()
	return music.dir
}

// musicDefaultDir returns the folder to browse when the player is opened cold:
// the last playlist folder, else the configured Files root (e.g. /media on the
// handheld), else the working directory.
func musicDefaultDir(config *Config) string {
	if dir := musicCurrentDir(); strings.TrimSpace(dir) != "" {
		return dir
	}
	if config != nil {
		if root := strings.TrimSpace(config.Variables.FileExplorerRoot); root != "" {
			if st, err := os.Stat(root); err == nil && st.IsDir() {
				return root
			}
		}
	}
	return "."
}

// musicSceneEnter prepares the player when its scene is opened. An active
// playlist survives leaving and re-entering the scene.
func musicSceneEnter() {
	// The pad starts on the playlist, or on Play / Stop for a station
	// (music_transport.go).
	musicCtlSceneEnter()
	// The iPod layout keeps its own menus (musicpod.go).
	if musicPodActive(appConfig) {
		musicPodEnter(appConfig)
		return
	}
	if musicShelf.open {
		mlibStartScan(appConfig, false)
		return
	}
	music.mu.Lock()
	ready := music.ready
	if music.speed <= 0 {
		music.speed = audioSavedSpeed()
	}
	music.mu.Unlock()
	if ready {
		return
	}
	musicShelf.open = true
	mlibStartScan(appConfig, false)
}

// ──────────────────────────────────────────────────────────────────────
// Transport
// ──────────────────────────────────────────────────────────────────────

// musicPlayTrackHook, when set, replaces the real starter. Tests install one
// so no decoder process is spawned.
var musicPlayTrackHook func(int)

func musicPlayTrack(index int) {
	if musicPlayTrackHook != nil {
		musicPlayTrackHook(index)
		return
	}
	musicPlayTrackNow(index)
}

// musicPlayTrackNext is the step to the next track when one ended by itself:
// gapless, without the click (musicPlayTrackAt).
func musicPlayTrackNext(index int) {
	if musicPlayTrackHook != nil {
		musicPlayTrackHook(index)
		return
	}
	musicPlayTrackAt(index, true)
}

// musicPlayTrackNextAt is the same step for a crossfaded join: the head of the
// next track was already heard, so its decoder starts at offset.
func musicPlayTrackNextAt(index int, offset float64) {
	if musicPlayTrackHook != nil {
		musicPlayTrackHook(index)
		return
	}
	musicPlayTrackAtOffset(index, true, offset)
}

func musicPlayTrackNow(index int) { musicPlayTrackAt(index, false) }

// musicPlayTrackAt starts track index. gapless is the step after a track
// that ended by itself: what it still has queued plays out instead of being
// dropped, the next decoder starts behind it at once (ffmpeg starts well
// within the second the queue holds, so the two meet without a gap), and no
// UI click sounds between them.
func musicPlayTrackAt(index int, gapless bool) {
	musicPlayTrackAtOffset(index, gapless, 0)
}

// musicPlayTrackAtOffset is musicPlayTrackAt for an overlap: the first offset
// media seconds were already heard in the crossfade, so the next decoder starts
// there instead of at the saved place or the top.
func musicPlayTrackAtOffset(index int, gapless bool, offset float64) {
	music.mu.Lock()
	if index < 0 || index >= len(music.tracks) {
		music.mu.Unlock()
		return
	}
	track := music.tracks[index]
	live := music.liveURLs[track.Path]
	bookKey := music.bookKey
	// Each audiobook keeps its own listening speed; music the global one
	// (audioresume.go).
	music.speed = musicListeningSpeed(bookKey)
	previousPath, previousPos, previousDur := "", 0.0, 0.0
	if music.current >= 0 && music.current < len(music.tracks) {
		previousPath = music.tracks[music.current].Path
		previousPos, previousDur = music.position, music.duration
	}
	music.current = index
	music.cursor = index
	music.playing = true
	music.paused = false
	music.duration = track.Duration
	// Keep the shuffled walk aligned with the track that is actually playing:
	// picking a row by hand should continue from that row, not from wherever
	// the old order happened to be.
	if music.shuffle {
		if len(music.order) != len(music.tracks) {
			music.order = buildShuffleOrder(len(music.tracks), index, nil)
			music.orderPos = 0
		} else {
			for i, v := range music.order {
				if v == index {
					music.orderPos = i
					break
				}
			}
		}
	}
	resume := audioStartPosition(musicResumePosition(track.Path), track.Duration)
	if bookKey != "" {
		saved := audioResumePosition(track.Path)
		if saved >= 5 && (track.Duration <= 0 || saved < track.Duration-audioResumeTailSeconds) {
			resume = saved
		}
	}
	if offset > musicCrossfadeSilent {
		// The crossfade already played this much of the track. Do not let a
		// remembered place pull it backwards over the join.
		resume = offset
	}
	music.crossfade = nil
	music.crossfadeNext, music.crossfadeOffset, music.crossfadeGen = 0, 0, 0
	music.position = resume
	music.lyrics = loadLyricsFor(track.Path)
	music.lastSave = time.Now()
	music.mu.Unlock()

	if previousPath != "" && !sameAudioPath(previousPath, track.Path) {
		musicRememberPosition(previousPath, previousPos, previousDur)
		radioICYStop(previousPath)
	}
	if bookKey != "" {
		audioBookRemember(bookKey, track.Path, false)
	}
	// Listening history: the previous listen ends here, this one begins.
	musicHistoryBegin(previousPath, previousPos, previousDur, track.Path, track.Name, resume)

	if gapless && resume <= 0.05 {
		musicStartDecodeGapless(track.Path)
	} else if gapless {
		musicStartDecodeKeep(track.Path, resume, true)
	} else {
		musicStartDecode(track.Path, resume)
		PlayActivateSound()
	}
	if live {
		radioICYWatch(track.Path)
	}
	// Chapters inside one book file (audiobook_chapters.go). A long .m4a or
	// .mp3 outside a book usually has no length yet (0 until ffprobe answers),
	// so it is asked about once the duration probe finds it long.
	longForm := bookKey != "" || track.Duration >= audioResumeLongFormSeconds
	go func(path string) {
		if dur := musicProbeDuration(path); !longForm && dur >= audioResumeLongFormSeconds {
			musicProbeChapters(path, true)
		}
	}(track.Path)
	go musicProbeChapters(track.Path, longForm)
	// No timed .lrc: the lyrics inside the file, or an untimed .lrc (lyrics_embedded.go).
	go lyricsEmbeddedLoad(track.Path)
	// Scrobbling and the servers' play reports follow the player (musicscrobble.go).
	scrobbleStartWatcher()
	// Trophies: a new local track (Play on a stopped one resumes it; podcasts and
	// radio are remote), with its artist when the media library knows the file.
	if !isHTTPMediaURL(track.Path) && (previousPath == "" || !sameAudioPath(previousPath, track.Path)) {
		trophyEvent(tkTrackPlay)
		if m := mlibCurrentModel(); m != nil {
			if i, ok := m.byPath[dlPathKey(track.Path)]; ok {
				trophyEventDistinct(tkArtists, m.items[i].Artist)
			}
		}
	}
}

// musicProbeDuration fills in the track length once ffprobe answers, and
// returns it (0 when unknown). It never triggers a download: a missing
// ffprobe only leaves the duration blank.
func musicProbeDuration(path string) float64 {
	if chiptuneHandles(path) {
		// A soundtrack's length is in its header; ffprobe sees one looping
		// song (chiptune.go).
		return chiptuneProbeTrack(path)
	}
	cfg := appConfig
	if cfg == nil {
		cfg = &Config{}
	}
	probePath := getToolPath("ffprobe", cfg)
	if probePath == "" {
		return 0
	}
	if info, err := os.Stat(probePath); err != nil || info.Size() == 0 {
		return 0
	}
	// Audio (not video): ask ffprobe for the container's length. The video
	// probe selects a video stream, which an audio file has none of, and its
	// frame rate (30) was being mistaken for the duration.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	input := ffmpegReadableInput(probePath, path)
	cmd := hiddenCommandContext(ctx, probePath, "-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1", input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil && ctx.Err() == nil && ffmpegNoteTLSFailure(stderr.String()) {
		if retry := ffmpegReadableInput(probePath, path); retry != input {
			stderr.Reset()
			cmd = hiddenCommandContext(ctx, probePath, "-v", "error",
				"-show_entries", "format=duration",
				"-of", "default=noprint_wrappers=1", retry)
			cmd.Stderr = &stderr
			out, err = cmd.Output()
		}
	}
	if err != nil {
		return 0
	}
	dur := 0.0
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "duration=") {
			if v, perr := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "duration=")), 64); perr == nil && v > 0 {
				dur = v
			}
		}
	}
	if dur <= 0 {
		return 0
	}
	music.mu.Lock()
	if music.current >= 0 && music.current < len(music.tracks) &&
		sameAudioPath(music.tracks[music.current].Path, path) {
		music.tracks[music.current].Duration = dur
		music.duration = dur
		gen, rate, speed := music.gen, music.rate, music.speed
		music.mu.Unlock()
		// A track can start before its length is known. Now that ffprobe has
		// one, the crossfade preloader can decide whether the next head fits.
		// Without the decoder's rate the head would not match its samples.
		if rate > 0 {
			musicCrossfadeStartPreload(path, gen, rate, speed)
		}
		return dur
	}
	for i := range music.tracks {
		if sameAudioPath(music.tracks[i].Path, path) {
			music.tracks[i].Duration = dur
		}
	}
	music.mu.Unlock()
	return dur
}

// musicRememberPosition is audioRememberPosition for the player, except for a
// live stream: an http(s) source with no length has no place to come back to,
// and a saved one made Play after Stop `-ss` that many seconds into the live
// stream. A podcast's place is saved once ffprobe has told its length.
func musicRememberPosition(path string, position, duration float64) {
	if duration <= 0 && isHTTPMediaURL(path) {
		return
	}
	audioRememberPosition(path, position, duration)
}

// musicResumePosition is audioResumePosition, except that an http(s) place
// kept without a length is ignored: a live stream's, which builds before
// 2026-11-17 saved every ten seconds, so Play starts the stream live.
func musicResumePosition(path string) float64 {
	if !isHTTPMediaURL(path) {
		return audioResumePosition(path)
	}
	key := audioResumeKey(path)
	audioPrefs.mu.Lock()
	defer audioPrefs.mu.Unlock()
	audioPrefsLoadLocked()
	if e := audioPrefs.entries[key]; e.Duration > 0 {
		return e.Position
	}
	return 0
}

// musicDecodeHook, when set, replaces the ffmpeg decoder. Tests install one so
// seeking and transport logic can be checked without spawning processes.
var musicDecodeHook func(path string, startSec float64, gen int)

// musicStartDecode runs one ffmpeg decoder for path from startSec. It stops
// whatever was playing before.
func musicStartDecode(path string, startSec float64) {
	musicStartDecodeKeep(path, startSec, false)
}

// musicStartDecodeGapless starts path from its top behind what the previous
// track still has queued (musicPlayTrackAt).
func musicStartDecodeGapless(path string) {
	musicStartDecodeKeep(path, 0, true)
}

// musicStartDecodeKeep is musicStartDecode; keep leaves the queue (and the
// bit-perfect device's) alone, so the previous track's tail plays out first.
func musicStartDecodeKeep(path string, startSec float64, keep bool) {
	lead := int64(0)
	if keep {
		if _, _, queued, _, _, ok := videoAudioClock(); ok {
			lead = queued
		}
		lead += dacExclusiveLeadBytes()
	}
	music.mu.Lock()
	// A radio station tunes in live: a restart part way (speed, equaliser,
	// effects) would hand ffmpeg the seconds listened so far as -ss.
	if music.liveURLs[path] {
		startSec = 0
	}
	music.gen++
	gen := music.gen
	music.pcmBytes = 0
	music.pcmLead = lead
	music.pcmStart = startSec
	music.position = startSec
	// A new decoder generation invalidates any head preloaded for the old
	// one; the new decode starts its own preload when it knows its rate.
	music.crossfade = nil
	music.crossfadeNext, music.crossfadeOffset, music.crossfadeGen = 0, 0, 0
	music.crossfadeLoading = 0
	prev := music.proc
	music.proc = nil
	music.mu.Unlock()

	if prev != nil && prev.Process != nil {
		_ = prev.Process.Kill()
	}
	if !keep {
		ClearVideoAudioQueue()
		dacExclusiveClear()
	}
	// The device is shared with the video player, which pauses it while a
	// video is paused; a song queued into a paused device never plays.
	PauseVideoAudio(false)
	if musicDecodeHook != nil {
		musicDecodeHook(path, startSec, gen)
		return
	}
	go musicDecode(path, startSec, gen)
}

// musicDecode streams decoded PCM into the SDL audio device. It paces itself
// through QueueVideoAudio (which blocks while the queue is full) and honours
// pause without dropping samples.
func musicDecode(path string, startSec float64, gen int) {
	cfg := appConfig
	if cfg == nil {
		cfg = &Config{}
	}
	ffmpegPath, err := helperToolPath("ffmpeg", cfg)
	if err != nil {
		logError("musicplayer", "musicDecode: ffmpeg unavailable: %v", err)
		showToast(toolUnavailableMessage("ffmpeg", err), ToastError())
		return
	}
	// Bit-perfect on a USB DAC: the track's own rate and bits, straight to
	// the DAC (usbdac_bitperfect.go). Anything it cannot take plays below; a
	// soundtrack (chiptune.go) is synthesised and never goes this way.
	if !chiptuneDecodes(path) {
		if bp, ok := dacBitPerfectPlan(path); ok && musicDecodeBitPerfect(ffmpegPath, path, startSec, gen, bp) {
			return
		}
	}
	// The normal route must not be held for a bit-perfect device a previous
	// track left open: nothing would pace this decoder.
	dacExclusiveYieldIfHeld()
	rate := GetVideoAudioRate()
	if rate <= 0 {
		rate = 44100
	}
	music.mu.Lock()
	speed := music.speed
	music.mu.Unlock()
	if speed <= 0 {
		speed = 1
	}
	// Tape Mode's speed reads the track faster or slower too (musicfx.go): the
	// position counts media seconds, so it is part of the rate.
	mediaRate := speed * musicFXTapeFactor()
	// MED-7: ReplayGain is a normal-path feature. The bit-perfect branch has
	// already returned, so its samples stay untouched by definition.
	replayGain := 1.0
	if musicReplayGainAvailable(cfg) && !isHTTPMediaURL(path) && !chiptuneHandles(path) {
		replayGain = musicReplayGainFor(path)
	}
	// An https stream (radio, podcast) reaches the firmware's TLS-less ffmpeg
	// through the loopback relay (ffmpegtls.go).
	args := musicFFmpegArgs(ffmpegReadableInput(ffmpegPath, path), startSec, speed, rate)
	// A soundtrack gets its own input side (libgme with a song and a length,
	// or the SID player on stdin); one this ffmpeg cannot play has been said
	// and counts as a track that played nothing (chiptune_decode.go).
	var chipSetup func(*exec.Cmd)
	if chiptuneDecodes(path) {
		var chipErr error
		if args, chipSetup, chipErr = chiptuneDecodeArgs(ffmpegPath, path, startSec, speed, rate); chipErr != nil {
			musicDecodeEnded(chipErr, path, gen, false)
			return
		}
	}

	cmd := execCommand(ffmpegPath, args...)
	if cmd == nil {
		return
	}
	cmd.Stderr = nil
	if chipSetup != nil {
		chipSetup(cmd)
	}
	// A stream's stderr is kept, and copied to errors.txt as the video
	// decoders' is: it says whether one that ended had timed out (musicstream.go).
	stream := musicNewStreamWatch(path, cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		logError("musicplayer", "musicDecode: stdout pipe: %v", err)
		return
	}
	if err := cmd.Start(); err != nil {
		logError("musicplayer", "musicDecode: start ffmpeg: %v", err)
		showToast("Could not start audio playback", ToastError())
		return
	}

	music.mu.Lock()
	if gen != music.gen {
		music.mu.Unlock()
		// Reaped as well as killed: a quick run of skips left one zombie
		// process behind per skip.
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return
	}
	music.proc = cmd
	music.rate = rate
	music.mediaRate = mediaRate
	music.mu.Unlock()

	// Tape Mode and the stereo effects (musicfx.go); with every effect off it
	// only keeps the stream in whole frames.
	fx := newMusicFXEngine(rate)
	buf := make([]byte, 32*1024)
	// One scratch buffer for the volume-adjusted copy. QueueVideoAudio hands
	// the bytes to SDL, which copies them, so the buffer is free to reuse
	// immediately; allocating 32KB per read was pure GC pressure while music
	// plays for hours.
	pcm := make([]byte, len(buf))
	mixpcm := make([]byte, 0, len(buf))
	var savePos, saveDur float64
	// Crossfade state is local to this decode. musicCrossfadeFor returns the
	// pre-decoded head once the next track's first N seconds are ready; the
	// tests exercise the mixer itself with synthetic buffers.
	var xfade *musicCrossfadeState
	xfadePos, xfadeMixed, xfadePre := 0, 0, 0
	musicCrossfadeStartPreload(path, gen, rate, speed)
	stream.start()
loop:
	for {
		stream.begin()
		n, readErr := stdout.Read(buf)
		stream.end()
		if n > 0 {
			var vol float64
			for {
				music.mu.Lock()
				stale := gen != music.gen || !music.playing
				paused := music.paused
				vol = music.volume
				music.mu.Unlock()
				if stale {
					break loop
				}
				if !paused {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			copy(pcm[:n], buf[:n])
			emit := func(data []byte) {
				if len(data) == 0 {
					return
				}
				if replayGain != 1 {
					musicReplayGainApply(data, replayGain)
				}
				QueueVideoAudio(fx.processS16(data), vol)
			}
			curFrames := n / 4
			if xfade == nil {
				music.mu.Lock()
				if gen == music.gen && music.crossfade != nil && music.duration > 0 {
					xf := music.crossfade
					left := int64(math.Round((music.duration - music.position) * float64(rate) / mediaRate))
					// Start within the chunk that reaches the last N seconds, so
					// the current track still has the whole head left to mix.
					if left >= int64(xf.frames) && left <= int64(xf.frames+curFrames) {
						xfade = xf
						xfadePre = int(left) - xf.frames
					}
				}
				music.mu.Unlock()
			}
			if xfade != nil {
				pre := xfadePre
				xfadePre = 0
				if pre > curFrames {
					pre = curFrames
				}
				emit(pcm[:pre*4])
				next := xfade.head[xfadePos:]
				cur := pcm[pre*4 : n]
				take := len(cur)
				if take > len(next) {
					take = len(next)
				}
				if take > 0 {
					mixpcm = musicCrossfadeMixTo(mixpcm[:0], cur[:take], next[:take], xfadePos/4, xfade.frames)
					emit(mixpcm)
					xfadePos += take
					xfadeMixed += take
				}
				// Once the head is used up the current track is at the end of
				// the overlap. Any bytes after it are the decoder's tail beyond
				// the mixed window; they are dropped rather than played as a
				// second, un-faded tail. The next decoder starts at xfadeMixed.
			} else {
				emit(pcm[:n])
			}

			music.mu.Lock()
			if gen == music.gen {
				music.pcmBytes += int64(n)
				heard := music.pcmBytes - music.pcmLead
				if heard < 0 {
					heard = 0
				}
				elapsed := musicMediaElapsed(music.pcmStart, heard, rate, mediaRate)
				if music.duration <= 0 || elapsed < music.duration {
					music.position = elapsed
				} else {
					music.position = music.duration
				}
				// Persist a long-form position every ten seconds so a crash, a
				// battery pull or a launcher restart does not lose the chapter.
				if time.Since(music.lastSave) > 10*time.Second {
					music.lastSave = time.Now()
					savePos, saveDur = elapsed, music.duration
				}
			}
			music.mu.Unlock()
			if savePos > 0 {
				musicRememberPosition(path, savePos, saveDur)
				savePos = 0
			}
		}
		if readErr != nil {
			break
		}
	}
	stream.stop()
	waitErr := cmd.Wait()
	if xfadeMixed > 0 && xfade != nil {
		music.mu.Lock()
		if gen == music.gen && music.playing {
			music.crossfadeNext = xfade.next
			music.crossfadeOffset = musicMediaElapsed(0, int64(xfadeMixed), rate, mediaRate)
			music.crossfadeGen = gen
		}
		music.mu.Unlock()
	}
	musicDecodeEnded(waitErr, path, gen, stream.stalled(gen))
}

// musicDecodeFinish reaps a decoder whose stream ended and moves on: the next
// track (gapless), a saved place for a cut-short one, or the end of the list.
func musicDecodeFinish(cmd *exec.Cmd, path string, gen int) {
	musicDecodeEnded(cmd.Wait(), path, gen, false)
}

// musicDecodeEnded is musicDecodeFinish once the decoder is reaped. stalled is
// an http(s) input that went quiet until ffmpeg's read timeout (or the stall
// watch) ended it (musicstream.go): ffmpeg exits cleanly after a broken input,
// so without it a podcast cut off at minute 30 counted as finished.
func musicDecodeEnded(waitErr error, path string, gen int, stalled bool) {
	// A station of the dock's internet radio (saverradio.go): one that plays
	// nothing is skipped for the next even under repeat-one, since the list
	// exists to find one that is on the air. Read before music.mu (lock order).
	radio := saverRadioListed(path)
	music.mu.Lock()
	finished := gen == music.gen && music.playing
	// A decode that mixed its tail left the next track and the offset its
	// pre-decoded head reached. Consume it only for this generation.
	xfNext, xfOffset, xfGen := -1, 0.0, -1
	if gen == music.gen {
		xfNext, xfOffset, xfGen = music.crossfadeNext, music.crossfadeOffset, music.crossfadeGen
		music.crossfadeNext, music.crossfadeOffset, music.crossfadeGen = 0, 0, 0
	}
	reachedEnd, cutShort, silent := false, false, false
	stoppedAt, stoppedDur := music.position, music.duration
	podcastURL := ""
	if gen == music.gen {
		music.proc = nil
		music.playing = false
		silent = music.pcmBytes == 0
		if silent {
			music.failRun++
		} else {
			music.failRun = 0
		}
		// A decoder that failed (non-zero exit) well before the known length
		// lost its stream or file part way: a podcast dropping at minute 30
		// of 60 used to count as finished, forget its place and move on to
		// the next episode. A clean exit is the end even when it comes a
		// little early (an estimated VBR length).
		// A track that played nothing did not reach its end either: marking
		// it finished forgot the saved place of an episode that could not
		// even open (offline), and of each one after it as the list advanced.
		if music.duration > 0 && (waitErr != nil || stalled) && !silent &&
			music.position < music.duration-audioResumeTailSeconds {
			cutShort = true
		} else if music.duration <= 0 && stalled && !silent && !radio {
			// A live stream (no length) that went quiet: stopped, not over,
			// so the list does not move on to the next station. The dock's
			// radio does move on: nobody may be awake to press Play.
			cutShort = true
		} else if music.duration > 0 && !silent {
			music.position = music.duration
			reachedEnd = true
		} else if music.bookKey != "" && music.duration <= 0 && waitErr == nil && !silent {
			// A local chapter with no probed duration still has a real end
			// when ffmpeg reaches EOF cleanly.
			reachedEnd = true
		}
		if music.current >= 0 && music.current < len(music.tracks) {
			track := music.tracks[music.current]
			if track.Podcast && track.Path == path {
				podcastURL = track.PodcastURL
			}
		}
	}
	// Where playback goes next: repeat-one restarts the same track, a queued
	// track wins over the folder order, then the shuffled or sequential walk.
	repeatOne := music.repeatMode == musicRepeatOne
	bookKey := music.bookKey
	lastBookTrack := music.current == len(music.tracks)-1
	nextIdx, advance := 0, false
	// Only a decoder that really finished picks the next track: a skip's
	// dying decoder (stale gen) used to pop the play-next queue too, so with
	// tracks queued, Next dropped one of them.
	switch {
	case !finished:
	case cutShort:
		// Stay on the interrupted track; its place is kept below.
	case silent && ((repeatOne && !radio) || music.failRun >= len(music.tracks)):
		// Nothing played: a dead link or an unreadable file. Restarting it,
		// or walking a list in which every entry fails, relaunched ffmpeg
		// every few hundred milliseconds for as long as the app ran.
	case repeatOne && !(silent && radio):
		nextIdx, advance = music.current, true
	default:
		if idx, ok := music.musicPopQueueLocked(); ok {
			nextIdx, advance = idx, true
		} else if idx, ok := music.musicStepLocked(1, true); ok {
			nextIdx, advance = idx, true
		}
	}
	music.mu.Unlock()

	if !finished {
		return
	}
	if cutShort {
		if stoppedDur > 0 {
			musicRememberPosition(path, stoppedAt, stoppedDur)
		} else {
			// A live stream has no place to return to: Play picks it up at its
			// live edge (from a saved place ffmpeg would first skip that much).
			audioForgetPosition(path)
		}
		showToast("Playback stopped early — press Play to resume", ToastWarn())
	}
	if reachedEnd {
		// A finished book or episode starts from the top next time.
		audioForgetPosition(path)
		if bookKey != "" && lastBookTrack && !advance {
			audioBookRemember(bookKey, path, true)
		}
		// An episode that was downloaded for this listen leaves no stale
		// file or finished Downloads row behind.
		if podcastURL != "" {
			podcastEpisodeCleanup(podcastURL, path)
		}
	}
	if advance {
		if xfOffset > musicCrossfadeSilent && xfGen == gen && xfNext == nextIdx {
			// The overlap already played the head of this track; continue from
			// exactly where the mixed samples stopped.
			musicPlayTrackNextAt(nextIdx, xfOffset)
		} else if (waitErr == nil && !silent) || radio {
			// The track played to its end: the next one joins it without a gap.
			// The next radio station does too, without the click: a dead link
			// is skipped quietly, often at night.
			musicPlayTrackNext(nextIdx)
		} else {
			musicPlayTrack(nextIdx)
		}
		return
	}
	// Listening history: the list ran out, or this track stopped short.
	musicHistoryEnd(path, stoppedAt, stoppedDur, reachedEnd)
	switch {
	case radio && !cutShort:
		// The dock's radio list ran out: its next Play tunes in to fresh
		// stations (saverradio.go).
		saverRadioMarkDeadEnd()
		if silent {
			showToast("No radio station answered — press Play to try others", ToastError())
		} else {
			showToast("The radio stopped — press Play to tune in again", ToastInfo())
		}
	case silent && !advance:
		showToast("Could not play this track", ToastError())
	}
	// The end of the list: its last second, still queued, plays out (it used
	// to be cut off here). A failed track's leftovers do not.
	if silent || cutShort {
		ClearVideoAudioQueue()
	}
}

// musicStop halts playback and clears the audio queue.
func musicStop() {
	music.mu.Lock()
	music.gen++
	music.sleepGen++ // a stop cancels any armed sleep timer
	music.sleepUntil = time.Time{}
	proc := music.proc
	music.proc = nil
	music.playing = false
	music.paused = false
	music.pcmBytes = 0
	music.crossfade = nil
	music.crossfadeNext, music.crossfadeOffset, music.crossfadeGen = 0, 0, 0
	music.crossfadeLoading = 0
	path, pos, dur := "", 0.0, 0.0
	if music.current >= 0 && music.current < len(music.tracks) {
		path, pos, dur = music.tracks[music.current].Path, music.position, music.duration
	}
	music.position = 0
	music.mu.Unlock()

	if proc != nil && proc.Process != nil {
		_ = proc.Process.Kill()
	}
	radioICYStop(path)
	ClearVideoAudioQueue()
	// A bit-perfect DAC device goes quiet now and gives the outputs back (a
	// video may be starting); the reopen runs off this thread.
	dacExclusiveClear()
	go dacExclusiveYieldIfHeld()
	// Keep the place for long-form audio; short music is forgotten by the
	// resume rule when it is played again.
	musicRememberPosition(path, pos, dur)
	musicHistoryEnd(path, pos, dur, false)
}

// ──────────────────────────────────────────────────────────────────────
// Long-form playback: speed, sleep timer, lyrics
// ──────────────────────────────────────────────────────────────────────

// musicSetSpeed changes the listening speed and restarts the decoder at the
// same position (ffmpeg's atempo filter is applied at start).
func musicSetSpeed(v float64) float64 {
	// The bit-perfect path is unprocessed by definition, and atempo is a
	// processing step. Rather than silently ignoring the request, say so.
	if musicEQ.bitPerfect {
		showToast("Bit-perfect is on — tempo stays at 1x", ToastInfo())
		music.mu.Lock()
		music.speed = 1
		music.mu.Unlock()
		return 1
	}
	v = audioClampSpeed(v)
	music.mu.Lock()
	if music.speed == v {
		music.mu.Unlock()
		return v
	}
	music.speed = v
	playing := music.playing
	paused := music.paused
	bookKey := music.bookKey
	path, pos := "", 0.0
	if music.current >= 0 && music.current < len(music.tracks) {
		path, pos = music.tracks[music.current].Path, music.position
	}
	music.mu.Unlock()

	audioSaveSpeedFor(bookKey, v) // the book's own speed, or the global one
	if playing && path != "" {
		music.mu.Lock()
		music.paused = paused
		music.mu.Unlock()
		musicStartDecode(path, pos)
	}
	return v
}

// musicCycleSpeed steps through the speed presets. delta is +1 (faster) or -1
// (slower); it wraps around the list.
func musicCycleSpeed(delta int) float64 {
	music.mu.Lock()
	cur := music.speed
	music.mu.Unlock()
	idx := 0
	best := math.MaxFloat64
	for i, s := range audioSpeedSteps {
		if d := math.Abs(s - cur); d < best {
			best, idx = d, i
		}
	}
	n := len(audioSpeedSteps)
	idx = ((idx+delta)%n + n) % n
	return musicSetSpeed(audioSpeedSteps[idx])
}

// musicSetSleepTimer arms a stop after d (0 cancels). The timer lives on its
// own goroutine: playback continues when the player scene is left, and the
// timer has to fire anyway.
func musicSetSleepTimer(d time.Duration) {
	music.mu.Lock()
	music.sleepGen++
	gen := music.sleepGen
	if d <= 0 {
		music.sleepUntil = time.Time{}
		music.mu.Unlock()
		return
	}
	music.sleepUntil = time.Now().Add(d)
	music.mu.Unlock()

	go func() {
		timer := time.NewTimer(d)
		defer timer.Stop()
		<-timer.C
		music.mu.Lock()
		valid := gen == music.sleepGen
		playing := music.playing
		music.mu.Unlock()
		if valid && playing {
			musicStop()
			showToast("Sleep timer stopped playback", ToastInfo())
		}
	}()
}

// musicCycleSleepTimer cycles off -> 15 -> 30 -> 60 minutes and reports the
// armed number of minutes (0 = off).
func musicCycleSleepTimer() int {
	remaining := musicSleepRemaining()
	switch {
	case remaining == 0:
		musicSetSleepTimer(15 * time.Minute)
		return 15
	case remaining <= 15*time.Minute:
		musicSetSleepTimer(30 * time.Minute)
		return 30
	case remaining <= 30*time.Minute:
		musicSetSleepTimer(60 * time.Minute)
		return 60
	default:
		musicSetSleepTimer(0)
		return 0
	}
}

// musicSleepRemaining is how long the armed timer has left (0 when none).
func musicSleepRemaining() time.Duration {
	music.mu.Lock()
	defer music.mu.Unlock()
	if music.sleepUntil.IsZero() {
		return 0
	}
	left := time.Until(music.sleepUntil)
	if left < 0 {
		return 0
	}
	return left
}

// musicToggleLyrics shows or hides the .lrc panel. It returns false when the
// current track has no lyrics file.
func musicToggleLyrics() bool {
	music.mu.Lock()
	defer music.mu.Unlock()
	if len(music.lyrics) == 0 {
		return false
	}
	music.showLyrics = !music.showLyrics
	if music.showLyrics {
		trophyEvent(tkLyrics)
	}
	return true
}

// musicStopIfPlaying stops background audio before a video takes the device.
func musicStopIfPlaying() {
	music.mu.Lock()
	playing := music.playing
	music.mu.Unlock()
	if playing {
		musicStop()
	} else {
		// A bit-perfect DAC device still open after the last track (dacExIdle)
		// lets go now, so the video's sound is not held back.
		go dacExclusiveYieldIfHeld()
	}
}

func musicTogglePause() {
	music.mu.Lock()
	if !music.playing {
		hasTrack := music.current >= 0 && music.current < len(music.tracks)
		index := music.current
		music.mu.Unlock()
		if hasTrack {
			musicPlayTrack(index)
		}
		return
	}
	// A radio station has no place to hold: Pause stops it, and Play tunes in
	// again (music_transport.go). One that something else paused (sleep, a
	// voice memo) tunes in afresh rather than play what piled up meanwhile.
	if musicLiveLocked() {
		index, wasPaused := music.current, music.paused
		music.mu.Unlock()
		if wasPaused {
			musicPlayTrack(index)
			return
		}
		musicStop()
		PlayBackSound()
		return
	}
	music.paused = !music.paused
	paused := music.paused
	path, pos, dur := "", 0.0, 0.0
	if music.current >= 0 && music.current < len(music.tracks) {
		path, pos, dur = music.tracks[music.current].Path, music.position, music.duration
	}
	music.mu.Unlock()
	if paused {
		musicRememberPosition(path, pos, dur)
	}
	musicHistoryPaused(paused, path, pos, dur)

	// Pausing is done by the decoder (it stops queueing) plus dropping what is
	// still buffered, so no audio trails after the tap. The shared SDL device is
	// deliberately left running: pausing it while the decoder is blocked on a
	// full queue would deadlock both goroutines.
	if paused {
		ClearVideoAudioQueue()
		dacExclusiveClear()
		PlayBackSound()
	} else {
		PlayActivateSound()
	}
}

// musicSeek jumps to a position in seconds, restarting the decoder at the new
// offset. The queue is cleared so no audio from the old position survives.
func musicSeek(seconds float64) {
	music.mu.Lock()
	if music.current < 0 || music.current >= len(music.tracks) {
		music.mu.Unlock()
		return
	}
	// A radio station has no timeline to move along (music_transport.go).
	if musicLiveLocked() {
		music.mu.Unlock()
		showToast("Live radio cannot be skipped through", ToastInfo())
		return
	}
	if music.duration > 0 {
		if seconds < 0 {
			seconds = 0
		}
		if seconds > music.duration {
			seconds = music.duration
		}
	} else if seconds < 0 {
		seconds = 0
	}
	path := music.tracks[music.current].Path
	music.position = seconds
	music.paused = false
	music.mu.Unlock()

	musicStartDecode(path, seconds)
}

// musicSeekBy moves the position by delta seconds (positive is forward).
func musicSeekBy(delta float64) {
	music.mu.Lock()
	pos := music.position
	music.mu.Unlock()
	musicSeek(pos + delta)
}

func musicSetVolume(v float64) {
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	music.mu.Lock()
	music.volume = v
	music.mu.Unlock()
}

// musicVolume reports the current playback volume.
func musicVolume() float64 {
	music.mu.Lock()
	defer music.mu.Unlock()
	return music.volume
}

func musicAdjustVolume(delta float64) {
	music.mu.Lock()
	v := music.volume + delta
	music.mu.Unlock()
	musicSetVolume(v)
	musicVolumeFeedback()
}

// musicVolumeLabel is the feedback for a volume change: a percentage, or
// "Muted" at the bottom. The player card has its own volume bar, but the keys
// also work from the ambient screen and with the player closed, where a bar
// drawn under a panel is not visible at all.
// nowPlayingLineMax is the width a full-screen now-playing line may use: the
// canvas less 160 px, so the title never touches either edge.
func nowPlayingLineMax(screenW int32) int32 {
	return max32(0, screenW-160)
}

// nowPlayingLineX centres one line of the full-screen now-playing screen. It
// takes the width of the string actually drawn, not the untruncated title: the
// screen used to centre on big.SizeUTF8(title) and then draw the ellipsized
// line at that x, so a long filename on a 1280 px canvas (a 2000 px title)
// started at -360 and lost its left half off the screen instead of centring
// the ellipsized line.
func nowPlayingLineX(screenW, drawnW int32) int32 {
	if drawnW >= screenW {
		return 0
	}
	if drawnW < 0 {
		drawnW = 0
	}
	return (screenW - drawnW) / 2
}

func musicVolumeLabel(v float64) string {
	if v <= 0.001 {
		return "Muted"
	}
	pct := int(math.Round(v * 100))
	if pct < 1 {
		pct = 1
	}
	if pct > 100 {
		pct = 100
	}
	return fmt.Sprintf("Volume %d%%", pct)
}

func musicVolumeFeedback() {
	music.mu.Lock()
	v := music.volume
	music.mu.Unlock()
	ShowToast(musicVolumeLabel(v), ToastKindInfo)
}

// musicNext advances the transport: the play-next queue first, then the
// shuffled or folder order. A manual Next always wraps, even with repeat off.
func musicNext() {
	if musicChapterStep(1) {
		return // the next chapter of this book file
	}
	music.mu.Lock()
	if len(music.tracks) == 0 {
		music.mu.Unlock()
		return
	}
	if idx, ok := music.musicPopQueueLocked(); ok {
		music.mu.Unlock()
		musicPlayTrack(idx)
		return
	}
	idx, ok := music.musicStepLocked(1, false)
	music.mu.Unlock()
	if ok {
		musicPlayTrack(idx)
	}
}

func musicPrev() {
	if musicChapterStep(-1) {
		return // this chapter's start, or the one before
	}
	music.mu.Lock()
	if len(music.tracks) == 0 {
		music.mu.Unlock()
		return
	}
	idx, ok := music.musicStepLocked(-1, false)
	music.mu.Unlock()
	if ok {
		musicPlayTrack(idx)
	}
}

// musicToggleShuffle turns the shuffled walk on or off. Turning it on builds an
// order that starts with the current track, so nothing restarts mid-song.
func musicToggleShuffle() bool {
	music.mu.Lock()
	defer music.mu.Unlock()
	music.shuffle = !music.shuffle
	if !music.shuffle {
		music.order = nil
		music.orderPos = 0
		return false
	}
	start := music.current
	if start < 0 {
		start = music.cursor
	}
	music.order = buildShuffleOrder(len(music.tracks), start, nil)
	music.orderPos = 0
	return true
}

// musicCycleRepeatMode advances off → all → one and returns the new mode.
func musicCycleRepeatMode() musicRepeatMode {
	music.mu.Lock()
	defer music.mu.Unlock()
	music.repeatMode = nextMusicRepeat(music.repeatMode)
	return music.repeatMode
}

// musicQueueFocused puts the highlighted row at the head of the play-next
// queue and returns its display name.
func musicQueueFocused() (string, bool) {
	music.mu.Lock()
	defer music.mu.Unlock()
	if music.cursor < 0 || music.cursor >= len(music.tracks) {
		return "", false
	}
	track := music.tracks[music.cursor]
	if !music.musicQueuePathLocked(track.Path, true) {
		return track.Name, false
	}
	return track.Name, true
}

// musicFavoriteCurrent flips the favorite flag of the playing track (falling
// back to the highlighted row) and reports the new state and track name.
func musicFavoriteCurrent() (bool, string, bool) {
	music.mu.Lock()
	path := ""
	if music.current >= 0 && music.current < len(music.tracks) {
		path = music.tracks[music.current].Path
	} else if music.cursor >= 0 && music.cursor < len(music.tracks) {
		path = music.tracks[music.cursor].Path
	}
	name := ""
	if path != "" {
		name = filepath.Base(path)
	}
	music.mu.Unlock()
	if path == "" {
		return false, "", false
	}
	return musicToggleFavorite(path), name, true
}

// ──────────────────────────────────────────────────────────────────────
// Visualizer (synthetic bars inside the artwork tile)
// ──────────────────────────────────────────────────────────────────────

func musicUpdateVisualizer() {
	music.mu.Lock()
	active := music.playing && !music.paused
	music.mu.Unlock()
	if !active {
		for i := range music.visualizer {
			music.visualizer[i] *= 0.9
		}
		return
	}

	// The real spectrum of what the speaker plays (musicviz.go), once audio
	// has reached the device; the drawn waves only until then.
	var live [visualBars]float64
	if musicVizBars(live[:]) {
		for i := range music.visualizer {
			target := (0.08 + 0.92*live[i]) * float64(visualMaxH)
			music.visualizer[i] += (target - music.visualizer[i]) * 0.5
		}
		return
	}
	now := float64(time.Now().UnixNano()) / 1e9
	for i := range music.visualizer {
		freq1 := math.Sin(now*3.0+float64(i)*0.5) * 0.3
		freq2 := math.Sin(now*5.0+float64(i)*0.8) * 0.2
		freq3 := math.Sin(now*7.0+float64(i)*1.2) * 0.15
		target := (0.4 + freq1 + freq2 + freq3) * float64(visualMaxH)
		diff := target - music.visualizer[i]
		music.visualizer[i] += diff * 0.15
		if music.visualizer[i] < 0 {
			music.visualizer[i] = 0
		}
		if music.visualizer[i] > float64(visualMaxH) {
			music.visualizer[i] = float64(visualMaxH)
		}
	}
}

// musicVisualizerLayout is the immersive screen's measured geometry, kept for
// the real-font containment tests. Render thread only.
type musicVisualizerLayoutState struct {
	title, meta, spectrum, rail, time, state, hint sdl.Rect
	timeLabel                                      string
}

var musicVisualizerLayout musicVisualizerLayoutState

// renderMusicFullVisualizer is the immersive mode toggled with V. It trades the
// playlist for one of the ten visualizers (musicviz.go), large track title,
// and a progress rail. Left/Right change the visualizer, D its dithering.
func renderMusicFullVisualizer(renderer *sdl.Renderer, config *Config) {
	brwClearChromeHits()
	musicUpdateVisualizer()

	music.mu.Lock()
	tracks := append([]musicTrack(nil), music.tracks...)
	cur := music.current
	playing := music.playing
	paused := music.paused
	position := music.position
	duration := music.duration
	volume := music.volume
	live := musicLiveLocked()
	music.mu.Unlock()

	// Deep vertical gradient backdrop.
	for y := int32(0); y < screenHeight; y += 4 {
		t := float64(y) / float64(screenHeight)
		r := uint8(float64(7) + t*10)
		g := uint8(float64(10) + t*14)
		b := uint8(float64(18) + t*28)
		renderer.SetDrawColor(r, g, b, 255)
		renderer.FillRect(&sdl.Rect{X: 0, Y: y, W: screenWidth, H: 4})
	}

	font, _ := getCachedFont(config, "small")
	med, _ := getCachedFont(config, "medium")
	big, _ := getCachedFont(config, "big")
	if font == nil {
		return
	}
	if med == nil {
		med = font
	}
	if big == nil {
		big = med
	}

	title := "Nothing playing"
	meta := "Pick a song from the playlist"
	if cur >= 0 && cur < len(tracks) {
		title = strings.TrimSuffix(tracks[cur].Name, filepath.Ext(tracks[cur].Name))
		meta = fmt.Sprintf("Track %d of %d", cur+1, len(tracks))
	}
	fontH := int32(font.Height())
	titleLine := ellipsizeRaw(big, title, nowPlayingLineMax(screenWidth))
	tw, th, _ := big.SizeUTF8(titleLine) // i18n-raw-content
	titleX := nowPlayingLineX(screenWidth, int32(tw))
	renderTextRaw(renderer, config, big, titleLine, ColorTextPrimary(), titleX, 54)
	metaLine := ellipsizeRaw(font, meta, nowPlayingLineMax(screenWidth))
	mw, mh, _ := font.SizeUTF8(metaLine) // i18n-raw-content
	metaY := 54 + int32(big.Height()) + 10
	renderTextRaw(renderer, config, font, metaLine, ColorTextTertiary(), nowPlayingLineX(screenWidth, int32(mw)), metaY)
	musicVisualizerLayout.title = sdl.Rect{X: titleX, Y: 54, W: int32(tw), H: int32(th)}
	musicVisualizerLayout.meta = sdl.Rect{X: nowPlayingLineX(screenWidth, int32(mw)), Y: metaY, W: int32(mw), H: int32(mh)}

	frac := 0.0
	if duration > 0 {
		frac = position / duration
	}
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	// The bottom stack is derived from the hint font, not three fixed offsets:
	// "Playing · Vol" used to sit on the time line and the hint line sat on the
	// state line at 720 px. The rail sits above the time, and the spectrum above
	// that.
	hintY := screenHeight - fontH - 8
	stateY := hintY - fontH - 4
	timeY := stateY - fontH - 4
	railY := timeY - 18
	// The visualizer fills the stage between the meta line and the rail; its
	// top follows the meta line, so a long title never runs into it.
	spectrumTop := metaY + int32(mh) + 12
	vizH := railY - 12 - spectrumTop
	if vizH < 8 {
		vizH = 8
	}
	stage := sdl.Rect{X: 60, Y: spectrumTop, W: screenWidth - 120, H: vizH}
	musicVisualizerLayout.spectrum = stage
	style := musicVizStyle(config)
	musicVizDraw(config, renderer, stage, style, musicVizPalette(config), musicVizDitherOn(config))
	if !playing || paused {
		// A paused picture is dimmed, so it does not look frozen by a fault.
		renderer.SetDrawColor(ColorBackground.R, ColorBackground.G, ColorBackground.B, 110)
		renderer.FillRect(&stage)
	}
	musicVisualizerLayout.rail = sdl.Rect{X: 60, Y: railY, W: screenWidth - 120, H: 6}
	fillRoundedRect(renderer, 60, railY, screenWidth-120, 6, 3, WithAlpha(ColorBorder, 120))
	if frac > 0 {
		fillRoundedRect(renderer, 60, railY, int32(float64(screenWidth-120)*frac), 6, 3, accentColor)
	}
	dispPos, dispDur := position, duration
	if cur < 0 || cur >= len(tracks) {
		dispPos, dispDur = 0, 0
	}
	// A station has no timeline: the rail's clock says LIVE and stops there
	// (musictime.go).
	elapsedText, totalText := musicClockTexts(dispPos, dispDur, live)
	timeText := elapsedText
	if totalText != "" {
		timeText += "  /  " + totalText
	}
	tw, _, _ = measureUIText(font, timeText)
	renderText(renderer, config, font, timeText, ColorTextSecondary(), (screenWidth-int32(tw))/2, timeY)
	musicVisualizerLayout.time = sdl.Rect{X: (screenWidth - int32(tw)) / 2, Y: timeY, W: int32(tw), H: fontH}
	musicVisualizerLayout.timeLabel = timeText

	state := "Playing"
	if !playing {
		state = "Stopped"
	} else if paused {
		state = "Paused"
	}
	state = fmt.Sprintf("%s   ·   Vol %d%%   ·   %s", state, int(math.Round(volume*100)), musicVizNames[style])
	sw, _, _ := measureUIText(font, state)
	renderText(renderer, config, font, state, ColorTextTertiary(), (screenWidth-int32(sw))/2, stateY)
	musicVisualizerLayout.state = sdl.Rect{X: (screenWidth - int32(sw)) / 2, Y: stateY, W: int32(sw), H: fontH}

	// "pad / key" pairs: the pad's half on a pad, the key on a keyboard.
	hint := hintLine(FooterHint{"Left/Right", "Visualizer"}, FooterHint{"Y", "Dither"},
		FooterHint{"Start / V", "Close"}, FooterHint{"X / Space", "Pause"}, FooterHint{"B", "Back"})
	hint = ellipsize(font, hint, screenWidth-32)
	hw, _, _ := measureUIText(font, hint)
	renderText(renderer, config, font, hint, ColorTextMuted(), (screenWidth-int32(hw))/2, hintY)
	musicVisualizerLayout.hint = sdl.Rect{X: (screenWidth - int32(hw)) / 2, Y: hintY, W: int32(hw), H: fontH}
}

// ──────────────────────────────────────────────────────────────────────
// Rendering
// ──────────────────────────────────────────────────────────────────────

// Rects of the interactive parts, recomputed every frame so clicks and touches
// hit exactly what is drawn. rowStart is the playlist index drawn in rows[0],
// so a click on a scrolled list plays the track the user sees.
var musicRects = struct {
	prev, playPause, next, stop sdl.Rect
	shuffle, repeat, favorite   sdl.Rect
	search, exitTimer           sdl.Rect
	volDown, volUp, seek        sdl.Rect
	art                         sdl.Rect // artwork tile; tapping toggles the lyrics view
	rows                        []sdl.Rect
	rowStart                    int
	valid                       bool
}{}

// musicAuralisLayout is the artwork layout's list and footer-hint geometry,
// kept for the real-font containment tests. Render thread only.
var musicAuralisLayout struct {
	list      sdl.Rect
	hints     []sdl.Rect
	hintLines []string
	search    sdl.Rect
	hintInk   sdl.Color
	elapsed   string
	total     string
	barFrac   float64
	emptyHint bool
}

const musicRowHeight = 46

func renderMusicPlayer(renderer *sdl.Renderer, config *Config) {
	musicPEQEnsureLoaded()
	// Screen-off draws nothing at all: the point of the mode is a dark panel
	// while the decoder keeps running.
	if musicScreenOffActive() {
		renderMusicScreenOff(renderer)
		return
	}
	// Music Quiz and Sound Racer take the whole screen (musicquiz.go).
	if renderMusicGames(renderer, config) {
		return
	}
	// The iPod layout draws every screen of its own (musicpod.go).
	if musicPodActive(config) {
		renderMusicPod(renderer, config)
		renderMusicPanels(renderer, config)
		return
	}
	if musicShelf.open {
		renderMusicShelf(renderer, config)
		renderMusicPanels(renderer, config)
		return
	}
	music.mu.Lock()
	fullVisualizer := music.visualizerFull
	music.mu.Unlock()
	if fullVisualizer {
		// The full-screen visualizer is an immersive mode on its own dark
		// stage, not a page of the app.
		renderer.SetDrawColor(11, 15, 23, 255)
		renderer.Clear()
		renderMusicFullVisualizer(renderer, config)
		renderMusicPanels(renderer, config)
		return
	}
	// Both list layouts stand on Home's backdrop, like every other screen.
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)
	// The list-first layout replaces the whole scene body, so it returns before
	// the Auralis card below is built.
	if musicLayoutFromConfig(config) == musicLayoutStockOS {
		renderMusicStockOS(renderer, config)
		return
	}

	font, _ := getCachedFont(config, "small")
	medFont, _ := getCachedFont(config, "medium")
	bigFont, _ := getCachedFont(config, "big")
	if font == nil {
		return
	}
	if medFont == nil {
		medFont = font
	}
	if bigFont == nil {
		bigFont = medFont
	}

	// The bar is the app's one header, drawn at the end of the frame like every
	// other scene: wordmark, the scene in the caption, Back, Menu, the update
	// offer and the system cluster. The player used to draw its own dark strip
	// with the words "Audio Player" and a "B Back" hint, which made it the only
	// top-level screen with a different header from the rest.
	headerH := headerBarHeight()

	music.mu.Lock()
	tracks := append([]musicTrack(nil), music.tracks...)
	cur := music.current
	cursor := music.cursor
	playing := music.playing
	paused := music.paused
	position := music.position
	duration := music.duration
	volume := music.volume
	dir := music.dir
	speed := music.speed
	live := musicLiveLocked()
	lyrics := music.lyrics
	showLyrics := music.showLyrics
	repeatMode := music.repeatMode
	shuffleOn := music.shuffle
	queued := music.queueLen
	music.mu.Unlock()
	if speed <= 0 {
		speed = 1
	}
	sleepLeft := musicSleepRemaining()

	musicRects.rows = musicRects.rows[:0]
	musicRects.valid = true

	// ── Now playing card ──
	cardX := int32(24)
	cardY := headerH + 20
	cardW := screenWidth - 2*cardX
	cardH := int32(292)
	drawCard(renderer, cardX, cardY, cardW, cardH, 18)

	// Artwork tile with the synthetic visualizer inside.
	artSize := int32(236)
	artX := cardX + 24
	artY := cardY + (cardH-artSize)/2
	artAlpha := musicArtAlphaNow(config)
	fillRoundedRect(renderer, artX, artY, artSize, artSize, 16, WithAlpha(ColorPanelRaised, artAlpha))
	strokeRoundedRect(renderer, artX, artY, artSize, artSize, 16, 1, WithAlpha(ColorBorder, artAlpha))
	musicUpdateVisualizer()
	musicRects.art = sdl.Rect{X: artX, Y: artY, W: artSize, H: artSize}
	if showLyrics && len(lyrics) > 0 {
		renderLyricsTile(renderer, config, font, lyrics, position, artX, artY, artSize)
	} else if cur < 0 || cur >= len(tracks) || !chiptuneDrawArt(renderer, tracks[cur].Path, artX, artY, artSize, artAlpha) {
		// A soundtrack shows its game's cover instead (chiptune_art.go).
		renderMusicVisualizerBars(renderer, playing, paused, artX, artY, artSize, artAlpha)
	}
	stateLabel := "Paused"
	if !playing {
		stateLabel = "Stopped"
	} else if !paused {
		stateLabel = "Playing"
	}
	if showLyrics && len(lyrics) > 0 {
		stateLabel = "Lyrics"
	}
	sw, _, _ := measureUIText(font, stateLabel)
	renderText(renderer, config, font, stateLabel, ColorTextTertiary(),
		artX+(artSize-int32(sw))/2, artY+18)

	// Title and meta.
	textX := artX + artSize + 32
	textW := cardX + cardW - 24 - textX

	title := "Nothing playing"
	meta := "Pick a song from the playlist below"
	if cur >= 0 && cur < len(tracks) {
		title = tracks[cur].Name
		title = strings.TrimSuffix(title, filepath.Ext(title))
		meta = fmt.Sprintf("Track %d of %d", cur+1, len(tracks))
		if chapterMeta := musicChapterMeta(tracks[cur].Path, position); chapterMeta != "" {
			meta = chapterMeta // audiobook_chapters.go
		}
		if chip := chiptuneNowPlayingMeta(tracks[cur].Path); chip != "" {
			meta = chip // console, song n of m, game, composer (chiptune.go)
		} else if dir != "" {
			meta += "   ·   " + dir
		}
	}
	title = ellipsize(bigFont, title, textW)
	renderText(renderer, config, bigFont, title, ColorTextPrimary(), textX, cardY+30)
	meta = ellipsize(font, meta, textW)
	renderText(renderer, config, font, meta, ColorTextTertiary(), textX, cardY+30+int32(bigFont.Height())+8)

	// Playback status: speed, sleep timer and lyric availability. Keeping this
	// on its own line means the meta line stays stable while the timer counts
	// down instead of re-flowing the title.
	status := formatSpeedLabel(speed)
	if shuffleOn {
		status += "   ·   Shuffle"
	}
	status += "   ·   " + repeatMode.label()
	if queued > 0 {
		status += fmt.Sprintf("   ·   %d queued", queued)
	}
	if sleepLeft > 0 {
		status += "   ·   Sleep " + formatSleepRemaining(sleepLeft)
	}
	if exitLeft := musicExitStatusLine(); exitLeft != "" {
		status += "   ·   " + exitLeft
	}
	if len(lyrics) > 0 {
		if showLyrics {
			status += "   ·   Lyrics on"
		} else {
			status += "   ·   Lyrics ready"
		}
	}
	// What the DAC is really fed: "FLAC 24/96 → DAC 96 kHz" bit-perfect, else
	// the route's own rate (usbdac_bitperfect.go).
	if playing && cur >= 0 && cur < len(tracks) {
		if out := musicOutputLabel(); out != "" {
			status += "   ·   " + out
		}
	}
	statusY := cardY + 30 + int32(bigFont.Height()) + 8 + int32(font.Height()) + 6
	renderText(renderer, config, font, ellipsize(font, status, textW), ColorTextSecondary(), textX, statusY)

	// Progress bar with a thumb and times on either side.
	//
	// The bar follows the status line instead of sitting at a fixed offset from
	// the card. statusY is computed from the fonts actually loaded, and the
	// real display font (63px) pushes that line down to cardY+137 — straight
	// through the old hardcoded bar at cardY+138, so "1x · Repeat off" painted
	// over the track and its thumb. Deriving the bar from the line above, and
	// the rows below from the bar, keeps all of them apart at any font size.
	fontH := int32(font.Height())
	seekY := statusY + fontH + 13
	seekX := textX
	seekW := textW
	fillRoundedRect(renderer, seekX, seekY, seekW, 8, 4, ColorTrack)
	// An empty queue can still carry the last track's position and duration
	// in the music state. Showing those under "Nothing playing" looked like a
	// paused song and kept the thumb halfway across the bar.
	dispPos, dispDur := position, duration
	if cur < 0 || cur >= len(tracks) {
		dispPos, dispDur = 0, 0
	}
	frac := 0.0
	if dispDur > 0 {
		frac = dispPos / dispDur
	}
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	if frac > 0 {
		fillRoundedRect(renderer, seekX, seekY, int32(float64(seekW)*frac), 8, 4, accentColor)
	}
	// No thumb without a timeline — a station, or a length the decoder has not
	// reported yet. A knob parked at the left end read as a broken player.
	if dispDur > 0 {
		thumbX := seekX + int32(float64(seekW)*frac)
		fillRoundedRect(renderer, thumbX-7, seekY-3, 14, 14, 7, ColorTextPrimary())
	}
	musicRects.seek = sdl.Rect{X: seekX, Y: seekY - 10, W: seekW, H: 28}

	// Elapsed on the left, total on the right, or LIVE on a station with no
	// total at all (musictime.go).
	elapsedText, totalText := musicClockTexts(dispPos, dispDur, live)
	musicAuralisLayout.elapsed, musicAuralisLayout.total = elapsedText, totalText
	musicAuralisLayout.barFrac = frac
	musicAuralisLayout.emptyHint = cur < 0 || cur >= len(tracks)
	timeY := seekY + 16
	renderText(renderer, config, font, elapsedText, ColorTextSecondary(), seekX, timeY)
	if totalText != "" {
		tw, _, _ := measureUIText(font, totalText)
		renderText(renderer, config, font, totalText, ColorTextSecondary(), seekX+seekW-int32(tw), timeY)
	}

	// Transport row, below the times. It is sized to the space the card
	// actually has left so a large device theme font can push it down without
	// spilling past the card's bottom edge.
	btnY := timeY + fontH + 6
	btnH := int32(54)
	if overflow := btnY + btnH - (cardY + cardH - 10); overflow > 0 {
		if btnH-overflow < 36 {
			btnH = 36
		} else {
			btnH -= overflow
		}
	}
	iconFont := medFont
	// Stop, not Pause, while a radio station plays (music_transport.go).
	playIcon := musicPlayIcon(playing, paused)

	// The button row is planned before anything is drawn. Mode labels are
	// measured, not guessed: a fixed 124 px repeat button ellipsized
	// "Repeat Off" (120 px at the 1280 type scale) to "Repeat O…". The fixed
	// x offsets had a worse failure: they only ever fit the widest canvas, so
	// on the Brick's 1024 canvas Fav was drawn underneath the volume buttons and
	// on an 800 px window it fell off the card. The modes now pack into the
	// space really left of the volume cluster and wrap to a second line inside
	// the card when they must, taking the height from the transport row first.
	repeatLabel := "Repeat " + repeatMode.short()
	repeatW := int32(0)
	for _, mode := range []musicRepeatMode{musicRepeatOff, musicRepeatAll, musicRepeatOne} {
		if w, _, err := measureUIText(font, "Repeat "+mode.short()); err == nil && int32(w) > repeatW {
			repeatW = int32(w)
		}
	}
	repeatW += 2 * SpaceSM
	if repeatW < 124 {
		repeatW = 124
	}
	shuffleW := int32(104)
	if w, _, err := measureUIText(font, "Shuffle"); err == nil && int32(w)+2*SpaceSM > shuffleW {
		shuffleW = int32(w) + 2*SpaceSM
	}
	const favW, modeGap = int32(64), int32(8)

	// Volume cluster geometry first, because the mode row has to clear it.
	volUpX := cardX + cardW - 24 - 44
	volDownX := volUpX - 52
	volLabel := fmt.Sprintf("Vol %d%%", int(math.Round(volume*100)))
	volLabelW, _, _ := measureUIText(font, volLabel)
	volLabelX := volDownX - int32(volLabelW) - 14

	rowStart := textX + 286
	rowLimit := volLabelX - SpaceMD
	modeY2, modeH2 := int32(0), int32(0)
	if rowStart+shuffleW+modeGap+repeatW+modeGap+favW > rowLimit {
		// Two rows: split the space the card has left between them, and only
		// wrap if the halves stay big enough to press.
		if half := (cardY + cardH - 10 - btnY - 6) / 2; half >= 38 {
			btnH = half
			modeY2, modeH2 = btnY+half+6, half
		}
	}
	rowX, rowY, rowH := rowStart, btnY, btnH
	nextButton := func(w int32) (sdl.Rect, bool) {
		if rowX+w > rowLimit {
			if modeH2 == 0 {
				return sdl.Rect{}, false
			}
			rowX, rowY, rowH = textX, modeY2, modeH2
			rowLimit = cardX + cardW - 24
			if rowX+w > rowLimit {
				return sdl.Rect{}, false
			}
		}
		rect := sdl.Rect{X: rowX, Y: rowY, W: w, H: rowH}
		rowX += w + modeGap
		return rect, true
	}

	musicRects.prev = musicButton(renderer, config, iconFont, textX, btnY, 54, btnH, "|<", false)
	musicRects.playPause = musicButton(renderer, config, iconFont, textX+66, btnY, 76, btnH, playIcon, true)
	musicRects.next = musicButton(renderer, config, iconFont, textX+154, btnY, 54, btnH, ">|", false)
	musicRects.stop = musicButton(renderer, config, iconFont, textX+220, btnY, 54, btnH, "[]", false)

	// Play modes, drawn from the plan above. They show their state in the fill
	// (accent = on) instead of a second label: on a handheld, a button that
	// changes size or wording is harder to aim at. One that fits on neither row
	// is left undrawn and its hit box cleared, so a tap can never land on a
	// control that is not on screen.
	modeFont := font
	favPath := ""
	if cur >= 0 && cur < len(tracks) {
		favPath = tracks[cur].Path
	}
	if r, ok := nextButton(shuffleW); ok {
		musicRects.shuffle = musicButton(renderer, config, modeFont, r.X, r.Y, r.W, r.H, "Shuffle", shuffleOn)
	} else {
		musicRects.shuffle = sdl.Rect{}
	}
	if r, ok := nextButton(repeatW); ok {
		musicRects.repeat = musicButton(renderer, config, modeFont, r.X, r.Y, r.W, r.H, repeatLabel, repeatMode != musicRepeatOff)
	} else {
		musicRects.repeat = sdl.Rect{}
	}
	if r, ok := nextButton(favW); ok {
		musicRects.favorite = musicButton(renderer, config, modeFont, r.X, r.Y, r.W, r.H, "Fav", musicIsFavorite(favPath))
	} else {
		musicRects.favorite = sdl.Rect{}
	}

	// Volume controls, right aligned in the card. The label sits left of the
	// buttons so a long value ("Vol 100%") never slides underneath them, and is
	// left off when the transport cluster needs the space instead.
	musicRects.volUp = musicButton(renderer, config, iconFont, volUpX, btnY, 44, btnH, "+", false)
	musicRects.volDown = musicButton(renderer, config, iconFont, volDownX, btnY, 44, btnH, "-", false)
	if volLabelX > textX+286+modeGap {
		renderText(renderer, config, font, volLabel, ColorTextSecondary(), volLabelX, btnY+16)
	}
	// The control the pad is on, when it is on one (music_transport.go).
	musicCtlDrawFocus(renderer, config)
	ctlFocus := musicCtlHasFocus(config)

	// ── Playlist card ──
	listY := cardY + cardH + 20
	// Two footer hint lines need more room than the single line the player had.
	// They use the shared footer-hint face, not the body face: at the largest
	// accessibility size the body font made the hints overflow the right edge
	// and crowd the canvas bottom, and the smaller face is what every other
	// footer already uses. The stride is measured from that face.
	hintFont := getFontSized(config, "small", footerHintSize)
	if hintFont == nil {
		hintFont = font
	}
	footerFontH := int32(hintFont.Height())
	const hintGap = int32(2)
	hintStack := 2*footerFontH + hintGap
	listH := screenHeight - listY - hintStack - 20
	if listH < 120 {
		listH = 120
	}
	drawCard(renderer, cardX, listY, cardW, listH, 18)
	musicAuralisLayout.list = sdl.Rect{X: cardX, Y: listY, W: cardW, H: listH}
	musicAuralisLayout.hints = musicAuralisLayout.hints[:0]

	header, count := "Playlist", strconv.Itoa(len(tracks))+" tracks"
	if len(tracks) == 1 {
		count = "1 track"
	}
	// A one-file book lists its own chapters instead (audiobook_chapters.go),
	// and so does a podcast episode in a show queue.
	var chapters []audioChapter
	if cur >= 0 && cur < len(tracks) && (len(tracks) == 1 || tracks[cur].Podcast) {
		if chapters = audioChaptersFor(tracks[cur].Path); len(chapters) > 0 {
			header, count = "Chapters", strconv.Itoa(len(chapters))
		}
	}

	// Search and the auto-exit timer live in the list header: the transport row
	// is already full, and this keeps both reachable by touch and mouse.
	exitLabel := "Exit"
	exitW := int32(70)
	if line := musicExitStatusLine(); line != "" {
		exitLabel = line
		if tw, _, _ := measureUIText(font, exitLabel); int32(tw)+24 > exitW {
			exitW = int32(tw) + 24
		}
	}
	exitX := cardX + cardW - 24 - exitW
	searchW := int32(96)
	if tw, _, _ := measureUIText(font, "Search"); int32(tw)+24 > searchW {
		searchW = int32(tw) + 24
	}
	searchX := exitX - 12 - searchW
	headingW := searchX - (cardX + 12) - 12
	mediaDrawRowHeading(renderer, font, font, sdl.Rect{X: cardX + 12, Y: listY + 16, W: headingW},
		header, count, true, listY+16)
	musicRects.exitTimer = musicHeaderButton(renderer, config, font, exitX, listY+11, exitW, 32, exitLabel, musicExitRemaining() > 0)
	musicRects.search = musicHeaderButton(renderer, config, font, searchX, listY+11, searchW, 32, "Search", musicSearchActive())
	musicAuralisLayout.search = musicRects.search

	rowsTop := listY + 54
	visible := int((listH - 66) / musicRowHeight)
	if visible < 1 {
		visible = 1
	}
	start := 0
	if cursor >= visible {
		start = cursor - visible + 1
	}
	end := start + visible
	if end > len(tracks) {
		end = len(tracks)
	}
	musicRects.rowStart = start
	if len(chapters) > 0 {
		renderMusicChapterRows(renderer, config, font, chapters, position, cursor, cardX, cardW, rowsTop, visible)
	} else if len(tracks) == 0 {
		empty := "No audio files here. Open Files, enter a folder and pick a song."
		ew, _, _ := measureUIText(font, empty)
		renderText(renderer, config, font, ellipsize(font, empty, cardW-48), ColorTextTertiary(),
			cardX+(cardW-int32(ew))/2, rowsTop+28)
	} else {
		for i := start; i < end; i++ {
			rowY := rowsTop + int32(i-start)*musicRowHeight
			row := sdl.Rect{X: cardX + 16, Y: rowY, W: cardW - 32, H: musicRowHeight - 6}
			if i == cursor && !ctlFocus {
				// The playlist cursor is a keyboard focus, not a selected mark:
				// a filled row alone read as hover once the row was already
				// playing. The 3px ring goes over the fill and stays inside the
				// row, so the list's edges cannot clip it. It is not drawn while
				// the pad is on the media controls.
				fillRoundedRect(renderer, row.X, row.Y, row.W, row.H, 10, WithAlpha(ColorCardFocus, 255))
				drawGlassFocusRing(renderer, row, 10)
			}
			if i == cur {
				renderer.SetDrawColor(accentColor.R, accentColor.G, accentColor.B, 220)
				renderer.FillRect(&sdl.Rect{X: row.X + 3, Y: row.Y + 8, W: 4, H: row.H - 16})
			}
			if musicIsFavorite(tracks[i].Path) {
				// A favourite keeps its row marker between the number and the
				// title, so the name and duration never shift when it is set.
				fillCircle(renderer, row.X+46, row.Y+row.H/2, 4, accentColor)
			}
			num := strconv.Itoa(i+1) + "."
			renderText(renderer, config, font, num, ColorTextTertiary(), row.X+18, row.Y+(row.H-int32(font.Height()))/2)
			name := tracks[i].Name
			name = strings.TrimSuffix(name, filepath.Ext(name))
			nameX := row.X + 62
			nameW := row.W - 62 - 96
			col := ColorTextPrimary()
			if i == cur {
				col = sdl.Color{R: accentColor.R, G: accentColor.G, B: accentColor.B, A: 255}
			}
			renderText(renderer, config, font, ellipsize(font, name, nameW), col, nameX, row.Y+(row.H-int32(font.Height()))/2)
			if d := tracks[i].Duration; d > 0 {
				dur := musicTimeText(d)
				dw, _, _ := measureUIText(font, dur)
				renderText(renderer, config, font, dur, ColorTextTertiary(), row.X+row.W-int32(dw)-18, row.Y+(row.H-int32(font.Height()))/2)
			}
			musicRects.rows = append(musicRects.rows, row)
		}
	}

	// Footer hints, on two lines: the player gained keys, and one line no
	// longer fits the panel at the smallest text size. They name the buttons
	// in hand: the pad's, or a keyboard's keys (musicPlayerHintLines).
	hints := musicPlayerHintLines()
	hintTop := screenHeight - 10 - hintStack
	musicAuralisLayout.hintInk = ColorTextMuted()
	musicAuralisLayout.hintLines = musicAuralisLayout.hintLines[:0]
	for i, line := range hints {
		// The key list is longer than a narrow window at a large text scale;
		// ellipsize it so the line cannot run off both edges of the screen.
		line = ellipsize(hintFont, line, screenWidth-32)
		// fitTextCached returns fitted labels with their internal zero-width
		// provenance marks. They are invisible on screen but would leak into
		// the layout (and its tests), so strip them at this draw boundary
		// before measuring or storing the line.
		line = uiUnmarkTranslated(line)
		hw, _, _ := measureUIText(hintFont, line)
		y := hintTop + int32(i)*(footerFontH+hintGap)
		renderText(renderer, config, hintFont, line, musicAuralisLayout.hintInk,
			(screenWidth-int32(hw))/2, y)
		musicAuralisLayout.hints = append(musicAuralisLayout.hints,
			sdl.Rect{X: (screenWidth - int32(hw)) / 2, Y: y, W: int32(hw), H: footerFontH})
		musicAuralisLayout.hintLines = append(musicAuralisLayout.hintLines, line)
	}

	// Header last, so no row or hint line can be painted over the bar.
	renderStatusBar(renderer, config)
	renderMusicSearchOverlay(renderer, config)
	renderMusicPanels(renderer, config)
}

// musicPlayerPadHints are the Auralis and StockOS players' buttons on a pad,
// in the order the footer reads them; the iPod layout has its own map
// (musicpod.go). Start opens the Audio panel, whose Now playing rows hold the
// visualizer, lyrics and the sleep timer (music_nowplaying_rows.go).
var musicPlayerPadHints = []FooterHint{
	{"A", "Play"}, {"X", "Pause"}, {"Left/Right", "Seek"}, {"L1/R1", "Track"}, {"Y", "Favorite"},
	{"Start", "Options"}, {"Select", "Screen off"}, {"L2", "EQ"}, {"R2", "Effects"}, {"B", "Back"},
}

// musicPlayerKeyHints are the same players' keyboard keys (handleMusicInput).
var musicPlayerKeyHints = []FooterHint{
	{"Enter", "Play"}, {"Space", "Pause"}, {"Left/Right", "Seek"}, {"Hold -/+", "Skip"}, {"[ ]", "Speed"},
	{"T", "Sleep"}, {"E", "Exit"}, {"M", "Shuffle"},
	{"R", "Repeat"}, {"F", "Favorite"}, {"Q", "Queue"}, {"L", "Lyrics"},
	{"G", "PEQ"}, {"/", "Search"}, {"O", "Screen off"}, {"K", "Options"}, {"Esc", "Back"},
}

// musicPlayerHintLines is the Auralis player's footer, two lines in the
// words of the buttons in hand (inputhints.go): a pad's ten, or a keyboard's
// keys on a PC without a pad or a handheld with a keyboard plugged in. The
// footer used to name keyboard keys on every handheld.
func musicPlayerHintLines() []string {
	// What A does on a focused media control, and a station's Stop
	// (music_transport.go).
	hints, split := musicPlayerHintsNow(appConfig)
	return []string{hintLine(hints[:split]...), hintLine(hints[split:]...)}
}

// musicButtonIcons maps the transport's old text marks to the shared vector
// icons (icondefs.go). The layouts, the skins and the tap targets still name
// their buttons by those marks; only the drawing changed, so a "|<" that read as
// stray punctuation is a skip-back glyph now.
var musicButtonIcons = map[string]string{
	"|<": "skip-back",
	">|": "skip-forward",
	">":  "play",
	"II": "pause",
	"[]": "stop",
	"+":  "plus",
	"-":  "minus",
}

// musicLabelWidth is the width a labelled pill needs for the loaded font, with
// room for its horizontal padding. It never returns less than min, so a pill
// keeps the layout's original minimum at small text sizes.
func musicLabelWidth(font *ttf.Font, label string, min int32) int32 {
	if font == nil {
		return min
	}
	tw, _, _ := measureUIText(font, label)
	if w := int32(tw) + 16; w > min {
		return w
	}
	return min
}

// musicButton draws one rounded transport button and returns its rect. A
// transport mark is drawn as its icon; any other label (Shuffle, Repeat, Fav)
// stays text.
func musicButton(renderer *sdl.Renderer, config *Config, font *ttf.Font, x, y, w, h int32, label string, primary bool) sdl.Rect {
	fill := glassA(18)
	fg := ColorTextPrimary()
	border := glassA(40)
	if primary {
		fill = accentColor
		fg = contrastText(accentColor)
		border = accentColor
	}
	icon, isIcon := musicButtonIcons[label]
	text := label
	if isIcon {
		text = ""
	}
	btn := sdl.Rect{X: x, Y: y, W: w, H: h}
	rect := UIButton(renderer, config, btn, text, UIButtonStyle{
		Variant:    UIButtonCustom,
		Fill:       fill,
		Border:     border,
		LabelColor: fg,
		Font:       font,
		Radius:     RadiusMD,
		NoShadow:   true,
	}, UIButtonState{Hovered: pointInRect(mouseX, mouseY, btn)})
	if isIcon && renderer != nil {
		g := min32(w, h) * 9 / 20
		if g < 12 {
			g = min32(w, h) - 4
		}
		drawHomeGlyphTinted(renderer, icon, sdl.Rect{X: x + (w-g)/2, Y: y + (h-g)/2, W: g, H: g}, fg)
	}
	return rect
}

// HandleMusicClick processes mouse/touch clicks on the audio player. It reports
// whether the click was consumed.
func HandleMusicClick(mx, my int32) bool {
	// A dark panel wakes on a tap instead of pressing whatever sits underneath.
	if musicScreenOffActive() {
		musicSetScreenOff(false)
		return true
	}
	if mgameActive() {
		return mgameClick(mx, my, appConfig)
	}
	// The panels are modal too: a tap on a band or a row selects it
	// (musicpanels.go).
	if musicPanelsClick(mx, my, appConfig) {
		return true
	}
	if musicPodActive(appConfig) {
		return musicPodClick(mx, my, appConfig)
	}
	if musicShelfClick(mx, my, appConfig) {
		return true
	}
	// The search panel is modal for clicks: a tap on a row plays it, and a tap
	// elsewhere is swallowed so it cannot trigger the hidden transport.
	if musicSearchActive() {
		for _, hit := range musicSearchRowHits {
			if pointInRect(mx, my, hit.rect) {
				musicSelectSearchHit(hit.track)
				return true
			}
		}
		return true
	}

	if !musicRects.valid {
		return false
	}
	if pointInRect(mx, my, musicRects.art) {
		if !musicToggleLyrics() {
			showToast("No .lrc file next to this track", ToastInfo())
		}
		return true
	}
	// The media controls: a tap does what A does on a focused one
	// (music_transport.go).
	for _, it := range musicCtlItems() {
		if pointInRect(mx, my, it.rect) {
			musicCtlPress(it.id)
			return true
		}
	}
	if musicRects.search.W > 0 && pointInRect(mx, my, musicRects.search) {
		musicOpenSearch()
		return true
	}
	if musicRects.exitTimer.W > 0 && pointInRect(mx, my, musicRects.exitTimer) {
		minutes := musicCycleExitTimer()
		showToast(musicTimerToast("Auto-exit", minutes), ToastInfo())
		PlayNavSound()
		return true
	}
	if pointInRect(mx, my, musicRects.seek) && musicRects.seek.W > 0 {
		frac := float64(mx-musicRects.seek.X) / float64(musicRects.seek.W)
		music.mu.Lock()
		dur := music.duration
		music.mu.Unlock()
		if dur > 0 {
			musicSeek(dur * frac)
		}
		return true
	}
	for i, row := range musicRects.rows {
		if pointInRect(mx, my, row) {
			idx := musicRects.rowStart + i
			if ch := musicChapters(); len(ch) > 0 {
				musicPlayChapter(idx)
			} else {
				musicPlayTrack(idx)
			}
			return true
		}
	}
	return false
}

// ──────────────────────────────────────────────────────────────────────
// Input
// ──────────────────────────────────────────────────────────────────────

func handleMusicInput(e *sdl.KeyboardEvent, config *Config) {
	if e == nil || e.Type != sdl.KEYDOWN {
		return
	}

	// A dark panel owns the first key: either it wakes the screen or it is
	// ignored, depending on the configured mode.
	if musicScreenOffActive() {
		if musicHandleScreenOffKey(e, musicScreenModeFromConfig(config)) {
			return
		}
	}
	// A music game owns every key while it runs (musicquiz.go).
	if mgameKey(e, config) {
		return
	}
	// The equaliser, Sound effects and AutoEQ panels own the keys while one is
	// up (musicpanels.go).
	if musicPanelsKey(e, config) {
		return
	}
	// The iPod layout has keys of its own (musicpod.go).
	if musicPodActive(config) {
		musicPodKey(e, config)
		return
	}
	if musicShelfHandleKey(e, config) {
		return
	}
	// The search panel keeps Up/Down/Enter/Esc after the keyboard is dismissed.
	if musicHandleSearchKey(e) {
		return
	}
	// The full-screen visualizer: Left/Right pick the visualizer, Y or D its
	// dithering (musicviz.go).
	if musicVizKey(e.Keysym.Sym, config) {
		return
	}

	// The arrows and Enter walk and press the media controls while one has
	// the focus (music_transport.go); Up past the first row steps onto them.
	ctlFocus := musicCtlHasFocus(config)
	switch e.Keysym.Sym {
	case sdl.K_UP:
		if ctlFocus {
			musicCtlMove(config, 0, -1)
			return
		}
		music.mu.Lock()
		atTop := music.cursor <= 0
		if !atTop {
			music.cursor--
		}
		music.mu.Unlock()
		if atTop && musicCtlTakeFocus(config) {
			return
		}
		PlayNavSound()
	case sdl.K_DOWN:
		if ctlFocus {
			musicCtlDown(config)
			return
		}
		// musicChapters takes the same lock, so read the chapter list first:
		// taking it again while this handler holds it stops the UI thread.
		chapters := musicChapters()
		music.mu.Lock()
		limit := len(music.tracks) - 1
		if len(chapters) > 0 {
			limit = len(chapters) - 1
		}
		if music.cursor < limit {
			music.cursor++
		}
		music.mu.Unlock()
		PlayNavSound()
	case sdl.K_RETURN, sdl.K_SPACE:
		if e.Keysym.Sym == sdl.K_SPACE {
			musicTogglePause()
			return
		}
		if musicCtlPressFocused(config) {
			return
		}
		music.mu.Lock()
		idx := music.cursor
		music.mu.Unlock()
		if ch := musicChapters(); len(ch) > 0 {
			musicPlayChapter(idx)
		} else {
			musicPlayTrack(idx)
		}
	case sdl.K_p:
		musicTogglePause()
	case sdl.K_n:
		musicNext()
	case sdl.K_b:
		musicPrev()
	case sdl.K_s:
		musicStop()
	case sdl.K_l:
		if !musicToggleLyrics() {
			showToast("No .lrc file next to this track", ToastInfo())
		}
	case sdl.K_v:
		music.mu.Lock()
		music.visualizerFull = !music.visualizerFull
		music.mu.Unlock()
		PlayNavSound()
	case sdl.K_LEFTBRACKET:
		musicCycleSpeed(-1)
		PlayNavSound()
	case sdl.K_RIGHTBRACKET:
		musicCycleSpeed(1)
		PlayNavSound()
	case sdl.K_m:
		if musicToggleShuffle() {
			showToast("Shuffle on", ToastSuccess())
		} else {
			showToast("Shuffle off", ToastInfo())
		}
		PlayNavSound()
	case sdl.K_r:
		showToast(musicCycleRepeatMode().label(), ToastInfo())
		PlayNavSound()
	case sdl.K_f:
		if fav, name, ok := musicFavoriteCurrent(); ok {
			if fav {
				showToast("Favorite: "+name, ToastSuccess())
			} else {
				showToast("Removed favorite: "+name, ToastInfo())
			}
		} else {
			showToast("Nothing to favorite yet", ToastInfo())
		}
		PlayNavSound()
	case sdl.K_q:
		if name, ok := musicQueueFocused(); ok {
			showToast("Queued: "+name, ToastSuccess())
		} else {
			showToast("Nothing to queue", ToastInfo())
		}
		PlayNavSound()
	case sdl.K_t:
		minutes := musicCycleSleepTimer()
		if minutes == 0 {
			showToast("Sleep timer off", ToastInfo())
		} else {
			showToast(fmt.Sprintf("Sleep timer: %d min", minutes), ToastSuccess())
		}
		PlayNavSound()
	case sdl.K_LEFT:
		if ctlFocus {
			musicCtlMove(config, -1, 0)
			return
		}
		musicSeekBy(-10)
	case sdl.K_RIGHT:
		if ctlFocus {
			musicCtlMove(config, 1, 0)
			return
		}
		musicSeekBy(10)
	case sdl.K_MINUS, sdl.K_KP_MINUS, sdl.K_EQUALS, sdl.K_PLUS, sdl.K_KP_PLUS, sdl.K_VOLUMEUP, sdl.K_VOLUMEDOWN:
		// A tap changes the volume; holding the same key skips a track.
		musicHandleVolumeKey(e)
	case sdl.K_SLASH, sdl.K_F2:
		musicOpenSearch()
	case sdl.K_g:
		musicPEQTogglePanel(config)
		PlayNavSound()
	case sdl.K_x:
		musicFXPanelOpen()
	case sdl.K_e:
		minutes := musicCycleExitTimer()
		showToast(musicTimerToast("Auto-exit", minutes), ToastInfo())
		PlayNavSound()
	case sdl.K_o:
		musicToggleScreenOff()
	case sdl.K_ESCAPE:
		if musicShelf.fromShelf {
			musicShelf.open = true
			musicShelfInvalidate()
			PlayBackSound()
			return
		}
		music.mu.Lock()
		full := music.visualizerFull
		if full {
			music.visualizerFull = false
		}
		music.mu.Unlock()
		if !full {
			musicLeavePlayer(config)
			goBackScene(config)
		}
		PlayBackSound()
	case sdl.K_k:
		openMusicSettingsPanel(config)
	}
}

// ──────────────────────────────────────────────────────────────────────
// Helpers
// ──────────────────────────────────────────────────────────────────────

// formatSpeedLabel renders a listening speed without trailing zeros:
// 1 -> "1x", 1.25 -> "1.25x"; the slowest steps as fractions, "1/16x".
func formatSpeedLabel(speed float64) string {
	for _, f := range []struct {
		v     float64
		label string
	}{{0.0625, "1/16x"}, {0.125, "1/8x"}, {0.25, "1/4x"}} {
		if math.Abs(speed-f.v) < 0.001 {
			return f.label
		}
	}
	s := strconv.FormatFloat(speed, 'f', 2, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s + "x"
}

// formatSleepRemaining renders the time left on the sleep timer, rounding up so
// it never shows "0m" while audio is still playing.
func formatSleepRemaining(d time.Duration) string {
	mins := int(math.Ceil(d.Minutes()))
	if mins >= 60 {
		return fmt.Sprintf("%dh %02dm", mins/60, mins%60)
	}
	return fmt.Sprintf("%dm", mins)
}

// renderLyricsTile draws the synced lyric around the current playback position
// inside the artwork square: the active line in the accent colour, the
// neighbours dimmed above and below. It stays in the artwork slot so the rest
// of the player layout never shifts when lyrics are toggled.
func renderLyricsTile(renderer *sdl.Renderer, config *Config, font *ttf.Font, lines []lyricLine, pos float64, x, y, size int32) {
	if renderer == nil || font == nil || len(lines) == 0 {
		return
	}
	idx := lyricIndexAt(lines, pos)
	lineH := int32(font.Height()) + 10
	midY := y + size/2 - lineH/2
	inner := size - 28
	// Lyric effect (config: musicLyricEffect): none/fade/slide. Kept cheap:
	// only alpha/offset, no per-frame allocations.
	effect := "fade"
	if config != nil && config.Variables.Custom != nil {
		if v, ok := config.Variables.Custom["musicLyricEffect"].(string); ok && v != "" {
			effect = v
		}
	}

	for off := -2; off <= 2; off++ {
		i := idx + off
		if i < 0 || i >= len(lines) {
			continue
		}
		col := ColorTextTertiary()
		if off == 0 {
			col = sdl.Color{R: accentColor.R, G: accentColor.G, B: accentColor.B, A: 255}
		} else if off == -1 || off == 1 {
			col = ColorTextSecondary()
		}
		text := ellipsizeRaw(font, strings.TrimSpace(lines[i].Text), inner)
		if text == "" {
			continue
		}
		tw, _, _ := font.SizeUTF8(text) // i18n-raw-content
		ox, oy := int32(0), int32(0)
		switch effect {
		case "slide":
			if off != 0 {
				oy = int32(off) * 4
			}
		case "wave":
			// sinusoidal vertical offset by line
			oy = int32(math.Sin(float64(idx+off)*0.9) * 6)
		case "orbit":
			// lines orbit around the tile centre
			ang := float64(off) * 0.6
			ox = int32(math.Sin(ang) * 8)
			oy = int32(math.Cos(ang) * 4)
		case "karaoke":
			if off == 0 {
				col = sdl.Color{R: accentColor.R, G: accentColor.G, B: accentColor.B, A: 255}
			} else {
				col.A = 120
			}
		case "bounce":
			if off == 0 {
				oy = int32(math.Abs(math.Sin(float64(idx)*2)) * 6)
			}
		case "zoom":
			if off == 0 {
				// enlarge current line by drawing twice offset
				ox = -1
			}
		case "glow":
			if off == 0 {
				col.A = 255
			} else {
				col.A = 100
			}
		case "typewriter":
			if off != 0 {
				col.A = 0
			}
		case "pulse":
			oy = int32(math.Sin(float64(idx+off)) * 3)
		case "shake":
			if off == 0 {
				ox = int32(math.Sin(float64(idx)*7) * 2)
			}
		case "flip":
			if off < 0 {
				oy = -oy
			}
		case "spiral":
			ang := float64(off) * 0.8
			ox = int32(math.Sin(ang) * 10)
			oy = int32(math.Cos(ang) * 6)
		case "zigzag":
			if off%2 == 0 {
				ox = 6
			} else {
				ox = -6
			}
		case "drop":
			if off > 0 {
				oy = int32(off) * 6
			}
		case "rise":
			if off < 0 {
				oy = int32(off) * 6
			}
		case "scatter":
			ox = int32((off*7)%9) - 4
			oy = int32((off*5)%7) - 3
		case "center":
			if off != 0 {
				ox = 0
				oy = int32(off) * lineH
			}
		case "mirror":
			if off > 0 {
				oy = -int32(off) * lineH
			}
		case "stagger":
			oy = int32(off)*lineH + int32(math.Sin(float64(off))*2)
		case "fadeup":
			if off != 0 {
				v := 200 - absInt(off)*40
				if v < 0 {
					v = 0
				}
				col.A = uint8(v)
			}
		case "fadecenter":
			if off != 0 {
				v := 180 - absInt(off)*50
				if v < 0 {
					v = 0
				}
				col.A = uint8(v)
			}
		case "highlight":
			if off == 0 {
				// The current line's emphasis, in the palette's warning hue so
				// it recolours with the theme instead of one fixed yellow.
				col = TextInk(ColorWarning)
			}
		case "none":
		default: // fade: dim non-current lines further
			if off != 0 {
				col.A = 160
			}
		}
		renderTextRaw(renderer, config, font, text, col,
			x+(size-int32(tw))/2+ox, midY+int32(off)*lineH+oy)
	}

	if idx < 0 {
		text := "…"
		tw, _, _ := measureUIText(font, text)
		renderText(renderer, config, font, text, ColorTextTertiary(),
			x+(size-int32(tw))/2, y+size-40)
	}
}

func execCommand(name string, args ...string) *exec.Cmd {
	return P().CommandContext(context.Background(), name, args...)
}

// Scene controller mapping, moved here from controller.go so the scene owns
// its own input.

func ctrlMusicPlayer(e *sdl.ControllerButtonEvent) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	// The audio settings panel is modal: while it is up it owns the pad.
	if musicSettings.open {
		return ctrlMusicSettings(e, appConfig)
	}
	// A music game owns the pad while it runs (musicquiz.go).
	if mgameActive() {
		return mgamePad(e, appConfig)
	}
	// So are the equaliser, Sound effects and AutoEQ panels, which a pad opens
	// with L2, R2 and from the settings (musicpanels.go).
	if musicPanelsOpen() {
		return musicPanelsPad(e, appConfig)
	}
	// Dark panel first: Select wakes it, and the mode decides whether the
	// transport buttons still act.
	if musicScreenOffActive() {
		if musicHandleScreenOffButton(e.Button, musicScreenModeFromConfig(appConfig)) {
			return true
		}
	}
	// The iPod layout has a pad map of its own (musicpod.go).
	if musicPodActive(appConfig) {
		return musicPodPad(e, appConfig)
	}
	if musicShelfHandlePad(e, appConfig) {
		return true
	}
	// While the search panel is up it takes the D-pad and the face buttons.
	if musicSearchActive() {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			musicSearchMoveSelection(-1)
			return true
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			musicSearchMoveSelection(1)
			return true
		case sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
			if !musicSearchPlay() {
				showToast("No song matches those initials", ToastInfo())
			}
			return true
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			musicCloseSearch()
			return true
		}
	}

	// The full-screen visualizer takes Left/Right (which visualizer) and Y
	// (dithering).
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		if musicVizKey(sdl.K_LEFT, appConfig) {
			return true
		}
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		if musicVizKey(sdl.K_RIGHT, appConfig) {
			return true
		}
	case sdl.CONTROLLER_BUTTON_Y:
		if musicVizKey(sdl.K_y, appConfig) {
			return true
		}
	}

	// The D-pad and A walk and press the media controls while one has the
	// focus (music_transport.go).
	ctlFocus := musicCtlHasFocus(appConfig)
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_X:
		musicArmSearchChord()
		musicTogglePause()
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if ctlFocus {
			// The controls' upper line, else release the press so Up steps
			// onto the top bar, the only Back, clock and bell this screen has.
			return musicCtlMove(appConfig, 0, -1)
		}
		music.mu.Lock()
		atTop := music.cursor <= 0
		if !atTop {
			music.cursor--
		}
		music.mu.Unlock()
		if atTop {
			// Nothing above the first track: Up steps onto the media controls,
			// and from there to the top bar.
			return musicCtlTakeFocus(appConfig)
		}
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		if ctlFocus {
			musicCtlDown(appConfig)
			return true
		}
		// musicChapters takes the same lock, so read the chapter list first:
		// taking it again while this handler holds it stops the UI thread.
		chapters := musicChapters()
		music.mu.Lock()
		limit := len(music.tracks) - 1
		if len(chapters) > 0 {
			limit = len(chapters) - 1
		}
		if music.cursor < limit {
			music.cursor++
		}
		music.mu.Unlock()
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_A:
		// A presses the focused media control, else plays the highlighted
		// playlist row.
		if musicCtlPressFocused(appConfig) {
			return true
		}
		music.mu.Lock()
		idx := music.cursor
		music.mu.Unlock()
		if ch := musicChapters(); len(ch) > 0 {
			musicPlayChapter(idx)
		} else {
			musicPlayTrack(idx)
		}
	case sdl.CONTROLLER_BUTTON_Y:
		// Y arms the Y+Left chord (background playback) as well as favoriting:
		// a Left pressed within the window consumes the chord instead.
		musicArmBackgroundChord()
		if fav, name, ok := musicFavoriteCurrent(); ok {
			if fav {
				showToast("Favorite: "+name, ToastSuccess())
			} else {
				showToast("Removed favorite: "+name, ToastInfo())
			}
		} else {
			showToast("Nothing to favorite yet", ToastInfo())
		}
	case sdl.CONTROLLER_BUTTON_START:
		// Start is the player's options (the player claims Start:
		// sceneClaimsStart): the Audio panel with the Now playing rows on top —
		// the visualizer, lyrics, the sleep timer, shuffle, repeat, speed —
		// which no button of their own reaches on every handheld
		// (music_nowplaying_rows.go). Over the full-screen visualizer it puts
		// the visualizer away.
		music.mu.Lock()
		full := music.visualizerFull
		music.visualizerFull = false
		music.mu.Unlock()
		if full {
			PlayNavSound()
		} else {
			openMusicSettingsPanel(appConfig)
		}
	case sdl.CONTROLLER_BUTTON_BACK:
		// Select darkens the panel; the panel keeps playing. B still goes back.
		musicToggleScreenOff()
	case sdl.CONTROLLER_BUTTON_B:
		if musicShelf.fromShelf {
			musicShelf.open = true
			musicShelfInvalidate()
			PlayBackSound()
			return true
		}
		music.mu.Lock()
		full := music.visualizerFull
		if full {
			music.visualizerFull = false
		}
		music.mu.Unlock()
		if !full {
			musicLeavePlayer(appConfig)
			goBackScene(appConfig)
		}
		PlayBackSound()
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		if musicTakeBackgroundChord() {
			musicToggleBackground(appConfig)
			return true
		}
		if ctlFocus {
			musicCtlMove(appConfig, -1, 0)
			return true
		}
		musicSeekBy(-10)
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		// X then Right is the search chord; undo the pause X applied so opening
		// search does not stop the music, then show the panel.
		if musicTakeSearchChord() {
			musicTogglePause()
			musicOpenSearch()
			return true
		}
		if ctlFocus {
			musicCtlMove(appConfig, 1, 0)
			return true
		}
		musicSeekBy(10)
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		musicPrev()
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		musicNext()
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_GUIDE:
		// Pads that report the logo/guide button get a shuffle toggle; the
		// on-screen Shuffle button and M on a keyboard reach the same state.
		if musicToggleShuffle() {
			showToast("Shuffle on", ToastSuccess())
		} else {
			showToast("Shuffle off", ToastInfo())
		}
		PlayNavSound()
	default:
		return false
	}
	return true
}

// ctrlMusicPEQPanel drives the equaliser panel from a pad: the D-pad picks a
// band and its gain, Y the preset, X flattens the band, B closes. The panel's
// keyboard handler does the work, so both stay the same.
func ctrlMusicPEQPanel(e *sdl.ControllerButtonEvent) bool {
	var key sdl.Keycode
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		key = sdl.K_LEFT
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		key = sdl.K_RIGHT
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		key = sdl.K_UP
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		key = sdl.K_DOWN
	case sdl.CONTROLLER_BUTTON_Y:
		key = sdl.K_y
	case sdl.CONTROLLER_BUTTON_X:
		key = sdl.K_x
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_A:
		key = sdl.K_ESCAPE
	default:
		return true
	}
	handleMusicPEQKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: key}})
	return true
}

// musicShoulder takes the triggers on the player (shoulders.go): in the iPod
// layout they page its lists; otherwise L2 opens the equaliser and R2 the
// Sound effects panel, and each closes its own panel again. It reports
// whether the press was used.
func musicShoulder(s padShoulder, config *Config) bool {
	if config == nil || !musicSceneActive() || musicSettings.open || virtualKeyboardActive {
		return false
	}
	if s != padL2 && s != padR2 {
		return false
	}
	if autoEQPanel.open || mgameActive() {
		return true
	}
	if musicPodShoulder(s, config) {
		return true
	}
	switch {
	case s == padL2 && musicEQ.panel:
		musicEQ.panel = false
		PlayBackSound()
	case s == padL2 && !musicFXPanel.open:
		musicPEQTogglePanel(config)
		PlayNavSound()
	case s == padR2 && musicFXPanel.open:
		musicFXPanelClose()
	case s == padR2 && !musicEQ.panel:
		musicFXPanelOpen()
	}
	return true
}

// Scene registration.
type musicScene struct{ sceneBase }

func (musicScene) render(r *sdl.Renderer, c *Config) bool { renderMusicPlayer(r, c); return true }

func (musicScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	handleMusicInput(e, c)
	return true
}

func (musicScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return ctrlMusicPlayer(e)
}

func init() { registerScene(musicScene{sceneBase{name: "MusicPlayer"}}) }
