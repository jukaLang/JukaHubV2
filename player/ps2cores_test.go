package main

import (
	"testing"
)

func TestPS2AllCoresSetting(t *testing.T) {
	if !ps2AllCores(nil) || !ps2AllCores(&Config{}) {
		t.Fatal("all cores should be the default")
	}
	c := &Config{Variables: Variables{Custom: map[string]interface{}{ps2AllCoresKey: false}}}
	if ps2AllCores(c) {
		t.Fatal("an explicit off did not win")
	}
	c.Variables.Custom[ps2AllCoresKey] = "off"
	if ps2AllCores(c) {
		t.Fatal("a stored string off did not win")
	}
	c.Variables.Custom[ps2AllCoresKey] = true
	if !ps2AllCores(c) {
		t.Fatal("an explicit on did not win")
	}
}

func TestXboxBoostPinDecision(t *testing.T) {
	all := &Config{Variables: Variables{Custom: map[string]interface{}{ps2AllCoresKey: true}}}
	pinned := &Config{Variables: Variables{Custom: map[string]interface{}{ps2AllCoresKey: false}}}
	if xboxBoostShouldPin(ps2SystemName, all) {
		t.Fatal("PS2 with all cores was still pinned")
	}
	if !xboxBoostShouldPin(ps2SystemName, pinned) {
		t.Fatal("PS2 with the switch off should be pinned")
	}
	for _, system := range []string{"Nintendo GameCube", "PlayStation Portable", ""} {
		if !xboxBoostShouldPin(system, all) {
			t.Fatalf("%q lost its fast-cluster pin", system)
		}
	}
}
