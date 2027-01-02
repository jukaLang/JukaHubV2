package main

// antivirus.go — the Antivirus app's engine: definitions, scanning and
// quarantine. The screen is antivirus_ui.go.
//
// Definitions are a JSON file: a version, a date and a list of signatures.
// A signature matches a file by its whole-file SHA-256, a literal byte
// pattern, hex bytes, or several literal strings that must all appear. The
// built-in definitions are embedded so scanning works offline out of the box;
// "Check for updates" fetches the latest definitions from this repository
// (raw.githubusercontent.com, an approved download host) and saves them under
// JukaHub's data folder once they validate and carry a newer version.
//
// Scanning walks the chosen folders on a goroutine, streams each file through
// the matcher (never loading a whole file into memory) and records one threat
// per matching file. ZIP/APK/JAR archives are opened and their entries are
// scanned too, within strict size and count caps. Nothing is changed or removed
// by a scan; quarantining a threat is a separate, explicit action that moves
// the file into data/antivirus/quarantine with a small note beside it.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	avDefinitionsFormat    = "jukahub-antivirus"
	avDefinitionsMaxBytes  = 12 << 20
	avMaxFileBytes         = 64 << 20
	avMaxArchiveBytes      = 256 << 20
	avMaxArchiveEntryBytes = 16 << 20
	avMaxArchiveTotalBytes = 64 << 20
	avMaxArchiveEntries    = 512
	avMaxArchiveThreats    = 20
	avMaxScanFiles         = 200000
	avMaxThreats           = 500
	avChunkSize            = 256 << 10
	avUpdateTimeout        = 20 * time.Second
)

// avScanQuick and avScanFull are the two scan scopes.
const (
	avScanQuick = "quick"
	avScanFull  = "full"
)

// The update status tones the screen colours the hero and the row by.
const (
	avUpdateToneNone  = ""
	avUpdateToneBusy  = "busy"
	avUpdateToneGood  = "good"
	avUpdateToneWarn  = "warn"
	avUpdateToneError = "error"
)

// avDefinitionsURL is where "Check for updates" reads the published
// definitions. It lives in this repository beside the app, so a newer file on
// main reaches every device that checks.
var avDefinitionsURL = "https://raw.githubusercontent.com/romainmarcoux/malicious-hash/main/full-hash-sha256-aa.txt"

// avHTTPClient builds the client the update check uses. It is a variable so a
// test can point it at its own TLS server; production uses the same allowlisted
// client as Patch.
var avHTTPClient = newPatchClient

// avDataDirOverride points the definitions and quarantine somewhere else in
// tests; production uses JukaHub's data folder.
var avDataDirOverride string

//go:embed antivirus/definitions.json
var avBuiltinDefinitionsJSON []byte

// avSignature is one definition. Every matcher a signature carries must match
// for a content signature; SHA256 is checked on its own (a file matches when
// its hash is listed). Extensions, when present, limit which files it is tried
// against.
type avSignature struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Severity    string   `json:"severity,omitempty"`
	Description string   `json:"description,omitempty"`
	SHA256      string   `json:"sha256,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Hex         string   `json:"hex,omitempty"`
	All         []string `json:"all,omitempty"`
	Extensions  []string `json:"extensions,omitempty"`
}

// avDefinitionFile is the JSON document on disk and online.
type avDefinitionFile struct {
	Format     string        `json:"format"`
	Version    int           `json:"version"`
	Updated    string        `json:"updated,omitempty"`
	Signatures []avSignature `json:"signatures"`
}

type avNeedle struct {
	data []byte
	fold bool
}

type avSig struct {
	id          string
	name        string
	severity    string
	description string
	sha256      string
	needles     []avNeedle
	exts        map[string]bool
	index       int
}

func (s *avSig) appliesTo(name string) bool {
	if len(s.exts) == 0 {
		return true
	}
	return s.exts[avFileExt(name)]
}

// avCompiledDefs is a validated definitions document ready to scan with. It
// is immutable once built and swapped in whole, so a running scan keeps the
// definitions it started with.
type avCompiledDefs struct {
	Format     string
	Version    int
	Updated    string
	Source     string
	Signatures []avSignature
	sigs       []avSig
	hashIndex  map[string]int
	maxNeedle  int
	hasFold    bool
	// hashList holds a downloaded SHA-256 list beside the built-in
	// signatures. It is a plain set because the list has over a hundred
	// thousand entries, far too many to keep as signatures.
	hashList map[[32]byte]struct{}
}

// count is how many signatures and listed hashes the definitions hold.
func (d *avCompiledDefs) count() int {
	return len(d.Signatures) + len(d.hashList)
}

// avThreat is one file that matched a signature.
type avThreat struct {
	Path           string
	Name           string
	SignatureID    string
	Severity       string
	Description    string
	Size           int64
	ModTime        time.Time
	Archive        string
	Quarantined    bool
	Quarantining   bool
	QuarantinePath string
}

// avScan is the scan on screen: what is running, how far it got and what it
// found. Guarded by avState.mu.
type avScan struct {
	running   bool
	done      bool
	canceled  bool
	mode      string
	started   time.Time
	finished  time.Time
	total     int64
	scanned   int64
	skipped   int64
	bytes     int64
	truncated bool
	current   string
	threats   []avThreat
}

// avSnapshotData is a copy of the engine's state for the screen to draw.
type avSnapshotData struct {
	defsVersion int
	defsCount   int
	defsUpdated string
	defsSource  string
	updating    bool
	updateMsg   string
	updateTone  string
	scan        avScan
}

var avState struct {
	mu         sync.Mutex
	defs       *avCompiledDefs
	updating   bool
	updateMsg  string
	updateTone string
	scan       avScan
	cancel     context.CancelFunc
	gen        uint64
}

// ── Definitions ───────────────────────────────────────────────────────────

func avDataDir() string {
	if strings.TrimSpace(avDataDirOverride) != "" {
		return avDataDirOverride
	}
	if data, err := P().DataDir(); err == nil && strings.TrimSpace(data) != "" {
		return filepath.Join(data, "antivirus")
	}
	return "antivirus"
}

func avDefinitionsPath() string { return filepath.Join(avDataDir(), "definitions.json") }
func avQuarantineDir() string   { return filepath.Join(avDataDir(), "quarantine") }

func avIsSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// avParseDefinitions validates and normalizes a definitions document. A file
// that fails validation is never saved or used.
func avParseDefinitions(data []byte) (avDefinitionFile, error) {
	var doc avDefinitionFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return avDefinitionFile{}, fmt.Errorf("the definitions file is not valid JSON: %w", err)
	}
	if strings.TrimSpace(doc.Format) != avDefinitionsFormat {
		return avDefinitionFile{}, errors.New("not a JukaHub antivirus definitions file")
	}
	if doc.Version <= 0 {
		return avDefinitionFile{}, errors.New("the definitions file has no version")
	}
	doc.Updated = strings.TrimSpace(doc.Updated)
	if len(doc.Updated) > 40 {
		return avDefinitionFile{}, errors.New("the definitions date is too long")
	}
	if len(doc.Signatures) == 0 {
		return avDefinitionFile{}, errors.New("the definitions file has no signatures")
	}
	if len(doc.Signatures) > 5000 {
		return avDefinitionFile{}, errors.New("the definitions file has too many signatures")
	}
	seen := make(map[string]bool, len(doc.Signatures))
	for i := range doc.Signatures {
		s := &doc.Signatures[i]
		s.ID = strings.TrimSpace(s.ID)
		if s.ID == "" || len(s.ID) > 64 {
			return avDefinitionFile{}, fmt.Errorf("signature %d has no valid id", i+1)
		}
		if seen[s.ID] {
			return avDefinitionFile{}, fmt.Errorf("signature %q is listed twice", s.ID)
		}
		seen[s.ID] = true
		s.Name = strings.TrimSpace(s.Name)
		if s.Name == "" {
			s.Name = s.ID
		}
		if len(s.Name) > 80 {
			return avDefinitionFile{}, fmt.Errorf("signature %q has a name that is too long", s.ID)
		}
		s.Severity = strings.ToLower(strings.TrimSpace(s.Severity))
		if s.Severity == "" {
			s.Severity = "medium"
		}
		switch s.Severity {
		case "low", "medium", "high", "critical":
		default:
			return avDefinitionFile{}, fmt.Errorf("signature %q has an unknown severity %q", s.ID, s.Severity)
		}
		s.Description = strings.TrimSpace(s.Description)
		if len(s.Description) > 400 {
			return avDefinitionFile{}, fmt.Errorf("signature %q has a description that is too long", s.ID)
		}
		s.SHA256 = strings.ToLower(strings.TrimSpace(s.SHA256))
		if s.SHA256 != "" && !avIsSHA256Hex(s.SHA256) {
			return avDefinitionFile{}, fmt.Errorf("signature %q has an invalid SHA-256", s.ID)
		}
		if len(s.Pattern) > 4096 {
			return avDefinitionFile{}, fmt.Errorf("signature %q has a pattern that is too long", s.ID)
		}
		s.Hex = strings.ToLower(strings.TrimSpace(s.Hex))
		if s.Hex != "" {
			if len(s.Hex) > 8192 || len(s.Hex)%2 != 0 {
				return avDefinitionFile{}, fmt.Errorf("signature %q has invalid hex bytes", s.ID)
			}
			if _, err := hex.DecodeString(s.Hex); err != nil {
				return avDefinitionFile{}, fmt.Errorf("signature %q has invalid hex bytes", s.ID)
			}
		}
		if len(s.All) > 8 {
			return avDefinitionFile{}, fmt.Errorf("signature %q has too many required strings", s.ID)
		}
		for _, part := range s.All {
			if part == "" || len(part) > 4096 {
				return avDefinitionFile{}, fmt.Errorf("signature %q has an invalid required string", s.ID)
			}
		}
		if s.SHA256 == "" && s.Pattern == "" && s.Hex == "" && len(s.All) == 0 {
			return avDefinitionFile{}, fmt.Errorf("signature %q has nothing to match", s.ID)
		}
		if len(s.Extensions) > 32 {
			return avDefinitionFile{}, fmt.Errorf("signature %q lists too many extensions", s.ID)
		}
		for j, ext := range s.Extensions {
			ext = strings.ToLower(strings.TrimSpace(ext))
			ext = strings.TrimPrefix(ext, ".")
			if ext == "" || len(ext) > 16 || strings.ContainsAny(ext, `/\`) {
				return avDefinitionFile{}, fmt.Errorf("signature %q has an invalid extension", s.ID)
			}
			s.Extensions[j] = ext
		}
	}
	return doc, nil
}

// avCompile builds the matcher from a validated document.
func avCompile(doc avDefinitionFile, source string) *avCompiledDefs {
	d := &avCompiledDefs{
		Format:     doc.Format,
		Version:    doc.Version,
		Updated:    doc.Updated,
		Source:     source,
		Signatures: append([]avSignature(nil), doc.Signatures...),
		hashIndex:  make(map[string]int),
	}
	for i, s := range doc.Signatures {
		sig := avSig{
			id: s.ID, name: s.Name, severity: s.Severity, description: s.Description,
			sha256: s.SHA256, index: i,
		}
		if len(s.Extensions) > 0 {
			sig.exts = make(map[string]bool, len(s.Extensions))
			for _, ext := range s.Extensions {
				sig.exts[ext] = true
			}
		}
		if s.Pattern != "" {
			b := []byte(s.Pattern)
			avASCIIToLower(b)
			sig.needles = append(sig.needles, avNeedle{data: b, fold: true})
			if len(b) > d.maxNeedle {
				d.maxNeedle = len(b)
			}
			d.hasFold = true
		}
		if s.Hex != "" {
			if b, err := hex.DecodeString(s.Hex); err == nil && len(b) > 0 {
				sig.needles = append(sig.needles, avNeedle{data: b})
				if len(b) > d.maxNeedle {
					d.maxNeedle = len(b)
				}
			}
		}
		for _, part := range s.All {
			b := []byte(part)
			avASCIIToLower(b)
			sig.needles = append(sig.needles, avNeedle{data: b, fold: true})
			if len(b) > d.maxNeedle {
				d.maxNeedle = len(b)
			}
			d.hasFold = true
		}
		d.sigs = append(d.sigs, sig)
		if sig.sha256 != "" {
			if _, exists := d.hashIndex[sig.sha256]; !exists {
				d.hashIndex[sig.sha256] = len(d.sigs) - 1
			}
		}
	}
	return d
}

func avCompileSafe(data []byte, source string) *avCompiledDefs {
	doc, err := avParseDefinitions(data)
	if err != nil {
		logWarn("antivirus", "ignoring %s definitions: %v", source, err)
		return &avCompiledDefs{Format: avDefinitionsFormat, Source: source, hashIndex: map[string]int{}}
	}
	return avCompile(doc, source)
}

// avLoadDefsLocked reads the saved definitions when they are valid and at
// least as new as the built-in ones; otherwise the embedded copy is used.
func avLoadDefsLocked() *avCompiledDefs {
	builtin := avCompileSafe(avBuiltinDefinitionsJSON, "Built-in")
	data, err := os.ReadFile(avDefinitionsPath())
	if err != nil {
		return builtin
	}
	if !avIsJSONDocument(data) {
		listed, err := avCompileHashList(data)
		if err != nil {
			logWarn("antivirus", "ignoring the saved hash list: %v", err)
			return builtin
		}
		if info, serr := os.Stat(avDefinitionsPath()); serr == nil {
			listed.Updated = info.ModTime().UTC().Format("2006-01-02")
		}
		return listed
	}
	local, err := avParseDefinitions(data)
	if err != nil {
		logWarn("antivirus", "ignoring the saved definitions: %v", err)
		return builtin
	}
	if local.Version < builtin.Version {
		return builtin
	}
	return avCompile(local, "Downloaded")
}

func avEnsureLoaded() *avCompiledDefs {
	avState.mu.Lock()
	defer avState.mu.Unlock()
	if avState.defs == nil {
		avState.defs = avLoadDefsLocked()
	}
	return avState.defs
}

func avGetSnapshot() avSnapshotData {
	defs := avEnsureLoaded()
	avState.mu.Lock()
	defer avState.mu.Unlock()
	snap := avSnapshotData{
		defsVersion: defs.Version,
		defsCount:   defs.count(),
		defsUpdated: defs.Updated,
		defsSource:  defs.Source,
		updating:    avState.updating,
		updateMsg:   avState.updateMsg,
		updateTone:  avState.updateTone,
		scan:        avState.scan,
	}
	if len(avState.scan.threats) > 0 {
		snap.scan.threats = append([]avThreat(nil), avState.scan.threats...)
	}
	return snap
}

func avSaveDefinitions(data []byte) error {
	if err := os.MkdirAll(avDataDir(), 0o755); err != nil {
		return err
	}
	return AtomicWrite(avDefinitionsPath(), data, 0o644)
}

type avRemoteDefinitions struct {
	defs *avCompiledDefs
	data []byte
}

// avIsJSONDocument tells a definitions document from a plain hash list.
func avIsJSONDocument(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

// avCompileHashList reads a list with one SHA-256 per line and adds it to the
// built-in signatures, so the downloaded list never takes any of them away.
func avCompileHashList(data []byte) (*avCompiledDefs, error) {
	hashes := make(map[[32]byte]struct{}, bytes.Count(data, []byte("\n"))+1)
	for rest := data; len(rest) > 0; {
		var line []byte
		line, rest, _ = bytes.Cut(rest, []byte("\n"))
		line = bytes.TrimSpace(line)
		var h [32]byte
		if len(line) != hex.EncodedLen(len(h)) {
			continue
		}
		if _, err := hex.Decode(h[:], line); err != nil {
			continue
		}
		hashes[h] = struct{}{}
	}
	if len(hashes) == 0 {
		return nil, errors.New("the hash list has no valid SHA-256 entries")
	}
	d := avCompileSafe(avBuiltinDefinitionsJSON, "Downloaded")
	d.hashList = hashes
	return d, nil
}

// avSameHashList reports whether two definitions carry the same listed hashes.
func avSameHashList(a, b *avCompiledDefs) bool {
	if len(a.hashList) != len(b.hashList) {
		return false
	}
	for h := range a.hashList {
		if _, ok := b.hashList[h]; !ok {
			return false
		}
	}
	return true
}

// avFetchRemoteDefinitions downloads and validates a definitions document or
// hash list. The URL goes through the same allowlist, size cap and retry
// policy as every other JukaHub download.
func avFetchRemoteDefinitions(ctx context.Context, client *http.Client, rawURL string) (avRemoteDefinitions, error) {
	data, err := fetchBounded(ctx, client, rawURL, avDefinitionsMaxBytes)
	if err != nil {
		return avRemoteDefinitions{}, err
	}
	if !avIsJSONDocument(data) {
		defs, err := avCompileHashList(data)
		if err != nil {
			return avRemoteDefinitions{}, err
		}
		defs.Updated = time.Now().UTC().Format("2006-01-02")
		return avRemoteDefinitions{defs: defs, data: data}, nil
	}
	doc, err := avParseDefinitions(data)
	if err != nil {
		return avRemoteDefinitions{}, err
	}
	return avRemoteDefinitions{defs: avCompile(doc, "Downloaded"), data: data}, nil
}

func avFriendlyUpdateError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "The definitions server did not answer in time"
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "HTTP 404"):
		return "No definitions file was found online (404)"
	case strings.Contains(s, "HTTP 403") || strings.Contains(s, "rate limit"):
		return "The definitions server is busy — try again later"
	case strings.Contains(s, "HTTP "):
		return "The definitions server answered: " + firstLine(s)
	case strings.Contains(s, "definitions") || strings.Contains(s, "signature"):
		return firstLine(s)
	case strings.Contains(s, "not on the approved"):
		return "The definitions link is not allowed"
	default:
		return "Could not reach the definitions server — check the connection"
	}
}

// avCheckUpdates starts the update check on a goroutine. It reports false when
// a check is already running.
func avCheckUpdates() bool {
	avEnsureLoaded()
	avState.mu.Lock()
	if avState.updating {
		avState.mu.Unlock()
		return false
	}
	avState.updating = true
	avState.updateMsg = "Checking for updates…"
	avState.updateTone = avUpdateToneBusy
	avState.mu.Unlock()
	frameMarkDirty()
	go avUpdateWork()
	return true
}

func avUpdateWork() {
	ctx, cancel := context.WithTimeout(context.Background(), avUpdateTimeout)
	defer cancel()
	res, err := avFetchRemoteDefinitions(ctx, avHTTPClient(), avDefinitionsURL)
	if err != nil {
		msg := avFriendlyUpdateError(err)
		avState.mu.Lock()
		avState.updating = false
		avState.updateMsg = msg
		avState.updateTone = avUpdateToneError
		avState.mu.Unlock()
		frameMarkDirty()
		tbxPost(func() { ShowToast("Could not check for updates: "+msg, ToastKindError) })
		return
	}
	cur := avEnsureLoaded()
	upToDate := res.defs.Version <= cur.Version
	if res.defs.hashList != nil {
		upToDate = avSameHashList(res.defs, cur)
	}
	if upToDate {
		msg := fmt.Sprintf("Definitions are up to date (v%d)", cur.Version)
		avState.mu.Lock()
		avState.updating = false
		avState.updateMsg = msg
		avState.updateTone = avUpdateToneGood
		avState.mu.Unlock()
		frameMarkDirty()
		tbxPost(func() { ShowToast("Antivirus definitions are up to date", ToastKindInfo) })
		return
	}
	if err := avSaveDefinitions(res.data); err != nil {
		msg := "Could not save the definitions: " + filesFriendlyError(err)
		avState.mu.Lock()
		avState.updating = false
		avState.updateMsg = msg
		avState.updateTone = avUpdateToneError
		avState.mu.Unlock()
		frameMarkDirty()
		tbxPost(func() { ShowToast(msg, ToastKindError) })
		return
	}
	compiled := res.defs
	msg := fmt.Sprintf("Updated to v%d · %d signatures", compiled.Version, compiled.count())
	avState.mu.Lock()
	avState.defs = compiled
	avState.updating = false
	avState.updateMsg = msg
	avState.updateTone = avUpdateToneGood
	avState.mu.Unlock()
	frameMarkDirty()
	tbxPost(func() {
		ShowToast(fmt.Sprintf("Antivirus definitions updated to v%d", compiled.Version), ToastKindSuccess)
	})
}

// ── Matching ──────────────────────────────────────────────────────────────

func avFileExt(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
}

func avSeverityRank(s string) int {
	switch strings.ToLower(s) {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	}
	return 0
}

func avASCIIToLower(b []byte) {
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
}

type avSigProgress struct {
	sig   *avSig
	found []bool
	left  int
}

// avScanStream streams r through the matcher once: the SHA-256 is computed
// over the whole stream and the literal/hex needles are matched with an
// overlap window so a pattern across two chunks is still found.
func avScanStream(r io.Reader, defs *avCompiledDefs, name string) (*avSig, string, int64, error) {
	if defs == nil {
		return nil, "", 0, nil
	}
	states := make([]avSigProgress, 0, len(defs.sigs))
	for i := range defs.sigs {
		s := &defs.sigs[i]
		if len(s.needles) == 0 || !s.appliesTo(name) {
			continue
		}
		states = append(states, avSigProgress{sig: s, found: make([]bool, len(s.needles)), left: len(s.needles)})
	}
	h := sha256.New()
	buf := make([]byte, avChunkSize)
	win := make([]byte, 0, avChunkSize+defs.maxNeedle)
	var tail []byte
	var low []byte
	var readBytes int64
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			h.Write(chunk)
			readBytes += int64(n)
			if len(states) > 0 {
				win = append(win[:0], tail...)
				win = append(win, chunk...)
				if defs.hasFold {
					low = append(low[:0], win...)
					avASCIIToLower(low)
				}
				for si := range states {
					st := &states[si]
					if st.left == 0 {
						continue
					}
					for ni := range st.sig.needles {
						if st.found[ni] {
							continue
						}
						nd := &st.sig.needles[ni]
						hay := win
						if nd.fold {
							hay = low
						}
						if bytes.Contains(hay, nd.data) {
							st.found[ni] = true
							st.left--
						}
					}
				}
				keep := defs.maxNeedle - 1
				if keep > 0 {
					if len(win) > keep {
						tail = append(tail[:0], win[len(win)-keep:]...)
					} else {
						tail = append(tail[:0], win...)
					}
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, "", readBytes, rerr
		}
	}
	sum := hex.EncodeToString(h.Sum(nil))
	var best *avSig
	bestRank := -1
	consider := func(s *avSig) {
		if s == nil || !s.appliesTo(name) {
			return
		}
		rank := avSeverityRank(s.severity)
		if best == nil || rank > bestRank || (rank == bestRank && s.index < best.index) {
			best, bestRank = s, rank
		}
	}
	if idx, ok := defs.hashIndex[sum]; ok {
		consider(&defs.sigs[idx])
	}
	var digest [32]byte
	h.Sum(digest[:0])
	if _, ok := defs.hashList[digest]; ok {
		consider(&avSig{
			id: "hash-" + sum[:12], name: "Known malware (SHA-256)", severity: "high",
			description: "Matched a hash from the open-source malicious-hash list.",
			sha256:      sum, index: len(defs.sigs),
		})
	}
	for i := range states {
		if states[i].left == 0 {
			consider(states[i].sig)
		}
	}
	return best, sum, readBytes, nil
}

func avIsArchiveExt(ext string) bool {
	switch ext {
	case "zip", "apk", "jar":
		return true
	}
	return false
}

// avScanArchive reads the entries of a ZIP, APK or JAR within strict caps and
// scans each one. ok is false when the file is not a readable archive, so the
// caller can fall back to scanning the raw bytes.
func avScanArchive(path string, info os.FileInfo, defs *avCompiledDefs) ([]avThreat, bool) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, false
	}
	defer zr.Close()
	var out []avThreat
	var total int64
	for i, f := range zr.File {
		if i >= avMaxArchiveEntries {
			break
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if f.UncompressedSize64 > avMaxArchiveEntryBytes {
			continue
		}
		total += int64(f.UncompressedSize64)
		if total > avMaxArchiveTotalBytes {
			break
		}
		cleanName := strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "/")
		base := filepath.Base(cleanName)
		if base == "" || base == "." || base == "/" || len(cleanName) > 512 {
			continue
		}
		if avSkipFileName(base) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(rc, avMaxArchiveEntryBytes+1))
		rc.Close()
		if rerr != nil || int64(len(data)) > avMaxArchiveEntryBytes {
			continue
		}
		sig, _, _, serr := avScanStream(bytes.NewReader(data), defs, base)
		if serr != nil || sig == nil {
			continue
		}
		mt := f.Modified
		if mt.IsZero() {
			mt = info.ModTime()
		}
		out = append(out, avThreat{
			Path:        path + "!" + cleanName,
			Name:        sig.name,
			SignatureID: sig.id,
			Severity:    sig.severity,
			Description: sig.description,
			Size:        int64(len(data)),
			ModTime:     mt,
			Archive:     path,
		})
		if len(out) >= avMaxArchiveThreats {
			break
		}
	}
	return out, true
}

func avScanPath(path string, info os.FileInfo, defs *avCompiledDefs) []avThreat {
	ext := avFileExt(path)
	if avIsArchiveExt(ext) && info.Size() <= avMaxArchiveBytes {
		if out, ok := avScanArchive(path, info, defs); ok {
			return out
		}
	}
	if info.Size() > avMaxFileBytes {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sig, _, _, err := avScanStream(f, defs, filepath.Base(path))
	if err != nil || sig == nil {
		return nil
	}
	return []avThreat{{
		Path:        path,
		Name:        sig.name,
		SignatureID: sig.id,
		Severity:    sig.severity,
		Description: sig.description,
		Size:        info.Size(),
		ModTime:     info.ModTime(),
	}}
}

// ── Where to scan ─────────────────────────────────────────────────────────

var avSkipExt = map[string]bool{
	// Video
	"mp4": true, "mkv": true, "avi": true, "mov": true, "wmv": true, "flv": true,
	"webm": true, "m4v": true, "mpg": true, "mpeg": true, "m2ts": true,
	// Audio
	"mp3": true, "flac": true, "ogg": true, "opus": true, "wav": true, "m4a": true,
	"aac": true, "wma": true, "mid": true, "midi": true,
	// Pictures
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true, "bmp": true,
	"tif": true, "tiff": true, "ico": true, "heic": true, "heif": true, "avif": true,
	// Discs and ROMs
	"iso": true, "chd": true, "img": true, "ccd": true, "sub": true, "mds": true,
	"nrg": true, "cue": true, "m3u": true, "m3u8": true, "nes": true, "snes": true,
	"sfc": true, "gb": true, "gbc": true, "gba": true, "nds": true, "n64": true,
	"z64": true, "v64": true, "pce": true, "gen": true, "smd": true, "32x": true,
	"gg": true, "sms": true, "lnx": true, "ngp": true, "ws": true, "wsc": true,
	"a26": true, "a52": true, "a78": true, "col": true, "vec": true, "vb": true,
	"3ds": true, "cia": true, "nsp": true, "xci": true, "wbfs": true, "wad": true,
	"rvz": true, "gcm": true, "cso": true, "pbp": true,
	// Archives that are not opened (zip, apk and jar are scanned inside)
	"7z": true, "rar": true, "tar": true, "gz": true, "bz2": true, "xz": true,
	"zst": true, "lz4": true, "cab": true,
	// Fonts
	"ttf": true, "otf": true, "woff": true, "woff2": true,
}

var avSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "__pycache__": true,
	".cache": true, "cache": true, "cache_data": true, "code cache": true,
	"gpucache": true, "shadercache": true, "dawncache": true,
	"dawn_graphite_cache": true, "dawn_webgpu_cache": true,
	"service worker": true, "cachestorage": true,
	"roms": true, "bios": true, "saves": true,
	"system volume information": true, "$recycle.bin": true,
}

func avSkipFileName(name string) bool {
	return avSkipExt[avFileExt(name)]
}

func avSkipDirName(name string) bool {
	return avSkipDirs[strings.ToLower(strings.TrimSpace(name))]
}

func avSamePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// avPathWithin reports whether child is parent itself or below it.
func avPathWithin(child, parent string) bool {
	c, p := filepath.Clean(child), filepath.Clean(parent)
	if avSamePath(c, p) {
		return true
	}
	if runtime.GOOS == "windows" {
		c, p = strings.ToLower(c), strings.ToLower(p)
	}
	rel, err := filepath.Rel(p, c)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func avHomeDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return strings.TrimSpace(home)
	}
	return ""
}

func avCardRoot() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	if root := strings.TrimSpace(fileServerCardRoot()); root != "" {
		return root
	}
	return strings.TrimSpace(defaultTrimuiSDRoot())
}

func avCleanRoots(roots []string) []string {
	seen := make(map[string]bool, len(roots))
	clean := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" || !dirExists(root) {
			continue
		}
		root = filepath.Clean(root)
		key := root
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		clean = append(clean, root)
	}
	sort.SliceStable(clean, func(i, j int) bool { return len(clean[i]) < len(clean[j]) })
	out := make([]string, 0, len(clean))
	for _, root := range clean {
		nested := false
		for _, kept := range out {
			if avPathWithin(root, kept) {
				nested = true
				break
			}
		}
		if !nested {
			out = append(out, root)
		}
	}
	return out
}

// avQuickRoots are the places malware usually lands: downloads, the user's
// everyday folders, JukaHub's data folder and the handheld's app folders.
func avQuickRoots() []string {
	var roots []string
	add := func(p string) {
		if p = strings.TrimSpace(p); p != "" && dirExists(p) {
			roots = append(roots, p)
		}
	}
	add(downloadsRoot())
	if home := avHomeDir(); home != "" {
		for _, name := range []string{"Downloads", "Desktop", "Documents"} {
			add(filepath.Join(home, name))
		}
	}
	if data, err := P().DataDir(); err == nil {
		add(data)
	}
	if card := avCardRoot(); card != "" {
		for _, name := range []string{"Apps", "Tools", "System"} {
			add(filepath.Join(card, name))
		}
	}
	return avCleanRoots(roots)
}

// avFullRoots is the whole user storage: the SD card on the handheld, the
// user's home folder on a computer, plus JukaHub's data folder.
func avFullRoots() []string {
	var roots []string
	add := func(p string) {
		if p = strings.TrimSpace(p); p != "" && dirExists(p) {
			roots = append(roots, p)
		}
	}
	if card := avCardRoot(); card != "" {
		add(card)
	} else if home := avHomeDir(); home != "" {
		add(home)
	}
	if data, err := P().DataDir(); err == nil {
		add(data)
	}
	return avCleanRoots(roots)
}

func avScanRoots(mode string) []string {
	if mode == avScanFull {
		return avFullRoots()
	}
	return avQuickRoots()
}

// avSkipPaths are folders a scan never enters: the antivirus folder itself
// (its definitions contain the test signatures) and JukaHub's own program
// folder (the binary embeds them).
func avSkipPaths() []string {
	var out []string
	add := func(p string) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, filepath.Clean(p))
		}
	}
	add(avDataDir())
	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		add(filepath.Dir(exe))
	}
	// A developer build run with "go run" lives in a temporary folder, so the
	// program folder is not the source tree. A folder holding go.mod is the
	// JukaHub checkout: skip it rather than flagging its own signature file.
	if cwd, err := os.Getwd(); err == nil && fileExists(filepath.Join(cwd, "go.mod")) {
		add(cwd)
	}
	return out
}

func avCollectFiles(ctx context.Context, roots, skipPaths []string, onProgress func(string)) ([]string, bool) {
	files := make([]string, 0, 256)
	truncated := false
	var last time.Time
	for _, root := range roots {
		if ctx.Err() != nil {
			break
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				skip := false
				for _, sp := range skipPaths {
					if avPathWithin(path, sp) {
						skip = true
						break
					}
				}
				if !skip && path != root && avSkipDirName(d.Name()) {
					skip = true
				}
				if skip {
					if path == root {
						return fs.SkipAll
					}
					return fs.SkipDir
				}
				if onProgress != nil && time.Since(last) > 150*time.Millisecond {
					last = time.Now()
					onProgress(path)
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
				return nil
			}
			if avSkipFileName(d.Name()) {
				return nil
			}
			if len(files) >= avMaxScanFiles {
				truncated = true
				return fs.SkipAll
			}
			files = append(files, path)
			return nil
		})
	}
	return files, truncated
}

// ── Scanning ──────────────────────────────────────────────────────────────

// avStartScan starts a quick or full scan on a goroutine. It reports false
// when a scan is already running.
func avStartScan(mode string) bool {
	if mode != avScanFull {
		mode = avScanQuick
	}
	defs := avEnsureLoaded()
	avState.mu.Lock()
	if avState.scan.running {
		avState.mu.Unlock()
		return false
	}
	avState.gen++
	gen := avState.gen
	ctx, cancel := context.WithCancel(context.Background())
	avState.scan = avScan{running: true, mode: mode, started: time.Now(), current: "Finding files…"}
	avState.cancel = cancel
	avState.mu.Unlock()
	frameMarkDirty()
	go avScanWork(ctx, cancel, gen, mode, defs)
	return true
}

// avStopScan asks the running scan to stop; the worker marks it canceled.
func avStopScan() bool {
	avState.mu.Lock()
	defer avState.mu.Unlock()
	if !avState.scan.running || avState.cancel == nil {
		return false
	}
	avState.cancel()
	return true
}

func avScanWork(ctx context.Context, cancel context.CancelFunc, gen uint64, mode string, defs *avCompiledDefs) {
	defer cancel()
	update := func(fn func(*avScan)) {
		avState.mu.Lock()
		if avState.gen == gen {
			fn(&avState.scan)
		}
		avState.mu.Unlock()
	}
	finish := func(canceled bool) {
		avState.mu.Lock()
		if avState.gen == gen {
			avState.scan.running = false
			avState.scan.done = true
			avState.scan.canceled = canceled
			avState.scan.finished = time.Now()
			avState.scan.current = ""
			avState.cancel = nil
		}
		avState.mu.Unlock()
		frameMarkDirty()
	}
	roots := avScanRoots(mode)
	skipPaths := avSkipPaths()
	var last time.Time
	mark := func(force bool) {
		if force || time.Since(last) > 150*time.Millisecond {
			last = time.Now()
			frameMarkDirty()
		}
	}
	files, truncated := avCollectFiles(ctx, roots, skipPaths, func(dir string) {
		update(func(s *avScan) { s.current = dir })
		mark(false)
	})
	update(func(s *avScan) {
		s.total = int64(len(files))
		s.truncated = truncated
		s.current = "Scanning…"
	})
	mark(true)
	var scanned, skipped, bytesRead int64
	for _, path := range files {
		if ctx.Err() != nil {
			break
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			scanned++
			continue
		}
		if info.Size() > avMaxFileBytes && !avIsArchiveExt(avFileExt(path)) {
			skipped++
			scanned++
			update(func(s *avScan) {
				s.scanned = scanned
				s.skipped = skipped
				s.current = path
			})
			mark(false)
			continue
		}
		threats := avScanPath(path, info, defs)
		bytesRead += info.Size()
		scanned++
		if len(threats) > 0 {
			update(func(s *avScan) {
				for _, t := range threats {
					if len(s.threats) >= avMaxThreats {
						break
					}
					dup := false
					for i := range s.threats {
						if s.threats[i].Path == t.Path {
							dup = true
							break
						}
					}
					if !dup {
						s.threats = append(s.threats, t)
					}
				}
			})
		}
		update(func(s *avScan) {
			s.scanned = scanned
			s.skipped = skipped
			s.bytes = bytesRead
			s.current = path
		})
		mark(false)
	}
	update(func(s *avScan) {
		s.scanned = scanned
		s.skipped = skipped
		s.bytes = bytesRead
	})
	finish(ctx.Err() != nil)
}

// ── Quarantine ────────────────────────────────────────────────────────────

type avQuarantineInfo struct {
	OriginalPath  string `json:"original_path"`
	Threat        string `json:"threat"`
	SignatureID   string `json:"signature_id"`
	Severity      string `json:"severity"`
	QuarantinedAt string `json:"quarantined_at"`
}

func avSanitizeFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "file"
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
		if b.Len() >= 80 {
			break
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
}

func avCopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, in)
	serr := out.Sync()
	closeErr := out.Close()
	if cerr != nil {
		os.Remove(dst)
		return cerr
	}
	if serr != nil {
		os.Remove(dst)
		return serr
	}
	if closeErr != nil {
		os.Remove(dst)
		return closeErr
	}
	return nil
}

func avQuarantineFile(path string, t avThreat) (string, error) {
	if strings.TrimSpace(t.Archive) != "" {
		return "", errors.New("a file inside an archive cannot be quarantined on its own")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("that is a folder")
	}
	qdir := avQuarantineDir()
	if err := os.MkdirAll(qdir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(qdir, fmt.Sprintf("%d-%s", time.Now().UnixNano(), avSanitizeFilename(filepath.Base(path))))
	if err := os.Rename(path, dest); err != nil {
		if cerr := avCopyFile(path, dest); cerr != nil {
			return "", cerr
		}
		if rerr := os.Remove(path); rerr != nil {
			os.Remove(dest)
			return "", rerr
		}
	}
	note := avQuarantineInfo{
		OriginalPath:  path,
		Threat:        t.Name,
		SignatureID:   t.SignatureID,
		Severity:      t.Severity,
		QuarantinedAt: time.Now().Format(time.RFC3339),
	}
	if data, merr := marshalStoreJSON(note); merr == nil {
		if werr := AtomicWrite(dest+".json", data, 0o644); werr != nil {
			logWarn("antivirus", "quarantine note was not saved: %v", werr)
		}
	}
	return dest, nil
}

// avQuarantineAsync moves a threat into quarantine off the render thread and
// records the outcome in the scan list.
func avQuarantineAsync(path string) {
	avState.mu.Lock()
	idx := -1
	for i := range avState.scan.threats {
		if avState.scan.threats[i].Path == path {
			idx = i
			break
		}
	}
	if idx < 0 || avState.scan.threats[idx].Quarantined || avState.scan.threats[idx].Quarantining {
		avState.mu.Unlock()
		return
	}
	avState.scan.threats[idx].Quarantining = true
	threat := avState.scan.threats[idx]
	avState.mu.Unlock()
	frameMarkDirty()
	go func() {
		dest, err := avQuarantineFile(path, threat)
		avState.mu.Lock()
		for i := range avState.scan.threats {
			if avState.scan.threats[i].Path != path {
				continue
			}
			avState.scan.threats[i].Quarantining = false
			if err == nil {
				avState.scan.threats[i].Quarantined = true
				avState.scan.threats[i].QuarantinePath = dest
			}
			break
		}
		avState.mu.Unlock()
		frameMarkDirty()
		if err != nil {
			tbxPost(func() { ShowToast("Could not quarantine: "+filesFriendlyError(err), ToastKindError) })
			return
		}
		tbxPost(func() {
			ShowToast("Quarantined "+threat.Name+" — moved to the antivirus quarantine folder", ToastKindSuccess)
		})
	}()
}

func avActiveThreatCount(threats []avThreat) int {
	n := 0
	for _, t := range threats {
		if !t.Quarantined {
			n++
		}
	}
	return n
}

// antivirusHubValue is the Tools hub tile's live line and tone.
func antivirusHubValue() (string, bool, toolsHubTone) {
	snap := avGetSnapshot()
	switch {
	case snap.updating:
		return "Checking for updates…", true, toolsHubToneBusy
	case snap.scan.running:
		pct := 0
		if snap.scan.total > 0 {
			pct = int(snap.scan.scanned * 100 / snap.scan.total)
		}
		return fmt.Sprintf("Scanning… %d%%", pct), true, toolsHubToneBusy
	case snap.scan.done && !snap.scan.canceled:
		if n := avActiveThreatCount(snap.scan.threats); n > 0 {
			return pluralizeCount(n, "threat", "threats") + " found", true, toolsHubToneWarn
		}
		if len(snap.scan.threats) > 0 {
			return "Threats quarantined", true, toolsHubToneGood
		}
		return "Last scan: clean", true, toolsHubToneGood
	}
	return "", false, toolsHubToneNeutral
}
