package main

import "testing"

func TestRomRegionTag(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"Super Mario Bros (USA).nes", "USA"},
		{"Zelda (Europe).nes", "Europe"},
		{"Pokemon (Japan).gb", "Japan"},
		{"Tetris (World).gb", "World"},
		{"Sonic (USA, Europe).md", "USA"},
		{"Game (Asia).sfc", "Asia"},
		{"NoRegion.sfc", ""},
		{"Foo (En,Fr,De).sfc", ""},
		{"Bar (USA) (Rev 1).nes", "USA"},
	}
	for _, c := range cases {
		if got := romRegionTag(c.name); got != c.want {
			t.Errorf("romRegionTag(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}
