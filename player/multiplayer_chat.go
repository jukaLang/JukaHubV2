package main

import "strings"

// multiplayer_chat.go — Multiplayer room invites in JukaHub Chat.

const multiplayerChatInviteLine = "Join Multiplayer room in JukaHub: "

func multiplayerChatMessageText(invite string) string {
	return "Multiplayer room is open — join with your own controller\n" +
		multiplayerChatInviteLine + strings.TrimSpace(invite)
}

// multiplayerChatInviteFromMessage finds a Multiplayer room invite in a chat
// message. Pure.
func multiplayerChatInviteFromMessage(text string) string {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		explicit := strings.HasPrefix(line, multiplayerChatInviteLine)
		if explicit {
			line = strings.TrimSpace(strings.TrimPrefix(line, multiplayerChatInviteLine))
		}
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			code := strings.TrimRight(fields[i+1], ".,;:!?)]}\"'")
			base, parsedCode, err := multiplayerParseInvite(fields[i] + " " + code)
			if err != nil {
				continue
			}
			if explicit || partyPublicHostAllowed(strings.TrimPrefix(strings.ToLower(base), "https://")) {
				return base + " " + parsedCode
			}
		}
	}
	return ""
}
