package preflight

import (
	"encoding/json"
	"io"
	"path/filepath"
)

// FileSpec is one required file or folder.
type FileSpec struct {
	Label   string // as the manifest spells it, relative
	Path    string // absolute
	Dir     bool
	MinSize int64
}

// BadDump is a known-bad dump signature. Size and SHA-1 must both match when
// both are given.
type BadDump struct {
	Size   int64  `json:"size,omitempty"`
	SHA1   string `json:"sha1,omitempty"`
	Reason string `json:"reason"`
}

// ManifestFile is the additive, optional catalog field.
type ManifestFile struct {
	Path    string `json:"path"`
	Dir     bool   `json:"dir,omitempty"`
	MinSize int64  `json:"minSize,omitempty"`
}

// Manifest mirrors the optional catalog fields "requiredFiles" and "badDumps".
type Manifest struct {
	RequiredFiles []ManifestFile `json:"requiredFiles,omitempty"`
	BadDumps      []BadDump      `json:"badDumps,omitempty"`
}

// LoadManifest reads a catalog entry (any extra fields are ignored).
func LoadManifest(r io.Reader) (Manifest, error) {
	var m Manifest
	err := json.NewDecoder(r).Decode(&m)
	return m, err
}

// Resolve turns the manifest's relative paths into absolute ones under base
// (the port's folder or the game's folder). Paths that climb out of base are
// dropped: a catalog entry must not point checks at arbitrary files.
func (m Manifest) Resolve(base string) []FileSpec {
	var out []FileSpec
	for _, f := range m.RequiredFiles {
		clean := filepath.Clean(filepath.FromSlash(f.Path))
		if clean == "." || filepath.IsAbs(clean) || clean == ".." ||
			len(clean) > 2 && clean[:3] == ".."+string(filepath.Separator) {
			continue
		}
		out = append(out, FileSpec{Label: filepath.ToSlash(clean), Path: filepath.Join(base, clean), Dir: f.Dir, MinSize: f.MinSize})
	}
	return out
}
