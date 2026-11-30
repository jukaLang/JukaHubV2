// Command i18n-gaps reports which interface strings a language catalogue does
// not translate, checks the catalogues for defects, and can write a starter
// file for a translator to fill in.
//
// There is no en.json: the source strings live in the Go UI code. The union
// of the shipped catalogues is used as the list of strings worth translating,
// so a key nobody has translated yet does not appear in the report. A
// catalogue part (i18n/<code>.tour.json, which i18n.go merges into the
// language) counts as part of its language.
//
// A gap is not a build failure: translation is a person's work. A malformed
// catalogue is, because the player silently drops the entry and shows English:
// a duplicate key, an empty value, a "language" that disagrees with the file
// name, or a translation whose placeholders do not match its key's. -strict
// also fails on gaps, for a language a release promises is complete.
//
// Run it from the player folder, or from the repository root with -dir:
//
//	cd player && go run ./tools/i18n-gaps
//	cd player && go run ./tools/i18n-gaps -out i18n/gaps
//	go run ./player/tools/i18n-gaps -dir player/i18n -strict
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

type catalogue struct {
	Language string            `json:"language"`
	Name     string            `json:"name"`
	Strings  map[string]string `json:"strings"`
}

// report is what the folder's catalogues say and what is wrong with them.
type report struct {
	strings  map[string]map[string]string // language -> key -> translated value
	corpus   map[string]bool              // every key any language translates
	problems []string                     // defects; a missing key is not one
}

// readCatalogues reads every catalogue and catalogue part in dir. A part is
// named <code>.<part>.json and belongs to <code>, as the player merges it.
func readCatalogues(dir string) (report, error) {
	r := report{
		strings: map[string]map[string]string{},
		corpus:  map[string]bool{},
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return r, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	// The main file first, then its parts: the loader lets the main file win a
	// key both name (uiMergeCatalogParts in i18n.go), and the report must count
	// the value the screen actually shows.
	sort.Slice(names, func(i, j int) bool {
		pi, pj := isPartName(names[i]), isPartName(names[j])
		if pi != pj {
			return !pi
		}
		return names[i] < names[j]
	})
	mainCodes := map[string]bool{}
	for _, name := range names {
		part := isPartName(name)
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			r.problems = append(r.problems, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		code := name
		if i := strings.IndexByte(code, '.'); i >= 0 {
			code = code[:i]
		}
		// A part is merged into its language's main file, which the player
		// loads first: without one it is never read, however well formed.
		if part && !mainCodes[code] {
			r.problems = append(r.problems, fmt.Sprintf("%s: no %s.json (the player never loads the part)", name, code))
			continue
		}
		if !part {
			mainCodes[code] = true
		}
		var cat catalogue
		if err := json.Unmarshal(data, &cat); err != nil {
			r.problems = append(r.problems, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		if cat.Language != "" && cat.Language != code {
			r.problems = append(r.problems, fmt.Sprintf("%s: \"language\" is %q, want %q", name, cat.Language, code))
		}
		if cat.Strings == nil {
			r.problems = append(r.problems, fmt.Sprintf("%s: no \"strings\" object", name))
			continue
		}
		// encoding/json keeps the last of two identical keys without a word;
		// the player would show the second and the first would be lost.
		if dups, err := duplicateKeys(data); err != nil {
			r.problems = append(r.problems, fmt.Sprintf("%s: %v", name, err))
		} else {
			for _, key := range dups {
				r.problems = append(r.problems, fmt.Sprintf("%s: duplicate key %q", name, key))
			}
		}
		if r.strings[code] == nil {
			r.strings[code] = map[string]string{}
		}
		for key, value := range cat.Strings {
			if strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
				r.problems = append(r.problems, fmt.Sprintf("%s: %q has an empty value (the player drops it)", name, key))
				continue
			}
			if !samePlaceholders(key, value) {
				r.problems = append(r.problems, fmt.Sprintf(
					"%s: %q -> %q names different placeholders (the player drops it)", name, key, value))
				continue
			}
			if part {
				if _, ok := r.strings[code][key]; ok {
					// The main file wins: exact keys are only filled when
					// missing, and a pattern both name has the same literal
					// length, so the stable sort the loader applies after
					// appending the part keeps the main one first (i18n.go).
					continue
				}
			}
			r.strings[code][key] = value
			r.corpus[key] = true
		}
	}
	sort.Strings(r.problems)
	return r, nil
}

// isPartName reports whether a catalogue file is a part (`<code>.<part>.json`,
// merged into `<code>.json` by the player) rather than a language's main file.
func isPartName(name string) bool {
	return strings.Contains(strings.TrimSuffix(name, ".json"), ".")
}

// duplicateKeys lists the keys repeated inside a catalogue's "strings" object.
func duplicateKeys(data []byte) ([]string, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, err
	}
	raw, ok := top["strings"]
	if !ok {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil { // the opening '{'
		return nil, err
	}
	seen := map[string]bool{}
	var dups []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("\"strings\" is not an object")
		}
		if seen[key] {
			dups = append(dups, key)
		}
		seen[key] = true
		var discard json.RawMessage
		if err := dec.Decode(&discard); err != nil {
			return nil, err
		}
	}
	return dups, nil
}

// placeholders lists a string's placeholder letters in order, the way the
// player reads them (%d, %s, %[n]s and %%, i18n.go's uiPlaceholders).
func placeholders(s string) []byte {
	var out []byte
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		switch c := s[i+1]; c {
		case 'd', 's':
			out = append(out, c)
			i++
		case '%':
			i++
		case '[':
			if i+4 < len(s) && s[i+3] == ']' && (s[i+4] == 'd' || s[i+4] == 's') {
				out = append(out, s[i+4])
				i += 4
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func samePlaceholders(key, value string) bool {
	a, b := placeholders(key), placeholders(value)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// sameEverywhere are the words that are the same in every shipped language
// (product names, protocols, acronyms): a value equal to its key is not a gap.
var sameEverywhere = map[string]bool{
	"Wi-Fi": true, "WiFi": true, "Bluetooth": true, "USB": true, "HDMI": true,
	"OK": true, "YouTube": true, "TV": true, "SD": true, "IP": true, "DNS": true,
	"FTP": true, "SSH": true, "SFTP": true, "PS4": true, "PS5": true, "NFC": true,
	"HDR": true, "LED": true, "RGB": true, "CPU": true, "GPU": true, "RAM": true,
	"ROM": true, "BIOS": true, "PDF": true, "EPUB": true, "MP3": true, "MP4": true,
	"VPN": true, "VNC": true, "QR": true, "GPS": true, "NTP": true, "MTP": true,
	"SMB": true, "NAS": true, "DLNA": true, "ISP": true, "MAC": true, "FPS": true,
	"AI": true, "MIDI": true, "DSD": true,
}

// leftInEnglish reports a value copied from its key unchanged, ignoring the
// words that are the same everywhere and acronyms ("N64", "CHIP-8").
func leftInEnglish(key, value string) bool {
	if value != key || sameEverywhere[value] {
		return false
	}
	return strings.IndexFunc(value, unicode.IsLower) >= 0
}

// languages lists the catalogue codes, sorted.
func (r report) languages() []string {
	codes := make([]string, 0, len(r.strings))
	for code := range r.strings {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes
}

// missing lists the corpus keys the language does not translate.
func (r report) missing(code string) []string {
	var out []string
	for key := range r.corpus {
		if _, ok := r.strings[code][key]; !ok {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// english lists the keys the language left as they were written.
func (r report) english(code string) []string {
	var out []string
	for key, value := range r.strings[code] {
		if leftInEnglish(key, value) {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// starter is a file a translator can fill in: every missing key with an
// empty value, in one place.
func starter(code string, keys []string) []byte {
	lines := []string{"{", `  "language": "` + code + `",`, `  "strings": {`}
	for i, key := range keys {
		encoded, _ := json.Marshal(key)
		comma := ","
		if i == len(keys)-1 {
			comma = ""
		}
		lines = append(lines, "    "+string(encoded)+": \"\""+comma)
	}
	lines = append(lines, "  }", "}", "")
	return []byte(strings.Join(lines, "\n"))
}

func human(n int) string {
	if n == 1 {
		return "1 string"
	}
	return fmt.Sprintf("%d strings", n)
}

func main() {
	dir := flag.String("dir", "player/i18n", "folder with the language catalogues")
	out := flag.String("out", "", "write starter files for missing keys to this folder")
	strict := flag.Bool("strict", false, "fail when a language has missing strings")
	examples := flag.Int("examples", 3, "strings to name per language (0 for counts only)")
	quiet := flag.Bool("quiet", false, "print the table only")
	flag.Parse()

	r, err := readCatalogues(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "i18n-gaps:", err)
		os.Exit(1)
	}
	if len(r.strings) == 0 {
		fmt.Fprintf(os.Stderr, "i18n-gaps: no catalogues in %s\n", *dir)
		os.Exit(1)
	}

	fmt.Printf("i18n-gaps: %d languages, %s in the corpus\n", len(r.strings), human(len(r.corpus)))
	gaps := 0
	for _, code := range r.languages() {
		missing := r.missing(code)
		english := r.english(code)
		gaps += len(missing) + len(english)
		share := 100.0
		if len(r.corpus) > 0 {
			share = 100.0 * float64(len(r.strings[code])) / float64(len(r.corpus))
		}
		fmt.Printf("  %-6s %5d translated %4d missing %4d left in English  %5.1f%%\n",
			code, len(r.strings[code]), len(missing), len(english), share)
		if *quiet || *examples <= 0 {
			continue
		}
		if len(missing) > 0 {
			fmt.Printf("         missing: %s\n", quoted(missing, *examples))
		}
		if len(english) > 0 {
			fmt.Printf("         English: %s\n", quoted(english, *examples))
		}
		if *out != "" {
			if err := os.MkdirAll(*out, 0o755); err != nil {
				fmt.Fprintln(os.Stderr, "i18n-gaps:", err)
				os.Exit(1)
			}
			path := filepath.Join(*out, code+".missing.json")
			if err := os.WriteFile(path, starter(code, missing), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, "i18n-gaps:", err)
				os.Exit(1)
			}
		}
	}

	if len(r.problems) > 0 {
		fmt.Printf("i18n-gaps: %d problem(s) in the catalogues\n", len(r.problems))
		for _, problem := range r.problems {
			fmt.Println("  " + problem)
		}
		os.Exit(1)
	}
	if *strict && gaps > 0 {
		fmt.Printf("i18n-gaps: -strict: %d untranslated strings\n", gaps)
		os.Exit(1)
	}
	fmt.Println("i18n-gaps: the catalogues are well formed")
}

// quoted names the first n keys, JSON-quoted, for one line of the report.
func quoted(keys []string, n int) string {
	if n > len(keys) {
		n = len(keys)
	}
	out := make([]string, 0, n)
	for _, key := range keys[:n] {
		encoded, _ := json.Marshal(key)
		out = append(out, string(encoded))
	}
	return strings.Join(out, ", ")
}
