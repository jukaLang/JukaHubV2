package main

// surround.go — the layout and downmix maths behind discrete 5.1/7.1 under
// spatial audio. Positions follow the ITU convention (degrees around the
// listener, 0 in front, positive to the right); the matrices are pure so an
// audio backend can use them without guessing and the CLI can print a plan
// for a setup without a speaker attached.

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

type surroundChannel struct {
	Name      string
	Azimuth   int // degrees, 0 = front, positive = right
	Elevation int
	LFE       bool
}

var surroundLayouts = map[string][]surroundChannel{
	"stereo": {
		{Name: "L", Azimuth: -30}, {Name: "R", Azimuth: 30},
	},
	"5.1": {
		{Name: "L", Azimuth: -30}, {Name: "R", Azimuth: 30},
		{Name: "C", Azimuth: 0}, {Name: "LFE", Azimuth: 0, LFE: true},
		{Name: "Ls", Azimuth: -110}, {Name: "Rs", Azimuth: 110},
	},
	"7.1": {
		{Name: "L", Azimuth: -30}, {Name: "R", Azimuth: 30},
		{Name: "C", Azimuth: 0}, {Name: "LFE", Azimuth: 0, LFE: true},
		{Name: "Ls", Azimuth: -110}, {Name: "Rs", Azimuth: 110},
		{Name: "Lrs", Azimuth: -150}, {Name: "Rrs", Azimuth: 150},
	},
}

// surroundParseLayout accepts the names people use for these layouts.
func surroundParseLayout(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "2.0", "stereo":
		return "stereo", nil
	case "5.1", "surround":
		return "5.1", nil
	case "7.1":
		return "7.1", nil
	}
	return "", fmt.Errorf("unknown speaker layout %q", value)
}

// surroundIndex maps a channel name to its column in the layout.
func surroundIndex(layout, name string) int {
	for i, channel := range surroundLayouts[layout] {
		if strings.EqualFold(channel.Name, name) {
			return i
		}
	}
	return -1
}

// surroundDownmix builds a matrix from the source layout's channels to the
// destination's. Upmixing is refused: inventing missing channels would put
// sound somewhere the recording never placed it.
func surroundDownmix(from, to string) ([][]float64, error) {
	src, ok := surroundLayouts[from]
	if !ok {
		return nil, fmt.Errorf("unknown source layout %q", from)
	}
	dst, ok := surroundLayouts[to]
	if !ok {
		return nil, fmt.Errorf("unknown destination layout %q", to)
	}
	if len(dst) > len(src) {
		return nil, fmt.Errorf("cannot upmix %s to %s", from, to)
	}
	const half = 1 / math.Sqrt2
	// Cross-channel terms are a downmix only. Mapping a layout to itself must
	// stay the identity, or every play-through would add the centre twice.
	downmix := len(src) > len(dst)
	matrix := make([][]float64, len(dst))
	for row, channel := range dst {
		weights := make([]float64, len(src))
		name := strings.ToLower(channel.Name)
		// A channel present in both layouts maps straight across.
		if i := surroundIndex(from, name); i >= 0 {
			weights[i] = 1
		}
		if !downmix {
			matrix[row] = weights
			continue
		}
		switch name {
		case "l":
			if i := surroundIndex(from, "c"); i >= 0 {
				weights[i] += half
			}
			if i := surroundIndex(from, "ls"); i >= 0 {
				weights[i] += half
			}
		case "r":
			if i := surroundIndex(from, "c"); i >= 0 {
				weights[i] += half
			}
			if i := surroundIndex(from, "rs"); i >= 0 {
				weights[i] += half
			}
		case "ls":
			for _, back := range []string{"lrs"} {
				if i := surroundIndex(from, back); i >= 0 {
					weights[i] += half
				}
			}
		case "rs":
			for _, back := range []string{"rrs"} {
				if i := surroundIndex(from, back); i >= 0 {
					weights[i] += half
				}
			}
		}
		matrix[row] = weights
	}
	return matrix, nil
}

// surroundApply multiplies one frame by a downmix matrix. Missing input
// samples count as silence, so a short frame cannot panic a backend.
func surroundApply(matrix [][]float64, input []float64) []float64 {
	out := make([]float64, len(matrix))
	for row, weights := range matrix {
		sum := 0.0
		for col, weight := range weights {
			if col < len(input) {
				sum += weight * input[col]
			}
		}
		out[row] = sum
	}
	return out
}

// surroundPlan prints the channel positions and a one-unit test of each
// output channel, which is enough to check a matrix without playing audio.
func surroundPlan(from, to string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s -> %s\n", from, to)
	b.WriteString("source:")
	for _, channel := range surroundLayouts[from] {
		fmt.Fprintf(&b, " %s", channel.Name)
	}
	b.WriteByte('\n')
	for i, channel := range surroundLayouts[to] {
		fmt.Fprintf(&b, "%d\t%s\t%d\t%d\n", i+1, channel.Name, channel.Azimuth, channel.Elevation)
	}
	matrix, err := surroundDownmix(from, to)
	if err != nil {
		return b.String() + err.Error() + "\n"
	}
	for i, row := range matrix {
		probe := make([]float64, len(row))
		for j := range probe {
			probe[j] = 0
		}
		probe[i%len(probe)] = 1
		out := surroundApply(matrix, probe)
		fmt.Fprintf(&b, "%s:", surroundLayouts[to][i].Name)
		for _, value := range out {
			fmt.Fprintf(&b, " %.4f", value)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// handleSurroundCommand handles `JukaHub --surround <from> <to> [samples]`.
func handleSurroundCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--surround" {
		return false, 0
	}
	if len(args) < 3 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --surround <stereo|5.1|7.1> <stereo|5.1|7.1> [l,r,c,...]")
		return true, 2
	}
	from, err := surroundParseLayout(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: surround:", err)
		return true, 1
	}
	to, err := surroundParseLayout(args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: surround:", err)
		return true, 1
	}
	if len(args) == 4 {
		matrix, err := surroundDownmix(from, to)
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: surround:", err)
			return true, 1
		}
		var samples []float64
		for _, field := range strings.Split(args[3], ",") {
			value, err := strconv.ParseFloat(strings.TrimSpace(field), 64)
			if err != nil {
				fmt.Fprintln(os.Stderr, "JukaHub: surround:", err)
				return true, 1
			}
			samples = append(samples, value)
		}
		for i, value := range surroundApply(matrix, samples) {
			fmt.Printf("%s\t%.4f\n", surroundLayouts[to][i].Name, value)
		}
		return true, 0
	}
	fmt.Print(surroundPlan(from, to))
	return true, 0
}
