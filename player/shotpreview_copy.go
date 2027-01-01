package main

// shotpreview_copy.go — copying the saved screenshot to the clipboard
// (ROADMAP_LOG.md).
//
// The "Screenshot saved" card's Copy button puts the saved PNG on the system
// clipboard as a picture, so a screenshot can be shared without opening the
// image viewer or Paint. The copy runs off the main thread because starting
// the platform's clipboard helper takes a moment, and one toast says how it
// went.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// shotClipboardTimeout bounds the clipboard helper. Windows PowerShell takes
// about half a second to start; the rest is slack for a slow handheld.
const shotClipboardTimeout = 8 * time.Second

// shotCopyToClipboard copies the saved screenshot at path to the system
// clipboard as a picture. Main thread; the work and its toast happen on a
// goroutine so the card's click returns at once.
func shotCopyToClipboard(path string) {
	go func() {
		if err := shotCopyImageToClipboard(path); err != nil {
			ShowToast("Could not copy screenshot: "+err.Error(), ToastKindWarning)
			return
		}
		ShowToast("Screenshot copied to clipboard", ToastKindSuccess)
	}()
}

// shotCopyImageToClipboard puts the PNG at path on the system clipboard. It
// is split from the toast so the copy itself is one function per platform.
func shotCopyImageToClipboard(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("no screenshot to copy")
	}
	ctx, cancel := context.WithTimeout(context.Background(), shotClipboardTimeout)
	defer cancel()
	switch runtime.GOOS {
	case "windows":
		if _, err := os.Stat(path); err != nil {
			return err
		}
		return shotClipboardWindows(ctx, path)
	case "linux":
		png, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(png) == 0 {
			return fmt.Errorf("the screenshot file is empty")
		}
		return shotClipboardLinux(ctx, png)
	default:
		return fmt.Errorf("copying pictures is not supported on %s", runtime.GOOS)
	}
}

// shotClipboardPowerShell loads the saved PNG and hands it to the Windows
// clipboard as a picture. The path arrives in the environment so a file name
// with quotes or spaces cannot change the script.
const shotClipboardPowerShell = `$ErrorActionPreference = 'Stop'
try {
  Add-Type -AssemblyName System.Windows.Forms
  Add-Type -AssemblyName System.Drawing
  $img = [System.Drawing.Image]::FromFile($env:JUKAHUB_SHOT_PATH)
  try { [System.Windows.Forms.Clipboard]::SetImage($img) } finally { $img.Dispose() }
} catch {
  [Console]::Error.WriteLine($_.Exception.Message)
  exit 1
}`

// shotClipboardWindows runs Windows PowerShell with the clipboard script.
// -STA is what Clipboard.SetImage needs; the executable is Windows
// PowerShell itself, not whatever a PATH entry calls "powershell".
func shotClipboardWindows(ctx context.Context, path string) error {
	cmd := hiddenCommandContext(ctx, shotPowerShellPath(), "-NoProfile", "-NonInteractive", "-STA", "-Command", shotClipboardPowerShell)
	cmd.Env = append(os.Environ(), "JUKAHUB_SHOT_PATH="+path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("powershell: %w (%s)", err, firstLine(msg))
		}
		return fmt.Errorf("powershell: %w", err)
	}
	return nil
}

// shotPowerShellPath is Windows PowerShell itself, not whatever a PATH entry
// calls "powershell".
func shotPowerShellPath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	p := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(p); err != nil {
		return "powershell"
	}
	return p
}

// shotClipboardLinux hands the PNG to wl-copy (Wayland) or xclip (X11),
// whichever is installed. The handheld has neither guaranteed, so the error
// names both.
func shotClipboardLinux(ctx context.Context, png []byte) error {
	if p, err := exec.LookPath("wl-copy"); err == nil && p != "" {
		return shotPipeToClipboard(ctx, p, png, "--type", "image/png")
	}
	if p, err := exec.LookPath("xclip"); err == nil && p != "" {
		return shotPipeToClipboard(ctx, p, png, "-selection", "clipboard", "-t", "image/png", "-i")
	}
	return fmt.Errorf("install wl-copy or xclip to copy a picture")
}

// shotPipeToClipboard feeds png to a clipboard helper on stdin. Stdout and
// stderr stay nil (the null device): wl-copy and xclip fork a child that
// serves the selection and keeps inherited pipes open, which would make Wait
// block until the next copy replaces it.
func shotPipeToClipboard(ctx context.Context, exe string, png []byte, args ...string) error {
	cmd := hiddenCommandContext(ctx, exe, args...)
	cmd.Stdin = bytes.NewReader(png)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(exe), err)
	}
	return nil
}
