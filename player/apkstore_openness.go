package main

// apkstore_openness.go — the open record of what Android apps were actually
// tested in JukaHub, and what happened.
//
// The store's verdicts already say what AndroidRT should be able to try. This
// file adds the other half of the promise: a dated, public list of every test
// that was really run, with its result and the limits of that test. "Started
// on a test host" does not mean the app was seen on a screen; "listed" means
// it was never tested at all. The data lives in apkstore_support.json (also
// published as apk-support.json), is embedded in the app, and is shown from
// the Runtime tab and on each matching Store title.

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

//go:embed apkstore_support.json
var apkStoreSupportJSON []byte

const (
	apkSupportSchemaVersion = 1
	apkSupportMaxBytes      = 256 << 10
	apkSupportMaxEntries    = 200
)

// Test levels. The order is strongest evidence first.
const (
	apkSupportPlayed  = "played"  // used on a handheld (Smart Pro)
	apkSupportStarted = "started" // launched under AndroidRT on a PC test host
	apkSupportChecked = "checked" // APK or test harness inspected, not launched as an app
	apkSupportListed  = "listed"  // shown in the Store, never tested
	apkSupportBlocked = "blocked" // a known missing feature or requirement
)

var apkSupportOrder = []string{
	apkSupportPlayed, apkSupportStarted, apkSupportChecked, apkSupportListed, apkSupportBlocked,
}

// apkSupportEntry is one tested (or listed) app or category.
type apkSupportEntry struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Package  string `json:"package,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Status   string `json:"status"`
	Result   string `json:"result"`
	TestedOn string `json:"testedOn,omitempty"`
	Limits   string `json:"limits,omitempty"`
	Route    string `json:"route,omitempty"`
}

// apkSupportData is the published support file.
type apkSupportData struct {
	SchemaVersion int               `json:"schemaVersion"`
	Updated       string            `json:"updated"`
	Note          string            `json:"note,omitempty"`
	Entries       []apkSupportEntry `json:"entries"`
}

// apkSupportTextLimits bound each text field the same way the catalogue is
// bounded: the file is public and fetched copies are validated.
var apkSupportTextLimits = map[string]int{
	"title": 80, "package": 200, "result": 400, "testedOn": 200, "limits": 400, "route": 400,
}

// apkSupportParse reads and validates the support record. An entry that breaks
// a rule is dropped and the rest stay.
func apkSupportParse(raw []byte) (apkSupportData, error) {
	var data apkSupportData
	if len(raw) > apkSupportMaxBytes {
		return data, errString("support record is too large")
	}
	if err := json.Unmarshal(stripUTF8BOM(raw), &data); err != nil {
		return apkSupportData{}, err
	}
	if data.SchemaVersion != apkSupportSchemaVersion {
		return apkSupportData{}, errString("support record has an unknown schemaVersion")
	}
	if _, err := time.Parse("2006-01-02", data.Updated); err != nil {
		return apkSupportData{}, errString("support record has no valid updated date")
	}
	seen := map[string]bool{}
	kept := make([]apkSupportEntry, 0, len(data.Entries))
	for _, e := range data.Entries {
		if len(kept) >= apkSupportMaxEntries {
			break
		}
		e.ID = strings.TrimSpace(e.ID)
		if e.ID == "" || seen[e.ID] || !apkStoreCatalogIDPattern().MatchString(e.ID) {
			continue
		}
		e.Title = apkSupportText(e.Title, "title")
		e.Package = apkSupportText(e.Package, "package")
		e.Result = apkSupportText(e.Result, "result")
		e.TestedOn = apkSupportText(e.TestedOn, "testedOn")
		e.Limits = apkSupportText(e.Limits, "limits")
		e.Route = apkSupportText(e.Route, "route")
		if e.Title == "" || e.Result == "" || !apkSupportStatusValid(e.Status) {
			continue
		}
		if e.Kind != "category" {
			e.Kind = "title"
		}
		seen[e.ID] = true
		kept = append(kept, e)
	}
	data.Entries = kept
	return data, nil
}

// apkSupportText trims, flattens and bounds one text field.
func apkSupportText(s, field string) string {
	s = strings.Join(strings.Fields(s), " ")
	if max := apkSupportTextLimits[field]; max > 0 {
		if r := []rune(s); len(r) > max {
			s = string(r[:max-1]) + "…"
		}
	}
	return s
}

func apkSupportStatusValid(status string) bool {
	switch status {
	case apkSupportPlayed, apkSupportStarted, apkSupportChecked, apkSupportListed, apkSupportBlocked:
		return true
	}
	return false
}

// errString is a tiny error type for constant messages.
type errString string

func (e errString) Error() string { return string(e) }

// apkStoreSupportData is the parsed, validated built-in record.
var apkStoreSupportData = sync.OnceValue(func() apkSupportData {
	data, err := apkSupportParse(apkStoreSupportJSON)
	if err != nil {
		logWarn("apkstore", "built-in support record does not parse: %v", err)
	}
	return data
})

// apkSupportLabel is the plain-language level shown in the UI.
func apkSupportLabel(status string) string {
	switch status {
	case apkSupportPlayed:
		return "Played on a Smart Pro"
	case apkSupportStarted:
		return "Started on a test host only"
	case apkSupportChecked:
		return "Checked only — not run as an app"
	case apkSupportListed:
		return "Listed only — not tested"
	case apkSupportBlocked:
		return "Known blocker"
	}
	return "Unknown"
}

// apkSupportCounts tallies the record by level.
func apkSupportCounts(entries []apkSupportEntry) map[string]int {
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.Status]++
	}
	return counts
}

// apkSupportSummary is one line for the Runtime row.
func apkSupportSummary() string {
	counts := apkSupportCounts(apkStoreSupportData().Entries)
	return pluralizeCount(counts[apkSupportPlayed], "title played on a Smart Pro", "titles played on a Smart Pro") +
		" · " + pluralizeCount(counts[apkSupportStarted], "started on a test host", "started on a test host") +
		" · " + pluralizeCount(counts[apkSupportChecked], "checked only", "checked only") +
		" · " + pluralizeCount(counts[apkSupportListed], "listed only", "listed only") +
		" · " + pluralizeCount(counts[apkSupportBlocked], "known blocker", "known blockers")
}

// apkSupportFor finds the tested record for a catalogue id, package or title.
// The id wins, then the package, so a local APK of a known title shows the
// same evidence as its Store entry.
func apkSupportFor(id, pkg string) (apkSupportEntry, bool) {
	entries := apkStoreSupportData().Entries
	id = strings.TrimSpace(id)
	pkg = strings.TrimSpace(pkg)
	for _, e := range entries {
		if id != "" && e.ID == id {
			return e, true
		}
	}
	if pkg != "" {
		for _, e := range entries {
			if e.Package == pkg {
				return e, true
			}
		}
	}
	return apkSupportEntry{}, false
}

// apkSupportEntryText writes one entry as the markdown the sheet draws.
func apkSupportEntryText(e apkSupportEntry) string {
	var b strings.Builder
	b.WriteString("**" + e.Title + "** — " + apkSupportLabel(e.Status) + ".\n")
	b.WriteString(e.Result)
	if e.TestedOn != "" {
		b.WriteString("\nTested on: " + e.TestedOn + ".")
	}
	if e.Limits != "" {
		b.WriteString("\nStill untested or missing: " + e.Limits)
	}
	if e.Route != "" {
		b.WriteString("\nWhat works instead: " + e.Route)
	}
	return b.String()
}

// apkStoreSupportText is the full "What was actually tested" sheet.
func apkStoreSupportText() string {
	data := apkStoreSupportData()
	counts := apkSupportCounts(data.Entries)
	var b strings.Builder
	b.WriteString("This is the open record of Android apps that JukaHub actually tried, updated " + data.Updated +
		". It is not a promise that another APK will run.\n\n")
	b.WriteString("• Played on a Smart Pro — used on the handheld\n" +
		"• Started on a test host only — launched on a PC with AndroidRT and a null graphics driver; no screen, controls or sound were verified\n" +
		"• Checked only — the APK or a test harness was inspected, not run as an app\n" +
		"• Listed only — shown in the Store for reference, never tested\n" +
		"• Known blocker — a missing feature or hardware requirement stops it\n\n")
	b.WriteString("Totals: " + pluralizeCount(counts[apkSupportPlayed], "played", "played") + ", " +
		pluralizeCount(counts[apkSupportStarted], "started on a host", "started on a host") + ", " +
		pluralizeCount(counts[apkSupportChecked], "checked only", "checked only") + ", " +
		pluralizeCount(counts[apkSupportListed], "listed only", "listed only") + ", " +
		pluralizeCount(counts[apkSupportBlocked], "known blocker", "known blockers") + ".")
	for _, status := range apkSupportOrder {
		first := true
		for _, e := range data.Entries {
			if e.Status != status {
				continue
			}
			if first {
				b.WriteString("\n\n## " + apkSupportLabel(status) + "\n")
				first = false
			}
			b.WriteString("\n" + apkSupportEntryText(e) + "\n")
		}
	}
	b.WriteString("\nThe same record is published as apk-support.json and in docs/ANDROID_APP_SUPPORT.md.")
	return b.String()
}

// apkStoreOpenSupportSheet shows the open test record.
func apkStoreOpenSupportSheet(config *Config) {
	tbxOpenSheet(config, tbxSheetSpec{
		title:    "What was actually tested",
		subtitle: "Open record · updated " + apkStoreSupportData().Updated,
		icon:     "info",
		body:     apkStoreSupportText(),
		tall:     true,
	})
	PlayActivateSound()
}
