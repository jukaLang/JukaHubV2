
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
