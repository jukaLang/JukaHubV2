# LED pulse

A POSIX `sh` plugin (no `python3`). Copy this folder into `plugins/` (the
handheld's `Apps/JukaHub/plugins`, or the desktop player's working folder),
press Refresh on Settings → Plugins, and switch it on.

- `plugin.json` uses manifest `schemaVersion` 1 and asks for the `files`
  permission (the script reads and writes the LED sysfs files).
- `led-pulse.sh` receives the action id as its first non-option argument and
  custom variables as `--name=value`. The sysfs root can be set with
  `--sysroot=<path>` or `JUKAHUB_SYS_ROOT` (default `/`).

Actions:

- **Show LED status** (`status`) — reports the LEDs under
  `/sys/class/leds/`, one log line each (name, brightness, max brightness,
  colour), and the battery level and state from
  `/sys/class/power_supply/`.
- **Set LED color** (`setcolor`) — needs `--led=<name>` and `--rgb=#rrggbb`
  (6 hex digits, with or without `#`). Writes the colour to the LED's
  `color` file and, when the LED has a brightness file, sets it to the max.
- **Set LED brightness** (`setbrightness`) — needs `--led=<name>` and
  `--value=<n>`. Writes the value to the LED's `brightness` file; a value
  above the max is refused.
- **Low-battery LED warning** (`lowbat`) — when the battery is below 15%,
  writes `#ff0000` (red) to the color file of every LED that has one, and
  reports it; otherwise it reports that no warning is needed.

The first line of output is the toast; the rest are log lines.
[docs/PLUGINS.md](../../docs/PLUGINS.md) documents the manifest and the
permission names.
