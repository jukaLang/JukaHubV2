# BIOS doctor

A POSIX `sh` plugin (no `python3`). Copy this folder into `plugins/` (the
handheld's `Apps/JukaHub/plugins`, or the desktop player's working folder),
press Refresh on Settings → Plugins, and switch it on.

- `plugin.json` uses manifest `schemaVersion` 1 and asks for the `files` and
  `programs` permissions (the script reads and renames files on the card).
- `bios-doctor.sh` receives the action id as `$1` and custom variables as
  `--name=value`. The card root can be set with `--card=<path>` or
  `JUKAHUB_CARD`; it defaults to `/mnt/SDCARD`.

Actions:

- **Check BIOS folders** (`check`) — reports the files in the card's `BIOS`
  folder and the `Roms/Arcade` folder, the names that hold uppercase letters
  (Linux keeps case, so `SCPH5501.BIN` does not match `scph5501.bin`),
  collisions where a lowercase name is already taken, and files `md5sum`
  cannot read.
- **Fix filename case** (`fixcase`) — renames the wrong-case files to
  lowercase. A file whose lowercase name is already taken is a parent; it
  is left alone.

The first line of output is the toast; the rest are log lines.
[docs/PLUGINS.md](../../docs/PLUGINS.md) documents the manifest and the
permission names.
