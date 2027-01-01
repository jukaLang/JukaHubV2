package main

// companion_cast_tv.go — Screen Share's easy way onto a TV.
//
// A TV browser has no camera to scan the watch QR with, and typing a full
// 16-character link token with a remote is miserable. So the panel also shows
// a short address (/tv) and a 6-character code derived from the share token:
// the TV opens the address, types the code, and lands on the same view-only
// watch page in TV mode (?tv=1) — picture only, no buttons, no app.
//
// The code is a hash of the token, never the token itself, and guessing it is
// throttled by the same per-address budget as the Phone Companion PIN. A new
// link (Y) rotates the token, which retires the old code and any TV that
// bookmarked the old watch link together.

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// castTVCodeLen is the code's length: 6 base32 characters (30 bits), short
// enough to type on a remote while the failure throttle keeps guessing out of
// reach.
const castTVCodeLen = 6

// castTVCode derives the TV code shown on the handheld from the share token.
// The same token always gives the same code, so the panel and the TV page
// agree without saving a second secret; a new token gives a new code.
func castTVCode(token string) string {
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("jukahub-screen-share-tv:" + token))
	encoded := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:5])
	return encoded[:castTVCodeLen]
}

// castTVCodeNormalize tidies what a TV remote typed: case, spaces and
// punctuation are ignored, and the digits that look like letters (0/O, 1/I)
// are read as the letters, since base32 codes have no 0 or 1.
func castTVCodeNormalize(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		switch r {
		case '0':
			r = 'O'
		case '1':
			r = 'I'
		}
		if (r >= 'A' && r <= 'Z') || (r >= '2' && r <= '7') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// castTVCodeCheck compares a typed code with the current token's code in
// constant time. ready is false while the saved token has not been restored
// yet, the same wait castTokenCheck gives a watch link.
func castTVCodeCheck(got string) (ok, ready bool) {
	castToken.mu.Lock()
	want := castToken.value
	castToken.mu.Unlock()
	if want == "" {
		return false, castTokenLoaded.Load()
	}
	wantCode := castTVCode(want)
	got = castTVCodeNormalize(got)
	if len(got) != len(wantCode) {
		return false, true
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(wantCode)) == 1, true
}

// castTVAddress is the short address a TV opens: the companion's port-80
// listener when it has one, so there is no port to type.
func castTVAddress(ip string, port int) string {
	if ip == "" || port <= 0 {
		return ""
	}
	return companionBaseURL(ip, port) + "/tv"
}

// handleTV serves the code-entry page and, once the right code is typed,
// redirects to the watch page in TV mode. The page itself is public (it only
// asks for the code); a wrong code counts against the address's failure
// budget, and a retired or missing token never opens the stream.
func (s *companionServer) handleTV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	castNoStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; "+
		"script-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	addr := castHost(r.RemoteAddr)
	now := time.Now()
	if s.throttled(addr, now) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write(castTVPage("Too many tries — wait a moment, then try again."))
		return
	}
	code := r.URL.Query().Get("k")
	if code == "" {
		_, _ = w.Write(castTVPage(""))
		return
	}
	ok, ready := castTVCodeCheck(code)
	if !ready {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write(castTVPage("Screen Share is starting — try again in a moment."))
		return
	}
	if !ok {
		s.noteFailure(addr, now)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write(castTVPage("That code doesn't match. Check the code on the handheld."))
		return
	}
	s.noteSuccess(addr)
	http.Redirect(w, r, "/watch?c="+url.QueryEscape(castShareToken())+"&tv=1", http.StatusFound)
}

// castTVPage is the code-entry page: large type and a large field for a TV
// browser driven by a remote.
func castTVPage(errText string) []byte {
	notice := ""
	if errText != "" {
		notice = `<p class="err" role="alert">` + errText + `</p>`
	}
	page := strings.NewReplacer("{{NOTICE}}", notice).Replace(castTVHTML)
	return []byte(page)
}

const castTVHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="theme-color" content="#05070c">
<title>JukaHub — Screen Share</title>
<style>
:root { color-scheme: dark; --ink: #e6e8ef; --dim: #8b93a7; --edge: rgba(255,255,255,.16);
        --on: #55d8ff; --err: #f0788a; }
* { box-sizing: border-box; }
html, body { margin: 0; height: 100%; background: #05070c; color: var(--ink);
             font: 20px/1.4 system-ui, -apple-system, "Segoe UI", sans-serif; }
body { display: flex; align-items: center; justify-content: center; padding: 5vmin; }
main { width: min(760px, 94vw); text-align: center; padding: 6vmin 5vmin;
       background: rgba(255,255,255,.05); border: 1px solid var(--edge); border-radius: 24px; }
h1 { margin: 0 0 1vmin; font-size: clamp(28px, 5vmin, 56px); }
p { margin: 1.5vmin 0; color: var(--dim); font-size: clamp(16px, 2.6vmin, 28px); }
.err { color: var(--err); font-weight: 600; }
form { display: flex; flex-wrap: wrap; gap: 16px; justify-content: center; margin: 4vmin 0 2vmin; }
input { font: 700 clamp(30px, 6vmin, 72px)/1 ui-monospace, "Cascadia Mono", Consolas, monospace;
        letter-spacing: .28em; text-transform: uppercase; text-align: center; width: 8.5em;
        max-width: 100%; padding: .35em .15em .35em .43em; color: var(--ink); background: rgba(11,15,23,.8);
        border: 2px solid var(--edge); border-radius: 16px; outline: none; }
input:focus { border-color: var(--on); box-shadow: 0 0 0 4px rgba(85,216,255,.22); }
button { font: 700 clamp(20px, 3vmin, 34px) system-ui, sans-serif; color: #05070c; background: var(--on);
         border: 0; border-radius: 16px; padding: .65em 1.4em; cursor: pointer; }
button:focus-visible { outline: 3px solid #fff; outline-offset: 3px; }
.hint { font-size: clamp(14px, 2vmin, 20px); }
</style></head>
<body><main>
<h1>JukaHub Screen Share</h1>
<p>Enter the 6-character code shown on your handheld.</p>
{{NOTICE}}
<form method="get" action="/tv" id="tvform">
  <input id="k" name="k" type="text" inputmode="text" maxlength="6" autocomplete="off"
         autocapitalize="characters" autocorrect="off" spellcheck="false" autofocus required
         aria-label="6-character TV code" placeholder="ABC234">
  <button type="submit">Watch</button>
</form>
<p class="hint">Same Wi-Fi as the handheld. No app needed — the TV opens in picture-only mode.</p>
</main>
<script>
(function () {
  var form = document.getElementById('tvform'), input = document.getElementById('k');
  function clean() {
    var v = input.value.toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 6);
    if (v !== input.value) { input.value = v; }
    return v;
  }
  input.addEventListener('input', function () { if (clean().length === 6) { form.submit(); } });
  input.focus();
})();
</script>
</body></html>`
