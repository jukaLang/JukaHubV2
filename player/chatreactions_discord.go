package main

import (
	"strings"
	"sync"
)

// chatPendingReactions tracks reactions this device has just added (or removed)
// through the Discord API, so the gateway echo does not double-count them.
// Key: messageID + "|" + emoji.
var chatPendingReactions struct {
	mu   sync.Mutex
	keys map[string]int
}

func chatPendingReactionMark(msgID, emoji string) {
	chatPendingReactions.mu.Lock()
	defer chatPendingReactions.mu.Unlock()
	if chatPendingReactions.keys == nil {
		chatPendingReactions.keys = map[string]int{}
	}
	key := msgID + "|" + emoji
	chatPendingReactions.keys[key]++
}

func chatPendingReactionConsume(msgID, emoji string) bool {
	chatPendingReactions.mu.Lock()
	defer chatPendingReactions.mu.Unlock()
	key := msgID + "|" + emoji
	if chatPendingReactions.keys[key] > 0 {
		chatPendingReactions.keys[key]--
		if chatPendingReactions.keys[key] <= 0 {
			delete(chatPendingReactions.keys, key)
		}
		return true
	}
	return false
}

// chatReactionDiscord applies a Discord reaction event to JukaHub's counts.
// It is called from the gateway handlers. added is true for a reaction added,
// false for removed. reactor is the Discord user id of who reacted.
func chatReactionDiscord(msgID, emoji string, added bool, reactor string) {
	// Only our two emojis matter.
	if emoji != "👍" && emoji != "👎" {
		return
	}
	// This device's own echo: we already updated the count locally, so skip.
	if reactor == discordSelf() && chatPendingReactionConsume(msgID, emoji) {
		return
	}

	tab := chatTabCommunity
	// Find the message in the community tab.
	msg, ok := chatFindMessage(tab, msgID)
	if !ok {
		return
	}

	if emoji == "👍" {
		if added {
			// Don't set Liked for other users' reactions or other devices.
			chatUpdateMessage(tab, msgID, func(m *ChatMessage) {
				m.Likes++
				if m.Likes < 0 {
					m.Likes = 0
				}
			})
		} else {
			chatUpdateMessage(tab, msgID, func(m *ChatMessage) {
				if m.Likes > 0 {
					m.Likes--
				}
			})
		}
	} else { // 👎
		if added {
			chatUpdateMessage(tab, msgID, func(m *ChatMessage) {
				m.Dislikes++
				if m.Dislikes < 0 {
					m.Dislikes = 0
				}
			})
		} else {
			chatUpdateMessage(tab, msgID, func(m *ChatMessage) {
				if m.Dislikes > 0 {
					m.Dislikes--
				}
			})
		}
	}
	// Avoid unused import.
	_ = strings.TrimSpace
	_ = msg
}