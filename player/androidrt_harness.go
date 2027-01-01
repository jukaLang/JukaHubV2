package main

// androidrt_harness.go — `JukaHub --androidrt-test`: run an Android app through
// AndroidRT with nobody watching, capture the frames its window draws, and
// compare them with reference frames. This is the device test harness: it runs
// on the handheld (or any host where AndroidRT runs) before SDL starts, so a
// rendering change can be checked without a screen.
//
// usage:
//
//	JukaHub --androidrt-test <apk> [options]
//
//	--ref <dir>      reference frame folder (frame-NNNN.ppm, last.ppm):
//	                 compare the captured frames against it
//	--record         with --ref: save the captured frames as the references
//	                 (a known-good run) instead of comparing them
//	--out <dir>      where frames, log, diffs and report.txt go (default:
//	                 <temp>/jukahub-androidrt-test/<apk name>)
//	--seconds N      the Java activity's time bound (ANDROIDPAK_JAVA_SECONDS,
//	                 default 8)
//	--every-ms N     capture one frame every N ms (default 1000)
//	--max N          capture at most N frames (default 8)
//	--frames N       end a native run after N frames (ANDROIDRT_SMOKE_FRAMES)
//	--timeout N      whole-run bound in seconds (default: --seconds + 45, at
//	                 least 60)
//	--tol N          a pixel fails when a channel differs by more than N
//	                 (default 2)
//	--max-pct F      fail when more than F% of the pixels fail (default 1.0)
//	--max-delta N    fail when any channel differs by more than N (default:
//	                 no such test)
//	--env K=V        pass one more variable to the runtime (repeatable), e.g.
//	                 --env ANDROIDPAK_TAP_TEXT=Skip --env ANDROIDPAK_TAP_MS=2500
//	--keep-data      keep the app data folder from the previous run
//	--allow-exit     a non-zero runtime exit status does not fail the run
//
// The app runs from a fresh stage, with input off and its own data folder under
// --out, so two runs of the same APK behave the same. Frames come from the
// runner's own capture (ANDROIDPAK_DUMP_FRAMES, ANDROIDPAK_DUMP_LAST); the
// Java activity window is captured today, and a native game that presents
// through EGL does not write frames yet.
//
// Exit status: 0 every check passed, 1 a check failed, 2 bad usage.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type androidRTHarnessOptions struct {
	apk       string
	ref       string
	out       string
	record    bool
	keepData  bool
	allowExit bool
	seconds   int
	everyMs   int
	maxFrames int
	smoke     int
	timeout   int
	tol       int
	maxPct    float64
	maxDelta  int
	env       map[string]string
	showHelp  bool
}

const androidRTHarnessUsage = `usage: JukaHub --androidrt-test <apk> [--ref <dir>] [--record]
       [--out <dir>] [--seconds N] [--every-ms N] [--max N] [--frames N]
       [--timeout N] [--tol N] [--max-pct F] [--max-delta N]
       [--env K=V]... [--keep-data] [--allow-exit]`

func androidRTHarnessParse(args []string) (androidRTHarnessOptions, error) {
	o := androidRTHarnessOptions{
		seconds: 8, everyMs: 1000, maxFrames: 8,
		tol: 2, maxPct: 1.0, maxDelta: -1,
		env: map[string]string{},
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", arg)
			}
			i++
			return args[i], nil
		}
		intValue := func() (int, error) {
			s, err := value()
			if err != nil {
				return 0, err
			}
			n, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil {
				return 0, fmt.Errorf("%s wants a number, not %q", arg, s)
			}
			return n, nil
		}
		var err error
		switch arg {
		case "--help", "-h":
			o.showHelp = true
		case "--record":
			o.record = true
		case "--keep-data":
			o.keepData = true
		case "--allow-exit":
			o.allowExit = true
		case "--ref":
			o.ref, err = value()
		case "--out":
			o.out, err = value()
		case "--seconds":
			o.seconds, err = intValue()
		case "--every-ms":
			o.everyMs, err = intValue()
		case "--max":
			o.maxFrames, err = intValue()
		case "--frames":
			o.smoke, err = intValue()
		case "--timeout":
			o.timeout, err = intValue()
		case "--tol":
			o.tol, err = intValue()
		case "--max-delta":
			o.maxDelta, err = intValue()
		case "--max-pct":
			var s string
			s, err = value()
			if err == nil {
				o.maxPct, err = strconv.ParseFloat(strings.TrimSpace(s), 64)
				if err != nil {
					err = fmt.Errorf("--max-pct wants a number, not %q", s)
				}
			}
		case "--env":
			var s string
			if s, err = value(); err == nil {
				key, val, ok := strings.Cut(s, "=")
				if !ok || strings.TrimSpace(key) == "" {
					err = fmt.Errorf("--env wants KEY=VALUE, not %q", s)
				} else {
					o.env[strings.TrimSpace(key)] = val
				}
			}
		default:
			if strings.HasPrefix(arg, "-") {
				return o, fmt.Errorf("unknown option %s", arg)
			}
			if o.apk != "" {
				return o, fmt.Errorf("unexpected argument %q", arg)
			}
			o.apk = arg
		}
		if err != nil {
			return o, err
		}
	}
	if o.showHelp {
		return o, nil
	}
	if o.apk == "" {
		return o, errors.New("no APK given")
	}
	if o.tol < 0 || o.tol > 255 {
		return o, errors.New("--tol must be 0-255")
	}
	if o.maxDelta < -1 || o.maxDelta > 255 {
		return o, errors.New("--max-delta must be 0-255")
	}
	if o.maxPct < 0 || o.maxPct > 100 {
		return o, errors.New("--max-pct must be 0-100")
	}
	if o.seconds < 0 || o.everyMs < 0 || o.maxFrames < 0 || o.smoke < 0 || o.timeout < 0 {
		return o, errors.New("time, frame and count values cannot be negative")
	}
	if o.record && o.ref == "" {
		return o, errors.New("--record needs --ref <dir>")
	}
	return o, nil
}

// handleAndroidRTTestCommand is `JukaHub --androidrt-test`, run before SDL
// starts like the other command modes in main.go.
func handleAndroidRTTestCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--androidrt-test" {
		return false, 0
	}
	o, err := androidRTHarnessParse(args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "androidrt-test:", err)
		fmt.Fprintln(os.Stderr, androidRTHarnessUsage)
		return true, 2
	}
	if o.showHelp {
		fmt.Println(androidRTHarnessUsage)
		return true, 0
	}
	pass, err := androidRTHarnessRun(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "androidrt-test:", err)
		return true, 1
	}
	if pass {
		return true, 0
	}
	return true, 1
}

func androidRTHarnessRun(o androidRTHarnessOptions) (bool, error) {
	apk, err := filepath.Abs(o.apk)
	if err != nil {
		return false, err
	}
	if info, err := os.Stat(apk); err != nil || info.IsDir() {
		return false, fmt.Errorf("no APK at %s", apk)
	}
	outDir := o.out
	if outDir == "" {
		outDir = filepath.Join(os.TempDir(), "jukahub-androidrt-test",
			strings.TrimSuffix(filepath.Base(apk), filepath.Ext(apk)))
	}
	if outDir, err = filepath.Abs(outDir); err != nil {
		return false, err
	}
	framesDir := filepath.Join(outDir, "frames")
	diffDir := filepath.Join(outDir, "diffs")
	dataDir := filepath.Join(outDir, "data")
	lastPath := filepath.Join(outDir, "last.ppm")
	reportPath := filepath.Join(outDir, "report.txt")
	// A stale frame from an earlier run must never pass this one's check.
	for _, stale := range []string{framesDir, diffDir, lastPath, reportPath} {
		_ = os.RemoveAll(stale)
	}
	if !o.keepData {
		_ = os.RemoveAll(dataDir)
	}
	for _, dir := range []string{framesDir, dataDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return false, err
		}
	}

	var report strings.Builder
	say := func(format string, a ...interface{}) {
		line := fmt.Sprintf(format, a...)
		fmt.Println(line)
		report.WriteString(line + "\n")
	}
	flushReport := func() {
		_ = os.WriteFile(reportPath, []byte(report.String()), 0o644)
	}

	rt, err := resolveAndroidRuntime(exec.LookPath)
	if err != nil {
		return false, err
	}
	libs, err := inspectAndroidPak(apk, "")
	if err != nil {
		return false, err
	}
	tier := "native"
	if libs.Java {
		tier = "Java"
	}
	stageID := "androidrt-test"
	stageDir, _, gen, err := stageAndroidPakGen(stageID, apk, libs)
	if err != nil {
		return false, err
	}
	defer androidPakStageRelease(stageDir, gen)

	profile := GameProfile{ID: stageID, Runtime: gameRuntimeAndroidPak, JavaOnly: libs.Java}
	env := cloneGameProfileEnv(o.env)
	command, cmdArgs, err := buildAndroidPakCommand(profile, apk, stageDir, libs, env)
	if err != nil {
		return false, err
	}
	// The run's own settings win over the defaults buildAndroidPakCommand
	// wrote; a --env value of a knob that has a flag still wins over the
	// flag's default, so a caller can reach any runtime switch by name.
	setDefault := func(key, value string) {
		if _, ok := env[key]; !ok {
			env[key] = value
		}
	}
	env["ANDROIDPAK_DATA"] = dataDir
	env["ANDROIDPAK_DUMP_FRAMES"] = framesDir
	env["ANDROIDPAK_DUMP_EVERY_MS"] = strconv.Itoa(o.everyMs)
	env["ANDROIDPAK_DUMP_MAX"] = strconv.Itoa(o.maxFrames)
	env["ANDROIDPAK_DUMP_LAST"] = lastPath
	setDefault("ANDROIDPAK_INPUT", "off")
	setDefault("ANDROIDPAK_JAVA_WINDOW", "windowed")
	if o.seconds > 0 {
		setDefault("ANDROIDPAK_JAVA_SECONDS", strconv.Itoa(o.seconds))
	}
	if o.smoke > 0 {
		setDefault("ANDROIDRT_SMOKE_FRAMES", strconv.Itoa(o.smoke))
	}

	timeout := o.timeout
	if timeout == 0 {
		timeout = o.seconds + 45
		if timeout < 60 {
			timeout = 60
		}
	}
	logPath := filepath.Join(outDir, "run.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return false, err
	}
	cmd := hiddenCommand(command, cmdArgs...)
	cmd.Dir = filepath.Dir(apk)
	cmd.Env = mergeGameProfileEnv(childEnvWithTZ(os.Environ(), gameChildZone()), env)
	cmd.Stdout, cmd.Stderr = logFile, logFile

	say("androidrt-test: %s (%s tier) · runtime %s", filepath.Base(apk), tier, rt)
	started := time.Now()
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return false, fmt.Errorf("start the runtime: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timedOut := false
	var waitErr error
	select {
	case waitErr = <-done:
	case <-time.After(time.Duration(timeout) * time.Second):
		timedOut = true
		_ = cmd.Process.Kill()
		waitErr = <-done
	}
	logFile.Close()
	took := time.Since(started)

	exitOK := waitErr == nil
	if timedOut {
		say("androidrt-test: the run was stopped after %d s (its bound), log %s", timeout, logPath)
	} else if waitErr != nil {
		say("androidrt-test: the runtime exited with %v, log %s", waitErr, logPath)
	} else {
		say("androidrt-test: the runtime exited 0 in %.1f s, log %s", took.Seconds(), logPath)
	}

	pass := true
	if !exitOK && !o.allowExit {
		pass = false
	}

	// Frames the runner captured: frame-NNNN.ppm in frames/, and last.ppm.
	captured := map[string]string{} // frame name → path
	if entries, err := os.ReadDir(framesDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".ppm") {
				captured[e.Name()] = filepath.Join(framesDir, e.Name())
			}
		}
	}
	if info, err := os.Stat(lastPath); err == nil && info.Size() > 0 {
		captured["last.ppm"] = lastPath
	}
	if len(captured) == 0 {
		say("androidrt-test: the run captured no frames")
		pass = false
	} else {
		say("androidrt-test: captured %d frame(s) in %s", len(captured), framesDir)
	}

	refDir := ""
	if o.ref != "" {
		if refDir, err = filepath.Abs(o.ref); err != nil {
			return false, err
		}
	}
	switch {
	case o.record:
		if err := os.MkdirAll(refDir, 0o755); err != nil {
			return false, err
		}
		names := make([]string, 0, len(captured))
		for name := range captured {
			names = append(names, name)
		}
		sort.Strings(names)
		recorded := 0
		for _, name := range names {
			if err := androidRTHarnessCopy(captured[name], filepath.Join(refDir, name)); err != nil {
				say("androidrt-test: could not save reference %s: %v", name, err)
				pass = false
				continue
			}
			recorded++
		}
		say("androidrt-test: recorded %d reference frame(s) in %s", recorded, refDir)
		if recorded == 0 {
			pass = false
		}
	case refDir != "":
		refNames, err := androidRTHarnessPPMs(refDir)
		if err != nil {
			return false, err
		}
		if len(refNames) == 0 {
			say("androidrt-test: no reference frames (*.ppm) in %s", refDir)
			pass = false
		}
		for _, name := range refNames {
			gotPath, ok := captured[name]
			if !ok {
				say("framecmp: %s: FAIL — the run captured no such frame", name)
				pass = false
				continue
			}
			ref, err := androidRTHarnessReadPPM(filepath.Join(refDir, name))
			if err != nil {
				say("framecmp: %s: FAIL — %v", name, err)
				pass = false
				continue
			}
			got, err := androidRTHarnessReadPPM(gotPath)
			if err != nil {
				say("framecmp: %s: FAIL — %v", name, err)
				pass = false
				continue
			}
			if ref.w != got.w || ref.h != got.h {
				say("framecmp: %s: FAIL size %dx%d vs %dx%d (ref, got)", name, ref.w, ref.h, got.w, got.h)
				pass = false
				continue
			}
			cmp, diff := androidRTHarnessCompare(ref, got, o.tol, o.maxPct, o.maxDelta, true)
			verdict := "PASS"
			if !cmp.pass {
				verdict = "FAIL — over-tol pixels above the share"
				if cmp.maxDeltaBound {
					verdict = "FAIL — max delta over the bound"
				}
				pass = false
				if err := os.MkdirAll(diffDir, 0o755); err == nil {
					_ = os.WriteFile(filepath.Join(diffDir, name), diff, 0o644)
				}
			}
			say("framecmp: %s: max-delta %d, over-tol %d of %d px (%.3f%%) at tol %d — %s",
				name, cmp.maxDelta, cmp.over, cmp.total, cmp.pct, o.tol, verdict)
		}
	}

	if pass {
		say("androidrt-test: PASS")
	} else {
		say("androidrt-test: FAIL")
	}
	flushReport()
	return pass, nil
}

// androidRTHarnessPPMs lists a reference folder's frames, sorted by name.
func androidRTHarnessPPMs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read reference folder: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".ppm") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func androidRTHarnessCopy(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// ── PPM frames ──────────────────────────────────────────────────────────

// arhPPM is one binary or ASCII PPM frame, RGB, 3 bytes per pixel.
type arhPPM struct {
	w, h int
	px   []byte
}

// arhPPMToken reads one whitespace-separated header token, skipping comments
// that run from # to the end of the line.
func arhPPMToken(data []byte, pos *int) (string, bool) {
	for *pos < len(data) {
		c := data[*pos]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			*pos++
			continue
		}
		if c == '#' {
			for *pos < len(data) && data[*pos] != '\n' {
				*pos++
			}
			continue
		}
		break
	}
	start := *pos
	for *pos < len(data) {
		c := data[*pos]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '#' {
			break
		}
		*pos++
	}
	if start == *pos {
		return "", false
	}
	return string(data[start:*pos]), true
}

func androidRTHarnessReadPPM(path string) (arhPPM, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return arhPPM{}, err
	}
	bad := func(what string) (arhPPM, error) {
		return arhPPM{}, fmt.Errorf("%s: %s", filepath.Base(path), what)
	}
	pos := 0
	magic, ok := arhPPMToken(data, &pos)
	if !ok || (magic != "P6" && magic != "P3") {
		return bad("not a PPM (P6 or P3)")
	}
	wt, ok1 := arhPPMToken(data, &pos)
	ht, ok2 := arhPPMToken(data, &pos)
	mt, ok3 := arhPPMToken(data, &pos)
	if !ok1 || !ok2 || !ok3 {
		return bad("bad PPM header")
	}
	w, err1 := strconv.Atoi(wt)
	h, err2 := strconv.Atoi(ht)
	maxv, err3 := strconv.Atoi(mt)
	if err1 != nil || err2 != nil || err3 != nil || w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return bad("bad PPM size")
	}
	if maxv <= 0 || maxv > 255 {
		return bad("unsupported PPM maxval")
	}
	n := w * h * 3
	px := make([]byte, n)
	if magic == "P6" {
		// One whitespace byte separates the header from the samples; it must
		// be skipped, not trimmed, because a sample may itself be whitespace.
		if pos < len(data) {
			if data[pos] == '\r' && pos+1 < len(data) && data[pos+1] == '\n' {
				pos += 2
			} else if data[pos] == ' ' || data[pos] == '\t' || data[pos] == '\r' || data[pos] == '\n' {
				pos++
			}
		}
		if len(data)-pos < n {
			return bad("PPM pixel data ends early")
		}
		copy(px, data[pos:pos+n])
	} else {
		for i := 0; i < n; i++ {
			tok, ok := arhPPMToken(data, &pos)
			if !ok {
				return bad("PPM pixel data ends early")
			}
			v, err := strconv.Atoi(tok)
			if err != nil || v < 0 || v > maxv {
				return bad("bad PPM sample")
			}
			px[i] = byte(v)
		}
	}
	if maxv != 255 {
		for i := range px {
			px[i] = byte((int(px[i])*255 + maxv/2) / maxv)
		}
	}
	return arhPPM{w: w, h: h, px: px}, nil
}

// arhCompare is one frame comparison's numbers. maxDeltaBound is set when
// --max-delta was given and the largest channel difference passed it.
type arhCompare struct {
	maxDelta      int
	maxDeltaBound bool
	over, total   int64
	pct           float64
	pass          bool
}

// androidRTHarnessCompare walks both frames once, with framecmp.c's rules: a
// pixel fails when any channel differs by more than tol; the frame fails when
// more than maxPct percent of the pixels fail or a channel differs by more
// than maxDelta. diff is an amplified greyscale PPM of the differences.
func androidRTHarnessCompare(ref, got arhPPM, tol int, maxPct float64, maxDelta int, wantDiff bool) (arhCompare, []byte) {
	var c arhCompare
	n := len(ref.px) / 3
	var diff bytes.Buffer
	if wantDiff {
		fmt.Fprintf(&diff, "P6\n%d %d\n255\n", ref.w, ref.h)
	}
	out := make([]byte, 1)
	for i := 0; i < n; i++ {
		dm := 0
		for k := 0; k < 3; k++ {
			d := int(ref.px[i*3+k]) - int(got.px[i*3+k])
			if d < 0 {
				d = -d
			}
			if d > dm {
				dm = d
			}
		}
		c.total++
		if dm > c.maxDelta {
			c.maxDelta = dm
		}
		if dm > tol {
			c.over++
		}
		if wantDiff {
			v := byte(dm * 8)
			if dm >= 32 {
				v = 255
			}
			out[0] = v
			diff.Write(out)
			diff.Write(out)
			diff.Write(out)
		}
	}
	if c.total > 0 {
		c.pct = 100.0 * float64(c.over) / float64(c.total)
	}
	c.maxDeltaBound = maxDelta >= 0 && c.maxDelta > maxDelta
	c.pass = !(c.pct > maxPct || c.maxDeltaBound)
	if !wantDiff {
		return c, nil
	}
	return c, diff.Bytes()
}
