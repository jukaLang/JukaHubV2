package main

// jland_shotshare.go — a screenshot taken in JukaLand is shared, too.
//
// Taking a screenshot while JukaLand is on screen (the JukaLand screen, or
// the game running inside the browser's offline page) saves the PNG exactly
// as every other JukaHub screenshot does (screenshot.go: the screenshots
// folder beside the app, the flash and the preview card) — and then posts
// that same file to the community chat, so it reaches the Discord channel
// through the same queue a message typed in Chat uses (postChatMessageFiles,
// chatupload.go). Offline it simply waits in the Chat tab as pending, and
// goes out when the connection is back. A screenshot taken anywhere else is
// only saved, as it always was, and a capture made in screenshot mode
// (--screenshot-mode, for README pictures) never reaches captureScreenshot
// at all (shotSaveManual), so nothing is shared from there either.

import (
	"path/filepath"
	"strings"
)

// jlandScreenshotCaption is the text a shared screenshot is sent with. On
// Discord it reads as "<sender>: JukaLand screenshot" (chatUploadContent).
const jlandScreenshotCaption = "JukaLand screenshot"

// jlandShotScene reports whether a screenshot taken on scene name, with the
// browser's embedded game running or not, was taken in JukaLand: the
// JukaLand screen itself, or the game in the browser's offline page
// (brwGameActive), where screenshots are taken the same way.
func jlandShotScene(name string, inBrowserGame bool) bool {
	return name == "JukaLand" || inBrowserGame
}

// jlandScreenshotOnScreen reports whether the screen now showing is
// JukaLand. Main thread (captureScreenshot's caller is the frame loop, or
// the F12 handler it runs): it reads the current scene.
func jlandScreenshotOnScreen() bool {
	return jlandShotScene(tbxCurrentScene(appConfig), brwGameActive())
}

// jlandShareScreenshot posts the saved PNG at path to the community chat,
// with its file going up to the Discord channel behind it. It returns the
// queued message's id ("" when nothing was posted: no file, an empty one,
// or one Discord would refuse for its size — the saved screenshot itself
// stays where captureScreenshot put it either way). Main thread: it goes
// through postChatMessageFiles, which takes the composer's pending reply
// quote for a local sender, so a quote the user picked in Chat is put back
// afterwards and is not spent on the screenshot. The saving goroutine hands
// the work over with chatOnMain (chatfiles.go) for exactly this.
func jlandShareScreenshot(path string, size int64) string {
	path = strings.TrimSpace(path)
	if path == "" || size <= 0 {
		return ""
	}
	if size > chatUploadLimit() {
		logWarn("screenshot", "not sharing %s to the community chat: %s is too big for Discord", filepath.Base(path), chatSizeLabel(size))
		return ""
	}
	chatTrustPath(path)
	reply := chatReplyTo
	chatReplyTo = nil
	id := postChatMessageFiles(chatDisplayName(), jlandScreenshotCaption, []ChatFile{{
		Name: filepath.Base(path),
		Size: size,
		Type: "image/png",
		Path: path,
	}}, true)
	chatReplyTo = reply
	if id != "" {
		logInfo("screenshot", "shared the JukaLand screenshot %s to the community chat", filepath.Base(path))
	}
	return id
}
