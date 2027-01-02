package main

// webscript.go — the original script pass of the built-in browser.
//
// A page load runs its scripts through the DOM pass (webJSRunPageFor in
// webdom_runtime.go: a real document, timers, fetch, modules), which falls
// back to the pass kept here when it cannot start.
//
// This pass (runWebPageScriptsLegacy) runs scripts in an embedded
// ES5/ES6 engine (goja) with a small stub document. document.write output is
// spliced back into the page where its script stood, so the text, link,
// stylesheet and image passes that follow see the markup the script produced.
// Every limit here exists for the handheld's 1 GB of RAM and slow CPU: a
// script can never hang the page load or grow the source without bound.

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime/metrics"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

const (
	webMaxScripts       = 16
	webScriptMaxBytes   = 512 << 10 // combined size of all scripts a page may run
	webScriptRunTimeout = 2 * time.Second
	webScriptBudget     = 5 * time.Second // wall-clock budget for the whole script pass
	// webScriptMaxOutput caps everything document.write may add to one page:
	// a loop of writes used to grow the source for the full two seconds, far
	// past what the handheld can hold.
	webScriptMaxOutput = 1 << 20
	// webScriptMaxTimers caps the setTimeout/requestAnimationFrame callbacks
	// one page may queue; each still runs under the pass budget.
	webScriptMaxTimers = 32
	// webScriptMaxStack bounds JavaScript recursion, which otherwise grows the
	// engine's stack on the Go heap until the timeout fires.
	webScriptMaxStack = 4096
	// webScriptMaxHeapGrowth is how much the live heap may grow while one
	// script runs before it is stopped: the engine has no memory limit of its
	// own, and two seconds of allocation is enough to get the hub killed.
	webScriptMaxHeapGrowth = 128 << 20
)

var (
	webScriptTagRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`) })
	webScriptSrcRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)\bsrc\s*=\s*["']?([^"'\s>]+)`) })
	webScriptTypeRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)\btype\s*=\s*["']?([^"'\s>]+)`) })
)

// runWebPageScriptsLegacy executes the page's classic JavaScript in document
// order against a stub document and returns the source with each script tag
// replaced by whatever it wrote. It is the DOM pass's fallback.
func runWebPageScriptsLegacy(source string, base *url.URL) string {
	// The pass exists for document.write (and writeln, which starts with the
	// same text). A page without that call has nothing this pass can add, and
	// the tag regex over CNN's 7 MB front page cost 280 ms of the load before
	// the page the reader waits for. Computed access (document["write"]) is
	// not caught here; the DOM pass, which every page it can take runs through,
	// still handles it.
	if !strings.Contains(asciiLower(source), "document.write") {
		return source
	}
	matches := webScriptTagRe().FindAllStringSubmatchIndex(source, -1)
	if len(matches) == 0 {
		return source
	}
	deadline := time.Now().Add(webScriptBudget)
	rt := goja.New()
	rt.SetMaxCallStackSize(webScriptMaxStack)
	var written strings.Builder
	var timers []goja.Callable
	// outTotal is what earlier scripts already wrote into the page.
	outTotal := 0

	doc := rt.NewObject()
	write := func(newline string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			for _, arg := range call.Arguments {
				text := arg.String()
				if outTotal+written.Len()+len(text) > webScriptMaxOutput {
					rt.Interrupt("document.write limit")
					return goja.Undefined()
				}
				written.WriteString(text)
			}
			if outTotal+written.Len()+len(newline) > webScriptMaxOutput {
				rt.Interrupt("document.write limit")
				return goja.Undefined()
			}
			written.WriteString(newline)
			return goja.Undefined()
		}
	}
	_ = doc.Set("write", write(""))
	_ = doc.Set("writeln", write("\n"))
	noop := func(goja.FunctionCall) goja.Value { return goja.Undefined() }
	_ = doc.Set("addEventListener", noop)
	_ = doc.Set("getElementById", func(goja.FunctionCall) goja.Value { return goja.Null() })
	_ = doc.Set("querySelector", func(goja.FunctionCall) goja.Value { return goja.Null() })
	_ = doc.Set("createElement", func(goja.FunctionCall) goja.Value { return rt.NewObject() })
	_ = doc.Set("readyState", "complete")

	win := rt.NewObject()
	_ = win.Set("document", doc)
	_ = win.Set("addEventListener", noop)
	queue := func(call goja.FunctionCall) goja.Value {
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok && len(timers) < webScriptMaxTimers {
			timers = append(timers, fn)
		}
		return goja.Undefined()
	}
	_ = win.Set("setTimeout", queue)
	_ = win.Set("requestAnimationFrame", queue)
	_ = rt.Set("window", win)
	_ = rt.Set("document", doc)
	_ = rt.Set("setTimeout", queue)
	console := rt.NewObject()
	for _, name := range []string{"log", "info", "warn", "error", "debug"} {
		_ = console.Set(name, noop)
	}
	_ = rt.Set("console", console)

	var out strings.Builder
	last, budget, count := 0, webScriptMaxBytes, 0
	for _, m := range matches {
		out.WriteString(source[last:m[0]])
		last = m[1]
		attrs := source[m[2]:m[3]]
		if typ := webScriptTypeRe().FindStringSubmatch(attrs); typ != nil {
			kind := strings.ToLower(typ[1])
			if kind != "text/javascript" && kind != "application/javascript" && kind != "module" {
				continue
			}
		}
		if count >= webMaxScripts {
			break
		}
		count++
		code := source[m[4]:m[5]]
		if src := webScriptSrcRe().FindStringSubmatch(attrs); src != nil {
			code = fetchWebScript(base, htmlAttrValue(src[1]), budget, deadline)
		}
		if code == "" || len(code) > budget {
			continue
		}
		// The pass budget holds for running too, not only for fetching:
		// sixteen scripts at two seconds each was half a minute of a frozen
		// loading card.
		remaining := time.Until(deadline)
		if remaining <= 0 {
			continue
		}
		budget -= len(code)
		written.Reset()
		runWebScript(rt, code, remaining)
		outTotal += written.Len()
		out.WriteString(written.String())
	}
	out.WriteString(source[last:])

	// Callbacks queued with setTimeout run once the page's scripts are done.
	for _, fn := range timers {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		written.Reset()
		runWebCallback(rt, fn, remaining)
		outTotal += written.Len()
		out.WriteString(written.String())
	}
	return out.String()
}

// runWebScript runs one script, interrupting it if it exceeds the per-script
// timeout (or what is left of the pass), or grows the heap too far. Errors are
// ignored: a broken script must not stop the page.
func runWebScript(rt *goja.Runtime, code string, remaining time.Duration) {
	// Compile before starting the guard: goja cannot interrupt compilation, so
	// a slow compile must not consume the script's run budget or leave an
	// interrupt pending for its first instruction. Large scripts reuse the DOM
	// pass's compiled-program cache, so a reload does not compile them again.
	started := time.Now()
	prog := webJSProgramCached("", code)
	if prog == nil {
		p, err := webJSCompileProgram("", code)
		if err != nil {
			return
		}
		webJSProgramKeep("", code, p)
		prog = p
	}
	if elapsed := time.Since(started); remaining > 0 {
		remaining -= elapsed
		if remaining <= 0 {
			return
		}
	}
	stop := webScriptGuard(rt, remaining)
	_, _ = rt.RunProgram(prog)
	stop()
	rt.ClearInterrupt()
}

func runWebCallback(rt *goja.Runtime, fn goja.Callable, remaining time.Duration) {
	stop := webScriptGuard(rt, remaining)
	_, _ = fn(goja.Undefined())
	stop()
	rt.ClearInterrupt()
}

// webScriptGuard interrupts rt when the run outlasts min(webScriptRunTimeout,
// remaining) or the live heap grows by webScriptMaxHeapGrowth. The returned
// function ends the watch and returns only once the watching goroutine has:
// an Interrupt that fires just as a script returns must land before the
// caller's ClearInterrupt, not after it, where it would kill the next script
// at its first instruction.
func webScriptGuard(rt *goja.Runtime, remaining time.Duration) func() {
	timeout := webScriptRunTimeout
	if remaining > 0 && remaining < timeout {
		timeout = remaining
	}
	done := make(chan struct{})
	exited := make(chan struct{})
	base := webLiveHeapBytes()
	go func() {
		defer close(exited)
		limit := time.NewTimer(timeout)
		defer limit.Stop()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-limit.C:
				rt.Interrupt("timeout")
				return
			case <-tick.C:
				// The live heap is only measured at a collection, so garbage a
				// script drops cannot trip this; memory it keeps does, as the
				// growth itself makes the collector run.
				if now := webLiveHeapBytes(); base > 0 && now > base+webScriptMaxHeapGrowth {
					rt.Interrupt("memory limit")
					return
				}
			}
		}
	}()
	return func() {
		close(done)
		<-exited
	}
}

// webLiveHeapBytes is the live heap at the last collection (0 if the runtime
// does not report it).
func webLiveHeapBytes() uint64 {
	sample := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return sample[0].Value.Uint64()
}

// fetchWebScript downloads an external script, bounded by the remaining byte
// budget and the pass deadline. Anything unusual yields "" and is skipped.
func fetchWebScript(base *url.URL, ref string, limit int, deadline time.Time) string {
	if base == nil || limit <= 0 || time.Now().After(deadline) {
		return ""
	}
	target, err := base.Parse(ref)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") {
		return ""
	}
	if browserRequestBlocked(base.String(), target.String()) {
		return ""
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return ""
	}
	browserChromeResource(req.Header, "script", browserAcceptScript, base, target)
	// The deadline is on the context, so the client needs no timeout of its
	// own; it does need the jar, like every other browser request.
	resp, err := browserHTTPClient(0).Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	browserClientHintsNote(resp.Header, resp.Request.URL)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil || len(body) > limit {
		return ""
	}
	return string(body)
}

// ---------------------------------------------------------------- async generators
//
// goja has async functions and sync generators, but its parser rejects async generator functions
// (`async function* f(){}`, `async *m(){}`) with "Async generators are not supported yet". Modern
// bundles (the fetch/stream helpers in axios, streaming libraries, Next.js chunks) use them in shared
// chunks, and one SyntaxError there stops the whole bundle. webJSRewriteAsyncGenerators rewrites each
// async generator into a sync generator driven by the DOM prelude's __jhAgen adapter
// (webdom/62_esshims.js): `await x` becomes `yield __jhAgenAwait(x)`, `yield* x` becomes
// `yield __jhAgenStar(x)`, `for await (l of r) body` becomes a loop of await markers, and nested
// functions/classes/arrows are handled by their own scope. Scripts without async generator syntax are
// returned unchanged; a script the lexer cannot read is left for goja to report, as before.

// webJSSafeRewriteAsyncGen runs webJSRewriteAsyncGenerators behind a recover: the transform runs in
// Go, outside the script watchdog, so a bug must not take the page load down.
func webJSSafeRewriteAsyncGen(src string) (out string, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			out, ok = src, false
		}
	}()
	return webJSRewriteAsyncGenerators(src)
}

// webJSMaybeAsyncGen is a cheap pre-check for async generator syntax: an "async" word followed by
// white space and "*", or by "function", white space and "*".
func webJSMaybeAsyncGen(src string) bool {
	for from := 0; ; {
		i := strings.Index(src[from:], "async")
		if i < 0 {
			return false
		}
		i += from
		from = i + 5
		if i > 0 && webJSModIdentChar(src[i-1]) {
			continue
		}
		j := i + 5
		for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
			j++
		}
		if j < len(src) && src[j] == '*' {
			return true
		}
		if strings.HasPrefix(src[j:], "function") && (j+8 >= len(src) || !webJSModIdentChar(src[j+8])) {
			j += 8
			for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
				j++
			}
			if j < len(src) && src[j] == '*' {
				return true
			}
		}
	}
}

// webJSRewriteAsyncGenerators rewrites async generator functions and methods in a classic script (or
// an already module-transformed body) so goja can run them.
func webJSRewriteAsyncGenerators(src string) (string, bool) {
	if len(src) > webJSModMaxSource || !webJSMaybeAsyncGen(src) {
		return src, false
	}
	toks, err := webJSModLex(src, true)
	if err != nil {
		return src, false
	}
	a := &webJSAgenRewriter{src: src, toks: toks}
	out := a.rewrite(0, len(toks), false, true)
	if !a.changed {
		return src, false
	}
	return out, true
}

// webJSAgenRewriter walks a token slice and emits the rewritten source.
type webJSAgenRewriter struct {
	src     string
	toks    []webJSModToken
	changed bool
}

func (a *webJSAgenRewriter) text(i int) string {
	return a.src[a.toks[i].start:a.toks[i].end]
}

func (a *webJSAgenRewriter) isWord(i int, w string) bool {
	return i >= 0 && i < len(a.toks) && a.toks[i].kind == webJSModIdent && a.text(i) == w
}

func (a *webJSAgenRewriter) isPunct(i int, p string) bool {
	return i >= 0 && i < len(a.toks) && a.toks[i].kind == webJSModPunct && a.text(i) == p
}

// propertyName reports whether token i follows "." or "?." (so a keyword spelled there is a name).
func (a *webJSAgenRewriter) propertyName(i int) bool {
	return i > 0 && (a.isPunct(i-1, ".") || a.isPunct(i-1, "?."))
}

// endsExprToken reports whether token i can end an expression (for automatic semicolon insertion).
func (a *webJSAgenRewriter) endsExprToken(i int) bool {
	if i < 0 || i >= len(a.toks) {
		return false
	}
	t := a.toks[i]
	switch t.kind {
	case webJSModIdent:
		switch a.text(i) {
		case "return", "throw", "new", "typeof", "void", "delete", "in", "instanceof", "of", "else", "do",
			"case", "var", "let", "const", "function", "class", "extends", "async", "await", "yield",
			"default", "export", "import", "static", "get", "set":
			return false
		}
		return true
	case webJSModNumber, webJSModString, webJSModRegex, webJSModTemplate, webJSModTemplateTail, webJSModPrivate:
		return true
	case webJSModPunct:
		switch a.text(i) {
		case ")", "]", "}", "++", "--":
			return true
		}
	}
	return false
}

// continuesExpr reports whether token i can continue an expression begun on the previous line.
func (a *webJSAgenRewriter) continuesExpr(i int) bool {
	if i < 0 || i >= len(a.toks) {
		return false
	}
	t := a.toks[i]
	switch t.kind {
	case webJSModTemplate, webJSModTemplateHead:
		return true
	case webJSModIdent:
		w := a.text(i)
		return w == "in" || w == "instanceof"
	case webJSModPunct:
		switch a.text(i) {
		case ".", "?.", "(", "[", "+", "-", "*", "/", "%", "**", "=", "+=", "-=", "*=", "/=", "%=", "**=",
			"<<=", ">>=", ">>>=", "&=", "|=", "^=", "&&=", "||=", "??=", "==", "!=", "===", "!==", "<", ">",
			"<=", ">=", "&&", "||", "??", "&", "|", "^", "<<", ">>", ">>>", "?", ":", ",", "=>", "...":
			return true
		}
	}
	return false
}

// rewrite emits tokens [from, to). inGen is true inside the body of an async generator being
// rewritten (where await, yield* and for await become marker yields); stmtOK is true when the range
// is a statement list (a script, block or function body) and false for an expression range.
func (a *webJSAgenRewriter) rewrite(from, to int, inGen, stmtOK bool) string {
	if from >= to {
		return ""
	}
	var b strings.Builder
	last := a.toks[from].start
	copyTo := func(end int32) {
		if end > last {
			b.WriteString(a.src[last:end])
			last = end
		}
	}
	for i := from; i < to; {
		// async function* [name](params) { body }
		if a.isWord(i, "async") && !a.propertyName(i) && i+2 < to && a.isWord(i+1, "function") && a.isPunct(i+2, "*") {
			j := i + 3
			name := ""
			if j < to && a.toks[j].kind == webJSModIdent {
				name = a.text(j)
				j++
			}
			if j < to && a.isPunct(j, "(") {
				cp := int(a.toks[j].match)
				if cp >= 0 && cp < to && cp+1 < to && a.isPunct(cp+1, "{") {
					bc := int(a.toks[cp+1].match)
					if bc >= 0 && bc < to {
						params := a.src[a.toks[j].start:a.toks[cp].end]
						body := "{" + a.rewrite(cp+2, bc, true, true) + "}"
						stmt := stmtOK && a.startsStatement(i, from)
						copyTo(a.toks[i].start)
						if stmt && name != "" {
							// A declaration keeps its hoisting: a normal function returning the adapter's result.
							b.WriteString("function " + name + "(){return __jhAgen(function*" + params + body + ").apply(this,arguments)}")
						} else {
							namePart := ""
							if name != "" {
								namePart = " " + name
							}
							b.WriteString("__jhAgen(function*" + namePart + params + body + ")")
						}
						last = a.toks[bc].end
						i = bc + 1
						a.changed = true
						continue
					}
				}
			}
		}
		// async *method(params) { body } — an async generator method in an object literal or class.
		if a.isWord(i, "async") && !a.propertyName(i) && i+1 < to && a.isPunct(i+1, "*") && a.methodPosition(i, from) {
			j := i + 2
			if j < to {
				keyEnd := -1
				if a.isPunct(j, "[") {
					if m := int(a.toks[j].match); m >= 0 && m < to {
						keyEnd = m + 1
					}
				} else if k := a.toks[j].kind; k == webJSModIdent || k == webJSModPrivate || k == webJSModString || k == webJSModNumber {
					keyEnd = j + 1
				}
				if keyEnd > 0 && keyEnd < to && a.isPunct(keyEnd, "(") {
					cp := int(a.toks[keyEnd].match)
					if cp >= 0 && cp < to && cp+1 < to && a.isPunct(cp+1, "{") {
						bc := int(a.toks[cp+1].match)
						if bc >= 0 && bc < to {
							key := a.src[a.toks[j].start:a.toks[keyEnd-1].end]
							params := a.src[a.toks[keyEnd].start:a.toks[cp].end]
							body := "{" + a.rewrite(cp+2, bc, true, true) + "}"
							copyTo(a.toks[i].start)
							// The method keeps its parameters; the inner generator closes over them and receives
							// `this` and `arguments` from the method call.
							b.WriteString(key + params + "{return __jhAgen(function*()" + body + ").apply(this,arguments)}")
							last = a.toks[bc].end
							i = bc + 1
							a.changed = true
							continue
						}
					}
				}
			}
		}
		if !a.propertyName(i) {
			// A nested method (async or plain, in an object literal or class body) has its own scope.
			if bo, bc, ok := a.methodBodyAt(i, from, to); ok {
				copyTo(a.toks[bo].end)
				b.WriteString(a.rewrite(bo+1, bc, false, true))
				b.WriteString("}")
				last = a.toks[bc].end
				i = bc + 1
				continue
			}
			// A nested function: its body has its own async/generator scope, but may hold async generators too.
			if a.isWord(i, "function") {
				if bo, bc, ok := a.funcRange(i, to); ok {
					copyTo(a.toks[bo].end)
					b.WriteString(a.rewrite(bo+1, bc, false, true))
					b.WriteString("}")
					last = a.toks[bc].end
					i = bc + 1
					continue
				}
			}
			// A class body: methods and fields are their own scopes; async generator methods inside are found
			// by the recursive pass.
			if a.isWord(i, "class") && i+1 < to && (a.toks[i+1].kind == webJSModIdent || a.isPunct(i+1, "{")) {
				if bo, ok := a.classBody(i+1, to); ok {
					if bc := int(a.toks[bo].match); bc >= 0 && bc < to {
						copyTo(a.toks[bo].end)
						b.WriteString(a.rewrite(bo+1, bc, false, true))
						b.WriteString("}")
						last = a.toks[bc].end
						i = bc + 1
						continue
					}
				}
			}
		}
		if inGen {
			// for await (LEFT of RIGHT) BODY
			if a.isWord(i, "for") && !a.propertyName(i) && i+2 < to && a.isWord(i+1, "await") && a.isPunct(i+2, "(") {
				closeP := int(a.toks[i+2].match)
				if closeP > i+2 && closeP < to {
					ofIdx := -1
					for k := i + 3; k < closeP; {
						if a.isPunct(k, "(") || a.isPunct(k, "[") || a.isPunct(k, "{") {
							m := int(a.toks[k].match)
							if m < 0 || m >= closeP {
								k = closeP
								break
							}
							k = m + 1
							continue
						}
						if a.toks[k].kind == webJSModTemplateHead {
							m := int(a.toks[k].match)
							if m < 0 || m >= closeP {
								k = closeP
								break
							}
							k = m + 1
							continue
						}
						if a.isWord(k, "of") && !a.propertyName(k) {
							ofIdx = k
							break
						}
						k++
					}
					if ofIdx > i+3 && ofIdx+1 < closeP {
						bodyStart := closeP + 1
						if bodyEnd := a.stmtEnd(bodyStart, to); bodyEnd > bodyStart && bodyEnd <= to {
							right := a.rewrite(ofIdx+1, closeP, true, false)
							// The loop target is bound directly in the loop block (not in a nested for-of), so a
							// break or continue in the body acts on this loop, as it does in a browser.
							leftRaw := strings.TrimSpace(a.src[a.toks[i+3].start:a.toks[ofIdx-1].end])
							leftDecl := false
							for _, kw := range []string{"const", "let", "var"} {
								if strings.HasPrefix(leftRaw, kw) && len(leftRaw) > len(kw) && (leftRaw[len(kw)] == ' ' || leftRaw[len(kw)] == '\t' || leftRaw[len(kw)] == '\n' || leftRaw[len(kw)] == '\r') {
									leftDecl = true
								}
							}
							bind := "(" + leftRaw + " = __jhSt__.value);"
							if leftDecl {
								bind = leftRaw + " = __jhSt__.value;"
							}
							// A `using` / `await using` declaration target is not handled; leave the loop alone there.
							if strings.HasPrefix(leftRaw, "using ") || strings.HasPrefix(leftRaw, "await ") {
								leftRaw = ""
							}
							if leftRaw == "" {
								i++
								continue
							}
							body := a.rewrite(bodyStart, bodyEnd, true, true)
							copyTo(a.toks[i].start)
							b.WriteString("for (const __jhIt__ = __jhAgenIter(" + right + "); ; ) { const __jhSt__ = (yield __jhAgenAwait(__jhIt__.next())); if (__jhSt__.done) break; " + bind + body + " }")
							last = a.toks[bodyEnd-1].end
							i = bodyEnd
							a.changed = true
							continue
						}
					}
				}
			}
			// await X
			if a.isWord(i, "await") && !a.propertyName(i) && i+1 < to && !a.isPunct(i+1, ":") {
				j := a.unaryEnd(i+1, to)
				if j > i+1 {
					copyTo(a.toks[i].start)
					b.WriteString("(yield __jhAgenAwait(" + a.rewrite(i+1, j, true, false) + "))")
					last = a.toks[j-1].end
					i = j
					a.changed = true
					continue
				}
			}
			// yield* X
			if a.isWord(i, "yield") && !a.propertyName(i) && i+2 < to && a.isPunct(i+1, "*") {
				j := a.exprEnd(i+2, to)
				if j > i+2 {
					copyTo(a.toks[i].start)
					b.WriteString("(yield __jhAgenStar(" + a.rewrite(i+2, j, true, false) + "))")
					last = a.toks[j-1].end
					i = j
					a.changed = true
					continue
				}
			}
			// Arrow functions inside the generator have their own await/yield scope. A plain arrow that
			// uses await inherits the async context of its surroundings in a real browser, so it is marked
			// async here; its body is then left to goja.
			if a.isPunct(i, "=>") && i > from {
				open := -1
				if a.isPunct(i-1, ")") {
					if m := int(a.toks[i-1].match); m >= from && m < i {
						open = m
					}
				} else if a.toks[i-1].kind == webJSModIdent {
					open = i - 1
				}
				if open >= 0 && i+1 < to {
					alreadyAsync := open-1 >= from && a.isWord(open-1, "async") && !a.toks[open].nl
					bf, bt, block := i+1, 0, false
					if a.isPunct(bf, "{") {
						if m := int(a.toks[bf].match); m >= 0 && m < to {
							bt, block = m+1, true
						}
					}
					if bt == 0 {
						bt = a.arrowExprEnd(bf, to)
					}
					if bt > bf {
						if !alreadyAsync && a.containsAwait(bf, bt) {
							copyTo(a.toks[open].start)
							b.WriteString("async ")
							a.changed = true
						}
						copyTo(a.toks[bf].start)
						b.WriteString(a.rewrite(bf, bt, false, block))
						last = a.toks[bt-1].end
						i = bt
						continue
					}
				}
			}
		}
		i++
	}
	copyTo(a.toks[to-1].end)
	return b.String()
}

// startsStatement reports whether the token at i begins a statement in a statement-list range that
// starts at from.
func (a *webJSAgenRewriter) startsStatement(i, from int) bool {
	if i <= from {
		return true
	}
	p := i - 1
	if a.toks[p].kind == webJSModPunct {
		switch a.text(p) {
		case ";", "{", "}", ":", ")":
			return true
		}
		return false
	}
	return a.toks[i].nl && a.endsExprToken(p)
}

// methodPosition reports whether token i can begin a property definition (an object literal or a
// class body).
func (a *webJSAgenRewriter) methodPosition(i, from int) bool {
	if i <= from {
		return true
	}
	p := i - 1
	return a.isPunct(p, "{") || a.isPunct(p, ",") || a.isPunct(p, ";") || a.isPunct(p, "}") || a.isWord(p, "static")
}

// webJSAgenReserved are words that cannot be a plain method name (so `if (x) {}` is not a method).
func webJSAgenReserved(w string) bool {
	switch w {
	case "if", "for", "while", "switch", "catch", "with", "else", "try", "do", "return", "throw", "case",
		"function", "class", "new", "typeof", "void", "delete", "in", "of", "instanceof", "var", "let",
		"const", "import", "export", "default", "await", "yield", "extends", "super", "this", "async", "static":
		return true
	}
	return false
}

// methodBodyAt recognises key(params){body}, [computed](params){body} and their get/set/async/*
// forms at token i, returning the body's brace indices.
func (a *webJSAgenRewriter) methodBodyAt(i, from, to int) (bOpen, bClose int, ok bool) {
	if i < from || i >= to || !a.methodPosition(i, from) {
		return 0, 0, false
	}
	k := i
	if a.isWord(k, "get") || a.isWord(k, "set") {
		k++
	} else if a.isWord(k, "async") {
		if k+1 >= to || a.isWord(k+1, "function") || a.isPunct(k+1, "*") {
			return 0, 0, false
		}
		k++
	} else if a.isPunct(k, "*") {
		k++
	}
	if k >= to {
		return 0, 0, false
	}
	switch {
	case a.isPunct(k, "["):
		m := int(a.toks[k].match)
		if m < 0 || m >= to {
			return 0, 0, false
		}
		k = m + 1
	case a.toks[k].kind == webJSModIdent:
		if webJSAgenReserved(a.text(k)) {
			return 0, 0, false
		}
		k++
	case a.toks[k].kind == webJSModPrivate || a.toks[k].kind == webJSModString || a.toks[k].kind == webJSModNumber:
		k++
	default:
		return 0, 0, false
	}
	if k >= to || !a.isPunct(k, "(") {
		return 0, 0, false
	}
	cp := int(a.toks[k].match)
	if cp < 0 || cp >= to || cp+1 >= to || !a.isPunct(cp+1, "{") {
		return 0, 0, false
	}
	bc := int(a.toks[cp+1].match)
	if bc < 0 || bc >= to {
		return 0, 0, false
	}
	return cp + 1, bc, true
}

// funcRange finds the body braces of a function literal whose `function` token is at i.
func (a *webJSAgenRewriter) funcRange(i, to int) (bOpen, bClose int, ok bool) {
	j := i + 1
	if j < to && a.isPunct(j, "*") {
		j++
	}
	if j < to && a.toks[j].kind == webJSModIdent {
		j++
	}
	if j >= to || !a.isPunct(j, "(") {
		return 0, 0, false
	}
	cp := int(a.toks[j].match)
	if cp < 0 || cp >= to || cp+1 >= to || !a.isPunct(cp+1, "{") {
		return 0, 0, false
	}
	bc := int(a.toks[cp+1].match)
	if bc < 0 || bc >= to {
		return 0, 0, false
	}
	return cp + 1, bc, true
}

// classBody finds the opening brace of a class body.
func (a *webJSAgenRewriter) classBody(i, to int) (int, bool) {
	for j := i; j < to; {
		if a.isPunct(j, "{") {
			m := int(a.toks[j].match)
			if m < 0 || m >= to {
				return 0, false
			}
			return j, true
		}
		if a.isPunct(j, "(") || a.isPunct(j, "[") {
			m := int(a.toks[j].match)
			if m < 0 || m >= to {
				return 0, false
			}
			j = m + 1
			continue
		}
		if a.isPunct(j, ";") {
			return 0, false
		}
		j++
	}
	return 0, false
}

// containsAwait reports whether the token range has an await at its own function level (nested
// function and class bodies are skipped; arrows inherit the async context).
func (a *webJSAgenRewriter) containsAwait(from, to int) bool {
	for i := from; i < to; {
		if a.isWord(i, "await") && !a.propertyName(i) && !a.isPunct(i+1, ":") {
			return true
		}
		if !a.propertyName(i) {
			if a.isWord(i, "function") {
				if _, bc, ok := a.funcRange(i, to); ok {
					i = bc + 1
					continue
				}
			}
			if a.isWord(i, "class") && i+1 < to && (a.toks[i+1].kind == webJSModIdent || a.isPunct(i+1, "{")) {
				if bo, ok := a.classBody(i+1, to); ok {
					if bc := int(a.toks[bo].match); bc >= 0 && bc < to {
						i = bc + 1
						continue
					}
				}
			}
			if _, bc, ok := a.methodBodyAt(i, from, to); ok {
				i = bc + 1
				continue
			}
		}
		i++
	}
	return false
}

// stmtEnd returns the index one past the statement starting at start, or -1 when the statement is
// not simple enough to bound (a control-flow head as the body).
func (a *webJSAgenRewriter) stmtEnd(start, limit int) int {
	if start >= limit {
		return -1
	}
	if a.isPunct(start, "{") {
		m := int(a.toks[start].match)
		if m >= 0 && m < limit {
			return m + 1
		}
		return -1
	}
	if a.toks[start].kind == webJSModIdent {
		switch a.text(start) {
		case "if", "for", "while", "do", "try", "switch", "with", "function", "class":
			return -1
		}
	}
	for i := start; i < limit; {
		if a.isPunct(i, ";") {
			return i + 1
		}
		if a.isPunct(i, "}") {
			return i
		}
		if a.isPunct(i, "(") || a.isPunct(i, "[") || a.isPunct(i, "{") {
			m := int(a.toks[i].match)
			if m < 0 || m >= limit {
				return -1
			}
			i = m + 1
			continue
		}
		if a.toks[i].kind == webJSModTemplateHead {
			m := int(a.toks[i].match)
			if m < 0 || m >= limit {
				return -1
			}
			i = m + 1
			continue
		}
		if i > start && a.toks[i].nl && a.endsExprToken(i-1) && !a.continuesExpr(i) {
			return i
		}
		i++
	}
	return limit
}

// exprEnd returns the end of an assignment expression starting at i (the operand of yield*): it
// stops at a depth-0 separator that cannot be part of the expression.
func (a *webJSAgenRewriter) exprEnd(i, limit int) int {
	start, tern := i, 0
	for i < limit {
		t := a.toks[i]
		if a.isPunct(i, "(") || a.isPunct(i, "[") || a.isPunct(i, "{") {
			m := int(t.match)
			if m < 0 || m >= limit {
				return limit
			}
			i = m + 1
			continue
		}
		if t.kind == webJSModTemplateHead {
			m := int(t.match)
			if m < 0 || m >= limit {
				return limit
			}
			i = m + 1
			continue
		}
		if t.kind == webJSModPunct {
			switch a.text(i) {
			case ";", ",", ")", "]", "}":
				return i
			case "?":
				tern++
			case ":":
				if tern == 0 {
					return i
				}
				tern--
			}
		}
		if i > start && t.nl && a.endsExprToken(i-1) && !a.continuesExpr(i) {
			return i
		}
		i++
	}
	return limit
}

// arrowExprEnd returns the end of a concise arrow function body starting at i.
func (a *webJSAgenRewriter) arrowExprEnd(i, limit int) int {
	start, tern := i, 0
	for i < limit {
		t := a.toks[i]
		if a.isPunct(i, "(") || a.isPunct(i, "[") || a.isPunct(i, "{") {
			m := int(t.match)
			if m < 0 || m >= limit {
				return limit
			}
			i = m + 1
			continue
		}
		if t.kind == webJSModTemplateHead {
			m := int(t.match)
			if m < 0 || m >= limit {
				return limit
			}
			i = m + 1
			continue
		}
		if t.kind == webJSModPunct {
			switch a.text(i) {
			case ";", ",", ")", "]", "}":
				return i
			case "?":
				tern++
			case ":":
				if tern == 0 {
					return i
				}
				tern--
			}
		}
		if i > start && t.nl && a.endsExprToken(i-1) && !a.continuesExpr(i) {
			return i
		}
		i++
	}
	return limit
}

// unaryEnd returns the end of the unary expression starting at i (the operand of await).
func (a *webJSAgenRewriter) unaryEnd(i, limit int) int {
	if i >= limit {
		return i
	}
	for i < limit {
		if a.toks[i].kind == webJSModPunct {
			switch a.text(i) {
			case "!", "~", "+", "-", "++", "--":
				i++
				continue
			}
		}
		if a.isWord(i, "typeof") || a.isWord(i, "void") || a.isWord(i, "delete") || a.isWord(i, "await") {
			i++
			continue
		}
		break
	}
	if i >= limit {
		return i
	}
	if a.isWord(i, "new") && !a.propertyName(i) {
		if i+2 < limit && a.isPunct(i+1, ".") && a.isWord(i+2, "target") {
			return i + 3
		}
		return a.unaryEnd(i+1, limit)
	}
	i = a.primaryEnd(i, limit)
	for i < limit {
		t := a.toks[i]
		if t.kind == webJSModPunct {
			switch a.text(i) {
			case ".":
				if i+1 < limit && (a.toks[i+1].kind == webJSModIdent || a.toks[i+1].kind == webJSModPrivate) {
					i += 2
					continue
				}
				return i
			case "?.":
				if i+1 < limit {
					if a.isPunct(i+1, "[") || a.isPunct(i+1, "(") {
						m := int(a.toks[i+1].match)
						if m >= 0 && m < limit {
							i = m + 1
							continue
						}
					} else if a.toks[i+1].kind == webJSModIdent || a.toks[i+1].kind == webJSModPrivate {
						i += 2
						continue
					}
				}
				return i
			case "[", "(":
				m := int(t.match)
				if m < 0 || m >= limit {
					return i
				}
				i = m + 1
				continue
			case "++", "--":
				i++
				continue
			}
		}
		if t.kind == webJSModTemplate || t.kind == webJSModTemplateHead {
			m := int(t.match)
			if m < 0 || m >= limit {
				return i
			}
			i = m + 1
			continue
		}
		break
	}
	return i
}

// primaryEnd returns the end of a primary expression (postfix calls and members are handled by unaryEnd).
func (a *webJSAgenRewriter) primaryEnd(i, limit int) int {
	if i >= limit {
		return i
	}
	t := a.toks[i]
	switch t.kind {
	case webJSModPunct:
		if p := a.text(i); p == "(" || p == "[" || p == "{" {
			if m := int(t.match); m >= 0 && m < limit {
				return m + 1
			}
		}
		return i
	case webJSModTemplateHead:
		if m := int(t.match); m >= 0 && m < limit {
			return m + 1
		}
		return i + 1
	case webJSModIdent:
		w := a.text(i)
		if w == "function" {
			if _, bc, ok := a.funcRange(i, limit); ok {
				return bc + 1
			}
			return i + 1
		}
		if w == "class" && i+1 < limit && (a.toks[i+1].kind == webJSModIdent || a.isPunct(i+1, "{")) {
			if bo, ok := a.classBody(i+1, limit); ok {
				if bc := int(a.toks[bo].match); bc >= 0 && bc < limit {
					return bc + 1
				}
			}
			return i + 1
		}
		if w == "async" && i+1 < limit && !a.toks[i+1].nl {
			if a.isWord(i+1, "function") {
				return a.primaryEnd(i+1, limit)
			}
			after := -1
			if a.isPunct(i+1, "(") {
				if m := int(a.toks[i+1].match); m >= 0 && m < limit {
					after = m + 1
				}
			} else if a.toks[i+1].kind == webJSModIdent {
				after = i + 2
			}
			if after > 0 && after < limit && a.isPunct(after, "=>") {
				if after+1 < limit && a.isPunct(after+1, "{") {
					if m := int(a.toks[after+1].match); m >= 0 && m < limit {
						return m + 1
					}
				}
				return a.arrowExprEnd(after+1, limit)
			}
		}
		return i + 1
	case webJSModNumber, webJSModString, webJSModRegex, webJSModTemplate, webJSModPrivate:
		return i + 1
	}
	return i + 1
}
