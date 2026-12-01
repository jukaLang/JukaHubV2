package main

// xboxboost_plan.go — what the Xbox boost raises in sysfs, and what it says
// when a node it wanted is not there.
//
// This half of xboxboost_linux.go is here, without a build tag, because it is
// file reading and formatting rather than kernel calls: the tests build a fake
// /sys tree (a devfreq GPU under another name, a memory controller with no
// governor, a card already read ahead) and check the plan it produces. A
// tuning step that quietly finds nothing on the handheld is a tuning step that
// never happened, which is why every category also has a note saying why it was
// skipped (xboxBoostPlanNotes).

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// xboxBoostPinMin is the fewest CPUs a fast cluster needs to hold a game to
// (xboxboost_hub_linux.go pins; the plan side decides whether there is one, so
// the number lives here, with no build tag).
const xboxBoostPinMin = 4

// xboxBoostCorePlan brings every parked CPU online: cpuN/online reading 0.
// cpu0 usually has no switch at all, and a CPU the kernel will not take
// online just refuses the write.
func xboxBoostCorePlan(root string) []saverSysfsWrite {
	matches, _ := filepath.Glob(filepath.Join(root, "cpu[0-9]*", "online"))
	sort.Slice(matches, func(i, j int) bool { return xboxBoostCPUIndex(matches[i]) < xboxBoostCPUIndex(matches[j]) })
	var plan []saverSysfsWrite
	for _, p := range matches {
		if !xboxBoostWritable(p) {
			continue
		}
		if saverReadTrimmed(p) == "0" {
			plan = append(plan, saverSysfsWrite{Path: p, Original: "0", Written: "1"})
		}
	}
	return plan
}

// xboxBoostCPUIndex is N of a .../cpuN/online path, for a numeric order.
func xboxBoostCPUIndex(p string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(filepath.Dir(p)), "cpu"))
	if err != nil {
		return 1 << 30
	}
	return n
}

// xboxBoostGPUName reports a devfreq device that is a GPU's. The name is
// whatever the kernel's driver registered: the A133P's PowerVR GE8300 node is
// named for its address and "gpu" on the JukaHub OS layers, while a Mali,
// Vivante or Adreno driver registers "mali0", "galcore", "kgsl-3d0" or the
// address alone. Matching only "gpu" left the Smart Pro S's GPU at its own
// governor and said nothing about it.
func xboxBoostGPUName(name string) bool {
	name = strings.ToLower(name)
	if xboxBoostMemName(name) {
		return false
	}
	for _, frag := range []string{"gpu", "mali", "vivante", "galcore", "kgsl", "panfrost", "lima", "drm"} {
		if strings.Contains(name, frag) {
			return true
		}
	}
	return false
}

// xboxBoostGPUPlan raises every GPU devfreq node: the performance governor
// where the node offers one, else the floor up to the ceiling, so whatever
// governor runs cannot clock the GPU down between frames.
func xboxBoostGPUPlan(root string) []saverSysfsWrite {
	return xboxBoostDevfreqPlan(root, xboxBoostGPUName)
}

// xboxBoostMemPlan raises the memory controller's devfreq node the same way
// (xboxBoostMemName: "dramfreq", "dmc"…), where the kernel has one.
func xboxBoostMemPlan(root string) []saverSysfsWrite {
	return xboxBoostDevfreqPlan(root, xboxBoostMemName)
}

// xboxBoostDevfreqPlan raises every devfreq node under root whose name match
// accepts: its performance governor, else its floor up to its ceiling.
func xboxBoostDevfreqPlan(root string, match func(name string) bool) []saverSysfsWrite {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var plan []saverSysfsWrite
	for _, e := range entries {
		if !match(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		govPath := filepath.Join(dir, "governor")
		gov := saverReadTrimmed(govPath)
		if gov == "performance" {
			continue
		}
		if gov != "" && xboxBoostListed(saverReadTrimmed(filepath.Join(dir, "available_governors")), "performance") {
			plan = append(plan, saverSysfsWrite{Path: govPath, Original: gov, Written: "performance"})
			continue
		}
		minPath := filepath.Join(dir, "min_freq")
		minRaw := saverReadTrimmed(minPath)
		maxRaw := saverReadTrimmed(filepath.Join(dir, "max_freq"))
		lo, errLo := strconv.ParseInt(minRaw, 10, 64)
		hi, errHi := strconv.ParseInt(maxRaw, 10, 64)
		if errLo == nil && errHi == nil && lo > 0 && hi > lo {
			plan = append(plan, saverSysfsWrite{Path: minPath, Original: minRaw, Written: maxRaw})
		}
	}
	return plan
}

// xboxBoostReadAheadPlanFor raises the read-ahead of one whole disk (mmcblk1
// for the card) to xboxBoostReadAheadKB, where it is lower.
func xboxBoostReadAheadPlanFor(disk string) []saverSysfsWrite {
	if !xboxBoostDiskName(disk) {
		return nil
	}
	p := filepath.Join(xboxBoostBlockRoot, disk, "queue", "read_ahead_kb")
	cur := saverReadTrimmed(p)
	n, err := strconv.Atoi(cur)
	if err != nil || n < 0 || n >= xboxBoostReadAheadKB || !xboxBoostWritable(p) {
		return nil
	}
	return []saverSysfsWrite{{Path: p, Original: cur, Written: strconv.Itoa(xboxBoostReadAheadKB)}}
}

// xboxBoostListed reports whether a space-separated sysfs list names want.
func xboxBoostListed(list, want string) bool {
	for _, f := range strings.Fields(list) {
		if f == want {
			return true
		}
	}
	return false
}

// xboxBoostPlanNotes says, for each kind of node the boost wanted and did not
// write, why: the node was not there at all (and where it looked), or it was
// there and offered nothing to raise. A boost that finds no GPU node used to
// look exactly like one that raised it — the log said nothing either way.
// Pure but for reading the tree.
func xboxBoostPlanNotes(target string, writes []saverSysfsWrite) []string {
	var notes []string
	notes = append(notes, xboxBoostDevfreqNote(cpufreqRoot, func(string) bool { return true },
		"CPU online switch", writes)...)
	notes = append(notes, xboxBoostDevfreqNote(xboxBoostDevfreqRoot, xboxBoostGPUName,
		"GPU devfreq node", writes)...)
	notes = append(notes, xboxBoostDevfreqNote(xboxBoostDevfreqRoot, xboxBoostMemName,
		"memory controller devfreq node", writes)...)
	return append(notes, xboxBoostDiskNote(target, writes)...)
}

// xboxBoostDevfreqNote reports a category of node with no write in writes: a
// write is one of the node folders' files (cpuN/online, gpu0/governor), so the
// node it went to is the name of that file's folder.
func xboxBoostDevfreqNote(root string, match func(string) bool, what string, writes []saverSysfsWrite) []string {
	root = filepath.Clean(filepath.FromSlash(root))
	for _, w := range writes {
		node := filepath.Dir(filepath.Clean(filepath.FromSlash(w.Path)))
		if filepath.Dir(node) == root && match(filepath.Base(node)) {
			return nil
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return []string{"no " + what + " to raise (" + root + " is not there)"}
	}
	var found []string
	for _, e := range entries {
		if e.IsDir() && match(e.Name()) {
			found = append(found, e.Name())
		}
	}
	if len(found) == 0 {
		return []string{"no " + what + " to raise (looked in " + root + ")"}
	}
	sort.Strings(found)
	return []string{what + " " + strings.Join(found, ", ") + " left as it is (no performance governor and no floor to raise)"}
}

// xboxBoostSwapNote says why the swap setup was not started early for this
// launch (xboxboostSwapEarly): Extra memory off, no compressed swap on this
// kernel, or the setup this run already asked for. Pure, so the four answers
// can be pinned; a category that acts on nothing and says nothing is what the
// log used to look like.
func xboxBoostSwapNote(supported, asked, enabled bool) string {
	switch {
	case !supported:
		return "swap: this kernel has no compressed swap, Extra memory only on the handheld"
	case asked:
		return "swap: its setup for this run is already under way"
	case !enabled:
		return "swap left to its own quiet moment (Extra memory is off)"
	}
	return "swap left to its own quiet moment"
}

// xboxBoostFastCPUs lists the CPUs of the fastest cluster when the chip has
// clusters of different top clocks and that one has xboxBoostPinMin CPUs or
// more; nil otherwise. (The pinning itself is xboxboost_hub_linux.go's.)
func xboxBoostFastCPUs(root string) []int {
	cpus, _ := xboxBoostFastCluster(root)
	return cpus
}

// xboxBoostFastCluster is xboxBoostFastCPUs with the reason it found no
// cluster to hold a game to — "" when it found one, in which case the pin
// itself reports whether the kernel took it. The A523's four 2.0 GHz cores are
// what a game is held to; a chip with one clock (the A133P) has nothing to
// choose and the log says so instead of leaving a category silent.
func xboxBoostFastCluster(root string) ([]int, string) {
	dirs := cpufreqPolicyDirs(root)
	if len(dirs) < 2 {
		return nil, fmt.Sprintf("one CPU cluster (%d policy in %s), nothing to pin to", len(dirs), root)
	}
	type cluster struct {
		top  int64
		cpus []int
	}
	var clusters []cluster
	for _, d := range dirs {
		var cpus []int
		for _, f := range strings.Fields(strings.ReplaceAll(saverReadTrimmed(filepath.Join(d, "related_cpus")), ",", " ")) {
			if n, err := strconv.Atoi(f); err == nil && n >= 0 && n < 1024 {
				cpus = append(cpus, n)
			}
		}
		top := readKHzFile(filepath.Join(d, "cpuinfo_max_freq"))
		if len(cpus) > 0 && top > 0 {
			clusters = append(clusters, cluster{top: top, cpus: cpus})
		}
	}
	if len(clusters) < 2 {
		return nil, fmt.Sprintf("no two clusters with CPUs and a top clock in %s, nothing to pin to", root)
	}
	sort.SliceStable(clusters, func(i, j int) bool { return clusters[i].top > clusters[j].top })
	if clusters[0].top == clusters[len(clusters)-1].top {
		return nil, fmt.Sprintf("every cluster tops at the same clock (%d kHz), no fast one", clusters[0].top)
	}
	if len(clusters[0].cpus) < xboxBoostPinMin {
		return nil, fmt.Sprintf("the fastest cluster has %d CPUs (%d kHz), fewer than the %d a game is held to",
			len(clusters[0].cpus), clusters[0].top, xboxBoostPinMin)
	}
	return clusters[0].cpus, ""
}

// xboxBoostFastClusterNote is the log line for a launch that was not held to a
// fast cluster because the chip has none to choose: "" when one exists (then a
// failed pin has already said why).
func xboxBoostFastClusterNote(root string) string {
	if cpus := xboxBoostFastCPUs(root); len(cpus) > 0 {
		return ""
	}
	_, why := xboxBoostFastCluster(root)
	return why
}

// xboxBoostDiskNote reports the read-ahead: the game's disk, whether the write
// happened, and why not.
func xboxBoostDiskNote(target string, writes []saverSysfsWrite) []string {
	for _, w := range writes {
		if filepath.Base(w.Path) == "read_ahead_kb" {
			return nil
		}
	}
	disk := xboxBoostGameDisk(target)
	if disk == "" {
		return []string{"card read-ahead unchanged (the game is on no block device with a queue)"}
	}
	return []string{"card read-ahead on " + disk + " unchanged (already " +
		saverReadTrimmed(filepath.Join(xboxBoostBlockRoot, disk, "queue", "read_ahead_kb")) +
		" KB or not writable)"}
}
