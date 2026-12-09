package main

// Tests for the Toolbox catalog, its download guards and the security posture
// summary. The catalog is a trust boundary, so the first test is the one that
// matters: every repo a tool can be fetched from has to be on the approved list
// in tools.go. Downloads are then matched against the published checksums.

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestToolboxCatalogIsAllowlisted(t *testing.T) {
	seen := map[string]bool{}
	for _, tool := range toolboxCatalog() {
		if tool.ID == "" || tool.Name == "" || tool.Binary == "" || tool.Summary == "" {
			t.Errorf("incomplete catalog entry: %+v", tool)
			continue
		}
		if seen[tool.ID] {
			t.Errorf("duplicate toolbox id %q", tool.ID)
		}
		seen[tool.ID] = true
		if tool.Repo != strings.ToLower(tool.Repo) {
			t.Errorf("%s: repo %q must be lower-case (allowedToolRepos is keyed that way)", tool.ID, tool.Repo)
		}
		if !allowedToolRepos[tool.Repo] {
			t.Errorf("%s: repo %q is not in allowedToolRepos", tool.ID, tool.Repo)
		}
		if strings.ContainsAny(tool.Binary, `/\`) || strings.Contains(tool.Binary, "..") {
			t.Errorf("%s: binary %q must be a bare file name", tool.ID, tool.Binary)
		}
		if len(tool.Example) == 0 {
			t.Errorf("%s: needs an example argument line for the Run action", tool.ID)
		}
		for _, target := range []string{"linux/arm64", "windows/amd64"} {
			groups, ok := tool.Assets[target]
			if !ok || len(groups) == 0 {
				t.Errorf("%s: no asset patterns for %s", tool.ID, target)
				continue
			}
			for _, tokens := range groups {
				if len(tokens) == 0 {
					t.Errorf("%s/%s: empty token group", tool.ID, target)
				}
				for _, tok := range tokens {
					if tok != strings.ToLower(tok) || strings.TrimSpace(tok) != tok || tok == "" {
						t.Errorf("%s/%s: token %q must be lower-case and trimmed", tool.ID, target, tok)
					}
					// A version in a token would break on the next upstream
					// release, which is the whole reason matching is by token.
					if looksLikeVersionToken(tok) {
						t.Errorf("%s/%s: token %q looks like a version; match the stable parts instead", tool.ID, target, tok)
					}
				}
			}
		}
	}
	if len(seen) != len(toolboxCatalog()) {
		t.Fatalf("catalog has %d entries but %d unique ids", len(toolboxCatalog()), len(seen))
	}
}

// looksLikeVersionToken reports tokens of the form v1, 1.2 or 2024-01.
func looksLikeVersionToken(tok string) bool {
	t := strings.TrimPrefix(strings.ToLower(tok), "v")
	if t == "" {
		return false
	}
	digits := 0
	for _, r := range t {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '.' || r == '-' || r == '_':
		default:
			return false
		}
	}
	return digits > 0
}

// TestToolboxTransferToolsPickUpstreamAssets pins the file names the newest
// releases of the transfer and backup tools actually publish, so a token that
// stops matching is a test failure instead of a row that cannot install.
// Names are from croc v11.5.4, qrcp v0.12.0 and kopia v0.23.1.
func TestToolboxTransferToolsPickUpstreamAssets(t *testing.T) {
	croc := []string{
		"croc_v11.5.4_Linux-64bit.tar.gz",
		"croc_v11.5.4_Linux-ARM.tar.gz",
		"croc_v11.5.4_Linux-ARM64.tar.gz",
		"croc_v11.5.4_Windows-64bit.zip",
		"croc_v11.5.4_checksums.txt",
	}
	qrcp := []string{
		"qrcp_0.12.0_linux_386.tar.gz",
		"qrcp_0.12.0_linux_amd64.tar.gz",
		"qrcp_0.12.0_linux_arm64.tar.gz",
		"qrcp_0.12.0_linux_armv7.tar.gz",
		"qrcp_0.12.0_windows_amd64.zip",
		"qrcp_0.12.0_windows_arm64.zip",
		"checksums.txt",
	}
	kopia := []string{
		"kopia-0.23.1-linux-arm.tar.gz",
		"kopia-0.23.1-linux-arm64.tar.gz",
		"kopia-0.23.1-linux-x64.tar.gz",
		"kopia-0.23.1-windows-x64.zip",
		"KopiaUI-0.23.1-win.zip",
		"checksums.txt",
	}
	cases := []struct {
		id, goos, goarch, want string
		assets                 []string
	}{
		{"croc", "linux", "arm64", "croc_v11.5.4_Linux-ARM64.tar.gz", croc},
		{"croc", "linux", "amd64", "croc_v11.5.4_Linux-64bit.tar.gz", croc},
		{"croc", "windows", "amd64", "croc_v11.5.4_Windows-64bit.zip", croc},
		{"qrcp", "linux", "arm64", "qrcp_0.12.0_linux_arm64.tar.gz", qrcp},
		{"qrcp", "linux", "amd64", "qrcp_0.12.0_linux_amd64.tar.gz", qrcp},
		{"qrcp", "windows", "amd64", "qrcp_0.12.0_windows_amd64.zip", qrcp},
		{"kopia", "linux", "arm64", "kopia-0.23.1-linux-arm64.tar.gz", kopia},
		{"kopia", "linux", "amd64", "kopia-0.23.1-linux-x64.tar.gz", kopia},
		{"kopia", "windows", "amd64", "kopia-0.23.1-windows-x64.zip", kopia},
	}
	for _, tc := range cases {
		tool, ok := toolboxFind(tc.id)
		if !ok {
			t.Fatalf("%s is not in the catalog", tc.id)
		}
		groups, err := toolboxAssetPatterns(tool, tc.goos, tc.goarch)
		if err != nil {
			t.Fatalf("%s/%s/%s: %v", tc.id, tc.goos, tc.goarch, err)
		}
		assets := make([]releaseAsset, 0, len(tc.assets))
		for _, name := range tc.assets {
			assets = append(assets, releaseAsset{Name: name, URL: name, Size: 1 << 20})
		}
		picked, ok := pickToolAsset(assets, groups)
		if !ok || picked.Name != tc.want {
			t.Fatalf("%s/%s/%s picked %q (matched=%v), want %q", tc.id, tc.goos, tc.goarch, picked.Name, ok, tc.want)
		}
	}
}

func TestToolboxSkipsChecksumSidecars(t *testing.T) {
	assets := []releaseAsset{
		{Name: "ripgrep-14.1.1-aarch64-unknown-linux-gnu.tar.gz.sha256", URL: "checksum"},
		{Name: "ripgrep-14.1.1-aarch64-unknown-linux-gnu.tar.gz.sig", URL: "signature"},
		{Name: "ripgrep-14.1.1-aarch64-unknown-linux-gnu.tar.gz", URL: "archive"},
	}
	picked, ok := pickToolAsset(assets, [][]string{{"aarch64", "linux", ".tar.gz"}})
	if !ok {
		t.Fatal("the archive should match")
	}
	if picked.URL != "archive" {
		t.Fatalf("picked %q: a checksum or signature file must never be the download", picked.URL)
	}
	for _, name := range []string{"x.sha256", "x.sig", "x.asc", "notes.txt", "release.json"} {
		if !isToolAssetSidecar(name) {
			t.Errorf("%q should be treated as a side-car", name)
		}
	}
	if isToolAssetSidecar("rclone-v1.70.1-linux-arm64.zip") {
		t.Error("an archive must not be a side-car")
	}
}

func TestToolboxInstallRejectsUnknownTool(t *testing.T) {
	if err := toolboxInstall("definitely-not-a-tool", nil); err == nil {
		t.Fatal("installing an id that is not in the catalog must fail")
	}
}

func TestSecurityPostureFlagsPlaintextSecrets(t *testing.T) {
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{
		"groq_api_key": "sk-plain-text-key",
	}
	rows := securityPostureRows(cfg)
	if len(rows) < 6 {
		t.Fatalf("posture has only %d rows", len(rows))
	}
	secrets := findSecurityRow(t, rows, "Config secrets")
	if !secrets.Warn || !strings.Contains(secrets.Value, "1") {
		t.Errorf("a plaintext key must warn, got %+v", secrets)
	}

	cfg.Variables.Custom["groq_api_key"] = "ENC:default-v3-enhanced/00ff"
	secrets = findSecurityRow(t, securityPostureRows(cfg), "Config secrets")
	if secrets.Warn {
		t.Errorf("an encrypted value must not warn, got %+v", secrets)
	}

	// The rows name the mechanism, not just the state.
	for _, want := range []string{"Encryption key", "Tool downloads", "Packages & patches", "File servers", "Browser session", "Telemetry", "Threat model & details"} {
		findSecurityRow(t, securityPostureRows(cfg), want)
	}
}

func findSecurityRow(t *testing.T, rows []securityRow, label string) securityRow {
	t.Helper()
	for _, r := range rows {
		if r.Label == label {
			if strings.TrimSpace(r.Value) == "" || strings.TrimSpace(r.Detail) == "" {
				t.Errorf("%s row is missing a value or detail: %+v", label, r)
			}
			return r
		}
	}
	t.Fatalf("no %q row in the posture summary", label)
	return securityRow{}
}

// TestPlaceholderSecretKeepsTheWarningAlive is the regression guard for a bug
// the posture page found: an empty string in the placeholder list matched every
// value, so SecurityCheck never reported a plaintext secret at all.
func TestPlaceholderSecretKeepsTheWarningAlive(t *testing.T) {
	for value, want := range map[string]bool{
		"":                  true,
		"   ":               true,
		"your-api-key":      true,
		"put-your-key-here": true,
		"sk-live-9f8a7b6c":  false,
		"gsk_real_token":    false,
	} {
		if got := isPlaceholderSecret(value); got != want {
			t.Errorf("isPlaceholderSecret(%q) = %v, want %v", value, got, want)
		}
	}
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{"groq_api_key": "gsk_real_token"}
	warned := false
	for _, w := range (&ConfigValidator{}).SecurityCheck(cfg) {
		if strings.Contains(w, "plaintext") {
			warned = true
		}
	}
	if !warned {
		t.Fatal("a real-looking key in the config must produce a plaintext warning")
	}
}

// The checksum file for a download is the per-file side-car when there is one,
// else the release's SHA-256 list — never a SHA-512 list.
func TestToolboxChecksumAssetPicksThePublishedList(t *testing.T) {
	archive := "ripgrep-14.1.1-aarch64-unknown-linux-gnu.tar.gz"
	assets := []releaseAsset{
		{Name: archive, URL: "archive"},
		{Name: archive + ".sha256", URL: "side"},
		{Name: "naabu_2.6.1_checksums.txt", URL: "list"},
	}
	if sum, single, ok := toolboxChecksumAsset(assets, archive); !ok || !single || sum.URL != "side" {
		t.Fatalf("side-car = %+v single=%v ok=%v", sum, single, ok)
	}
	if sum, single, ok := toolboxChecksumAsset(assets, "naabu_2.6.1_linux_arm64.zip"); !ok || single || sum.URL != "list" {
		t.Fatalf("list = %+v single=%v ok=%v", sum, single, ok)
	}
	for _, name := range []string{"SHA256SUMS", "sha256sum.txt", "checksums.txt", "osv-scanner_SHA256SUMS"} {
		if _, single, ok := toolboxChecksumAsset([]releaseAsset{{Name: "x.zip"}, {Name: name}}, "x.zip"); !ok || single {
			t.Errorf("%s was not taken as the checksum list", name)
		}
	}
	if _, _, ok := toolboxChecksumAsset([]releaseAsset{{Name: "x.zip"}, {Name: "x_checksums_sha512.txt"}}, "x.zip"); ok {
		t.Fatal("a SHA-512 list was taken for SHA-256")
	}
	if _, _, ok := toolboxChecksumAsset([]releaseAsset{{Name: "x.zip"}}, "x.zip"); ok {
		t.Fatal("a release without checksums produced one")
	}
}

func TestToolboxChecksumSums(t *testing.T) {
	hashA := strings.Repeat("a", 64)
	hashB := strings.Repeat("B", 64)
	list := "-----BEGIN PGP SIGNED MESSAGE-----\n" +
		hashA + "  rclone-v1.70.1-linux-arm64.zip\r\n" +
		hashB + " *./rclone-v1.70.1-windows-amd64.zip\n" +
		"not-a-hash  other.zip\n"
	if sums := toolboxChecksumSums(list, "rclone-v1.70.1-linux-arm64.zip", false); len(sums) != 1 || sums[0] != hashA {
		t.Fatalf("linux sums = %v", sums)
	}
	if sums := toolboxChecksumSums(list, "RCLONE-v1.70.1-windows-amd64.zip", false); len(sums) != 1 || sums[0] != strings.ToLower(hashB) {
		t.Fatalf("binary-mode sums = %v, want one lower-cased hash", sums)
	}
	if sums := toolboxChecksumSums(list, "missing.zip", false); len(sums) != 0 {
		t.Fatal("a file the list does not name was found")
	}
	// A side-car may hold the hash alone; a shared list may not.
	if sums := toolboxChecksumSums(hashA+"\n", "x.tar.gz", true); len(sums) != 1 || sums[0] != hashA {
		t.Fatalf("bare side-car = %v", sums)
	}
	if sums := toolboxChecksumSums(hashA+"\n", "x.tar.gz", false); len(sums) != 0 {
		t.Fatal("a bare hash in a shared list was taken for this file")
	}
	if toolboxIsSHA256(strings.Repeat("g", 64)) || toolboxIsSHA256(hashA[:63]) || !toolboxIsSHA256(hashB) {
		t.Fatal("toolboxIsSHA256 misjudged a value")
	}
}

// A different published hash stops the install; a list that does not name the
// file installs unverified rather than failing.
func TestToolboxMatchChecksum(t *testing.T) {
	sum := strings.Repeat("c", 64)
	list := sum + "  tool.zip\n"
	if ok, err := toolboxMatchChecksum(strings.ToUpper(sum), list, "tool.zip", false); !ok || err != nil {
		t.Fatalf("matching sum = %v %v", ok, err)
	}
	if ok, err := toolboxMatchChecksum(strings.Repeat("d", 64), list, "tool.zip", false); ok || err == nil {
		t.Fatalf("a mismatch must be an error, got %v %v", ok, err)
	}
	if ok, err := toolboxMatchChecksum(sum, list, "other.zip", false); ok || err != nil {
		t.Fatalf("an unlisted file = %v %v, want unverified without an error", ok, err)
	}
}

// An update replaces the old binary without leaving the aside copy behind.
func TestToolboxPlaceReplaces(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "tool")
	staged := filepath.Join(dir, "staged")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := toolboxPlace(staged, target, true); err != nil {
		t.Fatalf("place: %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "new" {
		t.Fatalf("target = %q %v, want the new binary", data, err)
	}
	if _, err := os.Stat(target + ".old"); err == nil {
		t.Fatal("the old copy was left beside the new one")
	}
	if _, err := os.Stat(staged); err == nil {
		t.Fatal("the staged file was left behind")
	}
	first := filepath.Join(dir, "first")
	if err := os.WriteFile(first, []byte("v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(dir, "fresh-tool")
	if err := toolboxPlace(first, fresh, false); err != nil {
		t.Fatalf("first install: %v", err)
	}
	if data, _ := os.ReadFile(fresh); string(data) != "v1" {
		t.Fatalf("first install = %q", data)
	}
}

// The Terminal opens with the installed path, quoted when it has spaces, and
// the typed or example arguments; nothing runs until Enter.
func TestToolboxTerminalCommand(t *testing.T) {
	tool, ok := toolboxFind("jq")
	if !ok {
		t.Fatal("jq missing")
	}
	if got := toolboxTerminalCommand(tool, "/mnt/SDCARD/Tools/jq", ""); got != "/mnt/SDCARD/Tools/jq --version" {
		t.Fatalf("default = %q", got)
	}
	if got := toolboxTerminalCommand(tool, `C:\Juka Hub\tools\jq.exe`, `.[0] "a b"`); got != `"C:\Juka Hub\tools\jq.exe" .[0] "a b"` {
		t.Fatalf("typed = %q", got)
	}
}

// The four tools added with the Text lab expansion pick the right file out of
// releases that also carry other architectures, other archive types and
// checksum lists. The names are the ones the projects publish today; the
// tokens match their stable parts, not their version numbers.
func TestToolboxTextLabAdditionsPickTheirAssets(t *testing.T) {
	cases := []struct {
		id     string
		want   map[string]string
		assets []releaseAsset
	}{
		{
			id:   "yq",
			want: map[string]string{"linux/arm64": "yq-arm64", "linux/amd64": "yq-amd64", "windows/amd64": "yq-win"},
			assets: []releaseAsset{
				{Name: "checksums", URL: "checksums"},
				{Name: "yq_linux_arm64", URL: "yq-arm64"},
				{Name: "yq_linux_arm64.tar.gz", URL: "yq-arm64-tar"},
				{Name: "yq_linux_amd64", URL: "yq-amd64"},
				{Name: "yq_windows_amd64.exe", URL: "yq-win"},
				{Name: "yq_windows_amd64.zip", URL: "yq-win-zip"},
			},
		},
		{
			id:   "fzf",
			want: map[string]string{"linux/arm64": "fzf-arm64", "linux/amd64": "fzf-amd64", "windows/amd64": "fzf-win"},
			assets: []releaseAsset{
				{Name: "fzf_0.75.0_checksums.txt", URL: "checksums"},
				{Name: "fzf-0.75.0-linux_armv7.tar.gz", URL: "fzf-armv7"},
				{Name: "fzf-0.75.0-linux_arm64.tar.gz", URL: "fzf-arm64"},
				{Name: "fzf-0.75.0-linux_amd64.tar.gz", URL: "fzf-amd64"},
				{Name: "fzf-0.75.0-windows_amd64.msi", URL: "fzf-msi"},
				{Name: "fzf-0.75.0-windows_amd64.zip", URL: "fzf-win"},
			},
		},
		{
			id:   "bat",
			want: map[string]string{"linux/arm64": "bat-arm64", "linux/amd64": "bat-amd64", "windows/amd64": "bat-win"},
			assets: []releaseAsset{
				{Name: "bat-v0.27.0-arm-unknown-linux-gnueabihf.tar.gz", URL: "bat-arm"},
				{Name: "bat-v0.27.0-aarch64-unknown-linux-musl.tar.gz", URL: "bat-arm64-musl"},
				{Name: "bat-v0.27.0-aarch64-unknown-linux-gnu.tar.gz", URL: "bat-arm64"},
				{Name: "bat-v0.27.0-x86_64-unknown-linux-gnu.tar.gz", URL: "bat-amd64"},
				{Name: "bat-v0.27.0-aarch64-pc-windows-msvc.zip", URL: "bat-win-arm"},
				{Name: "bat-v0.27.0-x86_64-pc-windows-msvc.zip", URL: "bat-win"},
			},
		},
		{
			id:   "zoxide",
			want: map[string]string{"linux/arm64": "zoxide-arm64", "linux/amd64": "zoxide-amd64", "windows/amd64": "zoxide-win"},
			assets: []releaseAsset{
				{Name: "zoxide-0.11.0-arm-unknown-linux-musleabihf.tar.gz", URL: "zoxide-arm"},
				{Name: "zoxide-0.11.0-aarch64-unknown-linux-musl.tar.gz", URL: "zoxide-arm64"},
				{Name: "zoxide-0.11.0-x86_64-unknown-linux-musl.tar.gz", URL: "zoxide-amd64"},
				{Name: "zoxide-0.11.0-x86_64-pc-windows-msvc.zip", URL: "zoxide-win"},
			},
		},
	}
	for _, c := range cases {
		tool, ok := toolboxFind(c.id)
		if !ok {
			t.Errorf("%s is missing from the catalog", c.id)
			continue
		}
		for target, want := range c.want {
			goos, goarch, _ := strings.Cut(target, "/")
			groups, err := toolboxAssetPatterns(tool, goos, goarch)
			if err != nil {
				t.Errorf("%s/%s: %v", c.id, target, err)
				continue
			}
			picked, ok := pickToolAsset(c.assets, groups)
			if !ok {
				t.Errorf("%s/%s: nothing matched %v", c.id, target, groups)
				continue
			}
			if picked.URL != want {
				t.Errorf("%s/%s picked %q, want %q", c.id, target, picked.URL, want)
			}
		}
	}
}

// The new catalog entries are proven end to end, not only by their patterns:
// the real installer fetches yq's release into a temporary tools directory
// (records included) and the real runner executes the installed binary. GitHub
// is the one outside dependency; an offline checkout skips rather than fails.
func TestToolboxYQInstallsAndRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("network install test")
	}
	tool, ok := toolboxFind("yq")
	if !ok {
		t.Fatal("yq left the catalog")
	}
	if _, err := toolboxAssetPatterns(tool, runtime.GOOS, runtime.GOARCH); err != nil {
		t.Skipf("yq has no release for %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodHead, "https://api.github.com/repos/mikefarah/yq/releases/latest", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Skipf("GitHub is unavailable: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		t.Skipf("GitHub is rate-limiting: %s", resp.Status)
	}

	oldDir := toolboxToolsDirOverride
	toolboxToolsDirOverride = t.TempDir()
	t.Cleanup(func() {
		toolboxToolsDirOverride = oldDir
		toolboxManifest.mu.Lock()
		toolboxManifest.loaded = false
		toolboxManifest.dir = ""
		toolboxManifest.mu.Unlock()
	})
	toolsDir := toolboxToolsDirOverride
	if err := toolboxInstall("yq", &Config{}); err != nil {
		// The HEAD probe above can pass and a later API call still be
		// throttled; that is the offline case, not a broken installer.
		if errors.Is(err, errToolboxRateLimited) {
			t.Skipf("GitHub is rate-limiting: %v", err)
		}
		t.Fatalf("install yq: %v", err)
	}
	installed := toolboxInstalled(tool)
	if installed == "" {
		t.Fatal("the installer reported success but yq is missing")
	}
	if !strings.HasPrefix(filepath.Clean(installed), filepath.Clean(toolsDir)+string(os.PathSeparator)) {
		t.Fatalf("yq was installed at %q, outside the temporary tools directory %q", installed, toolsDir)
	}
	rec, ok := toolboxRecordFor("yq")
	if !ok || !rec.Verified || rec.SHA256 == "" {
		t.Fatalf("the install record does not show a verified download: %+v", rec)
	}
	out, err := toolboxRun("yq", "--version", 30*time.Second)
	if err != nil {
		t.Fatalf("run yq --version: %v\n%s", err, out)
	}
	if !strings.Contains(strings.ToLower(out), "yq") {
		t.Fatalf("yq --version printed %q", out)
	}
	t.Logf("yq: %s", strings.TrimSpace(out))
}

// The transfer and backup entries are proven the same way: the real installer
// resolves, downloads, checks, unpacks and places each upstream release, once
// for the handheld target (linux/arm64) and once for the machine running the
// test, and the host copy must then start. GitHub is the only outside
// dependency; an offline or rate-limited checkout skips rather than fails.
func TestToolboxTransferToolsInstallAndRun(t *testing.T) {
	if testing.Short() {
		t.Skip("network install test")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodHead, "https://api.github.com/repos/schollz/croc/releases/latest", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Skipf("GitHub is unavailable: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		t.Skipf("GitHub is rate-limiting: %s", resp.Status)
	}

	for _, id := range []string{"croc", "qrcp", "kopia"} {
		tool, ok := toolboxFind(id)
		if !ok {
			t.Fatalf("%s left the catalog", id)
		}
		// ── handheld target: linux/arm64 ──
		t.Run(id+"/linux-arm64", func(t *testing.T) {
			withToolsDir(t)
			if err := toolboxInstallTarget(id, "linux", "arm64", &Config{}, false); err != nil {
				if errors.Is(err, errToolboxRateLimited) {
					t.Skipf("GitHub is rate-limiting: %v", err)
				}
				t.Fatalf("install for linux/arm64: %v", err)
			}
			checkInstalledTool(t, tool, "linux", "elf")
		})
		// ── the machine running this test ──
		t.Run(id+"/host", func(t *testing.T) {
			withToolsDir(t)
			if err := toolboxInstall(id, &Config{}); err != nil {
				if errors.Is(err, errToolboxRateLimited) {
					t.Skipf("GitHub is rate-limiting: %v", err)
				}
				t.Fatalf("install for %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
			}
			installed := checkInstalledTool(t, tool, runtime.GOOS, hostBinaryMagic())
			rec, ok := toolboxRecordFor(id)
			if !ok || rec.Asset == "" {
				t.Fatalf("no install record: %+v", rec)
			}
			if rec.SHA256 == "" {
				t.Fatalf("the install record has no hash: %+v", rec)
			}
			out, err := toolboxRun(id, strings.Join(tool.Example, " "), 60*time.Second)
			if err != nil {
				t.Fatalf("%s %q from %s: %v\n%s", id, strings.Join(tool.Example, " "), installed, err, out)
			}
			if strings.TrimSpace(out) == "" {
				t.Fatalf("%s printed nothing for %q", id, strings.Join(tool.Example, " "))
			}
			t.Logf("%s %s (%s, verified=%v): %s", id, installed, rec.Tag, rec.Verified, strings.TrimSpace(firstLine(out)))
		})
	}
}

// withToolsDir points the installer at an empty tools folder for one subtest
// and clears the manifest cache so the next tool reads its own folder.
func withToolsDir(t *testing.T) {
	t.Helper()
	oldDir := toolboxToolsDirOverride
	toolboxToolsDirOverride = t.TempDir()
	toolboxManifest.mu.Lock()
	toolboxManifest.loaded = false
	toolboxManifest.dir = ""
	toolboxManifest.mu.Unlock()
	t.Cleanup(func() {
		toolboxToolsDirOverride = oldDir
		toolboxManifest.mu.Lock()
		toolboxManifest.loaded = false
		toolboxManifest.dir = ""
		toolboxManifest.mu.Unlock()
	})
}

// checkInstalledTool requires the binary at the catalog's name for goos, with
// content of the right kind ("elf" or "pe"), and returns its path.
func checkInstalledTool(t *testing.T, tool toolboxTool, goos, kind string) string {
	t.Helper()
	want := toolboxPathFor(tool, goos)
	installed := toolboxInstalledAt(want)
	if installed == "" {
		t.Fatalf("%s is missing at %s", tool.Name, want)
	}
	if filepath.Base(installed) != toolboxExeName(tool, goos) {
		t.Fatalf("%s was installed as %q, want %q", tool.Name, filepath.Base(installed), toolboxExeName(tool, goos))
	}
	info, err := os.Stat(installed)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < 1<<20 {
		t.Fatalf("%s is only %d bytes", tool.Name, info.Size())
	}
	// The executable bit is a POSIX mode; on a Windows host Go cannot show
	// it, and on a Windows target there is none to set.
	if goos != "windows" && runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		t.Fatalf("%s lost its executable bit: %v", tool.Name, info.Mode())
	}
	head := make([]byte, 4)
	f, err := os.Open(installed)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := io.ReadFull(f, head)
	f.Close()
	switch kind {
	case "elf":
		if n != 4 || head[0] != 0x7f || head[1] != 'E' || head[2] != 'L' || head[3] != 'F' {
			t.Fatalf("%s is not an ELF binary: % x", tool.Name, head[:n])
		}
	case "pe":
		if n < 2 || head[0] != 'M' || head[1] != 'Z' {
			t.Fatalf("%s is not a PE binary: % x", tool.Name, head[:n])
		}
	}
	return installed
}

// hostBinaryMagic is the executable format the running test expects.
func hostBinaryMagic() string {
	if runtime.GOOS == "windows" {
		return "pe"
	}
	return "elf"
}

// yq publishes a bare "checksums" file with the file name first and several
// algorithms' columns after it; the SHA-256 is whichever 64-hex column matches
// the download, not a fixed place in the row. The list is accepted and a
// different file is refused.
func TestToolboxNameFirstChecksumList(t *testing.T) {
	const asset = "yq_windows_amd64.exe"
	sum := strings.Repeat("a", 64)
	list := asset + "  " + strings.Repeat("b", 64) + "  " + strings.Repeat("0", 32) + "  " + sum + "\n"
	if ok, err := toolboxMatchChecksum(sum, list, asset, false); !ok || err != nil {
		t.Fatalf("name-first checksum: ok %v err %v", ok, err)
	}
	if _, err := toolboxMatchChecksum(strings.Repeat("c", 64), list, asset, false); err == nil {
		t.Fatal("a different download matched the name-first checksum list")
	}
	sumAsset, single, ok := toolboxChecksumAsset([]releaseAsset{{Name: "checksums", URL: "https://github.com/"}}, asset)
	if !ok || single || sumAsset.Name != "checksums" {
		t.Fatalf("bare checksums asset = %+v, single %v, ok %v", sumAsset, single, ok)
	}
}

// The built-in Syncthing (syncthing.go) installs only the archive for this
// platform and only with the release's signed SHA-256 list beside it.
func TestSyncthingReleaseAssets(t *testing.T) {
	assets := []releaseAsset{
		{Name: "syncthing-linux-arm-v2.0.11.tar.gz", URL: "arm"},
		{Name: "syncthing-linux-arm64-v2.0.11.tar.gz", URL: "arm64"},
		{Name: "syncthing-windows-amd64-v2.0.11.zip", URL: "win"},
		{Name: "sha1sum.txt.asc", URL: "sha1"},
		{Name: "sha256sum.txt.asc", URL: "sha256"},
	}
	for _, c := range []struct{ goos, goarch, want string }{
		{"linux", "arm64", "arm64"}, {"linux", "arm", "arm"}, {"windows", "amd64", "win"},
	} {
		groups, err := syncthingAssetTokens(c.goos, c.goarch)
		if err != nil {
			t.Fatal(err)
		}
		if a, ok := pickToolAsset(assets, groups); !ok || a.URL != c.want {
			t.Errorf("%s/%s picked %+v", c.goos, c.goarch, a)
		}
	}
	if sum, ok := syncthingChecksumAsset(assets); !ok || sum.URL != "sha256" {
		t.Fatalf("checksum list = %+v %v", sum, ok)
	}
	if _, ok := syncthingChecksumAsset(assets[:4]); ok {
		t.Fatal("a SHA-1 list was taken for SHA-256")
	}
}
