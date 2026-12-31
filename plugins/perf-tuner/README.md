# Performance tuner

A POSIX `sh` plugin (no `python3`). Copy this folder into `plugins/` (the
handheld's `Apps/JukaHub/plugins`, or the desktop player's working folder),
press Refresh on Settings → Plugins, and switch it on.

- `plugin.json` uses manifest `schemaVersion` 1 and asks for the `files` and
  `programs` permissions (the script reads and writes the CPU's sysfs files).
- `perf-tuner.sh` receives the action id as its first non-option argument and
  custom variables as `--name=value`. The sysfs root can be set with
  `--sysroot=<path>` or `JUKAHUB_SYS_ROOT` (default `/`); the state file with
  `--state=<file>` or `JUKAHUB_PERF_TUNER_STATE` (default `perf-tuner.state`
  in the plugin's folder).

Actions:

- **Show CPU profile** (`status`) — reports each cpufreq policy's governor and
  frequency limits, whether the governor is writable, and any saved original
  settings.
- **Use performance profile** (`performance`) — saves the original settings,
  raises each policy to its highest advertised clock and selects the
  `performance` governor.
- **Use balanced profile** (`balanced`) — puts the saved frequency limits back
  and selects `schedutil`, `ondemand` or another dynamic governor.
- **Use battery profile** (`battery`) — lowers each policy to its lowest
  advertised clock and selects `powersave` when offered.
- **Restore original profile** (`restore`) — writes the saved governor, minimum
  and maximum frequencies back, then removes the saved state. The state
  survives a reboot, so the original settings can be put back later.

A governor that is read-only (no root on most firmwares) or a device with no
cpufreq controls is reported on line 1 and nothing is changed. The first line
of output is the toast; the rest are log lines.
[docs/PLUGINS.md](../../docs/PLUGINS.md) documents the manifest and the
permission names, and [docs/DEVICE_TUNING.md](../../docs/DEVICE_TUNING.md)
covers the handheld's other CPU tuning paths.
