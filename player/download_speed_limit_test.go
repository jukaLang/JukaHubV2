package main

import (
	"testing"
)

func TestDownloadSpeedLimitMapping(t *testing.T) {
	cases := map[string]int{
		"off": 0,
		"1":  1024,
		"2":  2048,
		"5":  5120,
	}
	for in, want := range cases {
		if got := downloadSpeedLimitKBps(in); got != want {
			t.Errorf("downloadSpeedLimitKBps(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestDownloadSpeedLimitSettingDefault(t *testing.T) {
	c := &Config{}
	if got := downloadSpeedLimitSetting(c); got != "off" {
		t.Errorf("default = %q, want off", got)
	}
}