package main

// chatnotify.go — a new community chat message tells the user.
//
// Before, an incoming message only raised the tab's unread count and a note on
// the idle screensaver: someone in a game, on another screen or on the desktop
// saw nothing until they opened Chat. Now every new message from someone else
// goes through chatNotifyIncoming:
//
//   - It is filed in the notification centre (bell) under "Chat", unread, with
//     an "Open" action that goes to Chat (notifications_actions.go).
//   - It is shown as a toast. Inside a game, the usual while-playing rule
//     applies (showToastFeedbackMode): "Over the game" sends it to the in-game
//     indicator, and either way the "While you were playing" return line counts
//     it as a chat message (whileaway.go).
//   - It stays quiet when the user is reading the community chat right now,
//     while the screen is asleep (the screensaver shows the message and sounds
//     its note), and in screenshot mode (other people's names and words). While
//     a full-screen video plays, the video path decides (videonotif.go).

import "strings"

// chatNotifyMaxRunes caps the message text in a notification line.
const chatNotifyMaxRunes = 140

// chatNotifyLine is the one-line notification text for a message:
// "Sender: text", with the text cut to chatNotifyMaxRunes runes.
func chatNotifyLine(sender, text string) string {
	text = ellipsizeRunes(strings.Join(strings.Fields(text), " "), chatNotifyMaxRunes)
	if text == "" {
		return ""
	}
	if sender = strings.TrimSpace(sender); sender == "" {
		return text
	}
	return sender + ": " + text
}

// chatNotifyIncoming notifies the user of a new community message from someone
// else. Safe to call from the Discord goroutine.
func chatNotifyIncoming(sender, text string) {
	line := chatNotifyLine(sender, text)
	if line == "" || shotModeOn() {
		return
	}
	if screensaverAsleep() {
		return
	}
	if chatLiveTab.Load() == int32(chatTabCommunity) {
		// The user is looking at the community chat, at its newest message:
		// the message shows there and the tab marks it seen.
		return
	}
	// During a full-screen video the video path raises the chat toast itself
	// when the setting allows it, and keeps it in the bell otherwise. In
	// JukaLand the chat shows in the corner box, so no toast is raised.
	toast := !videoNotifWatching() && !chatNotifyInJukaLand()
	notifPost(notifSpec{
		Message:  line,
		Priority: notifInfo,
		Source:   notifSrcChat,
		Action:   notifAction{Label: "Open", Kind: notifActChat},
		Toast:    toast,
	})
}

// chatNotifyInJukaLand reports whether the user is on the JukaLand scene, where
// chat is shown in the corner box and a toast would only get in the way.
func chatNotifyInJukaLand() bool {
	if appConfig == nil || currentSceneIndex < 0 || currentSceneIndex >= len(appConfig.Scenes) {
		return false
	}
	return appConfig.Scenes[currentSceneIndex].Name == "JukaLand"
}
