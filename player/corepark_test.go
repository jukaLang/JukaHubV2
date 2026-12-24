package main

import (
	"os"
	"path/filepath"
	"testing"
)

func coreParkTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(path, value string) {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for policy, v := range map[string][2]string{"policy0": {"1416000", "0 1 2 3"}, "policy4": {"2160000", "4 5 6 7"}} {
		write("cpufreq/"+policy+"/cpuinfo_max_freq", v[0])
		write("cpufreq/"+policy+"/related_cpus", v[1])
	}
	for _, cpu := range []string{"cpu4", "cpu5", "cpu6", "cpu7"} {
		write(cpu+"/online", "1\n")
	}
	old, oldMarker := cpufreqRoot, coreParkMarkerPath
	marker := filepath.Join(t.TempDir(), "parked.json")
	cpufreqRoot, coreParkMarkerPath = root, func() string { return marker }
	t.Cleanup(func() { cpufreqRoot, coreParkMarkerPath = old, oldMarker })
	return root
}

func TestCoreParkParksAndReleasesTheBigCluster(t *testing.T) {
	root := coreParkTree(t)
	online := func() string { return saverReadTrimmed(filepath.Join(root, "cpu5/online")) }
	var p coreParkState
	p.park()
	if len(p.parked) != 4 || online() != "0" {
		t.Fatalf("parked %v, cpu5 online %q", p.parked, online())
	}
	if left := p.visible(cpufreqPolicyDirs(root)); len(left) != 1 || filepath.Base(left[0]) != "policy0" {
		t.Fatalf("visible policies: %v", left)
	}
	p.release()
	if online() != "1" {
		t.Fatalf("cpu5 online %q after release", online())
	}
	if _, err := os.Stat(coreParkMarkerPath()); !os.IsNotExist(err) {
		t.Fatalf("marker left behind: %v", err)
	}
}

func TestCoreParkRecoversAfterACrash(t *testing.T) {
	root := coreParkTree(t)
	var p coreParkState
	p.park()
	coreParkRecover()
	if got := saverReadTrimmed(filepath.Join(root, "cpu7/online")); got != "1" {
		t.Fatalf("cpu7 online %q after recovery", got)
	}
}
