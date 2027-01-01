package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// allowedToolRepos is the GitHub repos JukaHub downloads tool release assets
// from (latestReleaseAssets refuses every other repo).
//
// IMPORTANT: repo must be a trusted GitHub repo, chosen from a small curated list
// in this codebase. Arbitrary user-supplied repo names are not safe here because
// the GitHub API can be abused to probe repo/release metadata and because a future
// code path could be tempted to trust the returned download URL too much.
var allowedToolRepos = map[string]bool{
	"btbn/ffmpeg-builds": true,
	"yt-dlp/yt-dlp":      true,
	"jukalang/jukahubv2": true,
	// Toolbox entries (toolbox.go). Each one ships signed or unsigned release
	// archives that are downloaded without a hash from GitHub over TLS; the
	// trust boundary is this list, which is why it is short and code-reviewed.
	"jqlang/jq":          true,
	"rclone/rclone":      true,
	"burntsushi/ripgrep": true,
	"sharkdp/fd":         true,
	"jgm/pandoc":         true,
	"filosottile/age":    true,
	"mikefarah/yq":       true,
	"junegunn/fzf":       true,
	"sharkdp/bat":        true,
	"ajeetdsouza/zoxide": true,
	// File transfer and backups for the card (toolbox.go): a code or a QR
	// moves a file to or from a PC or phone, and kopia snapshots the saves
	// that cannot be downloaded again.
	"schollz/croc":         true,
	"claudiodangelis/qrcp": true,
	"kopia/kopia":          true,
	// Network scanners (Toolbox → naabu, httpx, dnsx) and the Audit toolkit's
	// Nuclei. Same trust rule as the rest, plus the release's own checksum list
	// when it publishes one (toolboxVerifyDownload). Their runs also sit behind
	// the one-time authorized-use acknowledgement (tbxScanConsent).
	"projectdiscovery/naabu":  true,
	"projectdiscovery/httpx":  true,
	"projectdiscovery/dnsx":   true,
	"projectdiscovery/nuclei": true,
	// The Audit toolkit's OSV-Scanner and Gitleaks (secaudit.go): one static
	// program each, checked against the release's SHA-256 list.
	"google/osv-scanner": true,
	"gitleaks/gitleaks":  true,
	// The built-in Syncthing for save files (syncthing.go). Installed only
	// when the release's sha256sum.txt.asc lists the archive's hash.
	"syncthing/syncthing": true,
	// The Cloudflare quick tunnel behind Screen Share's public link when the
	// device has no Tailscale (cast_tunnel.go): one static program, fetched
	// only when a public link is first asked for.
	"cloudflare/cloudflared": true,
	// The WPE browser on the TrimUI handhelds (wpebrowser.go): a whole
	// self-contained WebKit app from its own project, installed into
	// Apps/WPE only after the person picks it and confirms the download.
	// Its release asset carries GitHub's own SHA-256 digest, which the
	// install checks before anything is unpacked.
	"matweew/wpe-tsp": true,
}

// resolveToolAsset returns the first asset of a trusted repo's latest release
// whose name matches one of the wanted names (case-insensitive), size included.
// The wanted names are a preference order (the GPL ffmpeg build before the LGPL
// one), so they are tried in turn rather than in the order the API lists the
// release's files. Cancelling ctx closes the request.
func resolveToolAsset(ctx context.Context, repo, apiToken string, wants ...string) (releaseAsset, error) {
	if len(wants) == 0 {
		return releaseAsset{}, fmt.Errorf("resolveToolAsset called without any wanted asset names")
	}
	assets, err := latestReleaseAssets(ctx, repo, apiToken)
	if err != nil {
		return releaseAsset{}, err
	}
	if a, ok := pickReleaseAsset(assets, wants); ok {
		return a, nil
	}
	names := make([]string, 0, len(wants))
	for _, w := range wants {
		names = append(names, fmt.Sprintf("%q", w))
	}
	return releaseAsset{}, fmt.Errorf("no matching asset found in %s latest release (wanted %s)", repo, strings.Join(names, ", "))
}

// pickReleaseAsset returns the asset named by the first entry of wants that
// the release has, comparing names case-insensitively.
func pickReleaseAsset(assets []releaseAsset, wants []string) (releaseAsset, bool) {
	for _, w := range wants {
		for _, a := range assets {
			if strings.EqualFold(a.Name, w) {
				return a, true
			}
		}
	}
	return releaseAsset{}, false
}

// releaseAsset is one file attached to a GitHub release.
type releaseAsset struct {
	Name string
	URL  string
	Size int64
	// Digest is the SHA-256 GitHub computed for the uploaded file, in the
	// release API's "sha256:<hex>" form. Empty when the API reported none.
	Digest string
}

// latestReleaseAssets lists a trusted repo's latest release assets. The repo
// must be in allowedToolRepos: this is the only place a download URL comes
// from, so the list is the trust boundary rather than a convenience.
func latestReleaseAssets(ctx context.Context, repo, apiToken string) ([]releaseAsset, error) {
	if !allowedToolRepos[strings.ToLower(repo)] {
		return nil, fmt.Errorf("tool repo %q is not in the approved download list", repo)
	}
	client := &http.Client{Timeout: 60 * time.Second, Transport: ytTransport()}
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	if apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+apiToken)
	}
	req.Header.Set("User-Agent", "JukaHub-Patch-Tool/1.0")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("github api rate limit exceeded (retry after %s)", resp.Header.Get("Retry-After"))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api %s: unexpected status %d", apiURL, resp.StatusCode)
	}

	var rel struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
			Digest             string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("github api %s: %w", apiURL, err)
	}
	if len(rel.Assets) == 0 {
		return nil, fmt.Errorf("no assets in %s latest release", repo)
	}
	out := make([]releaseAsset, 0, len(rel.Assets))
	for _, a := range rel.Assets {
		out = append(out, releaseAsset{Name: a.Name, URL: a.BrowserDownloadURL, Size: a.Size, Digest: a.Digest})
	}
	return out, nil
}

// pickToolAsset returns the first asset that matches one of the token groups,
// trying the groups in order. Checksum, signature and text side-cars are never
// picked: their names contain the archive name, so a token match alone would
// hand the downloader a `.sha256` file.
func pickToolAsset(assets []releaseAsset, wanted [][]string) (releaseAsset, bool) {
	for _, tokens := range wanted {
		if len(tokens) == 0 {
			continue
		}
		for _, a := range assets {
			if isToolAssetSidecar(a.Name) {
				continue
			}
			if assetNameMatches(a.Name, tokens) {
				return a, true
			}
		}
	}
	return releaseAsset{}, false
}

// isToolAssetSidecar reports whether an asset name is a checksum, signature or
// release-notes file rather than a runnable archive or binary.
func isToolAssetSidecar(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, suffix := range []string{".sha256", ".sha512", ".sha1", ".md5", ".sig", ".asc", ".txt", ".json", ".pem"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

// assetNameMatches reports whether every token appears in the asset name,
// case-insensitively. Tokens are the stable parts of an upstream file name
// (platform, architecture, archive extension), never a version.
func assetNameMatches(name string, tokens []string) bool {
	lower := strings.ToLower(name)
	for _, t := range tokens {
		if t == "" || !strings.Contains(lower, strings.ToLower(t)) {
			return false
		}
	}
	return true
}

// downloadFileWithProgressCtx downloads url to dest and reports progress in
// bytes (done, total) while streaming. total is <= 0 when the server did not
// send a Content-Length. The request timeout is generous because helper-tool
// bundles (ffmpeg) are large; the size cap still applies. A cancelled ctx
// stops the download at the next read instead of running to completion behind
// a screen the user has already dismissed.
func downloadFileWithProgressCtx(ctx context.Context, url, dest string, progress func(done, total int64)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	const maxDownload = int64(512 << 20)
	part := dest + ".part"
	// A helper install on handheld Wi-Fi often drops mid-file. Keep the bytes
	// already fetched in a .part beside the destination and ask for the rest
	// with a Range, the way the patch downloader has always done.
	var offset int64
	if info, err := os.Stat(part); err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= maxDownload {
		offset = info.Size()
	} else if info != nil {
		_ = os.Remove(part)
	}

	// ytTransport is the default transport unless the firmware has no
	// certificate store, when it trusts the bundle JukaHub can find
	// (bugrepCAPaths: cacert.pem next to the app first). The install card's
	// "put cacert.pem next to JukaHub" advice is only true because of it.
	client := &http.Client{Timeout: 15 * time.Minute, Transport: ytTransport()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	appending := resp.StatusCode == http.StatusPartialContent && offset > 0
	if resp.StatusCode != http.StatusOK && !appending {
		return fmt.Errorf("download %s: unexpected status %d", url, resp.StatusCode)
	}
	total := resp.ContentLength
	if appending {
		total += offset
	}
	if total > maxDownload {
		return fmt.Errorf("download %s: declared size %d exceeds %d bytes", url, total, maxDownload)
	}
	rate := io.LimitReader(resp.Body, maxDownload-offset+1)
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if appending {
		if err := out.Truncate(offset); err != nil {
			out.Close()
			return err
		}
		if _, err := out.Seek(offset, io.SeekStart); err != nil {
			out.Close()
			return err
		}
	} else if err := out.Truncate(0); err != nil {
		out.Close()
		return err
	}
	// A dropped connection keeps the bytes for the next attempt, fresh start
	// or resume alike. Validation failures clear them below.
	keepPart := true
	defer func() {
		out.Close()
		if !keepPart {
			_ = os.Remove(part)
		}
	}()
	rw := &ioWriteCloserNW{w: out}
	// Report the whole file, including bytes a previous attempt already kept.
	n, err := io.Copy(rw, &progressReader{r: rate, total: total, fn: progress, done: offset})
	if err != nil {
		return fmt.Errorf("download %s: write failed: %w", url, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("download %s: close failed: %w", url, err)
	}
	if offset+n > maxDownload {
		keepPart = false
		return fmt.Errorf("download %s exceeds %d bytes", url, maxDownload)
	}
	if offset+n < 4096 {
		keepPart = false
		return fmt.Errorf("download %s is suspiciously small (%d bytes)", url, offset+n)
	}
	if err := os.Rename(part, dest); err != nil {
		keepPart = true
		return err
	}
	keepPart = false
	if progress != nil {
		progress(offset+n, offset+n)
	}
	return nil
}

// progressReader forwards reads to a progress callback. The callback is
// throttled by the caller's state (installBarProgress rate-limits itself), so
// this stays a thin pass-through.
type progressReader struct {
	r     io.Reader
	total int64
	fn    func(done, total int64)
	done  int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	if p.fn != nil && n > 0 {
		p.fn(p.done, p.total)
	}
	return n, err
}

// ioWriteCloserNW is a thin wrapper so we can Close the underlying writer
// after io.Copy without changing io.Copy's error semantics.
type ioWriteCloserNW struct {
	w io.Writer
}

func (c *ioWriteCloserNW) Write(p []byte) (int, error) {
	return c.w.Write(p)
}

func (c *ioWriteCloserNW) Close() error {
	if wc, ok := c.w.(io.Closer); ok {
		return wc.Close()
	}
	return nil
}

// extractToolFiles pulls specific files out of a tool archive and places them
// at the top of destDir regardless of how deeply the archive nests them
// (BtbN ffmpeg zips ship bin/ffmpeg.exe inside a versioned folder). Only the
// requested base names are written, so archive traversal is impossible by
// construction. Returns the base names actually extracted.
//
// Everything is unpacked into a staging directory *inside destDir*, never the
// system temp dir: on TrimUI /tmp is a small tmpfs while an ffmpeg archive
// expands to several hundred megabytes. Keeping the stage on the same
// filesystem also lets each finished binary be renamed into place instead of
// being written over, which avoids ETXTBSY when a copy is already running.
func extractToolFiles(archivePath, destDir string, names []string) ([]string, error) {
	return extractToolFilesCtx(context.Background(), archivePath, destDir, names, nil)
}

// extractToolFilesCtx is extractToolFiles that stops when ctx is cancelled and
// reports how far it has read through the archive (bytes, archive size) to
// progress, which may be nil.
//
// Tar archives (plain, .tar.gz, .tar.xz) are decoded in-process. The handheld
// ffmpeg builds are .tar.xz, and the TrimUI firmware cannot unpack those with
// its own tools: its busybox has no xz, and a tar that can still writes the
// whole ~400 MB bundle to the card and, running as root, trips over chown on
// the card's exFAT. That was "Could not install ffplay" on every attempt and
// every retry. Unsupported or damaged archives are refused rather than sent
// to an external extractor that cannot enforce the regular-file-only policy.
func extractToolFilesCtx(ctx context.Context, archivePath, destDir string, names []string, progress func(done, total int64)) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, fmt.Errorf("create tools directory %s: %w", destDir, err)
	}
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[strings.ToLower(n)] = true
	}
	stage, err := os.MkdirTemp(destDir, ".tool-stage-*")
	if err != nil {
		return nil, fmt.Errorf("create staging dir in %s: %w", destDir, err)
	}
	defer os.RemoveAll(stage)

	// Base name -> path inside the staging dir.
	var staged map[string]string
	_, isTar := toolTarCompression(archivePath)
	switch {
	case strings.HasSuffix(strings.ToLower(archivePath), ".zip"):
		staged, err = extractZipMembers(ctx, archivePath, stage, want)
	case isTar:
		staged, err = extractTarMembers(ctx, archivePath, stage, want, progress)
	default:
		return nil, fmt.Errorf("%w (unsupported tool archive %s)", errBadToolArchive, filepath.Base(archivePath))
	}
	if err != nil {
		return nil, err
	}

	// Move the staged binaries into place. A destination that already has
	// content is left untouched: it may be a newer copy, or the executable a
	// running player was started from (rewriting it would fail with ETXTBSY).
	found := make([]string, 0, len(names))
	for _, name := range names {
		base := strings.ToLower(name)
		src, ok := staged[base]
		if !ok {
			continue
		}
		dst, err := safeJoinFile(destDir, base)
		if err != nil {
			return found, err
		}
		found = append(found, base)
		if info, err := os.Lstat(dst); err == nil {
			if !info.Mode().IsRegular() {
				return found, fmt.Errorf("refusing non-regular tool destination %s", base)
			}
			if info.Size() > 0 {
				continue
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return found, err
		}
		if err := os.Chmod(src, PermExec); err != nil {
			logWarn("tools", "warn: cannot chmod staged %s: %v", base, err)
		}
		if err := os.Rename(src, dst); err != nil {
			// Different filesystem (should not happen: both live in destDir's
			// tree) or a stale directory entry. Fall back to a streamed copy.
			if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
				return found, err
			}
			root, err := os.OpenRoot(destDir)
			if err != nil {
				return found, err
			}
			in, err := os.Open(src)
			if err != nil {
				root.Close()
				return found, err
			}
			out, err := root.OpenFile(base, os.O_CREATE|os.O_EXCL|os.O_WRONLY, PermExec)
			if err != nil {
				in.Close()
				root.Close()
				return found, err
			}
			_, copyErr := io.Copy(out, in)
			in.Close()
			closeErr := out.Close()
			root.Close()
			if copyErr != nil {
				return found, copyErr
			}
			if closeErr != nil {
				return found, closeErr
			}
			_ = os.Remove(src)
		}
	}
	return found, nil
}

// copyFileStream copies src to dst with a fixed buffer, creating dst with perm.
func copyFileStream(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// errBadToolArchive marks an archive that could not be read back: truncated,
// corrupt, or in a format the decoders do not handle. Such a download is
// deleted so the next attempt fetches a fresh copy. A write failure (a full or
// read-only card) or too little free memory for the decoder is returned
// untagged instead, because downloading the same bytes again would not help.
var errBadToolArchive = errors.New("archive is damaged")

// maxToolEntryBytes caps a single unpacked tool. BtbN's static ffmpeg is in the
// low hundreds of megabytes; nothing JukaHub installs comes near this.
const maxToolEntryBytes = int64(1 << 30)

// toolTarCompression reports whether an archive name is a tar archive the
// built-in reader handles, and the compression around it: "xz", "gz", or ""
// for a plain tar.
func toolTarCompression(name string) (string, bool) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".tar.xz"), strings.HasSuffix(lower, ".txz"):
		return "xz", true
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return "gz", true
	case strings.HasSuffix(lower, ".tar"):
		return "", true
	}
	return "", false
}

// archiveReader is what the unpackers read an archive through. It stops
// between reads once ctx is cancelled, and tags decode failures with
// errBadToolArchive so a damaged download can be told apart from a full card.
type archiveReader struct {
	ctx context.Context
	r   io.Reader
}

func (a *archiveReader) Read(p []byte) (int, error) {
	if err := a.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := a.r.Read(p)
	if err == nil || err == io.EOF || errors.Is(err, errBadToolArchive) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return n, err
	}
	return n, fmt.Errorf("%w (%v)", errBadToolArchive, err)
}

// toolXzDictMax is the largest LZMA2 dictionary a tool archive may ask for.
// Archives packed the usual way stay within feXzMaxDict (xz -9 uses 64 MiB),
// but FFmpeg-Builds has packed its bundles with a far larger one since late
// November 2026 (192 MiB in its issue #707, 256 MiB by a downstream report),
// so that the three near-identical static binaries are stored about once
// (52 MB instead of 126 MB), and a wider window may follow. Past this one an
// archive is refused before any memory is looked for.
const toolXzDictMax = int64(1 << 30)

// toolXzDictSlackMB is the headroom an unpack keeps besides its dictionary:
// the tar and copy buffers, and room for the rest of JukaHub, so a 1 GB
// handheld stays out of direct reclaim while the dictionary fills.
const toolXzDictSlackMB = 48

// toolXzDictLimit is the dictionary limit to unpack the .xz in r (size bytes
// long) with: feXzMaxDict, or the largest dictionary its blocks declare when
// that is more, once memory for it has been found (memFreeEnsure). name is
// for the log. The vendored decoder's own default refuses anything over
// 128 MiB, which made every FFmpeg bundle since late November 2026 a
// "damaged" download: deleted, then fetched again by the next request.
func toolXzDictLimit(ctx context.Context, r io.ReaderAt, size int64, name string) (int64, error) {
	limit := feXzMaxDict
	// feXzDictTooBig reports the first block over the limit it is given;
	// asking again from there ends at the largest. A dictionary size is one
	// of 41 codes, so that takes as many header walks at most.
	for range 41 {
		dict, big := feXzDictTooBig(r, size, limit)
		if !big {
			break
		}
		limit = dict
	}
	if limit <= feXzMaxDict {
		return feXzMaxDict, nil
	}
	if limit > toolXzDictMax {
		return 0, feXzUnsupportedErr{what: fmt.Sprintf("its xz compression needs %s of memory, more than the %s JukaHub allows", humanBytes(limit), humanBytes(toolXzDictMax))}
	}
	needMB := uint64(limit>>20) + toolXzDictSlackMB
	if !memFreeEnsure(ctx, needMB, memFreeAuto, "unpacking "+name) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		// Not a damaged archive: the download is kept, and the next attempt
		// unpacks it without fetching it again.
		return 0, &toolInstallError{reason: fmt.Sprintf("Not enough free memory to unpack (%d MB needed) — close other apps, then retry", needMB)}
	}
	return limit, nil
}

// toolUnpackLiftMemoryLimit raises the collector's soft memory limit by extra
// bytes for one unpack and returns what puts it back. A handheld's limit is
// 384 MiB (perf.go gcSettingsFor), and a 192 or 256 MiB dictionary — one
// live, pointer-free buffer — would otherwise hold the heap near it and keep
// the collector running back to back for the whole unpack. The old limit returns
// only if nothing else changed it meanwhile (a port launch sets its own,
// prelaunch.go).
func toolUnpackLiftMemoryLimit(extra int64) func() {
	cur := debug.SetMemoryLimit(-1)
	if extra <= 0 || cur <= 0 || cur > math.MaxInt64-extra {
		return func() {}
	}
	raised := cur + extra
	debug.SetMemoryLimit(raised)
	return func() {
		if debug.SetMemoryLimit(-1) == raised {
			debug.SetMemoryLimit(cur)
		}
	}
}

// extractTarMembers streams a tar archive once and writes only the wanted
// regular files into stage, matched by lower-cased base name, so an ffmpeg
// bundle costs the card the binaries it was opened for rather than its whole
// tree, and no external tar, xz or busybox is involved. The stream is still
// read to its end: the xz and gzip checksums are only verified there.
func extractTarMembers(ctx context.Context, archivePath, stage string, want map[string]bool, progress func(done, total int64)) (map[string]string, error) {
	stageRoot, err := os.OpenRoot(stage)
	if err != nil {
		return nil, err
	}
	defer stageRoot.Close()
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var total int64
	if info, err := f.Stat(); err == nil {
		total = info.Size()
	}
	compression, _ := toolTarCompression(archivePath)
	var xzDict int64
	if compression == "xz" {
		if xzDict, err = toolXzDictLimit(ctx, f, total, filepath.Base(archivePath)); err != nil {
			return nil, err
		}
		if xzDict > feXzMaxDict {
			restore := toolUnpackLiftMemoryLimit(xzDict)
			defer func() {
				restore()
				// The dictionary is garbage once extractTarStream has returned:
				// its pages go back to the system now, not whenever the
				// scavenger gets round to them on a 1 GB handheld.
				debug.FreeOSMemory()
			}()
		}
	}
	// Progress counts the compressed bytes consumed, the one figure known up
	// front. The buffer above it matters for speed: the xz decoder pulls its
	// input a byte at a time, and unbuffered every byte of a 128 MB download
	// would be a read system call.
	src := bufio.NewReaderSize(&progressReader{r: f, total: total, fn: progress}, 1<<20)
	return extractTarStream(ctx, src, compression, xzDict, stageRoot, stage, want)
}

// extractTarStream is extractTarMembers' reading half, apart so that nothing
// holds the xz dictionary once it returns: src is the archive, compression its
// toolTarCompression and xzDict the dictionary limit for an .xz.
func extractTarStream(ctx context.Context, src io.Reader, compression string, xzDict int64, stageRoot *os.Root, stage string, want map[string]bool) (map[string]string, error) {
	var stream io.Reader = src
	switch compression {
	case "xz":
		// The Files extraction's reader takes the container apart itself and
		// checks every block's dictionary against xzDict before it allocates
		// anything (files_extract_xz.go).
		stream = newFeXzReader(ctx, src, xzDict)
	case "gz":
		gr, err := gzip.NewReader(src)
		if err != nil {
			return nil, fmt.Errorf("%w (gzip: %v)", errBadToolArchive, err)
		}
		defer gr.Close()
		stream = gr
	}
	tr := tar.NewReader(&archiveReader{ctx: ctx, r: stream})
	staged := make(map[string]string, len(want))
	for len(staged) < len(want) {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if errors.Is(err, errBadToolArchive) {
				return nil, err
			}
			return nil, fmt.Errorf("%w (tar: %v)", errBadToolArchive, err)
		}
		// File contents only: links (hard links included, which carry no data)
		// and devices are never materialised.
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeGNUSparse {
			continue
		}
		if unsafeArchiveName(hdr.Name) {
			return nil, fmt.Errorf("%w (unsafe archive path %q)", errBadToolArchive, hdr.Name)
		}
		base, ok := toolArchiveWantedName(want, strings.ToLower(path.Base(hdr.Name)))
		if !ok {
			continue
		}
		if _, done := staged[base]; done {
			continue
		}
		dest, err := safeJoinFile(stage, base)
		if err != nil {
			return nil, err
		}
		// The containment check is repeated at the write path so the rule is
		// local: an entry named ../x or /etc/x can never be written outside the
		// staging folder, whatever a future change to the name helpers does.
		if filepath.Dir(dest) != filepath.Clean(stage) {
			return nil, fmt.Errorf("%w (%s escapes the staging folder)", errBadToolArchive, hdr.Name)
		}
		if err := writeArchiveEntry(ctx, tr, stageRoot, base, hdr.Size); err != nil {
			return nil, err
		}
		staged[base] = dest
	}
	// Drain the rest even when every wanted file came early. A single-block
	// .xz is only checked at its very end, and a corrupt download must not be
	// installed as a binary that crashes the first time a video plays.
	if _, err := io.Copy(io.Discard, &archiveReader{ctx: ctx, r: stream}); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	return staged, nil
}

// toolArchiveWantedName returns the installer's own spelling of a wanted
// member name (a key of want) when an archive member's base name matches it.
// Only that trusted key is used for the staged file and the path returned,
// so no byte of the name the archive spelled reaches the file system.
func toolArchiveWantedName(want map[string]bool, base string) (string, bool) {
	for name, wanted := range want {
		if wanted && name == base {
			return name, true
		}
	}
	return "", false
}

// extractZipMembers writes the wanted entries of a zip archive into stage.
func extractZipMembers(ctx context.Context, archivePath, stage string, want map[string]bool) (map[string]string, error) {
	stageRoot, err := os.OpenRoot(stage)
	if err != nil {
		return nil, err
	}
	defer stageRoot.Close()
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, fmt.Errorf("%w (open %s: %v)", errBadToolArchive, filepath.Base(archivePath), err)
	}
	defer zr.Close()
	staged := make(map[string]string, len(want))
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Do not mistake a symlink or other special member for a tool binary.
		if !f.Mode().IsRegular() {
			continue
		}
		if unsafeArchiveName(f.Name) {
			return nil, fmt.Errorf("%w (unsafe archive path %q)", errBadToolArchive, f.Name)
		}
		base, ok := toolArchiveWantedName(want, strings.ToLower(path.Base(filepath.ToSlash(f.Name))))
		if !ok {
			continue
		}
		if _, done := staged[base]; done {
			continue
		}
		dest, err := safeJoinFile(stage, base)
		if err != nil {
			return nil, err
		}
		// Same rule as the tar path: the write happens where the containment
		// is proven, not only where the path was built.
		if filepath.Dir(dest) != filepath.Clean(stage) {
			return nil, fmt.Errorf("%w (%s escapes the staging folder)", errBadToolArchive, f.Name)
		}
		if err := extractZipEntryTo(ctx, f, stageRoot, base); err != nil {
			return nil, err
		}
		staged[base] = dest
	}
	return staged, nil
}

// extractZipEntryTo writes a single zip entry to dest. The zip reader checks
// the entry's CRC when it reaches the end, so a corrupt download surfaces as
// errBadToolArchive rather than as a broken binary.
func extractZipEntryTo(ctx context.Context, f *zip.File, stageRoot *os.Root, base string) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w (%s: %v)", errBadToolArchive, f.Name, err)
	}
	defer rc.Close()
	return writeArchiveEntry(ctx, rc, stageRoot, base, declaredEntryBytes(f.UncompressedSize64))
}

// writeArchiveEntry copies one archive member below stageRoot and never leaves a
// partial file behind. size is the length the archive declares (0 if unknown);
// a member that ends early is a damaged archive.
func writeArchiveEntry(ctx context.Context, src io.Reader, stageRoot *os.Root, base string, size int64) error {
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `/\:`) || strings.ContainsRune(base, '\x00') {
		return fmt.Errorf("%w (invalid tool name %q)", errBadToolArchive, base)
	}
	if size > maxToolEntryBytes {
		return fmt.Errorf("%w (%s declares %d bytes)", errBadToolArchive, base, size)
	}
	out, err := stageRoot.OpenFile(base, os.O_CREATE|os.O_WRONLY|os.O_EXCL, PermExec)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, &archiveReader{ctx: ctx, r: io.LimitReader(src, maxToolEntryBytes+1)})
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		switch {
		case n > maxToolEntryBytes:
			err = fmt.Errorf("%w (%s is larger than %d bytes)", errBadToolArchive, base, maxToolEntryBytes)
		case n == 0:
			err = fmt.Errorf("%w (%s is empty)", errBadToolArchive, base)
		case size > 0 && n != size:
			err = fmt.Errorf("%w (%s ended after %d of %d bytes)", errBadToolArchive, base, n, size)
		}
	}
	if err != nil {
		_ = stageRoot.Remove(base)
		return err
	}
	return nil
}

// unsafeArchiveName rejects absolute paths, drive-relative paths and traversal.
func unsafeArchiveName(name string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return false
	}
	n = strings.ReplaceAll(n, `\`, "/")
	if strings.HasPrefix(n, "/") {
		return true
	}
	if len(n) >= 2 && n[1] == ':' {
		if c := n[0]; (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return true
		}
	}
	for _, part := range strings.Split(n, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// hashFile returns the SHA256 of path.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// clampInt32 clamps v into [min, max].
func clampInt32(v, min, max int32) int32 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// fileExists reports whether path exists.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// dirExists reports whether path exists and is a directory.
func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// fileSize returns the size of path in bytes, or -1 on error.
func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return info.Size()
}
