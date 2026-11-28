package main

// dolphin_speed_test.go pins the one accuracy trade JukaHub takes back for a
// Dolphin build from before its aarch64 dual-core fix: the setting every level
// forces is also the one that froze these handhelds about ten seconds into a
// game (libretro/dolphin#462), and such a build is what plays when its update
// could not be fetched.

import "testing"

// dolphinSpeedOptValue is the value a table writes for key, "" when it writes
// none.
func dolphinSpeedOptValue(values []raScopeValue, key string) string {
	for _, v := range values {
		if v.Key == key {
			return v.Value
		}
	}
	return ""
}

func TestDolphinSpeedSingleCoreOverridesTheFile(t *testing.T) {
	table := dolphinSpeedSingleCore(dolphinSpeedTable(dolphinSpeedFast))
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", table), "dolphin_main_cpu_thread"); got != "disabled" {
		t.Fatalf("a one-thread build wrote dual core = %q, want disabled", got)
	}
	// An options file from an earlier launch already says "enabled", and that
	// is exactly the value that freezes this build.
	values, kept := dolphinSpeedValues("dolphin_main_cpu_thread = \"enabled\"\n", table)
	if got := dolphinSpeedOptValue(values, "dolphin_main_cpu_thread"); got != "disabled" {
		t.Fatalf("the file's dual core survived the one-thread table: %q (kept %v)", got, kept)
	}
}

func TestDolphinSpeedKeepsDualCoreOnAFixedBuild(t *testing.T) {
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", dolphinSpeedTable(dolphinSpeedFast)), "dolphin_main_cpu_thread"); got != "enabled" {
		t.Fatalf("a fixed build got dual core = %q, want enabled", got)
	}
}

func mustDolphinSpeedValues(t *testing.T, opt string, table []dolphinSpeedOpt) []raScopeValue {
	t.Helper()
	values, _ := dolphinSpeedValues(opt, table)
	return values
}
