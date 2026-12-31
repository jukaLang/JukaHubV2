package main

// textlab.go — the text operations behind Tools → Everyday apps → Text lab
// (textlab_ui.go). Every function here is pure: it takes the text, returns the
// result and touches neither SDL nor the disk, so the transformations are
// tested without a window (textlab_test.go).
//
// The operations are the answers to the small questions a handheld tinkerer
// has while editing a config, a plugin script or a note: is this JSON valid
// and what does it look like indented, what is this string in snake_case, how
// many lines did I paste, what is this file's checksum, and can I get a fresh
// UUID or password without reaching for a computer. Nothing here sends the
// text anywhere or writes it down.

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"html"
	"math/big"
	"net/url"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// textLabMaxRunes is the longest text the lab holds. It is a paste cap,
	// not a format limit: the screen keeps one string in memory for the
	// session, and the sheets that show a result wrap it line by line.
	textLabMaxRunes = 4000
	// The card and the toast say the same thing when a paste or a result had
	// to be cut; one constant keeps the three messages from drifting apart.
	textLabCutSuffix       = "cut to 4,000 characters"
	textLabPasteCutNotice  = "Pasted, " + textLabCutSuffix
	textLabResultCutNotice = "Result " + textLabCutSuffix
	// textLabPasswordMin/Max/Stride are the generated password's length range.
	// Twelve is the shortest length that can hold one of every character
	// class with something to spare.
	textLabPasswordMin    = 12
	textLabPasswordMax    = 48
	textLabPasswordStride = 4
	// textLabHashOpID is the Hash row and its result sheet.
	textLabHashOpID = "hash"
)

// The generated password's character classes. Look-alike characters (l, I,
// O, 0, 1) are left out because the usual reason to generate one here is to
// type it on a handheld's keyboard or read it off the screen into another
// device.
const (
	textLabLowerChars  = "abcdefghijkmnopqrstuvwxyz"
	textLabUpperChars  = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	textLabDigitChars  = "23456789"
	textLabSymbolChars = "!@#$%^&*-_=+?"
)

// textLabPasswordClasses is one character from each class, in the order they
// are guaranteed to appear before the shuffle.
var textLabPasswordClasses = [...]string{
	textLabLowerChars, textLabUpperChars, textLabDigitChars, textLabSymbolChars,
}

// textLabKind says whether an operation works on the text or makes new text.
type textLabKind uint8

const (
	textLabNeedsText textLabKind = iota
	textLabGenerates
)

// textLabOptions is the screen's settings an operation may read. It is passed
// in rather than read from a global so the pure tests can drive every length.
type textLabOptions struct {
	PasswordLen int
}

// textLabOp is one row of the Text lab. Each op carries its section, so the
// renderer can group the list without a second table; the ops are in display
// order.
type textLabOp struct {
	id          string
	section     string
	sectionIcon string
	icon        string
	title       string
	subtitle    string
	kind        textLabKind
	run         func(text string, opt textLabOptions) (string, error)
}

// textLabOpList is built once: the renderer draws it every frame and a fresh
// slice of closures per frame would be allocation for nothing.
var textLabOpList = []textLabOp{
	// Format.
	{id: "json-pretty", section: "Format", sectionIcon: "code", icon: "code",
		title: "JSON, pretty", subtitle: "Indent it so it reads", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabJSON(text, true) }},
	{id: "json-min", section: "Format", sectionIcon: "code", icon: "code",
		title: "JSON, one line", subtitle: "Drop the whitespace", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabJSON(text, false) }},

	// Encode and decode. The decoders are the forgiving half: a value is
	// usually copied out of a config, a URL or a dump, not typed.
	{id: "b64-encode", section: "Encode / decode", sectionIcon: "code", icon: "code",
		title: "Base64 encode", subtitle: "Text as standard Base64", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabBase64Encode(text), nil }},
	{id: "b64-url", section: "Encode / decode", sectionIcon: "code", icon: "code",
		title: "Base64 URL-safe", subtitle: "The alphabet for URLs: - and _ for + and /", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) {
			return textLabBase64URLEncode(text), nil
		}},
	{id: "b64-decode", section: "Encode / decode", sectionIcon: "code", icon: "code",
		title: "Base64 decode", subtitle: "Back to text; URL-safe is read too", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabBase64Decode(text) }},
	{id: "url-encode", section: "Encode / decode", sectionIcon: "code", icon: "link",
		title: "URL encode", subtitle: "For a query: a space becomes +", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabURLEncode(text), nil }},
	{id: "url-decode", section: "Encode / decode", sectionIcon: "code", icon: "link",
		title: "URL decode", subtitle: "Percent escapes back to characters", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabURLDecode(text) }},
	{id: "hex-encode", section: "Encode / decode", sectionIcon: "code", icon: "code",
		title: "Hex encode", subtitle: "Every byte as two hex digits", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabHexEncode(text), nil }},
	{id: "hex-decode", section: "Encode / decode", sectionIcon: "code", icon: "code",
		title: "Hex decode", subtitle: "Hex digits back to text; 0x is fine", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabHexDecode(text) }},
	{id: "html-escape", section: "Encode / decode", sectionIcon: "code", icon: "code",
		title: "HTML escape", subtitle: "& < > \" ' as entities", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabHTMLEscape(text), nil }},
	{id: "html-unescape", section: "Encode / decode", sectionIcon: "code", icon: "code",
		title: "HTML unescape", subtitle: "Entities back to characters", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabHTMLUnescape(text), nil }},

	// Change the case.
	{id: "upper", section: "Change the case", sectionIcon: "text", icon: "text",
		title: "UPPER CASE", subtitle: "Every letter capital", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return strings.ToUpper(text), nil }},
	{id: "lower", section: "Change the case", sectionIcon: "text", icon: "text",
		title: "lower case", subtitle: "Every letter small", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return strings.ToLower(text), nil }},
	{id: "title", section: "Change the case", sectionIcon: "text", icon: "text",
		title: "Title Case", subtitle: "A capital on every word", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabTitleCase(text), nil }},
	{id: "snake", section: "Change the case", sectionIcon: "text", icon: "text",
		title: "snake_case", subtitle: "Words joined by underscores", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabJoinWords(text, "_"), nil }},
	{id: "kebab", section: "Change the case", sectionIcon: "text", icon: "text",
		title: "kebab-case", subtitle: "Words joined by dashes", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabJoinWords(text, "-"), nil }},
	{id: "camel", section: "Change the case", sectionIcon: "text", icon: "text",
		title: "camelCase", subtitle: "A capital after the first word", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabCamelCase(text), nil }},

	// Tidy lines.
	{id: "sort-lines", section: "Tidy lines", sectionIcon: "list", icon: "list",
		title: "Sort lines", subtitle: "A to Z, ignoring case", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabLines(text, textLabSortLines), nil }},
	{id: "unique-lines", section: "Tidy lines", sectionIcon: "list", icon: "list",
		title: "Remove duplicate lines", subtitle: "Keeps the first of each", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) {
			return textLabLines(text, textLabUniqueLines), nil
		}},
	{id: "reverse-lines", section: "Tidy lines", sectionIcon: "list", icon: "list",
		title: "Reverse the line order", subtitle: "Last line first", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) {
			return textLabLines(text, textLabReverseLines), nil
		}},
	{id: "trim-lines", section: "Tidy lines", sectionIcon: "list", icon: "list",
		title: "Trim every line", subtitle: "Spaces at both ends", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) { return textLabLines(text, textLabTrimLines), nil }},

	// Hash.
	{id: textLabHashOpID, section: "Hash", sectionIcon: "shield", icon: "shield",
		title: "Hash", subtitle: "SHA-256, SHA-1, MD5 and CRC32", kind: textLabNeedsText,
		run: func(text string, _ textLabOptions) (string, error) {
			h := textLabHashes(text)
			return strings.Join([]string{h.sha256, h.sha1, h.md5, h.crc32}, "\n"), nil
		}},

	// Generate.
	{id: "uuid", section: "Generate", sectionIcon: "sparkles", icon: "sparkles",
		title: "UUID v4", subtitle: "A fresh random identifier", kind: textLabGenerates,
		run: func(_ string, _ textLabOptions) (string, error) { return textLabUUID() }},
	{id: "password", section: "Generate", sectionIcon: "sparkles", icon: "key",
		title: "Password", subtitle: "Letters, digits and symbols", kind: textLabGenerates,
		run: func(_ string, opt textLabOptions) (string, error) { return textLabPassword(opt.PasswordLen) }},
}

// textLabFindOp returns an operation by id.
func textLabFindOp(id string) (textLabOp, bool) {
	for _, op := range textLabOpList {
		if op.id == id {
			return op, true
		}
	}
	return textLabOp{}, false
}

// textLabTextCut caps text at textLabMaxRunes and reports whether it cut, so
// the one setter and the paste/result callers share the same limit. It walks
// only as far as the cap: converting a huge paste to []rune just to drop all
// but the first 4,000 would spike memory on the handheld.
func textLabTextCut(text string) (string, bool) {
	n := 0
	for i := 0; i < len(text); {
		if n == textLabMaxRunes {
			return text[:i], true
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		i += size
		n++
	}
	return text, false
}

// textLabCounts is what the input card shows under the text.
type textLabCounts struct {
	chars int
	words int
	lines int
}

// textLabCount measures the text once. A trailing newline does not add a line
// ("a\nb\n" is two lines, not three), and an empty text has no lines at all.
func textLabCount(text string) textLabCounts {
	c := textLabCounts{chars: utf8.RuneCountInString(text)}
	c.words = len(strings.Fields(text))
	if body := strings.TrimRight(text, "\n"); body != "" {
		c.lines = strings.Count(body, "\n") + 1
	}
	return c
}

// textLabJSON pretty-prints or compacts JSON. Indent and Compact are used
// rather than an unmarshal/marshal round trip because they keep the document's
// key order and its numbers exactly as written — a config that is read back on
// the device should not come out with its keys shuffled or its big integers
// rounded through float64. The error is the decoder's own sentence, which names
// the offset it stopped at.
func textLabJSON(text string, pretty bool) (string, error) {
	src := []byte(strings.TrimSpace(text))
	if len(src) == 0 {
		return "", errors.New("there is nothing to format")
	}
	var buf bytes.Buffer
	var err error
	if pretty {
		err = json.Indent(&buf, src, "", "  ")
	} else {
		err = json.Compact(&buf, src)
	}
	if err != nil {
		return "", fmt.Errorf("not valid JSON: %v", err)
	}
	return buf.String(), nil
}

// ── Encoding ──────────────────────────────────────────────────────────────

// textLabBase64Encode writes the standard alphabet with padding: the form a
// `base64` command, a token dump or a config's value uses.
func textLabBase64Encode(text string) string {
	return base64.StdEncoding.EncodeToString([]byte(text))
}

// textLabBase64URLEncode writes the URL-safe alphabet: - and _ instead of +
// and /, so a value can be pasted into a URL or a token field without
// escaping. It keeps the padding the standard form has; the decoder reads
// either, and a format that forbids padding (a JWT segment) needs it removed.
func textLabBase64URLEncode(text string) string {
	return base64.URLEncoding.EncodeToString([]byte(text))
}

// textLabBase64Decode reads what the encode row and most tools write. It
// takes the standard and the URL-safe alphabets and both padding styles,
// because a JWT segment or a copied value may be either, and it drops the
// whitespace a wrapped value carries. Bytes that are not UTF-8 are refused
// with their size rather than shown as mangled text: this screen has no
// viewer for them, and replacing them would lie about the data.
func textLabBase64Decode(text string) (string, error) {
	body := strings.Join(strings.Fields(text), "")
	if body == "" {
		return "", errors.New("there is nothing to decode")
	}
	var raw []byte
	decoded := false
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding,
		base64.URLEncoding, base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(body); err == nil {
			raw, decoded = b, true
			break
		}
	}
	if !decoded {
		return "", errors.New("not valid Base64: the alphabet or the padding is wrong")
	}
	return textLabDecodedText(raw)
}

// textLabBinaryError is the one sentence a decoder says when its bytes are not
// text: the screen holds one text and has no binary viewer, so the size is the
// useful part.
func textLabBinaryError(n int) error {
	return fmt.Errorf("that decodes to %s of binary, not text", pluralizeCount(n, "byte", "bytes"))
}

// textLabDecodedText turns decoded bytes into the text this screen can hold.
// NUL is refused as well as invalid UTF-8: the clipboard and the renderer are
// C-string based, so a stored NUL would be copied and drawn only up to it
// while the sheet showed everything — the same silent truncation the text cap
// guard avoids.
func textLabDecodedText(raw []byte) (string, error) {
	if !utf8.Valid(raw) {
		return "", textLabBinaryError(len(raw))
	}
	if i := bytes.IndexByte(raw, 0); i >= 0 {
		return "", errors.New("that decodes to text with a NUL byte, which this screen cannot show or copy")
	}
	return string(raw), nil
}

// textLabURLEncode escapes a value for a URL query string, where a space is +
// rather than %20. It is the form a plugin URL or a form field needs.
func textLabURLEncode(text string) string { return url.QueryEscape(text) }

// textLabURLDecode turns percent escapes back into characters, reading + as a
// space as a query string does. A % without two hex digits after it is
// reported instead of being passed through, because it usually means half a
// copied URL.
func textLabURLDecode(text string) (string, error) {
	out, err := url.QueryUnescape(text)
	if err != nil {
		return "", errors.New("not valid URL encoding: a % needs two hex digits after it")
	}
	return textLabDecodedText([]byte(out))
}

// textLabHexEncode writes the text's UTF-8 bytes as lower-case hex digits:
// what an escape sequence in a script or a byte dump shows.
func textLabHexEncode(text string) string { return hex.EncodeToString([]byte(text)) }

// textLabHexDecode reads hex digits back to text. Spaces and line breaks are
// ignored (a dump is usually grouped) and one 0x prefix is accepted, since
// that is how the value is written in code.
func textLabHexDecode(text string) (string, error) {
	body := strings.Join(strings.Fields(text), "")
	body = strings.TrimPrefix(strings.TrimPrefix(body, "0x"), "0X")
	if body == "" {
		return "", errors.New("there is nothing to decode")
	}
	if len(body)%2 != 0 {
		return "", errors.New("hex needs pairs of digits, and this has an odd number")
	}
	raw, err := hex.DecodeString(body)
	if err != nil {
		return "", errors.New("not valid hex: use the digits 0-9 and a-f")
	}
	return textLabDecodedText(raw)
}

// textLabHTMLEscape writes the characters that would otherwise be markup as
// entities — what a plugin's HTML or a config template needs — and
// textLabHTMLUnescape reads named and numeric entities back.
func textLabHTMLEscape(text string) string   { return html.EscapeString(text) }
func textLabHTMLUnescape(text string) string { return html.UnescapeString(text) }

// textLabWords splits text into lower-case words for the case converters.
// Separators are anything that is not a letter, digit or mark; a camel-case
// boundary also starts a word (HTTPServer is HTTP and Server, fooBar is foo and
// bar). Words are returned lower-cased so every caller builds the same ones.
func textLabWords(text string) []string {
	runes := []rune(text)
	words := make([]string, 0, 8)
	cur := make([]rune, 0, 16)
	flush := func() {
		if len(cur) > 0 {
			// Lower-case on the way out: cur keeps the original case so the
			// boundary test below can still see a capital.
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for i, r := range runes {
		// An apostrophe belongs to the word it sits in: don't is one word, and
		// dropping it (rather than splitting on it) keeps the converters from
		// producing don_t.
		if r == '\'' || r == '\u2019' {
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := cur[len(cur)-1]
			// fooBar: a capital after a lower-case letter or a digit starts a
			// word. HTTPServer: the last capital of a run starts one when a
			// lower-case letter follows it.
			if unicode.IsLower(prev) || unicode.IsDigit(prev) {
				flush()
			} else if unicode.IsUpper(prev) && i+1 < len(runes) && unicode.IsLower(runes[i+1]) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

// textLabUpperFirst capitalises the first rune of a word.
func textLabUpperFirst(word string) string {
	if word == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(word)
	return string(unicode.ToUpper(r)) + word[size:]
}

// textLabJoinWords turns words into snake_case or kebab-case.
func textLabJoinWords(text, sep string) string {
	return strings.Join(textLabWords(text), sep)
}

// textLabCamelCase is camelCase: the first word small, every later one with a
// capital.
func textLabCamelCase(text string) string {
	words := textLabWords(text)
	var b strings.Builder
	for i, w := range words {
		if i == 0 {
			b.WriteString(w)
			continue
		}
		b.WriteString(textLabUpperFirst(w))
	}
	return b.String()
}

// textLabTitleCase capitalises every word and lowers the rest of it, keeping
// apostrophes inside a word ("don't" becomes "Don't"). Separators and their
// spacing are kept as they were.
func textLabTitleCase(text string) string {
	var b strings.Builder
	start := true
	for _, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if start {
				b.WriteRune(unicode.ToUpper(r))
				start = false
			} else {
				b.WriteRune(unicode.ToLower(r))
			}
		case r == '\'' || r == '\u2019' || unicode.IsMark(r):
			// Part of the word: don't is one word, not two.
			b.WriteRune(r)
		default:
			b.WriteRune(r)
			start = true
		}
	}
	return b.String()
}

// textLabLineOp is one of the line tidiers.
type textLabLineOp uint8

const (
	textLabSortLines textLabLineOp = iota
	textLabUniqueLines
	textLabReverseLines
	textLabTrimLines
)

// textLabLines applies a line tidier. Windows (CRLF) and old-Mac (CR) line
// endings are treated as one break here, because a line operation returns
// lines; the stored text itself keeps the bytes it was pasted with, so its
// checksums still match the file. A trailing newline (or several) belongs to
// the block, not to a line, so it is dropped before the lines are split and the
// result is joined without it. Sorting is stable and ignores case, so "Beta"
// and "beta" keep the order they had; de-duplication keeps the first copy of a
// line exactly.
func textLabLines(text string, op textLabLineOp) string {
	body := strings.ReplaceAll(text, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	body = strings.TrimRight(body, "\n")
	if body == "" {
		return ""
	}
	lines := strings.Split(body, "\n")
	switch op {
	case textLabSortLines:
		sort.SliceStable(lines, func(i, j int) bool {
			a, b := strings.ToLower(lines[i]), strings.ToLower(lines[j])
			if a == b {
				return false
			}
			return a < b
		})
	case textLabUniqueLines:
		seen := make(map[string]bool, len(lines))
		kept := lines[:0]
		for _, line := range lines {
			if seen[line] {
				continue
			}
			seen[line] = true
			kept = append(kept, line)
		}
		lines = kept
	case textLabReverseLines:
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
	case textLabTrimLines:
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
	}
	return strings.Join(lines, "\n")
}

// textLabHashSet is one text's four checksums, in the order the sheet lists
// them.
type textLabHashSet struct {
	sha256 string
	sha1   string
	md5    string
	crc32  string
}

// textLabHashes is one read, four checksums: the same four the Verify a file
// page reports, so a string and a file can be compared with the same word.
func textLabHashes(text string) textLabHashSet {
	data := []byte(text)
	sum256 := sha256.Sum256(data)
	sum1 := sha1.Sum(data)
	sum5 := md5.Sum(data)
	return textLabHashSet{
		sha256: hex.EncodeToString(sum256[:]),
		sha1:   hex.EncodeToString(sum1[:]),
		md5:    hex.EncodeToString(sum5[:]),
		crc32:  fmt.Sprintf("%08x", crc32.ChecksumIEEE(data)),
	}
}

// textLabRandInt returns a uniform number in [0, n) from the OS entropy
// source. crypto/rand.Int is used rather than a modulus of Read's bytes so a
// password's characters are not biased toward the start of a class.
func textLabRandInt(n int) (int, error) {
	if n <= 0 {
		return 0, errors.New("nothing to choose from")
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, err
	}
	return int(v.Int64()), nil
}

// textLabUUID makes a random (version 4) UUID, the identifier plugins and
// configs paste into their files.
func textLabUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// textLabPassword makes a password of n characters with at least one letter
// from each class, then shuffles it so the guaranteed characters are not the
// first four. n is clamped to the supported range.
func textLabPassword(n int) (string, error) {
	if n < textLabPasswordMin {
		n = textLabPasswordMin
	}
	if n > textLabPasswordMax {
		n = textLabPasswordMax
	}
	all := textLabLowerChars + textLabUpperChars + textLabDigitChars + textLabSymbolChars
	out := make([]byte, 0, n)
	for _, class := range textLabPasswordClasses {
		i, err := textLabRandInt(len(class))
		if err != nil {
			return "", err
		}
		out = append(out, class[i])
	}
	for len(out) < n {
		i, err := textLabRandInt(len(all))
		if err != nil {
			return "", err
		}
		out = append(out, all[i])
	}
	for i := len(out) - 1; i > 0; i-- {
		j, err := textLabRandInt(i + 1)
		if err != nil {
			return "", err
		}
		out[i], out[j] = out[j], out[i]
	}
	return string(out), nil
}
