package main

// emulatorupdates.go — checking the emulators JukaHub is allowed to update.
//
// Two different things live here, because the hardware forces the distinction:
//
//   - libretro cores. The buildbot publishes one index and one zip per core for
//     each platform: aarch64 shared objects for the handheld, x86_64 DLLs for a
//     portable RetroArch on Windows (emuCoreIndexURL picks the channel). JukaHub
//     compares the CRC32 the index states with the CRC32 of the installed binary
//     and, when they differ, installs the newer build into the existing core
//     pool (data/performance/cores/<core>/<date>/). This pass only fills the
//     pool; runInstalledCoreUpdates is what makes a build active, and it keeps
//     the binary it replaces as a .bak (pruned to maxCoreBackups). The Emulators
//     page does that on a press, and startCoreAutoUpdate does it by itself once a
//     day on the handheld — see emulatorautoupdate.go.
//   - standalone emulators. Windows installs them for real, from their GitHub
//     releases (emuwininstall.go). The handheld used to look up PPSSPP, mGBA and
//     Flycast here and "stage" an aarch64 archive in data/emulator-updates/, but
//     none of the three publishes a build for this firmware — upstream PPSSPP
//     and mGBA release no aarch64 Linux build at all, and a desktop AppImage
//     could not start under the firmware's launchers anyway. The stage never
//     received a file, and the page's toast still read as though an emulator
//     had been updated, so the lookup is gone. Where a launcher runs the
//     libretro core (mgba, flycast, ppsspp) the core pass keeps it current; the
//     standalone PPSSPP the PSP launchers start is managed for real elsewhere:
//     JukaHub installs and updates its own build under the same Emulator
//     updates setting.
//
// The index is a plain listing, not a signed document: its CRC is a corruption
// check, not proof of authorship. An activation — on a press or automatic — is
// therefore always reversible: the replaced binary is kept beside the core and
// the Emulators page restores it in one press. And a build is checked before it
// is kept at all: one that cannot load on this firmware (a nightly built against
// a newer glibc than the handheld has — elfcompat.go) is refused before it
// reaches the pool, remembered by its checksum so the daily pass does not fetch
// it again, and the core that works stays.

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// retroArchCoreIndexURL is the ARM64 buildbot index RetroArch's own core
	// updater reads. There is no stable aarch64 tree, so this is the nightly
	// channel; a build can be newer and still be worse than what is installed,
	// which is why every activation keeps the build it replaced.
	retroArchCoreIndexURL = "https://buildbot.libretro.com/nightly/linux/aarch64/latest/.index-extended"
	retroArchCoreBaseURL  = "https://buildbot.libretro.com/nightly/linux/aarch64/latest/"
	// retroArchWinCoreIndexURL is the same listing for the x86_64 DLLs a
	// portable Windows RetroArch loads: RetroArch's own Windows core updater
	// reads this tree.
	retroArchWinCoreIndexURL = "https://buildbot.libretro.com/nightly/windows/x86_64/latest/.index-extended"
	retroArchWinCoreBaseURL  = "https://buildbot.libretro.com/nightly/windows/x86_64/latest/"
	// Archives and extracted cores are streamed to the card. These limits
	// bound a corrupt response or zip bomb without excluding published large
	// cores such as MAME (its ARM64 archive exceeds the old 96 MB limit).
	coreUpdateMaxDownload = 512 << 20
	coreUpdateMaxBinary   = 1 << 30
	standaloneMaxDownload = 256 << 20
)

// The URLs are variables so tests can point the checker at a local server. An
// empty index or base URL means "this platform's channel" (emuCoreIndexURL).
var (
	coreUpdateIndexURL = ""
	coreUpdateBaseURL  = ""
	standaloneAPIBase  = "https://api.github.com"
	// emulatorUpdateValidateURL is the host policy for everything this file
	// downloads. It defaults to the app's single allowlist and is a variable so
	// tests can point at a loopback server.
	emulatorUpdateValidateURL = validatePatchURL
)

// emuCoreIndexURL is the build index this platform's RetroArch updates from:
// aarch64 shared objects on the handheld, x86_64 DLLs on Windows. A test
// override wins.
func emuCoreIndexURL() string {
	if coreUpdateIndexURL != "" {
		return coreUpdateIndexURL
	}
	if IsWindows() {
		return retroArchWinCoreIndexURL
	}
	return retroArchCoreIndexURL
}

// emuCoreBaseURL is the folder the index's archives are served from.
func emuCoreBaseURL() string {
	if coreUpdateBaseURL != "" {
		return coreUpdateBaseURL
	}
	if IsWindows() {
		return retroArchWinCoreBaseURL
	}
	return retroArchCoreBaseURL
}

// fetchUpdateBytes is fetchBounded's counterpart for the buildbot: same size
// limit and headers, but it validates against the emulator-update policy rather
// than assuming the URL was already checked by the caller.
func fetchUpdateBytes(ctx context.Context, client *http.Client, raw string, maxBytes int64) ([]byte, error) {
	if err := emulatorUpdateValidateURL(raw); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "JukaHub-EmulatorUpdates/"+versionString(nil))
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, raw)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, &updateTooLargeError{limit: maxBytes}
	}
	return data, nil
}

// updateTooLargeError is fetchUpdateBytes' refusal of a response over its
// limit. It is a type so the core pass can tell "this build will never fit"
// (remembered, not retried daily) from a download that merely failed.
type updateTooLargeError struct{ limit int64 }

func (e *updateTooLargeError) Error() string {
	return fmt.Sprintf("response exceeds %d byte limit", e.limit)
}

// coreIndexEntry is one line of the buildbot index:
//
//	2026-10-23 16647efd mednafen_supergrafx_libretro.so.zip
type coreIndexEntry struct {
	Date  string
	CRC32 string
	File  string
	Core  string
}

// coreUpdate is an installed core the index has a different build of.
type coreUpdate struct {
	Core    string
	Date    string
	CRC32   string
	URL     string
	Current string
	// Active is the binary the build would replace ("" for a first install),
	// so the download can be refused when it is not the same architecture.
	Active string
}

// parseCoreIndex reads the buildbot index. It skips anything that is not a
// "<date> <crc32> <core>_libretro.so.zip" line (or the Windows tree's
// "<core>_libretro.dll.zip") rather than failing the whole check over one odd
// entry, and the last line for a core wins.
func parseCoreIndex(text string) []coreIndexEntry {
	byCore := make(map[string]coreIndexEntry)
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		// "<date> <crc32> <file>" is the format RetroArch's own core updater
		// reads. A fourth column (a size) must not empty the whole index, and
		// where it sits is not documented: the file is whichever of the last
		// two ends in ".zip", and the other must be a plain number.
		if len(fields) != 3 && len(fields) != 4 {
			continue
		}
		date, crc, file := fields[0], strings.ToLower(fields[1]), fields[2]
		if len(fields) == 4 {
			size := fields[3]
			if !strings.HasSuffix(file, ".zip") {
				file, size = fields[3], fields[2]
			}
			if !strings.HasSuffix(file, ".zip") || size == "" || strings.Trim(size, "0123456789") != "" {
				continue
			}
		}
		// The date is not decoration: a fetched core is filed under
		// <pool>/<core>/<date>/, so it has to be a real calendar date. The old
		// length check accepted any ten characters, and "../../../.." is ten.
		if !validCoreIndexDate(date) || len(crc) != 8 || !isHex(crc) {
			continue
		}
		core := coreIndexFileCore(file)
		if core == "" || strings.ContainsAny(core, "/\\") {
			continue
		}
		byCore[core] = coreIndexEntry{Date: date, CRC32: crc, File: file, Core: core}
	}
	out := make([]coreIndexEntry, 0, len(byCore))
	for _, entry := range byCore {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Core < out[j].Core })
	return out
}

// coreIndexFileCore is the core an index archive name carries, or "" when the
// name is not a core archive: "mgba_libretro.so.zip" (the handheld tree) and
// "mgba_libretro.dll.zip" (the Windows tree) are both "mgba".
func coreIndexFileCore(file string) string {
	if !strings.HasSuffix(file, ".zip") {
		return ""
	}
	binary := strings.TrimSuffix(file, ".zip")
	for _, suffix := range []string{"_libretro.so", "_libretro.dll"} {
		if strings.HasSuffix(binary, suffix) {
			return strings.TrimSuffix(binary, suffix)
		}
	}
	return ""
}

// coreUpdateBinary is the file name a core archive must hold: the name the
// index published it under (…_libretro.so on the handheld, …_libretro.dll on
// Windows), or the shared-object name when the URL does not say.
func coreUpdateBinary(upd coreUpdate) string {
	name := upd.URL
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSuffix(name, ".zip")
	if name == upd.Core+"_libretro.so" || name == upd.Core+"_libretro.dll" {
		return name
	}
	return upd.Core + "_libretro.so"
}

// validCoreIndexDate reports whether a buildbot index date is a real
// YYYY-MM-DD day. Only a value that parses is used as a folder name.
func validCoreIndexDate(date string) bool {
	if len(date) != len("2006-01-02") {
		return false
	}
	parsed, err := time.Parse("2006-01-02", date)
	return err == nil && parsed.Format("2006-01-02") == date
}

func isHex(s string) bool {
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

// coreCRC32File is the checksum the buildbot index states for a core.
func coreCRC32File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := crc32.NewIEEE()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%08x", h.Sum32()), nil
}

// planCoreUpdates returns the installed cores whose build differs from the one
// the index lists, in core-name order. A core the index does not carry (a
// custom build, a Windows .dll) is left alone, and so is one on the firmware's
// read-only system partition (coreDirIsSystem): its update could only fail.
//
// "Differs" is all the CRC32 can say. On CrossMix, whose image ships its own
// builds of many cores, that means a shipped core differs from the buildbot's
// nightly. A press replaces it; an automatic pass leaves a build it knows
// CrossMix ships alone and says so once (coreAutoUpdateRunner). Either way the
// kept .bak and the one-press rollback make a replacement reversible, and a
// nightly that cannot load here is refused before it replaces anything.
func planCoreUpdates(entries []coreIndexEntry, active map[string]coreBuild) []coreUpdate {
	updates := make([]coreUpdate, 0, len(entries))
	for _, entry := range entries {
		build, ok := active[entry.Core]
		if !ok || build.Path == "" || coreDirIsSystem(filepath.Dir(build.Path)) || ps2ManagesCore(entry.Core) || dolphinManagesCore(entry.Core) {
			continue
		}
		// The checksum cache is keyed by size and modification time, so a core
		// read by the last check (or the Core builds page) is not read again.
		sum, err := emuCachedCRC32(build.Path)
		if err != nil {
			// Not a silent skip: a core that cannot be read is never updated.
			logWarn("emulators", "core %s not compared with the index: cannot read %s: %v", entry.Core, build.Path, err)
			continue
		}
		if sum == entry.CRC32 {
			continue
		}
		updates = append(updates, coreUpdate{
			Core:    entry.Core,
			Date:    entry.Date,
			CRC32:   entry.CRC32,
			URL:     emuCoreBaseURL() + entry.File,
			Current: build.Version,
			Active:  build.Path,
		})
	}
	return updates
}

// fetchCoreIndex downloads and parses the buildbot index.
func fetchCoreIndex(ctx context.Context, client *http.Client) ([]coreIndexEntry, error) {
	data, err := fetchUpdateBytes(ctx, client, emuCoreIndexURL(), patchMaxMetadata)
	if err != nil {
		return nil, err
	}
	entries := parseCoreIndex(string(data))
	if len(entries) == 0 {
		return nil, errors.New("the core index is empty")
	}
	return entries, nil
}

// emulatorDownloadConnections is how many parallel Range requests a single
// core (or emulator) archive is fetched with. Buildbot and GitHub both serve
// Range requests, so a 50 MB zip that took one slow stream now takes eight.
// Small files use fewer, and a server that does not support Range falls back
// to one stream.
const emulatorDownloadConnections = 8

// errRangeIgnored is a server that answered a Range request with the whole
// file (200): its bytes cannot be placed at the segment's offset.
var errRangeIgnored = errors.New("the server ignored the Range request")

// errShortDownload is a transfer that ended before the length its server
// stated: a dropped connection that looked like a clean end, or a proxy that
// cut the body short. Those bytes are never read as the archive.
var errShortDownload = errors.New("the download ended before the length the server stated")

// probeDownloadSize asks for the archive's size and whether it takes Range
// requests. A server without HEAD, without Accept-Ranges or without a length
// reports false, and the archive is fetched in one stream instead.
func probeDownloadSize(ctx context.Context, client *http.Client, raw string) (int64, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, raw, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", "JukaHub-EmulatorUpdates/"+versionString(nil))
	resp, err := client.Do(req)
	if err != nil {
		return 0, false
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// A buildbot or a proxy that refuses HEAD is not a download that
		// failed: the archive is still one GET away.
		return 0, false
	}
	total := resp.ContentLength
	if total <= 0 || !strings.EqualFold(strings.TrimSpace(resp.Header.Get("Accept-Ranges")), "bytes") {
		return 0, false
	}
	return total, true
}

// segmentedDownload fetches raw into dst using up to emulatorDownloadConnections
// parallel Range requests, and returns the size of what it wrote. It probes with
// HEAD first: a server without Accept-Ranges, or one that does not state a
// length, gets a single stream instead, and so does a file small enough that
// splitting it is not worth the connections. dst must be empty and at offset 0.
func segmentedDownload(ctx context.Context, client *http.Client, raw string, maxBytes int64, dst *os.File) (int64, error) {
	total, ranged := probeDownloadSize(ctx, client, raw)
	if total > maxBytes {
		return 0, &updateTooLargeError{limit: maxBytes}
	}
	conns := emulatorDownloadConnections
	if !ranged {
		conns = 1
	}
	for conns > 1 && total/int64(conns) < 1<<20 {
		conns--
	}
	if conns < 1 {
		conns = 1
	}
	if conns == 1 {
		return singleDownload(ctx, client, raw, maxBytes, total, dst)
	}
	// Split [0,total) into conns contiguous ranges.
	type seg struct{ start, end int64 }
	segs := make([]seg, 0, conns)
	segSize := total / int64(conns)
	var off int64
	for i := 0; i < conns; i++ {
		end := off + segSize - 1
		if i == conns-1 {
			end = total - 1
		}
		segs = append(segs, seg{off, end})
		off = end + 1
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	for _, s := range segs {
		wg.Add(1)
		go func(s seg) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			req.Header.Set("User-Agent", "JukaHub-EmulatorUpdates/"+versionString(nil))
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", s.start, s.end))
			resp, err := client.Do(req)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusPartialContent {
				// 200 is a server that ignored the Range and sent the whole file:
				// its bytes cannot go at this segment's offset. Accepting that
				// wrote the archive once per connection, each at its own offset,
				// and the file then failed its checksum — the "updates do not
				// work" a CDN or a proxy in front of the buildbot caused.
				err := errRangeIgnored
				if resp.StatusCode != http.StatusOK {
					err = fmt.Errorf("HTTP %d from %s", resp.StatusCode, raw)
				}
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			want := s.end - s.start + 1
			if resp.ContentLength >= 0 && resp.ContentLength != want {
				err := fmt.Errorf("%w: %s answered a %d byte range with %d bytes", errShortDownload, filepath.Base(raw), want, resp.ContentLength)
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			buf := make([]byte, 64<<10)
			pos := s.start
			for {
				nr, er := resp.Body.Read(buf)
				if nr > 0 {
					nw, ew := dst.WriteAt(buf[:nr], pos)
					if ew != nil || nw != nr {
						if ew == nil {
							ew = io.ErrShortWrite
						}
						mu.Lock()
						if firstErr == nil {
							firstErr = ew
						}
						mu.Unlock()
						return
					}
					pos += int64(nw)
				}
				if er != nil {
					if er != io.EOF {
						mu.Lock()
						if firstErr == nil {
							firstErr = er
						}
						mu.Unlock()
						return
					}
					if pos != s.end+1 {
						// A clean EOF before the end of the range: a proxy or a
						// CDN that cut the body short left no error of its own.
						short := fmt.Errorf("%w: %s ended at byte %d of %d", errShortDownload, filepath.Base(raw), pos, s.end+1)
						mu.Lock()
						if firstErr == nil {
							firstErr = short
						}
						mu.Unlock()
					}
					return
				}
			}
		}(s)
	}
	wg.Wait()
	if firstErr != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		// One connection in eight dropping used to fail the whole update, and
		// the next press met the same server again. The bytes on the card are
		// at the wrong offsets now, so the archive is fetched again in one
		// stream — what the download did before it was split.
		logWarn("emulators", "parallel download of %s failed (%v); fetching it in one stream", filepath.Base(raw), firstErr)
		return singleDownload(ctx, client, raw, maxBytes, total, dst)
	}
	return total, nil
}

// singleDownload is the one-stream transfer: the fallback for a server that
// does not support Range requests (or a file too small to split), and the
// retry for a parallel transfer that failed. want is the size the server
// stated, or 0 when it stated none: a stream that ends anywhere else is an
// error, not a short archive the unzip would fail on later.
func singleDownload(ctx context.Context, client *http.Client, raw string, maxBytes, want int64, dst *os.File) (int64, error) {
	// A failed parallel attempt left bytes at other offsets; the one stream
	// starts the file over.
	if err := dst.Truncate(0); err != nil {
		return 0, err
	}
	if _, err := dst.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "JukaHub-EmulatorUpdates/"+versionString(nil))
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HTTP %d from %s", resp.StatusCode, raw)
	}
	if resp.ContentLength > maxBytes {
		return 0, &updateTooLargeError{limit: maxBytes}
	}
	n, err := io.Copy(dst, io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return 0, err
	}
	if n > maxBytes {
		return 0, &updateTooLargeError{limit: maxBytes}
	}
	if want > 0 && n != want {
		return 0, fmt.Errorf("%w: %s sent %d of %d bytes", errShortDownload, filepath.Base(raw), n, want)
	}
	// No tail of an earlier attempt can follow the bytes just written.
	if err := dst.Truncate(n); err != nil {
		return 0, err
	}
	return n, nil
}

// fetchCoreUpdate downloads one core zip to the card, checks the CRC32 the
// index promised, and writes the binary into the pool. Neither the archive nor
// its extracted binary needs to fit in RAM. A pool build is inert until
// something activates it: the Emulators page does, and so does the automatic
// pass.
//
// Two outcomes are refusals rather than failures (coreRefusedError): a build
// larger than the download limit, and one that cannot load on this firmware.
// Neither changes by trying again, so the build is remembered by its checksum
// (coreBuildRefused) and the daily pass does not download it every day; the
// next build the index lists gets its own check.
func fetchCoreUpdate(ctx context.Context, client *http.Client, upd coreUpdate, poolRoot string) (coreBuild, error) {
	if err := emulatorUpdateValidateURL(upd.URL); err != nil {
		return coreBuild{}, err
	}
	if upd.Core == "" || strings.ContainsAny(upd.Core, "/\\") || upd.Core == "." || upd.Core == ".." || !validCoreIndexDate(upd.Date) {
		return coreBuild{}, errors.New("the core index names an invalid core or date")
	}
	// The cores workflow's survey read this very buildbot build: one that
	// needs what nothing here gives — a library nowhere on the handheld, a
	// version newer than JukaHub's glibc has — is refused without the download
	// (corecompat.go). A press then falls back on JukaHub's own TrimUI build
	// (emuInstallOwnBuild), and the daily update keeps the core it has.
	if problem := coreSurveyRefusal(upd); problem != "" {
		return coreBuild{}, coreRefuse(upd, coreCannotLoadReason+problem)
	}
	if err := os.MkdirAll(poolRoot, 0o755); err != nil {
		return coreBuild{}, err
	}
	// Everything this function writes goes through the destination's root;
	// the index names the final file, so no archive entry can escape the pool.
	root, err := os.OpenRoot(poolRoot)
	if err != nil {
		return coreBuild{}, err
	}
	defer root.Close()
	archive, err := os.CreateTemp(poolRoot, ".core-*.zip.part")
	if err != nil {
		return coreBuild{}, err
	}
	defer func() {
		archive.Close()
		_ = os.Remove(archive.Name())
	}()
	// Segmented download: several connections in parallel, falling back to
	// one stream when the server does not support Range requests. A build over
	// the limit is refused the same way the old single stream refused it.
	archiveSize, err := segmentedDownload(ctx, client, upd.URL, coreUpdateMaxDownload, archive)
	if err != nil {
		var tooLarge *updateTooLargeError
		if errors.As(err, &tooLarge) {
			return coreBuild{}, coreRefuse(upd, coreTooLargeReason(coreUpdateMaxDownload))
		}
		return coreBuild{}, err
	}
	zr, err := zip.NewReader(archive, archiveSize)
	if err != nil {
		return coreBuild{}, fmt.Errorf("core archive is not a zip: %w", err)
	}
	// The archive holds the binary under the name the index published: a
	// shared object from the handheld tree, a DLL from the Windows tree.
	want := coreUpdateBinary(upd)
	var selected *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !strings.EqualFold(filepath.Base(f.Name), want) {
			continue
		}
		selected = f
		break
	}
	if selected == nil || selected.UncompressedSize64 == 0 {
		return coreBuild{}, fmt.Errorf("%s does not contain %s", upd.URL, want)
	}
	if selected.UncompressedSize64 > coreUpdateMaxBinary {
		return coreBuild{}, coreRefuse(upd, coreTooLargeReason(coreUpdateMaxBinary))
	}
	// os.Root has no CreateTemp: use an exclusive hidden name in the pool and
	// retry if another updater picked the same nanosecond.
	var binary *os.File
	var partRel string
	for tries := 0; tries < 8; tries++ {
		partRel = fmt.Sprintf(".core-%d.so.part", time.Now().UnixNano())
		binary, err = root.OpenFile(partRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if !errors.Is(err, os.ErrExist) {
			break
		}
	}
	if err != nil || binary == nil {
		return coreBuild{}, fmt.Errorf("cannot stage the core: %w", err)
	}
	partPath := filepath.Join(poolRoot, partRel)
	defer func() {
		binary.Close()
		_ = root.Remove(partRel)
	}()
	rc, err := selected.Open()
	if err != nil {
		return coreBuild{}, err
	}
	crc := crc32.NewIEEE()
	sha := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(binary, crc, sha), io.LimitReader(rc, coreUpdateMaxBinary+1))
	closeErr := rc.Close()
	if copyErr != nil {
		return coreBuild{}, copyErr
	}
	if closeErr != nil {
		return coreBuild{}, closeErr
	}
	if size > coreUpdateMaxBinary {
		return coreBuild{}, coreRefuse(upd, coreTooLargeReason(coreUpdateMaxBinary))
	}
	if got := fmt.Sprintf("%08x", crc.Sum32()); got != upd.CRC32 {
		return coreBuild{}, fmt.Errorf("core checksum mismatch (index %s, download %s)", upd.CRC32, got)
	}
	if err := binary.Sync(); err != nil {
		return coreBuild{}, err
	}
	// The bytes are the build the index promised; whether this firmware can
	// load them is a separate question, asked before the pool is changed. A
	// build that only needs a newer glibc than the firmware's gets RetroArch's
	// own (ra_glibc.go: JukaHub's private glibc installed and probed), then is
	// asked again. Both questions are about the file the build becomes
	// (coreUpdateCheckTarget): asked about no file, a core the card did not
	// have yet was checked against the firmware's libraries alone and never
	// got the runtime — the buildbot's Dolphin (GLIBCXX_3.4.32) was refused on
	// a Brick Pro whose RetroArch would have run it on JukaHub's glibc.
	target := coreUpdateCheckTarget(upd, want)
	problem := coreLoadProblemFile(partPath, target)
	if problem != "" && raGlibcEnsureForCore(ctx, problem, target) {
		problem = coreLoadProblemFile(partPath, target)
	}
	// What is left may be the device-access libraries a desktop build links
	// (libusb, libudev: the buildbot's Dolphin on a Brick Pro, 2026-11-22):
	// JukaHub's stand-ins beside the runtime (coredevlibs.go), then the strict
	// look that every library it links is somewhere RetroArch finds it.
	devPending := false
	if problem != "" {
		if ok, pending := coreDevLibsEnsureForCore(ctx, problem, partPath, target); ok {
			problem = coreLoadProblemFile(partPath, target)
		} else {
			devPending = pending
		}
	}
	if problem == "" && coreDevLibsForCore(partPath) != nil {
		// A build that loads with the stand-ins already there (an earlier
		// nightly's) may import a function they lack: widened now.
		if _, err := coreDevLibsEnsure(partPath, target); err != nil {
			logWarn("emulators", "stand-in device libraries for %s: %v", upd.Core, err)
		}
		problem = coreDevLibsStrictProblem(partPath, target)
	}
	if problem != "" {
		if err := ctx.Err(); err != nil {
			return coreBuild{}, err
		}
		if raGlibcPending(problem, target) {
			// Only JukaHub's glibc was missing (or its C++ library, the
			// pinned glibc-only copy being installed), and its download did
			// not finish: nothing about this build is final, so it is not
			// remembered as refused and the next try fetches it again.
			what := "JukaHub's glibc " + privateGlibcVersion
			if raGlibcGapNeedsCxx(problem) {
				what += " with its C++ library"
			}
			return coreBuild{}, &corePendingError{msg: fmt.Sprintf("the %s build needs %s, which could not be downloaded%s — check the connection and try again (%s)",
				upd.Date, what, raGlibcInstallErrWords(), problem)}
		}
		if devPending {
			// Likewise the device libraries: JukaHub writes stand-ins for
			// them, but its glibc did not download or the card refused the
			// write just now.
			standIn, _, _ := coreDevLibsSplit(problem)
			return coreBuild{}, &corePendingError{msg: fmt.Sprintf("the %s build needs %s beside JukaHub's glibc %s, which could not be set up just now — check the connection and the card's free space, then try again",
				upd.Date, mlJoinAnd(standIn), privateGlibcVersion)}
		}
		refusal := coreRefuse(upd, coreCannotLoadReason+problem)
		// What stopped JukaHub's glibc from closing a gap it could close goes
		// with the error the player reads (not with the reason remembered):
		// the firmware's "needs GLIBCXX_3.4.30" alone said nothing of it.
		if why := raGlibcWhyNot(problem, target); why != "" {
			var refused *coreRefusedError
			if errors.As(refusal, &refused) {
				refused.Hint = why
			}
			logWarn("emulators", "core %s %s: JukaHub's glibc %s could not be used: %s", upd.Core, upd.Date, privateGlibcVersion, why)
		}
		return coreBuild{}, refusal
	}

	dir := filepath.Join(poolRoot, upd.Core, upd.Date)
	relative := filepath.Join(upd.Core, upd.Date, want)
	if err := root.MkdirAll(filepath.Join(upd.Core, upd.Date), 0o755); err != nil {
		return coreBuild{}, err
	}
	if err := binary.Chmod(0o755); err != nil {
		return coreBuild{}, err
	}
	if err := binary.Close(); err != nil {
		return coreBuild{}, err
	}
	if err := root.Rename(partRel, relative); err != nil {
		return coreBuild{}, err
	}
	// Provenance travels with the build: the pool is a folder a user can copy
	// to another card, and the URL is the only record of where it came from.
	// The buildbot states a CRC32 only; the SHA-256 of what was installed is
	// recorded so a later check can tell this file from a changed one.
	meta := map[string]string{
		"source":     upd.URL,
		"crc32":      upd.CRC32,
		"sha256":     hex.EncodeToString(sha.Sum(nil)),
		"index_date": upd.Date,
		"fetched_at": time.Now().UTC().Format(time.RFC3339),
	}
	if encoded, err := json.MarshalIndent(meta, "", "  "); err == nil {
		if metaFile, err := root.OpenFile(filepath.Join(upd.Core, upd.Date, "source.json"),
			os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644); err == nil {
			_, _ = metaFile.Write(append(encoded, '\n'))
			_ = metaFile.Close()
		}
	}
	path := filepath.Join(dir, want)
	// The pool is a build cache, not an archive: with the handheld updating its
	// cores by itself a new dated folder per core per day would be the fastest
	// growing thing on the card. The build just written is never a candidate.
	pruneCorePool(poolRoot, upd.Core, upd.Date, maxCorePoolBuilds)
	// A build refused before (on older firmware, say) that passed now is no
	// longer one to skip.
	coreRefusalForget(upd.Core, upd.CRC32)
	return coreBuild{
		Core:    upd.Core,
		Version: upd.Date,
		File:    want,
		Path:    path,
		Pool:    true,
		Size:    size,
	}, nil
}

// coreUpdateCheckTarget is the file a downloaded build of upd is checked as:
// the core it replaces, else — a core the card does not have yet — the file
// activation will write (coreActivationTarget: its cores folder, whose
// RetroArch decides the architecture and whether JukaHub's glibc counts),
// else "" (no cores folder JukaHub may write: the firmware's libraries alone).
func coreUpdateCheckTarget(upd coreUpdate, file string) string {
	if strings.TrimSpace(upd.Active) != "" || IsWindows() {
		// Windows has no load check (a DLL is not an ELF file) to aim.
		return upd.Active
	}
	if target, err := coreActivationTarget(coreBuild{Core: upd.Core, File: file}); err == nil {
		return target
	}
	return ""
}

// coreRefusedError is a core build this device will not take: one that cannot
// load on this firmware, or one larger than the download limit. The core that
// is installed stays as it is.
type coreRefusedError struct {
	Core string
	// Build names the build — the index date, or a kept build's time.
	Build  string
	Reason string
	// Hint says why JukaHub's glibc, which would have let a build that cannot
	// load on the firmware's libraries load, could not be used here
	// (raGlibcWhyNot). It goes with the message, never with the remembered
	// reason (raGlibcRefusalMayPass reads that).
	Hint string
}

func (e *coreRefusedError) Error() string {
	build := "this build"
	if strings.TrimSpace(e.Build) != "" {
		build = "the " + e.Build + " build"
	}
	if problem, ok := strings.CutPrefix(e.Reason, coreCannotLoadReason); ok && e.Hint != "" {
		// The hint first: a toast shows three lines, and the firmware's gap
		// alone does not say what to do.
		return build + " cannot load on this firmware's own C library, and JukaHub's newer one could not be used: " +
			e.Hint + " (" + problem + ")" + coreGapPlain(problem)
	}
	// A GLIBCXX version reads like a glibc one ("glibc 4.29"): say whose it
	// is (corecompat.go).
	return build + " " + e.Reason + coreGapPlain(e.Reason)
}

// corePendingError is a build that would load once JukaHub's glibc (with its
// C++ library) or its stand-in device libraries are in, which could not be set
// up just now: not a refusal, so the build is not remembered as refused.
type corePendingError struct{ msg string }

func (e *corePendingError) Error() string { return e.msg }

// coreLoadRefusal reports an error that says a build cannot load here as it
// is — refused for this firmware, or waiting on JukaHub's glibc — rather than
// a failed download: one where another build of the core may still do.
func coreLoadRefusal(err error) bool {
	var refused *coreRefusedError
	if errors.As(err, &refused) {
		return strings.HasPrefix(refused.Reason, coreCannotLoadReason)
	}
	var pending *corePendingError
	return errors.As(err, &pending)
}

// coreCannotLoadReason prefixes a load problem from elfcompat.go, so every
// refusal of that kind reads "… cannot load on this firmware: needs …".
const coreCannotLoadReason = "cannot load on this firmware: "

// coreTooLargeReason is the refusal of a corrupt or unreasonably large archive
// or extracted binary.
func coreTooLargeReason(limit int64) string {
	return fmt.Sprintf("is larger than the %d MB a core may be", limit>>20)
}

// coreRefuse remembers that upd's build was refused and returns the error that
// says why.
func coreRefuse(upd coreUpdate, reason string) error {
	coreRefusalRecord(upd.Core, upd.CRC32, upd.Date, reason)
	logWarn("emulators", "core %s %s (crc %s) refused: %s", upd.Core, upd.Date, upd.CRC32, reason)
	return &coreRefusedError{Core: upd.Core, Build: upd.Date, Reason: reason}
}

// coreRefusal is one remembered refusal: the build, by the CRC32 the index
// states for it, and why it was refused.
type coreRefusal struct {
	CRC32  string `json:"crc32"`
	Build  string `json:"build,omitempty"`
	Reason string `json:"reason"`
	At     string `json:"at,omitempty"`
}

// coreRefusals holds one refusal per core — a newer refusal of the same core
// replaces the older one — in data/performance/core-refused.json, so a reboot
// does not mean downloading every refused build again. Only the exact build is
// skipped: the next one the index lists is fetched and checked like any other.
var coreRefusals struct {
	mu   sync.Mutex
	path string
	m    map[string]coreRefusal
}

func coreRefusalsPath() string { return filepath.Join(compatDir(), "core-refused.json") }

// coreRefusalsLoadLocked reads the file the first time, and again whenever the
// data folder is another one (a test pointing compatDir elsewhere).
func coreRefusalsLoadLocked() {
	path := coreRefusalsPath()
	if coreRefusals.m != nil && coreRefusals.path == path {
		return
	}
	coreRefusals.path = path
	coreRefusals.m = map[string]coreRefusal{}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 1<<20 {
		return
	}
	loaded := map[string]coreRefusal{}
	if json.Unmarshal(data, &loaded) != nil {
		return
	}
	for core, r := range loaded {
		if core != "" && r.CRC32 != "" {
			coreRefusals.m[core] = r
		}
	}
}

func coreRefusalsSaveLocked() {
	data, err := json.MarshalIndent(coreRefusals.m, "", "  ")
	if err != nil {
		return
	}
	if err := writeCompatAtomic(coreRefusals.path, append(data, '\n'), 0o644); err != nil {
		logWarn("emulators", "could not save the refused core builds: %v", err)
	}
}

// coreBuildRefused reports whether this exact build of core (by its index
// CRC32) was refused before, and why.
func coreBuildRefused(core, crc string) (string, bool) {
	core = normalizeCoreName(core)
	crc = strings.ToLower(strings.TrimSpace(crc))
	if core == "" || crc == "" {
		return "", false
	}
	coreRefusals.mu.Lock()
	defer coreRefusals.mu.Unlock()
	coreRefusalsLoadLocked()
	r, ok := coreRefusals.m[core]
	if !ok || r.CRC32 != crc {
		return "", false
	}
	return r.Reason, true
}

// coreRefusalRecord remembers a refused build.
func coreRefusalRecord(core, crc, build, reason string) {
	core = normalizeCoreName(core)
	crc = strings.ToLower(strings.TrimSpace(crc))
	if core == "" || crc == "" {
		return
	}
	coreRefusals.mu.Lock()
	defer coreRefusals.mu.Unlock()
	coreRefusalsLoadLocked()
	coreRefusals.m[core] = coreRefusal{CRC32: crc, Build: build, Reason: reason, At: time.Now().UTC().Format(time.RFC3339)}
	coreRefusalsSaveLocked()
}

// coreRefusalForget drops core's refusal when it names this build.
func coreRefusalForget(core, crc string) {
	core = normalizeCoreName(core)
	crc = strings.ToLower(strings.TrimSpace(crc))
	coreRefusals.mu.Lock()
	defer coreRefusals.mu.Unlock()
	coreRefusalsLoadLocked()
	if r, ok := coreRefusals.m[core]; ok && r.CRC32 == crc {
		delete(coreRefusals.m, core)
		coreRefusalsSaveLocked()
	}
}

// ── What an automatic pass leaves to a press ─────────────────────────────────

// coreAutoUpdateNever reports a core no automatic pass replaces: the arcade
// cores whose nightlies move the romset the core expects — current MAME, MAME
// 2003-Plus (its own set, still growing) and FinalBurn Neo — so an unattended
// update can stop arcade games that ran the day before on a card whose romsets
// were built for the installed build. A press on the Emulators page still
// updates them. The MAME cores frozen at one MAME release
// (coreArcadeFrozenRomsets) expect the same romset from every nightly, so
// since 2026-11-26 ("make sure all emulators get auto updated") the pass
// updates them like any other core; a MAME core this table does not know stays
// with a press.
func coreAutoUpdateNever(core string) bool {
	core = normalizeCoreName(core)
	if coreArcadeFrozenRomsets[core] {
		return false
	}
	return strings.HasPrefix(core, "mame") || core == "fbneo"
}

// coreArcadeFrozenRomsets are the MAME cores pinned to one MAME release, whose
// romset no nightly changes: MAME 2000 (0.37b5), 2003 and 2003 Midway (0.78),
// 2010 (0.139), 2015 (0.160) and 2016 (0.174).
var coreArcadeFrozenRomsets = map[string]bool{
	"mame2000": true, "mame2003": true, "mame2003_midway": true,
	"mame2010": true, "mame2015": true, "mame2016": true,
}

// coreCrossMixShippedCRCs lists, per core, the CRC32 (lower-case hex, as the
// buildbot index writes it) of the builds CrossMix's image ships: its own builds
// and the buildbot builds it froze. An automatic pass does not replace a core
// whose bytes match one; it says so once (coreCrossMixAskOnce) and a press on
// the Emulators page replaces it. The table is empty until the checksums are
// read off a CrossMix card (backlog HW-2 step 4): a guessed value would match
// nothing, or hold back a core it should not. List only cores the buildbot
// publishes — no other core is ever replaced anyway.
var coreCrossMixShippedCRCs = map[string][]string{}

// coreCrossMixShipped reports that b's bytes are a build CrossMix ships, and
// their CRC32. Only a core the table names is read.
func coreCrossMixShipped(b coreBuild) (string, bool) {
	known := coreCrossMixShippedCRCs[normalizeCoreName(b.Core)]
	if len(known) == 0 || b.Path == "" {
		return "", false
	}
	crc, err := emuCachedCRC32(b.Path)
	if err != nil {
		return "", false
	}
	for _, want := range known {
		if strings.EqualFold(strings.TrimSpace(want), crc) {
			return crc, true
		}
	}
	return "", false
}

// coreHeldBuild is a core an automatic pass left alone because CrossMix ships
// its build.
type coreHeldBuild struct {
	Core  string
	CRC32 string
}

// coreCrossMixAsked holds, per core, the CrossMix build the user was already
// told about, in data/performance/core-crossmix-asked.json, so the pass says it
// once per build rather than every day.
var coreCrossMixAsked struct {
	mu   sync.Mutex
	path string
	m    map[string]string
}

func coreCrossMixAskedPath() string { return filepath.Join(compatDir(), "core-crossmix-asked.json") }

// coreCrossMixAskOnce records held builds the user has not been told about and
// returns their display names, for the toast; a build named before returns
// nothing.
func coreCrossMixAskOnce(held []coreHeldBuild) []string {
	return coreHeldAskOnce(held, "CrossMix's own build")
}

// coreHeldAskOnce is coreCrossMixAskOnce for any build an automatic pass holds
// back (the GPU cores of coreGPUAutoHold too): one record per core and build,
// so each is named once; what names the kind of build for the log.
func coreHeldAskOnce(held []coreHeldBuild, what string) []string {
	if len(held) == 0 {
		return nil
	}
	coreCrossMixAsked.mu.Lock()
	defer coreCrossMixAsked.mu.Unlock()
	path := coreCrossMixAskedPath()
	if coreCrossMixAsked.m == nil || coreCrossMixAsked.path != path {
		coreCrossMixAsked.path = path
		coreCrossMixAsked.m = map[string]string{}
		if data, err := os.ReadFile(path); err == nil && len(data) <= 1<<20 {
			loaded := map[string]string{}
			if json.Unmarshal(data, &loaded) == nil {
				for core, crc := range loaded {
					if core != "" && crc != "" {
						coreCrossMixAsked.m[core] = crc
					}
				}
			}
		}
	}
	var names []string
	for _, h := range held {
		core, crc := normalizeCoreName(h.Core), strings.ToLower(h.CRC32)
		if core == "" || coreCrossMixAsked.m[core] == crc {
			continue
		}
		coreCrossMixAsked.m[core] = crc
		names = append(names, coreConfigDisplayName(core))
	}
	if len(names) == 0 {
		return nil
	}
	data, err := json.MarshalIndent(coreCrossMixAsked.m, "", "  ")
	if err == nil {
		err = writeCompatAtomic(path, append(data, '\n'), 0o644)
	}
	if err != nil {
		logWarn("emulators", "could not save the CrossMix builds already named: %v", err)
	}
	logInfo("emulators", "core auto-update: kept %s of %s; a press replaces it", what, strings.Join(names, ", "))
	return names
}

// coreCrossMixAskNote is how a toast asks about the CrossMix builds a pass
// left alone.
func coreCrossMixAskNote(names []string) string {
	if len(names) == 1 {
		return "CrossMix's own build of " + names[0] + " kept — update it on the Emulators page to replace it"
	}
	list := names
	more := ""
	if len(list) > 3 {
		more = fmt.Sprintf(" +%d more", len(list)-3)
		list = list[:3]
	}
	return "CrossMix's own builds of " + strings.Join(list, ", ") + more + " kept — update them on the Emulators page to replace them"
}

// coreKeepActivatedInPool reports whether a core run keeps a pool copy of the
// builds it activates. Not on the handheld: the active file and the .bak of
// the build it replaced are already two copies. A variable so the tests can
// take the handheld's side.
var coreKeepActivatedInPool = func() bool { return !IsTrimuiDevice() }

// coreDropPoolBuild removes the pool folder of a build that was just activated
// (<pool>/<core>/<date>/, its source.json with it), and the core's folder when
// that leaves it empty. Anything that is not exactly such a folder is refused.
func coreDropPoolBuild(poolRoot string, b coreBuild) error {
	dir := filepath.Dir(b.Path)
	date := filepath.Base(dir)
	// The folder fetchCoreUpdate filed it under: the core as the index spells it.
	core := b.Core
	if !b.Pool || strings.TrimSpace(poolRoot) == "" || core == "" || core == "." || core == ".." || strings.ContainsAny(core, `/\`) || !validCoreIndexDate(date) ||
		filepath.Clean(dir) != filepath.Join(filepath.Clean(poolRoot), core, date) {
		return errors.New("not a dated build in the core pool")
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	// Only an empty folder goes; another build of the core keeps it.
	_ = os.Remove(filepath.Join(poolRoot, core))
	return nil
}

// maxCorePoolBuilds is how many fetched builds of one core stay in the pool.
// Five is enough to activate an older nightly from the compatibility panel after
// a bad one lands, and small enough that a core's cache cannot become the
// biggest thing on a 1 GB card. On the handheld the builds the Update action and
// the daily pass activate do not stay in the pool at all
// (coreKeepActivatedInPool): the .bak beside the core is their way back.
const maxCorePoolBuilds = 5

// pruneCorePool keeps the newest keep date folders for one core under the pool
// and deletes the rest, returning what it removed. newest names the build that
// was just fetched, which is never removed even if the sort would place it late
// (a clock that jumped, or a build published with an older date).
func pruneCorePool(poolRoot, core, newest string, keep int) []string {
	if strings.TrimSpace(poolRoot) == "" || strings.TrimSpace(core) == "" {
		return nil
	}
	if keep < 1 {
		keep = 1
	}
	coreDir := filepath.Join(poolRoot, core)
	entries, err := os.ReadDir(coreDir)
	if err != nil {
		return nil
	}
	dates := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			dates = append(dates, entry.Name())
		}
	}
	// Date folders are YYYY-MM-DD, so a plain descending sort is newest first.
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	var removed []string
	for i, date := range dates {
		if date == newest || i < keep {
			continue
		}
		path := filepath.Join(coreDir, date)
		if err := os.RemoveAll(path); err != nil {
			logWarn("emulators", "could not prune pool build %q: %v", path, err)
			continue
		}
		removed = append(removed, path)
	}
	if len(removed) > 0 {
		logDebug("emulators", "pruned %d old pool build(s) of %s (keeping %d)", len(removed), core, keep)
	}
	return removed
}

// verifyReleaseDigest checks GitHub's sha256 for a downloaded asset. A release
// that publishes no digest is fetched anyway; the caller logs that it was not
// verified rather than pretending it was.
// Test seam (ARCH-8): only tests call it.
func verifyReleaseDigest(data []byte, digest string) error {
	d := strings.TrimSpace(digest)
	if d == "" {
		return nil
	}
	const prefix = "sha256:"
	if !strings.HasPrefix(strings.ToLower(d), prefix) {
		return fmt.Errorf("unsupported release digest %q", digest)
	}
	sum := sha256.Sum256(data)
	want := strings.ToLower(strings.TrimSpace(d[len(prefix):]))
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("asset checksum mismatch (release %s, download %s)", want, got)
	}
	return nil
}

// emulatorUpdateReport is what one check-and-fetch pass did.
type emulatorUpdateReport struct {
	CoresChecked int
	Cores        []coreBuild
	CoreErrors   []string
	// Refused names the cores whose new build this device will not take — it
	// cannot load on this firmware, or it is over the download limit
	// (coreRefusedError). Their installed builds stay, and it is not a failure.
	Refused []string
}

// summary is the one-line result shown in the toast.
func (r emulatorUpdateReport) summary() string {
	parts := make([]string, 0, 3)
	if len(r.Cores) > 0 {
		parts = append(parts, pluralizeCount(len(r.Cores), "core", "cores")+" added to the pool")
	}
	if len(r.Refused) > 0 {
		parts = append(parts, strings.Join(r.Refused, ", ")+": new build not usable here, current kept")
	}
	if len(r.CoreErrors) > 0 {
		parts = append(parts, itoa(len(r.CoreErrors))+" failed")
	}
	if len(parts) == 0 {
		if r.CoresChecked == 0 {
			return "No RetroArch cores to check"
		}
		return "All " + itoa(r.CoresChecked) + " cores are up to date"
	}
	return strings.Join(parts, " · ")
}

// runEmulatorUpdates performs one pass over the cores: every installed core
// whose build differs from the index gets that build in the pool. It never
// touches an active core — activation is the separate press on the
// compatibility panel's core tab, or the Emulators page's update.
func runEmulatorUpdates(ctx context.Context, client *http.Client) emulatorUpdateReport {
	var report emulatorUpdateReport
	inv := scanCoreInventory()
	report.CoresChecked = len(inv.Active)

	installBarPhase(installPhaseResolving)
	entries, err := fetchCoreIndex(ctx, client)
	if err != nil {
		report.CoreErrors = append(report.CoreErrors, "core index: "+err.Error())
		return report
	}
	updates := planCoreUpdates(entries, inv.Active)
	emuCRCCacheFlush()
	pool := compatCorePoolDir()
	// Download several cores at once: the buildbot serves one archive per
	// core, and on a slow link fetching them one after another is what made
	// an update take so long. Each archive is itself fetched over several
	// connections (segmentedDownload).
	installBarPhase(installPhaseDownload)
	if len(updates) > 0 {
		installBarDetail(fmt.Sprintf("%d cores, %d at a time", len(updates), 4))
	}
	type coreResult struct {
		build       coreBuild
		refused     bool
		refusedName string
		err         string
	}
	results := make([]coreResult, len(updates))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, upd := range updates {
		if ctx.Err() != nil {
			results[i].err = ctx.Err().Error()
			continue
		}
		wg.Add(1)
		go func(i int, upd coreUpdate) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				results[i].err = ctx.Err().Error()
				return
			}
			build, err := fetchCoreUpdate(ctx, client, upd, pool)
			if err != nil {
				var refused *coreRefusedError
				if errors.As(err, &refused) {
					results[i].refused = true
					results[i].refusedName = coreConfigDisplayName(upd.Core)
					return
				}
				results[i].err = upd.Core + ": " + err.Error()
				return
			}
			results[i].build = build
		}(i, upd)
	}
	wg.Wait()
	for i := range updates {
		if ctx.Err() != nil && results[i].err == "" && results[i].build.Core == "" && !results[i].refused {
			results[i].err = ctx.Err().Error()
		}
		if results[i].refused {
			report.Refused = append(report.Refused, results[i].refusedName)
			continue
		}
		if results[i].err != "" {
			report.CoreErrors = append(report.CoreErrors, results[i].err)
			continue
		}
		if results[i].build.Core != "" {
			report.Cores = append(report.Cores, results[i].build)
		}
	}
	if ctx.Err() != nil && len(results) > 0 {
		// Surface a cancellation that stopped the batch.
		already := false
		for _, e := range report.CoreErrors {
			if e == ctx.Err().Error() {
				already = true
			}
		}
		if !already && len(report.Cores)+len(report.Refused) < len(updates) {
			report.CoreErrors = append(report.CoreErrors, ctx.Err().Error())
		}
	}
	return report
}

// buildEmulatorUpdateTransport is the transport every emulator and RetroArch
// download uses. A handheld's firmware may keep its certificate bundle where
// Go's own system store does not look — a Brick's card has one under
// System/etc/ssl/certs — or ship none at all, which made the one path that
// installs RetroArch fail with "x509: certificate signed by unknown
// authority" while every other JukaHub download worked. firmwareRootTransport
// is the same clone the rest of the app verifies with; where the system store
// is healthy it keeps the system roots.
//
// It is built once (emulatorUpdateTransport) because a transport owns a
// connection pool: cloning one per newEmulatorUpdateClient call would drop
// keep-alive and leave idle connections on a memory-tight handheld.
func buildEmulatorUpdateTransport() http.RoundTripper {
	base := http.DefaultTransport
	if shared := firmwareRootTransport(); shared != nil {
		// The shared transport has no response-header timeout and must not be
		// mutated by one feature; this client's clone is built once too.
		tr := shared.Clone()
		// emuPassClient only adds this when it gets a nil transport; setting it
		// here keeps the 25 s response-header guard now that the client always
		// has one.
		tr.ResponseHeaderTimeout = patchHTTPTimeout
		base = tr
	}
	return emulatorTLSTransport{base: base}
}

var emulatorUpdateTransport = sync.OnceValue(buildEmulatorUpdateTransport)

// emulatorTLSTransport turns a certificate failure into a sentence that says
// what to do about it. The firmware on a Brick has no real-time clock: after a
// power cycle it can boot at 1970, and GitHub's certificate then looks
// expired, so "check the clock" and "this firmware has no CA list" have to be
// distinguishable in the toast, not inferred from an x509 line.
type emulatorTLSTransport struct{ base http.RoundTripper }

func (t emulatorTLSTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		err = emulatorTLSHint(err)
	}
	return resp, err
}

func emulatorTLSHint(err error) error {
	if err == nil {
		return nil
	}
	var unknown x509.UnknownAuthorityError
	var roots x509.SystemRootsError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	switch {
	case errors.As(err, &unknown), errors.As(err, &roots):
		return fmt.Errorf("%w — this device has no certificate list that trusts GitHub (its firmware ships no CA bundle); update the firmware, or put cacert.pem beside JukaHub and restart it", err)
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return fmt.Errorf("%w — the device's clock is wrong, so GitHub's certificate looks expired; set the date and time in Settings → General → Date & time, then try again", err)
	case errors.As(err, &host):
		return fmt.Errorf("%w — the certificate is for another name; a Wi-Fi sign-in page or a proxy may be intercepting the connection", err)
	}
	return err
}

// newEmulatorUpdateClient is the patch client with a longer deadline: a core or
// emulator archive can exceed 100 MB, and the 25 s metadata timeout would
// cut a slow handheld download in half. Redirects are still checked against the
// same host policy. It verifies certificates against the firmware bundle the
// rest of JukaHub uses (emulatorUpdateTransport).
func newEmulatorUpdateClient() *http.Client {
	return &http.Client{
		Timeout:   30 * time.Minute,
		Transport: emulatorUpdateTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return errors.New("too many redirects")
			}
			return emulatorUpdateValidateURL(req.URL.String())
		},
	}
}

// startEmulatorUpdates runs the check off the event thread and reports through
// the install bar and a toast, the same way the other download actions do.
func startEmulatorUpdates() {
	if !IsOnline() {
		ShowToast("No internet connection — connect to check for emulator builds", ToastKindWarning)
		return
	}
	if !tryBeginPatchOp() {
		ShowToast("An update is already running", ToastKindInfo)
		return
	}
	installBarBegin("Core builds")
	installBarPhase(installPhaseResolving)
	ShowToast("Checking the libretro buildbot for newer core builds…", ToastKindInfo)
	go func() {
		defer endPatchOp()
		// Keep the Wi-Fi keeper's hands off for the whole batch. Core updates
		// never switch the radio themselves; this stops a background reconnect
		// from moving it under a download that is already running.
		defer wifiUserOpBegin()()
		// The timeout derives from the card's run token, so a cancel from the
		// card or the activity strip stops the transfer mid-flight.
		ctx, cancel := context.WithTimeout(installBarRunContext(), 15*time.Minute)
		defer cancel()
		report := runEmulatorUpdates(ctx, newEmulatorUpdateClient())
		installBarPhase(installPhaseDone)
		installBarDone()
		kind := ToastKindSuccess
		if len(report.CoreErrors) > 0 {
			kind = ToastKindWarning
		}
		PlaySuccessSound()
		ShowToast(report.summary(), kind)
	}()
}
