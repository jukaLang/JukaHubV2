package main

import "testing"

func TestAnaglyphEnabledParsesBoolAndString(t *testing.T) {
	if anaglyphEnabled(nil) || anaglyphEnabled(&Config{}) {
		t.Fatal("anaglyph defaults on")
	}
	for _, v := range []interface{}{true, "true", "1", "on"} {
		c := &Config{}
		c.Variables.Custom = map[string]interface{}{anaglyphKey: v}
		if !anaglyphEnabled(c) {
			t.Errorf("anaglyph3d=%v did not enable", v)
		}
	}
	for _, v := range []interface{}{false, "false", "0", "off", ""} {
		c := &Config{}
		c.Variables.Custom = map[string]interface{}{anaglyphKey: v}
		if anaglyphEnabled(c) {
			t.Errorf("anaglyph3d=%v enabled", v)
		}
	}
}

func TestMachinesAnaglyphDefaultsOff(t *testing.T) {
	if machinesAnaglyphEnabled(nil) || machinesAnaglyphEnabled(&Config{}) {
		t.Fatal("Machines anaglyph defaults on")
	}
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{machinesAnaglyphKey: true}
	if !machinesAnaglyphEnabled(c) {
		t.Fatal("machinesAnaglyph3d=true did not enable")
	}
}

func TestAnaglyphOffsetScalesAndStaysSmall(t *testing.T) {
	cases := []struct {
		w    int32
		want int32
	}{
		{0, 2}, {320, 2}, {800, 2}, {1024, 3}, {1280, 4}, {1920, 4},
	}
	for _, c := range cases {
		if got := anaglyphOffsetFor(c.w); got != c.want {
			t.Errorf("anaglyphOffsetFor(%d) = %d, want %d", c.w, got, c.want)
		}
	}
}

func TestAnaglyphSettingsRowsToggleAndSave(t *testing.T) {
	prevWrites := userConfigWritesEnabled
	userConfigWritesEnabled = false
	defer func() { userConfigWritesEnabled = prevWrites }()

	var whole, video *setRow
	for _, sec := range setSections() {
		for i := range sec.Rows {
			switch sec.Rows[i].ID {
			case "anaglyph3d":
				whole = &sec.Rows[i]
			case "videoAnaglyph3d":
				video = &sec.Rows[i]
			}
		}
	}
	if whole == nil || video == nil {
		t.Fatalf("Settings has no 3D rows: whole=%v video=%v", whole != nil, video != nil)
	}
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	if whole.Get(c) || video.Get(c) {
		t.Fatal("3D rows start on")
	}
	whole.Set(c, true)
	if !whole.Get(c) || !anaglyphEnabled(c) {
		t.Fatal("3D anaglyph row did not turn the whole-UI view on")
	}
	video.Set(c, true)
	if !video.Get(c) || !videoAnaglyphEnabledIn(c) {
		t.Fatal("3D video row did not turn video anaglyph on")
	}
	whole.Set(c, false)
	video.Set(c, false)
	if whole.Get(c) || video.Get(c) {
		t.Fatal("3D rows did not turn off")
	}
}

func TestAnaglyphDepthScalesOffset(t *testing.T) {
	off := func(depth string, w int32) int32 {
		c := &Config{}
		c.Variables.Custom = map[string]interface{}{anaglyphDepthKey: depth}
		return anaglyphOffsetForConfig(w, c)
	}
	cases := []struct {
		depth string
		w     int32
		want  int32
	}{
		{"", 1280, 4}, {"normal", 1280, 4}, {"slight", 1280, 2}, {"strong", 1280, 6},
		{"slight", 320, 1}, {"strong", 320, 3}, {"strong", 4000, 6},
		{"bogus", 1024, 3},
	}
	for _, c := range cases {
		if got := off(c.depth, c.w); got != c.want {
			t.Errorf("offset depth=%q width=%d = %d, want %d", c.depth, c.w, got, c.want)
		}
	}
	if got := anaglyphOffsetForConfig(1024, nil); got != 3 {
		t.Errorf("nil config offset = %d, want 3", got)
	}
	if got := anaglyphDepthCurrent(nil); got != 2 {
		t.Errorf("default depth index = %d, want 2 (Normal)", got)
	}
}

func TestAnaglyphDepthRowAndMachinesMenuToggle(t *testing.T) {
	prevWrites := userConfigWritesEnabled
	userConfigWritesEnabled = false
	defer func() { userConfigWritesEnabled = prevWrites }()

	var depth *setRow
	for _, sec := range setSections() {
		for i := range sec.Rows {
			if sec.Rows[i].ID == "anaglyphDepth3d" {
				depth = &sec.Rows[i]
			}
		}
	}
	if depth == nil {
		t.Fatal("Settings has no 3D depth row")
	}
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	if opts := depth.Options(c); len(opts) != 5 {
		t.Fatalf("3D depth options = %d, want 5", len(opts))
	}
	if depth.Current(c) != 2 {
		t.Fatalf("3D depth starts at %d, want 2 (Normal)", depth.Current(c))
	}
	depth.Choose(c, "strong")
	if depth.Current(c) != 4 || anaglyphOffsetForConfig(1280, c) != 6 {
		t.Fatalf("3D depth strong not applied: current=%d offset=%d", depth.Current(c), anaglyphOffsetForConfig(1280, c))
	}
	depth.Choose(c, "bogus")
	if depth.Current(c) != 2 {
		t.Fatalf("bad 3D depth value moved the row to %d, want Normal", depth.Current(c))
	}

	oldApp := appConfig
	defer func() { appConfig = oldApp }()
	mc := &Config{}
	mc.Variables.Custom = map[string]interface{}{}
	appConfig = mc
	machinesMenuDo(machinesMenuAnaglyph)
	if !machinesAnaglyphEnabled(mc) {
		t.Fatal("Machines 3D menu item did not turn its view on")
	}
	machinesMenuDo(machinesMenuAnaglyph)
	if machinesAnaglyphEnabled(mc) {
		t.Fatal("Machines 3D menu item did not turn its view off")
	}
}

func TestQuickSettingsAnaglyphTogglesResolve(t *testing.T) {
	oldQS := qs
	defer func() { qs = oldQS }()
	qsInit()
	for _, id := range []string{"anaglyph", "videoanaglyph"} {
		spec, ok := qsSpecFor(id)
		if !ok {
			t.Fatalf("Quick Settings has no %q tile", id)
		}
		if _, ok := qsResolve(spec); !ok {
			t.Fatalf("Quick Settings tile %q has no toggle behind it", id)
		}
	}
	if anaglyphIcon := iconResolve("glasses"); anaglyphIcon != "glasses" {
		t.Fatalf("glasses icon resolves to %q", anaglyphIcon)
	}
}
