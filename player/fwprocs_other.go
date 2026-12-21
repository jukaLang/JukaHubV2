//go:build !linux

package main

// fwprocs_other.go — fwprocs.go off Linux: there are no firmware services to
// stop.

import "errors"

func fwProcsSupported() bool          { return false }
func fwProcsScan() []fwProcsProc      { return nil }
func fwProcsRunning(_, _ string) bool { return false }
func fwProcsEnd([]fwProcsProc)        {}
func fwProcsStart(*fwProcSaved) error {
	return errors.New("no firmware processes here")
}
