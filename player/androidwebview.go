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
// The raster is made in a short-lived child process (`JukaHub
// --webview-frame <dir>`). That is deliberate: SDL textures belong to the
// renderer that made them and the text cache is process-global, so painting
// another window's page on this process's renderer would break both. The
// child starts SDL with the dummy video driver, paints the page into a
// software surface and exits, leaving the hub's window untouched.
//
// Nothing here is a stub: a page that could not be fetched comes back as code
// 1 with the reason in the title, which the runtime draws instead of a blank
// rectangle.

import (
	"context"
	"errors"
	"fmt"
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

// androidWebViewServe answers requests until the hub exits: the runtime writes
// a request when it loads a page, scrolls or reloads, and this renders it.
func androidWebViewServe(dir string) {
	last := ""
	for {
		time.Sleep(150 * time.Millisecond)
		req := filepath.Join(dir, androidWebViewReqFile)
		info, err := os.Stat(req)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("%d/%d", info.ModTime().UnixNano(), info.Size())
		if key == last {
			continue
		}
		last = key
		if err := androidWebViewRenderChild(dir); err != nil {
			logWarn("androidpak", "WebView: %v", err)
		}
	}
}

// androidWebViewRenderChild runs the renderer in its own process so the hub's
// own renderer and text cache are never touched.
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
// child itself.
func handleWebViewFrameCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--webview-frame" {
		return false, 0
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --webview-frame <request-directory>")
		return true, 2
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
}

func androidWebViewReadRequest(dir string) (androidWebViewRequest, error) {
	var req androidWebViewRequest
	data, err := os.ReadFile(filepath.Join(dir, androidWebViewReqFile))
	if err != nil {
		return req, fmt.Errorf("read request: %w", err)
	}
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
	html, base := "", req.base
	if req.inline {
		body, readErr := os.ReadFile(filepath.Join(dir, androidWebViewHtmlFile))
		if readErr != nil {
			return writeAndroidWebViewFrame(dir, req, nil, 2, "the inline page could not be read")
		}
		html = string(body)
	} else {
		if req.url == "" {
			return writeAndroidWebViewFrame(dir, req, nil, 1, "the app asked for a page with no address")
		}
		page, fetchErr := androidWebViewFetch(req.url)
		if fetchErr != nil {
			return writeAndroidWebViewFrame(dir, req, nil, 1, fetchErr.Error())
		}
		html, base = page, req.url
	}
	pixels, title, renderErr := androidWebViewRaster(html, base, req.width, req.height, req.scroll)
	if renderErr != nil {
		return writeAndroidWebViewFrame(dir, req, nil, 2, renderErr.Error())
	}
	return writeAndroidWebViewFrame(dir, req, pixels, 0, title)
}

// androidWebViewFetch reads a page the way the Browser reads one, so a page
// that works in JukaHub's reader works in an app's WebView too.
func androidWebViewFetch(address string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := browserHTTPClient(30 * time.Second)
	doc, err := fetchTextBrowserDocument(ctx, client, address)
	if err != nil {
		var fetchErr *brwFetchError
		if errors.As(err, &fetchErr) {
			return "", fmt.Errorf("%s", fetchErr.fail.text())
		}
		return "", fmt.Errorf("%s", androidWebViewShort(err.Error()))
	}
	return string(doc.Body), nil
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
		os.Remove(tmp)
		return fmt.Errorf("publish frame: %w", err)
	}
	return nil
}

// androidWebViewRaster paints the page into ARGB pixels with the browser's own
// painter, on a software renderer the hub's window never sees.
func androidWebViewRaster(html, baseURL string, w, h, scroll int) ([]byte, string, error) {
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

	doc := parseWebPage(html, "", baseURL)
	if doc == nil {
		return nil, "", errors.New("the page could not be parsed")
	}
	fetchWebImages(doc)
	variable := fmt.Sprintf("android_webview_%d", time.Now().UnixNano())
	config := &Config{}
	element := Element{
		Font:     "body",
		Width:    StringOrInt(strconv.Itoa(w - 14)),
		Height:   StringOrInt(strconv.Itoa(h)),
		Variable: variable,
	}
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	layout := browserPageLayout(config, element)
	if layout == nil {
		return nil, "", errors.New("the page laid out nothing")
	}
	renderer.SetDrawColor(255, 255, 255, 255)
	renderer.Clear()
	drawWebDocument(renderer, config, doc, layout,
		sdl.Rect{X: 7, Y: 0, W: int32(w - 14), H: int32(h)}, scroll)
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
	title := doc.Title
	if title == "" {
		title = doc.URL
	}
	return out, title, nil
}
