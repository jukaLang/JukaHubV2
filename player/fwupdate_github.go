package main

// fwupdate_github.go — the firmware update JukaHub fetches itself.
//
// TrimUI publishes every model's firmware as a GitHub release (devices.go's
// fwReleasePage names the same repos this file reads). Before this, the sheet
// asked the user to find that page, download the release, unpack it and put
// the .awimg at the root of a FAT32 card — four steps on a handheld with no
// file manager. Now the sheet offers the update itself:
//
//   - it knows which model it is running on (DetectDevice, the same evidence
//     Settings → About shows), so it reads only that model's repo;
//   - it downloads the release asset for that model with the app's own client
//     (emulatorUpdateTransport: the firmware's CA bundle, resumable transfer),
//     reports progress on the install bar, and unpacks the .awimg out of the
//     .zip or .7z in-process;
//   - it puts the image at the card's root under the name TrimUI's updater
//     looks for (fwExpectedName), then the sheet it came from reopens with the
//     steps — the bootloader still does the flash, started by the user's
//     buttons, and JukaHub never flashes anything.
//
// Every step is skippable: the sheet's other button closes it, and nothing is
// downloaded until the user presses Download.

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// fwReleaseTTL is how long a release lookup is trusted before it is asked
	// again in the background.
	fwReleaseTTL = 30 * time.Minute
	// fwReleaseLookupTimeout bounds the release lookup (metadata only).
	fwReleaseLookupTimeout = 25 * time.Second
	// fwDownloadTimeout bounds the transfer and the unpack of one image.
	fwDownloadTimeout = 60 * time.Minute
	// fwDownloadMaxBytes is the largest asset this will take. TrimUI's own
	// images are 110–280 MB; the recovery-card images beside them are ~2 GB
	// and are never chosen (fwAssetFor).
	fwDownloadMaxBytes = 1 << 30
	// fwUnpackedNameMaxRunes bounds the name shown to the user.
	fwUnpackedNameMaxRunes = 64
)

// fwGithubAPIBase is a variable so a test can point the lookup at a local
// server instead of GitHub.
var fwGithubAPIBase = "https://api.github.com/repos/"

// fwAsset is one file of a release, as the GitHub API describes it.
type fwAsset struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"browser_download_url"`
}

// fwRelease is the part of a GitHub release this feature needs.
type fwRelease struct {
	Tag     string    `json:"tag_name"`
	Name    string    `json:"name"`
	HTMLURL string    `json:"html_url"`
	Assets  []fwAsset `json:"assets"`
}

// fwReleaseRepo is the GitHub repository TrimUI publishes model d's firmware
// in ("owner/name"), "" when the model has none. It is the release page the
// sheet shows a code for, so the two can never disagree.
func fwReleaseRepo(d DeviceModel) string {
	page := fwReleasePage(d)
	const prefix = "https://github.com/"
	if page == "" || !strings.HasPrefix(page, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(page, prefix)
	if i := strings.Index(rest, "/releases"); i > 0 {
		return rest[:i]
	}
	return ""
}

// fwReleaseAPI is the lookup URL for model d, "" when it has no repo.
func fwReleaseAPI(d DeviceModel) string {
	repo := fwReleaseRepo(d)
	if repo == "" {
		return ""
	}
	return fwGithubAPIBase + repo + "/releases/latest"
}

// fwAssetKind is the archive kind of an asset THIS feature can unpack itself:
// "zip", "7z" or "" for anything else (a bare .awimg needs no unpack but is
// taken too, so a repo that ships the image directly still works).
func fwAssetKind(name string) string {
	switch lower := strings.ToLower(name); {
	case strings.HasSuffix(lower, ".zip"):
		return "zip"
	case strings.HasSuffix(lower, ".7z"):
		return "7z"
	case strings.HasSuffix(lower, ".awimg"):
		return "awimg"
	}
	return ""
}

// fwAssetFor picks the release asset for model d: the one whose name carries
// the model code, never a recovery-card image (those are ~2 GB and a different
// procedure). ok is false when the release has nothing for this model.
func fwAssetFor(rel fwRelease, d DeviceModel) (fwAsset, bool) {
	code := strings.ToLower(d.hardwareModelID())
	var best fwAsset
	bestScore := 0
	for _, a := range rel.Assets {
		lower := strings.ToLower(a.Name)
		if strings.Contains(lower, "recovery") {
			continue
		}
		if fwAssetKind(a.Name) == "" {
			continue
		}
		if a.Size > fwDownloadMaxBytes {
			continue
		}
		score := 0
		if code != "" && strings.Contains(lower, code) {
			score += 2
		}
		if strings.Contains(lower, "awimg") || strings.HasSuffix(lower, ".awimg") {
			score++
		}
		if score > bestScore {
			best, bestScore = a, score
		}
	}
	return best, bestScore > 0 && best.URL != ""
}

// fwVersionNumbers is the first dotted number run in s ("v1.1.1-20251128" →
// 1,1,1; "1.0.2" → 1,0,2), nil when s has none.
func fwVersionNumbers(s string) []int {
	run := fwVersionNumberRe.FindString(s)
	if run == "" {
		return nil
	}
	parts := strings.Split(run, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n := 0
		for _, r := range p {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
		}
		out = append(out, n)
	}
	return out
}

// fwVersionNewer reports whether release tag tag is newer than the installed
// version line. Both must name a version: a firmware that says nothing would
// otherwise make every release look like an update.
func fwVersionNewer(tag, installed string) bool {
	a, b := fwVersionNumbers(tag), fwVersionNumbers(installed)
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for i := 0; i < len(a) || i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// fwAwimgEntry picks the image inside an unpacked release: the expected name
// first, then any .awimg that is not a recovery image.
func fwAwimgEntry(names []string, d DeviceModel) (string, bool) {
	want := strings.ToLower(fwExpectedName(d))
	var fallback string
	for _, name := range names {
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".awimg") || strings.Contains(lower, "recovery") {
			continue
		}
		if want != "" && strings.EqualFold(path.Base(lower), want) {
			return name, true
		}
		if fallback == "" {
			fallback = name
		}
	}
	return fallback, fallback != ""
}

// ── the release lookup ───────────────────────────────────────────────────

// fwReleaseCache is the last lookup, refreshed in the background when stale so
// the sheet and the row never wait on GitHub.
var fwReleaseCache struct {
	mu      sync.Mutex
	at      time.Time
	model   DeviceModel
	release fwRelease
	ok      bool
	err     error
	busy    atomic.Bool
}

// fwCachedRelease returns the last lookup for model d and, when it is stale,
// starts a fresh one. checked is false until the first lookup for this model
// has answered.
func fwCachedRelease(d DeviceModel) (fwRelease, bool, bool) {
	fwReleaseCache.mu.Lock()
	rel, ok, model, at := fwReleaseCache.release, fwReleaseCache.ok, fwReleaseCache.model, fwReleaseCache.at
	fwReleaseCache.mu.Unlock()
	fresh := model == d && !at.IsZero() && time.Since(at) < fwReleaseTTL
	if !fresh && fwReleaseCache.busy.CompareAndSwap(false, true) {
		go func() {
			defer fwReleaseCache.busy.Store(false)
			ctx, cancel := context.WithTimeout(context.Background(), fwReleaseLookupTimeout)
			defer cancel()
			r, err := fwFetchRelease(ctx, newEmulatorUpdateClient(), d)
			fwReleaseCache.mu.Lock()
			fwReleaseCache.at, fwReleaseCache.model, fwReleaseCache.err = time.Now(), d, err
			if err == nil {
				fwReleaseCache.release, fwReleaseCache.ok = r, true
			}
			fwReleaseCache.mu.Unlock()
		}()
	}
	if model != d {
		return fwRelease{}, false, false
	}
	return rel, ok, !at.IsZero()
}

// fwStoreRelease keeps a lookup for a test's or a caller's use.
func fwStoreRelease(d DeviceModel, rel fwRelease, ok bool) {
	fwReleaseCache.mu.Lock()
	fwReleaseCache.at, fwReleaseCache.model, fwReleaseCache.release, fwReleaseCache.ok = time.Now(), d, rel, ok
	fwReleaseCache.mu.Unlock()
}

// fwFetchRelease asks GitHub for the newest release of model d's repo.
func fwFetchRelease(ctx context.Context, client *http.Client, d DeviceModel) (fwRelease, error) {
	var rel fwRelease
	raw := fwReleaseAPI(d)
	if raw == "" {
		return rel, errors.New("no firmware repository for this model")
	}
	// The same URL policy every download in the app goes through; the
	// variable is the one redirect checks use, so a test can stand a local
	// server in for GitHub without weakening the allowlist.
	if err := emulatorUpdateValidateURL(raw); err != nil {
		return rel, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return rel, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "JukaHub")
	resp, err := client.Do(req)
	if err != nil {
		return rel, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return rel, errors.New("TrimUI has no release for this model in its repository")
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return rel, errors.New("GitHub is limiting lookups right now — try again in a little while")
	case resp.StatusCode != http.StatusOK:
		return rel, fmt.Errorf("GitHub answered HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return rel, err
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return rel, fmt.Errorf("GitHub's answer was not a release: %w", err)
	}
	if len(rel.Assets) == 0 {
		return rel, errors.New("this release has no files attached")
	}
	return rel, nil
}

// ── unpacking ────────────────────────────────────────────────────────────

// fwWriteImage copies src into dest (created fresh) and reports its progress.
func fwWriteImage(dest string, src io.Reader, size int64, report func(got, total int64)) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	w := &progressWriter{w: out, total: size, report: report}
	if _, err := io.Copy(w, src); err != nil {
		out.Close()
		_ = os.Remove(dest)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = os.Remove(dest)
		return err
	}
	return nil
}

// fwExtractAwimg unpacks the image of an archive into dest, in process: a .zip
// through archive/zip, a .7z through the sevenzip reader the Files page uses.
// A bare .awimg archive is copied as it is.
func fwExtractAwimg(ctx context.Context, archive, dest string, d DeviceModel, report func(got, total int64)) (int64, error) {
	switch fwAssetKind(archive) {
	case "awimg":
		f, err := os.Open(archive)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return 0, err
		}
		return info.Size(), fwWriteImage(dest, f, info.Size(), report)
	case "zip":
		return fwExtractAwimgZip(ctx, archive, dest, d, report)
	case "7z":
		return fwExtractAwimg7z(ctx, archive, dest, d, report)
	}
	return 0, fmt.Errorf("%s is not an archive this app can unpack", filepath.Base(archive))
}

// fwExtractAwimgZip streams the image out of a .zip. Only the entries' names
// are read first, so a 250 MB release does not have to be unpacked whole.
func fwExtractAwimgZip(ctx context.Context, archive, dest string, d DeviceModel, report func(got, total int64)) (int64, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	names := make([]string, 0, len(zr.File))
	byName := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		names = append(names, f.Name)
		byName[f.Name] = f
	}
	entry, ok := fwAwimgEntry(names, d)
	if !ok {
		return 0, errors.New("the archive holds no .awimg image")
	}
	f := byName[entry]
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	size := int64(f.UncompressedSize64)
	if err := fwWriteImage(dest, &archiveReader{ctx: ctx, r: rc}, size, report); err != nil {
		return 0, err
	}
	return size, nil
}

// fwExtractAwimg7z streams the image out of a .7z with the in-process reader.
// A solid folder decodes in order, so the bytes before the image (if any) are
// read and dropped, exactly as the Files page's unpacker does.
func fwExtractAwimg7z(ctx context.Context, archive, dest string, d DeviceModel, report func(got, total int64)) (int64, error) {
	f, err := os.Open(archive)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	arc, err := sevenZipOpen(f, info.Size())
	if err != nil {
		return 0, err
	}
	names := make([]string, 0, len(arc.Entries))
	byName := make(map[string]sevenZipEntry, len(arc.Entries))
	for _, e := range arc.Entries {
		if e.Dir {
			continue
		}
		names = append(names, e.Name)
		byName[e.Name] = e
	}
	entry, ok := fwAwimgEntry(names, d)
	if !ok {
		return 0, errors.New("the archive holds no .awimg image")
	}
	want := byName[entry]
	if want.folder < 0 {
		return 0, errors.New("the image is empty in the archive")
	}
	// The folder's other entries before the image are decoded and dropped.
	var list []sevenZipEntry
	var end uint64
	for _, e := range arc.Entries {
		if e.folder != want.folder {
			continue
		}
		list = append(list, e)
		end = max(end, e.offset+e.Size)
	}
	rd, err := arc.streams.folderReader(f, info.Size(), want.folder, end)
	if err != nil {
		return 0, err
	}
	var pos uint64
	buf := make([]byte, feExtractBufSize)
	for _, e := range list {
		if e.offset < pos {
			return 0, errors.New("the archive's entries overlap")
		}
		if e.offset > pos {
			if err := fe7zDiscard(ctx, rd, e.offset-pos, buf); err != nil {
				return 0, err
			}
			pos = e.offset
		}
		body := io.LimitReader(rd, int64(e.Size))
		if e.Name != want.Name {
			if err := fe7zDiscard(ctx, body, e.Size, buf); err != nil {
				return 0, err
			}
			pos += e.Size
			continue
		}
		h := crc32.NewIEEE()
		got, err := fwCopy(ctx, dest, io.TeeReader(body, h), int64(e.Size), report)
		if err != nil {
			return got, err
		}
		if e.HasCRC && h.Sum32() != e.CRC {
			_ = os.Remove(dest)
			return got, errors.New("the image does not match its CRC-32")
		}
		return got, nil
	}
	return 0, errors.New("the archive holds no .awimg image")
}

// fwCopy writes src into dest, honouring ctx, and returns what it wrote.
func fwCopy(ctx context.Context, dest string, src io.Reader, size int64, report func(got, total int64)) (int64, error) {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	w := &progressWriter{w: out, total: size, report: report}
	n, err := io.Copy(w, &archiveReader{ctx: ctx, r: src})
	if err != nil {
		out.Close()
		_ = os.Remove(dest)
		return n, err
	}
	if err := out.Sync(); err != nil {
		_ = os.Remove(dest)
		return n, err
	}
	return n, nil
}

// ── the download ─────────────────────────────────────────────────────────

// fwFirmwareBusy is true while a firmware download runs, so a second press
// does not start another.
var fwFirmwareBusy atomic.Bool

// fwOfferDownload tells the sheet whether it can offer the update, and what to
// say on the button. Pure: the caller passes the cached lookup.
func fwOfferDownload(d DeviceModel, rel fwRelease, ok, checked bool, installed string) (label, note string, offered bool) {
	if !checked || !ok {
		return "", "", false
	}
	if len(rel.Assets) == 0 {
		return "", "", false
	}
	asset, found := fwAssetFor(rel, d)
	if !found {
		return "", "", false
	}
	version := rel.Tag
	if version == "" {
		version = rel.Name
	}
	label = "Download the update"
	if version != "" {
		label = "Download " + version
	}
	note = "TrimUI's newest for the " + deviceDisplayName(d) + " is " + setOr(version, "a newer release") +
		" (" + formatSize(asset.Size) + "). JukaHub downloads it, unpacks the .awimg and puts it on the card's root."
	if installed != "" && !fwVersionNewer(rel.Tag, installed) {
		note = "Installed " + fwShortVersion(installed) + "; TrimUI's newest is " + setOr(version, "a release") +
			". You can still download it (" + formatSize(asset.Size) + ")."
	}
	if !IsOnline() {
		return "Download needs Wi-Fi", "Connect to Wi-Fi to download the update, or copy it from a computer.", false
	}
	return label, note, true
}

// fwInstalled is what a finished download left on the card.
//
// It names the file TrimUI's updater will read, not a temporary copy: Name is
// always the model's fwExpectedName and Path is that file at the card's root.
// The archive and the unpacked working copy are gone by the time it is
// returned, the transfer's .part beside the archive included.
type fwInstalled struct {
	Release fwRelease
	Asset   fwAsset
	// Name is the file at the card's root ("trimui_tg5040.awimg").
	Name string
	// Path is that file's full path.
	Path string
	// Size is the image's size in bytes.
	Size int64
}

// fwInstallUpdate is the whole download-to-card path: the model's newest
// release, its updater image, the resumable transfer into the app's own folder
// on the card, the .awimg unpacked out of the archive, and the move to the
// card's root under the name the updater reads.
//
// fwDownloadStart is only its report and its toasts; a test drives this with a
// local server and a temp directory standing in for the card. Nothing at the
// root carries the updater's name until the unpack has finished: the transfer
// and the unpack both live in <card>/.jukahub/firmware, and the image reaches
// the root by a rename, so an interrupted run cannot leave half an image where
// the updater would read it.
func fwInstallUpdate(ctx context.Context, client *http.Client, d DeviceModel, root string,
	report func(phase, detail string), progress func(got, total int64)) (fwInstalled, error) {
	var out fwInstalled
	if client == nil {
		client = newEmulatorUpdateClient()
	}
	if root == "" {
		return out, errors.New("no card was found")
	}
	name := fwExpectedName(d)
	if name == "" {
		return out, errors.New("this handheld's model has no update file name")
	}
	say := func(phase, detail string) {
		if report != nil {
			report(phase, detail)
		}
	}
	say(installPhaseResolving, "")
	rel, err := fwFetchRelease(ctx, client, d)
	if err != nil {
		return out, err
	}
	asset, ok := fwAssetFor(rel, d)
	if !ok {
		return out, errors.New("this release has no update file for the " + deviceDisplayName(d))
	}
	out.Release, out.Asset = rel, asset
	dir := filepath.Join(root, ".jukahub", "firmware")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return out, err
	}
	archive := filepath.Join(dir, filepath.Base(asset.URL))
	say(installPhaseDownload, asset.Name)
	if err := downloadToFileProgress(ctx, client, asset.URL, archive, "", fwDownloadMaxBytes, progress); err != nil {
		return out, fmt.Errorf("the download did not finish: %w", err)
	}
	say(installPhaseExtract, filepath.Base(archive))
	unpacked := filepath.Join(dir, name+".unpacking")
	size, err := fwExtractAwimg(ctx, archive, unpacked, d, nil)
	if err != nil {
		_ = os.Remove(unpacked)
		// The transfer finished, so the archive is whole and wrong: a card
		// that cannot give up the image will not do it on a second press
		// either, and leaving a quarter of a gigabyte of it behind just fills
		// the card. The next press downloads it again from scratch.
		_ = os.Remove(archive)
		return out, err
	}
	say(installPhaseVerify, name)
	dest := filepath.Join(root, name)
	if err := fwPlaceImage(unpacked, dest); err != nil {
		_ = os.Remove(unpacked)
		return out, err
	}
	// The archive is large and the card is small; the image is the useful
	// thing. A failure to remove it is not a failure of the update.
	_ = os.Remove(archive)
	out.Name, out.Path, out.Size = name, dest, size
	return out, nil
}

// fwDownloadStart downloads model d's release asset, unpacks its image onto the
// card's root and reopens the sheet with the steps. Main thread.
func fwDownloadStart(c *Config, d DeviceModel) {
	if fwFirmwareBusy.Load() || installBarActive() || !tryBeginPatchOp() {
		ShowToast("Another download is running — try again when it finishes", ToastKindInfo)
		return
	}
	root := bkupCardRoot()
	if root == "" {
		ShowToast("No card found: the update file has to go on the card's root", ToastKindWarning)
		return
	}
	if fwExpectedName(d) == "" {
		ShowToast("This handheld's model has no update file name — open the sheet for the manual steps", ToastKindWarning)
		return
	}
	fwFirmwareBusy.Store(true)
	gen, barCtx := installBarBeginRunLabelled("firmware", "Downloading firmware")
	ShowToast("Downloading the firmware update", ToastKindInfo)
	go func() {
		ctx, cancel := context.WithTimeout(barCtx, fwDownloadTimeout)
		defer cancel()
		installed := fwStockVersion()
		out, err := fwInstallUpdate(ctx, newEmulatorUpdateClient(), d, root,
			func(phase, detail string) {
				installBarUpdateRun(gen, phase, 0, 0)
				if detail != "" && installBarGeneration() == gen {
					installBarDetail(detail)
				}
			},
			func(got, total int64) { installBarUpdateRun(gen, installPhaseDownload, got, total) })
		if err == nil {
			fwStoreRelease(d, out.Release, true)
		}
		placed := out.Name
		cancelled := barCtx.Err() != nil
		endPatchOp()
		if err != nil {
			if cancelled {
				installBarAbortRun(gen)
			} else {
				installBarFailRun(gen, firstLine(emuFriendlyError(err)))
			}
			logWarn("fwupdate", "firmware download: %v", err)
			message := "The firmware download did not finish: " + emuFriendlyError(err)
			if installed != "" {
				message += " (you can still download it from TrimUI yourself — open Stock firmware)"
			}
			tbxPost(func() {
				fwFirmwareBusy.Store(false)
				if !cancelled {
					ShowToast(message, ToastKindError)
				}
			})
			return
		}
		logInfo("fwupdate", "firmware %s downloaded and unpacked as %s (%s)", out.Release.Tag, placed, formatSize(out.Size))
		installBarDoneRun(gen)
		tbxPost(func() {
			fwFirmwareBusy.Store(false)
			ShowToast("Update file ready: "+placed+" — the sheet has the steps", ToastKindSuccess)
			// The sheet reopens on a fresh look at the card, so it shows the
			// file as ready and the flash steps under it.
			fwUpdateOpen(c)
		})
	}()
}

// fwPlaceImage moves a freshly unpacked image to the card's root under the
// name the updater looks for. A failure is a real error: a card whose root
// cannot be written cannot take the update.
func fwPlaceImage(from, to string) error {
	if from == "" {
		return errors.New("the image was not unpacked")
	}
	if err := os.Rename(from, to); err == nil {
		return syncPath(filepath.Dir(to))
	}
	// A card mounted with different case or a filesystem that refuses the
	// move: copy instead, still atomically (a .part beside the destination).
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	part := to + ".part"
	if err := fwWriteImage(part, src, info.Size(), nil); err != nil {
		return err
	}
	if err := os.Rename(part, to); err != nil {
		_ = os.Remove(part)
		return err
	}
	return syncPath(filepath.Dir(to))
}

// syncPath flushes a directory so the file it just gained survives a power
// cut — the handheld is about to be powered off for the flash.
func syncPath(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return nil // not every filesystem lets a directory be opened
	}
	defer d.Close()
	_ = d.Sync()
	return nil
}
