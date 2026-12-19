package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestApkStoreSupportRecordIsValid checks the embedded open record: it parses,
// has every evidence level, and matches a public copy with the same facts.
func TestApkStoreSupportRecordIsValid(t *testing.T) {
	data, err := apkSupportParse(apkStoreSupportJSON)
	if err != nil {
		t.Fatalf("built-in support record does not parse: %v", err)
	}
	if len(data.Entries) < 20 {
		t.Fatalf("support record has only %d entries", len(data.Entries))
	}
	counts := apkSupportCounts(data.Entries)
	for _, level := range apkSupportOrder {
		if counts[level] == 0 {
			t.Errorf("support record has no %q entry", level)
		}
	}
	seen := map[string]bool{}
	for _, e := range data.Entries {
		if seen[e.ID] {
			t.Errorf("duplicate support id %q", e.ID)
		}
		seen[e.ID] = true
		if e.Title == "" || e.Result == "" {
			t.Errorf("entry %q is missing title or result", e.ID)
		}
		if len([]rune(e.Result)) > apkSupportTextLimits["result"] {
			t.Errorf("entry %q result is not bounded", e.ID)
		}
		if e.Status == apkSupportPlayed && e.TestedOn == "" {
			t.Errorf("played entry %q must say where it was played", e.ID)
		}
	}
	// The one title played on a handheld stays named, so the record cannot
	// quietly drift into claiming more device tests than exist.
	if ev, ok := apkSupportFor("penguin-dash", ""); !ok || ev.Status != apkSupportPlayed {
		t.Fatalf("penguin-dash evidence = %+v, %v; want played", ev, ok)
	}
	if ev, ok := apkSupportFor("", "com.mojang.minecraftpe"); !ok || ev.ID != "minecraft-bedrock" {
		t.Fatalf("package lookup = %+v, %v; want minecraft-bedrock", ev, ok)
	}
	// Every id that names a catalogue entry must exist in the catalogue, so
	// the Store can show the same evidence on its row.
	catalog, err := parseApkStoreCatalog(apkStoreCatalogJSON)
	if err != nil {
		t.Fatalf("built-in catalogue does not parse: %v", err)
	}
	catalogIDs := map[string]bool{}
	for _, e := range catalog.Entries {
		catalogIDs[e.ID] = true
	}
	for _, e := range data.Entries {
		if !catalogIDs[e.ID] && e.ID != "fdroid-client" {
			t.Errorf("support entry %q has no catalogue entry", e.ID)
		}
	}
	// The public copy at the repository root must carry the same record.
	root, err := os.ReadFile("../apk-support.json")
	if err != nil {
		t.Fatalf("public apk-support.json: %v", err)
	}
	public, err := apkSupportParse(root)
	if err != nil {
		t.Fatalf("public apk-support.json does not parse: %v", err)
	}
	if public.Updated != data.Updated || len(public.Entries) != len(data.Entries) {
		t.Fatalf("public support record differs: updated %q/%q, %d/%d entries", public.Updated, data.Updated, len(public.Entries), len(data.Entries))
	}
	// The root catalogue is the published copy of the embedded one.
	rootCatalog, err := os.ReadFile("../apk-catalog.json")
	if err != nil {
		t.Fatalf("public apk-catalog.json: %v", err)
	}
	if string(rootCatalog) != string(apkStoreCatalogJSON) {
		t.Errorf("public apk-catalog.json is not the embedded catalogue")
	}
}

// TestApkStoreSupportParserDropsBadEntries checks that a damaged record loses
// only the bad entries.
func TestApkStoreSupportParserDropsBadEntries(t *testing.T) {
	raw := []byte(`{"schemaVersion":1,"updated":"2026-12-19","entries":[
		{"id":"good","title":"Good","status":"played","result":"Ran on a handheld."},
		{"id":"bad-status","title":"Bad","status":"probably","result":"x"},
		{"id":"no-result","title":"No result","status":"blocked"},
		{"id":"bad id","title":"Bad id","status":"listed","result":"x"}
	]}`)
	data, err := apkSupportParse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Entries) != 1 || data.Entries[0].ID != "good" {
		t.Fatalf("kept %+v, want only good", data.Entries)
	}
}

// TestApkStoreSupportSheetStatesTheLimits checks the open record names each
// level, includes the tested titles and never turns a host test into a
// handheld claim.
func TestApkStoreSupportSheetStatesTheLimits(t *testing.T) {
	text := apkStoreSupportText()
	for _, want := range []string{
		"Played on a Smart Pro", "Started on a test host only", "Checked only", "Listed only", "Known blocker",
		"Penguin Dash", "SuperTuxKart", "presented 25,080 frames", "null graphics driver",
		"No third-party Java or Kotlin app has been confirmed",
		"SmartTube", "Not usable", "open record",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("support sheet does not mention %q", want)
		}
	}
	summary := apkSupportSummary()
	if !strings.Contains(summary, "1 title played on a Smart Pro") {
		t.Errorf("summary = %q, want one played title", summary)
	}
	if !strings.Contains(summary, "known blocker") {
		t.Errorf("summary = %q, want known blockers", summary)
	}
}

// TestApkStoreAboutSheetMatchesTheRuntime checks that the general "What
// AndroidRT can run" sheet no longer says Java and Kotlin apps cannot run and
// points readers at the tested record.
func TestApkStoreAboutSheetMatchesTheRuntime(t *testing.T) {
	body := apkStoreAboutBody()
	if strings.Contains(body, "Java and Kotlin apps — almost every app") || strings.Contains(body, "## Cannot run") {
		t.Errorf("about sheet still carries the old claim that Java apps cannot run")
	}
	for _, want := range []string{"DEX bytecode", "Java and Kotlin activities", "What was actually tested", "Still missing"} {
		if !strings.Contains(body, want) {
			t.Errorf("about sheet does not mention %q", want)
		}
	}
	// The catalogue's Java category and the runtime text agree about the
	// tested state instead of promising a working app.
	var catalog apkStoreCatalogData
	if err := json.Unmarshal(apkStoreCatalogJSON, &catalog); err != nil {
		t.Fatal(err)
	}
	for _, e := range catalog.Entries {
		if e.ID != "java-apps" {
			continue
		}
		if !strings.Contains(e.Summary, "no third-party Java app has been confirmed") {
			t.Errorf("java-apps catalogue entry hides the tested limit: %q", e.Summary)
		}
		if strings.Contains(e.Summary, "30 fps") {
			t.Errorf("java-apps catalogue entry still says 30 fps")
		}
	}
}
