package main

// fwupdate_github_test.go — the firmware update JukaHub fetches itself: which
// repo a model reads, which release asset is its image, whether a release is
// newer than the installed firmware, which file inside the archive is the
// image, and the unpack itself (a .zip built here, and the unpacked file's
// name on the card).

import (
	"archive/zip"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fwTestRelease is TrimUI's Smart Pro release as the API described it when the
// feature was written: the updater image beside the ~2 GB recovery-card one.
var fwTestRelease = fwRelease{
	Tag:  "v1.1.1",
	Name: "v1.1.1-20251128",
	Assets: []fwAsset{
		{Name: "sd_recovery_tg5040_smart_pro_v1.1.1_20251128.zip", Size: 2016789401, URL: "https://github.com/trimui/firmware_smartpro/releases/download/v1.1.1/sd_recovery_tg5040_smart_pro_v1.1.1_20251128.zip"},
		{Name: "trimui_tg5040_20251128_v1.1.1.zip", Size: 251273751, URL: "https://github.com/trimui/firmware_smartpro/releases/download/v1.1.1/trimui_tg5040_20251128_v1.1.1.zip"},
	},
}

func TestFWReleaseRepo(t *testing.T) {
	cases := []struct {
		model DeviceModel
		repo  string
	}{
		{DeviceTrimuiSmartPro, "trimui/firmware_smartpro"},
		{DeviceTrimuiSmartProS, "trimui/firmware_smartpro_s"},
		{DeviceTrimuiBrick, "trimui/firmware_brick"},
		{DeviceTrimuiHammer, "trimui/firmware_brick"},
		{DeviceUnknown, ""},
	}
	for _, c := range cases {
		if got := fwReleaseRepo(c.model); got != c.repo {
			t.Errorf("fwReleaseRepo(%v) = %q, want %q", c.model, got, c.repo)
		}
		want := ""
		if c.repo != "" {
			want = "https://api.github.com/repos/" + c.repo + "/releases/latest"
		}
		if got := fwReleaseAPI(c.model); got != want {
			t.Errorf("fwReleaseAPI(%v) = %q, want %q", c.model, got, want)
		}
	}
}

func TestFWAssetFor(t *testing.T) {
	asset, ok := fwAssetFor(fwTestRelease, DeviceTrimuiSmartPro)
	if !ok {
		t.Fatal("the Smart Pro release has no asset for the Smart Pro")
	}
	if asset.Name != "trimui_tg5040_20251128_v1.1.1.zip" {
		t.Fatalf("picked %q, want the updater image, not the recovery card", asset.Name)
	}
	// A model whose code is not in the release is not offered that release.
	if _, ok := fwAssetFor(fwTestRelease, DeviceTrimuiBrick); ok {
		t.Fatal("a Smart Pro release offered an image to the Brick")
	}
	// The recovery image alone is not an offer either: it is another procedure.
	only := fwRelease{Tag: "v1", Assets: []fwAsset{fwTestRelease.Assets[0]}}
	if _, ok := fwAssetFor(only, DeviceTrimuiSmartPro); ok {
		t.Fatal("a recovery-card image was offered as the update")
	}
	// A bare image in the release is taken as it is.
	bare := fwRelease{Tag: "v1", Assets: []fwAsset{{Name: "trimui_tg5040.awimg", Size: 100, URL: "https://github.com/x/y/releases/download/v1/trimui_tg5040.awimg"}}}
	if got, ok := fwAssetFor(bare, DeviceTrimuiSmartPro); !ok || got.Name != "trimui_tg5040.awimg" {
		t.Fatalf("a bare .awimg asset = %q, %v", got.Name, ok)
	}
	// An asset bigger than the cap is refused rather than filling the card.
	big := fwRelease{Tag: "v1", Assets: []fwAsset{{Name: "trimui_tg5040.zip", Size: fwDownloadMaxBytes + 1, URL: "https://github.com/x/y/releases/download/v1/a.zip"}}}
	if _, ok := fwAssetFor(big, DeviceTrimuiSmartPro); ok {
		t.Fatal("an asset over the size cap was offered")
	}
}

func TestFWVersionNewer(t *testing.T) {
	cases := []struct {
		tag, installed string
		newer          bool
	}{
		{"v1.1.1", "1.0.8", true},
		{"v1.1.1", "1.1.1", false},
		{"v1.1.0", "1.1.1", false},
		{"v1.2", "1.1.9", true},
		{"v2.0.0-20251128", "v1.9.9", true},
		{"v1.1.1", "", false},
		{"", "1.1.1", false},
		{"latest", "1.1.1", false},
	}
	for _, c := range cases {
		if got := fwVersionNewer(c.tag, c.installed); got != c.newer {
			t.Errorf("fwVersionNewer(%q, %q) = %v, want %v", c.tag, c.installed, got, c.newer)
		}
	}
}

func TestFWAwimgEntry(t *testing.T) {
	names := []string{"README.txt", "sd_recovery/trimui_tg5040.awimg", "trimui_tg5040.awimg"}
	if got, ok := fwAwimgEntry(names, DeviceTrimuiSmartPro); !ok || got != "trimui_tg5040.awimg" {
		t.Fatalf("fwAwimgEntry = %q, %v; the named image must win over the recovery one", got, ok)
	}
	// No name of ours in it: any image that is not a recovery one is taken.
	if got, ok := fwAwimgEntry([]string{"fw/other_v1.awimg", "sd_recovery/x.awimg"}, DeviceTrimuiSmartPro); !ok || got != "fw/other_v1.awimg" {
		t.Fatalf("fallback entry = %q, %v", got, ok)
	}
	if _, ok := fwAwimgEntry([]string{"README.txt", "sd_recovery/x.awimg"}, DeviceTrimuiSmartPro); ok {
		t.Fatal("a recovery image was unpacked as the update")
	}
}

// fwTestZip writes a .zip holding the files the map names.
func fwTestZip(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	name := filepath.Join(dir, "trimui_tg5040.zip")
	f, err := os.Create(name)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	zw := zip.NewWriter(f)
	for entry, body := range files {
		w, err := zw.Create(entry)
		if err != nil {
			t.Fatalf("zip entry: %v", err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return name
}

func TestFWExtractAwimgZip(t *testing.T) {
	dir := t.TempDir()
	body := strings.Repeat("image-bytes ", 1000)
	archive := fwTestZip(t, dir, map[string]string{
		"README.txt":                      "TrimUI",
		"sd_recovery/trimui_tg5040.awimg": "recovery",
		"trimui_tg5040_20251128.awimg":    body,
	})
	dest := filepath.Join(dir, fwExpectedName(DeviceTrimuiSmartPro))
	size, err := fwExtractAwimg(context.Background(), archive, dest, DeviceTrimuiSmartPro, nil)
	if err != nil {
		t.Fatalf("fwExtractAwimg: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != body {
		t.Fatalf("unpacked %d bytes, want the image's %d", len(got), len(body))
	}
	if size != int64(len(body)) {
		t.Fatalf("size = %d, want the image's %d", size, len(body))
	}
	if fwExpectedName(DeviceTrimuiSmartPro) != "trimui_tg5040.awimg" {
		t.Fatalf("the card's name = %q", fwExpectedName(DeviceTrimuiSmartPro))
	}
}

// TestFWExtractAwimg7z runs the .7z path on the suite's existing TrimUI SD
// package (a real 7z built by TrimUI's own tool: LZMA2, solid folders). That
// package holds no .awimg, so the path has to read the directory and say so
// instead of writing a file — the Smart Pro S ships its firmware this way.
func TestFWExtractAwimg7z(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(raGet7zFixture, "\n", ""))
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	dir := t.TempDir()
	pkg := filepath.Join(dir, "trimui_tg5050.7z")
	if err := os.WriteFile(pkg, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	dest := filepath.Join(dir, "out.awimg")
	_, err = fwExtractAwimg(context.Background(), pkg, dest, DeviceTrimuiSmartProS, nil)
	if err == nil || !strings.Contains(err.Error(), "no .awimg") {
		t.Fatalf("err = %v, want the archive's missing image named", err)
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Fatal("a failed .7z unpack left a file behind")
	}
}

func TestFWExtractAwimgNoImage(t *testing.T) {
	dir := t.TempDir()
	archive := fwTestZip(t, dir, map[string]string{"README.txt": "nothing here"})
	dest := filepath.Join(dir, "out.awimg")
	if _, err := fwExtractAwimg(context.Background(), archive, dest, DeviceTrimuiSmartPro, nil); err == nil {
		t.Fatal("an archive without the image unpacked something")
	}
	if _, err := os.Stat(dest); err == nil {
		t.Fatal("a failed unpack left a file behind")
	}
}

func TestFWPlaceImage(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "unpacked")
	if err := os.WriteFile(from, []byte("awimg"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	to := filepath.Join(dir, fwExpectedName(DeviceTrimuiSmartPro))
	if err := fwPlaceImage(from, to); err != nil {
		t.Fatalf("fwPlaceImage: %v", err)
	}
	got, err := os.ReadFile(to)
	if err != nil || string(got) != "awimg" {
		t.Fatalf("the image on the card = %q, %v", got, err)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatalf("the unpacked copy was left behind: %v", err)
	}
}

// TestFWFetchRelease stands a local server in for GitHub: the lookup reads the
// model's repo, and a release the model cannot take, or GitHub's refusals, come
// back as errors rather than an empty offer.
func TestFWFetchRelease(t *testing.T) {
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		switch r.URL.Path {
		case "/repos/trimui/firmware_smartpro/releases/latest":
			_ = json.NewEncoder(w).Encode(fwTestRelease)
		case "/repos/trimui/firmware_smartpro_s/releases/latest":
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	allowUpdateTestServer(t, server.URL)
	prev := fwGithubAPIBase
	fwGithubAPIBase = server.URL + "/repos/"
	t.Cleanup(func() { fwGithubAPIBase = prev })

	rel, err := fwFetchRelease(context.Background(), server.Client(), DeviceTrimuiSmartPro)
	if err != nil {
		t.Fatalf("fwFetchRelease: %v", err)
	}
	if asked != "/repos/trimui/firmware_smartpro/releases/latest" {
		t.Fatalf("asked %q", asked)
	}
	if rel.Tag != "v1.1.1" || len(rel.Assets) != 2 {
		t.Fatalf("release = %+v", rel)
	}
	if asset, ok := fwAssetFor(rel, DeviceTrimuiSmartPro); !ok || asset.Size != 251273751 {
		t.Fatalf("asset = %+v, %v", asset, ok)
	}
	if _, err := fwFetchRelease(context.Background(), server.Client(), DeviceTrimuiSmartProS); err == nil {
		t.Fatal("a 404 was read as a release")
	}
}

// TestFWOfferDownload pins what the sheet says: a model with an image is
// offered it, a firmware already at that release can still take it, and a
// lookup that has not answered yet offers nothing.
func TestFWOfferDownload(t *testing.T) {
	label, note, offered := fwOfferDownload(DeviceTrimuiSmartPro, fwTestRelease, true, true, "1.0.8")
	if !offered || label != "Download v1.1.1" {
		t.Fatalf("offer = %q, %v", label, offered)
	}
	if !strings.Contains(note, "TrimUI's newest") {
		t.Fatalf("note = %q", note)
	}
	if _, note, _ := fwOfferDownload(DeviceTrimuiSmartPro, fwTestRelease, true, true, "v1.1.1-20251128"); !strings.Contains(note, "Installed") {
		t.Fatalf("an up-to-date firmware's note = %q", note)
	}
	if _, _, offered := fwOfferDownload(DeviceTrimuiSmartPro, fwRelease{}, false, false, ""); offered {
		t.Fatal("a lookup that has not answered offered an update")
	}
	if _, _, offered := fwOfferDownload(DeviceUnknown, fwTestRelease, true, true, ""); offered {
		t.Fatal("a release was offered to a model with no firmware repo")
	}
}
