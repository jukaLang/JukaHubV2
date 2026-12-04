package main

// oldbits_install.go — making the OldBits Hub entry in Games install itself.
//
// The console added by ports_library.go is launched like any other port.
// OldBits Hub is not in PortMaster's catalogue, so when it is missing there is
// no store row to press. This file supplies the missing piece: on the first
// launch of the OldBits entry, JukaHub installs the hub into the card's ports
// folder (so PortMaster, its launcher menu and Ports Store see it as a port),
// then carries on with the normal port launch, which installs PortMaster's
// files when they are absent (ports.go).
//
// The archive comes from OldBits itself: its catalogue, the same JSON its
// handheld reads, carries the current hub in "hub" with its URL, size and
// SHA-256, so an install needs no setting. A configured address still wins,
// for a mirror or a build OldBits has not published yet:
//
//   - data/ports.env: OLDBITS_HUB_URL=https://…/hub.tar.gz
//   - Custom setting: oldBitsHubURL
//
// .tar.gz, plain .tar and .zip archives are accepted.

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// oldBitsHubScriptName is the launcher the install looks for.
	oldBitsHubScriptName = "OldBits Hub.sh"
	// oldBitsInstallEntryPath is the library row that downloads and installs
	// the hub when it is not on the card (ports_library.go).
	oldBitsInstallEntryPath = "oldbits:install"
	// oldBitsEnvKey names the URL in data/ports.env.
	oldBitsEnvKey = "OLDBITS_HUB_URL"
	// oldBitsCustomKey names the Custom setting.
	oldBitsCustomKey = "oldBitsHubURL"
	// oldBitsCatalogURL is OldBits' catalogue, which carries the current hub
	// in "hub" (url, size, sha256). It is the same catalogue the hub reads.
	oldBitsCatalogURL = "https://oldbits.net/api/v1/catalog?kind=web&device_id=jukahub&syslang=en&web=1&page=home"
	// oldBitsInstallTimeout bounds the download so a hung mirror cannot hold
	// the UI forever.
	oldBitsInstallTimeout = 5 * time.Minute
	// oldBitsCatalogTimeout bounds the catalogue read that finds the archive.
	oldBitsCatalogTimeout = 20 * time.Second
	// oldBitsMaxArchive caps a downloaded archive (the hub is about 14 MB).
	oldBitsMaxArchive = 128 << 20
)

// oldBitsSource is where the hub archive comes from and what proves it.
type oldBitsSource struct {
	URL     string
	SHA256  string // lower-case hex, "" when the source states none
	Size    int64  // bytes, 0 when the source states none
	Version string // "2026.11.30-1807", "" for a configured address
}

// oldBitsCatalogueDoc is OldBits' catalogue as far as the hub is concerned:
// its "hub" object.
type oldBitsCatalogueDoc struct {
	Hub struct {
		URL     string `json:"url"`
		SHA256  string `json:"sha256"`
		Size    int64  `json:"size"`
		Version string `json:"version"`
	} `json:"hub"`
}

// oldBitsPortScript finds an installed OldBits Hub launcher in the card's
// ports folders, or "".
func oldBitsPortScript() string {
	for _, root := range portRoots(portMasterSDRoot) {
		p := filepath.Join(root, oldBitsHubScriptName)
		if regularFile(p) {
			return p
		}
	}
	return ""
}

// oldBitsConfiguredURL returns the address set by hand, or "".
func oldBitsConfiguredURL(config *Config) string {
	if config != nil {
		if v, ok := customString(config.Variables.Custom, oldBitsCustomKey); ok {
			if u := strings.TrimSpace(v); u != "" {
				return u
			}
		}
	}
	if v := portEnvOverrides()[oldBitsEnvKey]; v != "" {
		return strings.TrimSpace(v)
	}
	return ""
}

// oldBitsHubSource is where to download the hub from: the address set by
// hand, else the one OldBits' catalogue publishes.
func oldBitsHubSource(config *Config) (oldBitsSource, error) {
	if url := oldBitsConfiguredURL(config); url != "" {
		return oldBitsSource{URL: url}, nil
	}
	if !IsOnline() {
		return oldBitsSource{}, errors.New("connect to Wi-Fi so JukaHub can fetch OldBits Hub")
	}
	return oldBitsCatalogueHub()
}

// oldBitsCatalogueHub reads the current hub from OldBits' catalogue.
func oldBitsCatalogueHub() (oldBitsSource, error) {
	ctx, cancel := context.WithTimeout(context.Background(), oldBitsCatalogTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, oldBitsCatalogURL, nil)
	if err != nil {
		return oldBitsSource{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return oldBitsSource{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return oldBitsSource{}, fmt.Errorf("the catalogue answered %s", resp.Status)
	}
	var cat oldBitsCatalogueDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&cat); err != nil {
		return oldBitsSource{}, err
	}
	url := strings.TrimSpace(cat.Hub.URL)
	if url == "" {
		return oldBitsSource{}, errors.New("the catalogue lists no Hub for JukaHub")
	}
	return oldBitsSource{
		URL:     url,
		SHA256:  strings.ToLower(strings.TrimSpace(cat.Hub.SHA256)),
		Size:    cat.Hub.Size,
		Version: cat.Hub.Version,
	}, nil
}

// oldBitsEnsureInstalled downloads and installs the hub when it is not there
// yet, and returns the launcher path. Main thread: it downloads on the render
// thread, as a port's first start already does for PortMaster's files.
func oldBitsEnsureInstalled(config *Config) (string, error) {
	if p := oldBitsPortScript(); p != "" {
		return p, nil
	}
	src, err := oldBitsHubSource(config)
	if err != nil {
		return "", fmt.Errorf("OldBits Hub is not installed: %w", err)
	}
	ShowToast("Downloading OldBits Hub…", ToastKindInfo)
	dir, err := os.MkdirTemp("", "jukahub-oldbits-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	archive, err := oldBitsDownload(src, dir)
	if err != nil {
		return "", fmt.Errorf("could not download OldBits Hub: %w", err)
	}
	if err := oldBitsUnpack(archive, dir); err != nil {
		return "", fmt.Errorf("could not unpack OldBits Hub: %w", err)
	}
	root := ""
	for _, r := range portRoots(portMasterSDRoot) {
		if dirExists(r) {
			root = r
			break
		}
	}
	if root == "" {
		root = filepath.Join(portMasterSDRoot, "Roms", "PORTS")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	// Copy the unpacked tree into the ports folder (PortMaster's own layout:
	// "OldBits Hub.sh" beside its oldbits-hub folder). Only dest paths inside
	// root are written (filepath.Rel check), so an archive cannot escape.
	srcDir := filepath.Join(dir, "unpacked")
	if err := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || path == srcDir {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("archive entry outside the ports folder: %s", rel)
		}
		dst := filepath.Join(root, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, raw, info.Mode().Perm()|0o644)
	}); err != nil {
		return "", err
	}
	invalidatePortsCache()
	portMetaForget()
	if p := oldBitsPortScript(); p != "" {
		ShowToast("OldBits Hub installed", ToastKindSuccess)
		// The console's "(install)" row is the Hub from now on: an open
		// library rescans behind the launch instead of keeping the old row
		// until the next visit.
		if gameLib.open {
			refreshGameLibrary()
		}
		return p, nil
	}
	return "", fmt.Errorf("the archive did not contain %s", oldBitsHubScriptName)
}

// oldBitsDownload fetches the archive into dir, refusing an oversized body and
// checking the size and SHA-256 the catalogue states, so a broken or replaced
// download is not installed.
func oldBitsDownload(src oldBitsSource, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), oldBitsInstallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// OldBits moved the hub's download before; the card can point at
		// another copy without a new build.
		return "", fmt.Errorf("server answered %s for %s — set %s in data/%s (or the %s setting) to another OldBits Hub archive",
			resp.Status, src.URL, oldBitsEnvKey, portEnvFileName, oldBitsCustomKey)
	}
	path := filepath.Join(dir, oldBitsArchiveName(src.URL))
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.CopyN(io.MultiWriter(f, hash), resp.Body, oldBitsMaxArchive+1)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if n > oldBitsMaxArchive {
		return "", fmt.Errorf("the archive is larger than %d MB", oldBitsMaxArchive>>20)
	}
	if ferr := f.Close(); ferr != nil {
		return "", ferr
	}
	if src.Size > 0 && n != src.Size {
		return "", fmt.Errorf("the download is %d bytes, the catalogue says %d", n, src.Size)
	}
	if src.SHA256 != "" {
		if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, src.SHA256) {
			return "", errors.New("the download does not match the SHA-256 the catalogue states")
		}
	}
	return path, nil
}

// oldBitsArchiveName names the download from its URL, so the unpacker knows
// the format: ".tar.gz"/".tgz", ".tar" or ".zip".
func oldBitsArchiveName(url string) string {
	path := url
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	name := strings.ToLower(filepath.Base(path))
	switch {
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		return "hub-archive.tar.gz"
	case strings.HasSuffix(name, ".zip"):
		return "hub-archive.zip"
	}
	return "hub-archive.tar"
}

// oldBitsUnpack extracts the archive into dir/unpacked. The format is read
// from the file's own first bytes, so a mirror that serves a renamed archive
// still installs.
func oldBitsUnpack(archive, dir string) error {
	out := filepath.Join(dir, "unpacked")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	head := make([]byte, 4)
	n, _ := io.ReadFull(f, head)
	f.Close()
	head = head[:n]
	switch {
	case n >= 2 && head[0] == 'P' && head[1] == 'K':
		return oldBitsUnzip(archive, out)
	case n >= 2 && head[0] == 0x1f && head[1] == 0x8b:
		return oldBitsUntar(archive, out, true)
	}
	return oldBitsUntar(archive, out, false)
}

func oldBitsUntar(archive, out string, gzipped bool) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if gzipped {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		rel := filepath.FromSlash(strings.TrimPrefix(filepath.Clean("/"+h.Name), "/"))
		if rel == "" || strings.HasPrefix(rel, "..") {
			continue
		}
		dst := filepath.Join(out, rel)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			w, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(h.Mode)|0o644)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, io.LimitReader(tr, oldBitsMaxArchive))
			w.Close()
			if err != nil {
				return err
			}
		}
	}
}

func oldBitsUnzip(archive, out string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		rel := filepath.FromSlash(strings.TrimPrefix(filepath.Clean("/"+f.Name), "/"))
		if rel == "" || strings.HasPrefix(rel, "..") {
			continue
		}
		dst := filepath.Join(out, rel)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, f.Mode()|0o644)
		if err != nil {
			r.Close()
			return err
		}
		_, err = io.Copy(w, io.LimitReader(r, oldBitsMaxArchive))
		w.Close()
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// oldBitsLaunchScriptPath is the launcher to pass to startPortScript.
func oldBitsLaunchScriptPath(config *Config) (string, error) {
	return oldBitsEnsureInstalled(config)
}

// oldBitsHubProgramDir finds the hub's program folder beside its launcher: the
// archive puts it in "oldbits-hub" next to "OldBits Hub.sh", and the launcher
// also accepts a copy one folder deeper (a zip extracted into its own folder).
func oldBitsHubProgramDir(script string) string {
	if script == "" {
		return ""
	}
	dir := filepath.Dir(script)
	candidates := []string{filepath.Join(dir, "oldbits-hub")}
	if deeper, err := filepath.Glob(filepath.Join(dir, "*", "oldbits-hub")); err == nil {
		candidates = append(candidates, deeper...)
	}
	for _, c := range candidates {
		if regularFile(filepath.Join(c, "lbhub")) {
			return c
		}
	}
	return ""
}

// oldBitsPreflight checks the parts of the hub that make a launch die in its
// first second: the program and its bundled SDL library. The launcher's own
// `./lbhub >> data/hub.log 2>&1` hides the reason from JukaHub's stdout capture,
// so a missing file must be said before the launch rather than after a card.
func oldBitsPreflight(script string) error {
	hub := oldBitsHubProgramDir(script)
	if hub == "" {
		return fmt.Errorf("OldBits Hub is incomplete: its oldbits-hub folder (with lbhub inside) is missing beside %s. Delete its folder in %s and open it again to reinstall it",
			filepath.Base(script), filepath.Dir(script))
	}
	if !regularFile(filepath.Join(hub, "lib", "libSDL2-2.0.so.0")) &&
		!regularFile("/usr/trimui/lib/libSDL2-2.0.so.0") &&
		!regularFile("/mnt/SDCARD/System/lib/libSDL2-2.0.so.0") {
		return fmt.Errorf("OldBits Hub is incomplete (%s is missing). Delete its folder in %s and open it again to reinstall it",
			filepath.Join(hub, "lib", "libSDL2-2.0.so.0"), filepath.Dir(script))
	}
	return nil
}
