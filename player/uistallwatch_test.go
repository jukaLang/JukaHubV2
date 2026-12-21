package main

import (
	"strings"
	"testing"
	"time"
)

func TestUIStallThresholdDefault(t *testing.T) {
	old := uiStallThresholdValue()
	defer uiStallSetThreshold(old)
	uiStallSetThreshold(0)
	if got := uiStallThresholdValue(); got != uiStallThresholdDefault {
		t.Fatalf("zero threshold: got %v, want %v", got, uiStallThresholdDefault)
	}
}

func TestUIStallThresholdClamp(t *testing.T) {
	old := uiStallThresholdValue()
	defer uiStallSetThreshold(old)
	uiStallSetThreshold(500 * time.Microsecond)
	if got := uiStallThresholdValue(); got < time.Millisecond {
		t.Fatalf("threshold below 1ms: got %v", got)
	}
}

func TestUIStallRecordBelowThreshold(t *testing.T) {
	old := uiStallThresholdValue()
	defer uiStallSetThreshold(old)
	uiStallSetThreshold(100 * time.Millisecond)
	mark := len(uiStallRecent(100))
	uiStallRecord("test", 50*time.Millisecond)
	if got := len(uiStallRecent(100)); got != mark {
		t.Fatalf("below-threshold stall recorded: %d -> %d", mark, got)
	}
}

func TestUIStallRecordAboveThreshold(t *testing.T) {
	old := uiStallThresholdValue()
	defer uiStallSetThreshold(old)
	uiStallSetThreshold(10 * time.Millisecond)
	before := len(uiStallRecent(100))
	uiStallRecord("test-label", 50*time.Millisecond)
	after := len(uiStallRecent(100))
	if after != before+1 {
		t.Fatalf("above-threshold stall not recorded: %d -> %d", before, after)
	}
	last := uiStallRecent(1)[0]
	if last.Label != "test-label" {
		t.Fatalf("label: got %q, want %q", last.Label, "test-label")
	}
	if last.StackHash == "" {
		t.Fatal("empty stack hash")
	}
}

func TestUIStallOverlayTrigger(t *testing.T) {
	uiStallDismissOverlay()
	old := uiStallThresholdValue()
	defer uiStallSetThreshold(old)
	uiStallSetThreshold(1 * time.Millisecond)
	uiStallRecord("overlay-test", 2*time.Second)
	if !uiStallOverlayVisible() {
		t.Fatal("overlay not triggered for 2s stall")
	}
	uiStallDismissOverlay()
	if uiStallOverlayVisible() {
		t.Fatal("overlay not dismissed")
	}
}

func TestUIStallRingLimit(t *testing.T) {
	old := uiStallThresholdValue()
	defer uiStallSetThreshold(old)
	uiStallSetThreshold(1 * time.Millisecond)
	// Fill beyond capacity.
	for i := 0; i < uiStallRingSize+5; i++ {
		uiStallRecord("ring", time.Millisecond)
	}
	if got := len(uiStallRecent(100)); got != uiStallRingSize {
		t.Fatalf("ring size: got %d, want %d", got, uiStallRingSize)
	}
}

func TestUIStallMeasure(t *testing.T) {
	old := uiStallThresholdValue()
	defer uiStallSetThreshold(old)
	uiStallSetThreshold(1 * time.Millisecond)
	before := len(uiStallRecent(100))
	uiStallMeasure("measure-test", func() {
		time.Sleep(10 * time.Millisecond)
	})
	after := len(uiStallRecent(100))
	if after != before+1 {
		t.Fatalf("measure did not record stall: %d -> %d", before, after)
	}
}

func TestUIStallDiagnostics(t *testing.T) {
	old := uiStallThresholdValue()
	defer uiStallSetThreshold(old)
	uiStallSetThreshold(1 * time.Millisecond)
	uiStallRecord("diag-test", 5*time.Millisecond)
	diag := uiStallDiagnostics()
	if !strings.Contains(diag, "diag-test") {
		t.Fatalf("diagnostics missing label: %s", diag)
	}
}
