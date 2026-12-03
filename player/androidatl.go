package main

// androidatl.go — the Android Translation Layer (ATL) as a second, optional
// way to launch an APK.
//
// AndroidRT (docs/ANDROID.md) runs native NDK code and a Java activity's
// startup, but it has no View layer and no hardware video decoder, so a
// Java/Kotlin app like SmartTube cannot draw anything. The other project that
// runs APKs on GNU/Linux is the Android Translation Layer
// (https://gitlab.com/android_translation_layer/android_translation_layer,
// GPL-3.0-or-later): a Wine-style translation layer that supplies an Android
// framework over GTK4 and a standalone ART for the app's Java, with bionic
// translation for its native libraries. It needs no binder device and no
// container, so it is the one route to a real Android window on a handheld that
// boots Linux — and it is early software whose app support is app by app.
//
// JukaHub ships none of it. It uses a copy the owner installed — JUKAHUB_ATL
// (a file or its folder), a folder on the card, or the binary on PATH — and
// starts it the way ATL's own README does:
//
//	android-translation-layer <apk> -l <activity, dots as slashes>
//
// The launch is explicit: the APK sheet and the pre-launch notice offer "Run
// with ATL" only when a copy is found, and nothing starts until it is pressed.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	atlBinaryName = "android-translation-layer"
	atlLogName    = "androidatl.log"
)

// atlUserDirs are the layouts an owner-installed ATL may use on the card, in
// the order they are tried.
var atlUserDirs = []string{
	"/mnt/SDCARD/Apps/AndroidTL",
	"/mnt/SDCARD/Apps/android-translation-layer",
	"/mnt/SDCARD/Apps/ATL",
	"/mnt/SDCARD/Apps/JukaHub/data/androidtl",
}

// atlSpawn runs one ATL command and returns its combined output. It is a seam:
// the tests record the calls instead of starting a real translation layer.
var atlSpawn = func(atl string, args []string, dir string) ([]byte, error) {
	cmd := hiddenCommand(atl, args...)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

// atlRunnable reports a file this device can start: a regular file, and on a
// Linux host one with an execute bit (a card that drops permission bits shows
// the same failure as AndroidRT's loader).
func atlRunnable(p string) bool {
	if !regularFile(p) {
		return false
	}
	if IsWindows() {
		return true
	}
	st, err := os.Stat(p)
	return err == nil && st.Mode()&0o111 != 0
}

// atlDisplayStack reports whether this Linux system offers a window system ATL
// can present through: Wayland or X11. A TrimUI handheld has neither — its
// PowerVR blob only has Imagination's NULL window system over fbdev (EGL via
// EGL_DEFAULT_DISPLAY, no GBM, no Wayland or X11 WSEGL) — so ATL can start
// there but has no window to draw into. Pure apart from the environment.
// atlDisplayStack is a variable so the tests can stand in for a Linux desktop
// with a window system; production reads the environment below.
var atlDisplayStack = atlDisplayStackFromEnv

func atlDisplayStackFromEnv() bool {
	if IsWindows() {
		// ATL is a GNU/Linux program; a Windows build of it is not a thing
		// JukaHub can start, so the host reports no stack.
		return false
	}
	return strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" || strings.TrimSpace(os.Getenv("DISPLAY")) != ""
}

// atlUsable is the offer's condition: an ATL binary this device can run and a
// window system for it to draw into.
func atlUsable() bool {
	return atlRuntimeFind() != "" && atlDisplayStack()
}

// atlNoDisplayNotice is what a sheet says when an ATL binary is installed but
// the device has no window system for it: the honest reason the offer is not
// there, and the route that does run Android on this hardware.
const atlNoDisplayNotice = " An Android Translation Layer binary is installed, but this device has no Wayland or X11 " +
	"display: its graphics stack is fbdev over PowerVR's NULL window system, so ATL would have no window to draw " +
	"into and is not offered. A full Android firmware (gammaOS Core on a Smart Pro, gammaOS Nano on a Brick) runs " +
	"Android apps and games on the card instead."

// atlRuntimeFind returns the ATL binary to use, or "" when there is none.
// JUKAHUB_ATL wins (a file, or a folder holding the binary), then the card
// layouts, then PATH.
func atlRuntimeFind() string {
	if v := strings.TrimSpace(os.Getenv("JUKAHUB_ATL")); v != "" {
		if st, err := os.Stat(v); err == nil && st.IsDir() {
			v = filepath.Join(v, atlBinaryName)
		}
		if atlRunnable(v) {
			return v
		}
		return ""
	}
	for _, dir := range atlUserDirs {
		if p := filepath.Join(dir, atlBinaryName); atlRunnable(p) {
			return p
		}
	}
	if p, err := exec.LookPath(atlBinaryName); err == nil && atlRunnable(p) {
		return p
	}
	return ""
}

// atlActivityArg turns a manifest activity class into the form ATL's -l flag
// takes ("org.happysanta.gd.GDActivity" → "org/happysanta/gd/GDActivity").
// Pure.
func atlActivityArg(launcher string) string {
	name := strings.TrimSpace(launcher)
	if name == "" {
		return ""
	}
	return strings.ReplaceAll(name, ".", "/")
}

// atlCommandLine builds the ATL invocation for one APK. An APK whose launcher
// class is not known is handed to ATL to pick for itself (its own default
// entry), rather than guessing a class.
// Pure.
func atlCommandLine(atl, apk, launcher string) (string, []string) {
	args := []string{apk}
	if activity := atlActivityArg(launcher); activity != "" {
		args = append(args, "-l", activity)
	}
	return atl, args
}

// atlLogPath is where an ATL run's output is kept, beside the game profile
// logs so one place holds every Android launch's log.
func atlLogPath() string {
	return filepath.Join(gameProfilesDir(), atlLogName)
}

// atlLaunchNotice is the sentence a sheet shows when ATL can start this APK.
const atlLaunchNotice = " Android Translation Layer is installed: Run with ATL starts this APK through it, as an " +
	"ordinary program with a real Android window. Its support is app by app, and its output goes to the launch log " +
	"(androidatl.log in JukaHub's data folder)."

// atlLaunch starts apk through atl in the background and says how it ended.
// The caller has already decided that a copy was found and that the owner
// asked for it.
func atlLaunch(config *Config, atl, apk, launcher, title string) {
	if atl == "" {
		atl = atlRuntimeFind()
	}
	if atl == "" || !regularFile(apk) {
		ShowToast("Android Translation Layer or the APK is gone — rescan in the APK Store", ToastKindError)
		return
	}
	logPath := atlLogPath()
	binary, args := atlCommandLine(atl, apk, launcher)
	// ATL is a window on its own: it runs in the background so the store stays
	// responsive, and its answer comes back as a toast.
	ShowToast("Starting "+title+" with Android Translation Layer…", ToastKindInfo)
	go func() {
		out, err := func() ([]byte, error) {
			_ = os.MkdirAll(filepath.Dir(logPath), 0o755)
			f, openErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if openErr != nil {
				return atlSpawn(binary, args, filepath.Dir(apk))
			}
			defer f.Close()
			data, runErr := atlSpawn(binary, args, filepath.Dir(apk))
			if len(data) > 0 {
				_, _ = f.Write(data)
			}
			return data, runErr
		}()
		if err == nil {
			ShowToast(title+" closed (Android Translation Layer)", ToastKindInfo)
			return
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			ShowToast(title+" stopped under Android Translation Layer: "+atlFirstLine(out, err), ToastKindError)
			return
		}
		ShowToast("Android Translation Layer could not start "+title+": "+err.Error(), ToastKindError)
	}()
}

// atlFirstLine is the first useful line of an ATL run's output, or the error.
func atlFirstLine(out []byte, err error) string {
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 160 {
				line = strings.TrimSpace(line[:160]) + "…"
			}
			return line
		}
	}
	return err.Error()
}
