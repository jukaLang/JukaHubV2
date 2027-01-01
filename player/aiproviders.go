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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	mathrand "math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

const (
	// aiProviderSetting is Settings → General → "AI provider": the id of the
	// provider that answers.
	aiProviderSetting = "ai_provider"
	// aiGroqID is Groq's id: the default, what every config before this
	// setting held, and the one provider whose key has a page of its own in
	// Settings → Voice & AI.
	aiGroqID = "groq"

	aiFamilyOpenAI     = "openai"
	aiFamilyAnthropic  = "anthropic"
	aiFamilyPerchance  = "perchance"
	aiPerchanceID      = "perchance"
	aiPerchanceModel   = "ai-text-generator"
	aiPerchanceEmbed   = "https://text-generation.perchance.org/embed?thread=0"
	aiPerchanceOrigin  = "https://text-generation.perchance.org"
	aiPerchanceUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	aiPerchanceMaxText = 26000 // characters; the generator's context is about 8600 tokens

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
	Family       string // aiFamilyOpenAI, aiFamilyAnthropic or aiFamilyPerchance
	// NoTools marks a provider whose API cannot take Juka's device tools:
	// Perchance's text generator is a plain continuation API.
	NoTools bool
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
		Endpoint: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		// Google shut gemini-2.0-flash down on 1 June 2026: every call to it
		// answers 404 "no longer available", which read as "No Google Gemini
		// model is available right now" (Juka 2026-12-13). 3.8 Flash is the
		// stable Flash model Google routes the retired 2.5 Pro to, and it
		// reads text, pictures, audio and video.
		DefaultModel: "gemini-3.8-flash",
		VisionModel:  "gemini-3.8-flash",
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
	{
		// Perchance has no public API key: its free text generator hands a
		// browser-verified userKey to the page's own JavaScript. The user
		// copies that key from the browser into Settings (see
		// docs/AI_TOOLS.md); the Perchance section below translates the chat
		// request and its stream into the OpenAI shape the rest of the app
		// reads. The generator takes no tools and sees no pictures.
		ID: aiPerchanceID, Name: "Perchance", KeyLabel: "Perchance user key", KeySetting: "perchance_api_key",
		KeyURL:       "https://perchance.org/ai-text-generator",
		KeyNote:      "On a PC: press F12 → Network → verifyUser and copy its userKey",
		Endpoint:     "https://text-generation.perchance.org/api/generate",
		DefaultModel: aiPerchanceModel,
		Family:       aiFamilyPerchance,
		NoTools:      true,
	},
}

// aiProviderTools reports whether a provider can take Juka's tool definitions.
func aiProviderTools(p aiProvider) bool { return !p.NoTools }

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

// aiKeyLabelNow is what the answering provider calls its key ("Groq API key",
// "Perchance user key"), for sentences that ask for one.
func aiKeyLabelNow() string {
	if label := strings.TrimSpace(aiProviderNow().KeyLabel); label != "" {
		return label
	}
	return aiProviderName() + " API key"
}

// aiModelSetting is where a provider's model id is stored: Groq keeps its own
// name, so configs written before this setting keep their model.
func aiModelSetting(p aiProvider) string {
	if p.ID == aiGroqID {
		return "groq_model"
	}
	return "ai_model_" + p.ID
}

// googleRetiredModels are Gemini ids Google has shut down, each with the model
// that answers in its place. A config saved before a shutdown keeps working
// without the user editing JSON (Groq's retired ids work the same way,
// normalizeGroqModel).
var googleRetiredModels = map[string]string{
	"gemini-2.0-flash":          "gemini-3.8-flash",
	"gemini-2.0-flash-001":      "gemini-3.8-flash",
	"gemini-2.0-flash-lite":     "gemini-3.5-flash-lite",
	"gemini-2.0-flash-lite-001": "gemini-3.5-flash-lite",
	"gemini-2.5-pro":            "gemini-3.8-flash",
}

// aiModelCurrent maps a retired model id onto the one that answers in its
// place for that provider.
func aiModelCurrent(p aiProvider, model string) string {
	if p.ID != "google" || model == "" {
		return model
	}
	if replacement, ok := googleRetiredModels[strings.ToLower(model)]; ok {
		logDebug("ai", "model %q was retired; using %q", model, replacement)
		return replacement
	}
	return model
}

// aiModelFrom is a provider's configured model, or its default.
func aiModelFrom(c *Config, p aiProvider) string {
	if c != nil && c.Variables.Custom != nil {
		if v, ok := c.Variables.Custom[aiModelSetting(p)].(string); ok {
			if m := strings.TrimSpace(v); m != "" {
				return aiModelCurrent(p, m)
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

// aiKeyProblem says why a saved key is unusable when one is stored but this
// device cannot open it (sealed on another device, corrupt, or the wrong key
// material). "" when there is no stored key or it opens. The settings row
// shows this instead of the misleading "Not set", so a key that was entered
// is not silently forgotten after a move or a restore.
func aiKeyProblem(c *Config, p aiProvider) string {
	if c == nil || c.Variables.Custom == nil {
		return ""
	}
	for _, name := range aiKeySettingNames(p) {
		v, ok := c.Variables.Custom[name].(string)
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(v), "ENC:") {
			if aiKeyHasControl(v) {
				return "The saved key has a line break or a control character - enter it again"
			}
			return ""
		}
		plain, err := DecryptAPIToken(v, name)
		if err != nil {
			return "The saved key can't be read on this device - enter it again"
		}
		if aiKeyHasControl(plain) {
			return "The saved key has a line break or a control character - enter it again"
		}
		return ""
	}
	return ""
}

// aiCleanKey trims what a keyboard or clipboard pastes (spaces, a line break,
// quotes copied along) and refuses what cannot be a key. Every key goes into
// an HTTP header, so a control character must never reach one; this is also
// what keeps a paste of a whole web page from crashing a request later.
func aiCleanKey(p aiProvider, raw string) (string, error) {
	key := strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), "\"'`"))
	if p.Family == aiFamilyPerchance {
		// People copy whatever Perchance shows them: the key, the whole
		// verifyUser reply, or a generate URL. Take the key out of it.
		key = aiPerchanceUserKey(key)
	}
	label := strings.TrimSpace(p.KeyLabel)
	if label == "" {
		label = "API key"
	}
	if key == "" {
		return "", fmt.Errorf("paste your %s first", label)
	}
	if len(key) > 8192 {
		return "", fmt.Errorf("that is too long to be a %s - copy just the key", label)
	}
	for _, r := range key {
		if r == 0x7f || r < 0x20 {
			return "", fmt.Errorf("the %s has a line break or a control character in it - copy it again", label)
		}
		if r == ' ' || r == '\t' {
			return "", fmt.Errorf("the %s has spaces in it - copy it again", label)
		}
	}
	return key, nil
}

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
	runes := []rune(key)
	if len(runes) <= 4 {
		return "••••"
	}
	return "••••" + string(runes[len(runes)-4:])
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

// aiKeyHasControl reports whether a key carries a character that cannot go in
// an HTTP header: a line break, a tab or another control character.
func aiKeyHasControl(key string) bool {
	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// aiChatKeyProblem checks a key before it goes into a request: a missing key,
// or one carrying a line break (a config edited by hand, a value that cannot
// be read on this device), would otherwise become a request the provider
// rejects or a vague net/http header error. The sentence it returns is one the
// chat bubble can show.
func aiChatKeyProblem(p aiProvider, key string) error {
	label := strings.TrimSpace(p.KeyLabel)
	if label == "" {
		label = p.Name + " API key"
	}
	if strings.TrimSpace(key) == "" {
		return &groqError{msg: "Add your " + label + " in Settings → General first."}
	}
	if aiKeyHasControl(key) {
		return &groqError{msg: "The saved " + label + " has a line break or a control character - enter it again in Settings → General."}
	}
	return nil
}

// aiChatPost sends one OpenAI-shaped chat request to the provider p with key.
// openAIJSON is the payload as every caller in this app builds it. For a
// provider that speaks another API the request is translated here, and the
// response body is handed back as the OpenAI shape the readers expect — a
// stream of "data:" events when streaming, one completion object when not.
func aiChatPost(ctx context.Context, client *http.Client, key string, p aiProvider, openAIJSON []byte) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := aiChatKeyProblem(p, key); err != nil {
		return nil, err
	}
	key = strings.TrimSpace(key)
	if p.Family == aiFamilyPerchance {
		key = aiPerchanceFreshKeyFor(key)
	}
	endpoint := aiEndpointFor(p)
	body := openAIJSON
	headers := map[string]string{"Content-Type": "application/json"}
	switch p.Family {
	case aiFamilyPerchance:
		converted, err := aiPerchanceRequest(openAIJSON, p)
		if err != nil {
			return nil, err
		}
		body = converted
		endpoint = aiPerchanceURL(p, key)
		// Perchance's endpoint sits behind Cloudflare and wants the headers
		// its own embed sends; there is no Authorization header.
		headers["Accept"] = "*/*"
		headers["Origin"] = aiPerchanceOrigin
		headers["Referer"] = aiPerchanceEmbed
		headers["User-Agent"] = aiPerchanceUA
	case aiFamilyAnthropic:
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
	default:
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
	if p.Family != aiFamilyPerchance {
		if stream, _ := aiPayloadStream(openAIJSON); stream {
			req.Header.Set("Accept", "text/event-stream")
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s request failed: %w", p.Name, err)
	}
	if p.Family == aiFamilyPerchance {
		// The generator hands back a fresher userKey on the answer; the next
		// request uses it, so a key that rotates does not need another copy
		// from the browser.
		aiPerchanceRememberFreshKey(key, resp.Header.Get("x-new-user-key"))
		if strings.TrimSpace(resp.Header.Get("x-should-reverify")) != "" {
			logDebug("perchance", "the server asks for reverification: a fresh user key may be needed later")
		}
	}
	if resp.StatusCode == http.StatusOK {
		switch p.Family {
		case aiFamilyAnthropic:
			if stream, _ := aiPayloadStream(openAIJSON); stream {
				body := resp.Body
				resp.Body = &aiAnthropicStreamReader{body: body, src: bufio.NewReaderSize(body, 16<<10)}
			} else {
				resp.Body = &aiAnthropicBody{src: resp.Body}
			}
		case aiFamilyPerchance:
			if stream, _ := aiPayloadStream(openAIJSON); stream {
				resp.Body = &aiPerchanceStreamReader{body: resp.Body, src: bufio.NewReaderSize(resp.Body, 16<<10)}
			} else {
				resp.Body = &aiPerchanceWholeBody{src: resp.Body}
			}
		}
	}
	return resp, nil
}

// ── Perchance's text generator, in JukaHub's OpenAI shape ────────────────

// aiPerchanceBrowserID is the id the endpoint calls a browser: 32 hex
// characters, made once per run as Perchance's own client makes it.
var (
	aiPerchanceBrowserOnce sync.Once
	aiPerchanceBrowserID   string
)

func aiPerchanceBrowserIDNow() string {
	aiPerchanceBrowserOnce.Do(func() {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err == nil {
			aiPerchanceBrowserID = hex.EncodeToString(buf)
		} else {
			aiPerchanceBrowserID = fmt.Sprintf("%032x", mathrand.Uint64())
		}
	})
	return aiPerchanceBrowserID
}

// The generator's answer carries x-new-user-key when it refreshes the key.
// Keep it in memory for the next request; a key the user pastes later wins.
var (
	aiPerchanceFreshMu   sync.Mutex
	aiPerchanceFreshKey  string
	aiPerchanceFreshRoot string
)

// aiPerchanceFreshKeyFor is the key a request should use: the freshest one the
// server sent for the stored key, or the key itself. A key the user pasted
// since the last request starts a new chain.
func aiPerchanceFreshKeyFor(key string) string {
	key = strings.TrimSpace(key)
	aiPerchanceFreshMu.Lock()
	defer aiPerchanceFreshMu.Unlock()
	if aiPerchanceFreshKey != "" && (key == "" || key == aiPerchanceFreshRoot || key == aiPerchanceFreshKey) {
		return aiPerchanceFreshKey
	}
	if key != "" {
		// Neither the stored key nor the server's newer one: the user typed a
		// new key, so the old chain no longer applies.
		aiPerchanceFreshKey, aiPerchanceFreshRoot = "", key
	}
	return key
}

// aiPerchanceForgetFreshKey drops the server's newer key when the user removes
// the stored one: a removed key must not keep answering from memory.
func aiPerchanceForgetFreshKey() {
	aiPerchanceFreshMu.Lock()
	aiPerchanceFreshKey, aiPerchanceFreshRoot = "", ""
	aiPerchanceFreshMu.Unlock()
}

// aiPerchanceRememberFreshKey stores the server's newer key for used. The
// chain keeps the key it started from, so the stored key keeps finding it
// after the server refreshes more than once.
func aiPerchanceRememberFreshKey(used, next string) {
	used, next = strings.TrimSpace(used), strings.TrimSpace(next)
	if next == "" || next == used || aiKeyHasControl(next) {
		return
	}
	aiPerchanceFreshMu.Lock()
	if aiPerchanceFreshKey == "" {
		aiPerchanceFreshRoot = used
	}
	aiPerchanceFreshKey = next
	aiPerchanceFreshMu.Unlock()
}

// aiPerchanceURL is the generate request's URL: the provider's endpoint plus
// the query its embed sends. The key is the browser-verified userKey.
func aiPerchanceURL(p aiProvider, key string) string {
	base := aiEndpointFor(p)
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	q := u.Query()
	q.Set("browserId", aiPerchanceBrowserIDNow())
	q.Set("userKey", strings.TrimSpace(key))
	q.Set("thread", "0")
	q.Set("requestId", "aiTextCompletion"+strconv.FormatInt(mathrand.Int63n(1<<30), 10))
	q.Set("__cacheBust", strconv.FormatFloat(mathrand.Float64(), 'f', 16, 64))
	u.RawQuery = q.Encode()
	return u.String()
}

// aiPerchanceRequest turns an OpenAI chat payload into the generator's body:
// one instruction, made from the system prompt and the conversation so far,
// ending in the assistant's turn.
func aiPerchanceRequest(openAIJSON []byte, p aiProvider) ([]byte, error) {
	var payload map[string]any
	if err := json.Unmarshal(openAIJSON, &payload); err != nil {
		return nil, fmt.Errorf("%s request: %w", p.Name, err)
	}
	instruction := aiPerchanceInstruction(payload)
	body := map[string]any{
		"generatorName":          aiPerchanceModel,
		"instruction":            instruction,
		"instructionTokenCount":  aiPerchanceTokens(instruction),
		"startWith":              "",
		"startWithTokenCount":    1,
		"stopSequences":          []string{"\nUser:", "\n\nUser:", "\nSystem:", "\n\nSystem:"},
		"didMiddleOut":           false,
		"middleOutSizeAnalytics": map[string]any{},
	}
	return json.Marshal(body)
}

// aiPerchanceInstruction flattens the OpenAI messages into the transcript a
// completion model continues: system text first, then the speakers.
func aiPerchanceInstruction(payload map[string]any) string {
	var system, turns []string
	for _, raw := range aiStrings(payload["messages"]) {
		m, _ := raw.(map[string]any)
		if m == nil {
			continue
		}
		role, _ := m["role"].(string)
		text := strings.TrimSpace(aiPlainText(m["content"]))
		if text == "" {
			continue
		}
		switch role {
		case "system", "developer":
			system = append(system, text)
		case "assistant":
			turns = append(turns, "Assistant: "+text)
		case "tool":
			turns = append(turns, "Tool result: "+text)
		default:
			turns = append(turns, "User: "+text)
		}
	}
	var b strings.Builder
	if len(system) > 0 {
		b.WriteString(strings.Join(system, "\n\n"))
		b.WriteString("\n\n")
	}
	b.WriteString("Continue this conversation as the assistant. Reply with the assistant's next message only.\n\n")
	b.WriteString(strings.Join(turns, "\n\n"))
	if b.Len() == 0 {
		b.WriteString("Hello")
	}
	b.WriteString("\n\nAssistant:")
	return aiPerchanceClip(b.String())
}

// aiStrings is a JSON array as its elements; a single value is one element.
func aiStrings(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	if v == nil {
		return nil
	}
	return []any{v}
}

// aiPerchanceTokens estimates a prompt's token count the way the endpoint's
// own client does when its tokenizer cannot load.
func aiPerchanceTokens(s string) int {
	n := int(math.Ceil(float64(len(s)) / 4))
	if n < 1 {
		n = 1
	}
	return n
}

// aiPerchanceUserKey finds the user key in what people copy from Perchance:
// the key itself, the verifyUser reply ({"status":"success","userKey":"…"}),
// or a generate URL that carries ?userKey=…. Every other input is returned
// as it came, so a missing key still reads as missing.
func aiPerchanceUserKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "{") {
		var reply struct {
			UserKey string `json:"userKey"`
		}
		if json.Unmarshal([]byte(raw), &reply) == nil {
			// A reply without a key is an error page, not a key.
			return strings.TrimSpace(reply.UserKey)
		}
	}
	if strings.Contains(raw, "userKey=") {
		query := raw
		if i := strings.Index(query, "?"); i >= 0 {
			query = query[i+1:]
		}
		if values, err := url.ParseQuery(query); err == nil {
			if key := strings.TrimSpace(values.Get("userKey")); key != "" {
				return key
			}
		}
	}
	return raw
}

// aiPerchanceClip keeps the start and the most recent end of a prompt that is
// longer than the generator's context, with a visible marker where the middle
// went.
func aiPerchanceClip(s string) string {
	const marker = "\n\n[...]\n\n"
	if len(s) <= aiPerchanceMaxText {
		return s
	}
	// Count characters, not bytes: slicing a UTF-8 string by a byte budget
	// could cut a rune in half and send invalid text to the generator.
	runes := []rune(s)
	if len(runes) <= aiPerchanceMaxText {
		return s
	}
	keep := aiPerchanceMaxText - len(marker)
	head := keep / 3
	tail := keep - head
	return string(runes[:head]) + marker + string(runes[len(runes)-tail:])
}

// aiPerchanceEvent reads one line of the generator's stream. text is a chunk
// of the answer, errMsg is a failure the stream reported, and done says the
// server ended it.
func aiPerchanceEvent(line string) (text, errMsg string, done bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", "", false
	}
	if rest, ok := strings.CutPrefix(line, "t:"); ok {
		var chunk string
		if json.Unmarshal([]byte(strings.TrimSpace(rest)), &chunk) == nil {
			return chunk, "", false
		}
		return "", "", false
	}
	if rest, ok := strings.CutPrefix(line, "data:"); ok {
		data := strings.TrimSpace(rest)
		if data == "" {
			return "", "", false
		}
		if data == "[DONE]" {
			return "", "", true
		}
		var event struct {
			Text    string          `json:"text"`
			Status  string          `json:"status"`
			Message string          `json:"message"`
			Error   json.RawMessage `json:"error"`
		}
		if json.Unmarshal([]byte(data), &event) != nil {
			return "", "", false
		}
		if event.Text != "" {
			return event.Text, "", false
		}
		if event.Status != "" && event.Status != "success" {
			return "", aiPerchanceStatusMessage(event.Status, event.Message), false
		}
		if len(event.Error) > 0 && string(event.Error) != "null" {
			var msg string
			if json.Unmarshal(event.Error, &msg) == nil && msg != "" {
				return "", msg, true
			}
			var object struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(event.Error, &object) == nil && object.Message != "" {
				return "", object.Message, true
			}
		}
	}
	return "", "", false
}

// aiPerchanceStatusMessage words the generator's short statuses for the chat
// bubble. An expired key is the common one: the userKey lasts only as long as
// Perchance's verification does.
func aiPerchanceStatusMessage(status, message string) string {
	if strings.TrimSpace(message) != "" {
		return "Perchance: " + strings.TrimSpace(message)
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "invalid_key", "failed_verification", "not_verified":
		return "Perchance needs a fresh user key: open perchance.org/ai-text-generator, generate once, then copy its user key into Settings → General"
	case "client_update_required", "invalid_browser_id":
		return "Perchance wants its page reloaded: open perchance.org/ai-text-generator again and copy a fresh user key"
	case "too_many_requests", "rate_limited":
		return "Perchance is busy right now - wait a moment and try again"
	case "waiting_room":
		return "Perchance is busy right now - wait a moment and try again"
	}
	return "Perchance error: " + status
}

// aiPerchanceStreamReader turns the generator's "t:" lines into the OpenAI
// "data:" events chatReadGroqStream already reads.
type aiPerchanceStreamReader struct {
	body    io.ReadCloser
	src     *bufio.Reader
	out     bytes.Buffer
	end     bool
	sawText bool
}

func (s *aiPerchanceStreamReader) Close() error { return s.body.Close() }

func (s *aiPerchanceStreamReader) Read(p []byte) (int, error) {
	for s.out.Len() == 0 && !s.end {
		line, err := s.src.ReadString('\n')
		if text, errMsg, done := aiPerchanceEvent(line); errMsg != "" {
			s.writeError(errMsg)
		} else if done {
			s.end = true
		} else if text != "" {
			s.writeText(text)
		}
		if err != nil {
			if !s.end {
				s.end = true
				s.out.WriteString("data: [DONE]\n\n")
			}
			break
		}
	}
	if s.out.Len() == 0 {
		return 0, io.EOF
	}
	return s.out.Read(p)
}

func (s *aiPerchanceStreamReader) writeText(text string) {
	if !s.sawText {
		s.sawText = true
		text = strings.TrimLeft(text, " \t\r\n")
		for _, prefix := range []string{"Assistant:", "assistant:"} {
			if strings.HasPrefix(text, prefix) {
				text = strings.TrimLeft(text[len(prefix):], " \t\r\n")
				break
			}
		}
	}
	if text == "" {
		return
	}
	encoded, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"delta": map[string]any{"content": text}}},
	})
	if err != nil {
		return
	}
	s.out.WriteString("data: ")
	s.out.Write(encoded)
	s.out.WriteString("\n\n")
}

func (s *aiPerchanceStreamReader) writeError(msg string) {
	encoded, err := json.Marshal(map[string]any{"error": map[string]any{"message": msg}})
	if err == nil {
		s.out.WriteString("data: ")
		s.out.Write(encoded)
		s.out.WriteString("\n\n")
	}
	s.end = true
}

// aiPerchanceWholeBody turns a non-streamed request's generator stream into
// one OpenAI completion object, so a caller that reads a whole body works.
type aiPerchanceWholeBody struct {
	src  io.ReadCloser
	done bool
	buf  bytes.Buffer
}

func (b *aiPerchanceWholeBody) Close() error { return b.src.Close() }

func (b *aiPerchanceWholeBody) Read(p []byte) (int, error) {
	if !b.done {
		raw, err := io.ReadAll(b.src)
		if err != nil {
			return 0, err
		}
		text, perr := aiPerchanceText(raw)
		if perr != nil {
			return 0, perr
		}
		encoded, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": text}}},
		})
		if err != nil {
			return 0, err
		}
		b.buf.Write(encoded)
		b.done = true
	}
	if b.buf.Len() == 0 {
		return 0, io.EOF
	}
	return b.buf.Read(p)
}

// aiPerchanceText reads a whole generator stream into its answer.
func aiPerchanceText(raw []byte) (string, error) {
	var b strings.Builder
	sawText := false
	for _, line := range strings.Split(string(raw), "\n") {
		text, errMsg, _ := aiPerchanceEvent(line)
		if errMsg != "" {
			return b.String(), errors.New(errMsg)
		}
		if text == "" {
			continue
		}
		if !sawText {
			sawText = true
			text = strings.TrimLeft(text, " \t\r\n")
			text = strings.TrimPrefix(text, "Assistant:")
			text = strings.TrimPrefix(text, "assistant:")
			text = strings.TrimLeft(text, " \t\r\n")
		}
		b.WriteString(text)
	}
	if strings.TrimSpace(b.String()) == "" {
		return "", errors.New("Perchance sent no answer")
	}
	return b.String(), nil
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

// aiChatError reads a completed response into an AI failure the callers
// already word (groqError), whatever the provider's error shape.
func aiChatError(p aiProvider, status int, body []byte) *groqError {
	if p.Family == aiFamilyPerchance {
		return aiPerchanceError(p, status, body)
	}
	return aiErrorNamed(p.Name, status, body)
}

// aiPerchanceError words the generator's refusals. Its bodies are a short
// JSON status, not the OpenAI error object, and an expired user key is the
// one people meet: Perchance's verification does not last forever.
func aiPerchanceError(p aiProvider, status int, body []byte) *groqError {
	var payload struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Error   json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(body, &payload)
	msg := strings.TrimSpace(payload.Message)
	switch {
	case strings.EqualFold(payload.Status, "invalid_key"),
		strings.EqualFold(payload.Status, "failed_verification"),
		strings.EqualFold(payload.Status, "not_verified"):
		msg = "Perchance needs a fresh user key: open perchance.org/ai-text-generator, generate once, then copy its user key into Settings → General"
	case strings.EqualFold(payload.Status, "client_update_required"),
		strings.EqualFold(payload.Status, "invalid_browser_id"):
		msg = "Perchance wants its page reloaded: open perchance.org/ai-text-generator again and copy a fresh user key"
	case strings.EqualFold(payload.Status, "too_many_requests"),
		strings.EqualFold(payload.Status, "rate_limited"),
		strings.EqualFold(payload.Status, "waiting_room"),
		status == http.StatusTooManyRequests:
		msg = "Perchance is busy right now - wait a moment and try again"
	case strings.EqualFold(payload.Status, "content_policy_violation"):
		msg = "Perchance refused that request - try asking it another way"
	case msg != "":
		// The status object already said why.
	case payload.Status != "" && !strings.EqualFold(payload.Status, "success"):
		msg = aiPerchanceStatusMessage(payload.Status, "")
	case len(payload.Error) > 0 && string(payload.Error) != "null":
		var text string
		if json.Unmarshal(payload.Error, &text) == nil && strings.TrimSpace(text) != "" {
			msg = "Perchance error: " + strings.TrimSpace(text)
		} else {
			var object struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(payload.Error, &object) == nil && object.Message != "" {
				msg = "Perchance error: " + object.Message
			}
		}
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		// A Cloudflare challenge is an HTML page, not a refused key: telling
		// the user to find a new key would not help.
		if strings.HasPrefix(strings.TrimSpace(string(body)), "<") {
			msg = fmt.Sprintf("Perchance is blocking this network right now (Cloudflare answered HTTP %d) - try again later", status)
		} else {
			msg = fmt.Sprintf("Perchance refused the request (HTTP %d) - try again later; if it repeats, enter a fresh user key in Settings → General", status)
		}
	case status >= 500:
		msg = fmt.Sprintf("Perchance is unavailable right now (HTTP %d).", status)
	default:
		msg = fmt.Sprintf("Perchance error: HTTP %d", status)
	}
	return &groqError{status: status, msg: msg}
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

// writeChunk emits one OpenAI-style "data:" delta chunk.
func (s *aiAnthropicStreamReader) writeChunk(delta map[string]any) {
	encoded, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"delta": delta}},
	})
	if err != nil {
		return
	}
	s.out.WriteString("data: ")
	s.out.Write(encoded)
	s.out.WriteString("\n\n")
}

// absorb handles one line of Claude's stream: its text deltas become OpenAI
// chunks, a tool_use block becomes tool_call deltas (the same shape an
// OpenAI-compatible provider streams), a message_stop ends the stream, and an
// error event is passed on in the shape the reader already words.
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
		Type         string `json:"type"`
		Index        int    `json:"index"`
		ContentBlock struct {
			Type string `json:"type"`
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"content_block"`
		Delta struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			PartialJSON string `json:"partial_json"`
		} `json:"delta"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(data), &event) != nil {
		return
	}
	switch event.Type {
	case "content_block_start":
		if event.ContentBlock.Type != "tool_use" || event.ContentBlock.Name == "" {
			return
		}
		s.writeChunk(map[string]any{"tool_calls": []any{map[string]any{
			"index": event.Index, "id": event.ContentBlock.ID, "type": "function",
			"function": map[string]any{"name": event.ContentBlock.Name, "arguments": ""},
		}}})
	case "content_block_delta":
		switch event.Delta.Type {
		case "input_json_delta":
			if event.Delta.PartialJSON == "" {
				return
			}
			s.writeChunk(map[string]any{"tool_calls": []any{map[string]any{
				"index":    event.Index,
				"function": map[string]any{"arguments": event.Delta.PartialJSON},
			}}})
		default:
			if event.Delta.Text == "" {
				return
			}
			s.writeChunk(map[string]any{"content": event.Delta.Text})
		}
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
