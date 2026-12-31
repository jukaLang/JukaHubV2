package main

// toolheader_test.go — the Network tools and Card check headers must say what
// is true now: a probe under way, a failed one, a server that is on, or a card
// the screen could not find. Only a page with nothing to report keeps the
// plain description.

import (
	"strings"
	"testing"
)

// netToolsTestTile is one tile as netToolsBuildTiles would make it.
func netToolsTestTile(id, label string, tone toolsHubTone) toolsHubTile {
	return toolsHubTile{id: id, label: label, tone: tone, value: "value"}
}

// netToolsTestResult puts one result in the shared map and removes it again.
func netToolsTestResult(t *testing.T, id string, res netToolsResult) {
	t.Helper()
	netToolsJobs.mu.Lock()
	netToolsJobs.byID[id] = &res
	netToolsJobs.mu.Unlock()
	t.Cleanup(func() {
		netToolsJobs.mu.Lock()
		delete(netToolsJobs.byID, id)
		netToolsJobs.mu.Unlock()
	})
}

func TestNetToolsHeaderNamesTheLiveState(t *testing.T) {
	online := toolsHubNet{ip: "192.168.1.7", online: true}
	plain := []toolsHubTile{
		netToolsTestTile("ftp", "FTP server", toolsHubToneNeutral),
		netToolsTestTile("ping", "Ping", toolsHubToneNeutral),
		netToolsTestTile("dns", "DNS lookup", toolsHubToneNeutral),
	}

	// Nothing to say: the description stays.
	if got, _ := netToolsHeaderLine(online, plain); !strings.Contains(got, "File servers") {
		t.Fatalf("idle line = %q, want the plain description", got)
	}

	// One probe under way is named.
	netToolsTestResult(t, "ping", netToolsResult{running: true})
	if got, _ := netToolsHeaderLine(online, plain); got != "Checking Ping…" {
		t.Fatalf("running line = %q, want \"Checking Ping…\"", got)
	}

	// Two are counted.
	netToolsTestResult(t, "dns", netToolsResult{running: true})
	if got, _ := netToolsHeaderLine(online, plain); got != "Checking 2 tools…" {
		t.Fatalf("two running line = %q, want \"Checking 2 tools…\"", got)
	}
}

func TestNetToolsHeaderNamesAFailedProbe(t *testing.T) {
	online := toolsHubNet{ip: "192.168.1.7", online: true}
	tiles := []toolsHubTile{
		netToolsTestTile("ping", "Ping", toolsHubToneNeutral),
		netToolsTestTile("dns", "DNS lookup", toolsHubToneNeutral),
	}
	netToolsTestResult(t, "dns", netToolsResult{failed: true, summary: "No answer", tone: toolsHubToneWarn})

	// A failed probe outranks a server that is on.
	tiles = append(tiles, netToolsTestTile("ftp", "FTP server", toolsHubToneGood))
	if got, _ := netToolsHeaderLine(online, tiles); !strings.HasPrefix(got, "One tool needs a look") {
		t.Fatalf("failed line = %q, want the failed probe named first", got)
	}

	netToolsTestResult(t, "ping", netToolsResult{failed: true})
	if got, _ := netToolsHeaderLine(online, tiles); !strings.HasPrefix(got, "2 tools need a look") {
		t.Fatalf("two failed line = %q, want both counted", got)
	}
}

func TestNetToolsHeaderCountsRunningServers(t *testing.T) {
	online := toolsHubNet{ip: "192.168.1.7", online: true}
	one := []toolsHubTile{netToolsTestTile("ftp", "FTP server", toolsHubToneGood)}
	if got, _ := netToolsHeaderLine(online, one); !strings.HasPrefix(got, "One server is running") {
		t.Fatalf("one server line = %q", got)
	}
	// Telnet runs with a warning (no encryption) and still counts.
	two := append(one, netToolsTestTile("telnet", "Telnet", toolsHubToneWarn))
	if got, _ := netToolsHeaderLine(online, two); !strings.HasPrefix(got, "2 servers are running") {
		t.Fatalf("two server line = %q", got)
	}
}

func TestNetToolsHeaderKeepsTheNetworkProblem(t *testing.T) {
	if got, _ := netToolsHeaderLine(toolsHubNet{}, nil); !strings.HasPrefix(got, "Offline") {
		t.Fatalf("offline line = %q", got)
	}
	if got, _ := netToolsHeaderLine(toolsHubNet{ip: "192.168.1.7"}, nil); !strings.HasPrefix(got, "No internet") {
		t.Fatalf("no internet line = %q", got)
	}
}

func TestLibFoldersHeaderNamesAProblem(t *testing.T) {
	// The read is under way.
	if got, _ := libFoldersHeaderStatus(&libFoldersScreenState{}); got != "Reading the card…" {
		t.Fatalf("loading line = %q", got)
	}

	// The card has folders, but no games folder: the games cannot be found.
	noGames := &libFoldersScreenState{loaded: true, folders: []libFolder{{Kind: "bios", Path: "/bios"}}}
	if got, _ := libFoldersHeaderStatus(noGames); got != "No games folder found" {
		t.Fatalf("no games line = %q", got)
	}

	// One BIOS folder is short of files.
	one := &libFoldersScreenState{loaded: true,
		folders: []libFolder{{Kind: "games", Path: "/roms"}},
		gaps:    map[string]int{"/bios": 2}}
	if got, _ := libFoldersHeaderStatus(one); got != "One BIOS folder lacks 2 files" {
		t.Fatalf("one gap line = %q", got)
	}

	// Two are, with five files between them.
	two := &libFoldersScreenState{loaded: true,
		folders: []libFolder{{Kind: "games", Path: "/roms"}},
		gaps:    map[string]int{"/bios": 2, "/other": 3}}
	if got, _ := libFoldersHeaderStatus(two); got != "2 BIOS folders lack 5 files" {
		t.Fatalf("two gap line = %q", got)
	}

	// Everything is in place: the plain line stays.
	ok := &libFoldersScreenState{loaded: true, folders: []libFolder{{Kind: "games", Path: "/roms"}}, gaps: map[string]int{}}
	if got, _ := libFoldersHeaderStatus(ok); !strings.HasPrefix(got, "Where your games") {
		t.Fatalf("idle line = %q", got)
	}
}

func TestCardCheckHeaderNamesAMissingCard(t *testing.T) {
	// The card lookup failed: the header says so, not the plain question.
	got, _ := cardCheckHeaderStatus(cardCheckSnap{}, nil, "no removable card found")
	if got != "No games card found" {
		t.Fatalf("missing card line = %q, want \"No games card found\"", got)
	}

	// The lookup has not answered yet.
	if got, _ := cardCheckHeaderStatus(cardCheckSnap{}, nil, ""); got != "Looking for the games card…" {
		t.Fatalf("looking line = %q", got)
	}

	// A found card leaves the question, and a run outranks both.
	vol := &cardCheckVolume{}
	if got, _ := cardCheckHeaderStatus(cardCheckSnap{vol: vol}, vol, ""); !strings.HasPrefix(got, "Is the SD card") {
		t.Fatalf("idle line = %q", got)
	}
	run := cardCheckSnap{running: true, steps: []cardCheckStep{{id: ccStepRead, state: ccRunning}}}
	if got, _ := cardCheckHeaderStatus(run, vol, ""); got != "Checking…" {
		t.Fatalf("running line = %q", got)
	}
	last := cardCheckSnap{vol: vol, steps: []cardCheckStep{{id: ccStepRead, state: ccBad}}}
	if got, _ := cardCheckHeaderStatus(last, vol, ""); !strings.HasPrefix(got, "Last check: ") {
		t.Fatalf("last check line = %q", got)
	}
}
