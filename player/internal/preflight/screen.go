package preflight

import "fmt"

// Screen is the single page the launch shows. It is toolkit-neutral: the SDL
// code draws Title, Lines and the button; tests read the same model.
type Screen struct {
	Title   string
	Lines   []string
	Primary *Action // nil when ready (launch) or unsupported (nothing to tap)
	Launch  bool    // true when the game may start
}

// Action is the one-tap fix button.
type Action struct {
	Label string
	Fix   Fix
}

func (v Verdict) Screen() Screen {
	var s Screen
	switch v.Status {
	case StatusReady:
		s.Title, s.Launch = "Ready", true
		for _, c := range v.Failed() { // warnings only
			s.Lines = append(s.Lines, c.Message)
		}
	case StatusFixable:
		s.Title = "Needs one fix"
	default:
		s.Title = "Cannot run here"
	}
	for _, c := range v.Failed() {
		if c.Severity != SevError {
			continue
		}
		s.Lines = append(s.Lines, c.Message)
		if c.Missing != "" && c.Where != "" {
			s.Lines = append(s.Lines, fmt.Sprintf("  File: %s   Folder: %s", c.Missing, c.Where))
		}
		if c.Fix != nil && s.Primary == nil {
			s.Primary = &Action{Label: fixLabel(*c.Fix), Fix: *c.Fix}
		}
	}
	if v.Status == StatusUnsupported {
		s.Primary = nil
	}
	return s
}

func fixLabel(f Fix) string {
	switch f.Kind {
	case FixDownloadCore:
		return "Download " + f.CoreID
	case FixInstallRuntimePack:
		return "Install " + f.PackID
	case FixOpenBIOSGuide:
		return "Show how to add the " + f.System + " BIOS"
	case FixRescanROM:
		return "Rescan games"
	}
	return string(f.Kind)
}
