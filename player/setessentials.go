package main

// setessentials.go — how the Settings rail is arranged.
//
// Every section shows every row it has. Each section used to open on a short
// list of "essential" rows with a "More settings (N)" row under them, and a
// "Show all settings" switch at the end of About to bring the full lists back;
// the owner asked for all of a section's settings on show instead, so both are
// gone. What is left here is the other arrangement the hub does, which is not
// about hiding anything: two small sections move into a neighbour before the
// rail is built, so the rail is shorter without losing a row.

// setFoldedSections are the small sections whose rows move into a neighbour
// before the rail is built: Date & time into General, Keyboard into Controls.
// The source id is not a page afterwards, so nothing resolves it; a caller
// that wants those rows names the section that holds them.
var setFoldedSections = map[string]string{
	"datetime": "general",
	"keyboard": "controls",
}

// setArrangeSections is the catalogue as the rail shows it: Date & time's rows
// at the end of General, Keyboard's at the end of Controls. A fold whose target
// is missing (or dynamic) leaves the section where it was.
func setArrangeSections(sections []setSection) []setSection {
	find := func(id string) int {
		for i := range sections {
			if sections[i].ID == id {
				return i
			}
		}
		return -1
	}
	drop := map[string]bool{}
	for from, to := range setFoldedSections {
		fi, ti := find(from), find(to)
		if fi < 0 || ti < 0 || sections[fi].Dynamic != nil || sections[ti].Dynamic != nil {
			continue
		}
		rows := make([]setRow, 0, len(sections[ti].Rows)+len(sections[fi].Rows))
		rows = append(rows, sections[ti].Rows...)
		rows = append(rows, sections[fi].Rows...)
		sections[ti].Rows = rows
		drop[from] = true
	}
	if drop["datetime"] {
		if i := find("general"); i >= 0 {
			sections[i].Subtitle = "You, language, the clock, your Groq key and the weather"
		}
	}
	if drop["keyboard"] {
		if i := find("controls"); i >= 0 {
			sections[i].Subtitle = "Buttons, sticks, profiles and the on-screen keyboard"
		}
	}
	out := sections[:0]
	for _, s := range sections {
		if !drop[s.ID] {
			out = append(out, s)
		}
	}
	return out
}

// setHubFocusFirstOf focuses the first of these rows the open section shows.
func setHubFocusFirstOf(ids ...string) bool {
	for _, id := range ids {
		if setHubFocusRow(id, "") {
			return true
		}
	}
	return false
}
