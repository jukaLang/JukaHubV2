package main

// fwupdate_e2e_test.go — the firmware update's download-to-card path, end to
// end and offline.
//
// These tests drive what fwDownloadStart calls — fwFetchRelease, fwAssetFor,
// the resumable downloadToFileProgress, fwExtractAwimg and fwPlaceImage — with
// a local stub server standing in for GitHub and a temp directory standing in
// for the SD card's root. The assertions are about what a user would get: byte
// identical content under trimui_tg<code>.awimg at the card's root, nothing
// downloaded when they press "Not now", and no image at the root when a
// transfer dies half way.
//
// The .7z case uses a real 7z: fw7zFixture is an archive made by 7-Zip (LZMA2)
// holding one trimui_tg5050.awimg, the shape TrimUI publishes the Smart Pro S
// firmware in. The Go tree has no 7z writer, so it is embedded rather than
// built here; its image is fw7zImage below.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// fw7zImage is the content of the .awimg inside fw7zFixture, byte for byte.
func fw7zImage() []byte {
	var b strings.Builder
	b.WriteString("TrimUI Smart Pro S firmware image fixture for JukaHub's firmware tests.\n")
	b.WriteString("This stands in for TrimUI's own .awimg: unpacking it must give these exact bytes.\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&b, "line %d: tg5050 image bytes, written to be checkable byte for byte.\n", i)
	}
	return []byte(b.String())
}

// fw7zFixture is a genuine 7z built with 7-Zip 24 (LZMA2, one file:
// trimui_tg5050.awimg, 5584 bytes). Rebuild it with:
// 7z a -t7z -mx=9 -m0=lzma2 fixture.7z trimui_tg5050.awimg
const fw7zFixture = "N3q8ryccAATrX1AcMgEAAAAAAAByAAAAAAAAAPA4aGXgFc8BKl0AKhyJJvzoMCZU++n+iBYOKfCehMpaDUzfh1nNo98nw4AhmCAXQFc1l4XcqOfd5+BofvD3tZkwd77NVigbfQ2qSqwHw01HZ0PifS3r9fB9LRTOWwHdp66PxaiypEZtu2kuHHk0NnPkvckjolpMpevCouuxYCN5CebRQU52/sW7Qcjd519zOdnkvllCR5VJmMqCmeBK87AQk7FoYGLMCtXhYC7jaMeD+rEvVJV6tqdfAO6G8ZHmBnS+XHSUwXf0fMsbE4+Dz1SCGrXy795MRdfPGfFb7nJ0fC79uZhPUxUDusLgESIK/yS9uRVZG+2rSwKC3TRTGaepvOYxI7+mB4TWE5bpwd6Qo4Q2tAO7Y4ikz0kgBNWrysIu0f2AbDEhK+eo3zn8BGMtE18AAAABBAYAAQmBMgAHCwEAASEhAQEMldAACAoBCqWbzwAABQEZCgAAAAAAAAAAAAARKQB0AHIAaQBtAHUAaQBfAHQAZwA1ADAANQAwAC4AYQB3AGkAbQBnAAAAGQIAABQKAQD/y/ZknIbdARUGAQAgAAAAAAA="

// fwTestOnline makes IsOnline answer true for the duration of a test: the
// sheet's offer is only made on a connection, and these tests are about the
// path after it.
func fwTestOnline(t *testing.T) {
	t.Helper()
	netMon.mu.Lock()
	checked, online, lastProbe, wake := netMon.checked, netMon.online, netMon.lastProbe, netMon.wake
	netMon.checked, netMon.online, netMon.wake = true, true, netWakeWindow{}
	netMon.mu.Unlock()
	t.Cleanup(func() {
		netMon.mu.Lock()
		netMon.checked, netMon.online, netMon.lastProbe, netMon.wake = checked, online, lastProbe, wake
		netMon.mu.Unlock()
	})
}

// fwTestServer stands in for GitHub: /repos/<repo>/releases/latest answers the
// release, and each asset path serves its bytes. requests counts every hit, so
// a test can prove a path made none.
func fwTestServer(t *testing.T, rel *fwRelease, files map[string][]byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/release" || strings.HasSuffix(r.URL.Path, "/releases/latest") {
			_ = json.NewEncoder(w).Encode(rel)
			return
		}
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	allowLoopbackPatchHost(t)
	allowUpdateTestServer(t, srv.URL)
	prev := fwGithubAPIBase
	fwGithubAPIBase = srv.URL + "/repos/"
	t.Cleanup(func() { fwGithubAPIBase = prev })
	return srv, &requests
}

// fwTestZipBytes is a release .zip holding the named files.
func fwTestZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip entry: %v", err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// fwTestCard is the temp directory standing in for the card's root.
func fwTestCard(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	return root
}

// fwRootNames lists the card's root, so a test can say exactly what a run left
// there.
func fwRootNames(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read card root: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name()+"/")
			continue
		}
		names = append(names, e.Name())
	}
	return names
}

// TestFWInstallUpdateZip is the whole path for the Smart Pro: a release whose
// updater asset is a .zip, downloaded from the stub server and unpacked to
// trimui_tg5040.awimg at the card's root, byte for byte.
func TestFWInstallUpdateZip(t *testing.T) {
	fwTestOnline(t)
	image := bytes.Repeat([]byte("tg5040 image bytes\n"), 500)
	archive := fwTestZipBytes(t, map[string][]byte{
		"README.txt":                          []byte("TrimUI v1.1.1"),
		"trimui_tg5040_20251128_v1.1.1.awimg": image,
	})
	files := map[string][]byte{"/trimui_tg5040_20251128_v1.1.1.zip": archive}
	rel := fwRelease{
		Tag:  "v1.1.1",
		Name: "v1.1.1-20251128",
		Assets: []fwAsset{
			{Name: "sd_recovery_tg5040_smart_pro_v1.1.1_20251128.zip", Size: 2016789401,
				URL: "https://github.com/trimui/firmware_smartpro/releases/download/v1.1.1/sd_recovery_tg5040_smart_pro_v1.1.1_20251128.zip"},
			{Name: "trimui_tg5040_20251128_v1.1.1.zip", Size: int64(len(archive)),
				URL: "REWRITTEN/trimui_tg5040_20251128_v1.1.1.zip"},
		},
	}
	srv, requests := fwTestServer(t, &rel, files)
	// The asset URL has to name the stub server, which only exists now.
	rel.Assets[1].URL = srv.URL + "/trimui_tg5040_20251128_v1.1.1.zip"

	root := fwTestCard(t)
	var phases []string
	out, err := fwInstallUpdate(context.Background(), srv.Client(), DeviceTrimuiSmartPro, root,
		func(phase, detail string) { phases = append(phases, phase) }, nil)
	if err != nil {
		t.Fatalf("fwInstallUpdate: %v", err)
	}
	if requests.Load() != 2 {
		t.Fatalf("%d requests, want the release lookup and one asset download", requests.Load())
	}
	if out.Name != "trimui_tg5040.awimg" || filepath.Base(out.Path) != out.Name {
		t.Fatalf("placed %q at %q", out.Name, out.Path)
	}
	if out.Path != filepath.Join(root, "trimui_tg5040.awimg") {
		t.Fatalf("placed at %q, want the card's root", out.Path)
	}
	got, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatalf("read the image on the card: %v", err)
	}
	if !bytes.Equal(got, image) {
		t.Fatalf("the image on the card is %d bytes and differs from the %d served", len(got), len(image))
	}
	if out.Size != int64(len(image)) {
		t.Fatalf("size = %d, want the image's %d", out.Size, len(image))
	}
	wantPhases := []string{installPhaseResolving, installPhaseDownload, installPhaseExtract, installPhaseVerify}
	if strings.Join(phases, ",") != strings.Join(wantPhases, ",") {
		t.Fatalf("phases = %v, want %v", phases, wantPhases)
	}
	// Only the image is left at the root; the archive and its .part are gone
	// from the app's own folder, and nothing else pretends to be an update.
	names := fwRootNames(t, root)
	if len(names) != 2 || names[0] != ".jukahub/" || names[1] != "trimui_tg5040.awimg" {
		t.Fatalf("the card's root holds %v, want .jukahub/ and trimui_tg5040.awimg", names)
	}
	leftovers, err := os.ReadDir(filepath.Join(root, ".jukahub", "firmware"))
	if err != nil {
		t.Fatalf("read the app's folder: %v", err)
	}
	if len(leftovers) != 0 {
		names := make([]string, 0, len(leftovers))
		for _, e := range leftovers {
			names = append(names, e.Name())
		}
		t.Fatalf("the archive or a working copy was left behind: %v", names)
	}
}

// TestFWInstallUpdate7z is the same path for the Smart Pro S, whose firmware is
// published as a .7z: a real LZMA2 archive (fw7zFixture) unpacks to
// trimui_tg5050.awimg at the card's root, byte for byte.
func TestFWInstallUpdate7z(t *testing.T) {
	fwTestOnline(t)
	archive, err := base64.StdEncoding.DecodeString(fw7zFixture)
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	image := fw7zImage()
	files := map[string][]byte{"/trimui_tg5050_20251218_v1.0.1.7z": archive}
	rel := fwRelease{
		Tag:  "v1.0.1",
		Name: "v1.0.1-20251218",
		Assets: []fwAsset{
			{Name: "sd_recovery_tg5050_smart_pro_S_v1.0.1_20251218.7z", Size: 298073324,
				URL: "https://github.com/trimui/firmware_smartpro_s/releases/download/v1.0.1/sd_recovery_tg5050_smart_pro_S_v1.0.1_20251218.7z"},
			{Name: "trimui_tg5050_20251218_v1.0.1.7z", Size: int64(len(archive)), URL: ""},
		},
	}
	srv, _ := fwTestServer(t, &rel, files)
	rel.Assets[1].URL = srv.URL + "/trimui_tg5050_20251218_v1.0.1.7z"

	root := fwTestCard(t)
	out, err := fwInstallUpdate(context.Background(), srv.Client(), DeviceTrimuiSmartProS, root, nil, nil)
	if err != nil {
		t.Fatalf("fwInstallUpdate: %v", err)
	}
	if out.Name != "trimui_tg5050.awimg" {
		t.Fatalf("placed %q, want trimui_tg5050.awimg for the Smart Pro S", out.Name)
	}
	got, err := os.ReadFile(filepath.Join(root, "trimui_tg5050.awimg"))
	if err != nil {
		t.Fatalf("read the image on the card: %v", err)
	}
	if !bytes.Equal(got, image) {
		t.Fatalf("the unpacked 7z image is %d bytes and differs from the %d it holds", len(got), len(image))
	}
	if out.Size != int64(len(image)) {
		t.Fatalf("size = %d, want %d", out.Size, len(image))
	}
}

// TestFWInstallUpdateTrimmedFile is a release asset whose size is not the
// image's: the download is fine, but the unpack must fail rather than place a
// truncated image under the updater's name.
func TestFWInstallUpdateTrimmedFile(t *testing.T) {
	fwTestOnline(t)
	image := bytes.Repeat([]byte("tg5040 image bytes\n"), 500)
	archive := fwTestZipBytes(t, map[string][]byte{"trimui_tg5040.awimg": image})
	// Cut the archive in half: its central directory is gone.
	trimmed := archive[:len(archive)/2]
	files := map[string][]byte{"/trimui_tg5040_v1.1.1.zip": trimmed}
	rel := fwRelease{Tag: "v1.1.1", Assets: []fwAsset{{Name: "trimui_tg5040_v1.1.1.zip", Size: int64(len(trimmed))}}}
	srv, _ := fwTestServer(t, &rel, files)
	rel.Assets[0].URL = srv.URL + "/trimui_tg5040_v1.1.1.zip"

	root := fwTestCard(t)
	if _, err := fwInstallUpdate(context.Background(), srv.Client(), DeviceTrimuiSmartPro, root, nil, nil); err == nil {
		t.Fatal("a truncated archive was unpacked as an update")
	}
	if _, err := os.Stat(filepath.Join(root, "trimui_tg5040.awimg")); !os.IsNotExist(err) {
		t.Fatalf("a failed unpack left an image where the updater would read it: %v", err)
	}
	// An archive that cannot give up its image is dropped, not kept to fail
	// the same way on the next press; the next press downloads it again.
	leftovers, err := os.ReadDir(filepath.Join(root, ".jukahub", "firmware"))
	if err != nil {
		t.Fatalf("read the app's folder: %v", err)
	}
	for _, e := range leftovers {
		t.Fatalf("a failed unpack left %q behind", e.Name())
	}
}

// TestFWInstallUpdateInterrupted stops the transfer half way and checks the
// updater's name at the card's root is still absent: the bytes it got stay in
// the app's own folder (so the next press resumes), never as an image.
func TestFWInstallUpdateInterrupted(t *testing.T) {
	fwTestOnline(t)
	body := bytes.Repeat([]byte("tg5040 image bytes\n"), 5000)
	var asked int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&asked, 1)
		if strings.HasSuffix(r.URL.Path, "/releases/latest") {
			// The asset is served by this same server, whatever port it took.
			rel := fwRelease{Tag: "v1.1.1", Assets: []fwAsset{{
				Name: "trimui_tg5040_v1.1.1.zip", Size: int64(len(body)),
				URL: "https://" + r.Host + "/trimui_tg5040_v1.1.1.zip",
			}}}
			_ = json.NewEncoder(w).Encode(rel)
			return
		}
		// Announce the whole file, send part of it, then drop the connection.
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = w.Write(body[:len(body)/2])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	allowLoopbackPatchHost(t)
	allowUpdateTestServer(t, srv.URL)
	prev := fwGithubAPIBase
	fwGithubAPIBase = srv.URL + "/repos/"
	t.Cleanup(func() { fwGithubAPIBase = prev })

	root := fwTestCard(t)
	if _, err := fwInstallUpdate(context.Background(), srv.Client(), DeviceTrimuiSmartPro, root, nil, nil); err == nil {
		t.Fatal("an aborted transfer was reported as a finished update")
	}
	if _, err := os.Stat(filepath.Join(root, "trimui_tg5040.awimg")); !os.IsNotExist(err) {
		t.Fatalf("an aborted transfer left an image where the updater would read it: %v", err)
	}
	names := fwRootNames(t, root)
	for _, name := range names {
		if name != ".jukahub/" {
			t.Fatalf("the aborted transfer left %q at the card's root", name)
		}
	}
	// The bytes it did get are kept for the next press, away from the root.
	part := filepath.Join(root, ".jukahub", "firmware", "trimui_tg5040_v1.1.1.zip.part")
	if info, err := os.Stat(part); err != nil || info.Size() == 0 {
		t.Fatalf("the partial download was not kept for a resume: %v", err)
	}
	if atomic.LoadInt32(&asked) < 2 {
		t.Fatalf("%d requests, want the release lookup and the asset attempt", asked)
	}
}

// TestFWSheetSkipDownloadsNothing is the "Not now" path: the sheet offers the
// update and a way to say no, and building it (which is what opening the row
// does) sends no request and writes nothing to the card.
func TestFWSheetSkipDownloadsNothing(t *testing.T) {
	fwTestOnline(t)
	rel := fwRelease{Tag: "v1.1.1", Assets: []fwAsset{{Name: "trimui_tg5040_v1.1.1.zip", Size: 251273751,
		URL: "https://github.com/trimui/firmware_smartpro/releases/download/v1.1.1/trimui_tg5040_20251128_v1.1.1.zip"}}}
	srv, requests := fwTestServer(t, &rel, nil)

	root := fwTestCard(t)
	spec := fwSheetSpecFor(nil, DeviceTrimuiSmartPro, nil, "vfat", rel, true, true)
	if len(spec.buttons) != 2 {
		t.Fatalf("%d buttons, want the download and the skip", len(spec.buttons))
	}
	if !spec.buttons[0].primary || spec.buttons[0].run == nil {
		t.Fatalf("first button = %+v, want the download", spec.buttons[0])
	}
	if spec.buttons[0].label != "Download v1.1.1" {
		t.Fatalf("download button = %q", spec.buttons[0].label)
	}
	if spec.buttons[1].label != "Not now" || spec.buttons[1].run != nil {
		t.Fatalf("second button = %+v, want \"Not now\" that does nothing", spec.buttons[1])
	}
	if requests.Load() != 0 {
		t.Fatalf("opening the sheet made %d requests", requests.Load())
	}
	if names := fwRootNames(t, root); len(names) != 0 {
		t.Fatalf("opening the sheet wrote %v to the card", names)
	}
	_ = srv
}

// TestFWSheetNoOfferWithoutRelease pins the other half of "never forced": with
// no release known, the sheet has only Close, so there is nothing to press that
// downloads anything.
func TestFWSheetNoOfferWithoutRelease(t *testing.T) {
	spec := fwSheetSpecFor(nil, DeviceTrimuiSmartPro, nil, "vfat", fwRelease{}, false, false)
	if len(spec.buttons) != 1 || spec.buttons[0].run != nil {
		t.Fatalf("buttons = %+v, want only Close", spec.buttons)
	}
	if spec.buttons[0].label != "Close" {
		t.Fatalf("button = %q", spec.buttons[0].label)
	}
}
