package main

// corepark.go — the Smart Pro S's big cores are off while the menus are quiet.
//
// The A523 has two clusters of four. Lowering the big cluster's clock still
// leaves its cores powered, so while a menu (or the idle screen) is in front
// and the little cores have little to do, JukaHub parks the big ones through
// cpuN/online. They come back as soon as the menus get busy, and before
// anything else takes the screen: a game, video, music, a real-time app or
// the voice assistant.
//
// Part of Auto performance (autoperf.go): with Automatic CPU speed off, or a
// clock set by hand, nothing is parked. Only cores JukaHub parked are brought
// back, and a marker in the temp directory brings them back after a crash.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	// coreParkQuietSamples ticks in a row below coreParkQuietAll park the big
	// cluster; one tick above autoPerfUpAll brings it back.
	coreParkQuietSamples = 3
	coreParkQuietAll     = 35.0
)

var coreParkDevice = DetectDevice

var coreParkMarkerPath = func() string {
	return filepath.Join(os.TempDir(), "jukahub-parked-cores.json")
}

// coreParkState is guarded by autoPerf.mu.
type coreParkState struct {
	quiet  int
	parked []string // cpuN/online files JukaHub wrote 0 to
	policy string   // the parked cluster's resolved cpufreq directory
}

var corePark coreParkState

func coreParkResolved(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return dir
}

// coreParkBigCluster is the faster of two clusters: its policy directory and
// its cores' online files. Nothing when there is only one cluster.
func coreParkBigCluster(root string) (policy string, online []string) {
	dirs := cpufreqPolicyDirs(root)
	if len(dirs) < 2 {
		return "", nil
	}
	var top, low int64
	for _, dir := range dirs {
		khz := readKHzFile(filepath.Join(dir, "cpuinfo_max_freq"))
		if khz <= 0 {
			return "", nil
		}
		if khz > top {
			top, policy = khz, dir
		}
		if low == 0 || khz < low {
			low = khz
		}
	}
	if top == low {
		return "", nil
	}
	for _, id := range strings.Fields(saverReadTrimmed(filepath.Join(policy, "related_cpus"))) {
		n, err := strconv.Atoi(id)
		if err != nil || n == 0 {
			continue
		}
		path := filepath.Join(root, "cpu"+id, "online")
		if saverReadTrimmed(path) == "1" && canWriteFile(path) {
			online = append(online, path)
		}
	}
	return coreParkResolved(policy), online
}

func (p *coreParkState) park() {
	if len(p.parked) > 0 {
		return
	}
	policy, online := coreParkBigCluster(cpufreqRoot)
	if len(online) == 0 {
		return
	}
	// The marker first: a crash between two writes must still be undone.
	if data, err := json.Marshal(online); err == nil {
		_ = os.WriteFile(coreParkMarkerPath(), data, 0o600)
	}
	for _, path := range online {
		if os.WriteFile(path, []byte("0\n"), 0o644) == nil {
			p.parked = append(p.parked, path)
		}
	}
	if len(p.parked) > 0 {
		p.policy = policy
		logDebug("power", "menus are quiet: %d big cores off", len(p.parked))
	}
}

func (p *coreParkState) release() {
	p.quiet = 0
	if len(p.parked) == 0 {
		return
	}
	failed := false
	for _, path := range p.parked {
		if err := os.WriteFile(path, []byte("1\n"), 0o644); err != nil {
			failed = true
			logWarn("power", "could not bring a core back: %v", err)
		}
	}
	p.parked, p.policy = nil, ""
	if !failed {
		_ = os.Remove(coreParkMarkerPath())
	}
}

// visible drops the parked cluster from a list of policy directories.
func (p *coreParkState) visible(dirs []string) []string {
	if p.policy == "" {
		return dirs
	}
	return slices.DeleteFunc(slices.Clone(dirs), func(dir string) bool {
		return coreParkResolved(dir) == p.policy
	})
}

// autoPerfParkLocked is one tick's parking decision, after Auto has followed
// the app in front. Under autoPerf.mu.
func autoPerfParkLocked(allBusy float64, sampled, wait bool) {
	s := &autoPerf.sess
	wanted := !wait && s.active && s.class == autoPerfClassMenu &&
		!s.manual && !s.foreign && !s.boost && !s.fixed &&
		coreParkDevice() == DeviceTrimuiSmartProS
	switch {
	case !wanted || (sampled && allBusy > autoPerfUpAll):
		if len(corePark.parked) > 0 {
			corePark.release()
			if s.active {
				s.dirs = autoPerfPolicyDirs()
			}
		}
		corePark.quiet = 0
	case sampled && allBusy < coreParkQuietAll:
		if corePark.quiet++; corePark.quiet >= coreParkQuietSamples {
			corePark.park()
			s.dirs = autoPerfPolicyDirs()
		}
	default:
		corePark.quiet = 0
	}
}

// coreParkRecover brings back the cores a run that died left parked. The temp
// directory is shared: only online switches inside cpufreqRoot are written.
func coreParkRecover() {
	data, err := os.ReadFile(coreParkMarkerPath())
	if err != nil {
		return
	}
	defer os.Remove(coreParkMarkerPath())
	var paths []string
	if json.Unmarshal(data, &paths) != nil {
		return
	}
	for _, path := range paths {
		if filepath.Base(path) == "online" && filepath.Dir(filepath.Dir(path)) == filepath.Clean(cpufreqRoot) &&
			saverReadTrimmed(path) == "0" {
			_ = os.WriteFile(path, []byte("1\n"), 0o644)
		}
	}
}
