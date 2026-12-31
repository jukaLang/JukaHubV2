//go:build !linux

package main

func ppssppMenuProbe() (running, fork bool) { return false, false }

func nativeMenuPPSSPPOpen(bool) {}

func stockMenuAvailable() bool { return false }

func nativeMenuStockOpen() {}
