package main

// brw_captchasolver.go — CAPTCHA solving through an external service.
//
// webpage_captcha.go is the honesty half: the reader shows a widget's box and
// names its service, and says the check cannot be completed here, because the
// services grade their challenges against browser facts this engine does not
// have. This file is the opt-in way past that for the mounts a form carries: a
// service the user chose and paid for solves the challenge remotely and hands
// back a token, and the reader puts it where the site's own handler looks for
// it — the form's `g-recaptcha-response`, `h-captcha-response` or
// `cf-turnstile-response` field — so the form submits the way it always does.
//
// The service is off. Turning it on is a decision with a cost per solve and a
// privacy shape the settings name: the page's address and the widget's site
// key go to the service, exactly what solving means, and the user's key is
// stored encrypted like every other credential in the config (secretstore.go
// seals keys whose name says api_key). A challenge page that *is* the check —
// Google's /sorry, Cloudflare's interstitial — is not solved here: its answer
// must reach the service's own endpoint, not a form field, and pretending
// otherwise would submit a form the user never saw.
//
// The token lives for the request it serves. It is kept in memory, keyed by
// the page and the site key, and expired after the services' own answer
// window (two minutes), because a reCAPTCHA token past that is refused by the
// site. Nothing is written to disk.
//
// The two services use the same task shape (createTask, then getTaskResult
// until the token is ready), so one client serves both; they differ in the
// task-type names and the polling pace, which the table below carries.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The settings' keys in the config's custom block (jukauser.json). The key's
// name contains api_key, so secretstore.go treats it as a credential: a plain
// value the config carried is sealed at startup, and this file stores and
// reads it sealed (EncryptString/DecryptString).
const (
	brwCaptchaServiceKey = "browserCaptchaService"
	brwCaptchaApiKey     = "browserCaptchaApiKey"
)

// brwCaptchaSolver is one solving service as the reader speaks it: its choice
// id, its API root, the task types its API names for the three widgets the
// reader mounts, and how fast it tolerates polling.
type brwCaptchaSolver struct {
	ID          string
	Name        string
	API         string
	RecaptchaV2 string
	HCaptcha    string
	Turnstile   string
	PollEvery   time.Duration
	MaxWait     time.Duration
}

// brwCaptchaSolvers are the services Settings offers, in its order. Off leads.
var brwCaptchaSolvers = []brwCaptchaSolver{
	{ID: "off", Name: "Off", PollEvery: time.Second},
	{
		ID: "2captcha", Name: "2Captcha", API: "https://api.2captcha.com",
		RecaptchaV2: "RecaptchaV2TaskProxyLess", HCaptcha: "HCaptchaTaskProxyLess",
		Turnstile: "AntiTurnstileTaskProxyLess",
		PollEvery: 5 * time.Second, MaxWait: 3 * time.Minute,
	},
	{
		ID: "anticaptcha", Name: "Anti-Captcha", API: "https://api.anti-captcha.com",
		RecaptchaV2: "NoCaptchaTaskProxyless", HCaptcha: "HCaptchaTaskProxyless",
		Turnstile: "TurnstileTaskProxyless",
		PollEvery: 5 * time.Second, MaxWait: 3 * time.Minute,
	},
}

// brwCaptchaSolverFor finds the configured service. An unknown id is Off.
func brwCaptchaSolverFor(c *Config) brwCaptchaSolver {
	choice := strings.ToLower(strings.TrimSpace(brwSetting(c, brwCaptchaServiceKey)))
	for _, solver := range brwCaptchaSolvers {
		if solver.ID == choice {
			return solver
		}
	}
	return brwCaptchaSolvers[0]
}

// brwCaptchaSolveEnabled reports whether the solver is configured: a service
// chosen and a key stored. It decrypts the key, so it is for the solve paths,
// not the render loop.
func brwCaptchaSolveEnabled(c *Config) (brwCaptchaSolver, string) {
	solver := brwCaptchaSolverFor(c)
	if solver.ID == "off" {
		return solver, ""
	}
	key := brwCaptchaKeyOf(c)
	return solver, key
}

// brwCaptchaKeyOf reads and opens the stored API key. A value that will not
// open (a key from another device) reads as missing, so the solve path says
// the solver is not configured rather than sending an empty key.
func brwCaptchaKeyOf(c *Config) string {
	stored := strings.TrimSpace(brwSetting(c, brwCaptchaApiKey))
	if stored == "" {
		return ""
	}
	if isEncryptedSecret(stored) {
		if plain, err := DecryptString(stored); err == nil {
			return strings.TrimSpace(plain)
		}
		return ""
	}
	return stored
}

// brwCaptchaStoreKey seals and stores an API key the keyboard produced.
func brwCaptchaStoreKey(c *Config, key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		brwStore(c, brwCaptchaApiKey, "")
		return
	}
	if sealed, err := EncryptString(key); err == nil {
		brwStore(c, brwCaptchaApiKey, sealed)
		return
	}
	brwStore(c, brwCaptchaApiKey, key)
}

// ── Tokens ────────────────────────────────────────────────────────────────

// brwCaptchaToken is one solved token, in memory for the page that asked.
type brwCaptchaToken struct {
	Token   string
	Service string
	At      time.Time
}

// brwCaptchaTokens holds the tokens by "page|sitekey". The load goroutine
// writes after a solve; the submit path reads; the mutex covers both.
var brwCaptchaTokens = struct {
	mu     sync.Mutex
	byPage map[string]brwCaptchaToken
}{byPage: make(map[string]brwCaptchaToken)}

// brwCaptchaTokenKey names a token.
func brwCaptchaTokenKey(pageURL, sitekey string) string {
	return strings.ToLower(strings.TrimSpace(pageURL)) + "|" + strings.TrimSpace(sitekey)
}

// brwCaptchaTokenPut remembers a solved token.
func brwCaptchaTokenPut(pageURL, sitekey, token, service string) {
	brwCaptchaTokens.mu.Lock()
	defer brwCaptchaTokens.mu.Unlock()
	// Expire everything older than two minutes as the map is touched; the
	// services' answers stop being accepted by the sites after that, so a
	// stale token must never be sent.
	now := time.Now()
	for key, tok := range brwCaptchaTokens.byPage {
		if now.Sub(tok.At) > 2*time.Minute {
			delete(brwCaptchaTokens.byPage, key)
		}
	}
	brwCaptchaTokens.byPage[brwCaptchaTokenKey(pageURL, sitekey)] = brwCaptchaToken{Token: token, Service: service, At: now}
}

// brwCaptchaTokenGet reads a token still inside its window.
func brwCaptchaTokenGet(pageURL, sitekey string) (string, bool) {
	brwCaptchaTokens.mu.Lock()
	defer brwCaptchaTokens.mu.Unlock()
	tok, ok := brwCaptchaTokens.byPage[brwCaptchaTokenKey(pageURL, sitekey)]
	if !ok || time.Since(tok.At) > 2*time.Minute {
		return "", false
	}
	return tok.Token, true
}

// brwCaptchaTokenForget drops a token that a submit used, so a second submit
// asks the service again rather than resending a spent one.
func brwCaptchaTokenForget(pageURL, sitekey string) {
	brwCaptchaTokens.mu.Lock()
	defer brwCaptchaTokens.mu.Unlock()
	delete(brwCaptchaTokens.byPage, brwCaptchaTokenKey(pageURL, sitekey))
}

// ── The service client ────────────────────────────────────────────────────

// brwCaptchaTaskRequest is createTask's body.
type brwCaptchaTaskRequest struct {
	ClientKey string         `json:"clientKey"`
	Task      map[string]any `json:"task"`
}

// brwCaptchaTaskReply is createTask's and getTaskResult's shared shape: an
// error id and text, a task id, and, when the task is done, the solution.
type brwCaptchaTaskReply struct {
	ErrorID          int             `json:"errorId"`
	ErrorDescription string          `json:"errorDescription"`
	TaskID           json.RawMessage `json:"taskId"`
	Status           int             `json:"status"`
	Solution         struct {
		GRecaptchaResponse string `json:"gRecaptchaResponse"`
		Token              string `json:"token"`
	} `json:"solution"`
}

// brwCaptchaTaskTypeID names the task type a solver's API uses for a widget.
func brwCaptchaTaskTypeID(solver brwCaptchaSolver, provider string) string {
	switch {
	case strings.Contains(provider, "hCaptcha"):
		return solver.HCaptcha
	case strings.Contains(provider, "Turnstile"):
		return solver.Turnstile
	default:
		return solver.RecaptchaV2
	}
}

// brwCaptchaSubmitToken is the field name the site's handler reads the token
// from, per service. hCaptcha's own handler also accepts the reCAPTCHA name;
// both are sent.
func brwCaptchaSubmitFields(provider string) []string {
	switch {
	case strings.Contains(provider, "hCaptcha"):
		return []string{"h-captcha-response", "g-recaptcha-response"}
	case strings.Contains(provider, "Turnstile"):
		return []string{"cf-turnstile-response"}
	default:
		return []string{"g-recaptcha-response"}
	}
}

// brwCaptchaSolve asks the service to solve one mount, waits for the token,
// and remembers it. It returns a reader-facing word for what happened, for
// the toast and Dev console.
func brwCaptchaSolve(solver brwCaptchaSolver, key, pageURL string, mount webCaptchaMount) (string, error) {
	task := map[string]any{
		"type":       brwCaptchaTaskTypeID(solver, mount.Provider),
		"websiteURL": pageURL,
		"websiteKey": mount.Sitekey,
	}
	body, err := json.Marshal(brwCaptchaTaskRequest{ClientKey: key, Task: task})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodPost, solver.API+"/createTask", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("the solver did not answer: %v", err)
	}
	defer resp.Body.Close()
	var created brwCaptchaTaskReply
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&created); err != nil {
		return "", fmt.Errorf("the solver's answer did not read: %v", err)
	}
	if created.ErrorID != 0 {
		return "", fmt.Errorf("%s", brwCaptchaSolverError(created.ErrorDescription))
	}
	if len(created.TaskID) == 0 {
		return "", fmt.Errorf("the solver named no task")
	}
	// The task id may arrive as a number or a string, per service.
	taskID := strings.Trim(string(created.TaskID), `"`)

	deadline := time.Now().Add(solver.MaxWait)
	pollBody, _ := json.Marshal(map[string]any{"clientKey": key, "taskId": taskID})
	for time.Now().Before(deadline) {
		time.Sleep(solver.PollEvery)
		poll, err := http.NewRequest(http.MethodPost, solver.API+"/getTaskResult", bytes.NewReader(pollBody))
		if err != nil {
			return "", err
		}
		poll.Header.Set("Content-Type", "application/json")
		answer, err := client.Do(poll)
		if err != nil {
			return "", fmt.Errorf("the solver stopped answering: %v", err)
		}
		var result brwCaptchaTaskReply
		err = json.NewDecoder(io.LimitReader(answer.Body, 1<<20)).Decode(&result)
		answer.Body.Close()
		if err != nil {
			return "", fmt.Errorf("the solver's answer did not read: %v", err)
		}
		if result.ErrorID != 0 {
			return "", fmt.Errorf("%s", brwCaptchaSolverError(result.ErrorDescription))
		}
		if result.Status == 1 {
			token := result.Solution.GRecaptchaResponse
			if token == "" {
				token = result.Solution.Token
			}
			if token == "" {
				return "", fmt.Errorf("the solver answered without a token")
			}
			return token, nil
		}
	}
	return "", fmt.Errorf("the solver ran out of its %s window", solver.MaxWait)
}

// brwCaptchaSolverError turns a service's error text into one line.
func brwCaptchaSolverError(desc string) string {
	desc = strings.TrimSpace(desc)
	if desc == "" {
		return "the service refused the task"
	}
	return desc
}

// ── The page hook ─────────────────────────────────────────────────────────

// brwCaptchaPageLoaded is the load-completion hook: when the page carries
// mounts inside forms and the solver is configured, solve the first not yet
// answered one in the background and drop its token into the form's hidden
// fields. One mount per page load is solved — the usual shape (a sign-in's
// single check); a page of several checks solves the first and says so.
func brwCaptchaPageLoaded(c *Config, variable, pageURL string, doc *webDocument) {
	if c == nil || doc == nil || strings.TrimSpace(pageURL) == "" {
		return
	}
	mounts := make([]webCaptchaMount, 0, len(doc.Captchas))
	for _, mount := range doc.Captchas {
		if mount.Sitekey != "" && mount.FormID != 0 {
			mounts = append(mounts, mount)
		}
	}
	if len(mounts) == 0 {
		return
	}
	solver, key := brwCaptchaSolveEnabled(c)
	if solver.ID == "off" {
		return
	}
	if key == "" {
		brwDevLogConsole("error", "CAPTCHA solver: no API key is stored — Settings → Browser → Captcha solver")
		return
	}
	if _, ok := brwCaptchaTokenGet(pageURL, mounts[0].Sitekey); ok {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "captcha solve failed: %v", r)
			}
		}()
		started := time.Now()
		token, err := brwCaptchaSolve(solver, key, pageURL, mounts[0])
		if err != nil {
			brwDevLogConsole("error", "CAPTCHA solver: "+err.Error())
			ShowToast("CAPTCHA not solved: "+err.Error(), ToastKindWarning)
			return
		}
		brwCaptchaTokenPut(pageURL, mounts[0].Sitekey, token, solver.Name)
		if doc2 := browserDocumentFor(variable); doc2 == doc {
			brwCaptchaApplyToken(doc, mounts[0], token)
		}
		ShowToast(mounts[0].Provider+" solved by "+solver.Name+" in "+
			time.Since(started).Round(time.Second).String()+" — submit the form", ToastKindSuccess)
	}()
}

// brwCaptchaApplyToken adds the response fields a site's handler reads to the
// mount's form. The field names are the services' own; a form that already
// carries one (the page's own markup sometimes does) is not overwritten.
func brwCaptchaApplyToken(doc *webDocument, mount webCaptchaMount, token string) {
	if doc == nil || token == "" {
		return
	}
	doc.mu.Lock()
	defer doc.mu.Unlock()
	if doc.FormHidden == nil {
		doc.FormHidden = map[int][]webHiddenField{}
	}
	fields := doc.FormHidden[mount.FormID]
	for _, name := range brwCaptchaSubmitFields(mount.Provider) {
		has := false
		for _, field := range fields {
			if strings.EqualFold(field.Name, name) {
				has = true
				break
			}
		}
		if !has {
			fields = append(fields, webHiddenField{Name: name, Value: token})
		}
	}
	doc.FormHidden[mount.FormID] = fields
}

// brwCaptchaTokenForSubmit is the submit path's read: the token solved for
// this page, if it is still fresh. The caller forgets it once sent.
func brwCaptchaTokenForSubmit(pageURL, sitekey string) (string, bool) {
	return brwCaptchaTokenGet(pageURL, sitekey)
}

// ── Settings → Browser ────────────────────────────────────────────────────

// brwCaptchaServiceSettingsRow is Settings → Browser → Captcha solver: which
// service, if any, answers the page's checks. Off is the first stop and the
// default: solving is a paid, third-party act the user has to ask for.
func brwCaptchaServiceSettingsRow() setRow {
	options := make([]setOption, 0, len(brwCaptchaSolvers))
	for _, solver := range brwCaptchaSolvers {
		options = append(options, setOption{Value: solver.ID, Label: solver.Name})
	}
	return setRow{
		ID: "captchaService", Label: "Captcha solver", Kind: setKindChoice,
		Detail:  setStatic("Solve a form's CAPTCHA through a paid service · the page's address and the widget's site key go to it"),
		Options: func(c *Config) []setOption { return options },
		Current: func(c *Config) int {
			id := strings.ToLower(strings.TrimSpace(brwSetting(c, brwCaptchaServiceKey)))
			if id == "" {
				id = "off"
			}
			for i, option := range options {
				if option.Value == id {
					return i
				}
			}
			return 0
		},
		Choose: func(c *Config, value string) {
			setStoreString(c, brwCaptchaServiceKey, value)
			name := value
			for _, solver := range brwCaptchaSolvers {
				if solver.ID == value {
					name = solver.Name
				}
			}
			setToast("Captcha solver: " + name)
		},
	}
}

// brwCaptchaKeySettingsRow is Settings → Browser → Captcha solver's key. The
// row is a text one through the browser's own keyboard (brwPref), so a
// half-typed key is never stored, and the value reads masked.
func brwCaptchaKeySettingsRow() setRow {
	return setRow{
		ID: "captchaKey", Label: "Captcha solver key", Kind: setKindAction,
		Detail: setStatic("The service's client key, stored encrypted on this device"),
		Value: func(c *Config) string {
			if key := brwCaptchaKeyOf(c); key != "" {
				return "Stored"
			}
			return "Not stored"
		},
		Open: func(c *Config) {
			brwOpenPrefKeyboard(c, brwPrefCaptchaKey)
		},
	}
}
