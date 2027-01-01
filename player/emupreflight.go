package main

import (
	"os"
	"os/exec"
	"strings"
)

// emupreflight checks that a core or launcher is usable before running it.
// It verifies the file exists and is non-empty, and on Linux runs ldd to
// detect a missing GLIBCXX version.
func emulatorPreflight(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return os.ErrInvalid
	}
	if strings.HasSuffix(strings.ToLower(path), ".so") {
		out, err := exec.Command("ldd", path).CombinedOutput()
		text := string(out)
		if err != nil && !strings.Contains(text, "=>") {
			// ldd unavailable or failed to run; skip the GLIBCXX check.
			return nil
		}
		if strings.Contains(text, "not found") || strings.Contains(text, "GLIBCXX") && !strings.Contains(text, "GLIBCXX_") {
			return os.ErrInvalid
		}
		// Detect a required GLIBCXX version missing from the system.
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "libstdc++.so") && strings.Contains(line, "not found") {
				return os.ErrInvalid
			}
		}
	}
	return nil
}

// emulatorPreflightMessage returns a user-facing message for a failed check.
func emulatorPreflightMessage(err error) string {
	if err == nil {
		return ""
	}
	return "This core requires newer firmware"
}
