package main

import "testing"

func TestSleepAutoSaveWanted(t *testing.T) {
	cases := []struct {
		running, haveCfg, netEnabled, want bool
	}{
		{true, true, true, true},
		{false, true, true, false},
		{true, false, true, false},
		{true, true, false, false},
	}
	for _, c := range cases {
		if got := sleepAutoSaveWanted(c.running, c.haveCfg, c.netEnabled); got != c.want {
			t.Errorf("sleepAutoSaveWanted(%v,%v,%v) = %v, want %v",
				c.running, c.haveCfg, c.netEnabled, got, c.want)
		}
	}
}
