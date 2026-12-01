package main

// haptics_export_test.go — the vibration motor's GPIO rule (2026-12).
//
// A pulse toggles whichever pin the detected layout names, so exporting a pin
// on a board that is not what JukaHub thinks it is drives whatever else the pin
// is wired to. GPIO 236 is the Smart Pro S's motor pin and is exported only on
// a board identified as one; this test pins that, and that the TG5040 pin's
// behaviour is untouched.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMotorGPIOExportNeedsAnIdentifiedBoard(t *testing.T) {
	cases := []struct {
		model DeviceModel
		pin   string
		want  bool
	}{
		{DeviceTrimuiSmartProS, trimuiMotorPin5050, true},
		{DeviceTrimuiSmartPro, trimuiMotorPin5050, false},
		{DeviceTrimuiBrick, trimuiMotorPin5050, false},
		{DeviceUnknown, trimuiMotorPin5050, false},
		// GPIO 227 is the TG5040 family's pin and the fallback layout: unchanged.
		{DeviceTrimuiSmartPro, trimuiMotorPin5040, true},
		{DeviceUnknown, trimuiMotorPin5040, true},
	}
	for _, c := range cases {
		if got := motorGPIOExportAllowed(c.model, c.pin); got != c.want {
			t.Errorf("motorGPIOExportAllowed(%s, %s) = %v, want %v", c.model, c.pin, got, c.want)
		}
	}
}

// The layout a Smart Pro S uses needs /sys/class/motor/level; when the driver's
// own enable switch is missing the old code exported GPIO 236 on any board with
// that node, which is the guess this test forbids.
func TestUnidentifiedBoardDoesNotExportGPIO236(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel)
	export := motorTestExport(t, root)

	old := motorDeviceFor
	motorDeviceFor = func() DeviceModel { return DeviceUnknown }
	defer func() { motorDeviceFor = old }()

	if m := detectSysfsMotor(root); m != nil {
		t.Fatalf("an unidentified board opened a motor through %q", m.gpio)
	}
	if data, _ := os.ReadFile(export); strings.TrimSpace(string(data)) != "" {
		t.Errorf("GPIO was exported on an unidentified board: %q", data)
	}
	if p := motorSeenNow(); p.Refused == "" {
		t.Error("the refusal was not recorded, so a report would not say why vibration is off")
	}
}

// The same nodes on a board identified as a Smart Pro S are driven, as before.
func TestIdentifiedSmartProSExportsGPIO236(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel)
	export := motorTestExport(t, root)

	old := motorDeviceFor
	motorDeviceFor = func() DeviceModel { return DeviceTrimuiSmartProS }
	defer func() { motorDeviceFor = old }()

	// The value node never appears here, so no motor is returned; what matters
	// is that the pin was exported on a board that really has it.
	_ = detectSysfsMotor(root)
	if data, _ := os.ReadFile(export); strings.TrimSpace(string(data)) != trimuiMotorPin5050 {
		t.Errorf("export = %q, want %q", data, trimuiMotorPin5050)
	}
	if p := motorSeenNow(); p.Refused == "" {
		t.Error("a pin with no value node was not reported")
	}
}

// The driver's own enable switch is used when it exists: no GPIO at all.
func TestMotorDriverSwitchIsPreferred(t *testing.T) {
	root := motorTestRoot(t, trimuiMotorLevel, "sys/class/motor/enable")

	old := motorDeviceFor
	motorDeviceFor = func() DeviceModel { return DeviceUnknown }
	defer func() { motorDeviceFor = old }()

	m := detectSysfsMotor(root)
	if m == nil {
		t.Fatal("a motor with its driver's own switch was not opened")
	}
	if !strings.HasSuffix(filepath.ToSlash(m.gpio), "/sys/class/motor/enable") {
		t.Errorf("gpio = %q, want the driver's enable switch", m.gpio)
	}
	p := motorSeenNow()
	if p.Switch == "" || p.Pin != "" {
		t.Errorf("probe = %+v, want the switch and no exported pin", p)
	}
}

// motorTestExport makes the GPIO export node a pulse would be told about, and
// returns its path.
func motorTestExport(t *testing.T, root string) string {
	t.Helper()
	export := filepath.Join(root, "sys/class/gpio/export")
	if err := os.MkdirAll(filepath.Dir(export), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(export, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return export
}

// motorTestRoot makes root with the given files (each holding "0") and the
// folders they need.
func motorTestRoot(t *testing.T, files ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
