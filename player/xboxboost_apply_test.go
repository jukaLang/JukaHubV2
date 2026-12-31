package main

// xboxboost_apply_test.go — the Xbox boost's other categories, against fake
// trees: the game's priority, the fast cluster it is held to, the swap setup,
// and what happens afterwards — the restore and the crash marker put back
// exactly the writes that landed and leave a value someone else changed since.
//
// The sysfs categories (parked cores, GPU and memory governors and floors, the
// card's read-ahead) are xboxboost_plan_test.go's. Every category here has the
// same contract: it writes, or it says in the log what it looked for and why
// it wrote nothing. A category that does neither is the failure these tests
// exist to catch.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeCluster writes one cpufreq policy, reached the way a CPU reaches it on
// the handheld (cpuN/cpufreq/scaling_governor, what the policy listing looks
// for), with the CPUs it holds and the top clock it reports.
func fakeCluster(t *testing.T, root string, first int, cpus string, topKHz string) {
	t.Helper()
	base := filepath.Join(root, "cpu"+strconv.Itoa(first), "cpufreq")
	fakeSysfs(t, base, "scaling_governor", "schedutil")
	fakeSysfs(t, base, "related_cpus", cpus)
	fakeSysfs(t, base, "cpuinfo_max_freq", topKHz)
}

// withRenice points the boost's renice at a function for one test, so the two
// answers — the kernel took it, the kernel refused — can both be provoked
// without a game.
func withRenice(t *testing.T, fn func(pid int) error) {
	t.Helper()
	old := xboxBoostRenice
	xboxBoostRenice = fn
	t.Cleanup(func() { xboxBoostRenice = old })
}

// The game's priority is a category like the others: when the kernel takes it
// the log says at what priority the game runs, and when it refuses the log
// says the priority was left alone, with the error.
func TestXboxBoostPriorityIsReportedEitherWay(t *testing.T) {
	withRenice(t, func(int) error { return nil })
	s := &xboxBoostSession{system: "Xbox"}
	s.started(1)
	if !s.reniced {
		t.Fatalf("renice succeeded and the session does not know it: %+v", s.details)
	}
	if details := strings.Join(s.details, "; "); !strings.Contains(details, "game at priority -5") {
		t.Errorf("the log does not say the game runs first: %q", details)
	}

	withRenice(t, func(int) error { return os.ErrPermission })
	refused := &xboxBoostSession{system: "Xbox"}
	refused.started(1)
	if refused.reniced {
		t.Fatalf("a refused renice was recorded as done")
	}
	if details := strings.Join(refused.details, "; "); !strings.Contains(details, "priority unchanged") {
		t.Errorf("a refused priority change said nothing: %q", details)
	}
}

// No fast cluster to hold a game to is a fact for the log — with the reason —
// not a line that simply does not appear.
func TestXboxBoostFastClusterSaysWhyItDidNotPin(t *testing.T) {
	one := t.TempDir()
	fakeCluster(t, one, 0, "0 1 2 3", "1800000")
	if note := xboxBoostFastClusterNote(one); !strings.Contains(note, "one CPU cluster") || !strings.Contains(note, one) {
		t.Errorf("a one-cluster chip (the A133P) was reported as %q, want the one policy and where it looked", note)
	}

	even := t.TempDir()
	fakeCluster(t, even, 0, "0 1 2 3", "1800000")
	fakeCluster(t, even, 4, "4 5 6 7", "1800000")
	if note := xboxBoostFastClusterNote(even); !strings.Contains(note, "every cluster tops at the same clock") {
		t.Errorf("two equal clusters were reported as %q, want no fast one", note)
	}

	small := t.TempDir()
	fakeCluster(t, small, 0, "0 1", "2000000")
	fakeCluster(t, small, 2, "2 3 4 5", "1400000")
	if note := xboxBoostFastClusterNote(small); !strings.Contains(note, "fewer than the 4") {
		t.Errorf("a two-CPU fast cluster was reported as %q, want why it is not used", note)
	}

	// The Smart Pro S: two clusters of four, the fast one at 2.0 GHz. Here the
	// pin is the plan's, and the note has nothing to say.
	full := t.TempDir()
	fakeCluster(t, full, 0, "0 1 2 3", "1400000")
	fakeCluster(t, full, 4, "4 5 6 7", "2000000")
	if note := xboxBoostFastClusterNote(full); note != "" {
		t.Errorf("a chip with a fast cluster was reported as %q, want no note (the pin reports itself)", note)
	}
	if cpus := xboxBoostFastCPUs(full); len(cpus) != 4 || cpus[0] != 4 {
		t.Errorf("fast CPUs = %v, want the 2.0 GHz cluster 4-7", cpus)
	}
}

// The swap setup is the one category JukaHub can leave undone for four
// different reasons; each has its own line.
func TestXboxBoostSwapNoteNamesEachReason(t *testing.T) {
	seen := map[string]string{}
	for _, c := range []struct {
		supported, asked, enabled bool
		want                      string
	}{
		{false, false, true, "this kernel has no compressed swap"},
		{true, true, true, "already under way"},
		{true, false, false, "Extra memory is off"},
		{true, false, true, "left to its own quiet moment"},
	} {
		got := xboxBoostSwapNote(c.supported, c.asked, c.enabled)
		if !strings.Contains(got, c.want) {
			t.Errorf("swap note(%v,%v,%v) = %q, want %q", c.supported, c.asked, c.enabled, got, c.want)
		}
		if other, dup := seen[got]; dup {
			t.Errorf("%q and %q are the same line: two reasons cannot share one", other, got)
		}
		seen[got] = got
	}
}

// withMarker points the crash marker at a test file for one test.
func withMarker(t *testing.T, dir string) string {
	t.Helper()
	marker := filepath.Join(dir, "jukahub-xbox-boost.json")
	old := xboxBoostMarkerPath
	xboxBoostMarkerPath = func() string { return marker }
	t.Cleanup(func() { xboxBoostMarkerPath = old })
	return marker
}

// boostTree is a fake handheld: a parked core, a Mali GPU under its driver's
// own name, and a card at the kernel's default read-ahead.
type boostTree struct {
	online, governor, readAhead string
}

func newBoostTree(t *testing.T) (boostTree, []saverSysfsWrite) {
	t.Helper()
	dir := t.TempDir()
	cpufreq := filepath.Join(dir, "cpufreq")
	devfreq := filepath.Join(dir, "devfreq")
	block := filepath.Join(dir, "block")
	withSysRoots(t, cpufreq, devfreq, block)
	withMarker(t, dir)

	tree := boostTree{
		online:    fakeSysfs(t, dir, "cpufreq/cpu3/online", "0"),
		governor:  fakeSysfs(t, dir, "devfreq/mali0/governor", "simple_ondemand"),
		readAhead: fakeSysfs(t, dir, "block/mmcblk1/queue/read_ahead_kb", "128"),
	}
	fakeSysfs(t, dir, "devfreq/mali0/available_governors", "simple_ondemand performance")

	plan := append(xboxBoostCorePlan(cpufreq), xboxBoostGPUPlan(devfreq)...)
	plan = append(plan, xboxBoostReadAheadPlanFor("mmcblk1")...)
	if len(plan) != 3 {
		t.Fatalf("the fake handheld's plan is %+v, want three writes (core, GPU, read-ahead)", plan)
	}
	return tree, plan
}

// The end of a game puts back exactly what landed, and nothing else: a value
// the player (or the port) set after the boost wrote it is theirs.
func TestXboxBoostRestorePutsBackOnlyWhatLanded(t *testing.T) {
	tree, plan := newBoostTree(t)
	s := &xboxBoostSession{}
	s.applyLocked(plan)

	if got := saverReadTrimmed(tree.governor); got != "performance" {
		t.Fatalf("the GPU governor is %q, want the boost's performance", got)
	}
	if len(s.writes) != 3 {
		t.Fatalf("the session holds %d writes, want the three that landed", len(s.writes))
	}

	// Someone else's value, set while the game played.
	if err := os.WriteFile(tree.governor, []byte("msm-adreno-tz\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s.restoreLocked()

	if got := saverReadTrimmed(tree.online); got != "0" {
		t.Errorf("the woken core is %q after the game, want it parked again", got)
	}
	if got := saverReadTrimmed(tree.readAhead); got != "128" {
		t.Errorf("the card's read-ahead is %q after the game, want 128 back", got)
	}
	if got := saverReadTrimmed(tree.governor); got != "msm-adreno-tz" {
		t.Errorf("the GPU governor is %q, want the msm-adreno-tz someone set during the game left alone", got)
	}
}

// A JukaHub that died mid-game leaves a marker; the next start puts back every
// category the apply path had written — no more and, above all, no less.
func TestXboxBoostCrashMarkerCoversEveryAppliedCategory(t *testing.T) {
	tree, plan := newBoostTree(t)
	s := &xboxBoostSession{}
	s.applyLocked(plan)

	raw, err := os.ReadFile(xboxBoostMarkerPath())
	if err != nil {
		t.Fatalf("a boosted game left nothing for a crash to put back: %v", err)
	}
	var m xboxBoostMarker
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("the marker is not readable: %v", err)
	}
	if len(m.Writes) != len(plan) {
		t.Fatalf("the marker holds %d writes, want the %d the apply path made: %+v", len(m.Writes), len(plan), m.Writes)
	}
	want := map[string]bool{
		filepath.Clean(tree.online):    false,
		filepath.Clean(tree.governor):  false,
		filepath.Clean(tree.readAhead): false,
	}
	for _, w := range m.Writes {
		p := filepath.Clean(w.Path)
		if _, ok := want[p]; !ok {
			t.Errorf("the marker covers %s, which the boost does not write", p)
		}
		want[p] = true
	}
	for p, seen := range want {
		if !seen {
			t.Errorf("the marker does not cover %s, so a crash would leave it raised", p)
		}
	}

	// The next start, with the same fake handheld.
	xboxBoostRecover()

	if got := saverReadTrimmed(tree.online); got != "0" {
		t.Errorf("after a crash the woken core is %q, want 0", got)
	}
	if got := saverReadTrimmed(tree.governor); got != "simple_ondemand" {
		t.Errorf("after a crash the GPU governor is %q, want simple_ondemand", got)
	}
	if got := saverReadTrimmed(tree.readAhead); got != "128" {
		t.Errorf("after a crash the read-ahead is %q, want 128", got)
	}
	if regularFile(xboxBoostMarkerPath()) {
		t.Errorf("the marker survived its own restore: %s", xboxBoostMarkerPath())
	}
}
