package main

// portmaster_binbash.go — a real /bin/bash for PortMaster and its ports, in
// their own mount namespace, on a TrimUI whose /bin/bash is BusyBox or absent.
//
// JukaHub runs PortMaster's launcher and every port script under a real bash
// (portmaster_runtime.go), but a script that PortMaster or a port starts by
// its own `#!/bin/bash` line is handed by the kernel to /bin/bash itself. On
// a stock Brick that is BusyBox's sh or nothing at all, and such a script
// dies at its first bash array:
// PortMaster's device_info.txt when it is run rather than sourced,
// WestonPack's westonwrap.sh, a port's own helper scripts, and every script
// the firmware's Ports launcher starts. Custom firmwares fix this by
// replacing /bin/bash on the root file system; JukaHub leaves the firmware as
// it is and changes only what one launch sees:
//
//   - the launch starts in a mount namespace of its own (CLONE_NEWNS, as
//     RetroArch on the private glibc does: ra_glibc.go);
//   - its first program, a setup script, binds the firmware's /bin read-only
//     at a spare folder and then binds, read-only, over /bin a folder in tmpfs
//     that holds for every entry of the firmware's /bin a link to it in that
//     spare folder — so sh, ls, mount… stay the very same programs — plus
//     `bash`, a link to the bash this launch already uses (Ubuntu's on the
//     private glibc, through its wrapper, or a real bash the firmware has
//     elsewhere);
//   - then the launch's own command runs. The mounts end with its last process.
//
// A file cannot simply be bound over /bin/bash: there it is a link to busybox
// (a bind follows it and would cover busybox itself) or no file at all. Both
// binds are read-only, so nothing a launch writes under /tmp or /bin reaches
// the firmware's /bin. JukaHub never empties or replaces a folder once made
// (a new one gets a new name); one a port deletes through its /tmp path
// breaks only that launch's /bin, and the next launch makes a new one.
//
// The same namespace gives a port the one other thing its script may start and
// the firmware lacks: /usr/bin/retroarch, with the firmware's own /usr/bin
// entries kept beside it (portmaster_retroarch.go says why, and which binary).
// A cover is one folder treated this way; folders that are the same folder
// after their links (a merged /usr) get one cover with both additions, since a
// second bind over the same folder would undo the first.
//
// The setup script is named `sh` and gets JukaHub's mount namespace through
// the environment, so whatever names a running child after its arguments
// (Close all, Verified on this device) still finds the port's script.
//
// Whatever fails — no namespace, no mount program, a bind — the launch runs as
// it did before, and its log (data/gamediag/ports/<script>.log) says so. The
// Custom setting portBinBash: "off" turns the bash cover off, portRetroArch:
// "off" the RetroArch one.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// pmBinBashKey is the Custom setting: "auto" (default) or "off".
	pmBinBashKey = "portBinBash"
	// pmBinBashSystem is the path a script's `#!/bin/bash` line names.
	pmBinBashSystem = "/bin/bash"
	// pmNsHostEnv hands the setup script JukaHub's mount namespace; the script
	// removes it before the launch's command runs.
	pmNsHostEnv = "JUKAHUB_NS_HOST"
)

// pmBinBashOff reads the portBinBash setting.
func pmBinBashOff(config *Config) bool {
	if config == nil {
		return false
	}
	v, ok := customString(config.Variables.Custom, pmBinBashKey)
	return ok && strings.EqualFold(strings.TrimSpace(v), "off")
}

// pmBinBashProbe reports whether /bin/bash runs a bash array (the session's
// firmware check, off the main thread), with a note when it does not.
func pmBinBashProbe(ctx context.Context, env []string, c pmRuntimeCheck) (bool, string) {
	if c.BashOK && c.BashPath == pmBinBashSystem {
		return true, ""
	}
	if c.BashGood == pmBinBashSystem {
		return true, ""
	}
	if _, err := os.Lstat(pmBinBashSystem); err != nil {
		return false, pmBinBashSystem + " does not exist"
	}
	if !executableFile(pmBinBashSystem) {
		return false, pmBinBashSystem + " is a broken link or not a program"
	}
	if pmBashWorks(ctx, pmBinBashSystem, env) {
		return true, ""
	}
	note := pmBinBashSystem + " is not bash"
	if resolved, err := filepath.EvalSymlinks(pmBinBashSystem); err == nil && resolved != pmBinBashSystem {
		note += " (it is " + resolved + ")"
	}
	return false, note
}

// pmBinBashTarget is the bash to put at /bin/bash for a launch: a real bash
// the firmware has elsewhere, else JukaHub's (Ubuntu's on the private glibc,
// through its wrapper). "" when there is none.
func pmBinBashTarget(c pmRuntimeCheck) string {
	if c.BashGood != "" && c.BashGood != pmBinBashSystem && filepath.IsAbs(c.BashGood) && executableFile(c.BashGood) {
		return c.BashGood
	}
	if d := privateGlibcBashWrapperDir(); d != "" {
		return filepath.Join(d, "bash")
	}
	return ""
}

// pmNsLink is where the farm's entry for one firmware folder entry points.
// Most point at the same name in orig, where the setup script binds the
// firmware's folder. A link with a relative target that climbs out of its
// folder ("../../bin/busybox", common when /bin is usr/bin) would climb out of
// orig instead, so it points at what it reaches from dir: inside dir, that
// file in orig; elsewhere, that path as it is.
func pmNsLink(dir, orig, name, target string) string {
	if target == "" || filepath.IsAbs(target) || !strings.Contains(target, "..") {
		return filepath.Join(orig, name)
	}
	abs := filepath.Clean(filepath.Join(dir, target))
	if rel, err := filepath.Rel(dir, abs); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Join(orig, rel)
	}
	return abs
}

// pmNsEntry is one link a cover puts in place of the firmware folder's own
// entry of that name: bash, retroarch.
type pmNsEntry struct{ name, to string }

// pmNsAsk is one folder a launch must see differently: path is the name a
// script uses, adds what goes in place of the firmware's own entries there,
// and what and desc are the launch log's words for it.
type pmNsAsk struct {
	path string
	adds []pmNsEntry
	what string
	desc string
}

// pmNsBind is one folder of the card a launch sees at a second place, for this
// launch only (gamediag_port_gamedir.go). Writes go to the folder itself.
type pmNsBind struct{ src, dst, what string }

// pmNsCover is one folder of a launch's namespace: the firmware's folder bound
// read-only at orig, the folder of links bound over it, and the log's words.
// adds is used only while the cover is made.
type pmNsCover struct {
	dir, orig, farm string
	adds            []pmNsEntry
	what, desc      string
}

// pmNsFolder is the folder of a device path (/usr/bin/retroarch -> /usr/bin)
// on every host: these are the handheld's paths, and filepath.Dir would read
// them as Windows paths when a test runs on Windows.
func pmNsFolder(file string) string {
	return path.Dir(filepath.ToSlash(file))
}

// pmNsRealDir is a folder with its links followed — the folder a bind over the
// name covers — and whether it is one.
func pmNsRealDir(path string) (string, bool) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil || !filepath.IsAbs(real) || !dirExists(real) {
		return "", false
	}
	return real, true
}

// pmNsGroup sorts the folders a launch wants covered into covers, one per real
// folder: a /bin and /usr/bin that are the same folder after their links (a
// merged /usr) share one cover with both additions, which a second bind over
// the same folder would otherwise undo. real resolves a folder; the notes say
// what could not be covered.
func pmNsGroup(asks []pmNsAsk, real func(string) (string, bool)) ([]pmNsCover, []string) {
	var covers []pmNsCover
	var notes []string
	index := map[string]int{}
	for _, ask := range asks {
		dir, ok := real(ask.path)
		if !ok {
			notes = append(notes, ask.path+" is not a folder on this firmware, so there was nothing to cover there")
			continue
		}
		if i, seen := index[dir]; seen {
			covers[i].adds = append(covers[i].adds, ask.adds...)
			covers[i].what += ", " + ask.what
			covers[i].desc += ", " + ask.desc
			continue
		}
		index[dir] = len(covers)
		covers = append(covers, pmNsCover{dir: dir, adds: ask.adds, what: ask.what, desc: ask.desc})
	}
	return covers, notes
}

// pmNsFolderName is a folder name for a firmware path: /bin is bin, /usr/bin
// is usr-bin.
func pmNsFolderName(path string) string {
	name := strings.Trim(strings.TrimPrefix(filepath.ToSlash(path), "/"), "/")
	if name == "" {
		return "root"
	}
	return strings.ReplaceAll(name, "/", "-")
}

// pmNsAddsName reports whether the additions replace an entry of that name.
func pmNsAddsName(adds []pmNsEntry, name string) bool {
	for _, a := range adds {
		if a.name == name {
			return true
		}
	}
	return false
}

// pmNsFarm makes (once per firmware folder and additions) the folder to bind
// over cover.dir: a link per entry of the firmware's folder (pmNsLink), with
// the cover's additions in place of the entries they name. The returned cover
// has orig and farm filled in.
func pmNsFarm(c pmNsCover) (pmNsCover, error) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return c, err
	}
	if len(entries) == 0 {
		return c, fmt.Errorf("%s has no entries", c.dir)
	}
	base := filepath.Join(os.TempDir(), pmTmpDirName, "ns")
	orig := filepath.Join(base, "orig-"+pmNsFolderName(c.dir))
	type link struct{ name, to string }
	links := make([]link, 0, len(entries))
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", c.dir, orig)
	for _, a := range c.adds {
		fmt.Fprintf(h, "=%s\x00%s\n", a.name, a.to)
	}
	for _, e := range entries {
		name := e.Name()
		if name == "." || name == ".." || strings.ContainsAny(name, "/\x00") || pmNsAddsName(c.adds, name) {
			continue
		}
		t := ""
		if e.Type()&os.ModeSymlink != 0 {
			t, _ = os.Readlink(filepath.Join(c.dir, name))
		}
		to := pmNsLink(c.dir, orig, name, t)
		links = append(links, link{name, to})
		fmt.Fprintf(h, "%s\x00%s\n", name, to)
	}
	key := hex.EncodeToString(h.Sum(nil))[:16]
	c.orig = orig
	if err := os.MkdirAll(orig, 0o755); err != nil {
		return c, err
	}
	farm := filepath.Join(base, "farm-"+key)
	// A folder of this name was renamed into place only after its last link,
	// but a launch may have changed it since: such a one is left alone (a
	// running launch may still see it) and a new one is made beside it.
	if !pmNsFarmComplete(farm, c.adds, len(links)) {
		if _, err := os.Lstat(farm); err == nil {
			farm = fmt.Sprintf("%s-%d", farm, time.Now().UnixNano())
		}
		tmp := fmt.Sprintf("%s.tmp-%d", farm, os.Getpid())
		_ = os.RemoveAll(tmp) // only ever a half-made folder of this process
		if err := os.MkdirAll(tmp, 0o755); err != nil {
			return c, err
		}
		for _, l := range links {
			if err := os.Symlink(l.to, filepath.Join(tmp, l.name)); err != nil {
				_ = os.RemoveAll(tmp)
				return c, err
			}
		}
		for _, a := range c.adds {
			if err := os.Symlink(a.to, filepath.Join(tmp, a.name)); err != nil {
				_ = os.RemoveAll(tmp)
				return c, err
			}
		}
		if err := os.Rename(tmp, farm); err != nil {
			_ = os.RemoveAll(tmp)
			return c, err
		}
	}
	c.farm = farm
	return c, nil
}

// pmNsFarmComplete reports a farm folder whose additions name what adds asks
// for and that holds every other link (the entries that were not replaced,
// plus the additions).
func pmNsFarmComplete(farm string, adds []pmNsEntry, entries int) bool {
	if farm == "" {
		return false
	}
	for _, a := range adds {
		to, err := os.Readlink(filepath.Join(farm, a.name))
		if err != nil || to != a.to {
			return false
		}
	}
	list, err := os.ReadDir(farm)
	return err == nil && len(list) == entries+len(adds)
}

// pmNsSetupText is the first program of a launch whose namespace covers
// covers. JukaHub's own mount namespace comes in pmNsHostEnv; the arguments
// are the launch's command. Whatever fails, that command runs, and a folder is
// never left covered by a writable bind.
func pmNsSetupText(mountBin, umountBin, readlinkBin string, covers []pmNsCover, binds ...pmNsBind) string {
	m, u := shellQuote(mountBin), shellQuote(umountBin)
	var whats []string
	for _, c := range covers {
		whats = append(whats, c.what)
	}
	for _, bind := range binds {
		whats = append(whats, bind.what)
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# Written by JukaHub (portmaster_binbash.go, portmaster_retroarch.go): the\n")
	b.WriteString("# first program of a PortMaster launch on a firmware that lacks what its ports\n")
	b.WriteString("# call. In the launch's own mount namespace each folder below is bound read-only\n")
	b.WriteString("# at a spare folder, and a read-only folder of links to it plus what the port\n")
	b.WriteString("# needs is bound over it; then the launch's command runs. Nothing outside the\n")
	b.WriteString("# launch changes, and its mounts end with it.\n")
	b.WriteString("host=\"$" + pmNsHostEnv + "\"\n")
	b.WriteString("unset " + pmNsHostEnv + "\n")
	b.WriteString("ns=$(" + shellQuote(readlinkBin) + " /proc/self/ns/mnt 2>/dev/null)\n")
	b.WriteString("if [ -z \"$host\" ] || [ -z \"$ns\" ] || [ \"$ns\" = \"$host\" ]; then\n")
	b.WriteString("\techo " + shellQuote("jukahub: "+strings.Join(whats, " and ")+" stays the firmware's: the launch has no mount namespace of its own") + " >&2\n")
	b.WriteString("\texec \"$@\"\n")
	b.WriteString("fi\n")
	// The two-argument remount first: BusyBox's one-argument form looks the
	// folder up in /etc/mtab, which a -n bind never entered when that is a
	// file. The one-argument form keeps the mount's other flags, which a
	// kernel may insist on.
	b.WriteString("jh_ro() {\n")
	b.WriteString("\t" + m + " -n -o remount,bind,ro \"$1\" \"$2\" 2>/dev/null || " + m + " -n -o remount,bind,ro \"$2\"\n")
	b.WriteString("}\n")
	for _, c := range covers {
		d, o, f := shellQuote(c.dir), shellQuote(c.orig), shellQuote(c.farm)
		b.WriteString("if " + m + " -n -o bind " + d + " " + o + " && jh_ro " + d + " " + o + "; then\n")
		b.WriteString("\tif " + m + " -n -o bind " + f + " " + d + "; then\n")
		b.WriteString("\t\tif jh_ro " + f + " " + d + "; then\n")
		b.WriteString("\t\t\techo " + shellQuote("jukahub: "+c.what+" is "+c.desc+" for this launch (its own mount namespace)") + " >&2\n")
		b.WriteString("\t\telse\n")
		b.WriteString("\t\t\t" + u + " -n " + d + " 2>/dev/null\n")
		b.WriteString("\t\t\techo " + shellQuote("jukahub: "+c.what+" stays the firmware's: "+c.dir+" could not be made read-only") + " >&2\n")
		b.WriteString("\t\tfi\n")
		b.WriteString("\telse\n")
		b.WriteString("\t\t" + u + " -n " + o + " 2>/dev/null\n")
		b.WriteString("\t\techo " + shellQuote("jukahub: "+c.what+" stays the firmware's: binding over "+c.dir+" failed") + " >&2\n")
		b.WriteString("\tfi\n")
		b.WriteString("else\n")
		b.WriteString("\t" + u + " -n " + o + " 2>/dev/null\n")
		b.WriteString("\techo " + shellQuote("jukahub: "+c.what+" stays the firmware's: binding "+c.dir+" read-only failed") + " >&2\n")
		b.WriteString("fi\n")
	}
	for _, bind := range binds {
		b.WriteString("if " + m + " -n -o bind " + shellQuote(bind.src) + " " + shellQuote(bind.dst) + "; then\n")
		b.WriteString("\techo " + shellQuote("jukahub: "+bind.what+gameDiagPortBoundMark+" for this launch") + " >&2\n")
		b.WriteString("else\n")
		b.WriteString("\techo " + shellQuote("jukahub: "+bind.what+" could not be bound at "+bind.dst) + " >&2\n")
		b.WriteString("fi\n")
	}
	b.WriteString("exec \"$@\"\n")
	return b.String()
}

// pmBinBashWriteSetup writes the setup script as <ns>/binbash-<hash>/sh
// (named after its content, so a script a running launch reads is never
// rewritten).
func pmBinBashWriteSetup(base, text string) (string, error) {
	sum := sha256.Sum256([]byte(text))
	dir := filepath.Join(base, "binbash-"+hex.EncodeToString(sum[:])[:12])
	file := filepath.Join(dir, "sh")
	if old, err := os.ReadFile(file); err == nil && string(old) == text {
		return file, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o755); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return file, nil
}

// pmBinBashCoverAsk is the /bin/bash cover for a launch that has target (a
// real bash) to put there. path is /bin, the folder a bind covers, and not
// /bin/bash itself: pmNsRealDir asks whether ask.path is a folder, so a file
// path here was dropped with "there was nothing to cover there" and the launch
// got no mount namespace at all (report JH-46YAZX).
func pmBinBashCoverAsk(target string) pmNsAsk {
	return pmNsAsk{
		path: pmNsFolder(pmBinBashSystem),
		adds: []pmNsEntry{{name: "bash", to: target}},
		what: pmBinBashSystem,
		desc: "a real bash (" + target + ")",
	}
}

// pmNsPlan is a launch's own mount namespace, prepared. covers is what the
// setup script binds (the launch log already has their words), kept so a test
// can read the plan a launch is actually handed.
type pmNsPlan struct {
	sh, setup, host string
	covers          []pmNsCover
}

// pmBinBashAsk is the /bin/bash cover for a launch, or why it gets none.
func pmBinBashAsk(config *Config, c pmRuntimeCheck) (pmNsAsk, string, bool) {
	if c.BinBashOK {
		return pmNsAsk{}, "", false
	}
	why := setOr(c.BinBashNote, pmBinBashSystem+" is not bash")
	if pmBinBashOff(config) {
		return pmNsAsk{}, why + "; portBinBash is off, so a script's own #!/bin/bash line gets the firmware's", false
	}
	target := pmBinBashTarget(c)
	if target == "" {
		return pmNsAsk{}, why + "; no real bash is installed yet", false
	}
	return pmBinBashCoverAsk(target), why + ", so this launch runs in its own mount namespace where /bin/bash is " + target +
		" (the first line of the output below says whether that worked)", true
}

// pmNsPrepare decides what a PortMaster or port launch must see differently
// from the firmware — a real /bin/bash, and, for a port, /usr/bin/retroarch
// (portmaster_retroarch.go) — and gets the covers and the setup script ready.
// The notes are for the launch log (none when nothing was needed); a nil plan
// leaves the launch as it is. Main thread.
// pmRuntimeAppliesFn and pmRuntimeSnapshotFn are pmRuntimeApplies and
// pmRuntimeSnapshot for the tests: a launch's planning is gated on the device
// and fed by its probe, so a test on another host says what the handheld would,
// as raGetCardFn does for the card's RetroArch.
var (
	pmRuntimeAppliesFn  = pmRuntimeApplies
	pmRuntimeSnapshotFn = pmRuntimeSnapshot
)

func pmNsPrepare(config *Config, wantRetroArch bool, binds ...pmNsBind) (*pmNsPlan, []string) {
	if !pmRuntimeAppliesFn() {
		return nil, nil
	}
	return pmNsPrepareFor(config, wantRetroArch, pmRuntimeSnapshotFn(), binds...)
}

// pmNsPrepareFor is the planning pmNsPrepare does, with the firmware's answers
// given by the caller: no platform gate and no probe of its own, so a test can
// drive the real covers with a handheld's answers (its /bin/bash is BusyBox's,
// its /usr/bin/retroarch is missing) on any host that has the folders.
func pmNsPrepareFor(config *Config, wantRetroArch bool, c pmRuntimeCheck, binds ...pmNsBind) (*pmNsPlan, []string) {
	var notes []string
	var asks []pmNsAsk
	add := func(a pmNsAsk, why string, ok bool) {
		if ok {
			asks = append(asks, a)
		}
		if why != "" {
			notes = append(notes, why)
		}
	}
	if c.Done {
		add(pmBinBashAsk(config, c))
	}
	if wantRetroArch {
		add(portRetroArchAsk(config))
	}
	if len(asks) == 0 && len(binds) == 0 {
		return nil, notes
	}
	covers, groupNotes := pmNsGroup(asks, pmNsRealDir)
	notes = append(notes, groupNotes...)
	var made []pmNsCover
	for _, cov := range covers {
		done, err := pmNsFarm(cov)
		if err != nil {
			logWarn("portmaster", "%s stays the firmware's for this launch: %v", cov.what, err)
			notes = append(notes, "JukaHub could not prepare "+cov.dir+": "+err.Error())
			continue
		}
		made = append(made, done)
	}
	if len(made) == 0 && len(binds) == 0 {
		return nil, notes
	}
	plan, err := pmNsMake(made, binds...)
	if err != nil {
		logWarn("portmaster", "the launch keeps the firmware's folders: %v", err)
		return nil, append(notes, "JukaHub could not give this launch its own mount namespace: "+err.Error())
	}
	return plan, notes
}

// pmNsMake writes the setup script that makes the covers and returns the plan
// that starts a launch through it (apply).
func pmNsMake(covers []pmNsCover, binds ...pmNsBind) (*pmNsPlan, error) {
	if len(covers) == 0 && len(binds) == 0 {
		return nil, errors.New("nothing to cover")
	}
	host, err := os.Readlink("/proc/self/ns/mnt")
	if err != nil || host == "" {
		return nil, errors.New("this system does not show mount namespaces")
	}
	sh, mountBin, umountBin, readlinkBin := raGlibcTool("sh"), raGlibcTool("mount"), raGlibcTool("umount"), raGlibcTool("readlink")
	if sh == "" || mountBin == "" || umountBin == "" || readlinkBin == "" {
		return nil, errors.New("the firmware has no sh, mount, umount or readlink program")
	}
	if !raGlibcNamespaceOK() {
		return nil, errors.New("a launch cannot have a mount namespace of its own here")
	}
	base := filepath.Join(os.TempDir(), pmTmpDirName, "ns")
	setup, err := pmBinBashWriteSetup(base, pmNsSetupText(mountBin, umountBin, readlinkBin, covers, binds...))
	if err != nil {
		return nil, fmt.Errorf("writing the setup script: %w", err)
	}
	return &pmNsPlan{sh: sh, setup: setup, host: host, covers: covers}, nil
}

// apply makes cmd start in a mount namespace of its own through the setup
// script. It runs last, after screenChildGroupConfigure (which reads the
// command as it was) and just before the start; a nil plan does nothing.
func (p *pmNsPlan) apply(cmd *exec.Cmd) {
	if p == nil || cmd == nil || cmd.Process != nil || cmd.Err != nil || cmd.Path == "" || len(cmd.Args) == 0 {
		return
	}
	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	if !raGlibcNamespace(cmd) {
		return
	}
	cmd.Env = append(pmEnvDrop(env, pmNsHostEnv), pmNsHostEnv+"="+p.host)
	cmd.Args = append([]string{"sh", p.setup, cmd.Path}, cmd.Args[1:]...)
	cmd.Path = p.sh
}
