//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testPlan(app string, exeSize int64) probationPlan {
	return probationPlan{
		From: "JukaHub-old", To: "JukaHub-new", Journal: "j1", Saved: "s1",
		ExeSize: exeSize,
		Dirs:    []string{"."},
		Files:   []probationFile{{Name: "JukaHub", Stored: "old", Size: exeSize, Mode: 0o755}},
	}
}

func TestProbationParse(t *testing.T) {
	plan, err := probationParse([]byte("version 1\nfrom old\nto new\nexe 12\ndir .\nfile JukaHub\told\t12\t0755\ndrop release.json\n"))
	if err != nil {
		t.Fatal(err)
	}
	if plan.From != "old" || plan.To != "new" || plan.ExeSize != 12 || len(plan.Files) != 1 || len(plan.Drop) != 1 {
		t.Fatalf("parsed plan = %#v", plan)
	}
	for _, bad := range []string{
		"version 2\nfrom a\nto b\nexe 1\ndir .\nfile JukaHub\told\t1\n",
		"version 1\nfrom a\nto b\nexe 0\ndir .\nfile JukaHub\told\t1\n",
		"version 1\nfrom a\nto b\nexe 1\nfile ../JukaHub\told\t1\n",
		"version 1\nfrom a\nto b\nexe 1\nfile JukaHub\t../old\t1\n",
		"version 1\nfrom a\nto b\nexe 1\nfile JukaHub\told\tx\n",
		"version 1\nfrom a\nto b\nexe 1\ndir ../x\nfile JukaHub\told\t1\n",
	} {
		if _, err := probationParse([]byte(bad)); err == nil {
			t.Errorf("accepted bad plan %q", bad)
		}
	}
}

func TestProbationRestore(t *testing.T) {
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "JukaHub"), []byte("new build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "old"), []byte("old build"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := testPlan(app, int64(len("new build")))
	if err := probationRestore(app, plan, "hang", "frame", 134, 1234, 7); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(app, "JukaHub"))
	if err != nil || string(got) != "old build" {
		t.Fatalf("restored JukaHub = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(app, probationRestoring)); !os.IsNotExist(err) {
		t.Errorf("restore marker still exists: %v", err)
	}
	note, err := os.ReadFile(filepath.Join(app, probationRescued))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"from JukaHub-old", "to JukaHub-new", "reason hang", "stage frame", "rc 134", "pid 1234", "log 7"} {
		if !strings.Contains(string(note), want) {
			t.Errorf("rescued note lacks %q:\n%s", want, note)
		}
	}
	if _, err := os.Stat(filepath.Join(app, "JukaHub.rescue-tmp")); !os.IsNotExist(err) {
		t.Errorf("temporary copy still exists: %v", err)
	}
}

func TestProbationStart(t *testing.T) {
	app := t.TempDir()
	logPath := filepath.Join(app, "boot.log")
	exe := []byte("1234567890")
	if err := os.WriteFile(filepath.Join(app, "JukaHub"), exe, 0o755); err != nil {
		t.Fatal(err)
	}
	planText := "version 1\nfrom JukaHub-old\nto JukaHub-new\nexe 10\ndir .\nfile JukaHub\told\t10\t0755\n"
	if err := os.WriteFile(filepath.Join(app, probationName), []byte(planText), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "old"), exe, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_PROBATION_LIMIT", "7")
	st := probationStart(app, logPath)
	if st == nil || st.limit != 7 || st.plan.To != "JukaHub-new" {
		t.Fatalf("start state = %#v", st)
	}
	if got, _ := os.ReadFile(filepath.Join(app, probationTriesName)); string(got) != "1\n" {
		t.Errorf("tries = %q", got)
	}
	st = probationStart(app, logPath)
	if st == nil || st.limit != 7 {
		t.Fatalf("second start state = %#v", st)
	}
	if err := os.WriteFile(filepath.Join(app, probationTriesName), []byte("5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st := probationStart(app, logPath); st != nil {
		t.Fatalf("a sixth start was watched: %#v", st)
	}
	if _, err := os.Stat(filepath.Join(app, probationName)); !os.IsNotExist(err) {
		t.Errorf("plan remains after six starts: %v", err)
	}
}

func TestProbationVerdict(t *testing.T) {
	app := t.TempDir()
	logPath := filepath.Join(app, "boot.log")
	plan := testPlan(app, 10)
	if err := os.WriteFile(filepath.Join(app, probationName), []byte("version 1\nfrom a\nto b\nexe 10\ndir .\nfile JukaHub\told\t10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, probationCheckName), []byte("frame 42\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, probationKillName), []byte("noinput 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &probationState{plan: plan}
	why, seen, undo := probationVerdict(app, logPath, st, 42, 0, false)
	if !undo || why != "noinput" || seen != "frame" {
		t.Fatalf("verdict = %q/%q/%v", why, seen, undo)
	}
	if err := os.WriteFile(filepath.Join(app, probationCheckName), []byte("ready 42\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if why, seen, undo := probationVerdict(app, logPath, st, 42, 0, false); undo || why != "" || seen != "" {
		t.Fatalf("ready verdict = %q/%q/%v", why, seen, undo)
	}
	if _, err := os.Stat(filepath.Join(app, probationName)); !os.IsNotExist(err) {
		t.Errorf("plan remains after a ready verdict: %v", err)
	}
}

func TestProbationHangRestores(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	app := t.TempDir()
	logPath := filepath.Join(app, "boot.log")
	old, newBuild := []byte("old build"), []byte("new build")
	if err := os.WriteFile(filepath.Join(app, "JukaHub"), newBuild, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "old"), old, 0o755); err != nil {
		t.Fatal(err)
	}
	planText := "version 1\nfrom JukaHub-old\nto JukaHub-new\nexe " + itoa(len(newBuild)) + "\ndir .\nfile JukaHub\told\t" + itoa(len(old)) + "\t0755\n"
	if err := os.WriteFile(filepath.Join(app, probationName), []byte(planText), 0o644); err != nil {
		t.Fatal(err)
	}
	st := probationStart(app, logPath)
	if st == nil {
		t.Fatal("the plan was not watched")
	}
	cmd := exec.Command(sleep, "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()
	probationWatch(app, logPath, cmd.Process.Pid, st.plan, 1, nil)
	_ = cmd.Wait()
	why, seen, undo := probationVerdict(app, logPath, st, cmd.Process.Pid, 134, false)
	if !undo || why != "hang" || seen != "none" {
		t.Fatalf("verdict = %q/%q/%v", why, seen, undo)
	}
	if err := probationRestore(app, st.plan, why, seen, 134, cmd.Process.Pid, st.logAt); err != nil {
		t.Fatal(err)
	}
	probationDrop(app)
	got, err := os.ReadFile(filepath.Join(app, "JukaHub"))
	if err != nil || string(got) != string(old) {
		t.Fatalf("restored JukaHub = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(app, probationRescued)); err != nil {
		t.Fatalf("no rescued note: %v", err)
	}
}

func TestProbationWatchHang(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	app := t.TempDir()
	logPath := filepath.Join(app, "boot.log")
	cmd := exec.Command(sleep, "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()
	plan := testPlan(app, 1)
	if err := os.WriteFile(filepath.Join(app, probationName), []byte("version 1\nfrom a\nto b\nexe 1\ndir .\nfile JukaHub\told\t1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		probationWatch(app, logPath, cmd.Process.Pid, plan, 1, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("watchdog did not stop a hung start")
	}
	why, err := os.ReadFile(filepath.Join(app, probationKillName))
	if err != nil || !strings.HasPrefix(string(why), "hang ") {
		t.Fatalf("kill reason = %q, %v", why, err)
	}
	_ = cmd.Wait()
}

func TestProbationWatchReady(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	app := t.TempDir()
	logPath := filepath.Join(app, "boot.log")
	cmd := exec.Command(sleep, "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()
	plan := testPlan(app, 1)
	if err := os.WriteFile(filepath.Join(app, probationName), []byte("version 1\nfrom a\nto b\nexe 1\ndir .\nfile JukaHub\told\t1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, probationCheckName), []byte("ready "+itoa(cmd.Process.Pid)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		probationWatch(app, logPath, cmd.Process.Pid, plan, 5, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("watchdog did not accept a ready start")
	}
	if _, err := os.Stat(filepath.Join(app, probationKillName)); !os.IsNotExist(err) {
		t.Errorf("a ready start was stopped: %v", err)
	}
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
