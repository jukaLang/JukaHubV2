package main

// browser_devlog.go — the network and the console, kept for Dev tools.
//
// A page the reader renders wrong is hard to debug on a handheld: the debug
// log lines every request prints are the app's own, in order of the fetch
// passes, and a page's own console output only reached the debug log through
// nLog. This file keeps a bounded, page-scoped record of both — every request
// the reader put on the wire (or answered from its cache, or refused) and
// everything a page's scripts printed — so Dev tools (brw_devtools.go) can
// show the two lists of the page on screen.
//
// The record is written from the same places the requests happen, so it cannot
// drift from what the page really did:
//
//   - browserEncodingTransport.RoundTrip sees every browser request after its
//     encoding negotiation, whatever pass issued it — the document, a
//     stylesheet, a picture, a page script's fetch or XHR — with the status,
//     the size and the time it took;
//   - browserHTTPGetCached logs what it answers from the disk cache, which
//     never reaches the transport, so a cached page's loads still read whole;
//   - browserRequestBlocked logs what the ad filter refused;
//   - nLog carries the page's own console output across.
//
// Everything is bounded: a page of thousands of small requests, or a script
// that logs in a loop, holds a fixed ring. A new navigation resets both rings,
// so the panel always describes the page on screen. The rings live for the
// session only — Dev tools is a debugging surface, not a history.

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

// brwDevNetMax and brwDevConsoleMax are the ring sizes: the newest entry
// replaces the oldest past them.
const (
	brwDevNetMax     = 500
	brwDevConsoleMax = 150
)

// brwDevNetEntry is one request in the network tab.
type brwDevNetEntry struct {
	// Kind is what the request was for, from its Sec-Fetch-Dest (the document,
	// a stylesheet, a picture, a page script's fetch) or "blocked".
	Kind string
	// Method is the HTTP verb; POST says a form was submitted.
	Method string
	URL    string
	// Status is the response code; 0 with an Error is a request that never
	// answered, and 200 with "cache" is one answered from the disk cache.
	Status int
	Error  string
	Bytes  int64
	// Millis is the wire time in milliseconds; cache hits and refused
	// requests report 0.
	Millis int64
	// Blocked marks what the ad and tracker filter refused before the wire.
	Blocked bool
	// Cached marks what the disk cache answered without the wire.
	Cached bool
	// At is when the entry was written, for the tab's clock column.
	At time.Time
}

// brwDevConsoleEntry is one line of the page's console output.
type brwDevConsoleEntry struct {
	Level string // log, info, debug, warn or error
	Text  string
	At    time.Time
}

// brwDevLog holds both rings for the page being read.
type brwDevLog struct {
	mu      sync.Mutex
	net     []brwDevNetEntry
	console []brwDevConsoleEntry
}

// brwDevLogState is the session's record. Reset at every navigation.
var brwDevLogState brwDevLog

// brwDevLogReset empties both rings for a new page.
func brwDevLogReset() {
	brwDevLogState.mu.Lock()
	defer brwDevLogState.mu.Unlock()
	brwDevLogState.net = nil
	brwDevLogState.console = nil
}

// brwDevKindFromDest names a request from its Sec-Fetch-Dest header, the one
// value every browser request the reader sends carries. A destination the
// reader does not send today is shown as the header spelled it.
func brwDevKindFromDest(dest string) string {
	switch dest {
	case "document":
		return "document"
	case "style":
		return "style"
	case "script":
		return "script"
	case "image":
		return "image"
	case "font":
		return "font"
	case "empty":
		return "fetch"
	case "video", "audio":
		return "media"
	case "iframe", "frame":
		return "frame"
	case "":
		return "other"
	default:
		return dest
	}
}

// brwDevLogWire records one request that reached the shared transport: the
// request's own headers say what it was for, the response says how it went.
func brwDevLogWire(req *http.Request, resp *http.Response, err error, took time.Duration) {
	if req == nil || req.URL == nil {
		return
	}
	entry := brwDevNetEntry{
		Kind:   brwDevKindFromDest(req.Header.Get("Sec-Fetch-Dest")),
		Method: req.Method,
		URL:    req.URL.String(),
		At:     time.Now(),
		Millis: took.Milliseconds(),
	}
	if len(entry.URL) > 512 {
		entry.URL = entry.URL[:512]
	}
	switch {
	case err != nil:
		entry.Error = "failed"
	case resp == nil:
		entry.Error = "failed"
	default:
		entry.Status = resp.StatusCode
		if resp.ContentLength >= 0 {
			entry.Bytes = resp.ContentLength
		}
	}
	brwDevLogPushNet(entry)
}

// brwDevLogCached records a subresource answered from the disk cache, which
// never reaches the transport. kind is the fetch pass's own name ("image",
// "style", "script", "font").
func brwDevLogCached(kind, address string, bytes int64) {
	if address == "" {
		return
	}
	if kind == "" {
		kind = "cache"
	}
	if len(address) > 512 {
		address = address[:512]
	}
	brwDevLogPushNet(brwDevNetEntry{
		Kind: kind, Method: http.MethodGet, URL: address, Status: http.StatusOK,
		Bytes: bytes, Cached: true, At: time.Now(),
	})
}

// brwDevLogBlocked records what the ad and tracker filter refused. kind is
// known where the refusing pass says it; the count is the same one the filter
// chip and Site info show.
func brwDevLogBlocked(kind, address string) {
	if address == "" {
		return
	}
	if kind == "" {
		kind = "request"
	}
	if len(address) > 512 {
		address = address[:512]
	}
	brwDevLogPushNet(brwDevNetEntry{
		Kind: "blocked", Method: http.MethodGet, URL: address, Blocked: true,
		At: time.Now(),
	})
}

// brwDevLogConsole records a line of the page's own console output.
func brwDevLogConsole(level, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	switch level {
	case "log", "info", "debug", "warn", "error":
	default:
		level = "log"
	}
	if len(text) > 600 {
		text = text[:600] + "…"
	}
	brwDevLogState.mu.Lock()
	defer brwDevLogState.mu.Unlock()
	brwDevLogState.console = append(brwDevLogState.console, brwDevConsoleEntry{Level: level, Text: text, At: time.Now()})
	if len(brwDevLogState.console) > brwDevConsoleMax {
		brwDevLogState.console = brwDevLogState.console[len(brwDevLogState.console)-brwDevConsoleMax:]
	}
}

// brwDevLogPushNet appends to the network ring under the cap.
func brwDevLogPushNet(entry brwDevNetEntry) {
	brwDevLogState.mu.Lock()
	defer brwDevLogState.mu.Unlock()
	brwDevLogState.net = append(brwDevLogState.net, entry)
	if len(brwDevLogState.net) > brwDevNetMax {
		brwDevLogState.net = brwDevLogState.net[len(brwDevLogState.net)-brwDevNetMax:]
	}
}

// brwDevLogNet copies the network ring for the panel.
func brwDevLogNet() []brwDevNetEntry {
	brwDevLogState.mu.Lock()
	defer brwDevLogState.mu.Unlock()
	if len(brwDevLogState.net) == 0 {
		return nil
	}
	out := make([]brwDevNetEntry, len(brwDevLogState.net))
	copy(out, brwDevLogState.net)
	return out
}

// brwDevLogConsoleAll copies the console ring for the panel.
func brwDevLogConsoleAll() []brwDevConsoleEntry {
	brwDevLogState.mu.Lock()
	defer brwDevLogState.mu.Unlock()
	if len(brwDevLogState.console) == 0 {
		return nil
	}
	out := make([]brwDevConsoleEntry, len(brwDevLogState.console))
	copy(out, brwDevLogState.console)
	return out
}

// brwDevLogNetCount is how many entries the network tab holds.
func brwDevLogNetCount() int {
	brwDevLogState.mu.Lock()
	defer brwDevLogState.mu.Unlock()
	return len(brwDevLogState.net)
}

// brwDevLogConsoleCount is how many lines the console tab holds.
func brwDevLogConsoleCount() int {
	brwDevLogState.mu.Lock()
	defer brwDevLogState.mu.Unlock()
	return len(brwDevLogState.console)
}
