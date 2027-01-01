# Get ROMs

**Start → Games → Add games → Download ROMs** (also the ROMs home tab's
**Get ROMs** row, the Add games screen's **Over Wi-Fi** section, and a console's
page in the [Games Library](GAME_LIBRARY.md) — its **Download ROMs** tab,
already pointed at that console) searches popular ROM sites and saves the game
straight into the right console's `Roms` folder, where the Games Library picks
it up on the next scan. No account, no API key, no picking a folder.

Two sites download in the app — **EdgeEmu** and **Internet Archive**. The other
popular sites open in the built-in browser, and a ROM (or a zip with one ROM)
downloaded there is filed into the matching `Roms` folder too.

## From a console's page

Open a console in the Games Library (for example **PSP**): its page has two
tabs under the header, **Home** (its games, the default) and **Download ROMs**.
**R2** / **L2** switch between them, as does a click on the tab. The Download
ROMs tab is this screen inside the library with the console already selected,
so **EdgeEmu** picks for it load at once; **Search** (**Y**), **Source**,
**Popular sites**, **X** to download and **A** for a result's sheet work as
below. The console chips can still switch console if wanted, and **B** goes
back to the console's **Home** tab (or out of Popular sites first). Opening a
popular site in the browser leaves the library for the browser; a finished
download rescans the library, so the game is on the console's Home tab when it
lands. The tab is offered on real consoles (not Continue, Home collections,
Built-in games, Android, HTML5, Ports or OldBits).

| Console | Chip | Saves in | Files it takes |
|---------|------|----------|----------------|
| Game Boy Advance | GBA | `Roms/GBA` | `.gba` |
| Game Boy | GB | `Roms/GB` | `.gb` |
| Game Boy Color | GBC | `Roms/GBC` | `.gbc` |
| NES | NES | `Roms/FC` | `.nes`, `.fds`, `.unf`, `.unif` |
| SNES | SNES | `Roms/SFC` | `.sfc`, `.smc`, `.swc`, `.fig` |
| Nintendo DS | DS | `Roms/NDS` | `.nds` |
| Nintendo 64 | N64 | `Roms/N64` | `.n64`, `.z64`, `.v64` |
| Mega Drive / Genesis | Mega Drive | `Roms/MD` | `.md`, `.gen`, `.smd`, `.bin` |
| Master System | Master System | `Roms/MS` | `.sms` |
| Game Gear | Game Gear | `Roms/GG` | `.gg` |
| PC Engine / TurboGrafx-16 | PC Engine | `Roms/PCE` | `.pce` |
| PlayStation | PS1 | `Roms/PS` | `.chd`, `.pbp`, `.iso`, `.cue`, `.bin`, `.img`, `.m3u`, `.ccd`, `.sub` |
| PlayStation Portable | PSP | `Roms/PSP` | `.iso`, `.cso`, `.pbp`, `.chd` |
| Saturn | Saturn | `Roms/SATURN` | `.chd`, `.cue`, `.bin`, `.iso`, `.m3u` |
| Dreamcast | Dreamcast | `Roms/DC` | `.chd`, `.cdi`, `.gdi`, `.cue`, `.bin`, `.m3u` |
| GameCube | GameCube | `Roms/GC` | `.rvz`, `.iso`, `.gcz`, `.ciso`, `.wia`, `.gcm`, `.tgc`, `.dol`, `.elf`, `.m3u` |

## Searching

- **Console chips** — **All**, or one console. **L1 / R1** step through them.
  Picking one loads EdgeEmu's picks for that console.
- **Search** chip (or **Y**) — opens the on-screen keyboard; the title says
  *Game name: pokemon emerald*. Submit looks the name up on the selected site.
  While you type, the loaded list narrows by title.
- **Source** chip — **All sites**, **EdgeEmu** or **Internet Archive**.
- **Popular sites** chip — see below.

EdgeEmu answers from its own search and browse pages. Internet Archive is
asked through its advanced-search API for software whose title or subject
names the console, then each item's file list is checked for a file with one of
the console's extensions; items without one are not offered. Answers are kept
for ten minutes, so going back and forth between chips is instant; offline, the
last saved answer is shown with a note.

A result row shows the source, the size (when known) and the console. **A**
opens the game's sheet — source, console, file name, size, where it saves,
hash, description, **Download**, **Open on <site>** (in the browser) and
**Close**. **X** downloads straight from the row.

## Downloading

- The file streams to a hidden temporary file inside the console's folder,
  after a free-space check that keeps 64 MB of the card unused.
- A zip or 7z that holds exactly one ROM is unpacked to the ROM itself; a
  multi-file archive (a `.cue` set, a `.zip` of many games) is kept as it is.
  A zip or 7z with no game for the console is refused.
- Nothing is overwritten: a name already taken gets ` (2)`, ` (3)` …
- The install bar shows progress, the row's pill goes **Queued → 12% → Saved**,
  and a toast says where it landed. The library rescans as soon as it is in
  place, so the game appears on its shelf.
- One download runs at a time; the rest wait as **Queued**. The **X** on the
  install card's run or the activity chip cancels the running download and
  removes its temporary file. **B** leaves the screen; the download carries on
  in the background.
- Files over 4 GB are refused (the FAT32 limit); exFAT cards are not asked for
  more.

## Popular sites

The **Popular sites** chip lists the sites that download directly and the ones
that open in the built-in browser:

- **EdgeEmu** and **Internet Archive** — switch the search to that site.
- **Vimm's Lair**, **ROMSPedia**, **Retrostic**, **Emuparadise**, **CoolROM**,
  **Rom Hustler** — open in the browser on the console's page, or on that
  site's search for the name typed in **Search**.

A ROM downloaded in the browser with a console-only extension (`.gba`, `.gbc`,
`.nes`, `.sfc`, `.z64`, `.nds`, `.rvz` …) is moved from Downloads into
`Roms/<console>` and the library rescans. A zip or 7z with exactly one ROM is
unpacked there first. Anything ambiguous — a `.bin`, `.iso` or `.zip` with
several games, an installer, a manual — stays in Downloads, and the row's
detail says where a moved file went.

## Notes

- Downloading needs Wi-Fi. Offline, the Add games row says **Wi-Fi first** and
  opens the Wi-Fi screen; the ROMs tab's row does the same when nothing is
  saved yet, and otherwise shows the saved results with a note.
- Only download games you own or that are legal where you live. Some sites
  listed under **Popular sites** gate their downloads behind their own pages
  and ads; JukaHub opens them and does not bypass anything.
- Get ROMs is in the Games Library's [Add games](GAME_LIBRARY.md) flow
  alongside **From your phone**, **From a computer**, **From a USB stick**,
  **Free games** and **RomM server**.
