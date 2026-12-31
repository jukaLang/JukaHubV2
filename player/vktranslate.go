package main

// vktranslate.go — the on-screen keyboard's Translate chip: JukaHub's AI puts
// the field into another language (aitranslate_text.go).
//
// The chip opens a list of every language the AI is asked for, then replaces
// the field with the translation. The old text is kept as the keyboard's undo
// text, so Ctrl+Z (or the undo chord) brings it back. Groq answers when the
// person has a key; without one the built-in offline model is asked, and with
// neither the toast names where to set one up.
//
// The request runs on a goroutine because a model takes seconds; the field, the
// toasts and the popup are the main thread's alone, so the goroutine only
// stores its answer and vkTranslatePoll — called from each frame's keyboard
// draw (vkui.go) — puts it in. A second press replaces the request, and a
// translation that finished after the field was edited another way is dropped
// rather than overwriting what the person typed.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	// vkTranslateTimeout is how long a translation may take: a model that has
	// not answered by then is not going to fill a keyboard field.
	vkTranslateTimeout = 60 * time.Second
)

// vkTr is the translation in flight and what came of the last one. mu guards
// the goroutine's writes; everything else is the main thread's.
var vkTr struct {
	mu      sync.Mutex
	seq     uint64
	running bool
	done    bool
	code    string
	src     string
	out     string
	err     string
	cancel  context.CancelFunc
	// last is the language the last translation went into: the picker opens on
	// it, and the toast names it.
	last string
}

// vkTranslateRunning reports whether a translation is in flight.
func vkTranslateRunning() bool {
	vkTr.mu.Lock()
	defer vkTr.mu.Unlock()
	return vkTr.running
}

// vkTranslatePressed is the Translate chip: check there is something to put
// into a language, that JukaHub has an AI to ask, then list the languages.
func vkTranslatePressed(config *Config) {
	text := vkCurrentText()
	// A press always answers: an empty field and a password field used to
	// return in silence, which made the chip look broken.
	if strings.TrimSpace(text) == "" {
		ShowToast("Type something to translate first", ToastKindInfo)
		return
	}
	if vkSecretTarget() {
		ShowToast("A password field is not translated", ToastKindInfo)
		return
	}
	if vkTranslateRunning() {
		ShowToast("Still translating…", ToastKindInfo)
		return
	}
	if !aiTranslateAvailable() {
		ShowToast(aiTranslateUnavailable(), ToastKindWarning)
		return
	}
	vkOpenTranslatePicker()
}

// vkOpenTranslatePicker lists the languages JukaHub's AI translates into, on
// the one last used (else JukaHub's own language), in a list that scrolls
// because it is longer than the sheet.
func vkOpenTranslatePicker() {
	vkTr.mu.Lock()
	cur := vkTr.last
	vkTr.mu.Unlock()
	if cur == "" {
		cur = uiLanguageCode()
	}
	vkPopup.open = true
	vkPopup.kind = vkPopupTranslate
	vkPopup.anchor = vkGeom.tools[vkToolTranslate]
	vkPopup.items = vkPopup.items[:0]
	vkPopup.focus = 0
	for i, l := range aiTextLangs {
		vkPopup.items = append(vkPopup.items, l.Native)
		if l.Code == cur || (l.Code == "en" && strings.HasPrefix(cur, "en-")) {
			vkPopup.focus = i
		}
	}
	vkPopup.replace = false
	vkPopup.base = "TRANS"
	vkPopup.first, vkPopup.window = 0, vkLangPopupRows
	vkLayoutPopup()
	vkPlay(PlayNavSound)
}

// vkTranslateCancel drops the translation in flight: the keyboard closed, so
// there is no field for it to land in. The goroutine's answer is ignored
// because its sequence no longer matches.
func vkTranslateCancel() {
	vkTr.mu.Lock()
	defer vkTr.mu.Unlock()
	if vkTr.cancel != nil {
		vkTr.cancel()
		vkTr.cancel = nil
	}
	vkTr.seq++
	vkTr.running, vkTr.done = false, false
	vkTr.out, vkTr.err = "", ""
}

// vkTranslateTo starts translating the field into the language whose native
// name the picker shows.
func vkTranslateTo(native string, config *Config) {
	code := ""
	for _, l := range aiTextLangs {
		if l.Native == native {
			code = l.Code
			break
		}
	}
	if code == "" {
		return
	}
	text := vkCurrentText()
	if strings.TrimSpace(text) == "" || vkSecretTarget() {
		return
	}
	if !aiTranslateAvailable() {
		ShowToast(aiTranslateUnavailable(), ToastKindWarning)
		return
	}
	vkTr.mu.Lock()
	vkTr.last = code
	vkTr.mu.Unlock()
	ShowToast("Translating to "+native+"…", ToastKindInfo)
	vkTranslateStart(text, code)
}

// vkTranslateStart asks the AI on a goroutine. A request already in flight is
// cancelled: the newest press is the one the person is waiting for.
func vkTranslateStart(text, code string) {
	ctx, cancel := context.WithTimeout(context.Background(), vkTranslateTimeout)
	vkTr.mu.Lock()
	if vkTr.cancel != nil {
		vkTr.cancel()
	}
	vkTr.seq++
	seq := vkTr.seq
	vkTr.cancel = cancel
	vkTr.running, vkTr.done = true, false
	vkTr.code, vkTr.src = code, text
	vkTr.out, vkTr.err = "", ""
	vkTr.mu.Unlock()
	go func() {
		out, err := aiTranslateText(ctx, text, code)
		cancel()
		vkTr.mu.Lock()
		defer vkTr.mu.Unlock()
		if seq != vkTr.seq {
			return // a newer press took over
		}
		vkTr.running, vkTr.done = false, true
		if err != nil {
			msg := err.Error()
			if errors.Is(err, errAITranslateUnavailable) {
				msg = aiTranslateUnavailable()
			}
			vkTr.err = msg
			return
		}
		vkTr.out = out
	}()
}

// vkTranslatePoll puts a finished translation into the field, on the thread
// that owns it. Called once per frame the keyboard draws.
func vkTranslatePoll(config *Config) {
	vkTr.mu.Lock()
	if !vkTr.done {
		vkTr.mu.Unlock()
		return
	}
	out, msg, code, src := vkTr.out, vkTr.err, vkTr.code, vkTr.src
	vkTr.done = false
	vkTr.out, vkTr.err = "", ""
	vkTr.mu.Unlock()
	if msg != "" {
		ShowToast(msg, ToastKindWarning)
		return
	}
	if strings.TrimSpace(out) == "" {
		ShowToast("The translation came back empty", ToastKindWarning)
		return
	}
	// The field may have been typed in while the AI worked: what the person
	// wrote wins over a translation of what was there before.
	if vkCurrentText() != src {
		ShowToast("The text changed while translating; the translation was dropped", ToastKindInfo)
		return
	}
	if !vkEnterTypesNewline() {
		// A one-line field (a search box, a URL): the answer's line breaks
		// would submit it or vanish half of it, as a paste's would.
		out = strings.TrimSpace(vkPasteReplacer.Replace(out))
	}
	vkUndoText = src
	vkTextSelected = false
	vkSetText(out, config)
	vkCaret = -1
	vkAfterEdit("")
	vkSuggestState.valid = false
	name := code
	for _, l := range aiTextLangs {
		if l.Code == code {
			name = l.Native
			break
		}
	}
	ShowToast("Translated to "+name, ToastKindSuccess)
}
