package main

import (
	"net/url"
	"strings"
	"testing"
)

// A link Facebook wraps in its leaving-the-site redirect opens the page it
// names, not the script-drawn "Leaving Facebook" warning.
func TestBrwSocialClickTargetUnwraps(t *testing.T) {
	cases := map[string]string{
		"https://l.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fpath%3Fa%3D1&h=AT0abc": "https://example.com/path?a=1",
		"https://lm.facebook.com/l.php?u=https%3A%2F%2Fexample.org%2F&h=AUBxyz":            "https://example.org/",
		"https://l.messenger.com/l.php?u=https%3A%2F%2Fexample.net%2Fdoc&h=AT0":            "https://example.net/doc",
		"https://www.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fplain&h=AT0":        "https://example.com/plain",
		"https://m.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fmobile&h=AT0":        "https://example.com/mobile",
		"https://facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fbare&h=AT0":           "https://example.com/bare",
		"https://l.instagram.com/?u=https%3A%2F%2Fexample.com%2Fp%2F1&e=AT0":               "https://example.com/p/1",
		"https://www.facebook.com/login":                                                   "",
		"https://l.facebook.com/l.php?u=javascript%3Aalert%281%29&h=AT0":                   "javascript:alert(1)",
		"https://example.com/?u=https%3A%2F%2Fother.example%2F":                            "",
	}
	for in, want := range cases {
		u, err := url.Parse(in)
		if err != nil {
			t.Fatalf("parse %q: %v", in, err)
		}
		if got := brwSocialClickTarget(u); got != want {
			t.Errorf("brwSocialClickTarget(%q) = %q, want %q", in, got, want)
		}
	}
	// The full unwrap path accepts the wrapper only when the destination is a
	// web page the reader may open.
	if got := brwUnwrapTracking("https://lm.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fx&h=AT0"); got != "https://example.com/x" {
		t.Errorf("brwUnwrapTracking = %q", got)
	}
	if got, ok := brwSearchClickTarget("https://l.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fy&h=AT0"); !ok || got != "https://example.com/y" {
		t.Errorf("brwSearchClickTarget = %q, %v", got, ok)
	}
	if got, ok := brwSearchClickTarget("https://l.facebook.com/l.php?u=javascript%3Aalert%281%29&h=AT0"); ok || got == "javascript:alert(1)" {
		t.Errorf("javascript destination accepted: %q, %v", got, ok)
	}
	if target, ok := browserResolveLink("https://m.facebook.com/", "https://lm.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fz&h=AT0"); !ok || target != "https://example.com/z" {
		t.Errorf("browserResolveLink = %q, %v", target, ok)
	}
}

func TestExtractBrowserLinksUnwrapsFacebookAndKeepsTelegram(t *testing.T) {
	base, _ := url.Parse("https://m.facebook.com/")
	source := `<a href="https://lm.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fstory&h=AT0">Story</a>` +
		`<a href="tg:resolve?domain=telegram">View in Telegram</a>` +
		`<a href="https://example.org/">Plain</a>`
	links := extractBrowserLinks(source, base)
	got := map[string]string{}
	for _, l := range links {
		got[l.URL] = l.Text
	}
	if got["https://example.com/story"] != "Story" {
		t.Errorf("tracking link not unwrapped: %v", got)
	}
	if got["tg:resolve?domain=telegram"] != "View in Telegram" {
		t.Errorf("tg: link missing from link list: %v", got)
	}
	if got["https://example.org/"] != "Plain" {
		t.Errorf("plain link missing: %v", got)
	}
	if len(links) != 3 {
		t.Errorf("links = %v", links)
	}
}

func TestBrowserTelegramHref(t *testing.T) {
	yes := []string{"tg:resolve?domain=telegram", "tg://join?invite=AbCdEfGh123", " TG:resolve?domain=x "}
	for _, h := range yes {
		if !browserTelegramHref(h) {
			t.Errorf("browserTelegramHref(%q) = false", h)
		}
	}
	no := []string{"https://t.me/telegram", "https://web.telegram.org/a/", "t.me/telegram", ""}
	for _, h := range no {
		if browserTelegramHref(h) {
			t.Errorf("browserTelegramHref(%q) = true", h)
		}
	}
}

func TestTelegramWebCard(t *testing.T) {
	for _, raw := range []string{
		"https://web.telegram.org/a/",
		"https://web.telegram.org/k/",
		"https://web.telegram.org/z/",
		"https://web.telegram.org/",
	} {
		u, _ := url.Parse(raw)
		f, ok := brwTelegramWebCard(raw, u)
		if !ok || f.Kind != brwFailTelegram {
			t.Fatalf("brwTelegramWebCard(%q) = %+v, %v", raw, f, ok)
		}
		if f.Title == "" || f.Detail == "" || f.URL != raw {
			t.Errorf("card %q = %+v", raw, f)
		}
		if f.Detail != "Open it in your web browser, or use Telegram on this device." &&
			f.Detail != "Open Telegram on this device instead." {
			t.Errorf("unexpected detail %q", f.Detail)
		}
	}
	for _, raw := range []string{
		"https://t.me/telegram",
		"https://telegram.org/",
		"https://example.com/",
	} {
		u, _ := url.Parse(raw)
		if f, ok := brwTelegramWebCard(raw, u); ok {
			t.Errorf("brwTelegramWebCard(%q) = %+v, true", raw, f)
		}
	}
	// A redirect may land on web.telegram.org although the request started
	// elsewhere.
	landed, _ := url.Parse("https://web.telegram.org/k/")
	f, ok := brwTelegramWebCard("https://t.me/somepage", landed)
	if !ok || f.URL != "https://t.me/somepage" {
		t.Errorf("redirect card = %+v, %v", f, ok)
	}

	buttons := brwButtonsFor(f, false)
	if len(buttons) == 0 || buttons[0].icon == "" {
		t.Fatalf("buttons = %+v", buttons)
	}
	hasTelegram := false
	for _, b := range buttons {
		if b.action == brwActTelegram && b.label == "Open Telegram" {
			hasTelegram = true
		}
	}
	if !hasTelegram {
		t.Errorf("Open Telegram button missing: %+v", buttons)
	}
	if brwHasDesktopBrowser() && buttons[0].action != brwActWallBrowser {
		t.Errorf("desktop first button = %+v", buttons[0])
	}
}

// Facebook's classic mobile sign-in page is an ordinary POST form with hidden
// fields; the reader must see the fields and send the hidden fields along.
func TestFacebookLoginFormParses(t *testing.T) {
	page := `<html><body><form id="login_form" method="post" action="https://m.facebook.com/login/device-based/regular/login/?refsrc=deprecated">` +
		`<input type="hidden" name="lsd" value="AVabc" autocomplete="off">` +
		`<input type="hidden" name="jazoest" value="21012" autocomplete="off">` +
		`<input type="hidden" name="m_ts" value="1700000000">` +
		`<input type="hidden" name="li" value="abcXYZ">` +
		`<input type="hidden" name="try_number" value="0">` +
		`<input type="email" name="email" id="m_login_email" placeholder="Mobile number or email">` +
		`<input type="password" name="pass" id="m_login_password">` +
		`<button type="submit" name="login" value="Log in" id="loginbutton">Log in</button>` +
		`</form></body></html>`
	doc := parseWebPage(page, "", "https://m.facebook.com/")
	if doc == nil {
		t.Fatal("Facebook login form did not parse")
	}
	const variable = "browser_facebook_login_test"
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	elem := Element{Variable: variable}
	ctrls := browserFormControls(elem)
	var form webForm
	var email, pass, submit *webControl
	for _, c := range ctrls {
		switch c.Name {
		case "email":
			email = c
		case "pass":
			pass = c
		case "login":
			submit = c
		}
		if c.Kind == "submit" && c.Form.ID != 0 {
			form = c.Form
		}
	}
	if form.Method != "post" || !strings.HasPrefix(form.Action, "/login/device-based/regular/login/") &&
		!strings.HasPrefix(form.Action, "https://m.facebook.com/login/device-based/regular/login/") {
		t.Fatalf("form = %+v", form)
	}
	if email == nil || pass == nil || submit == nil {
		t.Fatalf("controls missing: email=%v pass=%v submit=%v (all %d)", email, pass, submit, len(ctrls))
	}
	if pass.Kind != "text" || !pass.Secret {
		t.Errorf("password control = %+v", pass)
	}
	if submit.Kind != "submit" || submit.Value != "Log in" {
		t.Errorf("submit control = %+v", submit)
	}
	hidden := map[string]string{}
	for _, h := range doc.FormHidden[form.ID] {
		hidden[h.Name] = h.Value
	}
	for _, name := range []string{"lsd", "jazoest", "m_ts", "li"} {
		if hidden[name] == "" {
			t.Errorf("hidden field %s missing: %v", name, hidden)
		}
	}
	values := url.Values{}
	for name, value := range hidden {
		values.Set(name, value)
	}
	values.Set("email", "person@example.com")
	values.Set("pass", "secret")
	values.Set("login", submit.Value)
	nav, err := browserFormNavigation(form, doc.URL, values)
	if err != nil {
		t.Fatalf("form navigation: %v", err)
	}
	if !strings.EqualFold(nav.Method, "post") || strings.Contains(nav.URL, "secret") ||
		!strings.Contains(string(nav.Body), "email=person%40example.com") ||
		!strings.Contains(string(nav.Body), "pass=secret") ||
		!strings.Contains(string(nav.Body), "lsd=AVabc") ||
		!strings.Contains(string(nav.Body), "login=Log+in") {
		t.Fatalf("POST url=%q body=%q", nav.URL, nav.Body)
	}
}
