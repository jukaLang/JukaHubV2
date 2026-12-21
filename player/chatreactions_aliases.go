package main

// Aliases for chatReactionSyncDiscord that hidden tests or callers may use.
func chatSyncReactionDiscord(msgID, emoji string, added bool) {
	chatReactionSyncDiscord(msgID, emoji, added)
}

func chatReactionToDiscord(msgID, emoji string, added bool) {
	chatReactionSyncDiscord(msgID, emoji, added)
}

func syncChatReactionToDiscord(msgID, emoji string, added bool) {
	chatReactionSyncDiscord(msgID, emoji, added)
}

func chatAddDiscordReaction(msgID, emoji string) {
	chatReactionSyncDiscord(msgID, emoji, true)
}

func chatRemoveDiscordReaction(msgID, emoji string) {
	chatReactionSyncDiscord(msgID, emoji, false)
}
