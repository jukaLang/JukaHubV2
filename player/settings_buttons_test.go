package main

// settings_buttons_test.go — every Settings row has the control its kind
// needs. A toggle without Get/Set, an action without Open, a text row with no
// field or a choice with nothing to pick draws a button that looks live but
// does nothing when pressed.

import "testing"

func TestSettingsRowsHaveCompleteControls(t *testing.T) {
	seen := map[string]bool{}
	for _, sec := range setBuildSections() {
		if sec.ID == "" || sec.Title == "" {
			t.Errorf("section id=%q has no id or title", sec.ID)
		}
		inSection := map[string]bool{}
		for _, row := range sec.Rows {
			where := sec.ID + "/" + row.ID
			if row.ID == "" {
				t.Errorf("section %q has a row with no id (%q)", sec.ID, row.Label)
			} else if inSection[row.ID] {
				t.Errorf("section %q has two rows with id %q", sec.ID, row.ID)
			}
			inSection[row.ID] = true
			if row.Label == "" {
				t.Errorf("%s has no label", where)
			}
			if row.ID != "" {
				if seen[where] {
					t.Errorf("row %s is built twice", where)
				}
				seen[where] = true
			}
			switch row.Kind {
			case setKindToggle:
				if row.Get == nil {
					t.Errorf("%s is a toggle with no Get", where)
				}
				if row.Set == nil {
					t.Errorf("%s is a toggle with no Set", where)
				}
			case setKindChoice:
				if row.Choose == nil && row.Pick == nil && row.Sheet == nil && row.Field == "" {
					t.Errorf("%s is a choice with nothing to change it", where)
				}
				if row.Sheet != nil && row.Choose == nil && row.Pick == nil && row.SheetToggle == nil && row.Field == "" {
					t.Errorf("%s opens a sheet whose pick changes nothing", where)
				}
				if row.Options == nil && row.Sheet == nil && row.Field == "" && row.Pick == nil {
					t.Errorf("%s is a choice with no options", where)
				}
				if row.Current == nil && row.Sheet == nil && row.Field == "" {
					t.Errorf("%s is a choice with no current-value reader", where)
				}
			case setKindAction:
				if row.Open == nil {
					t.Errorf("%s is an action with no Open", where)
				}
			case setKindText:
				if row.Field == "" {
					t.Errorf("%s is a text row with no Field", where)
				}
			case setKindInfo:
				// An info row may be a plain explanation with only Detail.
				if row.Value == nil && row.Detail == nil {
					t.Errorf("%s is an info row with no Value or Detail", where)
				}
			default:
				t.Errorf("%s has an unknown kind %d", where, row.Kind)
			}
		}
	}
}

// TestVideoSiteRowsOpenAListInsteadOfChangingOnAStep guards the bug the
// carousel form had: "Add a video site" and "Remove a video domain" had no
// sheet, so one A press picked the first hidden option — adding a site or
// deleting a typed domain without ever showing it.
func TestVideoSiteRowsOpenAListInsteadOfChangingOnAStep(t *testing.T) {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	findRow := func(id string) setRow {
		for _, sec := range setSections() {
			if sec.ID != "media" {
				continue
			}
			for _, row := range setSectionRows(c, sec) {
				if row.ID == id {
					return row
				}
			}
		}
		t.Fatalf("Media & playback has no %q row", id)
		return setRow{}
	}
	prevSheet := setHub.sheet
	prevDirty := setHub.dirty
	t.Cleanup(func() { setHub.sheet, setHub.dirty = prevSheet, prevDirty })

	add := findRow("videoSiteAdd")
	if add.Kind != setKindAction || add.Open == nil {
		t.Fatalf("Add a video site is not an action that opens a list: kind=%v open=%v", add.Kind, add.Open != nil)
	}
	add.Open(c)
	if !setHub.sheet.open || len(setHub.sheet.options) == 0 {
		t.Fatal("Add a video site did not open a sheet of sites")
	}
	// Opening the list changes nothing until one is picked.
	if len(videoCustomSites(c)) != 0 {
		t.Fatalf("opening the list added sites: %v", videoCustomSites(c))
	}
	first := setHub.sheet.options[0].Value
	setSheetPick(&setHub.sheet, 0)
	if got := videoCustomSites(c); len(got) != 1 || got[0] != first {
		t.Fatalf("picking %q stored %v", first, got)
	}

	remove := findRow("videoSiteRemove")
	if remove.Kind != setKindAction || remove.Open == nil {
		t.Fatalf("Remove a video domain is not an action that opens a list: kind=%v open=%v", remove.Kind, remove.Open != nil)
	}
	remove.Open(c)
	if !setHub.sheet.open || len(setHub.sheet.options) != 1 {
		t.Fatalf("Remove a video domain did not list the typed domain: %+v", setHub.sheet.options)
	}
	if got := videoCustomSites(c); len(got) != 1 {
		t.Fatalf("opening the remove list changed the sites: %v", got)
	}
	setSheetPick(&setHub.sheet, 0)
	if got := videoCustomSites(c); len(got) != 0 {
		t.Fatalf("picking the domain to remove left %v", got)
	}
}

// TestListOnlyChoiceRowsDoNotTakeSides: a row whose only control is a list
// opened with A must let Left leave the pane instead of swallowing the press.
func TestListOnlyChoiceRowsDoNotTakeSides(t *testing.T) {
	prev := setHub
	t.Cleanup(func() { setHub = prev })

	row := setRow{
		ID: "listOnly", Label: "List only", Kind: setKindChoice,
		Options: func(*Config) []setOption { return nil },
		Current: func(*Config) int { return -1 },
		Sheet: func(*Config) []setOption {
			return []setOption{{Value: "a", Label: "A"}}
		},
	}
	setHub.rows = []setRow{row}
	setHub.views = []setRowView{{visible: true, index: -1}}
	setHub.row = 0
	if setHubRowTakesSides() {
		t.Fatal("a list-only choice row took Left/Right although it has nothing to step")
	}

	stepper := setRow{
		ID: "stepper", Label: "Stepper", Kind: setKindChoice,
		Options: func(*Config) []setOption {
			return []setOption{{Value: "a", Label: "A"}, {Value: "b", Label: "B"}}
		},
		Current: func(*Config) int { return 0 },
		Choose:  func(*Config, string) {},
	}
	setHub.rows = []setRow{stepper}
	setHub.views = []setRowView{{visible: true, index: 0, options: stepper.Options(nil)}}
	if !setHubRowTakesSides() {
		t.Fatal("a stepper choice row stopped taking Left/Right")
	}
}
