package preflight

import (
	"io"
	"io/fs"
	"os"
)

// BIOSGap is one console's missing firmware, as the app's firmware table
// reports it. Required is false when a built-in replacement boots most games.
type BIOSGap struct {
	System    string
	Files     []string // "name (or alt, alt)"
	Where     string   // the folder this device's RetroArch reads
	Required  bool
	Elsewhere []string // copies found in other folders
}

// Probe is everything the checks need from the device. The app implements it
// over its existing diagnostics; tests implement it over fixtures.
type Probe interface {
	// BIOSGaps lists the firmware the request's core lacks (nil when none).
	BIOSGaps(req Request) []BIOSGap
	// CoreLoadProblem is the loader check of the core file: "" when it loads,
	// else the diagnostics' own wording ("needs GLIBC_2.38; this firmware's
	// libc.so.6 has up to GLIBC_2.33").
	CoreLoadProblem(req Request) string
	// MissingLibs resolves the binary's DT_NEEDED against the device and
	// returns the sonames nothing provides.
	MissingLibs(req Request) []string
	// ReplacementCore names a build of the core that loads on this firmware.
	ReplacementCore(core string) (string, bool)
	// RuntimePackFor names the pack that provides a library.
	RuntimePackFor(lib string) (string, bool)
	// FindElsewhere looks for a file by base name outside its expected place.
	FindElsewhere(path string) (string, bool)
	FreeBytes(path string) (uint64, error)
	Writable(dir string) error
	FS() FS
}

// FS is the read side of the file system the file and dump checks use.
type FS interface {
	Stat(path string) (fs.FileInfo, error)
	Open(path string) (io.ReadCloser, error)
}

// OSFS is the real file system.
type OSFS struct{}

func (OSFS) Stat(p string) (fs.FileInfo, error)   { return os.Stat(p) }
func (OSFS) Open(p string) (io.ReadCloser, error) { return os.Open(p) }
