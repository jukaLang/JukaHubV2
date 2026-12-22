package main

// themeai.go — Chat → Theme AI: describe the look you want and the AI makes it.
//
// The tab works with any answering provider (Groq or whichever is chosen in
// Settings) and, without a key or internet, with the installed offline model
// and a small built-in keyword parser for common requests (a console style, a
// colour, a Home layout, a text size, or a reset).
//
// A theme the AI builds is saved as a normal theme file, themes/ai-theme.json,
// and applied with applyThemePreset, so it survives a restart, shows up in the
// gallery like every other custom theme and follows the usual theme rules
// (wallpaper, readability, menu colour reset).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// themeAIThemeID is the file name (without .json) the AI theme is saved under.
const themeAIThemeID = "ai-theme"

// themeAIHelperSender is the name the local helper answers under.
const themeAIHelperSender = chatAISender

// themeAISpec is what the model (or the local parser) asks to change. Every
// field is optional; an empty one leaves that part of the theme alone.
type themeAISpec struct {
	Name          string `json:"name"`
	Summary       string `json:"summary"`
	Preset        string `json:"preset"`
	Background    string `json:"background"`
	Surface       string `json:"surface"`
	SurfaceAlt    string `json:"surfaceAlt"`
	SurfaceRaised string `json:"surfaceRaised"`
	Text          string `json:"text"`
	TextSecondary string `json:"textSecondary"`
	TextTertiary  string `json:"textTertiary"`
	Accent        string `json:"accent"`
	Focus         string `json:"focus"`
	Button        string `json:"button"`
	Label         string `json:"label"`
	Input         string `json:"input"`
	BorderSubtle  string `json:"borderSubtle"`
	BorderDefault string `json:"borderDefault"`
	BorderFocus   string `json:"borderFocus"`
	Bloom         string `json:"bloom"`
	Bloom2        string `json:"bloom2"`
	Success       string `json:"success"`
	Warning       string `json:"warning"`
	Danger        string `json:"danger"`
	Info          string `json:"info"`
	Overlay       string `json:"overlay"`
	Layout        string `json:"layout"`
	Carousel      string `json:"carousel"`
	TileRadius    *int   `json:"tileRadius"`
	FocusRing     string `json:"focusRing"`
	FocusRing2    string `json:"focusRing2"`
	TextScale     *int   `json:"textScale"`
	BubbleStyle   string `json:"bubbleStyle"`
	Reset         bool   `json:"reset"`
}

// themeAIEnvelope is the JSON shape the model is asked to answer with.
type themeAIEnvelope struct {
	Reply string      `json:"reply"`
	Theme themeAISpec `json:"theme"`
}

// ── Asking and answering ─────────────────────────────────────────────────

// themeAIAsk queues a request in the Theme AI tab. It reports false when the
// text is empty.
func themeAIAsk(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	msg := newChatMessage(chatDisplayName(), text)
	msg.Own = true
	msg.Pending = true
	chatMutex.Lock()
	chatAppendLocked(chatTabTheme, msg)
	chatMutex.Unlock()
	chatDirty.Store(true)
	chatOutboxPoke()
	return true
}

// themeAISystemPrompt tells the model what it can change and how to answer.
func themeAISystemPrompt() string {
	var b strings.Builder
	b.WriteString("You customize the JukaHub user interface. Answer with ONE JSON object only, no markdown: ")
	b.WriteString(`{"reply":"one short sentence for the user","theme":{...}}. `)
	b.WriteString("The theme object may contain any of these keys: ")
	b.WriteString(`preset (built-in look id), name, summary, background, surface, surfaceAlt, surfaceRaised, text, textSecondary, textTertiary, accent, focus, button, label, input, borderSubtle, borderDefault, borderFocus, bloom, bloom2, success, warning, danger, info (all #rrggbb colours), overlay (#rrggbb or #rrggbbaa), `)
	b.WriteString(`layout ("tabs","dashboard","grid","carousel","widgets"), carousel ("hub","ps4","ps1","ps2","ps3","psp","ios","android","strip","switch","text","library"), `)
	b.WriteString(`tileRadius (0..32), focusRing (#rrggbb), focusRing2 (#rrggbb), textScale (85..145 percent), bubbleStyle ("rounded", "square", "soft", "pill"), reset (true restores the default theme). `)
	b.WriteString("Leave out anything the user did not ask to change; to change many things at once, set every key the user asks for in one answer. ")
	b.WriteString("A bare theme object without the reply wrapper is also accepted. ")
	b.WriteString("Built-in preset ids: ")
	b.WriteString(strings.Join(themePresetOrder, ", "))
	b.WriteString(". ")
	if c := appConfig; c != nil {
		b.WriteString("Now in use: preset ")
		name := themePresetName(c)
		if name == "" {
			name = "hub"
		}
		b.WriteString(name)
		b.WriteString(", layout ")
		b.WriteString(homeArrangement(c))
		if c.Variables.Custom != nil {
			if menu := menuColourValue(c); menu != menuColourTheme {
				b.WriteString(", accent " + menu)
			}
		}
	}
	b.WriteString(".")
	return b.String()
}

// themeAIRun answers one Theme AI request. chatSyncAI starts it on a
// goroutine and sets chatAIBusy.
func themeAIRun(prompt ChatMessage) {
	defer chatAIBusy.Store(false)
	defer func() {
		if r := recover(); r != nil {
			chatStreamEnd()
			logWarn("themeai", "request recovered: %v", r)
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
			{"role": "system", "content": themeAISystemPrompt()},
			{"role": "user", "content": question},
		}
		raw, err := chatGroqAskCtx(ctx, key, aiModelsNow(), messages, func(partial string) {
			chatStreamUpdate(prompt.ID, partial)
		})
		if err == nil {
			reply = themeAIFromModel(ctx, question, chatStripThink(raw))
		} else {
			logWarn("themeai", "provider request failed: %v", err)
		}
	}
	if reply == "" {
		reply = themeAIFromLocal(ctx, question)
	}
	chatStreamEnd()
	now := time.Now()
	answer := ChatMessage{ID: newChatMessageID(), Sender: themeAIHelperSender, Text: reply, Timestamp: now}
	chatMutex.Lock()
	chatUpdateLocked(chatTabTheme, prompt.ID, func(m *ChatMessage) {
		m.Pending = false
		m.Error = ""
	})
	chatInsertAfterLocked(chatTabTheme, prompt.ID, answer)
	if chatLiveTab.Load() == int32(chatTabTheme) {
		chatMarkSeenLocked(chatTabTheme)
	} else {
		chatTabs[chatTabTheme].unread++
	}
	chatMutex.Unlock()
	chatDirty.Store(true)
	chatWakeSync()
}

// themeAIFromModel turns a model answer into a final reply. The spec in the
// JSON is applied first; a question the model did not wrap in JSON can still
// be understood by the local parser; otherwise the model's words are returned.
func themeAIFromModel(ctx context.Context, question, raw string) string {
	if spec, ok := themeAIParseJSON(raw); ok {
		return themeAIApplyAndPhrase(ctx, spec, themeAIEnvelopeReply(raw))
	}
	if spec, ok := themeAIParseLocal(question); ok {
		return themeAIApplyAndPhrase(ctx, spec, "")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return themeAIHelpText()
	}
	return raw
}

// themeAIFromLocal answers without a cloud provider: the local parser first,
// then the installed offline model when there is one.
func themeAIFromLocal(ctx context.Context, question string) string {
	if spec, ok := themeAIParseLocal(question); ok {
		return themeAIApplyAndPhrase(ctx, spec, "")
	}
	if offlineAIReady() {
		raw := aiOfflineModelAnswer(ctx, themeAISystemPrompt()+"\nUser: "+question)
		if spec, ok := themeAIParseJSON(raw); ok {
			return themeAIApplyAndPhrase(ctx, spec, themeAIEnvelopeReply(raw))
		}
		if strings.TrimSpace(raw) != "" {
			return strings.TrimSpace(raw)
		}
	}
	return themeAIHelpText()
}

// themeAIApplyAndPhrase applies spec on the main thread, then returns note
// (the model's sentence) or the applied summary.
func themeAIApplyAndPhrase(ctx context.Context, spec themeAISpec, note string) string {
	summary, err := themeAIApplyOnMain(ctx, spec)
	if err != nil {
		if note != "" {
			return note + " (" + err.Error() + ")"
		}
		return "I could not apply that theme: " + err.Error()
	}
	if note != "" {
		return note
	}
	return summary
}

// themeAIApplyQueue runs theme changes on the main loop, where the rest of the
// interface state lives (see themeAIDrainUI).
type themeAIApplyJob struct {
	fn   func() (string, error)
	done chan themeAIApplyResult
}

type themeAIApplyResult struct {
	text string
	err  error
}

var themeAIApplyQueue struct {
	mu   sync.Mutex
	jobs []themeAIApplyJob
}

// themeAIApplyOnMain hands the change to the main loop and waits for it.
func themeAIApplyOnMain(ctx context.Context, spec themeAISpec) (string, error) {
	job := themeAIApplyJob{
		fn:   func() (string, error) { return themeAIApplySpec(appConfig, spec) },
		done: make(chan themeAIApplyResult, 1),
	}
	themeAIApplyQueue.mu.Lock()
	themeAIApplyQueue.jobs = append(themeAIApplyQueue.jobs, job)
	themeAIApplyQueue.mu.Unlock()
	chatOutboxPoke()
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	select {
	case r := <-job.done:
		return r.text, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-t.C:
		return "", errors.New("the theme change timed out")
	}
}

// themeAIDrainUI runs queued theme changes. The chat tick calls it every frame.
func themeAIDrainUI() {
	for {
		themeAIApplyQueue.mu.Lock()
		if len(themeAIApplyQueue.jobs) == 0 {
			themeAIApplyQueue.mu.Unlock()
			return
		}
		job := themeAIApplyQueue.jobs[0]
		themeAIApplyQueue.jobs = themeAIApplyQueue.jobs[1:]
		themeAIApplyQueue.mu.Unlock()
		text, err := job.fn()
		job.done <- themeAIApplyResult{text: text, err: err}
	}
}

// ── Parsing ──────────────────────────────────────────────────────────────

var themeAIJSONObject = regexp.MustCompile(`(?s)\{.*\}`)

// themeAISpecHasChange reports whether the spec asks to change anything.
func themeAISpecHasChange(t themeAISpec) bool {
	if t.Reset || t.TileRadius != nil || t.TextScale != nil {
		return true
	}
	for _, v := range []string{
		t.Name, t.Summary, t.Preset, t.Background, t.Surface, t.SurfaceAlt, t.SurfaceRaised,
		t.Text, t.TextSecondary, t.TextTertiary, t.Accent, t.Focus, t.Button, t.Label, t.Input,
		t.BorderSubtle, t.BorderDefault, t.BorderFocus, t.Bloom, t.Bloom2,
		t.Success, t.Warning, t.Danger, t.Info, t.Overlay,
		t.Layout, t.Carousel, t.FocusRing, t.FocusRing2,
	} {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// themeAIJSONCandidates lists the JSON objects a model answer may hold: the
// whole text, then each object found by decoding from a '{' onward (tolerates
// prose or markdown around the object).
func themeAIJSONCandidates(raw string) []string {
	raw = strings.TrimSpace(raw)
	trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(raw, "```json"), "```"), "```"))
	out := []string{trimmed}
	for i := 0; i < len(raw); i++ {
		if raw[i] != '{' {
			continue
		}
		var obj json.RawMessage
		if err := json.NewDecoder(strings.NewReader(raw[i:])).Decode(&obj); err == nil && len(obj) > 0 {
			s := string(obj)
			if s != trimmed {
				out = append(out, s)
			}
		}
	}
	return out
}

// themeAIParseJSON pulls the theme out of a model answer, either wrapped in
// {"reply":...,"theme":{...}} or as a bare theme object. A reply with no theme
// change is not a spec.
func themeAIParseJSON(raw string) (themeAISpec, bool) {
	for _, s := range themeAIJSONCandidates(raw) {
		var env themeAIEnvelope
		if err := json.Unmarshal([]byte(s), &env); err == nil && themeAISpecHasChange(env.Theme) {
			return env.Theme, true
		}
		var spec themeAISpec
		if err := json.Unmarshal([]byte(s), &spec); err == nil && themeAISpecHasChange(spec) {
			return spec, true
		}
	}
	return themeAISpec{}, false
}

// themeAIEnvelopeReply is the reply sentence in a model answer.
func themeAIEnvelopeReply(raw string) string {
	for _, s := range themeAIJSONCandidates(raw) {
		var env themeAIEnvelope
		if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &env); err == nil {
			return strings.TrimSpace(env.Reply)
		}
	}
	return ""
}

// themeAINamedColours maps words a request may use to hex colours.
var themeAINamedColours = []struct {
	words []string
	hex   string
}{
	{[]string{"magenta", "fuchsia"}, "#d946ef"},
	{[]string{"purple", "violet", "lavender"}, "#8b5cf6"},
	{[]string{"blue", "navy", "sapphire"}, "#3b82f6"},
	{[]string{"cyan", "teal", "aqua", "turquoise"}, "#14b8a6"},
	{[]string{"green", "emerald", "lime", "forest"}, "#22c55e"},
	{[]string{"yellow", "gold", "amber"}, "#eab308"},
	{[]string{"orange", "tangerine"}, "#f97316"},
	{[]string{"red", "crimson", "ruby"}, "#ef4444"},
	{[]string{"pink", "rose", "sakura"}, "#ec4899"},
	{[]string{"white", "snow"}, "#ffffff"},
	{[]string{"black", "midnight"}, "#000000"},
	{[]string{"grey", "gray", "silver"}, "#6b7280"},
	{[]string{"brown", "coffee", "wood"}, "#92400e"},
}

// themeAIColourIn returns the first named colour in s.
func themeAIColourIn(s string) (string, bool) {
	for _, c := range themeAINamedColours {
		for _, w := range c.words {
			if strings.Contains(s, w) {
				return c.hex, true
			}
		}
	}
	return "", false
}

// themeAIHexPattern finds a #rrggbb or #rrggbbaa colour in a request.
var themeAIHexPattern = regexp.MustCompile(`(?i)#(?:[0-9a-f]{8}|[0-9a-f]{6})\b`)

// themeAISegmentSplit breaks a request into colour phrases: punctuation and
// joining words start a new slot-colour pair.
var themeAISegmentSplit = regexp.MustCompile(`(?i)[,.;:]|\bwith\b|\band\b|\bon\b|\bfor\b|\busing\b|\bplus\b`)

// themeAINamePattern picks a name out of phrases like "call it Midnight".
var themeAINamePattern = regexp.MustCompile(`(?i)\b(?:call it|name it|name the theme|theme name|named)\s+["']?([^"'\n,.;]+)`)

func themeAIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// themeAIWordIndex is strings.Index for a whole word in s.
func themeAIWordIndex(s, w string) int {
	if w == "" {
		return -1
	}
	for off := 0; off < len(s); {
		i := strings.Index(s[off:], w)
		if i < 0 {
			return -1
		}
		i += off
		before := i == 0 || !themeAIAlphaNum(s[i-1])
		after := i+len(w) >= len(s) || !themeAIAlphaNum(s[i+len(w)])
		if before && after {
			return i
		}
		off = i + 1
	}
	return -1
}

// themeAIColourSegment finds one colour in a phrase: a hex value or a named
// colour, whichever comes first.
func themeAIColourSegment(seg string) (string, bool) {
	bestPos, bestHex := len(seg)+1, ""
	if loc := themeAIHexPattern.FindStringIndex(seg); loc != nil {
		bestPos, bestHex = loc[0], strings.ToLower(seg[loc[0]:loc[1]])
	}
	for _, c := range themeAINamedColours {
		for _, w := range c.words {
			if idx := themeAIWordIndex(seg, w); idx >= 0 && idx < bestPos {
				bestPos, bestHex = idx, c.hex
			}
		}
	}
	return bestHex, bestHex != ""
}

// themeAISlotForSegment maps the words around a colour to the spec field.
func themeAISlotForSegment(seg string) string {
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(w, " ") {
				if strings.Contains(seg, w) {
					return true
				}
			} else if themeAIWordIndex(seg, w) >= 0 {
				return true
			}
		}
		return false
	}
	switch {
	case has("surface alt", "alt surface", "secondary surface"):
		return "surfaceAlt"
	case has("surface raised", "raised surface", "elevated surface"):
		return "surfaceRaised"
	case has("background", "wallpaper", "backdrop"):
		return "background"
	case has("surface", "panel", "card"):
		return "surface"
	case has("text secondary", "secondary text", "muted text"):
		return "textSecondary"
	case has("text tertiary", "tertiary text"):
		return "textTertiary"
	case has("text", "letters", "font colour", "font color", "ink"):
		return "text"
	case has("focus ring", "focus colour", "focus color", "ring"):
		return "focusRing"
	case has("border focus", "focus border"):
		return "borderFocus"
	case has("border subtle"):
		return "borderSubtle"
	case has("border", "outline"):
		return "borderDefault"
	case has("bloom 2", "bloom two", "second bloom", "second glow", "glow 2"):
		return "bloom2"
	case has("bloom", "glow"):
		return "bloom"
	case has("accent", "highlight", "menu colour", "menu color"):
		return "accent"
	case has("button"):
		return "button"
	case has("label"):
		return "label"
	case has("input", "field"):
		return "input"
	case has("success", "positive"):
		return "success"
	case has("warning", "warn"):
		return "warning"
	case has("danger", "error"):
		return "danger"
	case has("info"):
		return "info"
	case has("overlay", "tint"):
		return "overlay"
	}
	return ""
}

// themeAIParseLocal understands simple requests without a model.
func themeAIParseLocal(request string) (themeAISpec, bool) {
	q := strings.ToLower(strings.TrimSpace(request))
	if q == "" {
		return themeAISpec{}, false
	}
	var spec themeAISpec
	recognised := false

	// Reset / default.
	for _, w := range []string{"reset", "default theme", "restore the theme", "original theme"} {
		if strings.Contains(q, w) {
			spec.Reset = true
			return spec, true
		}
	}

	// A name: "call it Midnight".
	if m := themeAINamePattern.FindStringSubmatch(request); len(m) > 1 {
		name := strings.TrimSpace(strings.Trim(m[1], " \"'"))
		low := strings.ToLower(name)
		for _, sep := range []string{" with ", " and ", " on ", " for ", " using ", " plus "} {
			if i := strings.Index(low, sep); i >= 0 {
				name, low = strings.TrimSpace(name[:i]), low[:i]
			}
		}
		if strings.HasSuffix(low, " theme") {
			name = strings.TrimSpace(name[:len(name)-6])
		}
		if name != "" {
			r := []rune(name)
			if len(r) > 48 {
				r = r[:48]
			}
			spec.Name = strings.TrimSpace(string(r))
			recognised = spec.Name != ""
		}
	}

	// Console and named styles.
	styles := []struct {
		words []string
		id    string
	}{
		{[]string{"xbox one", "xboxone"}, "convert-xboxone"},
		{[]string{"xbox"}, "convert-xbox"},
		{[]string{"ps5", "playstation 5", "playstation5"}, "convert-ps5"},
		{[]string{"ps4", "playstation 4", "playstation4"}, "convert-ps4"},
		{[]string{"ps3", "playstation 3", "playstation3"}, "convert-ps3"},
		{[]string{"ps2", "playstation 2", "playstation2"}, "convert-ps2"},
		{[]string{"ps1", "playstation 1", "playstation"}, "convert-ps1"},
		{[]string{"psp"}, "convert-psp"},
		{[]string{"switch"}, "convert-switch"},
		{[]string{"gamecube", "game cube"}, "convert-gamecube"},
		{[]string{"super nintendo", "snes"}, "convert-snes"},
		{[]string{"nintendo 64", "n64"}, "convert-n64"},
		{[]string{"dreamcast"}, "convert-dreamcast"},
		{[]string{"mega drive", "megadrive", "genesis"}, "convert-megadrive"},
		{[]string{"game boy", "gameboy"}, "convert-dmg"},
		{[]string{"ios", "iphone", "apple"}, "convert-ios"},
		{[]string{"android", "pixel", "material"}, "convert-android"},
		{[]string{"library"}, "convert-library"},
		{[]string{"minimal", "text only", "text list"}, "convert-minimal"},
		{[]string{"synthwave"}, "convert-synthwave"},
		{[]string{"cyberpunk"}, "cyberpunk"},
		{[]string{"vaporwave"}, "vaporwave"},
		{[]string{"sakura"}, "sakura"},
		{[]string{"forest"}, "forest"},
		{[]string{"ocean"}, "ocean"},
		{[]string{"paper"}, "paper"},
		{[]string{"nord"}, "nord"},
		{[]string{"dracula"}, "dracula"},
		{[]string{"matrix"}, "matrix"},
		{[]string{"essentials"}, "convert-essentials"},
	}
	for _, st := range styles {
		for _, w := range st.words {
			if strings.Contains(q, w) {
				if _, ok := themePresets[st.id]; ok {
					if spec.Preset == "" {
						spec.Preset = st.id
					}
					recognised = true
				}
				break
			}
		}
	}

	// Plain dark / light / OLED palettes.
	if spec.Preset == "" {
		switch {
		case strings.Contains(q, "oled"):
			spec.Preset = "oled"
			recognised = true
		case strings.Contains(q, "light mode") || strings.Contains(q, "make it light") || strings.Contains(q, "light theme") || strings.Contains(q, "bright theme"):
			spec.Preset = "light"
			recognised = true
		case strings.Contains(q, "dark mode") || strings.Contains(q, "make it dark") || strings.Contains(q, "dark theme"):
			spec.Preset = "dark"
			recognised = true
		}
	}

	// Layout words.
	layouts := []struct {
		words []string
		value string
	}{
		{[]string{"carousel", "shelf", "cover flow", "coverflow"}, homeArrangementCarousel},
		{[]string{"widgets", "widget"}, homeArrangementWidgets},
		{[]string{"tabs", "tabbed"}, homeArrangementTabs},
		{[]string{"grid", "hero grid", "mosaic"}, homeArrangementGrid},
		{[]string{"dashboard", "standard layout"}, homeArrangementDashboard},
	}
	for _, l := range layouts {
		for _, w := range l.words {
			if strings.Contains(q, w) {
				spec.Layout = l.value
				recognised = true
				break
			}
		}
		if spec.Layout != "" {
			break
		}
	}

	// Corner roundness.
	if strings.Contains(q, "square") || strings.Contains(q, "sharp corner") {
		v := 2
		spec.TileRadius = &v
		recognised = true
	} else if strings.Contains(q, "pill") || strings.Contains(q, "very round") {
		v := 32
		spec.TileRadius = &v
		recognised = true
	} else if strings.Contains(q, "round") || strings.Contains(q, "rounded") {
		v := 24
		spec.TileRadius = &v
		recognised = true
	}

	// Text size.
	if strings.Contains(q, "huge text") || strings.Contains(q, "huge font") || strings.Contains(q, "biggest text") {
		v := 140
		spec.TextScale = &v
		recognised = true
	} else if strings.Contains(q, "bigger text") || strings.Contains(q, "larger text") || strings.Contains(q, "big text") ||
		strings.Contains(q, "larger font") || strings.Contains(q, "bigger font") || strings.Contains(q, "bigger letters") ||
		strings.Contains(q, "increase text") {
		v := 120
		spec.TextScale = &v
		recognised = true
	} else if strings.Contains(q, "smaller text") || strings.Contains(q, "small text") || strings.Contains(q, "smaller font") ||
		strings.Contains(q, "decrease text") {
		v := 90
		spec.TextScale = &v
		recognised = true
	}

	// Colours: each phrase gets its own colour and slot, so "dark blue
	// background with pink accent" sets both. A bare colour becomes the accent.
	for _, seg := range themeAISegmentSplit.Split(q, -1) {
		hex, ok := themeAIColourSegment(seg)
		if !ok {
			continue
		}
		switch themeAISlotForSegment(seg) {
		case "surfaceAlt":
			spec.SurfaceAlt = hex
		case "surfaceRaised":
			spec.SurfaceRaised = hex
		case "background":
			spec.Background = hex
		case "surface":
			spec.Surface = hex
		case "textSecondary":
			spec.TextSecondary = hex
		case "textTertiary":
			spec.TextTertiary = hex
		case "text":
			spec.Text = hex
		case "focusRing":
			spec.FocusRing = hex
		case "borderFocus":
			spec.BorderFocus = hex
		case "borderSubtle":
			spec.BorderSubtle = hex
		case "borderDefault":
			spec.BorderDefault = hex
		case "bloom2":
			spec.Bloom2 = hex
		case "bloom":
			spec.Bloom = hex
		case "button":
			spec.Button = hex
		case "label":
			spec.Label = hex
		case "input":
			spec.Input = hex
		case "success":
			spec.Success = hex
		case "warning":
			spec.Warning = hex
		case "danger":
			spec.Danger = hex
		case "info":
			spec.Info = hex
		case "overlay":
			spec.Overlay = hex
		default:
			spec.Accent = hex
		}
		recognised = true
	}
	if !recognised {
		// A description the parser cannot map is left to the model or the help
		// text.
		return themeAISpec{}, false
	}
	return spec, true
}

// themeAIHelpText is what Theme AI says when it did not understand a request
// and no model could answer.
func themeAIHelpText() string {
	return "I couldn't turn that into a theme change. Try something like \"make it a PS5 style\", " +
		"\"dark blue background with pink accent and a cyan glow\", \"call it Midnight, carousel layout with round corners\", " +
		"\"bigger text\", or \"reset the theme\". Add an AI key in Settings → General for freer requests."
}

// ── Applying ─────────────────────────────────────────────────────────────

// themeAIHexNormalize turns a spec colour into "#rrggbb", or "" if invalid.
func themeAIHexNormalize(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return ""
	}
	if !strings.HasPrefix(v, "#") {
		// Accept a bare 6-digit hex or a common colour name.
		if len(v) == 6 {
			v = "#" + v
		} else {
			if hex, ok := themeAIColourIn(v); ok {
				return hex
			}
			return ""
		}
	}
	c, ok := parseHexColor(v)
	if !ok {
		return ""
	}
	return colourHexOf(c)
}

// themeAIHexAlphaPattern accepts #rrggbb and #rrggbbaa for the overlay.
var themeAIHexAlphaPattern = regexp.MustCompile(`^#(?:[0-9a-f]{6}|[0-9a-f]{8})$`)

// themeAIHexWithAlpha keeps an 8-digit colour for the overlay field; a
// 6-digit colour goes through themeAIHexNormalize as usual.
func themeAIHexWithAlpha(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if len(v) == 8 {
		v = "#" + v
	}
	if themeAIHexAlphaPattern.MatchString(v) {
		return v
	}
	return themeAIHexNormalize(v)
}

// themeFileFromPreset copies a preset into the file form, keeping every colour.
func themeFileFromPreset(p ThemePreset, name string) themeFile {
	if strings.TrimSpace(name) == "" {
		name = p.Name
	}
	return themeFile{
		Name:          name,
		Background:    p.Background,
		ButtonColor:   p.ButtonColor,
		LabelColor:    p.LabelColor,
		InputColor:    p.InputColor,
		Surface:       p.Surface,
		SurfaceAlt:    p.SurfaceAlt,
		SurfaceRaised: p.SurfaceRaised,
		TextPrimary:   p.TextPrimary,
		TextSecondary: p.TextSecondary,
		TextTertiary:  p.TextTertiary,
		BorderSubtle:  p.BorderSubtle,
		BorderDefault: p.BorderDefault,
		BorderFocus:   p.BorderFocus,
		Success:       p.Success,
		Warning:       p.Warning,
		Danger:        p.Danger,
		Info:          p.Info,
		Overlay:       p.Overlay,
		Summary:       "Customized with Theme AI",
		Arrangement:   p.Arrangement,
		Bloom:         p.Bloom,
		Bloom2:        p.Bloom2,
		CarouselStyle: p.CarouselStyle,
		TileRadius:    p.TileRadius,
		FocusRing:     p.FocusRing,
		FocusRing2:    p.FocusRing2,
	}
}

// themeAIApplySpec writes the spec as themes/ai-theme.json and applies it.
// Main thread only.
func themeAIApplySpec(config *Config, spec themeAISpec) (string, error) {
	if config == nil {
		return "", errors.New("no configuration is loaded")
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	if spec.Reset {
		for _, k := range []string{colourBackgroundKey, colourSurfaceKey, colourTextKey, colourFocusKey} {
			config.Variables.Custom[k] = ""
		}
		config.Variables.Custom[menuColourKey] = menuColourTheme
		applyThemePreset(config, "hub", false)
		if spec.TextScale != nil {
			themeAISetTextScale(config, *spec.TextScale)
		}
		showToast("Theme reset", ToastInfo())
		return "Reset the theme to the default look.", nil
	}

	baseName := strings.TrimSpace(spec.Preset)
	if baseName == "" {
		baseName = themePresetName(config)
	}
	if baseName == "" {
		baseName = "hub"
	}
	base, ok := themePresets[baseName]
	if !ok {
		return "", fmt.Errorf("unknown theme preset %q", baseName)
	}
	file := themeFileFromPreset(base, strings.TrimSpace(spec.Name))
	if file.Name == "" {
		file.Name = "AI Theme"
	}

	// Colours, with the surfaces and text shades mixed from them the same way
	// the manual colour rows do (colourpick_theme.go).
	bg := themeAIHexNormalize(spec.Background)
	surface := themeAIHexNormalize(spec.Surface)
	text := themeAIHexNormalize(spec.Text)
	accent := themeAIHexNormalize(spec.Accent)
	focus := themeAIHexNormalize(spec.Focus)
	button := themeAIHexNormalize(spec.Button)
	label := themeAIHexNormalize(spec.Label)
	input := themeAIHexNormalize(spec.Input)
	surfaceAlt := themeAIHexNormalize(spec.SurfaceAlt)
	surfaceRaised := themeAIHexNormalize(spec.SurfaceRaised)
	textSecondary := themeAIHexNormalize(spec.TextSecondary)
	textTertiary := themeAIHexNormalize(spec.TextTertiary)
	borderSubtle := themeAIHexNormalize(spec.BorderSubtle)
	borderDefault := themeAIHexNormalize(spec.BorderDefault)
	borderFocus := themeAIHexNormalize(spec.BorderFocus)
	bloom := themeAIHexNormalize(spec.Bloom)
	bloom2 := themeAIHexNormalize(spec.Bloom2)
	success := themeAIHexNormalize(spec.Success)
	warning := themeAIHexNormalize(spec.Warning)
	danger := themeAIHexNormalize(spec.Danger)
	info := themeAIHexNormalize(spec.Info)
	overlay := themeAIHexWithAlpha(spec.Overlay)

	if bg != "" {
		file.Background = bg
	}
	if surface != "" {
		file.Surface = surface
	}
	page := hexRGBA(file.Background)
	ink := sdl.Color{R: 255, G: 255, B: 255, A: 255}
	if wcagLuminance(page) > 0.4 {
		ink = sdl.Color{R: 15, G: 23, B: 42, A: 255}
	}
	if surface != "" || bg != "" {
		if surface != "" {
			s := hexRGBA(file.Surface)
			file.SurfaceAlt = colourHexOf(glassMix(s, ink, 0.05))
			file.SurfaceRaised = colourHexOf(glassMix(s, ink, 0.10))
		} else {
			file.Surface = colourHexOf(glassMix(page, ink, 0.04))
			file.SurfaceAlt = colourHexOf(glassMix(page, ink, 0.08))
			file.SurfaceRaised = colourHexOf(glassMix(page, ink, 0.13))
		}
		file.BorderSubtle = colourHexOf(glassMix(page, ink, 0.10))
		file.BorderDefault = colourHexOf(glassMix(page, ink, 0.18))
		file.InputColor = file.SurfaceAlt
	}
	if text == "" && bg != "" && wcagContrast(hexRGBA(file.TextPrimary), page) < textInkMinContrast {
		text = colourHexOf(contrastText(page))
	}
	if text != "" {
		file.TextPrimary = text
		t := hexRGBA(text)
		file.TextSecondary = colourHexOf(glassMix(t, page, 0.25))
		file.TextTertiary = colourHexOf(glassMix(t, page, 0.45))
	}
	if accent != "" {
		file.Info = accent
		file.BorderFocus = accent
	}
	if focus != "" {
		file.FocusRing = focus
		file.FocusRing2 = ""
		file.BorderFocus = focus
	}
	if button != "" {
		file.ButtonColor = button
	}
	if label != "" {
		file.LabelColor = label
	}
	if input != "" {
		file.InputColor = input
	}
	if surfaceAlt != "" {
		file.SurfaceAlt = surfaceAlt
	}
	if surfaceRaised != "" {
		file.SurfaceRaised = surfaceRaised
	}
	if textSecondary != "" {
		file.TextSecondary = textSecondary
	}
	if textTertiary != "" {
		file.TextTertiary = textTertiary
	}
	if borderSubtle != "" {
		file.BorderSubtle = borderSubtle
	}
	if borderDefault != "" {
		file.BorderDefault = borderDefault
	}
	if borderFocus != "" {
		file.BorderFocus = borderFocus
	}
	if bloom != "" {
		file.Bloom = bloom
	}
	if bloom2 != "" {
		file.Bloom2 = bloom2
	}
	if success != "" {
		file.Success = success
	}
	if warning != "" {
		file.Warning = warning
	}
	if danger != "" {
		file.Danger = danger
	}
	if info != "" {
		file.Info = info
	}
	if overlay != "" {
		file.Overlay = overlay
	}
	if s := strings.TrimSpace(spec.Summary); s != "" {
		file.Summary = s
	}

	if strings.TrimSpace(spec.Layout) != "" {
		if a := normalizeHomeArrangement(spec.Layout); a != homeArrangementCustom {
			file.Arrangement = a
		}
	}
	if strings.TrimSpace(spec.Carousel) != "" {
		file.CarouselStyle = homeThemeFileCarouselStyle(spec.Carousel)
	}
	if spec.TileRadius != nil {
		r := *spec.TileRadius
		if r < 0 {
			r = 0
		}
		if r > int(homeTileRadiusMax) {
			r = int(homeTileRadiusMax)
		}
		file.TileRadius = int32(r)
	}
	if ring := themeAIHexNormalize(spec.FocusRing); ring != "" {
		file.FocusRing = ring
	}
	if ring2 := themeAIHexNormalize(spec.FocusRing2); ring2 != "" {
		file.FocusRing2 = ring2
	}

	if _, err := file.toPreset(); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(themeDir, themeAIThemeID+".json")
	if err := AtomicWrite(path, data, 0o644); err != nil {
		return "", err
	}
	themeUpdateNoteInstalled(themeAIThemeID, file)
	forgetThemePreset(themeAIThemeID)
	if _, failed := LoadThemeFiles(themeDir); failed[path] != nil {
		return "", failed[path]
	}
	if _, ok := themePresets[themeAIThemeID]; !ok {
		return "", errors.New("the new theme did not load")
	}
	// Clear the per-colour overrides and the menu colour so the new theme is
	// what shows, not an older override painted on top of it.
	for _, k := range []string{colourBackgroundKey, colourSurfaceKey, colourTextKey, colourFocusKey} {
		config.Variables.Custom[k] = ""
	}
	config.Variables.Custom[menuColourKey] = menuColourTheme
	applyThemePreset(config, themeAIThemeID, false)
	if spec.TextScale != nil {
		themeAISetTextScale(config, *spec.TextScale)
	}
	if spec.BubbleStyle != "" {
		style := strings.ToLower(strings.TrimSpace(spec.BubbleStyle))
		switch style {
		case "rounded", "square", "soft", "pill":
			config.Variables.Custom["chatBubbleStyle"] = style
		}
	}

	var parts []string
	if spec.BubbleStyle != "" {
		style := strings.ToLower(strings.TrimSpace(spec.BubbleStyle))
		switch style {
		case "rounded", "square", "soft", "pill":
			parts = append(parts, "bubbles "+style)
		}
	}
	parts = append(parts, "Applied "+file.Name)
	if baseName != themeAIThemeID && baseName != "" {
		parts = append(parts, "based on "+base.Name)
	}
	if spec.Layout != "" {
		parts = append(parts, "layout "+homeArrangementLabel(normalizeHomeArrangement(spec.Layout)))
	}
	if spec.TextScale != nil {
		parts = append(parts, "text "+strconv.Itoa(clampInt(*spec.TextScale, 85, 145))+"%")
	}
	summary := strings.Join(parts, " · ") + ". It is saved in the theme gallery, so you can pick it again."
	showToast("Theme AI: "+file.Name, ToastInfo())
	return summary, nil
}

// themeAISetTextScale changes JukaHub's text size (85..145 percent).
func themeAISetTextScale(config *Config, pct int) {
	pct = clampInt(pct, 85, 145)
	a11ySetScale(float64(pct) / 100)
	a11yStore(config)
	saveUserConfigDebounced(userConfigFromVariables(config))
}
