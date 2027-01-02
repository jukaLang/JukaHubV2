package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestWebJSBrowserAPIs(t *testing.T) {
	base, err := url.Parse("https://apis.jukahub.test/")
	if err != nil {
		t.Fatal(err)
	}
	src := `<!doctype html><html><body><div id="out"></div><script>
var out = document.getElementById('out');
function note(s){ out.appendChild(document.createTextNode(s+';')); }
// TextEncoder / TextDecoder
var te = new TextEncoder();
var td = new TextDecoder();
note('te-enc:'+te.encoding);
var enc = te.encode('\u00e9');
note('te-bytes:'+Array.from(enc).join(','));
var dst = new Uint8Array(1);
var r = te.encodeInto('\u00e9', dst);
note('te-into:'+r.read+','+r.written);
note('td-dec:'+td.decode(enc));
var threw = false;
try { new TextDecoder('utf-8',{fatal:true}).decode(new Uint8Array([0xFF])); } catch (e) { threw = true; }
note('td-fatal:'+threw);
// queueMicrotask
var qm = [];
queueMicrotask(function(){ qm.push('micro'); });
qm.push('sync');
setTimeout(function(){ note('qm:'+qm.join(',')); }, 0);
// structuredClone
var o = {a:1, b:[2,3]};
var c = structuredClone(o);
c.b.push(4);
note('sc-deep:'+(o.b.length===2 && c.b.length===3));
note('sc-distinct:'+(o!==c));
// crypto.randomUUID
var id = crypto.randomUUID();
note('uuid-format:'+(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(id)));
// AbortSignal.timeout
var sig = AbortSignal.timeout(10);
note('abort-before:'+sig.aborted);
setTimeout(function(){ note('abort-after:'+sig.aborted); }, 30);
</script></body></html>`
	res := webJSRunPage(src, base)
	if !res.Ran {
		t.Fatalf("script pass did not run: %q", res.Reason)
	}
	t.Logf("HTML:\n%s", res.HTML)
	for _, want := range []string{
		"te-enc:utf-8;",
		"te-bytes:195,169;",
		"te-into:0,0;",
		"td-dec:\u00e9;",
		"td-fatal:true;",
		"qm:sync,micro;",
		"sc-deep:true;",
		"sc-distinct:true;",
		"uuid-format:true;",
		"abort-before:false;",
		"abort-after:true;",
	} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("serialized page is missing %q", want)
		}
	}
}

// DOM events reach listeners in capture, target and bubble order, honor
// propagation and default-action controls, and handlers can change the DOM
// they receive: text, attributes, classes, styles, children and form state.
// MutationObserver sees those changes and timers run after the event.
func TestWebJSEventsAndDOMMutations(t *testing.T) {
	base, err := url.Parse("https://apis.jukahub.test/")
	if err != nil {
		t.Fatal(err)
	}
	src := `<!doctype html><html><body><div id="out"></div>
<div id="outer"><div id="inner"><input id="box" type="checkbox"></div></div>
<form id="f"><button id="sub" type="submit">Send</button></form>
<script>
var out = document.getElementById('out');
function note(k, v){ out.appendChild(document.createTextNode(k + '=' + v + ';')); }
var order = [], outer = document.getElementById('outer'), inner = document.getElementById('inner');
outer.addEventListener('click', function(e){ order.push('oc:' + e.eventPhase + ':' + e.target.id); }, true);
outer.addEventListener('click', function(e){ order.push('ob:' + e.eventPhase); });
inner.addEventListener('click', function(e){ order.push('it:' + e.eventPhase); });
inner.dispatchEvent(new MouseEvent('click', {bubbles:true, cancelable:true}));
note('order', order.join('|'));
var onceN = 0, objN = 0, sigN = 0, sig = new AbortController();
outer.addEventListener('click', function(){ onceN++; }, {once:true});
outer.addEventListener('click', {handleEvent:function(){ objN++; }});
outer.addEventListener('click', function(){ sigN++; }, {signal:sig.signal});
inner.dispatchEvent(new Event('click', {bubbles:true}));
inner.dispatchEvent(new Event('click', {bubbles:true}));
sig.abort();
inner.dispatchEvent(new Event('click', {bubbles:true}));
note('once', onceN); note('obj', objN); note('sig', sigN);
var stopN = 0, immN = 0, p = document.createElement('div'), c = document.createElement('div');
p.appendChild(c); document.body.appendChild(p);
p.addEventListener('click', function(){ stopN++; });
c.addEventListener('click', function(e){ e.stopPropagation(); immN++; });
c.addEventListener('click', function(){ immN++; });
c.dispatchEvent(new Event('click', {bubbles:true}));
note('stop', stopN + ':' + immN);
var b = document.createElement('button'); document.body.appendChild(b);
var sawPrevented = false;
b.addEventListener('click', function(e){ e.preventDefault(); sawPrevented = e.defaultPrevented; });
var ev = new Event('click', {bubbles:true, cancelable:true});
var ret = b.dispatchEvent(ev);
note('prevent', ret + ':' + ev.defaultPrevented + ':' + sawPrevented);
var b2 = document.createElement('button'); document.body.appendChild(b2);
b2.setAttribute('onclick', 'return false');
note('attr', b2.dispatchEvent(new Event('click', {bubbles:true, cancelable:true})));
var propOrder = [], b3 = document.createElement('button'); document.body.appendChild(b3);
b3.onclick = function(){ propOrder.push('prop'); };
b3.addEventListener('click', function(){ propOrder.push('list'); });
b3.click();
note('prop', propOrder.join('|'));
var detail = null, b4 = document.createElement('button'); document.body.appendChild(b4);
document.addEventListener('jh-ping', function(e){ detail = e.detail.x; });
b4.dispatchEvent(new CustomEvent('jh-ping', {bubbles:true, detail:{x:7}}));
note('custom', detail);
var mb = document.createElement('button'); mb.textContent = 'm'; document.body.appendChild(mb);
mb.addEventListener('click', function(){
  var d = document.createElement('div'); d.id = 'made'; d.className = 'a'; d.classList.add('b'); d.classList.toggle('c', true);
  d.setAttribute('data-x', '1'); d.style.color = 'red'; d.innerHTML = '<span>hi</span>';
  document.body.appendChild(d); mb.textContent = 'done';
  d.classList.remove('a'); d.removeAttribute('data-x');
});
mb.dispatchEvent(new Event('click', {bubbles:true}));
var made = document.getElementById('made');
note('mutate', mb.textContent + ':' + made.className + ':' + made.getAttribute('data-x') + ':' + made.querySelector('span').textContent + ':' + made.style.color);
var changes = 0, box = document.getElementById('box');
box.addEventListener('change', function(){ changes++; });
box.click();
note('check', box.checked + ':' + changes);
var focusLog = [], fi = document.createElement('input'); document.body.appendChild(fi);
fi.addEventListener('focus', function(){ focusLog.push('f'); });
fi.addEventListener('blur', function(){ focusLog.push('b'); });
fi.focus(); fi.blur();
note('focus', focusLog.join('|'));
var sub = document.getElementById('f'), submitter = '';
sub.addEventListener('submit', function(e){ submitter = e.submitter.id; e.preventDefault(); });
var subRet = sub.dispatchEvent(new SubmitEvent('submit', {bubbles:true, cancelable:true, submitter: document.getElementById('sub')}));
note('submit', subRet + ':' + submitter);
var m = document.createElement('div'); document.body.appendChild(m);
var moves = 0;
var mo = new MutationObserver(function(ms){ moves += ms.length; });
mo.observe(m, {attributes:true});
m.addEventListener('click', function(){ m.setAttribute('data-open', '1'); });
m.dispatchEvent(new Event('click'));
setTimeout(function(){ note('mo', moves); }, 0);
</script></body></html>`
	res := webJSRunPage(src, base)
	if !res.Ran || !res.Serialized {
		t.Fatalf("script pass did not run: ran=%v serialized=%v reason=%q", res.Ran, res.Serialized, res.Reason)
	}
	for _, want := range []string{
		"order=oc:1:inner|it:2|ob:3;",
		"once=1;", "obj=3;", "sig=2;",
		"stop=0:2;",
		"prevent=false:true:true;",
		"attr=false;",
		"prop=prop|list;",
		"custom=7;",
		"mutate=done:b c:null:hi:red;",
		"check=true:1;",
		"focus=f|b;",
		"submit=false:sub;",
		"mo=1;",
	} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("event check is missing %q; HTML=%s", want, res.HTML)
		}
	}
}

// Web Streams: ReadableStream controllers, pull, readers, async iteration, TransformStream/pipeThrough,
// WritableStream/pipeTo, Response.body and Blob.stream() work as framework bundles expect.
func TestWebDOMWebStreams(t *testing.T) {
	base, err := url.Parse("https://streams.jukahub.test/")
	if err != nil {
		t.Fatal(err)
	}
	src := `<!doctype html><html><body><div id="out"></div><script>
var out = document.getElementById('out');
function note(s){ out.appendChild(document.createTextNode(s+';')); }
function readReader(r, done) {
  var parts = [];
  function step() {
    return r.read().then(function (x) {
      if (x.done) { done(parts); return; }
      parts.push(Array.from(x.value).join(','));
      return step();
    });
  }
  return step();
}
function readAll(stream, done) { return readReader(stream.getReader(), done); }
var pulls = 0;
var rs = new ReadableStream({
  start: function (c) { note('start-desired:' + c.desiredSize); c.enqueue(new Uint8Array([1, 2])); c.enqueue(new Uint8Array([3])); c.close(); },
  pull: function (c) { pulls++; }
});
note('locked-before:' + rs.locked);
var byobThrew = false;
try { rs.getReader({ mode: 'byob' }); } catch (e) { byobThrew = true; }
note('byob-throws:' + byobThrew);
var reader = rs.getReader();
note('locked:' + rs.locked);
readReader(reader, function (parts) { note('chunks:' + parts.join('|')); note('pulls:' + pulls); });
var pullCount = 0;
var rs2 = new ReadableStream({
  pull: function (c) {
    pullCount++;
    if (pullCount === 1) c.enqueue(new Uint8Array([9]));
    else { c.enqueue(new Uint8Array([8])); c.close(); }
  }
});
var r2 = rs2.getReader();
r2.read().then(function (a) { note('r2a:' + a.value[0]); return r2.read(); })
  .then(function (b) { note('r2b:' + b.value[0]); return r2.read(); })
  .then(function (c) { note('r2done:' + c.done); });
var src = new ReadableStream({ start: function (c) { c.enqueue(new Uint8Array([1, 2, 3, 4])); c.close(); } });
var ts = new TransformStream({ transform: function (chunk, ctrl) { for (var i = 0; i < chunk.length; i += 2) ctrl.enqueue(chunk.slice(i, i + 2)); } });
readAll(src.pipeThrough(ts), function (parts) { note('transformed:' + parts.join('|')); });
var resp = new Response(new Uint8Array([65, 66, 67]));
note('body-cached:' + (resp.body === resp.body));
note('bodyused-before:' + resp.bodyUsed);
var rr = resp.body.getReader();
rr.read().then(function (x) {
  note('resp-chunk:' + Array.from(x.value).join(','));
  note('bodyused-read:' + resp.bodyUsed);
  return rr.read();
}).then(function (x) {
  note('resp-done:' + x.done);
  return resp.text().then(function () { note('text-after:ok'); }, function (e) { note('text-after:reject'); });
});
var blob = new Blob([new Uint8Array([68, 69])]);
readAll(blob.stream(), function (parts) { note('blob:' + parts.join('|')); });
var written = [];
var ws = new WritableStream({
  write: function (chunk) { written.push(chunk[0]); },
  close: function () { note('written:' + written.join(',')); }
});
var src3 = new ReadableStream({ start: function (c) { c.enqueue(new Uint8Array([5])); c.enqueue(new Uint8Array([6])); c.close(); } });
src3.pipeTo(ws).then(function () { note('piped:ok'); });
var rs4 = new ReadableStream({ start: function (c) { c.enqueue(1); c.enqueue(2); c.close(); } });
var ait = rs4[Symbol.asyncIterator]();
var iv = [];
ait.next().then(function (a) { iv.push(a.value); return ait.next(); })
  .then(function (b) { iv.push(b.value); return ait.next(); })
  .then(function (c) { note('iter:' + iv.join(',') + ':done=' + c.done); });
var cancelled = false;
var rs5 = new ReadableStream({ cancel: function (reason) { cancelled = (reason === 'stop'); } });
rs5.cancel('stop').then(function () { note('cancelled:' + cancelled); });
setTimeout(function () { note('final'); }, 20);
</script></body></html>`
	res := webJSRunPage(src, base)
	if !res.Ran || !res.Serialized {
		t.Fatalf("script pass did not run: ran=%v serialized=%v reason=%q", res.Ran, res.Serialized, res.Reason)
	}
	for _, want := range []string{
		"start-desired:1;",
		"locked-before:false;",
		"locked:true;",
		"byob-throws:true;",
		"chunks:1,2|3;",
		"pulls:0;",
		"r2a:9;", "r2b:8;", "r2done:true;",
		"transformed:1,2|3,4;",
		"body-cached:true;",
		"bodyused-before:false;",
		"resp-chunk:65,66,67;",
		"bodyused-read:true;",
		"resp-done:true;",
		"text-after:reject;",
		"blob:68,69;",
		"written:5,6;",
		"piped:ok;",
		"iter:1,2:done=true;",
		"cancelled:true;",
		"final;",
	} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("streams check is missing %q; HTML=%s", want, res.HTML)
		}
	}
}
