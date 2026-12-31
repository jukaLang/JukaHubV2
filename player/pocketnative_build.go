package main

// pocketnative_build.go — building 3DS games with Pocket Native's PC kit.
//
// On Windows JukaHub can run the kit's own build scripts (upstream's
// scripts/build.ps1 in the folder kit): it unpacks the kit into its data folder
// (pocketnative_kit.go), finds the player's 3DS dumps in Roms/3DS, passes the
// kit the same arguments its window does, and puts the output in the card's
// Roms/Ports when the dump is on a mounted card (else in the data folder). The
// handheld then finds the "Pocket Native" folder with pocketNativeLaunchers and
// starts it like any port (pocketnative.go).
//
// The build runs off the event thread with the install bar up and its output
// written to a log beside the kit. Two prompts are kept away from the player:
// the kit's file pickers only open when no game is passed (JukaHub always
// passes them), and its aes_keys.txt picker only opens for a .cia/.zcia or an
// encrypted dump with no keys beside it — so those are refused here with the
// exact places to put aes_keys.txt, and the kit gets -Keys when one is found.
// The kit's container fallback prompts with Read-Host, so the native x86_64 kit
// tools are checked before the build starts.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// pocketNativeLocalBuildFolder is where builds go on a PC when the dump is
	// not on a mounted handheld card.
	pocketNativeLocalBuildFolder = "pocket-native-build"
	// pocketNativeBuildTimeout bounds one run of the kit's build script. A
	// large game can take many minutes on a PC; two hours leaves room for it.
	pocketNativeBuildTimeout = 2 * time.Hour
)

// pocketNativeBuildGroup is the games that go to one output folder (a card's
// Roms/Ports, or JukaHub's local build folder).
type pocketNativeBuildGroup struct {
	Out  string
	Roms []string
}

// pocketNativeLocalBuildDir is where JukaHub puts a build made on a PC when the
// dump is not on a mounted card. "" when the data folder is unknown.
func pocketNativeLocalBuildDir() string {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, pocketNativeLocalBuildFolder)
}

// pocketNativePortRoots are the folders that can hold a "Pocket Native" game
// folder: on a PC, every mounted card's Roms/Ports and JukaHub's local build
// folder; on the handheld, the card's Ports roots.
func pocketNativePortRoots() []string {
	if !IsWindows() {
		return portRoots(portMasterSDRoot)
	}
	var roots []string
	seen := map[string]bool{}
	add := func(path string) {
		path = filepath.Clean(strings.TrimSpace(path))
		if path == "" || path == "." {
			return
		}
		key := strings.ToLower(path)
		if seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, path)
	}
	for _, romRoot := range portableCardRomRoots() {
		add(filepath.Join(romRoot, "Ports"))
	}
	add(pocketNativeLocalBuildDir())
	return roots
}

// pocketNativeBuildOutForIn picks the output folder for romPath: the card's
// Roms/Ports when the dump is on one of cards, else fallback.
func pocketNativeBuildOutForIn(romPath string, cards []string, fallback string) string {
	for _, card := range cards {
		if strings.TrimSpace(card) != "" && isPathWithin(romPath, card) {
			return filepath.Join(card, "Roms", "Ports")
		}
	}
	return fallback
}

// pocketNativeBuildOutFor is the output folder for one dump on this computer.
func pocketNativeBuildOutFor(romPath string) string {
	return pocketNativeBuildOutForIn(romPath, portableCards(), pocketNativeLocalBuildDir())
}

// pocketNativeBuildOutDirs lists the distinct output folders for roms, in
// order, for the sheet and the start check.
func pocketNativeBuildOutDirs(roms []string) []string {
	var outs []string
	seen := map[string]bool{}
	for _, rom := range roms {
		out := pocketNativeBuildOutFor(rom)
		if strings.TrimSpace(out) == "" {
			continue
		}
		key := filepath.Clean(out)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		outs = append(outs, out)
	}
	return outs
}

// pocketNativeBuildGroups puts roms with the same output folder together so
// one run of the kit builds each group with one -Out.
func pocketNativeBuildGroups(roms []string) ([]pocketNativeBuildGroup, error) {
	var groups []pocketNativeBuildGroup
	index := map[string]int{}
	for _, rom := range roms {
		out := pocketNativeBuildOutFor(rom)
		if strings.TrimSpace(out) == "" {
			return nil, fmt.Errorf("no folder to write the build for %s", filepath.Base(rom))
		}
		key := filepath.Clean(out)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if i, ok := index[key]; ok {
			groups[i].Roms = append(groups[i].Roms, rom)
			continue
		}
		index[key] = len(groups)
		groups = append(groups, pocketNativeBuildGroup{Out: out, Roms: []string{rom}})
	}
	return groups, nil
}

// pocketNativeBuildDestSummary is a short name for where the groups were
// written, for the success toast.
func pocketNativeBuildDestSummary(groups []pocketNativeBuildGroup) string {
	if len(groups) == 0 {
		return ""
	}
	if len(groups) > 1 {
		return pluralizeCount(len(groups), "folder", "folders")
	}
	out := groups[0].Out
	if _, ok := portableCardFor(out); ok {
		return "the card's Roms/Ports"
	}
	if out == pocketNativeLocalBuildDir() {
		return "JukaHub's data folder"
	}
	return out
}

// pocketNativeRomEncrypted reports whether a .3ds/.cci image's first NCSD
// partition lacks the no-crypto flag, as upstream's 3dsrecomp checks before it
// asks for aes_keys.txt. A file that is not an NCSD image, or is too short,
// answers false and lets the kit report the bad image itself.
func pocketNativeRomEncrypted(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	var header [0x200]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return false
	}
	if string(header[0x100:0x104]) != "NCSD" {
		return false
	}
	first := int64(binary.LittleEndian.Uint32(header[0x120:0x124])) * 0x200
	var flags [1]byte
	if _, err := f.ReadAt(flags[:], first+0x18F); err != nil {
		return false
	}
	return flags[0]&4 == 0
}

// pocketNativeBuildNeedsKeys reports whether the kit's build script would stop
// to ask for aes_keys.txt for one of roms: every .cia/.zcia (its picker only
// checks the extension), and an encrypted .3ds/.cci. A .zcci is not checked
// here because it is compressed; the kit reports an encrypted one in its log.
func pocketNativeBuildNeedsKeys(roms []string) bool {
	for _, rom := range roms {
		switch strings.ToLower(filepath.Ext(rom)) {
		case ".cia", ".zcia":
			return true
		case ".3ds", ".cci":
			if pocketNativeRomEncrypted(rom) {
				return true
			}
		}
	}
	return false
}

// pocketNativeKeysForIn finds aes_keys.txt next to any of roms, else in extra
// folders. It returns "" when none is there.
func pocketNativeKeysForIn(roms []string, extra []string) string {
	var dirs []string
	seen := map[string]bool{}
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		key := filepath.Clean(dir)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		dirs = append(dirs, dir)
	}
	for _, rom := range roms {
		add(filepath.Dir(rom))
	}
	for _, dir := range extra {
		add(dir)
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, "aes_keys.txt")
		if fileExists(path) {
			return path
		}
	}
	return ""
}

// pocketNativeKeysFor looks for aes_keys.txt beside the dumps, beside the
// mounted card, in the kit and its folder, and in JukaHub's data folder.
func pocketNativeKeysFor(roms []string, kitDir string) string {
	extra := []string{pocketNativeKitDir(), kitDir, filepath.Dir(kitDir)}
	if d, err := P().DataDir(); err == nil {
		extra = append(extra, d)
	}
	for _, rom := range roms {
		if card, ok := portableCardFor(rom); ok {
			extra = append(extra, card)
		}
	}
	return pocketNativeKeysForIn(roms, extra)
}

// pocketNativeKitBuildReady checks the kit folder can run the automatic build
// without the kit falling back to its interactive prompts.
func pocketNativeKitBuildReady(kitDir string) error {
	if strings.TrimSpace(kitDir) == "" {
		return errors.New("the Pocket Native kit is not on this PC yet — download it first")
	}
	if runtime.GOOS == "windows" {
		if runtime.GOARCH != "amd64" {
			return errors.New("the kit's automatic build needs an x86_64 Windows PC; run the kit's own window instead")
		}
		for _, rel := range []string{
			filepath.Join("scripts", "build.ps1"),
			filepath.Join("bin", "3dsrecomp.exe"),
			filepath.Join("bin", "aarch64", "pocket-native"),
		} {
			if !fileExists(filepath.Join(kitDir, rel)) {
				return fmt.Errorf("the kit is missing %s — download the kit again", filepath.ToSlash(rel))
			}
		}
		return nil
	}
	if !fileExists(filepath.Join(kitDir, "scripts", "build.sh")) {
		return errors.New("the kit is missing scripts/build.sh — download the kit again")
	}
	if pocketNativeIsARMLinux() {
		if pocketNativeBox64Path() == "" {
			return errors.New("box64 is not installed. Install it via Windows Apps → Setup or PortMaster, then reopen this game")
		}
		if !pocketNativeBinfmtMiscOK() {
			return errors.New("box64 is not registered with binfmt_misc, so the kit's tools cannot run. Run Windows Apps → Setup, or install the handheld's box64 pack, then reopen this game")
		}
	}
	return nil
}

// pocketNativeBinfmtMiscOK reports whether binfmt_misc routes x86_64 binaries
// to box64 on this ARM Linux handheld. Without it the kit's tools fail with
// an exec-format error instead of running.
func pocketNativeBinfmtMiscOK() bool {
	if !pocketNativeIsARMLinux() {
		return true
	}
	entries, err := os.ReadDir("/proc/sys/fs/binfmt_misc")
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc/sys/fs/binfmt_misc", e.Name()))
		if err != nil {
			continue
		}
		if strings.Contains(string(data), "box64") {
			return true
		}
	}
	return false
}

// pocketNativeRegisterBox64Binfmt registers box64 with binfmt_misc on ARM Linux
// handhelds, so x86_64 binaries run through box64 automatically. It is called
// after the Windows app runtime installs, and is a no-op when already
// registered or when not on an ARM Linux handheld.
func pocketNativeRegisterBox64Binfmt() error {
	if !pocketNativeIsARMLinux() {
		return nil
	}
	if pocketNativeBinfmtMiscOK() {
		return nil
	}
	box := pocketNativeBox64Path()
	if box == "" {
		return errors.New("box64 not found")
	}
	// Make sure binfmt_misc is mounted.
	if _, err := os.Stat("/proc/sys/fs/binfmt_misc/register"); err != nil {
		_ = exec.Command("mount", "-t", "binfmt_misc", "none", "/proc/sys/fs/binfmt_misc").Run()
	}
	f, err := os.OpenFile("/proc/sys/fs/binfmt_misc/register", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	reg := ":box64:M::\\x7fELF\\x02\\x01\\x01\\x00\\x00\\x00\\x00\\x00\\x00\\x00\\x00\\x00\\x02\\x00\\x3e\\x00:\\xff\\xff\\xff\\xff\\xff\\xff\\xff\\x00\\xff\\xff\\xff\\xff\\xff\\xff\\xff\\xff\\xfe\\xff\\xff\\xff:" + box + ":OCF"
	if _, err := f.WriteString(reg); err != nil {
		return err
	}
	return nil
}

// pocketNativeBuildCommand is the kit's build script for these roms, with the
// output folder, keys file and precache switch passed on its command line so
// no prompt opens. It uses the same arguments as upstream's kit.
func pocketNativeBuildCommand(ctx context.Context, kitDir, out, keys string, precache bool, roms []string) *exec.Cmd {
	return pocketNativeBuildCommandFor(runtime.GOOS, ctx, kitDir, out, keys, precache, roms)
}

// pocketNativeBuildCommandFor is pocketNativeBuildCommand with the target OS
// explicit, so a test can check both command lines on either host.
func pocketNativeBuildCommandFor(goos string, ctx context.Context, kitDir, out, keys string, precache bool, roms []string) *exec.Cmd {
	var name string
	var args []string
	keys = strings.TrimSpace(keys)
	if goos == "windows" {
		name = "powershell.exe"
		args = []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(kitDir, "scripts", "build.ps1"), "-Out", out}
		if keys != "" {
			args = append(args, "-Keys", keys)
		}
		if precache {
			args = append(args, "-Precache")
		}
		args = append(args, roms...)
	} else {
		name = "bash"
		args = []string{filepath.Join(kitDir, "scripts", "build.sh"), "--out", out}
		if keys != "" {
			args = append(args, "--keys", keys)
		}
		if precache {
			args = append(args, "--precache")
		}
		args = append(args, roms...)
	}
	cmd := hiddenCommandContext(ctx, name, args...)
	cmd.Dir = kitDir
	return cmd
}

// pocketNativeBuildLogPath is the log beside the kit (or in out when the kit
// folder is unavailable).
func pocketNativeBuildLogPath(out string) string {
	if dir := pocketNativeKitDir(); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			return filepath.Join(dir, "build.log")
		}
	}
	if strings.TrimSpace(out) != "" {
		return filepath.Join(out, "pocket-native-build.log")
	}
	return ""
}

func pocketNativeLogNote(logPath string) string {
	if strings.TrimSpace(logPath) == "" {
		return ""
	}
	return " (log: " + logPath + ")"
}

// pocketNativeLogLastLine reads the last non-empty line of the build log, for
// a short error that names what the kit said.
func pocketNativeLogLastLine(logPath string) string {
	if strings.TrimSpace(logPath) == "" {
		return ""
	}
	f, err := os.Open(logPath)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	const tail = 8192
	if info, err := f.Stat(); err == nil && info.Size() > tail {
		_, _ = f.Seek(-tail, io.SeekEnd)
	}
	data, err := io.ReadAll(io.LimitReader(f, tail))
	if err != nil || len(data) == 0 {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || line == "----" || strings.HasPrefix(line, "rom:") ||
			strings.HasPrefix(line, "kit:") || strings.HasPrefix(line, "out:") ||
			strings.HasPrefix(line, "keys:") || strings.HasPrefix(line, "Pocket Native build") {
			continue
		}
		if r := []rune(line); len(r) > 200 {
			line = string(r[:199]) + "…"
		}
		return line
	}
	return ""
}

func pocketNativeShortError(err error) string {
	if err == nil {
		return ""
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(s); len(r) > 160 {
		s = string(r[:159]) + "…"
	}
	return s
}

// pocketNativeErrorReportPath is where a failed build writes its report, so the
// player can read it and submit it (Settings → Browser → Report issue).
func pocketNativeErrorReportPath() string {
	if d, err := P().DataDir(); err == nil && strings.TrimSpace(d) != "" {
		return filepath.Join(d, "pocket-native-build-error.txt")
	}
	return ""
}

// pocketNativeWriteErrorReport saves the error and the build log's tail to a
// file, so a failed automatic build can be reported. It returns the path
// written, or "" when it could not write.
func pocketNativeWriteErrorReport(err error, logPath string) string {
	path := pocketNativeErrorReportPath()
	if path == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("Pocket Native build failed\n")
	b.WriteString("Time: " + time.Now().Format(time.RFC3339) + "\n")
	b.WriteString("GOOS/GOARCH: " + runtime.GOOS + "/" + runtime.GOARCH + "\n")
	if err != nil {
		b.WriteString("Error: " + err.Error() + "\n")
	}
	if tail := pocketNativeLogLastLine(logPath); tail != "" {
		b.WriteString("Last log line: " + tail + "\n")
	}
	b.WriteString("\n--- build log tail ---\n")
	if data, rerr := os.ReadFile(logPath); rerr == nil && len(data) > 0 {
		const tail = 4096
		if len(data) > tail {
			data = data[len(data)-tail:]
		}
		b.Write(data)
	}
	if werr := os.WriteFile(path, []byte(b.String()), 0o644); werr != nil {
		return ""
	}
	return path
}

// pocketNativeRunBuild runs one group's build script, writes its output to
// logPath, and checks the kit left a "Pocket Native" folder in out.
func pocketNativeRunBuild(ctx context.Context, kitDir, out, keys string, precache bool, roms []string, logPath string) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return fmt.Errorf("creating the output folder %s: %w", out, err)
	}
	var logFile *os.File
	if strings.TrimSpace(logPath) != "" {
		if dir := filepath.Dir(logPath); dir != "." {
			_ = os.MkdirAll(dir, 0o755)
		}
		f, err := os.Create(logPath)
		if err != nil {
			return fmt.Errorf("creating the build log %s: %w", logPath, err)
		}
		logFile = f
		defer func() { _ = logFile.Close() }()
		fmt.Fprintf(logFile, "Pocket Native build\nkit: %s\nout: %s\n", kitDir, out)
		if strings.TrimSpace(keys) != "" {
			fmt.Fprintf(logFile, "keys: %s\n", keys)
		}
		for _, rom := range roms {
			fmt.Fprintf(logFile, "rom: %s\n", rom)
		}
		fmt.Fprintln(logFile, "----")
	}
	cmd := pocketNativeBuildCommand(ctx, kitDir, out, keys, precache, roms)
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	} else {
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
	}
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("the build ran out of time%s", pocketNativeLogNote(logPath))
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return fmt.Errorf("the build was cancelled%s", pocketNativeLogNote(logPath))
	}
	if err != nil {
		if tail := pocketNativeLogLastLine(logPath); tail != "" {
			return fmt.Errorf("%v: %s%s", err, tail, pocketNativeLogNote(logPath))
		}
		return fmt.Errorf("%v%s", err, pocketNativeLogNote(logPath))
	}
	if !dirExists(filepath.Join(out, pocketNativeAppName)) {
		return fmt.Errorf("the kit finished but left no %q folder in %s%s", pocketNativeAppName, out, pocketNativeLogNote(logPath))
	}
	return nil
}

// pocketNativePendingStartRom is the game to auto-start after a build finishes
// on a handheld, set by the game-start flow.
var pocketNativePendingStartRom string

// pocketNativeStartBuild builds roms with the kit on this PC, off the event
// thread, reporting through the install bar and a toast.
func pocketNativeStartBuild(roms []string) {
	kitDir := pocketNativeKitDir()
	if len(roms) == 0 {
		ShowToast("Pocket Native: no 3DS files found in Roms/3DS", ToastKindInfo)
		return
	}
	installBarBeginLabelled(pocketNativeAppName, "Building 3DS games with the Pocket Native kit")
	installBarPhase("Preparing the Pocket Native kit")
	buildDir := pocketNativeKitBuildDir(kitDir)
	if err := pocketNativeKitBuildReady(buildDir); err != nil {
		installBarFail(installCardDetail(pocketNativeShortError(err)))
		ShowToast("Pocket Native: "+pocketNativeShortError(err), ToastKindError)
		if rp := pocketNativeWriteErrorReport(err, ""); rp != "" {
			ShowToast("Report saved: "+rp+" — submit via Settings → Browser → Report issue", ToastKindInfo)
		}
		return
	}
	keys := pocketNativeKeysFor(roms, buildDir)
	if pocketNativeBuildNeedsKeys(roms) && keys == "" {
		ShowToast("Pocket Native: a .cia, .zcia or encrypted dump needs aes_keys.txt beside it or in the kit folder", ToastKindWarning)
		return
	}
	groups, err := pocketNativeBuildGroups(roms)
	if err != nil {
		installBarFail(installCardDetail(pocketNativeShortError(err)))
		ShowToast("Pocket Native: "+pocketNativeShortError(err), ToastKindError)
		return
	}
	if !tryBeginPatchOp() {
		installBarFail(installCardDetail("Another download is already running"))
		ShowToast("Another download is already running", ToastKindInfo)
		return
	}
	tbxCloseSheet()
	go func() {
		defer endPatchOp()
		ctx, cancel := context.WithTimeout(installBarRunContext(), pocketNativeBuildTimeout)
		defer cancel()
		built := 0
		for i, g := range groups {
			phase := "Building " + pluralizeCount(len(g.Roms), "3DS game", "3DS games") +
				" — the first build downloads the Zig compiler"
			if len(groups) > 1 {
				phase = fmt.Sprintf("Building %d of %d — %s", i+1, len(groups), filepath.Base(g.Out))
			}
			installBarPhase(phase)
			logPath := pocketNativeBuildLogPath(g.Out)
			if err := pocketNativeRunBuild(ctx, buildDir, g.Out, keys, false, g.Roms, logPath); err != nil {
				msg := pocketNativeShortError(err)
				installBarFail(installCardDetail(msg))
				ShowToast("Pocket Native: "+msg, ToastKindError)
				if rp := pocketNativeWriteErrorReport(err, logPath); rp != "" {
					ShowToast("Report saved: "+rp+" — submit via Settings → Browser → Report issue", ToastKindInfo)
				}
				logWarn("pocketnative", "build failed: %v", err)
				return
			}
			built += len(g.Roms)
		}
		invalidatePortsCache()
		invalidateEmulatorCache()
		installBarPhase(installPhaseDone)
		installBarDone()
		// Auto-start the game that was being built, if the game flow asked for it.
		if pocketNativePendingStartRom != "" {
			rom := pocketNativePendingStartRom
			pocketNativePendingStartRom = ""
			if build := pocketNativeBuildForRom(rom); build != "" {
				title := strings.TrimSuffix(filepath.Base(build), filepath.Ext(build))
				tbxPost(func() {
					launchPortScript(title, build)
				})
			}
		}
		msg := "Built " + pluralizeCount(built, "Pocket Native game", "Pocket Native games")
		if dest := pocketNativeBuildDestSummary(groups); dest != "" {
			msg += " in " + dest
		}
		if len(groups) == 1 {
			if _, ok := portableCardFor(groups[0].Out); ok {
				msg += " — start it on the handheld from Ports → " + pocketNativeAppName
			}
		}
		ShowToast(msg, ToastKindSuccess)
		logInfo("pocketnative", "%s", msg)
	}()
}

// pocketNativeOpenBuildSheet shows what the kit will build and where the output
// goes, with one button that starts the build.
func pocketNativeOpenBuildSheet() {
	dir := pocketNativeKitDir()
	buildDir := pocketNativeKitBuildDir(dir)
	roms := pocketNativeRoms(pocketNativeInputDirs())
	installed := pocketNativeGameCount()
	var sb strings.Builder
	if buildDir == "" {
		sb.WriteString("The Pocket Native kit is not on this PC yet. Download it first (about 23 MB); ")
		sb.WriteString("JukaHub unpacks the Windows kit and runs its build tools.\n")
	} else {
		sb.WriteString("Kit on this PC: " + buildDir + "\n")
		sb.WriteString("JukaHub runs the kit's build tools. The first build downloads the Zig compiler once; a game can take several minutes.\n")
	}
	if len(roms) == 0 {
		sb.WriteString("\nNo 3DS files found. Put your own dumps in Roms/3DS (on the card or in this PC's Roms folder) and open this card again.\n")
	} else {
		sb.WriteString("\n## Games to build\n")
		sb.WriteString(pluralizeCount(len(roms), "file", "files") + " found:\n")
		for _, rom := range roms {
			sb.WriteString("• " + rom + "\n")
		}
		if keys := pocketNativeKeysFor(roms, buildDir); keys != "" {
			sb.WriteString("\nKeys: " + keys + "\n")
		} else if pocketNativeBuildNeedsKeys(roms) {
			sb.WriteString("\nNeeds aes_keys.txt: put your console's aes_keys.txt beside a dump (or in the kit folder). ")
			sb.WriteString("A .cia, .zcia or encrypted dump cannot be built without it.\n")
		}
		if outs := pocketNativeBuildOutDirs(roms); len(outs) > 0 {
			sb.WriteString("\nBuilds go to:\n")
			for _, out := range outs {
				label := out
				if _, ok := portableCardFor(out); ok {
					label = out + " (on the card — ready for the handheld)"
				}
				sb.WriteString("• " + label + "\n")
			}
		}
	}
	if installed > 0 {
		sb.WriteString("\n## Built games\n")
		sb.WriteString(pluralizeCount(installed, pocketNativeAppName+" game is", pocketNativeAppName+" games are") +
			" ready; on the handheld they start from Ports → " + pocketNativeAppName + ".\n")
	}
	var buttons []tbxSheetButton
	if buildDir == "" {
		buttons = append(buttons, tbxSheetButton{label: "Download kit", primary: true, run: pocketNativeStartKitInstall})
	} else if len(roms) > 0 {
		label := "Build games"
		if len(roms) == 1 {
			label = "Build game"
		}
		batch := append([]string(nil), roms...)
		buttons = append(buttons, tbxSheetButton{label: label, primary: true, run: func() { pocketNativeStartBuild(batch) }})
	}
	buttons = append(buttons, tbxSheetButton{label: "Close"})
	tbxOpenSheet(appConfig, tbxSheetSpec{
		title:    "Build 3DS games",
		subtitle: "Pocket Native on this PC",
		body:     sb.String(),
		buttons:  buttons,
		tall:     true,
	})
}
