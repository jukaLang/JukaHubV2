package main

// themeai.go — Chat → Theme AI: describe the look you want and the AI makes it.
//
// The tab works with any answering provider (Groq or whichever is chosen in
// Settings) and, without a key or internet, with the installed offline model
// and a built-in keyword parser for common requests: console and colour
// presets, moods and whole palettes, colour shades, two-tone colours, wallpapers,
// Home layouts, shapes, text size, relative tweaks (darker, warmer, and so on),
// a random look, or a reset.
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
	"math/rand"
	"os"
	"path/filepath"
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
	Name           string            `json:"name"`
	Summary        string            `json:"summary"`
	Preset         string            `json:"preset"`
	Background     string            `json:"background"`
	Surface        string            `json:"surface"`
	SurfaceAlt     string            `json:"surfaceAlt"`
	SurfaceRaised  string            `json:"surfaceRaised"`
	Text           string            `json:"text"`
	TextSecondary  string            `json:"textSecondary"`
	TextTertiary   string            `json:"textTertiary"`
	Accent         string            `json:"accent"`
	Focus          string            `json:"focus"`
	Button         string            `json:"button"`
	Label          string            `json:"label"`
	Input          string            `json:"input"`
	BorderSubtle   string            `json:"borderSubtle"`
	BorderDefault  string            `json:"borderDefault"`
	BorderFocus    string            `json:"borderFocus"`
	Bloom          string            `json:"bloom"`
	Bloom2         string            `json:"bloom2"`
	Success        string            `json:"success"`
	Warning        string            `json:"warning"`
	Danger         string            `json:"danger"`
	Info           string            `json:"info"`
	Overlay        string            `json:"overlay"`
	Wallpaper      string            `json:"wallpaper"`
	ConsoleAccents map[string]string `json:"consoleAccents,omitempty"`
	Layout         string            `json:"layout"`
	Carousel       string            `json:"carousel"`
	TileRadius     *int              `json:"tileRadius"`
	FocusRing      string            `json:"focusRing"`
	FocusRing2     string            `json:"focusRing2"`
	TextScale      *int              `json:"textScale"`
	BubbleStyle    string            `json:"bubbleStyle"`
	Font           string            `json:"font"`
	Style          string            `json:"style"`
	GlassFill      *float64          `json:"glassFill"`
	GlassEdge      *float64          `json:"glassEdge"`
	// Relative changes to the current palette, in percent (-100..100):
	// brighten moves the background and surfaces lighter (+) or darker (-),
	// saturate adds or removes colour, warmth shifts warm (+) or cool (-), and
	// contrast deepens (+) or softens (-) the difference between background and
	// text.
	Brighten *int `json:"brighten"`
	Saturate *int `json:"saturate"`
	Warmth   *int `json:"warmth"`
	Contrast *int `json:"contrast"`
	Reset    bool `json:"reset"`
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
	b.WriteString(`preset (built-in look id or a mood look), name, summary, background, surface, surfaceAlt, surfaceRaised, text, textSecondary, textTertiary, accent, focus, button, label, input, borderSubtle, borderDefault, borderFocus, bloom, bloom2, success, warning, danger, info (all #rrggbb colours), overlay (#rrggbb or #rrggbbaa), `)
	b.WriteString(`wallpaper ("none" or one of: ` + themeAIWallpaperNames() + `), `)
	b.WriteString(`consoleAccents (optional object, for example {"SNES":"#8f6bff","PlayStation":"#3b82f6"}), `)
	b.WriteString(`brighten, saturate, warmth, contrast (whole numbers -100..100 for relative changes to the current palette), `)
	b.WriteString(`layout ("tabs","dashboard","grid","carousel","widgets"), carousel ("hub","ps4","ps1","ps2","ps3","psp","ios","android","strip","switch","text","library"), `)
	b.WriteString(`tileRadius (0..32), focusRing (#rrggbb), focusRing2 (#rrggbb), textScale (85..145 percent), bubbleStyle ("rounded", "square", "soft", "pill"), `)
	b.WriteString(`font ("inter", "atkinson", "poppins", "kanit", "sharetechmono", "vt323", "silkscreen", "pressstart", "comicneue"; downloaded on demand when not installed), `)
	b.WriteString(`style ("glass", "flat", "outlined", "terminal", "paper", "elevated" — the surface recipe, not a colour), glassFill, glassEdge (0..300 percent for this theme's glass fill and edge strength; 100 is the shipped strength), reset (true restores the default theme). `)
	b.WriteString("For a mood or description such as cozy, pastel, neon, space or retro, design a whole readable palette (background, surface, text, accent and glow) instead of only picking a preset. ")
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
		if p, ok := themePresets[name]; ok {
			b.WriteString(", background " + p.Background + ", surface " + p.Surface + ", text " + p.TextPrimary + ", accent " + p.Info)
		}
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

var themeAIJSONObject = lazyRegexp(`(?s)\{.*\}`)

// themeAISpecHasChange reports whether the spec asks to change anything.
func themeAISpecHasChange(t themeAISpec) bool {
	if t.Reset || t.TileRadius != nil || t.TextScale != nil || t.GlassFill != nil || t.GlassEdge != nil ||
		t.Brighten != nil || t.Saturate != nil || t.Warmth != nil || t.Contrast != nil ||
		len(t.ConsoleAccents) > 0 {
		return true
	}
	for _, v := range []string{
		t.Name, t.Summary, t.Preset, t.Background, t.Surface, t.SurfaceAlt, t.SurfaceRaised,
		t.Text, t.TextSecondary, t.TextTertiary, t.Accent, t.Focus, t.Button, t.Label, t.Input,
		t.BorderSubtle, t.BorderDefault, t.BorderFocus, t.Bloom, t.Bloom2,
		t.Success, t.Warning, t.Danger, t.Info, t.Overlay, t.Wallpaper,
		t.Layout, t.Carousel, t.FocusRing, t.FocusRing2, t.Font, t.Style,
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
	{[]string{"indigo"}, "#6366f1"},
	{[]string{"blue", "navy", "sapphire", "cobalt"}, "#3b82f6"},
	{[]string{"cyan", "teal", "aqua", "turquoise"}, "#14b8a6"},
	{[]string{"green", "emerald", "forest", "sage"}, "#22c55e"},
	{[]string{"lime"}, "#84cc16"},
	{[]string{"mint"}, "#34d399"},
	{[]string{"yellow", "gold", "amber"}, "#eab308"},
	{[]string{"orange", "tangerine"}, "#f97316"},
	{[]string{"peach"}, "#fdba74"},
	{[]string{"coral", "salmon"}, "#fb7185"},
	{[]string{"red", "crimson", "ruby"}, "#ef4444"},
	{[]string{"maroon", "burgundy", "wine"}, "#7f1d1d"},
	{[]string{"pink", "rose", "sakura"}, "#ec4899"},
	{[]string{"brown", "coffee", "wood", "bronze"}, "#92400e"},
	{[]string{"beige", "tan", "sand"}, "#d8c3a5"},
	{[]string{"cream", "ivory"}, "#f5f0dc"},
	{[]string{"olive"}, "#6b7f3a"},
	{[]string{"white", "snow"}, "#ffffff"},
	{[]string{"black", "midnight"}, "#000000"},
	{[]string{"grey", "gray", "silver"}, "#6b7280"},
}

// themeAIHasWord reports whether s contains any of words as a whole word.
func themeAIHasWord(s string, words ...string) bool {
	for _, w := range words {
		if themeAIWordIndex(s, w) >= 0 {
			return true
		}
	}
	return false
}

// themeAISaturateColor adds colour (t > 0) or takes it away (t < 0), keeping
// the colour's brightness and alpha.
func themeAISaturateColor(c sdl.Color, t float64) sdl.Color {
	if t > 1 {
		t = 1
	}
	if t < -1 {
		t = -1
	}
	lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
	f := func(v float64) uint8 {
		n := lum + (v-lum)*(1+t)
		if n < 0 {
			n = 0
		}
		if n > 255 {
			n = 255
		}
		return uint8(n + 0.5)
	}
	return sdl.Color{R: f(float64(c.R)), G: f(float64(c.G)), B: f(float64(c.B)), A: c.A}
}

// themeAIShadeColor applies shade words around a named colour: "dark blue",
// "pastel pink", "neon cyan", "pale green", "muted red", and so on.
func themeAIShadeColor(hex, seg string) string {
	c, ok := parseHexColor(hex)
	if !ok {
		return hex
	}
	white := sdl.Color{R: 255, G: 255, B: 255, A: 255}
	black := sdl.Color{R: 0, G: 0, B: 0, A: 255}
	lower := strings.ToLower(seg)
	switch {
	case themeAIHasWord(lower, "pastel"):
		c = glassMix(c, white, 0.62)
	case themeAIHasWord(lower, "pale", "light", "soft", "baby", "powder"):
		c = glassMix(c, white, 0.38)
	case themeAIHasWord(lower, "dark", "deep", "night", "midnight"):
		c = glassMix(c, black, 0.32)
	case themeAIHasWord(lower, "neon", "vivid", "electric", "bright", "vibrant", "fluorescent"):
		c = themeAISaturateColor(c, 0.35)
		c = glassMix(c, white, 0.06)
	case themeAIHasWord(lower, "muted", "dusty", "desaturated", "faded"):
		c = themeAISaturateColor(c, -0.45)
	}
	c.A = 255
	return colourHexOf(c)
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
var themeAIHexPattern = lazyRegexp(`(?i)#(?:[0-9a-f]{8}|[0-9a-f]{6})\b`)

// themeAISegmentSplit breaks a request into colour phrases: punctuation and
// joining words start a new slot-colour pair.
var themeAISegmentSplit = lazyRegexp(`(?i)[,.;:]|\bwith\b|\band\b|\bon\b|\bfor\b|\busing\b|\bplus\b`)

// themeAINamePattern picks a name out of phrases like "call it Midnight".
var themeAINamePattern = lazyRegexp(`(?i)\b(?:call it|name it|name the theme|theme name|named)\s+["']?([^"'\n,.;]+)`)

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
// colour, whichever comes first. Shade words around a named colour make it
// darker, lighter, pastel, neon or muted.
func themeAIColourSegment(seg string) (string, bool) {
	bestPos, bestHex := len(seg)+1, ""
	bestNamed := false
	if loc := themeAIHexPattern.FindStringIndex(seg); loc != nil {
		bestPos, bestHex = loc[0], strings.ToLower(seg[loc[0]:loc[1]])
	}
	for _, c := range themeAINamedColours {
		for _, w := range c.words {
			if idx := themeAIWordIndex(seg, w); idx >= 0 && idx < bestPos {
				bestPos, bestHex, bestNamed = idx, c.hex, true
			}
		}
	}
	if bestHex != "" && bestNamed {
		bestHex = themeAIShadeColor(bestHex, seg)
	}
	return bestHex, bestHex != ""
}

// ── Wallpapers ──────────────────────────────────────────────────────────

var themeAIAccentReplacer = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ñ", "n", "ç", "c", "ý", "y", "ÿ", "y",
)

// themeAIStripAccents lowercases s and removes common accents, so "rosé pine"
// matches "rose pine".
func themeAIStripAccents(s string) string {
	return themeAIAccentReplacer.Replace(strings.ToLower(s))
}

// themeAIWallpaperNames lists the shipped wallpapers for the model prompt.
func themeAIWallpaperNames() string {
	names := make([]string, 0, len(themeWallpaperList)+1)
	names = append(names, "none")
	for _, w := range themeWallpaperList {
		names = append(names, w.name)
	}
	return strings.Join(names, ", ")
}

// themeAIWallpaperID turns a wallpaper id, name or phrase into its id.
func themeAIWallpaperID(value string) string {
	vn := strings.TrimSpace(themeAIStripAccents(value))
	if vn == "" {
		return ""
	}
	for _, w := range themeWallpaperList {
		idn := themeAIStripAccents(w.id)
		name := themeAIStripAccents(w.name)
		idWords := strings.ReplaceAll(idn, "-", " ")
		idJoined := strings.ReplaceAll(idn, "-", "")
		if vn == idn || vn == idWords || vn == idJoined || vn == name {
			return w.id
		}
		if themeAIWordIndex(vn, name) >= 0 || themeAIWordIndex(vn, idWords) >= 0 {
			return w.id
		}
	}
	return ""
}

// themeAIWallpaperResolve reads a wallpaper wish from a request. It returns a
// shipped wallpaper id, "none" to remove the wallpaper, or "" when the request
// says nothing about a wallpaper.
func themeAIWallpaperResolve(request string) string {
	qn := themeAIStripAccents(request)
	trigger := false
	for _, t := range []string{"wallpaper", "wall paper", "background image", "background picture", "backdrop image", "backdrop picture", "background photo"} {
		if themeAIWordIndex(qn, t) >= 0 {
			trigger = true
			break
		}
	}
	if !trigger {
		return ""
	}
	for _, t := range []string{
		"no wallpaper", "remove wallpaper", "clear wallpaper", "without wallpaper",
		"wallpaper off", "wallpaper none", "none wallpaper",
		"no background image", "remove background image", "clear background image",
		"no background picture", "remove background picture", "no backdrop image", "remove backdrop image",
	} {
		if themeAIWordIndex(qn, t) >= 0 {
			return "none"
		}
	}
	if themeAIHasWord(qn, "remove", "clear", "without", "off", "none", "no") {
		return "none"
	}
	if id := themeAIWallpaperID(qn); id != "" {
		return id
	}
	switch {
	case themeAIHasWord(qn, "neon", "synthwave", "cyberpunk", "vaporwave", "retro", "arcade"):
		return "neon-horizon"
	case themeAIHasWord(qn, "ocean", "sea", "water", "reef", "cobalt", "blue"):
		return "deep-ocean"
	case themeAIHasWord(qn, "forest", "tree", "trees", "moss", "green", "woodland"):
		return "misty-forest"
	case themeAIHasWord(qn, "ember", "fire", "sunset", "red", "volcano"):
		return "ember-glow"
	case themeAIHasWord(qn, "paper", "garden", "ink", "cream", "e-ink", "eink"):
		return "paper-garden"
	case themeAIHasWord(qn, "sakura", "pink", "blossom", "cherry", "cute"):
		return "sakura-dusk"
	case themeAIHasWord(qn, "arctic", "ice", "icy", "winter", "frost", "snow", "white"):
		return "arctic-light"
	case themeAIHasWord(qn, "vice", "miami", "gta", "tropical", "palm", "sun"):
		return "vice-sunset"
	case themeAIHasWord(qn, "aurora", "nord", "midnight", "night", "galaxy", "space", "stars"):
		return "midnight-aurora"
	}
	return ""
}

// ── Moods ───────────────────────────────────────────────────────────────

// themeAIMoodPreset is a complete ready-made palette the local parser offers
// for a plain mood word, so "cozy" or "pastel" makes a whole theme offline.
type themeAIMoodPreset struct {
	words      []string
	name       string
	base       string
	background string
	surface    string
	text       string
	accent     string
	bloom      string
	bloom2     string
}

var themeAIMoods = []themeAIMoodPreset{
	{[]string{"pastel"}, "Pastel", "light", "#fdf2f8", "#fff7fb", "#3b2b3f", "#f472b6", "#f9a8d4", "#c4b5fd"},
	{[]string{"neon"}, "Neon", "midnight", "#070512", "#141029", "#f5f1ff", "#ff2bd6", "#00e5ff", "#ff2bd6"},
	{[]string{"cozy", "cosy", "cabin"}, "Cozy", "midnight", "#1a1210", "#261b17", "#f6eadf", "#e8a05c", "#c96f4a", "#ffd28a"},
	{[]string{"galaxy", "space", "cosmic", "starry", "nebula"}, "Galaxy", "midnight", "#070818", "#11132e", "#eef1ff", "#8b9cff", "#7c3aed", "#22d3ee"},
	{[]string{"tropical", "beach", "island", "palm"}, "Tropical", "light", "#e6fbf7", "#ffffff", "#0d3b3a", "#0d9488", "#5eead4", "#fb923c"},
	{[]string{"autumn", "harvest", "fall leaves"}, "Autumn", "midnight", "#1c120b", "#2a1c12", "#fbead6", "#f59e0b", "#b45309", "#dc2626"},
	{[]string{"winter", "icy", "frost", "frozen"}, "Winter", "light", "#eef7fb", "#ffffff", "#16324a", "#3b82f6", "#93c5fd", "#c7d2fe"},
	{[]string{"candy", "sweet", "bubblegum"}, "Candy", "light", "#fff0f7", "#fff8fc", "#42203a", "#ec4899", "#a78bfa", "#67e8f9"},
	{[]string{"vintage", "sepia", "antique", "old paper"}, "Vintage", "paper", "#f2e8d5", "#fbf5e8", "#3d2f1f", "#a16207", "#d6b17a", "#9a6b4f"},
	{[]string{"royal", "regal"}, "Royal", "midnight", "#0b0820", "#171233", "#f3efff", "#d4af37", "#6d28d9", "#b45309"},
	{[]string{"mocha", "latte", "espresso"}, "Mocha", "midnight", "#191310", "#261d18", "#f5ebe2", "#c08457", "#8b5e3c", "#d9a373"},
	{[]string{"halloween", "spooky"}, "Halloween", "dark", "#0e0a08", "#1b130f", "#fff4e6", "#ff7518", "#7c3aed", "#f97316"},
	{[]string{"christmas", "holiday", "festive"}, "Holiday", "dark", "#07140f", "#0f2119", "#f3fff8", "#ef4444", "#22c55e", "#facc15"},
	{[]string{"blueprint", "technical"}, "Blueprint", "midnight", "#0a1b2e", "#102a44", "#e6f1ff", "#38bdf8", "#1d4ed8", "#22d3ee"},
	{[]string{"sunrise", "dawn", "morning"}, "Sunrise", "light", "#fff1e6", "#fff9f2", "#3a2418", "#f97316", "#fda4af", "#fcd34d"},
	{[]string{"calm", "zen", "serene", "tranquil"}, "Calm", "dark", "#0f1512", "#18211d", "#e8f0ec", "#7fb69a", "#4b7f6b", "#b8d8c8"},
}

// themeAIMoodSpec turns a mood into a full theme spec.
func themeAIMoodSpec(m themeAIMoodPreset) themeAISpec {
	return themeAISpec{
		Name: m.name, Summary: "Theme AI · " + m.name, Preset: m.base,
		Background: m.background, Surface: m.surface, Text: m.text,
		Accent: m.accent, Bloom: m.bloom, Bloom2: m.bloom2,
	}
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

// themeAITextScalePattern finds an exact text size in a request, such as
// "text size 130" or "font 110%".
var themeAITextScalePattern = lazyRegexp(`(?i)\b(?:text|font)(?:\s+size)?(?:\s+(?:to|at)\s+|\s+)(\d{2,3})\s*%?`)

// themeAIRemovePhrase removes phrase from s as a whole phrase.
func themeAIRemovePhrase(s, phrase string) string {
	phrase = strings.TrimSpace(phrase)
	if phrase == "" {
		return s
	}
	for {
		i := themeAIWordIndex(s, phrase)
		if i < 0 {
			return s
		}
		s = s[:i] + " " + s[i+len(phrase):]
	}
}

// themeAIStripPresetWords removes the chosen preset's name from a request, so
// "midnight theme" or "sakura style" does not also count as a named colour.
func themeAIStripPresetWords(s, id string) string {
	if id == "" {
		return s
	}
	if p, ok := themePresets[id]; ok {
		s = themeAIRemovePhrase(s, themeAIStripAccents(p.Name))
	}
	idWords := strings.ReplaceAll(strings.ToLower(id), "-", " ")
	s = themeAIRemovePhrase(s, idWords)
	s = themeAIRemovePhrase(s, strings.ToLower(id))
	return s
}

// themeAIHasLookWord reports whether a request names a kind of look, which lets
// a single-word preset name such as "ruby" mean the preset instead of a colour.
func themeAIHasLookWord(q string) bool {
	return themeAIHasWord(q, "theme", "style", "look", "palette", "preset", "vibe", "skin", "mode", "aesthetic") ||
		themeAIHasWord(q, "colours", "colors")
}

// themeAIMatchPresetName finds a built-in preset by its display name: any
// multi-word name matches directly, and a single-word name needs a look word.
func themeAIMatchPresetName(q string) string {
	q = themeAIStripAccents(q)
	look := themeAIHasLookWord(q)
	best, bestLen := "", 0
	for _, id := range themePresetOrder {
		if id == themeAIThemeID {
			continue
		}
		if builtinThemeIDs != nil && !builtinThemeIDs[id] {
			continue
		}
		p, ok := themePresets[id]
		if !ok {
			continue
		}
		name := strings.TrimSpace(themeAIStripAccents(p.Name))
		if name == "" || name == "ai theme" {
			continue
		}
		candidates := []string{name}
		idWords := strings.ReplaceAll(strings.ToLower(id), "-", " ")
		if idWords != name && len(idWords) >= 4 {
			candidates = append(candidates, idWords)
		}
		for _, cand := range candidates {
			if cand == "" {
				continue
			}
			if !look && !strings.Contains(cand, " ") {
				continue
			}
			if themeAIWordIndex(q, cand) >= 0 && len(cand) > bestLen {
				best, bestLen = id, len(cand)
			}
		}
	}
	return best
}

// themeAISurprisePresets are the looks "surprise me" picks from.
var themeAISurprisePresets = []string{
	"midnight", "ocean", "sunset", "synthwave", "cyberpunk", "vaporwave",
	"aurora", "forest", "paper", "sakura", "dracula", "nord", "arcade",
	"ember", "matrix", "gta6", "metroid", "resident-evil", "tetris",
	"convert-ps5", "convert-ios", "convert-android",
	"convert-switch", "convert-xbox", "convert-library",
}

// themeAISurpriseSpec picks a random mood or preset for "surprise me" requests.
func themeAISurpriseSpec() themeAISpec {
	if rand.Intn(2) == 0 {
		return themeAIMoodSpec(themeAIMoods[rand.Intn(len(themeAIMoods))])
	}
	valid := make([]string, 0, len(themeAISurprisePresets))
	for _, id := range themeAISurprisePresets {
		if _, ok := themePresets[id]; ok {
			valid = append(valid, id)
		}
	}
	if len(valid) == 0 {
		return themeAIMoodSpec(themeAIMoods[rand.Intn(len(themeAIMoods))])
	}
	return themeAISpec{Preset: valid[rand.Intn(len(valid))]}
}

// themeAIParseLocal understands requests without a model.
func themeAIParseLocal(request string) (themeAISpec, bool) {
	q := themeAIStripAccents(strings.TrimSpace(request))
	if q == "" {
		return themeAISpec{}, false
	}
	var spec themeAISpec
	recognised := false
	namePhrase := ""

	// Reset / default.
	for _, w := range []string{"reset", "default theme", "restore the theme", "original theme"} {
		if themeAIWordIndex(q, w) >= 0 {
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
			namePhrase = themeAIStripAccents(spec.Name)
		}
	}

	// Console and named styles.
	styles := []struct {
		words []string
		id    string
	}{
		// Experience and colour style conversions first, so a specific phrase
		// such as "pixel rain" wins over "pixel".
		{[]string{"neon raceway", "neonraceway"}, "convert-neonraceway"},
		{[]string{"pixel rain", "pixelrain"}, "convert-pixelrain"},
		{[]string{"velvet arcade", "velvetarcade"}, "convert-velvetarcade"},
		{[]string{"radioactive vault", "radio vault", "radiovault"}, "convert-radiovault"},
		{[]string{"sakura night market", "sakura market", "sakuramarket"}, "convert-sakuramarket"},
		{[]string{"sunset strip", "sunsetstrip"}, "convert-sunsetstrip"},
		{[]string{"deep reef", "deepreef"}, "convert-deepreef"},
		{[]string{"moonbase", "lunar station"}, "convert-moonbase"},
		{[]string{"fallout pip-boy", "fallout pipboy", "pip-boy", "pipboy"}, "convert-pipboy"},
		{[]string{"xbox one", "xboxone"}, "convert-xboxone"},
		{[]string{"xbox 360", "xbox360"}, "convert-xbox360"},
		{[]string{"xbox"}, "convert-xbox"},
		{[]string{"ps5", "playstation 5", "playstation5"}, "convert-ps5"},
		{[]string{"ps4", "playstation 4", "playstation4"}, "convert-ps4"},
		{[]string{"ps3", "playstation 3", "playstation3"}, "convert-ps3"},
		{[]string{"ps2", "playstation 2", "playstation2"}, "convert-ps2"},
		{[]string{"ps1", "playstation 1", "playstation"}, "convert-ps1"},
		{[]string{"psp"}, "convert-psp"},
		{[]string{"switch 2 dark", "switch dark", "switch-dark"}, "convert-switch-dark"},
		{[]string{"switch 2", "switch"}, "convert-switch"},
		{[]string{"gamecube", "game cube"}, "convert-gamecube"},
		{[]string{"super nintendo", "snes"}, "convert-snes"},
		{[]string{"nintendo 64", "n64"}, "convert-n64"},
		{[]string{"dreamcast"}, "convert-dreamcast"},
		{[]string{"mega drive", "megadrive", "genesis"}, "convert-megadrive"},
		{[]string{"game boy", "gameboy"}, "convert-dmg"},
		{[]string{"wii"}, "convert-wii"},
		{[]string{"atari 2600", "atari"}, "convert-atari2600"},
		{[]string{"ios", "iphone", "apple"}, "convert-ios"},
		{[]string{"android", "pixel", "material"}, "convert-android"},
		{[]string{"library"}, "convert-library"},
		{[]string{"minimal", "text only", "text list"}, "convert-minimal"},
		{[]string{"synthwave"}, "convert-synthwave"},
		{[]string{"arcade cabinet", "arcade"}, "convert-arcade"},
		{[]string{"essentials"}, "convert-essentials"},
		{[]string{"cyberpunk"}, "cyberpunk"},
		{[]string{"vaporwave"}, "vaporwave"},
		{[]string{"gta6", "gta 6", "vice city", "miami"}, "gta6"},
		{[]string{"metroid", "zebes", "phazon"}, "metroid"},
		{[]string{"resident evil", "raccoon city", "umbrella", "survival horror", "zombie", "zombies"}, "resident-evil"},
		{[]string{"tetris", "falling blocks", "block puzzle"}, "tetris"},
		{[]string{"halo", "master chief", "forerunner"}, "halo"},
		{[]string{"doom", "rip and tear"}, "doom"},
		{[]string{"zelda", "legend of zelda", "hyrule", "triforce"}, "zelda"},
		{[]string{"minecraft", "mine craft", "block game"}, "minecraft"},
		{[]string{"sonic", "sonic the hedgehog", "green hill"}, "sonic"},
		{[]string{"pokemon", "pokémon", "pokeball", "pokéball", "gotta catch"}, "pokemon"},
		{[]string{"portal", "aperture", "companion cube"}, "portal"},
		{[]string{"stardew", "stardew valley"}, "stardew"},
		{[]string{"animal crossing", "animalcrossing"}, "animal-crossing"},
		{[]string{"among us", "amongus", "impostor", "imposter"}, "among-us"},
		{[]string{"terraria"}, "terraria"},
		{[]string{"final fantasy", "finalfantasy"}, "final-fantasy"},
		{[]string{"koi pond", "koi"}, "koi-pond"},
		{[]string{"fallout", "vault boy", "vault 111"}, "fallout"},
		{[]string{"sakura"}, "sakura"},
		{[]string{"sunset"}, "sunset"},
		{[]string{"forest"}, "forest"},
		{[]string{"ocean"}, "ocean"},
		{[]string{"paper"}, "paper"},
		{[]string{"nord"}, "nord"},
		{[]string{"dracula"}, "dracula"},
		{[]string{"matrix"}, "matrix"},
		{[]string{"tokyo night", "tokyonight"}, "tokyonight"},
		{[]string{"rose pine", "rosepine"}, "rosepine"},
		{[]string{"everforest", "ever forest"}, "everforest"},
		{[]string{"solarized light", "solarized-light"}, "solarized-light"},
		{[]string{"solarized dark", "solarized-dark", "solarized"}, "solarized-dark"},
		{[]string{"catppuccin"}, "catppuccin"},
		{[]string{"gruvbox"}, "gruvbox"},
		{[]string{"candlelight"}, "candlelight"},
		{[]string{"fallout"}, "fallout"},
		{[]string{"monochrome", "mono", "grayscale", "greyscale", "black and white"}, "mono"},
		{[]string{"copper"}, "copper"},
		{[]string{"aurora", "northern lights"}, "aurora"},
		{[]string{"sega blue", "segablue", "sega"}, "segablue"},
		{[]string{"dmg"}, "dmg"},
		{[]string{"e-ink", "eink"}, "eink"},
		{[]string{"ember"}, "ember"},
		{[]string{"moss"}, "moss"},
		{[]string{"arctic"}, "arctic"},
		{[]string{"orchid"}, "orchid"},
		{[]string{"terminal"}, "terminal"},
		{[]string{"anime"}, "anime"},
		{[]string{"cute", "kawaii"}, "cute"},
		{[]string{"girly"}, "girly"},
		{[]string{"high contrast", "highcontrast"}, "highcontrast"},
	}
	for _, st := range styles {
		for _, w := range st.words {
			if themeAIWordIndex(q, w) >= 0 {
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

	// A built-in preset called by its own name: any multi-word name, or a
	// single-word name with a look word ("ruby theme", "tokyo night").
	if spec.Preset == "" {
		if id := themeAIMatchPresetName(q); id != "" {
			spec.Preset = id
			recognised = true
		}
	}

	// Plain dark / light / OLED palettes.
	if spec.Preset == "" {
		switch {
		case themeAIWordIndex(q, "oled") >= 0:
			spec.Preset = "oled"
			recognised = true
		case themeAIHasWord(q, "light mode", "make it light", "light theme", "bright theme"):
			spec.Preset = "light"
			recognised = true
		case themeAIHasWord(q, "dark mode", "make it dark", "dark theme"):
			spec.Preset = "dark"
			recognised = true
		}
	}

	// The chosen preset's own name and the theme's own name are not colour
	// requests.
	colourText := q
	if namePhrase != "" {
		colourText = themeAIRemovePhrase(colourText, namePhrase)
	}
	if spec.Preset != "" {
		colourText = themeAIStripPresetWords(colourText, spec.Preset)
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
		{[]string{"content dock", "system dock", "dock"}, homeArrangementDock},
		{[]string{"dashboard", "standard layout"}, homeArrangementDashboard},
	}
	for _, l := range layouts {
		for _, w := range l.words {
			if themeAIWordIndex(q, w) >= 0 {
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
	if themeAIHasWord(q, "square", "sharp corner", "sharp corners") {
		v := 2
		spec.TileRadius = &v
		recognised = true
	} else if themeAIHasWord(q, "pill", "very round", "fully round") {
		v := 32
		spec.TileRadius = &v
		recognised = true
	} else if themeAIHasWord(q, "round", "rounded", "soft corners") {
		v := 24
		spec.TileRadius = &v
		recognised = true
	}

	// Typeface and surface recipe. Both travel with the AI theme file.
	fonts := []struct {
		words []string
		id    string
	}{
		{[]string{"atkinson", "hyperlegible", "legible font", "readable font", "accessibility font"}, "atkinson"},
		{[]string{"poppins", "rounded font", "geometric font", "round letters"}, "poppins"},
		{[]string{"kanit", "sporty font", "console font"}, "kanit"},
		{[]string{"share tech mono", "sharetechmono", "monospace", "mono font", "tech font"}, "sharetechmono"},
		{[]string{"vt323", "crt font", "terminal font", "phosphor font"}, "vt323"},
		{[]string{"silkscreen", "small pixel font", "tiny pixel letters"}, "silkscreen"},
		{[]string{"press start", "pressstart", "8-bit font", "8 bit font", "arcade font", "pixel font"}, "pressstart"},
		{[]string{"comic", "handwritten font", "playful font"}, "comicneue"},
		{[]string{"inter font", "default font"}, "inter"},
	}
	for _, f := range fonts {
		if themeAIHasWord(q, f.words...) {
			spec.Font = f.id
			recognised = true
			break
		}
	}
	chromeStyles := []struct {
		words []string
		id    string
	}{
		{[]string{"flat style", "flat surfaces", "flat cards", "minimal chrome"}, "flat"},
		{[]string{"outlined style", "outline style", "outlined cards", "crisp borders"}, "outlined"},
		{[]string{"terminal style", "crt style", "phosphor style"}, "terminal"},
		{[]string{"paper style", "editorial style", "print style"}, "paper"},
		{[]string{"elevated style", "plush cards", "soft elevated"}, "elevated"},
		{[]string{"glass style", "frosted glass", "liquid glass"}, "glass"},
	}
	for _, s := range chromeStyles {
		if themeAIHasWord(q, s.words...) {
			spec.Style = s.id
			recognised = true
			break
		}
	}

	// Text size: an exact number wins, then common words.
	if m := themeAITextScalePattern.FindStringSubmatch(q); len(m) > 1 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			v := clampInt(n, 85, 145)
			spec.TextScale = &v
			recognised = true
		}
	}
	if spec.TextScale == nil {
		if themeAIHasWord(q, "huge text", "huge font", "biggest text", "biggest font") {
			v := 140
			spec.TextScale = &v
			recognised = true
		} else if themeAIHasWord(q, "bigger text", "larger text", "big text", "larger font", "bigger font", "bigger letters", "increase text", "larger letters") {
			v := 120
			spec.TextScale = &v
			recognised = true
		} else if themeAIHasWord(q, "smaller text", "small text", "smaller font", "small font", "decrease text", "smaller letters") {
			v := 90
			spec.TextScale = &v
			recognised = true
		}
	}

	// Relative changes to the current palette.
	if themeAIWordIndex(q, "much darker") >= 0 || themeAIWordIndex(q, "very dark") >= 0 {
		v := -35
		spec.Brighten = &v
		recognised = true
	} else if themeAIHasWord(q, "darker", "dim it", "less bright") {
		v := -18
		spec.Brighten = &v
		recognised = true
	} else if themeAIHasWord(q, "much lighter", "much brighter") {
		v := 35
		spec.Brighten = &v
		recognised = true
	} else if themeAIHasWord(q, "lighter", "brighter", "more bright") {
		v := 18
		spec.Brighten = &v
		recognised = true
	}
	if themeAIHasWord(q, "more vivid", "more vibrant", "more saturated", "more colourful", "more colorful", "vivid look", "vibrant look", "make it vivid", "make it vibrant", "vivid theme", "vibrant theme") {
		v := 25
		spec.Saturate = &v
		recognised = true
	} else if themeAIHasWord(q, "less saturated", "desaturated", "less colourful", "less colorful", "make it muted", "muted colours", "muted colors", "muted theme", "softer colours", "softer colors") {
		v := -30
		spec.Saturate = &v
		recognised = true
	}
	if themeAIHasWord(q, "warmer", "more warm", "warm tones", "make it warm", "warm it up", "warm colours", "warm colors", "warm theme", "warm look") {
		v := 30
		spec.Warmth = &v
		recognised = true
	} else if themeAIHasWord(q, "cooler", "colder", "more cool", "cool tones", "make it cool", "cool it down", "cool colours", "cool colors", "cool theme", "cool look") {
		v := -30
		spec.Warmth = &v
		recognised = true
	}
	if themeAIHasWord(q, "more contrast", "higher contrast", "increase contrast", "stronger contrast") {
		v := 20
		spec.Contrast = &v
		recognised = true
	} else if themeAIHasWord(q, "less contrast", "lower contrast", "softer contrast", "soft contrast", "reduce contrast", "low contrast") {
		v := -20
		spec.Contrast = &v
		recognised = true
	}

	// Wallpaper: a shipped picture by name or mood, or "none".
	if wp := themeAIWallpaperResolve(request); wp != "" {
		spec.Wallpaper = wp
		recognised = true
	}

	// Colours: each phrase gets its own colour and slot, so "dark blue
	// background with pink accent" sets both. The first bare colour becomes the
	// accent, the second the glow, the third the second glow.
	for _, seg := range themeAISegmentSplit.Split(colourText, -1) {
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
		case "accent":
			spec.Accent = hex
		default:
			switch {
			case spec.Accent == "":
				spec.Accent = hex
			case spec.Bloom == "":
				spec.Bloom = hex
			case spec.Bloom2 == "":
				spec.Bloom2 = hex
			default:
				spec.Accent = hex
			}
		}
		recognised = true
	}

	// A mood word makes a whole palette when no preset was named. Explicit
	// colours above win over the mood's defaults.
	if spec.Preset == "" {
		for _, m := range themeAIMoods {
			matched := false
			for _, w := range m.words {
				if themeAIWordIndex(q, w) >= 0 {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			ms := themeAIMoodSpec(m)
			if spec.Name == "" {
				spec.Name = ms.Name
			}
			if spec.Summary == "" {
				spec.Summary = ms.Summary
			}
			spec.Preset = ms.Preset
			if spec.Background == "" {
				spec.Background = ms.Background
			}
			if spec.Surface == "" {
				spec.Surface = ms.Surface
			}
			if spec.Text == "" {
				spec.Text = ms.Text
			}
			if spec.Accent == "" {
				spec.Accent = ms.Accent
			}
			if spec.Bloom == "" {
				spec.Bloom = ms.Bloom
			}
			if spec.Bloom2 == "" {
				spec.Bloom2 = ms.Bloom2
			}
			recognised = true
			break
		}
	}

	// "Surprise me" picks a random mood or built-in look. Any explicit request
	// above still wins over the random defaults.
	if spec.Preset == "" && themeAIHasWord(q, "surprise me", "surprise", "random theme", "random look", "random style", "pick a theme", "pick for me", "you pick", "you choose", "shuffle theme") {
		r := themeAISurpriseSpec()
		if spec.Name == "" {
			spec.Name = r.Name
		}
		if spec.Summary == "" {
			spec.Summary = r.Summary
		}
		spec.Preset = r.Preset
		if spec.Background == "" {
			spec.Background = r.Background
		}
		if spec.Surface == "" {
			spec.Surface = r.Surface
		}
		if spec.Text == "" {
			spec.Text = r.Text
		}
		if spec.Accent == "" {
			spec.Accent = r.Accent
		}
		if spec.Bloom == "" {
			spec.Bloom = r.Bloom
		}
		if spec.Bloom2 == "" {
			spec.Bloom2 = r.Bloom2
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
	return "I couldn't turn that into a theme change. Try something like \"make it cozy\", " +
		"\"pastel pink theme\", \"neon synthwave with a cyan glow\", \"darker and warmer\", " +
		"\"use the Neon Horizon wallpaper\", \"make it a PS5 style\", \"surprise me\", " +
		"\"carousel layout with round corners\", or \"reset the theme\". Add an AI key in Settings → General for freer requests."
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
			if hex, ok := themeAIColourSegment(v); ok {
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
var themeAIHexAlphaPattern = lazyRegexp(`^#(?:[0-9a-f]{6}|[0-9a-f]{8})$`)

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
	var accents map[string]string
	if len(p.ConsoleAccents) > 0 {
		accents = make(map[string]string, len(p.ConsoleAccents))
		for k, v := range p.ConsoleAccents {
			accents[k] = v
		}
	}
	return themeFile{
		Name:           name,
		Background:     p.Background,
		ButtonColor:    p.ButtonColor,
		LabelColor:     p.LabelColor,
		InputColor:     p.InputColor,
		Surface:        p.Surface,
		SurfaceAlt:     p.SurfaceAlt,
		SurfaceRaised:  p.SurfaceRaised,
		TextPrimary:    p.TextPrimary,
		TextSecondary:  p.TextSecondary,
		TextTertiary:   p.TextTertiary,
		BorderSubtle:   p.BorderSubtle,
		BorderDefault:  p.BorderDefault,
		BorderFocus:    p.BorderFocus,
		Success:        p.Success,
		Warning:        p.Warning,
		Danger:         p.Danger,
		Info:           p.Info,
		Overlay:        p.Overlay,
		Summary:        "Customized with Theme AI",
		Arrangement:    p.Arrangement,
		Bloom:          p.Bloom,
		Bloom2:         p.Bloom2,
		CarouselStyle:  p.CarouselStyle,
		TileRadius:     p.TileRadius,
		FocusRing:      p.FocusRing,
		FocusRing2:     p.FocusRing2,
		ConsoleAccents: accents,
		BoxArtAccents:  p.BoxArtAccents,
		Font:           p.Font,
		Style:          p.Style,
		GlassFill:      themeGlassClone(p.GlassFill),
		GlassEdge:      themeGlassClone(p.GlassEdge),
	}
}

// themeAIColourWithAlpha writes c in the same shape as orig (#rrggbb or
// #rrggbbaa) and keeps orig's alpha.
func themeAIColourWithAlpha(c sdl.Color, orig string) string {
	if strings.TrimSpace(orig) == "" {
		return ""
	}
	h := strings.TrimPrefix(strings.TrimSpace(orig), "#")
	c.A = hexRGBA(orig).A
	if len(h) == 8 {
		return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
	}
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// themeAIMapPalette applies fn to the main theme colours (not the semantic
// success, warning and danger colours).
func themeAIMapPalette(f *themeFile, fn func(string) string) {
	f.Background = fn(f.Background)
	f.ButtonColor = fn(f.ButtonColor)
	f.LabelColor = fn(f.LabelColor)
	f.InputColor = fn(f.InputColor)
	f.Surface = fn(f.Surface)
	f.SurfaceAlt = fn(f.SurfaceAlt)
	f.SurfaceRaised = fn(f.SurfaceRaised)
	f.TextPrimary = fn(f.TextPrimary)
	f.TextSecondary = fn(f.TextSecondary)
	f.TextTertiary = fn(f.TextTertiary)
	f.BorderSubtle = fn(f.BorderSubtle)
	f.BorderDefault = fn(f.BorderDefault)
	f.BorderFocus = fn(f.BorderFocus)
	f.Info = fn(f.Info)
	f.Bloom = fn(f.Bloom)
	f.Bloom2 = fn(f.Bloom2)
	f.FocusRing = fn(f.FocusRing)
	f.FocusRing2 = fn(f.FocusRing2)
	f.Overlay = fn(f.Overlay)
}

// themeAIAdjustPalette applies relative changes (brighter/darker, vivid/muted,
// warmer/cooler, more/less contrast) to a theme file before explicit colours
// are laid over it.
func themeAIAdjustPalette(f *themeFile, spec themeAISpec) {
	if f == nil {
		return
	}
	white := sdl.Color{R: 255, G: 255, B: 255, A: 255}
	black := sdl.Color{R: 0, G: 0, B: 0, A: 255}

	if spec.Brighten != nil {
		v := clampInt(*spec.Brighten, -100, 100)
		if v != 0 {
			apply := func(hex string) string {
				c := hexRGBA(hex)
				if v > 0 {
					c = glassMix(c, white, float64(v)/100*0.55)
				} else {
					c = glassMix(c, black, float64(-v)/100*0.45)
				}
				return themeAIColourWithAlpha(c, hex)
			}
			// Only the background and surfaces move with brightness: text keeps
			// its contrast against them.
			f.Background = apply(f.Background)
			f.Surface = apply(f.Surface)
			f.SurfaceAlt = apply(f.SurfaceAlt)
			f.SurfaceRaised = apply(f.SurfaceRaised)
			f.InputColor = apply(f.InputColor)
			f.ButtonColor = apply(f.ButtonColor)
			f.Bloom = apply(f.Bloom)
			f.Bloom2 = apply(f.Bloom2)
			f.Overlay = apply(f.Overlay)
		}
	}
	if spec.Saturate != nil {
		t := float64(clampInt(*spec.Saturate, -100, 100)) / 100
		if t != 0 {
			themeAIMapPalette(f, func(hex string) string {
				return themeAIColourWithAlpha(themeAISaturateColor(hexRGBA(hex), t), hex)
			})
		}
	}
	if spec.Warmth != nil {
		v := clampInt(*spec.Warmth, -100, 100)
		if v != 0 {
			av := v
			if av < 0 {
				av = -av
			}
			// Shift red against blue by a share of the colour's brightness and
			// balance green, so warming or cooling does not change contrast.
			themeAIMapPalette(f, func(hex string) string {
				c := hexRGBA(hex)
				lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
				d := lum * 0.35 * float64(av) / 100
				clamp := func(x float64) uint8 {
					if x < 0 {
						x = 0
					}
					if x > 255 {
						x = 255
					}
					return uint8(x + 0.5)
				}
				if v > 0 {
					c.R = clamp(float64(c.R) + d)
					c.G = clamp(float64(c.G) - 0.32*d)
					c.B = clamp(float64(c.B) - d)
				} else {
					c.R = clamp(float64(c.R) - d)
					c.G = clamp(float64(c.G) + 0.32*d)
					c.B = clamp(float64(c.B) + d)
				}
				return themeAIColourWithAlpha(c, hex)
			})
		}
	}
	if spec.Contrast != nil {
		v := clampInt(*spec.Contrast, -100, 100)
		if v != 0 {
			t := float64(v) / 100
			dark := wcagLuminance(hexRGBA(f.Background)) <= 0.45
			if t > 0 {
				bgInk, txtInk := black, white
				if !dark {
					bgInk, txtInk = white, black
				}
				bg := func(hex string) string {
					return themeAIColourWithAlpha(glassMix(hexRGBA(hex), bgInk, t*0.35), hex)
				}
				f.Background = bg(f.Background)
				f.Surface = bg(f.Surface)
				f.SurfaceAlt = bg(f.SurfaceAlt)
				f.SurfaceRaised = bg(f.SurfaceRaised)
				f.InputColor = bg(f.InputColor)
				f.ButtonColor = bg(f.ButtonColor)
				tx := func(hex string) string {
					return themeAIColourWithAlpha(glassMix(hexRGBA(hex), txtInk, t*0.35), hex)
				}
				f.TextPrimary = tx(f.TextPrimary)
				f.TextSecondary = tx(f.TextSecondary)
				f.TextTertiary = tx(f.TextTertiary)
				f.LabelColor = tx(f.LabelColor)
			} else {
				a := -t
				page := hexRGBA(f.Background)
				textInk := hexRGBA(f.TextPrimary)
				bg := func(hex string) string {
					return themeAIColourWithAlpha(glassMix(hexRGBA(hex), textInk, a*0.12), hex)
				}
				f.Background = bg(f.Background)
				f.Surface = bg(f.Surface)
				f.SurfaceAlt = bg(f.SurfaceAlt)
				f.SurfaceRaised = bg(f.SurfaceRaised)
				f.InputColor = bg(f.InputColor)
				f.ButtonColor = bg(f.ButtonColor)
				tx := func(hex string) string {
					return themeAIColourWithAlpha(glassMix(hexRGBA(hex), page, a*0.18), hex)
				}
				f.TextPrimary = tx(f.TextPrimary)
				f.TextSecondary = tx(f.TextSecondary)
				f.TextTertiary = tx(f.TextTertiary)
				f.LabelColor = tx(f.LabelColor)
			}
		}
	}
}

// themeAIWallpaperApply puts a shipped wallpaper on, or takes the wallpaper
// away for "none", after the theme is applied. It returns the name used in the
// reply summary.
func themeAIWallpaperApply(config *Config, value string) string {
	if config == nil {
		return ""
	}
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" {
		return ""
	}
	if id := themeAIWallpaperID(v); id != "" {
		path, err := themeWallpaperEnsure(id)
		if err != nil || path == "" {
			return ""
		}
		themeWallpaperSet(config, path)
		for _, w := range themeWallpaperList {
			if w.id == id {
				return w.name
			}
		}
		return id
	}
	switch v {
	case "none", "no", "off", "remove", "clear", "glass", "default":
		themeWallpaperClear(config)
		return "none"
	}
	return ""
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
	// Relative tweaks (darker, warmer, and so on) shape the base palette;
	// explicit colours below win over them.
	themeAIAdjustPalette(&file, spec)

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
	if font := uiFontNormalize(spec.Font); themeFontValid(font) {
		file.Font = font
	}
	if style := strings.ToLower(strings.TrimSpace(spec.Style)); themeChromeValid(style) {
		file.Style = style
	}
	if spec.GlassFill != nil {
		if v, ok := themeGlassClamp(*spec.GlassFill); ok {
			file.GlassFill = &v
		}
	}
	if spec.GlassEdge != nil {
		if v, ok := themeGlassClamp(*spec.GlassEdge); ok {
			file.GlassEdge = &v
		}
	}
	accentCount := 0
	if len(spec.ConsoleAccents) > 0 {
		if file.ConsoleAccents == nil {
			file.ConsoleAccents = map[string]string{}
		}
		for name, value := range spec.ConsoleAccents {
			key := strings.TrimSpace(name)
			if key == "" || len(key) > 64 {
				continue
			}
			hex := themeAIHexNormalize(value)
			if hex == "" {
				continue
			}
			for existing := range file.ConsoleAccents {
				if strings.EqualFold(existing, key) {
					key = existing
					break
				}
			}
			file.ConsoleAccents[key] = hex
			accentCount++
		}
	}

	if _, err := file.toPreset(); err != nil {
		return "", err
	}
	data, err := marshalStoreJSON(file)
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
	appliedWallpaper := themeAIWallpaperApply(config, spec.Wallpaper)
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
	if file.Font != "" && base.Font != file.Font {
		parts = append(parts, "font "+themeFontName(file.Font))
	}
	if file.Style != "" && base.Style != file.Style {
		parts = append(parts, file.Style+" surfaces")
	}
	if !themeGlassEqual(file.GlassFill, base.GlassFill) || !themeGlassEqual(file.GlassEdge, base.GlassEdge) {
		parts = append(parts, "glass strength")
	}
	if spec.TextScale != nil {
		parts = append(parts, "text "+strconv.Itoa(clampInt(*spec.TextScale, 85, 145))+"%")
	}
	if appliedWallpaper == "none" {
		parts = append(parts, "no wallpaper")
	} else if appliedWallpaper != "" {
		parts = append(parts, "wallpaper "+appliedWallpaper)
	}
	if accentCount > 0 {
		parts = append(parts, strconv.Itoa(accentCount)+" console accents")
	}
	if spec.Brighten != nil || spec.Saturate != nil || spec.Warmth != nil || spec.Contrast != nil {
		parts = append(parts, "adjusted colours")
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
