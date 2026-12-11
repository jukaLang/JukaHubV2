package main

// aiproviders_perchance_test.go — Perchance's free text generator in JukaHub's
// OpenAI shape: the request it gets, the stream it sends back, the key it needs
// and the sentences a missing, malformed or expired key produces.

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// The request names the generator, carries the transcript and ends on the
// assistant's turn, as Perchance's own client does.
func TestAIPerchanceRequestCarriesTheGenerator(t *testing.T) {
	p, _ := aiProviderFor(aiPerchanceID)
	payload, err := json.Marshal(map[string]any{
		"model":  aiPerchanceModel,
		"stream": true,
		"messages": []any{
			map[string]any{"role": "system", "content": "You are Juka."},
			map[string]any{"role": "user", "content": "Hi"},
			map[string]any{"role": "assistant", "content": "Hello!"},
			map[string]any{"role": "user", "content": "Tell me a joke"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := aiPerchanceRequest(payload, p)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		GeneratorName string   `json:"generatorName"`
		Instruction   string   `json:"instruction"`
		StartWith     string   `json:"startWith"`
		StopSequences []string `json:"stopSequences"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.GeneratorName != aiPerchanceModel {
		t.Fatalf("generatorName = %q, want %q", got.GeneratorName, aiPerchanceModel)
	}
	for _, want := range []string{
		"You are Juka.",
		"User: Hi",
		"Assistant: Hello!",
		"User: Tell me a joke",
		"Assistant:",
	} {
		if !strings.Contains(got.Instruction, want) {
			t.Fatalf("instruction %q does not contain %q", got.Instruction, want)
		}
	}
	if !strings.HasSuffix(got.Instruction, "Assistant:") {
		t.Fatalf("instruction ends %q, want the Assistant's turn", got.Instruction)
	}
	if got.StartWith != "" {
		t.Fatalf("startWith = %q, want empty", got.StartWith)
	}
	if len(got.StopSequences) == 0 {
		t.Fatal("no stop sequences: the model would answer as another speaker")
	}
}

// A prompt longer than the generator's context keeps both ends and stays valid
// UTF-8: clipping by bytes could cut a character in half.
func TestAIPerchanceClipKeepsCharactersWhole(t *testing.T) {
	long := strings.Repeat("ю", aiPerchanceMaxText+20)
	got := aiPerchanceClip(long)
	if !utf8.ValidString(got) {
		t.Fatal("clipped prompt is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(got); n > aiPerchanceMaxText {
		t.Fatalf("clipped prompt has %d characters, want at most %d", n, aiPerchanceMaxText)
	}
	if !strings.Contains(got, "[...]") || !strings.HasSuffix(got, "ю") {
		t.Fatalf("clipped prompt lost its marker or its end: %q…", got[:40])
	}
	if short := "hello"; aiPerchanceClip(short) != short {
		t.Fatal("a short prompt was changed")
	}
}

// The generator's events read as the text, a refusal, or the end of the stream.
func TestAIPerchanceEventParsing(t *testing.T) {
	cases := []struct {
		line   string
		text   string
		errMsg string
		done   bool
	}{
		{`data: {"text":"Hello"}`, "Hello", "", false},
		{`t: " world"`, " world", "", false},
		{`data: [DONE]`, "", "", true},
		{`data: {"status":"invalid_key"}`, "", "fresh user key", false},
		{`data: {"error":{"message":"boom"}}`, "", "boom", true},
		{`data: not-json`, "", "", false},
		{`event: message_start`, "", "", false},
		{``, "", "", false},
	}
	for _, c := range cases {
		text, errMsg, done := aiPerchanceEvent(c.line)
		if text != c.text || done != c.done {
			t.Fatalf("event %q = (%q, %q, %v), want (%q, _, %v)", c.line, text, errMsg, done, c.text, c.done)
		}
		if c.errMsg != "" && !strings.Contains(errMsg, c.errMsg) {
			t.Fatalf("event %q error = %q, want it to contain %q", c.line, errMsg, c.errMsg)
		}
	}
}

// The generator's stream reads as the OpenAI events the chat already parses.
func TestAIPerchanceStreamReadsAsOpenAI(t *testing.T) {
	sse := "data: {\"text\":\"Hello\"}\n\n" +
		"data: {\"text\":\" world\"}\n\n" +
		"data: [DONE]\n\n"
	reader := &aiPerchanceStreamReader{
		body: io.NopCloser(strings.NewReader(sse)),
		src:  bufio.NewReader(strings.NewReader(sse)),
	}
	var seen []string
	reply, err := chatReadGroqStream(reader, func(partial string) { seen = append(seen, partial) })
	if err != nil {
		t.Fatal(err)
	}
	if reply != "Hello world" {
		t.Fatalf("reply = %q, want %q", reply, "Hello world")
	}
	if len(seen) != 2 || seen[1] != "Hello world" {
		t.Fatalf("deltas = %v", seen)
	}

	errSSE := "data: {\"status\":\"invalid_key\"}\n\n"
	errReader := &aiPerchanceStreamReader{
		body: io.NopCloser(strings.NewReader(errSSE)),
		src:  bufio.NewReader(strings.NewReader(errSSE)),
	}
	if _, err := chatReadGroqStream(errReader, nil); err == nil || !strings.Contains(err.Error(), "fresh user key") {
		t.Fatalf("error stream = %v, want a fresh-key sentence", err)
	}
}

// A caller that does not stream gets one completion object, not raw events.
func TestAIPerchanceWholeBodyReadsAsCompletion(t *testing.T) {
	sse := "data: {\"text\":\"Assistant: Hi there\"}\n\n"
	body := &aiPerchanceWholeBody{src: io.NopCloser(strings.NewReader(sse))}
	raw, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	var resp aiChatResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("not an OpenAI completion: %v (%s)", err, raw)
	}
	if len(resp.Choices) != 1 || resp.Choices[0].Message.Content != "Hi there" {
		t.Fatalf("completion = %+v", resp)
	}
}

// A whole chat with Perchance chosen: the request carries its query, headers
// and body, and the streamed answer comes back through chatGroqAskCtx.
func TestAIChatPostPerchanceEndToEnd(t *testing.T) {
	var query url.Values
	var body map[string]any
	var origin, referer, agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		origin, referer, agent = r.Header.Get("Origin"), r.Header.Get("Referer"), r.Header.Get("User-Agent")
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("request body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"text\":\"Hi there\"}\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	prevOverride := aiEndpointOverride
	aiEndpointOverride = srv.URL
	defer func() { aiEndpointOverride = prevOverride }()
	prev := appConfig
	defer func() { appConfig = prev }()
	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{aiProviderSetting: aiPerchanceID}

	messages := []map[string]string{
		{"role": "system", "content": "You are Juka."},
		{"role": "user", "content": "Hi"},
	}
	reply, err := chatGroqAskCtx(context.Background(), "key-from-browser", []string{aiPerchanceModel}, messages, nil)
	if err != nil {
		t.Fatal(err)
	}
	if reply != "Hi there" {
		t.Fatalf("reply = %q", reply)
	}
	if got := query.Get("userKey"); got != "key-from-browser" {
		t.Fatalf("userKey = %q", got)
	}
	if got := query.Get("browserId"); len(got) != 32 || strings.Trim(got, "0123456789abcdef") != "" {
		t.Fatalf("browserId = %q, want 32 hex characters", got)
	}
	if got := query.Get("thread"); got != "0" {
		t.Fatalf("thread = %q", got)
	}
	if got := query.Get("requestId"); !strings.HasPrefix(got, "aiTextCompletion") {
		t.Fatalf("requestId = %q", got)
	}
	if body["generatorName"] != aiPerchanceModel {
		t.Fatalf("generatorName = %v", body["generatorName"])
	}
	if instruction, _ := body["instruction"].(string); !strings.Contains(instruction, "User: Hi") {
		t.Fatalf("instruction = %q", instruction)
	}
	if origin != aiPerchanceOrigin || referer != aiPerchanceEmbed || agent == "" {
		t.Fatalf("headers: origin %q, referer %q, agent %q", origin, referer, agent)
	}
}

// An empty or malformed key is refused on this device: no request is sent, and
// the sentence names the setting to fix. This holds for every provider.
func TestAIChatKeyProblemsNeverSendARequest(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer srv.Close()
	prev := aiEndpointOverride
	aiEndpointOverride = srv.URL
	defer func() { aiEndpointOverride = prev }()

	payload := []byte(`{"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	for _, p := range aiProviderList {
		for _, key := range []string{"", "   ", "abc\ndef"} {
			resp, err := aiChatPost(context.Background(), srv.Client(), key, p, payload)
			if resp != nil {
				resp.Body.Close()
				t.Fatalf("%s with key %q got a response, want a local refusal", p.ID, key)
			}
			if err == nil {
				t.Fatalf("%s with key %q was sent", p.ID, key)
			}
			if !strings.Contains(err.Error(), "Settings → General") {
				t.Fatalf("%s with key %q: error %q does not name the setting", p.ID, key, err)
			}
		}
	}
	if hits != 0 {
		t.Fatalf("%d request(s) reached the server with a bad key", hits)
	}
}

// Each refusal is worded for the chat bubble; an expired key is the common one.
func TestAIPerchanceErrorSentences(t *testing.T) {
	p, _ := aiProviderFor(aiPerchanceID)
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{400, `{"status":"invalid_key"}`, "fresh user key"},
		{403, `{"status":"invalid_key"}`, "fresh user key"},
		{403, `<html>Just a moment...</html>`, "blocking"},
		{403, ``, "refused"},
		{429, `{"status":"too_many_requests"}`, "busy"},
		{500, ``, "unavailable"},
		{400, `{"status":"content_policy_violation"}`, "refused"},
		{400, `{"status":"client_update_required"}`, "reloaded"},
	}
	for _, c := range cases {
		err := aiPerchanceError(p, c.status, []byte(c.body))
		if err == nil || !strings.Contains(err.msg, c.want) {
			t.Fatalf("HTTP %d %s = %q, want it to contain %q", c.status, c.body, err.msg, c.want)
		}
	}
}

// Key hints count characters, not bytes, and older or shorter keys stay safe.
func TestAIKeyHintCountsCharacters(t *testing.T) {
	cases := []struct{ key, want string }{
		{"", ""},
		{"abc", "••••"},
		{"ключи", "••••лючи"},
		{"abcdef", "••••cdef"},
	}
	for _, c := range cases {
		if got := aiKeyHint(c.key); got != c.want {
			t.Fatalf("aiKeyHint(%q) = %q, want %q", c.key, got, c.want)
		}
	}
}

// The key field accepts what Perchance actually shows: the key, the verifyUser
// reply or a generate URL. Control characters are still refused.
func TestAIPerchanceKeyExtraction(t *testing.T) {
	p, _ := aiProviderFor(aiPerchanceID)
	cases := []struct{ raw, want string }{
		{"0123456789abcdef", "0123456789abcdef"},
		{`{"status":"success","userKey":"key-from-json"}`, "key-from-json"},
		{"https://text-generation.perchance.org/api/generate?browserId=abc&userKey=key-from-url&thread=0", "key-from-url"},
		{"userKey=key-from-query&thread=0", "key-from-query"},
		{`  "quoted-key"  `, "quoted-key"},
	}
	for _, c := range cases {
		got, err := aiCleanKey(p, c.raw)
		if err != nil || got != c.want {
			t.Fatalf("aiCleanKey(%q) = (%q, %v), want %q", c.raw, got, err, c.want)
		}
	}
	for _, raw := range []string{"   ", "abc\ndef", `{"userKey":"bad\nkey"}`, `{"status":"failed_verification"}`} {
		if _, err := aiCleanKey(p, raw); err == nil {
			t.Fatalf("aiCleanKey(%q) accepted an unusable key", raw)
		}
	}
}

// The generator hands back a fresher key; the next request uses it, and a key
// the user types later wins over the cached one.
func TestAIPerchanceUsesTheServersFreshKey(t *testing.T) {
	reset := func() {
		aiPerchanceFreshMu.Lock()
		aiPerchanceFreshKey, aiPerchanceFreshRoot = "", ""
		aiPerchanceFreshMu.Unlock()
	}
	reset()
	defer reset()
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Query().Get("userKey"))
		w.Header().Set("x-new-user-key", "server-minted-key")
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"text\":\"ok\"}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	prev := aiEndpointOverride
	aiEndpointOverride = srv.URL
	defer func() { aiEndpointOverride = prev }()
	p, _ := aiProviderFor(aiPerchanceID)
	payload := []byte(`{"stream":true,"messages":[{"role":"user","content":"hi"}]}`)

	call := func(key string) {
		resp, err := aiChatPost(context.Background(), srv.Client(), key, p, payload)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	call("pasted-key")
	call("pasted-key")
	call("typed-key")
	call("typed-key")
	want := []string{"pasted-key", "server-minted-key", "typed-key", "server-minted-key"}
	if len(seen) != len(want) {
		t.Fatalf("keys sent = %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("keys sent = %v, want %v", seen, want)
		}
	}
}

// A sealed key this device cannot open reads as not set and says so; it never
// panics and never becomes a header value.
func TestAIStoredPerchanceKeyThatCannotOpenIsReported(t *testing.T) {
	p, _ := aiProviderFor(aiPerchanceID)
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{
		p.KeySetting: "ENC:device-unknown/00112233445566778899aabbccddeeff",
	}
	if got := aiKeyFrom(cfg, p); got != "" {
		t.Fatalf("unreadable key read back as %q", got)
	}
	if problem := aiKeyProblem(cfg, p); !strings.Contains(problem, "enter it again") {
		t.Fatalf("problem = %q, want the enter-it-again sentence", problem)
	}

	cfg.Variables.Custom[p.KeySetting] = "plain-key"
	if got := aiKeyFrom(cfg, p); got != "plain-key" {
		t.Fatalf("plain key = %q", got)
	}
	if problem := aiKeyProblem(cfg, p); problem != "" {
		t.Fatalf("plain key problem = %q", problem)
	}

	cfg.Variables.Custom[p.KeySetting] = 1234
	if got := aiKeyFrom(cfg, p); got != "" {
		t.Fatalf("non-string key = %q", got)
	}

	cfg.Variables.Custom[p.KeySetting] = "bad\nkey"
	if problem := aiKeyProblem(cfg, p); !strings.Contains(problem, "control character") {
		t.Fatalf("plaintext key with a line break: problem = %q", problem)
	}
}
