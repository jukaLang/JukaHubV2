package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var jukaosStockFastBootMu sync.Mutex

// jukaosStockFastBootSwitch installs or restores the verified stock Smart Pro
// and Smart Pro S hooks when JukaHub starts at login or that setting changes.
// Unsupported firmware simply uses the regular SD-card hook; the script checks
// exact stock file hashes.
func jukaosStockFastBootSwitch(on bool) error {
	jukaosStockFastBootMu.Lock()
	defer jukaosStockFastBootMu.Unlock()
	d := DetectDevice()
	if !autostartIsTrimui() || (d != DeviceTrimuiSmartPro && d != DeviceTrimuiSmartProS) || os.Geteuid() != 0 {
		return nil
	}
	appDir := jukaosAppDir()
	if on && !autoStartInstalled() {
		return nil // a settings change superseded a queued post-frame install
	}
	script := filepath.Join(appDir, "stock_fastboot", "stock-fastboot.sh")
	if _, err := os.Stat(script); os.IsNotExist(err) {
		return nil // installed app predates the optional fast boot package
	} else if err != nil {
		return err
	}
	mode := "restore"
	if on {
		mode = "install"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := hiddenCommandContext(ctx, "/bin/sh", script, mode).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
