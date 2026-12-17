package main

// homeidleframe_check_test.go — PERF-12's proof.
//
// It builds the player, runs its headless dummy-driver CLI check in an isolated
// folder, and requires the check to report a clean batch for Home, the Games
// library and Downloads. The check copies each quiet screen's cached frame 200
// times per batch; a per-frame allocation in that path makes every batch dirty,
// so this test fails if the capability regresses.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestIdleFrameAllocations(t *testing.T) {
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("go tool not found: %v", err)
	}

	runDir := tempRunDir(t)
	bin := filepath.Join(runDir, "JukaHub-alloc-check")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command(goTool, "build", "-o", bin, ".")
	build.Dir = "."
	t.Logf("building player into %s with %s", bin, goTool)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build player for the allocation check: %v\n%s", err, out)
	}
	t.Logf("build finished")

	copyCheckFile(t, "jukaconfig.json", runDir, true)
	for _, name := range []string{"Inter-Regular.ttf", "Inter-SemiBold.ttf", "background.jpg", "JukaPlayer.png", "config.json"} {
		copyCheckFile(t, name, runDir, false)
	}
	if runtime.GOOS == "windows" {
		for _, dll := range []string{"SDL2.dll", "SDL2_image.dll", "SDL2_ttf.dll"} {
			src := ""
			for _, pattern := range []string{dll, filepath.Join(".sdl2", "*", "bin", dll)} {
				matches, _ := filepath.Glob(pattern)
				if len(matches) > 0 {
					src = matches[0]
					break
				}
			}
			if src == "" {
				t.Fatalf("%s not found for the headless check", dll)
			}
			data, err := os.ReadFile(src)
			if err != nil {
				t.Fatalf("read %s: %v", src, err)
			}
			if err := os.WriteFile(filepath.Join(runDir, dll), data, 0o755); err != nil {
				t.Fatalf("copy %s: %v", dll, err)
			}
		}
	}

	// The probe waits up to 60 s for each of the three screens to settle
	// before measuring, so the outer deadline has to sit above that: a busy
	// machine (another build running beside the suite) must slow this check
	// down, not fail it.
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--screenshot-mode", "--idle-frame-alloc-check")
	cmd.Dir = runDir
	cmd.Env = append(os.Environ(),
		"SDL_VIDEODRIVER=dummy",
		"SDL_AUDIODRIVER=dummy",
		"JUKAHUB_STARTUP_STATE="+filepath.Join(runDir, "startup-state.json"),
		"APPDATA="+runDir,
		"LOCALAPPDATA="+runDir,
		"XDG_CONFIG_HOME="+runDir,
		"HOME="+runDir,
	)
	t.Logf("running allocation check in %s", runDir)
	out, err := cmd.CombinedOutput()
	t.Logf("allocation check exited err=%v out=%d bytes", err, len(out))
	// The probe's own lines carry the evidence: what each batch allocated and
	// how long it took, so a failure here can be read rather than guessed at.
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "idle-frame-alloc-check") {
			t.Log(strings.TrimSpace(line))
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("headless idle-frame check timed out\n%s", out)
	}
	if err != nil {
		t.Fatalf("headless idle-frame check failed: %v\n%s", err, out)
	}
	for _, screen := range []string{"home", "library", "downloads"} {
		prefix := "idle-frame-alloc-check: " + screen + " PASS"
		line := ""
		for _, l := range strings.Split(string(out), "\n") {
			if strings.Contains(l, prefix) {
				line = l
				break
			}
		}
		if line == "" {
			t.Fatalf("headless idle-frame check had no passing %s screen\n%s", screen, out)
		}
		for _, want := range []string{"best batch of 200 frames allocated 0 copying and 0 on the fast path", "8 batches, 1600 frames copied"} {
			if !strings.Contains(line, want) {
				t.Fatalf("headless idle-frame check's %s line lacks %q: %s", screen, want, strings.TrimSpace(line))
			}
		}
	}
	for _, marker := range []string{"idle-frame-alloc-check: library fixture:", "idle-frame-alloc-check: downloads fixture:"} {
		if !strings.Contains(string(out), marker) {
			t.Fatalf("headless idle-frame check did not report %q\n%s", marker, out)
		}
	}
}

func copyCheckFile(t *testing.T, name, dir string, required bool) {
	t.Helper()
	if _, err := os.Stat(name); err != nil {
		if required {
			t.Fatalf("%s is missing next to the player", name)
		}
		return
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		t.Fatalf("copy %s: %v", name, err)
	}
}
