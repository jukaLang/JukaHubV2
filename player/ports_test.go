package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestPortsRowNameWidthReservesChipAndStatus is the Ports row's layout
// contract: the title budget plus the chip, its gap and the right-aligned
// status exactly fill the row. It used to measure the full title, so a long
// port name painted through the chip and status and off the card.
func TestPortsRowNameWidthReservesChipAndStatus(t *testing.T) {
	cases := []struct {
		name                  string
		rowW, badgeW, statusW int32
		want                  int32
	}{
		{name: "name only", rowW: 400, want: 368},
		{name: "status", rowW: 400, statusW: 70, want: 298},
		{name: "chip and status", rowW: 400, badgeW: 48, statusW: 70, want: 242},
		{name: "narrow row floors at zero", rowW: 40, badgeW: 48, statusW: 70, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := portsRowNameWidth(tc.rowW, tc.badgeW, tc.statusW)
			if got != tc.want {
				t.Fatalf("portsRowNameWidth(%d, %d, %d) = %d, want %d",
					tc.rowW, tc.badgeW, tc.statusW, got, tc.want)
			}
			if got > 0 {
				fill := got + 32 + tc.statusW
				if tc.badgeW > 0 {
					fill += tc.badgeW + 8
				}
				if fill != tc.rowW {
					t.Fatalf("title + status + chip fill %d px of a %d px row", fill, tc.rowW)
				}
			}
		})
	}
}

// TestMinecraftPortsAndCopyPlan covers the Minecraft screen's logic
// (minecraft.go, minecraft_peer.go): PortMaster's catalogue in both of its
// layouts, which port a name belongs to, the port's start files, and the file
// list a PC offers a handheld — never outside versions/, libraries/, assets/.
func TestMinecraftPortsAndCopyPlan(t *testing.T) {
	dict := `{"ports": {"minecraft.zip": {"attr": {"title": "Minecraft"}, "source": {"md5": "0123456789abcdef0123456789abcdef"}},
		"minecraftforgepack.zip": {"attr": {"title": "Minecraft Forge Pack"}},
		"classicube.zip": {"name": "classicube.zip", "attr": {"title": "ClassiCube"}, "url": "https://example.org/classicube.zip"},
		"evil.zip": {"name": "../evil.zip", "attr": {"title": "Luanti"}}},
		"utils": {"luanti.zip": {"attr": {"title": "Luanti"}}}}`
	list := `{"ports": [{"name": "luanti.zip", "attr": {"title": "Luanti"}, "download_url": "http://insecure/luanti.zip"},
		{"name": "mineclonia.zip", "attr": {"title": "Mineclonia"}}]}`
	entries := mcParsePortsCatalog([]byte(dict))
	if len(entries) != 3 {
		t.Fatalf("dict layout: %d entries, want 3 (no path names, no utils): %+v", len(entries), entries)
	}
	java, ok := mcCatalogFind(entries, mcPortJava)
	if !ok || java.Zip != "minecraft.zip" || java.MD5 == "" || java.URL != mcPortDownloadBase+"minecraft.zip" {
		t.Fatalf("java port = %+v, %v", java, ok)
	}
	if cc, ok := mcCatalogFind(entries, mcPortClassiCube); !ok || cc.URL != "https://example.org/classicube.zip" {
		t.Fatalf("classicube = %+v, %v", cc, ok)
	}
	if lu, ok := mcCatalogFind(mcParsePortsCatalog([]byte(list)), mcPortLuanti); !ok || lu.Zip != "mineclonia.zip" {
		t.Fatalf("luanti (the http entry is dropped) = %+v, %v", lu, ok)
	}
	for name, want := range map[string]mcPortKind{"Minecraft": mcPortJava, "minecraft-java": mcPortJava,
		"ClassiCube": mcPortClassiCube, "Minetest": mcPortLuanti, "Luanti": mcPortLuanti} {
		if !mcPortMatches(want, name) {
			t.Errorf("%q does not match kind %d", name, want)
		}
	}
	for _, name := range []string{"Minecraft Classic", "Minecraft Dungeons", "minecraft pi edition", "ClassiCube"} {
		if mcPortMatches(mcPortJava, name) {
			t.Errorf("%q matched the Java port", name)
		}
	}
	starts := []string{"1.12.2", "1.7.10-Forge", "1.16.5-Fabric"}
	for v, want := range map[string]string{"1.12.2": "1.12.2", "1.7.10-Forge10.13.4.1614-1.7.10": "1.7.10-Forge",
		"1.16.5-fabric-0.14": "1.16.5-Fabric", "1.12.2-forge-14.23": "", "1.20.1": ""} {
		if got := mcStartFor(starts, v); got != want {
			t.Errorf("mcStartFor(%q) = %q, want %q", v, got, want)
		}
	}

	for _, rel := range []string{"../x", "versions/../launcher_accounts.json", "/etc/passwd", "launcher_accounts.json",
		"saves/w/level.dat", `versions\a`, "assets/objects/", "versions/a//b", "C:/x"} {
		if _, ok := mcPeerFileAllowed(rel); ok {
			t.Errorf("mcPeerFileAllowed(%q) allowed", rel)
		}
	}
	if got := mcMavenPath("org.lwjgl:lwjgl:3.3.1:natives-linux@zip"); got != "org/lwjgl/lwjgl/3.3.1/lwjgl-3.3.1-natives-linux.zip" {
		t.Errorf("maven path = %q", got)
	}
	if mcMavenPath("a:../b:1") != "" || mcLibAllowed([]mcRule{{Action: "allow", OS: &struct {
		Name string `json:"name"`
	}{Name: "osx"}}}) {
		t.Error("a bad maven name or an osx-only library got through")
	}

	// A Forge version built on 1.12.2, with one asset; the account file
	// beside it must never enter the plan.
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("launcher_accounts.json", "secret")
	write("versions/1.12.2/1.12.2.json", `{"id":"1.12.2","assetIndex":{"id":"1.12"},
		"libraries":[{"name":"com.mojang:a:1","downloads":{"artifact":{"path":"com/mojang/a/1/a-1.jar","sha1":"`+strings.Repeat("a", 40)+`","size":3}}},
		{"name":"x:mac:1","rules":[{"action":"allow","os":{"name":"osx"}}]},
		{"name":"org.lwjgl:lwjgl:3:natives-linux"}]}`)
	write("versions/1.12.2/1.12.2.jar", "jar")
	write("versions/forge/forge.json", `{"id":"forge","inheritsFrom":"1.12.2","libraries":[{"name":"net.minecraftforge:forge:1"}]}`)
	write("libraries/com/mojang/a/1/a-1.jar", "abc")
	write("libraries/net/minecraftforge/forge/1/forge-1.jar", "f")
	hash := strings.Repeat("b", 40)
	write("assets/indexes/1.12.json", `{"objects":{"x.ogg":{"hash":"`+hash+`","size":2},"y":{"hash":"../../x","size":1}}}`)
	write("assets/objects/bb/"+hash, "ok")
	plan, err := mcBuildPlan(root, "forge")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range plan.Files {
		got[f.Path] = f.SHA1
	}
	for _, want := range []string{"versions/forge/forge.json", "versions/1.12.2/1.12.2.json", "versions/1.12.2/1.12.2.jar",
		"libraries/net/minecraftforge/forge/1/forge-1.jar", "libraries/com/mojang/a/1/a-1.jar",
		"assets/indexes/1.12.json", "assets/objects/bb/" + hash} {
		if _, ok := got[want]; !ok {
			t.Errorf("plan lacks %s (has %v)", want, got)
		}
	}
	if len(plan.Files) != 7 || plan.Missing != 0 || got["assets/objects/bb/"+hash] != hash || got["libraries/com/mojang/a/1/a-1.jar"] == "" {
		t.Errorf("plan = %+v", plan.Files)
	}
	if _, err := mcBuildPlan(root, "../versions"); err == nil {
		t.Error("a path as version id was accepted")
	}
	for _, name := range []string{"COM1", "con.json", "NUL", "lpt9.txt", "CONIN$", "1.12.", "a "} {
		if mcSafeName(name) {
			t.Errorf("mcSafeName(%q) accepted a name Windows treats specially", name)
		}
	}
	if got := mcStartFor([]string{"1.12"}, "1.12.2"); got != "" {
		t.Errorf("start 1.12 fitted version 1.12.2 (%q)", got)
	}
	if got := mcStartForVersion(starts, mcPeerVersion{ID: "fabric-loader-0.14-1.16.5", Inherits: "1.16.5"}); got != "1.16.5-Fabric" {
		t.Errorf("Fabric profile start = %q", got)
	}
	// The version's json is copied last: it is what marks the version present.
	ordered := mcCopyOrder(plan.Files, "forge")
	if last := ordered[len(ordered)-1].Path; last != "versions/forge/forge.json" || len(ordered) != len(plan.Files) {
		t.Errorf("copy order ends with %q (%d of %d files)", last, len(ordered), len(plan.Files))
	}
}

// TestPortManifestParsing reads the two port.json formats PortMaster has
// shipped (format 2 with nulls, format 4 with lists), the md5 harbourmaster
// records for an installed port, and a port's gameinfo.xml.
func TestPortManifestParsing(t *testing.T) {
	v2 := `{"version": 2, "name": "2048.zip", "items": ["2048.sh", "2048/"], "items_opt": null,
	 "attr": {"title": "2048", "porter": "Christian_Haitian", "runtime": null, "inst": "Ready to run.", "arch": ["aarch64"]}}`
	m, ok := parsePortJSON([]byte(v2))
	if !ok || m.Zip != "2048.zip" || m.Title != "2048" || len(m.Items) != 2 || m.ItemsOpt != nil ||
		m.Runtime != nil || len(m.Porters) != 1 || m.Inst != "Ready to run." || m.MD5 != "" {
		t.Fatalf("format 2: %+v ok=%v", m, ok)
	}
	v4 := "\ufeff" + `{"version": 4, "name": "defblade.zip", "items": ["Defblade.sh", "defblade"], "items_opt": [],
	 "attr": {"title": "Defender's Blade", "porter": ["Cebion"], "runtime": ["mono-6.12.0.122-aarch64.squashfs"]},
	 "status": {"md5": "0123456789abcdef0123456789abcdef", "status": "Installed"}}`
	m, ok = parsePortJSON([]byte(v4))
	if !ok || m.Title != "Defender's Blade" || len(m.Runtime) != 1 || m.MD5 != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("format 4: %+v ok=%v", m, ok)
	}
	if !portUpdateAvailable(m, mcCatalogEntry{MD5: "ffffffffffffffffffffffffffffffff"}) ||
		portUpdateAvailable(m, mcCatalogEntry{MD5: strings.ToUpper(m.MD5)}) || portUpdateAvailable(portMeta{}, mcCatalogEntry{MD5: m.MD5}) {
		t.Fatal("an update needs two different known md5s")
	}
	if _, ok := parsePortJSON([]byte(`[1,2]`)); ok {
		t.Fatal("a list is not a manifest")
	}
	xml := `<?xml version="1.0"?><gameList>
	 <game><path>./Other.sh</path><name>Other</name></game>
	 <game><path>./Defblade.sh</path><name>Defender's Blade</name><desc>Hack and slash</desc><image>./defblade/screenshot.jpg</image></game>
	</gameList>`
	name, desc, pic := parsePortGameInfo([]byte(xml), "/mnt/SDCARD/Roms/PORTS/Defblade.sh")
	if name != "Defender's Blade" || desc != "Hack and slash" || pic != "./defblade/screenshot.jpg" {
		t.Fatalf("gameinfo: %q %q %q", name, desc, pic)
	}
	if !portVersionNewer("2026.10.18-1234", "2026.9.30") || portVersionNewer("2026.10.18", "2026.10.18") || portVersionNewer("x", "2026.1.1") {
		t.Fatal("portVersionNewer")
	}
}

// TestPortUninstallStaysInPortsFolders is the uninstall's safety rule: only
// the script and plain names from the manifest found directly in a ports
// folder are deleted — never a path, "..", PortMaster or a ports folder.
func TestPortUninstallStaysInPortsFolders(t *testing.T) {
	card := t.TempDir()
	roms := filepath.Join(card, "Roms", "PORTS")
	data := filepath.Join(card, "Data", "ports")
	for _, d := range []string{filepath.Join(data, "defblade"), filepath.Join(data, "PortMaster"), filepath.Join(card, "Data", "keep"), roms} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(roms, "Defblade.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	meta := portMeta{
		Dir:      filepath.Join(data, "defblade"),
		Items:    []string{"Defblade.sh", "defblade/", "../keep", "PortMaster", "/etc", ".hidden", ""},
		ItemsOpt: []string{"ports"},
	}
	got := portUninstallTargets(script, meta, []string{roms, data})
	want := map[string]bool{filepath.Clean(script): true, filepath.Join(data, "defblade"): true}
	if len(got) != len(want) {
		t.Fatalf("targets = %v", got)
	}
	for _, p := range got {
		if !want[p] {
			t.Fatalf("unexpected target %s in %v", p, got)
		}
	}
}

// TestPortScriptFindsPortMaster follows a port script's own search for
// PortMaster: the fixed folders, then ${XDG_DATA_HOME:-$HOME/.local/share}.
func TestPortScriptFindsPortMaster(t *testing.T) {
	dirs := map[string]bool{}
	isDir := func(p string) bool { return dirs[filepath.ToSlash(p)] }
	env := []string{"HOME=/root"}
	if got := portScriptControlPick(env, isDir); got != portScriptControlFallback {
		t.Fatalf("nothing there: %s", got)
	}
	dirs["/root/.local/share/PortMaster"] = true
	if got := filepath.ToSlash(portScriptControlPick(env, isDir)); got != "/root/.local/share/PortMaster" {
		t.Fatalf("HOME: %s", got)
	}
	env = append(env, "XDG_DATA_HOME=/x")
	dirs["/x/PortMaster"] = true
	if got := filepath.ToSlash(portScriptControlPick(env, isDir)); got != "/x/PortMaster" {
		t.Fatalf("XDG_DATA_HOME: %s", got)
	}
	dirs["/opt/tools/PortMaster"] = true
	if got := filepath.ToSlash(portScriptControlPick(env, isDir)); got != "/opt/tools/PortMaster" {
		t.Fatalf("/opt first: %s", got)
	}
}

func TestStockPortsLauncherFromConfig(t *testing.T) {
	card := t.TempDir()
	emu := filepath.Join(card, "Emus", "PORTS")
	roms := filepath.Join(card, "Roms", "PORTS")
	for _, dir := range []string{emu, roms} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	launcher := filepath.Join(emu, "launch_balanced.sh")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(emu, "config.json"), []byte(`{"launch":"launch_balanced.sh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := portFirmwareLauncher(card, filepath.Join(roms, "Game.sh")); got != launcher {
		t.Fatalf("configured launcher = %q, want %q", got, launcher)
	}
	if got := portFirmwareLauncher(card, filepath.Join(card, "Data", "ports", "Game.sh")); got != "" {
		t.Fatalf("Data/ports was sent through firmware launcher: %q", got)
	}
	if err := os.WriteFile(filepath.Join(emu, "config.json"), []byte(`{"launch":"../../outside.sh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := portFirmwareLauncher(card, filepath.Join(roms, "Game.sh")); got != "" {
		t.Fatalf("unsafe configured launcher accepted: %q", got)
	}
}

func TestInstalledPortNeedsFirmwareGlibc(t *testing.T) {
	port := t.TempDir()
	manifest := []byte(`{"attr":{"arch":["aarch64"],"min_glibc":"2.38"}}`)
	if err := os.WriteFile(filepath.Join(port, "port.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	need := portManifestMinGlibc(port)
	if need != "2.38" {
		t.Fatalf("manifest min_glibc = %q", need)
	}
	arm64 := classifyPort([]string{"aarch64"})
	if got := portCompatWithGlibc(arm64, need, "GLIBC_2.33"); got.State != portCompatNeedsNewerLibc || !portCompatBlocked(got.State) {
		t.Fatalf("old firmware allowed the port: %+v", got)
	}
	if got := portCompatWithGlibc(arm64, need, "GLIBC_2.38"); got.State != portCompatSupported {
		t.Fatalf("compatible firmware refused the port: %+v", got)
	}
}

// A 32-bit ARM build is refused only where the firmware cannot start one.
// JukaHub is a 64-bit program, but the stock TrimUI firmware is built of
// 32-bit ARM programs (its own apps, /usr/trimui/lib, and PortMaster's probe
// declaring DEVICE_HAS_ARMHF="Y"), so an armhf-only port was blocked after
// JukaHub's store had installed it (JH-BX7RA2: Chip n Dale).
func TestPortCompatOnARM32Firmware(t *testing.T) {
	armhf := classifyPort([]string{"armhf"})
	if got := portCompatOnHost(armhf, false); got.State != portCompat32BitOnly || !portCompatBlocked(got.State) {
		t.Fatalf("an armhf port was allowed on a firmware that runs no 32-bit code: %+v", got)
	}
	got := portCompatOnHost(armhf, true)
	if got.State != portCompat32BitARM || portCompatBlocked(got.State) {
		t.Fatalf("an armhf port was refused on a firmware that starts 32-bit ARM programs: %+v", got)
	}
	if badge := portCompatBadge(got.State); badge != "32-bit build" {
		t.Fatalf("badge = %q", badge)
	}
	if !strings.Contains(got.Note, "armhf only") || !strings.Contains(got.Note, "runs 32-bit ARM") {
		t.Fatalf("note = %q, want the arch and why it is allowed", got.Note)
	}
	if x86 := portCompatOnHost(classifyPort([]string{"i386"}), true); !portCompatBlocked(x86.State) {
		t.Fatalf("an x86 build passed on an ARM firmware: %+v", x86)
	}
	if mixed := portCompatOnHost(classifyPort([]string{"armhf", "x86_64"}), true); !portCompatBlocked(mixed.State) {
		t.Fatalf("a mixed armhf/x86 build passed: %+v", mixed)
	}
}

// The library finding says where the library is, and looks for it first: the
// card used to answer "Neither the port's own libs folder nor the firmware has
// it" without looking in either (JH-PFWRRR: Cave Story-evo, libpng16.so.16).
func TestPortLibFindingLooksForTheLibrary(t *testing.T) {
	base := t.TempDir()
	game := filepath.Join(base, "nxengine-evo")
	if err := os.MkdirAll(filepath.Join(game, "libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(base, "Cave Story.sh")
	src := "#!/bin/sh\nGAMEDIR=\"" + filepath.ToSlash(game) + "\"\n./nxengine-evo\n"
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}
	libLine := func(name string) string {
		return "./nxengine-evo: error while loading shared libraries: " + name + ": cannot open shared object file: No such file or directory"
	}

	// A copy in the port's own libs folder: the program could not load what
	// is already there, which is a different cause and a different card.
	present := "libjukahubtestpresent.so.9"
	if err := os.WriteFile(filepath.Join(game, "libs", present), []byte("\x7fELF"), 0o644); err != nil {
		t.Fatal(err)
	}
	issues, _, _ := gameDiagPortLogFindings(nil, []string{libLine(present)}, script)
	if len(issues) != 1 || !strings.Contains(issues[0].Title, "is there") {
		t.Fatalf("issues = %+v, want the library found where it was looked for", issues)
	}
	if !strings.Contains(issues[0].Detail, filepath.Join(game, "libs")) {
		t.Fatalf("detail does not name the folder it was found in: %q", issues[0].Detail)
	}

	// Nowhere: the card names what is missing (its Files line), and it may
	// say the folders do not have it because this is where it looked.
	absent := "libjukahubtestabsent.so.9"
	issues, _, _ = gameDiagPortLogFindings(nil, []string{libLine(absent)}, script)
	if len(issues) != 1 || !strings.Contains(issues[0].Title, "not on this handheld") {
		t.Fatalf("issues = %+v, want the library missing", issues)
	}
	if len(issues[0].Files) != 1 || issues[0].Files[0] != absent {
		t.Fatalf("files = %v, want the library named", issues[0].Files)
	}
	if !strings.Contains(issues[0].Detail, "do not have") {
		t.Fatalf("detail = %q, want the folders it looked in named", issues[0].Detail)
	}
}

// A PortMaster script puts its own libraries in libs.<arch> (libs.aarch64 on
// the Smart Pro, or from the script's ARCH variable). The library finding must
// search there too: it used to look only in libs/ and lib/, so a library the
// port shipped read as missing from the whole handheld (JH-FZSFHY: Morrowind's
// libavcodec.so.58). The test uses its own SONAME so a Linux test host cannot
// already have the library in /usr/lib.
func TestPortLibFindingChecksArchLibFolders(t *testing.T) {
	base := t.TempDir()
	game := filepath.Join(base, "openmw")
	lib := "libjukahubtestcodec.so.58"
	archLib := filepath.Join(game, "libs.aarch64")
	if err := os.MkdirAll(archLib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archLib, lib), []byte("\x7fELF"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(base, "Morrowind.sh")
	src := "#!/bin/sh\nGAMEDIR=\"" + filepath.ToSlash(game) + "\"\nARCH=\"aarch64\"\n" +
		"export LD_LIBRARY_PATH=\"$GAMEDIR/libs.$ARCH:$LD_LIBRARY_PATH\"\n" +
		"\"$GAMEDIR/openmw.$ARCH\"\n"
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}
	line := "./openmw.aarch64: error while loading shared libraries: " + lib +
		": cannot open shared object file: No such file or directory"
	issues, _, _ := gameDiagPortLogFindings(nil, []string{line}, script)
	if len(issues) != 1 || !strings.Contains(issues[0].Title, "is there") {
		t.Fatalf("issues = %+v, want the library found in libs.aarch64", issues)
	}
	full := filepath.Join(archLib, lib)
	if !strings.Contains(issues[0].Detail, archLib) || len(issues[0].Found) != 1 || issues[0].Found[0] != full || len(issues[0].Files) != 0 {
		t.Fatalf("found library = %+v, want %q in the detail and Found, not Missing", issues[0], full)
	}
	// The launch report calls a found library Found, not Missing. (The report
	// scrubs the user part of a host's home folder out of the path.)
	report := launchReportCompose(&launchRecord{Kind: "PortMaster port", Title: "Morrowind"}, "", issues, false)
	if !strings.Contains(report, "   Found   : ") || !strings.Contains(report, filepath.Join("libs.aarch64", lib)) ||
		strings.Contains(report, "   Missing : ") {
		t.Fatalf("report labels the found library wrongly:\n%s", report)
	}

	// The folder is still found when the script works out its architecture
	// at run time and names no literal ARCH value.
	src = "#!/bin/sh\nGAMEDIR=\"" + filepath.ToSlash(game) + "\"\nARCH=$(uname -m)\n" +
		"export LD_LIBRARY_PATH=\"$GAMEDIR/libs.aarch64:$LD_LIBRARY_PATH\"\n\"$GAMEDIR/openmw\"\n"
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}
	issues, _, _ = gameDiagPortLogFindings(nil, []string{line}, script)
	if len(issues) != 1 || !strings.Contains(issues[0].Title, "is there") || !strings.Contains(issues[0].Detail, archLib) {
		t.Fatalf("issues with ARCH from uname = %+v, want %s found in %q", issues, lib, archLib)
	}

	// With the folder really absent, the card still says it is not on the
	// handheld rather than claiming the port could not load it.
	if err := os.RemoveAll(archLib); err != nil {
		t.Fatal(err)
	}
	issues, _, _ = gameDiagPortLogFindings(nil, []string{line}, script)
	if len(issues) != 1 || !strings.Contains(issues[0].Title, "not on this handheld") ||
		len(issues[0].Files) != 1 || issues[0].Files[0] != lib || len(issues[0].Found) != 0 {
		t.Fatalf("issues when libs.aarch64 is gone = %+v, want the library reported missing", issues)
	}
}

// The script's own architecture folder is searched before the runtime's (the
// script's export puts it first after the launch's path), a folder the script
// adds to LD_LIBRARY_PATH is searched, and so is a folder the launch notes say
// the launch put first.
func TestPortLibFindingFollowsScriptLibraryPath(t *testing.T) {
	base := t.TempDir()
	game := filepath.Join(base, "game")
	armhf := filepath.Join(game, "libs.armhf")
	aarch64 := filepath.Join(game, "libs.aarch64")
	gl4es := filepath.Join(game, "gl4es")
	fromNote := filepath.Join(game, "from-note")
	for _, d := range []string{armhf, aarch64, gl4es, fromNote} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lib := "libjukahubtestscriptlib.so.7"
	writeLib := func(dir string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, lib), []byte("\x7fELF"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeLib(armhf)
	writeLib(aarch64)
	script := filepath.Join(base, "Game.sh")
	src := "#!/bin/sh\nGAMEDIR=\"" + filepath.ToSlash(game) + "\"\nARCH=\"armhf\"\n" +
		"export LD_LIBRARY_PATH=\"$GAMEDIR/libs.$ARCH:$GAMEDIR/gl4es:$LD_LIBRARY_PATH\"\n" +
		"\"$GAMEDIR/game\"\n"
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}
	line := "./game: error while loading shared libraries: " + lib +
		": cannot open shared object file: No such file or directory"
	issues, _, _ := gameDiagPortLogFindings(nil, []string{line}, script)
	if len(issues) != 1 || len(issues[0].Found) != 1 || issues[0].Found[0] != filepath.Join(armhf, lib) {
		t.Fatalf("issues = %+v, want the library found first in the script's %q", issues, armhf)
	}

	// Only in a folder the script adds itself (gl4es): still the port's own.
	writeLib(gl4es)
	for _, d := range []string{armhf, aarch64} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}
	issues, _, _ = gameDiagPortLogFindings(nil, []string{line}, script)
	if len(issues) != 1 || len(issues[0].Found) != 1 || issues[0].Found[0] != filepath.Join(gl4es, lib) {
		t.Fatalf("issues = %+v, want the library found in the script's %q", issues, gl4es)
	}

	// Only in a folder the launch notes name (the launch's own LD_LIBRARY_PATH).
	writeLib(fromNote)
	if err := os.RemoveAll(gl4es); err != nil {
		t.Fatal(err)
	}
	notes := []string{"the port's own libraries first on LD_LIBRARY_PATH: " + filepath.ToSlash(fromNote)}
	issues, _, _ = gameDiagPortLogFindings(notes, []string{line}, script)
	if len(issues) != 1 || len(issues[0].Found) != 1 || issues[0].Found[0] != filepath.Join(fromNote, lib) {
		t.Fatalf("issues = %+v, want the library found in the launch's %q", issues, fromNote)
	}
}

// A port that stops at once is explained from what it printed (outside
// text): JukaHub's launch log splits into notes and output, and each known
// failure line lands in its cause — and only there.
func TestPortQuickExitLogFindings(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "SuperTuxKart.log")
	header := "# JukaHub port launch x\n# note: bash: none usable — /bin/bash cannot run bash arrays (BusyBox's sh)\n" + portLogOutputMarker + "\n"
	if err := os.WriteFile(logPath, []byte(header+"Starting\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	portLogNoteEnd(logPath, nil, 2*time.Second, "")
	notes, output := gameDiagPortJukaLog(logPath, time.Time{})
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "bash: none usable") || len(output) == 0 || output[0] != "Starting" {
		t.Fatalf("launch log split: notes %q output %q", notes, output)
	}
	for _, line := range output {
		if strings.Contains(line, "launch ended") {
			t.Fatalf("JukaHub's end line counted as the script's output: %q", output)
		}
	}
	if end := pmLaunchEnd(pmTailLines(logPath, 5)); end != "after 2s (exit status 0)" {
		t.Fatalf("end line: %q", end)
	}
	// PortMaster's own log.txt: pugwash's errors name their cause.
	for _, c := range []struct{ line, want string }{
		{"ImportError: could not find any library for SDL2 (PYSDL2_DLL_PATH: /usr/lib)", "PortMaster's Python could not find SDL2"},
		{`/mnt/SDCARD/Apps/PortMaster/PortMaster/device_info.txt: line 915: syntax error: unexpected "("`, "A PortMaster script ran under BusyBox's sh"},
		{"env: can't execute 'python3': No such file or directory", "PortMaster could not start Python 3"},
		{"KeyError: 'primary_arch'", "PortMaster could not tell what handheld this is"},
		{"SDL_Init failed: kmsdrm not available", "PortMaster's menu could not open the screen"},
		{"Starting PortMaster", ""},
	} {
		var got []string
		for _, is := range pmOwnLogFindings([]string{c.line}) {
			got = append(got, is.Title)
		}
		if strings.Join(got, "|") != c.want {
			t.Errorf("log.txt %q: got %q, want %q", c.line, got, c.want)
		}
	}
	script := "/mnt/SDCARD/Data/ports/SuperTuxKart.sh"
	titles := func(lines ...string) string {
		issues, _, _ := gameDiagPortLogFindings(nil, lines, script)
		var out []string
		for _, is := range issues {
			out = append(out, is.Title)
		}
		return strings.Join(out, "|")
	}
	for _, c := range []struct{ line, want string }{
		{`/mnt/SDCARD/Apps/PortMaster/PortMaster/device_info.txt: line 12: syntax error: unexpected "("`, "It ran under BusyBox's sh, not bash"},
		{`run.sh: 4: Syntax error: "(" unexpected`, "It ran under BusyBox's sh, not bash"},
		{"./supertuxkart: /lib/libc.so.6: version `GLIBC_2.34' not found (required by ./supertuxkart)", "Built for a newer C library than this firmware's"},
		{"./supertuxkart: error while loading shared libraries: libGLESv2.so.2: cannot open shared object file: No such file or directory", "A library it needs is not on this handheld"},
		{"SDL_Init failed: No available video device", "Its graphics did not start"},
		{"line 40:  1234 Killed                  ./supertuxkart", "The system stopped it, likely for memory"},
		{"line 38: ./supertuxkart: not found", "Its game program could not be run"},
		{script + ": line 38: ./supertuxkart: No such file or directory", "Its game program could not be run"},
		{`line 5: 10 / : syntax error: operand expected (error token is "/ ")`, ""},
		{"line 9: gptokeyb: command not found", "Commands this firmware does not have"},
		{"ALC: could not create context", ""},
		{"sh: setterm: not found", ""},
		{"data/level1.pak: not found", ""},
		// PortMaster's own device probe asks for the CPU name; no port needs
		// it (JH-AGE2UH was told only this).
		{"/mnt/SDCARD/Apps/PortMaster/PortMaster/device_info.txt: line 268: lscpu: command not found", ""},
		{"line 3: syntax error near unexpected token `('", ""},
		// PortMaster's TrimUI control.txt was found: its own lines failed
		// (JH-AT4EEE blamed PortMaster for these).
		{"/roms/ports/PortMaster/control.txt: line 9: /mnt/SDCARD/System/etc/ex_config: No such file or directory", ""},
		{"/roms/ports/PortMaster/control.txt: line 25: sdl2imgshow: command not found", ""},
		{"/tmp/jukahub-greenovercast-1.sh: line 18: /roms/ports/PortMaster/control.txt: No such file or directory", "The script did not find PortMaster"},
		{"/roms/ports/PortMaster/control.txt: line 30: /roms/ports/PortMaster/funcs.txt: No such file or directory", "PortMaster is missing some of its own files"},
		{"Credential store could not be read", "Its saved sign-in could not be read"},
		// JH-7RKB39 (Billy Frontier): PortMaster's own cleanup stops its key
		// mapper as the port ends, so that "Killed" line is not the system
		// stopping the game (which segfaulted).
		{"/mnt/SDCARD/Apps/PortMaster/PortMaster/funcs.txt: line 140:  4478 Killed                  $GPTOKEYB \"BillyFrontier.aarch64\" -c \"./billyfrontier.gptk\"", ""},
		{"line 140:  4478 Killed                  /mnt/SDCARD/Apps/PortMaster/PortMaster/gptokeyb game.aarch64", ""},
		// JH-V4AXSJ (Nazi Zombies): a newer PortMaster starts its key mapper as
		// $GPTOKEYB2, and the same cleanup line was read as the system stopping
		// the game, while the port had started and ended with status 0.
		{`/mnt/SDCARD/Apps/PortMaster/PortMaster/funcs.txt: line 140: 17973 Killed                  $GPTOKEYB2 "$BINARY" -c "$GAMEDIR/nzp.ini" > /dev/null`, ""},
		// A script that runs with set -u and reads a variable nothing gave it
		// (JH-ZBPUTA: a port gone after 700 ms with "line 5: $1: unbound
		// variable", and a card that said JukaHub found nothing).
		{script + ": line 5: $1: unbound variable", "A script stopped on a variable that was not set"},
		{"Data/ports/hakux-disc/launch.sh: 5: $1: parameter not set", "A script stopped on a variable that was not set"},
		{"/roms/ports/PortMaster/control.txt: line 30: XDG_DATA_HOME: unbound variable", "A script stopped on a variable that was not set"},
		// A port script started a RetroArch the firmware does not keep where
		// it looks (JH-SGEFJ2: 2048 on a stock Smart Pro, whose card line said
		// JukaHub found no cause).
		{"/mnt/SDCARD/Data/ports/2048.sh: line 55: /usr/bin/retroarch: No such file or directory", "This port needs RetroArch, which this firmware does not have"},
		// BusyBox refuses a bash builtin's option as `file: export: line 75:
		// illegal option -f` (JH-AN6U7W: OldBits Hub's `export -f`), naming a
		// card path that holds a space.
		{`/mnt/SDCARD/Roms/Ports/OldBits Hub.sh: export: line 75: illegal option -f`, "It ran under BusyBox's sh, not bash"},
		{"sh: set: line 9: illegal option -o pipefail", "It ran under BusyBox's sh, not bash"},
		// JH-TCCM73 (OpenMRac): PulseAudio's refused /tmp link is what every
		// launch of an ALSA port prints, and the card named it as the error the
		// port stopped on while its sound was fine.
		{"Failed to symlink /mnt/SDCARD/Data/ports/openmrac/conf//pulse/cbb31434178643835507cffa6b1908eb-runtime to /tmp/pulse-2L9K88eMlGn7: Operation not permitted", ""},
	} {
		if got := titles(c.line); got != c.want {
			t.Errorf("%q: got %q, want %q", c.line, got, c.want)
		}
	}
	if files := gameDiagPortMissingFiles(gameDiagPortDropHarmless([]string{
		"/roms/ports/PortMaster/control.txt: line 9: /mnt/SDCARD/System/etc/ex_config: No such file or directory"})); len(files) != 0 {
		t.Errorf("TRIMUI_EX's ex_config listed as a missing port file: %q", files)
	}
	// Under a working bash a sourced PortMaster file's syntax error is not
	// BusyBox's.
	good := []string{"bash: JukaHub's (Ubuntu's bash on the private glibc 2.39) — /bin/bash cannot run bash arrays"}
	if issues, _, _ := gameDiagPortLogFindings(good, []string{`/x/device_info.txt: line 12: syntax error: unexpected "("`}, script); len(issues) != 0 {
		t.Errorf("BusyBox blamed under a working bash: %+v", issues)
	}
	// The bash note says what JukaHub supplied. A firmware launcher runs the
	// port with its own `/bin/sh`, which that note does not cover, so the
	// port's own script meeting BusyBox is a cause there (JH-AN6U7W).
	busy := script + ": export: line 75: illegal option -f"
	viaFW := append(append([]string(nil), good...), "through the firmware's Ports launcher /mnt/SDCARD/Emus/PORTS/launch_balanced.sh")
	if issues, _, _ := gameDiagPortLogFindings(viaFW, []string{busy}, script); len(issues) != 1 ||
		issues[0].Title != "It ran under BusyBox's sh, not bash" {
		t.Errorf("BusyBox under the firmware launcher: %+v", issues)
	} else if !strings.Contains(issues[0].Detail, "Try it directly") {
		t.Errorf("launcher detail = %q", issues[0].Detail)
	}
	if issues, _, _ := gameDiagPortLogFindings(good, []string{busy}, script); len(issues) != 0 {
		t.Errorf("BusyBox blamed when JukaHub's bash ran the port: %+v", issues)
	}
	if got := gameDiagPortLineFile(`/mnt/SDCARD/Roms/Ports/OldBits Hub.sh: export: line 75: illegal option -f`); got != "/mnt/SDCARD/Roms/Ports/OldBits Hub.sh" {
		t.Errorf("file of a BusyBox builtin error = %q", got)
	}
}

// JH-4P3SMV: Grimvalor's card blamed JukaHub's bash on a launch whose note
// said JukaHub's bash was given and whose output said "/bin/bash is a real
// bash", while the game itself printed a Segmentation fault. A line naming
// the private glibc is the bash failing only when no working bash was given.
func TestPortBashFindingNeedsNoWorkingBash(t *testing.T) {
	notes := []string{"bash: JukaHub's (Ubuntu's bash on the private glibc 2.39) — /bin/bash cannot run bash arrays (BusyBox's sh); it is /bin/busybox"}
	lines := []string{
		"jukahub: /bin/bash is a real bash (/mnt/SDCARD/Apps/JukaHub/data/private-glibc/bin/bash) for this launch (its own mount namespace)",
		"MALI_CreateWindow:0x55916bd9a0 done.",
		"Segmentation fault",
	}
	issues, _, _ := gameDiagPortLogFindings(notes, lines, "/mnt/SDCARD/Roms/Ports/Grimvalor.sh")
	for _, is := range issues {
		if is.Title == "JukaHub's full bash did not start" {
			t.Fatalf("the card blamed the bash on a launch that proved it ran: %+v", is)
		}
	}
	if len(issues) != 1 || issues[0].Title != "The game crashed" {
		t.Fatalf("findings = %+v, want the game's own crash", issues)
	}
	// Without a working bash the same kind of line is the bash's own failure
	// and stays on the card.
	failing := []string{"/mnt/SDCARD/Apps/JukaHub/data/private-glibc/bin/bash: libtinfo.so.6: cannot open shared object file: No such file or directory"}
	issues, _, _ = gameDiagPortLogFindings(nil, failing, "/mnt/SDCARD/Roms/Ports/Grimvalor.sh")
	bash := false
	for _, is := range issues {
		if is.Title == "JukaHub's full bash did not start" {
			bash = true
		}
	}
	if !bash {
		t.Fatalf("a bash that did not load went unreported: %+v", issues)
	}
}

// A port whose log holds an error JukaHub knows nothing specific about still
// gets a cause, so its card never says JukaHub found nothing (JH-AN6U7W).
// What another finding owns and what changes nothing stay out.
func TestPortErrorFallback(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"ALC: could not create context", "ALC: could not create context"},
		{"OldBits Hub.sh: export: line 75: illegal option -f", "OldBits Hub.sh: export: line 75: illegal option -f"},
		{"[e][input] Failed to load gamepad mappings from `gamecontrollerdb_2010`: Invalid RWops", ""},
		{"data/level1.pak: not found", ""},
		{"sh: setterm: not found", ""},
		{"Starting game", ""},
	} {
		if got := gameDiagPortErrorLine([]string{c.line}); got != c.want {
			t.Errorf("%q: got %q, want %q", c.line, got, c.want)
		}
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "Port.sh")
	report := gameDiagReport{}
	gameDiagPortAddOutput(&report, nil, []string{"ALC: could not create context"}, script, dir)
	if len(report.Issues) != 1 || report.Issues[0].Title != "It stopped on an error it printed" ||
		report.Issues[0].Level != int(gameDiagMaybe) {
		t.Fatalf("fallback issue = %+v", report.Issues)
	}
	// A cause JukaHub knows wins over the fallback.
	report = gameDiagReport{}
	gameDiagPortAddOutput(&report, nil, []string{script + ": export: line 75: illegal option -f"}, script, dir)
	if len(report.Issues) != 1 || report.Issues[0].Title != "It ran under BusyBox's sh, not bash" {
		t.Fatalf("BusyBox issue = %+v", report.Issues)
	}
}

// A port that ran and then closed itself with nothing in its output gets a
// finding that says so, instead of "JukaHub found nothing missing that it can
// check" (JH-SW7ZNV: Celeste Classic, exit status 0 after 4 s, its log ending
// after "picked controller").
func TestPortSelfEndFinding(t *testing.T) {
	// The log JH-SW7ZNV left: the game's own lines, then the port's cleanup.
	lines := []string{
		"now loading...",
		"ready",
		"sdl reports 1 controllers",
		"picked controller: 'Xbox 360 Controller'",
		`line 51: 4872 Killed $GPTOKEYB "ccleste" -c ccleste.gptk`,
		"line 47: systemctl: command not found",
	}
	is := gameDiagPortSelfEndIssue(4*time.Second, false, false, nil, lines)
	if is == nil {
		t.Fatal("no finding for a port that ran and closed itself")
	}
	if is.Title != gameDiagPortSelfEndTitle || is.Level != int(gameDiagMaybe) {
		t.Fatalf("finding = %+v, want %q at maybe", is, gameDiagPortSelfEndTitle)
	}
	for _, want := range []string{"Start + Select", "Guide or Menu", "#port-help"} {
		if !strings.Contains(is.Detail, want) {
			t.Errorf("detail does not say %q: %q", want, is.Detail)
		}
	}
	// The last line the port itself printed is what makes it evidence: the
	// key mapper's notice and a command the firmware lacks are not.
	if got := gameDiagPortOwnLine(lines); got != "picked controller: 'Xbox 360 Controller'" {
		t.Fatalf("own line = %q", got)
	}
	// The numbered key mapper is PortMaster's cleanup too, and no cause of its
	// own (JH-V4AXSJ: Nazi Zombies started, lost its controller and ended with
	// status 0, and the card blamed memory).
	nz := []string{
		"------- Nazi Zombies Portable Initialized -------",
		"Found new controller (0): Xbox 360 Controller",
		"Controller unplugged(0): Xbox 360 Controller",
		`/mnt/SDCARD/Apps/PortMaster/PortMaster/funcs.txt: line 140: 17973 Killed                  $GPTOKEYB2 "$BINARY" -c "$GAMEDIR/nzp.ini" > /dev/null`,
	}
	if got := gameDiagPortOwnLine(nz); got != "Controller unplugged(0): Xbox 360 Controller" {
		t.Fatalf("own line with the numbered key mapper = %q", got)
	}
	// The numbered mapper's notice is no cause. The controller this game lost
	// in the same log is (JH-D8RETD), so that is the only finding allowed.
	if issues, _, _ := gameDiagPortLogFindings(nil, nz, "/mnt/SDCARD/Roms/PORTS/Nazi Zombies.sh"); len(issues) != 1 || issues[0].Title != gameDiagPortPadGoneTitle {
		t.Fatalf("the numbered key mapper's notice became a cause: %+v", issues)
	}
	// JH-TCCM73 (OpenMRac): the game opened its window twice and ended with
	// status 0 after 5.7 s. The only line that read as an error was
	// PulseAudio's refused /tmp link, which every ALSA port prints and which
	// says nothing about the game. The report shows the window line instead.
	open := []string{
		"current_mode 1280x720",
		"MALI_CreateWindow:0x5597a5f140 done.",
		"[GPTK]: Running in UINPUT output mode.",
		"Failed to symlink /mnt/SDCARD/Data/ports/openmrac/conf//pulse/cbb31434178643835507cffa6b1908eb-runtime to /tmp/pulse-2L9K88eMlGn7: Operation not permitted",
		"current_mode 1280x720",
		"MALI_CreateWindow:0x5585b64f40 done.",
		`/mnt/SDCARD/Apps/PortMaster/PortMaster/funcs.txt: line 140: 14222 Killed                  $GPTOKEYB "openmrac-es2.${DEVICE_ARCH}" -c "./openmrac.gptk"`,
	}
	if got := gameDiagPortErrorLine(open); got != "" {
		t.Fatalf("PulseAudio's refused link is the card's error line: %q", got)
	}
	if got := gameDiagPortOwnLine(open); got != "MALI_CreateWindow:0x5585b64f40 done." {
		t.Fatalf("own line = %q", got)
	}
	// JH-UZEDGW (OpenBlok): the optional gamepad mappings failed to load, the
	// game said so and went on with its default controls. That line is not why
	// it stopped; the last line the game printed is the renderer choice.
	blok := []string{
		"current_mode 1280x720",
		"[i][video] Selected 'opengles2' renderer",
		"[e][input] Failed to load gamepad mappings from `gamecontrollerdb_2010`: Invalid RWops",
		"rm: can't remove '/tmp/trimui_osd/slider_cpu_preset/curpreset': No such file or directory",
	}
	if got := gameDiagPortErrorLine(blok); got != "" {
		t.Fatalf("a nonfatal mapping line is the card's error: %q", got)
	}
	if got := gameDiagPortOwnLine(blok); got != "[i][video] Selected 'opengles2' renderer" {
		t.Fatalf("own line after the mapping line = %q", got)
	}
	if is := gameDiagPortSelfEndIssue(5*time.Second, false, false, nil, blok); is == nil || is.Title != gameDiagPortSelfEndTitle {
		t.Fatalf("a port that only logged the optional mapping failure got %+v", is)
	}
	if is := gameDiagPortSelfEndIssue(6*time.Second, false, false, nil, open); is == nil || is.Title != gameDiagPortSelfEndTitle {
		t.Fatalf("a port that opened its window and closed itself got %+v", is)
	}
	// Nothing to say when JukaHub stopped it, when it ran past the quick-exit
	// window, when its output names a cause, when a finding is already there,
	// or when the log holds only the shell's own noise.
	for _, c := range []struct {
		name            string
		ran             time.Duration
		stopped, failed bool
		issues          []launchIssue
		lines           []string
	}{
		{name: "JukaHub stopped it", ran: 4 * time.Second, stopped: true, lines: lines},
		{name: "ran longer", ran: 30 * time.Second, lines: lines},
		{name: "a cause in its output", ran: 4 * time.Second, failed: true, lines: lines},
		{name: "a finding already", ran: 4 * time.Second, issues: []launchIssue{{Level: int(gameDiagMaybe), Title: "Commands this firmware does not have"}}, lines: lines},
		{name: "only shell noise", ran: 4 * time.Second, lines: []string{`line 51: 4872 Killed $GPTOKEYB "ccleste"`, "line 47: systemctl: command not found"}},
		{name: "no log", ran: 4 * time.Second},
	} {
		if got := gameDiagPortSelfEndIssue(c.ran, c.stopped, c.failed, c.issues, c.lines); got != nil {
			t.Errorf("%s: got %+v, want no finding", c.name, got)
		}
	}
}

// JH-6V9CXX: Grimvalor's script sends its own output to .grimvalor-running.log
// and archives a failed run as logs/last-error.log, so JukaHub's launch log
// held only its own jukahub: wrapper note. The card read that note as the
// port's output and said the game "started, then closed itself". The note is
// JukaHub's, the folder is found from the script's `for p in "$SELF_DIR/…"`
// line, and the port's own log names the file that is missing.
func TestPortOwnLogRevealsMissingFile(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "Grimvalor.sh")
	scriptBody := `#!/bin/bash
SELF_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P) || exit 1
GAMEDIR=""
for p in "$SELF_DIR/grimvalor" /mnt/SDCARD/Roms/Ports/grimvalor; do
  if [ -d "$p" ] && [ -f "$p/ua_host64" ]; then GAMEDIR=$(CDPATH= cd -- "$p" && pwd -P); break; fi
done
[ -f "$GAMEDIR/ua_host64" ] || { echo 'ERROR: ua_host64 is missing'; exit 1; }
`
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatal(err)
	}
	gameDir := filepath.Join(dir, "grimvalor")
	logsDir := filepath.Join(gameDir, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ownLog := filepath.Join(logsDir, "last-error.log")
	ownBody := "Grimvalor - 2026-12-10\nLauncher: " + script +
		"\nGame directory: " + gameDir + "\nERROR: ua_host64 is missing\nDiagnostic: Runtime error or abnormal exit (1)\n"
	if err := os.WriteFile(ownLog, []byte(ownBody), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(ownLog, now, now); err != nil {
		t.Fatal(err)
	}

	if got, rel := gameDiagPortDir(script); got != gameDir || rel != "grimvalor" {
		t.Fatalf("port folder = %q (%q), want %q", got, rel, gameDir)
	}
	logs := gameDiagPortOwnLogs(gameDir)
	if len(logs) != 1 || logs[0] != ownLog {
		t.Fatalf("port logs = %q, want %q", logs, ownLog)
	}
	lines := gameDiagReadTail(ownLog, now.Add(-time.Minute))
	if missing := gameDiagPortLogMissingFile(script, gameDir, lines); missing != "ua_host64" {
		t.Fatalf("missing file = %q, want ua_host64", missing)
	}
	// A line that is not about a file ("the save is missing") stays out, and
	// so does the script's other branch, which names the file after "or".
	if missing := gameDiagPortLogMissingFile(script, gameDir, []string{"ERROR: the save is missing"}); missing != "" {
		t.Fatalf("a game sentence gave missing file %q", missing)
	}
	if missing := gameDiagPortLogMissingFile(script, gameDir, []string{"ERROR: Grimvalor folder or ua_host64 not found alongside launcher or in known Ports directories."}); missing != "ua_host64" {
		t.Fatalf("the folder-missing line gave %q, want ua_host64", missing)
	}
	// A file that is there is not missing.
	if err := os.WriteFile(filepath.Join(gameDir, "ua_host64"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if missing := gameDiagPortLogMissingFile(script, gameDir, []string{"ERROR: ua_host64 is missing"}); missing != "" {
		t.Fatalf("a present file gave %q", missing)
	}
	if err := os.Remove(filepath.Join(gameDir, "ua_host64")); err != nil {
		t.Fatal(err)
	}
	// A warning (an if without exit) and a file under lib/ are not certain
	// causes: the port does not stop on them at its root.
	warn := filepath.Join(dir, "Warn.sh")
	warnBody := "#!/bin/bash\nGAMEDIR=x\nif [ ! -f \"$GAMEDIR/notes.txt\" ]; then echo 'notes.txt is missing'; fi\n" +
		"if [ ! -f \"$GAMEDIR/lib/libfoo.so\" ]; then exit 1; fi\n"
	if err := os.WriteFile(warn, []byte(warnBody), 0o755); err != nil {
		t.Fatal(err)
	}
	if missing := gameDiagPortLogMissingFile(warn, gameDir, []string{"ERROR: notes.txt is missing"}); missing != "" {
		t.Fatalf("a warning gave %q, want none", missing)
	}
	if missing := gameDiagPortLogMissingFile(warn, gameDir, []string{"ERROR: libfoo.so is missing"}); missing != "" {
		t.Fatalf("a lib/ file gave %q, want none", missing)
	}
	// A glob in an unquoted loop is not a folder name.
	glob := filepath.Join(dir, "Glob.sh")
	if err := os.WriteFile(glob, []byte("#!/bin/bash\nGAMEDIR=\"\"\nfor p in $SELF_DIR/*.sh; do :; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, rel := gameDiagPortDir(glob); got != "" || rel != "" {
		t.Fatalf("a glob became the port folder: %q (%q)", got, rel)
	}

	// JukaHub's launch log: only its own wrapper note after the marker.
	jukaLog := filepath.Join(dir, "Grimvalor.log")
	jukaBody := "# JukaHub port launch x\n" + portLogOutputMarker + "\n" +
		"jukahub: /bin/bash is a real bash (/x/bash) for this launch (its own mount namespace)\n"
	if err := os.WriteFile(jukaLog, []byte(jukaBody), 0o644); err != nil {
		t.Fatal(err)
	}
	_, output := gameDiagPortJukaLog(jukaLog, time.Time{})
	if got := strings.TrimSpace(strings.Join(output, "\n")); got != "" {
		t.Fatalf("JukaHub's own note counted as the port's output: %q", got)
	}
	if is := gameDiagPortSelfEndIssue(700*time.Millisecond, false, false, nil, output); is != nil {
		t.Fatalf("the wrapper note made the self-end finding: %+v", is)
	}

	// A FAT card ignores case: the script says grimvalor, the folder may be
	// spelled Grimvalor. A folder the failed launch made is still read.
	if err := os.Rename(gameDir, filepath.Join(dir, "Grimvalor")); err != nil {
		t.Fatal(err)
	}
	if got, _ := gameDiagPortDir(script); !strings.EqualFold(got, filepath.Join(dir, "Grimvalor")) {
		t.Fatalf("port folder with another capitalisation = %q", got)
	}
	// No folder at all: the card can still name it.
	if err := os.RemoveAll(filepath.Join(dir, "Grimvalor")); err != nil {
		t.Fatal(err)
	}
	if got, rel := gameDiagPortDir(script); got != "" || rel != "grimvalor" {
		t.Fatalf("missing port folder = %q (%q), want the name grimvalor", got, rel)
	}
}

// The whole card for JH-6V9CXX: the port's own log gives the cause, and the
// launch's own note in JukaHub's log is not read as the game's last line.
func TestPortOwnLogDiagnosisIsNotASelfEnd(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "Grimvalor.sh")
	scriptBody := `#!/bin/bash
SELF_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P) || exit 1
GAMEDIR=""
for p in "$SELF_DIR/grimvalor" /mnt/SDCARD/Roms/Ports/grimvalor; do
  if [ -d "$p" ] && [ -f "$p/ua_host64" ]; then GAMEDIR=$(CDPATH= cd -- "$p" && pwd -P); break; fi
done
[ -f "$GAMEDIR/ua_host64" ] || { echo 'ERROR: ua_host64 is missing'; exit 1; }
`
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatal(err)
	}
	gameDir := filepath.Join(dir, "grimvalor")
	if err := os.MkdirAll(filepath.Join(gameDir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	ownLog := filepath.Join(gameDir, "logs", "last-error.log")
	if err := os.WriteFile(ownLog, []byte("Grimvalor - 2026-12-10\nGame directory: "+gameDir+"\nERROR: ua_host64 is missing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, _ := diagnosePort("Grimvalor", script, time.Now().Add(-time.Minute))
	found := false
	for _, is := range report.Issues {
		if is.Title == gameDiagPortSelfEndTitle {
			t.Fatalf("the port's own log still gives the self-end finding: %+v", is)
		}
		if is.Title == "The port is missing a file it needs" && len(is.Files) == 1 && is.Files[0] == "ua_host64" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no ua_host64 finding; issues = %+v", report.Issues)
	}
	if log := strings.Join(report.LogLines, "\n"); !strings.Contains(log, "ua_host64 is missing") {
		t.Fatalf("the card's log lines do not name the cause: %q", log)
	}
}

// JH-N3AB2E: the port's own log named ua_host64 and the card said only
// "Reinstall the port from PortMaster", though a copy of the port sat in
// PortMaster's Data/ports while the folder the script stops in was the one
// without the file. The card now names the copy; with no copy anywhere it says
// how to install the port again.
func TestPortMissingFileNamesACopyOnTheCard(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	card := portMasterSDRoot
	ports := filepath.Join(card, "Roms", "Ports")
	gameDir := filepath.Join(ports, "grimvalor")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(ports, "Grimvalor.sh")
	body := "#!/bin/bash\nSELF_DIR=$(CDPATH= cd -- \"$(dirname -- \"$0\")\" && pwd -P) || exit 1\nGAMEDIR=\"\"\n" +
		"for p in \"$SELF_DIR/grimvalor\"; do\n  if [ -d \"$p\" ] && [ -f \"$p/ua_host64\" ]; then GAMEDIR=$p; break; fi\ndone\n" +
		"[ -z \"$GAMEDIR\" ] && GAMEDIR=\"$SELF_DIR/grimvalor\"\n" +
		"[ -f \"$GAMEDIR/ua_host64\" ] || { echo 'ERROR: ua_host64 is missing'; exit 1; }\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := gameDiagPortLogMissingFile(script, gameDir, []string{"ERROR: ua_host64 is missing"}); got != "ua_host64" {
		t.Fatalf("missing file = %q, want ua_host64", got)
	}

	// No copy anywhere: the card says to install the port again, and the
	// folder is the finding's own Where line, not a path inside the detail.
	issue := gameDiagPortMissingFileIssue("ua_host64", gameDir, script)
	if len(issue.From) != 0 {
		t.Fatalf("a copy is named where there is none: %+v", issue.From)
	}
	if !strings.Contains(issue.Detail, "Press Update on this port's row") || !strings.Contains(issue.Detail, "Wi-Fi") {
		t.Fatalf("detail does not say how to install the port again: %q", issue.Detail)
	}
	if !strings.Contains(issue.Detail, "ua_host64") {
		t.Fatalf("detail does not name the file it is about: %q", issue.Detail)
	}
	if issue.Where != gameDir {
		t.Fatalf("finding's folder = %q, want %q", issue.Where, gameDir)
	}

	// A copy in PortMaster's Data/ports is named instead, as its own line: the
	// card draws "Copy from" before "Copy to", so the detail stays short.
	copyDir := filepath.Join(card, "Data", "ports", "grimvalor")
	if err := os.MkdirAll(copyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(copyDir, "ua_host64"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	issue = gameDiagPortMissingFileIssue("ua_host64", gameDir, script)
	// The card is case-insensitive about a card folder's spelling here: FAT
	// ignores case, and a port's Data/ports folder is named after its script.
	if len(issue.From) != 1 || !strings.Contains(filepath.ToSlash(strings.ToLower(issue.From[0])), "data/ports/grimvalor") {
		t.Fatalf("finding does not name the copy on the card: %+v", issue.From)
	}
	if !strings.Contains(issue.Detail, "Files") {
		t.Fatalf("detail does not say how to copy it: %q", issue.Detail)
	}
	if strings.Contains(issue.Detail, "Press Update") || strings.Contains(issue.Detail, "Wi-Fi") {
		t.Fatalf("detail sends the player to a download with a copy on the card: %q", issue.Detail)
	}
}

// JH-D8RETD: Nazi Zombies was started again from the Games list nine minutes
// after a two-minute run of the same port, opened its window twice, printed
// its banner, then lost its controller and ended with status 0 after 6.8 s.
// Its only "Killed" line is PortMaster's cleanup of the numbered key mapper
// ("$GPTOKEYB2"), which the old pattern missed because of the "2" after the
// name; the card then said "The system stopped it, likely for memory". The
// whole log of that start must now yield no cause at all, so the card says the
// game started and closed itself, with the game's own last line as evidence.
func TestPortNaziZombiesKeyMapperKillIsNoCause(t *testing.T) {
	lines := []string{
		"jukahub: /bin/bash is a real bash (/mnt/SDCARD/Apps/JukaHub-Trimui/data/private-glibc/bin/bash) for this launch (its own mount namespace)",
		"/mnt/SDCARD/Apps/PortMaster/PortMaster/device_info.txt: line 268: lscpu: command not found",
		"# TrimUI Smart Pro - TrimUI",
		"DEVICE_INFO_VERSION=0.1.15",
		"PM_VERSION=2026.06.23-0015",
		"CFW_NAME=TrimUI",
		"CFW_VERSION=1.0.4",
		"DEVICE_ARCH=aarch64",
		"DEVICE_RAM=1",
		"DISPLAY_WIDTH=1280",
		"DISPLAY_HEIGHT=720",
		"ANALOG_STICKS=2",
		"[?25l[?1cDevice name is ",
		"Device architecture is aarch64",
		"Screen resolution 1280 x 720",
		"Number of analog sticks is 2",
		"Updating resolution in /mnt/SDCARD/Data/ports/nazizombies/game/nzp/user_settings.cfg",
		"[?25h[?0ccurrent_mode 1280x720",
		"MALI_CreateWindow:0x55c0e6c140 done.",
		`Binary is located at "/mnt/SDCARD/Data/ports/nazizombies/game/"`,
		"[?25l[?1cFailed to symlink /mnt/SDCARD/Data~/pulse/28744cb2607dbdb226ac05f96b1976b7-runtime to /tmp/pulse-bFFkU1916xKA: Operation not permitted",
		"current_mode 1280x720",
		"couldn't exec config.cfg",
		"couldn't exec autoexec.cfg",
		"",
		"Engine Version: NZ:P git-6610-1d0b3976d-dirty",
		"Setting windowed mode 1280*720 SRGB OpenGL",
		"MALI_CreateWindow:0x559dd1f490 done.",
		"GL_VENDOR: Imagination Technologies",
		"GL_RENDERER: PowerVR Rogue GE8300",
		"GL_VERSION: OpenGL ES 3.2 build 1.19@6345021",
		"Initiating OpenAL: OpenAL Soft.",
		"AL_HRTF_STATUS: DISABLED.",
		"OpenGL renderer initialized",
		"------- Nazi Zombies Portable Initialized -------",
		"Found new controller (0): Xbox 360 Controller",
		"Controller unplugged(0): Xbox 360 Controller",
		"[?25h[?0c/mnt/SDCARD/Apps/PortMaster/PortMaster/funcs.txt: line 140: 12538 Killed                  $GPTOKEYB2 \"$BINARY\" -c \"$GAMEDIR/nzp.ini\" > /dev/null",
	}
	issues, evidence, _ := gameDiagPortLogFindings(nil, lines, "/mnt/SDCARD/Roms/PORTS/Nazi Zombies.sh")
	if len(issues) != 1 {
		t.Fatalf("the log yielded %d findings, want the controller loss alone: %+v", len(issues), issues)
	}
	is := issues[0]
	if is.Title != gameDiagPortPadGoneTitle || is.Level != int(gameDiagLikely) {
		t.Fatalf("finding = %+v, want %q at likely", is, gameDiagPortPadGoneTitle)
	}
	// The two claims the report carried for this log must not come back.
	for _, bad := range []string{"memory", "couldn't exec", "Commands this firmware"} {
		if strings.Contains(is.Title, bad) || strings.Contains(is.Detail, bad) {
			t.Fatalf("the finding repeats the old claim %q: %+v", bad, is)
		}
	}
	for _, want := range []string{"Select + R1", "Ports menu", "#port-help"} {
		if !strings.Contains(is.Detail, want) {
			t.Errorf("detail does not say %q: %q", want, is.Detail)
		}
	}
	if len(evidence) != 1 || !strings.Contains(evidence[0], "Controller unplugged") {
		t.Fatalf("evidence = %q, want the game's own controller line", evidence)
	}
	if got := gameDiagPortErrorLine(lines); got != "" {
		t.Fatalf("a failure line was chosen from a log with none: %q", got)
	}
	if got := gameDiagPortOwnLine(lines); got != "Controller unplugged(0): Xbox 360 Controller" {
		t.Fatalf("the card's evidence line = %q, want the game's own last line", got)
	}
	// The controller finding replaces the generic self-end one: two findings
	// would say the same thing twice.
	if is := gameDiagPortSelfEndIssue(6800*time.Millisecond, false, false, issues, lines); is != nil {
		t.Fatalf("a second self-end finding was added over the controller loss: %+v", is)
	}
	// A log that only shows the removal (no controller found first) says
	// nothing: the line could belong to another program on the card.
	if pad := gameDiagPortPadGone([]string{"Controller unplugged(0): Xbox 360 Controller"}); pad != "" {
		t.Fatalf("a removal with no controller found before it became a cause: %q", pad)
	}
	if pad := gameDiagPortPadGone(lines); pad != "Controller unplugged(0): Xbox 360 Controller" {
		t.Fatalf("the pad loss was not read from the reported log: %q", pad)
	}
}

// The OldBits Hub's own launcher reports that the game it started ended at
// once with a non-zero status, and the game prints its own "#<code>"
// failed-start code. That is the game's program failing, not a stop, so the
// card says so instead of "It started, then closed itself" (JH-W242BR).
func TestPortOldBitsGameEndIsACause(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "OldBits - Futurama.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"+oldBitsLauncherDirMark+filepath.Join(dir, "futurama")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The lines JH-W242BR's port log ended with. "#5532" is Futurama's own
	// failed-start code, not shell output.
	lines := []string{
		"governors: performance",
		"lbhub 2026.11.30-1807: SDL from libSDL2-2.0.so.0",
		"env: options=",
		"#5532",
		"[launcher] game ended rc=1 after 0s",
	}
	report := gameDiagReport{}
	failed := gameDiagPortAddOutput(&report, nil, lines, script, dir)
	if !failed {
		t.Fatal("the game's own end line was not read as a cause")
	}
	if len(report.Issues) != 1 {
		t.Fatalf("issues = %+v, want one", report.Issues)
	}
	is := report.Issues[0]
	if is.Title != "The game ended at once with its own error" || is.Level != int(gameDiagSure) {
		t.Fatalf("issue = %+v", is)
	}
	for _, want := range []string{"status 1", "#5532", "OldBits Hub's launcher"} {
		if !strings.Contains(is.Detail, want) {
			t.Errorf("detail does not say %q: %q", want, is.Detail)
		}
	}
	// An OldBits game whose reinstall changes nothing is not told to reinstall
	// first: JH-49UVPR ran from the Hub's menu and not from JukaHub's list, so
	// the Hub gives it something this launch does not.
	if strings.Contains(is.Detail, "Reinstall the game in OldBits Hub") {
		t.Errorf("the card still says to reinstall an OldBits game first: %q", is.Detail)
	}
	if !strings.Contains(is.Detail, "OldBits Hub's own menu") {
		t.Errorf("the card does not say to try the Hub's own menu: %q", is.Detail)
	}
	// And the first thing it asks for is the Hub's own update: OldBits ships
	// fix builds of its games, which is the likelier cause than a bad install
	// (JH-BVDGYW: Futurama's own "#5532" from a release build).
	if !strings.Contains(is.Detail, "update it in OldBits Hub") {
		t.Errorf("the card does not say to update the game in OldBits Hub: %q", is.Detail)
	}
	// The game never got going: no "told to stop" guess.
	if got := gameDiagPortSelfEndIssue(6*time.Second, false, failed, report.Issues, report.LogLines); got != nil {
		t.Fatalf("a failed start still got %q", got.Title)
	}

	// A clean exit is no cause: the game closed by itself, and the card's own
	// self-end finding is what applies.
	report = gameDiagReport{}
	gameDiagPortAddOutput(&report, nil, []string{"[launcher] game ended rc=0 after 1s"}, script, dir)
	for _, got := range report.Issues {
		if got.Title == "The game ended at once with its own error" {
			t.Fatalf("a status-0 end was read as a failure: %+v", got)
		}
	}
}

// A "#<code>" line alone is the game's failed-start code only in an OldBits
// launcher's log; another port may print a "#" line that means something else.
func TestPortOldBitsGameCodeNeedsAnOldBitsLauncher(t *testing.T) {
	dir := t.TempDir()
	oldScript := filepath.Join(dir, "OldBits - Futurama.sh")
	if err := os.WriteFile(oldScript, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	report := gameDiagReport{}
	gameDiagPortAddOutput(&report, nil, []string{"#5532"}, oldScript, dir)
	if len(report.Issues) != 1 || report.Issues[0].Title != "The game ended at once with its own error" {
		t.Fatalf("OldBits game code = %+v, want the failed-start finding", report.Issues)
	}
	report = gameDiagReport{}
	gameDiagPortAddOutput(&report, nil, []string{"#5532"}, filepath.Join(dir, "Some Port.sh"), dir)
	if len(report.Issues) != 0 {
		t.Fatalf("another port's # line was read as an OldBits failed start: %+v", report.Issues)
	}
}

// A launch that closed JukaHub while the game ran took the hand-off, which is
// the one thing it does that OldBits Hub's own menu does not: the card says so
// and names the check the player can run in JukaHub itself — the same game with
// Heavy-game boost off, started beside JukaHub (JH-R7FADN). A start beside
// JukaHub has nothing to turn off, so its card keeps the Hub's own menu only.
func TestPortOldBitsHandoffNamesTheHandoffCheck(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "OldBits - Futurama.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"+oldBitsLauncherDirMark+filepath.Join(dir, "futurama")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The lines JH-R7FADN's port log ended with, and the hand-off's own note
	// (oldbits_handoff.go) that says this launch took it.
	lines := []string{
		"governors: performance",
		"env: options=",
		"#5532",
		"[launcher] game ended rc=1 after 0s",
	}
	handoff := []string{oldBitsHandoffNote + "JukaHub closed while it ran and started again after it (oldbits_handoff.go)"}
	issues, _, _ := gameDiagPortLogFindings(handoff, lines, script)
	if len(issues) != 1 {
		t.Fatalf("issues = %+v, want one", issues)
	}
	for _, want := range []string{"closed JukaHub while the game ran", "Heavy-game boost off", "starts it beside JukaHub"} {
		if !strings.Contains(issues[0].Detail, want) {
			t.Errorf("the card does not say %q: %q", want, issues[0].Detail)
		}
	}
	// The check comes before the Hub's own menu, which needs the other
	// launcher.
	if a, b := strings.Index(issues[0].Detail, "Heavy-game boost off"), strings.Index(issues[0].Detail, "OldBits Hub's own menu"); a < 0 || b < 0 || a > b {
		t.Errorf("the hand-off check does not come first: %q", issues[0].Detail)
	}
	issues, _, _ = gameDiagPortLogFindings(nil, lines, script)
	if len(issues) != 1 {
		t.Fatalf("issues = %+v, want one", issues)
	}
	if strings.Contains(issues[0].Detail, "Heavy-game boost off") {
		t.Errorf("a start beside JukaHub still sends the player to turn the boost off: %q", issues[0].Detail)
	}
	if !strings.Contains(issues[0].Detail, "OldBits Hub's own menu") {
		t.Errorf("the card no longer names the Hub's own menu: %q", issues[0].Detail)
	}
}

// JH-4AW3US: OldBits Hub is the games' menu, not a game. It runs beside JukaHub
// for minutes while the player browses and installs, so startPortScript must not
// give it the game launch's memory reclaim and 64 MB Go heap limit — held for a
// long menu session, that cap starves an active JukaHub until the Go runtime
// ends it, and jukaboot (JukaHub OS's launcher) then starts JukaHub again over
// the still-running Hub: "automatically restarted in OldBits Hub". The gate is
// oldBitsIsHubScript: true for the Hub, false for a game's launcher and an
// ordinary port.
func TestPortOldBitsHubIsAMenuNotAGame(t *testing.T) {
	dir := t.TempDir()
	if !oldBitsIsHubScript(filepath.Join(dir, oldBitsHubScriptName)) {
		t.Errorf("%q is not recognised as the OldBits Hub menu", oldBitsHubScriptName)
	}
	// The match is case-insensitive, as the rest of the launch path uses.
	if !oldBitsIsHubScript(filepath.Join(dir, "oldbits hub.sh")) {
		t.Error("the Hub name is not matched case-insensitively")
	}
	game := filepath.Join(dir, oldBitsLauncherPrefix+"Futurama.sh")
	if oldBitsIsHubScript(game) {
		t.Errorf("a game launcher %q is treated as the Hub menu", filepath.Base(game))
	}
	other := filepath.Join(dir, "Some Port.sh")
	if oldBitsIsHubScript(other) {
		t.Errorf("an ordinary port %q is treated as the Hub menu", filepath.Base(other))
	}
}

// JH-3FW283: Ren'Py's pygame_sdl2 failed to load gui/window_icon.png, and the
// card said "Its graphics did not start" only because the picture's name holds
// "window". The picture is the engine's own, not the screen: the card must say
// so and name the image line.
func TestPortImageLoadFailureIsNotGraphics(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "Just Kiss Him Already.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		"Traceback (most recent call last):",
		`pygame_sdl2.error.error: Couldn't allocate memory for PNG file or incompatible PNG dll`,
		`Exception: Could not load image 'gui/window_icon.png': error("Couldn't allocate memory for PNG file or incompatible PNG dll")`,
		"current_mode 1280x720",
		`/mnt/SDCARD/Apps/PortMaster/PortMaster/funcs.txt: line 140:  9250 Killed                  $GPTOKEYB "startRENPY" -c "kisshim.gptk"`,
	}
	report := gameDiagReport{}
	failed := gameDiagPortAddOutput(&report, nil, lines, script, dir)
	if !failed {
		t.Fatal("the image failure was not read as a cause")
	}
	var image *launchIssue
	for i := range report.Issues {
		is := &report.Issues[i]
		if is.Title == "Its graphics did not start" {
			t.Fatalf("the picture's \"window\" was read as the screen failing: %+v", is)
		}
		if is.Title == "Its game engine could not load a picture" {
			image = is
		}
	}
	if image == nil {
		t.Fatalf("issues = %+v, want the image finding", report.Issues)
	}
	if image.Level != int(gameDiagLikely) {
		t.Fatalf("image finding level = %d, want likely", image.Level)
	}
	for _, want := range []string{"not the screen or OpenGL ES", "Update", "#port-help"} {
		if !strings.Contains(image.Detail, want) {
			t.Errorf("detail does not say %q: %q", want, image.Detail)
		}
	}
	// The engine's error line is what the card shows, not the traceback.
	joined := strings.Join(report.LogLines, "\n")
	if !strings.Contains(joined, "incompatible PNG dll") {
		t.Fatalf("log lines = %q, want the image error", joined)
	}
}

// portTestPlatform points P().DataDir at a temporary folder, so a test never
// writes into the developer's real data folder.
type portTestPlatform struct {
	trimuiLinuxPlatform
	dir string
}

func (p portTestPlatform) DataDir() (string, error) { return p.dir, nil }

// "Try it directly" remembers the choice for that port alone (JH-AN6U7W):
// the script goes in data/ports-direct.txt, and another port is untouched.
func TestPortDirectChoiceIsPerPort(t *testing.T) {
	prev := platform
	dir := t.TempDir()
	platform = portTestPlatform{dir: dir}
	t.Cleanup(func() { platform = prev })
	script := filepath.Join(dir, "Roms", "Ports", "OldBits Hub.sh")
	other := filepath.Join(dir, "Roms", "Ports", "Other.sh")
	if portDirectChosen(script) {
		t.Fatal("a port was already chosen before anything was saved")
	}
	if err := portDirectRemember(script); err != nil {
		t.Fatalf("remember: %v", err)
	}
	if !portDirectChosen(script) {
		t.Fatal("the chosen port is not read back")
	}
	if portDirectChosen(other) {
		t.Fatal("the choice leaked to another port")
	}
	// A second click does not add a second line.
	if err := portDirectRemember(script); err != nil {
		t.Fatalf("remember again: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, portDirectFileName))
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	if got := strings.TrimSpace(string(data)); got != filepath.ToSlash(script) {
		t.Fatalf("store = %q, want the one script", got)
	}
	// A card saved on FAT may come back in another case or with either
	// separator; it is still the same port.
	if !portDirectChosen(strings.ToLower(filepath.ToSlash(script))) {
		t.Fatal("a case variant of the saved path is not the same port")
	}
}

// The card offers "Try it directly" only when the cause is BusyBox and the
// firmware's launcher ran the port: a retry cannot mend a script's own
// #!/bin/bash line under a working bash.
func TestPortOffersDirectOnlyForLauncherBusyBox(t *testing.T) {
	busy := launchIssue{Level: int(gameDiagSure), Title: gameDiagPortBusyBoxTitle}
	notes := []string{"bash: JukaHub's (Ubuntu's bash on the private glibc 2.39)"}
	via := append(append([]string(nil), notes...), "through the firmware's Ports launcher /mnt/SDCARD/Emus/PORTS/launch_balanced.sh")
	if gameDiagPortOffersDirect([]launchIssue{busy}, notes) {
		t.Fatal("offered for a port that already ran under JukaHub's bash")
	}
	if gameDiagPortOffersDirect(nil, via) {
		t.Fatal("offered without the BusyBox finding")
	}
	if !gameDiagPortOffersDirect([]launchIssue{busy}, via) {
		t.Fatal("not offered for a BusyBox port the firmware launcher ran")
	}
}

// A port's environment carries no shell option set from JukaHub: a bash started
// from another bash inherits nounset and errexit through SHELLOPTS, and one
// that is handed BASH_ENV or ENV runs that file first (JH-ZBPUTA).
func TestPortEnvDropsShellOptions(t *testing.T) {
	env := portEnvDropShellVars([]string{
		"HOME=/",
		"SHELLOPTS=nounset:pipefail",
		"BASHOPTS=extglob",
		"BASH_ENV=/tmp/first.sh",
		"ENV=/tmp/also-first.sh",
		"PATH=/usr/bin:/bin",
	})
	if got, want := strings.Join(env, "|"), "HOME=/|PATH=/usr/bin:/bin"; got != want {
		t.Fatalf("port environment = %q, want %q", got, want)
	}
	// A variable that only looks like one stays.
	if got := portEnvDropShellVars([]string{"SHELLOPTS_X=1", "ENVS=2"}); strings.Join(got, "|") != "SHELLOPTS_X=1|ENVS=2" {
		t.Fatalf("near-miss names dropped: %q", got)
	}
}

// JH-BV5NBV: Doom II RPG's report included JukaHub's inferred
// SDL_VIDEO_EGL_DRIVER and an EGL load failure. It did not identify the
// failing file or dependency, so leave graphics selection to the port script
// even when the game has a gl4es folder.
func TestPortLaunchPlanLeavesGraphicsDriverToPortMaster(t *testing.T) {
	card := t.TempDir()
	chdirTemp(t, card)
	old := portMasterSDRoot
	portMasterSDRoot = card
	defer func() { portMasterSDRoot = old }()

	ports := filepath.Join(card, "Roms", "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	script := writePortScript(t, ports, "Doom II RPG.sh", "#!/bin/bash\nsource $controlfolder/libgl_${CFW_NAME}.txt\nGAMEDIR=/$directory/ports/doom2rpg\n./DoomIIRPG\n")
	gameGL := filepath.Join(card, "Data", "ports", "doom2rpg", "gl4es")
	if err := os.MkdirAll(gameGL, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gameGL, "libGL.so.1"), []byte("game GL"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"LIBGL_FB", "SDL_VIDEO_GL_DRIVER", "SDL_VIDEO_EGL_DRIVER"} {
		t.Setenv(key, "")
	}
	plan := portBuildLaunchPlan(nil, script, false)
	for _, key := range []string{"LIBGL_FB", "SDL_VIDEO_GL_DRIVER", "SDL_VIDEO_EGL_DRIVER"} {
		if got, _ := childEnvLookup(plan.Env, key); got != "" {
			t.Fatalf("%s = %q; PortMaster must select the graphics driver", key, got)
		}
	}
}

// Half-Life's own check for its game data (JH-AGE2UH): the script prints
// "Missing game files" on the screen, which no log JukaHub reads holds, and
// exits, so the file it names is read from the script itself.
func TestPortScriptGameDataCheck(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "Half-Life.sh")
	body := `#!/bin/bash
# PORTMASTER: half-life.zip, Half-Life.sh
GAMEDIR="` + dir + `"
if [[ -f "${GAMEDIR}/binaries/valve_first_run" ]]; then
  if [[ ! -f "${GAMEDIR}/valve/halflife.wad" ]]; then
    echo "Missing game files, see README for more info." > /dev/tty0
    sleep 5
    $ESUDO systemctl restart oga_events &
    exit 1
  fi
fi
# A folder it makes when it is not there is no stop.
if [ ! -d "${GAMEDIR}/save" ]; then
  mkdir -p "${GAMEDIR}/save"
fi
# A note and no exit: no stop either.
if [ ! -f "${GAMEDIR}/port.json" ]; then
  echo "port.json is missing"
fi
`
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, isDir := gameDiagPortNeededFile(script, dir); got != "valve/halflife.wad" || isDir {
		t.Fatalf("missing data check: %q dir=%v, want valve/halflife.wad false", got, isDir)
	}
	// With the game's file there the port goes on.
	if err := os.MkdirAll(filepath.Join(dir, "valve"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "valve", "halflife.wad"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := gameDiagPortNeededFile(script, dir); got != "" {
		t.Fatalf("data present, still reported: %q", got)
	}
	// Half-Life builds GAMEDIR from PORTDIR: the folder is found, and the
	// check inside it read, once that is filled in.
	card := t.TempDir()
	indirect := `#!/bin/bash
PORTDIR="/$directory/ports/"
GAMEDIR="${PORTDIR}/Half-Life"
cd $GAMEDIR
if [[ ! -f "${GAMEDIR}/valve/halflife.wad" ]]; then
  echo "Missing game files, see README for more info." > $CUR_TTY
  sleep 5
  exit 1
fi
`
	if err := os.WriteFile(filepath.Join(card, "Half-Life.sh"), []byte(indirect), 0o644); err != nil {
		t.Fatal(err)
	}
	portDir := filepath.Join(card, "Half-Life")
	if err := os.MkdirAll(portDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if dir, found := gameDiagPortDir(filepath.Join(card, "Half-Life.sh")); dir != portDir || found != "Half-Life" {
		t.Fatalf("GAMEDIR built from PORTDIR: folder %q rel %q, want %q", dir, found, portDir)
	}
	if got, _ := gameDiagPortNeededFile(filepath.Join(card, "Half-Life.sh"), portDir); got != "valve/halflife.wad" {
		t.Fatalf("GAMEDIR built from PORTDIR: missing data %q", got)
	}
	// A script that checks something outside its folder says nothing about
	// the port's data.
	outside := filepath.Join(dir, "Other.sh")
	if err := os.WriteFile(outside, []byte("if [ ! -f /roms/bios/scph1001.bin ]; then\n  echo \"Missing BIOS\"\n  exit 1\nfi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := gameDiagPortNeededFile(outside, dir); got != "" {
		t.Fatalf("outside-file check reported: %q", got)
	}
	// GTA III checks for the data folder itself and stops (JH-WACRN2): the
	// card has to say folder, not file.
	gtaDir := t.TempDir()
	gta := filepath.Join(gtaDir, "Grand Theft Auto 3.sh")
	gtaBody := `#!/bin/bash
GAMEDIR="` + gtaDir + `"
if [[ ! -d "$GAMEDIR/data" ]]; then
  echo "Missing game files. Copy original game files to roms/ports/gta3." > $CUR_TTY
  sleep 5
  $ESUDO systemctl restart oga_events &
  exit 1
fi
`
	if err := os.WriteFile(gta, []byte(gtaBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, isDir := gameDiagPortNeededFile(gta, gtaDir); got != "data" || !isDir {
		t.Fatalf("GTA III folder check: %q dir=%v, want data true", got, isDir)
	}
	if err := os.MkdirAll(filepath.Join(gtaDir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, _ := gameDiagPortNeededFile(gta, gtaDir); got != "" {
		t.Fatalf("GTA III data present, still reported: %q", got)
	}
}

// The report's own chain: the script checks its data folder, port.json carries
// PortMaster's classic-release note, and the manage card must name the folder
// and show the full note once (JH-WACRN2).
func TestPortWhyReportCarriesGTA3DataNoteOnce(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()

	dir := filepath.Join(portMasterSDRoot, "Data", "ports", "gta3")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(portMasterSDRoot, "Data", "ports", "Grand Theft Auto 3.sh")
	body := `#!/bin/bash
GAMEDIR="` + dir + `"
if [[ ! -d "$GAMEDIR/data" ]]; then
  echo "Missing game files. Copy original game files to roms/ports/gta3." > $CUR_TTY
  sleep 5
  exit 1
fi
`
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":2,"name":"gta3.zip","items":["Grand Theft Auto 3.sh","gta3"],"attr":{"title":"Grand Theft Auto 3","inst":"Copy all files from the original game to roms/ports/gta3. The game requires assets from the classic version released in 2001 (not the Definitive Edition, 2021).\n\nIf needed, readjust analog sticks sensitivity in re3.ini."}}`
	if err := os.WriteFile(filepath.Join(dir, "port.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	report := portWhyReport("Grand Theft Auto 3", script)
	text := ""
	for _, is := range report.Issues {
		text += is.Title + "\n" + is.Detail + "\n"
	}
	if n := strings.Count(text, "classic version released in 2001"); n != 1 {
		t.Fatalf("the port's own note appears %d times, want once:\n%s", n, text)
	}
	if !strings.Contains(text, "What this port needs from you") {
		t.Errorf("the full note is not on the manage card:\n%s", text)
	}
	if !strings.Contains(text, "If needed, readjust analog sticks sensitivity in re3.ini.") {
		t.Errorf("the note's second paragraph is missing:\n%s", text)
	}
	if !strings.Contains(text, "Data/ports/gta3/data") {
		t.Errorf("the card does not name the game's data folder:\n%s", text)
	}
	if strings.Contains(text, "roms/ports/gta3") {
		t.Errorf("the manage note still names PortMaster's path:\n%s", text)
	}
	if strings.Contains(text, "Copy the file there") {
		t.Errorf("the card calls the folder a file:\n%s", text)
	}
}

// The launch card carries the port's own note, all of it, with PortMaster's
// generic ports path pointed at this card's folder: GTA III needs all files of
// the classic 2001 release, and for some ports the placement step is the second
// paragraph (JH-WACRN2).
func TestGameDiagPortInstructionsStraightToTheCard(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()

	dir := filepath.Join(portMasterSDRoot, "Data", "ports", "gta3")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(portMasterSDRoot, "Data", "ports", "Grand Theft Auto 3.sh")
	body := `#!/bin/bash
GAMEDIR="` + dir + `"
if [[ ! -d "$GAMEDIR/data" ]]; then
  echo "Missing game files." > $CUR_TTY
  exit 1
fi
`
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	write := func(inst string) {
		raw := `{"version":2,"name":"gta3.zip","items":["Grand Theft Auto 3.sh","gta3"],"attr":{"title":"Grand Theft Auto 3","inst":"` + strings.ReplaceAll(inst, "\n", "\\n") + `"}}`
		if err := os.WriteFile(filepath.Join(dir, "port.json"), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		portMetaForget()
	}
	card := func() string {
		report, _ := gameDiagPortLaunchReport("Grand Theft Auto 3", script, time.Time{})
		for _, is := range report.Issues {
			if gameDiagIsPortDataTitle(is.Title) {
				return is.Detail
			}
		}
		return ""
	}

	write("Copy all files from the original game to roms/ports/gta3. The game requires assets from the classic version released in 2001 (not the Definitive Edition, 2021).\n\nPut GTA3_Linux.pck in gamedata.")
	detail := card()
	for _, want := range []string{
		"Data/ports/gta3", // the card's folder, not PortMaster's roms/ path
		"classic version released in 2001",
		"Put GTA3_Linux.pck in gamedata.", // the second paragraph can be the copy step
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("launch detail %q does not name %q", detail, want)
		}
	}
	if strings.Contains(detail, "roms/ports/gta3") {
		t.Errorf("the launch detail still sends the player to PortMaster's path: %q", detail)
	}
	if !strings.HasSuffix(detail, "Start the port again when the files are in place.") {
		t.Errorf("the card does not end with the restart step: %q", detail)
	}
	// A note with a leading slash is retargeted too.
	write("Put the files in /roms/ports/gta3.")
	if detail := card(); !strings.Contains(detail, "Put the files in Data/ports/gta3.") || strings.Contains(detail, "/Data/ports/gta3") {
		t.Errorf("a leading-slash note was not retargeted: %q", detail)
	}
	// A long note is not cut at 500 runes: a copy step at its end survives.
	write(strings.Repeat("A", 700) + " Copy game.pck into the folder.")
	if detail := card(); !strings.Contains(detail, "Copy game.pck into the folder.") {
		t.Errorf("a 700-rune note lost its copy step: %q", detail)
	}
}

// Where a port's game files go: its gamedata folder when it has one, else the
// port's own folder, and the path written as the card shows it in a PC.
func TestPortGameDataFolder(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()

	dir := filepath.Join(portMasterSDRoot, "Data", "ports", "Half-Life")
	if err := os.MkdirAll(filepath.Join(dir, "binaries"), 0o755); err != nil {
		t.Fatal(err)
	}
	if folder, sub := portGameDataFolder(dir); folder != dir || sub != "" {
		t.Fatalf("no gamedata: got %q %q, want the port's own folder", folder, sub)
	}
	data := filepath.Join(dir, "gamedata")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	if folder, sub := portGameDataFolder(dir); folder != data || sub != "gamedata" {
		t.Fatalf("gamedata: got %q %q, want %q", folder, sub, data)
	}
	if got := gameDiagPortCardPath(data); got != "Data/ports/Half-Life/gamedata" {
		t.Fatalf("card path: %q, want Data/ports/Half-Life/gamedata", got)
	}
	// The card's detail names the folder on the card and the file the script
	// stops without, so a copy is made in the right place, one folder deep.
	detail := gameDiagPortDataDetail(dir, "valve/halflife.wad", false)
	for _, want := range []string{
		"Data/ports/Half-Life",
		"The port's startup script stops until valve/halflife.wad is there",
		"Copy the whole valve folder",
		"Data/ports/Half-Life/valve/halflife.wad",
		"not one folder deeper",
		"Start the port again when the files are in place",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail %q does not name %q", detail, want)
		}
	}
	if strings.Contains(detail, "file below") {
		t.Errorf("detail %q still points below instead of naming the file", detail)
	}
	// Without a file the script checks, the detail still says where a copy goes.
	plain := gameDiagPortDataDetail(dir, "", false)
	if !strings.Contains(plain, "Data/ports/Half-Life") || strings.Contains(plain, "startup script") {
		t.Errorf("detail without a checked file: %q", plain)
	}
	// A folder check (GTA III's data, JH-WACRN2) is a folder on the card: the
	// detail must not say only "copy the data folder" (re3 needs the rest of
	// the game's files too), and it must not call a folder a file.
	gtaDetail := gameDiagPortDataDetail(dir, "data", true)
	for _, want := range []string{
		"data folder",
		"Data/ports/Half-Life/data",
		"not only the files inside it",
		"Copy all the game's files",
	} {
		if !strings.Contains(gtaDetail, want) {
			t.Errorf("folder detail %q does not name %q", gtaDetail, want)
		}
	}
	if strings.Contains(gtaDetail, "Copy the file there") {
		t.Errorf("folder detail calls a folder a file: %q", gtaDetail)
	}
	// The finding names the port, so the card says whose data is missing, and
	// the port's own checks know it apart from their other findings.
	title := gameDiagPortDataTitle("Half-Life")
	if title != "Half-Life's game files are not there yet" || !gameDiagIsPortDataTitle(title) {
		t.Errorf("data finding title = %q", title)
	}
	if gameDiagIsPortDataTitle("Its game program could not be run") {
		t.Errorf("another finding counted as the data finding")
	}
}

// A port's start prepares PortMaster's files itself: a card with none installs
// them, and the TrimUI app without its control.txt is repaired (JH-7RKB39's
// card told the player to open PortMaster for a card JukaHub can set up).
func TestPortMasterLaunchNeed(t *testing.T) {
	for _, c := range []struct {
		control, launcher string
		app               bool
		install, repair   bool
	}{
		{"/mnt/SDCARD/Apps/PortMaster/PortMaster", "/mnt/SDCARD/Apps/PortMaster/launch.sh", true, false, false},
		{"/roms/ports/PortMaster", "", false, false, false},
		{"", "/mnt/SDCARD/Apps/PortMaster/launch.sh", true, false, true},
		{"", "", false, true, false},
		{"", "/mnt/SDCARD/Ports/PortMaster.sh", false, false, false},
	} {
		install, repair := portMasterLaunchNeedOf(c.control, c.app, c.launcher)
		if install != c.install || repair != c.repair {
			t.Errorf("control=%q app=%v launcher=%q: got install=%v repair=%v, want %v %v",
				c.control, c.app, c.launcher, install, repair, c.install, c.repair)
		}
	}
}

// GreenOvercast's settings folder (greenovercast_store.go): the last launch's
// log names the folder whose saved sign-in could not be read; the move to
// internal storage copies the small files but leaves that sign-in and the
// log on the card, and keeps the artwork cache there; a set-aside renames.
func TestGreenOvercastSettingsStore(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "card")
	card := filepath.Join(home, ".config", goSettingsDirName)
	priv := filepath.Join(root, "udisk", "config", goSettingsDirName)
	logPath := filepath.Join(root, "GreenOvercast.log")
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"settings.json", "tokens.bin", "tokens.key", goLogName} {
		write(filepath.Join(card, name), name)
	}
	// A log from before the folder was noted: HOME names it.
	write(logPath, "# JukaHub port launch x\n# HOME="+home+"\n"+portLogOutputMarker+
		"\nSelected video decoder: ffmpeg-software\nCredential store could not be read\nLifecycle: cold_start -> shutdown\n")
	dir, at := goStoreFailedIn(logPath)
	if !goSameDir(dir, card) || at.IsZero() {
		t.Fatalf("failed folder %q (at %v), want %q", dir, at, card)
	}
	if err := goMoveSettings(card, priv, false); err != nil {
		t.Fatal(err)
	}
	if !regularFile(filepath.Join(priv, "settings.json")) || regularFile(filepath.Join(priv, "tokens.bin")) ||
		regularFile(filepath.Join(priv, goLogName)) || !regularFile(filepath.Join(card, "tokens.bin")) {
		t.Fatal("move: settings copied; the unreadable sign-in and the log stay on the card")
	}
	if !dirExists(filepath.Join(card, goArtworkDirName)) {
		t.Fatal("the artwork cache belongs on the card")
	}
	// The noted folder wins over HOME; its sign-in is renamed, not deleted.
	write(filepath.Join(priv, "tokens.bin"), "new")
	write(logPath, "# HOME="+home+"\n# note: "+goSettingsNote+priv+" (internal storage)\n"+portLogOutputMarker+"\nCredential store could not be read\n")
	if dir, at = goStoreFailedIn(logPath); !goSameDir(dir, priv) {
		t.Fatalf("noted folder %q, want %q", dir, priv)
	}
	if note := goStoreSetAside(priv, at); note == "" || regularFile(filepath.Join(priv, "tokens.bin")) || goStoreAsideCount(priv) != 1 {
		t.Fatalf("set aside: note %q, count %d", note, goStoreAsideCount(priv))
	}
	// A launch that read its sign-in sets nothing aside.
	write(logPath, "# note: "+goSettingsNote+priv+"\n"+portLogOutputMarker+"\nLifecycle: cold_start -> sign_in\n")
	if dir, _ = goStoreFailedIn(logPath); dir != "" {
		t.Fatalf("clean launch named %q", dir)
	}
}

// What a launcher leaves in its group (read from /proc, outside data) is
// ended only when all of it is helpers: PortMaster's splash and shells
// waiting for it go, a LÖVE port or any other game keeps the screen.
func TestPortOrphanPick(t *testing.T) {
	pm := "/mnt/SDCARD/Apps/PortMaster/PortMaster"
	splash := portOrphan{pid: 20, ppid: 10, comm: "love.aarch64", argv: []string{pm + "/utils/love.aarch64", pm + "/utils/pmsplash/"}}
	// JukaHub's bash on the private glibc: /proc shows the loader's command line.
	rt := "/mnt/SDCARD/JukaHub/data/private-glibc/current"
	wrapper := portOrphan{pid: 10, ppid: 1, comm: "ld-linux-aarch6", argv: []string{rt + "/ld-linux-aarch64.so.1", "--inhibit-cache",
		"--library-path", rt, "--argv0", "/tmp/jukahub-port-runtime/bash/bash", rt + "/usr/bin/bash", "launch.sh"}}
	mapper := portOrphan{pid: 30, ppid: 1, comm: "gptokeyb"}
	lovePort := portOrphan{pid: 40, ppid: 1, comm: "love.aarch64", argv: []string{"./love.aarch64", "gamedata"}, cwd: "/mnt/SDCARD/Data/ports/balatro"}
	idle := portOrphan{pid: 50, ppid: 1, comm: "sh"}
	byCwd := portOrphan{pid: 60, ppid: 1, comm: "love.aarch64", argv: []string{"./love.aarch64", "."}, cwd: pm + "/utils/pmsplash"}
	for _, c := range []struct {
		name string
		left []portOrphan
		want int
	}{
		{"splash, its shell and a key mapper", []portOrphan{splash, wrapper, mapper}, 3},
		{"splash known by its folder", []portOrphan{byCwd}, 1},
		{"a LÖVE port is a game", []portOrphan{lovePort}, 0},
		{"a game beside the splash keeps everything", []portOrphan{splash, wrapper, lovePort}, 0},
		{"a shell with nothing under it is not a helper", []portOrphan{splash, wrapper, idle}, 0},
		{"a shell whose child left the group is not a helper", []portOrphan{splash, func() portOrphan { w := wrapper; w.outKids = 1; return w }()}, 0},
		{"nothing left", nil, 0},
	} {
		procs, labels := portOrphanPick(c.left)
		if len(procs) != c.want || (c.want > 0 && !pmSplashLeft(labels)) {
			t.Errorf("%s: %d to end (%q), want %d", c.name, len(procs), labels, c.want)
		}
	}
	if !pmFdInfoCloexec([]byte("pos:\t0\nflags:\t02100002\nmnt_id:\t21\n")) || pmFdInfoCloexec([]byte("pos:\t0\nflags:\t0100002\n")) {
		t.Error("fdinfo close-on-exec flag misread")
	}
}

// JukaHub's own port installer reads zips and PortMaster's catalogue (outside
// data): an entry that could land outside its folder, or PortMaster's own
// update, refuses the zip before anything is written; port.json keeps its
// fields and gets harbourmaster's status block; runtimes are found by the
// names port.json uses, aarch64 builds and https links with an MD5 only.
func TestPortNativeInstallPlan(t *testing.T) {
	mk := func(entries map[string]string, links ...string) []*zip.File {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		names := make([]string, 0, len(entries))
		for n := range entries {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			w, err := zw.Create(n)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(entries[n]))
		}
		for _, l := range links {
			h := &zip.FileHeader{Name: l}
			h.SetMode(os.ModeSymlink | 0o777)
			w, err := zw.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte("../../../etc"))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if zr == nil {
			t.Fatalf("zip: %v", err)
		}
		return zr.File
	}
	p, err := pnPlanZip(mk(map[string]string{
		"Balatro.sh": "#!/bin/bash\n", "balatro/port.json": `{"name":"balatro.zip"}`,
		"balatro/game/data.bin": "x", "README.md": "stray", "balatro/saves/": "",
	}, "balatro/lib/libz.so"))
	if err != nil || len(p.scripts) != 1 || p.scripts[0].rel != "Balatro.sh" || strings.Join(p.dirs, ",") != "balatro" ||
		p.manifest != "balatro/port.json" || len(p.files) != 2 || p.skipped != 2 || strings.Join(p.empty, ",") != "balatro/saves" {
		t.Fatalf("plan: %+v, %v", p, err)
	}
	if !pnPathWithin("/mnt/SDCARD/Apps/PortMaster/PortMaster", "/mnt/SDCARD/apps/portmaster/portmaster/libs") ||
		pnPathWithin("/mnt/SDCARD/Data/ports", "/mnt/SDCARD/Data/ports2") {
		t.Error("pnPathWithin")
	}
	for _, bad := range []map[string]string{
		{"../evil.sh": "x"},
		{"Port.sh": "x", "port/../../x": "x"},
		{"Port.sh": "x", "/abs/x": "x"},
		{"Port.sh": "x", `port\..\..\x`: "x"},
		{"Port.sh": "x", "C:/x": "x"},
		{"PortMaster.sh": "x", "PortMaster/control.txt": "x"},
		{"Port.sh": "x", "PortMaster./control.txt": "x"},
		{"Port.sh": "x", "Imgs/Port.png": "x"},
		{"port/only.txt": "x"},
	} {
		if _, err := pnPlanZip(mk(bad)); !errors.Is(err, errPnNotAPort) {
			t.Errorf("%v: got %v, want the zip refused", bad, err)
		}
	}
	sum := strings.Repeat("ab", 16)
	out, err := pnStatusJSON([]byte(`{"version":2,"name":"balatro.zip","attr":{"title":"Balatro","runtime":["love_11.5.squashfs"],"desc":"<b>"},"status":{"note":"kept"}}`),
		"balatro.zip", strings.ToUpper(sum), nil)
	meta, ok := parsePortJSON(out)
	if err != nil || !ok || meta.MD5 != sum || meta.Title != "Balatro" || len(meta.Runtime) != 1 ||
		!strings.Contains(string(out), `"note": "kept"`) || !strings.Contains(string(out), `"source": "PortMaster"`) || !strings.Contains(string(out), `"<b>"`) {
		t.Fatalf("status block: %s", out)
	}
	out, _ = pnStatusJSON(nil, "Foo.zip", sum, []string{"Foo.sh", "foo/"})
	if meta, ok := parsePortJSON(out); !ok || meta.Zip != "foo.zip" || len(meta.Items) != 2 || meta.MD5 != sum {
		t.Fatalf("made-up manifest: %s", out)
	}
	h := func(c string) string { return strings.Repeat(c, 32) }
	idx := pnParseRuntimes([]byte(`{"ports":{},"utils":{
		"mono-6.12.0.122-aarch64.squashfs":{"md5":"` + h("1") + `","url":"https://github.com/PortsMaster/x/mono-6.12.0.122-aarch64.squashfs"},
		"frt_3.7.x86_64.squashfs":{"runtime_name":"frt_3.7","runtime_arch":"x86_64","md5":"` + h("2") + `","url":"https://x/frt_3.7.x86_64.squashfs"},
		"frt_3.7.aarch64.squashfs":{"runtime_name":"frt_3.7","runtime_arch":"aarch64","md5":"` + h("3") + `","url":"https://x/frt_3.7.aarch64.squashfs"},
		"plain.squashfs":{"md5":"` + h("4") + `","url":"http://x/plain.squashfs"},
		"short.squashfs":{"md5":"123","url":"https://x/short.squashfs"}}}`))
	for name, want := range map[string]string{
		"mono-6.12.0.122-aarch64.squashfs": h("1"), "mono-6.12.0.122-aarch64": h("1"), "frt_3.7": h("3"), "plain": "", "short.squashfs": "",
	} {
		r, ok := pnRuntimeLookup(idx, name)
		if (want == "") == ok || (ok && r.MD5 != want) {
			t.Errorf("runtime %q: %+v, %v", name, r, ok)
		}
	}
	if pnRuntimeFile("frt_3.7") != "frt_3.7.squashfs" || pnRuntimeFile("../x") != "" || pnRuntimeFile("mono.squashfs") != "mono.squashfs" {
		t.Error("runtime file names")
	}
}

// A port whose declared runtime is missing cannot start offline: starting it
// left the port's script to download the runtime, fail, and stop seconds
// later with a missing program (JH-G546GQ: Do Not Take This Cat Home).
func TestPortRuntimeGateDecision(t *testing.T) {
	for _, tt := range []struct {
		missing int
		online  bool
		busy    bool
		running bool
		want    pnGateAction
	}{
		{0, false, false, false, pnGateStart},
		{1, true, false, false, pnGateDownload},
		{1, true, true, false, pnGateWait},
		{1, true, false, true, pnGateWait},
		{1, false, false, false, pnGateRefuse},
		{1, false, true, false, pnGateRefuse},
	} {
		if got := pnGateDecide(tt.missing, tt.online, tt.busy, tt.running); got != tt.want {
			t.Errorf("missing=%d online=%v busy=%v running=%v: got %d, want %d",
				tt.missing, tt.online, tt.busy, tt.running, got, tt.want)
		}
	}
	if got := pnRuntimeNeedLabel("renpy_8.3.4.squashfs"); got != "renpy_8.3.4" {
		t.Errorf("runtime label = %q", got)
	}
	if got := pnRuntimeNeedLabel("love_11.5"); got != "love_11.5" {
		t.Errorf("runtime label without extension = %q", got)
	}
}

// PortMaster's Python comes from python-build-standalone's SHA256SUMS: the
// chosen line decides both the file and the hash it must match.
func TestPortMasterPythonPick(t *testing.T) {
	h := func(c string) string { return strings.Repeat(c, 64) }
	sums := h("1") + "  cpython-3.11.17+20261026-aarch64-unknown-linux-gnu-install_only_stripped.tar.gz\n" +
		h("2") + "  cpython-3.11.18+20261026-aarch64-unknown-linux-gnu-install_only.tar.gz\n" +
		h("3") + " *cpython-3.11.18+20261026-aarch64-unknown-linux-gnu-install_only_stripped.tar.gz\n" +
		h("4") + "  cpython-3.11.18+20261026-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz\n" +
		h("5") + "  cpython-3.11.18+20261026-aarch64-unknown-linux-musl-install_only_stripped.tar.gz\n" +
		h("6") + "  cpython-3.12.12+20261026-aarch64-unknown-linux-gnu-install_only_stripped.tar.gz\n" +
		h("7") + "  cpython-3.11.18+20261026-aarch64-unknown-linux-gnu-debug-full.tar.zst\n" +
		"nothex  cpython-3.11.99+20261026-aarch64-unknown-linux-gnu-install_only_stripped.tar.gz\n"
	a, ok := pmPythonPick([]byte(sums))
	if !ok || a.SHA256 != h("3") || a.Tag != "20261026" || a.Minor != 11 || a.Patch != 18 || !a.Stripped ||
		a.Name != "cpython-3.11.18+20261026-aarch64-unknown-linux-gnu-install_only_stripped.tar.gz" {
		t.Fatalf("picked %+v, %v", a, ok)
	}
	if a, ok := pmPythonPick([]byte(h("6") + "  cpython-3.12.12+20261026-aarch64-unknown-linux-gnu-install_only.tar.gz\n")); !ok || a.Minor != 12 {
		t.Fatalf("3.12 fallback: %+v, %v", a, ok)
	}
	if _, ok := pmPythonPick([]byte(h("8") + "  cpython-3.14.1+20261026-aarch64-unknown-linux-gnu-install_only.tar.gz\n")); ok {
		t.Fatal("an untested Python version was accepted")
	}
}

// Without TRIMUI_EX, PortMaster's launcher runs as a copy in which only the
// ex_config line is conditional and TRIMUI_EX's python3 (the whole path word)
// names the Python in use.
func TestPortMasterLauncherPatch(t *testing.T) {
	const py = "/mnt/SDCARD/Apps/JukaHub/data/portmaster-runtime/python/bin/python3"
	src := "#!/bin/bash\r\n" +
		"source /mnt/SDCARD/System/etc/ex_config\r\n" +
		"  . \"/mnt/SDCARD/System/etc/ex_config\"; # TRIMUI_EX\r\n" +
		"[ -x /mnt/SDCARD/System/bin/python3 ] && /mnt/SDCARD/System/bin/python3 ./pugwash $PORTMASTER_CMDS\r\n" +
		"ls /mnt/SDCARD/System/bin/python3.11\r\n" +
		"source $(cat /x)/System/etc/ex_config\r\n" +
		"source /mnt/SDCARD/System/etc/ex_config &\r\n" +
		"echo done\r\n"
	out, changed := pmPatchLauncher([]byte(src), py)
	want := "#!/bin/bash\r\n" +
		"if [ -f \"/mnt/SDCARD/System/etc/ex_config\" ]; then source /mnt/SDCARD/System/etc/ex_config; fi\r\n" +
		"  if [ -f \"/mnt/SDCARD/System/etc/ex_config\" ]; then . \"/mnt/SDCARD/System/etc/ex_config\"; fi\r\n" +
		"[ -x " + py + " ] && " + py + " ./pugwash $PORTMASTER_CMDS\r\n" +
		"ls /mnt/SDCARD/System/bin/python3.11\r\n" +
		"source $(cat /x)/System/etc/ex_config\r\n" +
		"source /mnt/SDCARD/System/etc/ex_config &\r\n" +
		"echo done\r\n"
	if !changed || string(out) != want {
		t.Fatalf("patched launcher:\n%q\nwant\n%q", out, want)
	}
	if _, changed := pmPatchLauncher([]byte("#!/bin/sh\nexec ./pugwash\n"), py); changed {
		t.Fatal("a launcher without TRIMUI_EX lines was changed")
	}
	if out, _ := pmPatchLauncher([]byte("/mnt/SDCARD/System/bin/python3 x\n"), ""); string(out) != "/mnt/SDCARD/System/bin/python3 x\n" {
		t.Fatalf("no Python chosen, yet the path changed: %q", out)
	}
}

// The Python archive is unpacked without links (FAT card): bin links become
// small scripts, other links copies, the test suite is left out, and a path
// out of the folder stops the install.
func TestPortMasterPythonExtract(t *testing.T) {
	build := func(entries []tar.Header, bodies map[string]string) string {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		for _, h := range entries {
			body := bodies[h.Name]
			h.Size = int64(len(body))
			if h.Typeflag != tar.TypeReg {
				h.Size = 0
			}
			if err := tw.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if h.Size > 0 {
				if _, err := tw.Write([]byte(body)); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "py.tar.gz")
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := build([]tar.Header{
		{Name: "python/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "python/bin/python3.11", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "python/bin/python3", Typeflag: tar.TypeSymlink, Linkname: "python3.11"},
		{Name: "python/lib/libpython3.11.so.1.0", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "python/lib/libpython3.11.so", Typeflag: tar.TypeSymlink, Linkname: "libpython3.11.so.1.0"},
		{Name: "python/lib/python3.11/os.py", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "python/lib/python3.11/test/test_os.py", Typeflag: tar.TypeReg, Mode: 0o644},
	}, map[string]string{
		"python/bin/python3.11": "ELF", "python/lib/libpython3.11.so.1.0": "LIB",
		"python/lib/python3.11/os.py": "import sys", "python/lib/python3.11/test/test_os.py": "x",
	})
	dest := t.TempDir()
	if err := pmPythonExtract(context.Background(), good, dest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "bin", "python3")); err != nil || !strings.Contains(string(b), `exec "$(dirname "$0")/python3.11" "$@"`) {
		t.Fatalf("bin/python3: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "lib", "libpython3.11.so")); err != nil || string(b) != "LIB" {
		t.Fatalf("library link copy: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "lib", "python3.11", "test")); !os.IsNotExist(err) {
		t.Fatal("the test suite was unpacked")
	}
	// The install adds the PYSDL2_DLL_PATH guard beside the standard library;
	// a second call leaves it as it is.
	for i := 0; i < 2; i++ {
		if err := pmPythonEnsureSite(dest); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dest, "lib", "python3.11", "site-packages", "sitecustomize.py")); err != nil || string(b) != pmPythonSiteText {
		t.Fatalf("sitecustomize.py: %v", err)
	}
	bad := build([]tar.Header{{Name: "python/../../escape", Typeflag: tar.TypeReg, Mode: 0o644}}, map[string]string{"python/../../escape": "x"})
	if err := pmPythonExtract(context.Background(), bad, t.TempDir()); err == nil {
		t.Fatal("a path out of the folder was accepted")
	}
}
