package main

// wine_loader_cause.go — why Wine's loader stopped before the program ran, in
// Wine's own words. A report (JH-FKVQKW) showed Wine Test closing after 11 s
// with status 53 and this line in its log:
//
//	wine: could not load kernel32.dll, status c0000135
//
// The Windows runtime install is incomplete or its files cannot run on this
// firmware. The card reads that line and names the DLL instead of saying only
// that the program closed.

import "strings"

// wineLoadLine is how Wine's loader reports a core file it could not load.
const wineLoadLine = "wine: could not load "

// wineLoaderError is a core file Wine failed to load, and Wine's own reason.
type wineLoaderError struct {
	dll    string // kernel32.dll, ntdll.so
	status string // status c0000135, or the loader's detail
}

// Error is the card's reason: Wine failed before the program started.
func (e *wineLoaderError) Error() string {
	msg := "Wine could not load " + e.dll
	if e.status != "" {
		msg += " (" + e.status + ")"
	}
	return msg + ": the Windows runtime is incomplete or its files cannot run on this firmware"
}

// issue is the same failure as the report's finding: its short title names the
// DLL, and its detail says how to try to repair the runtime.
func (e *wineLoaderError) issue() launchIssue {
	detail := "Wine started, but it could not load " + e.dll + ", a file of the Windows runtime"
	if e.status != "" {
		detail += " (" + e.status + ")"
	}
	detail += ". The runtime install is incomplete or damaged. Reinstall the Windows runtime in Windows Apps → Setup, then try again."
	return launchIssue{Level: 0, Title: "Wine could not load " + e.dll, Files: []string{e.dll}, Detail: detail}
}

// wineLoaderFailure reads the part of the session log at p written since offset
// and returns the first loader failure it holds. nil when there is none.
func wineLoaderFailure(p string, offset int64) *wineLoaderError {
	for _, line := range wineLogLinesSince(p, offset) {
		if e := wineLoaderFailureLine(line); e != nil {
			return e
		}
	}
	return nil
}

// wineLoaderFailureLine turns one line of Wine's output into the loader
// failure it reports. Both forms are recognized:
//
//	wine: could not load kernel32.dll, status c0000135
//	wine: could not load ntdll.so: cannot open shared object file
func wineLoaderFailureLine(line string) *wineLoaderError {
	i := strings.Index(line, wineLoadLine)
	if i < 0 {
		return nil
	}
	rest := strings.TrimSpace(line[i+len(wineLoadLine):])
	if rest == "" {
		return nil
	}
	dll, status := rest, ""
	if head, tail, ok := strings.Cut(rest, ", status "); ok {
		dll, status = strings.TrimSpace(head), strings.TrimSpace(tail)
	} else if head, tail, ok := strings.Cut(rest, ": "); ok {
		dll, status = strings.TrimSpace(head), strings.TrimSpace(tail)
	}
	if dll == "" || strings.ContainsAny(dll, " \t") {
		return nil
	}
	return &wineLoaderError{dll: dll, status: status}
}
