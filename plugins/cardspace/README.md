# Card space

A POSIX `sh` plugin (no `python3`). Copy this folder into `plugins/` (the
handheld's `Apps/JukaHub/plugins`, or the desktop player's working folder),
press Refresh on Settings → Plugins, and switch it on.

- `plugin.json` uses manifest `schemaVersion` 1 and asks for the `programs`
  permission (the script runs `df`).
- `cardspace.sh` receives the action id as its first non-option argument and
  custom variables as `--name=value`. The folder can be set with
  `--dir=<path>` (default `/mnt/SDCARD` when it exists, else `/`).

Actions:

- **Free space** (`free`) — the free and total space of the folder's
  filesystem.
- **Total and used** (`usage`) — the total, used and available space.

The first line of output is the toast; the rest are log lines.
