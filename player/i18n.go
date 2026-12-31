package main

// i18n.go — the interface language (Settings → General → Language).
//
// JukaHub's interface is written in English, as string literals at several
// thousand call sites. Wrapping every one of them in a T("…") call would be a
// change to most files of the package and would have to be repeated by every
// screen written after it. Instead the translation happens where text becomes
// pixels: the few helpers every label goes through to be measured, clipped,
// wrapped and drawn (textcache.go's measureText and fitTextCached, renderText
// and wrapTextLines in core.go, drawText in homelayout.go, the config canvas)
// call uiT on the string they were given. Measuring and drawing translate the
// same way, so a centred or right-aligned label is laid out at the width that
// is actually drawn, and clipping translates BEFORE it shortens, so a long
// German label ends in "…" rather than reverting to a clipped English one.
//
// The catalogue is gettext-style: the key is the exact English string. Each
// language is one JSON file in i18n/ compiled into the binary:
//
//	{"language": "es", "name": "Español",
//	 "strings": {"Settings": "Ajustes", "%d games": "%d juegos", …}}
//
// A key without a placeholder is an exact match. A key with %d (digits) or %s
// (any text) is a pattern: "Deleted %d files" matches "Deleted 3 files" and
// becomes "Se eliminaron 3 archivos". A value may reorder the captures with
// %[2]s. A key with exactly one %d may instead have an object as its value
// with CLDR categories ("one", "few", "many", "other"); the count the pattern
// captured picks the form (pluralForm, i18n_plural.go), so the AutoEq panel's
// "%d headphones" draws "1 навушник", "2 навушника" or "5 наушників" with no
// call-site change. A %s capture that is itself a catalogue key is translated
// too, so "Weather: %s" turns "Weather: On" into "Tiempo: Activado". Two more
// cheap rules cover the way the UI joins words: "Label: value" (a toast or
// read-out whose label is a key) and "part · part" (a detail line made of
// known parts).
//
// What is NOT translated: content. Web pages draw through drawTextRun (raw),
// the PDF viewer and the boot film rasterise on their own, chat bubbles, file
// names and the text browser's and Notes' content lines use the raw paths too
// (drawTextRun, renderTextRaw). Because keys are exact whole strings, a game
// called "Settings" would be translated in a list — rare, harmless, and the
// price of not touching every call site. A web form's button that is clipped
// through ellipsize is translated the same way when its label is a key.
//
// The measurement sweep converted every direct font.SizeUTF8 call that draws
// interface text (289 through the font parameter, 109 through other receivers
// such as medFont and small), so they measure through measureUIText (the
// translated, cached measureText path) and a centred, right-aligned, wrapped
// or ellipsized translated label is laid out at the width it is drawn at. The
// last six were I18N-1 in the shared community.go — the Community panel's row
// hint and footer, and the diagnostics QR panel's "Scan to download" label,
// its no-link message, the "Saved locally" line and the footer — converted
// with the rest. Of the 71 raw calls that remain, every one is content that
// must draw as written: web page text, the PDF viewer, the editor, chat, file
// names, lyrics, terminal and text-browser content, and measureTextRaw's own
// TTF call — 48 marked i18n-raw-content and 23 the web renderer's
// webpage*.go files, content by file. The guard counts 329 translated
// measurement sites and those 71 raw ones, and nothing is exempt from it now.
// TestNoUnmarkedRawTextMeasurement fails on a new unmarked call, and
// TestTranslatedLabelMeasuresAndWrapsAtTranslatedWidth pins that a translated
// label is measured and clipped at its translated width. The boot film
// (bootliquid.go) and the PDF viewer rasterise their own text and stay
// English/raw.
//
// Cost. The render path runs every frame on the Smart Pro's A133P. English is
// the default and the fast path: one atomic load and a nil check, no lookup,
// no allocation. In another language a label is one map access (no
// allocation); only a string that is not a key (a clock, a battery percentage,
// a game title) goes on to the pattern rules, and that answer is remembered in
// a small bounded cache, so a steady frame pays one locked map read per such
// string.
//
// A translated value is never re-translated by the fit/draw path: fitTextCached
// marks the fitted translation as already translated, and uiT/the raw draw
// helpers strip that mark instead of looking the value up again. The catalogue
// test (TestUICataloguesParse in core_substitute_test.go) checks that path,
// including a value which is also another key.

import (
	"embed"
	"encoding/json"
	"io/fs"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"jukahub/JukaHub/internal/uikey"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

//go:embed i18n/*.json
var uiCatalogFiles embed.FS

// uiLanguageKey is the Custom setting that names the interface language.
const uiLanguageKey = "uiLanguage"

// uiLanguageDefault is the language the strings are written in.
const uiLanguageDefault = "en"

// uiLanguage is one language Settings offers: its code (the catalogue file is
// i18n/<code>.json), its name in itself and in English. The bundled Inter
// draws the Latin and Cyrillic ones; Japanese, Korean and Chinese are drawn
// in their own Noto Sans, downloaded when the language is picked
// (uilangface.go), and are named in English until it is here.
type uiLanguage struct {
	Code    string
	Native  string
	English string
}

// uiLanguages is the list Settings shows, English first.
var uiLanguages = []uiLanguage{
	{"en", "English", "English"},
	{"es", "Español", "Spanish"},
	{"pt-BR", "Português (Brasil)", "Portuguese (Brazil)"},
	{"fr", "Français", "French"},
	{"de", "Deutsch", "German"},
	{"it", "Italiano", "Italian"},
	{"ru", "Русский", "Russian"},
	{"uk", "Українська", "Ukrainian"},
	{"ja", "日本語", "Japanese"},
	{"ko", "한국어", "Korean"},
	{"zh-CN", "简体中文", "Chinese (Simplified)"},
	{"ar", "العربية", "Arabic"},
}

// uiCatalogFile is the decoded shape of one i18n/<code>.json. A strings value
// is either a translated string or, for a counted key, an object of CLDR
// plural forms (one/few/many/other).
type uiCatalogFile struct {
	Language string                     `json:"language"`
	Name     string                     `json:"name"`
	Strings  map[string]json.RawMessage `json:"strings"`
}

// uiPattern is one catalogue key with placeholders, split for matching: lits
// are the literal runs around the placeholders (len(kinds)+1 of them), kinds
// the placeholder letters ('d' or 's'), value the translation template.
type uiPattern struct {
	lits  []string
	kinds []byte
	value string
	// plurals holds a counted key's forms by CLDR category, chosen from the
	// first %d the pattern captures. A plain pattern leaves it nil.
	plurals map[string]string
}

// uiCatalog is one loaded language.
type uiCatalog struct {
	code     string
	exact    map[string]string
	patterns []uiPattern

	// slow remembers what the pattern rules made of strings that are not
	// keys, including "nothing" (the string itself). Bounded: cleared when
	// full, since the working set is one screen of dynamic labels.
	slowMu sync.Mutex
	slow   map[string]string
}

// uiActive is the language in force; nil means English (no translation).
var uiActive atomic.Pointer[uiCatalog]

// uiSlowMax bounds the per-language cache of non-key strings.
const uiSlowMax = 2048

// uiSlowMaxLen keeps paragraphs (a description, a log line) out of the
// pattern rules and the cache: UI labels and toasts are shorter.
const uiSlowMaxLen = 240

// uiT is the string to draw for the English UI string s.
func uiT(s string) string {
	c := uiActive.Load()
	if c == nil {
		return uiUnmarkTranslated(s)
	}
	if s == "" {
		return s
	}
	if strings.Contains(s, uiTranslatedStart) {
		return c.translateMarked(s)
	}
	return c.translatePlain(s)
}

// uiTranslatedMark wraps text that fitTextCached has already translated and
// fitted. The marks are internal to the text path: uiT strips them instead of
// translating again, and the raw draw helpers strip them before rendering. It
// carries provenance that a plain string cannot, which is why a translated
// value that is also another key (Spanish Network -> Red) can safely reach a
// draw call without being sent through the catalogue a second time.
const (
	// Zero-width markers: direct font.SizeUTF8 measurements ignore them,
	// while a C string does not terminate on them like it does on NUL.
	uiTranslatedStart = "\u200b"
	uiTranslatedEnd   = "\u2060"
)

func uiMarkTranslated(s string) string {
	return uiTranslatedStart + s + uiTranslatedEnd
}

// uiUnmarkReplacer is built once: uiT runs for every label of every frame,
// and a replacer made per call was built anew each time (a report's stall
// trace, JH-AT4EEE, caught the main thread building one).
var uiUnmarkReplacer = strings.NewReplacer(uiTranslatedStart, "", uiTranslatedEnd, "")

func uiUnmarkTranslated(s string) string {
	if !strings.Contains(s, uiTranslatedStart) && !strings.Contains(s, uiTranslatedEnd) {
		return s
	}
	return uiUnmarkReplacer.Replace(s)
}

// translateMarked translates the unmarked parts of a composed label and keeps
// the marked parts as they are. A fitted label can be concatenated with other
// UI text ("Loading " + fitted), so the marks must survive composition until
// the draw boundary; otherwise the fitted part would be translated again.
func (c *uiCatalog) translateMarked(s string) string {
	var out strings.Builder
	for len(s) > 0 {
		start := strings.Index(s, uiTranslatedStart)
		if start < 0 {
			out.WriteString(c.translatePlain(s))
			break
		}
		out.WriteString(c.translatePlain(s[:start]))
		s = s[start+len(uiTranslatedStart):]
		end := strings.Index(s, uiTranslatedEnd)
		if end < 0 {
			out.WriteString(s)
			break
		}
		out.WriteString(s[:end])
		s = s[end+len(uiTranslatedEnd):]
	}
	return out.String()
}

func (c *uiCatalog) translatePlain(s string) string {
	if s == "" {
		return s
	}
	var out string
	if t, ok := c.exact[s]; ok {
		out = t
	} else {
		out = c.translateSlow(s)
	}
	if c.code == "ar" {
		out = uiArabicVisual(out)
	}
	return out
}

// uiLanguageCode is the language in force ("en" when none is set).
func uiLanguageCode() string {
	if c := uiActive.Load(); c != nil {
		return c.code
	}
	return uiLanguageDefault
}

// translateSlow applies the pattern rules to a string that is not a key.
func (c *uiCatalog) translateSlow(s string) string {
	if len(s) > uiSlowMaxLen {
		return s
	}
	c.slowMu.Lock()
	if t, ok := c.slow[s]; ok {
		c.slowMu.Unlock()
		return t
	}
	c.slowMu.Unlock()

	out := c.applyRules(s)

	c.slowMu.Lock()
	if len(c.slow) >= uiSlowMax {
		c.slow = make(map[string]string, 256)
	}
	c.slow[s] = out
	c.slowMu.Unlock()
	return out
}

// uiNestMax bounds how many layers of a composed message are translated. A
// notification nests: "Save guard" (a title), "Plugin error: %s", "backup
// failed: %s", and the reason's own sentence is four.
const uiNestMax = 5

// applyRules tries the placeholder patterns, then the " · " and ": " joins.
// It returns s itself when nothing applies.
func (c *uiCatalog) applyRules(s string) string { return c.applyRulesAt(s, 0) }

func (c *uiCatalog) applyRulesAt(s string, depth int) string {
	for i := range c.patterns {
		if out, ok := c.patterns[i].apply(c, s, depth); ok {
			return out
		}
	}
	if strings.Contains(s, " · ") {
		parts := strings.Split(s, " · ")
		changed := false
		for i, p := range parts {
			if t := c.pieceAt(p, depth+1); t != p {
				parts[i] = t
				changed = true
			}
		}
		if changed {
			return strings.Join(parts, " · ")
		}
		return s
	}
	return c.labelValueAt(s, depth)
}

// piece translates one part of a joined line: a key, a pattern, or a
// "Label: value" pair.
func (c *uiCatalog) piece(p string) string { return c.pieceAt(p, 0) }

func (c *uiCatalog) pieceAt(p string, depth int) string {
	if t, ok := c.exact[p]; ok {
		return t
	}
	if depth >= uiNestMax {
		return p
	}
	for i := range c.patterns {
		if out, ok := c.patterns[i].apply(c, p, depth); ok {
			return out
		}
	}
	return c.labelValueAt(p, depth)
}

// labelValueAt translates "Label: value" when Label is a key; the value is
// translated too when it is a key, a pattern or a label of its own, so a
// stacked message ("Save guard: Plugin error: backup failed: …") reads
// translated to its last sentence, and kept otherwise (a name, a number).
func (c *uiCatalog) labelValueAt(s string, depth int) string {
	i := strings.Index(s, ": ")
	if i <= 0 {
		return s
	}
	label, ok := c.exact[s[:i]]
	if !ok {
		return s
	}
	return label + ": " + c.pieceAt(s[i+2:], depth+1)
}

// apply matches s against the pattern and fills in the translation. The
// literal runs are matched left to right, each at its first occurrence. A %s
// capture is translated too when it is a key or a message of its own, so
// "Plugin error: backup failed: …" translates its whole stack.
func (p *uiPattern) apply(c *uiCatalog, s string, depth int) (string, bool) {
	n := len(p.kinds)
	first, last := p.lits[0], p.lits[n]
	if len(s) < len(first)+len(last)+n || !strings.HasPrefix(s, first) || !strings.HasSuffix(s, last) {
		return "", false
	}
	rest := s[len(first) : len(s)-len(last)]
	var capsBuf [4]string
	caps := capsBuf[:0]
	for i := 0; i < n; i++ {
		var cp string
		if i == n-1 {
			cp = rest
		} else {
			j := strings.Index(rest, p.lits[i+1])
			if j < 0 {
				return "", false
			}
			cp = rest[:j]
			rest = rest[j+len(p.lits[i+1]):]
		}
		if cp == "" || (p.kinds[i] == 'd' && !uiIsNumber(cp)) {
			return "", false
		}
		if p.kinds[i] == 's' {
			cp = c.pieceAt(cp, depth+1)
		}
		caps = append(caps, cp)
	}
	tmpl := p.value
	if len(p.plurals) > 0 {
		n, ok := uiPluralCount(p.kinds, caps)
		if !ok {
			return "", false
		}
		tmpl = uiPluralForm(p.plurals, pluralForm(c.code, n))
		if tmpl == "" {
			return "", false
		}
	}
	return uiFill(tmpl, caps), true
}

// uiPluralCategory reports whether cat is a CLDR cardinal category pluralForm
// can return for a shipped language.
func uiPluralCategory(cat string) bool {
	return uikey.PluralCategory(cat)
}

// uiPluralKeyKinds reports whether a key's placeholders name exactly one %d,
// the count that chooses a plural form.
func uiPluralKeyKinds(kinds []byte) bool {
	d := 0
	for _, k := range kinds {
		if k == 'd' {
			d++
		}
	}
	return d == 1
}

// uiPluralFallbacks are tried when the requested category has no form.
var uiPluralFallbacks = [...]string{"other", "many", "few", "one"}

// uiPluralForm picks the form for category, falling back to "other" and then
// to any form the catalogue has: a translator need not fill every category,
// and English is the last fallback (an empty return leaves the string as it
// is).
func uiPluralForm(forms map[string]string, category string) string {
	if v := forms[category]; v != "" {
		return v
	}
	for _, cat := range uiPluralFallbacks {
		if v := forms[cat]; v != "" {
			return v
		}
	}
	return ""
}

// uiPluralCount reads the first %d capture as a count. Grouped digits (the
// separators formatNumber uses, with or without a no-break space) are
// accepted; a decimal or unreadable capture is not a count, so the plural
// pattern does not apply and the string stays English.
func uiPluralCount(kinds []byte, caps []string) (int, bool) {
	for i, kind := range kinds {
		if kind != 'd' {
			continue
		}
		return uiUngroup(caps[i])
	}
	return 0, false
}

// uiUngroup turns a grouped whole number ("12,345", "1.234.567", "12 345")
// into its digits: one separator, used in three-digit groups after a leading
// group of one to three digits. A decimal ("1,5") is not a count.
func uiUngroup(s string) (int, bool) {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	sep := byte(0)
	var digits strings.Builder
	group := 0
	for i := 0; i < len(s); i++ {
		b := s[i]
		switch {
		case b >= '0' && b <= '9':
			digits.WriteByte(b)
			group++
		case b == ',' || b == '.':
			if (sep != 0 && b != sep) || group == 0 || (sep == 0 && group > 3) || (sep != 0 && group != 3) {
				return 0, false
			}
			sep = b
			group = 0
		default:
			return 0, false
		}
	}
	if group == 0 || (sep != 0 && group != 3) {
		return 0, false
	}
	n, err := strconv.Atoi(digits.String())
	if err != nil {
		return 0, false
	}
	return n, true
}

// uiIsNumber accepts the numbers the UI prints: digits with an optional sign
// and thousands or decimal separators, including the no-break space French
// and Russian group with (formatNumber).
func uiIsNumber(s string) bool {
	digits := 0
	for i := 0; i < len(s); i++ {
		switch b := s[i]; {
		case b >= '0' && b <= '9':
			digits++
		case b == '-' || b == '+':
			if i != 0 {
				return false
			}
		case b == 0xC2 && i+1 < len(s) && s[i+1] == 0xA0 && i > 0:
			i++ // U+00A0
		case b == ',' || b == '.':
		default:
			return false
		}
	}
	return digits > 0
}

// uiFill writes the captures into a translation template: %d and %s take the
// next capture, %[n]d and %[n]s capture n, %% is a percent sign.
func uiFill(tmpl string, caps []string) string {
	var b strings.Builder
	b.Grow(len(tmpl) + 16)
	next := 0
	for i := 0; i < len(tmpl); i++ {
		ch := tmpl[i]
		if ch != '%' || i+1 >= len(tmpl) {
			b.WriteByte(ch)
			continue
		}
		switch tmpl[i+1] {
		case '%':
			b.WriteByte('%')
			i++
		case 'd', 's':
			if next < len(caps) {
				b.WriteString(caps[next])
			}
			next++
			i++
		case '[':
			// %[n]d / %[n]s with a one-digit n.
			if i+4 < len(tmpl) && tmpl[i+3] == ']' && tmpl[i+2] >= '1' && tmpl[i+2] <= '9' &&
				(tmpl[i+4] == 'd' || tmpl[i+4] == 's') {
				if k := int(tmpl[i+2] - '1'); k < len(caps) {
					b.WriteString(caps[k])
				}
				i += 4
			} else {
				b.WriteByte(ch)
			}
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

// uiParsePattern splits a key with placeholders; uikey.Parse holds the rules
// and tools/i18n-gaps uses the same function.
func uiParsePattern(key string) (lits []string, kinds []byte, ok bool) {
	return uikey.Parse(key)
}

// uiPlaceholders lists a string's placeholder letters in order (%[n]x counts
// as x); the catalogue test compares a key's with its value's.
func uiPlaceholders(s string) []byte {
	return uikey.Placeholders(s)
}

// uiParseCatalog decodes one catalogue file. Empty values are dropped (they
// would blank a label), as are keys whose value names other placeholders.
func uiParseCatalog(code string, data []byte) (*uiCatalog, error) {
	var f uiCatalogFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	c := &uiCatalog{
		code:  code,
		exact: make(map[string]string, len(f.Strings)),
		slow:  make(map[string]string, 256),
	}
	for k, raw := range f.Strings {
		if k == "" {
			continue
		}
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			// A plural value: an object of CLDR forms for a key with exactly
			// one %d count. A form whose placeholders do not match the key is
			// dropped, as a plain value's would be.
			var forms map[string]string
			if json.Unmarshal(raw, &forms) != nil {
				continue
			}
			lits, kinds, ok := uiParsePattern(k)
			if !ok || !uiPluralKeyKinds(kinds) {
				continue
			}
			valid := make(map[string]string, len(forms))
			for cat, form := range forms {
				if !uiPluralCategory(cat) || strings.TrimSpace(form) == "" {
					continue
				}
				if !uikey.SamePlaceholders(kinds, form) {
					continue
				}
				valid[cat] = form
			}
			if len(valid) > 0 {
				c.patterns = append(c.patterns, uiPattern{lits: lits, kinds: kinds, plurals: valid})
			}
			continue
		}
		if strings.TrimSpace(v) == "" {
			continue
		}
		if lits, kinds, ok := uiParsePattern(k); ok {
			if !uikey.SamePlaceholders(kinds, v) {
				continue
			}
			c.patterns = append(c.patterns, uiPattern{lits: lits, kinds: kinds, value: v})
			continue
		}
		// An exact key's translation has nothing to fill its placeholders
		// from: drawn as stored, "%s and %s" would appear verbatim on screen.
		if len(uiPlaceholders(v)) != 0 {
			continue
		}
		c.exact[k] = v
	}
	// Longest literal text first: "Deleted %d files from %s" must be tried
	// before "Deleted %s".
	sortPatternsBySpecificity(c.patterns)
	return c, nil
}

// sortPatternsBySpecificity orders patterns by the length of their literal
// text, longest first (insertion sort: a few hundred patterns, once).
func sortPatternsBySpecificity(ps []uiPattern) {
	litLen := func(p *uiPattern) int {
		n := 0
		for _, l := range p.lits {
			n += len(l)
		}
		return n
	}
	for i := 1; i < len(ps); i++ {
		for j := i; j > 0 && litLen(&ps[j]) > litLen(&ps[j-1]); j-- {
			ps[j], ps[j-1] = ps[j-1], ps[j]
		}
	}
}

// uiNormalizeLanguage maps a stored value onto an offered code ("pt_br",
// "PT-BR" and "pt" all mean Português (Brasil)); anything unknown is English.
func uiNormalizeLanguage(v string) string {
	v = strings.ReplaceAll(strings.TrimSpace(v), "_", "-")
	for _, l := range uiLanguages {
		if strings.EqualFold(v, l.Code) {
			return l.Code
		}
	}
	if strings.EqualFold(v, "pt") {
		return "pt-BR"
	}
	if code := uiLanguageLocaleAlias(v); code != "" {
		return code // "zh", "zh_CN", "zh-Hans" (uilangface.go)
	}
	return uiLanguageDefault
}

// uiLoadCatalog reads a language's file from the binary.
func uiLoadCatalog(code string) (*uiCatalog, error) {
	data, err := uiCatalogFiles.ReadFile("i18n/" + code + ".json")
	if err != nil {
		return nil, err
	}
	c, err := uiParseCatalog(code, data)
	if err != nil {
		return nil, err
	}
	uiMergeCatalogParts(c)
	return c, nil
}

// uiMergeCatalogParts adds i18n/<code>.<part>.json files (the first-run
// tour's strings are i18n/<code>.tour.json, onboarding_lang.go) to a loaded
// language. The main file wins where both name a key.
func uiMergeCatalogParts(c *uiCatalog) {
	parts, _ := fs.Glob(uiCatalogFiles, "i18n/"+c.code+".*.json")
	added := false
	for _, name := range parts {
		data, err := uiCatalogFiles.ReadFile(name)
		if err != nil {
			continue
		}
		p, err := uiParseCatalog(c.code, data)
		if err != nil {
			logWarn("i18n", "%s: %v", name, err)
			continue
		}
		for k, v := range p.exact {
			if _, ok := c.exact[k]; !ok {
				c.exact[k] = v
			}
		}
		if len(p.patterns) > 0 {
			c.patterns = append(c.patterns, p.patterns...)
			added = true
		}
	}
	if added {
		sortPatternsBySpecificity(c.patterns)
	}
}

// uiSetLanguage makes code the interface language. Text caches keyed by the
// English string (fitted and wrapped labels) are dropped so the switch shows
// on the next frame; texture caches are keyed by the drawn string and need
// nothing. Safe from any goroutine.
func uiSetLanguage(code string) {
	code = uiNormalizeLanguage(code)
	if code == uiLanguageCode() {
		return
	}
	if code == uiLanguageDefault {
		uiActive.Store(nil)
	} else {
		c, err := uiLoadCatalog(code)
		if err != nil {
			logWarn("i18n", "language %s: %v", code, err)
			return
		}
		uiActive.Store(c)
	}
	clearTextFitCache()
	clearAppLabelCache()
}

// uiLanguageApply puts the configured language in force. It runs where the
// user's settings are merged into a config (boot, hot reload, a restored
// backup); a config without the key means English.
func uiLanguageApply(config *Config) {
	if config == nil {
		return
	}
	// No key means English: a reset to defaults or a restored backup from
	// before this setting must not leave the previous language in force.
	v, _ := customValue(config.Variables.Custom, uiLanguageKey)
	// Japanese, Korean and Chinese wait for their face: English until it is
	// on the card, then the language (uilangface.go).
	// (uiSetLanguageDrawable reopens the fonts when the face changes.)
	if code := uiNormalizeLanguage(coerceString(v)); !uiSetLanguageDrawable(code) {
		uiLanguageFaceKeep(config, code, false)
	} else if code == "ar" && config != nil {
		// Arabic is right to left and needs its own keys: turn the Arabic
		// layout on and make it the one in use when Arabic is the language.
		vkEnableLayout(config, "ar")
		vkSetCurrentLayout(config, "ar")
	}
	// The clock and the date order, for the dates written off the main
	// thread (dateSeen in clockformat.go), follow the same settings.
	clockHour12(config)
	dateOrder(config)
}

// renderTextRaw is renderText without the interface language: for content
// (a note's body, a page line in the text browser) that must be drawn exactly
// as written even when a line happens to equal a catalogue key.
func renderTextRaw(renderer *sdl.Renderer, config *Config, font *ttf.Font, text string, color sdl.Color, x, y int32) (int32, int32) {
	processed := substituteVars(text, config.Variables.Custom)
	if processed == "" || font == nil {
		return 0, 0
	}
	return drawTextRun(renderer, config, font, sanitizeCached(font, processed), color, x, y)
}

// ── Settings row ──────────────────────────────────────────────────────────

// uiLanguageOptions are the stops of the Language row, each in its own
// language (those names are not catalogue keys, so they are never translated).
func uiLanguageOptions(*Config) []setOption {
	out := make([]setOption, 0, len(uiLanguages))
	for _, l := range uiLanguages {
		o := setOption{Value: l.Code, Label: uiLanguageLabel(l)}
		if e, ok := uiLanguageScriptFace(l.Code); ok && !uiLanguageDrawable(l.Code) {
			o.Note = "Downloads the " + e.Name + " font (" + uiFontSizeLabel(e.KB) + ") first"
		}
		out = append(out, o)
	}
	return out
}

// uiLanguageCurrent is the index of the language in force.
func uiLanguageCurrent(c *Config) int {
	code := uiLanguageCode()
	if c != nil && uiLangFace.want != "" {
		// A language waiting for its face is the one picked.
		if v, ok := customString(c.Variables.Custom, uiLanguageKey); ok && uiNormalizeLanguage(v) == uiLangFace.want {
			code = uiLangFace.want
		}
	}
	for i, l := range uiLanguages {
		if l.Code == code {
			return i
		}
	}
	return 0
}

// uiLanguageChoose saves and applies a language.
func uiLanguageChoose(c *Config, value string) {
	code := uiNormalizeLanguage(value)
	setStoreString(c, uiLanguageKey, code)
	if !uiSetLanguageDrawable(code) {
		// Its face first: the switch happens when it lands (uilangface.go).
		uiLanguageFaceKeep(c, code, true)
		return
	}
	setToast(uiT("Language") + ": " + uiLanguageNative(code))
}

// uiLanguageNative is a code's name in its own language (in English while
// the face that draws it is not here).
func uiLanguageNative(code string) string {
	for _, l := range uiLanguages {
		if l.Code == code {
			return uiLanguageLabel(l)
		}
	}
	return code
}
