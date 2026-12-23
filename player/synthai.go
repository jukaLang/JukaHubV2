package main

// synthai.go — the Synth's JukaHub AI page: describe the music you want and
// JukaHub AI writes a new song into the project.
//
// With a key and internet it asks the chosen provider (Groq by default); the
// model answers with a small JSON song (tempo, key, scale, sounds and one or
// two patterns). Offline it uses the built-in style makers (lofi, synthwave,
// techno, hip hop, ambient, house, trap, drum and bass), and when the offline
// model is installed it can also read freer requests. A request like "warm
// lofi beat at 80 bpm in D minor" is understood without any model at all.
//
// The page sits between Mix and Pads. A on the prompt row opens the on-screen
// keyboard; A on Create music or a style pill makes the song, applies it to
// the project (saved as synth.json like any edit) and starts playback.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	// synthAIVKTarget aims the on-screen keyboard at the Synth's prompt.
	synthAIVKTarget vkTargetKind = 2717
	// synthAIMaxPromptLen bounds the prompt, in bytes.
	synthAIMaxPromptLen = 320
	// synthAIRequestTimeout bounds one Groq request.
	synthAIRequestTimeout = 40 * time.Second
)

// The AI page's focus rows: the prompt field, the two action buttons and one
// pill per quick style.
const (
	synthAIRowPrompt = iota
	synthAIRowCreate
	synthAIRowSurprise
	synthAIRowStyles
)

// synthAIQuick are the style pills on the page, aligned with synthAIStyleKeys.
var synthAIQuick = []string{"Lofi", "Synthwave", "Techno", "Hip hop", "Ambient", "House", "Trap", "DnB"}

// synthAIStyleKeys are the template ids for synthAIQuick.
var synthAIStyleKeys = []string{"lofi", "synthwave", "techno", "hiphop", "ambient", "house", "trap", "dnb"}

const synthAIPromptPlaceholder = "Warm lofi beat at 82 BPM in A minor"

// synthAI is the page's state. Main thread only, apart from the goroutine that
// posts its finished answer back with synthAIPost.
var synthAI struct {
	prompt string
	reply  string
	source string // "groq", "offline-model", "offline" or ""
	busy   bool
}

func synthAIRowCount() int { return synthAIRowStyles + len(synthAIQuick) }

// synthAIStatusLabel names where answers come from right now.
func synthAIStatusLabel() string {
	if synthAI.busy {
		return "Making music…"
	}
	switch synthAI.source {
	case "groq":
		name := strings.TrimSpace(aiProviderName())
		if name == "" {
			name = "Groq"
		}
		return name + " · online"
	case "offline-model":
		return "Offline model"
	case "offline":
		return "Offline maker"
	}
	if key := strings.TrimSpace(aiKeyNow()); key != "" && IsOnline() && !netReconnecting() {
		name := strings.TrimSpace(aiProviderName())
		if name == "" {
			name = "Groq"
		}
		return name + " · online"
	}
	if offlineAIReady() {
		return "Offline model"
	}
	return "Offline maker"
}

// ── The prompt field and keyboard ────────────────────────────────────────

// synthAITrimPrompt folds line breaks to spaces and bounds the result.
func synthAITrimPrompt(text string) string {
	text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(text)
	return vkTruncateUTF8(text, synthAIMaxPromptLen)
}

// synthAIOpenKeyboard opens the on-screen keyboard on the prompt.
func synthAIOpenKeyboard() {
	chatInputActive = false
	unitInputActive = false
	synthUI.tab = synthTabAI
	synthUI.aiRow = synthAIRowPrompt
	vkTarget = synthAIVKTarget
	vkLayer = vkLayerLetters
	vkLayoutSig = ""
	keyboardPosY, keyboardPosX = 0, 0
	vkTextSelected = false
	virtualKeyboardActive = true
	vkAnimStart = sdl.GetTicks64()
	sdl.StartTextInput()
	vkEnsureLayout()
}

// synthAIInputSubmit is the keyboard's Create: the typed idea starts a song.
func synthAIInputSubmit(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		ShowToast("Describe the music you want", ToastKindInfo)
		return
	}
	synthAI.prompt = text
	synthAIStart(text)
}

// ── Asking ───────────────────────────────────────────────────────────────

// synthAIStart makes a song from request on a goroutine.
func synthAIStart(request string) {
	request = strings.TrimSpace(request)
	if request == "" {
		synthAIOpenKeyboard()
		return
	}
	if synthAI.busy {
		ShowToast("JukaHub AI is still making music", ToastKindInfo)
		return
	}
	synthAI.prompt = synthAITrimPrompt(request)
	synthAI.busy = true
	synthAI.reply = ""
	ShowToast("JukaHub AI is making your track…", ToastKindInfo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), synthAIRequestTimeout)
		defer cancel()
		synthAIPost(func() { synthAIFinish(synthAICompose(ctx, request)) })
	}()
}

// synthAIUsePrompt is A on Create music.
func synthAIUsePrompt() {
	if synthAI.busy {
		ShowToast("JukaHub AI is still making music", ToastKindInfo)
		return
	}
	text := strings.TrimSpace(synthAI.prompt)
	if text == "" {
		synthAIOpenKeyboard()
		return
	}
	synthAIStart(text)
}

// synthAISurprise is A on Surprise me: a random style the user can edit.
func synthAISurprise() {
	if synthAI.busy {
		ShowToast("JukaHub AI is still making music", ToastKindInfo)
		return
	}
	i := rand.IntN(len(synthAIQuick))
	synthAI.prompt = "Make a " + synthAIQuick[i] + " track"
	synthAIStart(synthAI.prompt)
}

// synthAIStartQuick is A on a style pill.
func synthAIStartQuick(style string) {
	if synthAI.busy {
		ShowToast("JukaHub AI is still making music", ToastKindInfo)
		return
	}
	synthAIStart("Make a " + style + " track")
}

// synthAIResult is one finished answer from the local maker or a model.
type synthAIResult struct {
	spec   synthAISpec
	apply  bool
	note   string
	source string
}

// synthAICompose answers request: the provider when online with a key, the
// built-in maker or offline model otherwise.
func synthAICompose(ctx context.Context, request string) synthAIResult {
	request = strings.TrimSpace(request)
	if request == "" {
		return synthAIResult{note: synthAIHelpText(), source: "offline"}
	}
	if key := strings.TrimSpace(aiKeyNow()); key != "" && IsOnline() && !netReconnecting() {
		messages := []map[string]string{
			{"role": "system", "content": synthAISystemPrompt()},
			{"role": "user", "content": request},
		}
		raw, err := chatGroqAskCtx(ctx, key, aiModelsNow(), messages, nil)
		if err == nil {
			raw = chatStripThink(raw)
			if spec, ok := synthAIParseJSON(raw); ok {
				return synthAIResult{spec: spec, apply: true, note: synthAIEnvelopeReply(raw), source: "groq"}
			}
			if spec, ok := synthAIParseLocal(request); ok {
				return synthAIResult{spec: spec, apply: true, source: "groq"}
			}
			if spec, ok := synthAIParseLocal(raw); ok {
				return synthAIResult{spec: spec, apply: true, source: "groq"}
			}
			if text := strings.TrimSpace(raw); text != "" {
				return synthAIResult{note: text, source: "groq"}
			}
		} else {
			logWarn("synthai", "provider request failed: %v", err)
		}
	}
	if spec, ok := synthAIParseLocal(request); ok {
		return synthAIResult{spec: spec, apply: true, source: "offline"}
	}
	if offlineAIReady() {
		raw, err := offlineAIAnswerPrompt(ctx, synthAIOfflinePrompt(request), nil)
		if err == nil {
			raw = strings.TrimSpace(raw)
			if spec, ok := synthAIParseJSON(raw); ok {
				return synthAIResult{spec: spec, apply: true, note: synthAIEnvelopeReply(raw), source: "offline-model"}
			}
			if spec, ok := synthAIParseLocal(raw); ok {
				return synthAIResult{spec: spec, apply: true, source: "offline-model"}
			}
			if raw != "" {
				return synthAIResult{note: raw, source: "offline-model"}
			}
		} else {
			logWarn("synthai", "offline model request failed: %v", err)
		}
	}
	return synthAIResult{note: synthAIHelpText(), source: "offline"}
}

// synthAISystemPrompt tells the provider what song to write and its JSON shape.
func synthAISystemPrompt() string {
	var b strings.Builder
	b.WriteString("You are JukaHub AI inside the Synth, a groovebox with 4 drum lanes (kick, snare, hat, clap) and 3 melodic lanes (bass, lead, chords), 16 steps per pattern. ")
	b.WriteString("Make the music the user describes. Answer with ONE JSON object only, no markdown, as compact as you can: ")
	b.WriteString(`{"reply":"one short sentence","style":"lofi","bpm":82,"key":"A","scale":"Minor","swing":0.25,"steps":16,"chain":2,"kit":"Lo-fi","bass":"Sub","lead":"Keys","chords":"Pad","patterns":[{"kick":[0,7,10],"snare":[4,12],"hat":[0,2,4,6,8,10,12,14],"clap":[12],"bass":[[0,0],[3,0],[6,4],[8,0]],"lead":[[0,4],[4,2],[8,4],[12,5]],"chords":[[0,0],[8,5]]}]}. `)
	b.WriteString("Give 1 or 2 patterns. Drum lanes list step numbers 0-15. Bass, lead and chords list [step, degree] pairs: degree 0 is the key root, 2 the third, 4 the fifth and 7 the octave; keep lead 0-9, bass -4..7 and chords 0-7. ")
	b.WriteString("Styles: lofi, synthwave, techno, hiphop, ambient, house, trap, dnb. ")
	b.WriteString("Scales: Minor, Major, Dorian, Phrygian, Mixolydian, Harmonic minor, Minor pentatonic, Major pentatonic, Blues. ")
	b.WriteString("Keys: C, C#, D, D#, E, F, F#, G, G#, A, A#, B. ")
	b.WriteString("Kits: 808, Punchy, Lo-fi. Bass presets: Acid, Sub, Pluck, Reese. Lead presets: Square lead, Saw lead, Bell, Chip. Chords presets: Pad, Stab, Organ, Keys. ")
	b.WriteString("BPM 40-240, swing 0-0.5, steps 4-16, chain 1-8. Leave out keys you do not change. Keep reply to one friendly sentence.")
	return b.String()
}

// synthAIOfflinePrompt is the short prompt the 90M offline model can hold.
func synthAIOfflinePrompt(question string) string {
	const system = "You are JukaHub AI in a music synth. Answer with one JSON object only: " +
		`{"reply":"one short sentence","style":"lofi","bpm":90,"key":"A","scale":"Minor"}. ` +
		"Styles: lofi, synthwave, techno, hiphop, ambient, house, trap, dnb."
	return offlineAIChatPrompt(system, question)
}

// synthAIHelpText is what JukaHub AI says when it could not understand.
func synthAIHelpText() string {
	return "Tell me the music you like, such as \"warm lofi beat at 82 BPM in A minor\", " +
		"\"dark techno\", \"synthwave in D minor\", \"ambient with no drums\", or pick a style below. " +
		"I work offline; add an AI key in Settings → General for Groq and freer requests."
}

// ── Main-thread queue ────────────────────────────────────────────────────

var synthAIQueue struct {
	mu   sync.Mutex
	jobs []func()
}

// synthAIPost queues work for the main loop (chatTick drains it).
func synthAIPost(fn func()) {
	if fn == nil {
		return
	}
	synthAIQueue.mu.Lock()
	synthAIQueue.jobs = append(synthAIQueue.jobs, fn)
	synthAIQueue.mu.Unlock()
}

// synthAIDrainUI runs the queued main-loop work.
func synthAIDrainUI() {
	for {
		synthAIQueue.mu.Lock()
		if len(synthAIQueue.jobs) == 0 {
			synthAIQueue.mu.Unlock()
			return
		}
		fn := synthAIQueue.jobs[0]
		synthAIQueue.jobs = synthAIQueue.jobs[1:]
		synthAIQueue.mu.Unlock()
		fn()
	}
}

// synthAIFinish applies an answer and shows the reply. Main thread only.
func synthAIFinish(res synthAIResult) {
	synthAI.busy = false
	if res.source != "" {
		synthAI.source = res.source
	}
	summary := ""
	if res.apply {
		spec := res.spec
		synthEdit(func(p *synthProject, e *synthEngine) {
			summary = synthAIApplySpec(p, spec)
		})
		// Play the new song from the top so the user hears it at once.
		synthWithEngine(func(p *synthProject, e *synthEngine) {
			e.silence()
			e.start()
		})
		ShowToast("JukaHub AI made a new track", ToastKindSuccess)
	}
	note := strings.TrimSpace(res.note)
	reply := note
	if summary != "" {
		if reply == "" {
			reply = summary
		} else if !strings.Contains(reply, summary) {
			reply = reply + " " + summary
		}
	}
	if reply == "" {
		reply = synthAIHelpText()
	}
	synthAI.reply = reply
}

// ── Page input ───────────────────────────────────────────────────────────

// synthDoAI drives the JukaHub AI page's rows with the D-pad.
func synthDoAI(in int) {
	synthUI.aiRow = synthClampInt(synthUI.aiRow, 0, synthAIRowCount()-1)
	row := synthUI.aiRow
	switch {
	case row == synthAIRowPrompt:
		switch in {
		case synthInUp:
			synthUI.zone = synthZoneTabs
		case synthInDown:
			synthUI.aiRow = synthAIRowCreate
		case synthInA:
			synthAIOpenKeyboard()
		}
	case row == synthAIRowCreate || row == synthAIRowSurprise:
		switch in {
		case synthInUp:
			synthUI.aiRow = synthAIRowPrompt
		case synthInDown:
			synthUI.aiRow = synthAIRowStyles
		case synthInLeft, synthInRight:
			if row == synthAIRowCreate {
				synthUI.aiRow = synthAIRowSurprise
			} else {
				synthUI.aiRow = synthAIRowCreate
			}
		case synthInA:
			if row == synthAIRowCreate {
				synthAIUsePrompt()
			} else {
				synthAISurprise()
			}
		}
	default:
		idx := row - synthAIRowStyles
		switch in {
		case synthInLeft:
			synthUI.aiRow = synthAIRowStyles + (idx+len(synthAIQuick)-1)%len(synthAIQuick)
		case synthInRight:
			synthUI.aiRow = synthAIRowStyles + (idx+1)%len(synthAIQuick)
		case synthInUp:
			synthUI.aiRow = synthAIRowCreate
		case synthInDown:
			synthUI.zone = synthZoneStrip
		case synthInA:
			synthAIStartQuick(synthAIQuick[idx])
		}
	}
}

// ── Drawing ──────────────────────────────────────────────────────────────

// synthDrawAI draws the JukaHub AI page: prompt card, actions, style pills and
// the reply card.
func synthDrawAI(renderer *sdl.Renderer, config *Config, small, medium *ttf.Font, rect sdl.Rect) {
	if rect.H < 80 {
		return
	}
	focused := synthUI.zone == synthZoneContent
	row := synthClampInt(synthUI.aiRow, 0, synthAIRowCount()-1)
	gap := int32(10)
	promptH := int32(76)
	if rect.H < 360 {
		promptH = 58
	}
	y := rect.Y
	pr := sdl.Rect{X: rect.X, Y: y, W: rect.W, H: promptH}
	y += promptH + gap
	bh := int32(44)
	if rect.H < 300 {
		bh = 36
	}
	bw := (rect.W - gap) / 2
	createR := sdl.Rect{X: rect.X, Y: y, W: bw, H: bh}
	surpriseR := sdl.Rect{X: rect.X + bw + gap, Y: y, W: bw, H: bh}
	y += bh + gap
	sh := int32(42)
	if rect.H < 300 {
		sh = 34
	}

	if small == nil {
		return
	}
	// Prompt card.
	pf := focused && row == synthAIRowPrompt
	drawGlassSurface(renderer, pr, 16, glassState{Focused: pf, NoLift: true})
	if pf {
		fillRoundedRect(renderer, pr.X+2, pr.Y+pr.H/2-13, 3, 26, 2, WithAlpha(glassAccent(), 230))
	}
	promptLabel := "YOUR IDEA · A to type"
	if synthAI.busy {
		promptLabel = "YOUR IDEA · MAKING MUSIC"
	}
	promptInk := ColorTextTertiary()
	if pf {
		promptInk = ColorTextAccent()
	}
	renderText(renderer, config, small, promptLabel, promptInk, pr.X+16, pr.Y+9)
	body := strings.TrimSpace(synthAI.prompt)
	ink := ColorTextPrimary()
	if body == "" {
		body = synthAIPromptPlaceholder
		ink = ColorTextTertiary()
	}
	lineH := synthFontH(small) + 4
	lineY := pr.Y + 9 + synthFontH(small) + 6
	maxLines := int((pr.Y + pr.H - lineY - 6) / lineH)
	if maxLines < 1 {
		maxLines = 1
	}
	if maxLines > 2 {
		maxLines = 2
	}
	for i, line := range wrapTextLines(small, body, pr.W-32, maxLines) {
		renderText(renderer, config, small, line, ink, pr.X+16, lineY+int32(i)*lineH)
	}
	// Action buttons.
	drawBtn := func(r sdl.Rect, label string, foc bool) {
		if foc {
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, 14, WithAlpha(glassAccent(), 220))
			strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, 14, 2, glassAccent())
		} else {
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, 14, glassFill())
			strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, 14, 1, glassEdge())
		}
		t := fitTextCached(small, label, r.W-16)
		tw := synthTextW(small, t)
		tInk := ColorTextSecondary()
		if foc {
			tInk = ColorIconDark
		}
		renderText(renderer, config, small, t, tInk, r.X+(r.W-tw)/2, r.Y+(r.H-synthFontH(small))/2)
	}
	createLabel := "Create music"
	if synthAI.busy {
		createLabel = "Making music…"
	}
	drawBtn(createR, createLabel, focused && row == synthAIRowCreate)
	drawBtn(surpriseR, "Surprise me", focused && row == synthAIRowSurprise)
	// Style pills.
	n := int32(len(synthAIQuick))
	if n > 0 {
		sw := (rect.W - gap*(n-1)) / n
		if sw > 4 {
			for i, label := range synthAIQuick {
				r := sdl.Rect{X: rect.X + int32(i)*(sw+gap), Y: y, W: sw, H: sh}
				foc := focused && row == synthAIRowStyles+i
				if foc {
					fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, r.H/2, WithAlpha(glassAccent(), 220))
					strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, r.H/2, 2, glassAccent())
				} else {
					fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, r.H/2, glassFill())
					strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, r.H/2, 1, glassEdge())
				}
				t := fitTextCached(small, label, r.W-10)
				tw := synthTextW(small, t)
				tInk := ColorTextSecondary()
				if foc {
					tInk = ColorIconDark
				}
				renderText(renderer, config, small, t, tInk, r.X+(r.W-tw)/2, r.Y+(r.H-synthFontH(small))/2)
			}
			y += sh + gap
		}
	}
	// Reply card.
	rr := sdl.Rect{X: rect.X, Y: y, W: rect.W, H: rect.Y + rect.H - y}
	if rr.H < 40 {
		return
	}
	fillRoundedRect(renderer, rr.X, rr.Y, rr.W, rr.H, 16, glassA(10))
	strokeRoundedRect(renderer, rr.X, rr.Y, rr.W, rr.H, 16, 1, glassEdge())
	renderText(renderer, config, small, "JUKAHUB AI", ColorTextSecondary(), rr.X+16, rr.Y+12)
	status := synthAIStatusLabel()
	if sw := synthTextW(small, status); sw <= rr.W-160 {
		renderText(renderer, config, small, status, ColorTextTertiary(), rr.X+rr.W-16-sw, rr.Y+12)
	}
	lineY = rr.Y + 12 + synthFontH(small) + 8
	maxLines = int((rr.Y + rr.H - 12 - lineY) / lineH)
	if maxLines < 1 {
		maxLines = 1
	}
	reply := synthAI.reply
	replyInk := ColorTextPrimary()
	if synthAI.busy {
		reply = "Making your track…"
		replyInk = ColorTextSecondary()
	} else if strings.TrimSpace(reply) == "" {
		reply = synthAIHelpText()
		replyInk = ColorTextSecondary()
	}
	for i, line := range wrapTextLines(small, reply, rr.W-32, maxLines) {
		renderText(renderer, config, small, line, replyInk, rr.X+16, lineY+int32(i)*lineH)
	}
}

// ── Spec and parsing ─────────────────────────────────────────────────────

// synthAINote is one note in a pattern: a step (0..15) and a scale degree
// (melodic lanes only). Drums carry accent / ratchet flags.
type synthAINote struct {
	Step    int  `json:"s"`
	Note    int  `json:"n"`
	Accent  bool `json:"a,omitempty"`
	Ratchet bool `json:"r,omitempty"`
}

// synthAINotes accepts the shapes a model or template may write: a list of
// step numbers for drums, [step, degree] pairs for melodic lanes, or objects
// {"s":step,"n":degree}.
type synthAINotes []synthAINote

func (ns *synthAINotes) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		*ns = nil
		return nil
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	out := make(synthAINotes, 0, len(raw))
	for _, item := range raw {
		item = bytes.TrimSpace(item)
		if len(item) == 0 {
			continue
		}
		switch item[0] {
		case '{':
			var o struct {
				S      *int `json:"s"`
				Step   *int `json:"step"`
				N      *int `json:"n"`
				Note   *int `json:"note"`
				Accent bool `json:"a"`
				Ratche bool `json:"r"`
			}
			if err := json.Unmarshal(item, &o); err != nil {
				return err
			}
			var n synthAINote
			if o.S != nil {
				n.Step = *o.S
			} else if o.Step != nil {
				n.Step = *o.Step
			}
			if o.N != nil {
				n.Note = *o.N
			} else if o.Note != nil {
				n.Note = *o.Note
			}
			n.Accent, n.Ratchet = o.Accent, o.Ratche
			out = append(out, n)
		case '[':
			var pair []int
			if err := json.Unmarshal(item, &pair); err != nil || len(pair) == 0 {
				continue
			}
			n := synthAINote{Step: pair[0]}
			if len(pair) > 1 {
				n.Note = pair[1]
			}
			out = append(out, n)
		default:
			var step int
			if err := json.Unmarshal(item, &step); err != nil {
				return err
			}
			out = append(out, synthAINote{Step: step})
		}
	}
	*ns = out
	return nil
}

// synthAIPattern is one pattern of the song a model asks for.
type synthAIPattern struct {
	Kick   synthAINotes `json:"kick"`
	Snare  synthAINotes `json:"snare"`
	Hat    synthAINotes `json:"hat"`
	Clap   synthAINotes `json:"clap"`
	Bass   synthAINotes `json:"bass"`
	Lead   synthAINotes `json:"lead"`
	Chords synthAINotes `json:"chords"`
}

// synthAISpec is what the model or built-in maker asks to play.
type synthAISpec struct {
	Reply    string           `json:"reply"`
	Style    string           `json:"style"`
	BPM      *int             `json:"bpm"`
	Key      string           `json:"key"`
	Scale    string           `json:"scale"`
	Swing    *float64         `json:"swing"`
	Steps    *int             `json:"steps"`
	Chain    *int             `json:"chain"`
	Kit      string           `json:"kit"`
	Bass     string           `json:"bass"`
	Lead     string           `json:"lead"`
	Chords   string           `json:"chords"`
	Patterns []synthAIPattern `json:"patterns"`
}

// synthAIEnvelope is a wrapped answer: {"reply":...,"music":{...}} (song and
// synth are accepted too, in case a model names the object differently).
type synthAIEnvelope struct {
	Reply string      `json:"reply"`
	Music synthAISpec `json:"music"`
	Song  synthAISpec `json:"song"`
	Synth synthAISpec `json:"synth"`
}

// synthAISpecHasChange reports whether the spec carries a song or setting.
func synthAISpecHasChange(s synthAISpec) bool {
	if s.BPM != nil || s.Swing != nil || s.Steps != nil || s.Chain != nil || len(s.Patterns) > 0 {
		return true
	}
	if strings.TrimSpace(s.Style) != "" || strings.TrimSpace(s.Key) != "" || strings.TrimSpace(s.Scale) != "" {
		return true
	}
	return strings.TrimSpace(s.Kit) != "" || strings.TrimSpace(s.Bass) != "" ||
		strings.TrimSpace(s.Lead) != "" || strings.TrimSpace(s.Chords) != ""
}

// synthAIParseJSON pulls a song out of a model answer.
func synthAIParseJSON(raw string) (synthAISpec, bool) {
	for _, s := range themeAIJSONCandidates(raw) {
		var flat synthAISpec
		if err := json.Unmarshal([]byte(s), &flat); err == nil && synthAISpecHasChange(flat) {
			return flat, true
		}
		var env synthAIEnvelope
		if err := json.Unmarshal([]byte(s), &env); err == nil {
			for _, inner := range []synthAISpec{env.Music, env.Song, env.Synth} {
				if !synthAISpecHasChange(inner) {
					continue
				}
				if strings.TrimSpace(inner.Reply) == "" {
					inner.Reply = strings.TrimSpace(env.Reply)
				}
				return inner, true
			}
		}
	}
	return synthAISpec{}, false
}

// synthAIEnvelopeReply is the reply sentence in a model answer.
func synthAIEnvelopeReply(raw string) string {
	for _, s := range themeAIJSONCandidates(raw) {
		var flat synthAISpec
		if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &flat); err == nil {
			if reply := strings.TrimSpace(flat.Reply); reply != "" {
				return reply
			}
		}
		var env synthAIEnvelope
		if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &env); err == nil {
			if reply := strings.TrimSpace(env.Reply); reply != "" {
				return reply
			}
		}
	}
	return ""
}

// synthAINameKey lowercases a name and drops spacing/punctuation for matching.
func synthAINameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// synthAINameMatch compares a preset or style name loosely.
func synthAINameMatch(have, want string) bool {
	h, w := synthAINameKey(have), synthAINameKey(want)
	if h == "" || w == "" {
		return false
	}
	return h == w || (len(w) >= 3 && strings.HasPrefix(h, w))
}

// synthAIStyleKey turns a style name into a template id.
func synthAIStyleKey(s string) string {
	switch synthAINameKey(s) {
	case "lofi":
		return "lofi"
	case "synthwave", "retro", "outrun", "80s":
		return "synthwave"
	case "techno":
		return "techno"
	case "hiphop", "rap", "boombap":
		return "hiphop"
	case "ambient", "drone":
		return "ambient"
	case "house", "disco", "garage":
		return "house"
	case "trap", "drill", "phonk":
		return "trap"
	case "dnb", "drumandbass", "drumbass", "jungle", "breakbeat":
		return "dnb"
	}
	return ""
}

// synthAIStyleLabel is the display name of a template id.
func synthAIStyleLabel(key string) string {
	switch key {
	case "lofi":
		return "Lofi"
	case "synthwave":
		return "Synthwave"
	case "techno":
		return "Techno"
	case "hiphop":
		return "Hip hop"
	case "ambient":
		return "Ambient"
	case "house":
		return "House"
	case "trap":
		return "Trap"
	case "dnb":
		return "DnB"
	}
	return ""
}

// synthAIWord reports whether request contains word or phrase w.
func synthAIWord(q string, w string) bool {
	if strings.Contains(w, " ") || strings.ContainsAny(w, "&-#") {
		return strings.Contains(q, w)
	}
	return themeAIWordIndex(q, w) >= 0
}

func synthAIWords(q string, words ...string) bool {
	for _, w := range words {
		if synthAIWord(q, w) {
			return true
		}
	}
	return false
}

// synthAIStyleForRequest picks the closest style from the request's words.
func synthAIStyleForRequest(request string) string {
	q := strings.ToLower(request)
	switch {
	case synthAIWords(q, "lofi", "lo-fi", "lo fi", "chillhop", "chill", "jazzy", "jazz", "mellow", "relax", "relaxing", "study", "sleepy"):
		return "lofi"
	case synthAIWords(q, "synthwave", "synth wave", "retro", "80s", "eighties", "outrun", "vaporwave", "neon"):
		return "synthwave"
	case synthAIWords(q, "techno", "rave", "industrial", "dark"):
		return "techno"
	case synthAIWords(q, "trap", "drill", "phonk"):
		return "trap"
	case synthAIWords(q, "dnb", "drum and bass", "drum & bass", "drumandbass", "jungle", "breakbeat"):
		return "dnb"
	case synthAIWords(q, "hip hop", "hip-hop", "hiphop", "boom bap", "boom-bap", "rap"):
		return "hiphop"
	case synthAIWords(q, "house", "disco", "garage", "funky", "funk"):
		return "house"
	case synthAIWords(q, "ambient", "drone", "calm", "space", "spacy", "meditation", "atmospheric", "soundscape"):
		return "ambient"
	}
	return ""
}

// synthAIIsMusicRequest reports whether words ask for music even without a
// named style ("make a beat", "something calm").
func synthAIIsMusicRequest(request string) bool {
	q := strings.ToLower(request)
	if synthAIWords(q, "make", "create", "generate", "compose", "build", "write", "beat", "beats",
		"song", "songs", "track", "tracks", "music", "tune", "groove", "loop", "instrumental",
		"soundtrack", "melody", "remix", "pattern", "random", "surprise", "anything", "whatever", "something") {
		return true
	}
	return synthAIBPMRe.MatchString(q) || synthAIKeyInRe.MatchString(q) || synthAIKeyScaleRe.MatchString(q)
}

var (
	synthAIBPMRe      = regexp.MustCompile(`(?i)\b(\d{2,3})\s*(?:bpm|beats per minute)\b`)
	synthAIAtBPMRe    = regexp.MustCompile(`(?i)\bat\s+(\d{2,3})\b`)
	synthAIKeyInRe    = regexp.MustCompile(`(?i)\b(?:in|key of|key)\s+([a-g](?:#|b)?)\b`)
	synthAIKeyScaleRe = regexp.MustCompile(`(?i)\b([a-g](?:#|b)?)\s+(harmonic minor|minor pentatonic|major pentatonic|minor|major|dorian|phrygian|mixolydian|blues)\b`)
)

// synthAIKeyIndex parses a note name ("A", "F#", "Bb") to a pitch class.
func synthAIKeyIndex(s string) (int, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s[0] < 'a' || s[0] > 'g' {
		return 0, false
	}
	base := map[byte]int{'c': 0, 'd': 2, 'e': 4, 'f': 5, 'g': 7, 'a': 9, 'b': 11}[s[0]]
	idx := base
	if len(s) > 1 {
		switch s[1] {
		case '#':
			idx++
		case 'b':
			idx--
		}
	}
	return (idx + 12) % 12, true
}

// synthAIScaleIndex parses a scale name to its index in synthScales.
func synthAIScaleIndex(s string) (int, bool) {
	switch synthAINameKey(s) {
	case "minor", "naturalminor":
		return 0, true
	case "major":
		return 1, true
	case "dorian":
		return 2, true
	case "phrygian":
		return 3, true
	case "mixolydian":
		return 4, true
	case "harmonicminor":
		return 5, true
	case "minorpentatonic", "pentatonicminor", "pentatonic":
		return 6, true
	case "majorpentatonic", "pentatonicmajor":
		return 7, true
	case "blues", "bluesscale":
		return 8, true
	}
	return 0, false
}

// synthAIScaleFromText finds the first named scale in a request, longest
// names first so "minor pentatonic" is not read as "minor".
func synthAIScaleFromText(q string) string {
	for _, name := range []string{"harmonic minor", "minor pentatonic", "major pentatonic", "pentatonic", "mixolydian", "phrygian", "dorian", "blues", "minor", "major"} {
		if strings.Contains(q, name) {
			return name
		}
	}
	return ""
}

// synthAITuneFromRequest applies tempo, key, scale, swing and length words
// from a request to spec.
func synthAITuneFromRequest(spec *synthAISpec, request string) {
	q := strings.ToLower(request)
	bpm := 112
	if spec.BPM != nil {
		bpm = *spec.BPM
	}
	if synthAIWords(q, "faster", "speed up", "uptempo", "upbeat") {
		bpm += 12
	}
	if synthAIWords(q, "slower", "slow down", "downtempo") {
		bpm -= 12
	}
	if m := synthAIBPMRe.FindStringSubmatch(request); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			bpm = n
		}
	} else if m := synthAIAtBPMRe.FindStringSubmatch(request); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			bpm = n
		}
	}
	bpm = synthClampInt(bpm, synthMinBPM, synthMaxBPM)
	spec.BPM = &bpm

	keySet, scaleSet := false, false
	if m := synthAIKeyScaleRe.FindStringSubmatch(request); len(m) == 3 {
		if idx, ok := synthAIKeyIndex(m[1]); ok {
			spec.Key = synthKeyNames[idx]
			keySet = true
		}
		if idx, ok := synthAIScaleIndex(m[2]); ok {
			spec.Scale = synthScales[idx].name
			scaleSet = true
		}
	}
	if !keySet {
		if m := synthAIKeyInRe.FindStringSubmatch(request); len(m) == 2 {
			if idx, ok := synthAIKeyIndex(m[1]); ok {
				spec.Key = synthKeyNames[idx]
			}
		}
	}
	if !scaleSet {
		if name := synthAIScaleFromText(q); name != "" {
			if idx, ok := synthAIScaleIndex(name); ok {
				spec.Scale = synthScales[idx].name
			}
		}
	}
	if synthAIWords(q, "no swing", "straight") {
		v := 0.0
		spec.Swing = &v
	} else if synthAIWords(q, "swing", "swung", "shuffle") {
		v := 0.3
		spec.Swing = &v
	}
	if synthAIWords(q, "one pattern", "single pattern", "short loop", "loop only") {
		v := 1
		spec.Chain = &v
	} else if synthAIWords(q, "two patterns", "2 patterns", "longer", "full song", "two bars", "8 bars") {
		v := 2
		spec.Chain = &v
	}
}

// synthAIParseLocal understands music requests without a model.
func synthAIParseLocal(request string) (synthAISpec, bool) {
	request = strings.TrimSpace(request)
	q := strings.ToLower(request)
	if q == "" {
		return synthAISpec{}, false
	}
	style := synthAIStyleForRequest(q)
	var spec synthAISpec
	if style == "" {
		if !synthAIIsMusicRequest(q) {
			return synthAISpec{}, false
		}
		if synthAIWords(q, "random", "surprise", "anything", "whatever") {
			style = synthAIStyleKeys[rand.IntN(len(synthAIStyleKeys))]
		} else {
			style = "lofi"
		}
	}
	base, ok := synthAITemplateByKey(style)
	if !ok {
		return synthAISpec{}, false
	}
	spec = base
	synthAITuneFromRequest(&spec, request)
	return spec, true
}

// ── Built-in style makers ────────────────────────────────────────────────

func synthAIInt(v int) *int           { return &v }
func synthAIFloat(v float64) *float64 { return &v }

// synthAIDrums makes a drum lane from step numbers; accents lists the steps
// to accent.
func synthAIDrums(steps []int, accents ...int) synthAINotes {
	acc := map[int]bool{}
	for _, s := range accents {
		acc[s] = true
	}
	out := make(synthAINotes, 0, len(steps))
	for _, s := range steps {
		out = append(out, synthAINote{Step: s, Accent: acc[s]})
	}
	return out
}

// synthAIMelody makes a melodic lane from [step, degree] pairs.
func synthAIMelody(pairs ...[2]int) synthAINotes {
	out := make(synthAINotes, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, synthAINote{Step: p[0], Note: p[1]})
	}
	return out
}

// synthAITemplateByKey returns the built-in song for a style id.
func synthAITemplateByKey(key string) (synthAISpec, bool) {
	switch key {
	case "lofi":
		return synthAISpec{
			Style: "lofi", BPM: synthAIInt(82), Key: "A", Scale: "Minor", Swing: synthAIFloat(0.3),
			Steps: synthAIInt(16), Chain: synthAIInt(2), Kit: "Lo-fi", Bass: "Sub", Lead: "Keys", Chords: "Pad",
			Patterns: []synthAIPattern{
				{
					Kick:   synthAIDrums([]int{0, 7, 10}, 0, 7),
					Snare:  synthAIDrums([]int{4, 12}, 12),
					Hat:    synthAIDrums([]int{0, 2, 4, 6, 8, 10, 12, 14}, 2, 10),
					Clap:   synthAIDrums([]int{12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{2, 0}, [2]int{5, 4}, [2]int{7, 0}, [2]int{8, 0}, [2]int{10, 2}, [2]int{13, 4}),
					Lead:   synthAIMelody([2]int{2, 4}, [2]int{5, 2}, [2]int{10, 5}, [2]int{12, 4}),
					Chords: synthAIMelody([2]int{0, 0}, [2]int{8, 5}),
				},
				{
					Kick:   synthAIDrums([]int{0, 6, 10}, 0, 10),
					Snare:  synthAIDrums([]int{4, 12}, 12),
					Hat:    synthAIDrums([]int{0, 2, 4, 6, 8, 10, 12, 14}, 4, 14),
					Clap:   synthAIDrums([]int{12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{3, 0}, [2]int{6, 4}, [2]int{8, 0}, [2]int{11, 5}, [2]int{14, 4}),
					Lead:   synthAIMelody([2]int{0, 5}, [2]int{4, 4}, [2]int{7, 2}, [2]int{12, 4}),
					Chords: synthAIMelody([2]int{0, 5}, [2]int{8, 6}),
				},
			},
		}, true
	case "synthwave":
		return synthAISpec{
			Style: "synthwave", BPM: synthAIInt(104), Key: "D", Scale: "Minor", Swing: synthAIFloat(0.05),
			Steps: synthAIInt(16), Chain: synthAIInt(2), Kit: "Punchy", Bass: "Reese", Lead: "Saw lead", Chords: "Pad",
			Patterns: []synthAIPattern{
				{
					Kick:   synthAIDrums([]int{0, 4, 8, 12}, 0, 8),
					Snare:  synthAIDrums([]int{4, 12}, 12),
					Hat:    synthAIDrums([]int{0, 2, 4, 6, 8, 10, 12, 14}, 2, 6, 10, 14),
					Clap:   synthAIDrums([]int{4, 12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{2, 0}, [2]int{4, 4}, [2]int{6, 0}, [2]int{8, 0}, [2]int{10, 0}, [2]int{12, 4}, [2]int{14, 6}),
					Lead:   synthAIMelody([2]int{0, 7}, [2]int{2, 4}, [2]int{4, 6}, [2]int{6, 4}, [2]int{8, 7}, [2]int{10, 5}, [2]int{12, 4}, [2]int{14, 2}),
					Chords: synthAIMelody([2]int{0, 0}, [2]int{8, 5}),
				},
				{
					Kick:   synthAIDrums([]int{0, 4, 8, 12}, 0, 4, 8, 12),
					Snare:  synthAIDrums([]int{4, 12}, 12),
					Hat:    synthAIDrums([]int{0, 2, 4, 6, 8, 10, 12, 14}, 2, 10, 14),
					Clap:   synthAIDrums([]int{4, 12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{2, 2}, [2]int{4, 4}, [2]int{6, 2}, [2]int{8, 0}, [2]int{10, 5}, [2]int{12, 4}, [2]int{14, 5}),
					Lead:   synthAIMelody([2]int{0, 4}, [2]int{2, 7}, [2]int{4, 6}, [2]int{6, 4}, [2]int{8, 9}, [2]int{10, 7}, [2]int{12, 6}, [2]int{14, 4}),
					Chords: synthAIMelody([2]int{0, 5}, [2]int{8, 6}),
				},
			},
		}, true
	case "techno":
		return synthAISpec{
			Style: "techno", BPM: synthAIInt(128), Key: "A", Scale: "Phrygian", Swing: synthAIFloat(0),
			Steps: synthAIInt(16), Chain: synthAIInt(2), Kit: "Punchy", Bass: "Acid", Lead: "Chip", Chords: "Stab",
			Patterns: []synthAIPattern{
				{
					Kick:   synthAIDrums([]int{0, 4, 8, 12}, 0, 4, 8, 12),
					Hat:    synthAIDrums([]int{2, 6, 10, 14}, 2, 6, 10, 14),
					Clap:   synthAIDrums([]int{4, 12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{3, 0}, [2]int{6, 4}, [2]int{10, 0}, [2]int{12, 2}, [2]int{14, 4}),
					Lead:   synthAIMelody([2]int{0, 7}, [2]int{6, 4}, [2]int{8, 7}, [2]int{14, 2}),
					Chords: synthAIMelody([2]int{2, 0}, [2]int{10, 5}),
				},
				{
					Kick:   synthAIDrums([]int{0, 4, 8, 12}, 0, 4, 8, 12),
					Hat:    synthAIDrums([]int{2, 3, 6, 7, 10, 11, 14, 15}, 2, 6, 10, 14),
					Clap:   synthAIDrums([]int{4, 12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{2, 4}, [2]int{4, 0}, [2]int{6, 4}, [2]int{8, 0}, [2]int{10, 6}, [2]int{12, 4}, [2]int{14, 0}),
					Lead:   synthAIMelody([2]int{0, 4}, [2]int{2, 7}, [2]int{8, 5}, [2]int{10, 7}),
					Chords: synthAIMelody([2]int{0, 0}, [2]int{6, 5}, [2]int{12, 4}),
				},
			},
		}, true
	case "hiphop":
		return synthAISpec{
			Style: "hiphop", BPM: synthAIInt(90), Key: "C", Scale: "Minor", Swing: synthAIFloat(0.24),
			Steps: synthAIInt(16), Chain: synthAIInt(2), Kit: "808", Bass: "Sub", Lead: "Bell", Chords: "Keys",
			Patterns: []synthAIPattern{
				{
					Kick:   synthAIDrums([]int{0, 3, 7, 10}, 0, 10),
					Snare:  synthAIDrums([]int{4, 12}, 12),
					Hat:    synthAIDrums([]int{0, 2, 4, 6, 8, 10, 12, 14}, 2, 10),
					Clap:   synthAIDrums([]int{12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{3, 0}, [2]int{7, 4}, [2]int{10, 0}, [2]int{12, 5}, [2]int{14, 4}),
					Lead:   synthAIMelody([2]int{2, 5}, [2]int{6, 4}, [2]int{11, 7}, [2]int{13, 5}),
					Chords: synthAIMelody([2]int{0, 0}, [2]int{8, 5}),
				},
				{
					Kick:   synthAIDrums([]int{0, 3, 6, 10}, 0, 10),
					Snare:  synthAIDrums([]int{4, 12}, 12),
					Hat:    synthAIDrums([]int{0, 2, 4, 6, 8, 10, 12, 14}, 4, 12, 14),
					Clap:   synthAIDrums([]int{12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{2, 0}, [2]int{6, 2}, [2]int{10, 4}, [2]int{12, 0}, [2]int{14, 4}),
					Lead:   synthAIMelody([2]int{0, 7}, [2]int{4, 5}, [2]int{8, 4}, [2]int{12, 2}),
					Chords: synthAIMelody([2]int{0, 5}, [2]int{8, 6}),
				},
			},
		}, true
	case "ambient":
		return synthAISpec{
			Style: "ambient", BPM: synthAIInt(72), Key: "D", Scale: "Major", Swing: synthAIFloat(0),
			Steps: synthAIInt(16), Chain: synthAIInt(2), Kit: "Lo-fi", Bass: "Sub", Lead: "Bell", Chords: "Pad",
			Patterns: []synthAIPattern{
				{
					Kick:   synthAIDrums([]int{0}),
					Hat:    synthAIDrums([]int{4, 12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{8, 4}),
					Lead:   synthAIMelody([2]int{2, 7}, [2]int{6, 9}, [2]int{10, 7}, [2]int{14, 4}),
					Chords: synthAIMelody([2]int{0, 0}, [2]int{8, 4}),
				},
				{
					Hat:    synthAIDrums([]int{8}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{8, 5}),
					Lead:   synthAIMelody([2]int{0, 4}, [2]int{4, 7}, [2]int{8, 9}, [2]int{12, 7}),
					Chords: synthAIMelody([2]int{0, 5}, [2]int{8, 3}),
				},
			},
		}, true
	case "house":
		return synthAISpec{
			Style: "house", BPM: synthAIInt(122), Key: "A", Scale: "Minor", Swing: synthAIFloat(0.08),
			Steps: synthAIInt(16), Chain: synthAIInt(2), Kit: "Punchy", Bass: "Pluck", Lead: "Square lead", Chords: "Stab",
			Patterns: []synthAIPattern{
				{
					Kick:   synthAIDrums([]int{0, 4, 8, 12}, 0, 4, 8, 12),
					Hat:    synthAIDrums([]int{2, 6, 10, 14}, 2, 6, 10, 14),
					Clap:   synthAIDrums([]int{4, 12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{2, 4}, [2]int{4, 0}, [2]int{6, 4}, [2]int{8, 0}, [2]int{10, 4}, [2]int{12, 0}, [2]int{14, 5}),
					Lead:   synthAIMelody([2]int{0, 7}, [2]int{4, 4}, [2]int{8, 7}, [2]int{12, 5}),
					Chords: synthAIMelody([2]int{2, 0}, [2]int{6, 5}, [2]int{10, 0}, [2]int{14, 4}),
				},
				{
					Kick:   synthAIDrums([]int{0, 4, 8, 12}, 0, 4, 8, 12),
					Hat:    synthAIDrums([]int{2, 6, 10, 14}, 2, 6, 10, 14),
					Clap:   synthAIDrums([]int{4, 12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{2, 4}, [2]int{4, 0}, [2]int{6, 5}, [2]int{8, 0}, [2]int{10, 4}, [2]int{12, 0}, [2]int{14, 2}),
					Lead:   synthAIMelody([2]int{0, 4}, [2]int{2, 7}, [2]int{8, 5}, [2]int{10, 7}, [2]int{14, 4}),
					Chords: synthAIMelody([2]int{2, 5}, [2]int{6, 0}, [2]int{10, 6}, [2]int{14, 5}),
				},
			},
		}, true
	case "trap":
		return synthAISpec{
			Style: "trap", BPM: synthAIInt(140), Key: "F", Scale: "Minor", Swing: synthAIFloat(0.05),
			Steps: synthAIInt(16), Chain: synthAIInt(2), Kit: "808", Bass: "Sub", Lead: "Bell", Chords: "Pad",
			Patterns: []synthAIPattern{
				{
					Kick:   synthAIDrums([]int{0, 6, 10}, 0, 10),
					Snare:  synthAIDrums([]int{8}, 8),
					Hat:    synthAIDrums([]int{0, 1, 2, 3, 4, 6, 7, 8, 10, 11, 12, 14, 15}, 3, 11),
					Clap:   synthAIDrums([]int{8}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{6, 0}, [2]int{10, 4}, [2]int{12, 5}),
					Lead:   synthAIMelody([2]int{0, 7}, [2]int{4, 5}, [2]int{8, 4}, [2]int{12, 2}),
					Chords: synthAIMelody([2]int{0, 0}, [2]int{8, 5}),
				},
				{
					Kick:   synthAIDrums([]int{0, 3, 7, 11}, 0, 11),
					Snare:  synthAIDrums([]int{8}, 8),
					Hat:    synthAIDrums([]int{0, 2, 3, 4, 6, 8, 10, 11, 12, 13, 14, 15}, 4, 12),
					Clap:   synthAIDrums([]int{8}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{3, 2}, [2]int{7, 4}, [2]int{11, 0}, [2]int{14, 4}),
					Lead:   synthAIMelody([2]int{0, 4}, [2]int{4, 7}, [2]int{8, 9}, [2]int{12, 7}),
					Chords: synthAIMelody([2]int{0, 5}, [2]int{8, 6}),
				},
			},
		}, true
	case "dnb":
		return synthAISpec{
			Style: "dnb", BPM: synthAIInt(174), Key: "E", Scale: "Minor", Swing: synthAIFloat(0.04),
			Steps: synthAIInt(16), Chain: synthAIInt(2), Kit: "Punchy", Bass: "Reese", Lead: "Saw lead", Chords: "Pad",
			Patterns: []synthAIPattern{
				{
					Kick:   synthAIDrums([]int{0, 10}, 0, 10),
					Snare:  synthAIDrums([]int{4, 12}, 12),
					Hat:    synthAIDrums([]int{0, 2, 4, 6, 8, 10, 12, 14}, 2, 6, 10),
					Clap:   synthAIDrums([]int{12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{3, 0}, [2]int{6, 4}, [2]int{8, 0}, [2]int{11, 4}, [2]int{14, 5}),
					Lead:   synthAIMelody([2]int{0, 7}, [2]int{2, 4}, [2]int{4, 5}, [2]int{6, 7}, [2]int{8, 9}, [2]int{10, 7}, [2]int{12, 4}, [2]int{14, 2}),
					Chords: synthAIMelody([2]int{0, 0}, [2]int{8, 5}),
				},
				{
					Kick:   synthAIDrums([]int{0, 7, 10}, 0, 10),
					Snare:  synthAIDrums([]int{4, 12}, 12),
					Hat:    synthAIDrums([]int{0, 2, 3, 4, 6, 8, 10, 11, 12, 14, 15}, 2, 6, 10, 14),
					Clap:   synthAIDrums([]int{12}),
					Bass:   synthAIMelody([2]int{0, 0}, [2]int{2, 0}, [2]int{4, 4}, [2]int{7, 0}, [2]int{10, 5}, [2]int{12, 0}, [2]int{14, 4}),
					Lead:   synthAIMelody([2]int{0, 4}, [2]int{2, 7}, [2]int{6, 9}, [2]int{10, 7}, [2]int{12, 5}, [2]int{14, 4}),
					Chords: synthAIMelody([2]int{0, 5}, [2]int{8, 6}),
				},
			},
		}, true
	}
	return synthAISpec{}, false
}

// synthAIKitIndex finds a drum kit by name.
func synthAIKitIndex(name string) int {
	for i := range synthDrumKits {
		if synthAINameMatch(synthDrumKits[i].name, name) {
			return i
		}
	}
	return -1
}

// synthAITonePresetIndex finds a melodic preset for inst by name.
func synthAITonePresetIndex(inst int, name string) int {
	if inst < synthInstBass || inst >= synthInsts {
		return -1
	}
	for i := range synthPresets[inst] {
		if synthAINameMatch(synthPresets[inst][i].name, name) {
			return i
		}
	}
	return -1
}

// synthAIFillNotes writes one lane's notes into a pattern.
func synthAIFillNotes(dst *[synthMaxSteps]synthStep, notes synthAINotes, steps int, drum bool) {
	for _, n := range notes {
		if n.Step < 0 || n.Step >= steps || n.Step >= synthMaxSteps {
			continue
		}
		note := synthClampInt(n.Note, synthMinDegree, synthMaxDegree)
		if drum {
			note = 0
		}
		dst[n.Step] = synthStep{On: true, Note: note, Accent: n.Accent, Ratchet: drum && n.Ratchet}
	}
}

// synthAIApplySpec writes a spec into the project. It returns a short summary
// of what changed. Pure enough to test without SDL.
func synthAIApplySpec(p *synthProject, spec synthAISpec) string {
	if p == nil {
		return ""
	}
	styleKey := synthAIStyleKey(spec.Style)
	base, hasBase := synthAITemplateByKey(styleKey)
	if hasBase {
		if spec.BPM == nil {
			spec.BPM = base.BPM
		}
		if spec.Key == "" {
			spec.Key = base.Key
		}
		if spec.Scale == "" {
			spec.Scale = base.Scale
		}
		if spec.Swing == nil {
			spec.Swing = base.Swing
		}
		if spec.Steps == nil {
			spec.Steps = base.Steps
		}
		if spec.Chain == nil {
			spec.Chain = base.Chain
		}
		if spec.Kit == "" {
			spec.Kit = base.Kit
		}
		if spec.Bass == "" {
			spec.Bass = base.Bass
		}
		if spec.Lead == "" {
			spec.Lead = base.Lead
		}
		if spec.Chords == "" {
			spec.Chords = base.Chords
		}
		if len(spec.Patterns) == 0 {
			spec.Patterns = base.Patterns
		}
	}

	changes := make([]string, 0, 4)
	if spec.BPM != nil {
		p.BPM = synthClampInt(*spec.BPM, synthMinBPM, synthMaxBPM)
		changes = append(changes, strconv.Itoa(p.BPM)+" BPM")
	}
	if idx, ok := synthAIKeyIndex(spec.Key); ok {
		p.Key = idx
		changes = append(changes, synthKeyNames[p.Key])
	}
	if idx, ok := synthAIScaleIndex(spec.Scale); ok {
		p.Scale = idx
		changes = append(changes, synthScales[p.Scale].name)
	}
	if spec.Swing != nil {
		p.Swing = math.Min(synthClamp01(*spec.Swing), 0.5)
	}
	if spec.Steps != nil {
		p.Steps = synthClampInt(*spec.Steps, 4, synthMaxSteps)
	}
	if spec.Chain != nil {
		p.Chain = synthClampInt(*spec.Chain, 1, synthPatterns)
	}
	if idx := synthAIKitIndex(spec.Kit); idx >= 0 {
		synthApplyPreset(p, synthInstDrums, idx)
	}
	if idx := synthAITonePresetIndex(synthInstBass, spec.Bass); idx >= 0 {
		synthApplyPreset(p, synthInstBass, idx)
	}
	if idx := synthAITonePresetIndex(synthInstLead, spec.Lead); idx >= 0 {
		synthApplyPreset(p, synthInstLead, idx)
	}
	if idx := synthAITonePresetIndex(synthInstChords, spec.Chords); idx >= 0 {
		synthApplyPreset(p, synthInstChords, idx)
	}

	patternsApplied := hasBase || len(spec.Patterns) > 0
	if patternsApplied {
		p.Patterns = [synthPatterns]synthPattern{}
		p.Current = 0
		p.Mute = [synthLanes]bool{}
		steps := synthClampInt(p.Steps, 4, synthMaxSteps)
		limit := len(spec.Patterns)
		if limit > synthPatterns {
			limit = synthPatterns
		}
		for pi := 0; pi < limit; pi++ {
			src := spec.Patterns[pi]
			pat := &p.Patterns[pi]
			synthAIFillNotes(&pat.Lanes[synthLaneKick], src.Kick, steps, true)
			synthAIFillNotes(&pat.Lanes[synthLaneSnare], src.Snare, steps, true)
			synthAIFillNotes(&pat.Lanes[synthLaneHat], src.Hat, steps, true)
			synthAIFillNotes(&pat.Lanes[synthLaneClap], src.Clap, steps, true)
			synthAIFillNotes(&pat.Lanes[synthLaneBass], src.Bass, steps, false)
			synthAIFillNotes(&pat.Lanes[synthLaneLead], src.Lead, steps, false)
			synthAIFillNotes(&pat.Lanes[synthLaneChord], src.Chords, steps, false)
		}
	}
	p.sanitize()
	if patternsApplied {
		label := synthAIStyleLabel(styleKey)
		if label == "" {
			label = "new"
		}
		return fmt.Sprintf("Made a %s track at %d BPM in %s %s.", label, p.BPM,
			synthKeyNames[p.Key], synthScales[p.Scale].name)
	}
	if len(changes) == 0 {
		return "Nothing changed."
	}
	return "Updated the song: " + strings.Join(changes, " · ") + "."
}
