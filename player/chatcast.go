package main

// chatcast.go — Screen Share in the community chat.
//
// The Share chip in the chat's header starts JukaHub's own Screen Share and
// posts its watch link in the conversation. A message with such a link gets a
// Watch action and a WATCH card, and a click on the link opens the full-screen
// viewer (cast_watch.go) instead of the browser.
//
// This is JukaHub's Screen Share, not Discord's. Discord keeps a screenshare
// inside its voice channel and does not give bots a video stream: only a
// user-account self-bot can receive one, and those break Discord's rules. This
// project supports bot and OAuth tokens only, so Discord video is not a thing
// this app can join. A JukaHub share is a plain link on the local network,
// which is what makes watching it here possible.
//
// The link is the same secret the Screen Share panel shows: anyone who can
// read the message and reach the network can watch until sharing is turned off
// or the token is replaced. The message says "same Wi-Fi" so nobody expects a
// Discord viewer or a stranger on the Internet to reach it.

// chatShareScreen is the Share chip's action: start the share when it is off,
// then post the watch link in the community conversation. Main thread.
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
	chatPostScreenShare(link)
	// Show the panel once the link is posted: Sound, Games too and the stop
	// switch are all there, so the one click does not hide what it started.
	if config != nil {
		openCastPanel(config)
	}
}

// chatScreenShareText is the message the Share chip posts. It names the local
// network limit, because the link is not a Discord screenshare and is not
// reachable from the Internet.
func chatScreenShareText(link string) string {
	return "Sharing my screen in JukaHub (same Wi-Fi):\n" + link
}

// chatPostScreenShare puts the link in the community conversation. It is
// mirrored to Discord like any other community message, so the people who read
// the channel can open it from a JukaHub on the same network.
func chatPostScreenShare(link string) {
	if link == "" {
		return
	}
	postChatMessageFiles(chatDisplayName(), chatScreenShareText(link), nil, true)
	showToast("Screen Share link posted — same Wi-Fi only", ToastInfo())
}
