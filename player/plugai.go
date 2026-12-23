package main

// plugai.go — Chat → Plug AI: describe a plugin and the AI builds it.
//
// The tab answers with any configured provider (Groq or whichever is chosen
// in Settings) and, without a key or internet, with the installed offline
// model plus a small built-in template maker for common requests (clock,
// battery, card space, memory, hello). A plugin the AI builds is written as a
// normal folder in plugins/ (plugin.json, POSIX sh entry, README.md), so it
// shows up in Settings → Plugins and the Start menu like any other plugin,
// and can be shared to Supabase from the same tab (plugshare.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// plugAIHelperSender is the name the helper answers under.
	plugAIHelperSender = chatAISender
	// Limits for files an AI or shared plugin may carry.
	plugAIFileMax  = 64 << 10
	plugAITotalMax = 256 << 10
	plugAIMaxFiles = 32
)

// plugAISpec is what the model (or the local template maker) asks to create.
type plugAISpec struct {
	Name        string            `json:"name"`
	Title       string            `json:"title"`
	Version     string            `json:"version"`
	Description string            `json:"description"`
	Author      string            `json:"author"`
	Icon        string            `json:"icon"`
	Entry       string            `json:"entry"`
	Actions     []plugAction      `json:"actions"`
	OnEnable    string            `json:"onEnable"`
	Permissions []string          `json:"permissions"`
	Files       map[string]string `json:"files"`
	// Models sometimes answer with one script instead of a files map; both
	// forms are accepted and written as the entry file.
	Script string `json:"script,omitempty"`
	Code   string `json:"code,omitempty"`
}

// plugAIEnvelope is the JSON shape the model is asked to answer with.
type plugAIEnvelope struct {
	Reply  string     `json:"reply"`
	Plugin plugAISpec `json:"plugin"`
}

// ── Asking and answering ─────────────────────────────────────────────────

// plugAIAsk queues a request in the Plug AI tab. It reports false when the
// text is empty.
func plugAIAsk(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	msg := newChatMessage(chatDisplayName(), text)
	msg.Own = true
	msg.Pending = true
	chatMutex.Lock()
	chatAppendLocked(chatTabPlug, msg)
	chatMutex.Unlock()
	chatDirty.Store(true)
	chatOutboxPoke()
	return true
}

// plugAISystemPrompt tells the model what to build and how to answer.
func plugAISystemPrompt() string {
	var b strings.Builder
	b.WriteString("You make plugins for JukaHub, a handheld game launcher. Answer with ONE JSON object only, no markdown: ")
	b.WriteString(`{"reply":"one short sentence for the user","plugin":{"name":"lowercase-id","title":"Name","version":"1.0.0","description":"...","author":"...","icon":"plugin","entry":"main.sh","actions":[{"id":"run","label":"Run"}],"onEnable":"run","permissions":[],"files":{"main.sh":"#!/bin/sh\n..."}}}. `)
	b.WriteString("A bare plugin object without the reply wrapper is also accepted. ")
	b.WriteString("JSON must be valid: escape every newline inside a string as \\n, use double quotes, and add no comments, trailing commas or code fences. ")
	b.WriteString("How a plugin runs: the entry is run from its own folder as `sh <entry> <action> --name=value ...` on a Linux handheld with BusyBox. ")
	b.WriteString("The action id is $1; remaining arguments are custom variables formatted as --name=value in any order. ")
	b.WriteString("stdout and stderr are combined; the first line becomes a toast and more lines show on the Plugins page, so print one short clear line and exit 0. ")
	b.WriteString("Rules for scripts: POSIX sh only (#!/bin/sh); no bash, no [[ ]], no arrays, no local, no function keyword, no python. Use one main.sh file for almost every plugin; add another file only when it is truly needed. ")
	b.WriteString("Use common tools such as awk, sed, grep, cut, tr, date, df, cat and printf. Do not use interactive commands, read from the keyboard or sleep. ")
	b.WriteString("Useful handheld paths: /mnt/SDCARD (fall back to /), /proc/meminfo, /proc/uptime, /proc/loadavg, /sys/class/power_supply/BAT0/capacity and BAT1 fallback, /sys/class/thermal/thermal_zone*/temp (divide by 1000 when above 1000), /sys/class/backlight/*/brightness and max_brightness, and `iwgetid -r` or `ip -4 -o addr` for the network. ")
	b.WriteString("Always handle missing files or commands with a friendly fallback sentence. ")
	b.WriteString("Write scripts with `case \"$1\" in ... esac` and one branch per action, plus a *) fallback branch; when the request asks for several things make one action per thing. ")
	b.WriteString("If the user names a custom variable, read it in a loop over \"$@\" matching --name=*. Otherwise keep the script short and simple, using if and case and simple tools. ")
	b.WriteString("onEnable names the action to run when the plugin is switched on; it must print a short status line. ")
	b.WriteString("If the request is vague, build a small useful plugin that fits the words and say what it does. ")
	b.WriteString("Rules for the manifest: name is lowercase letters, digits, '-' or '_' (max 32 characters) and unique; title is short. ")
	b.WriteString("files maps relative paths to text content and must include the entry; do not include plugin.json in files. Optional README.md is welcome. Entry must end in .sh or .py (use .sh). Each file at most 64 KB, all files at most 256 KB, at most 32 files. No binary files or symlinks. ")
	b.WriteString("actions lists 1 to 8 buttons with simple lowercase ids and short labels such as Battery, Show time, Free space; every action id must have a matching branch in the script; do not use ids starting with @. ")
	b.WriteString("permissions: use [] unless the plugin needs more. Add network only when the script uses the internet or network tools (wget, curl, ping, ip route), files only when it needs the user's home or files outside its folder, programs when it starts other apps, and settings only for JukaHub theme/profile actions. ")
	b.WriteString("icon is a glyph name such as plugin, apps, disk, clock, battery, settings. Reply with a short sentence that names the plugin and its buttons. ")
	b.WriteString(`Example JSON (the \n inside strings are real backslash-n escapes): {"reply":"Created Joke.","plugin":{"name":"joke","title":"Joke","version":"1.0.0","description":"Tells a short joke.","entry":"main.sh","actions":[{"id":"tell","label":"Tell a joke"}],"onEnable":"tell","permissions":[],"files":{"main.sh":"#!/bin/sh\ncase \"$1\" in\n    tell) echo \"Why did the handheld smile? It had a full charge.\" ;;\n    *) echo \"Unknown action: $1\" >&2; exit 1 ;;\nesac\n"}}}.`)
	return b.String()
}

// plugAIRun answers one Plug AI request. chatSyncAI starts it on a goroutine
// and sets chatAIBusy.
func plugAIRun(prompt ChatMessage) {
	defer chatAIBusy.Store(false)
	defer func() {
		if r := recover(); r != nil {
			chatStreamEnd()
			logWarn("plugai", "request recovered: %v", r)
		}
	}()
	ctx, release := chatAIRunBegin()
	defer release()
	question := strings.TrimSpace(prompt.Text)
	chatStreamBegin(prompt.ID)
	chatStreamUpdate(prompt.ID, aiProviderName()+": thinking…")
	var reply string
	key := aiKeyNow()
	if key != "" && IsOnline() && !netReconnecting() {
		messages := []map[string]string{
			{"role": "system", "content": plugAISystemPrompt()},
			{"role": "user", "content": question},
		}
		// The answer is JSON with a whole script inside: streaming it would
		// show raw JSON, so the bubble says what is happening and the finished
		// plugin summary replaces it.
		chatStreamUpdate(prompt.ID, aiProviderName()+": building plugin…")
		raw, err := chatGroqAskCtx(ctx, key, aiModelsNow(), messages, nil)
		if err == nil {
			reply = plugAIFromModel(ctx, question, chatStripThink(raw))
		} else {
			logWarn("plugai", "provider request failed: %v", err)
		}
	}
	if reply == "" {
		reply = plugAIFromLocal(ctx, question)
	}
	chatStreamEnd()
	now := time.Now()
	answer := ChatMessage{ID: newChatMessageID(), Sender: plugAIHelperSender, Text: reply, Timestamp: now}
	chatMutex.Lock()
	chatUpdateLocked(chatTabPlug, prompt.ID, func(m *ChatMessage) {
		m.Pending = false
		m.Error = ""
	})
	chatInsertAfterLocked(chatTabPlug, prompt.ID, answer)
	if chatLiveTab.Load() == int32(chatTabPlug) {
		chatMarkSeenLocked(chatTabPlug)
	} else {
		chatTabs[chatTabPlug].unread++
	}
	chatMutex.Unlock()
	chatDirty.Store(true)
	chatWakeSync()
}

// plugAIAppendAnswer adds a helper message to the Plug AI conversation (used
// by the Share and Download actions when they finish).
func plugAIAppendAnswer(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	answer := ChatMessage{ID: newChatMessageID(), Sender: plugAIHelperSender, Text: text, Timestamp: time.Now()}
	chatMutex.Lock()
	chatAppendLocked(chatTabPlug, answer)
	if chatLiveTab.Load() == int32(chatTabPlug) {
		chatMarkSeenLocked(chatTabPlug)
	} else {
		chatTabs[chatTabPlug].unread++
	}
	chatMutex.Unlock()
	chatDirty.Store(true)
	chatWakeSync()
}

// plugAIFromModel turns a model answer into a final reply. The spec in the
// JSON is applied first; a question the model did not wrap in JSON can still
// be understood by the local template maker; otherwise the model's words are
// returned.
func plugAIFromModel(ctx context.Context, question, raw string) string {
	if spec, ok := plugAIParseJSON(raw); ok {
		return plugAIApplyAndPhrase(ctx, spec, plugAIEnvelopeReply(raw))
	}
	if spec, ok := plugAIParseLocal(question); ok {
		return plugAIApplyAndPhrase(ctx, spec, "")
	}
	// Some models forget the JSON shape but still write a good script.
	if spec, ok := plugAISpecFromScript(question, raw); ok {
		return plugAIApplyAndPhrase(ctx, spec, "")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return plugAIHelpText()
	}
	return raw
}

// plugAIFromLocal answers without a cloud provider: the local template maker
// first, then the installed offline model when there is one.
func plugAIFromLocal(ctx context.Context, question string) string {
	if spec, ok := plugAIParseLocal(question); ok {
		return plugAIApplyAndPhrase(ctx, spec, "")
	}
	if offlineAIReady() {
		raw := aiOfflineModelAnswer(ctx, plugAISystemPrompt()+"\nUser: "+question)
		if spec, ok := plugAIParseJSON(raw); ok {
			return plugAIApplyAndPhrase(ctx, spec, plugAIEnvelopeReply(raw))
		}
		if spec, ok := plugAISpecFromScript(question, raw); ok {
			return plugAIApplyAndPhrase(ctx, spec, "")
		}
		if strings.TrimSpace(raw) != "" {
			return strings.TrimSpace(raw)
		}
	}
	return plugAIHelpText()
}

// plugAIApplyAndPhrase applies spec on the main thread, then returns note
// (the model's sentence) with the summary.
func plugAIApplyAndPhrase(ctx context.Context, spec plugAISpec, note string) string {
	summary, err := plugAIApplyOnMain(ctx, spec)
	if err != nil {
		if note != "" {
			return note + " (" + err.Error() + ")"
		}
		return "I could not create that plugin: " + err.Error()
	}
	if note != "" {
		return note + " " + summary
	}
	return summary
}

// ── Main-thread queue ────────────────────────────────────────────────────

// plugMainQueue runs plugin work on the main loop, where appConfig and the
// plugin catalogue live (LoadPlugins and the sheet state are main-thread
// only). chatTick drains it every frame.
var plugMainQueue struct {
	mu   sync.Mutex
	jobs []func()
}

// plugMainPost queues fn for the main loop.
func plugMainPost(fn func()) {
	if fn == nil {
		return
	}
	plugMainQueue.mu.Lock()
	plugMainQueue.jobs = append(plugMainQueue.jobs, fn)
	plugMainQueue.mu.Unlock()
	chatOutboxPoke()
}

// plugMainDrainUI runs the queued main-loop work (chatTick).
func plugMainDrainUI() {
	for {
		plugMainQueue.mu.Lock()
		if len(plugMainQueue.jobs) == 0 {
			plugMainQueue.mu.Unlock()
			return
		}
		fn := plugMainQueue.jobs[0]
		plugMainQueue.jobs = plugMainQueue.jobs[1:]
		plugMainQueue.mu.Unlock()
		fn()
	}
}

// plugAIApplyOnMain hands the plugin creation to the main loop and waits for
// it, like themeAIApplyOnMain.
func plugAIApplyOnMain(ctx context.Context, spec plugAISpec) (string, error) {
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	plugMainPost(func() {
		text, err := plugAIApplySpec(appConfig, spec)
		done <- result{text: text, err: err}
	})
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	select {
	case r := <-done:
		return r.text, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-t.C:
		return "", errors.New("creating the plugin timed out")
	}
}

// ── Parsing ──────────────────────────────────────────────────────────────

// plugAISpecHasChange reports whether the spec carries a plugin to write.
func plugAISpecHasChange(p plugAISpec) bool {
	return len(p.Files) > 0 || strings.TrimSpace(p.Script) != "" || strings.TrimSpace(p.Code) != ""
}

// plugAIParseJSON pulls the plugin out of a model answer, either wrapped in
// {"reply":...,"plugin":{...}} or as a bare plugin object.
func plugAIParseJSON(raw string) (plugAISpec, bool) {
	for _, s := range themeAIJSONCandidates(raw) {
		var env plugAIEnvelope
		if err := json.Unmarshal([]byte(s), &env); err == nil && plugAISpecHasChange(env.Plugin) {
			return env.Plugin, true
		}
		var spec plugAISpec
		if err := json.Unmarshal([]byte(s), &spec); err == nil && plugAISpecHasChange(spec) {
			return spec, true
		}
	}
	return plugAISpec{}, false
}

// plugAIEnvelopeReply is the reply sentence in a model answer.
func plugAIEnvelopeReply(raw string) string {
	for _, s := range themeAIJSONCandidates(raw) {
		var env plugAIEnvelope
		if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &env); err == nil {
			if reply := strings.TrimSpace(env.Reply); reply != "" {
				return reply
			}
		}
	}
	return ""
}

var (
	plugAIBranchPattern   = regexp.MustCompile(`^\(?([A-Za-z0-9_-]+(?:\s*\|\s*[A-Za-z0-9_-]+)*)\)`)
	plugAIIfActionPattern = regexp.MustCompile(`"(?:\$1|\$\{1\})"\s*(?:=|==)\s*"?([A-Za-z0-9_-]+)"?|"?([A-Za-z0-9_-]+)"?\s*(?:=|==)\s*"(?:\$1|\$\{1\})"`)
)

// plugAIExtractScript finds a shell script in a model answer that did not use
// the JSON shape: a fenced block tagged sh/bash/shell (or one that starts with
// a shell shebang or a case "$1" block), or the whole answer starting with a
// shebang. Pure.
func plugAIExtractScript(raw string) string {
	raw = strings.TrimPrefix(raw, "\ufeff")
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")
	inFence := false
	lang := ""
	var block []string
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			if !inFence {
				inFence = true
				lang = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(t, "```")))
				block = block[:0]
				continue
			}
			code := strings.TrimSpace(strings.Join(block, "\n"))
			if code != "" && plugAIScriptLooksSh(code, lang) {
				return code
			}
			inFence, lang, block = false, "", nil
			continue
		}
		if inFence {
			block = append(block, line)
		}
	}
	shebang := func(s string) bool {
		s = strings.TrimSpace(s)
		for _, head := range []string{"#!/bin/sh", "#!/bin/bash", "#!/usr/bin/env sh", "#!/usr/bin/env bash"} {
			if strings.HasPrefix(s, head) {
				return true
			}
		}
		return false
	}
	trimmed := strings.TrimSpace(raw)
	if shebang(trimmed) {
		return trimmed
	}
	// An unfenced script after a line of prose: only a line that itself
	// starts with the shebang counts, never a JSON string in the middle.
	for i, line := range lines {
		if shebang(line) {
			return strings.TrimSpace(strings.Join(lines[i:], "\n"))
		}
	}
	return ""
}

// plugAIScriptLooksSh reports whether a fenced block holds a shell script.
func plugAIScriptLooksSh(code, lang string) bool {
	if strings.Contains(lang, "sh") {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(code))
	return strings.HasPrefix(low, "#!/bin/sh") || strings.HasPrefix(low, "#!/bin/bash") ||
		strings.HasPrefix(low, "#!/usr/bin/env sh") || strings.HasPrefix(low, "#!/usr/bin/env bash") ||
		strings.Contains(low, `case "$1" in`)
}

// plugAIRequestTitle makes a short title from a request that did not name one.
func plugAIRequestTitle(question string) string {
	if t := plugAINameIn(question); t != "" {
		return t
	}
	stop := map[string]bool{
		"a": true, "an": true, "the": true, "plugin": true, "plugins": true, "make": true,
		"create": true, "build": true, "new": true, "simple": true, "small": true, "basic": true,
		"custom": true, "one": true, "me": true, "my": true, "our": true, "for": true,
		"that": true, "which": true, "to": true, "with": true, "shows": true, "show": true,
		"displays": true, "display": true, "prints": true, "print": true, "tells": true,
		"tell": true, "says": true, "say": true, "jukahub": true, "please": true, "i": true,
		"want": true, "need": true, "can": true, "you": true, "help": true, "button": true,
		"buttons": true, "it": true, "of": true, "on": true, "when": true, "then": true,
		"using": true, "use": true, "text": true,
	}
	q := themeAIStripAccents(strings.ToLower(question))
	var words []string
	for _, w := range strings.FieldsFunc(q, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	}) {
		if stop[w] || len(w) < 2 {
			continue
		}
		words = append(words, w)
		if len(words) == 3 {
			break
		}
	}
	if len(words) == 0 {
		return "Custom Plugin"
	}
	title := strings.Join(words, " ")
	r := []rune(title)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// plugAILabel turns an action id into a button label ("free_space" -> "Free space").
func plugAILabel(id string) string {
	s := strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(id))
	if s == "" {
		return "Run"
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// plugAIScriptActions reads the action branches of a plugin script when a
// model left the actions list empty or a script came without JSON. It reads
// case "$1" branches and if [ "$1" = ... ] checks. Pure.
func plugAIScriptActions(script string) []plugAction {
	var out []plugAction
	seen := map[string]bool{}
	add := func(id string) {
		if id == "" || id == "*" || strings.HasPrefix(id, "@") || seen[id] || len(out) >= 8 {
			return
		}
		seen[id] = true
		out = append(out, plugAction{ID: id, Label: plugAILabel(id)})
	}
	inCase := false
	depth := 0
	for _, raw := range strings.Split(script, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		low := strings.ToLower(line)
		if !inCase {
			if strings.HasPrefix(low, "case ") && strings.Contains(low, "$1") {
				inCase, depth = true, 1
				continue
			}
			for _, m := range plugAIIfActionPattern.FindAllStringSubmatch(line, -1) {
				id := m[1]
				if id == "" {
					id = m[2]
				}
				add(id)
			}
			continue
		}
		if strings.HasPrefix(low, "case ") {
			depth++
			continue
		}
		if low == "esac" || strings.HasPrefix(low, "esac ") || strings.HasPrefix(low, "esac;") {
			depth--
			if depth <= 0 {
				inCase = false
			}
			continue
		}
		if depth != 1 {
			continue
		}
		if m := plugAIBranchPattern.FindStringSubmatch(line); m != nil {
			// One button per branch: "stop|halt)" is still one Stop action.
			for _, part := range strings.Split(m[1], "|") {
				if id := strings.TrimSpace(part); id != "" {
					add(id)
					break
				}
			}
		}
	}
	return out
}

// plugAISpecFromScript turns a plain shell script from a model into a plugin.
// Pure.
func plugAISpecFromScript(question, raw string) (plugAISpec, bool) {
	script := plugAIExtractScript(raw)
	if script == "" {
		return plugAISpec{}, false
	}
	title := plugAIRequestTitle(question)
	id := plugAISlug(title)
	if id == "my-plugin" && title == "Custom Plugin" {
		id = "custom-plugin"
	}
	actions := plugAIScriptActions(script)
	if len(actions) == 0 {
		actions = []plugAction{{ID: "run", Label: "Run"}}
	}
	return plugAISpec{
		Name: id, Title: title, Version: "1.0.0", Description: title + " plugin made with Plug AI.",
		Entry: "main.sh", Actions: actions, OnEnable: actions[0].ID,
		Files: map[string]string{"main.sh": script},
	}, true
}

// plugAIStripCodeFence removes code fences a model put around a file body.
func plugAIStripCodeFence(s string) string {
	lines := strings.Split(s, "\n")
	trim := func() {
		for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
			lines = lines[1:]
		}
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
	}
	trim()
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "```") {
		lines = lines[1:]
		trim()
		if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
			lines = lines[:len(lines)-1]
		}
	}
	trim()
	return strings.Join(lines, "\n")
}

// plugAISanitizeScript prepares a script file a model sent: clean newlines,
// no code fences or BOM, a POSIX sh shebang for .sh files and a final newline.
func plugAISanitizeScript(name, content string) string {
	content = strings.TrimPrefix(content, "\ufeff")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".sh" && ext != ".py" {
		return content
	}
	s := plugAIStripCodeFence(content)
	if ext == ".py" {
		return strings.TrimRight(s, "\n") + "\n"
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "#!") {
		first := strings.ToLower(strings.TrimSpace(lines[0]))
		if strings.Contains(first, "sh") {
			lines[0] = "#!/bin/sh"
		} else {
			lines = append([]string{"#!/bin/sh"}, lines...)
		}
	} else {
		lines = append([]string{"#!/bin/sh"}, lines...)
	}
	s = strings.Join(lines, "\n")
	return strings.TrimRight(s, "\n") + "\n"
}

// plugAINamePattern picks a name out of phrases like "call it Battery Check".
var plugAINamePattern = regexp.MustCompile(`(?i)\b(?:call it|called|name it|named|title)\s+["']?([^"'\n,.;]+)`)

// plugAINameIn extracts the requested title, or "".
func plugAINameIn(request string) string {
	m := plugAINamePattern.FindStringSubmatch(request)
	if len(m) < 2 {
		return ""
	}
	name := strings.TrimSpace(strings.Trim(m[1], " \"'"))
	low := strings.ToLower(name)
	for _, sep := range []string{" with ", " and ", " on ", " for ", " using ", " plus "} {
		if i := strings.Index(low, sep); i >= 0 {
			name, low = strings.TrimSpace(name[:i]), low[:i]
		}
	}
	if strings.HasSuffix(low, " plugin") {
		name = strings.TrimSpace(name[:len(name)-7])
	}
	r := []rune(name)
	if len(r) > 40 {
		r = r[:40]
	}
	return strings.TrimSpace(string(r))
}

// plugAISlug turns a title into a safe plugin id.
func plugAISlug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	id := strings.Trim(b.String(), "-")
	if len(id) > 28 {
		id = strings.Trim(id[:28], "-")
	}
	if id == "" {
		id = "my-plugin"
	}
	if id[0] < 'a' || id[0] > 'z' {
		id = "p-" + id
	}
	if len(id) > 32 {
		id = id[:32]
	}
	if !pluginNamePattern().MatchString(id) {
		return "my-plugin"
	}
	return id
}

// plugTemplate is one built-in plugin branch the local maker can use. Several
// templates can join into one plugin with one button each.
type plugTemplate struct {
	Kind        string
	Name        string
	Title       string
	Desc        string
	ActionID    string
	ActionLabel string
	Permissions []string
	Branch      string
}

var plugAITemplateList = []plugTemplate{
	{Kind: "battery", Name: "battery-check", Title: "Battery", Desc: "Shows the battery level.", ActionID: "status", ActionLabel: "Battery", Branch: `    status)
        p=/sys/class/power_supply/BAT0/capacity
        [ -r "$p" ] || p=/sys/class/power_supply/BAT1/capacity
        if [ -r "$p" ]; then
            cap=$(cat "$p" 2>/dev/null)
            st=/sys/class/power_supply/BAT0/status
            [ -r "$st" ] || st=/sys/class/power_supply/BAT1/status
            state=""
            [ -r "$st" ] && state=$(cat "$st" 2>/dev/null)
            if [ -n "$state" ]; then
                echo "Battery: ${cap}% ($state)"
            else
                echo "Battery: ${cap}%"
            fi
        else
            echo "Battery level is not available here"
        fi
        ;;
`},
	{Kind: "clock", Name: "clock-plugin", Title: "Clock", Desc: "Shows the time and date.", ActionID: "now", ActionLabel: "Show time", Branch: `    now) echo "It is $(date '+%H:%M on %a %d %b')" ;;
`},
	{Kind: "space", Name: "card-space", Title: "Card Space", Desc: "Shows free space on the SD card.", ActionID: "free", ActionLabel: "Free space", Branch: `    free)
        dir=/mnt/SDCARD
        [ -d "$dir" ] || dir=/
        out=$(df -h "$dir" 2>/dev/null | awk 'NR==2 {print $4 " free of " $2}')
        if [ -n "$out" ]; then echo "$out"; else echo "Card space is not available here"; fi
        ;;
`},
	{Kind: "memory", Name: "memory-check", Title: "Memory", Desc: "Shows free memory.", ActionID: "ram", ActionLabel: "Free memory", Branch: `    ram)
        if [ -r /proc/meminfo ]; then
            out=$(awk '/MemTotal:/ {t=$2} /MemAvailable:/ {a=$2} END {if (t>0) printf "%d MB free of %d MB", a/1024, t/1024}' /proc/meminfo)
            if [ -n "$out" ]; then echo "Memory: $out"; else echo "Memory info is not available here"; fi
        else
            echo "Memory info is not available here"
        fi
        ;;
`},
	{Kind: "uptime", Name: "uptime-check", Title: "Uptime", Desc: "Shows how long the device has been on.", ActionID: "uptime", ActionLabel: "Uptime", Branch: `    uptime)
        if [ -r /proc/uptime ]; then
            awk '{d=int($1/86400); h=int(($1%86400)/3600); m=int(($1%3600)/60); if (d>0) printf "Uptime: %dd %dh %dm\n", d, h, m; else if (h>0) printf "Uptime: %dh %dm\n", h, m; else printf "Uptime: %dm\n", m}' /proc/uptime
        else
            echo "Uptime is not available here"
        fi
        ;;
`},
	{Kind: "temperature", Name: "temperature-check", Title: "Temperature", Desc: "Shows the chip temperature.", ActionID: "temp", ActionLabel: "Temperature", Branch: `    temp)
        found=0
        for z in /sys/class/thermal/thermal_zone*/temp; do
            [ -r "$z" ] || continue
            t=$(cat "$z" 2>/dev/null)
            case "$t" in ''|*[!0-9]*) continue ;; esac
            if [ "$t" -gt 1000 ] 2>/dev/null; then
                echo "Temperature: $((t / 1000))C"
            else
                echo "Temperature: ${t}C"
            fi
            found=1
            break
        done
        [ "$found" = "1" ] || echo "Temperature is not available here"
        ;;
`},
	{Kind: "network", Name: "network-check", Title: "Network", Desc: "Shows the Wi-Fi name or IP address.", ActionID: "net", ActionLabel: "Network", Permissions: []string{"network"}, Branch: `    net)
        ssid=""
        if command -v iwgetid >/dev/null 2>&1; then
            ssid=$(iwgetid -r 2>/dev/null)
        fi
        if [ -n "$ssid" ]; then
            echo "Wi-Fi: $ssid"
        else
            ip4=$(ip -4 -o addr show scope global 2>/dev/null | awk 'NR==1 {split($4,a,"/"); print a[1]}')
            if [ -n "$ip4" ]; then
                echo "Network: $ip4"
            else
                echo "No network connection found"
            fi
        fi
        ;;
`},
	{Kind: "brightness", Name: "brightness-check", Title: "Brightness", Desc: "Shows the screen brightness.", ActionID: "bright", ActionLabel: "Brightness", Branch: `    bright)
        for b in /sys/class/backlight/*/brightness; do
            [ -r "$b" ] || continue
            cur=$(cat "$b" 2>/dev/null)
            max="${b%brightness}max_brightness"
            if [ -r "$max" ]; then
                top=$(cat "$max" 2>/dev/null)
                if [ -n "$cur" ] && [ -n "$top" ] && [ "$top" -gt 0 ] 2>/dev/null; then
                    echo "Brightness: $((cur * 100 / top))%"
                    exit 0
                fi
            fi
            if [ -n "$cur" ]; then echo "Brightness: $cur"; exit 0; fi
        done
        echo "Brightness is not available here"
        ;;
`},
	{Kind: "device", Name: "device-info", Title: "Device Info", Desc: "Shows the device and kernel details.", ActionID: "device", ActionLabel: "Device info", Branch: `    device)
        echo "$(uname -srm 2>/dev/null || echo JukaHub device)"
        if [ -r /proc/loadavg ]; then
            awk '{print "Load: " $1 " " $2 " " $3}' /proc/loadavg
        fi
        ;;
`},
	{Kind: "dice", Name: "dice-roll", Title: "Dice", Desc: "Rolls a six-sided die.", ActionID: "roll", ActionLabel: "Roll dice", Branch: `    roll)
        awk 'BEGIN { srand(); print "Dice: " int(rand() * 6) + 1 }'
        ;;
`},
	{Kind: "coin", Name: "coin-flip", Title: "Coin Flip", Desc: "Flips a coin.", ActionID: "flip", ActionLabel: "Flip coin", Branch: `    flip)
        awk 'BEGIN { srand(); if (int(rand() * 2) == 0) print "Coin: Heads"; else print "Coin: Tails" }'
        ;;
`},
	{Kind: "hello", Name: "hello-plugin", Title: "Hello Plugin", Desc: "Says hello from a small JukaHub plugin.", ActionID: "hello", ActionLabel: "Say hello", Branch: `    hello) echo "Hello from hello-plugin" ;;
`},
}

// plugAIJoinTitles joins template titles: "Battery and Memory", "A, B and C".
func plugAIJoinTitles(ts []plugTemplate) string {
	names := make([]string, 0, len(ts))
	for _, t := range ts {
		names = append(names, t.Title)
	}
	switch len(names) {
	case 0:
		return "Plugin"
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// plugAIGenericRequest reports whether a request asks for a plugin with no
// special job, so the hello template fits.
func plugAIGenericRequest(q string) bool {
	tokens := strings.FieldsFunc(q, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	if len(tokens) == 0 {
		return false
	}
	allowed := map[string]bool{
		"a": true, "an": true, "the": true, "plugin": true, "plugins": true,
		"make": true, "create": true, "build": true, "new": true, "me": true, "my": true,
		"for": true, "please": true, "simple": true, "small": true, "basic": true,
		"demo": true, "example": true, "starter": true, "test": true, "one": true,
		"jukahub": true, "called": true, "named": true, "name": true, "title": true,
		"call": true, "it": true,
	}
	hasPlugin, hasAction := false, false
	for _, t := range tokens {
		if !allowed[t] {
			return false
		}
		if t == "plugin" || t == "plugins" {
			hasPlugin = true
		}
		if t == "make" || t == "create" || t == "build" {
			hasAction = true
		}
	}
	return hasPlugin || hasAction
}

// plugAIParseLocal understands requests without a model. It can join several
// templates into one plugin with a button for each part.
func plugAIParseLocal(request string) (plugAISpec, bool) {
	q := themeAIStripAccents(strings.TrimSpace(request))
	if q == "" {
		return plugAISpec{}, false
	}
	hasWord := func(words ...string) bool {
		for _, w := range words {
			if themeAIWordIndex(q, w) >= 0 {
				return true
			}
		}
		return false
	}
	kinds := map[string]bool{}
	add := func(names ...string) {
		for _, name := range names {
			kinds[name] = true
		}
	}
	if hasWord("battery", "charge", "charging", "battery level") {
		add("battery")
	}
	if hasWord("clock", "time", "date") {
		add("clock")
	}
	if hasWord("storage", "disk", "space", "sd card", "free card", "card space", "free space") {
		add("space")
	}
	if hasWord("memory", "ram", "free memory") {
		add("memory")
	}
	if hasWord("uptime", "how long", "boot time") {
		add("uptime")
	}
	if hasWord("temperature", "temp", "thermal", "heat", "cpu temp", "chip temp") {
		add("temperature")
	}
	if hasWord("wifi", "wi-fi", "wireless", "network", "internet", "connection", "ssid", "ip address", "my ip") {
		add("network")
	}
	if hasWord("brightness", "backlight", "screen brightness") {
		add("brightness")
	}
	system := hasWord("system monitor", "system status", "device status", "overview", "all stats", "health check", "system info")
	if system {
		add("battery", "space", "memory", "uptime", "temperature")
	}
	if hasWord("device info", "about device", "device name", "hardware", "kernel", "uname", "hostname", "host name") {
		add("device")
	}
	if hasWord("dice", "die roll", "roll a die", "roll dice", "random number") {
		add("dice")
	}
	if hasWord("coin flip", "flip a coin", "coin", "heads or tails") {
		add("coin")
	}
	helloAsk := hasWord("hello", "greet", "greeting", "welcome") &&
		(hasWord("plugin", "create", "make", "build") || hasWord("say hello", "hello plugin", "greeting plugin"))
	callAsk := hasWord("call it", "called", "name it", "named")
	if len(kinds) == 0 && (helloAsk || callAsk || plugAIGenericRequest(q)) {
		add("hello")
	}
	if len(kinds) == 0 {
		return plugAISpec{}, false
	}
	var chosen []plugTemplate
	for _, t := range plugAITemplateList {
		if kinds[t.Kind] {
			chosen = append(chosen, t)
		}
	}
	if len(chosen) == 0 {
		return plugAISpec{}, false
	}
	givenTitle := plugAINameIn(request)
	title := givenTitle
	if title == "" {
		switch {
		case system && len(chosen) > 1:
			title = "System Monitor"
		case len(chosen) == 1:
			title = chosen[0].Title
		default:
			title = plugAIJoinTitles(chosen)
		}
	}
	id := ""
	if givenTitle == "" && len(chosen) == 1 && !(system && len(chosen) > 1) {
		id = chosen[0].Name
	} else {
		id = plugAISlug(title)
	}
	actions := make([]plugAction, 0, len(chosen))
	var permAsk []string
	for _, t := range chosen {
		actions = append(actions, plugAction{ID: t.ActionID, Label: t.ActionLabel})
		permAsk = append(permAsk, t.Permissions...)
	}
	perms, _ := plugPermsDeclared(PluginInfo{Permissions: permAsk})
	desc := chosen[0].Desc
	if len(chosen) > 1 {
		if system {
			desc = "Shows battery, card space, memory, uptime and chip temperature."
		} else {
			desc = "Shows " + strings.ToLower(plugAIJoinTitles(chosen)) + "."
		}
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\ncase \"$1\" in\n")
	for _, t := range chosen {
		branch := t.Branch
		if t.Kind == "hello" {
			branch = "    hello) echo \"Hello from " + id + "\" ;;\n"
		}
		b.WriteString(branch)
	}
	b.WriteString("    *) echo \"Unknown action: $1\" >&2; exit 1 ;;\nesac\n")
	return plugAISpec{
		Name: id, Title: title, Version: "1.0.0", Description: desc,
		Entry: "main.sh", Actions: actions, OnEnable: actions[0].ID,
		Permissions: perms, Files: map[string]string{"main.sh": b.String()},
	}, true
}

// plugAIHelpText is what Plug AI says when it did not understand a request
// and no model could answer.
func plugAIHelpText() string {
	return "I couldn't build that plugin. Try \"a plugin with buttons for battery, memory and card space\", " +
		"\"a system monitor plugin\", \"a plugin that shows uptime and temperature\", " +
		"\"a network and brightness plugin\", or \"call it Card Watch, a plugin that shows free card space\". " +
		"Add an AI key in Settings → General for freer requests. " +
		"Use the Share chip to upload a plugin to Supabase, or the Download chip to install plugins other people shared."
}

// ── Applying ─────────────────────────────────────────────────────────────

var plugAIPathSegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// plugAICleanFiles checks the file map a plugin carries: safe relative paths,
// text only, bounded sizes, and entry present with a known extension.
func plugAICleanFiles(entry string, files map[string]string) (map[string]string, error) {
	if len(files) == 0 {
		return nil, errors.New("the plugin has no files")
	}
	if len(files) > plugAIMaxFiles {
		return nil, fmt.Errorf("too many files (at most %d)", plugAIMaxFiles)
	}
	out := make(map[string]string, len(files))
	total := 0
	for raw, content := range files {
		name := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
		name = strings.TrimPrefix(name, "./")
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") || strings.ContainsAny(name, ":\x00") {
			return nil, fmt.Errorf("unsafe file path %q", raw)
		}
		if strings.EqualFold(name, "plugin.json") {
			return nil, errors.New("files must not include plugin.json (the manifest is written separately)")
		}
		segs := strings.Split(name, "/")
		if len(segs) > 4 {
			return nil, fmt.Errorf("file path %q is too deep", raw)
		}
		for _, seg := range segs {
			if seg == "" || seg == "." || seg == ".." || !plugAIPathSegment.MatchString(seg) {
				return nil, fmt.Errorf("unsafe file path %q", raw)
			}
		}
		if strings.Contains(content, "\x00") {
			return nil, fmt.Errorf("%s is not a text file", name)
		}
		if len(content) > plugAIFileMax {
			return nil, fmt.Errorf("%s is larger than %d KB", name, plugAIFileMax/1024)
		}
		total += len(content)
		if total > plugAITotalMax {
			return nil, fmt.Errorf("the plugin is larger than %d KB", plugAITotalMax/1024)
		}
		out[name] = content
	}
	if _, ok := out[entry]; !ok {
		return nil, fmt.Errorf("the entry file %q is not in files", entry)
	}
	ext := strings.ToLower(filepath.Ext(entry))
	if ext != ".sh" && ext != ".py" {
		return nil, errors.New("the entry must be a .sh or .py script")
	}
	return out, nil
}

// plugAIEntryPath normalises a manifest entry path: forward slashes, no
// leading ./. Pure.
func plugAIEntryPath(entry string) string {
	entry = strings.TrimSpace(strings.ReplaceAll(entry, "\\", "/"))
	for strings.HasPrefix(entry, "./") {
		entry = strings.TrimPrefix(entry, "./")
	}
	return entry
}

// plugAIOneLine trims a display field to one short line.
func plugAIOneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > max {
		r = r[:max]
	}
	return strings.TrimSpace(string(r))
}

// plugAIActionKnown reports whether actions holds id.
func plugAIActionKnown(actions []plugAction, id string) bool {
	for _, a := range actions {
		if a.ID == id {
			return true
		}
	}
	return false
}

// plugAIApplySpec writes the spec as plugins/<name>/ and rescans. Main thread
// only.
func plugAIApplySpec(config *Config, spec plugAISpec) (string, error) {
	rawName := strings.ToLower(strings.TrimSpace(spec.Name))
	title := strings.TrimSpace(spec.Title)
	id := rawName
	if id == "" || !pluginNamePattern().MatchString(id) {
		base := title
		if base == "" {
			base = strings.TrimSpace(spec.Name)
		}
		id = plugAISlug(base)
	}
	if title == "" {
		if strings.ContainsAny(strings.TrimSpace(spec.Name), " _-") {
			title = strings.TrimSpace(spec.Name)
		} else {
			title = plugTitle(id, "")
		}
	}
	root := pluginDir
	if root == "" {
		root = "plugins"
	}
	dest := filepath.Join(root, id)
	if _, err := os.Stat(dest); err == nil {
		return "", fmt.Errorf("a plugin named %q already exists — ask for a different name", id)
	}
	files := make(map[string]string, len(spec.Files)+1)
	for raw, content := range spec.Files {
		files[raw] = content
	}
	if len(files) == 0 {
		script := spec.Script
		if strings.TrimSpace(script) == "" {
			script = spec.Code
		}
		if strings.TrimSpace(script) != "" {
			guess := plugAIEntryPath(spec.Entry)
			ext := strings.ToLower(filepath.Ext(guess))
			if guess == "" || (ext != ".sh" && ext != ".py") {
				guess = "main.sh"
			}
			files[guess] = script
		}
	}
	// Some models include a manifest; the real one is written below.
	for raw := range files {
		norm := strings.TrimPrefix(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")), "./")
		if strings.EqualFold(norm, "plugin.json") {
			delete(files, raw)
		}
	}
	entry := plugAIEntryPath(spec.Entry)
	if _, ok := files[entry]; entry == "" || !ok {
		pick := ""
		for _, cand := range []string{"main.sh", "plugin.sh", "run.sh", "main.py", "plugin.py"} {
			if _, ok := files[cand]; ok {
				pick = cand
				break
			}
		}
		if pick == "" {
			names := make([]string, 0, len(files))
			for name := range files {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				ext := strings.ToLower(filepath.Ext(name))
				if ext == ".sh" || ext == ".py" {
					pick = name
					break
				}
			}
		}
		if pick == "" {
			pick = "main.sh"
		}
		entry = pick
	}
	for raw, content := range files {
		files[raw] = plugAISanitizeScript(raw, content)
	}
	files, err := plugAICleanFiles(entry, files)
	if err != nil {
		return "", err
	}

	actions := plugCleanActions(spec.Actions)
	clean := make([]plugAction, 0, len(actions))
	seen := map[string]bool{}
	for _, a := range actions {
		if strings.HasPrefix(a.ID, "@") || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		clean = append(clean, a)
	}
	actions = clean
	if len(actions) == 0 {
		// A model may leave the button list empty; the script's branches
		// still say which buttons fit.
		if content, ok := files[entry]; ok && strings.EqualFold(filepath.Ext(entry), ".sh") {
			actions = plugAIScriptActions(content)
		}
	}
	if len(actions) == 0 {
		actions = []plugAction{{ID: "run", Label: "Run"}}
	}
	onEnable := strings.TrimSpace(spec.OnEnable)
	if !plugAIActionKnown(actions, onEnable) {
		onEnable = actions[0].ID
	}
	perms, _ := plugPermsDeclared(PluginInfo{Permissions: spec.Permissions, Actions: actions})
	version := strings.TrimSpace(spec.Version)
	if version == "" {
		version = "1.0.0"
	}
	desc := strings.TrimSpace(spec.Description)
	if desc == "" {
		desc = title + " for JukaHub."
	}
	author := strings.TrimSpace(spec.Author)
	if author == "" {
		author = strings.TrimSpace(userName(config))
	}
	icon := strings.TrimSpace(spec.Icon)
	if icon == "" {
		icon = "plugin"
	}
	title = plugAIOneLine(title, 40)
	desc = plugAIOneLine(desc, 300)
	author = plugAIOneLine(author, 40)
	version = plugAIOneLine(version, 16)
	icon = plugAIOneLine(icon, 24)
	manifest := pluginScaffoldManifest{
		SchemaVersion: plugSchemaVersion,
		Name:          id,
		Title:         title,
		Version:       version,
		Description:   desc,
		Author:        author,
		Entry:         entry,
		Icon:          icon,
		Enabled:       true,
		Permissions:   perms,
		Actions:       actions,
		OnEnable:      onEnable,
		Quick:         []string{actions[0].ID},
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", err
	}
	data = append(data, '\n')

	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("a plugin named %q already exists — ask for a different name", id)
		}
		return "", err
	}
	cleanup := func(err error) (string, error) {
		_ = os.RemoveAll(dest)
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dest, "plugin.json"), data, 0o644); err != nil {
		return cleanup(err)
	}
	for name, content := range files {
		target := filepath.Join(dest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return cleanup(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(strings.ToLower(name), ".sh") {
			mode = 0o755
		}
		if err := os.WriteFile(target, []byte(content), mode); err != nil {
			return cleanup(err)
		}
	}
	if _, ok := files["README.md"]; !ok {
		readme := "# " + title + "\n\n" +
			"A JukaHub plugin made with Plug AI.\n\n" +
			"- `plugin.json` is the manifest (`schemaVersion` " + fmt.Sprint(plugSchemaVersion) + ").\n" +
			"- `" + entry + "` answers its actions; the action id is `$1`.\n" +
			"- Switch it on in Settings → Plugins; its buttons join the Start menu under Plugins.\n"
		_ = os.WriteFile(filepath.Join(dest, "README.md"), []byte(readme), 0o644)
	}
	if config != nil {
		LoadPlugins(config)
	}
	return fmt.Sprintf("Created plugin \"%s\" (%s) in plugins/ with %d file(s). Find it in Settings → Plugins and the Start menu under Plugins. Use the Share chip to upload it to Supabase.", title, id, len(files)), nil
}
