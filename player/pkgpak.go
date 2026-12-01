package main

// pkgpak.go lets the Packages store install NextUI / NX Redux / MinUI paks on
// the stock OS.
//
// A pak is a folder named <Name>.pak with a launch.sh, usually under
// Tools/<platform>/. It is not a stock-OS app: it has no config.json, and its
// launch.sh expects the variables NextUI's launcher exports (SDCARD_PATH,
// PLATFORM, USERDATA_PATH, LOGS_PATH, …) and its own bin/<platform> folder on
// PATH. Most community paks ship every program they need (their own
// minui-list, minui-presenter, jq, …), so with that environment they run on
// the stock OS too, which has the same glibc and the same kernel as NextUI.
//
// pkgAdaptPaks makes such a folder an app the stock launcher lists: the pak's
// launch.sh moves to launch.pak.sh, a small launch.sh sets the NextUI
// environment and starts it, and a config.json names the app. pkgPublishApps
// (pkgapps.go) then copies it into Apps like any other app, and the Run button
// of the Packages screen starts the same wrapper.
//
// Not touched: emulator paks (Emus/), paks for another platform folder
// (tg5050 on a Smart Pro), and a folder that already has a config.json.

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// pkgPakSource is a pak's own launch.sh after adaptation.
const pkgPakSource = "launch.pak.sh"

// pkgPakWrapperMark is on the wrapper's second line, so an adapted pak is
// recognised and never wrapped twice.
const pkgPakWrapperMark = "# jukahub-pak-wrapper"

// pkgPakMaxDepth bounds the search: Tools/tg5040/Name.pak is three folders
// down, and a package that ships a folder of ROMs cannot stall the install.
const (
	pkgPakMaxDepth   = 5
	pkgPakMaxEntries = 6000
)

// pkgPakPlatforms are the platform folder names a pak archive may carry
// (NextUI, MinUI and the other MinUI family OSes). A .pakz holds the tree of
// every device it supports, so Tools/h700 next to Tools/tg5040 is common; a
// name missing here is still caught by the Tools/ rule in pkgAdaptPaks, which
// leaves every folder under Tools/ that is not this device's alone.
var pkgPakPlatforms = map[string]bool{
	"tg5040": true, "tg5050": true, "tg3040": true, "tg4040": true,
	"rg35xxplus": true, "rg35xx": true, "rg40xxh": true, "rg40xxv": true,
	"rgcubexx": true, "miyoomini": true, "my282": true, "my285": true,
	"my355": true, "m17": true, "gkdpixel": true, "zero28": true,
	"magicmini": true, "h700": true, "rgb30": true, "trimuismart": true,
}

// pkgPakPlatformDir reports whether the platform folder name dir is this
// device's own. The Brick's old name tg3040 is the same device as tg5040, so
// a pak still filed under it counts here.
func pkgPakPlatformDir(dir, platform string) bool {
	if dir == platform {
		return true
	}
	return dir == "tg3040" && platform == "tg5040"
}

// pkgPakEnv is the NextUI platform folder ("tg5040", "tg5050") and DEVICE
// value ("smartpro", "brick", "brickpro", or "" when unknown) for this model.
// A variable so a test can name either without a handheld.
var pkgPakEnv = func() (platform, device string) {
	model := ppssppDevice()
	platform, _ = ppssppPlatformFor(model)
	if platform == "" {
		platform = "tg5040"
	}
	return platform, nextuiDeviceName(model)
}

// pkgPakWrapper is the launch.sh that replaces a pak's own. It sets what
// NextUI's launcher exports (the same values as nextuiChildEnv), keeping any
// value already set, then runs the pak from its own folder.
func pkgPakWrapper(platform, device string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n" + pkgPakWrapperMark + " — runs a NextUI / NX Redux pak on the stock OS; the pak's own script is " + pkgPakSource + "\n")
	b.WriteString("SDCARD_PATH=\"${SDCARD_PATH:-/mnt/SDCARD}\"\n")
	b.WriteString("PLATFORM=\"${PLATFORM:-" + platform + "}\"\n")
	if device != "" {
		b.WriteString("DEVICE=\"${DEVICE:-" + device + "}\"\n")
		b.WriteString("export DEVICE\n")
	}
	b.WriteString("SYSTEM_PATH=\"${SYSTEM_PATH:-$SDCARD_PATH/.system/$PLATFORM}\"\n")
	b.WriteString("USERDATA_PATH=\"${USERDATA_PATH:-$SDCARD_PATH/.userdata/$PLATFORM}\"\n")
	b.WriteString("SHARED_USERDATA_PATH=\"${SHARED_USERDATA_PATH:-$SDCARD_PATH/.userdata/shared}\"\n")
	b.WriteString("LOGS_PATH=\"${LOGS_PATH:-$USERDATA_PATH/logs}\"\n")
	b.WriteString("BIOS_PATH=\"${BIOS_PATH:-$SDCARD_PATH/Bios}\"\n")
	b.WriteString("ROMS_PATH=\"${ROMS_PATH:-$SDCARD_PATH/Roms}\"\n")
	b.WriteString("SAVES_PATH=\"${SAVES_PATH:-$SDCARD_PATH/Saves}\"\n")
	b.WriteString("CORES_PATH=\"${CORES_PATH:-$SYSTEM_PATH/cores}\"\n")
	b.WriteString("export SDCARD_PATH PLATFORM SYSTEM_PATH USERDATA_PATH SHARED_USERDATA_PATH LOGS_PATH BIOS_PATH ROMS_PATH SAVES_PATH CORES_PATH\n")
	b.WriteString("mkdir -p \"$LOGS_PATH\" \"$SHARED_USERDATA_PATH\" 2>/dev/null\n")
	b.WriteString("export HOME=\"$USERDATA_PATH\"\n")
	b.WriteString("PAK_DIR=\"$(cd \"$(dirname \"$0\")\" && pwd)\"\n")
	b.WriteString("export PATH=\"$PAK_DIR/bin/$PLATFORM:$PAK_DIR/bin:$SYSTEM_PATH/bin:$PATH\"\n")
	b.WriteString("export LD_LIBRARY_PATH=\"$PAK_DIR/lib/$PLATFORM:$PAK_DIR/lib:$SYSTEM_PATH/lib:$LD_LIBRARY_PATH\"\n")
	b.WriteString("cd \"$PAK_DIR\" || exit 1\n")
	b.WriteString("exec \"$PAK_DIR/" + pkgPakSource + "\" \"$@\"\n")
	return b.String()
}

// pkgPakMeta is the part of a pak's pak.json the store reads.
type pkgPakMeta struct {
	Name      string   `json:"name"`
	Platforms []string `json:"platforms"`
}

// pkgReadPakMeta reads dir/pak.json; a pak without one (or with a damaged
// one) has no name and no platform list.
func pkgReadPakMeta(dir string) pkgPakMeta {
	var m pkgPakMeta
	if raw, err := os.ReadFile(filepath.Join(dir, "pak.json")); err == nil && len(raw) < 1<<20 {
		if json.Unmarshal(raw, &m) != nil {
			m = pkgPakMeta{}
		}
	}
	m.Name = strings.TrimSpace(m.Name)
	return m
}

// pkgPakSupports reports whether a pak's platform list (empty: not stated)
// names platform. The Brick's old name tg3040 counts as tg5040.
func (m pkgPakMeta) supports(platform string) bool {
	if len(m.Platforms) == 0 {
		return true
	}
	for _, p := range m.Platforms {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == platform || (p == "tg3040" && platform == "tg5040") {
			return true
		}
	}
	return false
}

// pkgPakLabel is the name a pak shows in Apps: its pak.json name, else the
// folder name without .pak.
func pkgPakLabel(dir string) string {
	if n := pkgReadPakMeta(dir).Name; n != "" {
		return n
	}
	name := filepath.Base(dir)
	if strings.EqualFold(filepath.Ext(name), ".pak") {
		name = name[:len(name)-len(".pak")]
	}
	return name
}

// pkgAdaptPaks turns the NextUI paks inside one unpacked package into stock
// apps (see the file comment) and returns their paths relative to pkgDir.
// A pak already adapted is left as it is, so running it again is harmless.
func pkgAdaptPaks(pkgDir string) []string {
	platform, device := pkgPakEnv()
	var adapted []string
	// Many paks (josegonzalez's, for one) are zipped with the pak's own files
	// at the top, to be unpacked into <Name>.pak: the package folder is the
	// pak. Some of those (Boombrick, SideB) ship no pak.json at all, so the
	// launcher script, not the manifest, is what says the folder is a pak.
	if _, err := os.Stat(filepath.Join(pkgDir, "launch.sh")); err == nil {
		if pkgAdaptPak(pkgDir, platform, device) {
			adapted = append(adapted, ".")
			return adapted
		}
		if _, err := os.Stat(filepath.Join(pkgDir, "pak.json")); err == nil {
			// A root pak.json that says other platforms: its trees are not
			// for this device, so nothing below it is adapted.
			return adapted
		}
	}
	entries := 0
	_ = filepath.WalkDir(pkgDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		entries++
		if entries > pkgPakMaxEntries {
			return filepath.SkipAll
		}
		if !d.IsDir() || p == pkgDir {
			return nil
		}
		rel, rerr := filepath.Rel(pkgDir, p)
		if rerr != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) > pkgPakMaxDepth {
			return filepath.SkipDir
		}
		name := strings.ToLower(d.Name())
		if pkgLaunchSkipDirs[name] || strings.HasPrefix(name, ".") {
			return filepath.SkipDir
		}
		if pkgPakPlatforms[name] && !pkgPakPlatformDir(name, platform) {
			return filepath.SkipDir
		}
		// Tools/<platform>/ is the one place a pak lives in a .pakz, so a
		// folder there that is not this device's (h700, trimuismart, a
		// platform newer than this list) is another device's pak.
		if len(parts) == 2 && strings.EqualFold(parts[0], "Tools") &&
			!strings.EqualFold(filepath.Ext(name), ".pak") && !pkgPakPlatformDir(name, platform) {
			return filepath.SkipDir
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".pak") {
			return nil
		}
		if pkgAdaptPak(p, platform, device) {
			adapted = append(adapted, rel)
		}
		return filepath.SkipDir // a pak holds no further paks
	})
	return adapted
}

// pkgAdaptPak wraps one pak folder; it reports whether the folder is an app
// afterwards because of this call.
func pkgAdaptPak(dir, platform, device string) bool {
	launch := filepath.Join(dir, "launch.sh")
	st, err := os.Lstat(launch)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err == nil {
		return false // already a stock app
	}
	if !pkgReadPakMeta(dir).supports(platform) {
		return false // built for another platform
	}
	raw, err := os.ReadFile(launch)
	if err != nil {
		return false
	}
	if strings.Contains(string(raw), pkgPakWrapperMark) {
		return false // adapted before
	}
	src := filepath.Join(dir, pkgPakSource)
	if err := os.Rename(launch, src); err != nil {
		return false
	}
	_ = os.Chmod(src, 0o755)
	if err := os.WriteFile(launch, []byte(pkgPakWrapper(platform, device)), 0o755); err != nil {
		_ = os.Rename(src, launch)
		return false
	}
	_ = os.Chmod(launch, 0o755)
	cfg, _ := json.Marshal(map[string]string{"label": pkgPakLabel(dir), "launch": "launch.sh"})
	if err := os.WriteFile(filepath.Join(dir, "config.json"), append(cfg, '\n'), 0o644); err != nil {
		_ = os.Remove(launch)
		_ = os.Rename(src, launch)
		return false
	}
	return true
}

// pkgFindPakApps lists the adapted paks inside pkgDir (relative paths), for
// pkgFindStockApps: a pak sits under Tools/<platform>/, deeper than the
// folders that function looks in.
func pkgFindPakApps(pkgDir string) []string {
	var found []string
	if raw, err := os.ReadFile(filepath.Join(pkgDir, "launch.sh")); err == nil &&
		strings.Contains(string(raw), pkgPakWrapperMark) {
		return []string{"."} // the package is one pak (pkgAdaptPaks)
	}
	entries := 0
	_ = filepath.WalkDir(pkgDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		entries++
		if entries > pkgPakMaxEntries {
			return filepath.SkipAll
		}
		if !d.IsDir() || p == pkgDir {
			return nil
		}
		rel, rerr := filepath.Rel(pkgDir, p)
		if rerr != nil {
			return nil
		}
		if len(strings.Split(filepath.ToSlash(rel), "/")) > pkgPakMaxDepth {
			return filepath.SkipDir
		}
		name := strings.ToLower(d.Name())
		if pkgLaunchSkipDirs[name] || strings.HasPrefix(name, ".") {
			return filepath.SkipDir
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".pak") {
			return nil
		}
		if raw, err := os.ReadFile(filepath.Join(p, "launch.sh")); err == nil &&
			strings.Contains(string(raw), pkgPakWrapperMark) {
			found = append(found, rel)
		}
		return filepath.SkipDir
	})
	return found
}
