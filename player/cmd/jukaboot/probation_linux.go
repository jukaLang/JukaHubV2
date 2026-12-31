//go:build linux

package main

// The update probation, in Go: player/launch.sh's watchdog and restore, for
// JukaHub OS's launcher. An update's first starts are watched from outside the
// process (player/updrescue.go): the new JukaHub must write "ready <pid>" to
// .start-check within the limit. A start that hangs before its first frame,
// crashes, or has no input is stopped with SIGABRT (so the Go runtime prints
// its goroutine stacks), its backups are put back, and .update-rescued tells
// the restored build what happened. This is the same plan, marker and note
// format the shell launcher uses; the two must stay in step.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	probationName      = ".update-probation"
	probationTriesName = ".update-probation-tries"
	probationCheckName = ".start-check"
	probationRescued   = ".update-rescued"
	probationRestoring = ".update-restoring"
	probationKillName  = ".update-probation-kill"
	probationMaxPlan   = 1 << 20
	probationMaxTries  = 5
	probationLimit     = 120
	probationRetry     = 45
)

type probationFile struct {
	Name   string
	Stored string
	Size   int64
	Mode   uint32
}

type probationPlan struct {
	From, To, Journal, Saved string
	ExeSize                  int64
	Dirs                     []string
	Files                    []probationFile
	Drop                     []string
}

type probationState struct {
	plan  probationPlan
	limit int
	logAt int64
}

func probationSafeName(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\t\r\n\\") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func probationSafeStored(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, "/\\\t\r\n ")
}

func probationSafeDir(dir string) bool {
	if dir == "" || strings.ContainsAny(dir, "\t\r\n\\") {
		return false
	}
	for _, part := range strings.Split(strings.TrimPrefix(dir, "/"), "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

func probationParse(data []byte) (probationPlan, error) {
	var p probationPlan
	version, exe := "", ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		switch key {
		case "version":
			version = val
		case "from":
			p.From = val
		case "to":
			p.To = val
		case "journal":
			p.Journal = val
		case "saved":
			p.Saved = val
		case "exe":
			exe = val
		case "dir":
			if !probationSafeDir(val) {
				return p, fmt.Errorf("unusable folder %q", val)
			}
			p.Dirs = append(p.Dirs, val)
		case "file":
			fields := strings.Split(val, "\t")
			if len(fields) < 2 || len(fields) > 4 {
				return p, fmt.Errorf("unusable file line %q", val)
			}
			f := probationFile{Name: fields[0], Stored: fields[1]}
			if !probationSafeName(f.Name) || !probationSafeStored(f.Stored) {
				return p, fmt.Errorf("unusable file %q", f.Name)
			}
			if len(fields) > 2 {
				n, err := strconv.ParseInt(fields[2], 10, 64)
				if err != nil || n < 0 {
					return p, fmt.Errorf("unusable size for %q", f.Name)
				}
				f.Size = n
			}
			if len(fields) > 3 {
				m, err := strconv.ParseUint(fields[3], 8, 32)
				if err != nil || m > 0o777 {
					return p, fmt.Errorf("unusable mode for %q", f.Name)
				}
				f.Mode = uint32(m)
			}
			p.Files = append(p.Files, f)
		case "drop":
			if !probationSafeName(val) {
				return p, fmt.Errorf("unusable file %q", val)
			}
			p.Drop = append(p.Drop, val)
		}
	}
	if version != "1" {
		return p, fmt.Errorf("plan version %q", version)
	}
	n, err := strconv.ParseInt(exe, 10, 64)
	if err != nil || n <= 0 {
		return p, errors.New("no JukaHub size")
	}
	p.ExeSize = n
	if len(p.Files) == 0 {
		return p, errors.New("no files")
	}
	return p, nil
}

func probationRead(path string) (probationPlan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return probationPlan{}, err
	}
	if len(data) > probationMaxPlan {
		return probationPlan{}, errors.New("the plan is too large")
	}
	return probationParse(data)
}

func probationSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return -1
	}
	return st.Size()
}

func probationDrop(app string) {
	for _, name := range []string{probationName, probationTriesName, probationCheckName, probationKillName} {
		_ = os.Remove(filepath.Join(app, name))
	}
}

// probationStart prepares the next start under the plan. It returns nil when
// there is no plan, it cannot be followed, or the update is no longer the
// binary installed. It logs the reason and drops the plan in those cases,
// exactly as launch.sh does.
func probationStart(app, logPath string) *probationState {
	_ = os.Remove(filepath.Join(app, probationCheckName))
	_ = os.Remove(filepath.Join(app, probationKillName))
	plan, err := probationRead(filepath.Join(app, probationName))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			appendLine(logPath, "update check: .update-probation is not a plan this launcher can follow; this start is not watched")
			probationDrop(app)
		}
		return nil
	}
	probationCleanTmp(app, plan)
	if got, want := probationSize(filepath.Join(app, "JukaHub")), plan.ExeSize; got != want {
		appendLine(logPath, fmt.Sprintf("update check: JukaHub is not the build the update installed (%s bytes, the update's has %d); not watching it", probationSizeText(got), want))
		probationDrop(app)
		return nil
	}
	tries := 0
	if data, err := os.ReadFile(filepath.Join(app, probationTriesName)); err == nil {
		s := strings.TrimSpace(string(data))
		if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 9999 {
			tries = n
		}
	}
	tries++
	if tries > probationMaxTries {
		appendLine(logPath, fmt.Sprintf("update check: %s had five starts that ended without a verdict; no longer watching it", plan.To))
		probationDrop(app)
		return nil
	}
	_ = os.WriteFile(filepath.Join(app, probationTriesName), []byte(strconv.Itoa(tries)+"\n"), 0o644)
	limit := probationLimit
	if v := strings.TrimSpace(os.Getenv("JUKAHUB_PROBATION_LIMIT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 3 && n <= 3600 {
			limit = n
		}
	}
	if tries > 1 {
		limit = probationRetry
		if v := strings.TrimSpace(os.Getenv("JUKAHUB_PROBATION_LIMIT")); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 3 && n <= 3600 {
				limit = n
			}
		}
	}
	logAt := int64(-1)
	if st, err := os.Stat(logPath); err == nil {
		logAt = st.Size()
	}
	appendLine(logPath, fmt.Sprintf("update check: start %d of %s; %s comes back if it shows no working screen within %ds",
		tries, plan.To, probationFrom(plan), limit))
	syncAll()
	return &probationState{plan: plan, limit: limit, logAt: logAt}
}

func probationSizeText(n int64) string {
	if n < 0 {
		return "no"
	}
	return strconv.FormatInt(n, 10)
}

func probationFrom(p probationPlan) string {
	if p.From == "" {
		return "the previous version"
	}
	return p.From
}

func probationCheck(path string) (stage string, pid int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", 0
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return "", 0
	}
	n, err := strconv.Atoi(fields[1])
	if err != nil {
		return "", 0
	}
	return fields[0], n
}

func probationProcStart(pid int) (string, bool) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", false
	}
	_, rest, ok := strings.Cut(string(data), ") ")
	if !ok {
		return "", false
	}
	fields := strings.Fields(rest)
	if len(fields) < 20 {
		return "", false
	}
	return fields[19], true
}

func probationProcGone(pid int, start string) bool {
	got, ok := probationProcStart(pid)
	if !ok || got != start {
		return true
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return true
	}
	_, rest, ok := strings.Cut(string(data), ") ")
	if !ok {
		return true
	}
	fields := strings.Fields(rest)
	return len(fields) == 0 || fields[0] == "Z"
}

// probationWatch is launch.sh's probation_watch: one start's watchdog. stop is
// closed when the child has ended or the launcher is shutting down, so it
// never acts on a later process.
func probationWatch(app, logPath string, pid int, plan probationPlan, limit int, stop <-chan struct{}) {
	start, ok := probationProcStart(pid)
	if !ok {
		return
	}
	elapsed := 0
	why := "hang"
watch:
	for elapsed < limit {
		select {
		case <-stop:
			return
		case <-time.After(time.Second):
		}
		if probationProcGone(pid, start) {
			return
		}
		if !isFile(filepath.Join(app, probationName)) {
			return
		}
		stage, checkPID := probationCheck(filepath.Join(app, probationCheckName))
		if checkPID == pid {
			switch stage {
			case "ready":
				return
			case "noinput":
				why = "noinput"
				elapsed++
				break watch
			}
		}
		// Time it spends paused (SIGSTOP, a debugger) is not its start's.
		if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
			if _, rest, ok := strings.Cut(string(data), ") "); ok {
				f := strings.Fields(rest)
				if len(f) > 0 && (f[0] == "T" || f[0] == "t") {
					continue
				}
			}
		}
		elapsed++
	}
	if probationProcGone(pid, start) {
		return
	}
	_ = os.WriteFile(filepath.Join(app, probationKillName), []byte(fmt.Sprintf("%s %d\n", why, elapsed)), 0o644)
	if why == "noinput" {
		appendLine(logPath, fmt.Sprintf("update check: JukaHub has no working input %ds into its start; stopping it", elapsed))
	} else {
		appendLine(logPath, fmt.Sprintf("update check: JukaHub showed no working screen within %ds; stopping it (its goroutine stacks follow)", elapsed))
	}
	_ = unix.Kill(pid, unix.SIGABRT)
	for i := 0; i < 5; i++ {
		time.Sleep(time.Second)
		if probationProcGone(pid, start) {
			return
		}
		if i == 4 {
			if unix.Kill(pid, unix.SIGKILL) == nil {
				appendLine(logPath, "update check: JukaHub did not stop; killed it")
			}
		}
	}
}

// probationCleanTmp removes copies a restore that stopped left beside their
// targets.
func probationCleanTmp(app string, plan probationPlan) {
	for _, f := range plan.Files {
		_ = os.Remove(filepath.Join(app, f.Name+".rescue-tmp"))
	}
}

// probationFind returns the backup for a plan file from the first folder that
// has it, as launch.sh's probation_find.
func probationFind(app string, plan probationPlan, stored string) (string, bool) {
	for _, dir := range plan.Dirs {
		if !probationSafeDir(dir) {
			continue
		}
		p := filepath.Join(app, filepath.FromSlash(dir))
		if filepath.IsAbs(dir) {
			p = dir
		}
		p = filepath.Join(p, stored)
		if probationSize(p) >= 0 {
			return p, true
		}
	}
	return "", false
}

func probationCopy(src, dst string, mode uint32) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	perm := os.FileMode(0o644)
	if mode != 0 {
		perm = os.FileMode(mode)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(dst, perm)
	}
	if err != nil {
		_ = os.Remove(dst)
	}
	return err
}

func probationNote(path string, plan probationPlan, why, seen string, rc, pid int, logAt int64) error {
	body := "# launch.sh undid an update that did not start; JukaHub reads and removes this (player/updrescue.go)\n" +
		"from " + plan.From + "\n" +
		"to " + plan.To + "\n" +
		"journal " + plan.Journal + "\n" +
		"saved " + plan.Saved + "\n" +
		"reason " + why + "\n" +
		"rc " + strconv.Itoa(rc) + "\n" +
		"stage " + seen + "\n" +
		"pid " + strconv.Itoa(pid) + "\n" +
		"log " + strconv.FormatInt(logAt, 10) + "\n"
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
		return err
	}
	syncAll()
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// probationRestore copies every backup beside its target, writes the note as
// the restore marker, then renames the copies into place. Nothing is replaced
// unless every copy is ready.
func probationRestore(app string, plan probationPlan, why, seen string, rc, pid int, logAt int64) error {
	probationCleanTmp(app, plan)
	for _, f := range plan.Files {
		src, ok := probationFind(app, plan, f.Stored)
		if !ok {
			return fmt.Errorf("the saved copy of %s is missing", f.Name)
		}
		if f.Size > 0 {
			if n := probationSize(src); n != f.Size {
				return fmt.Errorf("the saved copy of %s is damaged", f.Name)
			}
		}
		if err := probationCopy(src, filepath.Join(app, f.Name+".rescue-tmp"), f.Mode); err != nil {
			return fmt.Errorf("copying %s failed (is the card full?): %w", f.Name, err)
		}
	}
	syncAll()
	if err := probationNote(filepath.Join(app, probationRestoring), plan, why, seen, rc, pid, logAt); err != nil {
		probationCleanTmp(app, plan)
		return fmt.Errorf("writing %s failed (is the card full?): %w", probationRestoring, err)
	}
	syncAll()
	if err := probationFinish(app, plan); err != nil {
		probationCleanTmp(app, plan)
		_ = os.Remove(filepath.Join(app, probationRestoring))
		return err
	}
	return nil
}

func probationFinish(app string, plan probationPlan) error {
	var failed []string
	for _, f := range plan.Files {
		tmp := filepath.Join(app, f.Name+".rescue-tmp")
		if !isFile(tmp) {
			continue
		}
		if err := os.Rename(tmp, filepath.Join(app, f.Name)); err != nil {
			failed = append(failed, f.Name)
		}
	}
	for _, name := range plan.Drop {
		_ = os.Remove(filepath.Join(app, filepath.FromSlash(name)))
	}
	_ = os.Chmod(filepath.Join(app, "JukaHub"), 0o755)
	syncAll()
	if len(failed) > 0 {
		return fmt.Errorf("putting the previous version back stopped halfway; not replaced: %s", strings.Join(failed, " "))
	}
	if err := os.Rename(filepath.Join(app, probationRestoring), filepath.Join(app, probationRescued)); err != nil {
		return fmt.Errorf("the restore note could not be renamed: %w", err)
	}
	return nil
}

// probationResume finishes a restore a power cut stopped between renames.
func probationResume(app, logPath string) {
	marker := filepath.Join(app, probationRestoring)
	if !isFile(marker) {
		return
	}
	plan, err := probationRead(filepath.Join(app, probationName))
	if err != nil {
		_ = os.Remove(marker)
		appendLine(logPath, "update check: removed a restore marker whose plan is gone")
		return
	}
	appendLine(logPath, "update check: a restore of the previous version was interrupted; finishing it")
	if err := probationFinish(app, plan); err != nil {
		appendLine(logPath, "update check: "+err.Error())
	}
	probationDrop(app)
	_ = os.Remove(filepath.Join(app, ".restart-now"))
	_ = os.Remove(filepath.Join(app, ".screen-handoff"))
	syncAll()
}

// probationVerdict reads how a start under the plan ended. undo is true when
// the start failed and the previous version must be put back.
func probationVerdict(app, logPath string, st *probationState, pid, status int, stopped bool) (why, seen string, undo bool) {
	stage, checkPID := probationCheck(filepath.Join(app, probationCheckName))
	if checkPID != pid {
		stage = ""
	}
	if data, err := os.ReadFile(filepath.Join(app, probationKillName)); err == nil {
		f := strings.Fields(string(data))
		if len(f) > 0 {
			why = f[0]
		}
	}
	_ = os.Remove(filepath.Join(app, probationKillName))
	if stage == "ready" {
		appendLine(logPath, fmt.Sprintf("update check: %s started fine; no longer watching it", st.plan.To))
		probationDrop(app)
		return "", "", false
	}
	if isFile(filepath.Join(app, ".restart-pending")) {
		return "", "", false
	}
	if !isFile(filepath.Join(app, probationName)) {
		_ = os.Remove(filepath.Join(app, probationTriesName))
		_ = os.Remove(filepath.Join(app, probationCheckName))
		return "", "", false
	}
	if stopped {
		return "", "", false
	}
	if stage == "frame" || stage == "noinput" {
		seen = "frame"
	} else {
		seen = "none"
	}
	if why == "" {
		switch {
		case stage == "noinput":
			why = "noinput"
		case status != 0:
			why = "crash"
		default:
			return "", "", false
		}
	}
	return why, seen, true
}
