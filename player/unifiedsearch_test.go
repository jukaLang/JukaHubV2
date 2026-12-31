package main

import "testing"

// TestUnifiedSearchMixedResults checks that one search query produces results
// from more than one group, covering apps, files, chats and games together.
func TestUnifiedSearchMixedResults(t *testing.T) {
	old := appConfig
	appConfig = &Config{}
	defer func() { appConfig = old }()
	if appConfig.Variables.Custom == nil {
		appConfig.Variables.Custom = map[string]interface{}{}
	}

	// JukaLinux side: the Search entry point must exist.
	found := false
	for _, app := range jlxBuiltinApps(appConfig) {
		if app.Internal == "search" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("JukaLinux has no Search app")
	}

	// JukaHub side: run one query through the unified search sheet.
	homeSearchBegin(appConfig)
	gsQuery = "a"
	homeSearchRun()
	if len(gsResults) == 0 {
		t.Fatal("unified search returned no results")
	}
	cats := map[string]bool{}
	for _, r := range gsResults {
		cats[r.Category] = true
	}
	if len(cats) < 2 {
		t.Fatalf("unified search returned only %d categories: %v", len(cats), cats)
	}
}
