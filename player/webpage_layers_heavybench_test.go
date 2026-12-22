
package main

// webpage_layers_heavy_js_test.go is the repeatable heavy-JavaScript layering
// benchmark: a synthetic page with thousands of DOM elements, nested
// positioned/opacity/filter/mask/transform layers, a script that builds and
// mutates a large part of the DOM, and positioned layers that move every frame.
// Each frame measures the real layering pass (layoutFor/computeLayoutAt) and
// the real paint pass (drawWebDocument on the headless browser renderer).

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

type heavyJSFrame struct {
	Layout time.Duration
	Paint  time.Duration
}

type heavyJSMetrics struct {
	Script    time.Duration
	Parse     time.Duration
	FirstLay  time.Duration
	Frames    []heavyJSFrame
	ScriptRan bool
	Layers    int
	Floats    int
	Blocks    int
	Boxes     int
	Rows      int
	Moved     bool
}

func heavyCardMarkup(i int) string {
	extra := ""
	switch i % 4 {
	case 0:
		extra = " hot"
	case 1:
		extra = " withmask"
	}
	return `<div class="card` + extra + `">` +
		`<span class="title">Card title ` + fmt.Sprint(i) + `</span>` +
		`<div class="body">Body text for card ` + fmt.Sprint(i) + ` with a line of styled copy.</div>` +
		`<span class="badge rot clip">` + fmt.Sprint(i) + `</span>` +
		`<div class="overlay fade"></div>` +
		`<div class="deep"><div class="d1"><div class="d2 blur mask"><div class="d3">Inner</div></div></div></div>` +
		`</div>`
}

// heavySiteHTML returns the synthetic heavy page. staticCards cards are sent as
// HTML; jsCards more are built and mutated by the page script (createElement,
// appendChild, textContent, querySelectorAll, setAttribute, className).
func heavySiteHTML(staticCards, jsCards int) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><title>Heavy JS Layer Stress</title><style>`)
	b.WriteString(`
*{box-sizing:border-box}
body{margin:0;background:#f2f4f8;color:#161b22;font:16px/22px sans-serif}
#grid{position:relative;padding:8px}
.card{position:relative;z-index:1;width:480px;height:142px;margin:6px;padding:8px;background:#fff;opacity:0.99;box-shadow:0 3px 10px #0002;overflow:hidden}
.card.hot{background:#fffdf4}
.card.withmask{-webkit-mask-image:linear-gradient(to right,#000 82%,#0000)}
.title{position:relative;z-index:2;display:block;height:26px;font-weight:bold;color:#123}
.body{display:block;height:46px;color:#445}
.badge{position:absolute;right:8px;top:8px;width:54px;height:24px;background:#1a8f5a;color:#fff;opacity:0.8;z-index:3;text-align:center}
.badge.rot{transform:rotate(2deg)}
.clip{clip-path:inset(0 0 0 8%)}
.mask{-webkit-mask-image:linear-gradient(to right,#000 60%,#0000)}
.blur{filter:invert(1)}
.overlay{position:absolute;left:8px;top:66px;width:130px;height:34px;background:#f08020;opacity:0.5;z-index:2}
.fade{opacity:0.55}
.deep{position:relative;z-index:4;width:400px;height:44px;margin-left:110px;background:#e8eef7}
.d1{position:absolute;left:4px;top:3px;width:360px;height:36px;background:#dde6f2;opacity:0.9;transform:rotate(0.2deg)}
.d2{position:absolute;left:8px;top:6px;width:320px;height:26px;background:#333}
.d3{position:absolute;left:12px;top:3px;width:250px;height:20px;background:#fff;color:#111;z-index:5}
.hud{position:fixed;right:10px;top:10px;width:130px;height:130px;z-index:90}
.orb{position:absolute;left:0;top:0;width:56px;height:56px;background:#2563eb;opacity:0.75;filter:invert(1);clip-path:inset(0 0 0 6%)}
.orb.b{left:62px;top:8px;background:#16a34a;opacity:0.6;transform:rotate(3deg)}
.orb.c{left:24px;top:64px;background:#dc2626;opacity:0.65}
.spacer{height:120px}
</style></head><body><div class="hud"><div class="orb"></div><div class="orb b"></div><div class="orb c"></div></div><div id="grid">`)
	for i := 0; i < staticCards; i++ {
		b.WriteString(heavyCardMarkup(i))
	}
	b.WriteString(`</div><div class="spacer"></div><script>
(function(){
  var root = document.getElementById('grid');
  var n = ` + fmt.Sprint(jsCards) + `;
  for (var i = 0; i < n; i++) {
    var c = document.createElement('div');
    c.className = 'card jscard';
    var t = document.createElement('span'); t.className = 'title'; t.textContent = 'Dynamic card ' + i; c.appendChild(t);
    var body = document.createElement('div'); body.className = 'body'; body.textContent = 'Script-built copy for card ' + i + ' that wraps on the grid.'; c.appendChild(body);
    var badge = document.createElement('span'); badge.className = 'badge rot clip'; badge.textContent = '' + i; c.appendChild(badge);
    var ov = document.createElement('div'); ov.className = 'overlay fade'; c.appendChild(ov);
    var deep = document.createElement('div'); deep.className = 'deep';
    var d1 = document.createElement('div'); d1.className = 'd1 fade';
    var d2 = document.createElement('div'); d2.className = 'd2 blur mask';
    var d3 = document.createElement('div'); d3.className = 'd3'; d3.textContent = 'Inner ' + i;
    d2.appendChild(d3); d1.appendChild(d2); deep.appendChild(d1); c.appendChild(deep);
    root.appendChild(c);
  }
  var cards = document.querySelectorAll('.card');
  for (var k = 0; k < cards.length; k++) {
    cards[k].setAttribute('data-i', '' + k);
    if (k % 5 === 0) cards[k].className = cards[k].className + ' hot';
  }
  var titles = document.querySelectorAll('.title');
  for (var j = 0; j < titles.length; j++) titles[j].setAttribute('data-t', '' + j);
  var bodies = document.querySelectorAll('.body');
  for (var m = 0; m < bodies.length; m++) bodies[m].setAttribute('data-b', '' + m);
})();
</script></body></html>`)
	return b.String()
}

// runHeavyJSMetrics runs the script pass, parses the resulting DOM, measures the
// first layout, then measures `frames` frames where positioned layers move and
// both layout and paint run. It returns all measured timings.
func runHeavyJSMetrics(tb testing.TB, staticCards, jsCards, frames int) heavyJSMetrics {
	tb.Helper()
	html := heavySiteHTML(staticCards, jsCards)
	base, err := url.Parse("https://heavy.jukahub.test/")
	if err != nil {
		tb.Fatalf("parse base URL: %v", err)
	}
	start := time.Now()
	res := webJSRunPage(html, base)
	scriptDur := time.Since(start)
	if res.Reason != "" {
		tb.Logf("heavy JS script pass reason: %q", res.Reason)
	}
	metrics := heavyJSMetrics{ScriptRan: res.Ran, Script: scriptDur}
	start = time.Now()
	doc := parseWebPage(res.HTML, "", "https://heavy.jukahub.test/")
	metrics.Parse = time.Since(start)
	if doc == nil {
		tb.Fatalf("parseWebPage returned nil for the heavy page")
	}
	h := newHeadlessBrowser(tb)
	variable := "heavy_js_bench"
	h.elem.Variable = variable
	setBrowserDocument(variable, doc)
	tb.Cleanup(func() { setBrowserDocument(variable, nil) })
	start = time.Now()
	layout := browserPageLayout(h.config, h.elem)
	metrics.FirstLay = time.Since(start)
	if layout == nil {
		tb.Fatalf("heavy page laid out nothing")
	}
	metrics.Layers = len(doc.Layers)
	metrics.Floats = len(layout.Floats)
	metrics.Blocks = len(doc.Blocks)
	metrics.Boxes = len(doc.Boxes)
	metrics.Rows = len(layout.Rows)
	if metrics.Layers < 300 || metrics.Floats < 100 || metrics.Blocks < 1500 {
		tb.Fatalf("heavy fixture too small: layers=%d floats=%d blocks=%d", metrics.Layers, metrics.Floats, metrics.Blocks)
	}

	// Choose a spread of positioned layers to move every frame, always
	// including the fixed HUD layers that stay in view.
	var animated []int
	hudSeen := 0
	for i := range doc.Layers {
		st := doc.Layers[i].style
		if st.Position == webPositionFixed && hudSeen < 12 {
			animated = append(animated, i)
			hudSeen++
		}
	}
	step := max(1, len(doc.Layers)/32)
	for i := 0; i < len(doc.Layers); i += step {
		animated = append(animated, i)
	}
	if len(animated) == 0 {
		tb.Fatalf("heavy fixture has no layers to animate")
	}
	// Move the animated layers each frame, invalidate the layout cache the way
	// a live DOM style change does, and time layout + paint separately.
	var prevX, prevY int32
	havePrev := false
	for f := 0; f < frames; f++ {
		for k, idx := range animated {
			st := &doc.Layers[idx].style
			st.HasTranslate = true
			st.TranslateX = float64((f*7+k*3)%19 - 9)
			st.TranslateY = float64((f*5+k*2)%13 - 6)
		}
		doc.invalidateFormState()
		lt := time.Now()
		layout = browserPageLayout(h.config, h.elem)
		layoutDur := time.Since(lt)
		if layout == nil {
			tb.Fatalf("frame %d laid out nothing", f)
		}
		// Verify a fixed animated layer actually moved after frame 0.
		for i := range layout.Floats {
			fl := &layout.Floats[i]
			if fl.Layer > 0 && fl.Layer <= len(doc.Layers) && doc.Layers[fl.Layer-1].style.Position == webPositionFixed {
				if havePrev && (fl.X != prevX || fl.Y != prevY) {
					metrics.Moved = true
				}
				prevX, prevY, havePrev = fl.X, fl.Y, true
				break
			}
		}
		pt := time.Now()
		h.renderer.SetDrawColor(255, 255, 255, 255)
		h.renderer.Clear()
		drawWebDocument(h.renderer, h.config, doc, layout, h.pageRect(), 0)
		h.renderer.Present()
		paintDur := time.Since(pt)
		metrics.Frames = append(metrics.Frames, heavyJSFrame{Layout: layoutDur, Paint: paintDur})
	}
	return metrics
}

func (m heavyJSMetrics) avgFrame() (layout, paint time.Duration) {
	var l, p time.Duration
	for _, f := range m.Frames {
		l += f.Layout
		p += f.Paint
	}
	if n := len(m.Frames); n > 0 {
		l /= time.Duration(n)
		p /= time.Duration(n)
	}
	return l, p
}

func (m heavyJSMetrics) report(tb testing.TB, tag string) {
	tb.Helper()
	l, p := m.avgFrame()
	tb.Logf("HEAVYJS %s script=%dms ran=%v parse=%dms firstLayout=%dms layers=%d floats=%d blocks=%d boxes=%d rows=%d frames=%d moved=%v avgLayout=%.3fms avgPaint=%.3fms avgFrame=%.3fms",
		tag, m.Script.Milliseconds(), m.ScriptRan, m.Parse.Milliseconds(), m.FirstLay.Milliseconds(),
		m.Layers, m.Floats, m.Blocks, m.Boxes, m.Rows, len(m.Frames), m.Moved,
		float64(l.Microseconds())/1000, float64(p.Microseconds())/1000, float64((l+p).Microseconds())/1000)
}

// Recorded timings for the heavy-JS harness on the reference PC. The guard is
// relative to the pre-optimization baseline: a frame must stay within 75% of
// the baseline frame and layout times (a 25% regression allowance below the
// baseline, i.e. 596.97 ms/frame and 516.40 ms/layout). The optimized run
// measured 190.76 ms/frame and 122.62 ms/layout, so the guard leaves about 3.1×
// and 4.2× headroom for machine noise; a loaded run during concurrent Go builds
// measured 537.74 ms/frame and 366.14 ms/layout and still passed, while the
// 795.96 ms / 688.54 ms baseline fails both budgets clearly.
const (
	heavyJSBaselineLayout = 688538 * time.Microsecond // 688.538 ms
	heavyJSBaselinePaint  = 107421 * time.Microsecond // 107.421 ms
	heavyJSBaselineFrame  = heavyJSBaselineLayout + heavyJSBaselinePaint
	heavyJSBudgetPercent  = 75
	heavyJSFrameBudget    = heavyJSBaselineFrame * heavyJSBudgetPercent / 100
	heavyJSLayoutBudget   = heavyJSBaselineLayout * heavyJSBudgetPercent / 100
)

// heavyJSFramePasses is the regression guard's threshold test, kept separate
// so TestBrowserHeavyJSGuardThreshold can prove it rejects the recorded baseline
// without re-running the slow baseline code.
func heavyJSFramePasses(layout, paint time.Duration) bool {
	return layout+paint <= heavyJSFrameBudget && layout <= heavyJSLayoutBudget
}

func TestBrowserHeavyJSFrames(t *testing.T) {
	m := runHeavyJSMetrics(t, 120, 420, 6)
	if !m.Moved {
		t.Fatalf("no positioned fixed layer moved between frames; the animation fixture did not exercise layout")
	}
	if m.Layers < 350 || m.Blocks < 2500 {
		t.Fatalf("heavy fixture too small: layers=%d blocks=%d", m.Layers, m.Blocks)
	}
	m.report(t, "frames")
	l, p := m.avgFrame()
	if l <= 0 || p <= 0 {
		t.Fatalf("invalid frame timings: layout=%v paint=%v", l, p)
	}
	if !heavyJSFramePasses(l, p) {
		t.Fatalf("heavy JS frame regressed: layout=%v (budget %v) paint=%v total=%v (budget %v); recorded baseline was layout=%v total=%v",
			l, heavyJSLayoutBudget, p, l+p, heavyJSFrameBudget, heavyJSBaselineLayout, heavyJSBaselineFrame)
	}
	if heavyJSFramePasses(heavyJSBaselineLayout, heavyJSBaselinePaint) {
		t.Fatalf("heavy JS guard is too loose: recorded baseline layout=%v total=%v would pass budgets layout=%v total=%v",
			heavyJSBaselineLayout, heavyJSBaselineFrame, heavyJSLayoutBudget, heavyJSFrameBudget)
	}
}

// TestBrowserHeavyJSGuardThreshold proves the guard's threshold logic accepts
// the recorded optimized run and rejects the recorded pre-optimization baseline.
func TestBrowserHeavyJSGuardThreshold(t *testing.T) {
	if heavyJSFramePasses(heavyJSBaselineLayout, heavyJSBaselinePaint) {
		t.Fatalf("guard accepts the recorded baseline: layout=%v total=%v, budgets layout=%v total=%v",
			heavyJSBaselineLayout, heavyJSBaselineFrame, heavyJSLayoutBudget, heavyJSFrameBudget)
	}
	if !heavyJSFramePasses(122621*time.Microsecond, 68135*time.Microsecond) {
		t.Fatalf("guard rejects the recorded optimized run: layout=122.621ms paint=68.135ms, budgets layout=%v total=%v",
			heavyJSLayoutBudget, heavyJSFrameBudget)
	}
}

func BenchmarkBrowserHeavyJSLayerPaint(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		m := runHeavyJSMetrics(b, 100, 360, 4)
		l, p := m.avgFrame()
		b.ReportMetric(float64((l+p).Nanoseconds())/1e6, "ms/frame")
		b.ReportMetric(float64(l.Nanoseconds())/1e6, "ms/layout")
		b.ReportMetric(float64(p.Nanoseconds())/1e6, "ms/paint")
	}
}
