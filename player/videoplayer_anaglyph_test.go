package main

import "testing"

func TestVideo3DLayout(t *testing.T) {
	cases := []struct {
		w, h int32
		want string
	}{
		{3840, 1080, "sbs"},
		{1920, 540, "sbs"},
		{1920, 2160, "ou"},
		{1280, 1440, "ou"},
		{1920, 1080, ""},
		{1280, 720, ""},
		{720, 1280, ""},
	}
	for _, c := range cases {
		got := video3DLayout(c.w, c.h)
		if got != c.want {
			t.Errorf("video3DLayout(%d,%d) = %q, want %q", c.w, c.h, got, c.want)
		}
	}
}