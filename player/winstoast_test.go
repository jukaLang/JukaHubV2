package main

import (
	"strings"
	"testing"
)

func TestToastPayload(t *testing.T) {
	payload, err := toastPayload(`Download <done>`, `Saved "game.rom" & friends`, "dl/42!")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, "Download &lt;done&gt;") || !(strings.Contains(payload, "&#34;game.rom&#34;") || strings.Contains(payload, "&quot;game.rom&quot;")) {
		t.Fatalf("payload was not escaped: %s", payload)
	}
	if !strings.Contains(payload, `tag="dl42"`) {
		t.Fatalf("tag was not sanitised: %s", payload)
	}
	if err := toastPayloadValid(payload); err != nil {
		t.Fatal(err)
	}

	long := strings.Repeat("x", 500)
	longPayload, err := toastPayload("Title", long, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(longPayload, long) || !strings.Contains(longPayload, strings.Repeat("x", toastMaxText)) {
		t.Fatal("the message was not bounded")
	}
	if _, err := toastPayload("", "message", ""); err == nil {
		t.Fatal("a toast with no title was accepted")
	}
	if got := toastTag("../evil*id"); got != "..evilid" {
		t.Fatalf("tag = %q", got)
	}
}

func TestWinToastEnabled(t *testing.T) {
	config := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	config.Variables.Custom[toastAUMIDKey] = "JukaHub.Desktop"
	if winToastEnabled(config) {
		t.Fatal("a toast showed with only an application id")
	}
	config.Variables.Custom[toastOptKey] = true
	if !winToastEnabled(config) {
		t.Fatal("the switch and id did not enable toasts")
	}
	config.Variables.Custom[toastAUMIDKey] = "  "
	if winToastEnabled(config) {
		t.Fatal("an empty application id enabled toasts")
	}
	showWinToast(config, "Title", "Message", "tag") // no-op off Windows
}

func TestToastCommand(t *testing.T) {
	if handled, code := handleToastCommand([]string{"--toast", "Hello", "World", "tag"}); !handled || code != 0 {
		t.Fatalf("command = %v, %d", handled, code)
	}
	if handled, code := handleToastCommand([]string{"--toast", "Hello"}); !handled || code != 2 {
		t.Fatalf("usage = %v, %d", handled, code)
	}
}
