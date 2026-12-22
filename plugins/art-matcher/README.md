# Boxart matcher

A POSIX `sh` plugin (no `python3`). Copy this folder into `plugins/` (the
handheld's `Apps/JukaHub/plugins`, or the desktop player's working folder),
press Refresh on Settings → Plugins, and switch it on.

- `plugin.json` uses manifest `schemaVersion` 1 and asks for the `files`
  permission (the script reads and renames files on the card).
- `art-matcher.sh` receives the action id as `$1` and custom variables as
  `--name=value`. The card root can be set with `--card=<path>` or
  `JUKAHUB_CARD`; it defaults to `/mnt/SDCARD`.

Actions:

- **Check boxart tags** (`check`) — reports the boxart pictures found in the
  card's `Imgs`, `.res` and `.media` folders, the ones whose names still
  hold region/revision tag groups (`(USA)`, `(Disc 1)`, `(Rev 1)`, `[!]`),
  and the local games that have no boxart, and the boxart that no game names.
- **Clean boxart tags** (`clean`) — renames the tagged boxart files to the
  name with their tag groups removed. A target that already exists is left
  alone.

The first line of output is the toast; the rest are log lines.
[docs/PLUGINS.md](../../docs/PLUGINS.md) documents the manifest and the
permission names.
