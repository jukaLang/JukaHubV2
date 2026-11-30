package main

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestSurroundParseLayout(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"2.0", "stereo"}, {"STEREO", "stereo"}, {"5.1", "5.1"},
		{"surround", "5.1"}, {" 7.1 ", "7.1"},
	} {
		got, err := surroundParseLayout(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("parse(%q) = %q, %v", tc.in, got, err)
		}
	}
	if _, err := surroundParseLayout("9.1"); err == nil {
		t.Fatal("an unknown layout was accepted")
	}
}

func TestSurroundDownmix(t *testing.T) {
	for _, layout := range []string{"stereo", "5.1", "7.1"} {
		matrix, err := surroundDownmix(layout, layout)
		if err != nil {
			t.Fatal(err)
		}
		for i, row := range matrix {
			for j, weight := range row {
				want := 0.0
				if i == j {
					want = 1
				}
				if weight != want {
					t.Fatalf("%s -> %s [%d][%d] = %v, want %v", layout, layout, i, j, weight, want)
				}
			}
		}
	}
	matrix, err := surroundDownmix("5.1", "stereo")
	if err != nil {
		t.Fatal(err)
	}
	if len(matrix) != 2 || len(matrix[0]) != 6 {
		t.Fatalf("matrix shape = %d x %d", len(matrix), len(matrix[0]))
	}
	out := surroundApply(matrix, []float64{1, 1, 1, 1, 1, 1})
	want := 1 + math.Sqrt2
	if math.Abs(out[0]-want) > 1e-9 || math.Abs(out[1]-want) > 1e-9 {
		t.Fatalf("downmix = %v, want %v", out, want)
	}
	// A short frame is silence in the missing channels, not a panic.
	if got := surroundApply(matrix, []float64{1}); math.Abs(got[0]-1) > 1e-9 || math.Abs(got[1]) > 1e-9 {
		t.Fatalf("short frame = %v", got)
	}

	matrix, err = surroundDownmix("7.1", "5.1")
	if err != nil {
		t.Fatal(err)
	}
	out = surroundApply(matrix, []float64{0, 0, 0, 0, 1, 1, 1, 1})
	if math.Abs(out[4]-(1+1/math.Sqrt2)) > 1e-9 || math.Abs(out[5]-(1+1/math.Sqrt2)) > 1e-9 {
		t.Fatalf("7.1 -> 5.1 sides = %v", out)
	}
	if _, err := surroundDownmix("stereo", "7.1"); err == nil {
		t.Fatal("an upmix was offered")
	}
}

func TestSurroundPlanAndCommand(t *testing.T) {
	plan := surroundPlan("7.1", "5.1")
	if !strings.Contains(plan, "7.1 -> 5.1") || !strings.Contains(plan, "Lrs") {
		t.Fatalf("plan = %s", plan)
	}
	if handled, code := handleSurroundCommand([]string{"--surround", "5.1", "stereo", "1,1,1,1,1,1"}); !handled || code != 0 {
		t.Fatalf("command = %v, %d", handled, code)
	}
	if handled, code := handleSurroundCommand([]string{"--surround", "5.1", "9.1"}); !handled || code != 1 {
		t.Fatalf("bad layout = %v, %d", handled, code)
	}
	if handled, code := handleSurroundCommand([]string{"--surround", "5.1", "stereo", "x"}); !handled || code != 1 {
		t.Fatalf("bad sample = %v, %d", handled, code)
	}
	names := []string{}
	for _, channel := range surroundLayouts["7.1"] {
		names = append(names, channel.Name)
	}
	if !reflect.DeepEqual(names, []string{"L", "R", "C", "LFE", "Ls", "Rs", "Lrs", "Rrs"}) {
		t.Fatalf("channels = %v", names)
	}
}
