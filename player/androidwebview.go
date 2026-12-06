package main

// androidwebview.go — the host side of AndroidRT's WebView.
//
// An Android app's WebView has to draw HTML, and JukaHub already draws HTML:
// the Browser's parser, CSS cascade, image pass and painter. Rather than
// embedding a second engine in the C runtime, the runtime asks this side for
// a frame, through the small file protocol in
// player/androidrt/src/webview.h:
//
//	<dir>/req       the page the app asked for (one field per line)
//	<dir>/req.html  inline markup, for loadData()/loadDataWithBaseURL()
//	<dir>/frame      ANDROIDRTWV1 <w> <h> <code> <serial> <titleLen>\n
//	                 <title><w*h ARGB pixels>
//
// The raster is made in a child process (`JukaHub --webview-frame <dir>`): SDL
// textures belong to the renderer that made them and the text cache is
// process-global, so painting another window's page on this process's renderer
// would break both. The child starts SDL with the dummy video driver and
// paints the page into a software surface, leaving the hub's window untouched.
//
// The runtime writes a request for a scroll as well as for a page load, so the
// child is kept alive between requests: it holds the page it loaded (and its
// pictures), and a scroll re-lays that document out at the new offset instead
// of downloading the page again. The request's `fresh` line is how an explicit
// reload still reaches the server.
//
// Nothing here is a stub: a page that could not be fetched comes back as code
// 1 with the reason in the title, which the runtime draws instead of a blank
// rectangle.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	androidWebViewVersion   = "ANDROIDRTWV1"
	androidWebViewReqFile   = "req"
	androidWebViewHtmlFile  = "req.html"
	androidWebViewFrameFile = "frame"
	// The runtime caps its own request at 2048x2048; a frame larger than this
	// is a request that never came from the runtime.
	androidWebViewMaxSide = 2048
	// androidWebViewWatchArg keeps the renderer child alive between requests.
	androidWebViewWatchArg = "--watch"
	// androidWebViewPoll is how often the watching child looks for a request.
	androidWebViewPoll = 80 * time.Millisecond
	// androidWebViewRenderBudget is how long one request may take before the
	// child gives up the process: a render that cannot finish leaves the view
	// without an answer, and the supervisor starts a fresh child instead.
	androidWebViewRenderBudget = 90 * time.Second
)

var androidWebViewHosts sync.Map // directory -> struct{}: one serve loop each

// androidWebViewAttach points a launched Android app at a renderer and starts
// answering its requests. dir is the app's own folder, so two apps' pages
// never overwrite each other's frames.
func androidWebViewAttach(env map[string]string, dataDir string) {
	if env == nil || strings.TrimSpace(dataDir) == "" {
		return
	}
	dir := filepath.Join(dataDir, "webview")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logWarn("androidpak", "WebView: cannot create %s: %v", dir, err)
		return
	}
	env["ANDROIDPAK_WEBVIEW_DIR"] = dir
	if _, running := androidWebViewHosts.LoadOrStore(dir, struct{}{}); running {
		return
	}
	go androidWebViewServe(dir)
}

// androidWebViewServe answers requests until the hub exits. It waits for the
// app's first request before starting anything, so an app that never uses a
// WebView costs no renderer process, and then keeps one renderer alive.
func androidWebViewServe(dir string) {
	req := filepath.Join(dir, androidWebViewReqFile)
	for {
		if _, err := os.Stat(req); err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	quick := 0
	for {
		started := time.Now()
		err := androidWebViewWatchChild(dir)
		if time.Since(started) > 20*time.Second {
			quick = 0
		}
		quick++
		if err != nil {
			logWarn("androidpak", "WebView renderer: %v", err)
		}
		if quick > 5 {
			logWarn("androidpak", "WebView: the renderer will not stay up; rendering each request on its own")
			androidWebViewServeOneShot(dir)
			return
		}
		time.Sleep(time.Duration(quick) * 500 * time.Millisecond)
	}
}

// androidWebViewServeOneShot is the fallback when a watching child cannot stay
// up: one child per request. Every page still draws, but each request — a
// scroll included — downloads again.
func androidWebViewServeOneShot(dir string) {
	var last []byte
	for {
		time.Sleep(150 * time.Millisecond)
		data, err := os.ReadFile(filepath.Join(dir, androidWebViewReqFile))
		if err != nil || bytes.Equal(data, last) {
			continue
		}
		last = append(last[:0], data...)
		if err := androidWebViewRenderChild(dir); err != nil {
			logWarn("androidpak", "WebView: %v", err)
		}
	}
}

// androidWebViewWatchChild runs the renderer in its own process so the hub's
// own renderer and text cache are never touched, and keeps it for as long as it
// lives. The child's stdin is a pipe that this side never writes to: when the
// hub exits the pipe closes, the child reads end-of-file and leaves with it, so
// no renderer outlives the hub that asked for it.
func androidWebViewWatchChild(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate JukaHub: %w", err)
	}
	pr, pw := io.Pipe()
	defer pw.Close()
	cmd := hiddenCommandContext(context.Background(), self, "--webview-frame", dir, androidWebViewWatchArg)
	cmd.Stdin = pr
	stderr := &androidWebViewStderr{limit: 4096}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		pr.Close()
		return fmt.Errorf("start the renderer: %w", err)
	}
	err = cmd.Wait()
	pr.Close()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("renderer exited: %s", androidWebViewShort(msg))
	}
	return nil
}

// androidWebViewStderr keeps the start of what a long-lived child writes, so a
// crash has a reason without an unbounded buffer behind a renderer that runs
// for an app's whole session.
type androidWebViewStderr struct {
	b     strings.Builder
	limit int
}

func (w *androidWebViewStderr) Write(p []byte) (int, error) {
	if room := w.limit - w.b.Len(); room > 0 {
		if len(p) > room {
			w.b.Write(p[:room])
		} else {
			w.b.Write(p)
		}
	}
	return len(p), nil
}

func (w *androidWebViewStderr) String() string { return w.b.String() }

// androidWebViewRenderChild runs one renderer process for one request. The
// watching child answers requests itself; this is the fallback path.
func androidWebViewRenderChild(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate JukaHub: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := hiddenCommandContext(ctx, self, "--webview-frame", dir)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("rendering the page took too long")
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("renderer failed: %s", androidWebViewShort(msg))
	}
	return nil
}

func androidWebViewShort(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

// handleWebViewFrameCommand is `JukaHub --webview-frame <dir>`, the renderer
// child itself, with `--watch` keeping it alive for the next request.
func handleWebViewFrameCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--webview-frame" {
		return false, 0
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --webview-frame <request-directory> [--watch]")
		return true, 2
	}
	if len(args) > 2 && args[2] == androidWebViewWatchArg {
		if err := androidWebViewWatch(args[1]); err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: WebView:", err)
			return true, 3
		}
		return true, 0
	}
	if err := androidWebViewRenderRequest(args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: WebView:", err)
		return true, 1
	}
	return true, 0
}

type androidWebViewRequest struct {
	width, height int
	serial        uint64
	scroll        int
	url           string
	inline        bool
	base          string
	// fresh is the runtime saying "ask the server": an explicit reload, a
	// new address or a page the app loaded again. Without it a request for
	// the page already loaded is a scroll, answered from what the renderer
	// holds.
	fresh bool
}

func androidWebViewReadRequest(dir string) (androidWebViewRequest, error) {
	data, err := os.ReadFile(filepath.Join(dir, androidWebViewReqFile))
	if err != nil {
		return androidWebViewRequest{fresh: true}, fmt.Errorf("read request: %w", err)
	}
	return androidWebViewParseRequest(data)
}

// androidWebViewParseRequest reads the request file's bytes. A request with no
// fresh line (an older runtime) is treated as fresh, so a cache is never served
// to something that cannot ask for a reload.
func androidWebViewParseRequest(data []byte) (androidWebViewRequest, error) {
	req := androidWebViewRequest{fresh: true}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if len(lines) < 6 || !strings.HasPrefix(lines[0], androidWebViewVersion) {
		return req, errors.New("the request is not an AndroidRT WebView request")
	}
	size := strings.Fields(lines[1])
	if len(size) != 2 {
		return req, errors.New("the request has no size")
	}
	req.width, _ = strconv.Atoi(size[0])
	req.height, _ = strconv.Atoi(size[1])
	req.serial, _ = strconv.ParseUint(strings.TrimSpace(lines[2]), 10, 64)
	req.scroll, _ = strconv.Atoi(strings.TrimSpace(lines[3]))
	req.url = lines[4]
	req.inline = strings.TrimSpace(lines[5]) == "1"
	if len(lines) > 6 {
		req.base = lines[6]
	}
	if len(lines) > 7 {
		req.fresh = strings.TrimSpace(lines[7]) != "0"
	}
	if req.width < 1 || req.height < 1 {
		return req, errors.New("the request has no size")
	}
	if req.width > androidWebViewMaxSide {
		req.width = androidWebViewMaxSide
	}
	if req.height > androidWebViewMaxSide {
		req.height = androidWebViewMaxSide
	}
	if req.scroll < 0 {
		req.scroll = 0
	}
	return req, nil
}

// androidWebViewRenderRequest renders one request and writes the frame file.
func androidWebViewRenderRequest(dir string) error {
	req, err := androidWebViewReadRequest(dir)
	if err != nil {
		return err
	}
	var cache androidWebViewCache
	return cache.render(dir, req)
}

// androidWebViewWatch answers requests until the hub goes away: its stdin is
// the pipe the host holds, so the hub exiting is what ends this process.
func androidWebViewWatch(dir string) error {
	stop := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		close(stop)
	}()
	return androidWebViewWatchRequests(dir, stop)
}

// androidWebViewWatchRequests is the watching child's loop, stoppable so a
// test can drive it in-process.
func androidWebViewWatchRequests(dir string, stop <-chan struct{}) error {
	var last []byte
	var cache androidWebViewCache
	reqPath := filepath.Join(dir, androidWebViewReqFile)
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		data, err := os.ReadFile(reqPath)
		if err != nil || bytes.Equal(data, last) {
			time.Sleep(androidWebViewPoll)
			continue
		}
		last = append(last[:0], data...)
		req, err := androidWebViewParseRequest(data)
		if err != nil {
			continue
		}
		done := make(chan error, 1)
		go func() {
			done <- cache.render(dir, req)
		}()
		select {
		case err := <-done:
			if err != nil {
				logWarn("androidpak", "WebView: %v", err)
			}
		case <-stop:
			return nil
		case <-time.After(androidWebViewRenderBudget):
			return fmt.Errorf("rendering the page took too long")
		}
	}
}

// androidWebViewCache keeps the page the last request loaded. Its key is the
// address, or the inline markup and its base URL; a request that carries the
// fresh flag always goes to the network and replaces what is held. That is
// what makes a scroll a layout pass over a page already in hand rather than
// another download of it.
type androidWebViewCache struct {
	key  string
	doc  *webDocument
	fail *brwFailure
	code int
	ok   bool
}

func (c *androidWebViewCache) render(dir string, req androidWebViewRequest) error {
	key := androidWebViewKey(dir, req)
	if key == "" || req.fresh || !c.ok || c.key != key {
		doc, fail, code, loadErr := androidWebViewLoad(dir, req)
		if loadErr != nil {
			c.key, c.doc, c.fail, c.code, c.ok = "", nil, nil, 0, false
			return writeAndroidWebViewFrame(dir, req, nil, code, loadErr.Error())
		}
		c.key, c.doc, c.fail, c.code, c.ok = key, doc, fail, code, true
	}
	pixels, title, renderErr := androidWebViewPaint(req, c.doc, c.fail)
	if renderErr != nil {
		return writeAndroidWebViewFrame(dir, req, nil, 2, renderErr.Error())
	}
	// code is 1 for a page the Browser answered with its failure card even
	// though the card itself drew: the runtime says the app's page failed.
	return writeAndroidWebViewFrame(dir, req, pixels, c.code, title)
}

// androidWebViewKey names what a request would render, so the cache can tell a
// scroll of the page it holds from a different page. An empty key is a request
// with nothing to render, which is never cached.
func androidWebViewKey(dir string, req androidWebViewRequest) string {
	if req.inline {
		body, err := os.ReadFile(filepath.Join(dir, androidWebViewHtmlFile))
		if err != nil {
			return ""
		}
		return fmt.Sprintf("inline:%08x:%d:%s", crc32.ChecksumIEEE(body), len(body), req.base)
	}
	if req.url == "" {
		return ""
	}
	return "url:" + req.url
}

// androidWebViewLoad loads the page a request names the way the hub's Browser
// loads one. browseWebPageResult is the Browser's single load path — the
// charset the response declares, the cookie jar a redirect fills, <meta
// refresh>, the browser-identity headers, the linked style sheets and their
// @imports, the ad and tracker filter, a bot check's card and the picture and
// web-font passes — so a page inside an app is the page the Browser would
// show, not a second, plainer reading of the same markup.
//
// A fetch that produced no page comes back as the Browser's own failure card
// (nil document, fail set), which androidWebViewPaint draws with the Browser's
// card painter; the runtime draws the card's sentence as the page title too.
func androidWebViewLoad(dir string, req androidWebViewRequest) (*webDocument, *brwFailure, int, error) {
	if req.inline {
		body, err := os.ReadFile(filepath.Join(dir, androidWebViewHtmlFile))
		if err != nil {
			return nil, nil, 2, errors.New("the inline page could not be read")
		}
		doc := parseWebPage(string(body), "", req.base)
		if doc == nil {
			return nil, nil, 2, errors.New("the inline page could not be parsed")
		}
		fetchWebImages(doc)
		return doc, nil, 0, nil
	}
	if req.url == "" {
		return nil, nil, 1, errors.New("the app asked for a page with no address")
	}
	page := browseWebPageResult(browserNavigation{URL: req.url}, webJSLoadGeneration())
	if page.Fail != nil {
		return nil, page.Fail, 1, nil
	}
	if page.Doc == nil {
		return nil, nil, 1, errors.New("the page has no readable markup")
	}
	return page.Doc, nil, 0, nil
}

// writeAndroidWebViewFrame publishes one frame atomically: the runtime reads
// the header's serial and never sees a half-written picture.
func writeAndroidWebViewFrame(dir string, req androidWebViewRequest, pixels []byte, code int, title string) error {
	title = strings.ReplaceAll(strings.ReplaceAll(title, "\n", " "), "\r", " ")
	if len(title) > 120 {
		title = title[:120]
	}
	body := make([]byte, 0, len(title)+len(pixels))
	body = append(body, []byte(title)...)
	body = append(body, pixels...)
	header := fmt.Sprintf("%s %d %d %d %d %d\n", androidWebViewVersion, req.width, req.height, code, req.serial, len(title))
	tmp := filepath.Join(dir, androidWebViewFrameFile+".tmp")
	if err := os.WriteFile(tmp, append([]byte(header), body...), 0o644); err != nil {
		return fmt.Errorf("write frame: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, androidWebViewFrameFile)); err != nil {
		// Windows cannot rename over an existing file, so drop the previous
		// frame and retry once.
		os.Remove(filepath.Join(dir, androidWebViewFrameFile))
		if err2 := os.Rename(tmp, filepath.Join(dir, androidWebViewFrameFile)); err2 != nil {
			os.Remove(tmp)
			return fmt.Errorf("publish frame: %w", err2)
		}
	}
	return nil
}

// androidWebViewPaint paints the loaded page into ARGB pixels with the
// browser's own painter, on a software renderer the hub's window never sees.
//
// The geometry is the Browser's too: the element spans the view's full width
// and the page is drawn 7px in from each side, because browserPageLayout takes
// the 14px of margins off the element width by itself. Laying the page out on
// an element that was already 14px short made every app's page wrap its text a
// column early and paint into a box narrower than the one it was measured for.
func androidWebViewPaint(req androidWebViewRequest, doc *webDocument, fail *brwFailure) ([]byte, string, error) {
	w, h, scroll := req.width, req.height, req.scroll
	if w < 8 || h < 8 {
		return nil, "", errors.New("the view is too small for a page")
	}
	// A renderer child has no window; SDL's dummy driver gives the software
	// surface the video subsystem it asks for without touching a display.
	if os.Getenv("SDL_VIDEODRIVER") == "" {
		os.Setenv("SDL_VIDEODRIVER", "dummy")
	}
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		return nil, "", fmt.Errorf("SDL video: %v", err)
	}
	// No sdl.Quit() here: in the renderer child the process is about to exit,
	// and a test that calls this in-process must not tear SDL down under the
	// rest of the suite.
	if err := ttf.Init(); err != nil {
		return nil, "", fmt.Errorf("SDL_ttf: %v", err)
	}
	surface, err := sdl.CreateRGBSurface(0, int32(w), int32(h), 32, 0, 0, 0, 0)
	if err != nil {
		return nil, "", fmt.Errorf("create %dx%d surface: %v", w, h, err)
	}
	defer surface.Free()
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		return nil, "", fmt.Errorf("software renderer: %v", err)
	}
	defer renderer.Destroy()

	variable := fmt.Sprintf("android_webview_%d", time.Now().UnixNano())
	config := &Config{}
	element := Element{
		Font:     "body",
		Width:    StringOrInt(strconv.Itoa(w)),
		Height:   StringOrInt(strconv.Itoa(h)),
		Variable: variable,
	}
	renderer.SetDrawColor(255, 255, 255, 255)
	renderer.Clear()
	page := sdl.Rect{X: 7, Y: 0, W: int32(w - 14), H: int32(h)}
	title := ""
	if doc == nil && fail != nil {
		// The Browser's own card, not a blank rectangle: the same wording and
		// the same offline art the hub shows, and the sentence the runtime
		// draws under the header comes from it too.
		brwSetFailure(variable, fail)
		defer brwSetFailure(variable, nil)
		brwDrawPageState(renderer, config, element, page, 0)
		title = fail.text()
	} else {
		setBrowserDocument(variable, doc)
		defer setBrowserDocument(variable, nil)
		layout := browserPageLayout(config, element)
		if layout == nil {
			return nil, "", errors.New("the page laid out nothing")
		}
		drawWebDocument(renderer, config, doc, layout, page, scroll)
		title = doc.Title
		if title == "" {
			title = doc.URL
		}
	}
	renderer.Present()

	conv, err := surface.ConvertFormat(sdl.PIXELFORMAT_ARGB8888, 0)
	if err != nil || conv == nil {
		return nil, "", fmt.Errorf("convert the frame: %v", err)
	}
	defer conv.Free()
	cw, ch, pitch := int(conv.W), int(conv.H), int(conv.Pitch)
	if cw <= 0 || ch <= 0 || pitch < cw*4 {
		return nil, "", fmt.Errorf("invalid frame %dx%d pitch=%d", cw, ch, pitch)
	}
	src := conv.Pixels()
	out := make([]byte, cw*ch*4)
	for y := 0; y < ch; y++ {
		copy(out[y*cw*4:(y+1)*cw*4], src[y*pitch:y*pitch+cw*4])
	}
	return out, title, nil
}
