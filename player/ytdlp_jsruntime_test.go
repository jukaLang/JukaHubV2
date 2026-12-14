package main

// MED-19 and JH-5KHFBS — the pinned QuickJS-NG runtime for yt-dlp on Windows
// and the Linux handhelds.
//
// The tests pin the release values, prove that an install is refused unless
// the download matches both the published SHA-256 and the exact size, prove
// that a failed check leaves a working runtime alone, and prove that the
// stream attempts put yt-dlp's default clients first only when a runtime is
// beside the helper.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestYtDlpJSRuntimePin(t *testing.T) {
	asset, ok := ytdlpJSRuntimePinnedAsset("windows", "amd64")
	if !ok {
		t.Fatal("no pinned QuickJS-NG asset for windows/amd64")
	}
	want := ytdlpJSRuntimeAsset{
		Name:   "qjs-windows-x86_64.exe",
		SHA256: "ff03398d74ea6e6bd3a8e58058f7003225abcac229d7d57775b7aaae812a49c7",
		Size:   1873152,
		URL:    "https://github.com/quickjs-ng/quickjs/releases/download/v0.18.0/qjs-windows-x86_64.exe",
	}
	if asset != want {
		t.Fatalf("windows/amd64 asset = %+v, want %+v", asset, want)
	}
	if _, ok := ytdlpJSRuntimePinnedAsset("windows", "386"); !ok {
		t.Error("no pinned QuickJS-NG asset for windows/386")
	}
	linux, ok := ytdlpJSRuntimePinnedAsset("linux", "arm64")
	if !ok {
		t.Fatal("no pinned QuickJS-NG asset for linux/arm64 (the handhelds)")
	}
	wantLinux := ytdlpJSRuntimeAsset{
		Name:   "qjs-linux-aarch64",
		SHA256: "2c005c7171424a598d31c53c8dc4a0ae2e4958eb6fbb37908c885a307c78187c",
		Size:   2546640,
		URL:    "https://github.com/quickjs-ng/quickjs/releases/download/v0.18.0/qjs-linux-aarch64",
	}
	if linux != wantLinux {
		t.Fatalf("linux/arm64 asset = %+v, want %+v", linux, wantLinux)
	}
	linuxAMD64, ok := ytdlpJSRuntimePinnedAsset("linux", "amd64")
	if !ok {
		t.Fatal("no pinned QuickJS-NG asset for linux/amd64")
	}
	wantAMD64 := ytdlpJSRuntimeAsset{
		Name:   "qjs-linux-x86_64",
		SHA256: "85ded23b9fabe8c1644fc40a8d2bbdd71157affcbd807359c618cc717ee24d7d",
		Size:   2534024,
		URL:    "https://github.com/quickjs-ng/quickjs/releases/download/v0.18.0/qjs-linux-x86_64",
	}
	if linuxAMD64 != wantAMD64 {
		t.Fatalf("linux/amd64 asset = %+v, want %+v", linuxAMD64, wantAMD64)
	}
	if _, ok := ytdlpJSRuntimePinnedAsset("plan9", "amd64"); ok {
		t.Error("a platform with no release asset has a pin")
	}
	if _, ok := ytdlpJSRuntimePinnedAsset("windows", "arm64"); ok {
		t.Error("windows/arm64 has no release asset, but a pin was returned")
	}
}

func TestParseQuickJSVersion(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"0.18.0\r\n", "0.18.0"},
		{"QuickJS-NG version 0.18.0\n", "0.18.0"},
		{"v0.18.0", "0.18.0"},
		{"QuickJS-NG, version 0.18.0 (x86_64)", "0.18.0"},
		{"not a version", ""},
		{"", ""},
	} {
		if got := parseQuickJSVersion(tc.in); got != tc.want {
			t.Errorf("parseQuickJSVersion(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// serveRuntime returns a test server that answers with body.
func serveRuntime(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestYtDlpJSRuntimeInstallVerifies(t *testing.T) {
	// The tool downloader refuses anything under 4 KiB, like a proxy's error
	// page; a test payload has to clear that floor.
	good := bytes.Repeat([]byte("pinned quickjs-ng runtime bytes\n"), 200)
	sum := sha256.Sum256(good)
	dir := t.TempDir()
	target := filepath.Join(dir, ytdlpJSRuntimeName())
	asset := ytdlpJSRuntimeAsset{
		Name:   "qjs-test.exe",
		SHA256: hex.EncodeToString(sum[:]),
		Size:   int64(len(good)),
		URL:    serveRuntime(t, good).URL + "/qjs.exe",
	}
	got, err := ytdlpInstallJSRuntime(context.Background(), dir, asset)
	if err != nil {
		t.Fatalf("a verified install failed: %v", err)
	}
	if got != target {
		t.Fatalf("installed to %q, want %q", got, target)
	}
	data, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(data, good) {
		t.Fatalf("installed bytes = %q, %v", data, err)
	}
	// Linux executes the runtime beside yt-dlp, so the install carries the
	// executable bit. (Windows has no such bit; its files run by name.)
	if runtime.GOOS != "windows" {
		info, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("installed runtime mode = %v, want an executable bit", info.Mode().Perm())
		}
	}

	// A payload that does not match the pin must not replace the good copy.
	tampered := bytes.Repeat([]byte("tampered quickjs-ng bytes\n"), 200)
	asset.URL = serveRuntime(t, tampered).URL + "/qjs.exe"
	if _, err := ytdlpInstallJSRuntime(context.Background(), dir, asset); err == nil {
		t.Fatal("an install with a wrong SHA-256 succeeded")
	}
	data, err = os.ReadFile(target)
	if err != nil || !bytes.Equal(data, good) {
		t.Fatalf("a failed check replaced the runtime: %q, %v", data, err)
	}

	// A download of the wrong length is refused even when the hash matches
	// what was expected of the shorter file.
	asset.URL = serveRuntime(t, good).URL + "/qjs.exe"
	asset.Size = int64(len(good)) + 1
	if _, err := ytdlpInstallJSRuntime(context.Background(), dir, asset); err == nil {
		t.Fatal("an install with a wrong size succeeded")
	}
}

// TestYtDlpJSRuntimeOffer covers the Patch row: it appears when the runtime is
// missing or not the pinned file, and disappears when the pinned size is there.
func TestYtDlpJSRuntimeOffer(t *testing.T) {
	asset, ok := ytdlpJSRuntimePinnedAsset(runtime.GOOS, runtime.GOARCH)
	if !ok {
		t.Skipf("no pin for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	dir := t.TempDir()
	ytDlpPath := filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(ytDlpPath, []byte("helper"), 0o644); err != nil {
		t.Fatal(err)
	}
	label, _, ok := ytdlpJSRuntimeOffer(ytDlpPath)
	if !ok || !strings.Contains(label, "Install") {
		t.Fatalf("missing runtime offer = %q, %v", label, ok)
	}

	// The pinned size (the installer's own file) means nothing to install.
	qjs := filepath.Join(dir, ytdlpJSRuntimeName())
	f, err := os.Create(qjs)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(asset.Size); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if label, _, ok := ytdlpJSRuntimeOffer(ytDlpPath); ok {
		t.Fatalf("a pinned-size runtime still offers %q", label)
	}

	// An older, smaller copy is offered an update.
	if err := os.WriteFile(qjs, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	label, _, ok = ytdlpJSRuntimeOffer(ytDlpPath)
	if !ok || !strings.Contains(label, "Update") {
		t.Fatalf("old runtime offer = %q, %v", label, ok)
	}
}

// TestYtDlpJSRuntimePrepareApplies pins the prepare's eligibility: only a
// YouTube source on the helper JukaHub manages, only while no pinned runtime is
// beside it. The install itself is covered by the installer test above.
func TestYtDlpJSRuntimePrepareApplies(t *testing.T) {
	asset, ok := ytdlpJSRuntimePinnedAsset(runtime.GOOS, runtime.GOARCH)
	if !ok {
		t.Skipf("no pin for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	dir := t.TempDir()
	helper := filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(helper, []byte("helper"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !ytdlpJSRuntimePrepareApplies(helper, helper, true, "https://www.youtube.com/watch?v=x") {
		t.Error("a managed YouTube helper does not get the runtime")
	}
	if ytdlpJSRuntimePrepareApplies(helper, helper, true, "https://vimeo.com/1") {
		t.Error("a non-YouTube source installs the YouTube runtime")
	}
	if ytdlpJSRuntimePrepareApplies(helper, filepath.Join(dir, "other-yt-dlp"), true, "https://youtu.be/x") {
		t.Error("the runtime is installed beside a helper JukaHub does not manage")
	}
	if ytdlpJSRuntimePrepareApplies(helper, helper, false, "https://youtu.be/x") {
		t.Error("a helper with no managed copy still installs the runtime")
	}

	qjs := filepath.Join(dir, ytdlpJSRuntimeName())
	f, err := os.Create(qjs)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(asset.Size); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if ytdlpJSRuntimePrepareApplies(helper, helper, true, "https://youtu.be/x") {
		t.Error("an installed pinned runtime is installed again")
	}
	if err := os.WriteFile(qjs, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !ytdlpJSRuntimePrepareApplies(helper, helper, true, "https://youtu.be/x") {
		t.Error("an old runtime is not replaced before a YouTube resolution")
	}
}

// TestYtDlpJSRuntimeTryEnsureDoesNotWait proves a stream resolution never
// queues behind a Patch or updater install: it gets the busy sentinel at once
// and keeps its attempt budget.
func TestYtDlpJSRuntimeTryEnsureDoesNotWait(t *testing.T) {
	ytdlpJSRuntimeInstallMu.Lock()
	defer ytdlpJSRuntimeInstallMu.Unlock()
	if err := ytdlpJSRuntimeTryEnsure(context.Background(), t.TempDir()); !errors.Is(err, errYtDlpJSRuntimeBusy) {
		t.Fatalf("TryEnsure with the lock held = %v, want %v", err, errYtDlpJSRuntimeBusy)
	}
}

func TestYtDlpJSRuntimePathBesideHelper(t *testing.T) {
	dir := t.TempDir()
	ytDlpPath := filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(ytDlpPath, []byte("helper"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ytDlpJSRuntimePath(ytDlpPath); got != "" {
		t.Fatalf("found a runtime that is not there: %q", got)
	}
	qjs := filepath.Join(dir, ytdlpJSRuntimeName())
	if err := os.WriteFile(qjs, []byte("qjs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ytDlpJSRuntimePath(ytDlpPath); got != qjs {
		t.Fatalf("runtime path = %q, want %q", got, qjs)
	}
	args := ytDlpJSRuntimeArgs(ytDlpPath)
	if len(args) != 2 || args[0] != "--js-runtimes" || args[1] != "quickjs:"+qjs {
		t.Fatalf("runtime args = %q", args)
	}
}

// TestStreamAttemptsPreferDefaultsWithRuntime is the behaviour MED-19 exists
// for: the pair leads either way, and behind it a runtime puts the upstream
// default clients before android, which is the only one that hands back a
// muxed file without a runtime.
func TestStreamAttemptsPreferDefaultsWithRuntime(t *testing.T) {
	with := streamAttempts(720, true)
	if len(with) < 3 {
		t.Fatalf("with a runtime, %d attempts", len(with))
	}
	if with[0].name != "separate picture and sound" {
		t.Fatalf("with a runtime, first attempt = %q", with[0].name)
	}
	if with[1].name != "default clients" {
		t.Fatalf("with a runtime, second attempt = %q", with[1].name)
	}
	if with[2].name != "android client" {
		t.Fatalf("with a runtime, third attempt = %q", with[2].name)
	}
	without := streamAttempts(720, false)
	if without[0].name != "separate picture and sound" {
		t.Fatalf("without a runtime, first attempt = %q", without[0].name)
	}
	if without[1].name != "android client" {
		t.Fatalf("without a runtime, second attempt = %q", without[1].name)
	}
	if without[2].name != "default clients" {
		t.Fatalf("without a runtime, third attempt = %q", without[2].name)
	}
	for _, attempt := range with {
		if strings.Contains(strings.Join(attempt.args, " "), "android_vr") {
			t.Fatalf("attempt %q still asks for android_vr", attempt.name)
		}
	}
}
