package main

// jukalinux_camera_test.go — the Camera app's live preview: the V4L2 layout,
// frame decoding, the picture a window shows, Capture, device switching and
// the device being stopped while nobody can see it.

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxTestCameraSource is a camera a test feeds frames into. A source made by
// newJlxTestCameraBlockingCloseSource holds Close until releaseClose is called,
// to simulate a device whose stop blocks.
type jlxTestCameraSource struct {
	frames       chan jlxCameraRaw
	closed       chan struct{}
	once         sync.Once
	framesOnce   sync.Once
	err          error
	closeEntered chan struct{}
	closeRelease chan struct{}
	releaseOnce  sync.Once
}

func newJlxTestCameraSource() *jlxTestCameraSource {
	return &jlxTestCameraSource{frames: make(chan jlxCameraRaw, 4), closed: make(chan struct{})}
}

func newJlxTestCameraBlockingCloseSource() *jlxTestCameraSource {
	s := newJlxTestCameraSource()
	s.closeEntered = make(chan struct{})
	s.closeRelease = make(chan struct{})
	return s
}

func (s *jlxTestCameraSource) Frames() <-chan jlxCameraRaw { return s.frames }
func (s *jlxTestCameraSource) Error() error                { return s.err }
func (s *jlxTestCameraSource) Close() {
	s.once.Do(func() {
		if s.closeEntered != nil {
			close(s.closeEntered)
		}
		if s.closeRelease != nil {
			<-s.closeRelease
		}
		close(s.closed)
		s.framesOnce.Do(func() { close(s.frames) })
	})
}

func (s *jlxTestCameraSource) send(raw jlxCameraRaw) { s.frames <- raw }

// unplug ends the frame stream from outside, as an unplugged device or a
// camera that dropped the stream does. err is what Error reports afterwards.
// The source still closes normally through Close.
func (s *jlxTestCameraSource) unplug(err error) {
	s.err = err
	s.framesOnce.Do(func() { close(s.frames) })
}

// jlxTestCameraGate holds a fake scan or open until open is called. wait can
// be called again after open and returns at once.
type jlxTestCameraGate struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	relOnce sync.Once
}

func newJlxTestCameraGate() *jlxTestCameraGate {
	return &jlxTestCameraGate{started: make(chan struct{}), release: make(chan struct{})}
}

func (g *jlxTestCameraGate) wait() {
	g.once.Do(func() { close(g.started) })
	<-g.release
}

func (g *jlxTestCameraGate) open() {
	g.relOnce.Do(func() { close(g.release) })
}

func (g *jlxTestCameraGate) waitStarted(t *testing.T, what string) {
	t.Helper()
	select {
	case <-g.started:
	case <-time.After(2 * time.Second):
		t.Fatal(what)
	}
}

func (s *jlxTestCameraSource) releaseClose() {
	if s.closeRelease != nil {
		s.releaseOnce.Do(func() { close(s.closeRelease) })
	}
}

func jlxTestCameraClosed(s *jlxTestCameraSource) bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

func jlxTestCameraCloseEntered(s *jlxTestCameraSource) bool {
	if s.closeEntered == nil {
		return false
	}
	select {
	case <-s.closeEntered:
		return true
	default:
		return false
	}
}

// jlxTestCameraWait polls ok until it is true or the test times out.
func jlxTestCameraWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func jlxTestCameraWaitClosed(t *testing.T, s *jlxTestCameraSource) {
	t.Helper()
	jlxTestCameraWait(t, "the device to close", func() bool { return jlxTestCameraClosed(s) })
}

func jlxTestCameraWaitPhase(t *testing.T, cam *jlxCamera, want jlxCameraPhase) {
	t.Helper()
	jlxTestCameraWait(t, "the camera to be "+want.String(), func() bool { return cam.phaseOf() == want })
}

func jlxTestCameraWaitLive(t *testing.T, cam *jlxCamera) {
	t.Helper()
	jlxTestCameraWait(t, "the camera to be live", cam.live)
}

// jlxTestCameraPrompt fails when fn takes long: device work must not hold the
// render thread. The watchdog bounds the call too, so a regression fails the
// test instead of hanging the suite.
func jlxTestCameraPrompt(t *testing.T, what string, fn func()) time.Duration {
	t.Helper()
	start := time.Now()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
		d := time.Since(start)
		if d > 500*time.Millisecond {
			t.Fatalf("%s took %v; the render path waited on device work", what, d)
		}
		return d
	case <-time.After(2 * time.Second):
		t.Fatalf("%s did not return within 2s; the render path waited on device work", what)
		return 0
	}
}

func jlxTestCameraText(t *testing.T, g *jlxTestRig) []string {
	t.Helper()
	var seen []string
	old := jlxTextSeen
	jlxTextSeen = func(text string, at sdl.Rect) { seen = append(seen, text) }
	jlxTestCameraPrompt(t, "drawing for the camera text", func() { g.frame() })
	jlxTextSeen = old
	return seen
}

// jlxTestCameraWaitScans waits for every scan goroutine of the camera to
// finish.
func jlxTestCameraWaitScans(t *testing.T, cam *jlxCamera) {
	t.Helper()
	jlxTestCameraWait(t, "the camera scans to finish", func() bool {
		cam.mu.Lock()
		defer cam.mu.Unlock()
		return cam.scans == 0
	})
}

// jlxTestCameraWaitScanIdle waits for a scan with no devices to settle.
func jlxTestCameraWaitScanIdle(t *testing.T, cam *jlxCamera) {
	t.Helper()
	jlxTestCameraWait(t, "the camera scan to find no devices", func() bool {
		cam.mu.Lock()
		defer cam.mu.Unlock()
		return cam.scans == 0 && cam.ops == 0 && cam.phase == jlxCameraIdle && len(cam.devs) == 0
	})
}

// jlxTestCameraInstall presents cameras to the desktop until the test ends.
// scan is called again on Rescan, so a test can take a camera away. Its
// cleanup closes and settles camera windows before it puts the global seams
// back, so no worker goroutine can read them while they change.
func jlxTestCameraInstall(t *testing.T, scan func() []string, open func(string) (jlxCameraSource, error)) {
	t.Helper()
	oldScan, oldOpen, oldCreated := jlxCameraScan, jlxCameraOpen, jlxCameraCreated
	var created []*jlxCamera
	jlxCameraScan = scan
	jlxCameraOpen = open
	jlxCameraCreated = func(c *jlxCamera) {
		if oldCreated != nil {
			oldCreated(c)
		}
		created = append(created, c)
	}
	t.Cleanup(func() {
		seen := make(map[*jlxCamera]bool)
		var cams []*jlxCamera
		add := func(c *jlxCamera) {
			if c != nil && !seen[c] {
				seen[c] = true
				cams = append(cams, c)
			}
		}
		for _, c := range created {
			add(c)
		}
		for _, w := range jlx.wins {
			if w.kind == jlxWinCamera {
				add(w.camera)
			}
		}
		jlxCameraReleaseAll()
		for _, c := range cams {
			c.close()
		}
		deadline := time.Now().Add(3 * time.Second)
		for _, c := range cams {
			for {
				c.mu.Lock()
				pending := c.ops + c.scans
				c.mu.Unlock()
				if pending == 0 || time.Now().After(deadline) {
					break
				}
				time.Sleep(time.Millisecond)
			}
		}
		jlxCameraScan, jlxCameraOpen, jlxCameraCreated = oldScan, oldOpen, oldCreated
	})
}

// jlxTestCameraPromptButton sends one pad button off the watchdog and fails
// fast if input waits on device work.
func jlxTestCameraPromptButton(t *testing.T, what string, g *jlxTestRig, button uint8) {
	t.Helper()
	done := make(chan bool, 1)
	go func() {
		ok := jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: button, State: sdl.PRESSED}, g.cfg)
		jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: button, State: sdl.RELEASED}, g.cfg)
		done <- ok
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Fatalf("%s: the desktop did not take pad button %d", what, button)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("%s did not return within 2s; input waited on device work", what)
	}
}

// jlxTestCameraWaitFrame waits for the reader goroutine to decode a frame.
func jlxTestCameraWaitFrame(t *testing.T, cam *jlxCamera) *jlxCameraFrame {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, _, _, fr, _ := cam.state()
		if fr != nil {
			return fr
		}
		if time.Now().After(deadline) {
			t.Fatal("the camera decoded no frame")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// jlxTestCameraRedYUYV is a solid red frame in packed YUYV.
func jlxTestCameraRedYUYV(w, h int) []byte {
	stride := w * 2
	data := make([]byte, stride*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x += 2 {
			off := y*stride + x*2
			data[off], data[off+1], data[off+2], data[off+3] = 81, 90, 81, 240
		}
	}
	return data
}

// jlxTestCameraWaitPhotos waits for n files in dir and returns their names.
func jlxTestCameraWaitPhotos(t *testing.T, dir string, n int) []string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		entries, err := os.ReadDir(dir)
		if err == nil && len(entries) == n {
			names := make([]string, 0, n)
			for _, e := range entries {
				names = append(names, e.Name())
			}
			return names
		}
		if time.Now().After(deadline) {
			t.Fatalf("Pictures holds %v (err %v), want %d photo(s)", entries, err, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// jlxTestCameraPreview is the box the preview fills for a one-row footer.
func jlxTestCameraPreview(w *jlxWindow) sdl.Rect {
	m := jlxM()
	body := jlxWinBody(jlxWinFrame(w))
	return sdl.Rect{
		X: body.X + m.pad,
		Y: body.Y + m.pad,
		W: body.W - 2*m.pad,
		H: body.H - m.btnH - 3*m.pad,
	}
}

func jlxTestCameraNear(t *testing.T, got sdl.Color, want color.RGBA, tol int) {
	t.Helper()
	diff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	if diff(got.R, want.R) > tol || diff(got.G, want.G) > tol || diff(got.B, want.B) > tol {
		t.Fatalf("pixel is rgb(%d,%d,%d), want rgb(%d,%d,%d) ±%d", got.R, got.G, got.B, want.R, want.G, want.B, tol)
	}
}

func TestJukaLinuxCameraYUYVToRGBA(t *testing.T) {
	// BT.601 limited-range red: Y=81, U=90, V=240.
	red := jlxCameraYUYVToRGBA([]byte{81, 90, 81, 240, 81, 90, 81, 240}, 2, 2, 4)
	if len(red) != 2*2*4 {
		t.Fatalf("red frame has %d bytes, want %d", len(red), 2*2*4)
	}
	for i := 0; i < len(red); i += 4 {
		if red[i] != 255 || red[i+1] != 0 || red[i+2] != 0 || red[i+3] != 255 {
			t.Fatalf("pixel %d is %v, want opaque red", i/4, red[i:i+4])
		}
	}
	// White: Y=235, U=V=128.
	white := jlxCameraYUYVToRGBA([]byte{235, 128, 235, 128}, 2, 1, 4)
	if white[0] != 255 || white[1] != 255 || white[2] != 255 || white[3] != 255 {
		t.Fatalf("white pixel is %v", white[:4])
	}
	// A short frame is refused, and an odd width leaves its last pixel
	// opaque black rather than reading past the frame.
	if jlxCameraYUYVToRGBA([]byte{81, 90}, 2, 2, 4) != nil {
		t.Fatal("a two-byte frame was accepted")
	}
	odd := jlxCameraYUYVToRGBA([]byte{81, 90, 81, 240, 81, 90}, 3, 1, 6)
	if len(odd) != 3*4 || odd[3] != 255 || odd[7] != 255 || odd[11] != 255 {
		t.Fatalf("odd-width frame is %v, want three opaque pixels", odd)
	}
}

func TestJukaLinuxCameraDecodeJPEG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 20, G: 200, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	fr, err := jlxCameraDecode(jlxCameraRaw{data: buf.Bytes(), format: "mjpeg"})
	if err != nil {
		t.Fatal(err)
	}
	if fr.w != 8 || fr.h != 8 || len(fr.pix) != 8*8*4 {
		t.Fatalf("decoded frame is %dx%d with %d bytes", fr.w, fr.h, len(fr.pix))
	}
	i := (4*fr.w + 4) * 4
	jlxTestCameraNear(t, sdl.Color{R: fr.pix[i], G: fr.pix[i+1], B: fr.pix[i+2], A: fr.pix[i+3]}, color.RGBA{R: 20, G: 200, B: 40, A: 255}, 20)
	if _, err := jlxCameraDecode(jlxCameraRaw{format: "rgb"}); err == nil {
		t.Fatal("an unknown frame format was accepted")
	}
}

func TestJukaLinuxCameraV4L2Layout(t *testing.T) {
	if got := jlxV4L2ReqQueryCap(); got != 0x80685600 {
		t.Errorf("VIDIOC_QUERYCAP = %#x", got)
	}
	if got := jlxV4L2ReqFmtSet(8); got != 0xc0d05605 {
		t.Errorf("64-bit VIDIOC_S_FMT = %#x", got)
	}
	if got := jlxV4L2ReqFmtSet(4); got != 0xc0cc5605 {
		t.Errorf("32-bit VIDIOC_S_FMT = %#x", got)
	}
	if got := jlxV4L2ReqReqBufs(); got != 0xc0145608 {
		t.Errorf("VIDIOC_REQBUFS = %#x", got)
	}
	for _, tc := range []struct {
		ws                      int
		query, queue, dequeue   uint32
		formatSize, bufferSize  int
		formatPix, bufferMemory int
		bufferUnion, bufferLen  int
	}{
		{4, 0xc0445609, 0xc044560f, 0xc0445611, 204, 68, 4, 48, 52, 56},
		{8, 0xc0585609, 0xc058560f, 0xc0585611, 208, 88, 8, 60, 64, 72},
	} {
		if got := jlxV4L2ReqBuf(jlxV4L2BufQuery, tc.ws); got != tc.query {
			t.Errorf("%d-bit VIDIOC_QUERYBUF = %#x, want %#x", tc.ws*8, got, tc.query)
		}
		if got := jlxV4L2ReqBuf(jlxV4L2BufQueue, tc.ws); got != tc.queue {
			t.Errorf("%d-bit VIDIOC_QBUF = %#x, want %#x", tc.ws*8, got, tc.queue)
		}
		if got := jlxV4L2ReqBuf(jlxV4L2BufDequeue, tc.ws); got != tc.dequeue {
			t.Errorf("%d-bit VIDIOC_DQBUF = %#x, want %#x", tc.ws*8, got, tc.dequeue)
		}
		if got := jlxV4L2FormatSize(tc.ws); got != tc.formatSize {
			t.Errorf("%d-bit v4l2_format is %d bytes, want %d", tc.ws*8, got, tc.formatSize)
		}
		if got := jlxV4L2FormatPixOffset(tc.ws); got != tc.formatPix {
			t.Errorf("%d-bit pix offset = %d, want %d", tc.ws*8, got, tc.formatPix)
		}
		if got := jlxV4L2BufferSize(tc.ws); got != tc.bufferSize {
			t.Errorf("%d-bit v4l2_buffer is %d bytes, want %d", tc.ws*8, got, tc.bufferSize)
		}
		if got := jlxV4L2BufferMemoryOffset(tc.ws); got != tc.bufferMemory {
			t.Errorf("%d-bit memory offset = %d, want %d", tc.ws*8, got, tc.bufferMemory)
		}
		if got := jlxV4L2BufferUnionOffset(tc.ws); got != tc.bufferUnion {
			t.Errorf("%d-bit m offset = %d, want %d", tc.ws*8, got, tc.bufferUnion)
		}
		if got := jlxV4L2BufferLengthOffset(tc.ws); got != tc.bufferLen {
			t.Errorf("%d-bit length offset = %d, want %d", tc.ws*8, got, tc.bufferLen)
		}

		fb := make([]byte, jlxV4L2FormatSize(tc.ws))
		jlxV4L2SetFormat(fb, tc.ws, 640, 480, jlxV4L2PixMJPEG, jlxV4L2FieldAny)
		jlxV4L2PutU32(fb, jlxV4L2FormatPixOffset(tc.ws)+16, 1280)
		jlxV4L2PutU32(fb, jlxV4L2FormatPixOffset(tc.ws)+20, 614400)
		w, h, pix, field, line, size := jlxV4L2FormatFields(fb, tc.ws)
		if w != 640 || h != 480 || pix != jlxV4L2PixMJPEG || field != jlxV4L2FieldAny || line != 1280 || size != 614400 {
			t.Errorf("%d-bit format round trip = %d,%d %#x field %d line %d size %d", tc.ws*8, w, h, pix, field, line, size)
		}

		bb := make([]byte, jlxV4L2BufferSize(tc.ws))
		jlxV4L2SetBuf(bb, tc.ws, 3, jlxV4L2TypeVideoCapture, jlxV4L2MemMmap)
		jlxV4L2PutU32(bb, 8, 1234)
		jlxV4L2PutU32(bb, 12, jlxV4L2BufFlagError)
		jlxV4L2PutU32(bb, jlxV4L2BufferLengthOffset(tc.ws), 4096)
		jlxV4L2PutU32(bb, jlxV4L2BufferUnionOffset(tc.ws), 8192)
		index, used, flags, memory, length, offset := jlxV4L2BufFields(bb, tc.ws)
		if index != 3 || used != 1234 || flags != jlxV4L2BufFlagError || memory != jlxV4L2MemMmap || length != 4096 || offset != 8192 {
			t.Errorf("%d-bit buffer round trip = %d %d %#x %d %d %d", tc.ws*8, index, used, flags, memory, length, offset)
		}
	}
	if got := jlxV4L2ReqStream(true); got != 0x40045612 {
		t.Errorf("VIDIOC_STREAMON = %#x", got)
	}
	if got := jlxV4L2ReqStream(false); got != 0x40045613 {
		t.Errorf("VIDIOC_STREAMOFF = %#x", got)
	}

	capBuf := make([]byte, jlxV4L2CapSize)
	jlxV4L2PutU32(capBuf, 84, jlxV4L2CapVideoCapture|jlxV4L2CapStreaming)
	if got := jlxV4L2Capabilities(capBuf); got != jlxV4L2CapVideoCapture|jlxV4L2CapStreaming {
		t.Errorf("driver capabilities = %#x", got)
	}
	jlxV4L2PutU32(capBuf, 84, jlxV4L2CapDeviceCaps|jlxV4L2CapVideoCapture)
	jlxV4L2PutU32(capBuf, 88, jlxV4L2CapVideoCapture|jlxV4L2CapStreaming)
	if got := jlxV4L2Capabilities(capBuf); got != jlxV4L2CapVideoCapture|jlxV4L2CapStreaming {
		t.Errorf("device capabilities = %#x", got)
	}

	rb := make([]byte, jlxV4L2ReqBufsSize)
	jlxV4L2SetReqBufs(rb, 4)
	if jlxV4L2ReqBufsCount(rb) != 4 || jlxV4L2U32(rb, 4) != jlxV4L2TypeVideoCapture || jlxV4L2U32(rb, 8) != jlxV4L2MemMmap {
		t.Errorf("request buffers = %v", rb)
	}
	if jlxV4L2FourCC(jlxV4L2PixMJPEG) != "MJPG" || jlxV4L2FourCC(jlxV4L2PixYUYV) != "YUYV" {
		t.Errorf("fourcc names = %q, %q", jlxV4L2FourCC(jlxV4L2PixMJPEG), jlxV4L2FourCC(jlxV4L2PixYUYV))
	}
}

func TestJukaLinuxCameraLivePreviewAndCapture(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	home := jlxTestUser(t, "u1", "Stepan")
	src := newJlxTestCameraSource()
	var mu sync.Mutex
	var opened []string
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(path string) (jlxCameraSource, error) {
		mu.Lock()
		opened = append(opened, path)
		mu.Unlock()
		return src, nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinCamera {
		t.Fatal("Camera opened no window")
	}
	g.frame()
	jlxTestCameraWait(t, "the device to open", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(opened) == 1 && opened[0] == "/dev/video0" && w.camera.phaseOf() == jlxCameraStarting
	})

	// Before the first frame the preview says it is starting and is not live.
	if w.camera.live() {
		t.Fatal("the camera claimed live before a frame arrived")
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Starting the camera…") {
		t.Error("the preview did not say it was starting")
	}

	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)
	if shots := os.Getenv("JLX_SHOTS"); shots != "" {
		g.png(filepath.Join(shots, "camera-live.png"))
	}

	// Capture writes the picture to Pictures on its own goroutine; the main
	// loop reports the finished save.
	jlx.notice = ""
	g.walk(jlxWinID(w, "capture"))
	g.press(sdl.CONTROLLER_BUTTON_A)
	names := jlxTestCameraWaitPhotos(t, filepath.Join(home, "Pictures"), 1)
	saved := false
	deadline := time.Now().Add(2 * time.Second)
	for !saved {
		jlxCameraTick()
		if strings.Contains(jlx.notice, "Saved ") && strings.Contains(jlx.notice, "in Pictures.") {
			saved = true
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no saved notice after Capture, got %q", jlx.notice)
		}
		time.Sleep(5 * time.Millisecond)
	}
	file, err := os.Open(filepath.Join(home, "Pictures", names[0]))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(file)
	_ = file.Close()
	if err != nil {
		t.Fatalf("the saved photo is not a JPEG: %v", err)
	}
	r, gc, b, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
	jlxTestCameraNear(t, sdl.Color{R: uint8(r >> 8), G: uint8(gc >> 8), B: uint8(b >> 8), A: 255}, color.RGBA{R: 255, G: 0, B: 0, A: 255}, 10)

	// Closing the window gives the device back on its worker goroutine.
	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src)
}

func TestJukaLinuxCameraSwitchesAndPauses(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	devs := []string{"/dev/video0", "/dev/video1"}
	var mu sync.Mutex
	var opened []string
	sources := map[string]*jlxTestCameraSource{}
	jlxTestCameraInstall(t, func() []string { return devs }, func(path string) (jlxCameraSource, error) {
		mu.Lock()
		defer mu.Unlock()
		opened = append(opened, path)
		src := newJlxTestCameraSource()
		sources[path] = src
		return src, nil
	})
	srcOf := func(path string) *jlxTestCameraSource {
		mu.Lock()
		defer mu.Unlock()
		return sources[path]
	}
	openedCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(opened)
	}
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	g.frame()
	jlxTestCameraWait(t, "video0 to open", func() bool {
		return openedCount() == 1 && w.camera.phaseOf() == jlxCameraStarting
	})
	if got := srcOf("/dev/video0"); got == nil {
		t.Fatal("the first camera opened no source")
	}

	g.walk(jlxWinID(w, "next"))
	g.press(sdl.CONTROLLER_BUTTON_A)
	jlxTestCameraWait(t, "video1 to open", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(opened) >= 2 && opened[1] == "/dev/video1" && w.camera.phaseOf() == jlxCameraStarting
	})
	jlxTestCameraWaitClosed(t, srcOf("/dev/video0"))

	// A minimized window stops its device; restoring it starts the device
	// again.
	jlxWinMinimize(w)
	jlxTestCameraPrompt(t, "stopping a minimized camera", func() { jlxTick(g.cfg) })
	jlxTestCameraWaitClosed(t, srcOf("/dev/video1"))
	jlxWinActivate(w.id)
	g.frame()
	jlxTestCameraWait(t, "restoring to open video1", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(opened) == 3 && opened[2] == "/dev/video1" && w.camera.phaseOf() == jlxCameraStarting
	})
	restored := srcOf("/dev/video1")

	// Rescan with no devices empties the preview.
	mu.Lock()
	devs = nil
	mu.Unlock()
	g.walk(jlxWinID(w, "rescan"))
	g.press(sdl.CONTROLLER_BUTTON_A)
	jlxTestCameraWaitClosed(t, restored)
	jlxTestCameraWaitScanIdle(t, w.camera)
	if w.camera.live() {
		t.Fatal("Rescan kept a device that is gone")
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "No camera found") {
		t.Error("the empty preview did not say no camera was found")
	}
}

func TestJukaLinuxCameraStreamKeepsDesktopAwake(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src := newJlxTestCameraSource()
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		return src, nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	g.frame()
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(8, 8), format: "yuyv", w: 8, h: 8, stride: 16})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	jlx.notice = ""
	if jlxQuiet(time.Now()) {
		t.Fatal("a streaming camera counts as a still desktop")
	}
	jlxWinMinimize(w)
	jlxTick(g.cfg)
	if !jlxQuiet(time.Now()) {
		t.Fatal("a hidden camera keeps the desktop awake")
	}
	jlxTestCameraWaitClosed(t, src)
}

func TestJukaLinuxCameraFitsTheBrickHalf(t *testing.T) {
	g := newJlxTestRig(t, 1024, 768, 3.2, true, false)
	jlxTestTextSize(t, 1.45)
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0", "/dev/video1"} }, func(string) (jlxCameraSource, error) {
		return newJlxTestCameraSource(), nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil {
		t.Fatal("Camera opened no window")
	}
	g.frame()
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	g.frame()
	area := jlxWorkArea()
	want := sdl.Rect{X: area.X, Y: area.Y, W: area.W / 2, H: area.H}
	frame := jlxWinFrame(w)
	if frame != want {
		t.Fatalf("Camera at the Brick's half = %+v, want %+v", frame, want)
	}
	jlxTestControlsInside(t, w, frame)
	preview := jlxTestCameraPreview(w)
	if preview.W <= 0 || preview.H <= 0 {
		t.Fatalf("the preview is %+v", preview)
	}
	for _, name := range []string{"capture", "next", "rescan"} {
		found := false
		for _, h := range jlx.hits {
			if h.id == jlxWinID(w, name) {
				found = true
				if !pointInRect(h.rect.X, h.rect.Y, frame) || !pointInRect(h.rect.X+h.rect.W-1, h.rect.Y+h.rect.H-1, frame) {
					t.Errorf("%s button %+v is outside the window %+v", name, h.rect, frame)
				}
			}
		}
		if !found {
			t.Errorf("the Camera window has no %s button", name)
		}
	}
}

func TestJukaLinuxCameraStalledStreamFailsAndRescanRetries(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	var mu sync.Mutex
	var opened []string
	var sources []*jlxTestCameraSource
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(path string) (jlxCameraSource, error) {
		mu.Lock()
		defer mu.Unlock()
		opened = append(opened, path)
		src := newJlxTestCameraSource()
		sources = append(sources, src)
		return src, nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	g.frame()
	jlxTestCameraWait(t, "video0 to start", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(opened) == 1 && len(sources) == 1 && w.camera.phaseOf() == jlxCameraStarting
	})
	if w.camera.live() {
		t.Fatal("a camera without a frame claimed live")
	}

	// No frame arrives: after the stall time the camera fails, stops its
	// device and lets the desktop go still.
	w.camera.tickAt(true, time.Now().Add(jlxCameraStall+time.Second))
	if w.camera.live() {
		t.Fatal("a stalled camera stayed live")
	}
	mu.Lock()
	src0 := sources[0]
	mu.Unlock()
	jlxTestCameraWaitClosed(t, src0)
	_, _, status, fr, _ := w.camera.state()
	if !strings.Contains(status, "stopped sending pictures") || fr != nil {
		t.Fatalf("stalled camera state: status %q, frame %v", status, fr != nil)
	}
	if want := jlxCameraFailed; w.camera.phaseOf() != want {
		t.Fatalf("stalled camera phase = %v, want %v", w.camera.phaseOf(), want)
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Camera not available") || !jlxTestSawWhole(seen, "The camera stopped sending pictures.") {
		t.Errorf("the stalled camera did not show its failure: %q", seen)
	}
	jlx.notice = ""
	if !jlxQuiet(time.Now()) {
		t.Fatal("the desktop stayed awake for a stalled camera")
	}

	// Rescan retries the device; a new frame makes it live again.
	g.walk(jlxWinID(w, "rescan"))
	g.press(sdl.CONTROLLER_BUTTON_A)
	jlxTestCameraWait(t, "Rescan to reopen video0", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(opened) == 2 && opened[1] == "/dev/video0" && len(sources) == 2 && w.camera.phaseOf() == jlxCameraStarting
	})
	if w.camera.live() {
		t.Fatal("the retried camera claimed live before a frame")
	}
	mu.Lock()
	src := sources[1]
	mu.Unlock()
	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)
}

func TestJukaLinuxCameraShutdownReleasesDevice(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src := newJlxTestCameraSource()
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		return src, nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	g.frame()
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(8, 8), format: "yuyv", w: 8, h: 8, stride: 16})
	jlxTestCameraWaitLive(t, w.camera)
	jlxTestCameraPrompt(t, "shutting down JukaLinux", func() { jlxShutdown(g.r) })
	jlxTestCameraWaitClosed(t, src)
	if w.camera.live() {
		t.Fatal("shutdown left the camera live")
	}
}

func TestJukaLinuxCameraBlockedOpenKeepsDrawingAndGoesLive(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src := newJlxTestCameraSource()
	openStarted := make(chan struct{})
	releaseOpen := make(chan struct{})
	var openOnce, releaseOnce sync.Once
	var opened atomic.Int32
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		opened.Add(1)
		openOnce.Do(func() { close(openStarted) })
		<-releaseOpen
		return src, nil
	})
	release := func() { releaseOnce.Do(func() { close(releaseOpen) }) }
	t.Cleanup(release)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}

	// The draw that asks for the open returns at once; device work is on its
	// own goroutine.
	jlxTestCameraPrompt(t, "the first draw while the camera opens", func() { g.frame() })
	select {
	case <-openStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("the camera open did not start off the render thread")
	}
	for i := 0; i < 3; i++ {
		jlxTestCameraPrompt(t, "drawing while the camera is blocked opening", func() { g.frame() })
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Opening the camera…") {
		t.Errorf("the blocked open did not show opening: %q", seen)
	}
	if w.camera.live() {
		t.Fatal("the camera claimed live before it opened")
	}
	if got := w.camera.phaseOf(); got != jlxCameraOpening {
		t.Fatalf("phase = %v, want opening", got)
	}
	if _, _, status, _, _ := w.camera.state(); status != "Opening the camera…" {
		t.Fatalf("opening status = %q, want Opening the camera…", status)
	}
	if got := opened.Load(); got != 1 {
		t.Fatalf("camera open was called %d times while blocked, want 1", got)
	}
	jlx.notice = ""
	if jlxQuiet(time.Now()) {
		t.Fatal("the desktop went still while the camera was opening")
	}

	// The slow open succeeds: the window is starting, still not live, until
	// a real frame arrives.
	release()
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	jlxTestCameraPrompt(t, "drawing after the slow open", func() { g.frame() })
	seen = jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Starting the camera…") {
		t.Errorf("the opened camera did not show starting: %q", seen)
	}
	if w.camera.live() {
		t.Fatal("the opened camera claimed live before a frame arrived")
	}
	if _, _, status, _, _ := w.camera.state(); status != "Starting the camera…" {
		t.Fatalf("starting status = %q, want Starting the camera…", status)
	}
	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)

	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src)
}

func TestJukaLinuxCameraCloseWhileOpeningReleasesLateDevice(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src := newJlxTestCameraSource()
	openStarted := make(chan struct{})
	releaseOpen := make(chan struct{})
	var openOnce, releaseOnce sync.Once
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		openOnce.Do(func() { close(openStarted) })
		<-releaseOpen
		return src, nil
	})
	release := func() { releaseOnce.Do(func() { close(releaseOpen) }) }
	t.Cleanup(release)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw while the camera opens", func() { g.frame() })
	select {
	case <-openStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("the camera open did not start off the render thread")
	}
	jlxTestCameraPrompt(t, "closing the Camera window while it opens", func() { jlxWinClose(w, g.cfg) })
	if jlxTestCameraClosed(src) {
		t.Fatal("the device closed before its slow open returned")
	}
	release()
	jlxTestCameraWaitClosed(t, src)
	jlxTestCameraWait(t, "the closed camera to settle", func() bool {
		return w.camera.phaseOf() == jlxCameraIdle
	})
	if w.camera.live() {
		t.Fatal("a closed Camera window attached the late device")
	}
}

func TestJukaLinuxCameraBlockedStopKeepsDrawingAndReleasesOldDevice(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src0 := newJlxTestCameraBlockingCloseSource()
	src1 := newJlxTestCameraSource()
	open1Started := make(chan struct{})
	releaseOpen1 := make(chan struct{})
	var open1Once, release1Once sync.Once
	t.Cleanup(src0.releaseClose)
	t.Cleanup(func() { release1Once.Do(func() { close(releaseOpen1) }) })
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0", "/dev/video1"} }, func(path string) (jlxCameraSource, error) {
		if path == "/dev/video0" {
			return src0, nil
		}
		open1Once.Do(func() { close(open1Started) })
		<-releaseOpen1
		return src1, nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw", func() { g.frame() })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src0.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()

	// Switch devices while the old device's close blocks. The new open and
	// drawing must both go ahead.
	jlxTestCameraPrompt(t, "Next camera while the old device stops", func() {
		w.camera.nextDevice()
		g.frame()
	})
	select {
	case <-src0.closeEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("the old device was not asked to close")
	}
	select {
	case <-open1Started:
	case <-time.After(2 * time.Second):
		t.Fatal("the new camera did not start opening while the old one was still closing")
	}
	for i := 0; i < 3; i++ {
		jlxTestCameraPrompt(t, "drawing while the old device is still closing", func() { g.frame() })
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Opening the camera…") {
		t.Errorf("the switched camera did not show opening: %q", seen)
	}
	if w.camera.live() {
		t.Fatal("the new camera claimed live while it was still opening")
	}
	if jlxTestCameraClosed(src0) {
		t.Fatal("the blocked old device closed before its stop was released")
	}

	// Releasing the old stop closes it cleanly; the new device then opens,
	// starts and goes live from its own frame.
	src0.releaseClose()
	jlxTestCameraWaitClosed(t, src0)
	release1Once.Do(func() { close(releaseOpen1) })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	if w.camera.live() {
		t.Fatal("the new camera claimed live before a frame arrived")
	}
	src1.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)

	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src1)
}

func TestJukaLinuxCameraFailedSwitchStillReleasesOldDevice(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src0 := newJlxTestCameraBlockingCloseSource()
	t.Cleanup(src0.releaseClose)
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0", "/dev/video1"} }, func(path string) (jlxCameraSource, error) {
		if path == "/dev/video0" {
			return src0, nil
		}
		return nil, errors.New("video1 busy")
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw", func() { g.frame() })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src0.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitLive(t, w.camera)

	jlxTestCameraPrompt(t, "Next camera while the old device stops and the new open fails", func() {
		w.camera.nextDevice()
		g.frame()
	})
	select {
	case <-src0.closeEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("the old device was not asked to close")
	}
	jlxTestCameraWait(t, "the new camera to fail", func() bool {
		_, _, status, fr, _ := w.camera.state()
		return fr == nil && strings.Contains(status, "video1 busy") && w.camera.phaseOf() == jlxCameraFailed
	})
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Camera not available") {
		t.Errorf("the failed switch did not show the failure: %q", seen)
	}
	if jlxTestCameraClosed(src0) {
		t.Fatal("the blocked old device closed before its stop was released")
	}

	// The failed new open does not stop the old device from being released.
	src0.releaseClose()
	jlxTestCameraWaitClosed(t, src0)
	jlxTestCameraWait(t, "the failed camera to settle", func() bool {
		w.camera.mu.Lock()
		defer w.camera.mu.Unlock()
		return w.camera.ops == 0 && w.camera.phase == jlxCameraFailed
	})
}

func TestJukaLinuxCameraRestoreWhileStopBlocksShowsStopping(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src0 := newJlxTestCameraBlockingCloseSource()
	src1 := newJlxTestCameraSource()
	t.Cleanup(src0.releaseClose)
	var opens atomic.Int32
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		if opens.Add(1) == 1 {
			return src0, nil
		}
		return src1, nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw", func() { g.frame() })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src0.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()

	// Minimize stops the device; its close blocks.
	jlxWinMinimize(w)
	jlxTestCameraPrompt(t, "stopping a minimized camera", func() { jlxTick(g.cfg) })
	select {
	case <-src0.closeEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("the minimized camera did not ask its device to close")
	}
	if w.camera.live() {
		t.Fatal("a minimized camera stayed live")
	}

	// Restore before the stop finishes: the window says it is stopping and
	// drawing keeps going. The same device file is not opened again until
	// its old close finishes.
	jlxWinActivate(w.id)
	for i := 0; i < 3; i++ {
		jlxTestCameraPrompt(t, "drawing while the old camera stops", func() { g.frame() })
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Stopping the camera…") {
		t.Errorf("the restored window did not show stopping: %q", seen)
	}
	if w.camera.live() {
		t.Fatal("the restored camera claimed live while its old device was still stopping")
	}
	if got := opens.Load(); got != 1 {
		t.Fatalf("the device opened %d times while the old close blocked, want 1", got)
	}

	src0.releaseClose()
	jlxTestCameraWaitClosed(t, src0)
	jlxTestCameraWait(t, "the camera to reopen after the stop", func() bool {
		return opens.Load() == 2 && w.camera.phaseOf() == jlxCameraStarting
	})
	if w.camera.live() {
		t.Fatal("the reopened camera claimed live before a frame arrived")
	}
	src1.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)
}

func TestJukaLinuxCameraHungStopDoesNotWedgeShutdown(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src := newJlxTestCameraBlockingCloseSource()
	t.Cleanup(src.releaseClose)
	var opened atomic.Int32
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		opened.Add(1)
		return src, nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw", func() { g.frame() })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()

	// Shutdown asks the device to close and returns without waiting for it.
	jlxTestCameraPrompt(t, "shutting down JukaLinux while the device stop blocks", func() { jlxShutdown(g.r) })
	select {
	case <-src.closeEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not ask the device to close off the render thread")
	}
	if jlxTestCameraClosed(src) {
		t.Fatal("the fake device stop finished before it was released")
	}
	if w.camera.live() {
		t.Fatal("shutdown left the camera live")
	}
	if got := opened.Load(); got != 1 {
		t.Fatalf("shutdown opened the device again: %d opens", got)
	}

	// Releasing the blocked stop lets the close op finish, with no camera
	// operation goroutine left behind.
	src.releaseClose()
	jlxTestCameraWaitClosed(t, src)
	jlxTestCameraWait(t, "the closed camera to settle", func() bool {
		w.camera.mu.Lock()
		defer w.camera.mu.Unlock()
		return w.camera.ops == 0 && w.camera.phase == jlxCameraIdle
	})
}

func TestJukaLinuxCameraSwitchWhileOpenReleasesLateDevice(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	late := newJlxTestCameraSource()
	src1 := newJlxTestCameraSource()
	open0Started := make(chan struct{})
	release0 := make(chan struct{})
	var open0Once, release0Once sync.Once
	var mu sync.Mutex
	var opened []string
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0", "/dev/video1"} }, func(path string) (jlxCameraSource, error) {
		mu.Lock()
		opened = append(opened, path)
		mu.Unlock()
		if path == "/dev/video0" {
			open0Once.Do(func() { close(open0Started) })
			<-release0
			return late, nil
		}
		return src1, nil
	})
	release := func() { release0Once.Do(func() { close(release0) }) }
	t.Cleanup(release)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw while video0 opens", func() { g.frame() })
	select {
	case <-open0Started:
	case <-time.After(2 * time.Second):
		t.Fatal("video0 open did not start off the render thread")
	}

	// Switch to video1 while video0's open is still blocked. video1 opens at
	// once; video0's late source must be closed when its open returns.
	jlxTestCameraPrompt(t, "Next camera while the old open is blocked", func() {
		w.camera.nextDevice()
		g.frame()
	})
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	_, device, _, _, _ := w.camera.state()
	if device != "/dev/video1" {
		t.Fatalf("the switched camera is %q, want /dev/video1", device)
	}
	if w.camera.live() {
		t.Fatal("video1 claimed live before a frame arrived")
	}
	release()
	jlxTestCameraWaitClosed(t, late)
	if w.camera.live() {
		t.Fatal("the late video0 source made the camera live")
	}
	_, device, _, fr, _ := w.camera.state()
	if device != "/dev/video1" || fr != nil {
		t.Fatalf("after the late open, device %q frame %v", device, fr != nil)
	}
	mu.Lock()
	got := append([]string(nil), opened...)
	mu.Unlock()
	if len(got) != 2 || got[0] != "/dev/video0" || got[1] != "/dev/video1" {
		t.Fatalf("opened %v, want video0 then video1 only", got)
	}

	src1.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)
	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src1)
}

func TestJukaLinuxCameraCloseWakesQueuedOpenBehindHungStop(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	src0 := newJlxTestCameraBlockingCloseSource()
	src1 := newJlxTestCameraSource()
	var opens atomic.Int32
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		if opens.Add(1) == 1 {
			return src0, nil
		}
		return src1, nil
	})
	t.Cleanup(src0.releaseClose)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw", func() { g.frame() })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src0.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()

	// Minimize: the old stop blocks.
	jlxWinMinimize(w)
	jlxTestCameraPrompt(t, "minimizing the camera", func() { jlxTick(g.cfg) })
	select {
	case <-src0.closeEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("the minimized camera did not ask its device to close")
	}

	// Restore: a new open for the same device queues behind the blocked stop.
	jlxWinActivate(w.id)
	jlxTestCameraPrompt(t, "restoring while the old close blocks", func() { g.frame() })
	jlxTestCameraWait(t, "the queued reopen", func() bool {
		w.camera.mu.Lock()
		defer w.camera.mu.Unlock()
		return w.camera.ops == 2
	})
	if got := opens.Load(); got != 1 {
		t.Fatalf("the device opened %d times while its close blocked, want 1", got)
	}

	// Closing the window wakes the queued open; it must not open the device.
	jlxTestCameraPrompt(t, "closing the window with a queued open", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWait(t, "the queued open to wake", func() bool {
		w.camera.mu.Lock()
		defer w.camera.mu.Unlock()
		return w.camera.ops == 1
	})
	if got := opens.Load(); got != 1 {
		t.Fatalf("the queued open started after the window closed: %d opens", got)
	}

	src0.releaseClose()
	jlxTestCameraWaitClosed(t, src0)
	jlxTestCameraWait(t, "the closed camera to settle", func() bool {
		w.camera.mu.Lock()
		defer w.camera.mu.Unlock()
		return w.camera.ops == 0 && w.camera.phase == jlxCameraIdle
	})
}

func TestJukaLinuxCameraBlockedScanKeepsDrawingThenGoesLive(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	gate := newJlxTestCameraGate()
	src := newJlxTestCameraSource()
	var opened atomic.Int32
	jlxTestCameraInstall(t, func() []string {
		gate.wait()
		return []string{"/dev/video0"}
	}, func(string) (jlxCameraSource, error) {
		opened.Add(1)
		return src, nil
	})
	t.Cleanup(gate.open)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}

	// The initial scan runs off the render thread: drawing returns while the
	// scan is still blocked and opens nothing yet.
	jlxTestCameraPrompt(t, "the first draw while the initial scan blocks", func() { g.frame() })
	gate.waitStarted(t, "the initial camera scan did not start off the render thread")
	if got := opened.Load(); got != 0 {
		t.Fatalf("the device opened %d times while the scan was blocked", got)
	}
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraScanning)
	for i := 0; i < 3; i++ {
		jlxTestCameraPrompt(t, "drawing while the scan blocks", func() { g.frame() })
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Scanning for cameras…") {
		t.Errorf("the blocked scan did not show scanning: %q", seen)
	}
	if jlxTestSawWhole(seen, "No camera found") {
		t.Errorf("the blocked scan claimed there was no camera: %q", seen)
	}
	if w.camera.live() {
		t.Fatal("the camera claimed live while its scan was blocked")
	}
	if _, _, status, _, _ := w.camera.state(); status != jlxCameraScanningText {
		t.Fatalf("scanning status = %q, want %q", status, jlxCameraScanningText)
	}
	jlx.notice = ""
	if jlxQuiet(time.Now()) {
		t.Fatal("the desktop went still while the camera scan was blocked")
	}

	// The slow scan finishes: the device opens off-thread, shows starting and
	// is not live until a real frame arrives.
	gate.open()
	jlxTestCameraWait(t, "video0 to open after the scan", func() bool {
		return opened.Load() == 1 && w.camera.phaseOf() == jlxCameraStarting
	})
	if w.camera.live() {
		t.Fatal("the opened camera claimed live before a frame arrived")
	}
	seen = jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Starting the camera…") {
		t.Errorf("the opened camera did not show starting: %q", seen)
	}
	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)

	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src)
}

func TestJukaLinuxCameraRescanShowsScanningWhileLive(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	gate := newJlxTestCameraGate()
	src0 := newJlxTestCameraSource()
	src1 := newJlxTestCameraSource()
	var scanCalls, opens atomic.Int32
	jlxTestCameraInstall(t, func() []string {
		if scanCalls.Add(1) == 1 {
			return []string{"/dev/video0"}
		}
		gate.wait()
		return []string{"/dev/video0"}
	}, func(string) (jlxCameraSource, error) {
		if opens.Add(1) == 1 {
			return src0, nil
		}
		return src1, nil
	})
	t.Cleanup(gate.open)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw", func() { g.frame() })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src0.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()

	// Rescan while live: pressing the Rescan control returns at once and the
	// preview says scanning without claiming live.
	g.walk(jlxWinID(w, "rescan"))
	jlxTestCameraPromptButton(t, "pressing Rescan while live", g, sdl.CONTROLLER_BUTTON_A)
	jlxTestCameraPrompt(t, "drawing after pressing Rescan", func() { g.frame() })
	gate.waitStarted(t, "the Rescan scan did not start off the render thread")
	jlxTestCameraWaitClosed(t, src0)
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraScanning)
	if w.camera.live() {
		t.Fatal("the rescanned camera stayed live while its scan was blocked")
	}
	if got := opens.Load(); got != 1 {
		t.Fatalf("the camera opened again while the scan was blocked: %d opens", got)
	}
	// Pad input and drawing both stay prompt while the scan hangs.
	jlxTestCameraPromptButton(t, "pad input while the scan blocks", g, sdl.CONTROLLER_BUTTON_DPAD_RIGHT)
	jlxTestCameraPrompt(t, "drawing after pad input while the scan blocks", func() { g.frame() })
	for i := 0; i < 3; i++ {
		jlxTestCameraPrompt(t, "drawing while Rescan blocks", func() { g.frame() })
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Scanning for cameras…") {
		t.Errorf("Rescan did not show scanning: %q", seen)
	}

	jlx.notice = ""
	gate.open()
	jlxTestCameraWait(t, "Rescan to reopen the camera", func() bool {
		return opens.Load() == 2 && w.camera.phaseOf() == jlxCameraStarting
	})
	jlxCameraTick()
	if jlx.notice != "1 camera device found" {
		t.Errorf("Rescan notice = %q, want 1 camera device found", jlx.notice)
	}
	if w.camera.live() {
		t.Fatal("the reopened camera claimed live before a frame arrived")
	}
	src1.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)

	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src1)
}

func TestJukaLinuxCameraCloseWhileScanHungDiscardsLateResult(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	gate := newJlxTestCameraGate()
	src := newJlxTestCameraSource()
	var opened atomic.Int32
	jlxTestCameraInstall(t, func() []string {
		gate.wait()
		return []string{"/dev/video0"}
	}, func(string) (jlxCameraSource, error) {
		opened.Add(1)
		return src, nil
	})
	t.Cleanup(gate.open)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw while the scan hangs", func() { g.frame() })
	gate.waitStarted(t, "the initial scan did not start off the render thread")

	// Closing returns while the scan is still hung.
	jlxTestCameraPrompt(t, "closing the window while the scan hangs", func() { jlxWinClose(w, g.cfg) })
	if got := opened.Load(); got != 0 {
		t.Fatalf("the device opened %d times while the scan hung", got)
	}

	// The late scan result is discarded: no device opens and no source leaks.
	gate.open()
	jlxTestCameraWait(t, "the closed camera to discard its late scan", func() bool {
		w.camera.mu.Lock()
		defer w.camera.mu.Unlock()
		return w.camera.scans == 0 && w.camera.ops == 0 && w.camera.phase == jlxCameraIdle
	})
	if got := opened.Load(); got != 0 {
		t.Fatalf("the late scan result opened the device %d time(s)", got)
	}
	if jlxTestCameraClosed(src) {
		t.Fatal("the late scan result created a source")
	}
	if w.camera.live() {
		t.Fatal("a closed window became live from a late scan")
	}
}

func TestJukaLinuxCameraHungScanDoesNotWedgeShutdown(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	gate := newJlxTestCameraGate()
	src := newJlxTestCameraSource()
	var opened atomic.Int32
	jlxTestCameraInstall(t, func() []string {
		gate.wait()
		return []string{"/dev/video0"}
	}, func(string) (jlxCameraSource, error) {
		opened.Add(1)
		return src, nil
	})
	t.Cleanup(gate.open)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw while the scan hangs", func() { g.frame() })
	gate.waitStarted(t, "the initial scan did not start off the render thread")

	jlxTestCameraPrompt(t, "shutting down JukaLinux while the scan hangs", func() { jlxShutdown(g.r) })
	if got := opened.Load(); got != 0 {
		t.Fatalf("shutdown opened the device %d time(s) while the scan hung", got)
	}
	gate.open()
	jlxTestCameraWait(t, "shutdown to discard the late scan", func() bool {
		w.camera.mu.Lock()
		defer w.camera.mu.Unlock()
		return w.camera.scans == 0 && w.camera.ops == 0 && w.camera.phase == jlxCameraIdle
	})
	if got := opened.Load(); got != 0 {
		t.Fatalf("the late scan result opened the device %d time(s) after shutdown", got)
	}
	if jlxTestCameraClosed(src) {
		t.Fatal("the late scan result created a source after shutdown")
	}
}

func TestJukaLinuxCameraRescanWhileScanHungDiscardsOldResult(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	gate := newJlxTestCameraGate()
	src1 := newJlxTestCameraSource()
	var scanCalls, opens atomic.Int32
	var mu sync.Mutex
	var opened []string
	jlxTestCameraInstall(t, func() []string {
		if scanCalls.Add(1) == 1 {
			gate.wait()
			return []string{"/dev/video0"}
		}
		return []string{"/dev/video1"}
	}, func(path string) (jlxCameraSource, error) {
		mu.Lock()
		opened = append(opened, path)
		mu.Unlock()
		if path != "/dev/video1" {
			return nil, errors.New("stale scan opened " + path)
		}
		opens.Add(1)
		return src1, nil
	})
	t.Cleanup(gate.open)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw while the first scan hangs", func() { g.frame() })
	gate.waitStarted(t, "the first scan did not start off the render thread")

	// A newer Rescan runs at once and opens its own device; the old hung scan
	// does not wedge it.
	jlxTestCameraPrompt(t, "Rescan while the first scan hangs", func() {
		w.camera.rescan()
		g.frame()
	})
	jlxTestCameraWait(t, "the newer Rescan to open video1", func() bool {
		mu.Lock()
		got := append([]string(nil), opened...)
		mu.Unlock()
		return len(got) == 1 && got[0] == "/dev/video1" && w.camera.phaseOf() == jlxCameraStarting
	})
	if w.camera.live() {
		t.Fatal("video1 claimed live before a frame arrived")
	}
	src1.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)

	// The old scan result arrives late and is discarded.
	gate.open()
	jlxTestCameraWaitScans(t, w.camera)
	_, device, _, fr, _ := w.camera.state()
	if device != "/dev/video1" || fr == nil || !w.camera.live() {
		t.Fatalf("the old scan result changed the camera: device %q frame %v live %v", device, fr != nil, w.camera.live())
	}
	mu.Lock()
	got := append([]string(nil), opened...)
	mu.Unlock()
	if len(got) != 1 || got[0] != "/dev/video1" {
		t.Fatalf("opened %v, want only video1 from the newer Rescan", got)
	}
	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src1)
}

func TestJukaLinuxCameraRescanWhileOpenReleasesLateDevice(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	gate := newJlxTestCameraGate()
	late := newJlxTestCameraSource()
	src2 := newJlxTestCameraSource()
	var opens atomic.Int32
	var mu sync.Mutex
	var opened []string
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(path string) (jlxCameraSource, error) {
		mu.Lock()
		opened = append(opened, path)
		mu.Unlock()
		if opens.Add(1) == 1 {
			gate.wait()
			return late, nil
		}
		return src2, nil
	})
	t.Cleanup(gate.open)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw while video0 opens", func() { g.frame() })
	gate.waitStarted(t, "the first video0 open did not start off the render thread")

	// Rescan while the first open is still in flight: the new open must wait
	// for the same device file and the late source must close cleanly.
	jlxTestCameraPrompt(t, "Rescan while video0 opens", func() {
		w.camera.rescan()
		g.frame()
	})
	jlxTestCameraWait(t, "Rescan to queue the next video0 open", func() bool {
		w.camera.mu.Lock()
		defer w.camera.mu.Unlock()
		return w.camera.scans == 0 && w.camera.phase == jlxCameraOpening
	})
	if got := opens.Load(); got != 1 {
		t.Fatalf("video0 opened %d times while the first open blocked, want 1", got)
	}
	gate.open()
	jlxTestCameraWaitClosed(t, late)
	jlxTestCameraWait(t, "the rescanned video0 open to start", func() bool {
		mu.Lock()
		count := len(opened)
		mu.Unlock()
		return count == 2 && opens.Load() == 2 && w.camera.phaseOf() == jlxCameraStarting
	})
	if w.camera.live() {
		t.Fatal("the reopened camera claimed live before a frame arrived")
	}
	src2.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)
	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src2)
}

func TestJukaLinuxCameraDeviceSwitchDuringScanDiscardsLateScan(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	gate := newJlxTestCameraGate()
	src0 := newJlxTestCameraSource()
	src1 := newJlxTestCameraSource()
	var scanCalls atomic.Int32
	var mu sync.Mutex
	var opened []string
	jlxTestCameraInstall(t, func() []string {
		if scanCalls.Add(1) == 1 {
			return []string{"/dev/video0", "/dev/video1"}
		}
		gate.wait()
		return []string{"/dev/video0", "/dev/video1"}
	}, func(path string) (jlxCameraSource, error) {
		mu.Lock()
		opened = append(opened, path)
		mu.Unlock()
		if path == "/dev/video0" {
			return src0, nil
		}
		return src1, nil
	})
	t.Cleanup(gate.open)
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	jlxTestCameraPrompt(t, "the first draw", func() { g.frame() })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src0.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()

	jlxTestCameraPrompt(t, "starting Rescan while live", func() {
		w.camera.rescan()
		g.frame()
	})
	gate.waitStarted(t, "the Rescan scan did not start off the render thread")
	jlxTestCameraWaitClosed(t, src0)
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraScanning)

	// Switch to video1 while the Rescan scan is hung. The scan result must
	// not switch back or open video0 when it arrives late.
	jlxTestCameraPrompt(t, "switching to video1 during the scan", func() {
		w.camera.nextDevice()
		g.frame()
	})
	jlxTestCameraWait(t, "video1 to open during the scan", func() bool {
		return w.camera.phaseOf() == jlxCameraStarting
	})
	src1.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)

	gate.open()
	jlxTestCameraWaitScans(t, w.camera)
	_, device, _, fr, _ := w.camera.state()
	if device != "/dev/video1" || fr == nil || !w.camera.live() {
		t.Fatalf("the late scan changed the switched camera: device %q frame %v live %v", device, fr != nil, w.camera.live())
	}
	mu.Lock()
	got := append([]string(nil), opened...)
	mu.Unlock()
	if len(got) != 2 || got[0] != "/dev/video0" || got[1] != "/dev/video1" {
		t.Fatalf("opened %v, want video0 then video1 only", got)
	}
	jlxTestCameraPrompt(t, "closing the Camera window", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src1)
}

func TestJukaLinuxCameraStartFailureAndRescan(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	var fail atomic.Bool
	fail.Store(true)
	src := newJlxTestCameraSource()
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		if fail.Load() {
			return nil, errors.New("permission denied")
		}
		return src, nil
	})
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	g.frame()
	jlxTestCameraWait(t, "the open failure", func() bool {
		_, _, status, fr, _ := w.camera.state()
		return fr == nil && strings.Contains(status, "permission denied") && w.camera.phaseOf() == jlxCameraFailed
	})
	_, _, status, fr, _ := w.camera.state()
	if fr != nil || !strings.Contains(status, "permission denied") {
		t.Fatalf("a failed camera shows frame %v and status %q", fr != nil, status)
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Camera not available") {
		t.Error("the failed preview did not say the camera was not available")
	}

	fail.Store(false)
	g.walk(jlxWinID(w, "rescan"))
	g.press(sdl.CONTROLLER_BUTTON_A)
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	if w.camera.live() {
		t.Fatal("the retried camera claimed live before a frame")
	}
	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(8, 8), format: "yuyv", w: 8, h: 8, stride: 16})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
}

// jlxTestCameraRetry reads the auto-retry state of a camera.
func jlxTestCameraRetry(cam *jlxCamera) (retryAt time.Time, retries int, auto, want bool) {
	cam.mu.Lock()
	defer cam.mu.Unlock()
	return cam.retryAt, cam.retries, cam.autoRetry, cam.wantRunning
}

func TestJukaLinuxCameraUnpluggedStreamRecoversByItself(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	var mu sync.Mutex
	var opened []string
	var sources []*jlxTestCameraSource
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(path string) (jlxCameraSource, error) {
		mu.Lock()
		defer mu.Unlock()
		opened = append(opened, path)
		src := newJlxTestCameraSource()
		sources = append(sources, src)
		return src, nil
	})
	opens := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(opened)
	}
	srcAt := func(i int) *jlxTestCameraSource {
		mu.Lock()
		defer mu.Unlock()
		if i >= len(sources) {
			return nil
		}
		return sources[i]
	}
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	g.frame()
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src0 := srcAt(0)
	src0.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	g.frame()

	// The device drops out mid-preview. No Rescan is pressed.
	src0.unplug(errors.New("device gone"))
	jlxTestCameraWait(t, "the unplugged camera to fail with a retry due", func() bool {
		retryAt, _, auto, want := jlxTestCameraRetry(w.camera)
		return w.camera.phaseOf() == jlxCameraFailed && !retryAt.IsZero() && auto && want
	})
	jlxTestCameraWaitClosed(t, src0)
	if w.camera.live() {
		t.Fatal("the unplugged camera stayed live")
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Camera not available") || !jlxTestSawWhole(seen, "The camera stopped: device gone") {
		t.Errorf("the unplugged camera did not show why it stopped: %q", seen)
	}
	retryAt, _, _, _ := jlxTestCameraRetry(w.camera)

	// Before the wait has passed, ticks do not reopen the device.
	jlxTestCameraPrompt(t, "ticking before the retry is due", func() {
		w.camera.tickAt(true, retryAt.Add(-10*time.Millisecond))
	})
	for i := 0; i < 5; i++ {
		w.camera.tickAt(true, retryAt.Add(-time.Millisecond))
	}
	if got := opens(); got != 1 {
		t.Fatalf("the camera opened %d time(s) before the retry was due, want 1", got)
	}

	// When the wait has passed, the camera reopens by itself.
	w.camera.tickAt(true, retryAt.Add(time.Millisecond))
	jlxTestCameraWait(t, "the camera to reopen on its own", func() bool {
		return opens() == 2 && w.camera.phaseOf() == jlxCameraStarting
	})
	if w.camera.live() {
		t.Fatal("the reopened camera claimed live before a frame arrived")
	}
	src1 := srcAt(1)
	src1.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(16, 16), format: "yuyv", w: 16, h: 16, stride: 32})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	_, device, status, _, _ := w.camera.state()
	if status != "" {
		t.Fatalf("the recovered camera still shows status %q", status)
	}
	if device != "/dev/video0" {
		t.Fatalf("the recovered camera device = %q, want /dev/video0", device)
	}
	g.frame()
	preview := jlxTestCameraPreview(w)
	jlxTestCameraNear(t, g.pixel(preview.X+preview.W/2, preview.Y+preview.H/2), color.RGBA{R: 255, G: 0, B: 0, A: 255}, 3)
	seen = jlxTestCameraText(t, g)
	if jlxTestSawWhole(seen, "Camera not available") {
		t.Errorf("the recovered camera still showed its failure: %q", seen)
	}
	label := false
	for _, s := range seen {
		if strings.Contains(s, "video0") {
			label = true
			break
		}
	}
	if !label {
		t.Errorf("the recovered preview showed no device label: %q", seen)
	}
	if _, retries, auto, _ := jlxTestCameraRetry(w.camera); retries != 0 || auto {
		t.Fatalf("a live camera kept retry state: retries %d, auto %v", retries, auto)
	}
	jlxTestCameraPrompt(t, "closing the recovered camera", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWaitClosed(t, src1)
}

// jlxTestCameraBank is a fake /dev/video0 device: each open hands out a new
// source, and failAfterFirst makes every later open fail.
type jlxTestCameraBank struct {
	mu             sync.Mutex
	opens          int
	sources        []*jlxTestCameraSource
	failAfterFirst bool
}

func (b *jlxTestCameraBank) install(t *testing.T) {
	t.Helper()
	jlxTestCameraInstall(t, func() []string { return []string{"/dev/video0"} }, func(string) (jlxCameraSource, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.opens++
		if b.failAfterFirst && b.opens > 1 {
			return nil, errors.New("device busy")
		}
		src := newJlxTestCameraSource()
		b.sources = append(b.sources, src)
		return src, nil
	})
}

func (b *jlxTestCameraBank) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.opens
}

func (b *jlxTestCameraBank) first() *jlxTestCameraSource {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sources[0]
}

// jlxTestCameraGoLive opens a Camera window fed by bank, sends one frame and
// waits until it is live.
func jlxTestCameraGoLive(t *testing.T, g *jlxTestRig, b *jlxTestCameraBank) (*jlxWindow, *jlxTestCameraSource) {
	t.Helper()
	jlxOpenCamera(g.cfg)
	w := jlxWinTop()
	if w == nil || w.camera == nil {
		t.Fatal("Camera opened no window")
	}
	g.frame()
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraStarting)
	src := b.first()
	src.send(jlxCameraRaw{data: jlxTestCameraRedYUYV(8, 8), format: "yuyv", w: 8, h: 8, stride: 16})
	jlxTestCameraWaitFrame(t, w.camera)
	jlxTestCameraWaitLive(t, w.camera)
	return w, src
}

// jlxTestCameraWaitRetry waits for an unplugged camera to be failed with a
// pending retry, and returns when the retry is due.
func jlxTestCameraWaitRetry(t *testing.T, cam *jlxCamera) time.Time {
	t.Helper()
	jlxTestCameraWait(t, "the unplugged camera to schedule a retry", func() bool {
		retryAt, _, auto, want := jlxTestCameraRetry(cam)
		return cam.phaseOf() == jlxCameraFailed && !retryAt.IsZero() && auto && want
	})
	retryAt, _, _, _ := jlxTestCameraRetry(cam)
	return retryAt
}

func TestJukaLinuxCameraStopClearsPendingRetry(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	bank := &jlxTestCameraBank{}
	bank.install(t)
	w, src0 := jlxTestCameraGoLive(t, g, bank)
	src0.unplug(errors.New("unplugged"))
	retryAt := jlxTestCameraWaitRetry(t, w.camera)

	// The user stops the camera: the pending retry is cleared at once.
	jlxTestCameraPrompt(t, "stopping the unplugged camera", func() { w.camera.stopDevice() })
	jlxTestCameraWaitPhase(t, w.camera, jlxCameraIdle)
	gotRetry, retries, auto, want := jlxTestCameraRetry(w.camera)
	if !gotRetry.IsZero() || retries != 0 || auto || want {
		t.Fatalf("a stopped camera kept retry state: retryAt %v retries %d auto %v want %v", gotRetry, retries, auto, want)
	}

	// Even long after the old wait, a visible tick does not reopen it.
	due := retryAt.Add(time.Hour)
	for i := 0; i < 5; i++ {
		w.camera.tickAt(true, due.Add(time.Duration(i)*time.Second))
	}
	if n := bank.count(); n != 1 {
		t.Fatalf("a stopped camera reopened %d time(s), want no reopen", n-1)
	}
	if w.camera.live() {
		t.Fatal("a stopped camera became live again")
	}
}

func TestJukaLinuxCameraHiddenWindowDoesNotRetry(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	bank := &jlxTestCameraBank{}
	bank.install(t)
	w, src0 := jlxTestCameraGoLive(t, g, bank)
	src0.unplug(errors.New("unplugged"))
	retryAt := jlxTestCameraWaitRetry(t, w.camera)

	// Minimizing the window stops it and drops the retry.
	jlxWinMinimize(w)
	jlxTestCameraPrompt(t, "ticking a hidden camera", func() { jlxTick(g.cfg) })
	jlxTestCameraWait(t, "the hidden camera to stop", func() bool {
		retryAt, _, auto, want := jlxTestCameraRetry(w.camera)
		return w.camera.phaseOf() == jlxCameraIdle && retryAt.IsZero() && !auto && !want
	})

	// Long after the old wait, hidden ticks never reopen the device.
	due := retryAt.Add(time.Hour)
	for i := 0; i < 5; i++ {
		w.camera.tickAt(false, due.Add(time.Duration(i)*time.Second))
		jlxCameraTick()
	}
	if n := bank.count(); n != 1 {
		t.Fatalf("a hidden camera reopened %d time(s), want no reopen", n-1)
	}
	if w.camera.live() {
		t.Fatal("a hidden camera became live again")
	}
	jlx.notice = ""
	if !jlxQuiet(time.Now()) {
		t.Fatal("a hidden camera kept the desktop awake")
	}
}

func TestJukaLinuxCameraClosedWindowDoesNotRetry(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	bank := &jlxTestCameraBank{}
	bank.install(t)
	w, src0 := jlxTestCameraGoLive(t, g, bank)
	src0.unplug(errors.New("unplugged"))
	retryAt := jlxTestCameraWaitRetry(t, w.camera)

	jlxTestCameraPrompt(t, "closing the unplugged camera", func() { jlxWinClose(w, g.cfg) })
	jlxTestCameraWait(t, "the closed camera to drop its retry", func() bool {
		retryAt, _, auto, want := jlxTestCameraRetry(w.camera)
		return w.camera.phaseOf() == jlxCameraIdle && retryAt.IsZero() && !auto && !want
	})
	due := retryAt.Add(time.Hour)
	for i := 0; i < 5; i++ {
		w.camera.tickAt(true, due.Add(time.Duration(i)*time.Second))
		jlxCameraTick()
	}
	if n := bank.count(); n != 1 {
		t.Fatalf("a closed camera reopened %d time(s), want no reopen", n-1)
	}
	if w.camera.live() {
		t.Fatal("a closed camera became live again")
	}
}

func TestJukaLinuxCameraFailedReopenBacksOffWithoutSpinning(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	bank := &jlxTestCameraBank{failAfterFirst: true}
	bank.install(t)
	w, src0 := jlxTestCameraGoLive(t, g, bank)
	src0.unplug(errors.New("unplugged"))
	retryAt1 := jlxTestCameraWaitRetry(t, w.camera)
	if d := time.Until(retryAt1); d <= 0 || d > jlxCameraRetryDelay(0)+300*time.Millisecond {
		t.Fatalf("the first retry is due in %v, want about %v", d, jlxCameraRetryDelay(0))
	}
	// Between attempts the desktop goes still: a failure is a still message.
	jlx.notice = ""
	if !jlxQuiet(time.Now()) {
		t.Fatal("a camera waiting to retry kept the desktop awake")
	}
	// Many ticks before the wait has passed do not spin opens.
	for i := 0; i < 20; i++ {
		w.camera.tickAt(true, retryAt1.Add(-time.Millisecond))
	}
	if n := bank.count(); n != 1 {
		t.Fatalf("the camera opened %d time(s) before the first retry was due, want 1", n)
	}

	// The first retry runs and fails. The next wait is longer.
	w.camera.tickAt(true, retryAt1.Add(time.Millisecond))
	jlxTestCameraWait(t, "the failed first retry", func() bool {
		retryAt, retries, _, _ := jlxTestCameraRetry(w.camera)
		return bank.count() == 2 && w.camera.phaseOf() == jlxCameraFailed && retries == 2 && retryAt.After(retryAt1)
	})
	retryAt2, _, _, _ := jlxTestCameraRetry(w.camera)
	if d := time.Until(retryAt2); d < 1500*time.Millisecond || d > jlxCameraRetryDelay(1)+300*time.Millisecond {
		t.Fatalf("the second retry is due in %v, want about %v", d, jlxCameraRetryDelay(1))
	}
	_, _, status, fr, _ := w.camera.state()
	if fr != nil || !strings.Contains(status, "Could not start video0: device busy") {
		t.Fatalf("the failed retry shows frame %v and status %q", fr != nil, status)
	}
	seen := jlxTestCameraText(t, g)
	if !jlxTestSawWhole(seen, "Camera not available") || !jlxTestSawWhole(seen, "Could not start video0: device busy") {
		t.Errorf("the failed retry did not keep the not-available message: %q", seen)
	}
	jlx.notice = ""
	if !jlxQuiet(time.Now()) {
		t.Fatal("a camera between retries kept the desktop awake")
	}
	for i := 0; i < 20; i++ {
		w.camera.tickAt(true, retryAt2.Add(-time.Millisecond))
	}
	if n := bank.count(); n != 2 {
		t.Fatalf("the camera opened %d time(s) before the second retry was due, want 2", n)
	}

	// The second retry fails too; the wait grows again.
	w.camera.tickAt(true, retryAt2.Add(time.Millisecond))
	jlxTestCameraWait(t, "the failed second retry", func() bool {
		retryAt, retries, _, _ := jlxTestCameraRetry(w.camera)
		return bank.count() == 3 && w.camera.phaseOf() == jlxCameraFailed && retries == 3 && retryAt.After(retryAt2)
	})
	retryAt3, _, _, _ := jlxTestCameraRetry(w.camera)
	if d := time.Until(retryAt3); d < 3000*time.Millisecond || d > jlxCameraRetryDelay(2)+300*time.Millisecond {
		t.Fatalf("the third retry is due in %v, want about %v", d, jlxCameraRetryDelay(2))
	}

	// The wait doubles up to the cap.
	wantDelays := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i, want := range wantDelays {
		if got := jlxCameraRetryDelay(i); got != want {
			t.Errorf("retry delay %d = %v, want %v", i, got, want)
		}
	}

	// Closing parks the retry: no more opens.
	jlxTestCameraPrompt(t, "closing the failing camera", func() { jlxWinClose(w, g.cfg) })
	for i := 0; i < 5; i++ {
		w.camera.tickAt(true, retryAt3.Add(time.Hour+time.Duration(i)*time.Second))
	}
	if n := bank.count(); n != 3 {
		t.Fatalf("a closed camera reopened %d time(s), want no more opens", n-3)
	}
}
