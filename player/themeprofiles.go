package main

// themeprofiles.go — the font and surface recipe paired with each built-in
// theme. A colour preset's look stays Inter and glass (so choosing a colour
// never changes typography or card shape by itself), while the distinctive
// styles and mood palettes get a typeface and a chrome profile that fit them.
//
// Fonts name entries in uiFontCatalog and are downloaded on demand the first
// time their theme is picked (themefont.go), just like the Font setting; the
// built-in Inter is always used until the face is installed, or when the owner
// has chosen a font of their own.
//
// Profiles are applied in themes.go's init after every palette and conversion
// has been registered, so an id here that does not exist is simply skipped.

type themeLookProfile struct {
	font  string // uiFontCatalog id, or "" for Inter
	style string // themeChromeStyles key, or "" for glass
}

var themeLookProfiles = map[string]themeLookProfile{
	// Reading, editorial and quiet palettes.
	"library":          {"", "paper"}, // Library keeps Inter; its own serif dresses headings (themelibrary.go)
	"convert-library":  {"", "paper"},
	"paper":            {"atkinson", "paper"},
	"convert-paper":    {"atkinson", "paper"},
	"eink":             {"atkinson", "paper"},
	"convert-eink":     {"atkinson", "paper"},
	"solarized-light":  {"atkinson", "paper"},
	"convert-solarized": {"atkinson", "paper"},
	"sand":             {"atkinson", "paper"},
	"moss":             {"atkinson", "paper"},
	"convert-moss":     {"atkinson", "paper"},
	"candlelight":      {"atkinson", "paper"},
	"everforest":       {"atkinson", "paper"},
	"convert-essentials": {"atkinson", "flat"},
	"essentials":       {"atkinson", "flat"},
	"light":            {"atkinson", "flat"},
	"highcontrast":     {"atkinson", "flat"},
	"cb-deuteranopia":  {"atkinson", "flat"},
	"cb-protanopia":    {"atkinson", "flat"},
	"cb-tritanopia":    {"atkinson", "flat"},
	"oled":             {"atkinson", "flat"},
	"minimal":          {"atkinson", "flat"},
	"convert-minimal":  {"atkinson", "flat"},

	// Cool, crisp palettes and their experience looks.
	"nord":             {"atkinson", "flat"},
	"convert-nord":     {"atkinson", "flat"},
	"aurora":           {"atkinson", "flat"},
	"convert-aurora":   {"atkinson", "flat"},
	"arctic":           {"atkinson", "flat"},
	"convert-arctic":   {"atkinson", "flat"},
	"oceanglass":       {"atkinson", "flat"},
	"convert-oceanglass": {"atkinson", "flat"},
	"ocean":            {"atkinson", "flat"},
	"convert-deepreef": {"atkinson", "flat"},
	"midnight":         {"sharetechmono", "flat"},
	"convert-moonbase": {"sharetechmono", "flat"},
	"cobalt":           {"sharetechmono", "outlined"},
	"convert-cobalt":   {"sharetechmono", "outlined"},

	// Phone launchers and bright console styles: round, plush cards.
	"ioslight":         {"poppins", "elevated"},
	"convert-ios":      {"poppins", "elevated"},
	"androidlight":     {"poppins", "elevated"},
	"convert-android":  {"poppins", "elevated"},
	"switch":           {"poppins", "elevated"},
	"convert-switch":   {"poppins", "elevated"},
	"switch-dark":      {"poppins", "elevated"},
	"convert-switch-dark": {"poppins", "elevated"},
	"wii":              {"poppins", "elevated"},
	"convert-wii":      {"poppins", "elevated"},
	"dreamcast":        {"poppins", "elevated"},
	"convert-dreamcast": {"poppins", "elevated"},
	"cute":             {"comicneue", "elevated"},
	"girly":            {"comicneue", "elevated"},
	"sakura":           {"poppins", "elevated"},
	"convert-sakuramarket": {"poppins", "elevated"},
	"lavender":         {"poppins", "elevated"},
	"orchid":           {"poppins", "elevated"},
	"convert-orchid":   {"poppins", "elevated"},
	"anime":            {"poppins", "elevated"},

	// Modern console dashboards: sporty display sans.
	"ps5":              {"kanit", "elevated"},
	"convert-ps5":      {"kanit", "elevated"},
	"ps4":              {"kanit", "elevated"},
	"convert-ps4":      {"kanit", "elevated"},
	"xbox":             {"kanit", "flat"},
	"convert-xbox":     {"kanit", "flat"},
	"xboxone":          {"kanit", "outlined"},
	"convert-xboxone":  {"kanit", "outlined"},
	"xbox360":          {"kanit", "elevated"},
	"convert-xbox360":  {"kanit", "elevated"},
	"n64":              {"kanit", "outlined"},
	"convert-n64":      {"kanit", "outlined"},
	"segablue":         {"kanit", "elevated"},
	"convert-segablue": {"kanit", "elevated"},
	"gamecube":         {"kanit", "flat"},
	"convert-gamecube": {"kanit", "flat"},
	"synthwave":        {"kanit", "outlined"},
	"convert-synthwave": {"kanit", "outlined"},
	"vaporwave":        {"kanit", "elevated"},
	"cyberpunk":        {"sharetechmono", "outlined"},
	"convert-neonraceway": {"sharetechmono", "outlined"},
	"arcade":           {"pressstart", "outlined"},
	"convert-arcade":   {"pressstart", "outlined"},
	"convert-velvetarcade": {"kanit", "flat"},
	"tangerine":        {"poppins", "elevated"},
	"convert-tangerine": {"poppins", "elevated"},
	"ruby":             {"kanit", "elevated"},
	"convert-ruby":     {"kanit", "elevated"},
	"ember":            {"kanit", "flat"},
	"convert-ember":    {"kanit", "flat"},
	"sunset":           {"kanit", "flat"},
	"convert-sunsetstrip": {"kanit", "flat"},
	"forest":           {"atkinson", "flat"},
	"convert-forest":   {"atkinson", "flat"},
	"gruvbox":          {"atkinson", "flat"},
	"catppuccin":       {"atkinson", "flat"},
	"tokyonight":       {"sharetechmono", "outlined"},
	"rosepine":         {"atkinson", "paper"},
	"solarized-dark":   {"atkinson", "flat"},
	"dracula":          {"sharetechmono", "outlined"},

	// Phosphor, terminal and 8-bit looks.
	"terminal":         {"sharetechmono", "terminal"},
	"convert-terminal": {"sharetechmono", "terminal"},
	"matrix":           {"vt323", "terminal"},
	"convert-pixelrain": {"vt323", "terminal"},
	"amber":            {"vt323", "terminal"},
	"convert-amber":    {"vt323", "terminal"},
	"pipboy":           {"vt323", "terminal"},
	"convert-pipboy":   {"vt323", "terminal"},
	"fallout":          {"vt323", "terminal"},
	"convert-radiovault": {"vt323", "terminal"},
	"dmg":              {"silkscreen", "outlined"},
	"convert-dmg":      {"silkscreen", "outlined"},
	"atari2600":        {"pressstart", "outlined"},
	"convert-atari2600": {"pressstart", "outlined"},
	"ps1":              {"silkscreen", "outlined"},
	"convert-ps1":      {"silkscreen", "outlined"},
	"ps2":              {"sharetechmono", "outlined"},
	"convert-ps2":      {"sharetechmono", "outlined"},
	"ps3":              {"kanit", "elevated"},
	"convert-ps3":      {"kanit", "elevated"},
	"psp":              {"kanit", "elevated"},
	"convert-psp":      {"kanit", "elevated"},
	"snes":             {"silkscreen", "outlined"},
	"convert-snes":     {"silkscreen", "outlined"},
	"megadrive":        {"pressstart", "outlined"},
	"convert-megadrive": {"pressstart", "outlined"},
}

// applyThemeLookProfiles attaches the font and surface recipe to each shipped
// preset. It is called once, at the end of themes.go's init.
func applyThemeLookProfiles() {
	for id, look := range themeLookProfiles {
		p, ok := themePresets[id]
		if !ok {
			continue
		}
		if look.font != "" && themeFontValid(look.font) {
			p.Font = look.font
		}
		if look.style != "" && themeChromeValid(look.style) {
			p.Style = look.style
		}
		themePresets[id] = p
	}
}
