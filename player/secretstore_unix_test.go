//go:build !windows

package main

import "testing"

func TestCardRootForExecutable(t *testing.T) {
	cases := []struct {
		dir  string
		want string
	}{
		{"/mnt/SDCARD/Apps/JukaHub", "/mnt/SDCARD"},
		{"/media/player/APPS/JukaHub", ""},
		{"/media/player/Apps/JukaHub", "/media/player"},
		{"/run/media/player/SDCARD/Apps/JukaHub", "/run/media/player/SDCARD"},
		{"/home/me/Apps/JukaHub", ""},
		{"/home/me/jukahub", ""},
	}
	for _, tc := range cases {
		if got := cardRootForExecutable(tc.dir); got != tc.want {
			t.Errorf("cardRootForExecutable(%q) = %q, want %q", tc.dir, got, tc.want)
		}
	}
}

func TestLinuxDeviceKeyDependsOnTheUnit(t *testing.T) {
	raw := make([]byte, secretStoreKeySize)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	key := linuxDeviceKey(raw)
	if len(key) != secretStoreKeySize {
		t.Fatalf("derived key is %d bytes", len(key))
	}
	other := append([]byte(nil), raw...)
	other[0] ^= 0xff
	if string(key) == string(linuxDeviceKey(other)) {
		t.Fatal("two different random key files produced the same AES key")
	}
}
