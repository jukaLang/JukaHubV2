package main

import "testing"

func liquidMenuRow(t *testing.T, config *Config) startMenuEntry {
	t.Helper()
	for _, group := range startMenuGroups(config) {
		if group.name != "Device" {
			continue
		}
		for _, entry := range group.items {
			if entry.name == "Liquid background" {
				return entry
			}
		}
	}
	t.Fatal("Device menu has no Liquid background switch")
	return startMenuEntry{}
}

func TestLiquidMenuToggleRestoresLastActiveLevel(t *testing.T) {
	notifTestKeepState(t)
	clearToastAfterTest(t)
	config := &Config{}
	row := liquidMenuRow(t, config)
	if row.badge != "Off" || row.action == nil || liquidLevelOf(config) != liquidLevelOff {
		t.Fatalf("new setup should show liquid off: row=%+v level=%v", row, liquidLevelOf(config))
	}

	row.action(config)
	if liquidLevelOf(config) != liquidLevelMedium || liquidMenuRow(t, config).badge != "On" {
		t.Fatalf("first switch-on should pick Medium: %+v", config.Variables.Custom)
	}

	row.action(config)
	if liquidLevelOf(config) != liquidLevelOff || config.Variables.Custom[liquidResumeKey] != "medium" {
		t.Fatalf("disabling did not save Off and Medium: %+v", config.Variables.Custom)
	}

	liquidLevelRow().Choose(config, "lively")
	row.action(config)
	row.action(config)
	if liquidLevelOf(config) != liquidLevelLively || config.Variables.Custom[liquidResumeKey] != "lively" {
		t.Fatalf("re-enabling should restore Lively: %+v", config.Variables.Custom)
	}

	// From Water Lively, R2 walks fire, fish, hurricane and winter snow,
	// then Off, then starts on water again: Off → Water Slight → Water
	// Medium → Water Lively → Fire Slight → Fire Medium → Fire Lively → Fish
	// Slight → Fish Medium → Fish Lively → Hurricane Slight → Hurricane
	// Medium → Hurricane Lively → Winter Snow Slight → Winter Snow Medium →
	// Winter Snow Lively → Off.
	steps := []struct {
		style liquidStyle
		level liquidLevel
	}{
		{liquidStyleFire, liquidLevelSlight},
		{liquidStyleFire, liquidLevelMedium},
		{liquidStyleFire, liquidLevelLively},
		{liquidStyleFish, liquidLevelSlight},
		{liquidStyleFish, liquidLevelMedium},
		{liquidStyleFish, liquidLevelLively},
		{liquidStyleHurricane, liquidLevelSlight},
		{liquidStyleHurricane, liquidLevelMedium},
		{liquidStyleHurricane, liquidLevelLively},
		{liquidStyleWinter, liquidLevelSlight},
		{liquidStyleWinter, liquidLevelMedium},
		{liquidStyleWinter, liquidLevelLively},
		{liquidStyleWater, liquidLevelOff},
		{liquidStyleWater, liquidLevelSlight},
		{liquidStyleWater, liquidLevelMedium},
		{liquidStyleWater, liquidLevelLively},
	}
	for _, want := range steps {
		liquidCycle(config)
		if gotStyle, gotLevel := liquidStyleOf(config), liquidLevelOf(config); gotStyle != want.style || gotLevel != want.level {
			t.Fatalf("R2 cycle: got style=%v level=%v, want style=%v level=%v", gotStyle, gotLevel, want.style, want.level)
		}
		if want.level == liquidLevelOff && config.Variables.Custom[liquidResumeStyleKey] != "winter" {
			t.Fatalf("R2 after winter snow should switch off and remember Winter Snow: %+v", config.Variables.Custom)
		}
	}
	if parseLiquidStyle("fish") != liquidStyleFish {
		t.Fatal(`"fish" should read as Fish`)
	}
	if parseLiquidStyle("hurricane") != liquidStyleHurricane {
		t.Fatal(`"hurricane" should read as Hurricane`)
	}
	for _, v := range []string{"winter", "winter snow", "snow"} {
		if parseLiquidStyle(v) != liquidStyleWinter {
			t.Fatalf(`%q should read as Winter Snow`, v)
		}
	}

	// The Start menu switch restores the fire style it had when switched off.
	liquidSetMode(config, liquidStyleFire, liquidLevelLively)
	row.action(config)
	row.action(config)
	if liquidStyleOf(config) != liquidStyleFire || liquidLevelOf(config) != liquidLevelLively {
		t.Fatalf("switch should restore Fire Lively: %+v", config.Variables.Custom)
	}

	// A config saved before the rename keeps its water.
	if parseLiquidLevel("gentle") != liquidLevelMedium {
		t.Fatal(`"gentle" should read as Medium`)
	}
	// R2 is the effect's only where the screen's footer gives it no job.
	if liquidR2Taken([]FooterHint{{Button: "L1/R1", Label: "Tabs"}}) ||
		!liquidR2Taken([]FooterHint{{Button: "L2/R2 / - / +", Label: "Zoom"}}) {
		t.Fatal("liquidR2Taken misread a footer row")
	}
}
