//go:build !windows

package main

// On other platforms a Windows toast has nothing to show. The payload builder
// and CLI still work so a toast can be prepared or tested anywhere.

func showWinToast(*Config, string, string, string) {}
