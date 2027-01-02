package main

// voiceorb.go — the voice assistant's orb.
//
// Press Menu — the TrimUI button of a Smart Pro or a Brick — or F4 on a
// keyboard, anywhere in JukaHub, and a glowing orb rises in the bottom-right
// corner and says "Listening…". Say a command ("open YouTube", "volume 50",
// "take a screenshot") or ask a question. The orb stops listening by itself
// about a second after you stop talking; hold the button instead and it
// listens until you let go. Whisper turns the clip into words, and the same
// parser and executor as the Voice command page (voicecmd_intent.go,
// voicecmd_exec.go) run it: the orb says what it did ("Volume 50%"), counts
// down a moment before it opens something (B stops a misheard command), lists
// the matches when a name could mean several things, and hands a question that
// is no command to Juka, the Groq model the Chat tab talks to, whose answer
// streams into the bubble.
//
// It is an overlay, not a screen: it floats over whatever is up, owns the
// controls only while it listens, thinks, counts down or offers a choice, and
// an answer lingers without taking them — any button puts it away and does its
// own job. With the on-screen keyboard up the same button is voice typing
// (vkvoice.go), and on the Voice command page it is that page's microphone.
// Where a modal panel, the first-run tour or a game has the screen, Menu does
// what it did before (Back), and Settings → Controls → "Menu button: voice"
// gives it back for good.
//
// Menu is read the way the TrimUI's own launchers read it: a tap acts when the
// button comes up, a hold opens the orb after orbHoldMs, and a press that
// another button, including a volume key, joins is
// no voice press at all (the quit chord still counts Menu as Select).
//
// The microphone is voicemic.go's, the music and a playing video are paused
// while the orb listens (the speaker is next to the microphone) and resume as
// soon as the clip ends, and neither the audio nor the words are kept.
//
// Offline English is decoded while the user talks (stt_stream.go): the clip's
// chunks go to the warm recognizer as they are read, its partial words show in
// the bubble, and its own end-of-sentence call lets the clip end a little
// sooner (orbEndQuietFastMs). "Hey Juka" (wakeword.go) opens the orb like a
// tap of Menu, handing over its open microphone and the words said after the
// name (voiceOrbWake).
//
// Main thread only, apart from the two request goroutines, which hand their
// results back through tbxPost (and Juka's streaming text through orbAIText).

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// orbPhase is what the orb is doing.
type orbPhase int

const (
	orbHidden    orbPhase = iota
	orbListening          // the microphone is open
	orbThinking           // Whisper (or Juka) is working
	orbConfirm            // "Opening …": the pause before a command runs
	orbChoices            // "Which one did you mean?"
	orbAnswer             // a sentence, lingering; maybe a fix one press away
)

// orbOffer is what A does on an answer.
type orbOffer int

const (
	orbOfferNone          orbOffer = iota
	orbOfferGroqKey                // Settings → General, where the Groq key goes
	orbOfferOfflineSpeech          // one-time offline recognizer install
	orbOfferOfflineAI              // optional on-device text model
	orbOfferPhone                  // the Voice command page's phone QR code
	orbOfferSearch                 // the Home search sheet with the words typed in
	orbOfferFreeMemory             // close apps, then ask voiceOrb.words again (closeall.go)
	orbOfferDoIt                   // run the change the offline answer proposed (orbAIPlan)
)

// orbAIPlan is a change an offline answer asked for: it runs only when the
// user presses A on the answer, and only for the answer it came with
// (voicesettings_ai.go voiceOrbSettingsReply).
var orbAIPlan struct {
	gen  int
	desc string
	run  func(*Config)
}

// orbSource is where a press of the voice button came from.
type orbSource int

const (
	orbFromPad orbSource = iota
	orbFromKey
	orbFromClick
)

// orbMenuRoute is what a Menu press will do when it is read.
type orbMenuRoute int

const (
	orbRouteOrb      orbMenuRoute = iota
	orbRouteKeyboard              // voice typing into the open keyboard's field
	orbRoutePage                  // the Voice command page's own microphone
	orbRouteBack                  // Back, sent on a tap: a hold is a screenshot (menushot.go)
)

// orbVolumeKeys counts the hardware volume-key presses volumebuttons.go reads
// off the kernel's input devices (on its own goroutine; SDL never sees those
// keys). One that lands while Menu is down makes a chord, not a voice press.
var orbVolumeKeys atomic.Int64

// voiceOrbNoteVolumeKey is volumebuttons.go's word that a volume key went
// down. Any goroutine.
func voiceOrbNoteVolumeKey() { orbVolumeKeys.Add(1) }

const (
	// orbRadius is the sphere's radius on a 720-line canvas.
	orbRadius = 40
	// orbMargin keeps the orb off the screen's edge and the footer.
	orbMargin = 22
	// orbPad is the bubble's inner margin and orbBubbleRadius its corners.
	orbPad          = int32(14)
	orbBubbleRadius = int32(16)
	orbBubbleMaxW   = int32(620)
	// orbAppearMs and orbFadeMs time the pop-in and the fade-out.
	orbAppearMs = 260
	orbFadeMs   = 220
	// orbHoldMs is how long a press of the voice button must last to be
	// push-to-talk: the clip then ends when the button comes up.
	orbHoldMs = 450
	// orbAnswerMinMs, orbAnswerMaxMs and orbAIAnswerMaxMs bound how long an
	// answer stays; orbOfferMinMs is the least an answer with a fix stays.
	orbAnswerMinMs   = 2600
	orbAnswerMaxMs   = 12000
	orbAIAnswerMaxMs = 22000
	orbOfferMinMs    = 6500
	// orbMaxChoiceRows is how many matches the bubble lists.
	orbMaxChoiceRows = 4
	// orbChunkBytes is one read from the microphone (128 ms).
	orbChunkBytes = 4096
	// orbSilencePeak is the loudest level (RMS) a clip may reach and still be
	// silence, never sent (Whisper invents sentences for silence). Lower than
	// voice typing's: a handheld's microphone gain is unknown, and a quiet
	// clip that is sent costs one "didn't catch that".
	orbSilencePeak = 0.006
	// orbEndQuietMs is the pause after speech that ends a clip. Shorter than
	// the Voice command page's voiceEndQuietMs: the orb is for quick
	// back-and-forth, and every millisecond here is waited before Juka can
	// even start on the answer. A held button still keeps a clip open.
	orbEndQuietMs = 600
	// orbEndQuietFastMs is the pause that ends a clip once the streaming
	// recognizer has also heard the sentence end (Vosk's endpoint: about half
	// a second of trailing silence after a word, stt_stream.go).
	orbEndQuietFastMs = 350
)

// voiceOrbMenuKey is the Custom setting behind Settings → Controls → "Menu
// button: voice" (on unless it is false).
const voiceOrbMenuKey = "voiceMenuButton"

// orbJukaVoicePrompt is added to Juka's system prompt for a spoken question.
const orbJukaVoicePrompt = "This question was spoken to the handheld's voice assistant and the answer is shown " +
	"in a small bubble: answer in one or two short sentences of plain text, with no lists and no markdown."

const orbJukaUnmatchedPrompt = "JukaHub could not carry out this spoken command. Do not claim that it was done. " +
	"Say that it was not done, then give a brief useful suggestion."

// orbJukaUnmatchedSettingsPrompt follows it when the settings list was sent
// (voicesettings_ai.go): a listed setting can still do what was asked.
const orbJukaUnmatchedSettingsPrompt = "Exception: if a listed setting does what was asked, change it with a " +
	"[[set ...]] line and say that it is done."

// voiceOrb is the orb. Main thread only.
var voiceOrb struct {
	phase   orbPhase
	shownAt uint64 // the pop-in began
	phaseAt uint64 // this phase began
	hideAt  uint64 // an answer starts to fade (0: it stays)
	fadeAt  uint64 // a fade-out began (0: none)

	// Capture, and the music and video paused while it runs.
	mic        *micStream
	buf        []byte
	chunk      []byte
	started    uint64
	level      float64
	shownLevel float64
	peak       float64
	vad        orbVAD
	hushMusic  bool
	hushVideo  bool
	// stream decodes the clip offline while it is recorded (stt_stream.go;
	// nil when Groq goes first or the package cannot stream). skipUntil ends
	// the start chime's stretch, which is not kept (0: nothing skipped, after
	// "Hey Juka" handed over words already said).
	stream    *sttStream
	skipUntil uint64
	clipEnded time.Time // for measuring recognition latency on the handheld

	// The press of the voice button that opened the listen, for push-to-talk.
	pressAt  uint64
	pressSrc orbSource
	held     bool
	// menuTaken and keyTaken: the orb took a Menu or F4 press, so it takes the
	// release too; mouseTaken is the same for a click.
	menuTaken  bool
	keyTaken   bool
	mouseTaken bool

	// A Menu press waiting to be read the way the TrimUI's own launchers read
	// it (voiceOrbMenuDown): a tap acts when it comes up, a hold opens the orb
	// to talk while held, and a press another button joins is no voice press.
	menuDown     bool
	menuDownAt   uint64
	menuRoute    orbMenuRoute
	menuCombo    bool
	menuHeldOpen bool
	menuShot     bool // the hold armed a screenshot, taken on the release (menushot.go)
	menuVolume   int64

	// What was heard and what the orb says.
	heard string
	title string
	sub   string
	tone  tbxTone
	offer orbOffer
	words string // what a search offer searches for
	// groqNudge: this wait has no Groq key behind it, so the bubble offers
	// "Speed up by providing a Groq key" with a button to Settings.
	groqNudge bool
	// typeFocus: "Type instead", under "Add Groq key", has the focus
	// (voiceOrbTypeShown); each phase starts on the key.
	typeFocus bool

	// The command waiting out the confirm pause, and the choices.
	act       func(*Config)
	confirmAt uint64
	choices   []voiceMatch
	cursor    int

	// The request in flight: gen invalidates late answers, ai marks Juka's,
	// live speaks Juka's answer while it streams in (tts_live.go).
	gen    int
	cancel context.CancelFunc
	ai     bool
	live   *ttsLive

	// Hit areas from the last frame.
	orbRect    sdl.Rect
	bubbleRect sdl.Rect
	rowRects   [orbMaxChoiceRows]sdl.Rect
	offerRect  sdl.Rect
	typeRect   sdl.Rect

	// Wrapped text, kept while the text and the width stay the same.
	wrapTitle, wrapSub, wrapNudge orbWrap
}

// orbGroqNudgeText is the line over the "Add Groq key" button while the orb
// thinks without a key: Groq is much faster (and better) than the offline
// recognizer and the on-device model.
const orbGroqNudgeText = "Speed up by providing a Groq key"

// voiceOrbGroqNudgeShown reports whether the thinking bubble shows the Groq
// nudge and its button: no key, the orb thinking, not over a paused game
// (there A is the voice button and the bubble stays the game's).
func voiceOrbGroqNudgeShown() bool {
	return voiceOrb.groqNudge && voiceOrb.phase == orbThinking && voiceOrbActive() && !gameAssistOverlayActive()
}

// voiceOrbRunGroqNudge is the nudge's button: drop the wait and open
// Settings → General's Groq key sheet.
func voiceOrbRunGroqNudge(config *Config) {
	voiceOrbHideNow()
	if config == nil {
		config = appConfig
	}
	PlayActivateSound()
	vkVoiceOpenKeySettings(config)
}

// orbTypeLabel is the button under "Add Groq key" that asks for the request on
// the keyboard instead.
const orbTypeLabel = "Type instead"

// voiceOrbTypeOffered reports whether the bubble shows "Type instead" under
// its "Add Groq key" button: while it turns speech into words without a key
// (the nudge, not yet Juka writing an answer: typing skips the recognizer,
// not the answer), and on an answer whose fix is the key. Not over a paused
// game (the nudge is not there either). The layout asks this, so the button
// stays while the bubble fades out; input asks voiceOrbTypeShown.
func voiceOrbTypeOffered() bool {
	if gameAssistOverlayActive() {
		return false
	}
	thinking := voiceOrb.groqNudge && voiceOrb.phase == orbThinking && !voiceOrb.ai
	return thinking || (voiceOrb.phase == orbAnswer && voiceOrb.offer == orbOfferGroqKey)
}

// voiceOrbTypeShown is voiceOrbTypeOffered on an orb that is up and not going:
// "Type instead" can be pressed.
func voiceOrbTypeShown() bool {
	return voiceOrbActive() && voiceOrbTypeOffered()
}

// voiceOrbFocusType moves the focus between "Add Groq key" (up) and "Type
// instead" (down). It reports whether the two buttons are there to move
// between.
func voiceOrbFocusType(d int) bool {
	if !voiceOrbTypeShown() || d == 0 {
		return false
	}
	if f := d > 0; f != voiceOrb.typeFocus {
		voiceOrb.typeFocus = f
		PlayNavSound()
	}
	return true
}

// voiceOrbRunType is "Type instead": the wait, or the answer, goes and the
// keyboard asks for the request (voiceOrbTyped).
func voiceOrbRunType() {
	voiceOrbHideNow()
	PlayActivateSound()
	tbxOpenPrompt("Ask Juka", "open YouTube · volume 50 · what time is it", "", voiceOrbTyped)
}

// voiceOrbTyped runs a typed request the way voiceOrbTranscribed runs a heard
// one: the orb comes back up with what it did, or with Juka's answer.
func voiceOrbTyped(text string) {
	text = voiceClip(text)
	if text == "" || appConfig == nil || voiceOrbBlockingCard() {
		return
	}
	voiceOrbStopCapture()
	voiceOrbCancelRequest()
	voiceOrb.heard, voiceOrb.words = "", ""
	voiceOrb.choices, voiceOrb.act = nil, nil
	voiceOrb.ai = false
	voiceOrbCommand(appConfig, text)
}

// orbAIText is Juka's answer as it streams in: the request goroutine writes
// it, the frame reads it.
var orbAIText struct {
	mu   sync.Mutex
	gen  int
	text string
}

// padEventRaw is the physical button of the controller event being handled,
// before applyButtonSwap folded GUIDE into BACK and swapped the face buttons
// (core.go records it): the orb's Menu is GUIDE, not BACK.
var padEventRaw uint8

// orbNow is SDL's clock in milliseconds, never 0: the orb keeps 0 for "not
// set" in its timestamps, and the clock reads 0 in its first millisecond.
func orbNow() uint64 {
	if now := sdl.GetTicks64(); now > 0 {
		return now
	}
	return 1
}

// voiceOrbActive reports whether the orb is up and not on its way out.
func voiceOrbActive() bool { return voiceOrb.phase != orbHidden && voiceOrb.fadeAt == 0 }

// voiceOrbModal reports whether the orb owns the controls: while it listens,
// thinks, counts down or offers a choice. An answer lingers without them.
func voiceOrbModal() bool {
	if !voiceOrbActive() {
		return false
	}
	switch voiceOrb.phase {
	case orbListening, orbThinking, orbConfirm, orbChoices:
		return true
	}
	return false
}

// ── Settings ─────────────────────────────────────────────────────────────

// voiceOrbGuideAvailable reports whether Settings → Controls can turn the
// pad's Guide/Menu button into the voice button on this platform. A handheld
// always has it; Windows has it as an opt-in because Game Bar may claim Guide
// first. Elsewhere the voice key is F4.
func voiceOrbGuideAvailable() bool { return voiceOrbGuideAvailableFor(P().IsHandheld(), IsWindows()) }

func voiceOrbGuideAvailableFor(handheld, windows bool) bool { return handheld || windows }

// voiceOrbMenuEnabled reports Settings → Controls → "Menu button: voice".
// It starts on for a handheld, where Menu has no other job, and off on
// Windows, where Guide belongs to Game Bar until the user chooses otherwise.
func voiceOrbMenuEnabled(config *Config) bool {
	defaultOn := P().IsHandheld()
	if config == nil {
		return defaultOn
	}
	return customBool(config.Variables.Custom, voiceOrbMenuKey, defaultOn)
}

func voiceOrbGuideLabel(handheld, windows bool) string {
	if windows && !handheld {
		return "Guide button: voice"
	}
	return "Menu button: voice"
}

// voiceOrbGuideDetail is the second line under the switch. On Windows it
// names the Game Bar caveat the task and the docs promise.
func voiceOrbGuideDetail(handheld, windows bool) string {
	if windows && !handheld {
		return "Guide opens the voice orb. Windows Game Bar may take Guide first; turn Guide off in Game Bar settings if it does."
	}
	return "Menu opens the voice orb (hold it to talk); off, Menu goes back like B"
}

// voiceOrbSettingsRows is the switch in Settings → Controls (stickcal.go), on
// a handheld and, as an opt-in, on Windows.
func voiceOrbSettingsRows() []setRow {
	return []setRow{{
		ID: voiceOrbMenuKey, Label: voiceOrbGuideLabel(P().IsHandheld(), IsWindows()), Kind: setKindToggle,
		Detail: func(c *Config) string {
			if IsWindows() && !P().IsHandheld() {
				return voiceOrbGuideDetail(false, true)
			}
			if menuShotEnabled(c) {
				return "A tap of Menu opens the voice orb; off, Menu goes back like B"
			}
			return voiceOrbGuideDetail(P().IsHandheld(), false)
		},
		Visible: func(*Config) bool { return voiceOrbGuideAvailable() },
		Get:     voiceOrbMenuEnabled,
		Set: func(c *Config, on bool) {
			if c == nil {
				return
			}
			if c.Variables.Custom == nil {
				c.Variables.Custom = map[string]interface{}{}
			}
			c.Variables.Custom[voiceOrbMenuKey] = on
			saveUserConfigDebounced(userConfigFromVariables(c))
			if on {
				setToast(voiceOrbGuideLabel(P().IsHandheld(), IsWindows()))
			} else {
				if IsWindows() && !P().IsHandheld() {
					setToast("Guide button: system")
				} else {
					setToast("Menu button: back")
				}
			}
		},
	}}
}

// voiceOrbLegendRow is the controller card's "every screen" row for voice:
// F4 on a keyboard, Menu on a handheld whose Menu is the voice button.
func voiceOrbLegendRow(keyboard bool) (FooterHint, bool) {
	if keyboard {
		return FooterHint{Button: "F4", Label: "Voice"}, true
	}
	if !voiceOrbGuideAvailable() || !voiceOrbMenuEnabled(appConfig) {
		return FooterHint{}, false
	}
	button := "Menu"
	if IsWindows() && !P().IsHandheld() {
		button = "Guide"
	}
	if menuShotEnabled(appConfig) {
		return FooterHint{Button: button, Label: "Voice (tap)"}, true
	}
	return FooterHint{Button: button, Label: "Voice (hold to talk)"}, true
}

// voiceOrbFooterHint names the existing push-to-talk key in the button bar.
// Groq powers transcription and Juka's answers; the shortcut itself remains
// Menu on the handheld and F4 on a keyboard.
func voiceOrbFooterHint(config *Config) (FooterHint, bool) {
	if P().IsHandheld() {
		if homeLayoutActive && quickMenuHomeButtonOn(config) {
			// Menu on Home is the Quick menu (quickmenu.go).
			return FooterHint{Button: "Menu", Label: "Quick menu"}, true
		}
		if !voiceOrbMenuEnabled(config) {
			return FooterHint{}, false
		}
		return FooterHint{Button: "Menu", Label: "Talk to Juka"}, true
	}
	return FooterHint{Button: "F4", Label: "Talk to Juka"}, true
}

// ── Input ────────────────────────────────────────────────────────────────

// voiceOrbController routes a pad button to the orb. It runs before the quit
// chord and every overlay (main.go): the Menu button (raw GUIDE) opens, stops
// and answers the orb, and while the orb owns the controls its buttons are
// the orb's. It reports whether the event was used.
func voiceOrbController(e *sdl.ControllerButtonEvent, raw uint8, config *Config) bool {
	if ambientIsScreenOff() {
		return false
	}
	if e == nil || ctrldiag.open {
		return false
	}
	down := e.Type == sdl.CONTROLLERBUTTONDOWN
	if raw == sdl.CONTROLLER_BUTTON_GUIDE {
		if !down {
			// The release goes where the press went, whatever has changed
			// since (a command may have opened the arcade meanwhile).
			return voiceOrbMenuUp(e, config)
		}
		voiceOrb.menuTaken, voiceOrb.menuDown = false, false
		if voiceOrbMenuOwnsGuide(config, e.Which) || menuShotOwnsGuide(config, e.Which) ||
			quickMenuOwnsGuide(config, e.Which) {
			return voiceOrbMenuDown(e, config)
		}
		// Not the voice button here (Back, or a pad's Guide on a PC): it falls
		// through like any other button, so an open orb still answers it.
	}
	// Another button joining a Menu press makes it a chord, never a voice
	// press; the button still does its own job.
	if down && voiceOrb.menuDown && !voiceOrb.menuHeldOpen {
		voiceOrb.menuCombo = true
	}
	// Releases always pass: a hold that began before the orb ends where it
	// began.
	if !down || !voiceOrbActive() {
		return false
	}
	if voiceOrbModal() {
		// Select + Start still quits from under the orb; the chord is fed here
		// because the press goes no further.
		if exitChordPressed(e) {
			requestAppExit()
			return true
		}
		// Accessibility's remap, swaps and one-handed chord, as the scene would
		// have had them: a chord modifier only arms the next press.
		// A queued repeat or a control profile's press is remapped already.
		if e.Which != padRepeatWhich && e.Which != inmapSynthWhich && a11yRemapEvent(e) {
			return true
		}
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_A:
			voiceOrbConfirmButton(config)
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			voiceOrbCancel()
			PlayBackSound()
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			voiceOrbMove(-1)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			voiceOrbMove(1)
		}
		return true
	}
	// An answer: A runs its fix, B puts it away; any other button puts it
	// away and does its own job.
	b := e.Button
	if e.Which != padRepeatWhich && e.Which != inmapSynthWhich {
		b, _ = a11yResolveButton(e.Button)
	}
	switch b {
	case sdl.CONTROLLER_BUTTON_A:
		if voiceOrbTypeShown() && voiceOrb.typeFocus {
			voiceOrbRunType()
			return true
		}
		if voiceOrb.offer != orbOfferNone {
			voiceOrbRunOffer(config)
			return true
		}
	case sdl.CONTROLLER_BUTTON_DPAD_UP, sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		// Between "Add Groq key" and "Type instead", when both are there.
		d := 1
		if b == sdl.CONTROLLER_BUTTON_DPAD_UP {
			d = -1
		}
		if voiceOrbFocusType(d) {
			return true
		}
	case sdl.CONTROLLER_BUTTON_B:
		voiceOrbDismiss()
		PlayBackSound()
		return true
	}
	voiceOrbDismiss()
	return false
}

// voiceOrbMenuOwnsGuide reports whether the Menu button means voice here: a
// handheld, the setting on, not a game JukaHub runs itself (the arcade,
// JukaLand and a browser game read their own buttons), and a pad whose
// mapping has a Select of its own — on one that reports Select as GUIDE,
// GUIDE stays Back.
func voiceOrbMenuOwnsGuide(config *Config, which sdl.JoystickID) bool {
	if !voiceOrbGuideAvailable() || !voiceOrbMenuEnabled(config) || brwGameActive() {
		return false
	}
	// On the JukaLinux desktop Menu is its Start key (jukalinux_input.go).
	if jlx.active {
		return false
	}
	switch tbxCurrentScene(config) {
	case "Games", "JukaLand":
		return false
	}
	return voiceOrbPadHasMenu(which)
}

// voiceOrbPadHasMenu reports whether the pad that sent the press maps both a
// Select (back) and a Menu (guide) button. A press with no pad behind it (a
// queued repeat, a control profile) asks the main pad.
func voiceOrbPadHasMenu(which sdl.JoystickID) bool {
	pad := sdl.GameControllerFromInstanceID(which)
	if pad == nil {
		pad = gameController
	}
	if pad == nil {
		return true
	}
	return orbMappingHasMenu(pad.Mapping())
}

// orbMappingHasMenu reads an SDL controller mapping string. An empty one (no
// mapping known) counts as yes: the TrimUI pads all have both. Pure.
func orbMappingHasMenu(mapping string) bool {
	m := strings.ToLower(mapping)
	if strings.TrimSpace(m) == "" {
		return true
	}
	return strings.Contains(m, ",back:") && strings.Contains(m, ",guide:")
}

// voiceOrbRouteFor is what the voice button means right now, and whether it
// means anything: voice typing while the keyboard is up (when its field takes
// voice), the Voice command page's own microphone on that page (when nothing
// covers it), the orb everywhere else it can come up (voiceOrbBlocked). With
// the orb already up it is always the orb.
func voiceOrbRouteFor(config *Config) (orbMenuRoute, bool) {
	switch {
	case voiceOrbActive():
		return orbRouteOrb, true
	case voiceOrbBlockingCard(), ambientIsActive():
		return orbRouteOrb, false
	case virtualKeyboardActive:
		return orbRouteKeyboard, vkToolEnabled(vkToolMic)
	case voiceOnPage(config):
		return orbRoutePage, !voiceCovered()
	}
	return orbRouteOrb, voiceOrbBlocked(config) == ""
}

// voiceOrbMenuDown is the Menu button going down. While the orb owns the
// controls it answers at once (send the clip, go now, listen again). Any other
// time the press is held back and read the way the TrimUI's own launchers read
// Menu — when it comes up, so that a chord can still form (voiceOrbMenuUp,
// voiceOrbMenuTick) — and the quit chord sees it as Select meanwhile. false:
// Menu does what it did before (Back).
func voiceOrbMenuDown(e *sdl.ControllerButtonEvent, config *Config) bool {
	if voiceOrbModal() {
		voiceOrbPress(config, orbFromPad)
		voiceOrb.menuTaken = true
		return true
	}
	route, ok := orbRouteBack, false
	if voiceOrbMenuOwnsGuide(config, e.Which) {
		route, ok = voiceOrbRouteFor(config)
	}
	if !ok {
		// Menu is Back here (voice off, or something the orb cannot open
		// over). With Hold Menu: screenshot on, the Back waits for the
		// release, so a hold can be a screenshot instead (menushot.go). So
		// does "Menu button on Home: Quick menu" there (quickmenu.go).
		if !menuShotOwnsGuide(config, e.Which) && !quickMenuOwnsGuide(config, e.Which) {
			return false
		}
		route = orbRouteBack
	}
	voiceOrb.menuDown, voiceOrb.menuDownAt, voiceOrb.menuRoute = true, orbNow(), route
	voiceOrb.menuCombo, voiceOrb.menuHeldOpen, voiceOrb.menuShot = false, false, false
	voiceOrb.menuVolume = orbVolumeKeys.Load()
	if exitChordPressed(e) {
		voiceOrb.menuDown = false
		requestAppExit()
	}
	return true
}

// voiceOrbMenuUp is the Menu button coming up: the end of a push-to-talk hold,
// or a tap, read now — voice typing, the page's microphone or the orb. A chord
// does nothing. It reports whether the release was the voice button's.
func voiceOrbMenuUp(e *sdl.ControllerButtonEvent, config *Config) bool {
	switch {
	case voiceOrb.menuTaken:
		voiceOrb.menuTaken = false
		voiceOrbRelease(config, orbFromPad)
		return true
	case !voiceOrb.menuDown:
		return false
	}
	voiceOrb.menuDown = false
	_ = exitChordPressed(e)
	if orbVolumeKeys.Load() != voiceOrb.menuVolume {
		voiceOrbMenuChord()
	}
	switch {
	case voiceOrb.menuCombo:
		// A chord: nothing more.
	case voiceOrb.menuShot:
		// A hold: the screenshot (menushot.go).
		menuShotTake()
	case !voiceOrb.menuHeldOpen && quickMenuFromMenuTap(config):
		// A tap with "Menu button on Home: Quick menu": it opened or closed
		// the Quick menu (quickmenu.go).
	case voiceOrb.menuRoute == orbRouteBack:
		// A tap where Menu means Back: Back now (menushot.go).
		menuShotSendBack()
	case voiceOrb.menuHeldOpen:
		if voiceOrb.phase == orbListening && orbNow()-voiceOrb.started < voiceChimeMs+vkVoiceMinMs {
			// Let go before there was a clip to send: it listens on like a tap.
			voiceOrb.held = false
		} else {
			voiceOrbRelease(config, orbFromPad)
		}
	case voiceOrb.menuRoute == orbRouteKeyboard:
		if virtualKeyboardActive && vkToolEnabled(vkToolMic) {
			vkVoiceToggle(config)
		}
	case voiceOrb.menuRoute == orbRoutePage:
		if voiceOnPage(config) && !voiceCovered() {
			voiceToggle(config)
		}
	default:
		// A tap: the orb opens and listens until the speaker stops.
		if voiceOrbPress(config, orbFromPad) {
			voiceOrb.held = false
		}
	}
	return true
}

// voiceOrbMenuTick follows a Menu press that is still down, once a frame: a
// volume key pressed meanwhile makes it a chord, and a hold
// of orbHoldMs on the orb's route opens the orb to talk while it is held.
func voiceOrbMenuTick(config *Config) {
	if !voiceOrb.menuDown {
		return
	}
	if alarmFiringActive() || gameScreenSuspended() || updateScreenShowing() {
		// The alarm, a game or an update screen takes the pad, and with it
		// Menu's release.
		voiceOrbForgetMenu()
		return
	}
	if orbVolumeKeys.Load() != voiceOrb.menuVolume {
		voiceOrbMenuChord()
		return
	}
	if voiceOrb.menuCombo || voiceOrb.menuHeldOpen || voiceOrb.menuShot {
		return
	}
	// Hold Menu: screenshot (menushot.go) takes the hold wherever Menu is
	// read, before push-to-talk could: with it on, a tap opens the orb and a
	// hold saves the screen. The hold arms it (a tick of the motor says it
	// may be let go); the release takes it, unless a volume key or another
	// button joined first, including a volume key after a long hold.
	if menuShotEnabled(config) {
		if orbNow()-voiceOrb.menuDownAt >= menuShotHoldMs {
			voiceOrb.menuShot = true
			playHaptic(hapticTogglePulse)
		}
		return
	}
	if voiceOrb.menuRoute != orbRouteOrb || orbNow()-voiceOrb.menuDownAt < orbHoldMs {
		return
	}
	voiceOrb.menuHeldOpen = true
	if !voiceOrbPress(config, orbFromPad) {
		voiceOrb.menuCombo = true
		return
	}
	// The hold counts from the press (orbHintLine says "let go to send").
	voiceOrb.pressAt = voiceOrb.menuDownAt
}

// voiceOrbForgetMenu drops a Menu press whose release will never arrive (the
// alarm or a game took the pad), and gives the quit chord its Select back.
func voiceOrbForgetMenu() {
	if voiceOrb.menuDown {
		exitChord.update(sdl.CONTROLLER_BUTTON_BACK, false, exitChordClock())
	}
	voiceOrb.menuDown, voiceOrb.menuTaken, voiceOrb.menuHeldOpen, voiceOrb.menuShot = false, false, false, false
}

// voiceOrbMenuChord marks the Menu press in progress as a chord. If a hold had
// already opened the orb to talk, the orb goes, quietly.
func voiceOrbMenuChord() {
	voiceOrb.menuCombo = true
	if voiceOrb.menuHeldOpen && voiceOrb.phase == orbListening && voiceOrbActive() {
		voiceOrb.buf = voiceOrb.buf[:0]
		voiceOrbHideNow()
	}
}

// voiceOrbF4 is the keyboard's voice key: Menu's routes, read at once (a
// keyboard has no physical Menu + volume chord). false when nothing can listen here.
func voiceOrbF4(config *Config) bool {
	route, ok := voiceOrbRouteFor(config)
	switch {
	case !ok:
		return false
	case route == orbRouteKeyboard:
		vkVoiceToggle(config)
		return true
	case route == orbRoutePage:
		voiceToggle(config)
		return true
	}
	return voiceOrbPress(config, orbFromKey)
}

// voiceOrbKey routes a key to the orb ahead of every panel (main.go): F4 is
// the voice key, and while the orb owns the controls Enter, Space, Esc and
// the arrows answer it. Keys a handheld's own buttons send (volume, power)
// pass.
func voiceOrbKey(e *sdl.KeyboardEvent, config *Config) bool {
	if ambientIsScreenOff() {
		return false
	}
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	sym := e.Keysym.Sym
	if sym == sdl.K_F4 && e.Keysym.Mod&(sdl.KMOD_ALT|sdl.KMOD_CTRL) == 0 {
		if e.Repeat != 0 {
			// A held F4 repeats: the first press already acted.
			return voiceOrb.keyTaken
		}
		voiceOrb.keyTaken = false
		if voiceOrbF4(config) {
			voiceOrb.keyTaken = true
			return true
		}
		return false
	}
	if !voiceOrbActive() || !hintTypingScancode(int(e.Keysym.Scancode)) {
		return false
	}
	if voiceOrbModal() {
		switch sym {
		case sdl.K_UP:
			voiceOrbMove(-1)
		case sdl.K_DOWN:
			voiceOrbMove(1)
		}
		if e.Repeat != 0 {
			return true
		}
		switch sym {
		case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
			voiceOrbConfirmButton(config)
		case sdl.K_ESCAPE, sdl.K_BACKSPACE:
			voiceOrbCancel()
			PlayBackSound()
		}
		return true
	}
	switch sym {
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		if voiceOrbTypeShown() && voiceOrb.typeFocus && e.Repeat == 0 {
			voiceOrbRunType()
			return true
		}
		if voiceOrb.offer != orbOfferNone && e.Repeat == 0 {
			voiceOrbRunOffer(config)
			return true
		}
	case sdl.K_UP:
		if voiceOrbFocusType(-1) {
			return true
		}
	case sdl.K_DOWN:
		if voiceOrbFocusType(1) {
			return true
		}
	case sdl.K_ESCAPE:
		voiceOrbDismiss()
		PlayBackSound()
		return true
	}
	voiceOrbDismiss()
	return false
}

// voiceOrbKeyUp is a key coming up: F4 after a long hold ends the clip.
func voiceOrbKeyUp(e *sdl.KeyboardEvent, config *Config) {
	if e == nil || e.Type != sdl.KEYUP || e.Keysym.Sym != sdl.K_F4 || !voiceOrb.keyTaken {
		return
	}
	voiceOrb.keyTaken = false
	voiceOrbRelease(config, orbFromKey)
}

// voiceOrbMouse takes a left click (the press, then its release): on the orb
// it is the voice button, on a choice or the fix it picks, and while the orb
// owns the controls a click elsewhere cancels it. An answer goes away at a
// click elsewhere, which then does its own job.
func voiceOrbMouse(down bool, mx, my int32, config *Config) bool {
	if ambientIsScreenOff() {
		return false
	}
	if !down {
		if voiceOrb.mouseTaken {
			voiceOrb.mouseTaken = false
			return true
		}
		return false
	}
	// A press starts afresh: a release lost elsewhere must not cost the next
	// click its release.
	voiceOrb.mouseTaken = false
	if !voiceOrbActive() {
		return false
	}
	voiceOrb.mouseTaken = true
	if voiceOrb.orbRect.W > 0 && pointInRect(mx, my, voiceOrb.orbRect) {
		voiceOrbPress(config, orbFromClick)
		return true
	}
	if voiceOrb.phase == orbChoices {
		for i := 0; i < len(voiceOrb.choices) && i < orbMaxChoiceRows; i++ {
			if r := voiceOrb.rowRects[i]; r.W > 0 && pointInRect(mx, my, r) {
				voiceOrb.cursor = i
				voiceOrbPick(config, i)
				return true
			}
		}
	}
	if voiceOrb.typeRect.W > 0 && pointInRect(mx, my, voiceOrb.typeRect) && voiceOrbTypeShown() {
		voiceOrbRunType()
		return true
	}
	if voiceOrb.offerRect.W > 0 && pointInRect(mx, my, voiceOrb.offerRect) {
		if voiceOrbGroqNudgeShown() {
			voiceOrbRunGroqNudge(config)
			return true
		}
		if voiceOrb.offer != orbOfferNone {
			voiceOrbRunOffer(config)
			return true
		}
	}
	if voiceOrb.bubbleRect.W > 0 && pointInRect(mx, my, voiceOrb.bubbleRect) {
		if voiceOrb.phase == orbConfirm {
			// A tap on "Opening …" goes now.
			voiceOrbRunPending(config)
		}
		return true
	}
	if voiceOrbModal() {
		voiceOrbCancel()
		PlayBackSound()
		return true
	}
	voiceOrb.mouseTaken = false
	voiceOrbDismiss()
	return false
}

// voiceOrbConfirmButton is A (Enter) while the orb owns the controls.
func voiceOrbConfirmButton(config *Config) {
	switch voiceOrb.phase {
	case orbListening:
		voiceOrbFinish(config)
	case orbThinking:
		if voiceOrbTypeShown() && voiceOrb.typeFocus {
			voiceOrbRunType()
		} else if voiceOrbGroqNudgeShown() {
			voiceOrbRunGroqNudge(config)
		}
	case orbConfirm:
		voiceOrbRunPending(config)
	case orbChoices:
		voiceOrbPick(config, voiceOrb.cursor)
	}
}

// voiceOrbMove walks the choices, or the nudge's two buttons while the orb
// thinks.
func voiceOrbMove(d int) {
	if voiceOrb.phase == orbThinking && voiceOrbFocusType(d) {
		return
	}
	n := len(voiceOrb.choices)
	if voiceOrb.phase != orbChoices || n == 0 {
		return
	}
	if n > orbMaxChoiceRows {
		n = orbMaxChoiceRows
	}
	c := voiceOrb.cursor + d
	if c < 0 {
		c = 0
	}
	if c >= n {
		c = n - 1
	}
	if c != voiceOrb.cursor {
		voiceOrb.cursor = c
		PlayNavSound()
	}
}

// ── Listening ────────────────────────────────────────────────────────────

// voiceOrbPress is a press of the voice button (Menu, F4, a click on the orb):
// it opens the orb and listens, stops a listen, or skips the confirm pause. It
// reports false when the orb cannot come up now (see voiceOrbCanOpen).
func voiceOrbPress(config *Config, src orbSource) bool {
	if voiceOrbActive() {
		switch voiceOrb.phase {
		case orbListening:
			voiceOrbFinish(config)
			return true
		case orbThinking:
			// B cancels; another press must not throw the clip away.
			return true
		case orbConfirm:
			voiceOrbRunPending(config)
			return true
		}
	}
	if !voiceOrbCanOpen(config) {
		return false
	}
	voiceOrb.held = src != orbFromClick
	voiceOrb.pressSrc = src
	voiceOrb.pressAt = orbNow()
	voiceOrbListen(config)
	return true
}

// voiceOrbRelease is the voice button coming up: after a long hold the clip
// ends with it; after a tap the orb keeps listening until the speaker stops.
func voiceOrbRelease(config *Config, src orbSource) {
	if !voiceOrb.held || voiceOrb.pressSrc != src {
		return
	}
	voiceOrb.held = false
	if voiceOrb.phase == orbListening && voiceOrb.fadeAt == 0 && orbNow()-voiceOrb.pressAt >= orbHoldMs {
		voiceOrbFinish(config)
	}
}

// voiceOrbWake opens the orb for "Hey Juka" (wakeword.go) the way a tap of
// Menu does; voiceOrbListen takes the wake word's open microphone and the
// words said after the name. false: the orb cannot come up now.
func voiceOrbWake(config *Config) bool {
	if voiceOrbActive() || !voiceOrbCanOpen(config) {
		return false
	}
	// Talking to the handheld is being there: the idle clock starts again.
	screensaverNotifyInput()
	voiceOrb.held = false
	voiceOrb.pressSrc = orbFromPad
	voiceOrb.pressAt = orbNow()
	voiceOrbListen(config)
	return voiceOrb.phase != orbHidden
}

// voiceOrbBlockingCard reports a card that owns the whole screen: the alarm, a
// game, the first-run tour, recovery, a failed launch, an update prompt or
// install card, a video being prepared, the controller test, the emulator picker.
func voiceOrbBlockingCard() bool {
	return alarmFiringActive() || gameScreenSuspended() || onboarding.active || recoveryCard.open ||
		launchFailure.open || updateScreenShowing() || videoPrepareActive() || ctrldiag.open || emuPickOpen() ||
		homeTabsItemSheetActive() || gameReadyUI.open || shelfCard.open ||
		startupLocked() || // bootlock.go
		uiModeOrbBlocked() // Kiosk / Kid mode (uimode.go)
}

// voiceOrbBlocked names what keeps the orb from coming up, or "": those cards,
// the dock, and every panel, sheet and card that takes the pad — over them
// Menu keeps its old job. The top-bar cards stay up while Menu is held for a
// screenshot; a Menu tap sends Back, which closes them. The light overlays —
// the Start menu, Quick Settings, the search sheet, the help cards — are put
// away by voiceOrbCanOpen.
func voiceOrbBlocked(config *Config) string {
	switch {
	case config == nil:
		return "no config"
	case voiceOrbBlockingCard():
		return "a card owns the screen"
	case ambientIsActive():
		return "the dock"
	case qrZoomActive(), wpOpen, clipSearchOpen, patchModal != nil, chatOverlayOpen(), chatFileSheet.open,
		homePowerConfirm.open, podPanel.open, ledPanel.open, browserCookiePanel.open, browserBookmarkPanel.open || browserHistoryPanel.open,
		brwInfo.open, brwDev.open, themeCommunityPanel.open, feRemotePanelOnScreen(config), tbxSheetVisible(config),
		weatherPopoverOpen, volumePopoverOpen, brightnessPopoverOpen, batteryPopoverOpen:
		return "an overlay owns the pad"
	}
	return modalPanelBlockReason()
}

// voiceOrbCanOpen reports whether the orb may come up now (voiceOrbBlocked),
// putting away the light overlays it replaces: the Start menu, Quick
// Settings, the search sheet, the help cards and the notification list.
func voiceOrbCanOpen(config *Config) bool {
	if why := voiceOrbBlocked(config); why != "" {
		logDebug("voice", "orb not opened: %s", why)
		return false
	}
	tb.startOpen = false
	qs.open = false
	if globalSearchOpen {
		homeSearchClose()
	}
	shortcutsOpen = false
	controlsLegend.open = false
	nc.open = false
	homeCalendarOpen = false
	return true
}

// voiceOrbListen opens the microphone and starts a clip, or says what is
// missing with the fix one press away.
func voiceOrbListen(config *Config) {
	voicePrewarm(config) // CPU, offline model and voice get ready while the user talks (voiceboost.go)
	jukaSpeakStop()      // the microphone must not hear Juka (tts_api.go)
	voiceOrbStopCapture()
	voiceOrbCancelRequest()
	voiceOrb.heard, voiceOrb.words = "", ""
	voiceOrb.choices, voiceOrb.act = nil, nil
	switch {
	case !sttCanListenFor(config):
		offer := orbOfferNone
		sub := "Set it up in Settings → Voice & AI"
		switch voiceSTTSetupFix(sttModeOf(config), sttSupported(), sttLocalReady(), groqAPIKey()) {
		case voiceFixOfflineSpeech:
			offer = orbOfferOfflineSpeech
			sub = "Install offline speech once to use Menu without a Groq key"
			if relPackRunning(sttPackKey) {
				offer, sub = orbOfferNone, "Offline speech is downloading — Menu works once it's ready"
			}
		case voiceFixGroqKey:
			offer = orbOfferGroqKey
		}
		voiceOrbSay("Voice needs speech recognition", sub, tbxToneWarn, offer)
		PlayErrorSound()
		return
	}
	// The Voice shortcuts page may be recording (Menu pressed mid-listen): its
	// tick would close that capture a frame later, after this open had failed
	// on a one-client capture device (voiceshortcuts_ui.go).
	if vscPage.rec.on {
		vscStopCapture()
	}
	// After "Hey Juka" the wake word's microphone is still open, with what was
	// said after the name (wakeword.go): the orb carries on from there.
	hand := hjTakeHandoff()
	var mic *micStream
	var err error
	if hand != nil {
		mic = hand.mic
		mic.adoptVoice()
	} else {
		mic, err = micOpen()
	}
	if err != nil {
		title := "Couldn't open the microphone"
		if errors.Is(err, errMicNone) {
			vkMic.Store(vkMicAbsent)
			title = "No microphone found"
		}
		voiceOrbSay(title, "Say it on your phone instead — it turns speech into words itself", tbxToneWarn, orbOfferPhone)
		PlayErrorSound()
		return
	}
	vkMic.Store(vkMicPresent)
	voiceOrb.mic = mic
	if sttModeOf(config) != sttModeOffline {
		voiceWarmGroq() // the handshake happens while the user talks (voicewarm.go)
	}
	if cap(voiceOrb.buf) < voiceMaxBytes {
		voiceOrb.buf = make([]byte, 0, voiceMaxBytes)
	}
	voiceOrb.buf = voiceOrb.buf[:0]
	voiceOrb.started = orbNow()
	voiceOrb.clipEnded = time.Time{}
	voiceOrb.skipUntil = voiceOrb.started + voiceChimeMs
	voiceOrb.level, voiceOrb.peak = 0, 0
	voiceOrb.vad = orbVAD{}
	// Offline recognition decodes the clip while it is recorded, so its words
	// are ready as soon as the speaker stops (stt_stream.go).
	if sttStreamWanted(config, hand != nil) {
		voiceOrb.stream = sttStreamStart(sttStreamOpts{partialEvery: sttStreamPartialEvery, asked: true})
	}
	// Words said straight after "Hey Juka" are the start of the clip; the
	// chime would land on them, so a short buzz says "heard you" instead.
	chime := hand == nil || !hand.speech
	if hand != nil && hand.speech {
		voiceOrb.skipUntil = 0
		voiceOrbTakeAudio(hand.pcm, voiceOrb.started)
	}
	voiceOrbSetPhase(orbListening)
	voiceScreenRequest(config) // one picture of the screen, read next frame (voicescreen.go)
	voiceOrb.title = "Listening…"
	voiceOrb.sub = "Say “open YouTube” or “volume 50”"
	if sttModeOf(config) != sttModeOffline && strings.TrimSpace(aiKeyNow()) != "" && (IsOnline() || netReconnecting()) {
		voiceOrb.sub += " — or ask a question"
	}
	voiceOrb.tone, voiceOrb.offer = tbxToneNeutral, orbOfferNone
	// Music and video would be heard as speech: they wait while it listens.
	voiceOrbHushMedia()
	if chime {
		PlayActivateSound()
	} else {
		playHaptic(hapticSuccessPulse)
	}
}

// voiceOrbReadAudio moves what the microphone captured into the clip and
// follows its level. The first voiceChimeMs are the start chime, not speech.
func voiceOrbReadAudio(now uint64) {
	m := voiceOrb.mic
	if m == nil {
		return
	}
	if len(voiceOrb.chunk) < orbChunkBytes {
		voiceOrb.chunk = make([]byte, orbChunkBytes)
	}
	for i := 0; i < 16; i++ {
		room := cap(voiceOrb.buf) - len(voiceOrb.buf)
		if room <= 0 {
			return
		}
		chunk := voiceOrb.chunk[:orbChunkBytes]
		if len(chunk) > room {
			chunk = chunk[:room&^1]
		}
		n := m.Read(chunk)
		if n <= 0 {
			return
		}
		if now < voiceOrb.skipUntil {
			continue
		}
		voiceOrbTakeChunk(chunk[:n], now)
	}
}

// voiceOrbTakeAudio adds audio recorded before the orb opened (the words said
// right after "Hey Juka") to the clip, in the microphone's chunk size.
func voiceOrbTakeAudio(pcm []byte, now uint64) {
	for len(pcm) >= 2 {
		room := (cap(voiceOrb.buf) - len(voiceOrb.buf)) &^ 1
		if room <= 0 {
			return
		}
		n := len(pcm) &^ 1
		if n > orbChunkBytes {
			n = orbChunkBytes
		}
		if n > room {
			n = room
		}
		voiceOrbTakeChunk(pcm[:n], now)
		pcm = pcm[n:]
	}
}

// voiceOrbTakeChunk keeps one chunk of the clip, hands it to the streaming
// recognizer and follows its level.
func voiceOrbTakeChunk(data []byte, now uint64) {
	voiceOrb.buf = append(voiceOrb.buf, data...)
	voiceOrb.stream.Feed(data)
	level := vkPCMLevel(data)
	if level > voiceOrb.peak {
		voiceOrb.peak = level
	}
	// Fast attack, slow release: the orb jumps with a syllable and settles.
	if level > voiceOrb.level {
		voiceOrb.level = level
	} else {
		voiceOrb.level = voiceOrb.level*0.82 + level*0.18
	}
	voiceOrb.vad.feed(level, now)
}

// voiceOrbListenTick records one frame's audio and ends the clip by itself:
// when it is full, after a pause that follows speech, or when nothing was said
// at all. A held button keeps it open until it comes up.
func voiceOrbListenTick(config *Config, now uint64) {
	voiceOrbReadAudio(now)
	ledMicFeedVoice(voiceOrb.level) // the stick lights brighten as the user talks (ledmic.go)
	// The words so far, as the offline recognizer hears them.
	if heard := orbQuote(voiceOrb.stream.Partial()); heard != "" {
		voiceOrb.sub = heard
	}
	pushToTalk := voiceOrb.held && now-voiceOrb.pressAt >= orbHoldMs
	quiet := uint64(0)
	if voiceOrb.vad.speaking && voiceOrb.vad.quietSince != 0 {
		quiet = now - voiceOrb.vad.quietSince
	}
	switch {
	case len(voiceOrb.buf) >= cap(voiceOrb.buf):
		voiceOrbFinish(config)
	case pushToTalk:
	case quiet >= orbEndQuietMs:
		voiceOrbFinish(config)
	case quiet >= orbEndQuietFastMs && voiceOrb.stream.Endpoint():
		// The recognizer heard the sentence end too (its own pause rule
		// after the last word): no need to wait out the rest.
		voiceOrbFinish(config)
	case !voiceOrb.vad.speaking && now-voiceOrb.started >= voiceNoSpeechMs:
		voiceOrbHeardNothing(voiceOrb.mic != nil && !voiceOrb.mic.Heard())
	}
}

// voiceOrbHeardNothing says the clip had no speech in it. silent means the
// microphone gave no sound at all, which is a different problem.
func voiceOrbHeardNothing(silent bool) {
	voiceOrbStopCapture()
	voiceOrb.buf = voiceOrb.buf[:0]
	if silent {
		voiceOrbSay("The microphone gives no sound", "Its input may be off on this firmware — your phone's keyboard microphone works too", tbxToneWarn, orbOfferPhone)
	} else {
		voiceOrbSay("Didn't hear anything", "Press "+orbKeyName("Menu")+" and speak up — or use your phone", tbxToneWarn, orbOfferPhone)
	}
	PlayErrorSound()
}

// voiceOrbFinish ends the clip and sends it to Whisper, unless it was too
// short (a double press) or silent.
func voiceOrbFinish(config *Config) {
	if voiceOrb.phase != orbListening {
		return
	}
	voiceOrbReadAudio(orbNow())
	silent := voiceOrb.mic != nil && !voiceOrb.mic.Heard()
	// The streamed words go with the clip (voiceOrbStopCapture would drop them).
	st := voiceOrb.stream
	voiceOrb.stream = nil
	voiceOrbStopCapture()
	ms := len(voiceOrb.buf) * 1000 / (vkVoiceRate * 2)
	switch {
	case ms < vkVoiceMinMs:
		st.Cancel()
		voiceOrb.buf = voiceOrb.buf[:0]
		voiceOrbDismiss()
		PlayBackSound()
		return
	case voiceOrb.peak < orbSilencePeak:
		st.Cancel()
		voiceOrbHeardNothing(silent)
		return
	}
	st.Finish()
	voiceOrb.clipEnded = time.Now()
	key := strings.TrimSpace(groqAPIKey())
	if config == nil {
		config = appConfig
	}
	wav := vkEncodeWAV(voiceOrb.buf, vkVoiceRate)
	voiceOrb.buf = voiceOrb.buf[:0]
	// The names on this handheld go with the clip, so "JukaLand" and a game's
	// title come back spelled right; the same catalog resolves the answer.
	targets := voiceTargetsFromApp(config)
	voiceCatalogKeep(targets)
	prompt := voiceWhisperPrompt(targets)
	voiceOrbCancelRequest()
	gen := voiceOrb.gen
	ctx, cancel := context.WithTimeout(context.Background(), sttTimeout)
	voiceOrb.cancel = cancel
	voiceOrb.ai = false
	voiceOrbSetPhase(orbThinking)
	voiceOrb.title, voiceOrb.sub, voiceOrb.tone, voiceOrb.offer = "Thinking…", "", tbxToneNeutral, orbOfferNone
	voiceOrb.groqNudge = key == ""
	PlayActivateSound()
	go func() {
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				logWarn("voice", "the speech request stopped: %v", r)
				tbxPost(func() { voiceOrbTranscribed(gen, "", errors.New("Speech failed — try again")) })
			}
		}()
		text, err := sttCommandTranscribeStream(ctx, key, wav, prompt, st)
		tbxPost(func() { voiceOrbTranscribed(gen, text, err) })
	}()
}

// voiceOrbTranscribed takes Whisper's answer, if it is still the one waited
// for.
func voiceOrbTranscribed(gen int, text string, err error) {
	if gen != voiceOrb.gen || voiceOrb.phase != orbThinking || voiceOrb.ai || !voiceOrbActive() {
		return
	}
	if !voiceOrb.clipEnded.IsZero() {
		logDebug("voice", "speech transcript ready %s after the clip", time.Since(voiceOrb.clipEnded).Round(time.Millisecond))
	}
	voiceOrb.cancel = nil
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		msg, fix := voiceErrorText(err)
		offer := orbOfferNone
		switch fix {
		case voiceFixGroqKey:
			offer = orbOfferGroqKey
		case voiceFixOfflineSpeech:
			offer = orbOfferOfflineSpeech
		case voiceFixPhone, voiceFixType:
			offer = orbOfferPhone
		case voiceFixFreeMemory:
			offer = closeAllMemoryOffer() // A closes apps (closeall.go)
		}
		voiceOrbSay(msg, "", tbxToneWarn, offer)
		PlayErrorSound()
		return
	}
	text = voiceClip(text)
	if text == "" {
		voiceOrbSay("Didn't catch that", "Press "+orbKeyName("Menu")+" and try again", tbxToneWarn, orbOfferNone)
		PlayErrorSound()
		return
	}
	voiceOrbCommand(appConfig, text)
}

// ── Running a command ────────────────────────────────────────────────────

// voiceOrbCommand runs what was heard through the Voice command page's parser
// and executor, then shows what it did — or asks Juka, when it was a question
// that names nothing here.
func voiceOrbCommand(config *Config, text string) {
	voiceOrb.heard = text
	// Over a paused game every sentence is a question about it (gameassist.go).
	if gameAssistHeard(text) {
		return
	}
	// "What am I looking at?" is a question for Juka, not a name to search
	// for (voicescreen.go).
	if voiceScreenTakeQuestion(config, text) {
		return
	}
	// "Why won't my game start?", "what's filling my card?": Juka checks
	// the device with its read-only tools (aiagent_view.go).
	if aiVoiceTake(text) {
		return
	}
	in := voiceParse(text)
	logDebug("voice", "orb: command understood as intent %d", int(in.Kind))
	out := voiceExecute(config, in, voiceFromMic)
	if voiceOrbWantsJuka(in, out) {
		if orbAnswerChoice(aiKeyNow(), IsOnline() || netReconnecting(), offlineAIReady()) != "" {
			voiceOrbAsk(text, in.Verb != "" || !orbLooksLikeQuestion(in.Heard))
		} else if offlineAISupported() {
			voiceOrbSay("I couldn't answer that yet", "Install offline answers, or add an AI key in Settings", tbxToneWarn, orbOfferOfflineAI)
			PlayErrorSound()
		} else {
			voiceOrbShowOutcome(out)
			ttsSpeakOutcome(ttsFromOrb, out)
		}
		return
	}
	out = ttsSpeakAfterAction(out, voiceFromMic)
	voiceOrbShowOutcome(out)
	ttsSpeakOutcome(ttsFromOrb, out)
}

// voiceOrbShowOutcome puts an outcome on the orb: the pause before its action
// runs, the choices, or the answer.
func voiceOrbShowOutcome(out voiceOutcome) {
	heard := orbQuote(voiceOrb.heard)
	switch {
	case out.Cancel:
		voiceOrbDismiss()
		PlayBackSound()
	case len(out.Choices) > 0:
		voiceOrb.choices = out.Choices
		if len(voiceOrb.choices) > orbMaxChoiceRows {
			voiceOrb.choices = voiceOrb.choices[:orbMaxChoiceRows]
		}
		voiceOrb.cursor = 0
		voiceOrb.act = nil
		voiceOrbSetPhase(orbChoices)
		voiceOrb.title, voiceOrb.sub, voiceOrb.tone, voiceOrb.offer = out.Say, heard, tbxToneNeutral, orbOfferNone
		PlayNavSound()
	case out.Act != nil:
		voiceOrb.act = out.Act
		voiceOrb.choices = nil
		voiceOrb.confirmAt = orbNow() + voiceConfirmMs
		voiceOrbSetPhase(orbConfirm)
		voiceOrb.title, voiceOrb.sub, voiceOrb.tone, voiceOrb.offer = out.Say, heard, tbxToneAccent, orbOfferNone
		PlaySuccessSound()
	default:
		tone := out.Tone
		if out.Done && tone == tbxToneNeutral {
			tone = tbxToneGood
		}
		offer, words := orbOfferNone, ""
		switch {
		case out.Fix == voiceFixGroqKey:
			offer = orbOfferGroqKey
		case out.Fix == voiceFixOfflineSpeech:
			offer = orbOfferOfflineSpeech
		case out.Fix == voiceFixPhone || out.Fix == voiceFixType:
			offer = orbOfferPhone
		case out.Search != "":
			offer, words = orbOfferSearch, out.Search
		}
		voiceOrbSay(out.Say, heard, tone, offer)
		voiceOrb.words = words
		switch {
		case out.Done:
			trophyEvent(tkVoiceCmd)
			PlaySuccessSound()
		case tone == tbxToneWarn || tone == tbxToneBad:
			PlayErrorSound()
		}
	}
}

// voiceOrbPick opens one of the listed matches: the pick is the confirmation.
func voiceOrbPick(config *Config, i int) {
	if voiceOrb.phase != orbChoices || i < 0 || i >= len(voiceOrb.choices) {
		return
	}
	out := ttsSpeakAfterAction(voiceOutcomeFor(voiceOrb.choices[i]), voiceFromMic)
	if out.Act == nil {
		voiceOrbSay(out.Say, orbQuote(voiceOrb.heard), out.Tone, orbOfferNone)
		ttsSpeakOutcome(ttsFromOrb, out)
		PlayErrorSound()
		return
	}
	voiceOrb.act = out.Act
	PlayActivateSound()
	voiceOrbRunPending(config)
}

// voiceOrbRunPending runs the confirmed command. The orb goes first, so the
// command's own screen — or a screenshot of the one behind — has no orb in it.
func voiceOrbRunPending(config *Config) {
	act := voiceOrb.act
	voiceOrb.act = nil
	voiceOrbHideNow()
	if act == nil {
		return
	}
	if config == nil {
		config = appConfig
	}
	trophyEvent(tkVoiceCmd)
	act(config)
}

// voiceOrbRunOffer runs an answer's fix.
func voiceOrbRunOffer(config *Config) {
	offer, words := voiceOrb.offer, voiceOrb.words
	voiceOrbHideNow()
	if config == nil {
		config = appConfig
	}
	switch offer {
	case orbOfferGroqKey:
		PlayActivateSound()
		vkVoiceOpenKeySettings(config)
	case orbOfferOfflineSpeech:
		PlayActivateSound()
		sttInstallOffline(config)
	case orbOfferOfflineAI:
		PlayActivateSound()
		offlineAIInstall(config)
	case orbOfferPhone:
		PlayActivateSound()
		voiceOrbOpenPhone(config)
	case orbOfferSearch:
		PlayActivateSound()
		voiceOpenSearchSheet(config, words)
	case orbOfferFreeMemory:
		PlayActivateSound()
		closeAllOrbRetry(words)
	case orbOfferDoIt:
		PlayActivateSound()
		plan := orbAIPlan
		orbAIPlan.gen, orbAIPlan.desc, orbAIPlan.run = 0, "", nil
		if plan.run == nil {
			return
		}
		plan.run(config)
		ShowToast("Done: "+plan.desc, ToastKindInfo)
		PlaySuccessSound()
	}
}

// voiceOrbOpenPhone opens the Voice command page with its phone QR code: the
// phone's keyboard microphone turns speech into words itself, so it needs
// neither the handheld's microphone nor a Groq key.
func voiceOrbOpenPhone(config *Config) {
	if config == nil {
		return
	}
	if voiceOnPage(config) {
		voiceOpenPhoneSheet(config)
		return
	}
	voiceOpen(config)
	voiceAfterTransition(func(c *Config) {
		if voiceOnPage(c) {
			voiceOpenPhoneSheet(c)
		}
	})
}

// ── Juka ─────────────────────────────────────────────────────────────────

// orbQuestionWords open a question rather than a name.
var orbQuestionWords = voiceSet("what", "who", "whom", "whose", "why", "how", "when", "where", "which",
	"is", "are", "was", "were", "do", "does", "did", "can", "could", "should", "would", "will",
	"tell", "explain", "define", "describe", "recommend", "suggest", "translate", "calculate", "give")

// voiceOrbWantsJuka keeps recognized actions and confident matches with the
// command parser. A phrase with no match, including "open <unknown app>", can
// receive an answer; the model is never allowed to execute it.
func voiceOrbWantsJuka(in voiceIntent, out voiceOutcome) bool {
	// A taught word already did what it was taught to, even when it is a long
	// sentence (voiceshortcuts.go).
	if voiceShortcutHandled(in.Heard) {
		return false
	}
	// A settings sentence that named no setting went the "open" way
	// (voicesettings.go): Juka may still know what was meant.
	if (in.Kind != voiceIntentOpen && in.Kind != voiceIntentSetting) || out.Act != nil || out.Done || out.Cancel {
		return false
	}
	if len(out.Choices) > 0 {
		return in.Verb == "" && orbOpensWithQuestionWord(in.Heard) && orbOnlyNearMisses(out.Choices)
	}
	return out.Search != ""
}

// Groq is preferred, and a local model is the fallback. This choice is pure
// so a missing key can never accidentally initiate a cloud request.
func orbAnswerChoice(key string, online, local bool) string {
	if strings.TrimSpace(key) != "" && online {
		return "groq"
	}
	if local {
		return "offline"
	}
	return ""
}

// orbOpensWithQuestionWord reports whether a folded sentence starts with a
// question word. Pure.
func orbOpensWithQuestionWord(folded string) bool {
	words := strings.Fields(folded)
	return len(words) > 0 && orbQuestionWords[words[0]]
}

// orbOnlyNearMisses reports whether every match is a spelling near-miss or a
// weak one — nothing a sentence was clearly naming. Pure.
func orbOnlyNearMisses(m []voiceMatch) bool {
	for _, x := range m {
		if !x.Fuzzy && x.Score >= voiceConfidentMin {
			return false
		}
	}
	return true
}

// orbLooksLikeQuestion reports whether a folded sentence reads as a question
// or a request rather than a name: it opens with a question word, or it is
// four words or more. Pure.
func orbLooksLikeQuestion(folded string) bool {
	return orbOpensWithQuestionWord(folded) || len(strings.Fields(folded)) >= 4
}

// voiceOrbAsk prefers Groq, then asks the installed local model if Groq is
// missing or fails. The model only writes an answer; it never runs a command
// itself — a setting change it asks for is checked against the catalogue and
// run by voiceOrbSettingsReply (voicesettings_ai.go).
func voiceOrbAsk(question string, unmatchedAction bool) {
	// The answering provider's key (aiproviders.go); voice typing still uses
	// Groq's own key, which the listening step above asks for.
	key := strings.TrimSpace(aiKeyNow())
	local := offlineAIReady()
	cloud := orbAnswerChoice(key, IsOnline() || netReconnecting(), local) == "groq"
	models := aiModelsNow()
	voiceOrbCancelRequest()
	gen := voiceOrb.gen
	ctx, cancel := context.WithCancel(context.Background())
	voiceOrb.cancel = cancel
	voiceOrb.ai = true
	voiceOrbSetPhase(orbThinking)
	voiceOrb.title, voiceOrb.sub, voiceOrb.tone, voiceOrb.offer = "Thinking…", orbQuote(question), tbxToneNeutral, orbOfferNone
	voiceOrb.groqNudge = key == ""
	if !cloud {
		voiceOrb.title = offlineAIThinkingTitle()
		voiceBoostHold(voiceBoostAnswer) // the answer is written on this CPU (voiceboost.go)
	}
	orbAIText.mu.Lock()
	orbAIText.gen, orbAIText.text = gen, ""
	orbAIText.mu.Unlock()
	// The settings Juka may change, when the question asks for a change
	// (voicesettings_ai.go).
	settings := ""
	localActions := ""
	if cloud {
		settings = voiceSettingsAIPrompt(appConfig, question)
	} else {
		// The small model gets its own short catalogue; whatever it proposes
		// waits for the user's A (voicesettings_ai.go).
		localActions = voiceSettingsAILocalPrompt(appConfig, question)
	}
	orbAIPlan.gen, orbAIPlan.desc, orbAIPlan.run = 0, "", nil
	system := jukaSystemPrompt() + " " + orbJukaVoicePrompt + settings
	if unmatchedAction {
		system += " " + orbJukaUnmatchedPrompt
		if settings != "" {
			system += " " + orbJukaUnmatchedSettingsPrompt
		}
	}
	// Where the user is, and the picture of the screen when the question is
	// about it (voicescreen.go).
	shot := voiceScreenFor(appConfig, question, cloud)
	system += shot.prompt()
	messages := []map[string]string{
		{"role": "system", "content": system},
		{"role": "user", "content": question},
	}
	// Juka starts speaking at the first full sentence, not after the last.
	live := ttsNewLive(ttsFromOrb, ttsKindVoice)
	voiceOrb.live = live
	go func() {
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				logWarn("voice", "Juka's answer stopped: %v", r)
				tbxPost(func() {
					voiceOrbAnswered(gen, question, "", errors.New("Juka's answer stopped"), false, unmatchedAction)
				})
			}
		}()
		var reply string
		var err error
		if cloud {
			reply, err = voiceScreenGroqAsk(ctx, shot, key, models, messages, func(partial string) {
				partial = voiceSettingsHideMarks(partial) // never shown or spoken
				orbAIText.mu.Lock()
				if orbAIText.gen == gen {
					orbAIText.text = partial
				}
				orbAIText.mu.Unlock()
				live.Update(partial)
			})
		}
		usedLocal := !cloud || err != nil && local && ctx.Err() == nil
		if usedLocal {
			live.Stop()
			orbAIText.mu.Lock()
			if orbAIText.gen == gen {
				orbAIText.text = ""
			}
			orbAIText.mu.Unlock()
			voiceBoostHold(voiceBoostAnswer)
			title := offlineAIThinkingTitle()
			tbxPost(func() {
				if voiceOrb.gen == gen && voiceOrb.phase == orbThinking {
					voiceOrb.title = title
				}
			})
			reply, err = offlineAIAnswerWithActions(ctx, shot.offlineQuestion(question), unmatchedAction, localActions, func(partial string) {
				orbAIText.mu.Lock()
				if orbAIText.gen == gen {
					orbAIText.text = partial
				}
				orbAIText.mu.Unlock()
			})
		}
		tbxPost(func() {
			// A setting change Juka asked for runs here, on the main thread,
			// and only for the answer still waited for (voicesettings_ai.go).
			shown, changed := voiceOrbSettingsReply(gen, reply, err, usedLocal)
			voiceOrbAnswered(gen, question, shown, err, usedLocal, unmatchedAction && !changed)
		})
	}()
}

// voiceOrbTakeAIText shows the part of Juka's answer that has arrived.
func voiceOrbTakeAIText() {
	orbAIText.mu.Lock()
	gen, text := orbAIText.gen, orbAIText.text
	orbAIText.mu.Unlock()
	if gen != voiceOrb.gen || text == "" {
		return
	}
	if t := orbPlain(chatStripThink(text)); t != "" {
		voiceOrb.title = t
	}
}

// voiceOrbAnswered shows Juka's whole answer.
func voiceOrbAnswered(gen int, question, reply string, err error, local, unmatchedAction bool) {
	live := voiceOrbTakeLive(gen)
	if gen != voiceOrb.gen || voiceOrb.phase != orbThinking || !voiceOrb.ai || !voiceOrbActive() {
		live.Stop()
		return
	}
	voiceOrb.ai = false
	if err != nil {
		live.Stop()
		logWarn("voice", "Juka could not answer: %v", err)
		msg := chatFriendlyAIError(err)
		offer := orbOfferNone
		if local {
			msg = "Offline AI could not answer — try again"
			if errors.Is(err, errOfflineAIMemory) {
				// A closes apps and asks again (closeall.go).
				msg, offer = "Not enough free memory for offline AI", closeAllMemoryOffer()
			}
		} else if offlineAISupported() && !offlineAIReady() {
			offer = orbOfferOfflineAI
		}
		voiceOrbSay(msg, orbQuote(question), tbxToneWarn, offer)
		if offer == orbOfferFreeMemory {
			voiceOrb.words = question // asked again once the apps are closed
		}
		PlayErrorSound()
		return
	}
	raw := reply
	reply = orbPlain(chatStripThink(reply))
	if reply == "" {
		live.Stop()
		voiceOrbSay("Juka had no answer — try again", orbQuote(question), tbxToneWarn, orbOfferNone)
		PlayErrorSound()
		return
	}
	sub := orbQuote(question)
	if local {
		sub = "Offline answer · " + sub
	}
	if unmatchedAction {
		sub = "Command wasn't run · " + sub
	}
	offer := orbOfferNone
	if local && orbAIPlan.run != nil && orbAIPlan.gen == gen {
		offer = orbOfferDoIt
		sub = "Press " + orbKeyName("A") + " to do it · " + orbQuote(question)
	}
	voiceOrbSay(reply, sub, tbxToneNeutral, offer)
	trophyEvent(tkAIAsk)
	voiceOrb.hideAt = voiceOrb.phaseAt + orbReadMs(reply, false, true)
	PlayNavSound()
	if local {
		live.Stop()
		ttsSpeakFrom(ttsFromOrb, ttsKindVoice, reply)
		offlineAIMaybeUpgrade() // older model and server packages can update (offline_ai_install.go)
	} else {
		// Juka says it too, most of it already (tts_live.go).
		voiceOrbFinishLive(live, ttsFromOrb, raw)
	}
}

// voiceOrbFinishLive speaks the rest of an answer on its live line, or the
// whole answer when there was none (the request was not the orb's own).
func voiceOrbFinishLive(live *ttsLive, origin ttsOrigin, raw string) {
	if live == nil {
		live = ttsNewLive(origin, ttsKindVoice)
	}
	live.Finish(raw)
}

// orbPlainReplacer drops the markdown a model may still use.
var orbPlainReplacer = strings.NewReplacer("**", "", "__", "", "*", "", "`", "", "#", "")

// orbPlain turns a model's answer into one paragraph of plain text: no
// markdown emphasis, code ticks, headings or list bullets. Pure.
func orbPlain(s string) string {
	s = orbPlainReplacer.Replace(s)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimLeft(strings.TrimSpace(l), "-•> ")
	}
	return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
}

// ── State ────────────────────────────────────────────────────────────────

// voiceOrbSay shows an answer: a sentence, the line under it, and the fix A
// runs. It stays as long as it takes to read.
func voiceOrbSay(title, sub string, tone tbxTone, offer orbOffer) {
	voiceOrbSetPhase(orbAnswer)
	voiceOrb.title, voiceOrb.sub, voiceOrb.tone, voiceOrb.offer = title, sub, tone, offer
	voiceOrb.words = ""
	voiceOrb.choices, voiceOrb.act = nil, nil
	voiceOrb.hideAt = voiceOrb.phaseAt + orbReadMs(title+" "+sub, offer != orbOfferNone, false)
}

// voiceOrbSetPhase moves the orb to p, bringing it up if it was down or
// going.
func voiceOrbSetPhase(p orbPhase) {
	now := orbNow()
	if voiceOrb.phase == orbHidden || voiceOrb.fadeAt != 0 {
		voiceOrb.shownAt = now
	}
	prev := voiceOrb.phase
	voiceOrb.phase = p
	voiceOrb.phaseAt = now
	voiceOrb.fadeAt, voiceOrb.hideAt = 0, 0
	voiceOrb.groqNudge = false // each thinking phase sets its own
	voiceOrb.typeFocus = false
	// A short sound marks the assistant starting to think.
	if p == orbThinking && prev != orbThinking {
		PlayNavSound()
	}
	// A short beep marks the assistant being activated.
	if p == orbListening && prev != orbListening {
		PlayActivateSound()
	}
}

// voiceOrbCancel is B: stop listening or waiting, drop the command or the
// choices, and let the orb go.
func voiceOrbCancel() {
	voiceOrb.act = nil
	voiceOrbDismiss()
}

// voiceOrbDismiss lets the orb fade out. The microphone and any request stop
// at once.
func voiceOrbDismiss() {
	if voiceOrb.phase == orbHidden {
		return
	}
	jukaSpeakStop() // the answer goes, and its voice with it (tts_api.go)
	voiceOrbStopCapture()
	voiceOrbCancelRequest()
	voiceOrb.act = nil
	voiceOrb.held = false
	if voiceOrb.fadeAt == 0 {
		voiceOrb.fadeAt = orbNow()
	}
}

// voiceOrbHideNow takes the orb off the screen at once.
func voiceOrbHideNow() {
	jukaSpeakStop() // the orb goes, and Juka's voice with it (tts_api.go)
	voiceOrbStopCapture()
	voiceOrbCancelRequest()
	voiceOrb.phase = orbHidden
	voiceOrb.fadeAt, voiceOrb.hideAt = 0, 0
	voiceOrb.act = nil
	voiceOrb.choices = nil
	voiceOrb.offer = orbOfferNone
	voiceOrb.ai = false
	voiceOrb.held = false
	voiceOrb.orbRect, voiceOrb.bubbleRect, voiceOrb.offerRect, voiceOrb.typeRect = sdl.Rect{}, sdl.Rect{}, sdl.Rect{}, sdl.Rect{}
	voiceOrb.rowRects = [orbMaxChoiceRows]sdl.Rect{}
}

// voiceOrbAway is the main loop's word that a game or an app has the screen:
// nothing may listen behind it.
func voiceOrbAway() {
	voiceOrbForgetMenu()
	if voiceOrb.phase != orbHidden {
		voiceOrbHideNow()
	}
}

// voiceOrbStopCapture closes the microphone and lets the music and the video
// play again.
func voiceOrbStopCapture() {
	if voiceOrb.stream != nil {
		voiceOrb.stream.Cancel()
		voiceOrb.stream = nil
	}
	if voiceOrb.mic != nil {
		voiceOrb.mic.Close()
		voiceOrb.mic = nil
	}
	voiceOrbRestoreMedia()
}

// voiceOrbCancelRequest stops the request in flight; whatever it still sends
// back is stale.
func voiceOrbCancelRequest() {
	if voiceOrb.cancel != nil {
		voiceOrb.cancel()
		voiceOrb.cancel = nil
	}
	if voiceOrb.live != nil {
		voiceOrb.live.Stop()
		voiceOrb.live = nil
	}
	voiceOrb.gen++
}

// voiceOrbTakeLive is the live answer of request gen, taken off the orb (nil
// when gen is stale or none was started).
func voiceOrbTakeLive(gen int) *ttsLive {
	if gen != voiceOrb.gen {
		return nil
	}
	live := voiceOrb.live
	voiceOrb.live = nil
	return live
}

// voiceOrbHushMedia pauses the music and a playing video while the orb
// listens — the speaker sits next to the microphone — silently, the way the
// alarm does (alarmHoldMedia). A video in a Watch Party plays on: pausing it
// would pause it for the whole room.
func voiceOrbHushMedia() {
	music.mu.Lock()
	playing := music.playing && !music.paused
	if playing {
		music.paused = true
	}
	music.mu.Unlock()
	if playing {
		ClearVideoAudioQueue()
		voiceOrb.hushMusic = true
	}
	if playerPhase() == "playing" && !partyActive() {
		ToggleVideoPlayback()
		voiceOrb.hushVideo = true
	}
}

// voiceOrbRestoreMedia lets what voiceOrbHushMedia paused play on, before the
// command runs — so "pause" or "next song" acts on music that is playing.
func voiceOrbRestoreMedia() {
	if voiceOrb.hushVideo {
		voiceOrb.hushVideo = false
		if playerPhase() == "paused" {
			ToggleVideoPlayback()
		}
	}
	if voiceOrb.hushMusic {
		voiceOrb.hushMusic = false
		music.mu.Lock()
		if music.playing && music.paused {
			music.paused = false
		}
		music.mu.Unlock()
	}
}

// voiceOrbHandMediaToAlarm gives what the orb paused to a ringing alarm, which
// resumes it when the ring ends: resuming it now would play it under the ring
// (the alarm found it paused already, so it did not hold it itself).
func voiceOrbHandMediaToAlarm() {
	if voiceOrb.hushMusic {
		voiceOrb.hushMusic = false
		alarmHeld.music = true
	}
	if voiceOrb.hushVideo {
		voiceOrb.hushVideo = false
		alarmHeld.video = true
	}
}

// ── Pure helpers ─────────────────────────────────────────────────────────

// orbVAD follows the clip's level and decides when speech starts and ends.
// The threshold adapts to the room and to the microphone's gain, which on a
// handheld is unknown: the floor is the quietest level heard lately (it drops
// at once and creeps up about 1% a chunk, so a pause between words pulls it
// down and speech hardly lifts it, while a fan that keeps running is learnt),
// and speech is a level three times the floor — never below orbSpeechMin, so
// breath in a silent room is not speech, and never above twice the Voice
// command page's fixed level, so a noisy room can still be talked over.
type orbVAD struct {
	floor      float64
	started    bool
	speaking   bool
	quietSince uint64
}

const (
	orbFloorMin    = 0.0005
	orbSpeechMin   = 0.008
	orbFloorCreep  = 1.01
	orbSpeechFloor = 3.0 // speech is this many times the floor
	orbQuietRatio  = 0.7 // and a pause is under this share of the threshold
)

// threshold is the level that counts as speech now.
func (v *orbVAD) threshold() float64 {
	t := v.floor * orbSpeechFloor
	if t < orbSpeechMin {
		t = orbSpeechMin
	}
	if t > 2*voiceSpeechLevel {
		t = 2 * voiceSpeechLevel
	}
	return t
}

// feed takes one chunk's RMS level, heard at now (ms).
func (v *orbVAD) feed(level float64, now uint64) {
	switch {
	case !v.started:
		v.started = true
		v.floor = level
	case level < v.floor:
		v.floor = level
	default:
		v.floor *= orbFloorCreep
	}
	if v.floor < orbFloorMin {
		v.floor = orbFloorMin
	}
	th := v.threshold()
	switch {
	case level >= th:
		v.speaking, v.quietSince = true, 0
	case level < th*orbQuietRatio && v.speaking && v.quietSince == 0:
		v.quietSince = now
	}
}

// orbReadMs is how long a sentence stays up: about 1.5 s to notice it plus a
// little per character, longer when it offers a fix or is Juka's. Pure.
func orbReadMs(text string, offer, ai bool) uint64 {
	ms := 1500 + 55*utf8.RuneCountInString(text)
	lo, hi := orbAnswerMinMs, orbAnswerMaxMs
	if offer {
		lo = orbOfferMinMs
	}
	if ai {
		hi = orbAIAnswerMaxMs
	}
	if ms < lo {
		ms = lo
	}
	if ms > hi {
		ms = hi
	}
	return uint64(ms)
}

// orbQuote puts what was heard in quotes ("" stays empty). Pure.
func orbQuote(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return "“" + s + "”"
}

// orbKeyName names a control in this frame's vocabulary: the voice button is
// Menu on the pad and F4 on a keyboard.
func orbKeyName(button string) string {
	if button == "Menu" {
		if gameAssistOverlayActive() {
			// Over a paused game A is the voice button (gameassist.go).
			return hintKeyFor("A", "")
		}
		if hintsUseKeyboard() || !P().IsHandheld() {
			return "F4"
		}
		return "Menu"
	}
	return hintKeyFor(button, "")
}

// orbOfferLabel is the fix button's label.
func orbOfferLabel(o orbOffer) string {
	switch o {
	case orbOfferGroqKey:
		return "Add Groq key"
	case orbOfferOfflineSpeech:
		return "Install offline speech"
	case orbOfferOfflineAI:
		return "Install offline answers"
	case orbOfferPhone:
		return "Use my phone"
	case orbOfferSearch:
		return "Search for it"
	case orbOfferFreeMemory:
		return "Close apps and try again"
	case orbOfferDoIt:
		return "Do it"
	}
	return ""
}

// orbHintLine is the bubble's last line: the controls of this phase.
func orbHintLine() string {
	if line, ok := gameAssistOrbHint(); ok {
		return line
	}
	b := orbKeyName("B")
	switch voiceOrb.phase {
	case orbListening:
		if voiceOrb.held && voiceOrb.pressSrc != orbFromClick && orbNow()-voiceOrb.pressAt >= orbHoldMs {
			return "Let go of " + orbKeyName("Menu") + " to send · " + b + " cancel"
		}
		return orbKeyName("Menu") + " done · " + b + " cancel"
	case orbThinking:
		if voiceOrbTypeShown() {
			return hintKeyFor("D-Pad", "Choose") + " choose · " + b + " cancel"
		}
		return b + " cancel"
	case orbConfirm:
		return orbKeyName("A") + " now · " + b + " cancel"
	case orbChoices:
		return hintKeyFor("D-Pad", "Choose") + " choose · " + orbKeyName("A") + " open · " + b + " cancel"
	}
	if voiceOrbTypeOffered() {
		return hintKeyFor("D-Pad", "Choose") + " choose · " + b + " close"
	}
	if voiceOrb.offer != orbOfferNone {
		return b + " close"
	}
	return orbKeyName("Menu") + " ask again · " + b + " close"
}

// orbWrap keeps one wrapped text while its font, text and width stay.
type orbWrap struct {
	font  *ttf.Font
	text  string
	width int32
	max   int
	lines []string
}

func (w *orbWrap) get(font *ttf.Font, text string, width int32, max int) []string {
	if w.lines != nil && w.font == font && w.text == text && w.width == width && w.max == max {
		return w.lines
	}
	w.font, w.text, w.width, w.max = font, text, width, max
	w.lines = wrapTextLines(font, text, width, max)
	if w.lines == nil {
		w.lines = []string{}
	}
	return w.lines
}

// ── Frame ────────────────────────────────────────────────────────────────

// voiceOrbTick runs once a frame while the orb is up: it records, ends the
// confirm pause and the answer, and keeps the frame rate up while it moves.
func voiceOrbTick(config *Config) {
	if voiceOrb.phase == orbHidden {
		return
	}
	now := orbNow()
	if voiceOrb.fadeAt != 0 {
		if now-voiceOrb.fadeAt >= orbFadeMs {
			voiceOrbHideNow()
		}
		return
	}
	if alarmFiringActive() {
		voiceOrbHandMediaToAlarm()
		voiceOrbHideNow()
		return
	}
	// A game owns the screen, unless the game assistant paused it to listen
	// (gameassist.go).
	if gameScreenSuspended() && !gameAssistOverlayActive() {
		voiceOrbHideNow()
		return
	}
	// An update prompt or install card owns the screen: no orb over it.
	if updateScreenShowing() {
		voiceOrbAway()
		return
	}
	// A conversation is going: the device's voice stays loaded (tts_local.go).
	ttsKeepWarm()
	switch voiceOrb.phase {
	case orbListening:
		voiceOrbListenTick(config, now)
	case orbThinking:
		if voiceOrb.ai {
			voiceOrbTakeAIText()
		} else {
			voiceOrb.sub = orbNetWaitSub(voiceOrb.sub) // "Reconnecting to Wi-Fi…" while the clip waits
		}
	case orbConfirm:
		if now >= voiceOrb.confirmAt {
			voiceOrbRunPending(config)
		}
	case orbAnswer:
		voiceOrb.hideAt = ttsOrbHold(voiceOrb.hideAt, now) // up while Juka says it (tts_api.go)
		if voiceOrb.hideAt != 0 && now >= voiceOrb.hideAt {
			voiceOrbDismiss()
		}
	}
	voiceOrb.shownLevel = voiceOrb.shownLevel*0.7 + voiceOrb.level*0.3
	if voiceOrb.phase != orbHidden && frameRateCtrl != nil {
		frameRateCtrl.NotifyInput()
	}
}

// voiceOrbVisibility is how far the orb is in (0..1): the pop-in eases out,
// the fade-out is linear.
func voiceOrbVisibility(now uint64) float64 {
	vis := 1.0
	if d := now - voiceOrb.shownAt; d < orbAppearMs {
		x := 1 - float64(d)/orbAppearMs
		vis = 1 - x*x*x
	}
	if voiceOrb.fadeAt != 0 {
		d := now - voiceOrb.fadeAt
		if d >= orbFadeMs {
			return 0
		}
		if f := 1 - float64(d)/orbFadeMs; f < vis {
			vis = f
		}
	}
	return vis
}

// orbGeom is one frame's layout.
type orbGeom struct {
	cx, cy, r  int32
	bubble     sdl.Rect
	titleLines []string
	subLines   []string
	rows       [orbMaxChoiceRows]sdl.Rect
	nRows      int
	offer      sdl.Rect
	offerLabel string // the button's words, its key in front
	typeBtn    sdl.Rect
	typeLabel  string // "Type instead" under "Add Groq key" (voiceOrbTypeShown)
	nudgeLines []string
	hint       string
	hintY      int32
}

// voiceOrbLayout places the orb in the bottom-right corner, above the footer,
// and its bubble to its left, growing upward with what it says.
func voiceOrbLayout(config *Config, fonts tbxFonts) orbGeom {
	var g orbGeom
	scale := float64(screenHeight) / 720
	if scale <= 0 {
		scale = 1
	}
	g.r = int32(math.Round(orbRadius * scale))
	if g.r < 22 {
		g.r = 22
	}
	footer := bottomBarHeight(tbxCurrentScene(config))
	g.cx = screenWidth - orbMargin - g.r - 6
	g.cy = screenHeight - footer - orbMargin - g.r
	if g.cy < g.r+orbMargin {
		g.cy = g.r + orbMargin
	}
	bw := screenWidth * 50 / 100
	if bw > orbBubbleMaxW {
		bw = orbBubbleMaxW
	}
	// Over a paused game the answer is the whole point and nothing else is on
	// screen: a wider bubble with room for more lines (gameassist.go).
	overGame := gameAssistOverlayActive()
	if overGame {
		bw = screenWidth * 66 / 100
	}
	textW := bw - 2*orbPad
	maxTitle := 2
	if (voiceOrb.phase == orbAnswer || voiceOrb.phase == orbThinking) && utf8.RuneCountInString(voiceOrb.title) > 60 {
		maxTitle = 8
		if overGame {
			maxTitle = 12
		}
	}
	g.titleLines = voiceOrb.wrapTitle.get(fonts.body, voiceOrb.title, textW, maxTitle)
	if voiceOrb.sub != "" {
		g.subLines = voiceOrb.wrapSub.get(fonts.small, voiceOrb.sub, textW, 2)
	}
	g.hint = orbHintLine()
	h := orbPad + int32(len(g.titleLines))*fonts.bodyH
	if len(g.subLines) > 0 {
		h += 4 + int32(len(g.subLines))*fonts.smallH
	}
	rowH := fonts.bodyH + 16
	if voiceOrb.phase == orbChoices {
		g.nRows = len(voiceOrb.choices)
		if g.nRows > orbMaxChoiceRows {
			g.nRows = orbMaxChoiceRows
		}
		if g.nRows > 0 {
			h += 10 + int32(g.nRows)*(rowH+6) - 6
		}
	}
	btnH := fonts.smallH + 18
	offer := voiceOrb.phase == orbAnswer && voiceOrb.offer != orbOfferNone
	if offer {
		g.offerLabel = orbKeyName("A") + "  " + orbOfferLabel(voiceOrb.offer)
	}
	// Thinking without a Groq key: the nudge line and its button.
	if voiceOrbGroqNudgeShown() {
		offer = true
		g.offerLabel = orbKeyName("A") + "  " + orbOfferLabel(orbOfferGroqKey)
		g.nudgeLines = voiceOrb.wrapNudge.get(fonts.small, orbGroqNudgeText, textW, 2)
		h += 10 + int32(len(g.nudgeLines))*fonts.smallH
	}
	// "Type instead" under "Add Groq key": A's key goes in front of the one
	// with the focus (D-pad up and down move it).
	typing := offer && voiceOrbTypeOffered()
	if typing {
		g.typeLabel = orbTypeLabel
		if voiceOrb.typeFocus {
			g.typeLabel = orbKeyName("A") + "  " + orbTypeLabel
			g.offerLabel = orbOfferLabel(orbOfferGroqKey)
		}
	}
	if offer {
		h += 12 + btnH
		if typing {
			h += 8 + btnH
		}
	}
	h += 10 + fonts.tinyH + orbPad
	b := sdl.Rect{X: g.cx - g.r - 14 - bw, Y: g.cy + g.r - h, W: bw, H: h}
	top := int32(56)
	if overGame {
		// Below the "GAME PAUSED" card in the top-left corner.
		top = screenHeight * 18 / 100
	}
	if b.Y < top {
		b.Y = top
	}
	if b.X < 8 {
		b.X = 8
	}
	g.bubble = b
	// The rows and the button below the text, in the same order as drawn.
	y := b.Y + orbPad + int32(len(g.titleLines))*fonts.bodyH
	if len(g.subLines) > 0 {
		y += 4 + int32(len(g.subLines))*fonts.smallH
	}
	if g.nRows > 0 {
		y += 10
		for i := 0; i < g.nRows; i++ {
			g.rows[i] = sdl.Rect{X: b.X + orbPad - 4, Y: y, W: b.W - 2*orbPad + 8, H: rowH}
			y += rowH + 6
		}
		y -= 6
	}
	if len(g.nudgeLines) > 0 {
		y += 10 + int32(len(g.nudgeLines))*fonts.smallH
	}
	if offer {
		y += 12
		w := tbxButtonWidth(fonts.small, g.offerLabel, 150)
		if typing {
			// The two stacked buttons share one width, measured with the
			// key in front, so moving the focus does not resize them.
			aKey := orbKeyName("A") + "  "
			w = max32(tbxButtonWidth(fonts.small, aKey+orbOfferLabel(orbOfferGroqKey), 150),
				tbxButtonWidth(fonts.small, aKey+orbTypeLabel, 150))
		}
		if w > b.W-2*orbPad {
			w = b.W - 2*orbPad
		}
		g.offer = sdl.Rect{X: b.X + orbPad, Y: y, W: w, H: btnH}
		y += btnH
		if typing {
			y += 8
			g.typeBtn = sdl.Rect{X: b.X + orbPad, Y: y, W: w, H: btnH}
			y += btnH
		}
	}
	g.hintY = y + 10
	return g
}

// voiceOrbRender draws the orb: its tick, then the bubble and the orb over
// everything but the virtual cursor. main.go calls it once a frame, after the
// screenshot capture, so a "take a screenshot" it ran shows the screen alone.
func voiceOrbRender(renderer *sdl.Renderer, config *Config) {
	// The picture of the screen a question may take, before the orb is on it
	// (voicescreen.go).
	voiceScreenCapture(renderer)
	// A Menu press still down is followed even while the orb is hidden: a
	// hold opens it.
	voiceOrbMenuTick(config)
	if voiceOrb.phase == orbHidden || renderer == nil {
		return
	}
	voiceOrbTick(config)
	if voiceOrb.phase == orbHidden {
		return
	}
	now := orbNow()
	vis := voiceOrbVisibility(now)
	if vis <= 0 {
		return
	}
	fonts, ok := orbLoadFonts(config)
	if !ok {
		return
	}
	g := voiceOrbLayout(config, fonts)
	voiceOrb.orbRect = sdl.Rect{X: g.cx - g.r - 6, Y: g.cy - g.r - 6, W: 2*g.r + 12, H: 2*g.r + 12}
	voiceOrb.bubbleRect = g.bubble
	voiceOrb.rowRects = g.rows
	voiceOrb.offerRect = g.offer
	voiceOrb.typeRect = g.typeBtn
	// A clip rect a screen left behind would cut the corner off.
	_ = renderer.SetClipRect(nil)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	voiceOrbDrawBubble(renderer, config, fonts, g, vis)
	voiceOrbDrawOrb(renderer, config, g, vis, now)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
}

// orbLoadFonts is the toolbox's fonts one step up the type scale: what Juka
// says (Heading, not Body), the line under it (Body) and the controls (Label)
// are read at a glance, often from a handheld held at arm's length. A role
// that does not load keeps the toolbox's size.
func orbLoadFonts(config *Config) (tbxFonts, bool) {
	f, ok := tbxLoadFonts(config)
	if !ok {
		return f, false
	}
	if font := FontForRole(config, TypeHeading); font != nil {
		f.body, f.bodyH = font, int32(font.Height())
	}
	if font := FontForRole(config, TypeBody); font != nil {
		f.small, f.smallH = font, int32(font.Height())
	}
	if font := FontForRole(config, TypeLabel); font != nil {
		f.tiny, f.tinyH = font, int32(font.Height())
	}
	return f, true
}

// orbTextAlpha steps the text's alpha in three stops while the bubble fades,
// so the text cache keeps three textures per line, not one a frame.
func orbTextAlpha(vis float64) uint8 {
	switch {
	case vis >= 0.85:
		return 255
	case vis >= 0.5:
		return 170
	}
	return 85
}

// orbToneStrip is the colour of the bubble's left edge for a tone.
func orbToneStrip(t tbxTone) (sdl.Color, bool) {
	switch t {
	case tbxToneWarn, tbxToneBad, tbxToneGood:
		return tbxToneColor(t), true
	case tbxToneAccent:
		return glassAccent(), true
	}
	return sdl.Color{}, false
}

// voiceOrbDrawBubble draws the glass card left of the orb: what it says, the
// line under it, the choices or the fix, and the controls.
func voiceOrbDrawBubble(renderer *sdl.Renderer, config *Config, fonts tbxFonts, g orbGeom, vis float64) {
	b := g.bubble
	if b.W <= 0 || b.H <= 0 {
		return
	}
	slide := int32((1 - vis) * 18)
	b.X += slide
	sheet := glassSheetFill()
	sheet.A = uint8(242 * vis)
	fillRoundedRect(renderer, b.X, b.Y, b.W, b.H, orbBubbleRadius, sheet)
	edge := glassSheetEdge()
	edge.A = uint8(float64(edge.A) * vis)
	strokeRoundedRect(renderer, b.X, b.Y, b.W, b.H, orbBubbleRadius, 1, edge)
	if strip, ok := orbToneStrip(voiceOrb.tone); ok && b.H > 24 {
		strip.A = uint8(255 * vis)
		fillRoundedRect(renderer, b.X, b.Y+12, 4, b.H-24, 2, strip)
	}
	if vis < 0.2 {
		return
	}
	ta := orbTextAlpha(vis)
	x := b.X + orbPad
	y := b.Y + orbPad
	for _, line := range g.titleLines {
		drawText(renderer, fonts.body, line, x, y, WithAlpha(ColorTextPrimary(), ta), textAlignLeft)
		y += fonts.bodyH
	}
	if len(g.subLines) > 0 {
		y += 4
		for _, line := range g.subLines {
			drawText(renderer, fonts.small, line, x, y, WithAlpha(ColorTextSecondary(), ta), textAlignLeft)
			y += fonts.smallH
		}
	}
	for i := 0; i < g.nRows && i < len(voiceOrb.choices); i++ {
		r := g.rows[i]
		r.X += slide
		focused := i == voiceOrb.cursor
		UIListRow(renderer, r, 10, focused, false)
		m := voiceOrb.choices[i]
		textY := r.Y + (r.H-fonts.bodyH)/2
		where := ""
		whereW := int32(0)
		if w := strings.TrimSpace(m.Target.Where); w != "" {
			where = ellipsize(fonts.small, w, r.W/3)
			whereW, _ = measureText(fonts.small, where)
		}
		titleW := r.W - 24 - whereW
		if whereW > 0 {
			titleW -= 12
		}
		col := ColorTextPrimary()
		if m.Target.Blocked != "" {
			col = ColorTextTertiary()
		}
		drawText(renderer, fonts.body, ellipsize(fonts.body, m.Target.Title, titleW), r.X+12, textY, WithAlpha(col, ta), textAlignLeft)
		if where != "" {
			drawText(renderer, fonts.small, where, r.X+r.W-12-whereW, r.Y+(r.H-fonts.smallH)/2,
				WithAlpha(ColorTextTertiary(), ta), textAlignLeft)
		}
	}
	if len(g.nudgeLines) > 0 {
		y += 10
		for _, line := range g.nudgeLines {
			drawText(renderer, fonts.small, line, x, y, WithAlpha(glassAccent(), ta), textAlignLeft)
			y += fonts.smallH
		}
	}
	if g.offer.W > 0 {
		r := g.offer
		r.X += slide
		// With "Type instead" under it, the focused one of the two is the
		// filled button.
		on := g.typeBtn.W <= 0 || !voiceOrb.typeFocus
		tbxDrawButton(renderer, config, fonts.small, r, g.offerLabel, on, on, false)
	}
	if g.typeBtn.W > 0 {
		r := g.typeBtn
		r.X += slide
		tbxDrawButton(renderer, config, fonts.small, r, g.typeLabel, voiceOrb.typeFocus, voiceOrb.typeFocus, false)
	}
	if g.hint != "" {
		hint := ellipsize(fonts.tiny, g.hint, b.W-2*orbPad)
		drawText(renderer, fonts.tiny, hint, x, g.hintY, WithAlpha(ColorTextTertiary(), ta), textAlignLeft)
	}
}

// orbLights are the orb's colours: magenta, blue, cyan and violet, the lights
// of Siri's sphere.
var orbLights = [4]sdl.Color{
	{R: 255, G: 64, B: 170, A: 255},
	{R: 64, G: 118, B: 255, A: 255},
	{R: 0, G: 210, B: 255, A: 255},
	{R: 156, G: 96, B: 255, A: 255},
}

// orbWarnLights tint the orb while it reports a problem.
var orbWarnLights = [4]sdl.Color{
	{R: 255, G: 168, B: 48, A: 255},
	{R: 255, G: 112, B: 64, A: 255},
	{R: 255, G: 206, B: 96, A: 255},
	{R: 255, G: 136, B: 24, A: 255},
}

// orbSquare is the square of side d centred on (x, y).
func orbSquare(x, y, d float64) sdl.Rect {
	s := int32(math.Round(d))
	if s < 1 {
		s = 1
	}
	return sdl.Rect{X: int32(math.Round(x)) - s/2, Y: int32(math.Round(y)) - s/2, W: s, H: s}
}

// voiceOrbEnergy is how lively the lights are (0..1) and how fast they turn:
// the voice drives them while the orb listens; thinking spins them.
func voiceOrbEnergy(t float64) (float64, float64) {
	switch voiceOrb.phase {
	case orbListening:
		e := math.Min(1, voiceOrb.shownLevel*16)
		return 0.12 + 0.88*e, 1.2 + 1.8*e
	case orbThinking:
		return 0.35 + 0.15*math.Sin(t*5), 3.4
	case orbConfirm:
		return 0.55, 2.0
	}
	return 0.18, 0.7
}

// voiceOrbDrawOrb draws the orb in the Juka AI look chosen in Settings →
// General → "Juka AI icon": the new lit sparkle disc (voiceOrbDrawSparkle) or
// the original glowing sphere (voiceOrbDrawClassic).
func voiceOrbDrawOrb(renderer *sdl.Renderer, config *Config, g orbGeom, vis float64, now uint64) {
	if chatAIIconClassic(config) {
		voiceOrbDrawClassic(renderer, g, vis, now)
		return
	}
	voiceOrbDrawSparkle(renderer, g, vis, now)
}

// voiceOrbDrawClassic draws the original sphere: a soft halo that swells with
// the voice, a dark glass ball, coloured lights circling inside it (added, so
// where they cross they burn white), a core that brightens as you speak, the
// glass rim, sparks circling it while it thinks and the countdown before a
// command runs.
func voiceOrbDrawClassic(renderer *sdl.Renderer, g orbGeom, vis float64, now uint64) {
	t := float64(now) / 1000
	lights := orbLights
	if voiceOrb.phase == orbAnswer && (voiceOrb.tone == tbxToneWarn || voiceOrb.tone == tbxToneBad) {
		lights = orbWarnLights
	}
	energy, speed := voiceOrbEnergy(t)
	r := float64(g.r)
	cx, cy := float64(g.cx), float64(g.cy)
	grow := 0.72 + 0.28*vis

	halo := glassMix(lights[0], lights[1], 0.5+0.5*math.Sin(t*0.8))
	homeGlowBlob(renderer, orbSquare(cx, cy, 2*r*(1.4+0.6*energy)*grow), halo, uint8((60+100*energy)*vis))

	fillCircle(renderer, g.cx, g.cy, g.r, sdl.Color{R: 10, G: 12, B: 26, A: uint8(232 * vis)})

	if glow := ambientGlowFor(renderer); glow != nil {
		_ = glow.SetBlendMode(sdl.BLENDMODE_ADD)
		for i, c := range lights {
			ph := float64(i) * math.Pi / 2
			ang := t*speed*(0.85+0.22*float64(i)) + ph
			orbit := r * (0.2 + 0.1*math.Sin(t*0.9+ph) + 0.12*energy)
			x := cx + math.Cos(ang)*orbit
			y := cy + math.Sin(ang*1.17)*orbit
			d := r * (1.3 + 0.5*energy + 0.12*math.Sin(t*2.1+ph)) * grow
			_ = glow.SetColorMod(c.R, c.G, c.B)
			_ = glow.SetAlphaMod(uint8((150 + 70*energy) * vis))
			rect := orbSquare(x, y, d)
			_ = renderer.Copy(glow, nil, &rect)
		}
		_ = glow.SetColorMod(255, 255, 255)
		_ = glow.SetAlphaMod(uint8((45 + 150*energy) * vis))
		core := orbSquare(cx, cy, r*(0.5+0.6*energy)*grow)
		_ = renderer.Copy(glow, nil, &core)
		if voiceOrb.phase == orbThinking {
			for i := 0; i < 3; i++ {
				ang := t*4.2 + float64(i)*2*math.Pi/3
				c := lights[i]
				_ = glow.SetColorMod(c.R, c.G, c.B)
				_ = glow.SetAlphaMod(uint8(230 * vis))
				spark := orbSquare(cx+math.Cos(ang)*r*0.98, cy+math.Sin(ang)*r*0.98, r*0.55)
				_ = renderer.Copy(glow, nil, &spark)
			}
		}
		_ = glow.SetBlendMode(sdl.BLENDMODE_BLEND)
		_ = glow.SetColorMod(255, 255, 255)
		_ = glow.SetAlphaMod(255)
	}

	strokeCircle(renderer, g.cx, g.cy, g.r, sdl.Color{R: 255, G: 255, B: 255, A: uint8(64 * vis)})
	homeGlowBlob(renderer, orbSquare(cx-r*0.32, cy-r*0.38, r*0.62), sdl.Color{R: 255, G: 255, B: 255, A: 255}, uint8(46*vis))
	voiceOrbDrawConfirmRing(renderer, g, vis, now)
}

// voiceOrbDrawSparkle draws the new Juka AI look for the orb: the lit gradient
// disc with the bold sparkle (chatDrawAIAvatar), alive with the voice. The
// halo swells with the level, the disc brightens a little as you speak, the
// gloss breathes and drifts, and three lights circle the rim (fast while it
// thinks). The disc keeps its exact size so the sparkle glyph bakes once in
// the icon atlas.
func voiceOrbDrawSparkle(renderer *sdl.Renderer, g orbGeom, vis float64, now uint64) {
	if renderer == nil || g.r <= 0 || vis <= 0 {
		return
	}
	t := float64(now) / 1000
	energy, speed := voiceOrbEnergy(t)
	r := float64(g.r)
	cx, cy := float64(g.cx), float64(g.cy)
	grow := 0.72 + 0.28*vis
	white := sdl.Color{R: 255, G: 255, B: 255, A: 255}
	accent := glassAccent()
	second := ColorAccentSecondary
	lights := [3]sdl.Color{accent, glassMix(accent, white, 0.5), second}
	if voiceOrb.phase == orbAnswer && (voiceOrb.tone == tbxToneWarn || voiceOrb.tone == tbxToneBad) {
		accent = orbWarnLights[0]
		second = orbWarnLights[1]
		lights = [3]sdl.Color{orbWarnLights[0], orbWarnLights[2], orbWarnLights[1]}
	}
	top := glassMix(accent, white, 0.30+0.12*energy)
	bottom := glassMix(accent, second, 0.45-0.08*energy)
	ink := chatAIAvatarInk(top, bottom)
	ink.A = uint8(255 * vis)
	top.A = uint8(float64(top.A) * vis)
	bottom.A = uint8(float64(bottom.A) * vis)

	homeGlowBlob(renderer, orbSquare(cx, cy, 2*r*(1.35+0.55*energy)*grow), accent, uint8((60+95*energy)*vis))

	disc := orbSquare(cx, cy, 2*r)
	chatFillGradientDisc(renderer, disc, top, bottom)

	if glossA := (42 + 26*math.Sin(t*1.7) + 30*energy) * vis; glossA > 0 {
		gx := cx - r*0.34 + math.Sin(t*1.3)*r*0.06
		gy := cy - r*0.38 + math.Cos(t*1.1)*r*0.05
		homeGlowBlob(renderer, orbSquare(gx, gy, 2*r*0.62), white, uint8(glossA))
	}
	chatStrokeRound(renderer, disc, g.r, WithAlpha(white, uint8(76*vis)))
	drawHomeGlyphTinted(renderer, "ai", orbSquare(cx, cy, 2*r*0.68), ink)

	if glow := ambientGlowFor(renderer); glow != nil {
		_ = glow.SetBlendMode(sdl.BLENDMODE_ADD)
		for i, c := range lights {
			ph := float64(i) * 2 * math.Pi / 3
			ang := t*speed*(0.85+0.22*float64(i)) + ph
			orbit := r * (1.02 + 0.10*math.Sin(t*0.9+ph) + 0.08*energy)
			x := cx + math.Cos(ang)*orbit
			y := cy + math.Sin(ang)*orbit
			d := r * (0.42 + 0.14*energy + 0.08*math.Sin(t*2.1+ph)) * grow
			_ = glow.SetColorMod(c.R, c.G, c.B)
			_ = glow.SetAlphaMod(uint8((150 + 80*energy) * vis))
			rect := orbSquare(x, y, d)
			_ = renderer.Copy(glow, nil, &rect)
		}
		_ = glow.SetBlendMode(sdl.BLENDMODE_BLEND)
		_ = glow.SetColorMod(255, 255, 255)
		_ = glow.SetAlphaMod(255)
	}
	voiceOrbDrawConfirmRing(renderer, g, vis, now)
}

// voiceOrbDrawConfirmRing draws the dots counting down before a command runs.
func voiceOrbDrawConfirmRing(renderer *sdl.Renderer, g orbGeom, vis float64, now uint64) {
	if voiceOrb.phase != orbConfirm {
		return
	}
	r := float64(g.r)
	cx, cy := float64(g.cx), float64(g.cy)
	left := float64(int64(voiceOrb.confirmAt)-int64(now)) / float64(voiceConfirmMs)
	if left < 0 {
		left = 0
	}
	const dots = 28
	lit := int(math.Ceil(left * dots))
	ring := r + 8
	dot := WithAlpha(glassAccent(), uint8(230*vis))
	for i := 0; i < lit && i < dots; i++ {
		ang := -math.Pi/2 + float64(i)/dots*2*math.Pi
		fillCircle(renderer, int32(math.Round(cx+math.Cos(ang)*ring)), int32(math.Round(cy+math.Sin(ang)*ring)), 2, dot)
	}
}
