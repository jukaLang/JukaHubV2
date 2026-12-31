package main

// stt_stream.go — offline speech while it is spoken.
//
// The one-shot recognizer (stt_local.go sttRunFast) starts vosk-cli after the
// clip ends, loads the model from the SD card and only then decodes: about six
// seconds for a three-second question on a Smart Pro. Here vosk-cli runs as a
// warm server (vosk-cli --serve, player/native/vosk-cli.c): the model loads
// once, while the user is still talking, and every chunk of the microphone is
// decoded as it is recorded. When the clip ends only the last fraction of a
// second is left, so the words are ready almost at once.
//
//   - The server starts when something is about to listen (the voice orb, the
//     game assistant, the "Hey Juka" listener, wakeword.go) and stops after
//     sttServeIdle without use — at once when memory runs low, or when a game
//     takes the screen and nothing in it needs the recognizer. The wake word
//     keeps it loaded while it listens (sttServeKeep).
//   - One utterance at a time (sttStream): the main thread hands audio to
//     Feed, which never blocks; a goroutine passes it to the server and keeps
//     the newest partial words for the orb. Finish asks for the final words.
//   - A package from before streaming has a vosk-cli without --serve
//     (sttServeFiles reads its --help), a server that dies or falls behind,
//     and every language but English all fall back to the one-shot path,
//     which still has the whole clip.
//
// Nothing is written to disk: audio goes through the pipe and is dropped.

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// sttServeIdle is how long the warm recognizer stays loaded after its last
	// use: long enough for a follow-up question, short enough to give its
	// memory and its core back soon after.
	sttServeIdle = 15 * time.Second
	// sttServeLoadWait bounds the model load from the SD card.
	sttServeLoadWait = 25 * time.Second
	// sttServeCallWait bounds one request; a server that does not answer is
	// killed (a hung decoder must not hold the orb).
	sttServeCallWait = 10 * time.Second
	// sttServeRetry is the pause after the server failed to start.
	sttServeRetry = time.Minute
	// sttServeStartAvail is the free memory a start needs (the small model
	// takes about 100-150 MB resident); sttServeKeepAvail is the floor under
	// which an idle server is stopped at once.
	sttServeStartAvail = 256 << 20
	sttServeKeepAvail  = 128 << 20
	// sttServeCheckEvery paces the idle and memory checks.
	sttServeCheckEvery = 5 * time.Second
	// sttServeMaxFrame matches the server's own limit.
	sttServeMaxFrame = 1 << 20
	// sttStreamQueue is how many chunks wait for the server (the orb's are
	// 128 ms: about a minute, far more than a model load).
	sttStreamQueue = 512
	// sttStreamPartialEvery paces the partial words when a stream asks for them.
	sttStreamPartialEvery = 250 * time.Millisecond
	// sttStreamStall drops a stream that nobody fed or ended for this long.
	sttStreamStall = 30 * time.Second

	sttServeUnknown int32 = 0
	sttServeYes     int32 = 1
	sttServeNo      int32 = 2
)

var (
	errSTTNoServe      = errors.New("this offline speech package has no streaming recognizer")
	errSTTServeDown    = errors.New("the offline speech server is not running")
	errSTTServeSlow    = errors.New("the offline speech model took too long to load")
	errSTTStreamBehind = errors.New("streamed recognition fell behind")
)

// ── Can it stream ────────────────────────────────────────────────────────

// sttServeCaps caches each vosk-cli's answer to --help, by size and time.
var sttServeCaps struct {
	mu sync.Mutex
	m  map[string]sttServeCap
}

type sttServeCap struct {
	size int64
	mod  time.Time
	ok   bool
}

// sttServeCapable reports whether bin has the server mode (its --help names
// --serve). known is false when the answer did not come in time (a slow card
// at boot): ask again later rather than take it as "cannot stream". Runs the
// binary once per build; not on the main thread.
func sttServeCapable(bin string) (ok, known bool) {
	info, err := os.Stat(bin)
	if err != nil {
		return false, true
	}
	sttServeCaps.mu.Lock()
	c, hit := sttServeCaps.m[bin]
	sttServeCaps.mu.Unlock()
	if hit && c.size == info.Size() && c.mod.Equal(info.ModTime()) {
		return c.ok, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := hiddenCommandContext(ctx, bin, "--help").Output()
	ok = strings.Contains(string(out), "--serve")
	if !ok && ctx.Err() != nil {
		return false, false // a slow card at boot: ask again next time
	}
	sttServeCaps.mu.Lock()
	if sttServeCaps.m == nil {
		sttServeCaps.m = map[string]sttServeCap{}
	}
	sttServeCaps.m[bin] = sttServeCap{size: info.Size(), mod: info.ModTime(), ok: ok}
	sttServeCaps.mu.Unlock()
	return ok, true
}

// sttServeFiles is the recognizer and model of the first installed package
// that streams, or "" — an old bundled copy beside the binary does not hide a
// newer download. sure is false when "" may only mean a slow --help (see
// sttServeCapable). Not on the main thread.
func sttServeFiles() (bin, model string, sure bool) {
	sure = true
	for _, dir := range []string{sttDownloadedDir(), sttBundledDir()} {
		b, m, ok := sttFastFilesIn(dir)
		if !ok {
			continue
		}
		serves, known := sttServeCapable(b)
		if serves {
			return b, m, true
		}
		sure = sure && known
	}
	return "", "", sure
}

// sttServeProbe is what the main thread knows about streaming here: unknown
// until a goroutine has looked (sttServeUsable starts one). retryAt
// (UnixNano) paces a look that could not tell.
var sttServeProbe struct {
	state   atomic.Int32
	running atomic.Bool
	retryAt atomic.Int64
}

// sttServeUsable reports whether the installed package streams. Main thread
// safe: the first call starts the look and answers false.
func sttServeUsable() bool {
	if !sttSupported() {
		return false
	}
	switch sttServeProbe.state.Load() {
	case sttServeYes:
		return true
	case sttServeUnknown:
		sttServeProbeStart()
	}
	return false
}

// sttServeProbeStart looks once in the background.
func sttServeProbeStart() {
	if time.Now().UnixNano() < sttServeProbe.retryAt.Load() ||
		!sttServeProbe.running.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer sttServeProbe.running.Store(false)
		switch bin, _, sure := sttServeFiles(); {
		case bin != "":
			sttServeProbe.state.Store(sttServeYes)
		case sure:
			sttServeProbe.state.Store(sttServeNo)
		default:
			// --help was too slow to answer: stay unknown and look again,
			// instead of turning streaming (and Hey Juka) off for the run.
			sttServeProbe.retryAt.Store(time.Now().Add(10 * time.Second).UnixNano())
		}
	}()
}

// sttServeForget is an install's word that the package changed: the server
// from the old one stops and the next use looks again.
func sttServeForget() {
	sttServeStop("offline speech was updated")
	sttServe.mu.Lock()
	sttServe.failedAt = time.Time{} // the new package gets its own try at once
	sttServe.mu.Unlock()
	sttServeProbe.state.Store(sttServeUnknown)
}

// sttMemAvailable is MemAvailable in bytes; 0 when unknown.
func sttMemAvailable() int64 {
	return androidPakMemAvailable("/proc/meminfo")
}

// ── The server ───────────────────────────────────────────────────────────

// sttServer is one running vosk-cli --serve.
type sttServer struct {
	cmd     *exec.Cmd
	in      io.WriteCloser
	out     *bufio.Reader
	ready   chan struct{} // closed once the model loaded or failed
	loadErr error         // set before ready closes
	exited  chan struct{}
	// ioMu: one request and its reply at a time. sessMu: one utterance at a
	// time (the server has one recognizer).
	ioMu    sync.Mutex
	sessMu  sync.Mutex
	busy    atomic.Int32 // streams using or waiting for it
	lastUse atomic.Int64 // UnixNano
	kill    sync.Once
	head    [5]byte
	// vocab caches the model's answer to known-word questions.
	vocabMu sync.Mutex
	vocab   map[string]bool
}

// sttServe is the one warm server.
var sttServe struct {
	mu       sync.Mutex
	srv      *sttServer
	failedAt time.Time
	reaping  bool
	// keep: the wake word listens, so idleness does not stop the server.
	keep atomic.Bool
}

// sttServeKeep says whether the wake word needs the server loaded.
func sttServeKeep(on bool) { sttServe.keep.Store(on) }

// sttServeWarm starts the server in the background so its model loads while
// the user talks. Any goroutine; free when it already runs.
func sttServeWarm() {
	if !sttSupported() || sttServeProbe.state.Load() == sttServeNo {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("voice", "offline speech warm-up stopped: %v", r)
			}
		}()
		if s, err := sttServerGet(); err == nil {
			s.release() // touches it: the reaper's idle clock starts now
		}
	}()
}

// sttServerGet returns the running server, starting one when there is none,
// for a warm-up or the wake word: only the light free-up makes room for it.
// Never on the main thread: it may run vosk-cli --help and start a process.
// Like sttServerGetFor, the server comes counted in busy: the caller must
// call release exactly once when done with it.
func sttServerGet() (*sttServer, error) { return sttServerGetFor(false) }

// sttServerGetFor is sttServerGet; asked (the orb's words, a clip the user
// recorded) lets the free-up take every step, apps left in the background
// included (memfree.go). A server it returns is already counted in busy,
// taken under sttServe.mu, so neither the reaper nor sttServeStopIdle (which
// decide under the same lock) can stop it between the hand-out and its use;
// the caller calls release exactly once (no error: nothing to release).
func sttServerGetFor(asked bool) (*sttServer, error) {
	sttServeMakeRoom(asked)
	sttServe.mu.Lock()
	defer sttServe.mu.Unlock()
	if s := sttServe.srv; s != nil && !s.dead() {
		s.touch()
		s.busy.Add(1)
		return s, nil
	}
	sttServe.srv = nil
	if !sttServe.failedAt.IsZero() && time.Since(sttServe.failedAt) < sttServeRetry {
		return nil, errSTTServeDown
	}
	if !sttLocalReady() {
		return nil, errSTTUnavailable
	}
	// sttServeMakeRoom freed what it could before the lock; part of the free
	// swap counts (memHeadroomMB).
	if memHeadroomMB(sttServeStartAvail>>20) < sttServeStartAvail>>20 {
		return nil, errSTTMemory
	}
	bin, model, sure := sttServeFiles()
	if bin == "" {
		if !sure {
			// A slow --help: look again in 10 s, not on every clip until then.
			sttServeProbe.retryAt.Store(time.Now().Add(10 * time.Second).UnixNano())
			return nil, errSTTServeDown
		}
		sttServeProbe.state.Store(sttServeNo)
		return nil, errSTTNoServe
	}
	sttServeProbe.state.Store(sttServeYes)
	s, err := sttServerStart(bin, model)
	if err != nil {
		sttServe.failedAt = time.Now()
		return nil, err
	}
	sttServe.failedAt = time.Time{}
	sttServe.srv = s
	s.busy.Add(1)
	if !sttServe.reaping {
		sttServe.reaping = true
		go sttServeReap()
	}
	return s, nil
}

func sttServerStart(bin, model string) (*sttServer, error) {
	cmd := hiddenCommand(bin, "--serve", "-m", model)
	// The decoder is single-threaded; so are its maths libraries here, which
	// leaves the other cores to the interface and a game.
	cmd.Env = append(os.Environ(), "OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1")
	cmd.Stderr = nil // diagnostics can contain recognized speech
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("offline speech server: %w", err)
	}
	s := &sttServer{cmd: cmd, in: in, out: bufio.NewReaderSize(out, 64<<10),
		ready: make(chan struct{}), exited: make(chan struct{})}
	s.touch()
	started := time.Now()
	go func() {
		_ = cmd.Wait()
		close(s.exited)
	}()
	go func() {
		typ, body, err := s.readFrame()
		switch {
		case err != nil:
			s.loadErr = fmt.Errorf("offline speech server: %w", err)
		case typ != 'K':
			s.loadErr = fmt.Errorf("offline speech server: %s", strings.TrimSpace(string(body)))
		}
		if s.loadErr != nil {
			s.stop()
			logWarn("voice", "%v", s.loadErr)
			// A model that will not load must not be started again for every
			// wake-word segment: the same back-off as a failed start.
			sttServe.mu.Lock()
			sttServe.failedAt = time.Now()
			sttServe.mu.Unlock()
		} else {
			logInfo("voice", "offline speech server ready in %s (pid %d, %s resident)",
				time.Since(started).Round(time.Millisecond), cmd.Process.Pid, sttProcRSS(cmd.Process.Pid))
		}
		close(s.ready)
	}()
	return s, nil
}

// sttProcRSS is a process's resident memory as /proc says it, for the log.
func sttProcRSS(pid int) string {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return "unknown"
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return "unknown"
}

func (s *sttServer) touch() { s.lastUse.Store(time.Now().UnixNano()) }

// release ends one use sttServerGetFor counted in busy, as recently used (so
// the reaper's idle clock starts now). Exactly once per server handed out.
func (s *sttServer) release() {
	s.touch()
	s.busy.Add(-1)
}

func (s *sttServer) dead() bool {
	select {
	case <-s.exited:
		return true
	default:
		return false
	}
}

// stop ends the process; safe to call twice and from any goroutine.
func (s *sttServer) stop() {
	s.kill.Do(func() {
		_ = s.in.Close()
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
	})
}

// waitReady waits for the model, at most sttServeLoadWait.
func (s *sttServer) waitReady() error {
	t := time.NewTimer(sttServeLoadWait)
	defer t.Stop()
	select {
	case <-s.ready:
		return s.loadErr
	case <-s.exited:
		return errSTTServeDown
	case <-t.C:
		s.stop()
		return errSTTServeSlow
	}
}

func (s *sttServer) readFrame() (byte, []byte, error) {
	if _, err := io.ReadFull(s.out, s.head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.LittleEndian.Uint32(s.head[1:])
	if n > sttServeMaxFrame {
		return 0, nil, errors.New("reply too large")
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(s.out, body); err != nil {
		return 0, nil, err
	}
	return s.head[0], body, nil
}

// call sends one request and reads its reply. A server that does not answer
// within sttServeCallWait is killed.
func (s *sttServer) call(typ byte, payload []byte) (byte, []byte, error) {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	if s.dead() {
		return 0, nil, errSTTServeDown
	}
	if len(payload) > sttServeMaxFrame {
		return 0, nil, errors.New("offline speech request too large")
	}
	timer := time.AfterFunc(sttServeCallWait, s.stop)
	defer timer.Stop()
	var head [5]byte
	head[0] = typ
	binary.LittleEndian.PutUint32(head[1:], uint32(len(payload)))
	if _, err := s.in.Write(head[:]); err != nil {
		s.stop()
		return 0, nil, fmt.Errorf("offline speech server: %w", err)
	}
	if len(payload) > 0 {
		if _, err := s.in.Write(payload); err != nil {
			s.stop()
			return 0, nil, fmt.Errorf("offline speech server: %w", err)
		}
	}
	rt, body, err := s.readFrame()
	if err != nil {
		s.stop()
		return 0, nil, fmt.Errorf("offline speech server: %w", err)
	}
	s.touch()
	if rt == 'X' {
		return rt, body, fmt.Errorf("offline speech server: %s", strings.TrimSpace(string(body)))
	}
	return rt, body, nil
}

// knownWords is the subset of words the model can recognize (a grammar word
// outside its vocabulary is skipped by Vosk). Cached per server.
func (s *sttServer) knownWords(words []string) ([]string, error) {
	s.vocabMu.Lock()
	if s.vocab == nil {
		s.vocab = map[string]bool{}
	}
	var ask []string
	for _, w := range words {
		if _, seen := s.vocab[w]; !seen {
			ask = append(ask, w)
		}
	}
	s.vocabMu.Unlock()
	if len(ask) > 0 {
		_, body, err := s.call('W', []byte(strings.Join(ask, "\n")))
		if err != nil {
			return nil, err
		}
		known := map[string]bool{}
		for _, w := range strings.Split(string(body), "\n") {
			known[strings.TrimSpace(w)] = true
		}
		s.vocabMu.Lock()
		for _, w := range ask {
			s.vocab[w] = known[w]
		}
		s.vocabMu.Unlock()
	}
	s.vocabMu.Lock()
	defer s.vocabMu.Unlock()
	var out []string
	for _, w := range words {
		if s.vocab[w] {
			out = append(out, w)
		}
	}
	return out, nil
}

// sttServeStop stops the warm server now, if one runs.
func sttServeStop(why string) {
	sttServe.mu.Lock()
	s := sttServe.srv
	sttServe.srv = nil
	sttServe.mu.Unlock()
	if s != nil {
		s.stop()
		logInfo("voice", "offline speech server stopped: %s", why)
	}
}

// sttServeMakeRoom frees memory for a server that is not running and would
// not fit (memfree.go), before sttServerGet takes the lock: the free-up may
// take seconds, and a start under the lock would hold every caller that long.
// Nothing happens with a server running, a failed start still cooling down,
// memory enough, or a game on screen (the wake word listens there: the
// game's memory and card are not touched for it). asked: a start the user
// asked for (memFreeSpeech, every step); otherwise a warm-up or the wake
// word's listening, which gets the light, rate-limited steps only and never
// closes an app (memFreeAIPreload).
func sttServeMakeRoom(asked bool) {
	if gameScreenSuspended() && !gameAssistOverlayActive() {
		return
	}
	if !sttServe.mu.TryLock() {
		return // a start or a stop is under way
	}
	running := sttServe.srv != nil && !sttServe.srv.dead()
	cooling := !sttServe.failedAt.IsZero() && time.Since(sttServe.failedAt) < sttServeRetry
	sttServe.mu.Unlock()
	if running {
		return
	}
	if cooling || sttServeProbe.state.Load() == sttServeNo {
		return
	}
	need := uint64(sttServeStartAvail >> 20)
	if memHeadroomMB(need) >= need {
		return
	}
	if asked {
		memFreeEnsure(context.Background(), need, memFreeSpeech, "offline speech")
		return
	}
	memFreeEnsure(context.Background(), need, memFreeAIPreload, "offline speech warm-up")
}

// sttServeStopIdle stops the warm server when no utterance uses it and none
// did for memFreeHelperIdle. forQuestion (the model starting for a question
// just recognised) needs the room more: then the server goes whenever no
// utterance uses it, even while the wake word keeps it. It never waits for
// the lock: a start or stop under way is not idle. It reports whether one
// was stopped. Any goroutine (memfree.go).
func sttServeStopIdle(why string, forQuestion bool) bool {
	if !sttServe.mu.TryLock() {
		return false
	}
	s := sttServe.srv
	idle := s != nil && !s.dead() && s.busy.Load() == 0 && (forQuestion ||
		(!sttServe.keep.Load() && time.Since(time.Unix(0, s.lastUse.Load())) >= memFreeHelperIdle))
	if idle {
		sttServe.srv = nil
	}
	sttServe.mu.Unlock()
	if !idle {
		return false
	}
	s.stop()
	logInfo("voice", "offline speech server stopped: %s", why)
	return true
}

// sttServeLoaded reports a server running or starting. It never waits for
// the lock (a start may hold it for seconds), so the main thread may ask.
func sttServeLoaded() bool {
	if !sttServe.mu.TryLock() {
		return true // a start or a stop is under way
	}
	defer sttServe.mu.Unlock()
	return sttServe.srv != nil && !sttServe.srv.dead()
}

// sttServeReap stops the server when it is not needed: idle past
// sttServeIdle (unless the wake word keeps it), a game on screen with nothing
// in it listening, or memory running low. One goroutine per running server.
func sttServeReap() {
	for {
		time.Sleep(sttServeCheckEvery)
		sttServe.mu.Lock()
		s := sttServe.srv
		if s == nil || s.dead() {
			sttServe.srv = nil
			sttServe.reaping = false
			sttServe.mu.Unlock()
			return
		}
		why := ""
		if s.busy.Load() == 0 {
			idle := time.Since(time.Unix(0, s.lastUse.Load()))
			keep := sttServe.keep.Load()
			switch {
			// The start gate's measure (swap credit counts), so a server swap
			// let start is not stopped and reloaded at once; a hard RAM floor
			// still stops it (memKeepShort).
			case memKeepShort(sttServeKeepAvail >> 20):
				why = "memory is low"
			case !keep && gameScreenSuspended() && !gameAssistOverlayActive():
				why = "a game has the screen"
			case !keep && idle >= sttServeIdle:
				why = "not used for a while"
			}
		}
		if why != "" {
			sttServe.srv = nil
			sttServe.reaping = false
		}
		sttServe.mu.Unlock()
		if why != "" {
			s.stop()
			logInfo("voice", "offline speech server stopped: %s", why)
			return
		}
	}
}

// ── One utterance ────────────────────────────────────────────────────────

// sttStreamOpts shapes one utterance.
type sttStreamOpts struct {
	grammar      []string      // phrases the recognizer may hear (nil: free speech)
	words        bool          // word times and confidences in the result
	partialEvery time.Duration // 0: no partial words
	// asked: the user asked for these words (the orb, a recorded clip), so a
	// server that does not fit may close apps left in the background to start
	// (sttServerGetFor). The wake word's segments leave it false.
	asked bool
}

// sttWord is one recognized word with its confidence and times (seconds from
// the start of the utterance's audio).
type sttWord struct {
	Word  string  `json:"word"`
	Conf  float64 `json:"conf"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// sttPartial pairs interim words with the amount of audio the recognizer had
// consumed when it produced them. The wake-word handoff uses that boundary
// when a Vosk build provides text without word timestamps.
type sttPartial struct {
	text       string
	audioBytes int
}

// sttStream is one utterance being recognized. Feed, Finish and Cancel belong
// to the main thread; Result, Abandon and the read-outs are safe anywhere.
type sttStream struct {
	opts     sttStreamOpts
	audio    chan []byte
	ended    bool
	cancel   atomic.Bool
	broken   atomic.Bool
	endpoint atomic.Bool
	partial  atomic.Value // sttPartial
	done     chan struct{}
	text     string
	words    []sttWord
	err      error
}

// sttStreamStart begins an utterance; the server starts (or is waited for) on
// the stream's own goroutine, and audio fed meanwhile waits in the queue.
func sttStreamStart(opts sttStreamOpts) *sttStream {
	s := &sttStream{opts: opts, audio: make(chan []byte, sttStreamQueue), done: make(chan struct{})}
	s.partial.Store(sttPartial{})
	go s.run()
	return s
}

// Feed queues 16 kHz mono PCM. It never blocks: a queue that is full means
// the recognizer fell behind, and the caller's one-shot fallback takes over.
func (s *sttStream) Feed(pcm []byte) {
	if s == nil || s.ended || len(pcm) == 0 {
		return
	}
	select {
	case s.audio <- append([]byte(nil), pcm...):
	default:
		s.broken.Store(true)
	}
}

// Finish ends the audio; the final words follow on Done.
func (s *sttStream) Finish() {
	if s == nil || s.ended {
		return
	}
	s.ended = true
	close(s.audio)
}

// Cancel drops the utterance.
func (s *sttStream) Cancel() {
	if s == nil {
		return
	}
	s.cancel.Store(true)
	s.Finish()
}

// Abandon drops the utterance from any goroutine once Finish has run.
func (s *sttStream) Abandon() {
	if s != nil {
		s.cancel.Store(true)
	}
}

// Done is closed when the result is in.
func (s *sttStream) Done() <-chan struct{} { return s.done }

// Partial is the words heard so far ("" before any).
func (s *sttStream) Partial() string {
	text, _ := s.PartialResult()
	return text
}

// PartialResult returns interim text and the PCM boundary it came from.
func (s *sttStream) PartialResult() (string, int) {
	if s == nil {
		return "", 0
	}
	p, _ := s.partial.Load().(sttPartial)
	return p.text, p.audioBytes
}

// Endpoint reports that the recognizer heard an utterance end and nothing
// new since: the speaker has finished a sentence.
func (s *sttStream) Endpoint() bool { return s != nil && s.endpoint.Load() }

// Result waits for the final words.
func (s *sttStream) Result(ctx context.Context) (string, error) {
	select {
	case <-s.done:
	case <-ctx.Done():
		s.Abandon()
		return "", ctx.Err()
	}
	if s.err != nil {
		return "", s.err
	}
	if s.broken.Load() {
		return "", errSTTStreamBehind
	}
	return s.text, nil
}

// Words is the final result's words (with opts.words). After Done.
func (s *sttStream) Words() ([]sttWord, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.words, nil
}

// Text is the final transcript. After Done.
func (s *sttStream) Text() string {
	if s == nil {
		return ""
	}
	return s.text
}

func (s *sttStream) run() {
	defer close(s.done)
	defer func() {
		if r := recover(); r != nil {
			s.err = fmt.Errorf("offline speech stream stopped: %v", r)
		}
	}()
	srv, err := sttServerGetFor(s.opts.asked)
	if err != nil {
		s.err = err
		return
	}
	defer srv.release() // busy was counted under sttServe.mu by the getter
	if err := srv.waitReady(); err != nil {
		s.err = err
		return
	}
	srv.sessMu.Lock()
	defer srv.sessMu.Unlock()
	defer srv.touch()
	if s.cancel.Load() {
		// Dropped while the model loaded or another utterance ran.
		s.err = context.Canceled
		return
	}
	flags := byte(0)
	if s.opts.words {
		flags |= 1
	}
	begin := []byte{flags}
	if len(s.opts.grammar) > 0 {
		g, _ := json.Marshal(s.opts.grammar)
		begin = append(begin, g...)
	}
	if _, _, err := srv.call('B', begin); err != nil {
		s.err = err
		return
	}
	var segs []string
	var lastPartial time.Time
	audioBytes := 0
	stall := time.NewTimer(sttStreamStall)
	defer stall.Stop()
	for open := true; open; {
		var chunk []byte
		select {
		case chunk, open = <-s.audio:
		case <-stall.C:
			// Nobody fed or ended it: a caller lost track of it.
			s.cancel.Store(true)
			open = false
		}
		if !open {
			break
		}
		if !stall.Stop() {
			select {
			case <-stall.C:
			default:
			}
		}
		stall.Reset(sttStreamStall)
		if s.cancel.Load() {
			continue
		}
		audioBytes += len(chunk)
		typ := byte('A')
		if s.opts.partialEvery > 0 && time.Since(lastPartial) >= s.opts.partialEvery {
			typ, lastPartial = 'P', time.Now()
		}
		rt, body, err := srv.call(typ, chunk)
		if err != nil {
			s.err = err
			return
		}
		switch rt {
		case 'R':
			text, words := sttParseResult(body)
			if text != "" {
				segs = append(segs, text)
			}
			s.words = append(s.words, words...)
			s.endpoint.Store(true)
			s.partial.Store(sttPartial{text: strings.Join(segs, " "), audioBytes: audioBytes})
		case 'P':
			var p struct {
				Partial string `json:"partial"`
			}
			if json.Unmarshal(body, &p) == nil {
				p.Partial = strings.TrimSpace(p.Partial)
				if p.Partial != "" {
					s.endpoint.Store(false)
				}
				s.partial.Store(sttPartial{
					text:       strings.TrimSpace(strings.Join(append(segs[:len(segs):len(segs)], p.Partial), " ")),
					audioBytes: audioBytes,
				})
			}
		}
	}
	rt, body, err := srv.call('E', nil)
	if s.cancel.Load() {
		s.err = context.Canceled
		return
	}
	if err != nil {
		s.err = err
		return
	}
	if rt != 'F' {
		s.err = errors.New("offline speech server: unexpected reply")
		return
	}
	text, words := sttParseResult(body)
	if text != "" {
		segs = append(segs, text)
	}
	s.words = append(s.words, words...)
	s.text = strings.TrimSpace(strings.Join(segs, " "))
}

// sttParseResult reads a Vosk result: its text and, when asked for, its
// words. Pure.
func sttParseResult(body []byte) (string, []sttWord) {
	var r struct {
		Text   string    `json:"text"`
		Result []sttWord `json:"result"`
	}
	if json.Unmarshal(body, &r) != nil {
		return "", nil
	}
	return strings.TrimSpace(r.Text), r.Result
}

// sttServeClipChunk is the audio per request when a whole clip goes to the
// warm server (one second).
const sttServeClipChunk = 32000

// sttServeTranscribe recognizes a recorded 16 kHz mono WAV with the warm
// server (started when none runs): the Voice command page, voice shortcuts
// and English dictation then skip the one-shot recognizer's model load.
// errSTTNoServe: the package cannot stream. Not on the main thread.
func sttServeTranscribe(ctx context.Context, wav []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err // given up already: do not load the server for it
	}
	switch sttServeProbe.state.Load() {
	case sttServeNo:
		return "", errSTTNoServe
	case sttServeUnknown:
		// --help was slow a moment ago: the one-shot recognizer now, the
		// server again after the pause sttServeProbeStart keeps.
		if time.Now().UnixNano() < sttServeProbe.retryAt.Load() {
			return "", errSTTNoServe
		}
	}
	if !sttSupported() {
		return "", errSTTNoServe
	}
	// vkEncodeWAV's header, as vosk-cli's one-shot mode checks it.
	if len(wav) < 44 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" ||
		binary.LittleEndian.Uint16(wav[20:]) != 1 || binary.LittleEndian.Uint16(wav[22:]) != 1 ||
		binary.LittleEndian.Uint32(wav[24:]) != 16000 || binary.LittleEndian.Uint16(wav[34:]) != 16 ||
		string(wav[36:40]) != "data" {
		return "", errors.New("offline speech: expected mono 16-bit 16 kHz WAV")
	}
	pcm := wav[44:]
	// One goroutine owns this stream's Feed and Finish.
	st := sttStreamStart(sttStreamOpts{asked: true})
	for len(pcm) > 0 {
		n := min(len(pcm), sttServeClipChunk)
		st.Feed(pcm[:n])
		pcm = pcm[n:]
	}
	st.Finish()
	return st.Result(ctx)
}

// sttStreamChoice keeps the local transcript ready when it will be used first.
// After a wake-word handoff the model is already warm, so Automatic can also
// decode a backup while Groq remains the preferred transcriber.
func sttStreamChoice(mode, key string, online, local, wake bool) bool {
	if !local {
		return false
	}
	_, localFirst, localFallback := sttPreviewChoice(mode, key, online, local)
	return localFirst || wake && localFallback
}

// sttStreamWanted reports whether the orb should stream its clip. A wake
// handoff can keep a ready offline fallback without delaying Groq.
func sttStreamWanted(config *Config, wake bool) bool {
	if !sttSupported() || !sttLocalReady() || sttServeProbe.state.Load() == sttServeNo {
		return false
	}
	return sttStreamChoice(sttModeOf(config), groqAPIKey(), IsOnline(), true, wake)
}
