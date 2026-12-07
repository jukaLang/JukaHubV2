package main

// soundpack.go — chime and UI-sound variants as data, not sample files. A
// score is a short list of notes; rendering it to 16-bit mono PCM is pure and
// deterministic, so a device with no sample pack still gets the same sounds.
// There is no audio device here: the WAV can be previewed or shipped as a
// package asset.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

const soundSampleRate = 22050

// soundNote is one tone: a frequency in Hz, a length in milliseconds and a
// level in 0..1. A frequency of zero is a rest.
type soundNote struct {
	Hz   float64
	Ms   int
	Gain float64
}

type soundScore struct {
	Name  string
	Notes []soundNote
}

// soundPackScores are the built-in variants. Each name also works with a
// "-soft" suffix, which halves every level for a quieter device.
var soundPackScores = map[string]soundScore{
	"chime": {
		Name: "Chime",
		Notes: []soundNote{
			{Hz: 880, Ms: 130, Gain: 0.5}, {Hz: 0, Ms: 30, Gain: 0},
			{Hz: 1174.66, Ms: 180, Gain: 0.5}, {Hz: 0, Ms: 40, Gain: 0},
			{Hz: 1567.98, Ms: 260, Gain: 0.45},
		},
	},
	"confirm": {
		Name:  "Confirm",
		Notes: []soundNote{{Hz: 660, Ms: 60, Gain: 0.35}, {Hz: 990, Ms: 90, Gain: 0.4}},
	},
	"cancel": {
		Name:  "Cancel",
		Notes: []soundNote{{Hz: 440, Ms: 70, Gain: 0.35}, {Hz: 330, Ms: 110, Gain: 0.35}},
	},
	"trophy": {
		Name: "Trophy",
		Notes: []soundNote{
			{Hz: 523.25, Ms: 90, Gain: 0.4}, {Hz: 659.25, Ms: 90, Gain: 0.4},
			{Hz: 783.99, Ms: 90, Gain: 0.4}, {Hz: 1046.5, Ms: 220, Gain: 0.45},
		},
	},
	"alarm": {
		Name: "Alarm",
		Notes: []soundNote{
			{Hz: 740, Ms: 160, Gain: 0.5}, {Hz: 0, Ms: 80, Gain: 0},
			{Hz: 740, Ms: 160, Gain: 0.5}, {Hz: 0, Ms: 80, Gain: 0},
			{Hz: 740, Ms: 240, Gain: 0.5},
		},
	},
	"blossom": {
		Name: "Blossom",
		Notes: []soundNote{
			{Hz: 523.25, Ms: 110, Gain: 0.4}, {Hz: 0, Ms: 30, Gain: 0},
			{Hz: 659.25, Ms: 110, Gain: 0.4}, {Hz: 0, Ms: 30, Gain: 0},
			{Hz: 783.99, Ms: 110, Gain: 0.4}, {Hz: 0, Ms: 40, Gain: 0},
			{Hz: 1046.5, Ms: 220, Gain: 0.45},
		},
	},
}

// soundPackScore resolves a built-in name, with an optional "-soft" suffix.
func soundPackScore(name string) (soundScore, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	soft := false
	if strings.HasSuffix(name, "-soft") {
		soft = true
		name = strings.TrimSuffix(name, "-soft")
	}
	score, ok := soundPackScores[name]
	if !ok {
		return soundScore{}, fmt.Errorf("unknown sound %q", name)
	}
	if soft {
		score.Name += " (soft)"
		// Copy the notes: a map value's slice would otherwise be changed in
		// place, making the loud preset quiet for the rest of the process.
		notes := make([]soundNote, len(score.Notes))
		copy(notes, score.Notes)
		for i := range notes {
			notes[i].Gain *= 0.5
		}
		score.Notes = notes
	}
	return score, nil
}

// renderSoundScore synthesises one score as a 16-bit mono WAV. A short
// attack and decay on every note keeps a score from clicking at its edges.
func renderSoundScore(score soundScore, sampleRate int) ([]byte, error) {
	if sampleRate <= 0 {
		sampleRate = soundSampleRate
	}
	frames := 0
	for _, note := range score.Notes {
		if note.Ms < 0 || note.Ms > 5000 || note.Gain < 0 || note.Gain > 1 || note.Hz < 0 || note.Hz > 20000 {
			return nil, errors.New("a note is outside the supported range")
		}
		frames += note.Ms * sampleRate / 1000
	}
	if frames == 0 || frames > sampleRate*30 {
		return nil, errors.New("a score must be between zero and 30 seconds")
	}
	data := make([]byte, frames*2)
	frame := 0
	for _, note := range score.Notes {
		count := note.Ms * sampleRate / 1000
		for i := 0; i < count; i++ {
			// 5 ms attack, 15 ms release, capped to half the note.
			envelope := 1.0
			attack := math.Min(float64(sampleRate)/200, float64(count)/2)
			release := math.Min(float64(sampleRate)*0.015, float64(count)/2)
			if attack > 0 && float64(i) < attack {
				envelope = float64(i) / attack
			}
			if release > 0 && float64(count-i-1) < release {
				envelope = math.Min(envelope, float64(count-i-1)/release)
			}
			sample := 0.0
			if note.Hz > 0 {
				sample = math.Sin(2*math.Pi*note.Hz*float64(i)/float64(sampleRate)) * note.Gain * envelope
			}
			if sample > 1 {
				sample = 1
			} else if sample < -1 {
				sample = -1
			}
			binary.LittleEndian.PutUint16(data[frame*2:], uint16(int16(sample*32767)))
			frame++
		}
	}

	header := make([]byte, 44)
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(36+len(data)))
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(header[22:24], 1) // mono
	binary.LittleEndian.PutUint32(header[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(header[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(header[32:34], 2)
	binary.LittleEndian.PutUint16(header[34:36], 16)
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(len(data)))
	return append(header, data...), nil
}

// soundPackNames lists the variants, for a settings sheet or a CLI hint.
func soundPackNames() []string {
	names := make([]string, 0, len(soundPackScores)*2)
	for name := range soundPackScores {
		names = append(names, name, name+"-soft")
	}
	sort.Strings(names)
	return names
}

// handleSoundPackCommand handles
// `JukaHub --sound-pack <name> <out.wav> [sample rate]`.
func handleSoundPackCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--sound-pack" {
		return false, 0
	}
	if len(args) < 2 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --sound-pack <name|list> [out.wav] [sample rate]")
		return true, 2
	}
	if args[1] == "list" {
		for _, name := range soundPackNames() {
			fmt.Println(name)
		}
		return true, 0
	}
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --sound-pack <name> <out.wav> [sample rate]")
		return true, 2
	}
	score, err := soundPackScore(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: sound pack:", err)
		return true, 1
	}
	rate := soundSampleRate
	if len(args) == 4 {
		rate, err = strconv.Atoi(args[3])
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: sound pack:", err)
			return true, 1
		}
	}
	wav, err := renderSoundScore(score, rate)
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: sound pack:", err)
		return true, 1
	}
	if err := AtomicWrite(args[2], wav, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: sound pack:", err)
		return true, 1
	}
	return true, 0
}
