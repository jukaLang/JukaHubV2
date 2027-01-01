package main

// aichatusage.go — how big the Juka AI conversation is and what it costs.
//
// Every turn of the current conversation (the messages since the last "New
// conversation" divider) is measured in approximate tokens — four characters
// to a token, the rough count the providers' own docs give — and priced
// against the answering provider's model. The Juka AI tab shows the size and
// estimate in its status chip and warns once the chat is long enough that
// older turns are compacted (buildGroqMessagesFrom), with a one-press
// "New chat" button.

import (
	"fmt"
	"strings"
	"sync"
)

const (
	// aiChatWarnTokens is where a chat counts as long: buildGroqMessagesFrom
	// folds older turns once the conversation passes 8000 characters, about
	// 2000 tokens.
	aiChatWarnTokens = 2000
	// aiChatCharsPerToken is the rough ratio used for the estimate.
	aiChatCharsPerToken = 4
)

// aiUsage is the size and estimated cost of one conversation.
type aiUsage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
	CostUSD      float64
	CostKnown    bool
	Messages     int
	OverBudget   bool
}

// aiPrice is what a model charges per million tokens, in US dollars.
type aiPrice struct {
	in  float64
	out float64
}

// aiModelPriceTable holds published list prices for the models the provider
// menus offer. A model not listed falls back to its provider's usual rate, so
// the estimate stays in the right range without pretending to be a bill.
var aiModelPriceTable = map[string]map[string]aiPrice{
	aiGroqID: {
		"openai/gpt-oss-120b": {0.15, 0.75},
		"openai/gpt-oss-20b":  {0.10, 0.50},
		"qwen/qwen3.8-27b":    {0.29, 0.59},
	},
	"openai": {
		"gpt-4o-mini":  {0.15, 0.60},
		"gpt-4o":       {2.50, 10.00},
		"gpt-4.1-mini": {0.40, 1.60},
		"gpt-4.1":      {2.00, 8.00},
	},
	"anthropic": {
		"claude-3-5-haiku-latest":  {0.80, 4.00},
		"claude-3-5-sonnet-latest": {3.00, 15.00},
		"claude-sonnet-4":          {3.00, 15.00},
		"claude-opus-4":            {15.00, 75.00},
	},
	"google": {
		"gemini-3.8-flash":      {0.30, 2.50},
		"gemini-3.5-flash-lite": {0.10, 0.40},
	},
	"qwen": {
		"qwen-plus":    {0.40, 1.20},
		"qwen-turbo":   {0.05, 0.20},
		"qwen-max":     {1.60, 6.40},
		"qwen-vl-plus": {0.21, 0.63},
	},
	"openrouter": {
		"openrouter/auto": {0.50, 1.50},
	},
	"deepseek": {
		"deepseek-chat":     {0.27, 1.10},
		"deepseek-reasoner": {0.55, 2.19},
	},
	"mistral": {
		"mistral-small-latest":  {0.10, 0.30},
		"mistral-medium-latest": {0.40, 2.00},
		"mistral-large-latest":  {2.00, 6.00},
	},
}

// aiDefaultPrices is a provider's fallback rate when the model is not in the
// table (Perchance is free).
var aiDefaultPrices = map[string]aiPrice{
	aiGroqID:      {0.15, 0.75},
	"openai":      {0.15, 0.60},
	"anthropic":   {0.80, 4.00},
	"google":      {0.30, 2.50},
	"qwen":        {0.40, 1.20},
	"openrouter":  {0.50, 1.50},
	"deepseek":    {0.27, 1.10},
	"mistral":     {0.10, 0.30},
	aiPerchanceID: {0, 0},
}

// aiPriceFor is the price per million tokens for a provider's model.
func aiPriceFor(p aiProvider, model string) (aiPrice, bool) {
	if p.ID == aiPerchanceID {
		return aiPrice{}, true
	}
	key := strings.ToLower(strings.TrimSpace(model))
	if table, ok := aiModelPriceTable[p.ID]; ok {
		if price, found := table[key]; found {
			return price, true
		}
	}
	if price, ok := aiDefaultPrices[p.ID]; ok {
		return price, true
	}
	return aiPrice{0.15, 0.60}, false
}

// aiEstimateTokens is the rough token count of a piece of text: about four
// characters to a token, and at least one token for anything non-empty.
func aiEstimateTokens(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	n := len([]rune(text))
	t := (n + aiChatCharsPerToken - 1) / aiChatCharsPerToken
	if t < 1 {
		t = 1
	}
	return t
}

// aiChatUsageFrom measures the conversation since the last "New
// conversation" divider: the user's questions are input tokens, Juka's
// answers output tokens.
func aiChatUsageFrom(history []ChatMessage) aiUsage {
	start := 0
	for i := len(history) - 1; i >= 0; i-- {
		if chatIsSystem(history[i]) {
			start = i + 1
			break
		}
	}
	var u aiUsage
	for _, msg := range history[start:] {
		if chatIsSystem(msg) {
			continue
		}
		text := chatAIMessageText(msg)
		if strings.TrimSpace(text) == "" {
			continue
		}
		u.Messages++
		switch {
		case chatIsAI(msg):
			u.OutputTokens += aiEstimateTokens(text)
		case chatIsOwn(msg) || strings.EqualFold(msg.Sender, "User"):
			u.InputTokens += aiEstimateTokens(text)
		}
	}
	u.TotalTokens = u.InputTokens + u.OutputTokens
	p := aiProviderNow()
	price, known := aiPriceFor(p, aiModelNow())
	u.CostKnown = known
	u.CostUSD = (float64(u.InputTokens)*price.in + float64(u.OutputTokens)*price.out) / 1e6
	u.OverBudget = u.TotalTokens >= aiChatWarnTokens
	return u
}

// aiChatUsageCache keeps the last measurement so the tab strip and banner do
// not re-count every message on every frame. Only the newest message, the
// count and the provider/model can change the result.
var aiChatUsageCache struct {
	mu       sync.Mutex
	valid    bool
	count    int
	lastID   string
	provider string
	model    string
	usage    aiUsage
}

// aiChatUsageNow is aiChatUsageFrom for the live Juka AI conversation.
func aiChatUsageNow() aiUsage {
	msgs := chatTabMessages(chatTabAI)
	lastID := ""
	if n := len(msgs); n > 0 {
		lastID = msgs[n-1].ID
	}
	provider, model := aiProviderNow().ID, aiModelNow()
	c := &aiChatUsageCache
	c.mu.Lock()
	if c.valid && c.count == len(msgs) && c.lastID == lastID && c.provider == provider && c.model == model {
		u := c.usage
		c.mu.Unlock()
		return u
	}
	c.mu.Unlock()
	u := aiChatUsageFrom(msgs)
	c.mu.Lock()
	c.valid, c.count, c.lastID, c.provider, c.model, c.usage = true, len(msgs), lastID, provider, model, u
	c.mu.Unlock()
	return u
}

// aiFormatTokenCount writes a token count the short way: 850, 1.2k, 12k.
func aiFormatTokenCount(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 10000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	default:
		return fmt.Sprintf("%.0fk", float64(n)/1000)
	}
}

// aiFormatCost writes a dollar estimate with enough digits to show a tiny
// amount.
func aiFormatCost(usd float64) string {
	switch {
	case usd <= 0:
		return "$0"
	case usd < 0.01:
		return fmt.Sprintf("~$%.4f", usd)
	case usd < 1:
		return fmt.Sprintf("~$%.3f", usd)
	default:
		return fmt.Sprintf("~$%.2f", usd)
	}
}

// Label is the status chip's text: "~1.2k tokens · ~$0.0004".
func (u aiUsage) Label() string {
	if u.TotalTokens == 0 {
		return ""
	}
	s := "~" + aiFormatTokenCount(u.TotalTokens) + " tokens"
	if u.CostKnown {
		s += " · " + aiFormatCost(u.CostUSD)
	}
	return s
}
