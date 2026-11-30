package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The storefront lists paks for every device, tools and emulators, live and
// disabled. Only the tools that say they run on this platform become store
// entries, and each one's download is its release asset.
func TestPkgNextUIPakItemsOffersThisPlatformsTools(t *testing.T) {
	raw := []byte(`{
		"paks": [
			{"name":"SSH Server","version":"0.9.0","type":"TOOL","description":"Dropbear over Wi-Fi.",
			 "author":"josegonzalez","repo_url":"https://github.com/josegonzalez/minui-dropbear-server-pak",
			 "release_filename":"SSH.Server.pak.zip","platforms":["tg5040","h700"],
			 "changelog":{"0.9.0":"Fixes the key file."}},
			{"name":"Grout","version":"v5.4.1.0","type":"TOOL","description":"A RomM client.",
			 "author":"rommapp","repo_url":"https://github.com/rommapp/grout","release_filename":"Grout.pak.zip",
			 "platforms":["tg5040"]},
			{"name":"Smart Pro S Only","version":"1.0","type":"TOOL","description":"x",
			 "repo_url":"https://github.com/x/y","release_filename":"Y.pak.zip","platforms":["tg5050"]},
			{"name":"Pulled","version":"1.0","type":"TOOL","description":"x",
			 "repo_url":"https://github.com/x/z","release_filename":"Z.pak.zip","platforms":["tg5040"],"disabled":true},
			{"name":"Secret","version":"1.0","type":"TOOL","description":"x",
			 "repo_url":"https://github.com/x/e","release_filename":"E.pak.zip","platforms":["tg5040"],"experimental":true},
			{"name":"Dolphin","version":"1.0","type":"EMU","description":"x",
			 "repo_url":"https://github.com/x/d","release_filename":"D.pak.zip","platforms":["tg5040"]},
			{"name":"No Asset","version":"1.0","type":"TOOL","description":"x",
			 "repo_url":"https://github.com/x/n","release_filename":"","platforms":["tg5040"]}
		]
	}`)
	items, err := pkgNextUIPakItems(raw, "tg5040")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pkgParseCatalog(mustMerge(t, []byte(`[]`), items))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("offered %d paks: %+v", len(entries), entries)
	}
	ssh := entries[1]
	if ssh.Pkg.Name != "SSH Server" {
		t.Fatalf("second pak is %q", ssh.Pkg.Name)
	}
	want := "https://github.com/josegonzalez/minui-dropbear-server-pak/releases/download/0.9.0/SSH.Server.pak.zip"
	if ssh.Pkg.Download != want {
		t.Errorf("download = %q, want %q", ssh.Pkg.Download, want)
	}
	if ssh.Pkg.Version != "0.9.0" || ssh.Pkg.Author != "josegonzalez" {
		t.Errorf("version/author = %q/%q", ssh.Pkg.Version, ssh.Pkg.Author)
	}
	if ssh.Extra.Category != pkgNextUIShelf {
		t.Errorf("category = %q", ssh.Extra.Category)
	}
	if !strings.Contains(ssh.Extra.Changelog, "Fixes the key file") {
		t.Errorf("changelog = %q", ssh.Extra.Changelog)
	}
	if id, title, _ := pkgCategoryFor(ssh); id != "x:nextui paks" || title != "NextUI Paks" {
		t.Errorf("shelf = %q %q", id, title)
	}
}

// A repository URL written any of the usual ways still gives the release
// asset's URL; a missing piece gives no URL at all.
func TestPkgNextUIPakDownloadNormalisesRepoURL(t *testing.T) {
	cases := []struct{ repo, want string }{
		{"https://github.com/x/y", "https://github.com/x/y/releases/download/1.0/Y.pak.zip"},
		{"https://github.com/x/y/", "https://github.com/x/y/releases/download/1.0/Y.pak.zip"},
		{"https://github.com/x/y.git", "https://github.com/x/y/releases/download/1.0/Y.pak.zip"},
		{"github.com/x/y", "https://github.com/x/y/releases/download/1.0/Y.pak.zip"},
	}
	for _, c := range cases {
		if got := pkgNextUIPakDownload(c.repo, "1.0", "Y.pak.zip"); got != c.want {
			t.Errorf("%q → %q, want %q", c.repo, got, c.want)
		}
	}
	for _, missing := range [][3]string{{"", "1.0", "Y.zip"}, {"https://github.com/x/y", "", "Y.zip"}, {"https://github.com/x/y", "1.0", ""}} {
		if got := pkgNextUIPakDownload(missing[0], missing[1], missing[2]); got != "" {
			t.Errorf("%q → %q, want none", missing, got)
		}
	}
}

// The merged list is one valid registry: the registry's own entries survive and
// the paks come after them.
func TestPkgMergeCatalogKeepsRegistryEntries(t *testing.T) {
	registry := []byte(`[{"name":"Calculator","download":"https://example.com/c.zip"}]`)
	paks := []byte(`{"paks":[{"name":"SSH Server","version":"0.9.0","type":"TOOL","description":"x",
		"repo_url":"https://github.com/x/y","release_filename":"SSH.Server.pak.zip","platforms":["tg5040"]}]}`)
	items, err := pkgNextUIPakItems(paks, "tg5040")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pkgParseCatalog(mustMerge(t, registry, items))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Pkg.Name != "Calculator" || entries[1].Pkg.Name != "SSH Server" {
		t.Fatalf("merged entries: %+v", entries)
	}
}

// A storefront that is not the expected object is an error the caller can log
// and carry on from, not a panic.
func TestPkgNextUIPakItemsRejectsGarbage(t *testing.T) {
	if _, err := pkgNextUIPakItems([]byte(`{"paks": "nope"}`), "tg5040"); err == nil {
		t.Fatal("accepted a storefront with a string where the list belongs")
	}
}

func mustMerge(t *testing.T, registry []byte, items []json.RawMessage) []byte {
	t.Helper()
	merged, err := pkgMergeCatalog(registry, items)
	if err != nil {
		t.Fatal(err)
	}
	return merged
}
