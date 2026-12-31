package main

// aiproviders_test.go — the provider table, and Claude's Messages API read and
// written in the OpenAI shape the app already speaks (aiproviders.go).

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every provider has a key setting, a URL and a model, and no two share an id.
func TestAIProviderTable(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range aiProviderList {
		if p.ID == "" || p.Name == "" || p.KeyLabel == "" || p.Endpoint == "" || p.DefaultModel == "" {
			t.Fatalf("provider %q is incomplete: %+v", p.ID, p)
		}
		if seen[p.ID] {
			t.Fatalf("provider id %q twice", p.ID)
		}
		seen[p.ID] = true
		if !strings.Contains(p.KeySetting, "api_key") {
			t.Fatalf("provider %q's key setting %q is not sealed by the secret store", p.ID, p.KeySetting)
		}
		if !strings.HasPrefix(p.KeyURL, "https://") {
			t.Fatalf("provider %q's key URL %q", p.ID, p.KeyURL)
		}
		if p.Family != aiFamilyOpenAI && p.Family != aiFamilyAnthropic && p.Family != aiFamilyPerchance {
			t.Fatalf("provider %q has family %q", p.ID, p.Family)
		}
	}
	for _, id := range []string{aiGroqID, "openai", "anthropic", "google", "qwen", "openrouter", "deepseek", "mistral", aiPerchanceID} {
		if _, ok := aiProviderFor(id); !ok {
			t.Fatalf("provider %q missing", id)
		}
	}
	if p, _ := aiProviderFor(aiPerchanceID); !p.NoTools || p.VisionModel != "" {
		t.Fatalf("Perchance can take tools or see pictures: %+v", p)
	}
	if p, _ := aiProviderFor(aiGroqID); p.DefaultModel != groqDefaultModel {
		t.Fatalf("Groq's default model is %q, want %q", p.DefaultModel, groqDefaultModel)
	}
}

// The choice is read from the config, unknown ids fall back to Groq, and a
// non-Groq provider asks one model.
func TestAIProviderChoice(t *testing.T) {
	prev := appConfig
	defer func() { appConfig = prev }()
	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{}
	if got := aiProviderNow().ID; got != aiGroqID {
		t.Fatalf("no choice = %q, want Groq", got)
	}
	appConfig.Variables.Custom[aiProviderSetting] = "not-a-provider"
	if got := aiProviderNow().ID; got != aiGroqID {
		t.Fatalf("unknown choice = %q, want Groq", got)
	}
	appConfig.Variables.Custom[aiProviderSetting] = "anthropic"
	if got := aiProviderNow().ID; got != "anthropic" {
		t.Fatalf("choice = %q, want anthropic", got)
	}
	if got := aiModelsNow(); len(got) != 1 || got[0] != "claude-3-5-haiku-latest" {
		t.Fatalf("Claude's models = %v", got)
	}
	// A saved model replaces the default, per provider.
	appConfig.Variables.Custom["ai_model_anthropic"] = "claude-sonnet-4"
	if got := aiModelsNow(); len(got) != 1 || got[0] != "claude-sonnet-4" {
		t.Fatalf("Claude's chosen model = %v", got)
	}
	// The key row is provider-neutral (the catalogue is built once); its live
	// detail and its sheet name the provider.
	row := groqKeyRow()
	if row.Label != "AI API key" {
		t.Fatalf("key row label = %q", row.Label)
	}
	if detail := row.Detail(appConfig); !strings.HasPrefix(detail, "Claude · ") {
		t.Fatalf("key row detail = %q", detail)
	}
	if label := aiProviderNow().KeyLabel; label != "Claude API key" {
		t.Fatalf("sheet label = %q", label)
	}
	if hint := aiKeyHint("sk-ant-1234"); hint != "••••1234" {
		t.Fatalf("hint = %q", hint)
	}
}

// The General rows: Groq first, the provider row above the key row.
func TestAIProviderRowsInSettings(t *testing.T) {
	prev := appConfig
	defer func() { appConfig = prev }()
	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{}
	var ids []string
	for _, sec := range setSections() {
		if sec.ID != "general" {
			continue
		}
		for _, row := range sec.Rows {
			ids = append(ids, row.ID)
		}
	}
	at := func(id string) int {
		for i, have := range ids {
			if have == id {
				return i
			}
		}
		return -1
	}
	if at(aiProviderRowID) < 0 || at(groqKeyRowID) < 0 {
		t.Fatalf("General rows = %v", ids)
	}
	if at(aiProviderRowID) > at(groqKeyRowID) {
		t.Fatalf("the provider row %d is below the key row %d", at(aiProviderRowID), at(groqKeyRowID))
	}
	opts := aiProviderOptions()
	if len(opts) != len(aiProviderList) || opts[0].Value != aiGroqID {
		t.Fatalf("provider options = %v", opts)
	}
}

// An OpenAI payload becomes Claude's: system hoisted, pictures as image blocks,
// tool results as tool_result, tools as input_schema, max tokens named.
func TestAIAnthropicRequest(t *testing.T) {
	payload := map[string]any{
		"model":                 "claude-x",
		"max_completion_tokens": float64(300),
		"stream":                true,
		"messages": []any{
			map[string]any{"role": "system", "content": "You are Juka."},
			map[string]any{"role": "user", "content": "What is this?"},
			map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
				map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "list_games", "arguments": `{"limit":2}`}},
			}},
			map[string]any{"role": "tool", "tool_call_id": "call_1", "content": "two games"},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": "and this?"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64,QUJD"}},
			}},
		},
		"tools": []any{map[string]any{"type": "function", "function": map[string]any{
			"name": "list_games", "description": "Lists games", "parameters": map[string]any{"type": "object"},
		}}},
		"tool_choice": "auto",
	}
	out, err := aiAnthropicRequest(payload, aiProviderNow())
	if err != nil {
		t.Fatal(err)
	}
	if out["system"] != "You are Juka." || out["max_tokens"] != 300 || out["stream"] != true {
		t.Fatalf("request head = %v", out)
	}
	// Claude wants alternating roles: the tool result and the next question
	// are one user turn.
	msgs, _ := out["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages = %d: %v", len(msgs), msgs)
	}
	asst, _ := msgs[1].(map[string]any)
	blocks, _ := asst["content"].([]any)
	if len(blocks) != 1 {
		t.Fatalf("assistant blocks = %v", blocks)
	}
	use, _ := blocks[0].(map[string]any)
	if use["type"] != "tool_use" || use["name"] != "list_games" || use["id"] != "call_1" {
		t.Fatalf("tool_use block = %v", use)
	}
	if input, _ := use["input"].(map[string]any); input["limit"] != float64(2) {
		t.Fatalf("tool input = %v", use["input"])
	}
	last, _ := msgs[2].(map[string]any)
	lastBlocks, _ := last["content"].([]any)
	if len(lastBlocks) != 3 {
		t.Fatalf("last turn blocks = %v", lastBlocks)
	}
	result, _ := lastBlocks[0].(map[string]any)
	if last["role"] != "user" || result["type"] != "tool_result" || result["tool_use_id"] != "call_1" {
		t.Fatalf("tool result = %v", last)
	}
	image, _ := lastBlocks[2].(map[string]any)
	source, _ := image["source"].(map[string]any)
	if image["type"] != "image" || source["type"] != "base64" || source["media_type"] != "image/jpeg" || source["data"] != "QUJD" {
		t.Fatalf("image block = %v", image)
	}
	tools, _ := out["tools"].([]any)
	firstTool, _ := tools[0].(map[string]any)
	if firstTool["name"] != "list_games" || firstTool["input_schema"] == nil {
		t.Fatalf("tools = %v", tools)
	}
	if choice, _ := out["tool_choice"].(map[string]any); choice["type"] != "auto" {
		t.Fatalf("tool_choice = %v", out["tool_choice"])
	}
}

// A Claude message becomes an OpenAI completion: text, and tool calls with
// their arguments as JSON text.
func TestAIAnthropicCompletionShape(t *testing.T) {
	raw := []byte(`{"content":[{"type":"text","text":"Let me look."},` +
		`{"type":"tool_use","id":"toolu_1","name":"list_games","input":{"limit":2}}]}`)
	out, err := aiAnthropicCompletion(raw)
	if err != nil {
		t.Fatal(err)
	}
	var resp aiChatResp
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("choices = %+v", resp)
	}
	msg := resp.Choices[0].Message
	if msg.Content != "Let me look." || len(msg.ToolCalls) != 1 {
		t.Fatalf("message = %+v", msg)
	}
	call := msg.ToolCalls[0]
	if call.ID != "toolu_1" || call.Type != "function" || call.Function.Name != "list_games" || call.Function.Arguments != `{"limit":2}` {
		t.Fatalf("tool call = %+v", call)
	}
}

// Claude's event stream reads as the OpenAI stream the chat already parses:
// its text deltas arrive in order, and message_stop ends it.
func TestAIAnthropicStreamReadsAsOpenAI(t *testing.T) {
	sse := "event: message_start\ndata: {\"type\":\"message_start\"}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello\"}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\" world\"}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	reader := &aiAnthropicStreamReader{body: io.NopCloser(strings.NewReader(sse)), src: bufio.NewReader(strings.NewReader(sse))}
	var seen []string
	reply, err := chatReadGroqStream(reader, func(partial string) { seen = append(seen, partial) })
	if err != nil {
		t.Fatal(err)
	}
	if reply != "Hello world" {
		t.Fatalf("reply = %q", reply)
	}
	if len(seen) != 2 || seen[1] != "Hello world" {
		t.Fatalf("deltas = %v", seen)
	}
	// An error event is worded by the reader, not silently dropped.
	errSSE := "event: error\ndata: {\"type\":\"error\",\"error\":{\"message\":\"overloaded\"}}\n\n"
	errReader := &aiAnthropicStreamReader{body: io.NopCloser(strings.NewReader(errSSE)), src: bufio.NewReader(strings.NewReader(errSSE))}
	if _, err := chatReadGroqStream(errReader, nil); err == nil || !strings.Contains(err.Error(), "overloaded") {
		t.Fatalf("error stream = %v", err)
	}
}

// The whole chat path with Claude chosen: the request carries Claude's headers
// and shape, and the streamed answer comes back through chatGroqAskCtx.
func TestAIChatPostClaudeEndToEnd(t *testing.T) {
	var gotPath, gotKey, gotVersion string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey, gotVersion = r.URL.Path, r.Header.Get("x-api-key"), r.Header.Get("anthropic-version")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("request body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Hi there\"}}\n\n")
		io.WriteString(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()
	prevOverride := aiEndpointOverride
	aiEndpointOverride = srv.URL
	defer func() { aiEndpointOverride = prevOverride }()
	prev := appConfig
	defer func() { appConfig = prev }()
	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{
		aiProviderSetting:   "anthropic",
		"anthropic_api_key": "sk-ant-test",
	}

	messages := []map[string]string{
		{"role": "system", "content": "You are Juka."},
		{"role": "user", "content": "Hi"},
	}
	reply, err := chatGroqAskCtx(context.Background(), "sk-ant-test", []string{"claude-3-5-haiku-latest"}, messages, nil)
	if err != nil {
		t.Fatalf("chatGroqAskCtx: %v", err)
	}
	if reply != "Hi there" {
		t.Fatalf("reply = %q", reply)
	}
	if gotPath != "/" || gotKey != "sk-ant-test" || gotVersion != aiAnthropicVersion {
		t.Fatalf("headers: path %q key %q version %q", gotPath, gotKey, gotVersion)
	}
	if gotBody["system"] != "You are Juka." || gotBody["stream"] != true || gotBody["max_tokens"] == nil {
		t.Fatalf("request body = %v", gotBody)
	}
	if _, leaked := gotBody["messages"].([]any); !leaked {
		t.Fatalf("messages = %v", gotBody["messages"])
	}
}
