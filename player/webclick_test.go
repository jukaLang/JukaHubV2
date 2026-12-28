package main

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const webClickButtonPage = `<!DOCTYPE html><html><body>
<div id="app">
  <div role="button" tabindex="0" id="go"><span>Log in</span></div>
  <p id="out">before</p>
</div>
<script>
document.getElementById('go').addEventListener('click', function () {
  document.getElementById('out').textContent = 'after';
});
</script></body></html>`

// A script-built div button (a role=button with a click handler, the way a
// framework app draws its buttons) is marked by the script pass, kept clickable
// through the page's live script session, and the click runs the handler the
// way a browser's press does.
func TestScriptButtonClickRunsPageHandler(t *testing.T) {
	t.Cleanup(func() { webJSStopRunning() })
	base, err := url.Parse("https://www.instagram.com/accounts/login/")
	if err != nil {
		t.Fatal(err)
	}
	res := webJSRunPage(webClickButtonPage, base)
	if !res.Ran || !res.Serialized {
		t.Fatalf("script pass did not run: ran=%v serialized=%v reason=%q", res.Ran, res.Serialized, res.Reason)
	}
	m := regexp.MustCompile(`data-jh-node="(\d+)"`).FindStringSubmatch(res.HTML)
	if m == nil {
		t.Fatalf("role=button element is not marked for clicks: %s", res.HTML)
	}
	node, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if !webJSLiveAvailable(base.String()) {
		t.Fatal("no live session kept for a site app page")
	}
	clicked, ok := webJSLiveClick(base.String(), node, 2*time.Second)
	if !ok {
		t.Fatal("live click produced no new page")
	}
	if !clicked.Serialized || !strings.Contains(clicked.HTML, "after") || strings.Contains(clicked.HTML, "before") {
		t.Fatalf("click did not run the page handler: %q", clicked.HTML)
	}
	// The handler leaves the same DOM on a second click: nothing is published
	// again, and the session stays live.
	if _, ok := webJSLiveClick(base.String(), node, 2*time.Second); ok {
		t.Fatal("an unchanged click was published again")
	}
	if !webJSLiveAvailable(base.String()) {
		t.Fatal("live session was dropped by a click")
	}
}

// A click handler that sends the page elsewhere (location.href = …) reports
// the address the Browser has to load next.
func TestScriptButtonClickCanNavigate(t *testing.T) {
	t.Cleanup(func() { webJSStopRunning() })
	base, err := url.Parse("https://m.facebook.com/login/")
	if err != nil {
		t.Fatal(err)
	}
	src := `<!DOCTYPE html><html><body>
<div role="button" id="go">Continue</div>
<script>
document.getElementById('go').addEventListener('click', function () {
  location.href = '/home';
});
</script></body></html>`
	res := webJSRunPage(src, base)
	if !res.Serialized {
		t.Fatalf("script pass did not run: %q", res.Reason)
	}
	m := regexp.MustCompile(`data-jh-node="(\d+)"`).FindStringSubmatch(res.HTML)
	if m == nil {
		t.Fatalf("button is not marked: %s", res.HTML)
	}
	node, _ := strconv.Atoi(m[1])
	clicked, ok := webJSLiveClick(base.String(), node, 2*time.Second)
	if !ok || clicked.Navigate != "https://m.facebook.com/home" {
		t.Fatalf("click navigate = %q (ok=%v), want https://m.facebook.com/home", clicked.Navigate, ok)
	}
}

// A non-site-app page is not kept in memory: its session closes after the
// load as before.
func TestPlainPageKeepsNoLiveSession(t *testing.T) {
	t.Cleanup(func() { webJSStopRunning() })
	base, _ := url.Parse("https://example.com/page")
	res := webJSRunPage(webClickButtonPage, base)
	if !res.Serialized {
		t.Fatalf("script pass did not run: %q", res.Reason)
	}
	if webJSLiveAvailable(base.String()) {
		t.Fatal("a page outside the site apps kept a live script session")
	}
}

// The reader makes a marked element a tap target carrying the DOM node id,
// and leaves ordinary text alone.
func TestScriptButtonIsATapTarget(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<html><body>
<div role="button" data-jh-node="7"><span>Log in</span></div>
<p>Plain text</p>
</body></html>`
	_, layout := h.loadAt("webclick", html, "https://www.instagram.com/accounts/login/")
	var hit *webLinkHit
	for i := range layout.Links {
		if layout.Links[i].ClickNode == 7 {
			hit = &layout.Links[i]
		}
		if layout.Links[i].ClickNode == 0 && layout.Links[i].Href == "" && layout.Links[i].Control == nil {
			t.Errorf("plain text became a tap target: %+v", layout.Links[i])
		}
	}
	if hit == nil {
		t.Fatalf("marked element is not a tap target: %+v", layout.Links)
	}
	if hit.Text != "Log in" || hit.W <= 0 {
		t.Errorf("click target = %+v, want text \"Log in\" and a width", hit)
	}
}

// A page outside the site apps keeps its normal reader behaviour: the marked
// text is not a button, and links, form fields and a submit button keep their
// own hits.
func TestOtherPageKeepsItsOwnButtons(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<html><body>
<p><a href="/next">Next page</a></p>
<form action="/send" method="get">
<p><input type="text" name="q"></p>
<p><button type="submit">Send</button></p>
<p><label><input type="checkbox" name="c"> Tick me</label></p>
</form>
<div role="button" tabindex="0" data-jh-node="9"><span>Widget</span></div>
</body></html>`
	_, layout := h.loadAt("webclick_other", html, "https://example.com/page")
	var link, submit, tick bool
	for _, hit := range layout.Links {
		if hit.ClickNode != 0 {
			t.Errorf("a page outside the site apps got a script-button hit: %+v", hit)
		}
		if hit.Href == "/next" && hit.Text == "Next page" {
			link = true
		}
		if hit.Control != nil {
			switch hit.Control.Kind {
			case "submit":
				submit = true
			case "check":
				tick = true
			}
		} else if hit.Href == "" {
			t.Errorf("plain text became a hit on a page outside the site apps: %+v", hit)
		}
	}
	if !link || !submit || !tick {
		t.Errorf("other-page hits: link=%v submit=%v check=%v, want all true; hits=%+v", link, submit, tick, layout.Links)
	}
}

// On a site app's page a script button sits beside links and controls without
// taking their hits: an <a href> stays a link, a <button> stays a form control,
// and only the script-drawn div button is a click node.
func TestSiteAppKeepsLinkAndControlHits(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<html><body>
<p><a href="/explore/">Explore</a></p>
<form action="/send" method="get">
<p><button type="submit" name="go" value="1">Send</button></p>
</form>
<div role="button" tabindex="0" data-jh-node="4"><span>Log in</span></div>
</body></html>`
	_, layout := h.loadAt("webclick_siteapp", html, "https://www.instagram.com/accounts/login/")
	var link, submit, button *webLinkHit
	for i := range layout.Links {
		hit := &layout.Links[i]
		switch {
		case hit.Href == "/explore/":
			link = hit
		case hit.Control != nil && hit.Control.Kind == "submit":
			submit = hit
		case hit.ClickNode == 4:
			button = hit
		}
		if hit.Href == "/explore/" && hit.ClickNode != 0 {
			t.Errorf("a link also became a click node: %+v", hit)
		}
		if hit.Control != nil && hit.ClickNode != 0 {
			t.Errorf("a form control also became a click node: %+v", hit)
		}
	}
	if link == nil || link.Text != "Explore" {
		t.Errorf("link hit = %+v, want \"Explore\"", link)
	}
	if submit == nil {
		t.Errorf("submit button lost its control hit; hits=%+v", layout.Links)
	}
	if button == nil || button.Text != "Log in" {
		t.Errorf("script button hit = %+v, want \"Log in\"", button)
	}
	for _, hit := range layout.Links {
		if hit.Href == "" && hit.Control == nil && hit.ClickNode == 0 {
			t.Errorf("plain text became a hit on the site app page: %+v", hit)
		}
	}
}

// A live click bubbles to delegated listeners on document. A listener on the
// page can read the clicked button, change the DOM, and send a custom event
// whose listener changes it again; the next serialised page shows all of it.
func TestScriptButtonClickRunsDelegatedEvents(t *testing.T) {
	t.Cleanup(func() { webJSStopRunning() })
	base, err := url.Parse("https://www.instagram.com/accounts/login/")
	if err != nil {
		t.Fatal(err)
	}
	src := `<!DOCTYPE html><html><body>
<div role="button" id="go"><span>Open</span></div>
<p id="out">before</p>
<script>
document.addEventListener('click', function (e) {
  var btn = e.target.closest('[role=button]');
  if (!btn) return;
  var out = document.getElementById('out');
  out.textContent = 'pressed';
  out.setAttribute('data-by', btn.id);
  out.dispatchEvent(new CustomEvent('jh-done', {bubbles:true, detail:{ok:1}}));
});
document.addEventListener('jh-done', function (e) {
  var out = document.getElementById('out');
  out.setAttribute('data-detail', String(e.detail.ok));
  var b = document.createElement('b'); b.textContent = 'child'; out.appendChild(b);
});
</script></body></html>`
	res := webJSRunPage(src, base)
	if !res.Serialized {
		t.Fatalf("script pass did not run: %q", res.Reason)
	}
	m := regexp.MustCompile(`data-jh-node="(\d+)"`).FindStringSubmatch(res.HTML)
	if m == nil {
		t.Fatalf("role=button is not marked for clicks: %s", res.HTML)
	}
	node, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	clicked, ok := webJSLiveClick(base.String(), node, 2*time.Second)
	if !ok {
		t.Fatal("live click produced no new page")
	}
	for _, want := range []string{`data-by="go"`, `data-detail="1"`, `pressed`, `<b>child</b>`} {
		if !strings.Contains(clicked.HTML, want) {
			t.Errorf("click result is missing %q: %s", want, clicked.HTML)
		}
	}
}
