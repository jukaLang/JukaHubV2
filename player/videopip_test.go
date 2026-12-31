package main

import (
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// TestIngameHUDPipFrame checks the picture conversion: a frame is scaled whole
// into 480×270 on black (bars for another shape) in BT.601 colours. Pure.
func TestIngameHUDPipFrame(t *testing.T) {
	dst := make([]byte, ingameHUDPipW*ingameHUDPipH*4)
	px := func(x, y int) (r, g, b, a uint8) {
		o := (y*ingameHUDPipW + x) * 4
		return dst[o], dst[o+1], dst[o+2], dst[o+3]
	}

	// 32×18 (16:9) all red: Y=81, U=90, V=240 -> (255, 0, 0), whole picture.
	const vw, vh = 32, 18
	raw := make([]byte, vw*vh*3/2)
	ySize := vw * vh
	for i := 0; i < ySize; i++ {
		raw[i] = 81
	}
	for i := ySize; i < ySize+ySize/4; i++ {
		raw[i] = 90
	}
	for i := ySize + ySize/4; i < len(raw); i++ {
		raw[i] = 240
	}
	if !ingameHUDPipFrame(raw, vw, vh, dst) {
		t.Fatal("a 16:9 IYUV frame was refused")
	}
	if r, g, b, a := px(0, 0); r != 255 || g != 0 || b != 0 || a != 255 {
		t.Fatalf("corner pixel = %d,%d,%d,%d, want 255,0,0,255", r, g, b, a)
	}
	if r, g, b, a := px(ingameHUDPipW-1, ingameHUDPipH-1); r != 255 || g != 0 || b != 0 || a != 255 {
		t.Fatalf("far corner pixel = %d,%d,%d,%d, want 255,0,0,255", r, g, b, a)
	}

	// 8×16 (tall) white: bars left and right, the picture between them.
	const tw, th = 8, 16
	raw = make([]byte, tw*th*3/2)
	for i := 0; i < tw*th; i++ {
		raw[i] = 235
	}
	for i := tw * th; i < len(raw); i++ {
		raw[i] = 128
	}
	if !ingameHUDPipFrame(raw, tw, th, dst) {
		t.Fatal("a tall IYUV frame was refused")
	}
	// The picture is 135 wide in the middle: x = 172..306.
	if r, g, b, a := px(171, 10); r != 0 || g != 0 || b != 0 || a != 255 {
		t.Fatalf("left bar pixel = %d,%d,%d,%d, want 0,0,0,255", r, g, b, a)
	}
	if r, g, b, a := px(172, 10); r != 255 || g != 255 || b != 255 || a != 255 {
		t.Fatalf("picture pixel = %d,%d,%d,%d, want white", r, g, b, a)
	}
	if r, g, b, a := px(306, 10); r != 255 || g != 255 || b != 255 || a != 255 {
		t.Fatalf("right picture pixel = %d,%d,%d,%d, want white", r, g, b, a)
	}
	if r, g, b, a := px(307, 10); r != 0 || g != 0 || b != 0 || a != 255 {
		t.Fatalf("right bar pixel = %d,%d,%d,%d, want 0,0,0,255", r, g, b, a)
	}

	if ingameHUDPipFrame(raw, 7, th, dst) {
		t.Fatal("a frame with an odd width was accepted")
	}
	if ingameHUDPipFrame(raw[:8], tw, th, dst) {
		t.Fatal("a short frame was accepted")
	}
	if ingameHUDPipFrame(raw, tw, th, dst[:16]) {
		t.Fatal("a short destination was accepted")
	}
}

// TestIngameHUDPublishFrameHeader checks a video picture's header: the anchor,
// design height and video flag the hook reads, up to the taller file; a card
// keeps the top-centre anchor and no flags.
func TestIngameHUDPublishFrameHeader(t *testing.T) {
	prevFile, prevSeq, prevPath := ingameHUD.file, ingameHUD.seq, ingameHUD.path
	t.Cleanup(func() { ingameHUD.file, ingameHUD.seq, ingameHUD.path = prevFile, prevSeq, prevPath })
	path := filepath.Join(t.TempDir(), "osd.bin")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if err := f.Truncate(int64(ingameHUDHeader + ingameHUDMaxW*ingameHUDFileMaxH*4)); err != nil {
		t.Fatal(err)
	}
	ingameHUD.file, ingameHUD.seq, ingameHUD.path = f, 0, path

	img := image.NewRGBA(image.Rect(0, 0, ingameHUDPipW, ingameHUDPipH))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 10, 20, 30, 255
	}
	if !ingameHUDPublishFrame(img, 0, ingameHUDPipDesignH, ingameHUDPipAnchor, ingameHUDPipFlagVideo) {
		t.Fatal("a video picture was refused")
	}
	hdr := make([]byte, ingameHUDHeader)
	if _, err := f.ReadAt(hdr, 0); err != nil {
		t.Fatal(err)
	}
	le := func(off int) uint32 { return binary.LittleEndian.Uint32(hdr[off:]) }
	if string(hdr[:8]) != ingameHUDMagic {
		t.Fatalf("magic = %q, want %q", hdr[:8], ingameHUDMagic)
	}
	if le(12) != ingameHUDPipW || le(16) != ingameHUDPipH {
		t.Fatalf("size = %dx%d, want %dx%d", le(12), le(16), ingameHUDPipW, ingameHUDPipH)
	}
	if le(24) != ingameHUDPipAnchor || le(28) != ingameHUDPipDesignH || le(40) != ingameHUDPipFlagVideo {
		t.Fatalf("anchor=%d design=%d flags=%d, want %d/%d/%d",
			le(24), le(28), le(40), ingameHUDPipAnchor, ingameHUDPipDesignH, ingameHUDPipFlagVideo)
	}
	if le(8) != 2 || le(36) != 2 {
		t.Fatalf("seq=%d seq2=%d, want 2 and 2", le(8), le(36))
	}
	pix := make([]byte, ingameHUDPipW*ingameHUDPipH*4)
	if _, err := f.ReadAt(pix, ingameHUDHeader); err != nil {
		t.Fatal(err)
	}
	if le(32) != ingameHUDSum(pix) {
		t.Fatalf("sum = %d, want %d", le(32), ingameHUDSum(pix))
	}

	card := image.NewRGBA(image.Rect(0, 0, 320, 60))
	if !ingameHUDPublish(card, 1500) {
		t.Fatal("a card was refused")
	}
	if _, err := f.ReadAt(hdr, 0); err != nil {
		t.Fatal(err)
	}
	if le(24) != 0 || le(40) != 0 {
		t.Fatalf("card anchor=%d flags=%d, want 0/0", le(24), le(40))
	}

	tall := image.NewRGBA(image.Rect(0, 0, 16, ingameHUDFileMaxH+1))
	if ingameHUDPublishFrame(tall, 0, ingameHUDPipDesignH, ingameHUDPipAnchor, ingameHUDPipFlagVideo) {
		t.Fatal("a picture taller than the file was accepted")
	}
}

// TestGameMenuVideoOverGameRow checks the in-game menu's Video over games
// row: shown with a v2 hook, its line changes with the switch and the running
// game's hook, and A turns the stored setting off and on.
func TestGameMenuVideoOverGameRow(t *testing.T) {
	prevHook := videoOverGameHookReady
	prevOn := videoOverGameLive.Load()
	prevCache := gmCache
	prevOverlay := gaOverlay
	prevCfg := appConfig
	prevFile, prevPip := ingameHUD.file, ingameHUD.pip
	t.Cleanup(func() {
		videoOverGameHookReady = prevHook
		videoOverGameLive.Store(prevOn)
		gmCache = prevCache
		gaOverlay = prevOverlay
		appConfig = prevCfg
		ingameHUD.file, ingameHUD.pip = prevFile, prevPip
	})
	videoOverGameHookReady = func() bool { return true }
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	appConfig = cfg
	gaOverlay.active, gaOverlay.openedAt, gaOverlay.mode, gaOverlay.title = true, time.Now(), gaModeMenu, "Test Game"
	videoOverGameBind(cfg)

	rowIndex := -1
	for i, it := range gmItems(cfg) {
		if it == gmVideoOverGame {
			rowIndex = i
			break
		}
	}
	if rowIndex < 0 {
		t.Fatal("in-game menu has no Video over games row with a v2 hook")
	}
	videoOverGameHookReady = func() bool { return false }
	gmCache.openedAt, gmCache.at, gmCache.items, gmCache.labels = time.Time{}, time.Time{}, nil, nil
	for _, it := range gmItems(cfg) {
		if it == gmVideoOverGame {
			t.Fatal("Video over games row shown without a v2 hook")
		}
	}
	videoOverGameHookReady = func() bool { return true }

	cases := []struct {
		name     string
		on       bool
		attached bool
		want     string
	}{
		{"off", false, true, "Off · a video closes when the game resumes · A turns on"},
		{"on over the game", true, true, "On · a video stays over the running game, with sound · A turns off"},
		{"on before a game", true, false, "On · starts with the next game · A turns off"},
	}
	for _, tc := range cases {
		label, sub := gmVideoOverGameLabel(tc.on, tc.attached)
		if label != "Video over games" || sub != tc.want {
			t.Fatalf("%s: %q / %q, want %q", tc.name, label, sub, tc.want)
		}
	}

	// A on the row turns it off, stores it, and A again turns it back on.
	gmCache.openedAt, gmCache.at, gmCache.items, gmCache.labels = time.Time{}, time.Time{}, nil, nil
	gaOverlay.sel = rowIndex
	gmPress(cfg, gaBtnA)
	if videoOverGameLive.Load() || videoOverGameEnabled(cfg) {
		t.Fatalf("A on the row: live=%v stored=%v, want off", videoOverGameLive.Load(), videoOverGameEnabled(cfg))
	}
	gmCache.openedAt, gmCache.at, gmCache.items, gmCache.labels = time.Time{}, time.Time{}, nil, nil
	gaOverlay.sel = rowIndex
	gmPress(cfg, gaBtnA)
	if !videoOverGameLive.Load() || !videoOverGameEnabled(cfg) {
		t.Fatalf("A again: live=%v stored=%v, want on", videoOverGameLive.Load(), videoOverGameEnabled(cfg))
	}
}

// TestVideoOverlayCleanupKeepsPiP checks a video the in-game overlay started
// keeps playing in the floating window when the game's hook draws it over the
// running game, and the menu hint says B goes back to the game.
func TestVideoOverlayCleanupKeepsPiP(t *testing.T) {
	prev := saveGmVideoGlobals()
	t.Cleanup(prev.restore)
	prevFile, prevPip, prevOn := ingameHUD.file, ingameHUD.pip, videoOverGameLive.Load()
	t.Cleanup(func() {
		ingameHUD.file, ingameHUD.pip = prevFile, prevPip
		videoOverGameLive.Store(prevOn)
	})
	cfg, _ := gmVideoTestConfig(t)
	appConfig = cfg
	embeddedPlayer.mu.Lock()
	embeddedPlayer.phase = "playing"
	embeddedPlayer.mu.Unlock()
	f, err := os.CreateTemp(t.TempDir(), "osd*.bin")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	ingameHUD.file, ingameHUD.pip = f, true
	videoOverGameLive.Store(true)

	sess := &playbackSession{pageURL: "/card/clip.mp4"}
	playbackMu.Lock()
	playbackCurrent = sess
	playbackMu.Unlock()
	videoMiniMu.Lock()
	videoMiniOn, videoMiniScene = true, 0
	videoMiniMu.Unlock()
	gaOverlay.active, gaOverlay.openedAt, gaOverlay.mode, gaOverlay.title = true, time.Now(), gaModeMenu, "Test Game"
	gmv.path = sess.pageURL
	gaLink.video.Store(9)

	hints := videoMiniHints()
	if len(hints) != 2 || !strings.Contains(hints[1], "Back to game") || strings.Contains(hints[1], "Close") {
		t.Fatalf("PiP menu hints = %q, want B Back to game", hints)
	}
	if !videoStaysOverGame() {
		t.Fatal("a floating video over the menu does not stay over the game with the hook")
	}
	gmVideoOverlayCleanup()
	if got := playbackCurrentSession(); got != sess {
		t.Fatalf("cleanup stopped the kept video: current=%p want=%p", got, sess)
	}
	if !videoMiniActive() {
		t.Fatal("the kept video is no longer in the floating window")
	}
	if gmv.path != "" || gaLink.video.Load() != 0 {
		t.Fatalf("cleanup left overlay state: path=%q heartbeat=%d", gmv.path, gaLink.video.Load())
	}

	// With the switch off the overlay's video closes, as before: the hint
	// says Close and the video no longer stays over the game.
	videoOverGameLive.Store(false)
	if videoStaysOverGame() {
		t.Fatal("a video stays over the game with Video over games off")
	}
	if hints := videoMiniHints(); len(hints) != 2 || !strings.Contains(hints[1], "Close") || strings.Contains(hints[1], "Back to game") {
		t.Fatalf("menu hints with Video over games off = %q, want B Close", hints)
	}
}

// TestIngameHUDPipTick checks the parked loop's stream of the floating video
// into the hook's file: the bottom-right video picture reaches the header,
// a card in the way (busyUntil) holds it back, and a paused frame is written
// again before the hook's own time-out runs out.
func TestIngameHUDPipTick(t *testing.T) {
	prevFile, prevSeq, prevPath := ingameHUD.file, ingameHUD.seq, ingameHUD.path
	prevPip, prevAt, prevLast, prevPipSeq := ingameHUD.pip, ingameHUD.pipAt, ingameHUD.pipLast, ingameHUD.pipSeq
	prevRaw, prevImg, prevBusy := ingameHUD.pipRaw, ingameHUD.pipImg, ingameHUD.busyUntil
	prevOn := videoOverGameLive.Load()
	t.Cleanup(func() {
		ingameHUD.file, ingameHUD.seq, ingameHUD.path = prevFile, prevSeq, prevPath
		ingameHUD.pip, ingameHUD.pipAt, ingameHUD.pipLast, ingameHUD.pipSeq = prevPip, prevAt, prevLast, prevPipSeq
		ingameHUD.pipRaw, ingameHUD.pipImg, ingameHUD.busyUntil = prevRaw, prevImg, prevBusy
		videoOverGameLive.Store(prevOn)
	})
	prev := saveGmVideoGlobals()
	t.Cleanup(prev.restore)

	path := filepath.Join(t.TempDir(), "osd.bin")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if err := f.Truncate(int64(ingameHUDHeader + ingameHUDMaxW*ingameHUDFileMaxH*4)); err != nil {
		t.Fatal(err)
	}
	ingameHUD.file, ingameHUD.seq, ingameHUD.path = f, 0, path
	ingameHUD.pip, ingameHUD.pipAt, ingameHUD.pipLast, ingameHUD.pipSeq = true, time.Time{}, time.Time{}, 0
	ingameHUD.busyUntil = time.Time{}
	videoOverGameLive.Store(true)

	// A paused 32×18 red frame in the floating window.
	const vw, vh = 32, 18
	raw := make([]byte, vw*vh*3/2)
	ySize := vw * vh
	for i := 0; i < ySize; i++ {
		raw[i] = 81
	}
	for i := ySize; i < ySize+ySize/4; i++ {
		raw[i] = 90
	}
	for i := ySize + ySize/4; i < len(raw); i++ {
		raw[i] = 240
	}
	embeddedPlayer.mu.Lock()
	embeddedPlayer.phase = "paused"
	embeddedPlayer.currentRaw = raw
	embeddedPlayer.width, embeddedPlayer.height = vw, vh
	embeddedPlayer.frameSeq = 7
	embeddedPlayer.mu.Unlock()
	videoMiniMu.Lock()
	videoMiniOn, videoMiniScene = true, 0
	videoMiniMu.Unlock()

	readHeader := func() []byte {
		hdr := make([]byte, ingameHUDHeader)
		if _, err := f.ReadAt(hdr, 0); err != nil {
			t.Fatal(err)
		}
		return hdr
	}
	ingameHUDPipTick()
	hdr := readHeader()
	le := func(off int) uint32 { return binary.LittleEndian.Uint32(hdr[off:]) }
	if le(12) != ingameHUDPipW || le(16) != ingameHUDPipH || le(24) != ingameHUDPipAnchor || le(28) != ingameHUDPipDesignH || le(40) != ingameHUDPipFlagVideo {
		t.Fatalf("pictures = %dx%d anchor=%d design=%d flags=%d, want %dx%d anchor %d design %d flags %d",
			le(12), le(16), le(24), le(28), le(40), ingameHUDPipW, ingameHUDPipH, ingameHUDPipAnchor, ingameHUDPipDesignH, ingameHUDPipFlagVideo)
	}
	if le(8) != 2 {
		t.Fatalf("first picture seq = %d, want 2", le(8))
	}
	pix := make([]byte, ingameHUDPipW*ingameHUDPipH*4)
	if _, err := f.ReadAt(pix, ingameHUDHeader); err != nil {
		t.Fatal(err)
	}
	if pix[0] != 255 || pix[1] != 0 || pix[2] != 0 || pix[3] != 255 {
		t.Fatalf("first pixel = %d,%d,%d,%d, want 255,0,0,255", pix[0], pix[1], pix[2], pix[3])
	}
	if ingameHUD.pipSeq != 7 {
		t.Fatalf("pipSeq = %d, want 7", ingameHUD.pipSeq)
	}

	// Within the publish gap nothing new is written.
	ingameHUDPipTick()
	if seq := binary.LittleEndian.Uint32(readHeader()[8:]); seq != 2 {
		t.Fatalf("picture written inside the gap: seq = %d, want 2", seq)
	}
	// A card up (busyUntil) holds the picture back.
	ingameHUD.pipAt = time.Time{}
	ingameHUD.busyUntil = time.Now().Add(time.Second)
	ingameHUDPipTick()
	if seq := binary.LittleEndian.Uint32(readHeader()[8:]); seq != 2 {
		t.Fatalf("picture written under a card: seq = %d, want 2", seq)
	}
	// The same paused frame is written again once the gap and the refresh
	// time have passed, before the hook's own time-out.
	ingameHUD.busyUntil = time.Time{}
	ingameHUD.pipAt = time.Now().Add(-time.Second)
	ingameHUD.pipLast = time.Now().Add(-time.Second)
	ingameHUDPipTick()
	if seq := binary.LittleEndian.Uint32(readHeader()[8:]); seq != 4 {
		t.Fatalf("paused frame not refreshed: seq = %d, want 4", seq)
	}
	// An idle player writes nothing.
	ingameHUD.pipAt, ingameHUD.pipLast = time.Time{}, time.Time{}
	embeddedPlayer.mu.Lock()
	embeddedPlayer.phase = "idle"
	embeddedPlayer.currentRaw = nil
	embeddedPlayer.mu.Unlock()
	ingameHUDPipTick()
	if seq := binary.LittleEndian.Uint32(readHeader()[8:]); seq != 4 {
		t.Fatalf("picture written with no video: seq = %d, want 4", seq)
	}
}

// TestQueueVideoAudioHeldPacesSilently checks the silent fallback: when a
// game holds the sound card and no shared mix keeps the media output, video
// sound waits out its real playing time instead of racing through the file
// (which used to drag the picture's clock with it).
func TestQueueVideoAudioHeldPacesSilently(t *testing.T) {
	outAudio.mu.Lock()
	prevSusp, prevMix, prevKeeps, prevDevs := outAudio.suspended, outAudio.gameMix, outAudio.gameKeeps, outAudio.devs
	outAudio.suspended, outAudio.gameMix = true, ""
	outAudio.gameKeeps = nil
	outAudio.devs = map[sdl.AudioDeviceID]*outDev{42: {}}
	outAudio.mu.Unlock()
	videoAudioMutex.Lock()
	prevDev, prevOK, prevRate, prevFed, prevSkipped := videoAudioDev, videoAudioOK, videoAudioRate, videoAudioFed, videoAudioSkipped
	videoAudioDev, videoAudioOK, videoAudioRate = 42, true, 48000
	videoAudioFed, videoAudioSkipped = 0, 0
	videoAudioMutex.Unlock()
	t.Cleanup(func() {
		outAudio.mu.Lock()
		outAudio.suspended, outAudio.gameMix, outAudio.gameKeeps, outAudio.devs = prevSusp, prevMix, prevKeeps, prevDevs
		outAudio.mu.Unlock()
		videoAudioMutex.Lock()
		videoAudioDev, videoAudioOK, videoAudioRate, videoAudioFed, videoAudioSkipped = prevDev, prevOK, prevRate, prevFed, prevSkipped
		videoAudioMutex.Unlock()
	})
	// The device is already open for this test (no SDL open on a test machine).
	videoAudioInitOnce.Do(func() {})

	pcm := make([]byte, 48000*4/20) // 50 ms of stereo S16 at 48 kHz
	start := time.Now()
	QueueVideoAudio(pcm, 1)
	elapsed := time.Since(start)
	if elapsed < 40*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("held output paced %v for 50 ms of sound, want about 50 ms", elapsed)
	}
	videoAudioMutex.Lock()
	fed, skipped := videoAudioFed, videoAudioSkipped
	videoAudioMutex.Unlock()
	if fed != int64(len(pcm)) || skipped != 0 {
		t.Fatalf("fed=%d skipped=%d, want %d and 0 (counted as played at real time)", fed, skipped, len(pcm))
	}
}

// TestMusicGameVideoPrepared checks when the hand-off keeps the shared mix
// open for a video over the game.
func TestMusicGameVideoPrepared(t *testing.T) {
	now := time.Now()
	ok := &musicGamePlan{at: now, canMix: true, videoReady: true}
	if !musicGameVideoPrepared(ok, true, now) {
		t.Fatal("a video-ready plan that applied can open the mix")
	}
	if musicGameVideoPrepared(ok, false, now) {
		t.Fatal("a plan the child's environment does not carry must not open the mix")
	}
	if musicGameVideoPrepared(&musicGamePlan{at: now, canMix: true}, true, now) {
		t.Fatal("a music-only plan must not open the mix with nothing playing")
	}
	if musicGameVideoPrepared(&musicGamePlan{at: now, videoReady: true}, true, now) {
		t.Fatal("a plan that cannot share the card must not open the mix")
	}
	if musicGameVideoPrepared(&musicGamePlan{at: now.Add(-musicGamePlanTTL - time.Second), canMix: true, videoReady: true}, true, now) {
		t.Fatal("a stale plan must not open the mix")
	}
	if musicGameVideoPrepared(nil, true, now) {
		t.Fatal("no plan must not open the mix")
	}
}
