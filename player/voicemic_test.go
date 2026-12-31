package main

import "testing"

// The microphone gain and ADC level are lifted to their maximum: the
// handheld's built-in microphone is quiet and the software gain after the
// ADC cannot recover what the ADC did not capture.
func TestMicMixerLiftsGainToMax(t *testing.T) {
	gain := micAmixerControl{name: "MIC1 gain volume", integer: true, count: 2, min: 0, max: 31,
		values: []string{"12", "12"}}
	value, restore, ok := micMixerChange(gain)
	if !ok || value != "31,31" || restore != "12,12" {
		t.Fatalf("gain: value=%q restore=%q ok=%v, want 31,31 / 12,12 / true", value, restore, ok)
	}
	gain.values = []string{"31", "31"}
	if _, _, ok := micMixerChange(gain); ok {
		t.Error("a gain already at maximum must not be set again")
	}
	adc := micAmixerControl{name: "ADC volume", integer: true, count: 1, min: 0, max: 255, values: []string{"180"}}
	if value, _, ok := micMixerChange(adc); !ok || value != "255" {
		t.Errorf("ADC volume: value=%q ok=%v, want 255 / true", value, ok)
	}
	playback := micAmixerControl{name: "Playback volume", integer: true, count: 1, min: 0, max: 100, values: []string{"60"}}
	if _, _, ok := micMixerChange(playback); ok {
		t.Error("a playback level must never be changed")
	}
	sw := micAmixerControl{name: "ADCL Input MIC1 Boost Switch", boolean: true, count: 1, values: []string{"off"}}
	if value, _, ok := micMixerChange(sw); !ok || value != "on" {
		t.Errorf("boost switch: value=%q ok=%v, want on / true", value, ok)
	}
}
