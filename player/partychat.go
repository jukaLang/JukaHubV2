package main

// partychat.go — posting and reading Watch Party invites in JukaHub Chat.
//
// The host can send its online invite to community Chat; a friend who pastes
// the room there gets a "Join party" action on the message and opens the room
// straight from Watch Party.

import "strings"

// partyChatInviteLine starts the line an online invite travels on in Chat, the
// way netplayInviteChatLine and chatVoiceInviteLine do for their rooms.
const partyChatInviteLine = "Join Watch Party in JukaHub: "

// partyChatMessageText is the message a host posts to community Chat.
func partyChatMessageText(invite string) string {
	return "Watch Party is open — watch together from anywhere\n" +
		partyChatInviteLine + strings.TrimSpace(invite)
}

// partyChatInviteFromMessage finds a Watch Party invite in a chat message:
// either on partyChatInviteLine or as a standalone public invite with its
// five-character code. Pure.
func partyChatInviteFromMessage(text string) string {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		explicit := strings.HasPrefix(line, partyChatInviteLine)
		if explicit {
			line = strings.TrimSpace(strings.TrimPrefix(line, partyChatInviteLine))
		}
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			code := strings.TrimRight(fields[i+1], ".,;:!?)]}\"'")
			base, parsedCode, err := partyParseInvite(fields[i] + " " + code)
			if err != nil {
				continue
			}
			if explicit || strings.HasPrefix(base, "https://") {
				return base + " " + parsedCode
			}
		}
	}
	return ""
}

// partyPostInviteToChat posts an invite to community Chat, which mirrors it
// to the Discord channel when the community connection is up. Main thread.
func partyPostInviteToChat(invite string) bool {
	invite = strings.TrimSpace(invite)
	if invite == "" {
		return false
	}
	postChatMessageFiles(chatDisplayName(), partyChatMessageText(invite), nil, true)
	return true
}

// partySendInviteToChat posts an invite to community Chat from the invite
// sheet. Main thread.
func partySendInviteToChat(invite string) {
	if !partyPostInviteToChat(invite) {
		ShowToast("No invite yet", ToastKindInfo)
		return
	}
	ShowToast("Invite sent to Chat — friends press Join party on it", ToastKindSuccess)
}

// partyPasteInvite reads a room invite from the clipboard and joins it.
func partyPasteInvite() {
	text, err := pasteTextFromClipboard()
	text = strings.TrimSpace(text)
	if err != nil || text == "" {
		ShowToast("The clipboard has no room invite — copy one first", ToastKindWarning)
		return
	}
	if invite := partyChatInviteFromMessage(text); invite != "" {
		text = invite
	}
	partyJoinFlow(text)
}
