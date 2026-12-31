package main

// consolesupport.go — the open record of how well GameCube, Wii, Nintendo 3DS,
// PlayStation 2 and Xbox games are expected to run on JukaHub's handhelds,
// what that is based on, and what was not tested.
//
// The compatibility panel already gives each heavy console a hardware tier
// (compatHeavyConsoles). This file adds the other half: a dated, public record
// in console_support.json (also published as console-support.json and
// docs/CONSOLE_SUPPORT.md) that says what each tier means, what evidence is on
// record, and what is still untested. The game page's More sheet shows it on a
// "How well it runs" row for those five consoles.
//
// The tiers in the record are checked against compatHeavyConsoles by the test
// suite, so the sheet and the panel can never disagree.

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

//go:embed console_support.json
var consoleSupportJSON []byte

const (
	consoleSupportSchemaVersion = 1
	consoleSupportMaxBytes      = 64 << 10
	consoleSupportMaxEntries    = 32
)

// consoleSupportEntry is one console on one chip.
type consoleSupportEntry struct {
	ID       string `json:"id"`
	Console  string `json:"console"`
	Chip     string `json:"chip"`
	ChipName string `json:"chipName"`
	Emulator string `json:"emulator"`
	Tier     string `json:"tier"`
	Runs     string `json:"runs"`
	Evidence string `json:"evidence"`
	TestedOn string `json:"testedOn,omitempty"`
	Limits   string `json:"limits,omitempty"`
}

// consoleSupportData is the published record file.
type consoleSupportData struct {
	SchemaVersion int                   `json:"schemaVersion"`
	Updated       string                `json:"updated"`
	Note          string                `json:"note,omitempty"`
	Entries       []consoleSupportEntry `json:"entries"`
}

var consoleSupportTextLimits = map[string]int{
	"console": 40, "chip": 12, "chipName": 80, "emulator": 40, "tier": 20,
	"runs": 300, "evidence": 500, "testedOn": 300, "limits": 400,
}

// consoleSupportParse reads and validates the record. An entry that breaks a
// rule is dropped and the rest stay.
func consoleSupportParse(raw []byte) (consoleSupportData, error) {
	var data consoleSupportData
	if len(raw) > consoleSupportMaxBytes {
		return data, errString("console support record is too large")
	}
	if err := json.Unmarshal(stripUTF8BOM(raw), &data); err != nil {
		return consoleSupportData{}, err
	}
	if data.SchemaVersion != consoleSupportSchemaVersion {
		return consoleSupportData{}, errString("console support record has an unknown schemaVersion")
	}
	if _, err := time.Parse("2006-01-02", data.Updated); err != nil {
		return consoleSupportData{}, errString("console support record has no valid updated date")
	}
	seen := map[string]bool{}
	kept := make([]consoleSupportEntry, 0, len(data.Entries))
	for _, e := range data.Entries {
		if len(kept) >= consoleSupportMaxEntries {
			break
		}
		e.ID = strings.TrimSpace(e.ID)
		e.Console = consoleSupportField(e.Console, "console")
		e.Chip = consoleSupportField(e.Chip, "chip")
		e.ChipName = consoleSupportField(e.ChipName, "chipName")
		e.Emulator = consoleSupportField(e.Emulator, "emulator")
		e.Tier = consoleSupportField(e.Tier, "tier")
		e.Runs = consoleSupportField(e.Runs, "runs")
		e.Evidence = consoleSupportField(e.Evidence, "evidence")
		e.TestedOn = consoleSupportField(e.TestedOn, "testedOn")
		e.Limits = consoleSupportField(e.Limits, "limits")
		system := canonicalCompatSystem(e.Console)
		if e.ID == "" || seen[e.ID] || e.Runs == "" || e.Evidence == "" || !apkStoreCatalogIDPattern().MatchString(e.ID) {
			continue
		}
		if _, ok := compatHeavyConsoles[system]; !ok {
			continue
		}
		if e.Chip != "A133P" && e.Chip != "A523" {
			continue
		}
		if _, ok := consoleSupportTierValue(e.Tier); !ok {
			continue
		}
		e.Console = system
		seen[e.ID] = true
		kept = append(kept, e)
	}
	data.Entries = kept
	return data, nil
}

// consoleSupportField trims, flattens and bounds one text field.
func consoleSupportField(s, field string) string {
	s = strings.Join(strings.Fields(s), " ")
	if max := consoleSupportTextLimits[field]; max > 0 {
		if r := []rune(s); len(r) > max {
			s = string(r[:max-1]) + "…"
		}
	}
	return s
}

// consoleSupportTierValue maps a record tier name to the compatibility panel's
// tier value.
func consoleSupportTierValue(tier string) (compatTier, bool) {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "mixed":
		return compatTierMixed, true
	case "heavy":
		return compatTierHeavy, true
	case "poor":
		return compatTierPoor, true
	case "experimental":
		return compatTierExperimental, true
	}
	return compatTierUnknown, false
}

// consoleSupportTierName is a compatTier's name in the record.
func consoleSupportTierName(t compatTier) string {
	switch t {
	case compatTierMixed:
		return "mixed"
	case compatTierHeavy:
		return "heavy"
	case compatTierPoor:
		return "poor"
	case compatTierExperimental:
		return "experimental"
	}
	return ""
}

// consoleSupportData is the parsed, validated built-in record.
var consoleSupportRecord = sync.OnceValue(func() consoleSupportData {
	data, err := consoleSupportParse(consoleSupportJSON)
	if err != nil {
		logWarn("library", "built-in console support record does not parse: %v", err)
	}
	return data
})

// consoleSupportChipName is the record's chip key for a SoC. A PC or unknown
// chip gets the A133P baseline, as the compatibility panel does. Pure.
func consoleSupportChipName(soc string) string {
	if soc == socA523 {
		return "A523"
	}
	return "A133P"
}

// consoleSupportEntryFor finds the record entry for a system on a chip. Pure
// apart from the parsed record.
func consoleSupportEntryFor(system, chip string) (consoleSupportEntry, bool) {
	system = canonicalCompatSystem(system)
	for _, e := range consoleSupportRecord().Entries {
		if e.Console == system && e.Chip == chip {
			return e, true
		}
	}
	return consoleSupportEntry{}, false
}

// consoleSupportEntryOnDevice is consoleSupportEntryFor with this device's
// chip.
func consoleSupportEntryOnDevice(system string) (consoleSupportEntry, bool) {
	return consoleSupportEntryFor(system, consoleSupportChipName(dolphinSoC()))
}

// consoleSupportIsHeavy reports whether a system is one of the five consoles
// the open record covers.
func consoleSupportIsHeavy(system string) bool {
	_, ok := compatHeavyConsoles[canonicalCompatSystem(system)]
	return ok
}

// consoleSupportEntryText writes one entry as the markdown the sheet draws.
func consoleSupportEntryText(e consoleSupportEntry) string {
	var b strings.Builder
	b.WriteString("**" + e.Console + " — " + e.ChipName + "** (" + e.Emulator + ")\n")
	b.WriteString("Tier: " + strings.ToUpper(e.Tier) + " · " + e.Runs + "\n")
	b.WriteString("What this is based on: " + e.Evidence + "\n")
	if e.TestedOn != "" {
		b.WriteString("On record: " + e.TestedOn + ".\n")
	}
	if e.Limits != "" {
		b.WriteString("Still untested: " + e.Limits + "\n")
	}
	return b.String()
}

// consoleSupportText is the full "How well it runs" sheet: every entry,
// grouped by console in the record's order, with the honest limits named.
func consoleSupportText() string {
	data := consoleSupportRecord()
	var b strings.Builder
	b.WriteString("This is the open record of how well GameCube, Wii, Nintendo 3DS, PlayStation 2 and Xbox games are expected to run on JukaHub's handhelds, updated " + data.Updated + ".\n\n")
	b.WriteString("Tiers: SOLID = full speed; MIXED = game-dependent; HEAVY = mostly below full speed; POOR = games do not reach playable speed; EXPERIMENTAL = many games do not boot and those that do often run slowly.\n\n")
	b.WriteString("These tiers are hardware expectations for this chip. They are not a promise for every game, and most games have no measured handheld frame count on record. A game can run better or worse than its console's tier.\n")
	seen := map[string]bool{}
	for _, e := range data.Entries {
		if !seen[e.Console] {
			b.WriteString("\n## " + e.Console + "\n")
			seen[e.Console] = true
		}
		b.WriteString("\n" + consoleSupportEntryText(e) + "\n")
	}
	b.WriteString("\nThe same record is published as console-support.json and in docs/CONSOLE_SUPPORT.md. A community game report, where a pack has one, wins over the hardware tier in the compatibility panel.")
	return b.String()
}

// consoleSupportGameRow is the game page's More sheet row: one for each of the
// five heavy consoles.
func consoleSupportGameRow(game libraryGame) (label, detail string, ok bool) {
	system := canonicalCompatSystem(game.System)
	if !consoleSupportIsHeavy(system) {
		return "", "", false
	}
	entry, found := consoleSupportEntryOnDevice(system)
	if !found {
		return "", "", false
	}
	return "How well it runs", "Open record · " + entry.Chip + " · " + strings.ToUpper(entry.Tier) + " · " + entry.Runs, true
}

// consoleSupportGameOpen shows the open record from the game page's More
// sheet.
func consoleSupportGameOpen(game libraryGame) {
	tbxOpenSheet(appConfig, tbxSheetSpec{
		title:    "How well it runs",
		subtitle: "Open record · updated " + consoleSupportRecord().Updated,
		icon:     "info",
		body:     consoleSupportText(),
		tall:     true,
	})
	PlayActivateSound()
}

func init() {
	gamePageRegisterExtra(gamePageExtra{ID: "console-support", Order: 23, Icon: "info", Row: consoleSupportGameRow, Open: consoleSupportGameOpen})
}
