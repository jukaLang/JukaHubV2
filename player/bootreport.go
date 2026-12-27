package main

// bootreport.go — Settings → JukaHub OS → Save boot report: one text file with
// what a start-up speed-up has to be built from, so nobody needs a shell on the
// handheld to collect it. It changes nothing but that file.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	bootReportName = "boot-report.txt"
	// bootReportPartMax bounds each file in the report; a log keeps its end.
	bootReportPartMax = 48 << 10
)

// The firmware's launcher script, and the report a start leaves in /tmp.
var (
	bootReportRuntrimui = "/usr/trimui/bin/runtrimui.sh"
	bootReportStartup   = startupReportPath
)

var bootReportBusy atomic.Bool

// bootReportSave is the row's action. The work runs on its own goroutine: the
// profile script looks at every process, which takes a few seconds.
func bootReportSave(*Config) {
	if !bootReportBusy.CompareAndSwap(false, true) {
		return
	}
	appDir := jukaosAppDir()
	summary := startupBootSummary()
	setToast("Saving the boot report…")
	go func() {
		defer bootReportBusy.Store(false)
		path, err := bootReportWrite(appDir, summary, bootReportProfile(appDir))
		if err != nil {
			logWarn("startup", "boot report: %v", err)
			ShowToast("Could not save the boot report", ToastKindError)
			return
		}
		logInfo("startup", "boot report saved to %s", path)
		ShowToast("Boot report saved as boot-report.txt in JukaHub's folder", ToastKindSuccess)
	}()
}

// bootReportProfile runs stock_fastboot/boot-profile.sh (read-only) into a
// temporary file and returns what it wrote, or why it did not.
func bootReportProfile(appDir string) string {
	script := filepath.Join(appDir, "stock_fastboot", "boot-profile.sh")
	if _, err := os.Stat(script); err != nil {
		return "(boot-profile.sh is not installed)"
	}
	dir, err := os.MkdirTemp("", "jukahub-boot-report-")
	if err != nil {
		return "(no temporary folder: " + err.Error() + ")"
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "profile.txt")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := hiddenCommandContext(ctx, "/bin/sh", script, out)
	cmd.WaitDelay = 2 * time.Second
	runErr := cmd.Run()
	text := bootReportRead(out)
	if runErr != nil {
		text += "\n(boot-profile.sh stopped early: " + runErr.Error() + ")"
	}
	return text
}

// bootReportRead is the end of a file, or a line saying it could not be read.
func bootReportRead(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "(not found)"
	}
	if len(data) > bootReportPartMax {
		data = data[len(data)-bootReportPartMax:]
	}
	return strings.TrimRight(string(data), "\n")
}

// bootReportWrite puts the parts together, removes addresses, network names and
// credentials (the file is made to be sent to someone), and saves it.
func bootReportWrite(appDir, summary, profile string) (string, error) {
	var b strings.Builder
	part := func(title, body string) { fmt.Fprintf(&b, "===== %s =====\n%s\n\n", title, body) }
	part("device", fmt.Sprintf("%v, built %s", DetectDevice(), buildDate))
	part("last boot", setOr(summary, "(not measured)"))
	part("start-up phases", bootReportRead(bootReportStartup))
	part("autostart.log", bootReportRead(filepath.Join(appDir, trimuiAutostartLogFile)))
	part("runtrimui.sh", bootReportRead(bootReportRuntrimui))
	part("boot profile", profile)
	path := filepath.Join(appDir, bootReportName)
	return path, raWriteFileAtomic(path, []byte(bugrepScrubKeepPaths(b.String())), 0o644)
}
