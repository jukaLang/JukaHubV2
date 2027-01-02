# Dock & ambient mode

When the handheld is plugged in — or simply left alone — JukaHub can turn it
into a dock display instead of leaving the launcher on screen: a large clock,
today's weather, the track that is playing, and a slideshow of your photos.

Open it from **Start → Ambient**, or let it appear by itself:

| Situation | When the screen appears |
|-----------|-------------------------|
| Charging | after 45 seconds without input |
| On battery | after the normal idle timeout (`screensaverTimeout`, 25 seconds by default) |

Any input wakes a darkened panel. **B** (or Escape) leaves the screen; the ambient
screen never opens over a modal, a game or a full-screen video.

## What it shows

- **Clock and date** in the top-left, plus the next alarm when one is enabled.
- **Weather** in the top-right. It reads the same forecast as the header chip
  but does not depend on it: a minimal top bar can still show weather on the
  dock, and `ambientWeather: false` hides it here. Until the first fetch answers
  it reads "Weather — loading…".
- **Now playing** in the bottom-left: track name, play/pause state, position and
  a progress bar. With nothing loaded it says "Nothing playing" and **A** starts
  the music folder.
- **Battery**, charging state, the sleep-timer countdown and the photo counter in
  the bottom-right.
- **New chat messages** in a card above the now-playing panel, the same card the
  starfield screensaver shows.
- **Photos** behind it all, fading from one to the next every 20 seconds.

## Photos

The slideshow reads the first folder that exists from:

1. `ambientPhotos` in `jukauser.json` (or `variables.custom`), if set;
2. `/mnt/SDCARD/Photos`;
3. `/mnt/SDCARD/Pictures`;
4. `~/Pictures`, then `~/Pictures/JukaHub`.

PNG, JPEG, BMP and WebP are listed (WebP decodes through the built-in Go
decoder when the runtime's SDL_image has none). Subfolders and hidden files are skipped. The folder is rescanned every
five minutes, and every 30 seconds while it is empty, so copying a photo onto
the card shows up without a restart. A file that fails to decode is skipped
rather than retried on every frame.

Photos are drawn cover-fit over the screen with a dark scrim, so portraits do
not letterbox and bright pictures do not wash out the text. With no photos the
screen falls back to the theme gradient — the clock, weather and now-playing
cards still work.

## Controls

| Button | Action |
|--------|--------|
| A / Enter / Space | Play / pause the current track (starts the music folder when idle, unless Music on the idle screen is off) |
| Left / Right (L1 / R1) | Previous / next track |
| Up / Down | Volume up / down |
| Y | Cycle the sleep timer: off → 15 → 30 → 60 → 90 minutes → off |
| X | Screen off — audio keeps playing |
| N | Next photo |
| Any key / tap | Wake a darked panel |
| B / Start / Escape | Leave ambient mode |

Every action is also a chip along the bottom of the screen, so a touchscreen or
mouse can do the same thing without a controller. Each chip names the button
that presses it (**B** on Exit), and the row keeps those names on the Brick's
4:3 panel, which is too narrow for the badges and the labels together. The pad in the Phone
Companion web UI presses the same buttons, including waking a darked panel.

## Music on the idle screen

**A** is the dock's Play: it starts the music folder, and with no music on the
card it tunes in to internet radio. **Settings → Power & battery → Music on the
idle screen** turns that off (`"idleMusic": false` in `jukauser.json`): **A**
then only pauses or resumes what is already loaded, the dock never starts audio
or downloads a station list of its own, and a press on an idle screen cannot
begin playing anything. The sleep timer, screen off, the clock and the photos
work as before.

## Sleep timer and screen-off audio

The sleep timer is the one you want at night: when it fires it **stops
playback** and blanks the panel. It is cancelled by leaving ambient mode, so an
armed timer cannot black out the screen while you are using the device.

**X** is different: it blanks the panel immediately and *keeps the music
playing*. In that state the render loop draws nothing at all — it sleeps in
200 ms steps and only keeps the alarm check running — so the panel is dark and
the only CPU work left is audio decoding. Any key, controller press or tap
brings the screen back. An alarm firing wakes the screen too, since a darked
ambient display is exactly how the device gets used overnight.

## Settings

Ambient mode is on by default and replaces the starfield screensaver as the idle
screen. Both keys live in `jukauser.json` (or `variables.custom` in the
config):

| Key | Type | Default | Meaning |
|-----|------|---------|---------|
| `ambientMode` | bool | `true` | `false` restores the classic screensaver and disables auto-entry |
| `ambientWeather` | bool | `true` | show the forecast on the dock (independent of the header chip) |
| `ambientPhotos` | string | detected | folder for the slideshow; an absolute path is best |
| `idleMusic` | bool | `true` | the dock's **A** may start your music folder, and internet radio when there is none; off, it only pauses or resumes what is already loaded |

```json
{
  "variables": {
    "custom": {
      "ambientMode": true,
      "ambientWeather": true,
      "ambientPhotos": "/mnt/SDCARD/Photos/Dock"
    }
  }
}
```

With `ambientMode: false` the starfield screensaver is the idle screen and its
`screensaverTimeout` applies; the dock still opens by hand from Start → Ambient.
The timeout can be changed in Settings → Display → **Lock screen after** or from
Quick Settings, in steps from 15 seconds up (25 by default). Start → Ambient still opens the dock screen manually in that case.

Neither idle screen comes up while something is loading: the modal loading card,
a video being resolved before playback starts, a scene transition, or a video
site search. Audio or video playing, downloads, installs and an AI answer hold
the screen off too. When the wait ends the idle countdown starts over rather
than dropping onto the idle screen the moment the spinner disappears.

## Game slideshow and game videos

Settings → Power & battery → **Idle screen** has two more choices besides the
clock dock and the starfield. Both are new and **not yet checked on a TrimUI**.

- **Game slideshow** — a random game from your library every 8 seconds: its
  gameplay picture or its cover, shown whole, drifting slowly and fading into
  the next, with the game's name and console in a small caption. **Slideshow
  pictures** chooses **Box art and screenshots** (default), **Box art** or
  **Screenshots**; screenshots are a game's libretro snap (`.snap`) and its
  gameplay picture (`.gameplay`). A game without a picture of the chosen kind
  is left out of the pool.
- **Game videos** — a random video snap of one of your games, muted, the next
  one when it ends. It is only offered when the card has snaps (the same clips
  the Games library previews: `game-snaps/<Console>/<game file name>.mp4` or
  `.webm` in JukaHub's data folder). Without any for the games on the card,
  the slideshow shows instead.

Neither shows the time, the weather or the network, so a screenshot of them
gives nothing away. Any press wakes the screen at once and stops the video.
The idle low-power state still applies; while a video plays the processor
keeps the same limit the dock keeps for music, so the clip stays smooth. With
no game pictures at all the starfield shows.

The choice is stored as `ambientMode: false` plus `idleScreenKind`: `stars`
(the default), `slides` or `videos`.

## Related

- [Controls](CONTROLS.md) — the rest of the device, screen by screen
- [Configuration](CONFIGURATION.md) — where these keys live
- [Music player](CONTROLS.md#music-player) — the playback the screen controls
- [Alarm](CONTROLS.md#alarm) — alarms that wake the darkened panel
