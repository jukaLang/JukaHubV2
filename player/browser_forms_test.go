package main

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBrowserFormPOSTKeepsFieldsOutOfURLAndFollowsCookieRedirect(t *testing.T) {
	var posted, landed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/form":
			http.SetCookie(w, &http.Cookie{Name: "start", Value: "ready", Path: "/"})
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<form method="POST" action="/submit?fixed=1"><input type="hidden" name="csrf" value="token"><input name="user"><input type="password" name="password"><button type="submit" name="go" value="yes">Sign in</button></form>`)
		case "/submit":
			posted.Store(true)
			if r.Method != http.MethodPost || r.URL.RawQuery != "fixed=1" {
				t.Errorf("submit request = %s %s", r.Method, r.URL.String())
			}
			if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Errorf("content type = %q", r.Header.Get("Content-Type"))
			}
			if got := r.Header.Get("Origin"); got != "http://"+r.Host {
				t.Errorf("origin = %q", got)
			}
			if got := r.Header.Get("Referer"); got != "http://"+r.Host+"/form" {
				t.Errorf("referer = %q", got)
			}
			if got := r.Header.Get("Sec-Fetch-Site"); got != "same-origin" {
				t.Errorf("fetch site = %q", got)
			}
			if c, err := r.Cookie("start"); err != nil || c.Value != "ready" {
				t.Errorf("initial cookie = %v, %v", c, err)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			} else {
				for name, want := range map[string]string{
					"csrf": "token", "user": "Ada", "password": " space pass ", "go": "yes",
				} {
					if got := r.PostForm.Get(name); got != want {
						t.Errorf("posted %s = %q, want %q", name, got, want)
					}
				}
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "signed-in", Path: "/"})
			http.Redirect(w, r, "/done", http.StatusSeeOther)
		case "/done":
			landed.Store(true)
			if r.Method != http.MethodGet {
				t.Errorf("redirect method = %s", r.Method)
			}
			if got := r.Header.Get("Origin"); got != "" {
				t.Errorf("redirected GET retained Origin %q", got)
			}
			if strings.Contains(r.URL.String(), "password") {
				t.Errorf("password reached redirect URL %q", r.URL.String())
			}
			if c, err := r.Cookie("session"); err != nil || c.Value != "signed-in" {
				t.Errorf("session cookie = %v, %v", c, err)
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html><body>signed in</body></html>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := &http.Client{
		Timeout:       5 * time.Second,
		Jar:           newBrowserCookieJar(filepath.Join(t.TempDir(), "cookies.json")),
		CheckRedirect: textBrowserRedirectPolicy,
	}
	ctx := context.Background()
	formPage, err := fetchTextBrowserDocument(ctx, client, srv.URL+"/form")
	if err != nil {
		t.Fatalf("get form: %v", err)
	}
	doc := parseWebPage(string(formPage.Body), "", formPage.URL.String())
	if doc == nil {
		t.Fatal("form page did not parse")
	}
	const variable = "browser_form_post_test"
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	var form webForm
	for _, ctrl := range browserFormControls(Element{Variable: variable}) {
		if ctrl.Kind == "submit" {
			form = ctrl.Form
			if ctrl.Display() != " Sign in " || ctrl.Value != "yes" {
				t.Errorf("button label/value = %q/%q", ctrl.Display(), ctrl.Value)
			}
		}
	}
	if form.Method != "post" || form.Action != "/submit?fixed=1" {
		t.Fatalf("parsed form = %+v", form)
	}
	if len(doc.FormHidden[form.ID]) != 1 {
		t.Fatalf("hidden fields = %v", doc.FormHidden[form.ID])
	}
	values := url.Values{
		"csrf": {doc.FormHidden[form.ID][0].Value},
		"user": {"Ada"}, "password": {" space pass "}, "go": {"yes"},
	}
	nav, err := browserFormNavigation(form, formPage.URL.String(), values)
	if err != nil {
		t.Fatalf("build form request: %v", err)
	}
	if nav.Method != http.MethodPost || strings.Contains(nav.URL, "password") ||
		!strings.Contains(string(nav.Body), "password=") {
		t.Fatalf("form request method=%q URL=%q body=%q", nav.Method, nav.URL, nav.Body)
	}
	result, err := fetchTextBrowserDocumentRequest(ctx, client, nav)
	if err != nil {
		t.Fatalf("post form: %v", err)
	}
	if !posted.Load() || !landed.Load() || result.URL.String() != srv.URL+"/done" ||
		!strings.Contains(string(result.Body), "signed in") {
		t.Fatalf("POST result: posted=%v landed=%v URL=%s body=%q", posted.Load(), landed.Load(), result.URL, result.Body)
	}
}

// TestBrowserRangeInputStepsAndSubmits pins the <input type=range> control:
// its bounds and snapping, the chip it draws, stepping in place with a wrap at
// the end, and the number it sends as the form value.
func TestBrowserRangeInputStepsAndSubmits(t *testing.T) {
	doc := parseWebPage(`<form action="/filter">`+
		`<label>Price <input type="range" name="price" min="0" max="9" step="2"></label>`+
		`<label>Rating <input type="range" name="rating" value="4" min="1" max="5"></label>`+
		`<label>Size <input type="range" name="size" value="150"></label>`+
		`<button type="submit">Apply</button></form>`, "", "https://example.com/")
	if doc == nil {
		t.Fatal("range form did not parse")
	}
	const variable = "browser_range_test"
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	byName := map[string]*webControl{}
	for _, ctrl := range browserFormControls(Element{Variable: variable}) {
		if ctrl.Kind == "range" {
			byName[ctrl.Name] = ctrl
		}
	}
	if len(byName) != 3 {
		t.Fatalf("range controls = %v", byName)
	}
	price, rating, size := byName["price"], byName["rating"], byName["size"]
	if price.Value != "4" || price.Display() != " 4 ▼ " || price.submitValue() != "4" {
		t.Fatalf("price default = %q (%q) submit=%q", price.Value, price.Display(), price.submitValue())
	}
	if rating.Value != "4" || size.Value != "100" {
		t.Fatalf("rating/size = %q/%q, want 4/100", rating.Value, size.Value)
	}
	price.StepRange()
	if price.Value != "6" || price.submitValue() != "6" || price.Display() != " 6 ▼ " {
		t.Fatalf("price step 1 = %q (%q)", price.Value, price.Display())
	}
	price.StepRange()
	if price.Value != "8" {
		t.Fatalf("price step 2 = %q, want 8", price.Value)
	}
	price.StepRange()
	if price.Value != "0" {
		t.Fatalf("price wrap = %q, want 0", price.Value)
	}
	rating.StepRange()
	if rating.Value != "5" {
		t.Fatalf("rating step = %q, want 5", rating.Value)
	}
	rating.StepRange()
	if rating.Value != "1" {
		t.Fatalf("rating wrap = %q, want 1", rating.Value)
	}
}

// TestBrowserColorAndResetControls pins <input type=color> (a chip showing a
// normalised #rrggbb value that steps through the basic palette and submits
// its hex text) and the reset buttons (<input type=reset> and <button
// type=reset>): they restore every control of their form to the state the
// markup gave it and do not send the form.
func TestBrowserColorAndResetControls(t *testing.T) {
	doc := parseWebPage(`<form action="/filter">`+
		`<label>Accent <input type="color" name="accent" value="#FF0000"></label>`+
		`<label>Bad <input type="color" name="bad" value="red"></label>`+
		`<label>Plain <input type="color" name="plain"></label>`+
		`<label>Custom <input type="color" name="custom" value="#123456"></label>`+
		`<label>Name <input name="q" value="start"></label>`+
		`<label>Rating <input type="range" name="rating" min="1" max="5" value="4"></label>`+
		`<select name="mode"><option value="a">A</option><option value="b" selected>B</option></select>`+
		`<label>Flag <input type="checkbox" name="flag" checked></label>`+
		`<input type="reset" value="Restore">`+
		`<button type="reset">Also reset</button>`+
		`</form>`, "", "https://example.com/")
	if doc == nil {
		t.Fatal("colour and reset form did not parse")
	}
	const variable = "browser_color_reset_test"
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	byName := map[string]*webControl{}
	var resets []*webControl
	for _, ctrl := range browserFormControls(Element{Variable: variable}) {
		if ctrl.Name != "" {
			byName[ctrl.Name] = ctrl
		}
		if ctrl.Kind == "reset" {
			resets = append(resets, ctrl)
		}
	}
	accent, bad, plain, custom := byName["accent"], byName["bad"], byName["plain"], byName["custom"]
	if accent == nil || bad == nil || plain == nil || custom == nil {
		t.Fatalf("colour controls missing: %v", byName)
	}
	if accent.Value != "#ff0000" || accent.Display() != " #ff0000 ▼ " || accent.submitValue() != "#ff0000" {
		t.Fatalf("accent default = %q (%q) submit=%q, want #ff0000", accent.Value, accent.Display(), accent.submitValue())
	}
	if bad.Value != "#000000" || plain.Value != "#000000" || custom.Value != "#123456" {
		t.Fatalf("colour normalising = bad %q, plain %q, custom %q", bad.Value, plain.Value, custom.Value)
	}
	accent.StepColor()
	if accent.Value != "#800080" {
		t.Fatalf("accent step = %q, want the next palette colour #800080", accent.Value)
	}
	plain.StepColor()
	if plain.Value != "#c0c0c0" {
		t.Fatalf("black step = %q, want #c0c0c0", plain.Value)
	}
	custom.StepColor()
	if custom.Value != "#000000" {
		t.Fatalf("off-palette step = %q, want the first palette colour #000000", custom.Value)
	}
	custom.Value = "#00ffff"
	custom.StepColor()
	if custom.Value != "#000000" {
		t.Fatalf("last palette colour wrap = %q, want #000000", custom.Value)
	}
	if len(resets) != 2 || resets[0].Display() != " Restore " || resets[1].Display() != " Also reset " {
		t.Fatalf("reset buttons = %d, displays %q / %q", len(resets), resets[0].Display(), resets[1].Display())
	}

	// Change every control, then press the input reset button.
	q, rating, mode, flag := byName["q"], byName["rating"], byName["mode"], byName["flag"]
	q.Value = "changed"
	rating.RangeValue, rating.Value = 5, "5"
	mode.Choice = 0
	flag.Checked = false
	plain.Value = "#112233"
	elem := Element{Variable: variable}
	browserActivatePageControl(nil, &Config{}, elem, resets[0])
	if q.Value != "start" || rating.Value != "4" || rating.RangeValue != 4 {
		t.Fatalf("reset left text/range at %q/%q", q.Value, rating.Value)
	}
	if mode.Choice != 1 || !flag.Checked {
		t.Fatalf("reset left select/checkbox at choice %d checked %v", mode.Choice, flag.Checked)
	}
	if accent.Value != "#ff0000" || plain.Value != "#000000" || custom.Value != "#123456" {
		t.Fatalf("reset left colours at %q/%q/%q", accent.Value, plain.Value, custom.Value)
	}

	// The reset button restores its own form too.
	q.Value = "again"
	browserActivatePageControl(nil, &Config{}, elem, resets[1])
	if q.Value != "start" {
		t.Fatalf("button reset left text at %q, want start", q.Value)
	}
}

func TestBrowserMultipartFormSendsTextFields(t *testing.T) {
	form := webForm{Method: "post", Enctype: "multipart/form-data", Action: "/upload"}
	nav, err := browserFormNavigation(form, "https://example.com/form", url.Values{"title": {"A note"}, "tag": {"one", "two"}})
	if err != nil {
		t.Fatal(err)
	}
	mediaType, params, err := mime.ParseMediaType(nav.ContentType)
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("content type = %q: %v", nav.ContentType, err)
	}
	parts, err := multipart.NewReader(strings.NewReader(string(nav.Body)), params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatalf("read multipart body: %v", err)
	}
	defer parts.RemoveAll()
	if got := parts.Value["title"]; len(got) != 1 || got[0] != "A note" {
		t.Errorf("title = %v", got)
	}
	if got := parts.Value["tag"]; len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Errorf("tags = %v", got)
	}
}

func TestBrowserGETFormKeepsItsQueryAndRejectsNonWebAction(t *testing.T) {
	nav, err := browserFormNavigation(webForm{Action: "/search?lang=en"},
		"https://example.com/", url.Values{"q": {"handheld browser"}})
	if err != nil {
		t.Fatal(err)
	}
	if nav.Method != "" || len(nav.Body) != 0 ||
		nav.URL != "https://example.com/search?lang=en&q=handheld+browser" {
		t.Fatalf("GET form request = %+v", nav)
	}
	if _, err := browserFormNavigation(webForm{Action: "javascript:alert(1)"},
		"https://example.com/", url.Values{"q": {"x"}}); err == nil {
		t.Fatal("a non-web form action was accepted")
	}
}

func TestBrowserPOSTRedirectKeepsBodyAndRefusesDowngrade(t *testing.T) {
	var received atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/finish", http.StatusTemporaryRedirect)
			return
		}
		received.Store(true)
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || string(body) != "answer=42" {
			t.Errorf("307 result: method=%s body=%q error=%v", r.Method, body, err)
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<p>done</p>")
	}))
	defer srv.Close()
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: textBrowserRedirectPolicy}
	nav := browserNavigation{
		URL: srv.URL + "/start", Method: http.MethodPost,
		Body: []byte("answer=42"), ContentType: "application/x-www-form-urlencoded",
	}
	if _, err := fetchTextBrowserDocumentRequest(context.Background(), client, nav); err != nil || !received.Load() {
		t.Fatalf("307 POST: received=%v error=%v", received.Load(), err)
	}
	from := httptest.NewRequest(http.MethodPost, "https://example.com/start", nil)
	to := httptest.NewRequest(http.MethodPost, "http://example.com/finish", nil)
	if err := textBrowserRedirectPolicy(to, []*http.Request{from}); err == nil {
		t.Fatal("HTTPS POST was allowed to redirect to plain HTTP")
	}
}

// TestBrowserMultipartFormSendsAFile exercises the whole file path: a parsed
// <input type=file>, a chosen local file, the multipart request and the local
// server's view of its filename, bytes, other fields and cookies.
func TestBrowserMultipartFormSendsAFile(t *testing.T) {
	upload := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(upload, []byte("hello upload"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotName, gotBody, gotField, gotCookie, gotSession string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/form":
			http.SetCookie(w, &http.Cookie{Name: "start", Value: "ready", Path: "/"})
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<form method="POST" action="/upload" enctype="multipart/form-data"><input name="title"><input type="file" name="attachment"><button type="submit">Send</button></form>`)
		case "/upload":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("parse multipart: %v", err)
				return
			}
			file, hdr, err := r.FormFile("attachment")
			if err != nil {
				t.Errorf("attachment: %v", err)
				return
			}
			defer file.Close()
			body, _ := io.ReadAll(file)
			gotName, gotBody = hdr.Filename, string(body)
			gotField = r.FormValue("title")
			if c, err := r.Cookie("start"); err == nil {
				gotCookie = c.Value
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "sent", Path: "/"})
			http.Redirect(w, r, "/done", http.StatusSeeOther)
		case "/done":
			if c, err := r.Cookie("session"); err == nil {
				gotSession = c.Value
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<p>sent</p>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := &http.Client{
		Timeout:       5 * time.Second,
		Jar:           newBrowserCookieJar(filepath.Join(t.TempDir(), "cookies.json")),
		CheckRedirect: textBrowserRedirectPolicy,
	}
	ctx := context.Background()
	formPage, err := fetchTextBrowserDocument(ctx, client, srv.URL+"/form")
	if err != nil {
		t.Fatalf("get form: %v", err)
	}
	doc := parseWebPage(string(formPage.Body), "", formPage.URL.String())
	if doc == nil {
		t.Fatal("form page did not parse")
	}
	const variable = "browser_form_file_test"
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	var form webForm
	var fileCtrl *webControl
	for _, ctrl := range browserFormControls(Element{Variable: variable}) {
		switch ctrl.Kind {
		case "submit":
			form = ctrl.Form
		case "file":
			fileCtrl = ctrl
		}
	}
	if fileCtrl == nil {
		t.Fatal("file input did not parse")
	}
	fileCtrl.Value = upload
	nav, err := browserFormNavigationFiles(form, formPage.URL.String(), url.Values{"title": {"A note"}}, map[string]string{fileCtrl.Name: upload})
	if err != nil {
		t.Fatalf("build upload: %v", err)
	}
	result, err := fetchTextBrowserDocumentRequest(ctx, client, nav)
	if err != nil {
		t.Fatalf("post upload: %v", err)
	}
	if result.URL.String() != srv.URL+"/done" {
		t.Fatalf("landed on %s", result.URL)
	}
	if gotName != "upload.txt" || gotBody != "hello upload" {
		t.Fatalf("server saw file %q %q", gotName, gotBody)
	}
	if gotField != "A note" || gotCookie != "ready" || gotSession != "sent" {
		t.Fatalf("fields/cookies: title=%q start=%q session=%q", gotField, gotCookie, gotSession)
	}
}
