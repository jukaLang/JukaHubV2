package main

// steam_add.go — "Add JukaHub to Steam": write a non-Steam shortcut into the
// signed-in Steam account's shortcuts.vdf without touching any existing game.
// Steam's binary KeyValues format is appended to, not round-tripped, so the
// types and values of the other shortcuts survive byte for byte.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// vdfWriteString writes a type-0x01 key: a type byte, NUL-terminated name and
// value.
func vdfWriteString(buf *bytes.Buffer, key, value string) {
	buf.WriteByte(0x01)
	buf.WriteString(key)
	buf.WriteByte(0)
	buf.WriteString(value)
	buf.WriteByte(0)
}

func vdfWriteInt(buf *bytes.Buffer, key string, value int32) {
	buf.WriteByte(0x02)
	buf.WriteString(key)
	buf.WriteByte(0)
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(value))
	buf.Write(b[:])
}

// steamShortcutBlock builds one shortcut entry. Steam numbers the entries as
// string keys ("0", "1", …) under the root block.
func steamShortcutBlock(index, appid int, name, exe, icon string) []byte {
	var b bytes.Buffer
	b.WriteByte(0x00)
	b.WriteString(strconv.Itoa(index))
	b.WriteByte(0)
	vdfWriteInt(&b, "appid", int32(uint32(appid)))
	vdfWriteString(&b, "appname", name)
	vdfWriteString(&b, "exe", exe)
	vdfWriteString(&b, "icon", icon)
	b.WriteByte(0x00) // tags block
	b.WriteString("tags")
	b.WriteByte(0)
	vdfWriteString(&b, "0", "JukaHub")
	b.WriteByte(0x08)
	vdfWriteInt(&b, "LastPlayTime", 0)
	b.WriteByte(0x08)
	return b.Bytes()
}

// steamShortcutsHeader opens the file: a block named "shortcuts" inside the
// anonymous root. A real shortcuts.vdf is that header, the numbered entries,
// then two 0x08 bytes: the first closes "shortcuts", the second the root.
const steamShortcutsHeader = "\x00shortcuts\x00"

// steamHasShortcutsHeader reports whether data opens with the shortcuts block
// (Steam compares keys case-insensitively).
func steamHasShortcutsHeader(data []byte) bool {
	return len(data) >= len(steamShortcutsHeader) &&
		strings.EqualFold(string(data[:len(steamShortcutsHeader)]), steamShortcutsHeader)
}

// steamNextShortcutIndex reads the numbered entries inside the "shortcuts"
// block so a new shortcut never overwrites one already there.
func steamNextShortcutIndex(data []byte) int {
	list := parseBinaryVDF(data).child("shortcuts")
	if list == nil {
		return 0
	}
	next := 0
	for key := range list.Kids {
		n, err := strconv.Atoi(key)
		if err == nil && n >= next {
			next = n + 1
		}
	}
	return next
}

// steamHasShortcutExe reports whether an entry already launches exe, so
// running the command twice does not add JukaHub twice.
func steamHasShortcutExe(data []byte, exe string) bool {
	list := parseBinaryVDF(data).child("shortcuts")
	if list == nil {
		return false
	}
	for _, key := range list.Order {
		if list.child(key).get("exe") == exe {
			return true
		}
	}
	return false
}

// steamAppendShortcut adds a new entry at the end of the "shortcuts" block,
// leaving every existing byte alone. An empty file starts a fresh one. A file
// that is not in Steam's layout is refused rather than overwritten. When exe
// is already listed the data comes back unchanged.
func steamAppendShortcut(data []byte, exe, icon string) ([]byte, error) {
	if len(data) > steamShortcutsLimit {
		return nil, errors.New("shortcuts.vdf is too large")
	}
	var body []byte // the file without its two closing bytes
	switch {
	case len(data) == 0:
		body = []byte(steamShortcutsHeader)
	case steamHasShortcutsHeader(data) && bytes.HasSuffix(data, []byte{0x08, 0x08}):
		body = data[:len(data)-2]
	default:
		return nil, errors.New("shortcuts.vdf is not in the format Steam writes, so it was left unchanged")
	}
	if steamHasShortcutExe(data, exe) {
		return data, nil
	}
	index := steamNextShortcutIndex(data)
	appid := steamShortcutLegacyID(exe, "JukaHub")
	block := steamShortcutBlock(index, appid, "JukaHub", exe, icon)
	out := make([]byte, 0, len(body)+len(block)+2)
	out = append(out, body...)
	out = append(out, block...)
	out = append(out, 0x08, 0x08)
	return out, nil
}

// steamAddShortcut writes the shortcut for the given Steam account (a 17-digit
// ID or the 32-bit userdata folder name). The executable and its icon come
// from this running binary.
func steamAddShortcut(steamID string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	dirRoot := steamRoot()
	if dirRoot == "" {
		return errors.New("Steam is not installed on this computer")
	}
	account := steamAccountIDFor(steamID)
	if strings.TrimSpace(steamID) != "" && account == "" {
		// A hand-entered 32-bit account id is the userdata folder name. It must
		// be a plain number: it becomes part of a path.
		account = strings.TrimSpace(steamID)
		if _, err := strconv.ParseUint(account, 10, 32); err != nil {
			return fmt.Errorf("%q is not a Steam account ID", account)
		}
	}
	if account == "" {
		// Only numeric userdata folders are real accounts; pick the first one
		// that already holds a shortcuts file, else the first numeric folder.
		matches, _ := filepath.Glob(filepath.Join(dirRoot, "userdata", "*", "config"))
		for _, match := range matches {
			name := filepath.Base(filepath.Dir(match))
			if _, err := strconv.ParseUint(name, 10, 64); err != nil {
				continue
			}
			if regularFile(filepath.Join(match, "shortcuts.vdf")) {
				account = name
				break
			}
			if account == "" {
				account = name
			}
		}
	}
	if account == "" {
		return errors.New("no Steam account found on this computer — pass its ID")
	}
	// account is already the 32-bit userdata folder name here (the helper
	// steamShortcutConfigDir takes a SteamID64 and would not find it).
	userDir := filepath.Join(dirRoot, "userdata", account)
	if st, err := os.Stat(userDir); err != nil || !st.IsDir() {
		return fmt.Errorf("Steam has no account %s on this computer", account)
	}
	dir := filepath.Join(userDir, "config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "shortcuts.vdf")
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err // never replace a file that could not be read
	}
	data, err := steamAppendShortcut(old, exe, exe)
	if err != nil {
		return err
	}
	if bytes.Equal(old, data) {
		return nil // JukaHub is already in Steam
	}
	if len(old) > 0 {
		// Keep the first untouched copy: this file holds the user's own
		// non-Steam games.
		if bak := path + ".jukahub-backup"; !regularFile(bak) {
			_ = AtomicWrite(bak, old, 0o644)
		}
	}
	return AtomicWrite(path, data, 0o644)
}

// handleSteamShortcutCommand is the no-display command form used by the
// installer and by users from a terminal: JukaHub --add-steam-shortcut [id].
func handleSteamShortcutCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--add-steam-shortcut" {
		return false, 0
	}
	id := ""
	if len(args) > 1 {
		id = strings.TrimSpace(args[1])
	}
	if err := steamAddShortcut(id); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: add Steam shortcut:", err)
		return true, 1
	}
	fmt.Println("JukaHub is now in Steam. Restart Steam to see it.")
	return true, 0
}
