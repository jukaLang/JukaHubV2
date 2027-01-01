package main

// aiagent.go — Juka AI as an agent: the model may call the device tools
// (aitools*.go) to answer, in a loop of at most aiMaxSteps rounds.
//
// Cloud (Groq): the same model chain as the chat (gpt-oss-120b, then
// gpt-oss-20b, then qwen3.8-27b — all take OpenAI-style `tools`), one
// non-streamed request per round, so a round's tool_calls arrive whole. Each
// tool call becomes a short status line in the typing bubble ("Checked
// storage", "Read 40 log lines"); the answer is filed under the question with
// those lines on top. A change pauses the run on a confirmation card in the
// chat (aiagent_view.go): A Allow, B Deny, Y Allow for this conversation. The
// decision goes back to the model as the tool's result. Nothing that changes
// the device runs without that card — a destructive step (a permanent
// delete, stopping a process, a terminal command) asks even after Y.
//
// Offline (no key, or no internet): the handheld's own model is Falcon-H1-Tiny
// 90M with a 384-token context (offline_ai.go) — it cannot call tools or read a
// 4 KB result. So offline Juka is "lite": a keyword router picks read-only
// tools for the question, runs them, and the answer is their results. The
// bubble shows the answer alone: no "Offline — …" banner (Juka 2026-12-05).
//
// The model is asked to end with "FOLLOWUPS: a | b | c"; that line is cut
// from the answer and becomes up to three chips under it (aiagent_view.go).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	aiMaxSteps      = 8
	aiRunTimeout    = 4 * time.Minute
	aiToolTimeout   = 45 * time.Second
	aiConfirmWait   = 3 * time.Minute
	aiFollowupLimit = 3
)

// aiAgentPrompt is what the model is told about its tools.
const aiAgentPrompt = " You run on the user's handheld and have tools to look at it and, with the user's OK, change it. " +
	"For questions about this device (games not starting, storage, battery, Wi-Fi, settings, files, errors) call tools first; never guess what a tool can tell you. " +
	"You can also help with theming and plugin development: themes are JSON files under the themes folder, plugins are folders under plugins/ with a launch.sh; use list_dir, read_text_file and write_text_file to create or edit them, then ask the user to reload. " +
	"For 3DS on a TrimUI handheld, Pocket Native is the way: pocket_native_status reports what is installed, and the user builds games from Ports. " +
	"Tools that change something show the user an Allow/Deny card themselves: when the user asked for the change, call the tool directly instead of asking in text. " +
	"If a change was declined, accept it. Never say something was changed unless the tool result says so. " +
	"Prefer the safe fix: settings and moving files to the trash before permanent deletes. When a fix is a screen the user should see, call open_screen. " +
	"To open a video, song, picture, book or other file the user asks for, use open_file: pass path when known, or pass query (part of the name); use find_files first when you need to find it. Use open_now for a screen such as Music, Files or Settings. Never say a file is open unless open_file succeeded. " +
	"Make the answer useful and easy to scan: start with a short direct answer in the first line, then use short section headings ending with ':' on their own line and '- ' bullets or '1. ' numbered steps for details. " +
	"Base every fact on tool results; if a check failed or was skipped, say so. Keep to the point (about 120 words unless asked for more). " +
	"Use plain text only: no **, #, backticks, tables or markdown headings. " +
	"Finally, on its own last line, write FOLLOWUPS: then up to 3 short next requests the user might tap, separated by |, each under 40 characters, written as the user speaking."

// aiAgentVoicePrompt replaces the follow-ups for the voice orb.
const aiAgentVoicePrompt = " You may only look (read-only tools). Answer in one to three short spoken sentences, no lists, no file paths unless essential. Do not write FOLLOWUPS."

// ── One run ──────────────────────────────────────────────────────────────

// aiRun is one question being answered.
type aiRun struct {
	promptID string
	conv     string // the conversation the question belongs to (allow-all scope)
	readOnly bool
	voice    bool

	mu        sync.Mutex
	statuses  []string
	answer    string // the answer text streamed so far in the current round
	openLabel string
	open      func(c *Config)
	// toolCache memoises read-only tool results within one run.
	toolCache map[string]string
}

type aiRunKey struct{}

// aiRunFrom is the run a tool was called in (nil outside one).
func aiRunFrom(ctx context.Context) *aiRun {
	r, _ := ctx.Value(aiRunKey{}).(*aiRun)
	return r
}

func (r *aiRun) setOpen(label string, open func(c *Config)) {
	r.mu.Lock()
	r.openLabel, r.open = label, open
	r.mu.Unlock()
}

// note adds a status line and shows the lines so far in the typing bubble.
func (r *aiRun) note(line string) {
	r.mu.Lock()
	if line != "" && (len(r.statuses) == 0 || r.statuses[len(r.statuses)-1] != line) {
		r.statuses = append(r.statuses, line)
	}
	text := r.streamTextLocked()
	r.mu.Unlock()
	if r.promptID != "" {
		chatStreamUpdate(r.promptID, text)
		chatDirty.Store(true)
	}
}

// streamTextLocked is what the typing bubble shows: the status lines, then
// the answer as it streams in. r.mu must be held.
func (r *aiRun) streamTextLocked() string {
	status := strings.Join(r.statuses, " · ")
	answer := strings.TrimSpace(r.answer)
	switch {
	case answer != "" && status != "":
		return status + "\n\n" + answer
	case answer != "":
		return answer
	case status != "":
		return status + " …"
	}
	return ""
}

// streamAnswer shows the answer as the model writes it, keeping the run's
// status lines on top.
func (r *aiRun) streamAnswer(text string) {
	r.mu.Lock()
	r.answer = text
	shown := r.streamTextLocked()
	r.mu.Unlock()
	if r.promptID != "" {
		chatStreamUpdate(r.promptID, shown)
		chatDirty.Store(true)
	}
}

func (r *aiRun) statusLine() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.statuses, " · ")
}

// ── What the chips and the card show ─────────────────────────────────────

// aiChipState is the last answer's follow-ups and its open-a-screen button.
var aiChipState struct {
	mu        sync.Mutex
	promptID  string
	followups []string
	openLabel string
	open      func(c *Config)
}

func aiSetChips(promptID string, followups []string, openLabel string, open func(c *Config)) {
	aiChipState.mu.Lock()
	aiChipState.promptID, aiChipState.followups = promptID, followups
	aiChipState.openLabel, aiChipState.open = openLabel, open
	aiChipGen++
	aiChipState.mu.Unlock()
}

// aiAllowConv is the conversation "Allow for this conversation" was given in.
var aiAllowConv struct {
	mu  sync.Mutex
	key string
	set bool
}

func aiAllowedFor(conv string) bool {
	aiAllowConv.mu.Lock()
	defer aiAllowConv.mu.Unlock()
	return aiAllowConv.set && aiAllowConv.key == conv
}

func aiAllowAllFor(conv string) {
	aiAllowConv.mu.Lock()
	aiAllowConv.key, aiAllowConv.set = conv, true
	aiAllowConv.mu.Unlock()
}

// aiConversationEnded is "New chat" or a cleared Juka AI history: the card
// still up is answered no, and "Allow for this conversation" is forgotten
// (a cleared history starts again at conversation "", the first one's id).
// Any thread.
func aiConversationEnded() {
	aiConfirmAnswer(aiDeny)
	aiAllowConv.mu.Lock()
	aiAllowConv.key, aiAllowConv.set = "", false
	aiAllowConv.mu.Unlock()
}

// aiConversationOf is the id of the "New conversation" divider a question
// follows ("" for the first conversation).
func aiConversationOf(history []ChatMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if chatIsSystem(history[i]) {
			return history[i].ID
		}
	}
	return ""
}

// ── Confirmations ────────────────────────────────────────────────────────

type aiDecision int

const (
	aiDeny aiDecision = iota
	aiAllow
	aiAllowConversation
)

// aiConfirm is the card waiting for the user. The agent's goroutine waits on
// reply; the main thread answers (aiConfirmAnswer).
var aiConfirm struct {
	mu          sync.Mutex
	pending     bool
	text        string
	destructive bool
	reply       chan aiDecision
}

// aiConfirmAsk shows the card and waits for the answer. A card nobody
// answers in aiConfirmWait counts as no.
func aiConfirmAsk(ctx context.Context, text string, destructive bool) aiDecision {
	reply := make(chan aiDecision, 1)
	aiConfirm.mu.Lock()
	aiConfirm.pending, aiConfirm.text, aiConfirm.destructive, aiConfirm.reply = true, text, destructive, reply
	aiConfirm.mu.Unlock()
	chatDirty.Store(true)
	// Show the confirmation on the device too: on a handheld the chat tab
	// may not be visible, so a toast keeps the user from missing it.
	toastMsg := "Juka is waiting for your OK in Chat → Juka AI"
	if destructive {
		toastMsg = "DESTRUCTIVE: " + toastMsg
	}
	tbxPost(func() {
		if !chatSceneActive(appConfig) || chatActiveTabID() != chatTabAI {
			if destructive {
				ShowToast(toastMsg, ToastKindWarning)
			} else {
				showToast(toastMsg, ToastInfo())
			}
		}
		PlayNavSound()
	})
	// Repeat the toast while waiting, so a user on another tab notices.
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				aiConfirm.mu.Lock()
				pending := aiConfirm.pending
				aiConfirm.mu.Unlock()
				if !pending {
					return
				}
				tbxPost(func() {
					if !chatSceneActive(appConfig) || chatActiveTabID() != chatTabAI {
						if destructive {
							ShowToast(toastMsg, ToastKindWarning)
						} else {
							showToast(toastMsg, ToastInfo())
						}
					}
				})
			}
		}
	}()
	t := time.NewTimer(aiConfirmWait)
	defer t.Stop()
	d := aiDeny
	select {
	case d = <-reply:
	case <-ctx.Done():
	case <-t.C:
	}
	close(done)
	aiConfirm.mu.Lock()
	if aiConfirm.reply == reply {
		aiConfirm.pending, aiConfirm.reply = false, nil
	}
	aiConfirm.mu.Unlock()
	chatDirty.Store(true)
	return d
}

// aiAllowed is an explicit yes on the card: Allow, or Allow for this
// conversation. B and a card nobody answers are both a no, so nothing a tool
// asked for runs without the user's word.
func aiAllowed(d aiDecision) bool { return d == aiAllow || d == aiAllowConversation }

// aiConfirmPending is the card on screen, if any. Any thread.
func aiConfirmPending() (text string, destructive, ok bool) {
	aiConfirm.mu.Lock()
	defer aiConfirm.mu.Unlock()
	return aiConfirm.text, aiConfirm.destructive, aiConfirm.pending
}

// aiConfirmAnswer answers the card. Main thread.
func aiConfirmAnswer(d aiDecision) bool {
	aiConfirm.mu.Lock()
	reply := aiConfirm.reply
	if !aiConfirm.pending || reply == nil {
		aiConfirm.mu.Unlock()
		return false
	}
	if d == aiAllowConversation && aiConfirm.destructive {
		// The card offers no Y for a destructive step: Y (also "New chat"
		// on this tab) must not allow a permanent delete. Only A does.
		aiConfirm.mu.Unlock()
		return false
	}
	aiConfirm.pending, aiConfirm.reply = false, nil
	aiConfirm.mu.Unlock()
	reply <- d
	chatDirty.Store(true)
	return true
}

// ── Groq with tools ──────────────────────────────────────────────────────

type aiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type aiChatMessage struct {
	Content   string       `json:"content"`
	ToolCalls []aiToolCall `json:"tool_calls"`
}

type aiChatChoice struct {
	Message aiChatMessage `json:"message"`
}

type aiChatResp struct {
	Choices []aiChatChoice `json:"choices"`
}

// aiToolSpecs is the `tools` array for the tools allowed in this run.
func aiToolSpecs(readOnly bool) []map[string]any {
	var out []map[string]any
	for _, t := range aiToolRegistry() {
		if !aiToolAllowed(t, readOnly) {
			continue
		}
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Desc,
				"parameters":  t.Params,
			},
		})
	}
	return out
}

// aiGroqRound makes one request. choice is the tool_choice sent with tools:
// "auto" while Juka may still look things up, "none" for the final answer
// (the tool list goes along so a history full of tool calls stays valid).
// With onDelta set the round is streamed so words reach the typing bubble as
// the model writes them; tool calls arrive as streamed deltas too and are
// assembled into whole calls before they run.
func aiGroqRound(ctx context.Context, key, model string, messages []map[string]any, tools []map[string]any, choice string, onDelta func(string)) (aiChatResp, error) {
	payload := map[string]any{
		"model":                 model,
		"messages":              messages,
		"temperature":           0.3,
		"max_completion_tokens": 1200,
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = choice
	}
	if strings.HasPrefix(model, "openai/gpt-oss") {
		payload["reasoning_effort"] = "low"
	}
	provider := aiProviderNow()
	client := &http.Client{Timeout: 90 * time.Second}
	if onDelta != nil {
		out, err := aiGroqStreamRound(ctx, client, provider, key, payload, onDelta)
		if err == nil {
			return out, nil
		}
		var apiErr *groqError
		if !errors.As(err, &apiErr) || apiErr.model || (apiErr.status != http.StatusBadRequest && apiErr.status != http.StatusUnprocessableEntity && apiErr.status != http.StatusNotAcceptable) {
			return aiChatResp{}, err
		}
		// Some endpoints refuse streaming beside tools: ask the same round
		// again as one whole response, before anything has run.
		logWarn("aiagent", "streamed round refused (%s); asking without stream", apiErr.msg)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return aiChatResp{}, err
	}
	resp, err := aiChatPost(ctx, client, key, provider, body)
	if err != nil {
		return aiChatResp{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return aiChatResp{}, fmt.Errorf("%s stream interrupted: %w", provider.Name, err)
	}
	if resp.StatusCode != http.StatusOK {
		gerr := aiChatError(provider, resp.StatusCode, raw)
		// A malformed tool call ("tool_use_failed") is the model's fault: the
		// next model in the chain may do better.
		if resp.StatusCode == http.StatusBadRequest && bytes.Contains(raw, []byte("tool_use_failed")) {
			gerr.model = true
		}
		return aiChatResp{}, gerr
	}
	var out aiChatResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return aiChatResp{}, fmt.Errorf("%s answer unreadable: %w", provider.Name, err)
	}
	if len(out.Choices) == 0 {
		return aiChatResp{}, errors.New(provider.Name + " sent no answer")
	}
	return out, nil
}

// aiGroqStreamRound is aiGroqRound's streamed request: the same payload with
// "stream": true, read into a whole message with any tool calls assembled.
func aiGroqStreamRound(ctx context.Context, client *http.Client, provider aiProvider, key string, payload map[string]any, onDelta func(string)) (aiChatResp, error) {
	streamed := make(map[string]any, len(payload)+1)
	for k, v := range payload {
		streamed[k] = v
	}
	streamed["stream"] = true
	body, err := json.Marshal(streamed)
	if err != nil {
		return aiChatResp{}, err
	}
	resp, err := aiChatPost(ctx, client, key, provider, body)
	if err != nil {
		return aiChatResp{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		gerr := aiChatError(provider, resp.StatusCode, raw)
		if resp.StatusCode == http.StatusBadRequest && bytes.Contains(raw, []byte("tool_use_failed")) {
			gerr.model = true
		}
		return aiChatResp{}, gerr
	}
	return aiReadRoundStream(resp.Body, provider.Name, onDelta)
}

// aiRoundChunk is one event of a streamed agent round: content deltas, tool
// call deltas (assembled by index) or one whole completion when the server
// ignored "stream".
type aiRoundChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		Message aiChatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// aiReadRoundStream reads an OpenAI-style event stream into one assistant
// message: the text is passed to onDelta as it arrives and any tool calls are
// gathered by index until their arguments are whole.
func aiReadRoundStream(r io.Reader, name string, onDelta func(string)) (aiChatResp, error) {
	reader := bufio.NewReaderSize(r, 16<<10)
	var content strings.Builder
	type partialCall struct {
		id, typ, name, args strings.Builder
	}
	calls := map[int]*partialCall{}
	order := []int{}
	addCall := func(index int, id, typ, fnName, args string) {
		c, ok := calls[index]
		if !ok {
			c = &partialCall{}
			calls[index] = c
			order = append(order, index)
		}
		if id != "" && c.id.Len() == 0 {
			c.id.WriteString(id)
		}
		if typ != "" && c.typ.Len() == 0 {
			c.typ.WriteString(typ)
		}
		if fnName != "" && c.name.Len() == 0 {
			c.name.WriteString(fnName)
		}
		c.args.WriteString(args)
	}
	result := func() aiChatResp {
		sort.Ints(order)
		msg := aiChatMessage{Content: content.String()}
		for _, idx := range order {
			c := calls[idx]
			var call aiToolCall
			call.ID = c.id.String()
			call.Type = c.typ.String()
			if call.Type == "" {
				call.Type = "function"
			}
			call.Function.Name = c.name.String()
			call.Function.Arguments = c.args.String()
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
		return aiChatResp{Choices: []aiChatChoice{{Message: msg}}}
	}
	var plain bytes.Buffer
	sawEvent := false
	for {
		line, err := reader.ReadString('\n')
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			switch {
			case strings.HasPrefix(trimmed, "data:"):
				sawEvent = true
				data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if data == "[DONE]" {
					out := result()
					if out.Choices[0].Message.Content == "" && len(out.Choices[0].Message.ToolCalls) == 0 {
						return aiChatResp{}, errors.New(name + " sent no answer")
					}
					return out, nil
				}
				var chunk aiRoundChunk
				if json.Unmarshal([]byte(data), &chunk) != nil {
					break
				}
				if chunk.Error != nil && chunk.Error.Message != "" {
					return aiChatResp{}, errors.New(name + " error: " + chunk.Error.Message)
				}
				grew := false
				for _, c := range chunk.Choices {
					if piece := c.Delta.Content; piece != "" {
						content.WriteString(piece)
						grew = true
					}
					for _, tc := range c.Delta.ToolCalls {
						addCall(tc.Index, tc.ID, tc.Type, tc.Function.Name, tc.Function.Arguments)
					}
				}
				if grew && onDelta != nil {
					onDelta(content.String())
				}
			case !sawEvent && !strings.HasPrefix(trimmed, ":"):
				plain.WriteString(line)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			if content.Len() > 0 || len(calls) > 0 {
				return result(), nil
			}
			return aiChatResp{}, fmt.Errorf("%s stream interrupted: %w", name, err)
		}
	}
	if !sawEvent && plain.Len() > 0 {
		var out aiChatResp
		if err := json.Unmarshal(plain.Bytes(), &out); err != nil {
			return aiChatResp{}, fmt.Errorf("%s returned an unreadable response: %w", name, err)
		}
		if len(out.Choices) == 0 {
			return aiChatResp{}, errors.New(name + " returned no response")
		}
		if onDelta != nil && out.Choices[0].Message.Content != "" {
			onDelta(out.Choices[0].Message.Content)
		}
		return out, nil
	}
	out := result()
	if out.Choices[0].Message.Content == "" && len(out.Choices[0].Message.ToolCalls) == 0 {
		return aiChatResp{}, errors.New(name + " sent no answer")
	}
	return out, nil
}

// jukaChatSystemPrompt is the system prompt for Chat answers outside the
// agent loop, with the device and local time so replies fit this handheld.
func jukaChatSystemPrompt() string {
	return jukaSystemPrompt() + fmt.Sprintf(" Device: %s (%s). Time: %s.", deviceDisplayName(DetectDevice()), runtime.GOOS, time.Now().Format("Mon 2 Jan 15:04"))
}

// aiSystemFor is the system prompt of a run.
func aiSystemFor(run *aiRun) string {
	s := jukaSystemPrompt() + aiAgentPrompt
	if run.voice {
		s = jukaSystemPrompt() + aiAgentVoicePrompt
	}
	s += fmt.Sprintf(" Device: %s (%s). Time: %s.", deviceDisplayName(DetectDevice()), runtime.GOOS, time.Now().Format("Mon 2 Jan 15:04"))
	if run.readOnly {
		s += " In this conversation you can only look, not change anything: say what the user can do instead."
	} else if !aiChangesOn() {
		s += " The user has turned off changes: you can only look; tell them what to change themselves."
	}
	return s
}

// aiCompactAgentMessages trims tool results in older messages when the total
// content exceeds budget chars, keeping the last two rounds intact.
func aiCompactAgentMessages(messages []map[string]any, budget int) {
	total := 0
	for _, m := range messages {
		if c, ok := m["content"].(string); ok {
			total += len(c)
		}
	}
	if total <= budget {
		return
	}
	// Compact tool results beyond the last 4 messages.
	cutoff := len(messages) - 4
	if cutoff < 0 {
		cutoff = 0
	}
	for i := 0; i < cutoff; i++ {
		m := messages[i]
		if c, ok := m["content"].(string); ok && len(c) > 300 {
			m["content"] = c[:300] + "\r\n… (compacted)"
		}
	}
}

// aiAgentLoop runs the model with tools until it answers. It returns the
// answer text (follow-ups not yet cut).
func aiAgentLoop(ctx context.Context, run *aiRun, key string, models []string, messages []map[string]any) (string, error) {
	tools := aiToolSpecs(run.readOnly)
	modelIdx := 0
	for step := 0; step < aiMaxSteps; step++ {
		// Auto-compact: when the run's accumulated messages are near the
		// token budget, trim older tool results so the model keeps room for
		// the answer.
		aiCompactAgentMessages(messages, 40000)
		if modelIdx >= len(models) {
			return "", errors.New("no " + aiProviderName() + " model could use the tools")
		}
		run.streamAnswer("")
		resp, err := aiGroqRound(ctx, key, models[modelIdx], messages, tools, "auto", run.streamAnswer)
		if err != nil {
			var apiErr *groqError
			if errors.As(err, &apiErr) && apiErr.model {
				logWarn("aiagent", "model %s: %s", models[modelIdx], apiErr.msg)
				modelIdx++
				step--
				continue
			}
			return "", err
		}
		msg := resp.Choices[0].Message
		if len(msg.ToolCalls) == 0 {
			return msg.Content, nil
		}
		calls := msg.ToolCalls
		if len(calls) > 6 {
			calls = calls[:6]
		}
		for i := range calls {
			// Echoed back as sent; the API wants type "function" on each.
			if calls[i].Type == "" {
				calls[i].Type = "function"
			}
		}
		messages = append(messages, map[string]any{"role": "assistant", "content": msg.Content, "tool_calls": calls})
		for _, call := range calls {
			result := aiExecCall(ctx, run, call)
			messages = append(messages, map[string]any{"role": "tool", "tool_call_id": call.ID, "content": result})
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	// Out of rounds: one last request that may not call tools.
	run.note("Writing the answer")
	for ; modelIdx < len(models); modelIdx++ {
		run.streamAnswer("")
		resp, err := aiGroqRound(ctx, key, models[modelIdx], messages, tools, "none", run.streamAnswer)
		if err == nil {
			return resp.Choices[0].Message.Content, nil
		}
		var apiErr *groqError
		if !errors.As(err, &apiErr) || !apiErr.model {
			return "", err
		}
	}
	return "", errors.New("no " + aiProviderName() + " model could finish the answer")
}

// aiExecCall runs one tool call, asking the user first when it changes
// something, and returns the result for the model.
func aiExecCall(ctx context.Context, run *aiRun, call aiToolCall) (result string) {
	tool, ok := aiToolByName(call.Function.Name)
	if !ok || !aiToolAllowed(tool, run.readOnly) {
		return "Error: no tool named " + call.Function.Name + " is available here."
	}
	defer func() {
		if r := recover(); r != nil {
			logWarn("aiagent", "tool %s recovered: %v", tool.Name, r)
			result = "Error: the tool stopped unexpectedly."
		}
	}()
	args := aiArgs{}
	if raw := strings.TrimSpace(call.Function.Arguments); raw != "" && raw != "null" {
		if len(raw) > 16<<10 || json.Unmarshal([]byte(raw), &args) != nil {
			return "Error: the arguments were not valid JSON."
		}
	}
	// Cache read-only results within this run.
	cacheKey := ""
	if tool.Risk == aiRiskRead {
		cacheKey = tool.Name + "|" + strings.TrimSpace(call.Function.Arguments)
		run.mu.Lock()
		if run.toolCache == nil {
			run.toolCache = map[string]string{}
		}
		if v, ok := run.toolCache[cacheKey]; ok {
			run.mu.Unlock()
			return v
		}
		run.mu.Unlock()
	}
	tctx, cancel := context.WithTimeout(ctx, aiToolTimeout)
	defer cancel()
	tctx = context.WithValue(tctx, aiRunKey{}, run)
	logDebug("aiagent", "tool %s", tool.Name)
	step := tool.Run(tctx, args)
	if step.Confirm == "" || step.Apply == nil {
		if step.Status != "" {
			run.note(step.Status)
		}
		res := aiFinish(step.Result)
		if cacheKey != "" {
			run.mu.Lock()
			if run.toolCache == nil {
				run.toolCache = map[string]string{}
			}
			run.toolCache[cacheKey] = res
			run.mu.Unlock()
		}
		return res
	}
	if run.readOnly {
		return "Error: this conversation can only look; tell the user how to do it."
	}
	destructive := tool.Risk == aiRiskDestructive || step.Destructive
	allowed := !destructive && aiAllowedFor(run.conv)
	if !allowed {
		run.note("Waiting for your OK")
		d := aiConfirmAsk(ctx, step.Confirm, destructive)
		if d == aiAllowConversation {
			aiAllowAllFor(run.conv)
		}
		allowed = d != aiDeny
	}
	if !allowed {
		run.note("You said no")
		logInfo("aiagent", "%s declined by the user", tool.Name)
		return "The user said no. Nothing was changed. Do not try again unless they ask."
	}
	actx, acancel := context.WithTimeout(context.WithoutCancel(ctx), aiToolTimeout)
	defer acancel()
	out := step.Apply(actx)
	if strings.HasPrefix(out, "Error") {
		run.note("A change failed")
	} else {
		run.note(aiFirstLine(step.Confirm, "Changed"))
		// Append a short "what changed" recap (before -> after).
		recap := step.Recap
		if recap == "" {
			recap = strings.TrimSpace(strings.TrimSuffix(strings.SplitN(step.Confirm, "\n", 2)[0], "?"))
		}
		if recap != "" {
			out = out + "\nChanged: " + recap
		}
	}
	return aiFinish(out)
}

// aiFirstLine turns "Change X from a to b?" into the past-tense status line
// "Done: Change X from a to b".
func aiFirstLine(confirm, fallback string) string {
	line := strings.TrimSpace(strings.SplitN(confirm, "\n", 2)[0])
	line = strings.TrimSuffix(line, "?")
	if utf8.RuneCountInString(line) > 70 {
		line = string([]rune(line)[:70]) + "…"
	}
	if line == "" {
		return fallback
	}
	return "Done: " + line
}

// ── The answer ───────────────────────────────────────────────────────────

// aiSplitFollowups cuts the "FOLLOWUPS:" line off an answer. Pure.
func aiSplitFollowups(text string) (string, []string) {
	idx := strings.LastIndex(strings.ToUpper(text), "FOLLOWUPS:")
	if idx < 0 {
		return strings.TrimSpace(text), nil
	}
	tail := text[idx+len("FOLLOWUPS:"):]
	if nl := strings.IndexByte(tail, '\n'); nl >= 0 {
		tail = tail[:nl]
	}
	var out []string
	for _, p := range strings.Split(tail, "|") {
		p = strings.Trim(strings.TrimSpace(p), `"'*-•`)
		if p == "" || utf8.RuneCountInString(p) > 60 {
			continue
		}
		out = append(out, p)
		if len(out) == aiFollowupLimit {
			break
		}
	}
	return strings.TrimSpace(text[:idx]), out
}

// aiDecorate puts the run's status lines on top of the answer.
func aiDecorate(run *aiRun, answer string) string {
	if s := run.statusLine(); s != "" {
		return s + "\n\n" + answer
	}
	return answer
}

// aiAgentWanted reports whether chat questions go through the agent.
func aiAgentWanted() bool { return aiToolsOn() && aiProviderTools(aiProviderNow()) }

// aiAgentAnswer answers a Juka AI question with tools (chatRunAI calls it on
// the sender's goroutine). The answer comes back for chatRunAI to file; the
// follow-ups and the open-a-screen button go to the chip strip.
func aiAgentAnswer(key string, models []string, promptID string, history []ChatMessage, question string) (string, error) {
	ctx, cancel := context.WithTimeout(chatAIRunContext(), aiRunTimeout) // a wake ends it (chatsync.go)
	defer cancel()
	run := &aiRun{promptID: promptID, conv: aiConversationOf(history)}
	messages := []map[string]any{{"role": "system", "content": aiSystemFor(run)}}
	for _, m := range buildGroqMessagesFrom(history, question)[1:] {
		messages = append(messages, map[string]any{"role": m["role"], "content": m["content"]})
	}
	aiSetChips("", nil, "", nil)
	reply, err := aiAgentLoop(ctx, run, key, models, messages)
	if err != nil {
		var apiErr *groqError
		if errors.As(err, &apiErr) && apiErr.model || strings.Contains(err.Error(), "use the tools") {
			// No model would take tools today: answer without them, still
			// streaming into the bubble.
			logWarn("aiagent", "tools unavailable, plain answer: %v", err)
			run.streamAnswer("")
			return chatGroqAskCtx(ctx, key, models, buildGroqMessagesFrom(history, question), run.streamAnswer)
		}
		return "", err
	}
	answer, followups := aiSplitFollowups(chatStripThink(reply))
	run.mu.Lock()
	openLabel, open := run.openLabel, run.open
	run.mu.Unlock()
	aiSetChips(promptID, followups, openLabel, open)
	if answer == "" {
		return "", nil
	}
	return aiDecorate(run, answer), nil
}

// ── Offline: lite mode ───────────────────────────────────────────────────

// aiLiteRoute picks the read-only tools a question is about, with their
// arguments. Pure.
func aiLiteRoute(question string) []struct {
	name string
	args aiArgs
} {
	q := " " + strings.ToLower(question) + " "
	type pick = struct {
		name string
		args aiArgs
	}
	var out []pick
	add := func(name string, args aiArgs) {
		for _, p := range out {
			if p.name == name {
				return
			}
		}
		out = append(out, pick{name, args})
	}
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(q, w) {
				return true
			}
		}
		return false
	}
	// "Open Wi-Fi", "start Dino Game", "play vacation.mp4": the things
	// JukaHub can start. All of them ask on the card before they run.
	fileTarget, fileAsk := aiLiteFileArgs(question)
	if fileAsk {
		if strings.HasPrefix(fileTarget, "/") || (len(fileTarget) > 1 && fileTarget[1] == ':') || strings.HasPrefix(fileTarget, "~") {
			add("open_file", aiArgs{"path": fileTarget})
		} else {
			add("open_file", aiArgs{"query": fileTarget})
		}
	} else if name, ok := aiLiteOpenArgs(question); ok {
		add("open_now", aiArgs{"screen": name})
	}
	if !fileAsk {
		if title, ok := aiLiteLaunchArgs(question); ok {
			add("launch_game", aiArgs{"title": title})
		}
		if !has("game", "rom") {
			if screen, ok := aiLitePlayMediaArgs(question); ok {
				add("open_now", aiArgs{"screen": screen})
			}
		}
	}
	if has("duplicate", "copies", "twice") {
		add("find_files", aiArgs{"duplicates": true})
	}
	if has("won't start", "wont start", "doesn't start", "does not start", "won't launch", "black screen", "crash", "not starting", "game won", "won't load", "bios") {
		add("diagnose_game", aiArgs{})
	}
	if has("space", "storage", "full", "filling", "free up", "disk", "card") {
		add("disk_usage", aiArgs{})
	}
	if has("wifi", "wi-fi", "internet", "network", "online", "connect", "bluetooth") {
		add("network_check", aiArgs{})
	}
	if has("battery", "drain", "hot ", "heat", "temperature", "slow", "lag", "smooth", "stutter", "performance", " cpu", "memory", " ram") {
		add("device_status", aiArgs{})
		add("performance_get", aiArgs{})
		if has("drain", "slow", "memory", " ram", "lag") {
			add("list_processes", aiArgs{"limit": float64(8)})
		}
	}
	if has(" log", "error", "warning", "what went wrong") {
		add("read_logs", aiArgs{"source": "errors", "lines": float64(25)})
	}
	// A change sentence ("turn off Wi-Fi", "set the theme to ocean") is run
	// through the settings tool, which asks before it changes anything.
	if q, v, ok := aiLiteChangeArgs(question); ok {
		add("change_setting", aiArgs{"query": q, "value": v})
	}
	if has("3ds", "pocket native", "pocket-native") {
		add("pocket_native_status", aiArgs{})
	}
	if has("game", "rom") && len(out) == 0 {
		add("list_games", aiArgs{})
	}
	if len(out) == 0 {
		switch {
		case has("video", "videos", "movie", "movies", "film", "films"):
			add("find_files", aiArgs{"ext": []string{"mp4", "mkv", "avi", "mov", "webm", "m4v", "3gp", "ts", "mpg", "mpeg", "flv", "wmv"}, "limit": float64(20)})
		case has("photo", "photos", "picture", "pictures", "image", "images"):
			add("find_files", aiArgs{"ext": []string{"jpg", "jpeg", "png", "gif", "webp", "bmp"}, "limit": float64(20)})
		case has("music", "song", "songs", "audio", "mp3", "playlist"):
			add("find_files", aiArgs{"ext": []string{"mp3", "wav", "ogg", "m4a", "flac", "aac", "opus"}, "limit": float64(20)})
		}
	}
	if has("setting", "turn on", "turn off", "enable", "disable") {
		add("search_settings", aiArgs{"query": aiLiteSettingWords(q)})
	}
	if has("status", "how is my", "device", "version") && len(out) == 0 {
		add("device_status", aiArgs{})
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// aiLiteCommandWords folds a sentence to the words a command starts with,
// dropping the polite part in front ("please", "can you"). Pure.
func aiLiteCommandWords(question string) []string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(question)))
	polite := map[string]bool{"please": true, "juka": true, "can": true, "could": true, "would": true, "you": true, "me": true}
	for len(fields) > 0 && polite[fields[0]] {
		fields = fields[1:]
	}
	return fields
}

// aiLiteQuestionStarts are the words that make a sentence a question, not a
// command: "how do I open Wi-Fi" must not open it.
var aiLiteQuestionStarts = map[string]bool{
	"how": true, "what": true, "why": true, "where": true, "when": true, "who": true,
	"which": true, "is": true, "are": true, "do": true, "does": true, "did": true,
	"should": true, "explain": true,
}

// aiLiteTrimName drops the small words around a name ("the", "a", "screen").
func aiLiteTrimName(words []string) string {
	skip := map[string]bool{"the": true, "a": true, "an": true, "my": true, "me": true, "screen": true, "page": true,
		"please": true, "now": true, "for": true, "to": true}
	kept := make([]string, 0, len(words))
	for _, w := range words {
		if skip[w] {
			continue
		}
		kept = append(kept, w)
	}
	return strings.Join(kept, " ")
}

// aiLiteOpenArgs reads an open command offline: "open wifi", "go to settings",
// "show me files". ok is false for a question and for a name that is missing.
func aiLiteOpenArgs(question string) (name string, ok bool) {
	fields := aiLiteCommandWords(question)
	if len(fields) < 2 || aiLiteQuestionStarts[fields[0]] {
		return "", false
	}
	switch fields[0] {
	case "open", "show":
		fields = fields[1:]
	case "go":
		if len(fields) < 3 || fields[1] != "to" {
			return "", false
		}
		fields = fields[2:]
	default:
		return "", false
	}
	name = aiLiteTrimName(fields)
	if name == "" {
		return "", false
	}
	return name, true
}

// aiLiteLaunchArgs reads a start command offline: "start Dino Game", "play
// Tetris". ok is false for a question, a missing name and the media verbs that
// are not games.
func aiLiteLaunchArgs(question string) (title string, ok bool) {
	fields := aiLiteCommandWords(question)
	if len(fields) < 2 || aiLiteQuestionStarts[fields[0]] {
		return "", false
	}
	switch fields[0] {
	case "start", "play", "launch", "run":
		fields = fields[1:]
	default:
		return "", false
	}
	title = aiLiteTrimName(fields)
	if title == "" {
		return "", false
	}
	switch strings.ToLower(title) {
	case "music", "the music", "radio", "video", "a video", "videos", "youtube":
		return "", false
	}
	return title, true
}

// aiLiteScreenWords are screen names that "open …" should treat as a screen
// rather than a file to search for.
var aiLiteScreenWords = map[string]bool{
	"wifi": true, "wi-fi": true, "settings": true, "setting": true, "storage": true,
	"disk": true, "files": true, "file": true, "downloads": true, "music": true,
	"videos": true, "video": true, "photos": true, "pictures": true, "images": true,
	"bluetooth": true, "display": true, "screen": true, "theme": true, "themes": true,
	"games": true, "emulators": true, "network": true, "battery": true, "media": true,
	"media hub": true, "video player": true, "music player": true,
	"file manager": true, "file explorer": true,
}

// aiLiteLooksLikeFile reports whether a name ends in a short letter extension.
func aiLiteLooksLikeFile(name string) bool {
	base := name
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	i := strings.LastIndexByte(base, '.')
	if i <= 0 || i >= len(base)-1 {
		return false
	}
	ext := strings.ToLower(base[i+1:])
	if len(ext) < 1 || len(ext) > 6 {
		return false
	}
	for _, r := range ext {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

// aiLiteFileArgs reads an open/play command that names a file or media item,
// so offline Juka can route it to open_file. A screen name ("open wifi",
// "open settings") and a game title ("play Tetris") return false. Pure.
func aiLiteFileArgs(question string) (string, bool) {
	fields := aiLiteCommandWords(question)
	if len(fields) < 2 || aiLiteQuestionStarts[fields[0]] {
		return "", false
	}
	verb := fields[0]
	switch verb {
	case "open", "show", "play", "watch", "view":
	default:
		return "", false
	}
	rest := fields[1:]
	skip := map[string]bool{"the": true, "a": true, "an": true, "my": true, "our": true, "me": true, "that": true, "this": true, "please": true, "now": true, "file": true, "folder": true}
	for len(rest) > 0 && skip[rest[0]] {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return "", false
	}
	if joined := strings.ToLower(strings.Join(rest, " ")); (verb == "open" || verb == "show") && aiLiteScreenWords[joined] {
		return "", false
	}
	generic := map[string]bool{
		"video": true, "videos": true, "movie": true, "movies": true, "film": true, "films": true,
		"photo": true, "photos": true, "picture": true, "pictures": true, "image": true, "images": true,
		"song": true, "songs": true, "music": true, "audio": true, "track": true, "tracks": true,
		"book": true, "books": true, "document": true, "documents": true, "pdf": true, "epub": true,
	}
	media := false
	kept := make([]string, 0, len(rest))
	for _, w := range rest {
		if generic[w] {
			media = true
			continue
		}
		kept = append(kept, w)
	}
	if len(kept) == 0 {
		return "", false
	}
	name := strings.Join(kept, " ")
	hasExt := aiLiteLooksLikeFile(name)
	pathy := strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, "~") || (len(name) > 1 && name[1] == ':')
	switch verb {
	case "open", "show":
		if !hasExt && !media && !pathy && aiLiteScreenWords[strings.ToLower(name)] {
			return "", false
		}
		return name, true
	default: // play, watch, view
		if !hasExt && !media && !pathy {
			return "", false
		}
		return name, true
	}
}

// aiLitePlayMediaArgs maps "play music" or "watch videos" to the player screen
// when no particular file is named. Pure.
func aiLitePlayMediaArgs(question string) (string, bool) {
	fields := aiLiteCommandWords(question)
	if len(fields) < 2 || aiLiteQuestionStarts[fields[0]] {
		return "", false
	}
	switch fields[0] {
	case "play", "watch", "view":
	default:
		return "", false
	}
	words := map[string]bool{}
	for _, w := range fields[1:] {
		if w == "the" || w == "a" || w == "an" || w == "my" || w == "some" || w == "our" || w == "please" {
			continue
		}
		words[w] = true
	}
	switch {
	case words["music"] || words["songs"] || words["song"] || words["audio"]:
		return "music", true
	case words["video"] || words["videos"] || words["movie"] || words["movies"] || words["film"] || words["films"]:
		return "video", true
	case words["photo"] || words["photos"] || words["picture"] || words["pictures"] || words["images"]:
		return "photos", true
	}
	return "", false
}

// aiLiteChangeArgs reads a change sentence offline: the words that name the
// setting and the value. ok is false for a question and for the steps ("turn
// it up") that need the current value.
func aiLiteChangeArgs(question string) (query, value string, ok bool) {
	ask, parsed := voiceSettingParse(voiceNormalize(question))
	if !parsed || ask.op.reads() {
		return "", "", false
	}
	value = ask.value
	switch ask.op {
	case voiceSetOpOn:
		value = "on"
	case voiceSetOpOff:
		value = "off"
	case voiceSetOpValue:
		// taken as said
	default:
		return "", "", false
	}
	if strings.TrimSpace(ask.name) == "" || strings.TrimSpace(value) == "" {
		return "", "", false
	}
	return ask.name, value, true
}

// aiOfflineModelAnswer asks the installed model with the settings it may offer
// to change, and runs a change only after the user allows it on the card. The
// device model is never trusted: every marker is checked against the settings
// catalogue first (voicesettings_ai.go voiceSettingsAIPlan).
func aiOfflineModelAnswer(ctx context.Context, question string) string {
	actions := ""
	if err := aiOnMain(ctx, func() { actions = voiceSettingsAILocalPrompt(appConfig, question) }); err != nil {
		return ""
	}
	reply, err := offlineAIAnswerWithActions(ctx, question, false, actions, nil)
	if err != nil || strings.TrimSpace(reply) == "" {
		return ""
	}
	var clean, desc string
	var plan func(*Config)
	if err := aiOnMain(ctx, func() { clean, desc, plan = voiceSettingsAIPlan(appConfig, reply) }); err != nil {
		return ""
	}
	if plan == nil {
		return clean
	}
	if !aiAllowed(aiConfirmAsk(ctx, "Change "+desc+"?", false)) {
		return clean + "\n\nNot changed: you did not allow it."
	}
	done := "Changed: " + desc + "."
	if err := aiOnMain(ctx, func() { plan(appConfig) }); err != nil {
		return clean + "\n\n" + done
	}
	return clean + "\n\n" + done
}

// aiLiteSettingWords keeps the words of a question that may name a setting.
func aiLiteSettingWords(q string) string {
	stop := map[string]bool{"turn": true, "on": true, "off": true, "the": true, "a": true, "my": true, "please": true,
		"enable": true, "disable": true, "setting": true, "settings": true, "how": true, "do": true, "i": true,
		"to": true, "can": true, "you": true, "where": true, "is": true, "change": true, "set": true, "juka": true}
	var kept []string
	for _, w := range strings.Fields(strings.Trim(q, " ?!.")) {
		w = strings.Trim(w, "?!.,")
		if !stop[w] && w != "" {
			kept = append(kept, w)
		}
	}
	return strings.Join(kept, " ")
}

// aiLiteAnswer answers offline with read-only tools. ok is false when no
// tool fits the question.
func aiLiteAnswer(ctx context.Context, run *aiRun, question string, perTool int) (string, bool) {
	picks := aiLiteRoute(question)
	if len(picks) == 0 || !aiToolsOn() {
		return "", false
	}
	var b strings.Builder
	for _, p := range picks {
		tool, ok := aiToolByName(p.name)
		if !ok {
			continue
		}
		// A change waits for the user's OK on the same card the online agent
		// uses; a spoken answer (run.voice) still only looks, because the
		// card is in Chat and the user is not there.
		if tool.Risk != aiRiskRead && (run.voice || !aiChangesOn()) {
			continue
		}
		tctx, cancel := context.WithTimeout(ctx, aiToolTimeout)
		step := tool.Run(context.WithValue(tctx, aiRunKey{}, run), p.args)
		cancel()
		if step.Status != "" {
			run.note(step.Status)
		}
		if step.Confirm != "" && step.Apply != nil {
			if !aiAllowed(aiConfirmAsk(ctx, step.Confirm, step.Destructive)) {
				b.WriteString("Not changed: you did not allow it.\n\n")
				run.note("A change waited for your OK")
				continue
			}
			out := aiFinish(step.Apply(ctx))
			run.note(aiFirstLine(step.Confirm, "Changed it"))
			b.WriteString(strings.TrimSpace(step.Confirm) + "\n" + out + "\n\n")
			continue
		}
		res := aiFinish(step.Result)
		if len(res) > perTool {
			cut := perTool
			for cut > 0 && res[cut]&0xC0 == 0x80 {
				cut--
			}
			res = res[:cut] + "\n…"
		}
		title := step.Status
		if title == "" {
			title = tool.Name
		}
		b.WriteString(title + ":\n" + res + "\n\n")
	}
	return strings.TrimSpace(b.String()), true
}

// aiLiteWanted reports whether a question goes to lite mode now: no way to
// ask Groq (no key at all, or no internet and the question is one the tools
// can answer — anything else waits for the connection as before). A question
// without a key is answered on the device whether or not device tools are on:
// the tools look first when they are, and the offline model writes the answer
// when it is installed (aiLiteRunChat).
func aiLiteWanted(key, question string) bool {
	if strings.TrimSpace(key) == "" {
		return true
	}
	if !aiToolsOn() {
		return false
	}
	return !IsOnline() && !netReconnecting() && len(aiLiteRoute(question)) > 0
}

// aiLiteReplyText is the bubble's text for an offline answer: the answer as
// the tools and the model wrote it, with no banner in front. The old
// "Offline — Juka can look but not change things." line named a limit instead
// of answering, so it is gone (Juka 2026-12-05).
func aiLiteReplyText(body string) string { return body }

// aiOfflineNothingText is the answer when nothing on the device could answer:
// no tool fits the question and the offline model is not installed. It names
// both ways to get one, and only the ones this device could actually take.
func aiOfflineNothingText() string {
	key := aiKeyLabelNow()
	if offlineAISupported() {
		return "Offline answers aren't installed yet. Install them in Settings → Voice & AI → Offline answers and ask again, or add a " + key + " for full answers."
	}
	if aiToolsOn() {
		return "Offline, Juka can check storage, logs, a game that won't start, Wi-Fi, battery and settings. Try one of the buttons below, or add a " + key + " for full answers."
	}
	return "This one needs a " + key + ": add it in Settings → General. With device tools on, offline Juka can also check storage, logs, a game that won't start, Wi-Fi, battery and settings."
}

// aiLiteRunChat answers a queued question offline and files the answer
// under it, like chatRunAI does (chatSyncAI starts it on a goroutine and set
// chatAIBusy).
func aiLiteRunChat(prompt ChatMessage) {
	defer chatAIBusy.Store(false)
	defer func() {
		if r := recover(); r != nil {
			chatStreamEnd()
			logWarn("aiagent", "offline answer recovered: %v", r)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	run := &aiRun{promptID: prompt.ID, readOnly: true}
	chatStreamBegin(prompt.ID)
	question := strings.TrimSpace(prompt.Text)
	body, ok := aiLiteAnswer(ctx, run, question, 1400)
	if !ok {
		body = ""
		if offlineAIReady() {
			run.note("Thinking offline")
			body = aiOfflineModelAnswer(ctx, question)
		}
		if body == "" {
			body = aiOfflineNothingText()
		}
	}
	chatStreamEnd()
	reply := aiLiteReplyText(body)
	aiSetChips(prompt.ID, nil, "", nil)
	now := time.Now()
	answer := ChatMessage{ID: newChatMessageID(), Sender: chatAISender, Text: reply, Timestamp: now}
	chatMutex.Lock()
	chatUpdateLocked(chatTabAI, prompt.ID, func(m *ChatMessage) {
		m.Pending = false
		m.Error = ""
	})
	chatInsertAfterLocked(chatTabAI, prompt.ID, answer)
	if chatLiveTab.Load() == int32(chatTabAI) {
		chatMarkSeenLocked(chatTabAI)
	} else {
		chatTabs[chatTabAI].unread++
	}
	chatMutex.Unlock()
	chatDirty.Store(true)
	chatWakeSync()
}

// aiNoModelError reports whether err is the provider saying the model itself
// is gone: retired by the provider, or not open to this key. The catalogue's
// default model can be one it has shut down (Gemini 2.0 Flash, 1 June 2026),
// and a saved model can be one a provider retired later.
func aiNoModelError(err error) bool {
	var apiErr *groqError
	return errors.As(err, &apiErr) && apiErr.model
}

// aiOfflineChatReply answers on the device when no cloud model would take the
// question: the read-only tools first, then the installed offline model. ok is
// false when neither could answer, and the caller keeps its own sentence.
func aiOfflineChatReply(promptID, question string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	run := &aiRun{promptID: promptID, readOnly: true}
	if body, ok := aiLiteAnswer(ctx, run, question, 1400); ok {
		return body, true
	}
	if offlineAIReady() {
		if reply := aiOfflineModelAnswer(ctx, question); strings.TrimSpace(reply) != "" {
			return reply, true
		}
	}
	return "", false
}

// chatFileAnswerUnder files an answer under promptID and marks the question
// done: chatRunAI's way in when the answer came from the device (its usual
// path files a streamed answer itself).
func chatFileAnswerUnder(promptID, text string) {
	chatStreamEnd()
	aiSetChips(promptID, nil, "", nil)
	now := time.Now()
	answer := ChatMessage{ID: newChatMessageID(), Sender: chatAISender, Text: text, Timestamp: now}
	chatMutex.Lock()
	chatUpdateLocked(chatTabAI, promptID, func(m *ChatMessage) {
		m.Pending = false
		m.Error = ""
	})
	chatInsertAfterLocked(chatTabAI, promptID, answer)
	if chatLiveTab.Load() == int32(chatTabAI) {
		chatMarkSeenLocked(chatTabAI)
	} else {
		chatTabs[chatTabAI].unread++
	}
	chatMutex.Unlock()
	chatDirty.Store(true)
	noteScreensaverChat(chatAISender, text)
	ttsSpeakChatReply(text)
	chatWakeSync()
}

// ── Other ways in ────────────────────────────────────────────────────────

// aiAgentAskFromDeck opens Chat on the Juka AI tab and asks prompt through
// the agent (the command deck's entry point). Main thread.
func aiAgentAskFromDeck(prompt string) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return
	}
	if c := appConfig; c != nil {
		if idx := sceneIndexExact(c, chatSceneName); idx >= 0 && idx != currentSceneIndex {
			changeSceneTo(c, idx)
		}
	}
	chatEnsureLoaded()
	chatSelectTab(chatTabAI)
	if chatAskAI(prompt) {
		chatJumpToLatest()
	}
}

// aiVoiceWants reports a spoken question the read-only agent should take:
// one about this device that a tool can answer. Pure apart from the setting.
func aiVoiceWants(text string) bool {
	if !aiToolsOn() {
		return false
	}
	q := strings.ToLower(text)
	for _, w := range []string{"why won't", "why wont", "why doesn't", "why does my", "won't start", "wont start", "what's filling", "whats filling",
		"filling my", "free up", "space left", "battery drain", "draining", "what's wrong", "whats wrong", "check my wi", "is my wi",
		"internet working", "duplicate", "running hot", "why is it slow", "how much space"} {
		if strings.Contains(q, w) {
			return true
		}
	}
	return false
}

// aiAgentVoiceAnswer answers a spoken diagnostic question with read-only
// tools: through Groq when it can, else lite mode's first findings. Off the
// main thread.
func aiAgentVoiceAnswer(ctx context.Context, question string) (string, bool, error) {
	run := &aiRun{readOnly: true, voice: true}
	key := strings.TrimSpace(aiKeyNow())
	if key != "" && (IsOnline() || netReconnecting()) {
		messages := []map[string]any{
			{"role": "system", "content": aiSystemFor(run)},
			{"role": "user", "content": question},
		}
		reply, err := aiAgentLoop(ctx, run, key, groqCandidatesFor(groqModel()), messages)
		if err == nil {
			answer, _ := aiSplitFollowups(chatStripThink(reply))
			return answer, false, nil
		}
		if ctx.Err() != nil {
			return "", false, err
		}
		logWarn("aiagent", "voice agent failed, looking offline: %v", err)
	}
	body, ok := aiLiteAnswer(ctx, run, question, 600)
	if !ok {
		return "", true, errors.New("offline Juka has no check for that")
	}
	// Spoken: the first lines of what was found.
	var lines []string
	for _, l := range strings.Split(body, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
		if len(lines) == 5 {
			break
		}
	}
	return strings.Join(lines, ". "), true, nil
}
