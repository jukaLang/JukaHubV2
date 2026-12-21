package main

// telegram_ui.go — the Telegram screen.
//
// One full-screen tbx scene for the Telegram account: setup (API ID and hash
// from my.telegram.org), phone sign-in, the login code, the two-step password,
// then the chat list, joining people and chats by username or invite link, and
// reading and sending messages. The network work is in telegram_backend.go.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const telegramSceneName = "Telegram"

type telegramScene struct{ sceneBase }

func (telegramScene) render(r *sdl.Renderer, c *Config) bool {
	telegramRenderScreen(r, c)
	return true
}

func (telegramScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return tbxDispatch(c, tbxKeyAction(e), telegramSceneAction)
}

func (telegramScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), telegramSceneAction)
}

func init() { registerScene(telegramScene{sceneBase{name: telegramSceneName}}) }

// telegramOpenScreen opens the Telegram screen. Cross-area contract: the Main
// tab card and Home search call it.
func telegramOpenScreen(config *Config) {
	tbxOpenScene(config, telegramSceneName)
	telegramEnsureStarted(config)
}

// ── Rows ──────────────────────────────────────────────────────────────────

type telegramRow struct {
	id      string
	section string
	spec    tbxRowSpec
	run     func(*Config)
}

func telegramNoticeRow(rows *[]telegramRow) {
	if strings.TrimSpace(telegramUI.notice) == "" {
		return
	}
	*rows = append(*rows, telegramRow{
		id:   "notice",
		spec: tbxRowSpec{icon: "info", title: "Message", subtitle: telegramUI.notice},
		run:  func(*Config) { telegramUI.notice = "" },
	})
}

func telegramCredsRows(c *Config, rows *[]telegramRow, includeContinue bool) {
	apiID, apiHash, phone := telegramCredentials(c)
	idSub := "Not set — get one at my.telegram.org"
	idPill := "Set"
	if apiID > 0 {
		idSub = "Saved as " + strconv.Itoa(apiID)
		idPill = "Edit"
	}
	*rows = append(*rows, telegramRow{
		id:      "apiid",
		section: "Telegram account",
		spec:    tbxRowSpec{icon: "settings", title: "Telegram API ID", subtitle: idSub, pill: idPill, tone: tbxToneAccent},
		run:     telegramPromptAPIID,
	})
	hashSub := "Not set — from my.telegram.org"
	hashPill := "Set"
	if apiHash != "" {
		hashSub = "Saved (encrypted on this device)"
		hashPill = "Edit"
	}
	*rows = append(*rows, telegramRow{
		id:      "apihash",
		section: "",
		spec:    tbxRowSpec{icon: "shield", title: "Telegram API hash", subtitle: hashSub, pill: hashPill, tone: tbxToneAccent},
		run:     telegramPromptAPIHash,
	})
	phoneSub := "With country code, like +1 555 123 4567"
	phonePill := "Set"
	if phone != "" {
		phoneSub = phone
		phonePill = "Edit"
	}
	*rows = append(*rows, telegramRow{
		id:      "phone",
		section: "",
		spec:    tbxRowSpec{icon: "user", title: "Phone number", subtitle: phoneSub, pill: phonePill, tone: tbxToneNeutral},
		run:     telegramPromptPhone,
	})
	*rows = append(*rows, telegramRow{
		id:      "help",
		section: "Getting started",
		spec:    tbxRowSpec{icon: "link", title: "Where do I get API ID and hash?", subtitle: "Open my.telegram.org and create an application"},
		run:     telegramShowHelp,
	})
	if includeContinue {
		ready := apiID > 0 && apiHash != ""
		sub := "Sign in with your Telegram account"
		if !ready {
			sub = "Set the API ID and API hash first"
		}
		spec := tbxRowSpec{icon: "chat", title: "Continue", subtitle: sub, pill: "Next", tone: tbxToneAccent, dim: !ready}
		*rows = append(*rows, telegramRow{
			id:      "continue",
			section: "",
			spec:    spec,
			run: func(c *Config) {
				if !telegramCredsComplete(c) {
					telegramUINotice("Set your Telegram API ID and API hash first.")
					return
				}
				if telegramSessionExists() {
					telegramStartConnection(c)
					return
				}
				telegramUI.stage = telegramStageLogin
				telegramUI.notice = ""
				telegramUI.nav.scroll = 0
				telegramUI.nav.focus = "sendcode"
			},
		})
	}
}

func telegramBuildRows(c *Config) []telegramRow {
	rows := make([]telegramRow, 0, 60)
	telegramNoticeRow(&rows)
	switch telegramUI.stage {
	case telegramStageSetup, "":
		telegramCredsRows(c, &rows, true)
	case telegramStageConnecting:
		rows = append(rows, telegramRow{
			id:   "connecting",
			spec: tbxRowSpec{icon: "sync", title: "Connecting to Telegram", subtitle: "Checking your saved session…", pill: "Please wait", tone: tbxToneAccent, dim: true},
			run:  func(*Config) {},
		})
	case telegramStageLogin:
		telegramCredsRows(c, &rows, false)
		_, _, phone := telegramCredentials(c)
		sub := "Telegram sends a login code to your app or by SMS"
		if phone == "" {
			sub = "Set your phone number first"
		} else if telegramUI.busy {
			sub = "Sending the code…"
		}
		rows = append(rows, telegramRow{
			id:      "sendcode",
			section: "",
			spec:    tbxRowSpec{icon: "chat", title: "Send login code", subtitle: sub, pill: "Send", tone: tbxToneAccent, dim: telegramUI.busy},
			run: func(c *Config) {
				if _, _, phone := telegramCredentials(c); phone == "" {
					telegramPromptPhone(c)
					return
				}
				telegramSendCodeAsync(c)
			},
		})
	case telegramStageCode:
		sub := telegramUI.codeHint
		if sub == "" {
			sub = "Telegram sent you a login code"
		}
		if telegramUI.busy {
			sub = "Checking the code…"
		}
		rows = append(rows, telegramRow{
			id:      "code",
			section: "Sign in",
			spec:    tbxRowSpec{icon: "shield", title: "Enter login code", subtitle: sub, pill: "Enter", tone: tbxToneAccent, dim: telegramUI.busy},
			run: func(c *Config) {
				if telegramUI.busy {
					return
				}
				tbxOpenPrompt("Telegram login code", "The code Telegram sent you", "", func(text string) {
					code := strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(text))
					if code == "" {
						telegramUINotice("Enter the code Telegram sent you.")
						return
					}
					telegramSubmitCodeAsync(c, code)
				})
			},
		})
		rows = append(rows, telegramRow{
			id:   "resend",
			spec: tbxRowSpec{icon: "sync", title: "Send the code again", subtitle: "Get a fresh login code", dim: telegramUI.busy},
			run:  func(c *Config) { telegramSendCodeAsync(c) },
		})
		rows = append(rows, telegramRow{
			id:   "changephone",
			spec: tbxRowSpec{icon: "user", title: "Use another phone number", subtitle: "Go back and change the number"},
			run: func(*Config) {
				telegramUI.stage = telegramStageLogin
				telegramUI.busy = false
				telegramUI.notice = ""
				telegramUI.codeHash = ""
				telegramUI.codeHint = ""
				telegramUI.nav.scroll = 0
				telegramUI.nav.focus = "phone"
			},
		})
		rows = append(rows, telegramRow{
			id:      "credentials",
			section: "Telegram account",
			spec:    tbxRowSpec{icon: "settings", title: "API credentials", subtitle: "Change the API ID, API hash or phone"},
			run: func(*Config) {
				telegramUI.stage = telegramStageSetup
				telegramUI.notice = ""
				telegramUI.nav.scroll = 0
				telegramUI.nav.focus = "apiid"
			},
		})
	case telegramStagePassword:
		sub := "Your account has two-step verification"
		if telegramUI.busy {
			sub = "Checking the password…"
		}
		rows = append(rows, telegramRow{
			id:      "password",
			section: "Sign in",
			spec:    tbxRowSpec{icon: "shield", title: "Two-step verification password", subtitle: sub, pill: "Enter", tone: tbxToneAccent, dim: telegramUI.busy},
			run: func(c *Config) {
				if telegramUI.busy {
					return
				}
				tbxOpenSecretPrompt("Telegram password", "Your two-step verification password", func(text string) {
					if strings.TrimSpace(text) == "" {
						telegramUINotice("Enter your two-step verification password.")
						return
					}
					telegramSubmitPasswordAsync(c, text)
				})
			},
		})
		rows = append(rows, telegramRow{
			id:   "changephone",
			spec: tbxRowSpec{icon: "user", title: "Use another phone number", subtitle: "Go back and sign in with a different number"},
			run: func(*Config) {
				telegramUI.stage = telegramStageLogin
				telegramUI.busy = false
				telegramUI.notice = ""
				telegramUI.nav.scroll = 0
				telegramUI.nav.focus = "phone"
			},
		})
	case telegramStageReady:
		if telegramUI.inChat {
			chat := telegramUI.active
			rows = append(rows, telegramRow{
				id:      "send",
				section: chat.Title,
				spec:    tbxRowSpec{icon: "chat", title: "Send a message", subtitle: "Write to " + chat.Title, pill: "Write", tone: tbxToneAccent, dim: telegramUI.busy},
				run: func(c *Config) {
					if telegramUI.busy {
						return
					}
					title := telegramUI.active.Title
					tbxOpenPrompt("Message to "+title, "Type a message", "", func(text string) {
						telegramSendMessageAsync(c, text)
					})
				},
			})
			rows = append(rows, telegramRow{
				id:   "reload",
				spec: tbxRowSpec{icon: "sync", title: "Refresh messages", subtitle: "Load the newest messages", dim: telegramUI.busy},
				run:  func(*Config) { telegramReloadMessagesAsync(telegramUI.active) },
			})
			rows = append(rows, telegramRow{
				id:   "backchats",
				spec: tbxRowSpec{icon: "chat", title: "Back to chats", subtitle: "Recent conversations"},
				run: func(*Config) {
					telegramUI.inChat = false
					telegramUI.nav.scroll = 0
					telegramUI.nav.focus = "chat:" + telegramUI.active.Key
				},
			})
			if len(telegramUI.messages) == 0 {
				rows = append(rows, telegramRow{
					id:      "nomsg",
					section: "Messages",
					spec:    tbxRowSpec{icon: "chat", title: "No messages yet", subtitle: "Send the first message", dim: true},
					run:     func(*Config) {},
				})
			} else {
				for i, m := range telegramUI.messages {
					msg := m
					title := msg.Sender + " · " + telegramFormatTime(msg.Date)
					if msg.Out {
						title = "You · " + telegramFormatTime(msg.Date)
					}
					section := "Messages"
					if i > 0 {
						section = ""
					}
					rows = append(rows, telegramRow{
						id:      "msg:" + strconv.Itoa(i),
						section: section,
						spec:    tbxRowSpec{icon: "chat", title: title, subtitle: strings.ReplaceAll(msg.Text, "\n", " ")},
						run: func(c *Config) {
							tbxOpenSheet(c, tbxSheetSpec{
								title:    msg.Sender,
								subtitle: telegramFormatTime(msg.Date),
								icon:     "chat",
								body:     msg.Text,
								buttons:  []tbxSheetButton{{label: "Close", primary: true}},
							})
						},
					})
				}
			}
		} else {
			rows = append(rows, telegramRow{
				id:      "join",
				section: "Telegram",
				spec:    tbxRowSpec{icon: "chat", title: "Join a person or chat", subtitle: "Username, @name, t.me/name or an invite link", pill: "Join", tone: tbxToneAccent, dim: telegramUI.busy},
				run: func(c *Config) {
					if telegramUI.busy {
						return
					}
					tbxOpenPrompt("Join on Telegram", "@username or t.me/+invite", "", func(text string) {
						if strings.TrimSpace(text) == "" {
							return
						}
						telegramJoinAsync(c, text)
					})
				},
			})
			rows = append(rows, telegramRow{
				id:   "refresh",
				spec: tbxRowSpec{icon: "sync", title: "Refresh chats", subtitle: "Reload your recent conversations", dim: telegramUI.busy},
				run:  func(c *Config) { telegramRefreshChatsAsync(c) },
			})
			rows = append(rows, telegramRow{
				id:   "signout",
				spec: tbxRowSpec{icon: "exit", title: "Sign out", subtitle: "Remove the saved Telegram session from this device"},
				run:  telegramConfirmSignOut,
			})
			if len(telegramUI.chats) == 0 {
				rows = append(rows, telegramRow{
					id:      "nochats",
					section: "Chats",
					spec:    tbxRowSpec{icon: "chat", title: "No chats yet", subtitle: "Join a person or chat above to start", dim: true},
					run:     func(*Config) {},
				})
			} else {
				for i, chat := range telegramUI.chats {
					ch := chat
					section := "Chats"
					if i > 0 {
						section = ""
					}
					icon := "chat"
					if ch.Kind == "user" {
						icon = "user"
					}
					spec := tbxRowSpec{icon: icon, title: ch.Title, subtitle: ch.Sub}
					if ch.Unread > 0 {
						spec.pill = strconv.Itoa(ch.Unread)
						spec.tone = tbxToneAccent
					}
					rows = append(rows, telegramRow{
						id:      "chat:" + ch.Key,
						section: section,
						spec:    spec,
						run: func(*Config) {
							if telegramUI.busy {
								return
							}
							telegramOpenChatAsync(ch)
						},
					})
				}
			}
		}
	}
	return rows
}

func telegramFindRow(rows []telegramRow, id string) (telegramRow, bool) {
	for _, r := range rows {
		if r.id == id {
			return r, true
		}
	}
	return telegramRow{}, false
}

// ── Render ────────────────────────────────────────────────────────────────

func telegramHeaderStatus() (string, sdl.Color) {
	if telegramUI.busy {
		return "Working…", glassAccent()
	}
	switch telegramUI.stage {
	case telegramStageConnecting:
		return "Connecting…", glassAccent()
	case telegramStageReady:
		if telegramUI.inChat && telegramUI.active.Title != "" {
			return telegramUI.active.Title, glassAccent()
		}
		if telegramUI.username != "" {
			return "@" + telegramUI.username, glassAccent()
		}
		if telegramUI.title != "" {
			return telegramUI.title, glassAccent()
		}
		return "Signed in", ToastWarnInk()
	case telegramStageCode:
		return "Enter code", ToastWarnInk()
	case telegramStagePassword:
		return "Password needed", ToastWarnInk()
	case telegramStageLogin:
		return "Not signed in", ColorTextTertiary()
	default:
		return "Set up", ToastWarnInk()
	}
}

func telegramRenderScreen(renderer *sdl.Renderer, config *Config) {
	if telegramUI.visit.begin() {
		if telegramUI.nav.focus == "" && telegramUI.stage != telegramStageReady {
			telegramUI.nav.scroll = 0
		}
	}
	status, tone := telegramHeaderStatus()
	header := tbxHeader("Telegram", "Sign in, join chats and people, and send messages", "chat", status, tone)
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	frame := tbxBeginFrame(renderer, config, header)
	body := frame.bodyRect()
	nav := &telegramUI.nav
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	top := body.Y - nav.scroll
	x, w := frame.x, frame.w
	y := int32(0)
	rowH := tbxRowHeight(fonts)
	rows := telegramBuildRows(config)
	lastSection := "\x00"
	for i, r := range rows {
		if r.section != "" && r.section != lastSection {
			if y > 0 {
				y += 14
			}
			tbxDrawSection(renderer, config, r.section, "", x, top+y, w)
			y += tbxSectionHeight
			lastSection = r.section
		}
		rect := sdl.Rect{X: x, Y: y, W: w, H: rowH}
		screen := rect
		screen.Y += top
		tbxDrawRow(renderer, config, fonts, screen, r.spec, nav.focused(r.id))
		nav.add(r.id, rect, i, r.spec.dim)
		y += rowH + 8
	}
	nav.extend(y)
	tbxUnclip(renderer)
	nav.end()
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	tbxEndFrame(renderer, config)
}

// ── Input ─────────────────────────────────────────────────────────────────

func telegramSceneAction(config *Config, act tbxAction) bool {
	nav := &telegramUI.nav
	switch act {
	case tbxActConfirm:
		if nav.focus == "" {
			return false
		}
		rows := telegramBuildRows(config)
		r, ok := telegramFindRow(rows, nav.focus)
		if !ok || r.spec.dim {
			return false
		}
		PlayActivateSound()
		if r.run != nil {
			r.run(config)
		}
		return true
	case tbxActX:
		switch telegramUI.stage {
		case telegramStageReady:
			PlayActivateSound()
			if telegramUI.inChat {
				rows := telegramBuildRows(config)
				if r, ok := telegramFindRow(rows, "send"); ok && r.run != nil {
					r.run(config)
				}
			} else {
				rows := telegramBuildRows(config)
				if r, ok := telegramFindRow(rows, "join"); ok && r.run != nil {
					r.run(config)
				}
			}
			return true
		case telegramStageCode:
			PlayActivateSound()
			telegramSendCodeAsync(config)
			return true
		}
		return false
	case tbxActY:
		switch telegramUI.stage {
		case telegramStageReady:
			PlayActivateSound()
			if telegramUI.inChat {
				telegramReloadMessagesAsync(telegramUI.active)
			} else {
				telegramRefreshChatsAsync(config)
			}
			return true
		case telegramStageCode:
			PlayActivateSound()
			telegramSendCodeAsync(config)
			return true
		}
		return false
	case tbxActBack:
		if telegramUI.inChat {
			PlayBackSound()
			telegramUI.inChat = false
			telegramUI.nav.scroll = 0
			telegramUI.nav.focus = "chat:" + telegramUI.active.Key
			return true
		}
		return false
	}
	return tbxNavAction(nav, act)
}

func telegramSceneClick(mx, my int32, config *Config) bool {
	it, ok := telegramUI.nav.hit(mx, my)
	if !ok {
		return false
	}
	telegramUI.nav.focus = it.id
	rows := telegramBuildRows(config)
	r, ok := telegramFindRow(rows, it.id)
	if !ok || r.spec.dim {
		return true
	}
	PlayActivateSound()
	if r.run != nil {
		r.run(config)
	}
	return true
}

func telegramSceneHints() []FooterHint {
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Select"}}
	switch telegramUI.stage {
	case telegramStageReady:
		if telegramUI.inChat {
			hints = append(hints, FooterHint{Button: "X", Label: "Message"}, FooterHint{Button: "Y", Label: "Refresh"})
		} else {
			hints = append(hints, FooterHint{Button: "X", Label: "Join"}, FooterHint{Button: "Y", Label: "Refresh"})
		}
	case telegramStageCode:
		hints = append(hints, FooterHint{Button: "Y", Label: "Resend"})
	}
	return append(hints, FooterHint{Button: "B", Label: "Back"})
}

// ── Prompts and sheets ────────────────────────────────────────────────────

func telegramPromptAPIID(config *Config) {
	apiID, _, _ := telegramCredentials(config)
	seed := ""
	if apiID > 0 {
		seed = strconv.Itoa(apiID)
	}
	tbxOpenPrompt("Telegram API ID", "Numbers from my.telegram.org", seed, func(text string) {
		text = strings.TrimSpace(text)
		n, err := strconv.Atoi(text)
		if err != nil || n <= 0 || len(text) > 12 {
			telegramUINotice("The API ID is a number, like 12345678. Get it at my.telegram.org.")
			return
		}
		telegramSaveSetting(config, telegramKeyAPIID, strconv.Itoa(n))
		telegramUI.notice = ""
	})
}

func telegramPromptAPIHash(config *Config) {
	tbxOpenSecretPrompt("Telegram API hash", "The 32-character hash from my.telegram.org", func(text string) {
		hash := strings.TrimSpace(text)
		if len(hash) < 16 {
			telegramUINotice("The API hash is the long code from my.telegram.org.")
			return
		}
		enc, err := EncryptAPIToken(hash, telegramCodeSessionKey)
		if err != nil {
			telegramUINotice("Could not save the API hash on this device.")
			return
		}
		telegramSaveSetting(config, telegramKeyAPIHash, enc)
		telegramUI.notice = ""
	})
}

func telegramPromptPhone(config *Config) {
	_, _, phone := telegramCredentials(config)
	tbxOpenPrompt("Telegram phone number", "+1 555 123 4567", phone, func(text string) {
		clean := cleanTelegramPhone(text)
		if !telegramPhoneValid(clean) {
			telegramUINotice("That phone number is not valid. Use the country code, like +1 555 123 4567.")
			return
		}
		telegramSaveSetting(config, telegramKeyPhone, clean)
		telegramUI.phone = clean
		telegramUI.notice = ""
	})
}

func telegramShowHelp(config *Config) {
	tbxOpenSheet(config, tbxSheetSpec{
		title:    "Telegram API credentials",
		subtitle: "JukaHub uses its own Telegram app ID",
		icon:     "chat",
		body: "## Get API ID and hash\n" +
			"1. Open my.telegram.org/apps in a browser.\n" +
			"2. Sign in with your Telegram phone number.\n" +
			"3. Create an application with any name (for example JukaHub).\n" +
			"4. Copy the App api_id and App api_hash into the fields on this screen.\n\n" +
			"## Sign in\n" +
			"Use your own Telegram account: your phone number in full international form (with the country code), the login code Telegram sends you, and your two-step password if you have one.\n\n" +
			"## Privacy\n" +
			"The API hash is stored encrypted in jukauser.json. The login session is stored in JukaHub's app data folder on this device. Signing out removes it.",
		buttons: []tbxSheetButton{
			{label: "Open my.telegram.org", primary: true, run: func() {
				if err := openExternalURL("https://my.telegram.org/apps"); err != nil {
					ShowToast("Open https://my.telegram.org/apps in a browser", ToastKindInfo)
				}
			}},
			{label: "Close"},
		},
	})
}

func telegramConfirmSignOut(config *Config) {
	tbxOpenSheet(config, tbxSheetSpec{
		title:    "Sign out of Telegram?",
		subtitle: "The saved session is removed from this device",
		icon:     "exit",
		body:     "Your chats and account stay on Telegram. To use Telegram in JukaHub again you will sign in with a new login code.",
		buttons: []tbxSheetButton{
			{label: "Keep"},
			{label: "Sign out", primary: true, run: telegramSignOutAsync},
		},
	})
}

func telegramFormatTime(unix int) string {
	if unix <= 0 {
		return ""
	}
	t := time.Unix(int64(unix), 0)
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	if t.Year() == now.Year() {
		return t.Format("Jan 2, 15:04")
	}
	return t.Format("2006 Jan 2, 15:04")
}

// Keep fmt referenced for future row labels that format counts.
var _ = fmt.Sprintf
