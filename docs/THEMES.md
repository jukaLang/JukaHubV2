# Theme files

## Theme AI (Chat → Theme AI)

Chat has a **Theme AI** tab, between Juka AI and Notes. You describe the look
you want in plain words and Juka changes it:

- **Colours:** background, surface, surfaceAlt, surfaceRaised, text,
  textSecondary, textTertiary, accent, focus, button, label, input, borders
  (borderSubtle, borderDefault, borderFocus), bloom and bloom2 glows, success,
  warning, danger, info (all `#rrggbb`), and overlay (`#rrggbb` or
  `#rrggbbaa`). Surfaces and text shades are still mixed from the main colours
  the same way the manual colour rows do when only those are given.
- **Colour names and shades:** common colour words plus shade words such as
  "dark blue", "pale pink", "pastel mint", "neon cyan" and "muted red".
- **Two-tone colours:** "pink and cyan" sets the accent to pink and the glow
  to cyan.
- **Whole moods:** "cozy", "pastel", "neon", "space", "tropical",
  "autumn", "winter", "candy", "vintage", "royal", "mocha",
  "halloween", "holiday", "blueprint", "sunrise" and "calm" make a full
  palette, even offline.
- **Several changes at once:** each colour phrase gets its own slot, so
  "dark blue background with pink accent and a cyan glow" sets all three. Hex
  values work too, and "call it Midnight" names the theme.
- **Wallpapers:** a shipped wallpaper by name (`Neon Horizon`, `Midnight
  Aurora`, `Deep Ocean`, `Misty Forest`, `Ember Glow`, `Paper Garden`,
  `Sakura Dusk`, `Arctic Light`, `Vice Sunset`), a mood word with "wallpaper"
  ("forest wallpaper"), or "no wallpaper" to remove it.
- **Relative changes:** "darker", "lighter", "brighter", "more vivid",
  "muted", "warmer", "cooler", "more contrast" and "less contrast" adjust
  the current palette. `brighten`, `saturate`, `warmth` and `contrast`
  (-100 to 100) do the same in a model answer.
- **Home layout:** `tabs`, `dashboard`, `grid`, `carousel` or `widgets`.
- **Styles:** console and launcher looks such as PS5, PS4, PS3, PS2, PS1, PSP,
  Switch, Xbox, Xbox One, Xbox 360, Wii, Atari 2600, GameCube, SNES, N64,
  Dreamcast, Mega Drive, Game Boy, iOS, Android, Library, Minimal, every
  built-in palette by name ("ruby theme", "tokyo night", "solarized light"),
  the Experience looks ("Pixel Rain", "Moonbase", "Neon Raceway"), and
  "surprise me" for a random look.
- **Shape, size and type:** corner roundness (`tileRadius` 0–32), focus ring
  colour, text size (85–145 %), including "text size 130", a typeface
  (`font`: "pixel font", "monospace", "rounded font", "atkinson", …), a
  surface recipe (`style`: "flat", "outlined", "terminal", "paper",
  "elevated", "glass") and glass strength (`glassFill`, `glassEdge`, 0–300 %).
  A font the model names is downloaded on demand the same way a theme's font
  is.
- **Reset:** "reset the theme" goes back to the default look.

The request is answered by the AI provider chosen in Settings (Groq or
another connected AI) when a key and internet are available. The model may
answer with `{"reply":...,"theme":{...}}` or a bare theme object, with prose
or markdown around it; a reply with no theme change applies nothing. The
prompt also lists the current preset and palette, the wallpapers and the
optional `consoleAccents` object. Without a key or internet, the built-in
keyword parser handles the requests above (presets, moods, colours, shades,
wallpapers, layout, shape, text size, relative tweaks, a random look, a name
and reset), and the installed offline model answers freer requests.

The result is saved as a normal theme file, `themes/ai-theme.json`, applied
at once, and listed in the theme gallery like any other custom theme. Each
change replaces the previous AI theme. Chat history for the tab stays on this
device.

Theme files let you add a palette without editing JukaHub. Save one JSON file
per theme in the installation's `themes/` directory, for example
`themes/paper.json`. The file name without `.json` is the theme ID; `name` is
the label shown in the gallery. Built-in IDs take precedence, and an invalid
file is skipped.

Every color field below is required. Colors accept `#RRGGBB` or `#RRGGBBAA`;
the final byte in the second form is alpha. The optional `bloom` and `bloom2`
fields accept only opaque `#RRGGBB` colors.

| JSON key | Purpose |
|----------|---------|
| `name` | Required display name. |
| `background` | Base scene color; also selects the light or dark glass tint. |
| `buttonColor` | Tint used by authored buttons. |
| `labelColor` | General label color. |
| `inputColor` | Text-entry field surface. |
| `surface` | Main panel and card surface. |
| `surfaceAlt` | Alternate surface for secondary rows and sections. |
| `surfaceRaised` | Raised surface for cards above a panel. |
| `textPrimary` | Main headings and important values. |
| `textSecondary` | Body text and ordinary labels. |
| `textTertiary` | Captions, hints and quiet status text. |
| `borderSubtle` | Low-emphasis dividers and resting edges. |
| `borderDefault` | Standard card and control outlines. |
| `borderFocus` | Focused control outline. |
| `success` | Positive status fill or icon. |
| `warning` | Caution status fill or icon. |
| `danger` | Error or destructive status fill or icon. |
| `info` | Informational status color and the accent for focus rings and highlights. |
| `overlay` | Scrim color behind modal panels. |
| `summary` | Optional short note shown for a total-conversion theme. |
| `arrangement` | Optional Home layout. `dashboard`, `grid`, `carousel`, `widgets` and `tabs` make a total conversion; blank, `custom` or an unknown value leaves the layout alone. |
| `bloom` | Optional color for the first glow in Home's backdrop. |
| `bloom2` | Optional color for the second glow in Home's backdrop. |
| `carouselStyle` | Optional Home composition for the Carousel layout: `ps4` (the PS4 shelf with its blue light and information strip; alias `shelf`), `ios` (phone app grid, dock and page dots; aliases `iphone`, `apple`), `android` (Material launcher grid, dock and gesture pill; aliases `material`, `pixel`), `strip` (equal square tiles), `ps1` (paged, bevelled system menu), `ps2` (vertical browser list and blue orbit), `ps3` (cross media bar: a column of icons crossing a line over blue waves), `psp` (horizontal icon crossbar and waves), `wii` (channel row of white panels on a lit page; alias `nintendo`), `switch` (Switch 2 home screen), `hub` (PS5 welcome hub), or `text` (Minimal UI text list; aliases `minimal`, `list`). Blank or unknown keeps the centred carousel. Only visible with `"arrangement": "carousel"` - except `library`, the Library look, which dresses the Tabs Home instead (use it with `"arrangement": "tabs"`). |
| `tileRadius` | Optional corner radius of Home's tiles and the shared cards, in 1280x720 design pixels, `0` to `32`. `0` or missing keeps 20. |
| `focusRing` | Optional `#RRGGBB` color for the ring around a focused Home tile. Missing uses `info`. |
| `focusRing2` | Optional `#RRGGBB` color the ring pulses toward for about two seconds after each move. Needs `focusRing`; the pulse stays off with reduced motion. |
| `consoleAccents` | Optional object mapping canonical console names (`SNES`, `Mega Drive`, `PlayStation`, `Game Boy Advance`, ...) to `#RRGGBB` colors. In the Games library the focused highlight and focus rings ease to the console's color as the focus moves across consoles or opens a console page. Missing keeps `info` everywhere. See **Per-console accents** below. |
| `boxArtAccents` | Optional boolean, on by default. Set `false` to keep the Games library on the theme accent instead of taking a color from the focused game's box art. A console with `consoleAccents` keeps its own color first. |
| `font` | Optional typeface for the whole interface: a face id from Settings → Display → Font (`atkinson`, `poppins`, `kanit`, `sharetechmono`, `vt323`, `silkscreen`, `pressstart`, `comicneue`, `lato`, `firasans`, `ubuntu`, `andika`, `notosansjp`, …), a `file:<name>.ttf/.otf` already in the fonts folder, or `"inter"` / blank for the bundled Inter. A catalogue face is **downloaded on demand** the first time the theme is picked, through the same downloader as the Font setting; Inter is drawn until it lands. Nothing is downloaded if the owner picked a font of their own, if Legible reading font is on, or if the face lacks the interface language's letters. See **Theme typography** below. |
| `style` | Optional surface recipe: `glass` (default), `flat`, `outlined`, `terminal`, `paper` or `elevated`. Changes fill and edge strengths, focus-ring weight and corner roundness across the interface — not just colours. See **Theme typography and surfaces** below. |
| `glassFill` | Optional `0` to `300` percent strength of glass fills for this theme only, overriding the `style` recipe's fill strength; `100` is the shipped glass strength. |
| `glassEdge` | Optional `0` to `300` percent strength of glass edges and hairlines for this theme only, overriding the `style` recipe's edge strength; `100` is the shipped glass strength. |

Example:

```json
{
  "name": "Paper",
  "background": "#f4efe4",
  "buttonColor": "#e2d8c5",
  "labelColor": "#2b2924",
  "inputColor": "#ebe5d8",
  "surface": "#faf8f2",
  "surfaceAlt": "#eee9de",
  "surfaceRaised": "#e5dfd1",
  "textPrimary": "#241f18",
  "textSecondary": "#484238",
  "textTertiary": "#625b50",
  "borderSubtle": "#00000012",
  "borderDefault": "#c4baa7",
  "borderFocus": "#245d68",
  "success": "#2f6b3f",
  "warning": "#7f5900",
  "danger": "#a23a2a",
  "info": "#245d68",
  "overlay": "#f4efe4cc",
  "summary": "A warm paper palette",
  "arrangement": "grid",
  "bloom": "#e6c77a",
  "bloom2": "#c78c66",
  "font": "atkinson",
  "style": "paper"
}
```

### Per-console accents

An optional `consoleAccents` object gives each console its own accent color:

```json
"consoleAccents": {
  "SNES": "#8f6bff",
  "PlayStation": "#3b82f6",
  "Game Boy Advance": "#22c55e"
}
```

Names are the library's canonical console names, matched without case. In the
Games library the focused highlight and focus rings ease from the previous
console's color to the focused console's color when you move across the grid or
open a console page. The same object in `jukaconfig.json` under
`variables.Custom.consoleAccents` overrides the theme's entries. Invalid names
or colors are rejected in theme files and ignored in the config. Reduced motion
and Low Power snap the change instead of blending; without a mapping the
theme's `info` accent is used everywhere.

When the focused console has no accent of its own, the library takes the
focused game's box art colour instead (its dominant colour, read off the render
thread and eased the same way), unless the theme file sets
`"boxArtAccents": false`.

## Theme typography and surfaces

A theme's `font` and `style` keys travel with its palette the way its glows and
corner radius do, so a style changes lettering and card construction too — not
only colours. No font files ship inside JukaHub: a theme names a face from the
same free-font catalogue Settings → Display → Font offers, and picking the
theme **downloads that face on demand** (regular and bold cut) through the same
validated installer. Until it lands, the interface draws in Inter; if the
download fails or the device is offline, Inter stays. Nothing is fetched when
the owner has picked a font of their own in Settings, when Legible reading font
is on, or when the face cannot draw the interface language (for example a
Latin-only face on a Russian interface). An installed face stays in the fonts
folder like any font picked in Settings and can be picked there directly.

Fonts used by the built-in looks: **Atkinson Hyperlegible** for reading,
editorial and accessibility looks; **Poppins** for phone launchers and bright
consoles; **Kanit** for console dashboards; **Share Tech Mono** for technical
and night palettes; **VT323** for CRT and phosphor looks; **Silkscreen** and
**Press Start 2P** for 8-bit retro styles; **Comic Neue** for playful palettes.
The Font row in Settings shows `Theme · <name>` while following the theme, or
`Downloading <name>…` while its face is arriving; picking any face there (even
Inter) keeps it across every later theme change, and **Theme's own** in the
Font list returns to following the theme.

The `style` key picks one of six surface recipes:

| `style` | Fills | Edges | Focus ring | Corners | Typical looks |
|---------|-------|-------|------------|---------|---------------|
| `glass` (default) | shipped frosted pane | hairline | 3 px | shipped | neutral palettes, Library |
| `flat` | 45% of glass | slightly firmer | 2 px | 65% | reading, essentials, cool palettes |
| `outlined` | 18% of glass | strong outline | 2 px | 35% | 8-bit and crisp console looks |
| `terminal` | 22% of glass | phosphor edge | 1 px | 20% | terminal, CRT and Pip-Boy |
| `paper` | 60% of glass | printed edge | 2 px | 80% | paper, e-ink, editorial |
| `elevated` | 130% of glass | softer | 3 px | 120% | phone launchers, plush consoles |

Reduce Transparency, Increase Contrast, Glass opacity and the accessibility
text-size settings always win over a theme's recipe: solid surfaces stay solid,
the focus ring still widens for contrast, and strength tokens such as scrollbar
thumbs and tracks keep their readable minimum.

A theme file can also set the glass strength itself: `glassFill` and `glassEdge`
take `0` to `300` percent (100 is the shipped glass) and override the chosen
`style` recipe's fill and edge strengths for that theme alone. A theme without
them keeps its recipe's values, and Reduce Transparency, Increase Contrast and
Glass opacity still win over both.

## Styles and layouts

Theme presets has three tabs: Colour, Styles and Experience. Colour changes the
palette without moving Home cards. Home layout is a separate setting under
Settings → Theme & look, with Tabs, Standard, Hero grid, Carousel and Widgets.
Tabs starts with a **Front page** and shows a search bar above plain page
views; see [HOME_TABS.md](HOME_TABS.md).
The first-run tour offers the same five layouts with visual previews.

Styles contains console-inspired looks, Library, Minimal UI and looks with
their own background glow. These can change colors, tile shapes, the Home
arrangement, the focus treatment, **the typeface** and **the surface recipe**,
with no logos or artwork. Library also sets its headings in the embedded Lora
serif. Plain palettes stay in Colour (with reading and mood palettes still
carrying a gentle font and surface pairing). Built-in combinations that only
repeated a palette and a layout no longer fill the gallery; existing saved
selections still load. User-authored conversion themes remain available in
Styles.

The Essentials look is a style (it appears in the Styles tab) built on the
Essentials colour palette. It changes what is shown, not the Home layout, and
it takes the extras off while it is on (see the Essentials row in the table
above for what steps aside).

| Theme | Palette in the Colour tab | Home | Look |
|-------|---------------------------|------|------|
| PS5 Style | PS5 Night | Carousel, `hub` | The welcome hub on a near-black page. "Games  Media" heads Home (a tap on Media opens it). Your Home tiles are one row of small rounded icon tiles; the focused one stands larger at the left with its name beside it, and the row ends at both sides. Under it, two pills (trophy progress, the game library) and a board of flat graphite cards: battery, Continue with its artwork, Chat, Trophies by tier, the last game played, Packages, Storage, Now playing and today's playtime. Down enters the board, A opens what a card shows, white focus ring, 10 px corners. Edit Home arranges the row and hides the board while open. |
| PS4 Style | PS4 Night | Carousel, `ps4` | Near-black navy with a deep-blue bloom behind the shelf. Small 10 px rounded tiles run along the top-left; the focused tile is larger, with a white ring, and the row sits above the console's information strip: the selected tile's name and line on a flat panel with a blue edge and its place in the row. (This was PS5 Style before the welcome hub; `shelf` remains an alias.) |
| PS1 Style | PS1 Grey | Carousel, `ps1` | A six-tile paged system menu with light grey bevels, small controller-colour accents and a blue focus frame. Left and Right move between pages. |
| PS2 Style | PS2 Black | Carousel, `ps2` | A vertical browser list on black and deep indigo, with the selected item beside a blue orbit. Up and Down walk the list. |
| PS3 Style | PS3 Night | Carousel, `ps3` | The cross media bar: a column of icons runs above and below a line across the screen, the focused one on the line and larger, its name and description reading to the right of the crossing, over slow blue waves. Up and Down walk the column; Left and Right step off it to the top bar and footer. |
| PSP Style | PSP Waves | Carousel, `psp` | A horizontal crossbar of floating icons above translucent blue waves. The selected item's name and detail sit below the row; Left and Right walk it. |
| iOS Style | iOS Light | Carousel, `ios` | The phone home screen on the light iOS palette. The first four Home tiles are the frosted dock; the rest are a paged grid of four squircle app icons with labels, page dots over the dock, and the home indicator below it. The page itself is lit like a wallpaper behind the glass: a wash of the theme's bloom down the screen with two soft glows, and a dock whose glass is lighter where that light lands on it. Left and Right move along a row and page at the edges, Up and Down move down the columns, and Down from the last row reaches the dock. The status bar and the search pill stand in for the phone's top chrome. |
| Android Style | Android Light | Carousel, `android` | The Material launcher on the Android light palette, with an at-a-glance card under the status bar: the greeting on the left, the day's date and time closing it on the right. The page carries the accent washed down it over two soft blooms — the wallpaper's colour pulled into the surface the way Material You does — and the dock's glass is frosted over it. The first five Home tiles are the dock; the rest are a paged grid of five circular (or rounded, by `tileRadius`) app icons with labels, page dots and a gesture pill. D-pad navigation mirrors iOS. |
| Switch 2 Style | Switch Light | Carousel, `switch` | The console's home screen on light grey. Your picture sits in the top-left corner (A opens Trophies), the time, signal and battery in the top-right. One row of square tiles with 6 px corners: the games you played last come first, each its box art edge to edge, then your Home tiles as colour squares. The row scrolls only at its edges; the focused tile's name sits above it in cyan and a cyan outline pulses after each move. Under the row is a centred line of round buttons: Games, Chat (with its unread count), Store, Search, PlayStation Remote Play (on the handheld), Xbox Remote Play, Phone Companion, Settings and Power. A hairline, a controller glyph and the Start and A hints close the screen. The greeting, search pill, Remote Play pills, pairing code and power pill give way to the round buttons. Edit Home edits the tiles with its usual strip. |
| Switch 2 Style Dark | Switch Dark | Carousel, `switch` | The same home screen on charcoal grey. |
| Super Nintendo Style | Super Nintendo | Hero grid | Lavender grey with purple buttons; the Japanese pad's four colours as status colours. |
| Nintendo 64 Style | Nintendo 64 | Widgets | Charcoal with the four emblem colours; a yellow ring pulsing to green, 6 px tiles. |
| GameCube Style | GameCube Indigo | Dashboard | Deep indigo, 14 px tiles. |
| Xbox Style | Xbox Green | Widgets | Dark charcoal with green highlights and glow. The Widgets grid uses 8 px rounded rectangles with a white focus ring. |
| Xbox One Style | Xbox One | Hero grid | The 2013 Metro dashboard: near-black backdrop, flat square tiles (2 px corners), lime-green glow and a white focus ring. |
| Library | Library | Tabs, `library` | A media library's front room on studio grey. The top bar starts with a large serif clock over the date (the clock control: A opens the calendar) and holds the tabs in one glass capsule. Every tab opens in the Library view ([HOME_TABS.md](HOME_TABS.md#views)): a dark featured banner for the selected item — its picture on the right, a gold letter-spaced kicker ("FEATURED IN GAMES"), its name in a serif, its line, Play / Resume / Open (A) and Options (X), a dot per item — over a serif heading and a row of tall 2:3 posters with round play marks, all standing on a boardwalk of dark planks under a soft light. The views you pick under Library are kept apart from every other theme's. 12 px corners, gold focus ring. The serif is Lora (SIL Open Font License), embedded and renamed; names it cannot draw are set in Inter, and Legible reading font or Bold text switch it off. |
| Minimal UI | Minimal | Carousel (`text`) | Just text: black page, Home as a plain list of names, the focused one white with a thin bar before it and its description after it. No tiles, art or glows. |
| Essentials | Essentials | keeps the Home layout you have | A quiet slate that takes the extras away while it is on: Home's secondary tabs and optional tiles, the Start menu's other ways to stream, install and tinker, and the daily tip all step aside. Continue, games, media, apps, Files, Settings and anything you added yourself stay. Choose another theme and every row comes back — nothing is stored or rewritten. |
| Mega Drive Style | Mega Drive | Dashboard | Black, red and gold, square 4 px tiles. |
| Dreamcast Style | Dreamcast | Carousel, `strip` | White with the swirl's orange, 16 px tiles. |
| Xbox 360 Style | Xbox 360 | Hero grid | White dashboard panels with Xbox green accents and 8 px corners. |
| Wii Style | Wii | Carousel, `wii` | The console's channel menu: white channel panels in a row on a pale page lit by the theme's blooms, each carrying its icon on a tinted plate and its name under it. The selected channel wears the console's blue frame over a glow, the row's place in the list reads on a hairline under it, and the heading names the page on the track's own margin. Left and Right walk the row and hold at its ends; Up and Down leave for the header and footer. 14 px corners. (Alias `nintendo`.) |
| Atari 2600 Style | Atari 2600 | Carousel, `shelf` | Wood-grain brown and copper-orange switches, 4 px corners. |

Game Boy and Sega Blue remain available as colour palettes. Choose Hero grid
separately to recreate their previous Home layout.

### Game and brand themes

JukaHub also ships game-inspired colour palettes in the Colour tab. These
recolour the interface to match the mood of a game or brand — no logos or
artwork, just colour. Each one carries a two-tone focus ring — two neons of
its own palette, so the ring swings to the second colour after a move — and
card corners cut to its own character: blocky 2 px for Minecraft, hard 4 px
for DOOM and Tetris, soft 18 px for Animal Crossing:

| Theme | Mood |
|-------|------|
| Pip-Boy | Vault-Tec terminal green phosphor with amber warnings |
| Fallout | Vault-Tec olive-black with amber phosphor |
| Koi Pond | Deep blue water with warm orange accents |
| Zelda | Hyrule forest green with Triforce gold |
| Minecraft | Earthy grass green, dirt brown and sky blue |
| DOOM | Hellish red and brown on dark metal |
| Halo | Master Chief green and Forerunner cyan on dark steel |
| Sonic | Sonic blue with gold ring accents |
| Pokemon | Pokeball red and white on night blue |
| Portal | Aperture orange and blue on test-chamber grey |
| Stardew Valley | Cozy farm greens, golden wheat and soft browns |
| Animal Crossing | Island leaf green, sky blue and warm white |
| Among Us | Space crew red and cyan on starship dark |
| Terraria | Sky blue, grass green and underground brown |
| Final Fantasy | Crystal blue and gold on midnight |
| GTA6 | Vice City neon pink and cyan over a tropical sunset purple: a hot-pink focus ring that swings cyan after each move, 14 px card corners, and per-console neon accents (pink NES, violet SNES, mint Game Boy, orange Dreamcast…) that ease across the Games library |
| Metroid | Zebes night: acid green and visor orange on deep space navy, with an acid-green focus ring that swings to ice-beam blue |
| Resident Evil | Raccoon City horror: blood red and green herb on a near-black ward, with a blood-red focus ring that swings to warning amber |
| Tetris | Block-stacking neon: seven piece colours on a dark board, 4 px corners and a cyan focus ring that swings to O-piece yellow |

Several of these themes also animate their backdrop: a slow drift of glows
in the theme's own colours — Forerunner energy under Halo, hellfire embers
under DOOM, vault dust turning amber under Fallout, phazon sparkles under
Metroid, rings spreading like blood in water under Resident Evil, rows of
piece colour rushing under Tetris, and under GTA6 a tropical night: stars
twinkling over a sun
setting on the water, with neon signs sputtering along the coast and their
reflections shaking in the sea. The motion
is computed from the clock, costs a handful of texture copies a frame, and
stops entirely when Reduced Motion or Low Power is on.

### Home layout presets

Two theme files in `themes/` ship complete Home presets using the existing
Carousel compositions:

| Theme file | Look |
|---|---|
| `charcoal-switch.json` | **Charcoal Switch** — a Switch-style Home on charcoal: `arrangement` `carousel`, `carouselStyle` `switch`, 12 px card corners, a red focus ring (`focusRing` `#ff4554`) that flashes pink (`focusRing2` `#ffb3b8`), the shared top status bar with clock and battery, and per-console accents (#e60012 NES, #8f6bff SNES, #22c55e Game Boy Advance, #3b82f6 PlayStation, #ff4d4d Arcade) for the Games library. The engine draws the big rounded cards, the smooth D-pad focus scaling and the round action row. |
| `pure-focus.json` | **Pure Focus** — a typography-first Minimal UI Home: pure black page, no glows, `arrangement` `carousel`, `carouselStyle` `text`, 2 px corners and a white thin-bar focus ring (`focusRing` `#ffffff`). The shared top bar keeps the clock and battery subtle, the list walks by name with Up and Down, and the Games library keeps its `L2`/`R2` letter jump on every console page. |

Both files are complete theme files, so they load from the card's `themes/`
folder like any other theme. The built-in gallery also offers similar looks as
**Switch 2 Style Dark** and **Minimal UI**; these files add their own palettes
and, for Charcoal Switch, per-console accents. Keep the same `arrangement`,
`carouselStyle`, `tileRadius`, `focusRing`, `focusRing2` and `consoleAccents`
keys when you copy them into your own theme.

### OLED deep-black and pixel-grid presets

Two theme files in `themes/` pair the pure `#000000` OLED palette with a crisp
pixel-grid look, for the TrimUI Brick (1024 × 768, 4:3) and the Smart Pro
(1280 × 720, 16:9):

| Theme file | Look |
|---|---|
| `oled-deep-black.json` | **OLED Deep Black** — every surface is pure `#000000` or almost black, so the panel only lights the text and the focus ring. No bloom, and Battery Saver's OLED keeps the wallpaper away, for the longest battery life. |
| `oled-pixel-grid.json` | **OLED Pixel Grid** — the same black palette with a Hero grid Home, square 0 px tiles and a lime focus ring (`focusRing` `#39ff14`) that flashes cyan (`focusRing2` `#00e5ff`). |

For crisp scanlines over the games, pair them with **Settings → Emulation →
Look** (see [LOOKS.md](LOOKS.md)):

- **Pixel perfect** turns on integer scaling (`video_scale_integer`), so every
  game pixel is a whole number of screen pixels. On the Brick (1024 × 768)
  240 × 160 Game Boy games fill 960 × 640 at 4× and 320 × 240 games fit 3×
  (960 × 720); on the Smart Pro (1280 × 720) the same 4× and 3× scales leave a
  black frame around the picture.
- **CRT**, **LCD grid** and **Scanlines** draw the scanline or pixel-grid
  overlay. Pick one per console under **Adjust for**, or leave **Auto** to pick
  CRT for the TV consoles, LCD grid for the handhelds and Pixel transparency
  for the Game Boys. **Tune look** changes scanline strength and grid darkness.
- A grid overlay and a grid shader together draw the grid twice: choose one.

The third tab, Experience, is the Experience packs screen: a pack switches the
theme, Home, sounds and start screen together, with Undo. That screen shows the
same tabs, so Tab, L1/R1 or a click moves back to the presets.

To get the same look in your own theme file, set the matching
`arrangement`, `carouselStyle`, `tileRadius`, `focusRing` and `focusRing2`
keys from the table above.

## Theme wallpapers

JukaHub ships nine wallpapers, each drawn for a family of colour presets
from their own palettes and glows, and a theme that has one brings it along:

| Wallpaper | Themes |
| --- | --- |
| Neon Horizon — a synthwave sun over a neon grid | Synthwave, Vaporwave, Cyberpunk, Arcade, Sonic, Among Us, Tetris |
| Midnight Aurora — northern lights over dark ridges | Midnight, Aurora, Nord, Dracula, Halo, Portal, Final Fantasy, Metroid |
| Deep Ocean — light shafts and bubbles over a reef | Ocean, Ocean Glass, Cobalt, Blue, Koi Pond, Terraria |
| Misty Forest — pines in layered mist, fireflies | Forest, Green, Gruvbox, Zelda, Minecraft |
| Ember Glow — sparks rising from a fire | Ember, Sunset, Amber CRT, Ruby, Red, Pip-Boy, DOOM, Resident Evil |
| Paper Garden — watercolour sprigs on warm paper | Paper, E-Ink, Sand, Solarized Light, Moss, Stardew Valley, Animal Crossing |
| Sakura Dusk — cherry blossom over a far mountain | Sakura, Cute, Girly, Lavender, Orchid, Pokemon |
| Arctic Light — snowy ranges under a pale sky | Arctic, Light |
| Vice Sunset — a tropical sunset over the bay, palms in silhouette | GTA6 |

A style built on one of those palettes (the Styles tab) brings the same
picture. The defaults, OLED, the high-contrast and colour-blind palettes, the
terminal looks and the console styles keep the glass backdrop: they are looks
of their own.

The rule runs whenever a theme is put on — picked by hand, by the light & dark
schedule, by Battery Saver (OLED takes a theme's wallpaper away; the theme
coming back brings it back), by an experience pack (whose own wallpaper
choice comes after and wins):

- a wallpaper you chose in the wallpaper picker — or **None** chosen there —
  is never replaced;
- otherwise the theme's wallpaper goes on, and a theme without one takes a
  theme's wallpaper away again.

Settings → Theme & look → **Theme wallpapers** (on by default,
`"themeWallpapers"`) turns this off, taking a theme's wallpaper away; turning
it back on forgets a "None" picked earlier and puts the theme's on.

The pictures are 1280 × 720 (drawn by `branding/mkwallpapers.py`, embedded in
JukaHub) and are copied into the data folder's `wallpapers` folder the first
time the picker opens or a theme needs one; the picker lists them there, and
its **JukaHub wallpapers** row opens that folder from any other. On a screen
of another shape (the Brick's 4:3) the copy is the middle of the picture at
the screen's shape, because a wallpaper is stretched to the screen. A copy you
delete is not put back, except when a theme needs it; a file of the same name
JukaHub did not write is never replaced. They are drawn to read under the
backdrop's veil: vivid for the dark themes, soft for the light ones, with
nothing important in the middle where the glass goes.

## Menu colour

Settings → Theme & look → **Menu colour** keeps the theme (its backgrounds,
surfaces and text) and changes only its accent: the focus ring, pills, progress
bars and highlights. *Theme's own* (the default) leaves the theme's colour;
the ten others are Sky, Mint, Lime, Amber, Coral, Rose, Violet, Indigo, Teal
and White, mid tones that read on dark and light themes. A console look's own
focus ring (Switch, PlayStation…) follows the pick too.

The colour stays through everything that repaints the theme: picking another
preset, the light & dark schedule, Battery Saver's OLED theme, plugins,
experience packs, restoring a backup and a config reload. The usual readability
rules still apply, so a colour too close to the background (White on Light) is
darkened for the ring and for accent text rather than disappearing. It is
stored as `"menuColour": "theme" | "sky" | "mint" | "lime" | "amber" | "coral" |
"rose" | "violet" | "indigo" | "teal" | "white"` in the custom variables, or as
any `"#rrggbb"` picked with the colour picker (below). Look packs still take
only the names.

Below Menu colour, **Match wallpaper** takes the accent from the dominant
colour of the Home wallpaper and saves it as a custom `menuColour` (`#rrggbb`);
a video wallpaper or no wallpaper says so instead.

## Your own colours

Below Menu colour, Theme & look has four more colour rows that sit on top of
whatever theme is on, the same way Menu colour does:

| Row | Changes | Stored as |
|---|---|---|
| **Background colour** | The page under everything. Without a Surface colour, the theme's panels, cards and borders are re-mixed from it, and if the theme's text no longer reads on it (under 4.5:1) the text turns black or white. | `colourBackground` |
| **Surface colour** | Panels, bars and raised cards (the raised and alternate shades are mixed from it). | `colourSurface` |
| **Text colour** | Labels and lists; the dimmer secondary and tertiary text is mixed from it toward the background. | `colourText` |
| **Focus ring colour** | The ring around what is selected, on Home and on every other screen. It is kept at 3:1 against the surfaces, like the accent. | `colourFocus` |

Each row starts at *Theme's own* (stored as `""`); Left/Right step through the
colour palettes' colours for that row. **A opens the colour picker**, as it now
does on Menu colour and on Button, Label and Input colour too:

- a swatch of the new colour beside the one it replaces, its `#RRGGBB`, and its
  contrast against the colour it is read with ("4.8:1 against the background ·
  reads well");
- **Red, Green and Blue sliders** from 0 to 255: Up/Down picks one,
  Left/Right moves it by 5 (hold to repeat), L1/R1 (PgUp/PgDn) by 1 (hold to
  repeat), a tap on a track sets it there;
- **X** types the colour on the keyboard (`#RRGGBB` or `R,G,B`);
- **Y** (Shift+Y backwards) steps through the row's presets: the theme's own
  colour, each palette's colour for that row and the row's swatches;
- **A** applies, **B** cancels. Nothing behind the sheet changes before A.

The colours stay through everything that repaints the theme, like Menu colour.
High contrast keeps its own black-and-white palette while it is on.

## Contrast check

Settings → Theme & look → **Contrast check** reads the colours on screen now
(the theme, your colour overrides, high contrast and the colour-blind palette)
and reports weak pairs. The row shows the summary (*All pairs pass* or the
count of weak pairs); A opens the list, with each weak pair's ratio and the
ratio it needs.

- **Text** (primary, secondary and tertiary) against the background, surface,
  surface alt and surface raised must reach 4.5:1, or 7:1 while Increase
  Contrast is on.
- **Focus ring** against the same four surfaces must reach 3:1, both for
  normal vision and as protanopia, deuteranopia and tritanopia see the
  colours (Machado et al. simulation). A pair that passes for normal vision can
  still read weakly in one of the colour-blind views; the row names that view.

## Colour palettes

**Colour palette** sets background, surface, text, menu (accent) and focus ring
colours in one go: *Classic* (black and white),
*Night*, *Paper* (a light one), *Sakura*, *Forest*, *Ocean*, *Amber* and *Mono*.
Alongside them sit the editor and night-light palettes: *Catppuccin*, *Tokyo
Night*, *Rosé Pine*, *Everforest*, *Solarized Dark* and *Candlelight*, each
carrying its own background, surfaces, inks and semantic colours so the whole
app - not just Home - wears it. Every palette's text reads at 7:1 or better on
its background and its accent
and ring at 3:1 or better. *Theme's own* clears all five. A list with a line on
each opens on A; the row reads *Your own mix* once a single colour was changed.
**Reset colours** (with a confirmation) puts every colour row, Button, Label and
Input colour and Glass opacity back to the theme's.

## Glass style

Settings → Theme & look → **Glass** chooses how JukaHub's glass looks.
*Classic* (the default) is the clear frosted pane with a hairline edge.
*Realistic* mimics Apple's Liquid Glass: what is behind a card or button is
blurred and slightly magnified, the top of the pane catches a sheen, a bright
rim follows the light from the top left (with a softer glint on the opposite
corner), and Home cards float on a soft shadow. Overlay sheets, small chips and
pills, and panes over videos or games get the light and rim but not the blur.
Realistic is off while Reduce Transparency or High contrast is on. It is stored
as `"glassStyle": "classic" | "realistic"` in the custom variables.

## Glass opacity

**Glass opacity** (10 % to 100 %, default 100 %) makes the glass panes, the focused card and row fills, the Tabs
Home's tab pill and list highlight, and Realistic glass's frost more see-through,
so the wallpaper shows through them. Edges and focus rings stay as they are.
Reduce transparency keeps everything solid whatever it says. It is also a
switch in **Quick Settings**, next to Magnifier and Increase contrast, so a
screen whose text is hard to read can be made solid without finding this page.
Stored as `"mainColourOpacity": "10"` … `"100"`.

## Animations

**Animations** (Settings → Theme & look → Glass & motion) is *Comfy* (the default, today's
timings), *Snappy* (the same motions in 60 % of the time: the transition between
screens, menus, panels and sheets arriving, and the focus ring's glide) or
*Off*. Off is Reduce motion itself: choosing it turns the Reduce motion switch
(and its Quick Settings tile) on, and Comfy or Snappy turn it off again. A
Power mode other than Default decides on its own, as it does for Reduce motion.
Stored as `"animSpeed": "comfy" | "snappy"`.

## Screen transition

**Screen transition** (Settings → Theme & look → Screen transition) picks how a new screen arrives: **None** (the default, an instant switch), **Fade in**, **Swipe up**, **Swipe down** or **TV static**. Swipe up/down slides the old screen off and brings the new one in from the opposite edge; TV static fades a burst of static in and out around the switch. Reduce motion (and a Power mode that sets it) makes every style switch instantly. Stored as `"transition": "none" | "fade" | "swipe-up" | "swipe-down" | "tv-static"`.

## Liquid glass concepts

These images are design concepts, not screenshots: they show where Realistic
glass could go next, and none of them is a shipping screen yet. Each pane is
drawn the way Realistic describes it (blurred and slightly magnified backdrop,
top sheen, a rim lit from the top left with a glint on the far corner, a soft
shadow), plus one thing the current renderer does not do: the last few pixels
of every edge bend the scene like the rim of a lens, with a faint colour
fringe. All data is made up (9:41, "HomeNet", the games and their art). They
are rendered by `branding/mkglass_concepts.py`; run
`python3 branding/mkglass_concepts.py` to redraw them after a change.

<p><img src="assets/glass-concept-1-home.png" alt="Concept: the Home dashboard with every card in realistic liquid glass over the navy backdrop's cyan and violet lights; the Continue card shows original synthwave art with a glass Resume pill and play button on top"></p>

**Liquid Home.** The Home dashboard with every card, the search pill and the
footer in Realistic glass. The backdrop's lights show through each card, so
the row of cards shades from cyan on the left to violet on the right. The
Continue card keeps its artwork; only the chip, the play button and the
Resume pill are glass, and they bend the art under them. The icon wells are a
second, smaller layer of glass on each card.

<p><img src="assets/glass-concept-2-dock.png" alt="Concept: a carousel of square game covers with the focused one larger and ringed in white, and a floating glass dock at the bottom whose Games slot carries a magnifying glass lens"></p>

**Floating dock with a lens.** The Carousel layout with a floating glass dock
in place of the footer. The covers sink a little behind the dock, so their
colours run through it (the orange kart cover glows in the middle). The
focused slot is a clear lens rather than a highlight: it magnifies the icon
under it, and moving with L1/R1 would slide the lens along the dock.

<p><img src="assets/glass-concept-3-quick-settings.png" alt="Concept: a Quick Settings sheet in liquid glass over a dimmed Home, with round glass toggles for Wi-Fi, Bluetooth, Airplane, Focus, Share screen and Rumble, two glass sliders with liquid fills, a now-playing card and three power pills"></p>

**Quick Settings sheet.** Quick Settings as one large pane over a dimmed Home.
Toggles are glass drops that fill with the accent when on; the focused one
takes the white ring. Brightness and Volume are glass capsules with a light
liquid fill and a clear thumb that magnifies the edge of the fill. Today's
overlay sheets get the rim but no blur, so this one would need the blurred
backdrop cached when the sheet opens.

<p><img src="assets/glass-concept-4-in-game.png" alt="Concept: the in-game menu as a clear dark glass pane over an original pixel-art platformer, with Resume highlighted in an accent glass pill, and a glass toast reading Saved to slot 2"></p>

**In-game menu over a running game.** The hold Select + L2 menu as clear glass:
over games the pane bends and magnifies the frame but does not blur it, which
keeps it cheap and keeps the game readable as context. A dark tint carries the
text. The "Saved to slot 2" toast uses the same glass.

<p><img src="assets/glass-concept-5-variants.png" alt="Concept: the Games tile six times, in Clear, Tinted and Reduce Transparency, on a dark theme in the top row and a light theme in the bottom row, over stripes that show the bending"></p>

**Clear, Tinted and Reduce Transparency.** The same Games tile on a dark and a
light theme. Clear is Realistic as it is now; Tinted mixes the accent into the
glass (iOS 26's tinted option) so text sits on a steadier colour; Reduce
Transparency drops the glass for an opaque surface with a hairline edge. The
stripes behind are there to show how much each one bends and blurs. Tinted
would be a third value of `glassStyle`; Reduce Transparency already exists and
already turns Realistic off.

## Glass rules

Glass is derived from the theme's `background` and `info` accent rather than
copied directly from the surface colors. On a dark background, controls use a
translucent white tint; on a light background they use deep slate with a
stronger alpha. The light or dark choice comes from background luminance.

The shared glass controls keep fixed strengths: resting fill is 13% tint, hover
17%, focused 20% and pressed 26%. The resting edge is 20% tint and the hover
edge is 40%; disabled controls use an 8% fill and 14% edge. A focused control
gets a three-pixel accent ring and lifts by three pixels. Light themes use a
deep-slate tint at 1.5 times the alpha (capped at full opacity); dark themes use
white. The `info` accent falls back to a legible focus color if it is too close
to the background.

Modal sheets are opaque blends of the background, 7.5% glass tint and 3.5%
accent, so content behind a sheet cannot show through its text. Recessed and
raised sheets use related mixes: the recessed sheet uses less tint, while a
raised card adds a light glass layer. Theme files do not set these glass
strengths. Choose text and surface colors with enough contrast for both regular
and derived glass surfaces. JukaHub derives readable text variants for semantic
status colors; their fills remain the authored colors.

For the rest of the configuration format, see
[Configuration](CONFIGURATION.md).
