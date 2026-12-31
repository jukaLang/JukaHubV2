package main

// settingsbundle.go — "Move to a new device": a zip of the small settings
// files that make a handheld feel like yours. The manifest pins every file's
// SHA-256, so an import verifies bytes before writing anything and refuses
// path tricks from a hand-edited archive. Only an explicit allowlist is
// carried: no ROMs, saves or credentials travel with it.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	bundleManifest = "manifest.json"
	bundleMaxBytes = 20 << 20
)

// bundleAllowlist is the complete set of carried files; themes expands to the
// JSON files directly inside themes/.
var bundleAllowlist = []string{
	"jukauser.json", "jukaconfig.json", "jukatimezone", "notes.json",
}

type bundleFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type bundleManifestFile struct {
	Version int          `json:"version"`
	Files   []bundleFile `json:"files"`
}

func bundleHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// bundlePaths lists the files to carry from dir, in a stable order. Missing
// files are skipped; nothing outside the allowlist is considered.
func bundlePaths(dir string) []string {
	var paths []string
	paths = append(paths, bundleAllowlist...)
	entries, _ := os.ReadDir(filepath.Join(dir, "themes"))
	var themes []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		themes = append(themes, filepath.ToSlash(filepath.Join("themes", entry.Name())))
	}
	sort.Strings(themes)
	paths = append(paths, themes...)
	return paths
}

// bundleExport writes a verified archive. A file that changes between the
// hash and the write is skipped rather than shipping a manifest that lies.
func bundleExport(dir string) ([]byte, error) {
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	manifest := bundleManifestFile{Version: 1}
	total := int64(0)
	for _, rel := range bundlePaths(dir) {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		total += int64(len(data))
		if total > bundleMaxBytes {
			_ = writer.Close()
			return nil, errors.New("settings exceed the bundle size limit")
		}
		entry, err := writer.Create(rel)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(data); err != nil {
			return nil, err
		}
		manifest.Files = append(manifest.Files, bundleFile{Path: rel, SHA256: bundleHash(data), Size: int64(len(data))})
	}
	meta, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	entry, err := writer.Create(bundleManifest)
	if err != nil {
		return nil, err
	}
	if _, err := entry.Write(meta); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// bundleSafePath rejects anything that could write outside dir or into the
// archive's own manifest.
func bundleSafePath(rel string) bool {
	if rel == "" || rel == bundleManifest || filepath.IsAbs(rel) || strings.Contains(rel, "\\") || strings.Contains(rel, "..") {
		return false
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || strings.HasPrefix(clean, "..") {
		return false
	}
	for _, allowed := range bundlePaths("") {
		if clean == filepath.Clean(filepath.FromSlash(allowed)) {
			return true
		}
	}
	// A theme is a JSON file directly inside themes/, not a nested path.
	return strings.HasPrefix(clean, "themes"+string(filepath.Separator)) &&
		!strings.Contains(strings.TrimPrefix(clean, "themes"+string(filepath.Separator)), string(filepath.Separator)) &&
		strings.EqualFold(filepath.Ext(clean), ".json")
}

// bundleImport verifies every file before writing any of them, then copies
// them atomically into dir. A bad entry aborts the whole import.
func bundleImport(data []byte, dir string) error {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	var manifest bundleManifestFile
	found := false
	for _, file := range reader.File {
		if file.Name != bundleManifest {
			continue
		}
		stream, err := file.Open()
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(stream, bundleMaxBytes))
		_ = stream.Close()
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return err
		}
		found = true
		break
	}
	if !found || manifest.Version != 1 {
		return errors.New("the settings bundle has no usable manifest")
	}

	type verified struct {
		name string
		data []byte
	}
	var files []verified
	listed := map[string]bool{}
	total := int64(0)
	for _, entry := range manifest.Files {
		if !bundleSafePath(entry.Path) || listed[entry.Path] || entry.Size < 0 || entry.Size > bundleMaxBytes {
			return fmt.Errorf("unsafe bundle entry %q", entry.Path)
		}
		listed[entry.Path] = true
		var stream zip.File
		for _, file := range reader.File {
			if file.Name == entry.Path {
				stream = *file
				break
			}
		}
		if stream.Name == "" {
			return fmt.Errorf("bundle is missing %q", entry.Path)
		}
		opened, err := stream.Open()
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(opened, bundleMaxBytes+1))
		_ = opened.Close()
		if err != nil {
			return err
		}
		if int64(len(raw)) != entry.Size || bundleHash(raw) != entry.SHA256 {
			return fmt.Errorf("bundle entry %q failed its checksum", entry.Path)
		}
		total += int64(len(raw))
		if total > bundleMaxBytes {
			return errors.New("settings exceed the bundle size limit")
		}
		files = append(files, verified{name: entry.Path, data: raw})
	}
	for _, file := range files {
		path := filepath.Join(dir, filepath.FromSlash(file.name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := AtomicWrite(path, file.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// handleSettingsBundleCommand handles
// `JukaHub --bundle <export|import> <file.zip>`.
func handleSettingsBundleCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--bundle" {
		return false, 0
	}
	if len(args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --bundle <export|import> <file.zip>")
		return true, 2
	}
	switch args[1] {
	case "export":
		data, err := bundleExport(".")
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: bundle:", err)
			return true, 1
		}
		if err := AtomicWrite(args[2], data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: bundle:", err)
			return true, 1
		}
		fmt.Printf("Saved a settings bundle (%d bytes)\n", len(data))
	case "import":
		data, err := os.ReadFile(args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: bundle:", err)
			return true, 1
		}
		if err := bundleImport(data, "."); err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: bundle:", err)
			return true, 1
		}
		fmt.Println("Settings restored")
	default:
		fmt.Fprintln(os.Stderr, "JukaHub: bundle: unknown command", args[1])
		return true, 2
	}
	return true, 0
}
