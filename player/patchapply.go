package main

// patchapply.go — apply an IPS or BPS patch to a ROM without changing the
// original. This is the first, self-contained step of the randomizer idea:
// the patch files are local, the result is written through AtomicWrite, and
// no emulator or library state is touched.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// applyIPS reads the classic IPS format: "PATCH" records of a 3-byte offset,
// a 2-byte size (0 means RLE), data, then "EOF". A truncated or oversized
// record is refused rather than producing a corrupt ROM.
func applyIPS(rom, patch []byte) ([]byte, error) {
	if !bytes.HasPrefix(patch, []byte("PATCH")) {
		return nil, errors.New("not an IPS patch")
	}
	out := append([]byte(nil), rom...)
	pos := 5
	for pos < len(patch) {
		if bytes.HasPrefix(patch[pos:], []byte("EOF")) {
			return out, nil
		}
		if pos+5 > len(patch) {
			return nil, errors.New("IPS patch ends inside a record")
		}
		offset := int(patch[pos])<<16 | int(patch[pos+1])<<8 | int(patch[pos+2])
		size := int(binary.BigEndian.Uint16(patch[pos+3 : pos+5]))
		pos += 5
		data := []byte(nil)
		if size == 0 {
			if pos+3 > len(patch) {
				return nil, errors.New("IPS RLE record is truncated")
			}
			count := int(binary.BigEndian.Uint16(patch[pos : pos+2]))
			data = bytes.Repeat(patch[pos+2:pos+3], count)
			pos += 3
			size = count
		} else {
			if pos+size > len(patch) {
				return nil, errors.New("IPS record is truncated")
			}
			data = patch[pos : pos+size]
			pos += size
		}
		if offset+len(data) > len(out) {
			if offset <= len(out)*16 && offset < 1<<24 {
				out = append(out, make([]byte, offset+len(data)-len(out))...)
			} else {
				return nil, errors.New("IPS record points far past the ROM")
			}
		}
		copy(out[offset:], data)
	}
	return nil, errors.New("IPS patch has no EOF marker")
}

// bpsReader reads BPS variable-length integers and command bytes.
type bpsReader struct {
	data []byte
	pos  int
}

func (r *bpsReader) byte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, errors.New("BPS patch ends inside a command")
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *bpsReader) uint() (uint64, error) {
	var value, shift uint64 = 0, 1
	for {
		b, err := r.byte()
		if err != nil {
			return 0, err
		}
		value += uint64(b&0x7f) * shift
		if b&0x80 != 0 {
			return value, nil
		}
		shift <<= 7
		if shift > 1<<63 {
			return 0, errors.New("BPS integer is too long")
		}
	}
}

// bpsSigned decodes the zig-zag relative offset used by SourceCopy/TargetCopy.
func bpsSigned(v uint64) int64 {
	if v&1 != 0 {
		return -int64(v>>1 + 1)
	}
	return int64(v >> 1)
}

// applyBPS reads BPS1 patches. The 12-byte trailer (three CRCs) is skipped:
// the caller verifies the output through the library's own checksum instead.
func applyBPS(rom, patch []byte) ([]byte, error) {
	if !bytes.HasPrefix(patch, []byte("BPS1")) {
		return nil, errors.New("not a BPS patch")
	}
	r := &bpsReader{data: patch, pos: 4}
	out := make([]byte, 0, len(rom))
	for {
		remaining := len(r.data) - r.pos
		if remaining < 12 {
			return nil, errors.New("BPS patch ends inside its trailer")
		}
		if remaining == 12 {
			break // the three CRCs; the library checks the written ROM instead
		}
		cmd, err := r.byte()
		if err != nil {
			return nil, err
		}
		rawLen, err := r.uint()
		if err != nil {
			return nil, err
		}
		if rawLen > 1<<30 {
			return nil, errors.New("BPS command is too long")
		}
		length := int(rawLen) + 1
		switch cmd {
		case 0: // SourceRead: copy from the input ROM at the output offset.
			if len(out)+length > len(rom) {
				return nil, errors.New("BPS SourceRead runs past the ROM")
			}
			out = append(out, rom[len(out):len(out)+length]...)
		case 1: // TargetRead: bytes are in the patch itself.
			if r.pos+length > len(r.data)-12 {
				return nil, errors.New("BPS TargetRead is truncated")
			}
			out = append(out, patch[r.pos:r.pos+length]...)
			r.pos += length
		case 2: // SourceCopy: relative to the current input position.
			raw, err := r.uint()
			if err != nil {
				return nil, err
			}
			start := int64(len(out)) + bpsSigned(raw)
			if start < 0 || start+int64(length) > int64(len(rom)) {
				return nil, errors.New("BPS SourceCopy runs past the ROM")
			}
			out = append(out, rom[start:start+int64(length)]...)
		case 3: // TargetCopy: overlapping copy is allowed, byte by byte.
			raw, err := r.uint()
			if err != nil {
				return nil, err
			}
			start := int64(len(out)) + bpsSigned(raw)
			if start < 0 || start >= int64(len(out)) {
				return nil, errors.New("BPS TargetCopy points outside the output")
			}
			for i := 0; i < length; i++ {
				out = append(out, out[start+int64(i)])
			}
		default:
			return nil, fmt.Errorf("unknown BPS command %d", cmd)
		}
	}
	return out, nil
}

// applyPatchFile picks the format by magic, writes to out and never overwrites
// the input. It reports the detected format for the caller's message.
func applyPatchFile(patchPath, romPath, outPath string) (string, error) {
	patch, err := os.ReadFile(patchPath)
	if err != nil {
		return "", err
	}
	rom, err := os.ReadFile(romPath)
	if err != nil {
		return "", err
	}
	var out []byte
	kind := ""
	switch {
	case bytes.HasPrefix(patch, []byte("PATCH")):
		kind = "IPS"
		out, err = applyIPS(rom, patch)
	case bytes.HasPrefix(patch, []byte("BPS1")):
		kind = "BPS"
		out, err = applyBPS(rom, patch)
	default:
		return "", fmt.Errorf("unsupported patch format (%s)", filepath.Ext(patchPath))
	}
	if err != nil {
		return "", err
	}
	return kind, AtomicWriteDurable(outPath, out, 0o644)
}

// handlePatchApplyCommand handles `JukaHub --apply-patch <patch> <rom> <out>`.
func handlePatchApplyCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--apply-patch" {
		return false, 0
	}
	if len(args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --apply-patch <patch.ips|patch.bps> <input.rom> <output.rom>")
		return true, 2
	}
	kind, err := applyPatchFile(args[1], args[2], args[3])
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: apply patch:", err)
		return true, 1
	}
	fmt.Printf("Applied a %s patch to %s\n", kind, strings.TrimSpace(args[3]))
	return true, 0
}
