# Accessibility

JukaHub has a single panel that collects the settings that make the handheld
usable for people who are not the default player. It is in the Start menu as
**Accessibility**, and every change applies to the whole app immediately — no
restart, no per-screen configuration.

| Button | Action |
|--------|--------|
| D-pad Up / Down | Move between rows |
| D-pad Left / Right | Change the focused value |
| A | Change the focused value (or reset, on the reset row) |
| B / Back / Esc | Close the panel |
| Mouse / touch | Tap a row to change it; tap outside the card to close |

## Text size

Steps through **85%, 100%, 115%, 130% and 145%**. The scale is applied inside
`getCachedFont`, the one function every label in the app resolves its font
through, so scenes, overlays, toasts, the on-screen keyboard and the panels all
resize together. A change drops the font and label caches and the next frame is
drawn at the new size.

What it does not do: reflow layouts. Cards and buttons keep their configured
geometry. A button that cannot grow fits its label by stepping the text down a
pixel at a time instead of cutting it to "Play…" — but never below the size the
same label has at 100%, so the word stays whole wherever the layout allows and
the accessibility size is only given up where there is no room at all. A label
that still does not fit at that floor is ellipsised. The scale is a readability
aid, not a zoom.

These rules were checked by a render audit of both shipped configs at 145% on
both real canvases (1280×720 and the Brick's 1024×768) until the render tests
were retired in November 2026; check both canvases by eye when you change a
label size, a font role or a control's footprint

## Legible reading font

**Legible reading font** (Settings → Accessibility) draws every menu, list and
Home label in a face drawn for low vision instead of the bundled Inter:
**Atkinson Hyperlegible** for English, German, Spanish, French, Italian and
Portuguese, and **Andika** (SIL's face for new readers, which has Cyrillic) for
Russian. Turning it on is the opt-in to download that face: when the device
does not have it — a TrimUI never does — JukaHub fetches it into the fonts
folder (`<JukaHub>/data/fonts` on the handheld, `%APPDATA%\JukaHub\fonts` on
Windows) with Settings → Display → Font's downloader: GitHub's raw host first,
jsDelivr's mirror second, HTTPS only, and the file must be a real TrueType/
OpenType font with the letters the interface needs before it is used. Atkinson
Hyperlegible is about 110 KB, Andika about 2.4 MB. A toast shows the progress,
and the screen switches to the face the moment it lands. Inter draws until then.

* **Offline.** The setting remembers that the face is wanted and looks again
  every 30 seconds until the device is online, then downloads it; nothing runs
  once the face is there. A download that fails is tried three times a run,
  then the next face is tried.
* **At start.** With the setting on and the face missing (a new card, a copied
  `jukauser.json`), the download starts about 20 seconds after launch.
* **Language.** A face that cannot draw the interface language is skipped, so
  a Russian interface never shows "…" in place of letters: switching to Russian
  with the setting on draws in Inter at once and fetches Andika.
* **Readable font.** While the setting is on, a **Readable font** row picks the
  face: **Auto** (the above), any face JukaHub can download (Atkinson
  Hyperlegible, Andika, Lato, Fira Sans, Ubuntu, Poppins, Kanit, Comic Neue,
  Share Tech Mono, VT323, Silkscreen, Press Start 2P, Noto Sans JP/KR/SC/Arabic),
  or a readable face this device already has (Lexend, Verdana, Tahoma, Segoe UI,
  Arial, Calibri, Trebuchet MS, Georgia, DejaVu Sans, Liberation Sans).
  Left/Right step through faces that are here and draw the language; A lists
  them all, and picking one that is not here downloads it with the same
  downloader and sets it as the interface face at once.
* **Removing it.** Settings → Display → **Remove a font** deletes a downloaded
  face; JukaHub does not fetch it back until the setting is turned on again or
  the face is picked from the Readable font list (A) — a Left/Right step,
  Auto included, never fetches it.

Auto's order is Atkinson Hyperlegible, Andika, Lexend, Verdana, Tahoma, Segoe
UI, Arial, Calibri, Trebuchet MS, Georgia, DejaVu Sans, Liberation Sans, then
every other downloadable catalogue face — the first one present that draws the
language — and then Inter. A face
copied into the fonts folder by hand under its usual file name
(`AtkinsonHyperlegible-Regular.ttf`, `Andika-Regular.ttf`) counts as present,
so the setting works with no connection at all. The legible face wins over the
face picked in Settings → Display → Font.

## Readable status colours

Status colours are authored as fills — chips, warning bars, danger rings — where
WCAG's 3:1 graphics ratio is the requirement. Labels are drawn in the same
semantic colours, though ("Failed", "Offline", the Groq status), and a fill is
not automatically legible text: across the shipped presets a substantial share
of them measured below the 4.5:1 body-text ratio on their own background.

Rather than retune 25 palettes by hand, `TextInk` in `player/design.go` derives
a text variant of each status colour: the same hue, blended towards white (or
towards dark ink on a light palette) only as far as the ratio requires, and
returned untouched when the authored colour already passes. Fills keep the
authored colour, and accent *text* goes through the same derivation while the
accent *fill* does not. Labels use the ink accessors — `SuccessInk`,
`WarningInk`, `DangerInk`, `InfoInk` — and `ColorTextAccent` for accent text.

`TestStatusInkIsReadableInEveryTheme` holds the contract for every preset: each
ink clears 4.5:1 on the background and on both surfaces, and the result still
carries the hue of the colour it came from instead of collapsing to grey.

## Font

**Font** (Settings → Accessibility) sets any interface font, whether or not
Legible reading font is on. It lists Inter (built in), every font JukaHub can
download, the readable and system faces the device has, and font files copied
into the fonts folder. A font that is not on the device is downloaded and
applied when picked from the list. Picking a font here turns Legible reading
font off, so the picked face is the one drawn.

## Bold text

**Bold text** draws every menu, list and Home label in a bold face. With the
bundled Inter it uses Inter SemiBold. With a downloadable font, JukaHub uses
that font's bold cut; if the bold cut is not on the card yet, it downloads it
and redraws in bold as soon as it lands. When the font has no bold cut at all
(a single-cut download or a system face), Bold text falls back to the bundled
Inter SemiBold, the default bold face.

## High contrast

Switches to the **High Contrast** theme: black surfaces, white text, yellow
focus ring and much heavier borders. It is the same preset that appears in the
theme gallery, so it can also be chosen there.

## Colour-blind palettes

Three palettes built from the Okabe–Ito set, chosen so that the status colours
(success / warning / error) stay distinguishable under each dichromacy:

| Mode | Accent | Notes |
|------|--------|-------|
| Deuteranopia | sky blue `#56b4e9` | red/green status colours replaced by blue/orange |
| Protanopia | yellow `#f0e442` | error moves to magenta, success to blue |
| Tritanopia | orange `#e69f00` | blue/yellow pairs removed; info becomes magenta |

They are approximations of a whole design discipline, not a substitute for one.
A colour-blind palette takes priority over High Contrast; turn one off before
the other to see it.

## Button remapping

A physical → logical keymap, applied once per controller event before any
overlay or scene sees it, so the whole app agrees on what "select" means. The
panel edits it two ways, and the last one you touch wins:

* **Button layout** — a whole-state preset: **Standard** or **Nintendo** (A/B
  and X/Y both swapped). Applying one clears the per-button rows below, so a
  preset is never half-true; any individual remap makes the row read **Custom**.
* **A**, **B**, **X**, **Y**, **L1**, **R1** — one row per button, showing the
  action it currently sends (a preset already applied is included in that
  answer). Left and right walk the list of actions: the button itself, then the
  others, then **Disabled** last, and back. Choosing an action for A or B folds
  the Nintendo preset back into a plain remap rather than leaving two rules for
  the same button.
* **Select button** — **Default**, **Swapped** (Select sends Start and Start
  sends Select, so both stay reachable) or **Disabled** (Select is swallowed;
  Start still opens the menu). Select and Start share one row on purpose: two
  rows free to fight over them could leave no way into the menu.

The rows write the stored keymap (`a11y_keymap` in `jukauser.json`, e.g.
`a:b,select:none`), and the same layer is what a new remappable button would
use: no scene or overlay needs to change. The d-pad is deliberately never
remapped — it drives focus everywhere, and swapping it would make navigation
impossible to learn.

## One-handed mode

Playable with one hand: the d-pad does the navigating *and* the confirming, so
the thumb never has to leave it. Turn on **One-handed mode**, then **tap the
chord button** (L1 by default) and the next d-pad press becomes a face button:

| Direction | Becomes |
|-----------|---------|
| D-pad Up | **A** (open, confirm) |
| D-pad Down | **B** (back, cancel) |
| D-pad Left | **X** |
| D-pad Right | **Y** |

* Tap the chord button once to arm the next press. The arm is one-shot: after
  that press the d-pad is a d-pad again.
* Tap it a second time to cancel. Holding it works the same as tapping once and
  never leaves the latched state behind.
* The chord output still goes through the button remaps, so one-handed mode,
  the layout presets and the per-button rows compose.
* **Chord button** chooses which shoulder or Back acts as the modifier, so it can
  be the one your other hand reaches. The chosen button stops doing its own
  action while the mode is on (L1 normally pages a list, for example).
* The mode applies everywhere the app reads the pad, including the on-screen
  keyboard and every panel.

This is an in-app aid. JukaHub launches emulators as child processes and does
not see their input, so the chord cannot press buttons inside a running game;
for in-game one-handed play, RetroArch's own hotkey remapping is the tool, and
standalone emulators each need their own configuration.

## Slower key repeat

**Key repeat → Slow** doubles the delay before a held direction starts repeating
on the on-screen keyboard, and doubles the repeat interval. The press itself is
unchanged, so typing a single character still feels immediate; it is only the
runaway after a long hold that goes away. It affects this keyboard only; physical
keyboard repeat remains controlled by the operating system.

## Power mode

**Power mode** cycles through **Default**, **Battery Saver**, **Balanced** and
**Performance**. Battery Saver enables Low Power and Reduced Motion and uses the
slowest frame cadence. Balanced keeps motion on while allowing the interface to
slow down when idle. Performance keeps the full frame cadence and motion on.
Default leaves the separate Low Power and Reduced Motion settings in charge.
This controls JukaHub's interface, not the CPU limit used when a game launches.

## Vibration strength

On devices with a vibration motor, **Vibration strength** cycles through
**Soft**, **Normal** and **Strong**. The separate **Vibration** switch in
Settings → General turns feedback off completely; the strength setting only
changes how strongly the interface pulses.

## Spoken navigation

**Narration** (Settings → Accessibility, the first row) reads aloud whatever is
focused: the control's name, its value and what pressing A does — "Vibration,
on. Switch with A." — so JukaHub can be used without seeing the screen.

**Turning it on without looking.** Hold **L1 and R1 together for three
seconds** on the pad, or press **Ctrl+Alt+Z** on a keyboard (the left Alt key).
Two rising tones mean narration is on, two falling tones that it is off. The
same chord works on every screen, and it changes nothing else: L1 and R1 still
do what they always do when tapped.

What it reads:

* **Settings** — the sections, every row (a switch says on or off, a list its
  value, "Left and right change it."), the option lists and confirmations.
  Rest on a row and its description follows after a short pause.
* **Home** — the focused tile or header control.
* **The Start menu**, **the Games library** (consoles and games), **the top
  bar** (Back, Wi-Fi, notifications…) and **the on-screen keyboard** (each key
  by name: "shift", "delete", "capital B", "question mark").
* **Dialogs** — the question and its message once, then the focused button.
* **Messages** (toasts), after the focused control, when **Read messages** is
  on.

How it behaves:

* A new focus cuts the old speech off at once. Holding a direction does not
  read every row it passes: only the one the focus settles on is spoken.
* Juka's own answers come first. Narration never talks over Juka; it waits for
  the answer to end and then reads what is focused by then.
* Nothing is read while a game is running, or while an alarm rings.
* Quiet Mode does not silence narration (it is how the device is used), but
  the messages Quiet Mode holds back are not read either.
* Hints follow the button hints setting: with a keyboard it says "Open with
  Enter." instead of "Open with A.".

The settings, shown while narration is on:

| Row | What it does |
|-----|--------------|
| **Speaking rate** | 0.8× to 2.5×. The pitch stays the same at every speed. |
| **Read hints** | What A does, and a setting's description after a pause. |
| **Read messages** | Pop-up messages, read after the focused control. |
| **Narration voice** | PC only: Windows' default, female or male voice. |

**The voice.** Narration speaks with the device's own voice and works offline:
on the handheld that is the offline voice (Piper, Lessac — the smallest,
quickest one), on a PC Windows' built-in speech. It never sends what is on your
screen to an online service. If the handheld does not have the offline voice
yet, turning narration on downloads it once (about 90 MB, the same download as
Settings → Voice & AI → Offline voice) with a message at each quarter; without
Wi-Fi it says so and starts by itself when you are online. Until the voice is
there, each focused control answers with a soft tone.

**Speed on the handheld.** Every word narration says is kept: the first time a
name is read the voice makes it (a fraction of a second once the voice is
loaded), after that it plays at once. The words said everywhere — "on", "off",
the hints, the Settings sections — and the neighbours of the focused control
are made ahead while you rest. Kept words live in `narrate-cache/` in
JukaHub's data folder (at most 16 MB; the least recently heard go first) and
in memory (4 MB on the handheld). The voice stays loaded while you browse and
is let go about 45 seconds after you stop, when a game starts, or when memory
runs low.

## Where the settings live

Accessibility preferences are stored in `Apps/JukaHub/jukauser.json`. The
accessibility-specific keys below are kept in `variables.Custom`:

| Key | Type | Meaning |
|-----|------|---------|
| `a11y_font_scale` | number | 0.85 – 1.45, `1.0` is the shipped size |
| `a11y_legible_font` | bool | draw the UI in a readable face (Atkinson Hyperlegible; Andika for Russian), downloading it into the fonts folder when it is missing; bundled Inter until it is there |
| `a11y_legible_face` | string | the Readable font row: `""` is Auto, else `atkinson`, `andika`, `lexend`, `verdana`, `tahoma` or `segoeui` |
| `a11y_high_contrast` | bool | high-contrast palette on |
| `a11y_colorblind` | string | `""`, `deuteranopia`, `protanopia`, `tritanopia` |
| `a11y_swap_ab` | bool | face buttons A/B swapped |
| `a11y_swap_xy` | bool | face buttons X/Y swapped |
| `a11y_one_handed` | bool | one-handed chord mode on |
| `a11y_chord_button` | string | `l1`, `r1`, `back` or `l3` |
| `a11y_slow_repeat` | bool | keyboard repeat delay and interval doubled |
| `a11y_prev_theme` | string | theme restored when the palettes are switched off |

Power mode is the built-in `variables.powerMode` setting (`""`, `battery`,
`balanced` or `performance`). Vibration strength and its on/off switch are
`hapticsIntensity` and `hapticsEnabled` in `variables.Custom`; the switch is
available only when a motor is detected. These values can be set from a PC
before the device boots, and they survive updates like every other setting.

## Limitations

* Text scaling does not shrink the layout to match: at the largest step, dense
  list rows show less text because labels are ellipsised.
* The colour-blind palettes replace the whole theme. Re-selecting a theme in
  Settings → Theme restores ordinary colours and turns the palette off.
* Remapping covers the controller only. Keyboard bindings are unchanged.
* One-handed mode changes what the app itself does with the pad. A game that is
  already running is outside it — see the note above.
* The slow key repeat applies to the on-screen keyboard, which is the only place
  the app repeats a held direction itself; SDL's own key repeat for a physical
  keyboard is left at the system default.
