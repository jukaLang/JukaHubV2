package main

import (
	"log"
)

// chatReactionSyncDiscord adds or removes a Discord reaction on a message.
// msgID is the JukaHub message id (which becomes the Discord snowflake when
// posted). emoji is "👍" or "👎". added is true to add, false to remove.
func chatReactionSyncDiscord(msgID, emoji string, added bool) {
	dg := discordSession
	ch := discordSessionChannel
	if dg == nil || ch == "" {
		return
	}
	// Only sync for messages that have a Discord snowflake id.
	if !isDiscordSnowflake(msgID) {
		return
	}
	// Mark as pending so the gateway echo does not double-count.
	chatPendingReactionMark(msgID, emoji)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("chat: reaction sync recovered: %v", r)
			}
		}()
		var err error
		if added {
			err = dg.MessageReactionAdd(ch, msgID, emoji)
		} else {
			err = dg.MessageReactionRemove(ch, msgID, emoji, "@me")
		}
		if err != nil {
			log.Printf("chat: discord reaction %s on %s: %v", emoji, msgID, err)
			// Undo the pending mark so a retry is possible.
			chatPendingReactions.mu.Lock()
			key := msgID + "|" + emoji
			if chatPendingReactions.keys[key] > 0 {
				chatPendingReactions.keys[key]--
				if chatPendingReactions.keys[key] <= 0 {
					delete(chatPendingReactions.keys, key)
				}
			}
			chatPendingReactions.mu.Unlock()
		}
	}()
}
