package main

// setessentials.go — how the Settings rail and its pages are arranged.
//
// setBuildSections (setmodel.go) only makes the rows: each feature adds its
// own where it was written, which is how one page grew to ninety rows in the
// order they happened to be added. What the user sees is arranged here, from
// the plan in setplan.go:
//
//   - the rail's order, in clusters of related sections;
//   - each page's rows under short headings ("Weather", "Low battery"), in the
//     plan's order;
//   - rows moved to the page they belong on (the CPU and memory rows out of
//     Games & emulators into Performance, Date & time into General);
//   - rows that were a second copy of a setting, or said nothing, left out;
//   - rows that only work while a switch above them is on, shown only then.
//
// Every section still shows every row it has: there is no "More settings"
// fold. A row the plan does not name is never lost — it stays beside the row
// it followed where it was built, under that row's heading — so a feature
// added tomorrow shows up next to its neighbours until the plan places it.

import "strings"

// setPlanGroup is one heading of a page and the rows under it, in order. A
// row is named by its id; "games/cpuFrequency" takes the row from another
// section's build, and a trailing * ("net_*") takes every row whose id starts
// that way, in the order they were built.
type setPlanGroup struct {
	Title string
	Rows  []string
}

// setPlanSection is one entry of the rail.
type setPlanSection struct {
	ID string
	// Title, Subtitle and Glyph replace the built section's when set; a
	// section the plan makes itself (Performance) has only these.
	Title    string
	Subtitle string
	Glyph    string
	// Cluster groups neighbours on the rail (setSection.Cluster).
	Cluster int
	// Skip leaves the section off the rail (Performance on a PC, where none of
	// its rows apply); its groups then go to the end of the Else section's.
	Skip func() bool
	Else string
	// Groups are the page's headings. A section with none keeps its rows as
	// built, with no headings.
	Groups []setPlanGroup
}

// setRowAt is one built row: the index of its section and of the row in it.
type setRowAt struct{ sec, row int }

// setArrangeSections is the catalogue as the rail shows it (setSections).
func setArrangeSections(sections []setSection) []setSection {
	return setApplyPlan(sections, setPlan(), setRetiredRows, setRowsHiddenWhenOff)
}

// setPlanActive is the plan with the skipped sections taken out and their
// groups handed to the section they name.
func setPlanActive(plan []setPlanSection) []setPlanSection {
	out := make([]setPlanSection, 0, len(plan))
	moved := map[string][]setPlanGroup{}
	for _, p := range plan {
		if p.Skip != nil && p.Skip() {
			if p.Else != "" {
				moved[p.Else] = append(moved[p.Else], p.Groups...)
			}
			continue
		}
		out = append(out, p)
	}
	for i := range out {
		extra := moved[out[i].ID]
		if len(extra) == 0 {
			continue
		}
		groups := make([]setPlanGroup, 0, len(out[i].Groups)+len(extra))
		groups = append(groups, out[i].Groups...)
		out[i].Groups = append(groups, extra...)
	}
	return out
}

// setPlanFind resolves one row reference of the section target. A reference
// to another section's row also finds the row in target itself, so arranging
// an arranged catalogue changes nothing.
func setPlanFind(sections []setSection, index map[string]int, at map[string]setRowAt, target, ref string) []setRowAt {
	from, id := target, ref
	if i := strings.IndexByte(ref, '/'); i >= 0 {
		from, id = ref[:i], ref[i+1:]
	}
	if !strings.HasSuffix(id, "*") {
		if a, ok := at[from+"/"+id]; ok {
			return []setRowAt{a}
		}
		if a, ok := at[target+"/"+id]; ok && from != target {
			return []setRowAt{a}
		}
		return nil
	}
	prefix := strings.TrimSuffix(id, "*")
	var out []setRowAt
	for _, secID := range [2]string{from, target} {
		si, ok := index[secID]
		if !ok || sections[si].Dynamic != nil {
			continue
		}
		for ri, r := range sections[si].Rows {
			if strings.HasPrefix(r.ID, prefix) {
				out = append(out, setRowAt{si, ri})
			}
		}
		if len(out) > 0 || from == target {
			break
		}
	}
	return out
}

// setApplyPlan arranges the built sections by plan. retired names the rows
// left out and hidden the ones shown only while they can be used, both as
// "section/row" with the section the row ends up in (hidden) or was built in
// (retired).
func setApplyPlan(sections []setSection, plan []setPlanSection, retired, hidden map[string]bool) []setSection {
	plan = setPlanActive(plan)
	index := make(map[string]int, len(sections))
	at := map[string]setRowAt{}
	for si := range sections {
		index[sections[si].ID] = si
		if sections[si].Dynamic != nil {
			continue
		}
		for ri, r := range sections[si].Rows {
			key := sections[si].ID + "/" + r.ID
			if _, dup := at[key]; !dup {
				at[key] = setRowAt{si, ri}
			}
		}
	}
	gone := func(a setRowAt) bool {
		return retired[sections[a.sec].ID+"/"+sections[a.sec].Rows[a.row].ID]
	}

	// The rows the plan names, per section and group, each taken once.
	named := map[setRowAt]bool{}
	placed := make([][][]setRowAt, len(plan))
	for pi, p := range plan {
		placed[pi] = make([][]setRowAt, len(p.Groups))
		for gi, g := range p.Groups {
			for _, ref := range g.Rows {
				for _, a := range setPlanFind(sections, index, at, p.ID, ref) {
					if named[a] || gone(a) {
						continue
					}
					named[a] = true
					placed[pi][gi] = append(placed[pi][gi], a)
				}
			}
		}
	}

	// A row the plan does not name follows the named row it was built after;
	// rows built before any named one lead their own section.
	followers := map[setRowAt][]setRowAt{}
	lead := map[int][]setRowAt{}
	for si := range sections {
		if sections[si].Dynamic != nil {
			continue
		}
		var last setRowAt
		has := false
		for ri := range sections[si].Rows {
			a := setRowAt{si, ri}
			switch {
			case gone(a):
			case named[a]:
				last, has = a, true
			case has:
				followers[last] = append(followers[last], a)
			default:
				lead[si] = append(lead[si], a)
			}
		}
	}

	out := make([]setSection, 0, len(plan)+len(sections))
	used := map[int]bool{}
	for pi, p := range plan {
		si, built := index[p.ID]
		sec := setSection{ID: p.ID}
		if built {
			sec = sections[si]
			used[si] = true
		}
		if p.Title != "" {
			sec.Title = p.Title
		}
		if p.Subtitle != "" {
			sec.Subtitle = p.Subtitle
		}
		if p.Glyph != "" {
			sec.Glyph = p.Glyph
		}
		sec.Cluster = p.Cluster
		if sec.Dynamic == nil {
			rows := make([]setRow, 0, len(sec.Rows))
			add := func(a setRowAt, group string) {
				r := sections[a.sec].Rows[a.row]
				r.Group = group
				rows = append(rows, r)
			}
			first := ""
			if len(p.Groups) > 0 {
				first = p.Groups[0].Title
			}
			if built {
				for _, a := range lead[si] {
					add(a, first)
				}
			}
			for gi, g := range p.Groups {
				for _, a := range placed[pi][gi] {
					add(a, g.Title)
					for _, f := range followers[a] {
						add(f, g.Title)
					}
				}
			}
			if len(rows) == 0 {
				// Every row went to another page (Date & time, Keyboard).
				continue
			}
			sec.Rows = rows
		}
		out = append(out, sec)
	}
	// A built section the plan does not list keeps its place after the planned
	// ones, with whatever rows no other page took.
	for si := range sections {
		if used[si] {
			continue
		}
		sec := sections[si]
		if sec.Dynamic == nil {
			rows := make([]setRow, 0, len(lead[si]))
			for _, a := range lead[si] {
				rows = append(rows, sections[a.sec].Rows[a.row])
			}
			if len(rows) == 0 {
				continue
			}
			sec.Rows = rows
		}
		if len(out) > 0 {
			sec.Cluster = out[len(out)-1].Cluster
		}
		out = append(out, sec)
	}

	// A row that only works while a switch above it is on is shown only then
	// (setRowShown): five greyed rows saying "Turn Interface sounds on to use
	// it" told the user nothing the switch itself does not.
	for si := range out {
		if out[si].Dynamic != nil {
			continue
		}
		for ri := range out[si].Rows {
			if hidden[out[si].ID+"/"+out[si].Rows[ri].ID] {
				out[si].Rows[ri].WhenUsable = true
			}
		}
	}
	return out
}

// setRowShown reports whether the hub lists a row: it applies on this device,
// and it is not one of the rows waiting for the switch above them
// (setRow.WhenUsable). The page and Settings' search both ask here, so a
// result is always a row the page shows.
func setRowShown(c *Config, row setRow) bool {
	if row.Visible != nil && !row.Visible(c) {
		return false
	}
	return !(row.WhenUsable && row.Disabled != nil && row.Disabled(c))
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
