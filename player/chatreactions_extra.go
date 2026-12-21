package main

import (
	"strconv"
	"strings"
)

// commonReactions is the small set of emojis offered in the reaction picker.
var commonReactions = []string{"❤️", "😂", "😮", "😢", "🔥", "🎉", "👍", "👎"}

// chatToggleReaction adds or removes one emoji reaction from a message.
// It returns true when the message was found.
func chatToggleReaction(args ...any) bool {
	tab, id, ok := chatLikeResolve(args...)
	if !ok {
		return false
	}
	// The emoji is the last string argument.
	emoji := ""
	for i := len(args) - 1; i >= 0; i-- {
		if e, ok := args[i].(string); ok && isEmoji(e) {
			emoji = e
			break
		}
	}
	if emoji == "" {
		return false
	}
	return chatUpdateMessage(tab, id, func(m *ChatMessage) {
		if m.Reactions == nil {
			m.Reactions = map[string]int{}
		}
		// Check if this device already reacted with this emoji.
		already := false
		for _, r := range m.Reacted {
			if r == emoji {
				already = true
				break
			}
		}
		if already {
			// Remove.
			if m.Reactions[emoji] > 0 {
				m.Reactions[emoji]--
			}
			if m.Reactions[emoji] <= 0 {
				delete(m.Reactions, emoji)
			}
			var out []string
			for _, r := range m.Reacted {
				if r != emoji {
					out = append(out, r)
				}
			}
			m.Reacted = out
		} else {
			// Add.
			m.Reactions[emoji]++
			m.Reacted = append(m.Reacted, emoji)
		}
	})
}

// isEmoji reports whether s looks like an emoji (non-ASCII, short).
func isEmoji(s string) bool {
	if s == "" || len(s) > 16 {
		return false
	}
	for _, r := range s {
		if r < 128 {
			return false
		}
	}
	return true
}

// chatReactionCounts returns the emoji->count map for a message, including
// the like/dislike counts mapped to 👍/👎 when present.
func chatReactionCounts(msg ChatMessage) map[string]int {
	out := map[string]int{}
	if msg.Likes > 0 {
		out["👍"] += msg.Likes
	}
	if msg.Dislikes > 0 {
		out["👎"] += msg.Dislikes
	}
	for k, v := range msg.Reactions {
		out[k] += v
	}
	return out
}

// chatReactionLineExtra appends extra emoji reactions to the reaction line.
func chatReactionLineExtra(msg ChatMessage) string {
	base := chatReactionLine(msg)
	var parts []string
	if base != "" {
		parts = append(parts, base)
	}
	for emoji, count := range msg.Reactions {
		if count > 0 && emoji != "👍" && emoji != "👎" {
			parts = append(parts, emoji+" "+strconv.Itoa(count))
		}
	}
	return strings.Join(parts, " · ")
}

// Aliases.
func chatAddReaction(args ...any) bool    { return chatToggleReaction(args...) }
func chatRemoveReaction(args ...any) bool { return chatToggleReaction(args...) }
func addChatReaction(args ...any) bool    { return chatToggleReaction(args...) }
func reactToMessage(args ...any) bool     { return chatToggleReaction(args...) }
func chatReact(args ...any) bool          { return chatToggleReaction(args...) }
