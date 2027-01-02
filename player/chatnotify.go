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
//   - Inside a game with "Chat messages in game" on (the default), the message
//     goes to the game's own screen as it arrives, even when "Notifications
//     while playing" is not "Over the game": the launch hook is there either
//     way (ingamehud.go). Settings → General and the in-game menu
//     (Select + L2) both have the switch.
//   - It stays quiet when the user is reading the community chat right now,
//     while the screen is asleep (the screensaver shows the message and sounds
//     its note), and in screenshot mode (other people's names and words). While
//     a full-screen video plays, the video path decides (videonotif.go).

import (
	"strings"
	"sync/atomic"
)

// chatNotifyMaxRunes caps the message text in a notification line.
const chatNotifyMaxRunes = 140

// chatNotifyInGameKey is the Custom setting behind "Chat messages in game": a
// new Chat message is drawn over the running game (ingamehud.go). On unless
// stored false; Settings → General and the in-game menu (Select + L2) turn it
// off and on.
const chatNotifyInGameKey = "chatNotifyInGame"

// gmChatNotify is the in-game menu's Chat messages row, numbered past
// gamemenu.go's own rows (100–145 are taken by other files).
const gmChatNotify gmItem = 150

// chatNotifyInGame is the live value for the goroutines that raise toasts.
// notifPrefsBind (notifications_actions.go) refreshes it once a second, and
// chatNotifyInGameSet applies it at once.
var chatNotifyInGame atomic.Bool

func init() { chatNotifyInGame.Store(true) }

// chatNotifyInGameEnabled reads the setting: on unless stored false.
func chatNotifyInGameEnabled(c *Config) bool {
	if c == nil {
		return true
	}
	return customBool(c.Variables.Custom, chatNotifyInGameKey, true)
}

// chatNotifyInGameSet stores the switch from Settings or the in-game menu,
// applies it at once and saves the config (setStoreBool saves through
// syncVariableOverrides).
func chatNotifyInGameSet(c *Config, on bool) {
	chatNotifyInGame.Store(on)
	if c == nil {
		return
	}
	setStoreBool(c, chatNotifyInGameKey, on)
}

// chatNotifyInGameRow is Settings → General → Chat messages in game, beside
// Notifications while playing (setplan.go).
func chatNotifyInGameRow() setRow {
	return setRow{
		ID: chatNotifyInGameKey, Label: "Chat messages in game", Kind: setKindToggle,
		Detail: func(c *Config) string {
			if notifWhilePlayingMode() == notifPlayBell {
				return "Held by Notifications while playing: Only in the bell"
			}
			if chatNotifyInGameEnabled(c) {
				return "A new Chat message is drawn over RetroArch, PPSSPP and Remote Play as it arrives"
			}
			return "Off: Chat messages wait in the bell while a game runs"
		},
		Visible: func(*Config) bool { return gameAssistSupported() },
		Get:     chatNotifyInGameEnabled,
		Set: func(c *Config, on bool) {
			chatNotifyInGameSet(c, on)
			setToast("Chat messages in game: " + setOnOff(on))
		},
	}
}

// gmChatNotifyLabel is the in-game menu row's title and line. bell is
// "Notifications while playing: Only in the bell", which holds every card.
func gmChatNotifyLabel(on, bell bool) (string, string) {
	const label = "Chat messages in game"
	if bell {
		return label, "Off: Notifications while playing is Only in the bell"
	}
	if on {
		return label, "On · over RetroArch, PPSSPP and Remote Play · A turns off"
	}
	return label, "Off · A turns on"
}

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
	// Under a game the toast also goes to the game's own screen when "Chat
	// messages in game" is on (showToastChatPrimitive, ingamehud.go).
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
