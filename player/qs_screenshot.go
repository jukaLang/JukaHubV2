package main

// qs_screenshot.go — the Screenshot button in Quick Settings.
//
// A handheld held by its controller has no F12, and the Start menu's
// Screenshot sits a menu away. This button takes the shot in one press: the
// panel closes first so the saved frame is the screen that was under it, and
// the frame loop captures the next frame (screenshot.go). The saved card
// (shotpreview.go) is the confirmation. Main/render thread only.

// qsLinkScreenshot is the Quick Settings button that takes a screenshot
// (quicksettings.go qsOpenLink), numbered past that file's own link actions,
// the Stopwatch's 100 and Controller Mode's 101 so a new one there cannot
// collide.
const qsLinkScreenshot qsLinkAction = 102

// qsScreenshotTake closes the panel and asks the frame loop for a capture on
// the next frame, so the picture is the screen itself and not the panel over
// it.
func qsScreenshotTake() {
	qs.open = false
	PlayActivateSound()
	requestScreenshot()
}
