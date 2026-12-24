package main

import (
	"strings"
	"testing"
)

// TestSynthAILocalParseAndApply checks the built-in makers: every quick style
// makes a playable pattern, and a typed request changes tempo, key and scale.
func TestSynthAILocalParseAndApply(t *testing.T) {
	if _, ok := synthAIParseLocal("hello there"); ok {
		t.Fatal("a plain greeting should not parse as a music request")
	}
	spec, ok := synthAIParseLocal("make a beat")
	if !ok || synthAIStyleKey(spec.Style) != "lofi" {
		t.Fatalf("make a beat -> %+v ok=%v, want default lofi", spec, ok)
	}

	spec, ok = synthAIParseLocal("warm lofi beat at 78 bpm in D major")
	if !ok {
		t.Fatal("lofi request did not parse")
	}
	if spec.BPM == nil || *spec.BPM != 78 {
		t.Fatalf("BPM = %v, want 78", spec.BPM)
	}
	p := synthDefaultProject()
	summary := synthAIApplySpec(&p, spec)
	if p.BPM != 78 || p.Key != 2 || p.Scale != 1 {
		t.Fatalf("applied bpm=%d key=%d scale=%d, want 78/D/Major", p.BPM, p.Key, p.Scale)
	}
	if summary == "" || !strings.Contains(summary, "Lofi") || !strings.Contains(summary, "78 BPM") {
		t.Fatalf("summary = %q", summary)
	}
	if p.Patterns[0].empty() || p.Patterns[1].empty() {
		t.Fatal("the lofi song has an empty pattern")
	}
	if p.Chain != 2 || p.Current != 0 {
		t.Fatalf("chain=%d current=%d, want 2/0", p.Chain, p.Current)
	}
	if synthPresetName(&p, synthInstDrums) != "Lo-fi" {
		t.Fatalf("drum kit = %q, want Lo-fi", synthPresetName(&p, synthInstDrums))
	}
	// Every pattern step must be inside the song's step count.
	steps := synthClampInt(p.Steps, 4, synthMaxSteps)
	for pi := 0; pi < synthPatterns; pi++ {
		for lane := 0; lane < synthLanes; lane++ {
			for s := steps; s < synthMaxSteps; s++ {
				if p.Patterns[pi].Lanes[lane][s].On {
					t.Fatalf("pattern %d lane %d has a note past step %d", pi, lane, steps)
				}
			}
		}
	}

	for i, style := range synthAIQuick {
		spec, ok := synthAIParseLocal("make a " + style + " track")
		if !ok {
			t.Fatalf("style %q did not parse", style)
		}
		if got := synthAIStyleKey(spec.Style); got != synthAIStyleKeys[i] {
			t.Fatalf("style %q -> %q, want %q", style, got, synthAIStyleKeys[i])
		}
		p := synthDefaultProject()
		if s := synthAIApplySpec(&p, spec); !strings.Contains(s, "Made a") {
			t.Fatalf("style %q apply summary = %q", style, s)
		}
		if p.Patterns[0].empty() {
			t.Fatalf("style %q made an empty pattern", style)
		}
		if p.BPM < synthMinBPM || p.BPM > synthMaxBPM {
			t.Fatalf("style %q BPM %d out of range", style, p.BPM)
		}
		for pi := range p.Patterns {
			if p.Patterns[pi].Lanes[synthLaneBass][0].On || p.Patterns[pi].Lanes[synthLaneBass][8].On {
				// Some styles may or may not land on step 0; just ensure the
				// note fields are valid when they do.
				for s := 0; s < synthMaxSteps; s++ {
					for l := 0; l < synthLanes; l++ {
						st := p.Patterns[pi].Lanes[l][s]
						if !st.On {
							continue
						}
						if l < synthDrumLanes && st.Note != 0 {
							t.Fatalf("style %q drum note %d at lane %d", style, st.Note, l)
						}
						if st.Note < synthMinDegree || st.Note > synthMaxDegree {
							t.Fatalf("style %q note %d out of range", style, st.Note)
						}
					}
				}
			}
		}
	}
}

// TestSynthAIParseJSON covers model answers with prose, fences, a wrapped
// song and a reply that changes nothing.
func TestSynthAIParseJSON(t *testing.T) {
	raw := "Here you go:\n```json\n{\"reply\":\"Done\",\"style\":\"techno\",\"bpm\":132,\"key\":\"F#\",\"scale\":\"Phrygian\",\"patterns\":[{\"kick\":[0,4,8,12],\"snare\":[4,12],\"bass\":[[0,0],[2,4]],\"lead\":[{\"s\":0,\"n\":7}],\"chords\":[[0,0],[8,5]]}]}\n```"
	spec, ok := synthAIParseJSON(raw)
	if !ok {
		t.Fatal("fenced song JSON did not parse")
	}
	if spec.BPM == nil || *spec.BPM != 132 || spec.Key != "F#" || spec.Scale != "Phrygian" {
		t.Fatalf("parsed settings: %+v", spec)
	}
	if got := synthAIEnvelopeReply(raw); got != "Done" {
		t.Errorf("reply = %q, want Done", got)
	}
	p := synthDefaultProject()
	synthAIApplySpec(&p, spec)
	if p.BPM != 132 || p.Key != 6 || p.Scale != 3 {
		t.Fatalf("applied bpm=%d key=%d scale=%d, want 132/F#/Phrygian", p.BPM, p.Key, p.Scale)
	}
	if !p.Patterns[0].Lanes[synthLaneKick][0].On || !p.Patterns[0].Lanes[synthLaneKick][12].On {
		t.Fatal("kick steps from the model were not applied")
	}
	if st := p.Patterns[0].Lanes[synthLaneBass][2]; !st.On || st.Note != 4 {
		t.Fatalf("bass step 2 = %+v, want degree 4", st)
	}
	if st := p.Patterns[0].Lanes[synthLaneLead][0]; !st.On || st.Note != 7 {
		t.Fatalf("lead object note = %+v, want degree 7", st)
	}

	spec, ok = synthAIParseJSON(`{"reply":"Here","music":{"style":"ambient","bpm":70}}`)
	if !ok || synthAIStyleKey(spec.Style) != "ambient" || spec.BPM == nil || *spec.BPM != 70 || spec.Reply != "Here" {
		t.Fatalf("wrapped song parse = %+v ok=%v", spec, ok)
	}
	p = synthDefaultProject()
	synthAIApplySpec(&p, spec)
	if p.BPM != 70 {
		t.Fatalf("wrapped song bpm = %d, want 70", p.BPM)
	}
	if p.Patterns[0].empty() {
		t.Fatal("wrapped song did not take the ambient template patterns")
	}

	if _, ok := synthAIParseJSON(`{"reply":"Just talking"}`); ok {
		t.Fatal("a reply with no song must not apply")
	}
	if _, ok := synthAIParseJSON("not json at all"); ok {
		t.Fatal("plain text parsed as JSON")
	}
}

// TestSynthAIKeyScaleParsing checks names and spelling variants.
func TestSynthAIKeyScaleParsing(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"A", 9, true}, {"a minor", 9, true}, {"F#", 6, true}, {"Bb", 10, true}, {"C", 0, true}, {"H", 0, false},
	}
	for _, c := range cases {
		got, ok := synthAIKeyIndex(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("key %q -> %d ok=%v, want %d ok=%v", c.in, got, ok, c.want, c.ok)
		}
	}
	scales := map[string]int{"Minor": 0, "Major": 1, "Dorian": 2, "Phrygian": 3, "Mixolydian": 4, "Harmonic minor": 5, "Minor pentatonic": 6, "Major pentatonic": 7, "Blues": 8}
	for name, want := range scales {
		got, ok := synthAIScaleIndex(name)
		if !ok || got != want {
			t.Fatalf("scale %q -> %d ok=%v, want %d", name, got, ok, want)
		}
	}
}

// TestSynthAIPageDpad walks the JukaHub AI page's rows without starting a
// request: prompt, actions, styles and back out to the tabs and strip.
func TestSynthAIPageDpad(t *testing.T) {
	synthNavSave(t)
	config := synthNavConfig()
	synthUI.tab, synthUI.zone, synthUI.aiRow = synthTabAI, synthZoneContent, synthAIRowPrompt

	synthDo(synthInDown, config)
	if synthUI.aiRow != synthAIRowCreate {
		t.Fatalf("Down from the prompt reached row %d, want Create", synthUI.aiRow)
	}
	synthDo(synthInRight, config)
	if synthUI.aiRow != synthAIRowSurprise {
		t.Fatalf("Right from Create reached row %d, want Surprise", synthUI.aiRow)
	}
	synthDo(synthInDown, config)
	if synthUI.aiRow != synthAIRowStyles {
		t.Fatalf("Down from the actions reached row %d, want the first style", synthUI.aiRow)
	}
	seen := map[int]bool{}
	for i := 0; i < len(synthAIQuick); i++ {
		seen[synthUI.aiRow] = true
		synthDo(synthInRight, config)
	}
	if len(seen) != len(synthAIQuick) {
		t.Fatalf("walking the styles reached %d of %d", len(seen), len(synthAIQuick))
	}
	synthDo(synthInDown, config)
	if synthUI.zone != synthZoneStrip {
		t.Fatalf("Down from the styles went to zone %d, want the strip", synthUI.zone)
	}
	synthUI.zone, synthUI.aiRow = synthZoneContent, synthAIRowPrompt
	synthDo(synthInUp, config)
	if synthUI.zone != synthZoneTabs {
		t.Fatalf("Up from the prompt went to zone %d, want the tabs", synthUI.zone)
	}
}
