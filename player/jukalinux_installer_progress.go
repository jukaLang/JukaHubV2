package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// jlxRunInstallCommand runs cmd in the background and streams its output into
// the desktop notice, so flatpak and Wine installs report progress instead of
// only a start and a finish.
func jlxRunInstallCommand(name string, cmd *exec.Cmd) error {
	jlxNotice("Installing "+name+"...", false)
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		jlxNotice("Could not start the install: "+err.Error(), true)
		return err
	}
	last, lastErr := "", ""
	var mu sync.Mutex
	scan := func(r io.Reader, keep *string) {
		if r == nil {
			return
		}
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			mu.Lock()
			*keep = line
			mu.Unlock()
			jlxNotice(line, false)
			frameMarkDirty()
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); scan(stdout, &last) }()
	go func() { defer wg.Done(); scan(stderr, &lastErr) }()
	// Both pipes are read to the end before Wait, which closes them and would
	// otherwise drop whatever the command had not yet handed over.
	wg.Wait()
	err := cmd.Wait()
	mu.Lock()
	final := last
	if lastErr != "" {
		// A failure is explained on stderr; stdout is mostly progress.
		final = lastErr
	}
	mu.Unlock()
	if err != nil {
		msg := "Install failed: " + err.Error()
		if final != "" {
			msg += " (" + final + ")"
		}
		jlxNotice(msg, true)
		return err
	}
	// A finished install is a background job completing: it belongs in the
	// notification center, not only in a strip that vanishes in four seconds.
	jlxNotify(jlxName(), uiT("Finished"), name, "store", jlxUrgencySuccess)
	return nil
}

// resolveNotepadPlusPlusInstallerURL asks GitHub which release is latest and
// builds that release's installer URL, so the App Installer does not depend on
// one pinned version.
var resolveNotepadPlusPlusInstallerURL = func() string {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get("https://github.com/notepad-plus-plus/notepad-plus-plus/releases/latest")
	if err != nil {
		return "https://github.com/notepad-plus-plus/notepad-plus-plus/releases/download/v8.6.8/npp.8.6.8.Installer.x64.exe"
	}
	defer resp.Body.Close()
	final := resp.Request.URL.String()
	// Final URL looks like .../releases/tag/v8.6.8
	idx := strings.LastIndex(final, "/tag/v")
	if idx < 0 {
		return "https://github.com/notepad-plus-plus/notepad-plus-plus/releases/download/v8.6.8/npp.8.6.8.Installer.x64.exe"
	}
	version := strings.TrimPrefix(final[idx+len("/tag/"):], "v")
	if version == "" {
		return "https://github.com/notepad-plus-plus/notepad-plus-plus/releases/download/v8.6.8/npp.8.6.8.Installer.x64.exe"
	}
	return fmt.Sprintf("https://github.com/notepad-plus-plus/notepad-plus-plus/releases/download/v%s/npp.%s.Installer.x64.exe", version, version)
}
