package main

import (
	"context"
	"crypto/md5"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortCatalogMetadataAndBrickFilter(t *testing.T) {
	raw := []byte(`{"ports":{"a.zip":{"attr":{"title":"A","desc":"A game","arch":["aarch64"],"runtime":["frt.squashfs"],"reqs":["analog_2"],"min_glibc":"2.17"},"items":["A.sh"],"source":{"md5":"` + strings.Repeat("a", 32) + `"}},"b.zip":{"attr":{"title":"B","arch":["aarch64"],"reqs":[]}}}}`)
	entries := mcParsePortsCatalog(raw)
	if len(entries) != 2 {
		t.Fatalf("parsed %d ports", len(entries))
	}
	a := entries[0]
	if a.Title != "A" || a.Description != "A game" || len(a.Runtime) != 1 || a.Runtime[0] != "frt.squashfs" || len(a.Items) != 1 {
		t.Fatalf("catalogue metadata lost: %+v", a)
	}
	if portCatalogMayRun(a, DeviceTrimuiBrick, "GLIBC_2.23") {
		t.Fatal("a two-stick port passed the Brick filter")
	}
	if !portCatalogMayRun(a, DeviceTrimuiSmartPro, "GLIBC_2.23") {
		t.Fatal("a compatible two-stick port was hidden on Smart Pro")
	}
	if !portCatalogMayRun(entries[1], DeviceTrimuiBrick, "GLIBC_2.23") {
		t.Fatal("a compatible port was hidden on Brick")
	}
	if !portCatalogIsInstalled(a, map[string]bool{"a": true}) {
		t.Fatal("catalogue launcher was not matched to the installed port")
	}
}

// The Ports Store's fields: genres, Ready to Run, porters (a list or one
// name), the screenshot from an image object (a path is refused), dates, and
// port_stats.json's download counter.
func TestPortCatalogStoreFieldsAndStats(t *testing.T) {
	raw := []byte(`{"ports":{"a.zip":{"attr":{"title":"A","genres":["Puzzle","action"],"rtr":true,"porter":["X","Y"],"image":{"screenshot":"screenshot.png","cover":"cover.jpg"},"date_added":"2021-09-10","date_updated":"2025-01-02"}},` +
		`"b.zip":{"attr":{"title":"B","rtr":false,"porter":"Z","image":"../evil.png"}}}}`)
	entries := mcParsePortsCatalog(raw)
	if len(entries) != 2 {
		t.Fatalf("parsed %d ports", len(entries))
	}
	a, b := entries[0], entries[1]
	if !a.RTR || len(a.Genres) != 2 || a.Genres[0] != "puzzle" || len(a.Porters) != 2 || a.Image != "screenshot.png" ||
		a.DateAdded != "2021-09-10" || a.DateUpdated != "2025-01-02" {
		t.Fatalf("store fields lost: %+v", a)
	}
	if b.RTR || len(b.Porters) != 1 || b.Porters[0] != "Z" || b.Image != "" {
		t.Fatalf("second entry: %+v", b)
	}
	stats := pstoreParseStats([]byte(`{"ports":{"A.zip":102785,"b.zip":0,"notes":"x"}}`))
	if stats["a.zip"] != 102785 || len(stats) != 1 {
		t.Fatalf("download counter = %v", stats)
	}
}

func TestPortCatalogRejectsNewerGlibcAndIncompatibleArch(t *testing.T) {
	// An x86 build, not armhf: whether an armhf build runs depends on the
	// firmware (TestPortCatalogARMHFWithARM32Firmware), and no firmware here
	// runs x86.
	for _, entry := range []mcCatalogEntry{
		{Arch: []string{"x86_64"}},
		{Arch: []string{"aarch64"}, MinGlibc: "2.34"},
		{Arch: []string{"aarch64"}, Requirements: []string{"!trimui"}},
	} {
		if portCatalogMayRun(entry, DeviceTrimuiBrick, "GLIBC_2.23") {
			t.Fatalf("incompatible port passed: %+v", entry)
		}
	}
}

// The store judges a port's arch list against what this firmware can start, not
// against what JukaHub itself was compiled for: an armhf-only port is offerable
// on a firmware that runs 32-bit ARM programs. JukaHub's store installed Chip n
// Dale on such a firmware and the launch then refused it (JH-BX7RA2).
func TestPortCatalogARMHFWithARM32Firmware(t *testing.T) {
	prev := portHostRunsARM32
	portHostRunsARM32 = func() bool { return true }
	t.Cleanup(func() { portHostRunsARM32 = prev })

	armhf := mcCatalogEntry{Arch: []string{"armhf"}}
	if !portCatalogMayRun(armhf, DeviceTrimuiSmartPro, "GLIBC_2.33") {
		t.Fatal("an armhf port was refused on a firmware that starts 32-bit ARM programs")
	}
	if why := pstoreWhyNot(armhf); why != "" {
		t.Fatalf("the store still says why not: %q", why)
	}
	if x86 := (mcCatalogEntry{Arch: []string{"x86_64"}}); portCatalogMayRun(x86, DeviceTrimuiSmartPro, "GLIBC_2.33") || pstoreWhyNot(x86) == "" {
		t.Fatal("an x86 build passed on an ARM device")
	}
	if mixed := (mcCatalogEntry{Arch: []string{"armhf", "x86_64"}}); pstoreWhyNot(mixed) == "" {
		t.Fatal("a mixed armhf/x86 build passed")
	}
}

func TestPortCatalogQueuesOnlyVerifiedArchive(t *testing.T) {
	body := []byte(strings.Repeat("PortMaster archive", 512))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer server.Close()
	inbox := t.TempDir()
	good := mcCatalogEntry{Zip: "good.zip", URL: server.URL, MD5: fmt.Sprintf("%x", md5.Sum(body)), Size: int64(len(body))}
	path, err := portCatalogDownload(context.Background(), 0, good, inbox)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(body) {
		t.Fatalf("queued archive = %q, %v", data, err)
	}
	bad := mcCatalogEntry{Zip: "bad.zip", URL: server.URL, MD5: strings.Repeat("0", 32)}
	if _, err := portCatalogDownload(context.Background(), 0, bad, inbox); err == nil {
		t.Fatal("accepted an archive with the wrong checksum")
	}
	if _, err := os.Stat(filepath.Join(inbox, bad.Zip)); !os.IsNotExist(err) {
		t.Fatalf("bad archive was queued: %v", err)
	}
}
