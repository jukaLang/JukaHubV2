package main

// xboxboost_plan_test.go — the Xbox boost's sysfs plans against a fake /sys
// tree. The handheld is the only place the real one exists, and a tuning step
// that quietly finds nothing looks exactly like one that worked: these tests
// pin what each plan does with a node under a name the old matcher missed, a
// node with no governor to switch, a card already read ahead, and a write the
// kernel refuses (which must be reported, not swallowed).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSysfs writes rel under root inside a test tree.
func fakeSysfs(t *testing.T, root, rel, body string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// withSysRoots points the boost's roots at a test tree for the length of one
// test: cpufreq, devfreq and block all move together.
func withSysRoots(t *testing.T, cpufreq, devfreq, block string) {
	t.Helper()
	oldCPU, oldDev, oldBlock := cpufreqRoot, xboxBoostDevfreqRoot, xboxBoostBlockRoot
	cpufreqRoot, xboxBoostDevfreqRoot, xboxBoostBlockRoot = cpufreq, devfreq, block
	t.Cleanup(func() { cpufreqRoot, xboxBoostDevfreqRoot, xboxBoostBlockRoot = oldCPU, oldDev, oldBlock })
}

// A GPU whose driver registers its own name — Mali's "mali0" on the Smart Pro
// S, or an address-only node — used to be invisible to the plan, which looked
// for "gpu" in the name and found nothing: the GPU stayed at its governor and
// the log said nothing.
func TestXboxBoostGPUPlanFindsAnUndernamedNode(t *testing.T) {
	dir := t.TempDir()
	fakeSysfs(t, dir, "mali0/governor", "simple_ondemand")
	fakeSysfs(t, dir, "mali0/available_governors", "simple_ondemand performance")
	withSysRoots(t, filepath.Join(dir, "cpufreq"), dir, filepath.Join(dir, "block"))

	plan := xboxBoostGPUPlan(dir)
	if len(plan) != 1 || filepath.Base(plan[0].Path) != "governor" || plan[0].Written != "performance" {
		t.Fatalf("mali0's governor plan = %+v, want one write of performance", plan)
	}
	if plan[0].Original != "simple_ondemand" {
		t.Fatalf("original = %q, want simple_ondemand (what the restore puts back)", plan[0].Original)
	}
	// The restore and the crash marker both ask xboxBoostWritable whether a
	// path is the boost's; a governor on the widened name has to pass.
	if !xboxBoostWritable(plan[0].Path) {
		t.Fatalf("%s is not recognised as a boost path, so nothing would put it back", plan[0].Path)
	}
}

// A node with no governor at all (some drivers only expose a frequency range)
// is raised by its floor instead, and a node already at performance is left.
func TestXboxBoostDevfreqPlanRaisesTheFloorAndLeavesPerformance(t *testing.T) {
	dir := t.TempDir()
	fakeSysfs(t, dir, "1c40000.gpu/min_freq", "156000000")
	fakeSysfs(t, dir, "1c40000.gpu/max_freq", "384000000")
	fakeSysfs(t, dir, "dmc/governor", "performance")
	fakeSysfs(t, dir, "dmc/available_governors", "performance simple_ondemand")
	withSysRoots(t, filepath.Join(dir, "cpufreq"), dir, filepath.Join(dir, "block"))

	plan := xboxBoostGPUPlan(dir)
	if len(plan) != 1 || filepath.Base(plan[0].Path) != "min_freq" || plan[0].Written != "384000000" {
		t.Fatalf("floor plan = %+v, want min_freq raised to 384000000", plan)
	}
	if mem := xboxBoostMemPlan(dir); len(mem) != 0 {
		t.Fatalf("a memory node already at performance was written again: %+v", mem)
	}
}

func TestXboxBoostCorePlanBringsOnlyParkedCoresOnline(t *testing.T) {
	dir := t.TempDir()
	fakeSysfs(t, dir, "cpu0/online", "1")
	fakeSysfs(t, dir, "cpu4/online", "0")
	fakeSysfs(t, dir, "cpu5/online", "1")
	withSysRoots(t, dir, filepath.Join(dir, "devfreq"), filepath.Join(dir, "block"))

	plan := xboxBoostCorePlan(dir)
	if len(plan) != 1 {
		t.Fatalf("parked-core plan = %+v, want one write", plan)
	}
	if got := filepath.ToSlash(plan[0].Path); !strings.HasSuffix(got, "cpu4/online") || plan[0].Written != "1" {
		t.Fatalf("wrote %s = %q, want cpu4/online = 1", got, plan[0].Written)
	}
}

// Every category the boost wanted and did not write says why: no such node
// (and where it looked), a node left as it is, or a card already read ahead.
// Silence is what made a boost that raised nothing look like a success.
func TestXboxBoostPlanNotesExplainWhatWasNotRaised(t *testing.T) {
	dir := t.TempDir()
	cpufreq := filepath.Join(dir, "cpufreq")
	devfreq := filepath.Join(dir, "devfreq")
	block := filepath.Join(dir, "block")
	if err := os.MkdirAll(devfreq, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeSysfs(t, dir, "devfreq/kgsl-3d0/governor", "msm-adreno-tz")
	fakeSysfs(t, dir, "devfreq/kgsl-3d0/available_governors", "msm-adreno-tz simple_ondemand")
	withSysRoots(t, cpufreq, devfreq, block)

	notes := strings.Join(xboxBoostPlanNotes("", nil), " | ")
	if !strings.Contains(notes, "CPU online switch") || !strings.Contains(notes, cpufreq) {
		t.Errorf("a boost with no cpufreq tree said nothing about the cores: %q", notes)
	}
	if !strings.Contains(notes, "kgsl-3d0 left as it is") {
		t.Errorf("a GPU node with no performance governor was reported as %q, want it named as left alone", notes)
	}
	if !strings.Contains(notes, "card read-ahead unchanged") {
		t.Errorf("the read-ahead of a game on no disk was not mentioned: %q", notes)
	}
	// A written node is not a gap: the GPU's note goes once it took a write.
	writes := xboxBoostGPUPlan(devfreq)
	if len(writes) != 0 {
		t.Fatalf("kgsl-3d0 has no performance governor, so the plan is %+v, want none", writes)
	}
	notes = strings.Join(xboxBoostPlanNotes("", []saverSysfsWrite{{
		Path: filepath.Join(devfreq, "kgsl-3d0", "min_freq"), Original: "1", Written: "2",
	}}), " | ")
	if strings.Contains(notes, "GPU devfreq node") {
		t.Errorf("a GPU that took a floor write is still reported as a gap: %q", notes)
	}
}

func TestXboxBoostReadAheadPlanRaisesOnlyALowValue(t *testing.T) {
	dir := t.TempDir()
	fakeSysfs(t, dir, "mmcblk1/queue/read_ahead_kb", "128")
	withSysRoots(t, filepath.Join(dir, "cpufreq"), filepath.Join(dir, "devfreq"), dir)

	plan := xboxBoostReadAheadPlanFor("mmcblk1")
	if len(plan) != 1 || plan[0].Written != "1024" || plan[0].Original != "128" {
		t.Fatalf("read-ahead plan = %+v, want 128 → 1024", plan)
	}
	fakeSysfs(t, dir, "mmcblk1/queue/read_ahead_kb", "2048")
	if plan := xboxBoostReadAheadPlanFor("mmcblk1"); len(plan) != 0 {
		t.Fatalf("a card already read ahead was written again: %+v", plan)
	}
	if plan := xboxBoostReadAheadPlanFor("../etc"); len(plan) != 0 {
		t.Fatalf("a disk name with a path in it was accepted: %+v", plan)
	}
}

// A write the kernel refuses is a line in the details, not a silence: the
// game keeps playing, and the log says which value stayed as it was.
func TestXboxBoostApplyReportsARefusedWrite(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker.json")
	old := xboxBoostMarkerPath
	xboxBoostMarkerPath = func() string { return marker }
	t.Cleanup(func() { xboxBoostMarkerPath = old })

	good := fakeSysfs(t, dir, "cpu4/online", "0")
	// A folder that is not there: the write fails with ENOENT, exactly as a
	// node the kernel does not expose does.
	bad := filepath.Join(dir, "missing", "online")
	s := &xboxBoostSession{}
	s.applyLocked([]saverSysfsWrite{
		{Path: good, Original: "0", Written: "1"},
		{Path: bad, Original: "0", Written: "1"},
	})

	if got := saverReadTrimmed(good); got != "1" {
		t.Fatalf("%s = %q, want the write to land", good, got)
	}
	details := strings.Join(s.details, "; ")
	if !strings.Contains(details, bad+" left as it is") {
		t.Fatalf("a refused write was not reported: %q", details)
	}
	if len(s.writes) != 1 || s.writes[0].Path != good {
		t.Fatalf("only the value that took should be recorded for the restore: %+v", s.writes)
	}
	if !regularFile(marker) {
		t.Fatalf("%s was not written: a crash could not put the value back", marker)
	}
}
