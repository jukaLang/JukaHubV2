package main

// chatcast.go — Screen Share in the community chat.
//
// The Share chip in the chat's header starts JukaHub's own Screen Share and
// posts its watch link in the conversation. A message with such a link gets a
// Watch action and a WATCH card, and a click on the link opens the full-screen
// viewer (cast_watch.go) instead of the browser.
//
// A share is reachable over the internet too: the chip opens the same Tailscale
// Funnel the Screen Share panel's Internet row uses (cast_internet.go) and posts
// the public https link, which works from any network. Only when Tailscale
// cannot open it does the message carry the local Wi-Fi link, and then it says
// "same Wi-Fi" so nobody expects a viewer in another home to reach it.
//
// This is JukaHub's Screen Share, not Discord's. Discord keeps a screenshare
// inside its voice channel and does not give bots a video stream: only a
// user-account self-bot can receive one, and those break Discord's rules. This
// project supports bot and OAuth tokens only, so Discord video is not a thing
// this app can join. A JukaHub share is a plain link, which is what makes
// watching it here possible.
//
// The link is the same secret the Screen Share panel shows: anyone who can
// read the message and reach the address can watch until sharing is turned off
// or the token is replaced.

import (
	"sync"
	"time"
)

// castChatShareWait bounds how long the Share chip waits for the public link
// before it posts the local one instead. The funnel command itself gets forty
// seconds, so this leaves it room to answer.
const castChatShareWait = 50 * time.Second

// castChatShare numbers the Share chip's presses. A press that has to wait for
// the funnel posts only while it is still the newest press, so pressing Share
// twice does not post the same link twice.
var castChatShare struct {
	mu  sync.Mutex
	seq int
}

func castChatShareNext() int {
	castChatShare.mu.Lock()
	defer castChatShare.mu.Unlock()
	castChatShare.seq++
	return castChatShare.seq
}

func castChatShareCurrent(seq int) bool {
	castChatShare.mu.Lock()
	defer castChatShare.mu.Unlock()
	return castChatShare.seq == seq
}

// chatShareScreen is the Share chip's action: start the share when it is off,
// open its public link when Tailscale can, then post the watch link in the
// community conversation. Main thread.
func chatShareScreen(config *Config) {
	if chatNet() == chatNetUnconfigured {
		showToast("Community chat isn't set up on this device", ToastInfo())
		return
	}
	if localIPv4() == "" {
		showToast("Screen Share needs Wi-Fi: connect the handheld to a network", ToastWarn())
		return
	}
	// The link is served by the Phone Companion's server; start it if the
	// home screen has not already done so, then judge what is missing.
	companionEnsureStarted()
	if why := castShareBlocked(); why != "" {
		showToast(why, ToastWarn())
		return
	}
	started := !castIsEnabled()
	if started {
		castSetEnabled(true)
	}
	link := castShareURL()
	if link == "" {
		// Do not leave a broadcast with no link running: the next press can
		// try again, and the panel's own switch is still there.
		if started {
			castSetEnabled(false)
		}
		showToast("Screen Share could not build its link — try again", ToastWarn())
		return
	}
	// Show the panel once the link is known: Sound, Games too and the stop
	// switch are all there, so the one click does not hide what it started.
	if config != nil {
		openCastPanel(config)
	}
	seq := castChatShareNext()
	if castShareLinkIsPublic(link) {
		// The internet link is already up: hand that one out at once.
		chatPostScreenShare(link)
		return
	}
	if !castInternetPossible() {
		// No Tailscale here: the local link is the best this device has.
		chatPostScreenShare(link)
		showToast("Posted a same Wi-Fi link — internet sharing needs Tailscale", ToastWarn())
		return
	}
	// The public link takes a moment to open. Post it when it answers; if it
	// does not, fall back to the link that already works on this Wi-Fi.
	castInternetSet(true)
	showToast("Opening the internet link — the share posts when it's ready", ToastInfo())
	go chatPostWhenInternetReady(link, seq)
}

// chatPostWhenInternetReady waits for the funnel the Share chip just opened and
// posts its public link. lanLink is the local link to fall back to when the
// funnel cannot open; Tailscale's own message has already said why. seq is the
// press that started it: a newer press makes this one stand aside.
func chatPostWhenInternetReady(lanLink string, seq int) {
	deadline := time.Now().Add(castChatShareWait)
	for time.Now().Before(deadline) {
		on, busy, base, _ := castInternetStatus()
		if on && base != "" {
			if public := castWatchURLOn(base, castShareToken()); public != "" {
				chatOnMain(func(*Config) {
					if castChatShareCurrent(seq) {
						chatPostScreenShare(public)
					}
				})
				return
			}
		}
		if !busy {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	chatOnMain(func(*Config) {
		if !castChatShareCurrent(seq) {
			return
		}
		chatPostScreenShare(lanLink)
		showToast("The internet link didn't open — posted the same Wi-Fi link", ToastWarn())
	})
}

// chatScreenShareText is the message the Share chip posts. A public link says
// "anywhere"; the local one says "same Wi-Fi", because a viewer in another home
// cannot reach it. It also makes clear this is not a Discord screenshare.
func chatScreenShareText(link string) string {
	if castShareLinkIsPublic(link) {
		return "Sharing my screen in JukaHub (anywhere):\n" + link
	}
	return "Sharing my screen in JukaHub (same Wi-Fi):\n" + link
}

// chatPostScreenShare puts the link in the community conversation. It is
// mirrored to Discord like any other community message, so the people who read
// the channel can open it from a JukaHub on any network when the link is the
// public one.
func chatPostScreenShare(link string) {
	if link == "" {
		return
	}
	postChatMessageFiles(chatDisplayName(), chatScreenShareText(link), nil, true)
	if castShareLinkIsPublic(link) {
		showToast("Screen Share link posted — it works from anywhere", ToastInfo())
		return
	}
	showToast("Screen Share link posted — same Wi-Fi only", ToastInfo())
}
