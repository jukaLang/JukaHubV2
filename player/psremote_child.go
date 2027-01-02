package main

// psremote_child.go — PS Remote Play as a screen child of JukaHub.
//
// Remote Play used to hand the display to chiaki-stream by quitting JukaHub:
// the stream ran alone, so Screen Share, chat and JukaHub's in-game overlay
// were gone until it ended. Now chiaki-stream runs as one of JukaHub's
// screen-taking children (gamesuspend.go), exactly like a game: the parked
// main loop keeps Screen Share's framebuffer reader, chat notifications and
// the in-game indicator hook alive, and the in-game menu can pause the stream
// and open Chat. The hand-off script stays for Moonlight (psStartHandoffWith).

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// psStreamActive is true while chiaki-stream is JukaHub's live screen child.
// Any goroutine.
var psStreamActive atomic.Bool

var psStreamState struct {
	mu      sync.Mutex
	label   string
	session string
	cmd     *exec.Cmd
}

// psStreamRunning reports whether JukaHub's Remote Play child owns the screen.
func psStreamRunning() bool { return psStreamActive.Load() }

// psStreamTitleNow is the console label while a stream runs, "" otherwise.
func psStreamTitleNow() string {
	if !psStreamActive.Load() {
		return ""
	}
	psStreamState.mu.Lock()
	defer psStreamState.mu.Unlock()
	return psStreamState.label
}

func psStreamSet(label, session string, cmd *exec.Cmd) {
	psStreamState.mu.Lock()
	psStreamState.label, psStreamState.session, psStreamState.cmd = label, session, cmd
	psStreamState.mu.Unlock()
	psStreamActive.Store(true)
}

func psStreamClear() {
	psStreamActive.Store(false)
	psStreamState.mu.Lock()
	psStreamState.label, psStreamState.session, psStreamState.cmd = "", "", nil
	psStreamState.mu.Unlock()
}

// psStreamApplyEnv replaces or adds each NAME=value in overrides, keeping the
// child environment free of duplicates (the last value wins, as os/exec does).
func psStreamApplyEnv(env, overrides []string) []string {
	for _, kv := range overrides {
		key, _, ok := strings.Cut(kv, "=")
		if !ok || key == "" {
			continue
		}
		env = childEnvWithout(env, key)
		env = append(env, kv)
	}
	return env
}

// psStreamChildEnv is the environment chiaki-stream runs with: the firmware's
// screen-child environment, the helper's own library and HOME setup from the
// hand-off script (psHandoffEnv), and the Brick Pro runtime's OpenSSL preload.
// The audio, Screen Share and screenshot environment is added afterwards by
// screenChildGroupConfigure, and the in-game indicator hook by
// ingameHUDPrepareLaunch.
func psStreamChildEnv(engine psEngine) []string {
	env := screenChildEnv(os.Environ())
	env = psStreamApplyEnv(env, psHandoffEnv(engine.Root))
	if runtimeDir := psEngineRuntimeDir(engine); runtimeDir != "" {
		ld, _ := childEnvLookup(env, "LD_LIBRARY_PATH")
		ld = strings.TrimSuffix(ld, ":")
		if ld != "" {
			ld += ":"
		}
		env = psStreamApplyEnv(env, []string{"LD_LIBRARY_PATH=" + ld + runtimeDir})
		var preload []string
		for _, name := range []string{"libcrypto.so.1.1", "libssl.so.1.1"} {
			if path := filepath.Join(runtimeDir, name); regularFile(path) {
				preload = append(preload, path)
			}
		}
		if len(preload) > 0 {
			if existing, _ := childEnvLookup(env, "LD_PRELOAD"); strings.TrimSpace(existing) != "" {
				preload = append(preload, strings.TrimSpace(existing))
			}
			env = psStreamApplyEnv(env, []string{"LD_PRELOAD=" + strings.Join(preload, ":")})
		}
	}
	return env
}

// psStreamOpenLog opens psremote.log for appending, falling back to the tmpfs
// log the hand-off script also uses when the card's folder cannot be written.
func psStreamOpenLog() (*os.File, string, bool, error) {
	path := psLogPath()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		return f, path, false, nil
	}
	logWarn("psremote", "cannot write %s (%v); the stream logs to %s", path, err, psFallbackLogPath)
	f, fallbackErr := os.OpenFile(psFallbackLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if fallbackErr == nil {
		return f, psFallbackLogPath, true, nil
	}
	return nil, "", false, fmt.Errorf("cannot write %s (%v) or %s (%v)", path, err, psFallbackLogPath, fallbackErr)
}

// psStreamLaunch starts chiaki-stream as JukaHub's screen child for sessionPath.
// The status note is written first, before the log's banner, so a helper that
// crashes without writing its own report is judged by this stream's log lines.
func psStreamLaunch(engine psEngine, sessionPath string, c psConsole, opts psStreamOptions) error {
	if psStreamActive.Load() {
		return errors.New("Remote Play is already running")
	}
	logFile, _, fallback, err := psStreamOpenLog()
	if err != nil {
		return err
	}
	label := psSessionValue(c.label())
	psMarkStreamStarted(opts.StatusFile, c.Host)
	if fallback {
		if f, err := os.OpenFile(opts.StatusFile, os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			_, _ = fmt.Fprintf(f, "handoff_log=%s\n", psFallbackLogPath)
			_ = f.Close()
		}
	}
	if _, err := logFile.WriteString("\n=== JukaHub Remote Play " + time.Now().Format("Mon Jan 2 15:04:05 MST 2006") + " ===\n"); err != nil {
		logWarn("psremote", "could not write the stream log banner: %v", err)
	}
	cmd := hiddenCommand(engine.Stream, sessionPath)
	cmd.Dir = filepath.Dir(engine.Stream)
	cmd.Env = psStreamChildEnv(engine)
	screenChildGroupConfigure(cmd)
	ingameHUDPrepareLaunch(engine.Stream, "PlayStation", cmd)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	launchSplashBeforeChild(launchSplashForEmulator("Remote Play", c.label(), "PlayStation", ""))
	if err := screenChildStart(cmd); err != nil {
		_, _ = fmt.Fprintf(logFile, "=== %s could not start: %v ===\n", label, err)
		_ = logFile.Close()
		_ = os.Remove(sessionPath)
		_ = os.Remove(opts.StatusFile)
		ingameHUDEnd()
		return fmt.Errorf("start Remote Play: %w", err)
	}
	noteGameChildStarted(cmd)
	psStreamSet(label, sessionPath, cmd)
	logInfo("psremote", "started Remote Play for %s (pid %d)", label, cmd.Process.Pid)
	go psStreamReap(cmd, logFile, label, sessionPath)
	return nil
}

// psStreamReap waits for chiaki-stream, writes the log's closing line, hands
// the screen back and shows how the stream ended on the main loop.
func psStreamReap(cmd *exec.Cmd, logFile *os.File, label, sessionPath string) {
	reaped := false
	defer func() {
		if r := recover(); r != nil {
			logWarn("psremote", "Remote Play reaper failed: %v", r)
			if !reaped {
				screenChildReaped(cmd)
				psStreamClear()
				tbxPost(func() {
					ingameHUDEnd()
					frameMarkDirty()
				})
			}
		}
	}()
	waitErr := cmd.Wait()
	rc := 0
	if waitErr != nil {
		rc = -1
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			rc = exitErr.ExitCode()
		}
	}
	if logFile != nil {
		_, _ = fmt.Fprintf(logFile, "=== %s exited with code %d ===\n", label, rc)
		_ = logFile.Close()
	}
	_ = os.Remove(sessionPath)
	screenChildReaped(cmd)
	reaped = true
	psStreamClear()
	tbxPost(func() {
		ingameHUDEnd()
		psRemoteShowLastRun()
		frameMarkDirty()
	})
}

// psStreamNoteShotSaved confirms a screenshot over a running stream when the
// in-game indicator hook is drawing (a non-chat note is dropped when In-game
// indicators is off). Any goroutine.
func psStreamNoteShotSaved() {
	if psStreamRunning() {
		ingameHUDToast("Screenshot saved", ToastKindSuccess, false)
	}
}
