package preflight

import "strings"

// LoadKind sorts a loader problem.
type LoadKind int

const (
	LoadOK LoadKind = iota
	LoadABI
	LoadMissingLib
	LoadArch
	LoadOther
)

// ClassifyLoadProblem sorts the diagnostics' loader message. It is coupled to
// the wording of elfcompat.go (elfVersionGap, "which this firmware does not
// have", elfArchProblem); preflight_test.go pins each phrase so a rewording
// there fails here instead of silently turning ABI errors into "other".
func ClassifyLoadProblem(p string) LoadKind {
	p = strings.TrimSpace(p)
	switch {
	case p == "":
		return LoadOK
	case strings.Contains(p, "build, and this device needs"):
		return LoadArch
	case strings.Contains(p, "GLIBC") || strings.Contains(p, "CXXABI") ||
		strings.Contains(p, "has up to") || strings.Contains(p, "does not provide"):
		return LoadABI
	case strings.Contains(p, "which this firmware does not have"):
		return LoadMissingLib
	}
	return LoadOther
}
