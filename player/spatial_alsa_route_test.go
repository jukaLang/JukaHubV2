package main

// spatial_alsa_route_test.go — the route check must not run on a launch that
// cannot use it, and a known TrimUI must answer it without a filesystem call.
// JH-XTAFXJ's port launch held the UI thread for 1.71 s in os.Stat of
// /usr/trimui, after the launch had already dropped the page cache.

import (
	"os"
	"os/exec"
	"slices"
	"testing"
)

// spatialRouteFakeFileInfo gives the route answer just the one method it
// reads, so the folder fallback can be tested without /usr/trimui.
type spatialRouteFakeFileInfo struct {
	os.FileInfo
	dir bool
}

func (f spatialRouteFakeFileInfo) IsDir() bool { return f.dir }

// TestSpatialChildEnvOffDoesNotCheckTheRoute: with spatial audio off in games,
// the child's environment must be returned before the route is asked. That
// question is a filesystem check on the first call, and a port launch asks it
// on the UI thread.
func TestSpatialChildEnvOffDoesNotCheckTheRoute(t *testing.T) {
	prevApplies := spatialRouteAppliesFor
	prevSettings := spatialSettingsLive.Load()
	t.Cleanup(func() {
		spatialRouteAppliesFor = prevApplies
		spatialSettingsLive.Store(prevSettings)
	})
	checked := 0
	spatialRouteAppliesFor = func() bool {
		checked++
		return true
	}
	spatialSettingsLive.Store(&spatialSettings{Mode: "headphones", Games: false})

	env := []string{"HOME=/", "PATH=/bin"}
	got := spatialChildEnv(&exec.Cmd{Path: "sh", Args: []string{"sh"}}, env)
	if checked != 0 {
		t.Fatalf("spatial audio is off, but the system route was checked %d time(s)", checked)
	}
	if !slices.Equal(got, env) {
		t.Fatalf("the child's environment changed with spatial audio off: %q, want %q", got, env)
	}
}

// TestSpatialSystemRouteKnownTrimuiSkipsTheFilesystem: a device JukaHub has
// already identified needs no stat of /usr/trimui, so a launch cannot wait on
// the card for that answer.
func TestSpatialSystemRouteKnownTrimuiSkipsTheFilesystem(t *testing.T) {
	calls := 0
	got := spatialSystemRouteAnswer(
		func() bool { return true },
		func(string) (os.FileInfo, error) {
			calls++
			return nil, os.ErrNotExist
		})
	if !got {
		t.Fatal("a known TrimUI was not given the system audio route")
	}
	if calls != 0 {
		t.Fatalf("a known TrimUI still made %d stat call(s)", calls)
	}
}

// TestSpatialSystemRouteFolderFallback: a device JukaHub does not name still
// gets the route from /usr/trimui, as before.
func TestSpatialSystemRouteFolderFallback(t *testing.T) {
	got := spatialSystemRouteAnswer(
		func() bool { return false },
		func(string) (os.FileInfo, error) {
			return spatialRouteFakeFileInfo{dir: true}, nil
		})
	if !got {
		t.Fatal("a /usr/trimui folder no longer gives the system audio route")
	}
	got = spatialSystemRouteAnswer(
		func() bool { return false },
		func(string) (os.FileInfo, error) { return nil, os.ErrNotExist })
	if got {
		t.Fatal("a missing /usr/trimui gave the system audio route")
	}
}
