package main

// cast_watch.go — watching someone else's Screen Share on this handheld.
//
// Screen Share (companion_cast.go) sends the handheld's picture to any browser
// on the network. This is the other direction: a screen share link from another
// handheld is opened here, and its pictures are shown full screen until B.
//
// The link is the share link itself, http://<ip>:<port>/watch?c=<token> on the
// local network or https://<name>.ts.net/watch?c=<token> through a Tailscale
// Funnel. The token in it is all a viewer needs, so the link is not changed and
// no second kind of address is invented. Pictures are taken one by one from the
// same /frame.jpg the share serves to browsers that cannot keep an MJPEG stream
// open: one request at a time, at a modest pace, so watching costs the other
// handheld no more than one browser tab already does.
//
// This is not Discord. A Discord screenshare lives inside a Discord voice
// channel and never leaves Discord's own servers, so no other program can join
// it. A JukaHub share is a plain web link on the local network, which is what
// makes this possible.

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// castWatchEvery is how often a picture is asked for: about six a second,
	// which is enough to follow a game's motion and leaves the sharing
	// handheld its own bandwidth.
	castWatchEvery = 160 * time.Millisecond
	// castWatchTimeout bounds one request, so a share that goes away says so
	// instead of holding the card on an old picture.
	castWatchTimeout = 6 * time.Second
	// castWatchMaxBytes bounds one picture. A 1280×720 JPEG is far below it;
	// anything bigger is not a share frame.
	castWatchMaxBytes = 8 << 20
	// castWatchStale is how long a picture may be old before the card says the
	// share stopped answering.
	castWatchStale = 4 * time.Second
)

// castWatchState is the viewer's lifetime: one at a time, started from the
// Screen Share panel and ended by B, the share's own link going away, or an
// error.
var castWatch struct {
	mu      sync.Mutex
	open    bool
	link    string
	base    string
	token   string
	frame   image.Image
	frames  int
	got     time.Time
	errText string
	stop    chan struct{}
	done    chan struct{}
}

// castWatchParseLink splits a share link into the address its frames come from
// and the token they need. A link without a scheme is read as http, which is
// what a share on a local network uses. A local share always names its port; a
// public one is https on 443, where the address alone says where to go.
func castWatchParseLink(link string) (base, token string, err error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return "", "", errors.New("no link")
	}
	if !strings.Contains(link, "://") {
		link = "http://" + link
	}
	u, err := url.Parse(link)
	if err != nil {
		return "", "", errors.New("that is not a link")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", "", errors.New("the link must start with http://")
	}
	if u.Host == "" {
		return "", "", errors.New("the link has no address")
	}
	if _, _, splitErr := net.SplitHostPort(u.Host); splitErr != nil && u.Scheme != "https" {
		// The public link is https://<name>/watch?c=… with no port to name;
		// a local one is http://<address>:<port>/watch?c=…
		return "", "", errors.New("the link needs its port, as the share shows it")
	}
	token = u.Query().Get("c")
	if token == "" {
		return "", "", errors.New("the link has no share code (the c= part)")
	}
	return u.Scheme + "://" + u.Host, token, nil
}

// castWatchIsShareLink reports whether a link is a Screen Share link this
// build can watch: the /watch?c=<token> address a share hands out, either on
// the local network with its port or on a public https address. The browser
// checks it before loading a page, so a share link is watched full screen and
// never opened as an MJPEG page the browser cannot play. It uses the viewer's
// own parser, so the chat never offers Watch for a link the viewer would refuse
// (a local link without its port).
func castWatchIsShareLink(link string) bool {
	link = strings.TrimSpace(link)
	if link == "" {
		return false
	}
	raw := link
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	if (u.Scheme != "http" && u.Scheme != "https") ||
		(u.Path != "/watch" && !strings.HasSuffix(u.Path, "/watch")) || u.Query().Get("c") == "" {
		return false
	}
	_, _, err = castWatchParseLink(link)
	return err == nil
}

// castWatchFrameURL is the address of one picture from a share.
func castWatchFrameURL(base, token string, seq int) string {
	return base + "/frame.jpg?c=" + url.QueryEscape(token) + "&t=" + strconv.Itoa(seq)
}

// castWatchStart opens the viewer on a share link. It returns at once; the
// first picture, or the reason there is none, arrives on the card.
func castWatchStart(link string) error {
	base, token, err := castWatchParseLink(link)
	if err != nil {
		return err
	}
	castWatchStop()
	stop, done := make(chan struct{}), make(chan struct{})
	castWatch.mu.Lock()
	castWatch.open, castWatch.link, castWatch.base, castWatch.token = true, strings.TrimSpace(link), base, token
	castWatch.frame, castWatch.frames, castWatch.got, castWatch.errText = nil, 0, time.Time{}, ""
	castWatch.stop, castWatch.done = stop, done
	castWatch.mu.Unlock()
	// The panel and the card are the same screen: the viewer replaces it.
	castPanel.open = false
	go castWatchLoop(base, token, stop, done)
	return nil
}

// castWatchStop closes the viewer and waits a moment for its request to end.
// Calling it when nothing is open is safe.
func castWatchStop() {
	castWatch.mu.Lock()
	open := castWatch.open
	stop, done := castWatch.stop, castWatch.done
	castWatch.open = false
	castWatch.frame, castWatch.errText = nil, ""
	castWatch.stop, castWatch.done = nil, nil
	castWatch.mu.Unlock()
	if !open || stop == nil {
		return
	}
	close(stop)
	if done != nil {
		select {
		case <-done:
		case <-time.After(castWatchTimeout):
		}
	}
}

// castWatchSnapshot is what the card draws: whether it is open, the newest
// picture, and why there is none.
func castWatchSnapshot() (open bool, frame image.Image, errText string, age time.Duration) {
	castWatch.mu.Lock()
	defer castWatch.mu.Unlock()
	age = time.Duration(0)
	if !castWatch.got.IsZero() {
		age = time.Since(castWatch.got)
	}
	return castWatch.open, castWatch.frame, castWatch.errText, age
}

// castWatchSetError records why the card has no picture, keeping the last one
// on screen when there is one.
func castWatchSetError(text string) {
	castWatch.mu.Lock()
	if castWatch.open && castWatch.errText == "" {
		castWatch.errText = text
	}
	castWatch.mu.Unlock()
}

// castWatchLoop asks the share for pictures until stop closes. One request at a
// time, one picture decoded per request, and the previous picture stays up
// while a request is in flight.
func castWatchLoop(base, token string, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	client := &http.Client{Timeout: castWatchTimeout}
	seq := 0
	failures := 0
	for {
		select {
		case <-stop:
			return
		default:
		}
		seq++
		img, err := castWatchFrame(client, castWatchFrameURL(base, token, seq))
		if err != nil {
			failures++
			if failures >= 3 {
				castWatchSetError(err.Error())
			}
		} else {
			failures = 0
			castWatch.mu.Lock()
			if castWatch.open && castWatch.base == base && castWatch.token == token {
				castWatch.frame, castWatch.frames, castWatch.got = img, castWatch.frames+1, time.Now()
				castWatch.errText = ""
			}
			castWatch.mu.Unlock()
		}
		// A share that refuses every request is not polled flat out.
		wait := castWatchEvery
		if failures > 0 {
			wait = time.Second
		}
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
	}
}

// castWatchFrame fetches and decodes one picture from a share. The reply is
// read whole (bounded) before it is decoded, so a share that stops mid-frame
// leaves the last good picture in place.
func castWatchFrame(client *http.Client, address string) (image.Image, error) {
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("the share link is not usable")
	}
	req.Header.Set("Cache-Control", "no-store")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("the share is not answering: check that it is on and reachable from here")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("the share turned this link away: ask for a fresh link")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("the share answered with an error (" + resp.Status + ")")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, castWatchMaxBytes+1))
	if err != nil {
		return nil, errors.New("the picture stopped arriving")
	}
	if len(data) == 0 || len(data) > castWatchMaxBytes {
		return nil, errors.New("the share sent no picture")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		// A share may answer PNG instead of JPEG; try that once.
		if p, perr := png.Decode(bytes.NewReader(data)); perr == nil {
			return p, nil
		}
		return nil, errors.New("the share sent a picture this build cannot read")
	}
	return img, nil
}

// castWatchHandleKey closes the viewer on B, Escape or Backspace. It is called
// before the scene's own handler, like the cast receiver's.
func castWatchHandleKey(e *sdl.KeyboardEvent, config *Config) bool {
	open, _, _, _ := castWatchSnapshot()
	if !open || e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		castWatchStop()
	}
	return true
}

// castWatchController closes the viewer on B, Back, or Start.
func castWatchController(e *sdl.ControllerButtonEvent, config *Config) bool {
	open, _, _, _ := castWatchSnapshot()
	if !open || e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		castWatchStop()
	}
	return true
}

// renderCastWatch draws the newest picture fit to the screen, or the reason
// there is none, with nothing else on top: the share fills the panel.
func renderCastWatch(renderer *sdl.Renderer, config *Config) {
	if renderer == nil {
		return
	}
	open, frame, errText, age := castWatchSnapshot()
	if !open {
		return
	}
	_ = renderer.SetDrawColor(0, 0, 0, 255)
	_ = renderer.Clear()
	font, _ := getCachedFont(config, "small")
	if frame != nil {
		bounds := frame.Bounds()
		nrgba := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		draw.Draw(nrgba, nrgba.Bounds(), frame, bounds.Min, draw.Src)
		tex := imgvTexture(renderer, nrgba)
		if tex != nil {
			w, h := imgvFitInside(bounds.Dx(), bounds.Dy(), int(screenWidth), int(screenHeight))
			dst := sdl.Rect{X: (screenWidth - int32(w)) / 2, Y: (screenHeight - int32(h)) / 2, W: int32(w), H: int32(h)}
			_ = renderer.Copy(tex, nil, &dst)
			tex.Destroy()
		}
		if font != nil && age > castWatchStale {
			renderText(renderer, config, font, "Reconnecting…", ColorTextTertiary(), 16, screenHeight-28)
		}
		if font != nil {
			w, _, _ := measureUIText(font, "B to close")
			renderText(renderer, config, font, "B to close", ColorTextTertiary(), screenWidth-int32(w)-16, screenHeight-28)
		}
		return
	}
	lines := []string{"Screen Share", "Connecting to the share…"}
	if errText != "" {
		lines = []string{"Screen Share", errText, "B closes this card."}
	}
	if font != nil {
		for i, line := range lines {
			w, _, _ := measureUIText(font, line)
			renderText(renderer, config, font, line, ColorTextSecondary(),
				(screenWidth-int32(w))/2, screenHeight/2-40+int32(i)*int32(font.Height()+10))
		}
	}
}

// castWatchReset clears the viewer, for tests and for the companion stopping.
func castWatchReset() {
	castWatchStop()
	castWatch.mu.Lock()
	castWatch.link, castWatch.base, castWatch.token, castWatch.frames = "", "", "", 0
	castWatch.mu.Unlock()
}
