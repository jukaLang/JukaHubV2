package main

// winstoast.go — the data side of Windows notifications: a ToastGeneric XML
// payload with escaped text and a bounded tag. Showing it is platform code
// (winstoast_windows.go) and stays opt-in; this file builds and validates the
// payload without touching the desktop notification system.

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"
)

const (
	toastOptKey   = "windowsToasts"
	toastAUMIDKey = "toastAUMID"
	toastMaxText  = 240
)

// winToastEnabled needs both an explicit switch and an application id the
// installer put in the registry. Without an id Windows has no app to attribute
// the toast to, so nothing is shown.
func winToastEnabled(config *Config) bool {
	if config == nil || !customBool(config.Variables.Custom, toastOptKey, false) {
		return false
	}
	aumid, _ := customString(config.Variables.Custom, toastAUMIDKey)
	return strings.TrimSpace(aumid) != ""
}

// toastTag keeps the tag a short, safe string: it is an id, not free text.
func toastTag(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
		if b.Len() >= 64 {
			break
		}
	}
	return b.String()
}

// toastPayload builds a ToastGeneric notification. Text is escaped and
// bounded, so a ROM name or download error cannot break the XML or fill the
// notification centre with a wall of text.
func toastPayload(title, message, tag string) (string, error) {
	clamp := func(s string) string {
		s = strings.TrimSpace(s)
		if len(s) > toastMaxText {
			s = s[:toastMaxText]
		}
		return s
	}
	title, message = clamp(title), clamp(message)
	if title == "" || message == "" {
		return "", errors.New("a toast needs a title and a message")
	}
	tag = toastTag(tag)
	var b strings.Builder
	b.WriteString(`<toast`)
	if tag != "" {
		fmt.Fprintf(&b, ` tag=%q`, tag)
	}
	b.WriteString(`><visual><binding template="ToastGeneric">`)
	fmt.Fprintf(&b, `<text>%s</text><text>%s</text>`, xmlEscape(title), xmlEscape(message))
	b.WriteString(`</binding></visual></toast>`)
	if err := toastPayloadValid(b.String()); err != nil {
		return "", err
	}
	return b.String(), nil
}

func xmlEscape(value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

func toastPayloadValid(payload string) error {
	var node struct {
		XMLName xml.Name
		Visual  struct {
			Binding struct {
				Template string   `xml:"template,attr"`
				Text     []string `xml:"text"`
			} `xml:"binding"`
		} `xml:"visual"`
	}
	if err := xml.Unmarshal([]byte(payload), &node); err != nil {
		return err
	}
	if node.XMLName.Local != "toast" || node.Visual.Binding.Template != "ToastGeneric" || len(node.Visual.Binding.Text) < 2 {
		return errors.New("not a ToastGeneric payload")
	}
	return nil
}

// notifyWinToast loads the user's settings and shows a toast when the opt-in
// switch and application id are present. A missing or damaged config is
// silent: a notification is never a reason to interrupt play.
func notifyWinToast(title, message, tag string) {
	user, err := readUserConfigFile("jukauser.json")
	if err != nil {
		return
	}
	showWinToast(&Config{Variables: Variables{Custom: user.Variables.Custom}}, title, message, tag)
}

// handleToastCommand handles `JukaHub --toast <title> <message> [tag]`. It
// prints the payload on every platform; showing it needs the opt-in setting.
func handleToastCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--toast" {
		return false, 0
	}
	if len(args) < 3 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --toast <title> <message> [tag]")
		return true, 2
	}
	tag := ""
	if len(args) == 4 {
		tag = args[3]
	}
	payload, err := toastPayload(args[1], args[2], tag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: toast:", err)
		return true, 1
	}
	fmt.Println(payload)
	notifyWinToast(args[1], args[2], tag)
	return true, 0
}
