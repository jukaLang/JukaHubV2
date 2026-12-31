package main

// artwork_discid.go — covers looked up by the disc's own serial or game ID.
//
// A file name can be abbreviated, misspelt or renamed; the ID stamped on the
// disc cannot, so these answers are asked first and never guess. PlayStation
// and PlayStation 2 covers come from the xlenore cover collections on GitHub,
// GameCube, Wii and DS covers from GameTDB. A file whose ID cannot be read
// (CHD, RVZ, a zip) simply falls through to the name-based sources.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	artworkSerialCoverBase = "https://raw.githubusercontent.com/xlenore"
	artworkGameTDBBase     = "https://art.gametdb.com"
)

var psSerialPattern = regexp.MustCompile(`(?i)(S[CL][A-Z]{2})[-_ ]?(\d{3})\.?(\d{2})`)

// psSerialFrom reads "SLUS_005.94", "SLUS00594" or "SLUS-00594" as SLUS-00594.
func psSerialFrom(s string) string {
	m := psSerialPattern.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return strings.ToUpper(m[1]) + "-" + m[2] + m[3]
}

// psDiscSerial is the serial of a PlayStation or PlayStation 2 game: from
// SYSTEM.CNF in the image (following a .cue or .m3u to it), from a PBP's
// PARAM.SFO, else from the file name. "" when none says.
func psDiscSerial(path string) string {
	image := path
	// An .m3u names a .cue, which names the track: two hops at most.
	for hop := 0; hop < 2; hop++ {
		ext := strings.ToLower(filepath.Ext(image))
		if ext != ".cue" && ext != ".m3u" {
			break
		}
		next := discSheetFirstFile(image, ext)
		if next == "" {
			break
		}
		image = next
	}
	switch strings.ToLower(filepath.Ext(image)) {
	case ".pbp":
		if s := psSerialFrom(pspGameID(image)); s != "" {
			return s
		}
	case ".iso", ".bin", ".img":
		if s := psSerialFrom(string(discSystemCNF(image))); s != "" {
			return s
		}
	}
	return psSerialFrom(filepath.Base(path))
}

// discSheetFirstFile is the first file a .cue or .m3u names, beside the sheet.
// A name that leaves the sheet's folder is refused.
func discSheetFirstFile(path, ext string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimPrefix(string(raw), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		name := ""
		if ext == ".m3u" {
			if line != "" && !strings.HasPrefix(line, "#") {
				name, _, _ = strings.Cut(line, "|")
			}
		} else if strings.HasPrefix(strings.ToUpper(line), "FILE ") {
			rest := strings.TrimSpace(line[5:])
			if strings.HasPrefix(rest, `"`) {
				name, _, _ = strings.Cut(rest[1:], `"`)
			} else {
				name, _, _ = strings.Cut(rest, " ")
			}
		}
		if name != "" {
			if !filepath.IsLocal(name) {
				return ""
			}
			return filepath.Join(filepath.Dir(path), name)
		}
	}
	return ""
}

// discSystemCNF reads SYSTEM.CNF from the root of an ISO 9660 image, plain or
// raw 2352-byte.
func discSystemCNF(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	first := make([]byte, 16)
	if _, err := f.ReadAt(first, 0); err != nil {
		return nil
	}
	layout := rommDiscLayoutOf(first)
	pvd, err := rommReadSector(f, layout, 16)
	if err != nil || string(pvd[1:6]) != "CD001" {
		return nil
	}
	lba := int64(binary.LittleEndian.Uint32(pvd[158:162]))
	length := min(int64(binary.LittleEndian.Uint32(pvd[166:170])), 64<<10)
	for read := int64(0); read < length; read += 2048 {
		sec, err := rommReadSector(f, layout, lba+read/2048)
		if err != nil {
			return nil
		}
		for pos := 0; pos < len(sec); {
			rec := int(sec[pos])
			if rec < 34 || pos+rec > len(sec) {
				break
			}
			if n := int(sec[pos+32]); 33+n <= rec && bytes.HasPrefix(bytes.ToUpper(sec[pos+33:pos+33+n]), []byte("SYSTEM.CNF")) {
				cnf, err := rommReadSector(f, layout, int64(binary.LittleEndian.Uint32(sec[pos+2:pos+6])))
				if err != nil {
					return nil
				}
				return cnf
			}
			pos += rec
		}
	}
	return nil
}

// ndsGameID is the four-character code in a DS cartridge header.
func ndsGameID(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	id := make([]byte, 4)
	if _, err := f.ReadAt(id, 0x0C); err != nil {
		return ""
	}
	for _, c := range id {
		if !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') {
			return ""
		}
	}
	if string(id) == "####" {
		return ""
	}
	return string(id)
}

// gameTDBRegions is the order of GameTDB's language folders for an ID, whose
// fourth character names the region.
func gameTDBRegions(id string) []string {
	switch id[3] {
	case 'E':
		return []string{"US", "EN"}
	case 'J':
		return []string{"JA"}
	}
	return []string{"EN", "US"}
}

// artworkDiscIDURLs lists where a ROM's cover is filed by its ID.
func artworkDiscIDURLs(rom scannedROM) []string {
	switch strings.TrimSpace(rom.Collection) {
	case "Sony - PlayStation", "Sony - PlayStation 2":
		repo := "psx-covers"
		if strings.HasSuffix(rom.Collection, "2") {
			repo = "ps2-covers"
		}
		if s := psDiscSerial(rom.Path); s != "" {
			return []string{artworkSerialCoverBase + "/" + repo + "/main/covers/default/" + s + ".jpg"}
		}
	case "Nintendo - GameCube", "Nintendo - Wii":
		if id := gcGameID(rom.Path); id != "" {
			var out []string
			for _, region := range gameTDBRegions(id) {
				out = append(out, artworkGameTDBBase+"/wii/cover/"+region+"/"+id+".png")
			}
			return out
		}
	case "Nintendo - Nintendo DS":
		if strings.EqualFold(filepath.Ext(rom.Path), ".nds") {
			if id := ndsGameID(rom.Path); id != "" {
				var out []string
				for _, region := range gameTDBRegions(id) {
					out = append(out, artworkGameTDBBase+"/ds/coverS/"+region+"/"+id+".png")
				}
				return out
			}
		}
	}
	return nil
}

// fetchDiscIDCover downloads the cover filed under the ROM's own ID,
// os.ErrNotExist when there is no ID or no picture for it.
func fetchDiscIDCover(ctx context.Context, client *http.Client, rom scannedROM) ([]byte, error) {
	for _, url := range artworkDiscIDURLs(rom) {
		data, err := artworkWebPicture(ctx, client, url)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return nil, os.ErrNotExist
}
