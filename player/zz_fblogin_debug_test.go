package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFacebookAutoLoginProbeTmp(t *testing.T) {
	t.Setenv("JUKAHUB_LOG_LEVEL", "debug")
	InitLogging()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := browserHTTPClient(40 * time.Second)
	client.CheckRedirect = textBrowserRedirectPolicy
	doc, err := fetchTextBrowserDocumentWithRetry(ctx, client, browserNavigation{URL: "https://m.facebook.com/", Context: ctx})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	src := string(doc.Body)
	script := `<script>
setTimeout(function(){
  try {
    var e = document.getElementById('m_login_email'), p = document.getElementById('m_login_password');
    if (!e || !p) { document.title = 'NO_FIELDS'; return; }
    var d = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');
    d.set.call(e, 'notarealuser@example.com'); e.dispatchEvent(new Event('input', {bubbles: true}));
    d.set.call(p, 'wrongpassword123'); p.dispatchEvent(new Event('input', {bubbles: true}));
    var b = document.querySelector('[role=button][aria-label="Log in"]') || document.querySelector('[aria-label="Log in"]');
    if (!b) { document.title = 'NO_BUTTON'; return; }
    document.title = 'CLICKING';
    var r = b.getBoundingClientRect(), x = r.left + r.width/2, y = r.top + r.height/2;
    function fire(type, Ctor, down) {
      b.dispatchEvent(new Ctor(type, {bubbles: true, cancelable: true, composed: true, view: window, clientX: x, clientY: y, button: 0, buttons: down ? 1 : 0}));
    }
    fire('pointerdown', PointerEvent, true); fire('mousedown', MouseEvent, true);
    fire('pointerup', PointerEvent, false); fire('mouseup', MouseEvent, false);
    b.click();
    setTimeout(function(){ document.title = document.title + '_DONE'; }, 3000);
  } catch (err) { document.title = 'ERR:' + err; }
}, 6000);
</script>`
	if i := strings.LastIndex(strings.ToLower(src), "</body>"); i >= 0 {
		src = src[:i] + script + src[i:]
	} else {
		src += script
	}
	deadline := time.Now().Add(40 * time.Second)
	res := webJSRunPageFor(src, doc.URL, 0, deadline)
	t.Logf("result reason=%q serialized=%v nav=%q htmlLen=%d", res.Reason, res.Serialized, res.Navigate, len(res.HTML))
	lower := strings.ToLower(res.HTML)
	for _, word := range []string{"isn't connected", "incorrect", "couldn", "try again", "check your", "loading", "c_user"} {
		t.Logf("count %q: %d", word, strings.Count(lower, word))
	}
	if i := strings.Index(lower, "<title>"); i >= 0 {
		j := strings.Index(lower[i:], "</title>")
		if j > 0 {
			t.Logf("title=%q", res.HTML[i:i+j+8])
		}
	}
	jar := browserCookies()
	u := doc.URL
	for _, c := range jar.Cookies(u) {
		t.Logf("cookie %s len=%d", c.Name, len(c.Value))
	}
	text := strings.Join(strings.Fields(extractTextOnlyForProbe(res.HTML)), " ")
	if len(text) > 600 {
		text = text[:600]
	}
	t.Logf("text: %s", text)
}

func extractTextOnlyForProbe(s string) string {
	_, text := extractTextBrowserHTML(s)
	return text
}
