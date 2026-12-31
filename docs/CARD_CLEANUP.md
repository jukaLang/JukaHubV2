# Clean up card

**Tools → System → Clean up card** frees space on the SD card in one press.
It finds files that are safe to remove, shows them in groups with their size
and file count, and deletes only what is switched on after one confirmation.

## What it cleans

The safe groups are switched on by default. **Duplicate files** and **Large
files (review)** start switched off because their files should be checked
first. **A** switches one group on or off, **X** on a group shows the files it
will remove; outside a group **X** switches all groups on or all off. **Y**
scans again, and **B** goes back. The screen shows free space now and after
cleaning, a breakdown of the biggest folders on the card, and the path of the
last clean-up report (`data/card-cleanup-report.txt`, which lists every path
that was removed). A read-only card is reported and nothing can be cleaned
until it is writable.

| Group | What goes |
|---|---|
| **Swap file** | `data/jukahub.swap` and a paused `data/jukahub.swap.part`. A swap file that is switched on right now is kept. JukaHub makes it again when **Extra memory (swap)** needs it. |
| **Backup files** | Loose `.bak`, `.tmp`, `.part` and `.old` files beside JukaHub and at the top of its data folder, the safety backups in `data/backups`, and the update engine's old backups in `patch/backups`. |
| **Error and crash logs** | The log folder's files (`errors.txt`, `logs.txt`, `crash-*.txt`, `autostart.log`), except the current session's `crash-session-*.txt`, the emulator logs in `data/gamediag`, and the exported log folder `JukaHub-logs` at the card's top. |
| **Mac and PC junk** | `._` AppleDouble files, `.DS_Store`, `Thumbs.db`, `desktop.ini`, `__MACOSX` folders, and the macOS folders `.Trashes`, `.Spotlight-V100`, `.fseventsd` and `.TemporaryItems` at the card's top. `System Volume Information` is never touched. |
| **Caches** | JukaHub's regenerable caches: `music-cache`, `subtitles`, `narrate-cache`, `voice-cache`, `webp-covers`, `medialibrary` and `update-cache`. |
| **Old JukaHub versions** | Earlier builds kept in `patch/versions`. The newest copy stays so a rollback still works. |
| **Update leftovers** | Staged and downloaded updates in `patch/staging` and `patch/downloads`, an erase's `.erased-trash` folders, and the App Center's `.jukahub-staging`, `.jukahub-rollback` and `.jukahub-trash` folders. |
| **Helper downloads** | Half-downloaded or unpacked helper files in `required/`: `.ffmpeg-bundle*`, `.ffmpeg-download-*`, `.tool-stage-*`, `.yt-dlp-*` and the `.tmp` unpack folder. |
| **Duplicate files** (off by default) | Extra copies of the same file (same size and SHA-256 content hash) in `Roms`, `Music`, `Audiobooks`, `Videos`, `Pictures` and `Screenshots`. One copy of each file is always kept. `Saves`, `BIOS` and `Overlays` are never checked. |
| **Large files (review)** (off by default) | Files of 200 MB or more in `Roms`, `Music`, `Audiobooks`, `Videos`, `Pictures` and `Screenshots`. Check the list before cleaning: it can include games or videos you want. `Saves`, `BIOS` and `Overlays` are never checked. |
| **Empty folders** | Empty folders inside the content folders (`Roms`, `Music`, `Audiobooks`, `Videos`, `Pictures`, `Screenshots`, `Saves`, `BIOS`, `Overlays`). The content folders themselves are never removed. |

## What stays

Games in `Roms`, saves and save states, BIOS files, media, your settings,
JukaHub's program files and the JukaHub app itself are never listed and never
removed. No folder outside JukaHub's folders, its log folder and the card's
junk files is touched.

The automatic **Tidy the card at start** (Settings → About) still removes the
Mac and PC junk once per boot; this screen is the by-hand clean that also
frees the bigger files.
