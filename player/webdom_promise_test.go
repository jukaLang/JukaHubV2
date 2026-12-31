
package main

// webdom_promise_test.go — unhandled promise rejections reach the page as
// unhandledrejection / rejectionhandled events, as they do in a browser.

import (
	"net/url"
	"strings"
	"testing"
)

func TestWebJSUnhandledRejectionEvents(t *testing.T) {
	base, err := url.Parse("https://promise.jukahub.test/")
	if err != nil {
		t.Fatal(err)
	}
	src := `<!doctype html><html><body><div id="out"></div><script>
var out = document.getElementById('out');
function note(s) { out.appendChild(document.createTextNode(s + ';')); }
window.addEventListener('unhandledrejection', function (e) {
  note('U:' + (e instanceof PromiseRejectionEvent) + ':' + (e.promise instanceof Promise) + ':' +
    (e.reason && e.reason.message) + ':' + e.cancelable + ':' + e.defaultPrevented);
});
window.addEventListener('rejectionhandled', function (e) {
  note('H:' + (e instanceof PromiseRejectionEvent) + ':' + (e.reason && e.reason.message) + ':' + e.cancelable);
});
Promise.reject(new Error('boom'));
var late = Promise.reject(new Error('late'));
Promise.reject(new Error('muted')).catch(function (e) { note('C:' + e.message); });
setTimeout(function () { late.catch(function () { note('L'); }); }, 0);
</script></body></html>`
	res := webJSRunPage(src, base)
	if !res.Ran {
		t.Fatalf("script pass did not run: %q", res.Reason)
	}
	for _, want := range []string{"C:muted;", "U:true:true:boom:true:false;", "U:true:true:late:true:false;", "L;", "H:true:late:false;"} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("serialized page is missing %q:\n%s", want, res.HTML)
		}
	}
	if strings.Contains(res.HTML, "muted:true") {
		t.Errorf("a rejection handled in the same task was reported as unhandled:\n%s", res.HTML)
	}
}

func TestWebJSSandboxAndTokenListForwarding(t *testing.T) {
	base, err := url.Parse("https://tokens.jukahub.test/")
	if err != nil {
		t.Fatal(err)
	}
	src := `<!doctype html><html><body><iframe id="f"></iframe><a id="a" rel="noopener"></a><div id="out"></div><script>
var f = document.getElementById('f');
f.sandbox = 'allow-same-origin allow-scripts';
var a = document.getElementById('a');
a.relList = 'nofollow noreferrer';
document.getElementById('out').textContent =
  f.getAttribute('sandbox') + '|' + f.sandbox.value + '|' + a.getAttribute('rel') + '|' + a.relList.value;
</script></body></html>`
	res := webJSRunPage(src, base)
	if !res.Ran {
		t.Fatalf("script pass did not run: %q", res.Reason)
	}
	want := "allow-same-origin allow-scripts|allow-same-origin allow-scripts|nofollow noreferrer|nofollow noreferrer"
	if !strings.Contains(res.HTML, want) {
		t.Errorf("serialized page is missing %q:\n%s", want, res.HTML)
	}
}
