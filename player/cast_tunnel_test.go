package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestCastTunnelURLFindsQuickTunnelAddress reads the lines cloudflared prints
// when it opens a quick tunnel and takes only the public address.
func TestCastTunnelURLFindsQuickTunnelAddress(t *testing.T) {
	lines := []string{
		"2026-12-15T10:00:00Z INF Thank you for trying Cloudflare Tunnel.",
		"2026-12-15T10:00:01Z INF |  https://example.trycloudflare.com  |",
		"2026-12-15T10:00:01Z INF Requesting new quick Tunnel on trycloudflare.com...",
		"2026-12-15T10:00:02Z INF +--------------------------------------------------------------------------------------------+",
		"2026-12-15T10:00:02Z INF |  Your quick Tunnel has been created! Visit it at (it may take some time to be reachable):  |",
		"2026-12-15T10:00:02Z INF |  https://brave-otter-swim-1234.trycloudflare.com                                            |",
	}
	want := "https://example.trycloudflare.com"
	got := ""
	for _, line := range lines {
		if u := castTunnelURL(line); u != "" {
			got = u
			break
		}
	}
	if got != want {
		t.Fatalf("castTunnelURL picked %q, want %q", got, want)
	}
	if u := castTunnelURL("2026-12-15T10:00:02Z INF |  https://brave-otter-swim-1234.trycloudflare.com  |"); u != "https://brave-otter-swim-1234.trycloudflare.com" {
		t.Fatalf("boxed address parsed as %q", u)
	}
}

// TestCastTunnelURLRejectsOtherLines keeps unrelated output from becoming the
// public link: the API host, a path, a bad character or no address at all.
func TestCastTunnelURLRejectsOtherLines(t *testing.T) {
	for _, line := range []string{
		"",
		"2026-12-15T10:00:00Z INF Starting tunnel",
		"2026-12-15T10:00:00Z INF https://api.trycloudflare.com/",
		"2026-12-15T10:00:00Z INF https://bad_host.trycloudflare.com",
		"2026-12-15T10:00:00Z INF https://trycloudflare.com",
		"http://plain.trycloudflare.com",
		"https://example.com",
		"https://a.b.trycloudflare.com",
	} {
		if u := castTunnelURL(line); u != "" {
			t.Fatalf("castTunnelURL(%q) = %q, want no address", line, u)
		}
	}
}

// TestCloudflaredAssetName names the release file Cloudflare publishes for each
// platform, and reports nothing for a platform it does not build for.
func TestCloudflaredAssetName(t *testing.T) {
	want := map[[2]string]string{
		{"windows", "amd64"}: "cloudflared-windows-amd64.exe",
		{"windows", "arm64"}: "cloudflared-windows-arm64.exe",
		{"windows", "386"}:   "cloudflared-windows-386.exe",
		{"linux", "amd64"}:   "cloudflared-linux-amd64",
		{"linux", "arm64"}:   "cloudflared-linux-arm64",
		{"linux", "arm"}:     "cloudflared-linux-arm",
	}
	for key, name := range want {
		got, ok := cloudflaredAssetName(key[0], key[1])
		if !ok || got != name {
			t.Fatalf("cloudflaredAssetName(%s, %s) = %q, %v; want %q, true", key[0], key[1], got, ok, name)
		}
	}
	for _, key := range [][2]string{{"darwin", "amd64"}, {"plan9", "amd64"}, {"windows", "mips"}} {
		if got, ok := cloudflaredAssetName(key[0], key[1]); ok || got != "" {
			t.Fatalf("cloudflaredAssetName(%s, %s) = %q, %v; want no asset", key[0], key[1], got, ok)
		}
	}
}

// TestCastLHRURLParsesTheRelayLine takes the address from the ssh relay's own
// words and refuses everything else, so a greeting line never becomes the link.
func TestCastLHRURLParsesTheRelayLine(t *testing.T) {
	line := "cd494fcae9e4c1.app.lhr.life tunneled with tls termination, https://cd494fcae9e4c1.app.lhr.life"
	if got := castLHRURL(line); got != "https://cd494fcae9e4c1.app.lhr.life" {
		t.Fatalf("castLHRURL = %q", got)
	}
	if got := castLHRURL("some random address is https://not-a-relay.example.com"); got != "" {
		t.Fatalf("foreign address parsed as %q", got)
	}
	if got := castLHRURL("https://.lhr.life"); got != "" {
		t.Fatalf("empty host parsed as %q", got)
	}
	if got := castLHRURL("https://bad_host.app.lhr.life"); got != "" {
		t.Fatalf("bad character parsed as %q", got)
	}
	if got := castLHRURL("no address here"); got != "" {
		t.Fatalf("plain line parsed as %q", got)
	}
}

// TestCastLHRArgsPublishesTheCompanionPort pins the ssh session: a remote
// forward of the companion port, no pseudo-terminal, and no prompt that would
// wait for a person.
func TestCastLHRArgsPublishesTheCompanionPort(t *testing.T) {
	args := castLHRArgs(8317, "C:/tmp/known_hosts")
	joined := ""
	for _, a := range args {
		joined += a + " "
	}
	for _, want := range []string{
		"-R 80:localhost:8317 ",
		"nokey@localhost.run",
		"StrictHostKeyChecking=no",
		"UserKnownHostsFile=C:/tmp/known_hosts",
		"ExitOnForwardFailure=yes",
	} {
		if strings.Contains(joined, "-N ") {
			// The relay only prints its address when the session has a shell
			// channel; -N left it silent and the app timed out.
			t.Fatalf("ssh arguments must not use -N: %q", joined)
		}
		if !strings.Contains(joined, want) {
			t.Fatalf("ssh arguments %q lack %q", joined, want)
		}
	}
}

// TestCastTunnelInstallNameUsesTheLookupName guards the name the download is
// saved under: getToolPath looks for "cloudflared" (plus .exe on Windows), so a
// file saved under the release asset's name was never found and the app tried
// to run a program that was not there.
func TestCastTunnelInstallNameUsesTheLookupName(t *testing.T) {
	if got := castTunnelInstallName("windows"); got != "cloudflared.exe" {
		t.Fatalf("windows install name = %q", got)
	}
	if got := castTunnelInstallName("linux"); got != "cloudflared" {
		t.Fatalf("linux install name = %q", got)
	}
	if !strings.HasPrefix(castTunnelInstallName("windows"), "cloudflared") {
		t.Fatalf("install name does not match the tool lookup")
	}
}

// TestCastTunnelReadyWaitsForThePublicEnd checks the readiness gate: a public
// address only counts as ready when the companion page answers 200, and an
// error page is reported with its status.
func TestCastTunnelReadyWaitsForThePublicEnd(t *testing.T) {
	var asked string
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		_, _ = w.Write([]byte("<html>companion</html>"))
	}))
	defer good.Close()
	if err := castTunnelReady(good.URL, 5*time.Second); err != nil {
		t.Fatalf("ready address reported an error: %v", err)
	}
	// The gate asks for the viewer page with the share token: the companion's
	// own front page answers 401 without the PIN, so a readiness check on "/"
	// failed every public link.
	if !strings.HasPrefix(asked, "/watch?c=") {
		t.Fatalf("readiness asked for %q, want the watch page with the token", asked)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no tunnel", http.StatusBadGateway)
	}))
	defer bad.Close()
	err := castTunnelReady(bad.URL, 3*time.Second)
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("error page reported %v, want the 502 status", err)
	}
}

// TestCastAutoInternetWanted pins when a share opens its public link by itself:
// only while sharing is on, a public link is possible and none is up, and the
// user has not switched it off for this share.
func TestCastAutoInternetWanted(t *testing.T) {
	if !castAutoInternetWanted(true, true, false, false, false) {
		t.Fatal("a starting share with a possible public link should open one")
	}
	cases := []struct {
		name                                 string
		enabled, possible, userOff, on, busy bool
	}{
		{"sharing off", false, true, false, false, false},
		{"no provider", true, false, false, false, false},
		{"user switched it off", true, true, true, false, false},
		{"link already on", true, true, false, true, false},
		{"link still opening", true, true, false, false, true},
	}
	for _, c := range cases {
		if castAutoInternetWanted(c.enabled, c.possible, c.userOff, c.on, c.busy) {
			t.Fatalf("%s: public link should not open by itself", c.name)
		}
	}
}

// TestCastShareWaitCoversTheProviderChain keeps the Share press waiting long
// enough for the funnel, the quick tunnel and the relay, which are tried in
// turn; a shorter wait posted the local link just before the public one was
// ready.
func TestCastShareWaitCoversTheProviderChain(t *testing.T) {
	if castChatShareWait < 90*time.Second {
		t.Fatalf("share wait %s is shorter than the provider chain", castChatShareWait)
	}
	if castChatShareInstallWait < castChatShareWait {
		t.Fatalf("install wait %s is shorter than the plain wait %s", castChatShareInstallWait, castChatShareWait)
	}
}

// TestCastTunnelLinkIsPublic checks that a quick tunnel address is handed out
// as an anywhere link: it is https, so the Share chip and the message text say
// "anywhere" and the viewer keeps port 443.
func TestCastTunnelLinkIsPublic(t *testing.T) {
	link := castWatchURLOn("https://brave-otter-swim-1234.trycloudflare.com", "tok3n")
	if link != "https://brave-otter-swim-1234.trycloudflare.com/watch?c=tok3n" {
		t.Fatalf("watch link = %q", link)
	}
	if !castShareLinkIsPublic(link) {
		t.Fatalf("%q is not treated as a public link", link)
	}
	if text := chatScreenShareText(link); text != "Sharing my screen in JukaHub (anywhere):\n"+link {
		t.Fatalf("share text = %q", text)
	}
}
