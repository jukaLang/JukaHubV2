package main

// jland_shotshare_test.go — a screenshot taken in JukaLand is saved as
// usual and shared to the community chat (and on to Discord); a screenshot
// anywhere else is only saved.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testShotPNG writes a small real PNG into dir and returns its path and size.
func testShotPNG(t *testing.T, dir, name string) (string, int64) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{R: 80, G: 160, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write test PNG: %v", err)
	}
	return path, int64(buf.Len())
}

func TestJlandShotScene(t *testing.T) {
	cases := []struct {
		name   string
		scene  string
		inGame bool
		want   bool
	}{
		{"the JukaLand screen", "JukaLand", false, true},
		{"the game in the browser page", "Browser", true, true},
		{"the browser without the game", "Browser", false, false},
		{"any other screen", "Home", false, false},
		{"no screen", "", false, false},
	}
	for _, tc := range cases {
		if got := jlandShotScene(tc.scene, tc.inGame); got != tc.want {
			t.Errorf("%s: jlandShotScene(%q, %v) = %v, want %v", tc.name, tc.scene, tc.inGame, got, tc.want)
		}
	}
}

// The share lands in the community tab as this device's own queued message
// carrying the saved file, and a reply the composer is holding is not spent
// on it.
func TestJlandShareScreenshotPostsToCommunity(t *testing.T) {
	resetJlandChatForTest(t)
	path, size := testShotPNG(t, t.TempDir(), "screenshot_2026-12-16_10-00-00.png")

	quote := &ChatQuote{Author: "Ada", Text: "nice build"}
	chatReplyTo = quote
	t.Cleanup(func() { chatReplyTo = nil })

	id := jlandShareScreenshot(path, size)
	if id == "" {
		t.Fatal("the screenshot was not queued for the community chat")
	}
	if chatReplyTo != quote {
		t.Fatal("the composer's pending reply was spent on the screenshot share")
	}
	msg, ok := chatFindMessage(chatTabCommunity, id)
	if !ok {
		t.Fatalf("the shared screenshot is not in the community tab: %+v", chatTabMessages(chatTabCommunity))
	}
	if !msg.Own || !msg.Pending || msg.Error != "" || msg.Quote != nil {
		t.Fatalf("the shared message is %+v, want this device's own queued message with no quote", msg)
	}
	if msg.Text != jlandScreenshotCaption {
		t.Fatalf("the shared message says %q, want %q", msg.Text, jlandScreenshotCaption)
	}
	if len(msg.Files) != 1 {
		t.Fatalf("the shared message carries %d files, want the screenshot", len(msg.Files))
	}
	f := msg.Files[0]
	if f.Path != path || f.Name != filepath.Base(path) || f.Size != size || f.Type != "image/png" {
		t.Fatalf("the shared file is %+v, want %s (%d bytes, image/png)", f, path, size)
	}
	if !chatPathTrusted(path) {
		t.Fatal("the saved screenshot was not trusted for drawing in the chat")
	}
}

// What cannot go up is not queued at all (the file stays saved on disk).
func TestJlandShareScreenshotSkipsWhatCannotGo(t *testing.T) {
	resetJlandChatForTest(t)
	path, _ := testShotPNG(t, t.TempDir(), "screenshot_skip.png")
	for name, got := range map[string]string{
		"no path":    jlandShareScreenshot("", 10),
		"empty file": jlandShareScreenshot(path, 0),
		"too big":    jlandShareScreenshot(path, chatUploadLimit()+1),
		"blank path": jlandShareScreenshot("  ", 10),
	} {
		if got != "" {
			t.Errorf("%s: shared as message %q, want nothing queued", name, got)
		}
	}
	if msgs := chatTabMessages(chatTabCommunity); len(msgs) != 0 {
		t.Fatalf("skipped screenshots still posted: %+v", msgs)
	}
}

// The queued share goes up to the channel as one multipart message: the
// caption as payload_json and the PNG itself as the file.
func TestJlandShareScreenshotUploadsToDiscord(t *testing.T) {
	resetJlandChatForTest(t)
	const attachURL = "https://cdn.invalid/screenshot.png"
	mock := newMockDiscord(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"id":%q,"channel_id":%q,"attachments":[{"id":"1","filename":"screenshot_upload.png","url":%q,"size":10}]}`,
			testDiscordSnowflake, testDiscordChannel, attachURL)
	})
	mock.pointAt(t)
	publishTestDiscordSession(t)

	path, size := testShotPNG(t, t.TempDir(), "screenshot_upload.png")
	id := jlandShareScreenshot(path, size)
	if id == "" {
		t.Fatal("the screenshot was not queued")
	}

	// One pass of the sender loop starts the upload on its own goroutine;
	// wait for it to land.
	syncStepWithin(t, 5*time.Second)
	deadline := time.Now().Add(10 * time.Second)
	var msg ChatMessage
	for {
		msgs := chatTabMessages(chatTabCommunity)
		if len(msgs) == 1 {
			msg = msgs[0]
		}
		if len(msgs) == 1 && !msg.Pending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the upload never landed: %+v (requests: %v)", msgs, mock.requests())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if msg.Error != "" || msg.ID != testDiscordSnowflake {
		t.Fatalf("the shared message is %+v, want Discord's id %s delivered", msg, testDiscordSnowflake)
	}
	if len(msg.Files) != 1 || msg.Files[0].URL != attachURL {
		t.Fatalf("the shared file did not take Discord's link: %+v", msg.Files)
	}

	reqs := mock.requests()
	if len(reqs) != 1 {
		t.Fatalf("the channel got %d requests, want the one upload: %v", len(reqs), reqs)
	}
	req := reqs[0]
	if req.Method != http.MethodPost || req.Path != "/channels/"+testDiscordChannel+"/messages" {
		t.Fatalf("the channel got %s %s, want the message post", req.Method, req.Path)
	}
	mediaType, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("the upload is %q (%v), want multipart/form-data", req.Header.Get("Content-Type"), err)
	}
	form, err := multipart.NewReader(bytes.NewReader(req.Body), params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatalf("read the upload form: %v", err)
	}
	payload := form.Value["payload_json"]
	if len(payload) != 1 || !strings.Contains(payload[0], jlandScreenshotCaption) {
		t.Fatalf("the upload's payload_json is %v, want the caption %q", payload, jlandScreenshotCaption)
	}
	sent := form.File["files[0]"]
	if len(sent) != 1 || sent[0].Filename != "screenshot_upload.png" {
		t.Fatalf("the upload's files[0] is %+v, want screenshot_upload.png", sent)
	}
	rc, err := sent[0].Open()
	if err != nil {
		t.Fatalf("open the uploaded file: %v", err)
	}
	got, _ := os.ReadFile(path)
	up, _ := readAllClose(rc)
	if !bytes.Equal(up, got) {
		t.Fatalf("the uploaded bytes are %d, want the saved PNG's %d", len(up), len(got))
	}
}

func readAllClose(rc multipart.File) ([]byte, error) {
	defer rc.Close()
	var buf bytes.Buffer
	_, err := buf.ReadFrom(rc)
	return buf.Bytes(), err
}

// A screenshot taken on the JukaLand screen is saved where screenshots
// always go and queued for the chat; the same shot on another screen is
// only saved.
func TestCaptureScreenshotInJlandSharesToChat(t *testing.T) {
	resetJlandChatForTest(t)
	dir := t.TempDir()
	t.Setenv("JUKAHUB_SCREENSHOT_DIR", dir)

	oldConfig, oldScene, oldLast := appConfig, currentSceneIndex, lastScreenshotTime
	oldGame := brwGame.active
	t.Cleanup(func() {
		appConfig, currentSceneIndex, lastScreenshotTime = oldConfig, oldScene, oldLast
		brwGame.active = oldGame
		chatMainQueue.mu.Lock()
		chatMainQueue.fns = nil
		chatMainQueue.mu.Unlock()
		chatReplyTo = nil
	})
	brwGame.active = false
	appConfig = &Config{Scenes: []SceneConfig{{Name: "JukaLand"}}}
	currentSceneIndex = 0

	surface := newCursorTestSurface(t, 64, 48)
	_ = surface.renderer.SetDrawColor(40, 120, 200, 255)
	_ = surface.renderer.Clear()
	surface.renderer.Present()

	capture := func(scene string) string {
		seen := map[string]bool{}
		if existing, _ := filepath.Glob(filepath.Join(dir, "screenshot_*.png")); existing != nil {
			for _, m := range existing {
				seen[m] = true
			}
		}
		appConfig.Scenes[0].Name = scene
		lastScreenshotTime = time.Time{}
		captureScreenshot(surface.renderer)
		// The encode and write run on a goroutine; wait for this shot's
		// PNG (a file that was not already there, so the second capture
		// does not mistake the first shot's file for its own).
		deadline := time.Now().Add(10 * time.Second)
		for {
			chatFilesTick(appConfig) // runs the share the goroutine handed over
			matches, _ := filepath.Glob(filepath.Join(dir, "screenshot_*.png"))
			for _, m := range matches {
				if seen[m] {
					continue
				}
				if st, err := os.Stat(m); err == nil && st.Size() > 0 {
					return m
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("the screenshot taken on %s was never saved in %s", scene, dir)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	// In JukaLand: saved like always, and shared.
	path := capture("JukaLand")
	if filepath.Dir(path) != dir || !strings.HasPrefix(filepath.Base(path), "screenshot_") {
		t.Fatalf("the JukaLand screenshot is %s, want screenshot_<time>.png in %s", path, dir)
	}
	found := false
	for _, msg := range chatTabMessages(chatTabCommunity) {
		if msg.Text != jlandScreenshotCaption || len(msg.Files) != 1 {
			continue
		}
		if msg.Files[0].Path == path {
			found = true
		}
	}
	if !found {
		t.Fatalf("no community message carries the saved JukaLand screenshot %s: %+v", path, chatTabMessages(chatTabCommunity))
	}

	// Elsewhere: saved, not shared.
	before := len(chatTabMessages(chatTabCommunity))
	other := capture("Home")
	if other == path {
		t.Fatalf("the Home screenshot is %s again, want a second saved file", other)
	}
	if got := len(chatTabMessages(chatTabCommunity)); got != before {
		t.Fatalf("a screenshot outside JukaLand posted to the chat: %d messages, want %d", got, before)
	}
}
