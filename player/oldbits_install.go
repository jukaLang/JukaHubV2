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

// oldBitsHubScriptCandidates lists every "OldBits Hub.sh" in the card's ports
// folders, in the order the folders are read. A card can hold two (an older
// JukaHub wrote one, PortMaster or the Hub's own update made another), so the
// caller picks the one that is actually complete.
func oldBitsHubScriptCandidates() []string {
	seen := map[string]bool{}
	var out []string
	for _, root := range portRoots(portMasterSDRoot) {
		p := filepath.Join(root, oldBitsHubScriptName)
		if !regularFile(p) {
			continue
		}
		key := strings.ToLower(filepath.Clean(p))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

// oldBitsPortScript finds an installed OldBits Hub launcher in the card's
// ports folders, or "". The ports folders are read in the order the firmware
// and JukaHub list them, so a Hub the player already uses is picked. A bare
// leftover script loses to one whose oldbits-hub folder is on the card, and
// between two complete copies the one whose games folder exists wins: the Hub
// keeps its games beside the menu folder that started it, so that copy is the
// one the player's installed games belong to.
func oldBitsPortScript() string {
	var first, withProgram, withGames string
	bestGamesRank := 0
	for _, p := range oldBitsHubScriptCandidates() {
		if first == "" {
			first = p
		}
		hub := oldBitsHubProgramDir(p)
		if hub == "" {
			continue
		}
		if withProgram == "" {
			withProgram = p
		}
		if rank := oldBitsHubGamesRank(p, hub); rank > bestGamesRank {
			bestGamesRank = rank
			withGames = p
		}
	}
	switch {
	case withGames != "":
		return withGames
	case withProgram != "":
		return withProgram
	}
	return first
}

// oldBitsHubGamesRank ranks how strongly a Hub copy owns the player's games:
// 2 when the folder its own data records exists, 1 when the default "oldbits"
// folder beside its ports folder (or at the card's root for <card>/Roms/Ports)
// exists, 0 otherwise. The recorded folder wins so a stale copy beside the
// card-root games folder does not shadow the Hub the player actually runs.
func oldBitsHubGamesRank(script, hub string) int {
	if oldBitsHubRecordedGamesRoot(hub) != "" {
		return 2
	}
	ports := filepath.Dir(script)
	if dirExists(filepath.Join(filepath.Dir(ports), oldBitsFolderName)) {
		return 1
	}
	roms := filepath.Dir(ports)
	if strings.EqualFold(filepath.Base(roms), "Roms") &&
		dirExists(filepath.Join(filepath.Dir(roms), oldBitsFolderName)) {
		return 1
	}
	return 0
}

// oldBitsConfiguredURL returns the address set by hand, or "". data/ports.env
// wins over the Custom setting, as it does over every other launch variable.
func oldBitsConfiguredURL(config *Config) string {
	if v := portEnvOverrides()[oldBitsEnvKey]; v != "" {
		return strings.TrimSpace(v)
	}
	if config != nil {
		if v, ok := customString(config.Variables.Custom, oldBitsCustomKey); ok {
			if u := strings.TrimSpace(v); u != "" {
				return u
			}
		}
	}
	return ""
}

// oldBitsOfflineError is the OldBits Hub install that needs the network while
// JukaHub is offline (JH-2RTNEY: the install row refused with "connect to
// Wi-Fi" on a card whose Wi-Fi was off in the firmware's settings; the card
// then offered a generic emulator fix and the report said nothing was wrong).
// The launch-failure card and its report read it (launch_errors.go) to name
// the Wi-Fi switch, and the message itself does too when Wi-Fi is off.
type oldBitsOfflineError struct{ wifiOff bool }

func (e *oldBitsOfflineError) Error() string {
	if e.wifiOff {
		return "Wi-Fi is off. Turn Wi-Fi on in JukaHub, then open OldBits Hub again"
	}
	return "connect to Wi-Fi so JukaHub can fetch OldBits Hub"
}

// oldBitsWifiOff reports whether Wi-Fi is switched off on this card: the
// firmware's switch (system.json "wifi") is off and Wi-Fi was not switched on
// in JukaHub, or the radio itself is known to be off. The firmware check comes
// first: it is a file read, while the radio check may run a command.
func oldBitsWifiOff() bool {
	if !wifiKeeperFirmwareAllows() {
		return true
	}
	on, known := wifiRadioState()
	return known && !on
}

// oldBitsInstallError wraps every failure of oldBitsEnsureInstalled: the hub
// installs on its first launch, so an install that did not finish is a finding
// and a fix about the install, never the generic emulator advice. An offline
// install keeps its *oldBitsOfflineError inside (Unwrap).
type oldBitsInstallError struct{ err error }

func (e *oldBitsInstallError) Error() string {
	if e.err == nil {
		return "OldBits Hub is not installed"
	}
	return "OldBits Hub is not installed: " + e.err.Error()
}

func (e *oldBitsInstallError) Unwrap() error { return e.err }

// oldBitsOfflineAdvice is the card's suggested fix for an OldBits install that
// needs the network: the Wi-Fi step, then the install on the next open.
func oldBitsOfflineAdvice(wifiOff bool) string {
	step := "Connect to Wi-Fi in JukaHub, then open OldBits Hub again."
	if wifiOff {
		step = "Wi-Fi is off. Turn Wi-Fi on in JukaHub (Wi-Fi page, or Quick Settings), connect to a network, then open OldBits Hub again."
	}
	return step + " JukaHub downloads and installs OldBits Hub on the first launch."
}

// oldBitsOfflineFinding is the report finding for an OldBits install that
// needs the network while JukaHub is offline.
func oldBitsOfflineFinding(wifiOff bool) (title, detail string) {
	title = "OldBits Hub is not installed and the device is offline"
	detail = "OldBits Hub is downloaded and installed the first time it is opened, so it needs an internet connection. The device is offline: connect to Wi-Fi in JukaHub, then open OldBits Hub again."
	if wifiOff {
		title = "OldBits Hub is not installed and Wi-Fi is off"
		detail = "OldBits Hub is downloaded and installed the first time it is opened, so it needs an internet connection. Wi-Fi is switched off: turn it on in JukaHub (Wi-Fi page, or Quick Settings), connect to a network, then open OldBits Hub again."
	}
	return title, detail
}

// oldBitsHubSource is where to download the hub from: the address set by
// hand, else the one OldBits' catalogue publishes.
func oldBitsHubSource(config *Config) (oldBitsSource, error) {
	if url := oldBitsConfiguredURL(config); url != "" {
		return oldBitsSource{URL: url}, nil
	}
	if !IsOnline() {
		return oldBitsSource{}, &oldBitsOfflineError{wifiOff: oldBitsWifiOff()}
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

// oldBitsInstallRoot is where a fresh Hub install goes. On a TrimUI it is a
// folder under Roms, the one the firmware's own Ports menu reads (Roms/PORTS
// on stock, Roms/Ports on older cards), because JukaHub keeps the Hub on that
// launcher — the route known to start it on a Smart Pro. Elsewhere the first
// ports folder that exists is used, as before.
func oldBitsInstallRoot() string {
	return oldBitsInstallRootIn(portMasterSDRoot, DetectDevice().IsTrimui())
}

// oldBitsInstallRootIn is oldBitsInstallRoot for a card and whether it is a
// TrimUI, so the choice can be tested without a device.
func oldBitsInstallRootIn(sdRoot string, trimui bool) string {
	if trimui {
		for _, name := range []string{"PORTS", "Ports"} {
			p := filepath.Join(sdRoot, "Roms", name)
			if dirExists(p) {
				return p
			}
		}
		return filepath.Join(sdRoot, "Roms", "PORTS")
	}
	for _, r := range portRoots(sdRoot) {
		if dirExists(r) {
			return r
		}
	}
	return filepath.Join(sdRoot, "Roms", "PORTS")
}

// oldBitsEnsureInstalled downloads and installs the hub when it is not there
// yet, and returns the launcher path. A launcher whose program folder is
// missing is repaired in place rather than left as an "incomplete" Hub. Every
// failure comes back as an *oldBitsInstallError, so the failure card and its
// report give OldBits install advice instead of the generic emulator fix
// (JH-2RTNEY). Main thread: it downloads on the render thread, as a port's
// first start already does for PortMaster's files.
func oldBitsEnsureInstalled(config *Config) (string, error) {
	p, err := oldBitsInstall(config)
	if err != nil {
		return "", &oldBitsInstallError{err: err}
	}
	return p, nil
}

// oldBitsInstall is oldBitsEnsureInstalled's work: the hub already on the card
// is returned as it is; otherwise the hub is fetched, unpacked and copied. A
// Hub that fails preflight (its program folder or bundled SDL library is
// missing) is repaired in place: the launcher's own message says to open the
// Hub again to reinstall it.
func oldBitsInstall(config *Config) (string, error) {
	script := oldBitsPortScript()
	if script != "" && oldBitsHubProgramDir(script) != "" && oldBitsPreflight(script) == nil {
		return script, nil
	}
	src, err := oldBitsHubSource(config)
	if err != nil {
		return "", err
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
	if script != "" {
		// The player's row already points at this launcher (only its program
		// folder is missing), so put the program there: the same press works.
		root = filepath.Dir(script)
	}
	if root == "" {
		root = oldBitsInstallRoot()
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

// oldBitsHubProgramDir finds the hub's program folder: the archive puts it in
// "oldbits-hub" next to "OldBits Hub.sh", and the launcher also accepts a copy
// one or two folders deeper (a zip extracted into its own folder). The two can
// also live in different ports folders: CrossMix on TrimUI keeps the menu in
// <card>/Roms/PORTS and the program in <card>/Data/ports, and the launcher
// itself looks there. Missing that layout made JukaHub call a working Hub
// "incomplete".
func oldBitsHubProgramDir(script string) string {
	if script == "" {
		return ""
	}
	dir := filepath.Dir(script)
	candidates := []string{filepath.Join(dir, "oldbits-hub")}
	for _, pattern := range []string{"*/oldbits-hub", "*/*/oldbits-hub"} {
		if deeper, err := filepath.Glob(filepath.Join(dir, pattern)); err == nil {
			candidates = append(candidates, deeper...)
		}
	}
	// The launcher's split layouts: CrossMix/TrimUI keeps the menu in
	// <card>/Roms/PORTS and the program in <card>/Data/ports. Only those
	// pairings are borrowed, so a bare leftover script in another ports
	// folder is not made "complete" by a program folder that belongs to
	// another copy.
	candidates = append(candidates, oldBitsSplitProgramDirs(dir)...)
	for _, c := range candidates {
		if regularFile(filepath.Join(c, "lbhub")) {
			return c
		}
	}
	return ""
}

// oldBitsSplitProgramDirs are the program folders a menu script under
// <card>/Roms can use when its own folder has none: the TrimUI/CrossMix
// layout's <card>/Data/ports.
func oldBitsSplitProgramDirs(scriptDir string) []string {
	dir := filepath.Clean(scriptDir)
	parent := filepath.Dir(dir)
	if !strings.EqualFold(filepath.Base(parent), "Roms") {
		return nil
	}
	card := filepath.Dir(parent)
	return []string{
		filepath.Join(card, "Data", "ports", "oldbits-hub"),
		filepath.Join(card, "Data", "Ports", "oldbits-hub"),
	}
}

// oldBitsPreflight checks the parts of the hub that make a launch die in its
// first second: the program and its bundled SDL library. The launcher's own
// `./lbhub >> data/hub.log 2>&1` hides the reason from JukaHub's stdout capture,
// so a missing file must be said before the launch rather than after a card.
func oldBitsPreflight(script string) error {
	hub := oldBitsHubProgramDir(script)
	if hub == "" {
		return fmt.Errorf("OldBits Hub is incomplete: its oldbits-hub folder (with lbhub inside) is missing beside %s and in the card's ports folders. Open OldBits Hub again to reinstall it",
			filepath.Base(script))
	}
	if !regularFile(filepath.Join(hub, "lib", "libSDL2-2.0.so.0")) &&
		!regularFile("/usr/trimui/lib/libSDL2-2.0.so.0") &&
		!regularFile("/mnt/SDCARD/System/lib/libSDL2-2.0.so.0") {
		return fmt.Errorf("OldBits Hub is incomplete (%s is missing). Open OldBits Hub again to reinstall it",
			filepath.Join(hub, "lib", "libSDL2-2.0.so.0"))
	}
	return nil
}
