package main

// aiproviders.go — which service answers Juka, and the key that pays for it.
//
// Groq was the only provider JukaHub knew: chat.go's constants and
// chatsync.go's request builder carried its URL and model names. The General
// page now offers OpenAI, Anthropic's Claude, Google's Gemini, Alibaba's Qwen,
// OpenRouter, DeepSeek and Mistral beside it, each with its own key and model,
// and the chosen one answers Chat, Juka's voice answers, the agent's tools,
// translation and picture questions.
//
// Every provider but Claude speaks the OpenAI chat-completions shape JukaHub
// already used (Google, Qwen and OpenRouter through their OpenAI-compatible
// base URLs), so those only change URL, key and model name. Claude's Messages
// API is translated from that shape and back here — request, streamed events,
// tool calls and pictures — so the rest of the app never learns the difference.
//
// Voice typing, voice commands and spoken replies stay on Groq's speech
// endpoints: no other provider here speaks the same whisper/tts shapes with the
// same model names, and Groq's key is what Settings → Voice & AI asks for. A
// provider chosen here never removes that key.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	// aiProviderSetting is Settings → General → "AI provider": the id of the
	// provider that answers.
	aiProviderSetting = "ai_provider"
	// aiGroqID is Groq's id: the default, what every config before this
	// setting held, and the one provider whose key has a page of its own in
	// Settings → Voice & AI.
	aiGroqID = "groq"

	aiFamilyOpenAI    = "openai"
	aiFamilyAnthropic = "anthropic"

	// aiAnthropicVersion is the Messages API version Claude is asked for.
	aiAnthropicVersion = "2023-06-01"
)

// aiProvider is one service Juka can ask.
type aiProvider struct {
	ID           string
	Name         string // how the cards and rows name it
	KeyLabel     string // the General row's label
	KeySetting   string // the config setting the key is stored in
	KeyURL       string // where the key comes from
	KeyNote      string // that page, in the sheet's words
	Endpoint     string // the chat completions URL
	DefaultModel string // what is asked when the config names no model
	VisionModel  string // what reads pictures; "" when the provider cannot
	Family       string // aiFamilyOpenAI or aiFamilyAnthropic
}

// aiProviderList is every provider the General page offers, Groq first (the
// default and the only one whose key voice typing uses).
var aiProviderList = []aiProvider{
	{
		ID: aiGroqID, Name: "Groq", KeyLabel: "Groq API key", KeySetting: "groq_api_key",
		KeyURL:   groqConsoleKeysURL,
		KeyNote:  "Free at console.groq.com",
		Endpoint: "https://api.groq.com/openai/v1/chat/completions",
		// Groq's own vision models are picked per picture count (groqvision.go).
		DefaultModel: groqDefaultModel,
		Family:       aiFamilyOpenAI,
	},
	{
		ID: "openai", Name: "OpenAI", KeyLabel: "OpenAI API key", KeySetting: "openai_api_key",
		KeyURL:  "https://platform.openai.com/api-keys",
		KeyNote: "A key from platform.openai.com/api-keys",
		// An OpenAI key that answers chat and pictures alike.
		Endpoint:     "https://api.openai.com/v1/chat/completions",
		DefaultModel: "gpt-4o-mini",
		VisionModel:  "gpt-4o-mini",
		Family:       aiFamilyOpenAI,
	},
	{
		ID: "anthropic", Name: "Claude", KeyLabel: "Claude API key", KeySetting: "anthropic_api_key",
		KeyURL:  "https://console.anthropic.com/settings/keys",
		KeyNote: "A key from console.anthropic.com",
		// Claude's Messages API, translated to and from the OpenAI shape
		// (aiAnthropicRequest, aiAnthropicStream).
		Endpoint:     "https://api.anthropic.com/v1/messages",
		DefaultModel: "claude-3-5-haiku-latest",
		VisionModel:  "claude-3-5-haiku-latest",
		Family:       aiFamilyAnthropic,
	},
	{
		ID: "google", Name: "Google Gemini", KeyLabel: "Google AI key", KeySetting: "google_api_key",
		KeyURL:  "https://aistudio.google.com/apikey",
		KeyNote: "A free key from aistudio.google.com",
		// Gemini's OpenAI-compatible endpoint: the same request shape, a
		// Google AI Studio key.
		Endpoint:     "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		DefaultModel: "gemini-2.0-flash",
		VisionModel:  "gemini-2.0-flash",
		Family:       aiFamilyOpenAI,
	},
	{
		ID: "qwen", Name: "Qwen", KeyLabel: "Qwen API key", KeySetting: "qwen_api_key",
		KeyURL:   "https://bailian.console.alibabacloud.com/",
		KeyNote:  "A DashScope key from Alibaba Cloud's Model Studio",
		Endpoint: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/chat/completions",
		// qwen-plus answers text; qwen-vl-plus reads pictures.
		DefaultModel: "qwen-plus",
		VisionModel:  "qwen-vl-plus",
		Family:       aiFamilyOpenAI,
	},
	{
		ID: "openrouter", Name: "OpenRouter", KeyLabel: "OpenRouter API key", KeySetting: "openrouter_api_key",
		KeyURL:  "https://openrouter.ai/keys",
		KeyNote: "One key for many models · openrouter.ai/keys",
		// OpenRouter's own router picks a model from its catalogue, which is
		// how every other model family reaches JukaHub through one key.
		Endpoint:     "https://openrouter.ai/api/v1/chat/completions",
		DefaultModel: "openrouter/auto",
		VisionModel:  "openrouter/auto",
		Family:       aiFamilyOpenAI,
	},
	{
		ID: "deepseek", Name: "DeepSeek", KeyLabel: "DeepSeek API key", KeySetting: "deepseek_api_key",
		KeyURL:       "https://platform.deepseek.com/api_keys",
		KeyNote:      "A key from platform.deepseek.com",
		Endpoint:     "https://api.deepseek.com/v1/chat/completions",
		DefaultModel: "deepseek-chat",
		Family:       aiFamilyOpenAI,
	},
	{
		ID: "mistral", Name: "Mistral", KeyLabel: "Mistral API key", KeySetting: "mistral_api_key",
		KeyURL:       "https://console.mistral.ai/api-keys",
		KeyNote:      "A key from console.mistral.ai",
		Endpoint:     "https://api.mistral.ai/v1/chat/completions",
		DefaultModel: "mistral-small-latest",
		VisionModel:  "mistral-small-latest",
		Family:       aiFamilyOpenAI,
	},
}

// aiProviderFor looks a provider up by id.
func aiProviderFor(id string) (aiProvider, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, p := range aiProviderList {
		if p.ID == id {
			return p, true
		}
	}
	return aiProvider{}, false
}

// aiProviderIDFrom is the provider a config names, Groq when it names none or
// an id this build does not know.
func aiProviderIDFrom(c *Config) string {
	if c != nil && c.Variables.Custom != nil {
		if v, ok := c.Variables.Custom[aiProviderSetting].(string); ok {
			if _, known := aiProviderFor(v); known {
				return strings.ToLower(strings.TrimSpace(v))
			}
		}
	}
	return aiGroqID
}

// aiProviderNow is the provider that answers now: the app config's choice,
// Groq when there is no config (tests, startup).
func aiProviderNow() aiProvider {
	p, _ := aiProviderFor(aiProviderIDFrom(appConfig))
	return p
}

// aiProviderName is the answering provider's name as the cards say it.
func aiProviderName() string { return aiProviderNow().Name }

// aiModelSetting is where a provider's model id is stored: Groq keeps its own
// name, so configs written before this setting keep their model.
func aiModelSetting(p aiProvider) string {
	if p.ID == aiGroqID {
		return "groq_model"
	}
	return "ai_model_" + p.ID
}

// aiModelFrom is a provider's configured model, or its default.
func aiModelFrom(c *Config, p aiProvider) string {
	if c != nil && c.Variables.Custom != nil {
		if v, ok := c.Variables.Custom[aiModelSetting(p)].(string); ok {
			if m := strings.TrimSpace(v); m != "" {
				return m
			}
		}
	}
	return p.DefaultModel
}

// aiModelNow is the model the answering provider is asked for.
func aiModelNow() string { return aiModelFrom(appConfig, aiProviderNow()) }

// aiModelsFrom is the chain of models to try, starting at first: Groq keeps
// its retired-model replacements, every other provider answers with the one
// model it was told.
func aiModelsFrom(first string) []string {
	p := aiProviderNow()
	if p.ID == aiGroqID {
		return groqCandidatesFor(first)
	}
	if strings.TrimSpace(first) == "" {
		first = p.DefaultModel
	}
	return []string{first}
}

// aiModelsNow is the chain for the answering provider and its config's model.
func aiModelsNow() []string { return aiModelsFrom(aiModelNow()) }

// aiVisionModelsNow is what reads pictures for the answering provider: Groq's
// own list (groqvision.go) is chosen by the caller, this is the single model
// every other provider uses. An empty result means the provider cannot see.
func aiVisionModelsNow() []string {
	p := aiProviderNow()
	if p.ID == aiGroqID {
		return nil
	}
	if strings.TrimSpace(p.VisionModel) == "" {
		return nil
	}
	if m := aiModelNow(); m != "" && m != p.DefaultModel {
		return []string{m}
	}
	return []string{p.VisionModel}
}

// aiKeyHost is the site a provider's key comes from, for a hint line.
func aiKeyHost(p aiProvider) string {
	url := strings.TrimSpace(p.KeyURL)
	url = strings.TrimPrefix(url, "https://")
	url = strings.TrimPrefix(url, "http://")
	if host, _, found := strings.Cut(url, "/"); found {
		return host
	}
	return url
}

// aiKeySetting is the config setting a provider's key is stored in.
func aiKeySetting(p aiProvider) string { return p.KeySetting }

// aiKeyFrom reads and decrypts one provider's key from a config. "" when none
// is stored, or when the stored one cannot be decrypted here (a key sealed on
// another device), which the cards read as "not set".
func aiKeyFrom(c *Config, p aiProvider) string {
	if c == nil || c.Variables.Custom == nil {
		return ""
	}
	for _, name := range aiKeySettingNames(p) {
		v, _ := c.Variables.Custom[name].(string)
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if strings.HasPrefix(v, "ENC:") {
			dec, err := DecryptAPIToken(v, name)
			if err != nil {
				return ""
			}
			return strings.TrimSpace(dec)
		}
		return v
	}
	return ""
}

// aiKeySettingNames is where a provider's key may live: its own setting, and
// for Groq the two names early builds wrote.
func aiKeySettingNames(p aiProvider) []string {
	if p.ID == aiGroqID {
		return []string{"groq_api_key", "GroqApiKey"}
	}
	return []string{p.KeySetting}
}

// aiKeyNow is the answering provider's key.
func aiKeyNow() string { return aiKeyFrom(appConfig, aiProviderNow()) }

// aiKeyStoredValue is a provider's stored key as the config holds it (still
// encrypted): enough to notice that it changed, never used as a key.
func aiKeyStoredValue(c *Config, p aiProvider) string {
	if c == nil || c.Variables.Custom == nil {
		return ""
	}
	for _, name := range aiKeySettingNames(p) {
		if v, ok := c.Variables.Custom[name].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// aiKeyHintFor is a key's last four characters, never the key; "" when none is
// stored.
func aiKeyHintFor(p aiProvider) string { return aiKeyHint(aiKeyFrom(appConfig, p)) }

// aiKeyHint is aiKeyHintFor for a key already read.
func aiKeyHint(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	if len(key) <= 4 {
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}

// aiAllKeys is every provider key stored right now, for the log redaction and
// the agent's "never say a secret" tool (aitools.go).
func aiAllKeys() []string {
	var out []string
	for _, p := range aiProviderList {
		if k := aiKeyFrom(appConfig, p); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// ── The request ──────────────────────────────────────────────────────────

// aiEndpointOverride points every provider's requests at a stub in tests.
var aiEndpointOverride string

// aiEndpointFor is the URL a provider's chat requests go to. Groq keeps
// chatGroqEndpoint, the variable tests point at a stub.
func aiEndpointFor(p aiProvider) string {
	if aiEndpointOverride != "" {
		return aiEndpointOverride
	}
	if p.ID == aiGroqID {
		return chatGroqEndpoint
	}
	return p.Endpoint
}

// aiChatPost sends one OpenAI-shaped chat request to the provider p with key.
// openAIJSON is the payload as every caller in this app builds it. For a
// provider that speaks another API the request is translated here, and the
// response body is handed back as the OpenAI shape the readers expect — a
// stream of "data:" events when streaming, one completion object when not.
func aiChatPost(ctx context.Context, client *http.Client, key string, p aiProvider, openAIJSON []byte) (*http.Response, error) {
	endpoint := aiEndpointFor(p)
	body := openAIJSON
	headers := map[string]string{"Content-Type": "application/json"}
	if p.Family == aiFamilyAnthropic {
		var payload map[string]any
		if err := json.Unmarshal(openAIJSON, &payload); err != nil {
			return nil, fmt.Errorf("%s request: %w", p.Name, err)
		}
		converted, err := aiAnthropicRequest(payload, p)
		if err != nil {
			return nil, err
		}
		body, err = json.Marshal(converted)
		if err != nil {
			return nil, fmt.Errorf("%s request: %w", p.Name, err)
		}
		headers["x-api-key"] = strings.TrimSpace(key)
		headers["anthropic-version"] = aiAnthropicVersion
	} else {
		headers["Authorization"] = "Bearer " + strings.TrimSpace(key)
		if p.ID == "openrouter" {
			// OpenRouter asks for these to name the app on its dashboard; it
			// answers without them as well.
			headers["HTTP-Referer"] = "https://jukahub.app"
			headers["X-Title"] = "JukaHub"
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if stream, _ := aiPayloadStream(openAIJSON); stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s request failed: %w", p.Name, err)
	}
	if resp.StatusCode == http.StatusOK && p.Family == aiFamilyAnthropic {
		if stream, _ := aiPayloadStream(openAIJSON); stream {
			body := resp.Body
			resp.Body = &aiAnthropicStreamReader{body: body, src: bufio.NewReaderSize(body, 16<<10)}
		} else {
			resp.Body = &aiAnthropicBody{src: resp.Body}
		}
	}
	return resp, nil
}

// aiPayloadStream reports whether an OpenAI-shaped payload asks for a stream.
func aiPayloadStream(openAIJSON []byte) (bool, error) {
	var head struct {
		Stream bool `json:"stream"`
	}
	if err := json.Unmarshal(openAIJSON, &head); err != nil {
		return false, err
	}
	return head.Stream, nil
}

// aiChatBodyRead reads a completed response into an AI failure the callers
// already word (groqError), whatever the provider's error shape.
func aiChatError(p aiProvider, status int, body []byte) *groqError {
	return aiErrorNamed(p.Name, status, body)
}

// ── Claude's Messages API, in JukaHub's OpenAI shape ─────────────────────

// aiAnthropicRequest translates an OpenAI chat payload into Claude's Messages
// API: system messages become the top-level system string, pictures become
// image blocks, OpenAI tool calls and tool results become tool_use and
// tool_result blocks, and the tools become Claude's input_schema list.
func aiAnthropicRequest(openAI map[string]any, p aiProvider) (map[string]any, error) {
	out := map[string]any{"model": openAI["model"]}
	maxTokens := 1024
	if v, ok := aiNumber(openAI["max_completion_tokens"]); ok && v > 0 {
		maxTokens = int(v)
	}
	if v, ok := aiNumber(openAI["max_tokens"]); ok && v > 0 {
		maxTokens = int(v)
	}
	out["max_tokens"] = maxTokens
	if stream, _ := openAI["stream"].(bool); stream {
		out["stream"] = true
	}
	if t, ok := openAI["temperature"]; ok {
		out["temperature"] = t
	}
	var system []string
	var messages []any
	rawMessages, _ := openAI["messages"].([]any)
	for _, raw := range rawMessages {
		m, _ := raw.(map[string]any)
		if m == nil {
			continue
		}
		role, _ := m["role"].(string)
		switch role {
		case "system", "developer":
			if text := aiPlainText(m["content"]); text != "" {
				system = append(system, text)
			}
		case "tool":
			id, _ := m["tool_call_id"].(string)
			block := map[string]any{"type": "tool_result", "tool_use_id": id, "content": aiPlainText(m["content"])}
			messages = aiAnthropicAppend(messages, "user", []any{block})
		case "assistant", "user":
			blocks := aiAnthropicContent(m["content"])
			if calls, ok := m["tool_calls"].([]any); ok {
				for _, rawCall := range calls {
					call, _ := rawCall.(map[string]any)
					fn, _ := call["function"].(map[string]any)
					if fn == nil {
						continue
					}
					name, _ := fn["name"].(string)
					id, _ := call["id"].(string)
					input := any(map[string]any{})
					if args, _ := fn["arguments"].(string); strings.TrimSpace(args) != "" {
						if err := json.Unmarshal([]byte(args), &input); err != nil {
							input = map[string]any{}
						}
					}
					blocks = append(blocks, map[string]any{"type": "tool_use", "id": id, "name": name, "input": input})
				}
			}
			if len(blocks) > 0 {
				messages = aiAnthropicAppend(messages, role, blocks)
			}
		}
	}
	if len(system) > 0 {
		out["system"] = strings.Join(system, "\n\n")
	}
	// Claude wants the conversation to start with a user turn.
	if len(messages) > 0 {
		if first, _ := messages[0].(map[string]any); first != nil {
			if role, _ := first["role"].(string); role != "user" {
				messages = append([]any{map[string]any{"role": "user", "content": []any{
					map[string]any{"type": "text", "text": "(continue)"},
				}}}, messages...)
			}
		}
	}
	out["messages"] = messages
	if tools, ok := openAI["tools"].([]any); ok && len(tools) > 0 {
		var converted []any
		for _, rawTool := range tools {
			tool, _ := rawTool.(map[string]any)
			fn, _ := tool["function"].(map[string]any)
			if fn == nil {
				continue
			}
			entry := map[string]any{"name": fn["name"], "input_schema": fn["parameters"]}
			if desc, ok := fn["description"]; ok {
				entry["description"] = desc
			}
			converted = append(converted, entry)
		}
		if len(converted) > 0 {
			out["tools"] = converted
			switch choice, _ := openAI["tool_choice"].(string); choice {
			case "none":
				out["tool_choice"] = map[string]any{"type": "none"}
			case "auto":
				out["tool_choice"] = map[string]any{"type": "auto"}
			}
		}
	}
	return out, nil
}

// aiAnthropicAppend adds a turn, merging it into the turn before when the role
// is the same: Claude's API wants alternating roles.
func aiAnthropicAppend(messages []any, role string, blocks []any) []any {
	if n := len(messages); n > 0 {
		if last, _ := messages[n-1].(map[string]any); last != nil {
			if lastRole, _ := last["role"].(string); lastRole == role {
				existing, _ := last["content"].([]any)
				last["content"] = append(existing, blocks...)
				return messages
			}
		}
	}
	return append(messages, map[string]any{"role": role, "content": blocks})
}

// aiAnthropicContent turns an OpenAI content value (a string, or parts with
// text and image_url) into Claude's content blocks.
func aiAnthropicContent(content any) []any {
	switch v := content.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []any{map[string]any{"type": "text", "text": v}}
	case []any:
		var blocks []any
		for _, rawPart := range v {
			part, _ := rawPart.(map[string]any)
			if part == nil {
				continue
			}
			kind, _ := part["type"].(string)
			switch kind {
			case "text":
				if text, _ := part["text"].(string); text != "" {
					blocks = append(blocks, map[string]any{"type": "text", "text": text})
				}
			case "image_url":
				image, _ := part["image_url"].(map[string]any)
				url, _ := image["url"].(string)
				if block, ok := aiAnthropicImage(url); ok {
					blocks = append(blocks, block)
				}
			}
		}
		return blocks
	}
	return nil
}

// aiAnthropicImage turns a data: URL (or a plain URL) into Claude's image
// block.
func aiAnthropicImage(url string) (map[string]any, bool) {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil, false
	}
	if rest, ok := strings.CutPrefix(url, "data:"); ok {
		meta, data, found := strings.Cut(rest, ",")
		if !found {
			return nil, false
		}
		mime, _, _ := strings.Cut(meta, ";")
		if !strings.HasPrefix(mime, "image/") {
			return nil, false
		}
		return map[string]any{
			"type":   "image",
			"source": map[string]any{"type": "base64", "media_type": mime, "data": data},
		}, true
	}
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
		return map[string]any{"type": "image", "source": map[string]any{"type": "url", "url": url}}, true
	}
	return nil, false
}

// aiPlainText is an OpenAI content value's words.
func aiPlainText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, rawPart := range v {
			part, _ := rawPart.(map[string]any)
			if text, _ := part["text"].(string); text != "" {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(text)
			}
		}
		return b.String()
	}
	return ""
}

// aiNumber reads a JSON number (or a number a caller passed as an int).
func aiNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// aiAnthropicBody turns a whole Claude message into an OpenAI completion, so a
// caller that reads one object keeps its unmarshalling.
type aiAnthropicBody struct {
	src    io.ReadCloser
	done   bool
	buffer bytes.Buffer
}

func (b *aiAnthropicBody) Read(p []byte) (int, error) {
	if !b.done {
		raw, err := io.ReadAll(b.src)
		if err != nil {
			return 0, err
		}
		converted, cerr := aiAnthropicCompletion(raw)
		if cerr != nil {
			return 0, cerr
		}
		b.buffer.Write(converted)
		b.done = true
	}
	if b.buffer.Len() == 0 {
		return 0, io.EOF
	}
	return b.buffer.Read(p)
}

func (b *aiAnthropicBody) Close() error { return b.src.Close() }

// aiAnthropicCompletion is one Claude message as an OpenAI completion object:
// its text into choices[0].message.content, its tool_use blocks into
// tool_calls with the arguments as JSON text.
func aiAnthropicCompletion(raw []byte) ([]byte, error) {
	var answer struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, fmt.Errorf("Claude returned an unreadable answer: %w", err)
	}
	if answer.Error != nil && answer.Error.Message != "" {
		return nil, errors.New("Claude error: " + answer.Error.Message)
	}
	var text strings.Builder
	var calls []any
	for _, block := range answer.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			args := "{}"
			if len(block.Input) > 0 && string(block.Input) != "null" {
				args = string(block.Input)
			}
			calls = append(calls, map[string]any{
				"id": block.ID, "type": "function",
				"function": map[string]any{"name": block.Name, "arguments": args},
			})
		}
	}
	message := map[string]any{"content": text.String()}
	if len(calls) > 0 {
		message["tool_calls"] = calls
	}
	out, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"message": message}},
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// aiAnthropicStreamReader reads Claude's event stream and writes OpenAI-style
// "data:" chunks, so chatReadGroqStream reads both providers unchanged.
type aiAnthropicStreamReader struct {
	body io.ReadCloser
	src  *bufio.Reader
	out  bytes.Buffer
	end  bool
}

func (s *aiAnthropicStreamReader) Close() error { return s.body.Close() }

func (s *aiAnthropicStreamReader) Read(p []byte) (int, error) {
	for s.out.Len() == 0 && !s.end {
		line, err := s.src.ReadString('\n')
		s.absorb(line)
		if err != nil {
			if !s.end {
				s.end = true
				s.out.WriteString("data: [DONE]\n\n")
			}
		}
	}
	if s.out.Len() == 0 {
		return 0, io.EOF
	}
	return s.out.Read(p)
}

// absorb handles one line of Claude's stream: its text deltas become OpenAI
// chunks, a message_stop ends the stream, and an error event is passed on in
// the shape the reader already words.
func (s *aiAnthropicStreamReader) absorb(line string) {
	line = strings.TrimSpace(line)
	if line == "" || !strings.HasPrefix(line, "data:") {
		return
	}
	data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if data == "" || data == "[DONE]" {
		return
	}
	var event struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(data), &event) != nil {
		return
	}
	switch event.Type {
	case "content_block_delta":
		if event.Delta.Text == "" {
			return
		}
		encoded, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"delta": map[string]any{"content": event.Delta.Text}}},
		})
		if err != nil {
			return
		}
		s.out.WriteString("data: ")
		s.out.Write(encoded)
		s.out.WriteString("\n\n")
	case "message_stop":
		s.out.WriteString("data: [DONE]\n\n")
		s.end = true
	case "error":
		msg := "Claude error"
		if event.Error != nil && event.Error.Message != "" {
			msg = event.Error.Message
		}
		encoded, err := json.Marshal(map[string]any{"error": map[string]any{"message": msg}})
		if err == nil {
			s.out.WriteString("data: ")
			s.out.Write(encoded)
			s.out.WriteString("\n\n")
		}
		s.end = true
	}
}

// aiErrorNamed is groqErrorFromResponse with the provider's own name in the
// sentence, so a refusal from OpenAI does not read as Groq's.
func aiErrorNamed(name string, status int, body []byte) *groqError {
	apiMsg := ""
	var payload struct {
		Error struct {
			Message string `json:"message"`
			Code    string `json:"code"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil {
		apiMsg = strings.TrimSpace(payload.Error.Message)
	}
	modelErr := status == http.StatusNotFound ||
		(status == http.StatusBadRequest &&
			(strings.Contains(strings.ToLower(apiMsg), "model") ||
				strings.Contains(strings.ToLower(apiMsg), "decommission") ||
				strings.Contains(strings.ToLower(apiMsg), "not found")))
	var msg string
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		msg = name + " rejected the API key. Check it in Settings → General."
	case status == http.StatusTooManyRequests:
		msg = name + " rate limit reached. Wait a moment and try again."
	case modelErr:
		msg = name + " model unavailable: " + apiMsg
	case status >= 500:
		msg = fmt.Sprintf("%s is unavailable right now (HTTP %d).", name, status)
	case apiMsg != "":
		msg = name + " error: " + apiMsg
	default:
		msg = fmt.Sprintf("%s error: HTTP %d", name, status)
	}
	return &groqError{status: status, msg: msg, model: modelErr}
}
