package main

// home_clock_face_test.go — the Home clock widget's analog face setting.

import "testing"

func TestHomeClockFaceSetting(t *testing.T) {
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{}
	if homeClockAnalog(cfg) {
		t.Fatal("the digital face is the default")
	}
	row := homeClockFaceRow()
	if row.Kind != setKindChoice || len(row.Options(cfg)) != 2 {
		t.Fatal("Home clock face should be a choice row with Digital and Analog")
	}
	row.Choose(cfg, homeClockFaceAnalog)
	if !homeClockAnalog(cfg) {
		t.Fatal("choosing Analog should turn the analog face on")
	}
	if row.Current(cfg) != 1 {
		t.Fatalf("Current = %d, want 1", row.Current(cfg))
	}
	row.Choose(cfg, homeClockFaceDigital)
	if homeClockAnalog(cfg) || row.Current(cfg) != 0 {
		t.Fatal("choosing Digital should return to the digital face")
	}
	if homeClockAnalog(nil) || homeClockAnalog(&Config{}) {
		t.Fatal("a config with no setting keeps the digital face")
	}
}
