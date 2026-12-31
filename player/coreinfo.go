package main

// coreinfo.go — the .info beside a libretro core, and the one line in it
// RetroArch crashes without.
//
// RetroArch reads <core>.info from libretro_info_path for every core it finds
// (on these handhelds: the RetroArch folder's .retroarch/cores) and keeps a
// core info entry either way: a core installed without an .info still gets
// one, with no system id at all. RetroArch 1.20's GET_STATUS answer — the
// network command interface behind JukaHub's in-game menu pause, save slots
// and cheats — copies that system id without checking it:
//
//	char reply[4096]; ... strlcpy(reply+_len, core_info->system_id, sizeof(reply)-_len)
//
// and a NULL system id ends RetroArch on the first status question. That is
// what ended two PS2 games on a Smart Pro on 2026-11-28, the moment Select +
// L2 was held for the in-game menu (JH-ZCUCJG, JH-4GTJER: SIGSEGV at 0x0 with
// the destination already 19 bytes into the buffer, "GET_STATUS PLAYING ", and
// the source NULL).
//
// JukaHub writes ARMSX2's .info itself (ps2_setup.go), and asks no core
// without a system id for its status (savestate_resume.go).

import (
	"os"
	"path/filepath"
	"strings"
)

// coreInfoPath is the .info RetroArch reads for the core at path: the core's
// own name with .info, beside it. "" when path is not a core file.
func coreInfoPath(core string) string {
	core = strings.TrimSpace(core)
	ext := filepath.Ext(core)
	if ext == "" || (!strings.EqualFold(ext, ".so") && !strings.EqualFold(ext, ".dll")) {
		return ""
	}
	return strings.TrimSuffix(core, ext) + ".info"
}

// coreFileIsCore reports whether path is a libretro core file, the kind
// RetroArch keeps a .info for beside it.
func coreFileIsCore(path string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(path)))
	return strings.HasSuffix(base, "_libretro.so") || strings.HasSuffix(base, "_libretro.dll")
}

// coreInfoSystemID is the systemid line of the .info beside the core at path,
// "" when there is no .info, it cannot be read, or it names no system. Card
// I/O: one small read.
func coreInfoSystemID(core string) string {
	infoPath := coreInfoPath(core)
	if infoPath == "" {
		return ""
	}
	data, err := os.ReadFile(infoPath)
	if err != nil {
		return ""
	}
	v, _ := raConfigGet(string(data), "systemid")
	return strings.TrimSpace(v)
}
