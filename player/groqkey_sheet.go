package main

// groqkey_sheet.go — Settings → General → the AI key, under "AI provider".
//
// The row used to be Groq's alone ("Groq API key", right under "Your name").
// JukaHub takes OpenAI, Claude, Google Gemini, Qwen, OpenRouter, DeepSeek and
// Mistral keys now (aiproviders.go), so General asks which provider answers
// and this row edits that provider's key: its label, its console page and its
// stored setting follow the choice.
//
// A on it opens a sheet of ways to give JukaHub the key, as the VPN
// configuration row does (vpn.go):
//
//   - Paste it from your phone: a full-screen QR code that opens the Phone
//     Companion at its Groq key card (companion_phonecard.go) — Groq's key
//     only, because that is the page the phone has.
//   - Type or paste it here: the keyboard's own key field (vksettings.go). It
//     starts empty and saves on submit only; its Paste chip, L1+Y and Ctrl+V
//     paste what this device copied.
//   - Get a key: the provider's console in the browser (Windows).
//   - Remove the key, once one is saved, behind a confirmation.
//
// Voice typing, voice commands and spoken replies stay on Groq's speech
// endpoints, so its key is still entered in Settings → Voice & AI even when
// another provider answers; the sheet says where when it is not Groq's turn.
//
// The key itself is never shown: the row and the sheet name its last four
// characters (aiKeyHint).

import (
	"runtime"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// groqKeyRowID is the General row's id: search results and the Chat
	// banner's "Add key" land on it. It stayed the same when the row grew a
	// provider, so those links keep working.
	groqKeyRowID = "aiKey"
	// aiProviderRowID is the row above it, the provider choice.
	aiProviderRowID = "aiProvider"
	// groqKeyPendingMS bounds how long a request to open the sheet waits for
	// Settings to come up (groqKeyHubEnter).
	groqKeyPendingMS = 5000
	// groqConsoleKeysURL is the page of Groq's console that hands out keys.
	groqConsoleKeysURL = "https://console.groq.com/keys"
)

// groqKeyPendingAt is when a screen outside Settings asked for the key's
// sheet (0 = nobody). Main thread only.
var groqKeyPendingAt uint64

// groqProvider is Groq's entry: the default provider and the one whose key
// voice typing and spoken replies use.
func groqProvider() aiProvider {
	p, _ := aiProviderFor(aiGroqID)
	return p
}

// aiProviderRow is General's choice of the service that answers.
func aiProviderRow() setRow {
	return setRow{
		ID: aiProviderRowID, Label: "AI provider", Kind: setKindChoice,
		Detail: func(*Config) string {
			p := aiProviderNow()
			return p.Name + " answers Juka AI, voice answers and translation · its key is the row below"
		},
		Options:    aiProviderRowOptions,
		Current:    aiProviderIndex,
		Choose:     aiProviderChoose,
		Sheet:      aiProviderRowOptions,
		SheetValue: func(*Config) string { return aiProviderNow().ID },
		SheetTitle: "AI provider",
	}
}

// aiProviderRowOptions is aiProviderOptions as the row wants it.
func aiProviderRowOptions(*Config) []setOption { return aiProviderOptions() }

// aiProviderOptions lists every provider, Groq first.
func aiProviderOptions() []setOption {
	out := make([]setOption, 0, len(aiProviderList))
	for _, p := range aiProviderList {
		out = append(out, setOption{Value: p.ID, Label: p.Name, Note: p.KeyNote})
	}
	return out
}

// aiProviderIndex is the chosen provider's place in the list.
func aiProviderIndex(*Config) int {
	p := aiProviderNow()
	for i, cand := range aiProviderList {
		if cand.ID == p.ID {
			return i
		}
	}
	return 0
}

// aiProviderChoose stores the choice. Keys already saved stay where they are:
// switching back to a provider finds its key again.
func aiProviderChoose(c *Config, value string) {
	p, ok := aiProviderFor(value)
	if !ok {
		p = groqProvider()
	}
	setStoreString(c, aiProviderSetting, p.ID)
	if p.ID == aiPerchanceID {
		// Perchance has no key page of its own: the key is the browser's
		// verified userKey, and it expires, so say where it comes from.
		if hint := aiKeyHintFor(p); hint != "" {
			setToast("AI provider: Perchance · user key saved " + hint)
		} else {
			setToast("AI provider: Perchance · open perchance.org/ai-text-generator, generate once, copy its user key below")
		}
		return
	}
	if hint := aiKeyHintFor(p); hint != "" {
		setToast("AI provider: " + p.Name + " · key saved " + hint)
		return
	}
	setToast("AI provider: " + p.Name + " · add its key below")
}

// groqKeyRow is the General row: the answering provider's key. Its label stays
// provider-neutral because the Settings catalogue is built once, before the
// choice may be known; the provider's name is the first thing its live detail
// line says, which is also what search reads.
func groqKeyRow() setRow {
	return setRow{
		ID: groqKeyRowID, Label: "AI API key", Kind: setKindAction,
		Detail: groqKeyRowDetail,
		Value:  groqKeyRowValue,
		Open:   groqKeyOpenSheet,
	}
}

// groqKeyRowValue is the row's read-out: the key's last four characters,
// never the key.
func groqKeyRowValue(c *Config) string {
	if hint := aiKeyHintFor(aiProviderNow()); hint != "" {
		return "Saved · " + hint
	}
	if problem := aiKeyProblem(c, aiProviderNow()); problem != "" {
		return "Needs entering again"
	}
	return "Not set"
}

// groqKeyRowDetail is the line under the label. Search reads it too, so it
// names what the key is for ("Juka AI", "voice typing").
func groqKeyRowDetail(c *Config) string {
	p := aiProviderNow()
	if aiKeyHintFor(p) != "" {
		return p.Name + " · Juka AI in Chat, voice answers, translation and the device tools use it"
	}
	if problem := aiKeyProblem(c, p); problem != "" {
		return p.Name + " · " + problem
	}
	if p.ID == aiGroqID {
		return "Groq · for Juka AI and voice typing: paste it from your phone or type it"
	}
	if p.ID == aiPerchanceID {
		return "Perchance · free AI: on a PC, open perchance.org/ai-text-generator and copy userKey from F12 → Network → verifyUser"
	}
	return p.Name + " · for Juka AI and voice answers: type or paste it; voice typing keeps the Groq key"
}

// groqKeyOpenSheet lists the ways to give JukaHub the key. The handheld puts
// the phone first (typing a long key with a pad is the slow way); a PC puts
// the keyboard first, where Ctrl+V pastes a copied key at once.
func groqKeyOpenSheet(c *Config) {
	p := aiProviderNow()
	phone := setOption{Value: "phone", Label: "Paste it from your phone",
		Note: "Scan a code: your phone opens the key field, you paste and tap Save"}
	typed := setOption{Value: "type", Label: "Type or paste it here", Note: groqKeyTypeNote()}
	// The phone's page is Groq's key card, so only Groq has that way in.
	opts := []setOption{typed}
	if p.ID == aiGroqID {
		if setHandheld() {
			opts = []setOption{phone, typed}
		} else {
			opts = []setOption{typed, phone}
		}
	}
	if runtime.GOOS == "windows" {
		opts = append(opts, setOption{Value: "get", Label: "Get a key", Note: p.KeyNote})
	}
	note := p.KeyNote + " · answers Juka AI in Chat, voice answers and translation"
	if p.ID == aiPerchanceID {
		note = p.KeyNote + " · free, but the user key expires: copy a fresh one when Perchance asks"
	}
	if p.ID != aiGroqID {
		opts = append(opts, setOption{Value: "groq", Label: "Set the Groq key (voice typing)",
			Note: "Listening, spoken replies and the wake word use Groq's key, whichever provider answers"})
		note += " · voice typing still uses the Groq key"
	}
	if hint := aiKeyHintFor(p); hint != "" {
		opts = append(opts, setOption{Value: "test", Label: "Test connection",
			Note: "Send a tiny test message to check " + p.Name + " answers"})
		opts = append(opts, setOption{Value: "remove", Label: "Remove the key",
			Note: p.Name + " stops answering until a new key is saved"})
		note = "Saved · " + hint + " · a new key replaces it"
	}
	setSheetOpen(&setHub.sheet, p.KeyLabel, note, opts, "", func(value string) {
		groqKeyAction(c, value)
	})
}

// groqKeyTypeNote says how pasting works on this device.
func groqKeyTypeNote() string {
	if setHandheld() {
		return "The on-screen keyboard; its Paste chip pastes what you copied here"
	}
	return "Ctrl+V pastes a key you copied; Enter saves it"
}

// groqKeyAction runs the sheet's choice.
func groqKeyAction(c *Config, value string) {
	p := aiProviderNow()
	switch value {
	case "phone":
		groqKeyFromPhone()
	case "type":
		vkOpenGroqKeyKeyboard()
	case "groq":
		vkOpenGroqKeyKeyboardFor(groqProvider())
	case "test":
		aiTestStart(c)
	case "get":
		if err := openExternalURL(p.KeyURL); err != nil {
			setToast("Open " + p.KeyURL + " in a browser")
			return
		}
		if p.ID == aiPerchanceID {
			setToast("Generate once on that page, then copy its user key from the browser's site data into Settings")
			return
		}
		setToast("Create a key on " + p.Name + "'s page, copy it, then paste it here")
	case "remove":
		setSheetOpen(&setHub.sheet, "Remove the "+p.Name+" key?", p.Name+" stops answering until a new key is saved",
			[]setOption{{Value: "keep", Label: "Keep it"}, {Value: "remove", Label: "Remove"}}, "keep",
			func(choice string) {
				if choice == "remove" {
					groqKeyRemove(c)
				}
			})
	}
}

// groqKeyFromPhone shows the code that opens the companion's key card.
func groqKeyFromPhone() {
	phoneCardOpen(phoneCardGroq, "Paste your Groq key from your phone",
		"Scan it, paste the key and tap Save on handheld")
}

// groqKeyRemove clears the answering provider's key.
func groqKeyRemove(c *Config) {
	if c == nil {
		return
	}
	p := aiProviderNow()
	removed := false
	for _, key := range aiKeySettingNames(p) {
		if v, _ := c.Variables.Custom[key].(string); strings.TrimSpace(v) != "" {
			vkSetCustom(c, key, "")
			removed = true
		}
	}
	if !removed {
		setToast("No " + p.Name + " key was saved")
		return
	}
	if p.ID == aiPerchanceID {
		// The generator may have handed back a fresher key; a removed key
		// must not keep answering from memory.
		aiPerchanceForgetFreshKey()
	}
	setToast(p.Name + " key removed")
}

// groqKeyOpenFromAnywhere takes the user to the key's row with its sheet open:
// the Chat banner's "Add key" (chatinput.go). Inside Settings the sheet opens
// at once; elsewhere it opens when Settings comes up (groqKeyHubEnter). A
// setup without the Settings screen gets the key field itself.
func groqKeyOpenFromAnywhere(c *Config) {
	if c == nil {
		return
	}
	if setIsHubScene(setHubSceneName(c)) {
		setOpenSettingRow(c, "general", groqKeyRowID, "")
		groqKeyOpenSheet(c)
		return
	}
	if sceneIndexExact(c, "Settings") < 0 {
		PlayActivateSound()
		vkOpenGroqKeyKeyboard()
		return
	}
	groqKeyPendingAt = sdl.GetTicks64()
	setOpenSettingRow(c, "general", groqKeyRowID, "")
}

// groqKeyHubEnter opens the sheet on the Settings visit groqKeyOpenFromAnywhere
// asked for, once its row has the focus (setui.go setHubEnter calls it). A
// request older than groqKeyPendingMS is dropped: it must not open the sheet
// on some later visit.
func groqKeyHubEnter(c *Config) {
	at := groqKeyPendingAt
	if at == 0 {
		return
	}
	groqKeyPendingAt = 0
	if sdl.GetTicks64()-at > groqKeyPendingMS || !setHub.inPane {
		return
	}
	if setHub.row < 0 || setHub.row >= len(setHub.rows) || setHub.rows[setHub.row].ID != groqKeyRowID {
		return
	}
	groqKeyOpenSheet(c)
}
