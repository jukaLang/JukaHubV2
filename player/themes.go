package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ThemePreset represents a complete visual theme.
// ThemePresetKind is which tab of the gallery a preset belongs to. Colour
// presets repaint the interface; a total conversion repaints it *and* rearranges
// it, which is why the two are not offered in one list: picking a colour should
// never move a card.
type ThemePresetKind int

const (
	themeKindColour ThemePresetKind = iota
	themeKindConversion
)

type ThemePreset struct {
	Name string
	// Kind groups the preset in the gallery. The zero value is a colour
	// preset, so every entry below stays a palette unless it says otherwise.
	Kind ThemePresetKind
	// Pattern is an optional backdrop pattern ("scanlines", "grid", "dots",
	// "grain") drawn behind the backdrop blooms and above the base colour.
	// Empty means no pattern (the shipped look). It uses a cached tile
	// texture and respects accessibility overrides.
	Pattern string
	// Summary is what a conversion card says under its name, and what its
	// toast adds: a conversion is a claim about the layout, so it has to name
	// the layout.
	Summary string
	// Arrangement is the home layout a conversion installs (see
	// homeArrangementCustom and friends). Empty means "leave the layout alone",
	// which is what every colour preset does.
	Arrangement string
	// Bloom and Bloom2 are the backdrop's two glows (#rrggbb): one behind the
	// content, one in the far corner (themeBackdropBlooms). Empty keeps the
	// shipped pair, the accent and Home's violet.
	Bloom  string
	Bloom2 string
	// The console look (themeconsole.go), all optional: each zero value keeps
	// Home exactly as it is drawn without it. CarouselStyle reshapes the
	// Carousel layout's row ("shelf": small tiles along the top-left, the
	// focused one big with its name beside it; "strip": one row of large
	// equal squares the focus walks along; "hub": PS5 Style's welcome hub,
	// themeps5hub.go; "library" dresses the Tabs Home instead, the Library
	// theme, themelibrary.go). TileRadius is the tiles' corner
	// radius in design px (2..32; 0 keeps 20). FocusRing colours the focused
	// tile's ring (#rrggbb; empty is the accent), and FocusRing2 is the colour
	// it pulses toward for a moment after each move.
	CarouselStyle string
	TileRadius    int32
	FocusRing     string
	FocusRing2    string
	// ConsoleAccents maps canonical console names ("SNES", "PlayStation") to
	// accent colours (#rrggbb). The Games library eases its focused highlight
	// and focus rings to the accent of the console under the focus
	// (consoleaccents.go). Empty keeps the theme accent everywhere.
	ConsoleAccents map[string]string
	// BoxArtAccents, when pointing at false, keeps the library from taking
	// its accent from the focused game's box art (boxartaccent.go); nil or
	// true keeps that on. ConsoleAccents wins when a console has its own.
	BoxArtAccents *bool
	// Font is an optional uiFontCatalog id (or "file:<name>") the theme draws
	// in when the owner has not picked a font of their own. It is installed on
	// demand through the same downloader as Settings → Display → Font
	// (themefont.go); empty keeps Inter.
	Font string
	// Style is the surface recipe (themechrome.go): "flat", "outlined",
	// "terminal", "paper" or "elevated", with "" / "glass" for the shipped
	// frosted-pane look. It changes fill/edge strength, ring weight and corner
	// roundness, not just colour.
	Style string
	// GlassFill and GlassEdge, when set, override the surface recipe's glass
	// fill and edge strength for this theme alone, in percent of the shipped
	// glass (0..300; 100 is the shipped strength). Nil keeps the style's own
	// values. A theme file sets them with "glassFill" and "glassEdge"
	// (theme_glass.go).
	GlassFill *float64
	GlassEdge *float64

	Background    string
	ButtonColor   string
	LabelColor    string
	InputColor    string
	Surface       string
	SurfaceAlt    string
	SurfaceRaised string
	TextPrimary   string
	TextSecondary string
	TextTertiary  string
	BorderSubtle  string
	BorderDefault string
	BorderFocus   string
	Success       string
	Warning       string
	Danger        string
	Info          string
	Overlay       string
}

var themePresets = map[string]ThemePreset{
	"dark": {
		Name:          "Dark",
		Background:    "#0f1115",
		ButtonColor:   "#1c2230",
		LabelColor:    "#e8eefc",
		InputColor:    "#141a26",
		Surface:       "#12141a",
		SurfaceAlt:    "#1a1d26",
		SurfaceRaised: "#222633",
		TextPrimary:   "#f5f8ff",
		TextSecondary: "#c3d0e6",
		TextTertiary:  "#919cab",
		BorderSubtle:  "#ffffff12",
		BorderDefault: "#ffffff23",
		BorderFocus:   "#ffffff78",
		Success:       "#2ecc71",
		Warning:       "#f1c40f",
		Danger:        "#e74c3c",
		Info:          "#3498db",
		Overlay:       "#0c0e1440",
		FocusRing:     "#3498db",
		FocusRing2:    "#f5f8ff",
		TileRadius:    8,
	},
	"light": {
		Name:          "Light",
		Background:    "#f0f2f5",
		ButtonColor:   "#ffffff",
		LabelColor:    "#1a1d26",
		InputColor:    "#e8eaef",
		Surface:       "#ffffff",
		SurfaceAlt:    "#f8f9fb",
		SurfaceRaised: "#ffffff",
		TextPrimary:   "#1a1d26",
		TextSecondary: "#3a3f4b",
		TextTertiary:  "#686f7d",
		BorderSubtle:  "#00000010",
		BorderDefault: "#00000020",
		BorderFocus:   "#00000050",
		Success:       "#27ae60",
		Warning:       "#f39c12",
		Danger:        "#c0392b",
		Info:          "#2980b9",
		Overlay:       "#f0f2f599",
		FocusRing:     "#2980b9",
		FocusRing2:    "#1a1d26",
		TileRadius:    8,
	},
	"oled": {
		Name:          "OLED",
		Background:    "#000000",
		ButtonColor:   "#0a0a0a",
		LabelColor:    "#ffffff",
		InputColor:    "#050505",
		Surface:       "#000000",
		SurfaceAlt:    "#050505",
		SurfaceRaised: "#0a0a0a",
		TextPrimary:   "#ffffff",
		TextSecondary: "#cccccc",
		TextTertiary:  "#888888",
		BorderSubtle:  "#ffffff15",
		BorderDefault: "#ffffff30",
		BorderFocus:   "#ffffff80",
		Success:       "#00ff88",
		Warning:       "#ffdd00",
		Danger:        "#ff3333",
		Info:          "#00aaff",
		Overlay:       "#000000cc",
		FocusRing:     "#00aaff",
		FocusRing2:    "#ffffff",
		TileRadius:    4,
	},
	"midnight": {
		Name:          "Midnight",
		Background:    "#090b14",
		ButtonColor:   "#151927",
		LabelColor:    "#f5f7ff",
		InputColor:    "#0f1320",
		Surface:       "#0d1018",
		SurfaceAlt:    "#151927",
		SurfaceRaised: "#1c2130",
		TextPrimary:   "#f5f7ff",
		TextSecondary: "#9aa4b8",
		TextTertiary:  "#6c7a94",
		BorderSubtle:  "#ffffff0c",
		BorderDefault: "#ffffff1a",
		BorderFocus:   "#6ee7ff66",
		Success:       "#48d597",
		Warning:       "#ffbf69",
		Danger:        "#ff647c",
		Info:          "#6ee7ff",
		Overlay:       "#05060bcc",
		FocusRing:     "#6ee7ff",
		FocusRing2:    "#f5f7ff",
		TileRadius:    10,
	},
	// hub matches the shipped home-screen palette so the whole app stays
	// coherent with the TSP home design (dark blue background, cyan accent).
	// Its steps mirror the design tokens in design.go: a button or card that
	// only sits 1.1:1 above the page reads as the same colour on a handheld.
	"hub": {
		Name:          "Hub",
		Background:    "#070B12",
		ButtonColor:   "#2E4061",
		LabelColor:    "#F6F8FC",
		InputColor:    "#121A29",
		Surface:       "#1B2029",
		SurfaceAlt:    "#242B37",
		SurfaceRaised: "#2D3644",
		TextPrimary:   "#F6F8FC",
		TextSecondary: "#B4C1D4",
		TextTertiary:  "#8FA0BA",
		BorderSubtle:  "#ffffff16",
		BorderDefault: "#3A4B6B",
		BorderFocus:   "#55D6FF",
		Success:       "#57D68D",
		Warning:       "#FFCB66",
		Danger:        "#FF7A88",
		Info:          "#55D6FF",
		Overlay:       "#070B12cc",
		FocusRing:     "#55D6FF",
		FocusRing2:    "#F6F8FC",
		TileRadius:    8,
	},
	// ocean is a deep blue palette with a cyan accent, built for long
	// reading sessions on the TSP screen.
	"ocean": {
		Name:          "Ocean",
		Background:    "#0B1526",
		ButtonColor:   "#142740",
		LabelColor:    "#E8F1FF",
		InputColor:    "#0E1C31",
		Surface:       "#0E1B30",
		SurfaceAlt:    "#152943",
		SurfaceRaised: "#1C3558",
		TextPrimary:   "#F0F6FF",
		TextSecondary: "#A9BFDD",
		TextTertiary:  "#6E86A8",
		BorderSubtle:  "#ffffff0e",
		BorderDefault: "#2E4A73",
		BorderFocus:   "#4FC3FF",
		Success:       "#3DDC97",
		Warning:       "#FFC864",
		Danger:        "#FF6B7A",
		Info:          "#4FC3FF",
		Overlay:       "#0B1526cc",
		FocusRing:     "#4FC3FF",
		FocusRing2:    "#F0F6FF",
		TileRadius:    10,
	},
	// sunset is a warm dark palette with a coral accent; it keeps the deep
	// background for contrast while giving the UI a warmer personality.
	"sunset": {
		Name:          "Sunset",
		Background:    "#1A0F14",
		ButtonColor:   "#2B1A24",
		LabelColor:    "#FFF0F3",
		InputColor:    "#201219",
		Surface:       "#201219",
		SurfaceAlt:    "#2B1A24",
		SurfaceRaised: "#3A2531",
		TextPrimary:   "#FFF5F7",
		TextSecondary: "#E0B8C2",
		TextTertiary:  "#A97E8B",
		BorderSubtle:  "#ffffff12",
		BorderDefault: "#4A2F3C",
		BorderFocus:   "#FF9E7D",
		Success:       "#6EE7A8",
		Warning:       "#FFCB66",
		Danger:        "#FF6B7A",
		Info:          "#FF9E7D",
		Overlay:       "#1A0F14cc",
		FocusRing:     "#FF9E7D",
		FocusRing2:    "#FFF5F7",
		TileRadius:    10,
	},
	// highcontrast is the accessibility preset: pure black, pure white text
	// and a yellow accent, so every edge clears WCAG AAA at the TSP's size.
	"highcontrast": {
		Name:          "High Contrast",
		Background:    "#000000",
		ButtonColor:   "#000000",
		LabelColor:    "#ffffff",
		InputColor:    "#000000",
		Surface:       "#000000",
		SurfaceAlt:    "#0a0a0a",
		SurfaceRaised: "#141414",
		TextPrimary:   "#ffffff",
		TextSecondary: "#ffffff",
		TextTertiary:  "#e6e6e6",
		BorderSubtle:  "#ffffff80",
		BorderDefault: "#ffffff",
		BorderFocus:   "#ffee00",
		Success:       "#00ff5a",
		Warning:       "#ffee00",
		Danger:        "#ff2d2d",
		Info:          "#ffee00",
		Overlay:       "#000000e6",
		FocusRing:     "#ffee00",
		FocusRing2:    "#ffffff",
		TileRadius:    2,
	},
	// The three colour-blind palettes below are built from the Okabe–Ito set,
	// whose colours stay distinguishable under each dichromacy. They are
	// approximations of a whole design discipline, not a cure: they exist so a
	// player who cannot separate the default red/green status colours still sees
	// success, warning and error as three different things.
	"cb-deuteranopia": {
		Name:          "Deuteranopia Safe",
		Background:    "#0d1117",
		ButtonColor:   "#1b2534",
		LabelColor:    "#f2f6ff",
		InputColor:    "#131a24",
		Surface:       "#10161f",
		SurfaceAlt:    "#18202c",
		SurfaceRaised: "#202a38",
		TextPrimary:   "#f2f6ff",
		TextSecondary: "#b9c6d8",
		TextTertiary:  "#8b98aa",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#ffffff26",
		BorderFocus:   "#56b4e9cc",
		Success:       "#009e73",
		Warning:       "#e69f00",
		Danger:        "#d55e00",
		Info:          "#56b4e9",
		Overlay:       "#0b0f14cc",
		FocusRing:     "#56b4e9",
		FocusRing2:    "#f2f6ff",
		TileRadius:    6,
	},
	"cb-protanopia": {
		Name:          "Protanopia Safe",
		Background:    "#0e1116",
		ButtonColor:   "#1c2431",
		LabelColor:    "#f6f5ec",
		InputColor:    "#141a22",
		Surface:       "#11161d",
		SurfaceAlt:    "#1a212a",
		SurfaceRaised: "#232b35",
		TextPrimary:   "#f6f5ec",
		TextSecondary: "#c2c8cf",
		TextTertiary:  "#94a0ab",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#ffffff26",
		BorderFocus:   "#f0e442cc",
		Success:       "#0072b2",
		Warning:       "#e69f00",
		Danger:        "#cc79a7",
		Info:          "#56b4e9",
		Overlay:       "#0c0f14cc",
		FocusRing:     "#56b4e9",
		FocusRing2:    "#f6f5ec",
		TileRadius:    6,
	},
	"cb-tritanopia": {
		Name:          "Tritanopia Safe",
		Background:    "#101316",
		ButtonColor:   "#1f242a",
		LabelColor:    "#f4f6f5",
		InputColor:    "#15191d",
		Surface:       "#12161a",
		SurfaceAlt:    "#1b2026",
		SurfaceRaised: "#242b32",
		TextPrimary:   "#f4f6f5",
		TextSecondary: "#c0c9cb",
		TextTertiary:  "#8f9a9c",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#ffffff26",
		BorderFocus:   "#e69f00cc",
		Success:       "#009e73",
		Warning:       "#e69f00",
		Danger:        "#d55e00",
		Info:          "#cc79a7",
		Overlay:       "#0c0f12cc",
		FocusRing:     "#cc79a7",
		FocusRing2:    "#f4f6f5",
		TileRadius:    6,
	},
	// Colour-first presets keep the dark shell but tint every surface, so the
	// theme reads as "red" or "green" without losing legibility.
	"red": {
		Name:          "Red",
		Background:    "#140708",
		ButtonColor:   "#241014",
		LabelColor:    "#ffecec",
		InputColor:    "#1b0a0c",
		Surface:       "#1b0a0c",
		SurfaceAlt:    "#241014",
		SurfaceRaised: "#32161b",
		TextPrimary:   "#fff0f0",
		TextSecondary: "#e8b4b8",
		TextTertiary:  "#b07a80",
		BorderSubtle:  "#ff6b6b18",
		BorderDefault: "#3d1d22",
		BorderFocus:   "#ff6b6b",
		Success:       "#6ee7a8",
		Warning:       "#ffcb66",
		Danger:        "#ff3b3b",
		Info:          "#ff6b6b",
		Overlay:       "#140708cc",
		FocusRing:     "#ff6b6b",
		FocusRing2:    "#fff0f0",
		TileRadius:    8,
	},
	"green": {
		Name:          "Green",
		Background:    "#07120c",
		ButtonColor:   "#0e2418",
		LabelColor:    "#e9fff1",
		InputColor:    "#0a1a11",
		Surface:       "#0a1a11",
		SurfaceAlt:    "#0e2418",
		SurfaceRaised: "#143020",
		TextPrimary:   "#effff5",
		TextSecondary: "#a8d8bc",
		TextTertiary:  "#6fa384",
		BorderSubtle:  "#4ade8018",
		BorderDefault: "#1d4530",
		BorderFocus:   "#4ade80",
		Success:       "#34d399",
		Warning:       "#fbbf24",
		Danger:        "#f87171",
		Info:          "#4ade80",
		Overlay:       "#07120ccc",
		FocusRing:     "#4ade80",
		FocusRing2:    "#effff5",
		TileRadius:    8,
	},
	"blue": {
		Name:          "Blue",
		Background:    "#071426",
		ButtonColor:   "#0f2542",
		LabelColor:    "#eaf4ff",
		InputColor:    "#0a1c33",
		Surface:       "#0a1c33",
		SurfaceAlt:    "#0f2542",
		SurfaceRaised: "#153152",
		TextPrimary:   "#f2f8ff",
		TextSecondary: "#a9c6e8",
		TextTertiary:  "#6f8fb5",
		BorderSubtle:  "#60a5fa18",
		BorderDefault: "#1d4166",
		BorderFocus:   "#60a5fa",
		Success:       "#34d399",
		Warning:       "#fbbf24",
		Danger:        "#fb7185",
		Info:          "#60a5fa",
		Overlay:       "#071426cc",
		FocusRing:     "#60a5fa",
		FocusRing2:    "#f2f8ff",
		TileRadius:    8,
	},
	// anime: deep indigo shell with a hot-pink accent, the look of a late-night
	// anime OP title card.
	"anime": {
		Name:          "Anime",
		Background:    "#12091f",
		ButtonColor:   "#2e1d52",
		LabelColor:    "#f7ecff",
		InputColor:    "#1a1030",
		Surface:       "#1a1030",
		SurfaceAlt:    "#221640",
		SurfaceRaised: "#2e1d52",
		TextPrimary:   "#fbf3ff",
		TextSecondary: "#cbb3e8",
		TextTertiary:  "#937fba",
		BorderSubtle:  "#ff5fa21c",
		BorderDefault: "#3a2760",
		BorderFocus:   "#ff5fa2",
		Success:       "#5eead4",
		Warning:       "#ffd166",
		Danger:        "#ff6b81",
		Info:          "#ff5fa2",
		Overlay:       "#12091fcc",
		FocusRing:     "#ff5fa2",
		FocusRing2:    "#fbf3ff",
		TileRadius:    16,
	},
	// cute: a light pastel shell with strawberry-milk accents.
	"cute": {
		Name:          "Cute",
		Background:    "#fff7fb",
		ButtonColor:   "#ffd6e8",
		LabelColor:    "#3d2230",
		InputColor:    "#fff0f7",
		Surface:       "#ffffff",
		SurfaceAlt:    "#ffeef6",
		SurfaceRaised: "#ffe3f0",
		TextPrimary:   "#3d2230",
		TextSecondary: "#7a5568",
		TextTertiary:  "#8e687c",
		BorderSubtle:  "#00000010",
		BorderDefault: "#f0c4d8",
		BorderFocus:   "#ff8fb8",
		Success:       "#3fbf8f",
		Warning:       "#e0a800",
		// A deep red, not another pink: the old danger sat 5 degrees from
		// the palette's accent after both were darkened for the light page,
		// so an error and a now-playing highlight read as the same state.
		Danger:     "#b3261e",
		Info:       "#ff7aa8",
		Overlay:    "#fff7fb99",
		FocusRing:  "#ff7aa8",
		FocusRing2: "#3d2230",
		TileRadius: 18,
	},
	// girly: hot pink and rose on a warm white shell.
	"girly": {
		Name:          "Girly",
		Background:    "#fff0f7",
		ButtonColor:   "#ffc7df",
		LabelColor:    "#3a1226",
		InputColor:    "#ffe6f2",
		Surface:       "#fff6fa",
		SurfaceAlt:    "#ffe6f2",
		SurfaceRaised: "#ffd9ea",
		TextPrimary:   "#3a1226",
		TextSecondary: "#7d4a63",
		TextTertiary:  "#985e79",
		BorderSubtle:  "#00000012",
		BorderDefault: "#ffb3d1",
		BorderFocus:   "#e0457b",
		Success:       "#2eb67d",
		Warning:       "#d99a00",
		Danger:        "#d7263d",
		Info:          "#e0457b",
		Overlay:       "#fff0f799",
		FocusRing:     "#e0457b",
		FocusRing2:    "#3a1226",
		TileRadius:    18,
	},
	// sakura: soft blossom tones for long reading sessions in daylight.
	"sakura": {
		Name:          "Sakura",
		Background:    "#fff6f4",
		ButtonColor:   "#ffdcd6",
		LabelColor:    "#3b2523",
		InputColor:    "#ffefec",
		Surface:       "#fffdfc",
		SurfaceAlt:    "#ffeae6",
		SurfaceRaised: "#ffdcd6",
		TextPrimary:   "#3b2523",
		TextSecondary: "#7a5652",
		TextTertiary:  "#916862",
		BorderSubtle:  "#00000010",
		BorderDefault: "#f3ccc4",
		BorderFocus:   "#ff7f9c",
		Success:       "#4fbf8b",
		Warning:       "#d99b2b",
		// Deep red against the blossom accent, for the same reason as Cute:
		// the two pinks converged once adjusted for the light page.
		Danger:     "#b3261e",
		Info:       "#ff7f9c",
		Overlay:    "#fff6f499",
		FocusRing:  "#ff7f9c",
		FocusRing2: "#3b2523",
		TileRadius: 14,
	},
	// lavender: gentle violet in the light range, easier on the eyes than white.
	"lavender": {
		Name:          "Lavender",
		Background:    "#f4f1fb",
		ButtonColor:   "#e3daf7",
		LabelColor:    "#241a3a",
		InputColor:    "#efe9fa",
		Surface:       "#fbf9ff",
		SurfaceAlt:    "#efe9fa",
		SurfaceRaised: "#e3daf7",
		TextPrimary:   "#241a3a",
		TextSecondary: "#5b4a7d",
		TextTertiary:  "#7965a0",
		BorderSubtle:  "#00000010",
		BorderDefault: "#d6c8f0",
		BorderFocus:   "#7c5cff",
		Success:       "#2fa37a",
		Warning:       "#c98f1e",
		Danger:        "#d64560",
		Info:          "#7c5cff",
		Overlay:       "#f4f1fb99",
		FocusRing:     "#7c5cff",
		FocusRing2:    "#241a3a",
		TileRadius:    14,
	},
	// sand: warm paper tones, built for daylight reading.
	"sand": {
		Name:          "Sand",
		Background:    "#f6efe4",
		ButtonColor:   "#e6d6bd",
		LabelColor:    "#2f2618",
		InputColor:    "#f0e5d3",
		Surface:       "#fdf8f0",
		SurfaceAlt:    "#f0e5d3",
		SurfaceRaised: "#e6d6bd",
		TextPrimary:   "#2f2618",
		TextSecondary: "#6b5a42",
		TextTertiary:  "#7c6b51",
		BorderSubtle:  "#00000010",
		BorderDefault: "#d9c7a9",
		BorderFocus:   "#b4762e",
		Success:       "#3f8f63",
		// A clearer golden warning: the old value sat one hue step from the
		// amber accent, so warning and now-playing looked identical.
		Warning:    "#c28a00",
		Danger:     "#b23f38",
		Info:       "#b4762e",
		Overlay:    "#f6efe499",
		FocusRing:  "#b4762e",
		FocusRing2: "#2f2618",
		TileRadius: 12,
	},
	// nord: the muted arctic blue-grey palette.
	"nord": {
		Name:          "Nord",
		Background:    "#2e3440",
		ButtonColor:   "#434c5e",
		LabelColor:    "#eceff4",
		InputColor:    "#3b4252",
		Surface:       "#3b4252",
		SurfaceAlt:    "#434c5e",
		SurfaceRaised: "#4c566a",
		TextPrimary:   "#eceff4",
		TextSecondary: "#d8dee9",
		TextTertiary:  "#a3abbd",
		BorderSubtle:  "#eceff418",
		BorderDefault: "#4c566a",
		BorderFocus:   "#88c0d0",
		Success:       "#a3be8c",
		Warning:       "#ebcb8b",
		Danger:        "#bf616a",
		Info:          "#88c0d0",
		Overlay:       "#2e3440cc",
		FocusRing:     "#88c0d0",
		FocusRing2:    "#eceff4",
		TileRadius:    10,
	},
	// gruvbox: the warm, high-contrast retro terminal palette.
	"gruvbox": {
		Name:          "Gruvbox",
		Background:    "#282828",
		ButtonColor:   "#3c3836",
		LabelColor:    "#fbf1c7",
		InputColor:    "#32302f",
		Surface:       "#32302f",
		SurfaceAlt:    "#3c3836",
		SurfaceRaised: "#504945",
		TextPrimary:   "#fbf1c7",
		TextSecondary: "#d5c4a1",
		TextTertiary:  "#a89984",
		BorderSubtle:  "#fbf1c718",
		BorderDefault: "#665c54",
		BorderFocus:   "#fabd2f",
		Success:       "#b8bb26",
		Warning:       "#fabd2f",
		Danger:        "#fb4934",
		Info:          "#83a598",
		Overlay:       "#282828cc",
		FocusRing:     "#83a598",
		FocusRing2:    "#fbf1c7",
		TileRadius:    6,
	},
	"dracula": {
		Name:          "Dracula",
		Background:    "#282a36",
		ButtonColor:   "#44475a",
		LabelColor:    "#f8f8f2",
		InputColor:    "#21222c",
		Surface:       "#21222c",
		SurfaceAlt:    "#343746",
		SurfaceRaised: "#44475a",
		TextPrimary:   "#f8f8f2",
		TextSecondary: "#c8cad8",
		TextTertiary:  "#8390b7",
		BorderSubtle:  "#f8f8f218",
		BorderDefault: "#44475a",
		BorderFocus:   "#bd93f9",
		Success:       "#50fa7b",
		Warning:       "#f1fa8c",
		Danger:        "#ff5555",
		Info:          "#8be9fd",
		Overlay:       "#282a36cc",
		FocusRing:     "#8be9fd",
		FocusRing2:    "#f8f8f2",
		TileRadius:    8,
	},
	// catppuccin: the Mocha variant of the Catppuccin palette — warm pastels
	// on a blue-black base, with mauve as the focus edge.
	"catppuccin": {
		Name:          "Catppuccin",
		Bloom:         "#cba6f7",
		Bloom2:        "#89b4fa",
		Background:    "#1e1e2e",
		ButtonColor:   "#313244",
		LabelColor:    "#cdd6f4",
		InputColor:    "#313244",
		Surface:       "#181825",
		SurfaceAlt:    "#313244",
		SurfaceRaised: "#45475a",
		TextPrimary:   "#cdd6f4",
		TextSecondary: "#bac2de",
		TextTertiary:  "#a6adc8",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#585b70",
		BorderFocus:   "#cba6f7",
		Success:       "#a6e3a1",
		Warning:       "#f9e2af",
		Danger:        "#f38ba8",
		Info:          "#89b4fa",
		Overlay:       "#1e1e2ecc",
		FocusRing:     "#89b4fa",
		FocusRing2:    "#cdd6f4",
		TileRadius:    12,
	},
	// tokyonight: Tokyo Night's Storm scheme — indigo-black page, sky-blue
	// accent, and the rose / amber / green status trio.
	"tokyonight": {
		Name:          "Tokyo Night",
		Bloom:         "#7aa2f7",
		Bloom2:        "#bb9af7",
		Background:    "#16161e",
		ButtonColor:   "#292e42",
		LabelColor:    "#c0caf5",
		InputColor:    "#1c1f2e",
		Surface:       "#1f2335",
		SurfaceAlt:    "#24283b",
		SurfaceRaised: "#292e42",
		TextPrimary:   "#c0caf5",
		TextSecondary: "#a9b1d6",
		TextTertiary:  "#939aa9",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#3b4261",
		BorderFocus:   "#7aa2f7",
		Success:       "#9ece6a",
		Warning:       "#e0af68",
		Danger:        "#f7768e",
		Info:          "#7aa2f7",
		Overlay:       "#16161ecc",
		FocusRing:     "#7aa2f7",
		FocusRing2:    "#c0caf5",
		TileRadius:    10,
	},
	// rosepine: Rosé Pine Moon — a deep violet base with rose, gold and foam.
	"rosepine": {
		Name:          "Rosé Pine",
		Bloom:         "#c4a7e7",
		Bloom2:        "#eb6f92",
		Background:    "#191724",
		ButtonColor:   "#26233a",
		LabelColor:    "#e0def4",
		InputColor:    "#26233a",
		Surface:       "#1f1d2e",
		SurfaceAlt:    "#26233a",
		SurfaceRaised: "#3b3654",
		TextPrimary:   "#e0def4",
		TextSecondary: "#c9c5de",
		TextTertiary:  "#a8a3c2",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#44415a",
		BorderFocus:   "#c4a7e7",
		Success:       "#9ccfd8",
		Warning:       "#f6c177",
		Danger:        "#eb6f92",
		Info:          "#c4a7e7",
		Overlay:       "#191724cc",
		FocusRing:     "#c4a7e7",
		FocusRing2:    "#e0def4",
		TileRadius:    12,
	},
	// everforest: Everforest Dark — mossy greens on a cool grey-green shell.
	"everforest": {
		Name:          "Everforest",
		Bloom:         "#a7c080",
		Bloom2:        "#7fbbb3",
		Background:    "#2d353b",
		ButtonColor:   "#394247",
		LabelColor:    "#d3c6aa",
		InputColor:    "#262d31",
		Surface:       "#262d31",
		SurfaceAlt:    "#2f373c",
		SurfaceRaised: "#394247",
		TextPrimary:   "#d3c6aa",
		TextSecondary: "#c4bfa8",
		TextTertiary:  "#b6b4a3",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#4a545c",
		BorderFocus:   "#a7c080",
		Success:       "#a7c080",
		Warning:       "#dbbc7f",
		Danger:        "#e67e80",
		Info:          "#7fbbb3",
		Overlay:       "#2d353bcc",
		FocusRing:     "#7fbbb3",
		FocusRing2:    "#d3c6aa",
		TileRadius:    8,
	},
	// solarized-dark: the other half of Solarized — base03 teal-black with
	// the same muted status colours as its light sibling.
	"solarized-dark": {
		Name:          "Solarized Dark",
		Bloom:         "#268bd2",
		Bloom2:        "#2aa198",
		Background:    "#002b36",
		ButtonColor:   "#073642",
		LabelColor:    "#eee8d5",
		InputColor:    "#073642",
		Surface:       "#073642",
		SurfaceAlt:    "#0b4150",
		SurfaceRaised: "#104c5e",
		TextPrimary:   "#eee8d5",
		TextSecondary: "#cdc7b6",
		TextTertiary:  "#b2b8ad",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#586e75",
		BorderFocus:   "#268bd2",
		Success:       "#859900",
		Warning:       "#b58900",
		Danger:        "#dc322f",
		Info:          "#2aa198",
		Overlay:       "#002b36cc",
		FocusRing:     "#2aa198",
		FocusRing2:    "#eee8d5",
		TileRadius:    4,
	},
	// candlelight: a low-blue night palette — warm amber light on dark wood,
	// for reading and browsing after sunset without a cold screen.
	"candlelight": {
		Name:          "Candlelight",
		Bloom:         "#ffb454",
		Bloom2:        "#ff7a66",
		Background:    "#17110c",
		ButtonColor:   "#2f231a",
		LabelColor:    "#f6e7d2",
		InputColor:    "#241a13",
		Surface:       "#1e1610",
		SurfaceAlt:    "#261c14",
		SurfaceRaised: "#2f231a",
		TextPrimary:   "#f6e7d2",
		TextSecondary: "#d8c3a8",
		TextTertiary:  "#b39d84",
		BorderSubtle:  "#ffffff14",
		BorderDefault: "#4a382a",
		BorderFocus:   "#ffb454",
		Success:       "#96d178",
		Warning:       "#ffcf5c",
		Danger:        "#ff7a66",
		Info:          "#7fd1c0",
		Overlay:       "#17110ccc",
		FocusRing:     "#7fd1c0",
		FocusRing2:    "#f6e7d2",
		TileRadius:    6,
	},
	// matrix: green phosphor on black, for people who want the terminal look.
	"matrix": {
		Name:          "Matrix",
		Background:    "#000600",
		ButtonColor:   "#06240c",
		LabelColor:    "#b6ffb6",
		InputColor:    "#021004",
		Surface:       "#021004",
		SurfaceAlt:    "#041a08",
		SurfaceRaised: "#06240c",
		TextPrimary:   "#c8ffc8",
		TextSecondary: "#64d364",
		TextTertiary:  "#2f913f",
		BorderSubtle:  "#00ff6620",
		BorderDefault: "#0f3d18",
		BorderFocus:   "#00ff66",
		Success:       "#00ff66",
		Warning:       "#b3ff00",
		Danger:        "#ff3d3d",
		Info:          "#00ff66",
		Overlay:       "#000600cc",
		FocusRing:     "#00ff66",
		FocusRing2:    "#c8ffc8",
		TileRadius:    4,
	},
	// fallout: a Vault-Tec terminal — olive-black glass with amber phosphor.
	"fallout": {
		Name:          "Fallout",
		Background:    "#0d0f07",
		ButtonColor:   "#242a12",
		LabelColor:    "#ffd27a",
		InputColor:    "#141709",
		Surface:       "#141709",
		SurfaceAlt:    "#1b1f0d",
		SurfaceRaised: "#242a12",
		TextPrimary:   "#ffd98f",
		TextSecondary: "#d9b25c",
		TextTertiary:  "#9c8340",
		BorderSubtle:  "#ffb64220",
		BorderDefault: "#3a3f1d",
		BorderFocus:   "#ffb642",
		Success:       "#9acd32",
		Warning:       "#ffcc00",
		Danger:        "#e05252",
		Info:          "#ffb642",
		Overlay:       "#0d0f07cc",
		FocusRing:     "#ffb642",
		FocusRing2:    "#ffd98f",
		TileRadius:    6,
	},
	// pipboy: the Vault‑Tec Pip-Boy terminal – dark charcoal, green phosphor text, amber warning
	"pipboy": {
		Name:          "Pip-Boy",
		Bloom:         "#00ff7f",
		Bloom2:        "#b8ffb8",
		Background:    "#1e1e1e",
		ButtonColor:   "#2b2b2b",
		LabelColor:    "#c0c0c0",
		InputColor:    "#222222",
		Surface:       "#282828",
		SurfaceAlt:    "#3c3c3c",
		SurfaceRaised: "#5a5a5a",
		TextPrimary:   "#00ff7f", // bright green phosphor
		TextSecondary: "#00cc66",
		TextTertiary:  "#008000",
		BorderSubtle:  "#00ff7f14",
		BorderDefault: "#00ff7f22",
		BorderFocus:   "#00ff7f",
		Success:       "#00ff7f",
		Warning:       "#ffcc00", // amber warning
		Danger:        "#ff6600", // orange/red danger
		Info:          "#89b4fa", // keep blue info for contrast
		Overlay:       "#1e1e1ecc",
	},
	// cyberpunk: neon magenta and cyan over a violet-black shell.
	"cyberpunk": {
		Name:          "Cyberpunk",
		Background:    "#0a0416",
		ButtonColor:   "#26164a",
		LabelColor:    "#f5f0ff",
		InputColor:    "#120a24",
		Surface:       "#120a24",
		SurfaceAlt:    "#1a0f33",
		SurfaceRaised: "#26164a",
		TextPrimary:   "#f7f2ff",
		TextSecondary: "#c3a8ff",
		TextTertiary:  "#8d76b8",
		BorderSubtle:  "#00f0ff1c",
		BorderDefault: "#3a2166",
		BorderFocus:   "#00f0ff",
		Success:       "#00ffa3",
		Warning:       "#ffd166",
		Danger:        "#ff4d6d",
		Info:          "#ff2e97",
		Overlay:       "#0a0416cc",
		FocusRing:     "#ff2e97",
		FocusRing2:    "#f7f2ff",
		TileRadius:    8,
	},
	// mono: paper-grey monochrome, no hue at all.
	"mono": {
		Name:          "Monochrome",
		Background:    "#101010",
		ButtonColor:   "#282828",
		LabelColor:    "#f2f2f2",
		InputColor:    "#161616",
		Surface:       "#161616",
		SurfaceAlt:    "#1e1e1e",
		SurfaceRaised: "#282828",
		TextPrimary:   "#f2f2f2",
		TextSecondary: "#bdbdbd",
		TextTertiary:  "#8a8a8a",
		BorderSubtle:  "#ffffff18",
		BorderDefault: "#333333",
		BorderFocus:   "#ffffff",
		Success:       "#d0d0d0",
		Warning:       "#efefef",
		Danger:        "#ff6b6b",
		Info:          "#e0e0e0",
		Overlay:       "#101010cc",
		FocusRing:     "#e0e0e0",
		FocusRing2:    "#f2f2f2",
		TileRadius:    2,
	},
	// essentials: a quiet, low-chroma slate with no glow of its own. It is
	// the palette under the Essentials look (themeessentials.go), which keeps
	// the everyday screens and drops the extras while it is on.
	"essentials": {
		Name:          "Essentials",
		Background:    "#20242b",
		ButtonColor:   "#2f343d",
		LabelColor:    "#dfe4ea",
		InputColor:    "#262b33",
		Surface:       "#262b33",
		SurfaceAlt:    "#2f343d",
		SurfaceRaised: "#3a4049",
		TextPrimary:   "#e9edf2",
		TextSecondary: "#c0c7d0",
		TextTertiary:  "#949ca8",
		BorderSubtle:  "#e9edf214",
		BorderDefault: "#454c57",
		BorderFocus:   "#a9bfd1",
		Success:       "#93c6a0",
		Warning:       "#e3c888",
		Danger:        "#e59696",
		Info:          "#a9bfd1",
		Overlay:       "#20242bcc",
		// The two backdrop lights are only just above the background: this
		// look has no bloom to look at.
		Bloom:      "#2a303a",
		Bloom2:     "#2d2b36",
		FocusRing:  "#a9bfd1",
		FocusRing2: "#e9edf2",
		TileRadius: 10,
	},
	// vaporwave: sunset gradients in neon pink, cyan and lilac.
	"vaporwave": {
		Name:          "Vaporwave",
		Background:    "#140b26",
		ButtonColor:   "#371d66",
		LabelColor:    "#ffe9ff",
		InputColor:    "#1e1038",
		Surface:       "#1e1038",
		SurfaceAlt:    "#2a1650",
		SurfaceRaised: "#371d66",
		TextPrimary:   "#fff0ff",
		TextSecondary: "#ffb8e6",
		TextTertiary:  "#b98fd6",
		BorderSubtle:  "#ff71ce1c",
		BorderDefault: "#46267a",
		BorderFocus:   "#ff71ce",
		Success:       "#01cdfe",
		Warning:       "#fffb96",
		Danger:        "#ff4d6d",
		Info:          "#ff71ce",
		Overlay:       "#140b26cc",
		FocusRing:     "#ff71ce",
		FocusRing2:    "#fff0ff",
		TileRadius:    12,
	},
	// copper: warm bronze on a dark forge — a new character palette.
	"copper": {
		Name:          "Copper",
		Background:    "#1a120c",
		ButtonColor:   "#3a2416",
		LabelColor:    "#ffe8d6",
		InputColor:    "#261810",
		Surface:       "#261810",
		SurfaceAlt:    "#332116",
		SurfaceRaised: "#3a2416",
		TextPrimary:   "#fff1e6",
		TextSecondary: "#f0c9a8",
		TextTertiary:  "#b88a66",
		BorderSubtle:  "#ff99661c",
		BorderDefault: "#5a3a22",
		BorderFocus:   "#ff9966",
		Success:       "#8bc34a",
		Warning:       "#ffc107",
		Danger:        "#ff5252",
		Info:          "#ff9966",
		Overlay:       "#1a120ccc",
		FocusRing:     "#ff9966",
		FocusRing2:    "#fff1e6",
		TileRadius:    6,
	},
	// The palettes below carry their own backdrop glows (Bloom/Bloom2), and each
	// has a total conversion of the same name. Every one clears the readability
	// floors in themes_test.go and the stricter ones in themes_conversion_test.go.
	//
	// aurora: deep space navy, a console-blue accent and the northern lights —
	// teal and violet — glowing behind the cards.
	"aurora": {
		Name:          "Aurora",
		Bloom:         "#2bd9c1",
		Bloom2:        "#8b5cf6",
		Background:    "#070a18",
		ButtonColor:   "#1b2340",
		LabelColor:    "#eef2ff",
		InputColor:    "#10162b",
		Surface:       "#0d1326",
		SurfaceAlt:    "#141c36",
		SurfaceRaised: "#1c2647",
		TextPrimary:   "#f2f5ff",
		TextSecondary: "#b9c3e6",
		TextTertiary:  "#8e9ac4",
		BorderSubtle:  "#ffffff12",
		BorderDefault: "#2a3560",
		BorderFocus:   "#6aa8ff",
		Success:       "#3fe0a8",
		Warning:       "#ffc861",
		Danger:        "#ff6b8b",
		Info:          "#6aa8ff",
		Overlay:       "#070a18cc",
		FocusRing:     "#6aa8ff",
		FocusRing2:    "#f2f5ff",
		TileRadius:    14,
	},
	// segablue: a late-90s console blue with the swirl's orange as the accent.
	"segablue": {
		Name:          "Sega Blue",
		Bloom:         "#1f6bff",
		Bloom2:        "#ff7a1a",
		Background:    "#06122e",
		ButtonColor:   "#12306e",
		LabelColor:    "#f4f7ff",
		InputColor:    "#0b1c45",
		Surface:       "#0a1a40",
		SurfaceAlt:    "#10255a",
		SurfaceRaised: "#173173",
		TextPrimary:   "#f5f8ff",
		TextSecondary: "#b8c8ee",
		TextTertiary:  "#93a7d6",
		BorderSubtle:  "#ffffff12",
		BorderDefault: "#234a9a",
		BorderFocus:   "#ff7a1a",
		Success:       "#3ddc97",
		Warning:       "#ffc24b",
		Danger:        "#ff5a5a",
		Info:          "#ff7a1a",
		Overlay:       "#06122ecc",
		FocusRing:     "#ff7a1a",
		FocusRing2:    "#f5f8ff",
		TileRadius:    6,
	},
	// dmg: the original handheld's four greens, darkest as the page and the
	// pale pea green for text, so it reads like a lit DMG screen at night.
	"dmg": {
		Name:          "Game Boy",
		Bloom:         "#8bac0f",
		Bloom2:        "#306230",
		Background:    "#0f380f",
		ButtonColor:   "#306230",
		LabelColor:    "#e0f8d0",
		InputColor:    "#174617",
		Surface:       "#144214",
		SurfaceAlt:    "#1b4d1b",
		SurfaceRaised: "#245a24",
		TextPrimary:   "#e0f8d0",
		TextSecondary: "#b8d878",
		TextTertiary:  "#9bbc0f",
		BorderSubtle:  "#9bbc0f20",
		BorderDefault: "#306230",
		BorderFocus:   "#c4f04a",
		Success:       "#c4f04a",
		Warning:       "#e8f070",
		Danger:        "#ff8a5c",
		Info:          "#c4f04a",
		Overlay:       "#0f380fcc",
		FocusRing:     "#c4f04a",
		FocusRing2:    "#e0f8d0",
		TileRadius:    4,
	},
	// synthwave: a violet night under a pink-and-orange sunset.
	"synthwave": {
		Name:          "Synthwave",
		Bloom:         "#ff4fd8",
		Bloom2:        "#ff9e3d",
		Background:    "#14071f",
		ButtonColor:   "#34124f",
		LabelColor:    "#fff0fb",
		InputColor:    "#1d0b2e",
		Surface:       "#1d0b2e",
		SurfaceAlt:    "#2a1042",
		SurfaceRaised: "#391659",
		TextPrimary:   "#fff2fb",
		TextSecondary: "#ffb3e1",
		TextTertiary:  "#d394e0",
		BorderSubtle:  "#ff4fd81c",
		BorderDefault: "#4a1d72",
		BorderFocus:   "#ff4fd8",
		Success:       "#36f1cd",
		Warning:       "#ffd166",
		Danger:        "#ff5470",
		Info:          "#ff4fd8",
		Overlay:       "#14071fcc",
		FocusRing:     "#ff4fd8",
		FocusRing2:    "#fff2fb",
		TileRadius:    12,
	},
	// solarized-light: the classic cream base with its blue accent, the inks
	// nudged a step darker so body text clears WCAG AA on the cream.
	"solarized-light": {
		Name:          "Solarized Light",
		Bloom:         "#e8c35a",
		Bloom2:        "#6fb2e6",
		Background:    "#fdf6e3",
		ButtonColor:   "#eee8d5",
		LabelColor:    "#073642",
		InputColor:    "#f5efdc",
		Surface:       "#fffbf0",
		SurfaceAlt:    "#eee8d5",
		SurfaceRaised: "#e6dfc8",
		TextPrimary:   "#073642",
		TextSecondary: "#3d5a63",
		TextTertiary:  "#526870",
		BorderSubtle:  "#00000010",
		BorderDefault: "#d9cfb4",
		BorderFocus:   "#268bd2",
		Success:       "#5f7a00",
		Warning:       "#946f00",
		Danger:        "#c42b28",
		Info:          "#1f74b0",
		Overlay:       "#fdf6e399",
		FocusRing:     "#1f74b0",
		FocusRing2:    "#073642",
		TileRadius:    6,
	},
	// paper: an e-ink page — warm grey paper, ink-black type and an ink focus
	// ring, with no colour anywhere it is not needed.
	"paper": {
		Name:          "Paper",
		Bloom:         "#d6cfbd",
		Bloom2:        "#bdb4a0",
		Background:    "#f2efe6",
		ButtonColor:   "#e2ddd0",
		LabelColor:    "#1c1c1a",
		InputColor:    "#ebe7dc",
		Surface:       "#faf8f2",
		SurfaceAlt:    "#ebe7dc",
		SurfaceRaised: "#e2ddd0",
		TextPrimary:   "#1c1c1a",
		TextSecondary: "#44423d",
		TextTertiary:  "#5b5850",
		BorderSubtle:  "#00000012",
		BorderDefault: "#cfc9b9",
		BorderFocus:   "#2b2b28",
		Success:       "#2f6b3f",
		Warning:       "#7f5900",
		Danger:        "#a23a2a",
		Info:          "#2b2b28",
		Overlay:       "#f2efe699",
		FocusRing:     "#2b2b28",
		FocusRing2:    "#1c1c1a",
		TileRadius:    4,
	},
	// forest: a pine-dark page, moss and lichen greens, a gold glow at dusk.
	"forest": {
		Name:          "Forest",
		Bloom:         "#3fa66b",
		Bloom2:        "#d9a441",
		Background:    "#0b1510",
		ButtonColor:   "#183324",
		LabelColor:    "#eefaf0",
		InputColor:    "#102018",
		Surface:       "#0f1d15",
		SurfaceAlt:    "#15281d",
		SurfaceRaised: "#1c3527",
		TextPrimary:   "#effaf1",
		TextSecondary: "#b5d4bd",
		TextTertiary:  "#8db39a",
		BorderSubtle:  "#9be3a51a",
		BorderDefault: "#24452f",
		BorderFocus:   "#8fd694",
		Success:       "#8fd694",
		Warning:       "#e8c25a",
		Danger:        "#f07a6a",
		Info:          "#8fd694",
		Overlay:       "#0b1510cc",
		FocusRing:     "#8fd694",
		FocusRing2:    "#effaf1",
		TileRadius:    8,
	},
	// amber: a monochrome amber-phosphor CRT on true black.
	"amber": {
		Name:          "Amber CRT",
		Bloom:         "#ff9d00",
		Bloom2:        "#ff5e00",
		Background:    "#0c0700",
		ButtonColor:   "#2a1a02",
		LabelColor:    "#ffc45a",
		InputColor:    "#140c01",
		Surface:       "#140c01",
		SurfaceAlt:    "#1c1102",
		SurfaceRaised: "#261703",
		TextPrimary:   "#ffc861",
		TextSecondary: "#e8a845",
		TextTertiary:  "#c48a38",
		BorderSubtle:  "#ffb00020",
		BorderDefault: "#3d2705",
		BorderFocus:   "#ffb000",
		Success:       "#ffd27a",
		// Darker orange so warning, success and danger stay three states in
		// an all-amber palette instead of three nearly equal pale yellows.
		Warning:    "#ff7b00",
		Danger:     "#ff6a3d",
		Info:       "#ffb000",
		Overlay:    "#0c0700cc",
		FocusRing:  "#ffb000",
		FocusRing2: "#ffc861",
		TileRadius: 6,
	},
	// oceanglass: deep water under frosted glass, cyan on teal-black.
	"oceanglass": {
		Name:          "Ocean Glass",
		Bloom:         "#00b8d9",
		Bloom2:        "#1e5bff",
		Background:    "#031821",
		ButtonColor:   "#0d3442",
		LabelColor:    "#e9fbff",
		InputColor:    "#072431",
		Surface:       "#062430",
		SurfaceAlt:    "#0a2f3d",
		SurfaceRaised: "#0f3b4b",
		TextPrimary:   "#ecfcff",
		TextSecondary: "#a9d9e3",
		TextTertiary:  "#7fb3c0",
		BorderSubtle:  "#5ee7ff1a",
		BorderDefault: "#145063",
		BorderFocus:   "#3ee0d0",
		Success:       "#3ee0a0",
		Warning:       "#ffd166",
		Danger:        "#ff6b7a",
		Info:          "#3ee0d0",
		Overlay:       "#031821cc",
		FocusRing:     "#3ee0d0",
		FocusRing2:    "#ecfcff",
		TileRadius:    12,
	},
	// arcade: cabinet glass in near-black violet, with electric cyan and pink.
	"arcade": {
		Name:          "Arcade",
		Bloom:         "#ff4f9a",
		Bloom2:        "#43d9ff",
		Background:    "#100b1d",
		ButtonColor:   "#2a1738",
		LabelColor:    "#fff0fb",
		InputColor:    "#190f27",
		Surface:       "#171024",
		SurfaceAlt:    "#211431",
		SurfaceRaised: "#301a42",
		TextPrimary:   "#fff2fb",
		TextSecondary: "#dec8e8",
		TextTertiary:  "#b69bc4",
		BorderSubtle:  "#f58dff1a",
		BorderDefault: "#49305a",
		BorderFocus:   "#57e5ff",
		Success:       "#5ce0a0",
		Warning:       "#ffd166",
		Danger:        "#ff6688",
		Info:          "#57dfff",
		Overlay:       "#100b1dcc",
		FocusRing:     "#57dfff",
		FocusRing2:    "#fff2fb",
		TileRadius:    8,
	},
	// eink: a restrained, high-contrast page with warm paper and charcoal ink.
	"eink": {
		Name:          "E-Ink",
		Bloom:         "#c9c4b8",
		Bloom2:        "#aaa69b",
		Background:    "#eeece5",
		ButtonColor:   "#d8d6ce",
		LabelColor:    "#171815",
		InputColor:    "#e5e3db",
		Surface:       "#f7f6f0",
		SurfaceAlt:    "#e5e3db",
		SurfaceRaised: "#d8d6ce",
		TextPrimary:   "#171815",
		TextSecondary: "#393a35",
		TextTertiary:  "#55564f",
		BorderSubtle:  "#17181516",
		BorderDefault: "#b9b8b0",
		BorderFocus:   "#252722",
		Success:       "#326343",
		Warning:       "#745800",
		Danger:        "#a3342c",
		Info:          "#304d64",
		Overlay:       "#eeece5cc",
		FocusRing:     "#304d64",
		FocusRing2:    "#171815",
		TileRadius:    2,
	},
	// ember: charcoal and smoked plum lit by a restrained copper accent.
	"ember": {
		Name:          "Ember",
		Bloom:         "#f18752",
		Bloom2:        "#d3ae68",
		Background:    "#17100e",
		ButtonColor:   "#38221b",
		LabelColor:    "#fff0e5",
		InputColor:    "#211613",
		Surface:       "#1e1512",
		SurfaceAlt:    "#2a1b16",
		SurfaceRaised: "#38231b",
		TextPrimary:   "#fff1e7",
		TextSecondary: "#e0c2ad",
		TextTertiary:  "#bd9b83",
		BorderSubtle:  "#ffb07a1a",
		BorderDefault: "#513327",
		BorderFocus:   "#ffad72",
		Success:       "#83c78c",
		Warning:       "#efbd65",
		Danger:        "#f07868",
		Info:          "#82c4d2",
		Overlay:       "#17100ecc",
		FocusRing:     "#82c4d2",
		FocusRing2:    "#fff1e7",
		TileRadius:    8,
	},
	// moss: a calm sage interface with deep green text and warm brass focus.
	"moss": {
		Name:          "Moss",
		Bloom:         "#91b887",
		Bloom2:        "#d2b66f",
		Background:    "#e8ede3",
		ButtonColor:   "#d4dfcf",
		LabelColor:    "#17251b",
		InputColor:    "#f0f3eb",
		Surface:       "#f3f6ef",
		SurfaceAlt:    "#e2e9dc",
		SurfaceRaised: "#d4dfcf",
		TextPrimary:   "#17251b",
		TextSecondary: "#354a38",
		TextTertiary:  "#536956",
		BorderSubtle:  "#1f3a2614",
		BorderDefault: "#bacab6",
		BorderFocus:   "#547d4e",
		Success:       "#317344",
		Warning:       "#825e00",
		Danger:        "#a93e35",
		Info:          "#315f72",
		Overlay:       "#e8ede3cc",
		FocusRing:     "#315f72",
		FocusRing2:    "#17251b",
		TileRadius:    8,
	},
	// arctic: clear winter light, deep navy type and a crisp glacier-blue focus.
	"arctic": {
		Name:          "Arctic",
		Bloom:         "#79c9ed",
		Bloom2:        "#a9b9e8",
		Background:    "#eaf2f9",
		ButtonColor:   "#d5e4f1",
		LabelColor:    "#14283c",
		InputColor:    "#f2f7fb",
		Surface:       "#f8fbfe",
		SurfaceAlt:    "#e3edf6",
		SurfaceRaised: "#d5e4f1",
		TextPrimary:   "#14283c",
		TextSecondary: "#334e68",
		TextTertiary:  "#526b83",
		BorderSubtle:  "#19375214",
		BorderDefault: "#b8cddd",
		BorderFocus:   "#176a9b",
		Success:       "#28734c",
		Warning:       "#805800",
		Danger:        "#ad3938",
		Info:          "#176a9b",
		Overlay:       "#eaf2f9cc",
		FocusRing:     "#176a9b",
		FocusRing2:    "#14283c",
		TileRadius:    10,
	},
	// ruby: dark wine surfaces with a bright ruby-red accent and rose glow.
	"ruby": {
		Name:          "Ruby",
		Bloom:         "#ff4668",
		Bloom2:        "#c83e79",
		Background:    "#190b12",
		ButtonColor:   "#35131f",
		LabelColor:    "#fff0f3",
		InputColor:    "#210e17",
		Surface:       "#200e17",
		SurfaceAlt:    "#2d111d",
		SurfaceRaised: "#3a1725",
		TextPrimary:   "#fff0f3",
		TextSecondary: "#e8c0cb",
		TextTertiary:  "#c398a5",
		BorderSubtle:  "#ff66851c",
		BorderDefault: "#512233",
		BorderFocus:   "#ff5978",
		Success:       "#72d29a",
		Warning:       "#f0c56c",
		Danger:        "#ff6c72",
		Info:          "#79bce8",
		Overlay:       "#190b12cc",
		FocusRing:     "#79bce8",
		FocusRing2:    "#fff0f3",
		TileRadius:    8,
	},
	// cobalt: deep blue-black panels and bright cobalt controls, like a night sky.
	"cobalt": {
		Name:          "Cobalt",
		Bloom:         "#397bff",
		Bloom2:        "#35c9e8",
		Background:    "#071426",
		ButtonColor:   "#10294a",
		LabelColor:    "#eef6ff",
		InputColor:    "#0b1d35",
		Surface:       "#0a192c",
		SurfaceAlt:    "#10233c",
		SurfaceRaised: "#17304f",
		TextPrimary:   "#f0f6ff",
		TextSecondary: "#bdd0e8",
		TextTertiary:  "#91abc9",
		BorderSubtle:  "#78aaff1a",
		BorderDefault: "#244064",
		BorderFocus:   "#63a1ff",
		Success:       "#5ed3a0",
		Warning:       "#f4c45e",
		Danger:        "#ff7180",
		Info:          "#63c9ed",
		Overlay:       "#071426cc",
		FocusRing:     "#63c9ed",
		FocusRing2:    "#f0f6ff",
		TileRadius:    8,
	},
	// tangerine: sunlit cream, ink-dark text and lively citrus-orange controls.
	"tangerine": {
		Name:          "Tangerine",
		Bloom:         "#ff9b45",
		Bloom2:        "#ffd36b",
		Background:    "#fff2e3",
		ButtonColor:   "#f3d9bd",
		LabelColor:    "#2b1b11",
		InputColor:    "#fff8ef",
		Surface:       "#fffaf3",
		SurfaceAlt:    "#f7e8d5",
		SurfaceRaised: "#f0d8bd",
		TextPrimary:   "#2b1b11",
		TextSecondary: "#563d2b",
		TextTertiary:  "#735a45",
		BorderSubtle:  "#462b1715",
		BorderDefault: "#dfc5a8",
		BorderFocus:   "#a94e0b",
		Success:       "#327044",
		Warning:       "#815400",
		Danger:        "#a8342a",
		Info:          "#315d7b",
		Overlay:       "#fff2e3cc",
		FocusRing:     "#315d7b",
		FocusRing2:    "#2b1b11",
		TileRadius:    8,
	},
	// orchid: pale lilac panels, plum text and a confident violet focus ring.
	"orchid": {
		Name:          "Orchid",
		Bloom:         "#b485e8",
		Bloom2:        "#e58fbd",
		Background:    "#f2ecf8",
		ButtonColor:   "#e0d4ef",
		LabelColor:    "#251b31",
		InputColor:    "#f8f5fb",
		Surface:       "#fbf9fd",
		SurfaceAlt:    "#ebe3f3",
		SurfaceRaised: "#ded1ed",
		TextPrimary:   "#251b31",
		TextSecondary: "#493b59",
		TextTertiary:  "#665775",
		BorderSubtle:  "#34234415",
		BorderDefault: "#cbbbdc",
		BorderFocus:   "#7042a0",
		Success:       "#34734e",
		Warning:       "#805900",
		Danger:        "#a63849",
		Info:          "#365e8c",
		Overlay:       "#f2ecf8cc",
		FocusRing:     "#365e8c",
		FocusRing2:    "#251b31",
		TileRadius:    14,
	},
	// terminal: phosphor-green type and controls on a nearly black monitor.
	"terminal": {
		Name:          "Terminal",
		Bloom:         "#5de36f",
		Bloom2:        "#18a878",
		Background:    "#050d08",
		ButtonColor:   "#102919",
		LabelColor:    "#d8ffdd",
		InputColor:    "#09160d",
		Surface:       "#08130b",
		SurfaceAlt:    "#0d1e12",
		SurfaceRaised: "#14301c",
		TextPrimary:   "#dcffe0",
		TextSecondary: "#a9eab2",
		TextTertiary:  "#7fc68a",
		BorderSubtle:  "#73ff7a1a",
		BorderDefault: "#21452b",
		BorderFocus:   "#73ff7a",
		Success:       "#73ff7a",
		Warning:       "#f3d35e",
		Danger:        "#ff6f63",
		Info:          "#68d9cf",
		Overlay:       "#050d08cc",
		FocusRing:     "#68d9cf",
		FocusRing2:    "#dcffe0",
		TileRadius:    4,
	},
	// The console palettes (themeconsole.go). As colours they only repaint;
	// their "Style" conversions add the console's row, corners and ring.
	// ps4: near-black navy under a deep-blue glow, white type, a clear blue
	// (the first PS5 look, renamed when PS5 Style became the welcome hub).
	"ps4": {
		Name:          "PS4 Night",
		Bloom:         "#1f4fd8",
		Bloom2:        "#0b2a8c",
		Background:    "#030716",
		ButtonColor:   "#16213d",
		LabelColor:    "#ffffff",
		InputColor:    "#0a1124",
		Surface:       "#0b1226",
		SurfaceAlt:    "#111a33",
		SurfaceRaised: "#18233f",
		TextPrimary:   "#ffffff",
		TextSecondary: "#c4cbe0",
		TextTertiary:  "#8d97b5",
		BorderSubtle:  "#ffffff10",
		BorderDefault: "#ffffff24",
		BorderFocus:   "#ffffff",
		Success:       "#3ccf8e",
		Warning:       "#f5c451",
		Danger:        "#ff5a5f",
		Info:          "#3d82ff",
		Overlay:       "#020511cc",
	},
	// ps5: the welcome hub's near-black page, flat graphite cards, white type,
	// a light PlayStation blue for bars and fills, the Plus yellow as the
	// warning and a bright green for the battery and trophy progress.
	"ps5": {
		Name:          "PS5 Night",
		Bloom:         "#1b3a6e",
		Bloom2:        "#0c1a33",
		Background:    "#05070b",
		ButtonColor:   "#1a1d23",
		LabelColor:    "#ffffff",
		InputColor:    "#16181d",
		Surface:       "#111419",
		SurfaceAlt:    "#15181e",
		SurfaceRaised: "#1e2229",
		TextPrimary:   "#ffffff",
		TextSecondary: "#c6c9ce",
		TextTertiary:  "#9499a1",
		BorderSubtle:  "#ffffff0e",
		BorderDefault: "#ffffff1f",
		BorderFocus:   "#ffffff",
		Success:       "#2fd36b",
		Warning:       "#f5c518",
		Danger:        "#ff5a64",
		Info:          "#5aa5ff",
		Overlay:       "#030407cc",
	},
	// ps3: the XMB's deep blue-black page, glossy blue bars, white type and
	// the PlayStation blue as the accent (a darker, cooler cousin of PS4).
	"ps3": {
		Name:          "PS3 Night",
		Bloom:         "#1a3a8f",
		Bloom2:        "#0a1f5c",
		Background:    "#020614",
		ButtonColor:   "#0f1a3a",
		LabelColor:    "#ffffff",
		InputColor:    "#080f26",
		Surface:       "#0a1228",
		SurfaceAlt:    "#0f1833",
		SurfaceRaised: "#162040",
		TextPrimary:   "#ffffff",
		TextSecondary: "#b8c2e0",
		TextTertiary:  "#7a86a8",
		BorderSubtle:  "#ffffff10",
		BorderDefault: "#ffffff22",
		BorderFocus:   "#ffffff",
		Success:       "#2ecc71",
		Warning:       "#f1c40f",
		Danger:        "#e74c3c",
		Info:          "#0070cc",
		Overlay:       "#01040fcc",
	},
	// switch: the light system grey, white cards, dark grey type and the
	// bright cyan-blue of the selection.
	"switch": {
		Name:          "Switch Light",
		Bloom:         "#9fdcf2",
		Bloom2:        "#d4d4d4",
		Background:    "#ebebeb",
		ButtonColor:   "#ffffff",
		LabelColor:    "#2d2d2d",
		InputColor:    "#e0e0e0",
		Surface:       "#ffffff",
		SurfaceAlt:    "#f4f4f4",
		SurfaceRaised: "#ffffff",
		TextPrimary:   "#2d2d2d",
		TextSecondary: "#484848",
		TextTertiary:  "#666666",
		BorderSubtle:  "#00000012",
		BorderDefault: "#00000024",
		BorderFocus:   "#0084b8",
		Success:       "#2b8a3e",
		Warning:       "#8a5a00",
		Danger:        "#d0101c",
		Info:          "#0084b8",
		Overlay:       "#ebebebcc",
	},
	// switch-dark: the dark system theme — charcoal, not black — with the
	// same cyan selection.
	"switch-dark": {
		Name:          "Switch Dark",
		Bloom:         "#00a6c8",
		Bloom2:        "#3c3c3c",
		Background:    "#2d2d2d",
		ButtonColor:   "#464646",
		LabelColor:    "#ffffff",
		InputColor:    "#383838",
		Surface:       "#383838",
		SurfaceAlt:    "#404040",
		SurfaceRaised: "#4a4a4a",
		TextPrimary:   "#ffffff",
		TextSecondary: "#d6d6d6",
		TextTertiary:  "#a8a8a8",
		BorderSubtle:  "#ffffff12",
		BorderDefault: "#ffffff26",
		BorderFocus:   "#00c3e3",
		Success:       "#5ad66f",
		Warning:       "#f2c14e",
		Danger:        "#ff5a5a",
		Info:          "#00c3e3",
		Overlay:       "#1e1e1ecc",
	},
	// xbox: charcoal panels with the console's green for every highlight.
	"xbox": {
		Name:          "Xbox Green",
		Bloom:         "#107c10",
		Bloom2:        "#0b3d0b",
		Background:    "#121212",
		ButtonColor:   "#2a2a2a",
		LabelColor:    "#ffffff",
		InputColor:    "#1a1a1a",
		Surface:       "#1b1b1b",
		SurfaceAlt:    "#242424",
		SurfaceRaised: "#2e2e2e",
		TextPrimary:   "#ffffff",
		TextSecondary: "#cfcfcf",
		TextTertiary:  "#9a9a9a",
		BorderSubtle:  "#ffffff10",
		BorderDefault: "#ffffff22",
		BorderFocus:   "#ffffff",
		Success:       "#4ec24e",
		Warning:       "#f2c14e",
		Danger:        "#f04a4a",
		Info:          "#2ea82e",
		Overlay:       "#0a0a0acc",
	},
	// xboxone: the 2013 Metro dashboard — near-black backdrop, flat square
	// tiles, Xbox One's brighter lime green for focus and highlights.
	"xboxone": {
		Name:          "Xbox One",
		Bloom:         "#107c10",
		Bloom2:        "#52b043",
		Background:    "#0b0b0b",
		ButtonColor:   "#107c10",
		LabelColor:    "#ffffff",
		InputColor:    "#161616",
		Surface:       "#1a1a1a",
		SurfaceAlt:    "#232323",
		SurfaceRaised: "#2d2d2d",
		TextPrimary:   "#ffffff",
		TextSecondary: "#d2d2d2",
		TextTertiary:  "#9b9b9b",
		BorderSubtle:  "#ffffff0f",
		BorderDefault: "#ffffff20",
		BorderFocus:   "#ffffff",
		Success:       "#52b043",
		Warning:       "#ffb900",
		Danger:        "#e81123",
		Info:          "#52b043",
		Overlay:       "#000000cc",
	},
	// ioslight and androidlight: the phone launchers' light palettes. Their
	// Style conversions add the app grid and dock (themeplatformhome.go).
	"ioslight": {
		Name:          "iOS Light",
		Bloom:         "#007aff",
		Bloom2:        "#5ac8fa",
		Background:    "#f2f2f7",
		ButtonColor:   "#ffffff",
		LabelColor:    "#1c1c1e",
		InputColor:    "#e5e5ea",
		Surface:       "#ffffff",
		SurfaceAlt:    "#f2f2f7",
		SurfaceRaised: "#ffffff",
		TextPrimary:   "#1c1c1e",
		TextSecondary: "#3a3a3c",
		TextTertiary:  "#8e8e93",
		BorderSubtle:  "#00000012",
		BorderDefault: "#00000026",
		BorderFocus:   "#007aff",
		Success:       "#34c759",
		Warning:       "#ff9500",
		Danger:        "#ff3b30",
		Info:          "#007aff",
		Overlay:       "#f2f2f7cc",
	},
	"androidlight": {
		Name:          "Android Light",
		Bloom:         "#1a73e8",
		Bloom2:        "#34a853",
		Background:    "#f8fafd",
		ButtonColor:   "#ffffff",
		LabelColor:    "#1f1f1f",
		InputColor:    "#eef0f4",
		Surface:       "#ffffff",
		SurfaceAlt:    "#f1f3f4",
		SurfaceRaised: "#ffffff",
		TextPrimary:   "#1f1f1f",
		TextSecondary: "#444746",
		TextTertiary:  "#747775",
		BorderSubtle:  "#00000012",
		BorderDefault: "#00000026",
		BorderFocus:   "#1a73e8",
		Success:       "#34a853",
		Warning:       "#fbbc04",
		Danger:        "#ea4335",
		Info:          "#1a73e8",
		Overlay:       "#f8fafdcc",
	},
	// minimal: black page, white words, one grey; no glows.
	"minimal": {
		Name:          "Minimal",
		Bloom:         "#000000",
		Bloom2:        "#000000",
		Background:    "#000000",
		ButtonColor:   "#141414",
		LabelColor:    "#ffffff",
		InputColor:    "#0d0d0d",
		Surface:       "#0a0a0a",
		SurfaceAlt:    "#111111",
		SurfaceRaised: "#181818",
		TextPrimary:   "#ffffff",
		TextSecondary: "#a0a0a0",
		TextTertiary:  "#6a6a6a",
		BorderSubtle:  "#ffffff0d",
		BorderDefault: "#ffffff1a",
		BorderFocus:   "#ffffff",
		Success:       "#d0d0d0",
		Warning:       "#d0d0d0",
		Danger:        "#ff5a5a",
		Info:          "#ffffff",
		Overlay:       "#000000e6",
	},
	// library: a media library's front room — studio grey under a white
	// light, near-black cards and the gold of a featured title. The Library
	// style adds the Tabs Home's look (themelibrary.go).
	"library": {
		Name:          "Library",
		Bloom:         "#f2f2f4",
		Bloom2:        "#bfc0c4",
		Background:    "#48494d",
		ButtonColor:   "#24272d",
		LabelColor:    "#ffffff",
		InputColor:    "#1d2025",
		Surface:       "#16181c",
		SurfaceAlt:    "#1d2025",
		SurfaceRaised: "#262a30",
		TextPrimary:   "#ffffff",
		TextSecondary: "#d4d5d8",
		TextTertiary:  "#c0c1c5",
		BorderSubtle:  "#ffffff12",
		BorderDefault: "#ffffff26",
		BorderFocus:   "#ecc33d",
		Success:       "#6ad897",
		Warning:       "#f5a85a",
		Danger:        "#ffa0a0",
		Info:          "#ecc33d",
		Overlay:       "#0c0d10cc",
	},
}

// themeConversionSpecs are the total conversions: a palette the catalogue
// already has, plus the home arrangement the conversion installs. They are
// derived rather than written out again, so a conversion cannot drift from the
// palette it claims to use.
//
// bloom and bloom2 recolour the backdrop's glows for the conversion only; empty
// keeps the palette's own pair. A conversion is the whole look — palette,
// glows and the home arrangement — so applying one changes all three at once.
var themeConversionSpecs = []struct {
	key         string
	name        string
	palette     string
	arrangement string
	summary     string
	bloom       string
	bloom2      string
}{
	{"convert-dashboard", "Dashboard", "dark", homeArrangementDashboard, "Dashboard · deep slate", "", ""},
	{"convert-grid", "Hero grid", "sand", homeArrangementGrid, "Hero tile · warm paper", "", ""},
	{"convert-aurora", "Aurora", "aurora", homeArrangementDashboard, "Dashboard · northern lights", "", ""},
	{"convert-segablue", "Sega Blue", "segablue", homeArrangementGrid, "Hero tile · swirl orange", "", ""},
	{"convert-dmg", "Game Boy", "dmg", homeArrangementGrid, "Hero tile · four greens", "", ""},
	{"convert-synthwave", "Synthwave", "synthwave", homeArrangementDashboard, "Dashboard · neon sunset", "", ""},
	{"convert-nord", "Nord Frost", "nord", homeArrangementGrid, "Hero tile · arctic frost", "#88c0d0", "#b48ead"},
	{"convert-solarized", "Solarized", "solarized-light", homeArrangementDashboard, "Dashboard · cream and blue", "", ""},
	{"convert-paper", "Paper", "paper", homeArrangementGrid, "Hero tile · e-ink page", "", ""},
	{"convert-forest", "Forest", "forest", homeArrangementDashboard, "Dashboard · moss and gold", "", ""},
	{"convert-amber", "Amber CRT", "amber", homeArrangementGrid, "Hero tile · amber phosphor", "", ""},
	{"convert-oceanglass", "Ocean Glass", "oceanglass", homeArrangementDashboard, "Dashboard · deep water", "", ""},
	{"convert-arcade", "Arcade cabinet", "arcade", homeArrangementCarousel, "Carousel · cabinet neon", "#ff4f9a", "#43d9ff"},
	{"convert-eink", "E-Ink reader", "eink", homeArrangementWidgets, "Widgets · paper and ink", "", ""},
	{"convert-ember", "Ember lounge", "ember", homeArrangementGrid, "Hero tile · copper glow", "", ""},
	{"convert-moss", "Moss garden", "moss", homeArrangementCarousel, "Carousel · sage and brass", "", ""},
	{"convert-arctic", "Arctic Drift", "arctic", homeArrangementDashboard, "Dashboard · glacier blue", "", ""},
	{"convert-ruby", "Ruby Run", "ruby", homeArrangementCarousel, "Carousel · ruby glow", "", ""},
	{"convert-cobalt", "Cobalt Command", "cobalt", homeArrangementWidgets, "Widgets · cobalt night", "", ""},
	{"convert-tangerine", "Citrus Arcade", "tangerine", homeArrangementGrid, "Hero tile · sunlit citrus", "", ""},
	{"convert-orchid", "Orchid Studio", "orchid", homeArrangementDashboard, "Dashboard · soft violet", "", ""},
	{"convert-terminal", "Terminal Run", "terminal", homeArrangementCarousel, "Carousel · phosphor green", "", ""},
	{"convert-moonbase", "Moonbase", "midnight", homeArrangementDashboard, "Dashboard · lunar station", "#9aa8ff", "#46d7ff"},
	{"convert-sunsetstrip", "Sunset Strip", "sunset", homeArrangementCarousel, "Carousel · afterglow citrus", "#ff7c75", "#ffca68"},
	{"convert-sakuramarket", "Sakura Night Market", "sakura", homeArrangementWidgets, "Widgets · lantern pink", "#ff7bbd", "#8e76ff"},
	{"convert-deepreef", "Deep Reef", "ocean", homeArrangementCarousel, "Carousel · bioluminescent blue", "#27d4e4", "#386bff"},
	{"convert-radiovault", "Radioactive Vault", "fallout", homeArrangementWidgets, "Widgets · vault green", "#bded6a", "#e3a64b"},
	{"convert-pipboy", "Fallout Pip-Boy", "pipboy", homeArrangementWidgets, "Widgets · vault green", "#00ff7f", "#b8ffb8"},
	{"convert-pixelrain", "Pixel Rain", "matrix", homeArrangementCarousel, "Carousel · phosphor rain", "#5bff7d", "#00c6a7"},
	{"convert-velvetarcade", "Velvet Arcade", "gruvbox", homeArrangementGrid, "Hero tile · arcade walnut", "#fe8019", "#fabd2f"},
	{"convert-neonraceway", "Neon Raceway", "cyberpunk", homeArrangementWidgets, "Widgets · electric circuit", "#ff3df2", "#00e5ff"},
	// The console styles: their row, corners and ring come from
	// themeConsoleSpecs (themeconsole.go).
	{"convert-ps5", "PS5 Style", "ps5", homeArrangementCarousel, "Welcome hub · icon row and cards", "", ""},
	{"convert-ps4", "PS4 Style", "ps4", homeArrangementCarousel, "Home shelf · blue light and info strip", "", ""},
	{"convert-ios", "iOS Style", "ioslight", homeArrangementCarousel, "Home screen · app grid, dock and page dots", "", ""},
	{"convert-android", "Android Style", "androidlight", homeArrangementCarousel, "Launcher · app grid, dock and gesture pill", "", ""},
	{"convert-switch", "Switch 2 Style", "switch", homeArrangementCarousel, "Console home · light grey and cyan", "", ""},
	{"convert-switch-dark", "Switch 2 Style Dark", "switch-dark", homeArrangementCarousel, "Console home · charcoal and cyan", "", ""},
	{"convert-xbox", "Xbox Style", "xbox", homeArrangementCarousel, "Featured tile and small grid · charcoal and green", "", ""},
	{"convert-xboxone", "Xbox One Style", "xboxone", homeArrangementCarousel, "Metro dashboard · wide green tiles", "#107c10", "#52b043"},
	{"convert-minimal", "Minimal UI", "minimal", homeArrangementCarousel, "Just text · no tiles, no art", "#000000", "#000000"},
	// The Library style dresses the Tabs Home (themelibrary.go).
	{"convert-library", "Library", "library", homeArrangementTabs, "Featured banner · posters on a boardwalk", "", ""},
	// Essentials leaves the Home layout alone (empty arrangement): what it
	// changes is how much of JukaHub is shown at all (themeessentials.go).
	{"convert-essentials", "Essentials", "essentials", "", "Fewer features · the everyday screens only", "", ""},
}

func init() {
	for _, spec := range themeConversionSpecs {
		preset := themePresets[spec.palette]
		preset.Name = spec.name
		preset.Kind = themeKindConversion
		preset.Arrangement = spec.arrangement
		preset.Summary = spec.summary
		if spec.bloom != "" {
			preset.Bloom = spec.bloom
		}
		if spec.bloom2 != "" {
			preset.Bloom2 = spec.bloom2
		}
		if look, ok := themeConsoleSpecs[spec.key]; ok {
			look.applyTo(&preset)
		}
		themePresets[spec.key] = preset
	}
	// The classic consoles' palettes and conversions (themes_retro.go).
	registerRetroThemes()
	// Fonts and surface recipes for the distinctive styles and moods.
	applyThemeLookProfiles()
}

// GetThemePreset returns a theme preset by name, or the dark preset if not found.
func GetThemePreset(name string) ThemePreset {
	if p, ok := themePresets[name]; ok {
		return p
	}
	return themePresets["dark"]
}

// themeColorVariables are the three editable theme colours. A zero RGB value
// means "never chosen" (the shipped config and fresh user files leave them
// empty), not "black": resolving zero literally painted every button, label
// and input field black in Settings → Appearance.
var themeColorVariables = []string{"buttonColor", "labelColor", "inputColor"}

func isThemeColorVariable(name string) bool {
	for _, n := range themeColorVariables {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

func isZeroRGB(c RGB) bool {
	return c.R == 0 && c.G == 0 && c.B == 0
}

func rgbHex(c RGB) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// parseColorValue accepts the two colour forms the app writes: "#rrggbb" /
// "rrggbb" and "r,g,b". Channels must fit in 0..255, because an out-of-range
// value cannot be rendered and would otherwise fall back to black later.
func parseColorValue(value string) (RGB, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return RGB{}, false
	}
	if strings.HasPrefix(value, "#") || (!strings.Contains(value, ",") && len(value) == 6) {
		c, ok := parseHexColor(value)
		if !ok {
			return RGB{}, false
		}
		return RGB{R: int(c.R), G: int(c.G), B: int(c.B)}, true
	}
	parts := strings.Split(value, ",")
	if len(parts) != 3 {
		return RGB{}, false
	}
	var out RGB
	dst := []*int{&out.R, &out.G, &out.B}
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 0 || n > 255 {
			return RGB{}, false
		}
		*dst[i] = n
	}
	return out, true
}

func themeColorValue(config *Config, name string) RGB {
	if config == nil {
		return RGB{}
	}
	switch strings.ToLower(name) {
	case "buttoncolor":
		return config.Variables.ButtonColor
	case "labelcolor":
		return config.Variables.LabelColor
	case "inputcolor":
		return config.Variables.InputColor
	}
	return RGB{}
}

func setThemeColorValue(config *Config, name string, c RGB) bool {
	if config == nil {
		return false
	}
	switch strings.ToLower(name) {
	case "buttoncolor":
		config.Variables.ButtonColor = c
	case "labelcolor":
		config.Variables.LabelColor = c
	case "inputcolor":
		config.Variables.InputColor = c
	default:
		return false
	}
	return true
}

// themePresetColor returns the colour a named slot has in the active preset
// (or in Dark when no preset was ever chosen).
func themePresetColor(config *Config, name string) RGB {
	presetName := ""
	if config != nil {
		if s, ok := config.Variables.Custom["theme_preset"].(string); ok {
			presetName = s
		}
	}
	preset := GetThemePreset(presetName)
	hex := preset.ButtonColor
	switch strings.ToLower(name) {
	case "labelcolor":
		hex = preset.LabelColor
	case "inputcolor":
		hex = preset.InputColor
	}
	r, g, b := hexToRGB(hex)
	return RGB{R: int(r), G: int(g), B: int(b)}
}

// effectiveThemeColor resolves a theme colour in priority order: an explicit
// value saved by the user, then the config field, then the active preset. This
// is the single source of truth for rendering and for the Appearance form, so
// an empty field and an explicitly chosen black cannot be confused.
func effectiveThemeColor(config *Config, name string) RGB {
	if config != nil {
		if s, ok := customString(config.Variables.Custom, name); ok {
			if c, ok := parseColorValue(s); ok {
				return c
			}
		}
	}
	if c := themeColorValue(config, name); !isZeroRGB(c) {
		return c
	}
	return themePresetColor(config, name)
}

// ensureThemeColors heals the "zero means unset" state on load and after a hot
// reload. Explicit black is preserved when it was saved as a colour string;
// only genuinely empty slots inherit the active theme.
func ensureThemeColors(config *Config) {
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	for _, name := range themeColorVariables {
		if s, ok := customString(config.Variables.Custom, name); ok {
			if c, ok := parseColorValue(s); ok {
				_ = setThemeColorValue(config, name, c)
				continue
			}
		}
		if !isZeroRGB(themeColorValue(config, name)) {
			continue
		}
		_ = setThemeColorValue(config, name, themePresetColor(config, name))
	}
}

// ApplyThemePreset applies a theme preset the user picked, including the
// confirmation toast.
func ApplyThemePreset(config *Config, presetName string) {
	applyThemePreset(config, presetName, true)
	// With light & dark by time of day on, a theme picked by hand becomes the
	// theme of the part of the day it was picked in, instead of being undone
	// at the next switch (themeschedule.go).
	themeScheduleNoteManualPick(config, presetName)
}

// applyThemePreset writes the preset into the config variables. notify controls
// the toast: automatic switches (battery saver, time-of-day theme) must not
// announce themselves as if the user had chosen them.
func applyThemePreset(config *Config, presetName string, notify bool) {
	preset := GetThemePreset(presetName)
	prevPreset, _ := config.Variables.Custom["theme_preset"].(string) // for the light/dark trophy
	// Route through applyColorVar so stale custom colour strings from an older
	// theme cannot override the preset chosen now.
	applyColorVar(config, "buttonColor", preset.ButtonColor)
	applyColorVar(config, "labelColor", preset.LabelColor)
	applyColorVar(config, "inputColor", preset.InputColor)
	config.Variables.Custom["theme_preset"] = presetName
	config.Variables.Custom["theme_background"] = preset.Background
	config.Variables.Custom["theme_surface"] = preset.Surface
	config.Variables.Custom["theme_surface_alt"] = preset.SurfaceAlt
	config.Variables.Custom["theme_surface_raised"] = preset.SurfaceRaised
	config.Variables.Custom["theme_text_primary"] = preset.TextPrimary
	config.Variables.Custom["theme_text_secondary"] = preset.TextSecondary
	config.Variables.Custom["theme_text_tertiary"] = preset.TextTertiary
	config.Variables.Custom["theme_border_subtle"] = preset.BorderSubtle
	config.Variables.Custom["theme_border_default"] = preset.BorderDefault
	config.Variables.Custom["theme_border_focus"] = preset.BorderFocus
	config.Variables.Custom["theme_success"] = preset.Success
	config.Variables.Custom["theme_warning"] = preset.Warning
	config.Variables.Custom["theme_danger"] = preset.Danger
	config.Variables.Custom["theme_info"] = preset.Info
	config.Variables.Custom["theme_overlay"] = preset.Overlay
	// A total conversion also rearranges the interface. The scene's own
	// geometry is never rewritten: the arrangement is a stored choice the home
	// layout reads, so "Custom" puts the authored cards back untouched.
	if preset.Arrangement != "" {
		config.Variables.Custom["homeArrangement"] = normalizeHomeArrangement(preset.Arrangement)
		if homeLayout != nil {
			homeLayout.SetArrangement(preset.Arrangement)
		}
	}
	ApplyThemeColors(preset)
	// Cached text and shape textures carry the old palette in their pixels;
	// drop them so the new theme is visible at once instead of after the LRU
	// ages them out.
	ClearTextCache()
	ClearShapeCache()
	ClearIconAtlas()
	clearHomeTextCache()
	// A theme with a wallpaper made for it brings it along, and a theme
	// without one takes a theme's wallpaper away (themewallpapers.go).
	wallpaper := themeWallpaperFollow(config, presetName)
	// The shared snapshot keeps Quick Settings levels and every other persisted
	// field intact when the theme changes. Debounced: picking a theme, the
	// battery saver and the time-of-day switch all run on the UI thread, and a
	// synchronous write (several fsyncs on the SD card) froze it.
	saveUserConfigDebounced(userConfigFromVariables(config))
	if notify {
		// notify marks a theme the user picked; automatic switches pass false.
		// Picking the theme already in use is not another change.
		if presetName != prevPreset {
			trophyEvent(tkTheme)
		}
		trophyEventDistinct(tkThemes, presetName)
		if themePresetIsLight(prevPreset) != themePresetIsLight(presetName) {
			trophyEvent(tkColorMode)
		}
		message := fmt.Sprintf("Theme: %s", preset.Name)
		if preset.Summary != "" {
			message += " · " + preset.Summary
		}
		if wallpaper != "" {
			message += " · " + wallpaper + " wallpaper"
		}
		if preset.Font != "" && uiFontChoice() == "" {
			message += " · " + themeFontName(preset.Font)
		}
		showToast(message, ToastInfo())
	}
}

// themePresetKeys are the Custom keys applyThemePreset writes.
var themePresetKeys = []string{
	"theme_preset", "theme_background", "theme_surface", "theme_surface_alt",
	"theme_surface_raised", "theme_text_primary", "theme_text_secondary",
	"theme_text_tertiary", "theme_border_subtle", "theme_border_default",
	"theme_border_focus", "theme_success", "theme_warning", "theme_danger",
	"theme_info", "theme_overlay",
}

// clearThemePreset returns a config to "no preset chosen" — the state the
// shipped configs start in — after a preset was applied on the user's behalf.
// The battery saver applies OLED and used to put back only a preset the user
// had picked, so on a default setup OLED stayed after the battery recovered.
func clearThemePreset(config *Config) {
	if config == nil {
		return
	}
	if config.Variables.Custom != nil {
		for _, k := range themePresetKeys {
			delete(config.Variables.Custom, k)
		}
		for _, name := range themeColorVariables {
			delete(config.Variables.Custom, name)
		}
	}
	config.Variables.ButtonColor = RGB{}
	config.Variables.LabelColor = RGB{}
	config.Variables.InputColor = RGB{}
	ensureThemeColors(config)
	// The built-in palette is the hub preset's (design.go).
	ApplyThemeColors(GetThemePreset("hub"))
	ClearTextCache()
	ClearShapeCache()
	ClearIconAtlas()
	clearHomeTextCache()
	// No preset has no wallpaper of its own: a theme's goes (themewallpapers.go).
	themeWallpaperFollow(config, "")
}

// themePresetOrder is the canonical, stable order for selectable presets.
// Legacy conversions stay registered but the picker filters redundant ones.
var themePresetOrder = []string{
	// Neutrals first.
	"dark", "light", "oled", "midnight", "hub", "ocean", "sunset",
	// Colour-first and character themes.
	"red", "green", "blue", "highcontrast",
	// Colour-blind-safe palettes (Accessibility panel).
	"cb-deuteranopia", "cb-protanopia", "cb-tritanopia",
	"anime", "cute", "girly",
	"sakura", "lavender", "sand", "nord", "gruvbox", "dracula",
	// Popular editor palettes and a low-blue night light.
	"catppuccin", "tokyonight", "rosepine", "everforest", "solarized-dark",
	"candlelight",
	"matrix",
	"fallout", "cyberpunk", "pipboy", "mono", "vaporwave", "copper", "essentials",
	// The palettes that bring their own backdrop glows.
	"aurora", "segablue", "dmg", "synthwave", "solarized-light", "paper",
	"forest", "amber", "oceanglass", "arcade", "eink", "ember", "moss",
	"arctic", "ruby", "cobalt", "tangerine", "orchid", "terminal",
	// The console palettes (their Style conversions lead that tab).
	"ps3", "ps5", "ps4", "switch", "switch-dark", "xbox", "xboxone", "minimal",
	// The phone launchers' light palettes (their Style conversions are the
	// iOS and Android home screens, themeplatformhome.go).
	"ioslight", "androidlight",
	// The media library's palette (the Library style, themelibrary.go).
	"library",
	// Legacy palette-plus-layout combinations are filtered from the gallery;
	// distinctive styles remain visible under Styles.
	"convert-dashboard", "convert-grid",
	"convert-ps5", "convert-ps4", "convert-switch", "convert-switch-dark", "convert-xbox",
	"convert-ios", "convert-android",
	"convert-xboxone", "convert-minimal", "convert-library",
	// The look that tones the interface down (themeessentials.go).
	"convert-essentials",
	"convert-aurora", "convert-segablue", "convert-dmg", "convert-synthwave",
	"convert-nord", "convert-solarized", "convert-paper", "convert-forest",
	"convert-amber", "convert-oceanglass", "convert-arcade", "convert-eink",
	"convert-ember", "convert-moss", "convert-arctic", "convert-ruby",
	"convert-cobalt", "convert-tangerine", "convert-orchid", "convert-terminal",
	"convert-moonbase", "convert-sunsetstrip", "convert-sakuramarket",
	"convert-deepreef", "convert-radiovault", "convert-pixelrain",
	"convert-velvetarcade", "convert-neonraceway",
}

// themeGalleryTab is one tab of the theme gallery.
type themeTab struct {
	Kind  ThemePresetKind
	Label string
	// Group narrows the tab past its Kind (themetabs.go): the distinctive styles,
	// or the Experience packs screen. Empty is the rest of the Kind.
	Group string
}

// themeGalleryTabs are the gallery's tabs, in order. Colour and Home layout
// are independent choices; Styles keeps looks with their own shape or glow.
// Experience opens the Experience packs screen, which shows the same tabs.
var themeGalleryTabs = []themeTab{
	{themeKindColour, "Colour", ""},
	{themeKindConversion, "Styles", themeTabStyle},
	{themeKindConversion, "Experience", themeTabExperience},
}

// themePresetVisible hides built-in combinations that only repeat a palette
// and a Home layout. A conversion with its own glow is still a distinct look.
// Hidden IDs remain valid in saved preferences; user themes stay available.
func themePresetVisible(name string, preset ThemePreset) bool {
	if preset.Kind != themeKindConversion || themePresetIsStyle(name) {
		return true
	}
	for _, spec := range themeConversionSpecs {
		if spec.key == name {
			base := themePresets[spec.palette]
			return (spec.bloom != "" && !strings.EqualFold(spec.bloom, base.Bloom)) ||
				(spec.bloom2 != "" && !strings.EqualFold(spec.bloom2, base.Bloom2))
		}
	}
	return true
}

// ListThemePresetsFor returns selectable presets of one kind, in order.
func ListThemePresetsFor(kind ThemePresetKind) []string {
	names := make([]string, 0, len(themePresetOrder))
	for _, name := range themePresetOrder {
		preset, ok := themePresets[name]
		if !ok || preset.Kind != kind || !themePresetVisible(name, preset) {
			continue
		}
		names = append(names, name)
	}
	return names
}

// ListThemePresets returns selectable presets in a stable, deterministic order.
// Tests use the all-kinds list to check every visible theme; production screens
// call ListThemePresetsFor for the kind they show.
func ListThemePresets() []string {
	names := make([]string, 0, len(themePresetOrder))
	for _, name := range themePresetOrder {
		if preset, ok := themePresets[name]; ok && themePresetVisible(name, preset) {
			names = append(names, name)
		}
	}
	// Safety net: include any preset not in the canonical order (e.g. new
	// themes added without updating themePresetOrder), still deterministically.
	extras := make([]string, 0)
	for name, preset := range themePresets {
		if !themePresetVisible(name, preset) {
			continue
		}
		found := false
		for _, n := range names {
			if n == name {
				found = true
				break
			}
		}
		if !found {
			extras = append(extras, name)
		}
	}
	sort.Strings(extras)
	names = append(names, extras...)
	return names
}
