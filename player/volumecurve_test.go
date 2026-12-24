package main

import "testing"

func TestVolumeCurveApply(t *testing.T) {
	if got := volumeCurveApply("linear", 50); got != 50 {
		t.Fatalf("linear: got %d, want 50", got)
	}
	if got := volumeCurveApply("linear", 0); got != 0 {
		t.Fatalf("linear 0: got %d", got)
	}
	if got := volumeCurveApply("linear", 100); got != 100 {
		t.Fatalf("linear 100: got %d", got)
	}
	// loudness boosts low levels
	if got := volumeCurveApply("loudness", 25); got <= 25 {
		t.Fatalf("loudness should boost 25, got %d", got)
	}
	if got := volumeCurveApply("loudness", 100); got != 100 {
		t.Fatalf("loudness 100: got %d", got)
	}
	// night compresses highs
	if got := volumeCurveApply("night", 75); got >= 75 {
		t.Fatalf("night should compress 75, got %d", got)
	}
	if got := volumeCurveApply("night", 0); got != 0 {
		t.Fatalf("night 0: got %d", got)
	}
	// unknown curve is identity
	if got := volumeCurveApply("nope", 42); got != 42 {
		t.Fatalf("unknown: got %d", got)
	}
}