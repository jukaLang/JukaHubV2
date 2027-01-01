package main

// aimodels.go — the AI model menu and the connection test button.
//
// Settings → General lists the AI provider in one menu (aiProviderRow in
// groqkey_sheet.go) and, right under it, the model that provider asks
// ("AI model"). Each provider offers the models it is known for; choosing one
// stores it under that provider's own setting, so switching providers and
// back keeps the model picked for each.
//
// "Test AI connection" sends one tiny message through the same path a chat
// question takes — key, provider, model chain — and reports whether it
// answered. The key sheet has the same test, so the check sits beside the
// key it checks.

import (
	"context"
	"errors"
	"strings"
	"time"
)

// aiModelOption is one model a provider offers in the menu.
type aiModelOption struct {
	Model string
	Note  string
}

// aiProviderModels is the model menu for a provider, default first.
var aiProviderModels = map[string][]aiModelOption{
	aiGroqID: {
		{Model: groqDefaultModel, Note: "Default · quick answers with tools"},
		{Model: groqFallbackModel, Note: "Smaller and faster"},
		{Model: groqThirdModel, Note: "Qwen · also takes tools"},
	},
	"openai": {
		{Model: "gpt-4o-mini", Note: "Default · cheap, reads pictures"},
		{Model: "gpt-4o", Note: "Stronger, reads pictures"},
		{Model: "gpt-4.1-mini", Note: "Cheap, long context"},
		{Model: "gpt-4.1", Note: "Stronger, long context"},
	},
	"anthropic": {
		{Model: "claude-3-5-haiku-latest", Note: "Default · fast, reads pictures"},
		{Model: "claude-3-5-sonnet-latest", Note: "Stronger, reads pictures"},
		{Model: "claude-sonnet-4", Note: "Newer Sonnet"},
		{Model: "claude-opus-4", Note: "Most capable"},
	},
	"google": {
		{Model: "gemini-3.8-flash", Note: "Default · reads text and pictures"},
		{Model: "gemini-3.5-flash-lite", Note: "Cheaper and lighter"},
	},
	"qwen": {
		{Model: "qwen-plus", Note: "Default · answers text"},
		{Model: "qwen-turbo", Note: "Fastest and cheapest"},
		{Model: "qwen-max", Note: "Strongest"},
		{Model: "qwen-vl-plus", Note: "Reads pictures"},
	},
	"openrouter": {
		{Model: "openrouter/auto", Note: "Default · OpenRouter picks"},
		{Model: "openai/gpt-4o-mini", Note: "OpenAI through OpenRouter"},
		{Model: "anthropic/claude-3.5-sonnet", Note: "Claude through OpenRouter"},
		{Model: "google/gemini-2.5-flash", Note: "Gemini through OpenRouter"},
	},
	"deepseek": {
		{Model: "deepseek-chat", Note: "Default · everyday chat"},
		{Model: "deepseek-reasoner", Note: "Thinks through harder questions"},
	},
	"mistral": {
		{Model: "mistral-small-latest", Note: "Default · fast, reads pictures"},
		{Model: "mistral-medium-latest", Note: "Stronger"},
		{Model: "mistral-large-latest", Note: "Most capable"},
	},
	aiPerchanceID: {
		{Model: aiPerchanceModel, Note: "Perchance's free text generator"},
	},
}

// aiModelOptions lists the answering provider's models as the choice row and
// its sheet want them.
func aiModelOptions(*Config) []setOption {
	p := aiProviderNow()
	models := aiProviderModels[p.ID]
	out := make([]setOption, 0, len(models)+1)
	seen := map[string]bool{}
	for _, m := range models {
		seen[m.Model] = true
		out = append(out, setOption{Value: m.Model, Label: m.Model, Note: m.Note})
	}
	if cur := aiModelNow(); cur != "" && !seen[cur] {
		out = append(out, setOption{Value: cur, Label: cur, Note: "Saved model"})
	}
	return out
}

// aiModelIndex is the current model's place in the menu (-1 when it is not
// one of the offered models).
func aiModelIndex(c *Config) int {
	cur := aiModelFrom(c, aiProviderNow())
	for i, opt := range aiModelOptions(c) {
		if opt.Value == cur {
			return i
		}
	}
	return -1
}

// aiModelChoose stores the model for the answering provider.
func aiModelChoose(c *Config, value string) {
	p := aiProviderNow()
	value = strings.TrimSpace(value)
	if value == "" {
		value = p.DefaultModel
	}
	setStoreString(c, aiModelSetting(p), value)
	setToast("AI model: " + value)
}

// aiModelRow is General's model choice, right under the provider and key.
func aiModelRow() setRow {
	return setRow{
		ID: "aiModel", Label: "AI model", Kind: setKindChoice,
		Detail: func(*Config) string {
			p := aiProviderNow()
			return "The model " + p.Name + " asks · A lists them all"
		},
		Value:   func(*Config) string { return aiModelNow() },
		Options: aiModelOptions,
		Current: aiModelIndex,
		Choose:  aiModelChoose,
		Sheet:   aiModelOptions,
		SheetValue: func(*Config) string {
			return aiModelNow()
		},
		SheetTitle: "AI model",
	}
}

// aiTestStart sends a tiny test message through the answering provider and
// reports the result in a toast. It runs off the main thread; the toast is
// posted back.
func aiTestStart(c *Config) {
	if c == nil {
		return
	}
	p := aiProviderNow()
	key := aiKeyFrom(c, p)
	if strings.TrimSpace(key) == "" {
		setToast("Add a " + p.KeyLabel + " first")
		return
	}
	model := aiModelFrom(c, p)
	setToast("Testing " + p.Name + " (" + model + ")…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		err := aiProviderTest(ctx, p, key, model)
		tbxPost(func() {
			if err != nil {
				msg := chatFriendlyAIError(err)
				if msg == "Juka couldn't answer — try again" {
					msg = err.Error()
				}
				ShowToast("Test failed: "+msg, ToastKindWarning)
				return
			}
			ShowToast(p.Name+" answered — Juka AI is ready", ToastKindSuccess)
		})
	}()
}

// aiProviderTest asks the provider one short question and checks it answers.
func aiProviderTest(ctx context.Context, p aiProvider, key, model string) error {
	models := aiModelsFrom(model)
	if len(models) == 0 && strings.TrimSpace(model) != "" {
		models = []string{model}
	}
	messages := []map[string]string{
		{"role": "user", "content": "Reply with the single word: OK"},
	}
	reply, err := chatGroqAskCtx(ctx, key, models, messages, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(reply) == "" {
		return errors.New(p.Name + " sent no answer")
	}
	return nil
}

// aiTestRow is General's quick test button.
func aiTestRow() setRow {
	return setRow{
		ID: "aiTest", Label: "Test AI connection", Kind: setKindAction,
		Detail: func(*Config) string {
			p := aiProviderNow()
			return p.Name + " · " + aiModelNow() + " · sends a tiny test message to check the key"
		},
		Value: setStatic("Test"),
		Open:  aiTestStart,
	}
}
