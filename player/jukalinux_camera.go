package main

// jukalinux_camera.go — the Camera app's live preview.
//
// A camera is a device file (/dev/video*) that gives frames. The platform
// file opens it (jukalinux_camera_v4l2_linux.go on Linux) and this file
// decodes the frames, keeps the newest one for the window, stops the device
// while nobody can see it, and saves a picture to the user's Pictures folder.
//
// Opening, starting, stopping and releasing a device run on worker goroutines;
// the render thread only reads locked state and copies the newest decoded
// frame into an SDL texture. A device that opens or closes slowly therefore
// never holds a desktop frame, and the window shows opening, starting or
// stopping until a real frame arrives. A new frame wakes the main loop, so a
// camera in view keeps drawing; a camera behind a maximized window, on another
// workspace or minimized is stopped, so it costs no frames and no battery.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxCameraRaw is one frame as the device gave it: a JPEG image (MJPEG) or
// packed YUYV pixels.
type jlxCameraRaw struct {
	data   []byte
	format string // "mjpeg" or "yuyv"
	w, h   int
	stride int // YUYV bytes per line
}

// jlxCameraSource is one open camera device. Frames closes when the device
// stops; Error then says why, or is nil when Close stopped it on purpose.
type jlxCameraSource interface {
	Frames() <-chan jlxCameraRaw
	Error() error
	Close()
}

// jlxCameraFrame is one decoded picture, RGBA8888, row by row.
type jlxCameraFrame struct {
	w, h int
	pix  []byte
}

// jlxCameraScan lists the camera device files. A variable so a test can
// present a camera on any machine.
var jlxCameraScan = func() []string {
	matches, _ := filepath.Glob("/dev/video*")
	sort.Strings(matches)
	return matches
}

// jlxCameraOpen opens one device. A variable so a test can feed frames.
var jlxCameraOpen = func(path string) (jlxCameraSource, error) {
	return platformCameraOpen(path)
}

// jlxCameraCreated lets tests record every Camera instance, including ones
// whose window is gone, so cleanup can drain them before restoring the seams.
var jlxCameraCreated func(*jlxCamera)

// errJlxCameraNoFrame is what Capture reports before the first frame.
var errJlxCameraNoFrame = errors.New("no picture yet")

// errJlxCameraSaving is what Capture reports while the last picture is written.
var errJlxCameraSaving = errors.New("already saving a picture")

// ── Decoding ─────────────────────────────────────────────────────────────

// jlxCameraDecode turns a raw device frame into RGBA pixels.
func jlxCameraDecode(raw jlxCameraRaw) (*jlxCameraFrame, error) {
	switch raw.format {
	case "mjpeg":
		img, err := jpeg.Decode(bytes.NewReader(raw.data))
		if err != nil {
			return nil, err
		}
		b := img.Bounds()
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return nil, errors.New("empty picture")
		}
		rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
		return &jlxCameraFrame{w: b.Dx(), h: b.Dy(), pix: rgba.Pix}, nil
	case "yuyv":
		pix := jlxCameraYUYVToRGBA(raw.data, raw.w, raw.h, raw.stride)
		if pix == nil {
			return nil, errors.New("empty picture")
		}
		return &jlxCameraFrame{w: raw.w, h: raw.h, pix: pix}, nil
	}
	return nil, fmt.Errorf("unknown camera frame format %q", raw.format)
}

// jlxCameraYUYVToRGBA converts packed YUYV (Y0 U Y1 V) to RGBA8888 with the
// BT.601 limited-range matrix a webcam uses. A short or odd frame is filled
// with opaque black rather than read past its end.
func jlxCameraYUYVToRGBA(src []byte, w, h, stride int) []byte {
	if w <= 0 || h <= 0 {
		return nil
	}
	if stride < w*2 {
		stride = w * 2
	}
	if len(src) < w*2 {
		return nil
	}
	pix := make([]byte, w*h*4)
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 255
	}
	clamp := func(v int) byte {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return byte(v)
	}
	for y := 0; y < h; y++ {
		row := y * stride
		for x := 0; x < w; x += 2 {
			off := row + x*2
			if off+4 > len(src) {
				break
			}
			c0 := int(src[off]) - 16
			u := int(src[off+1]) - 128
			c1 := int(src[off+2]) - 16
			v := int(src[off+3]) - 128
			if c0 < 0 {
				c0 = 0
			}
			if c1 < 0 {
				c1 = 0
			}
			i := (y*w + x) * 4
			pix[i] = clamp((298*c0 + 409*v + 128) >> 8)
			pix[i+1] = clamp((298*c0 - 100*u - 208*v + 128) >> 8)
			pix[i+2] = clamp((298*c0 + 516*u + 128) >> 8)
			if x+1 < w {
				i += 4
				pix[i] = clamp((298*c1 + 409*v + 128) >> 8)
				pix[i+1] = clamp((298*c1 - 100*u - 208*v + 128) >> 8)
				pix[i+2] = clamp((298*c1 + 516*u + 128) >> 8)
			}
		}
	}
	return pix
}

// ── Pictures ─────────────────────────────────────────────────────────────

// jlxCameraPhotoName picks a name no file in dir has yet.
func jlxCameraPhotoName(dir string, now time.Time) string {
	base := "photo-" + now.Format("20060102-150405")
	name := base + ".jpg"
	for n := 2; n < 1000; n++ {
		if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
			return name
		}
		name = base + "-" + strconv.Itoa(n) + ".jpg"
	}
	return base + "-" + strconv.FormatInt(now.UnixNano(), 10) + ".jpg"
}

// jlxCameraSaveJPEG writes one frame to dir as a JPEG and returns its name.
// It writes beside the picture and renames, so a full card leaves no half
// file with a picture's name.
func jlxCameraSaveJPEG(dir string, fr *jlxCameraFrame, now time.Time) (string, error) {
	if fr == nil || fr.w <= 0 || fr.h <= 0 || len(fr.pix) < fr.w*fr.h*4 {
		return "", errJlxCameraNoFrame
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := jlxCameraPhotoName(dir, now)
	path := filepath.Join(dir, name)
	tmp := filepath.Join(dir, "."+name+".tmp")
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	img := &image.RGBA{Pix: fr.pix, Stride: fr.w * 4, Rect: image.Rect(0, 0, fr.w, fr.h)}
	err = jpeg.Encode(file, img, &jpeg.Options{Quality: 90})
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return name, nil
}

// ── The camera of one window ─────────────────────────────────────────────

// jlxCameraStall is how long a running camera may go without one decodable
// frame before the window shows a failure instead of "Starting the camera…".
const jlxCameraStall = 5 * time.Second

// jlxCameraRetryMin and jlxCameraRetryMax bound the wait before reopening a
// camera that stopped or was unplugged while it was live.
const (
	jlxCameraRetryMin = time.Second
	jlxCameraRetryMax = 30 * time.Second
)

// jlxCameraRetryDelay is the wait before auto-retry attempt attempt+1: one
// second, then two, four and so on, capped at jlxCameraRetryMax.
func jlxCameraRetryDelay(attempt int) time.Duration {
	d := jlxCameraRetryMin
	for i := 0; i < attempt && d < jlxCameraRetryMax; i++ {
		d *= 2
	}
	if d > jlxCameraRetryMax {
		d = jlxCameraRetryMax
	}
	return d
}

type jlxCameraCapture struct {
	name string
	err  error
}

// jlxCameraPhase is what the window is doing with its device. Only
// jlxCameraStreaming means a real frame has arrived; opening, starting and
// stopping are shown to the user as work in progress.
type jlxCameraPhase uint8

const (
	jlxCameraIdle jlxCameraPhase = iota
	jlxCameraScanning
	jlxCameraOpening
	jlxCameraStarting
	jlxCameraStreaming
	jlxCameraStopping
	jlxCameraFailed
)

func (p jlxCameraPhase) String() string {
	switch p {
	case jlxCameraScanning:
		return "scanning"
	case jlxCameraOpening:
		return "opening"
	case jlxCameraStarting:
		return "starting"
	case jlxCameraStreaming:
		return "streaming"
	case jlxCameraStopping:
		return "stopping"
	case jlxCameraFailed:
		return "failed"
	default:
		return "idle"
	}
}

const (
	jlxCameraScanningText = "Scanning for cameras…"
	jlxCameraOpeningText  = "Opening the camera…"
	jlxCameraStartingText = "Starting the camera…"
	jlxCameraStoppingText = "Stopping the camera…"
)

type jlxCamera struct {
	mu sync.Mutex
	// devs is what the last scan found, device the one in use. status is the
	// line the window shows while it has no picture: opening, stopping or a
	// failure.
	devs   []string
	device string
	status string
	phase  jlxCameraPhase
	src    jlxCameraSource
	// srcPath is the device file src came from.
	srcPath string
	// gen changes whenever the wanted device changes; an open, close or
	// reader goroutine from an older generation must not touch the state.
	gen         int
	wantRunning bool
	closed      bool
	// closedCh is closed on close, so a queued open waiting behind a slow
	// device operation wakes and stops instead of staying wedged.
	closedCh chan struct{}
	// ops counts open and close operations in flight; scans counts device
	// scans in flight. gates queues operations on the same device file;
	// closePending counts closes queued or in flight for a file.
	ops          int
	scans        int
	gates        map[string]chan struct{}
	closePending map[string]int
	// scanKnown is true once a scan has completed without being cancelled;
	// scanNotice is the result line waiting for the render thread.
	scanKnown  bool
	scanNotice string
	frame      *jlxCameraFrame
	seq        uint64
	started    time.Time
	lastSeen   time.Time
	// retryAt is when a camera that stopped by itself is opened again; zero
	// when no retry is pending. retries counts the auto-retry attempts so the
	// wait backs off, and autoRetry marks a failure in that cycle as retryable.
	// A stopped, hidden, closed, rescanned or switched camera clears all three.
	retryAt   time.Time
	retries   int
	autoRetry bool
	saving    bool
	// captureDone carries a finished JPEG save back to the render thread.
	captureDone chan jlxCameraCapture

	// Render thread only: the picture on screen and the frame it holds.
	tex      *sdl.Texture
	texW     int32
	texH     int32
	uploaded uint64
}

func jlxCameraNew() *jlxCamera {
	c := &jlxCamera{
		captureDone:  make(chan jlxCameraCapture, 1),
		closedCh:     make(chan struct{}),
		gates:        make(map[string]chan struct{}),
		closePending: make(map[string]int),
	}
	if jlxCameraCreated != nil {
		jlxCameraCreated(c)
	}
	// The first scan runs on the background path too: making the window must
	// never wait on the device directory.
	c.beginScan(false)
	return c
}

// state is what the window draws: the devices, the one in use, a failure, and
// the newest picture.
func (c *jlxCamera) state() (devs []string, device, status string, fr *jlxCameraFrame, seq uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.devs, c.device, c.status, c.frame, c.seq
}

// view is the whole state a draw needs, read under one lock so the picture,
// status and phase agree with each other.
func (c *jlxCamera) view() (devs []string, device, status string, phase jlxCameraPhase, fr *jlxCameraFrame, seq uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.devs, c.device, c.status, c.phase, c.frame, c.seq
}

func (c *jlxCamera) phaseOf() jlxCameraPhase {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.phase
}

// live reports whether a real frame has arrived and is still streaming. A
// device that is opening, starting or stopping is not live; a stalled device
// stops itself, so live is false once no frame arrives in time.
func (c *jlxCamera) live() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.phase == jlxCameraStreaming && c.src != nil
}

// busy reports whether the window is waiting on device work: scanning,
// opening, starting or stopping. The desktop keeps drawing while it holds.
func (c *jlxCamera) busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.phase == jlxCameraScanning || c.phase == jlxCameraOpening || c.phase == jlxCameraStarting || c.phase == jlxCameraStopping
}

// ensureRunning starts the device when the window is drawn and there is no
// failure to show. Scanning and opening run on worker goroutines, so this
// returns at once. A window that is not drawn is stopped by jlxCameraTick.
func (c *jlxCamera) ensureRunning() {
	c.mu.Lock()
	if c.closed || c.phase == jlxCameraFailed || c.phase == jlxCameraScanning || c.wantRunning {
		c.mu.Unlock()
		return
	}
	if c.device == "" {
		needScan := !c.scanKnown
		c.mu.Unlock()
		if needScan {
			c.beginScan(false)
		}
		return
	}
	path := c.device
	c.mu.Unlock()
	c.requestStart(path)
}

// tick stops the device while the window cannot be seen, and fails a device
// that is visible but has sent no decodable frame for jlxCameraStall.
func (c *jlxCamera) tick(visible bool) {
	c.tickAt(visible, time.Now())
}

func (c *jlxCamera) tickAt(visible bool, now time.Time) {
	if !visible {
		c.stopDevice()
		return
	}
	c.mu.Lock()
	// A camera that stopped or was unplugged is reopened here, only while
	// the window is visible and still wants to run. The render thread reads
	// the open seam, as it does for a first start.
	if !c.closed && c.autoRetry && c.wantRunning && c.phase == jlxCameraFailed &&
		!c.retryAt.IsZero() && !now.Before(c.retryAt) && c.device != "" {
		c.retryAt = time.Time{}
		changed := c.startLocked(c.device)
		c.mu.Unlock()
		if changed {
			jlxWakeFrame()
		}
		return
	}
	if c.src == nil || (c.phase != jlxCameraStarting && c.phase != jlxCameraStreaming) {
		c.mu.Unlock()
		return
	}
	last := c.lastSeen
	if last.IsZero() {
		last = c.started
	}
	stalled := !last.IsZero() && now.Sub(last) > jlxCameraStall
	if !stalled {
		c.mu.Unlock()
		return
	}
	// The device is open but has produced no decodable frame in time. Show
	// the failure at once; the source closes on its own goroutine.
	c.gen++
	c.wantRunning = false
	c.retryAt = time.Time{}
	c.retries = 0
	c.autoRetry = false
	c.phase = jlxCameraFailed
	c.status = "The camera stopped sending pictures."
	c.frame = nil
	c.lastSeen = time.Time{}
	c.started = time.Time{}
	old, path := c.detachLocked()
	c.spawnCloseLocked(old, path)
	c.mu.Unlock()
	jlxWakeFrame()
}

// detachLocked takes the attached source out of the state. The caller queues
// its close with spawnCloseLocked.
func (c *jlxCamera) detachLocked() (jlxCameraSource, string) {
	src, path := c.src, c.srcPath
	c.src, c.srcPath = nil, ""
	return src, path
}

// spawnCloseLocked queues the close of a detached source without waiting for
// it.
func (c *jlxCamera) spawnCloseLocked(src jlxCameraSource, path string) {
	if src == nil {
		return
	}
	c.ops++
	if c.closePending == nil {
		c.closePending = make(map[string]int)
	}
	c.closePending[path]++
	wait, done := c.queueGateLocked(path)
	go c.closeSource(path, src, wait, done)
}

// stopDevice asks for the device to stop and returns at once. Closing the
// source runs on its own goroutine, behind any operation already using the
// same device file.
func (c *jlxCamera) stopDevice() {
	c.mu.Lock()
	wasScanning := c.phase == jlxCameraScanning
	active := c.wantRunning || c.src != nil || wasScanning ||
		c.phase == jlxCameraOpening || c.phase == jlxCameraStarting || c.phase == jlxCameraStreaming
	if !active {
		c.mu.Unlock()
		return
	}
	c.gen++
	c.wantRunning = false
	c.retryAt = time.Time{}
	c.retries = 0
	c.autoRetry = false
	if wasScanning {
		// Cancels the in-flight scan: its result will be discarded. A later
		// draw starts a fresh scan when the window is visible again.
		c.scanKnown = false
		c.scanNotice = ""
	}
	c.phase = jlxCameraStopping
	c.status = jlxCameraStoppingText
	c.frame = nil
	c.lastSeen = time.Time{}
	c.started = time.Time{}
	old, path := c.detachLocked()
	c.spawnCloseLocked(old, path)
	if c.ops == 0 {
		c.phase = jlxCameraIdle
		c.status = ""
	}
	c.mu.Unlock()
	jlxWakeFrame()
}

// requestStart makes path the wanted camera and returns at once. An old
// device is detached for its own goroutine to close; opening the new one runs
// on another goroutine. Operations on the same device file wait behind each
// other, so a slow close finishes before that file is opened again.
func (c *jlxCamera) requestStart(path string) {
	c.mu.Lock()
	// A camera the user asked for starts a fresh run, with no retry state
	// left over from an earlier device.
	c.retryAt = time.Time{}
	c.retries = 0
	c.autoRetry = false
	changed := c.startLocked(path)
	c.mu.Unlock()
	if changed {
		jlxWakeFrame()
	}
}

// startLocked makes path the wanted camera and queues its open. The caller
// holds c.mu and runs on the render or input thread, so reading the open seam
// here is safe.
func (c *jlxCamera) startLocked(path string) bool {
	return c.startLockedWith(path, jlxCameraOpen)
}

// startLockedWith queues the open with the open function captured when the
// work was scheduled. A worker calling this passes its own captured value, so
// it never reads a global seam.
func (c *jlxCamera) startLockedWith(path string, openFn func(string) (jlxCameraSource, error)) bool {
	if c.closed || path == "" {
		return false
	}
	if c.wantRunning && c.device == path &&
		(c.phase == jlxCameraOpening || c.phase == jlxCameraStarting || c.phase == jlxCameraStreaming || c.phase == jlxCameraStopping) {
		return false
	}
	c.gen++
	gen := c.gen
	c.device = path
	c.wantRunning = true
	c.frame = nil
	c.lastSeen = time.Time{}
	c.started = time.Time{}
	old, oldPath := c.detachLocked()
	c.spawnCloseLocked(old, oldPath)
	if c.closePending[path] > 0 {
		c.phase = jlxCameraStopping
		c.status = jlxCameraStoppingText
	} else {
		c.phase = jlxCameraOpening
		c.status = jlxCameraOpeningText
	}
	c.ops++
	wait, done := c.queueGateLocked(path)
	go c.openSource(gen, path, openFn, wait, done)
	return true
}

func (c *jlxCamera) queueGateLocked(path string) (wait <-chan struct{}, done chan struct{}) {
	if c.gates == nil {
		c.gates = make(map[string]chan struct{})
	}
	wait = c.gates[path]
	done = make(chan struct{})
	c.gates[path] = done
	return wait, done
}

// finishDeviceOp closes one queued device operation, handing the device file
// to the next operation behind it. It settles a stopping camera to idle once
// nothing is left in flight.
func (c *jlxCamera) finishDeviceOp(path string, done chan struct{}, closing bool) {
	close(done)
	c.mu.Lock()
	if c.gates[path] == done {
		delete(c.gates, path)
	}
	if closing {
		if n := c.closePending[path]; n > 1 {
			c.closePending[path] = n - 1
		} else if n == 1 {
			delete(c.closePending, path)
		}
	}
	if c.ops > 0 {
		c.ops--
	}
	wake := false
	if c.ops == 0 {
		if c.closed {
			if c.phase != jlxCameraIdle {
				c.phase = jlxCameraIdle
				c.status = ""
				wake = true
			}
		} else if !c.wantRunning && c.phase == jlxCameraStopping {
			c.phase = jlxCameraIdle
			c.status = ""
			wake = true
		}
	}
	c.mu.Unlock()
	if wake {
		jlxWakeFrame()
	}
}

// waitForGate waits for an earlier operation on the same device file. On
// close it stops waiting: a close still releases its source, while an open
// does not start a new one.
func (c *jlxCamera) waitForGate(wait <-chan struct{}, proceedOnClose bool) bool {
	if wait == nil {
		return true
	}
	c.mu.Lock()
	closed := c.closed
	ch := c.closedCh
	c.mu.Unlock()
	if closed {
		return proceedOnClose
	}
	if ch == nil {
		<-wait
		return true
	}
	select {
	case <-wait:
		return true
	case <-ch:
		return proceedOnClose
	}
}

// closeSource closes one detached source after any earlier operation on the
// same device file has finished. It never runs on the render thread.
func (c *jlxCamera) closeSource(path string, src jlxCameraSource, wait <-chan struct{}, done chan struct{}) {
	c.waitForGate(wait, true)
	src.Close()
	c.finishDeviceOp(path, done, true)
}

func (c *jlxCamera) openSource(gen int, path string, openFn func(string) (jlxCameraSource, error), wait <-chan struct{}, done chan struct{}) {
	if !c.waitForGate(wait, false) {
		c.finishDeviceOp(path, done, false)
		jlxWakeFrame()
		return
	}
	c.mu.Lock()
	if c.closed || c.gen != gen || !c.wantRunning || c.device != path {
		c.mu.Unlock()
		c.finishDeviceOp(path, done, false)
		jlxWakeFrame()
		return
	}
	if c.phase == jlxCameraStopping {
		c.phase = jlxCameraOpening
		c.status = jlxCameraOpeningText
	}
	c.mu.Unlock()
	jlxWakeFrame()

			src, err := openFn(path)
	if err == nil && src == nil {
		err = errors.New("the device gave no camera")
	}
	if err != nil {
		c.mu.Lock()
		if !c.closed && c.gen == gen && c.wantRunning && c.device == path {
			c.phase = jlxCameraFailed
			c.status = "Could not start " + filepath.Base(path) + ": " + err.Error()
			c.frame = nil
			if c.autoRetry {
				// Still wanted: try again later, waiting longer each time.
				c.retryAt = time.Now().Add(jlxCameraRetryDelay(c.retries))
				c.retries++
			} else {
				c.wantRunning = false
			}
		}
		c.mu.Unlock()
		c.finishDeviceOp(path, done, false)
		jlxWakeFrame()
		return
	}

	c.mu.Lock()
	if c.closed || c.gen != gen || !c.wantRunning || c.device != path {
		c.mu.Unlock()
		// The window moved on while this device was opening: release the
		// late source here, off the render thread, before the next operation
		// on this device file may start.
		src.Close()
		c.finishDeviceOp(path, done, false)
		jlxWakeFrame()
		return
	}
	c.src, c.srcPath = src, path
	c.phase = jlxCameraStarting
	c.status = jlxCameraStartingText
	c.started = time.Now()
	c.lastSeen = time.Time{}
	c.mu.Unlock()
	jlxWakeFrame()
	go c.readLoop(gen, path, src)
	c.finishDeviceOp(path, done, false)
}

// readLoop decodes frames until the device stops. A frame wakes the main
// loop; a device that stops by itself leaves a failure for the window.
func (c *jlxCamera) readLoop(gen int, path string, src jlxCameraSource) {
	for raw := range src.Frames() {
		fr, err := jlxCameraDecode(raw)
		if err != nil || fr == nil {
			continue
		}
		c.mu.Lock()
		if c.closed || c.gen != gen || c.src != src {
			c.mu.Unlock()
			return
		}
		c.frame, c.seq = fr, c.seq+1
		c.lastSeen = time.Now()
		c.phase = jlxCameraStreaming
		c.status = ""
		c.retries = 0
		c.autoRetry = false
		c.mu.Unlock()
		jlxWakeFrame()
	}
	err := src.Error()
	c.mu.Lock()
	if c.closed || c.gen != gen || c.src != src {
		c.mu.Unlock()
		return
	}
	c.src, c.srcPath = nil, ""
	c.frame = nil
	// The camera stopped or was unplugged by itself: keep wanting it and
	// schedule the first reopen. A stopped, hidden or closed camera has had
	// its gen changed, so it never reaches this point with the old source.
	c.wantRunning = true
	c.autoRetry = true
	c.retryAt = time.Now().Add(jlxCameraRetryDelay(c.retries))
	c.retries++
	c.phase = jlxCameraFailed
	c.lastSeen = time.Time{}
	c.started = time.Time{}
	if err != nil {
		c.status = "The camera stopped: " + err.Error()
	} else {
		c.status = "The camera stopped."
	}
	c.spawnCloseLocked(src, path)
	c.mu.Unlock()
	jlxWakeFrame()
}

// beginScan asks for a new device scan and returns at once. The old device
// is detached for its own goroutine to close and the scan runs on another
// goroutine. The generation makes earlier scans and opens stale, so their
// results are discarded. Both function values are captured here on the
// calling thread so a worker never reads a global seam.
func (c *jlxCamera) beginScan(notify bool) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	scanFn := jlxCameraScan
	openFn := jlxCameraOpen
	c.gen++
	gen := c.gen
	c.wantRunning = false
	c.retryAt = time.Time{}
	c.retries = 0
	c.autoRetry = false
	c.phase = jlxCameraScanning
	c.status = jlxCameraScanningText
	c.frame = nil
	c.lastSeen = time.Time{}
	c.started = time.Time{}
	c.scanNotice = ""
	old, path := c.detachLocked()
	c.spawnCloseLocked(old, path)
	c.scans++
	c.mu.Unlock()
	go c.runScan(gen, scanFn, openFn, notify)
	jlxWakeFrame()
}

// runScan lists the devices off the render thread. A result that arrives
// after a close, shutdown, newer scan or device switch is discarded. A valid
// result opens the kept or first device on the same worker path with the open
// function captured by beginScan.
func (c *jlxCamera) runScan(gen int, scanFn func() []string, openFn func(string) (jlxCameraSource, error), notify bool) {
	devs := scanFn()
	c.mu.Lock()
	valid := !c.closed && c.gen == gen && c.phase == jlxCameraScanning
	if !valid {
		c.finishScanLocked()
		c.mu.Unlock()
		return
	}
	c.devs = devs
	was := c.device
	keep := ""
	for _, d := range devs {
		if d == was {
			keep = was
			break
		}
	}
	if keep == "" && len(devs) > 0 {
		keep = devs[0]
	}
	c.device = keep
	c.scanKnown = true
	if notify {
		c.scanNotice = pluralizeCount(len(devs), "camera device", "camera devices") + " found"
	}
	if keep == "" {
		c.phase = jlxCameraIdle
		c.status = ""
		c.frame = nil
		c.lastSeen = time.Time{}
		c.started = time.Time{}
	} else {
		c.startLockedWith(keep, openFn)
	}
	c.finishScanLocked()
	c.mu.Unlock()
	jlxWakeFrame()
}

func (c *jlxCamera) finishScanLocked() {
	if c.scans > 0 {
		c.scans--
	}
}

// drainScanNotice reports a finished Rescan on the render thread.
func (c *jlxCamera) drainScanNotice() {
	c.mu.Lock()
	notice := c.scanNotice
	c.scanNotice = ""
	c.mu.Unlock()
	if notice != "" {
		jlxNotice(notice, false)
	}
}

// rescan asks for a new device scan and returns at once. The returned count
// is the last known list; the new count arrives with the scan result notice.
func (c *jlxCamera) rescan() int {
	c.mu.Lock()
	n := len(c.devs)
	c.mu.Unlock()
	c.beginScan(true)
	return n
}

// nextDevice switches to the next camera the last scan found. The old
// device closes on its own goroutine while the new one opens.
func (c *jlxCamera) nextDevice() string {
	c.mu.Lock()
	devs := append([]string(nil), c.devs...)
	cur := c.device
	c.mu.Unlock()
	if len(devs) < 2 {
		return cur
	}
	next := devs[0]
	for i, d := range devs {
		if d == cur {
			next = devs[(i+1)%len(devs)]
			break
		}
	}
	c.requestStart(next)
	return next
}

// startCapture saves the newest picture in dir on its own goroutine, so a
// large JPEG on a slow card does not hold the desktop. tick reports the result.
// The frame itself is never changed by the reader, only replaced, so the
// pointer can be used after the lock is released.
func (c *jlxCamera) startCapture(dir string) error {
	c.mu.Lock()
	if c.saving {
		c.mu.Unlock()
		return errJlxCameraSaving
	}
	fr := c.frame
	if fr == nil {
		c.mu.Unlock()
		return errJlxCameraNoFrame
	}
	c.saving = true
	c.mu.Unlock()
	go func() {
		name, err := jlxCameraSaveJPEG(dir, fr, time.Now())
		c.captureDone <- jlxCameraCapture{name: name, err: err}
		jlxWakeFrame()
	}()
	return nil
}

// drainCapture reports finished saves on the render thread.
func (c *jlxCamera) drainCapture() {
	for {
		select {
		case res := <-c.captureDone:
			c.mu.Lock()
			c.saving = false
			c.mu.Unlock()
			switch {
			case res.err != nil:
				jlxNotice("Could not save the picture: "+res.err.Error(), true)
			default:
				jlxNotice("Saved "+res.name+" in Pictures.", false)
				PlaySuccessSound()
			}
		default:
			return
		}
	}
}

// close gives the device and picture back without waiting on either. The
// source closes on its own goroutine, and an open still in flight releases
// its late source when it returns.
func (c *jlxCamera) close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	if c.closedCh != nil {
		close(c.closedCh)
	}
	c.gen++
	c.wantRunning = false
	c.retryAt = time.Time{}
	c.retries = 0
	c.autoRetry = false
	c.scanKnown = false
	c.scanNotice = ""
	c.frame = nil
	c.lastSeen = time.Time{}
	c.started = time.Time{}
	old, path := c.detachLocked()
	c.spawnCloseLocked(old, path)
	if c.ops > 0 {
		c.phase = jlxCameraStopping
	} else {
		c.phase = jlxCameraIdle
	}
	c.status = ""
	c.mu.Unlock()
	if c.tex != nil {
		_ = c.tex.Destroy()
		c.tex = nil
	}
	c.texW, c.texH, c.uploaded = 0, 0, 0
}

// drawPreview puts the newest frame in the preview box, letterboxed. It
// reports false when there is no picture to draw.
func (c *jlxCamera) drawPreview(r *sdl.Renderer, preview sdl.Rect, fr *jlxCameraFrame, seq uint64) bool {
	if fr == nil || fr.w <= 0 || fr.h <= 0 || len(fr.pix) < fr.w*fr.h*4 {
		return false
	}
	if c.tex == nil || c.texW != int32(fr.w) || c.texH != int32(fr.h) {
		if c.tex != nil {
			_ = c.tex.Destroy()
			c.tex = nil
		}
		tex, err := r.CreateTexture(sdl.PIXELFORMAT_ABGR8888, sdl.TEXTUREACCESS_STREAMING, int32(fr.w), int32(fr.h))
		if err != nil || tex == nil {
			return false
		}
		_ = tex.SetBlendMode(sdl.BLENDMODE_NONE)
		c.tex, c.texW, c.texH, c.uploaded = tex, int32(fr.w), int32(fr.h), 0
	}
	if c.uploaded != seq {
		if err := c.tex.Update(nil, unsafe.Pointer(&fr.pix[0]), fr.w*4); err != nil {
			return false
		}
		c.uploaded = seq
	}
	dst := preview
	if int64(fr.w)*int64(preview.H) > int64(preview.W)*int64(fr.h) {
		dst.H = preview.W * int32(fr.h) / int32(fr.w)
		dst.Y = preview.Y + (preview.H-dst.H)/2
	} else {
		dst.W = preview.H * int32(fr.w) / int32(fr.h)
		dst.X = preview.X + (preview.W-dst.W)/2
	}
	if dst.W < 1 {
		dst.W = 1
	}
	if dst.H < 1 {
		dst.H = 1
	}
	_ = r.Copy(c.tex, nil, &dst)
	return true
}

// ── The shell's side ─────────────────────────────────────────────────────

// jlxCameraTick stops the device of every Camera window that cannot be seen:
// minimized, on another workspace, behind a maximized window, or while an
// alarm, the lock or the screensaver has the panel.
func jlxCameraTick() {
	desktop := jlx.active && jlx.screen == jlxScreenDesktop && !jlxStoodDown()
	for _, w := range jlx.wins {
		if w.kind != jlxWinCamera || w.camera == nil {
			continue
		}
		w.camera.drainCapture()
		w.camera.drainScanNotice()
		visible := desktop && w.workspace == jlx.workspace && !w.minimized && !jlxWinCovered(w)
		w.camera.tick(visible)
	}
}

// jlxCameraPauseAll stops every camera while the desktop is hidden. Closing
// runs in the background; drawing a window starts its device again.
func jlxCameraPauseAll() {
	for _, w := range jlx.wins {
		if w.kind == jlxWinCamera && w.camera != nil {
			w.camera.stopDevice()
		}
	}
}

// jlxCameraReleaseAll gives every camera's picture and device back.
func jlxCameraReleaseAll() {
	for _, w := range jlx.wins {
		if w.kind == jlxWinCamera && w.camera != nil {
			w.camera.close()
		}
	}
}

// ── The window ───────────────────────────────────────────────────────────

func jlxOpenCamera(config *Config) {
	w := jlxWinOpenSingle(jlxWinCamera, "camera", "Camera", "camera", 600, 400, 380, 240)
	if w == nil {
		return
	}
	if w.camera == nil {
		w.camera = jlxCameraNew()
	}
}

func jlxDrawCamera(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	if w.camera == nil {
		w.camera = jlxCameraNew()
	}
	cam := w.camera
	cam.ensureRunning()
	devs, device, status, phase, fr, seq := cam.view()

	type camButton struct {
		id      string
		label   string
		primary bool
		act     func(*Config)
	}
	var buttons []camButton
	if len(devs) > 0 {
		buttons = append(buttons, camButton{id: "capture", label: "Capture", primary: true, act: func(*Config) {
			dir := filepath.Join(jlxUserHome(jlx.paths, jlxCurrentID()), "Pictures")
			switch err := cam.startCapture(dir); {
			case errors.Is(err, errJlxCameraNoFrame):
				jlxNotice("The camera has no picture yet.", false)
			case errors.Is(err, errJlxCameraSaving):
				jlxNotice("Saving the last picture…", false)
			case err != nil:
				jlxNotice("Could not save the picture: "+err.Error(), true)
			}
		}})
	}
	if len(devs) > 1 {
		buttons = append(buttons, camButton{id: "next", label: "Next camera", act: func(*Config) {
			cam.nextDevice()
			frameMarkDirty()
		}})
	}
	buttons = append(buttons, camButton{id: "rescan", label: "Rescan", act: func(*Config) {
		cam.rescan()
		frameMarkDirty()
	}})

	pad, gap := m.pad, m.gap
	avail := body.W - 2*pad
	widths := make([]int32, len(buttons))
	total := int32(0)
	for i := range buttons {
		widths[i] = jlxWinButtonW(config, buttons[i].label)
		total += widths[i]
	}
	total += gap * int32(len(buttons)-1)
	if total > avail && len(devs) > 1 {
		// The narrowest panel: "Next" still switches cameras.
		for i := range buttons {
			if buttons[i].id == "next" {
				buttons[i].label = "Next"
				widths[i] = jlxWinButtonW(config, buttons[i].label)
			}
		}
		total = 0
		for i := range widths {
			total += widths[i]
		}
		total += gap * int32(len(buttons)-1)
	}
	// Buttons fill rows from the left; a row that does not fit starts a new
	// one, so every control stays inside the window at any text size.
	var rows [][]int
	var row []int
	rowW := int32(0)
	for i := range buttons {
		add := widths[i]
		if len(row) > 0 {
			add += gap
		}
		if len(row) > 0 && rowW+add > avail {
			rows = append(rows, row)
			row, rowW = nil, 0
			add = widths[i]
		}
		row = append(row, i)
		rowW += add
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	footerH := int32(len(rows))*m.btnH + int32(len(rows)-1)*gap
	preview := sdl.Rect{X: body.X + pad, Y: body.Y + pad, W: body.W - 2*pad, H: body.H - footerH - 3*pad}
	if preview.W < 1 {
		preview.W = 1
	}
	if preview.H < 1 {
		preview.H = 1
	}
	jlxPanel(r, preview, jlxS(12), sdl.Color{R: 0, G: 0, B: 0, A: 255}, L.border)
	if !cam.drawPreview(r, preview, fr, seq) {
		jlxDrawCameraEmpty(r, config, L, preview, phase, devs, status)
	}

	by := body.Y + body.H - pad - m.btnH
	for rowIdx := len(rows) - 1; rowIdx >= 0; rowIdx-- {
		x := body.X + pad
		for _, i := range rows[rowIdx] {
			b := buttons[i]
			jlxWinButton(r, config, L, jlxWinID(w, b.id), sdl.Rect{X: x, Y: by, W: widths[i], H: m.btnH}, b.label, b.primary, b.act)
			x += widths[i] + gap
		}
		if rowIdx == len(rows)-1 && device != "" {
			room := body.X + body.W - pad - x
			if room > jlxTextWidthRaw(config, "caption", "…") {
				label := filepath.Base(device)
				if len(devs) > 1 {
					for i, d := range devs {
						if d == device {
							label = fmt.Sprintf("%s · %d/%d", label, i+1, len(devs))
							break
						}
					}
				}
				label = jlxTruncateRaw(config, "caption", label, room)
				jlxTextRaw(r, config, "caption", label, L.muted, x, jlxMidY(by, m.btnH, "caption"))
			}
		}
		by -= m.btnH + gap
	}
}

// jlxDrawCameraEmpty draws what the preview shows when there is no picture:
// scanning, no device, a failure, or a camera opening, starting or stopping.
func jlxDrawCameraEmpty(r *sdl.Renderer, config *Config, L jlxPalette, preview sdl.Rect, phase jlxCameraPhase, devs []string, status string) {
	m := jlxM()
	cx := preview.X + preview.W/2
	pale := L.muted
	big := jlxS(56)
	lhBody, lhCap := m.lineH[jlxRoleBody], m.lineH[jlxRoleCaption]
	room := preview.W - 4*m.pad
	title, detail := "", ""
	switch {
	case phase == jlxCameraScanning:
		title = jlxCameraScanningText
	case len(devs) == 0:
		title = "No camera found"
		detail = "Connect a USB camera or pair a Bluetooth one, then Rescan."
	case phase == jlxCameraFailed && status != "":
		title = "Camera not available"
		detail = status
	case phase == jlxCameraOpening:
		title = jlxCameraOpeningText
	case phase == jlxCameraStopping:
		title = jlxCameraStoppingText
	case phase == jlxCameraStarting:
		title = jlxCameraStartingText
	case status != "":
		title = status
	default:
		title = jlxCameraStartingText
	}
	// The hint wraps: at the Brick's reference text size it is wider than
	// the half window, and a cut sentence would hide the Rescan advice.
	var detailLines []string
	if detail != "" {
		detailLines = wrapTextLines(jlxFont(config, "caption"), detail, room, 2)
	}
	detailH := int32(len(detailLines)) * lhCap
	if len(detailLines) > 1 {
		detailH += int32(len(detailLines)-1) * jlxS(4)
	}
	top := preview.Y + (preview.H-big-m.gap-lhBody-detailH)/2
	if top < preview.Y+m.gap {
		top = preview.Y + m.gap
	}
	iconDraw(r, "camera", sdl.Rect{X: cx - big/2, Y: top, W: big, H: big}, pale)
	jlxCenterText(r, config, "body", jlxTruncate(config, "body", title, room), pale, cx, top+big+m.gap)
	y := top + big + m.gap + lhBody
	for _, line := range detailLines {
		w := jlxTextWidthRaw(config, "caption", line)
		h := jlxTextRaw(r, config, "caption", line, pale, cx-w/2, y)
		y += h + jlxS(4)
	}
}
