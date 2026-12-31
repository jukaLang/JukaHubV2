# Hardware validation log

## 2026-12-04 — Every overlay card's text slot measured from its own string (all screens)

`TestOverlayTextSlotsHoldTheirCatalogueString` (`player/overlay_measure_test.go`) is now the one real-font table. It resolves the two faces the screens draw through the renderer's own calls — the name role `medium` (**24 px**) via `getCachedFont`, and the Start menu's caption role `small` at `footerHintSize` (**16 px**) via `getFontSized`, so accessibility text size and the legibility floor apply where the UI applies them — takes for every slot the longest string the catalogue can hand it (English or any `i18n/*.json` translation, whichever is wider), sizes every beside element from the real row data the renderer draws beside a label, and checks at 1280x720 and 640x480 that:

- a whole-fit slot (a label, a value, a title, a footer's way out) holds its measured string;
- an ellipsized slot (a label whose right-aligned value takes its share, a section name in a fixed rail, a network byline) draws inside its measured room — the drawn ellipsis is asserted, not just the room;
- the Start menu's state badge is drawn (`startMenuItemRooms`) for every string the menu builds, measured at the 16 px caption face it is drawn with, and the name is ellipsized to the room the pill leaves;
- the GAME PROGRESS row carries both the percentage and the count wherever the row can: `42% · 420/1000` on the 1280 card (186 px) and `420/1000` on the 640 one (110 px), `Mastered` for a full set, `0%` only for a 0/0 set; the title ellipsizes first (`overlayTitleRoom`, 164 px at 1280, 35 px at 640);
- each footer keeps its way out and drops only cheaper hints, one at a time.

Every width and room comes from the helper its renderer calls (`overlayCardWidth`, `overlayRowIn`, `overlayTextRoom`, `overlayTitleRoom`, `overlayRowTextWidth`, `overlayHintLine`, `startMenuItemRowWidth`, `startMenuItemRooms`, `startMenuGroupRoom`, `themeCommunityRowTextRoom`, `raOverviewColumns`, `raRecentRowWidth`, `raRecentTitleRoom`, `raProgressRowWidth`, `raPresenceRoom`, `raSettingsRowWidth`, `setuiRailWidth`, `setuiRailTextRoom`), so a screen and the table cannot disagree. Each `t.Logf` line names the slot, so every number below is traceable to the row that produced it.

Measured at 24 px (the Start menu's badge at 16 px):

| slot | longest string | 1280×720 | 640×480 |
|---|---|---|---|
| Community hub row label | `Read from <data>/reference` | 323 px in 680, no beside | 520 |
| Community hub row value | `Install from <data>/plugin-catalog` | 387 px in 451, beside 217 (fits whole) | 291, ellipsized |
| Curation Hub label | `Scanning the ROM library…` | 307 px in 560, beside 228 (fits whole) | 272, ellipsized |
| Curation Hub value | `Centro de selección` | 228 px in 800 | 512 |
| Save Manager label | `Start a game once, then refresh.` | 365 px in 599, beside 169 (fits whole) | 331, ellipsized |
| Start menu badge | `Built-in` | 51 px beside a 293 px name room | 289, badge kept |
| Start menu name | `Gestion des sauvegardes` | 288 px, fits whole | 289, fits whole |
| a name one word longer | `Gestion des sauvegardes · Controls` | ellipsized to 282 px, badge kept | 289, badge kept |
| Start menu group name | `Community theme` | 106 px rail, ellipsized | same |
| Theme library row name | `Community theme` | 207 px in 728, no beside | 448 |
| Theme library byline | `by sundown · oled, retro, grid` | 334 px in 564 | 284, ellipsized |
| Achievements recent title | `Fetching completion progress…` | 360 px in 403, beside 123 | 96, ellipsized |
| Achievements relative time | `HC · 1y 2m` | 123 px in 606 (whole) | 299 |
| Achievements progress | `Mastered` | 107 px in 382 (whole) | 177 |
| Achievements presence | `Playing: The Legend of Zelda: Ocarina of Time` | 528 px in 1008 | 496 |
| Achievements account value | `Create or copy your Web API key at retroachievements.org/settings → Keys.` | 862 px in 638, beside 150 | 126 |
| Settings rail title | `Sichern & Wiederherstellen` | 309 px in 215 | 134 |
| Footers (5) | widest hints | 489/666/681/522/928 px in 712/832/832/812/1072 | 489/492/491/522/349 px in 552/544/552/544/560 |

The overview's two columns are 638 and 414 px on the 1120 card; the 640 GAME PROGRESS title keeps 35 px after its own label (ellipsized first), and the start menu keeps its badge whenever a row can hold a 48 px name beside it. The slots the superseded entries below fixed here (the theme library row name and byline, the achievements title and its relative time, the account value, the settings rail title, the Start menu's group name) are rows of this table now. It cannot be seen on a handheld: only the measurement was run, natively on the Windows build with the repo's vendored SDL2, because the project's Linux build distro could not start (and was removed) once the host disk filled. The full package suite fails on seven pre-existing tests (`TestApkStoreJavaProfileLaunchesRealChild`, `TestApkStoreNativeProfileLaunchesRealChild`, `TestJavaTierProfileNoticeGatesLibraryAndPanel`, `TestNativeFixtureStillLaunchesThroughStore`, `TestWebRealSiteLayering`, `TestInvisibleWidgetGetsANoteAndNoBox`, `TestOpacityGroupFadesBoxSurfaces`), which need an APK toolchain, a fixture or a site and fail here with or without this table; the table itself is green. `TestFocusRingsPaintOnEveryNavigableSurface` passes here (22 s).

## 2026-12-04 — Three label/value rows: the Save Manager and RetroAchievements (superseded above)

*(Superseded by the measured-text rollout above, which carries this change and its numbers.)* The **Save Manager**'s row placed its value by its *unclipped* width and clipped the label to a fixed allowance on the other side; the **RetroAchievements** panel clipped each set's title, its RECENT UNLOCKS title where the relative time is right-aligned, and its account row's value under the right-aligned "A Show code". All three now measure the right-aligned element first and clip the label to the room it leaves through the shared `overlayRowTextRoom` (`overlayRowTextWidth` is its 16 px-inset case), and the Save Manager's value is clipped to the row before it is measured. It also showed five of the thirty fetched sets and only the D-pad could move its focus — it now has its own cursor and scroll, the wheel and Page Up/Down/Home/End move it, LEFT/RIGHT pick the column, and both columns draw a scrollbar beside their range; a page up snaps the view to the page it lands on, the footer drops cheaper hints instead of cutting "B Close", a mastered set says "Mastered", and the page keys step by the rows that fitted. Every number above is produced by that table. Not checked on a handheld: only the measurement was run.

## 2026-12-04 — I18N-1 finished: the Community panel's six measurements (pending)

*(Historical: its pixel claims are superseded by the measured-text rollout above.)* I18N-1 (`community.go`) measured the Community panel's row hint and footer and the diagnostics QR panel's "Scan to download" label, no-link message, "Saved locally" line and footer with the raw font while `renderText` drew the translation — the sweep's last six sites, restated in the guard instead of claimed done. They measure through `measureUIText` now, and the guard's community exception is gone (nothing exempt). The row's value is also clipped to the room the right-aligned hint leaves (`communityRowValueWidth`): a long value used to draw under the hint and past the card instead of ending in "…". The hint and the two footers were measured after `hintLine` had translated their labels, so those four keep their pixels; the QR label, its message and the "Saved locally" line are laid out at their translated width. `player/community.go`; `TestNoUnmarkedRawTextMeasurement`, the new `TestCommunityRowValueLeavesRoomForTheHint`. Not checked on a handheld: no screen was available.

## 2026-11-30 — Translated-width measurement sweep (pending)

The measurement sweep has converted 321 of the 398 direct `font.SizeUTF8`
calls (289 through `font`, 109 through other receivers such as `medFont` and
`small`) to `measureUIText` (the translated, cached `measureText` path). Of the 77 raw calls that remain, 71
are content that must draw as written — web pages, the PDF viewer, the editor,
chat, file names, lyrics, terminal and text-browser content, the measurement
helper itself — 48 marked `i18n-raw-content` and 23 in the web renderer's
`webpage*.go` files. The other six are UI in the shared `community.go` (row
hint, footer, QR label, message, "Saved locally" line and footer): they are
drawn translated but still measured at English width, and I18N-1 is restated
for exactly those six rather than claiming the sweep complete. `TestTranslatedLabelMeasuresAndWrapsAtTranslatedWidth`
opens the bundled serif, sets German, and checks that `Settings` measures as
`Einstellungen` and that a box fitting the English word ellipsizes the German
one, while the raw content wrapper leaves it alone;
`TestNoUnmarkedRawTextMeasurement` scans the package's non-test sources and
fails on any `.SizeUTF8` call that is neither translated nor marked.
What no test here can show is the screen: the widest German, Spanish, French,
Russian and Ukrainian labels in centred, right-aligned and wrapped positions
on the Smart Pro's 1280×720 canvas and the Brick's smaller one, whether any
converted button, pill, tab or footer hint is now too wide for its card, and
whether a translated label that was previously clipped now reads in full. No
handheld was available, so none of this was seen.

## 2026-11-30 — Plural forms in the AutoEq match and headphone counts (pending)

The catalogue's plural values (the completed half of the old I18N-1) are
covered by the suite (`TestCataloguePluralForms`,
`TestCataloguePluralFormFallbackAndDrop`, `TestCataloguePluralGroupedCounts`,
`TestShippedCataloguePluralForms`, `TestPluralCatalogueValues`): French picks
one/many/other and Russian one/few/many, a missing category falls back to
`other`, a form with different placeholders is dropped, grouped counts still
choose a form, and the shipped AutoEq match and headphone entries resolve
through the same translation function `renderText` calls. What no test here can
show is the panel: 1, 2 and 5 search matches and headphones in each language,
whether a longer translated form still reads and fits (the status and the
row's subtitle are measured after translation now, but the panel's footer hint
is measured through the same translated path now — the I18N-1 sweep below),
and whether the Ukrainian, Russian, French,
Spanish, German, Italian and Brazilian Portuguese wording sounds natural. No
handheld was available, so none of this was seen.

## 2026-11-30 — Startup lock over sleep, Live Builder and the settings restore (pending)

SEC-30's data side is covered by the suite
(`TestLiveBuilderRefusesWhileTheStartupLockIsUp`,
`TestSleepGameWaitsForStartupUnlock`, `TestSleepGameWaitsForArmedWakeLock`,
`TestFrameDrainResumesParkedGame`, `TestBootLockPowerHit`,
`TestConfigHistoryRestoreSurvivesExitSaves`,
`TestSnapshotMustBeSettingsAndAWriteFailureStopsTheRestore`): the builder's 423
with the CORS preflight still answered, the wake parking a stopped game behind
the lock and the first free frame resuming it once, the power row's hit boxes,
the lock keys carried through a config-history restore, and a snapshot that is
not a settings document — or cannot be written — refused without changing
anything. What no test here can show is the device: a real sleep with
"Lock when" = after sleep and = wake over a paused game (it must not draw or
run behind the code screen, and must resume on the first real unlock), the
Live Builder's refusal seen from a browser on another machine, a plugin's
`onStartup` held until the unlock (and still run when the unlock comes before
the plugin scan), and the one-time PBKDF2 calibration on the A523 (the log
should record the measured time and iteration count). No handheld was
available, so none of this was seen.

## 2026-11-29 — Storage by kind, clean-up and the card's dirty flag (pending)

SYS-8's data side is covered by the suite (`TestStorageKindTotalsCountsEachRootOnce`,
`TestStorageDirUsageStopsAtTheLimit`,
`TestStorageCleanRunEmptiesOnlyItsOwnFolders`, `TestStorageCleanPathSafe`,
`TestStorageFullWarningAtNinetyPercent`, `TestFATDirtyFlag`): the eight rows and
their order, a repeated root counted once, the per-kind file bound, what a clean
removes and what it refuses (a `Roms` folder stays), the keep-one version rule,
the 90 % warning, the FAT[1] status bits and the longest-mount lookup. What
needs a card is the rest: the **By kind** view's layout at 1280×720 and on the
Brick's smaller canvas (eight rows and the footer), whether the real folders
add up to what the drive reports, a clean on the actual caches/trash/versions
with the toast, and the boot dirty check on a FAT32 card (the app must be able
to read `/dev/mmcblk0p1`; without permission the screen correctly says nothing).
The Windows build never reads a FAT device, so the check is Linux-only there by
design. No card or handheld was available for any of this.

## 2026-11-29 — RetroAchievements list on a game's page (pending)

LIB-12's data side is covered by the suite (`TestRAParseGameInfo*`,
`TestRAGameCache*`): both answer shapes the API has used, display order,
per-achievement earned and hardcore dates, the progress line, the cache bound
and the validation of a hand-edited cache. The key half of the task was
already tested (`TestRetroAchievementsKeyIsSealedAtRest`: the Web API key is
written sealed as `ENC:device-`). What no test here can show is the live list:
this machine has no RetroAchievements account, so the API call itself, the
card's layout at 1280×720 and on the Brick's smaller canvas, scrolling a full
50-achievement set with the d-pad and a click, and the More row's second line
were not seen. A signed-in device should show **Achievements** in the page's
More sheet, open the card, and refresh it after 24 hours; with Wi-Fi off the
last cached list should still open with the warning line in its footer.

## 2026-11-29 — YouTube client table from a release (pending)

MED-24's data side is covered by the suite (`TestParseYTClientTable*`,
`TestYTClientTableFetchChecksTheSignedHash`, `TestYTClientTableInstalledTableIsUsedAheadOfBuiltIn`):
the file's order, every field the player call sends, the signed hash, and the
installed table winning over the built-in one. What no test can show is the
live path, because no release publishes `youtube-clients.json` yet: the owner
has to attach the file to a release and list it with `-asset` when signing
`release.json`. Then a device's log should show one `YouTube client table from
release …` line on the first play of the day, a table changed in the release
should be tried before the built-in one on the next start, and a tampered or
unsigned file should leave only a `YouTube client table ignored:` debug line
with playback unchanged. None of that was seen.

## 2026-11-29 — Quick Settings' Controllers row (pending)

INP-11's data side is covered by the suite (`TestPad*`: the seat order, the
kernel's reading winning over SDL's band, an unnamed pad getting no figure, and
the line the row shows), and the panel compiles in both builds. What needs a
real pad is the rest: whether the row appears and fits the panel at 1280×720
and on the Brick's smaller canvas, whether a DualSense's BlueZ percentage is the
figure the row shows, whether SDL reports a power level for an Xbox pad on a PC
(the path Windows uses), and whether a pad with a light takes its player's
colour (most have none; a DualSense has). No pad was connected for this.

## 2026-11-29 — Game page: playtime graph and the Play / Resume / Options row (pending)

LIB-15's data side is covered by the suite (`gmetaPlayDays`: the fourteen-day
window, the console-and-title match, a day with no session and the total), and
the page compiles in both release builds. What still needs eyes on a real
canvas is the drawing: the fourteen-bar graph under the description at
1280×720 and on the Brick's smaller canvas, the ten-button row (whether the
last entries still fit before the row drops them, and the smaller font's
fallback), and Resume with and without save states. No display check has been
done.

## 2026-11-27 — Windows desktop, DPI and window state (pending)

DESK-2 and DESK-3 are implemented and `build.bat` builds JukaHub.exe with the
manifest in `rsrc_windows_amd64.syso` (the `permonitorv2` string is present in
the compiled resource). Unit tests cover geometry parsing and clamping. The
following still need a real PC to *see*, so they are recorded here rather
than asserted: text crispness at 150 % and 200 % scaling, save/restore after a
restart, a window dragged between mixed-DPI monitors, monitor unplug/reorder,
and maximized/borderless precedence. No display check has been done yet.

## 2026-11-19 — Smart Pro stock firmware, JukaHub OS boot

The active OS package at `/mnt/SDCARD/Apps/JukaHub-Trimui` was checked over
SSH and with a user button test. Before the boot change, the firmware launched
at 5.85 seconds, reached the card's boot hook at 7.84 seconds, started JukaHub
at 8.89 seconds, and showed Home at 14.51 seconds. Two boots after the change
reached JukaHub at 8.91 and 9.32 seconds, then Home at 13.89 and 14.49 seconds.
JukaHub's part of boot was 5.62 seconds before and 4.98–5.17 seconds after;
the total power-to-Home time still varied with firmware startup. These few
boots suggest a modest improvement, not a stable benchmark. The stock firmware
still determines the roughly 8-second delay before anything on the card can run.

During the new OS session, the launcher raised only the SD card's read-ahead
from 128 to 1024 KB; internal eMMC stayed at 128 KB. Stopping the verified
`/usr/trimui/osd/trimui_osdd` service made the unwanted TrimUI quick menu
disappear on A and D-pad presses. The user confirmed this both in the live
service test and after a reboot with the final launcher. On a clean JukaHub
exit, the launcher restored SD read-ahead to 128 KB and the OSD service, and
the firmware returned to one MainUI. The installed launcher was backed up at
`/mnt/SDCARD/Apps/JukaHub-Trimui/.launch.sh.pre-bootfix-20261119`.

Later that day the stock 396×66, 32-bit `bootlogo.bmp` was copied to
`Apps/JukaHub-Trimui/data/bootlogo/before-fc453f0ee982.bmp` on the SD card
and to a local build folder. Its SHA-256 was
`fc453f0ee982c51490f863a7b85133df0e69b842497568bb81d5d565549c64c8`.
Only the pixels were changed; the 104600-byte length and BMP header were kept.
The JukaHub replacement's SHA-256 is
`f9e7f065c2ccd46ed9cd1e61de07008455b5aaef914c5534653c9b007fb7c130`.
It read back identically after a fresh read-only mount, and the user confirmed
the JukaHub picture and Home appeared on restart. The SD card's
`data/bootlogo/state.json` records the restore path. The app's Settings
install and restore actions themselves were not exercised in this run.

The stock kernel has no `/proc/self/pagemap`, so the installed app could not
record a boot read-ahead list. A one-time ARM helper used `mincore` after a
fresh first frame to make a valid 32 MiB list for the installed binary; the
temporary recording hook was then removed. Two boots without the list reached
Home at 12.607 and 12.890 seconds after kernel start; two with it reached
Home at 12.468 and 12.585 seconds. JukaHub's own start-to-Home share fell
from 3.90/3.71 to 3.46/3.58 seconds. The list remains on the SD card because
these tests showed no regression and a possible gain of roughly 0.2–0.3
seconds. More boots would be needed to separate that small gain from normal
variation. Source now has a `mincore` fallback for future builds, but the
installed binary was not replaced in this run.

The stock-card fast-boot pass then measured where the remaining delay came
from. The kernel saw the SD partition at about 3.4 seconds, but the stock
startup did not mount it until about 7.2 seconds. A reversible init hook at
`S41` mounted it at 5.2–5.7 seconds, before the stock launcher. The stock
`runtrimui` init script's second splash draw was skipped; U-Boot had already
shown the JukaHub picture. The installed `TRIMUI_EX` startup script was
wrapped so its completed update checks, SSH and SFTP setup run after
JukaHub's first frame. Pending updates, a previous failed JukaHub start, OS
mode off, or a request to show the stock menu run the original script
synchronously. The original startup files were saved before replacement.
No bootloader code, kernel or partition table was changed in this pass.

Before these hooks, one boot reached Home at 14.51 seconds after kernel start.
Two with early SD mount, splash skip and deferred `TRIMUI_EX` reached Home at
9.311 and 10.082 seconds. A short `performance` governor window around
JukaHub's process then reached Home at 10.422, 9.522, 9.693 and 9.498 seconds. Each
window ended at first frame, and the governor was `ondemand` afterwards.
The last boot had JukaHub running, no `trimui_osdd`, a mounted SD card and
the installed hook status. The boot-speed installer was also exercised with
restore, status, re-install and status on the live card; all returned
success. A simulated failed start then booted into one stock MainUI with its
OSD service, no JukaHub process, working SSH, and a cleared recovery marker.
The following reboot returned directly to JukaHub Home at 9.498 seconds.
These are kernel-to-Home times. The user could not time the full
power-button-to-Home path, which also includes U-Boot, so the under-10-second
end-to-end goal is not yet verified. Under five seconds is not supported by
these stock-kernel timings.

For a separate SD boot image, the Smart Pro's boot area and system were read
from internal storage and saved on the card, then copied to a private build
folder. Its U-Boot environment says `mmc_root=/dev/mmcblk0p7`, while the
running kernel used `root=/dev/mmcblk0p5`; U-Boot rewrites the root at boot.
The original image builder therefore refused a direct-root image. An SD
initramfs loader now finds the card's `rootfs` itself before running
`jukaboot`. An 8 GB experimental image was built with this path and a FAT32
data partition. Its GPT, boot image, initramfs contents, JukaHub boot logo,
root filesystem and compressed-file integrity were checked after packing.
The image has **not** been booted on hardware because no spare card was
available; its boot time and input, audio and Wi-Fi behavior remain unknown.

## 2026-11-17 — stock TrimUI Smart Pro, firmware 1.1.0

This session inspected one Smart Pro over local SSH. Port 22 answered as
Dropbear SSH; port 21 answered as FTP. The active app is
`/mnt/SDCARD/Apps/JukaHub-Trimui` (the boot hook points there), not the older
`Apps/JukaHub` path. The installed binary predates the source changes in this
session. Brief smoke runs of that binary exited normally and returned to one
MainUI. No new JukaHub build was installed. Screen, sound,
button, sleep, controller and external-service outcomes still require a
hands-on pass.

| Area | Device evidence | Result |
|---|---|---|
| Model and CPU | Device tree `sun50iw10`, `allwinner,a133`; four Cortex-A53 cores; kernel 4.9.191; one cpufreq policy, `ondemand`; `cpuinfo_max_freq=2000000` kHz | Confirms the Smart Pro A133P family. The Smart Pro hardware table now records this firmware's 2 GHz ceiling; live CPU status already reads cpufreq |
| Display and GPU | 1280×720 framebuffer; `/dev/fb0` and `/dev/disp`; `/dev/dri/renderD128` and `DRIVER=pvrsrvkm`; no `/dev/pvr_sync` or sysfs backlight | GPU status had a false missing-node result; probe now accepts the PowerVR DRM render node |
| Backlight | An ARM64 probe called `DISP_LCD_GET_BRIGHTNESS` on `/dev/disp`. The user moved the stock Settings slider; firmware `system.json` steps 5, 6, 7 and 10 gave raw 112, 133, 155 and 220. A reversible `DISP_LCD_SET_BRIGHTNESS` probe changed raw 112 to 113, read 113 back and restored 112 | The display driver read and write ioctls and firmware setting are confirmed on this Smart Pro. JukaHub's unlearned-step fallback now uses the stock maximum of 220 instead of the driver ceiling of 255. A new ARM build is needed to test JukaHub's UI path, wake restoration and firmware sync. The stock Smart Pro has no brightness shortcut; use stock Settings for that comparison |
| Boot logo | `/dev/by-name/bootloader` resolves to internal `/dev/mmcblk0p1`, a 24 MiB FAT partition. Mounted read-only, it contains `bootlogo.bmp` (104600 bytes, 396×66, 32-bit uncompressed). A copy decoded as the stock TrimUI wordmark | The installer previously refused the short banner as implausible. It now accepts exactly this format and composes a horizontal JukaHub mark. Installation, restore and power-on appearance still need a new ARM build and hands-on check; the partition was not written during this inspection |
| Firmware display owner | `/usr/trimui/osd/trimui_osdd` keeps `/dev/fb0` open beside stock MainUI; older JukaHub logs warn about it on every launch and exit | The expected OSD service is now excluded from display-conflict warnings by exact executable path |
| Power | `axp2202-battery` and `axp2202-usb` present; `/sys/power/state` offers `freeze mem`; RTC wakealarm exists and was empty; battery was discharging | Capability confirmed. The installed app's earlier log has one `suspend (mem): device or resource busy`; repeat and trace during a hands-on sleep test |
| Charge limit | The AXP2202 power supplies expose read-only `constant_charge_current`, `input_current_limit` and `charge_full`, but no charge-end threshold or charge-stop control | The proposed 80% charge limit cannot be implemented on this stock image. PWR-5 is closed and the limitation is recorded in `docs/DEVICE_TUNING.md` |
| Battery gauge | AXP2202 reports `serial_number=xpower,axp2202`, `capacity=71`, `charge_counter=3550`, `charge_full=5000`, `energy_full_design=5000`, `time_to_empty_now=15000`, and `temp=365` (36.5 °C). Its capacity counters are plain mAh, unlike standard power-supply micro units; the time figure is plausible as seconds, not minutes | Diagnostics and the Drivers page now show a 5000 mAh nominal pack rather than a false 5 mAh full capacity. Wear stays unknown because this gauge does not expose measured full capacity. The time-left reader converts the AXP2202 charge counters to micro units and ignores its mislabeled energy value |
| Audio | ALSA `audiocodec`; `amixer -c audiocodec scontrols` works; simple mixer controls `digital volume` (0–63) and `DAC volume`; `audio` group exists; kernel has `CONFIG_SND_USB_AUDIO=y`. With headphones connected, stock volume step 1 gave raw digital attenuation 45 and step 4 gave 38, matching the stock keymon formula; DAC stayed at 160. A reversible mixer write moved raw 38 to 39 and restored 38; firmware `vol` stayed at step 4 | The volume backend now selects the built-in codec by ALSA ID even if a USB DAC takes card 0, and uses this stock Smart Pro curve. The selector and curve have focused tests. No JukaHub volume write, listening pass or USB DAC playback was attempted. An earlier log has an ALSA busy/underrun error |
| Wired headphone jack | The stock Smart Pro has no `/sys/class/switch` or extcon jack state. `/proc/bus/input/devices` advertises `audiocodec sunxi Audio Jack` on `event2` with `B: SW=14` (headphone and microphone switch capabilities). A read-only `EVIOCGSW` probe returned `00` while unplugged and `04` after headphones were inserted. With headphones inserted, ALSA reported `Headphone` playback on and `LINEOUT` off | Audio-output detection now discovers an event node with a headphone/line-out switch and reads its current state by ioctl. A build of that detector run on the device reported `false` then `true`; it did not change the mixer level. Showing “Headphones” in the full JukaHub UI still needs a new ARM app build |
| Input and network | `TRIMUI Player1` on `js0`/`event3`; `/dev/uinput`; Wi-Fi on `wlan0` with `wpa_supplicant`; `/dev/ttyS1` present; Bluetooth switched off in firmware settings | Nodes confirmed. Button mapping, Bluetooth attach/audio and wake reconnection remain untested; earlier log records an unresponsive supplicant after a wake |
| Hotspot | `iw list` reports AP mode; firmware has `softap_up`, `softap_down`, `hostapd`, `udhcpd` and `dnsmasq`, plus `/etc/wifi/hostapd.conf`; the binary's usage text confirms `softap_up "ssid" "psk/open" "broadcast/hidden"` | NET-5 prerequisites and the launch arguments match this image. A phone joining JukaHub's hotspot and Wi-Fi restoration still need a live test |
| USB device mode | Configfs gadget and UDC `5100000.udc-controller` present; firmware gadget `g1` is bound with `ffs.adb`; `/dev/net/tun` exists; kernel has FunctionFS and configfs mass storage, but `CONFIG_USB_CONFIGFS_ECM`, `ECM_SUBSET` and `RNDIS` are disabled | The native MTP design has a usable FunctionFS base; PC transfer is untested. USB networking cannot use ECM/RNDIS on this stock kernel |
| Clock | `sunxi-rtc`, `/dev/rtc0` and a CA bundle present; RTC and system UTC agreed during this session | FIX-2/NET-3/NET-12 prerequisites confirmed. Cold boot retention and network correction remain untested |
| Thermal and lights | CPU, GPU, DDR and AXP2202 battery thermal zones read approximately 41, 43, 43 and 34 °C at inspection; RGB `sunxi_led*` and writable `/sys/class/led_anim/effect_enable` nodes exist | Driver nodes confirmed; no thermal, LED animation or sustained-load pass was run |
| Motor and sticks | `/sys/class/motor/voltage`, GPIO 227, `/dev/ttyS3`, `/dev/ttyS4` and `trimui_inputd` are present; the Wi-Fi interface's driver symlink resolves to `xradio_wlan` | The configured motor, stick and Wi-Fi driver paths match this firmware. Rumble strength, stick motion and reconnection still need hands-on checks |
| Kernel driver candidates | `/proc/config.gz` exists. `CONFIG_INPUT_UINPUT`, `CONFIG_JOYSTICK_XPAD`, `CONFIG_HID_MICROSOFT`, `CONFIG_HID_SONY`, `CONFIG_BT_HIDP`, and `CONFIG_SND_USB_AUDIO` are built in; `CONFIG_MODVERSIONS` and module signing are off. The optional A133 driver layer's USB autosuspend, Bluetooth ERTM and two SD-card scheduler nodes exist with stock values `2`, `N` and `[cfq]`; `usbhid` has no `jspoll` parameter | No extra module is needed for these pad and audio capabilities. The optional JukaHub OS driver layer can apply its present nodes and skips `jspoll` on this firmware; it was not activated in this session. Other proposed modules still need exact kernel source and a matching-device test before installation |
| PortMaster | `Apps/PortMaster/launch.sh`; version in `Apps/PortMaster/PortMaster/version`; installed launcher in `Data/ports`; `Roms/PORTS` empty; `Emus/PORTS/config.json` selects `launch_balanced.sh` | Port discovery already includes `Data/ports`. Firmware launcher lookup now reads the configured script when a port is under `Roms/…` |
| Port metadata | Installed `greenovercast/port.json` stores MD5 at `status.md5` (the parser already handles it); it declares `aarch64` and `min_glibc: 2.38`, while JukaHub's prior core-update logs show firmware GLIBC up to 2.33 | Installed-port compatibility now reports a newer GLIBC requirement and blocks normal launch unless the user enables the existing compatibility override |
| Command Deck | BusyBox `top -b -n 1`, `find -iname`, `ip addr` work; `uptime -p` does not, but the template's `|| uptime` fallback works. `logread` has no circular buffer even though `/var/log/messages` is current | The System log command now reads the file first and falls back to `logread` on other images. Picker, macro and pad operation remain untested |
| Stock launcher | One live `MainUI` before and after the smoke run; the installed JukaHub process exited with code 0 after SIGTERM, and MainUI returned after 1 s | The existing launch/exit path works in this short run. The old binary still reported the expected OSD service as a display holder; the source fix needs a new build |
| Image codecs | Stock `/usr/trimui/lib/libSDL2_image-2.0.so.0.2.3` reports that WebP is unsupported; no system `libwebp` is installed. Firmware FFmpeg does decode WebP | The reader gates local WebP by an actual decode probe, and browser image requests list only formats the reader can draw. WebP now decodes in process through `golang.org/x/image/webp` (`player/webpbuiltin.go`), for local files and page pictures, so no libwebp or ffmpeg is needed; AVIF has no decoder in that build and the reader does not choose it. |
| Time-lapse codecs | Stock `/usr/bin/ffmpeg` 6.1 has MJPEG and MPEG-4 encoders, but no PNG or libx264 encoder. A framebuffer grab to JPEG and a short MPEG-4 MP4 both succeeded over SSH | The recorder now uses JPEG frames and MPEG-4 MP4 in source. A new ARM build and a film of a running game are still needed |
| HTTPS tools and fonts | The firmware CA bundle at `/etc/ssl/certs/ca-certificates.crt` verifies GitHub, raw GitHub and jsDelivr, but stock `curl` rejects these hosts without `SSL_CERT_FILE` because its built-in CA path differs. A small Go program on the device found 129 trusted roots and fetched both font hosts successfully. All 20 catalogue source URLs returned 200 from the development PC; a verified Atkinson font download on the device returned a real TTF | The active launcher now exports the firmware CA path, and a short JukaHub run confirmed the environment and returned to one MainUI. The source launcher carries the fix for future packages. Lato's catalogue size estimate was corrected in source from 150 KB to about 1.3 MB |

The smoke run also logged `setterm: not found` and an ALSA underrun. The
`setterm` calls come from the stock SDL2 fbdev library, which has no matching
firmware command. A small launcher-path shim was installed in the active app
folder and its two supported calls were verified over SSH with no terminal
output. A second short app launch then exited cleanly, returned to exactly one
MainUI, and added no `setterm` errors to `errors.txt`. It still logged the
expected OSD display holder because the installed binary predates that source
fix. Older logs contain many ALSA underruns, but recent brief launches have
only a few, so audio still needs a listening test before changing its
buffering. Five old
voice-settings checksum failures are already addressed by the current source's
shape validation; that change has not reached the device binary. The
installed app's core-update log shows many nightly cores rejected for
GLIBC/GLIBCXX requirements above this firmware. The compatibility guard kept
the installed cores; a compatible update source remains to be established.

The live HTTPS launcher change kept the previous script at
`/mnt/SDCARD/Apps/JukaHub-Trimui/.launch.sh.pre-ca-20261117` for rollback.

A later 13-second launch captured JukaHub's Collections screen from the
framebuffer. It drew normally, added no ALSA underrun during that interval,
exited with code 0 after SIGTERM, and returned to one MainUI. The firmware's
`trimui_osdd` owned the ALSA hardware playback node during the capture; the
framebuffer capture itself briefly appeared in the old binary's display-holder
log because FFmpeg opened `/dev/fb0`. Its fdinfo flags were `02404000`
(read-only); the source display guard now ignores read-only framebuffer handles.
The source fix for expected OSD holders has not reached the installed binary.
Longer playback and listening tests are
still needed before changing ALSA buffering.

### Backlog coverage

There are 101 open headings tagged `[HW]` in `player/MODERNIZATION.md`. This SSH
session contributes evidence to **HW-1, HW-2, HW-3, HW-4, HW-5, HW-7, FIX-2,
SYS-1, SYS-2, SYS-16, SYS-17, SND-5, SND-6, INP-6, NET-3, NET-5, NET-6, NET-12, GAME-18, LIB-26,
MED-37** and **GPU-1**.
That is partial evidence for each, not completion. The other tagged checks
require the current build on screen, physical input or accessories, a second
model, a console, or account/server access. None are marked done by this log.

For a complete inventory, the tagged headings are:

| Area | IDs |
|---|---|
| Device passes | HW-1, HW-2, HW-3, HW-4, HW-5, HW-6, HW-7, HW-11, HW-12 |
| Mail and fixes | MAIL-1, FIX-2 |
| Performance and graphics | PERF-1, PERF-4, PERF-8, PERF-9, PERF-10, PERF-15, PERF-17, GPU-1, GPU-4, GPU-5 |
| Design | UX-5, UX-7, UX-10, UX-16 |
| Games and Remote Play | GAME-9, GAME-11, GAME-16, GAME-17, GAME-18, GAME-20, PORT-HW-2, PORT-HW-3, STEAM-HW-1, PSR-1, PSR-2, PSR-7, PSR-10, PSR-13, XBX-1 |
| Android and media | AND-1, AND-3, AND-5, AND-6, AND-17, AND-20, MED-20, MED-22, MED-25, MED-30, MED-33 |
| System and sound | SYS-1, SYS-2, SYS-3, SYS-14, SYS-15, SYS-16, SYS-17, SYS-18, SYS-22, SYS-24, SND-5, SND-6, SND-7, SND-13, SND-16 |
| Security and documentation | SEC-21 |
| Input, shell and power | INP-5, INP-6, INP-15, INP-17, INP-20, SHELL-1, SHELL-2, SHELL-11, PWR-3, PWR-10 |
| Reliability, languages and network | REL-7, REL-10, REL-12, I18N-3, NET-2, NET-3, NET-5, NET-6, NET-8, NET-12, NET-17, NET-22 |
| Library and apps | LIB-14, LIB-17, LIB-18, LIB-24, LIB-26, APP-9, APP-16, APP-17, APP-18, APP-20, APP-21, OPENWITH-HW-1, APPC-HW-1, TERM-HW-1 |
| Cloud gaming | CLOUD-1 |

### Next hands-on run

Install a compiled ARM build containing these fixes, then open **Settings → About
→ Drivers & hardware** and retain its log. Confirm the Display row is OK and
that quitting JukaHub returns to exactly one MainUI without an OSD warning or
`setterm` error. Record one time-lapse of an actual game and check its frames.
In PortMaster, check the installed GreenOvercast compatibility message, then
try a port whose GLIBC requirement the firmware meets. Test volume through
speakers and headphones, sleep/wake with the power key, Bluetooth, an actual
USB DAC, and a game launch/exit while watching the screen. The remaining
model-specific HW-7 checks need a Brick, Smart Pro S and Brick Pro.

The quickest way through the Smart Pro items above is now **Settings → About →
Device check** (DEVCHECK-HW-1): run all nine checks, save the report and paste
it from the SD card's `JukaHub reports` folder here as a new dated section. The
update self-repair has its own run (UPDFIX-HW-1), and what JukaHub records per
game while playing is checked by VERIFY-HW-1 and SAVELOG-HW-1. See
[Pick up and play](PICK_UP_AND_PLAY.md).

### Regression checks without separate task IDs

- **PS2: ARMSX2's Vulkan loader; Vulkan pictures under JukaHub's frame; hakuX after the hand-off** (CHANGELOG
  Fixed, 2026-12-10). Written without a handheld or a Go toolchain: `player\build.bat nolaunch` and
  `go test -count=1 -run "Ps2Vulkan|HakuxHandoff" .` in `player/` first. Firmware facts to write down once, on a
  Smart Pro and a Brick: `ls -l /usr/lib/libvulkan* /usr/lib/libVK_IMG*`, and whether JukaHub's log at start has
  `PS2: ARMSX2 uses the firmware's Vulkan loader as it is: …` (then the loader is not fetched, and the reason is
  the line's end). **PS2**, ARMSX2 set up, Wi-Fi on: start a game. (1) The install card reads "Getting a newer
  Vulkan loader", then the game starts by itself (or the loader was already fetched ahead: the log's
  `PS2: Vulkan loader for ARMSX2 staged in …`). `data/ps2-vulkan-probe/` holds `libvulkan.so.1`, `libvulkan.so`,
  `img_icd.json` — its `library_path` must be a file that exists — and `.jukahub-vulkan.json`. (2) At each start the
  log has `PS2: app-local Vulkan loader, IMG ICD, and RetroArch launch settings prepared: … (Ubuntu's libvulkan1 …)`,
  and `data/gamediag/retroarch.log` asks for a Vulkan context and has no `Null host device`. (3) The picture is on
  the panel within about ten seconds, and the log says which way the panel works: `PS2: … the framebuffer (…) is
  transparent now, so a picture drawn under it shows. Display layers: …` or `PS2: … draws into the framebuffer
  itself`. Open and close Select + L2: the game's picture is back within two seconds. (4) Quit: JukaHub's screen is
  whole. (5) A card that had **PS2 renderer** on Software: it is Automatic again after the first start with the
  loader. Still black: submit the card — "What the launcher printed" now carries the loader's own errors, and
  "RetroArch's lines about the graphics context" the request and its answer. Offline with no loader: the start
  says "ARMSX2 needs a newer Vulkan loader first" and does not run. **Xbox**, hand-off on: a hakuX game shows
  its picture; back in JukaHub the log has `xbox: back from …` with `framebuffer cleared for the game` among the
  steps and `xbox: the screen while … ran: 8 s in, held by …; layers: …`. Hand-off off (Settings → Controls):
  the picture appears a few seconds after the start, with the log's `xbox: … transparent now` line. What the
  2026-12-11 pass after "sound, no picture, again" changed, on a Smart Pro with the hand-off on: (1) the clear
  now runs on any handheld whose `/dev/fb0` is a character device, whatever the chip detection says, so a
  card logging `framebuffer cleared for the game` at a game's start is the pass and no such line names the old
  gate; (2) the hand-off keeps that framebuffer clear for the whole game. One rule: a look reads the whole
  page (8 MB) every 5 s, and if any of it is not zero — a launcher's splash, an OSD the firmware started again,
  a frame left by anything else — it is cleared and the log says `framebuffer cleared again: a picture over the
  game was cleared`. A page of zeros is left alone. The one picture never wiped is a game's own: a process
  under the launcher that is not a shell and holds `/dev/fb0` open is the game drawing there, so the watch
  stops and the log says `the framebuffer itself is being drawn into`. hakuX presents through Vulkan, so a card
  whose log says that during Xbox games names a process to look at. Turn the volume up and down with the OSD
  mid-game and the picture must come back once the OSD's frame goes, at most 5 s later. If hakuX is still hidden while its
  sound runs, and the steps hold neither line, the panel stays zero for the whole game (nothing drew over it),
  so the layer order is the cause: send that log and the `display=` line from the same status file
  (`/tmp/jukahub-xbox-handoff.status`), which names who held the screen at 8 s and the display engine's own
  layer list.
- **JukaLinux on a handheld: the pad alone, sizes from the panel, typing, sessions, still frames** (CHANGELOG
  Added, Changed and Fixed, 2026-12-11). Written without a Go toolchain and without a device: the tests
  ran in an interpreter, which is not the compiler, not SDL and not a handheld. First `player\build.bat nolaunch` and
  `go test -count=1 -run JukaLinux .` in `player/`; a compile error or a failing test is the first thing to look for.
  `JLX_SHOTS=<folder> go test -count=1 -run TestJukaLinuxEveryScreenFitsEveryPanel .` writes every screen as a PNG.
  Ten minutes, a Brick first (no sticks), then a Smart Pro.
  **Brick.** (1) Start → Tools → JukaLinux, sign in or set up with the pad only. Hold a D-pad direction on the
  keyboard: the highlight repeats and wraps round every edge. **X** deletes and repeats when held; **Y** is a space;
  **L1** shifts; **R1** turns to symbols; **Start** goes on. On the email field `@jukalang.com` is one key. No
  pointer arrow is on screen at any point. (2) Desktop: the legend names **A**, **X** and **Menu** and no stick. The
  tray has the Wi-Fi meter, the battery and the clock, none over another. (3) **A** on Terminal: the window fills the
  panel. **A** on the line: the keyboard docks and the line stays in view above it. Type `ls /mnt/SD`, press the
  keyboard's **Tab**: the path completes. **Start** runs it. Run `ping -c 30 127.0.0.1`: lines arrive steadily, the
  keyboard's last top-row key is **Stop**. **B**, then **Up**: the output has the focus, the title bar says what the
  D-pad does, Up/Down scroll, **L2**/**R2** page, **B** returns to the line. **History** lists the commands and
  picking one runs nothing. (4) **Menu** → Files. **X** → **Move**: the D-pad carries the window, **A** keeps it.
  **X** → **Resize**: the D-pad sizes it, **B** puts it back. (5) **R1**: the switcher's cards can be read at arm's
  length; **R1**/**L1** move, **A** opens, **X** closes the highlighted window. (6) Text Editor: type a line and do
  not save. When the status line says `changed, draft kept`, tap the power button, wake the device: nothing scrolls,
  drags or types by itself. Quit JukaHub and start it again: after sign-in the windows are back, the terminal says
  `Restored after a restart. Nothing was run again.` and has run nothing, and the editor has the unsaved line, still
  unsaved. (7) Leave the desktop alone for 70 seconds, then Settings → **About**: write down the line (`Left alone:
  N frames shown in 60 s, M of them drawn; JukaHub x % of one core`). M should be 1 or 2. Do it once more with a
  terminal running `ping` in view: the frames come back, as they should.
  **Smart Pro.** (8) Push the left stick: the pointer appears and moves; **L2** clicks; with a window on **Restore
  size**, holding **L2** on its title bar drags it; the right stick scrolls. A D-pad press takes the pointer away, and
  so do ten seconds without touching it. The legend names the left stick and **L2**. (9) JukaHub Settings →
  Accessibility → Text size 145 %, back into JukaLinux: the keyboard, Start, the switcher, Settings and the sign-in
  screen have nothing cut off or overlapping; set it back. (10) Open Browser from the shelf: JukaHub is live in its
  window, **Menu** opens JukaLinux's Start. Battery under JukaHub's low level (or wait for it): one notice, once, and
  `data/jukalinux/sessions/` has the user's file with the current time.
  Watch for: a key's label larger than its key; text cut at 145 %; an arrow on a Brick's screen; a held D-pad that
  stops repeating when nothing else on screen moves; stutter while a terminal prints fast; a menu drawn over the
  shelf; a remapped button (Accessibility) that does its old job on the desktop; the desktop not coming back after
  the screensaver. What only a device can say: the sizes in millimetres, the frame and CPU figures of step 7, the
  Wi-Fi meter, the battery levels, and what a sleep does to held buttons.
- **JukaLinux: windows, the new apps, JukaHub in a window** (CHANGELOG Added and Changed, 2026-12-10).
  First: `player\build.bat nolaunch` and `go test -count=1 -run JukaLinux .` in `player/` — this pass was written
  without a Go toolchain, so a compile error or a failing test is the first thing to look for. Then on a Smart Pro, a
  Brick and Windows: open Start → Tools → JukaLinux and finish setup with an `@JukaLang.com` address. Settings → Add
  another user: a second `@JukaLang.com` address is taken, and any other domain is refused with "Use an email ending
  in @JukaLang.com." Open Files, Terminal and Calculator: three windows, the last
  one in front, marks under their shelf icons. Hold L2 on a title bar and move the left stick: the window follows; let
  go on the left edge: it takes the left half, with the outline shown before. L2 twice on a title bar maximizes; the
  corner grip resizes down to the app's minimum and no further. L1/R1 walk the windows; D-pad moves only inside the
  one in front; X opens its menu; B closes nothing. In one terminal run `ping -c 20 127.0.0.1` (Windows: `ping -n 20
  127.0.0.1`), in a second `ls`: both print, the first goes on while the second is in front and while minimized; Tasks
  lists the command and Stop ends it; closing the window ends it too. A on the terminal's field opens the keyboard
  docked above the shelf with `#+=` and Enter, and the typed text shows on it. Text Editor: type, Ctrl+S, reopen from
  Files — same text; close with unsaved text asks once. Open Browser from the shelf: JukaHub appears live in a window;
  D-pad, A and B drive it; a click (L2) on a link lands on that link, not beside it; Menu opens JukaLinux's Start, not
  JukaHub's; the full screen button gives JukaHub the panel and Start → Tools → JukaLinux returns to the same windows.
  Shelf on each edge and hidden: windows use the room that is left. Watch for: a window's content drawn outside its
  frame, a click reaching a window underneath, the pointer offset inside the JukaHub window, frame rate with the
  JukaHub window open, and the left stick moving both the pointer and a game.

- **Settings: clusters on the rail, headings on every page, the new Performance page** (CHANGELOG Changed, 2026-12-10).
  On a Brick (1024×768) and a Smart Pro (1280×720), open Settings. The rail shows four hairlines (after Power &
  battery, Stick lights, Performance and Voice & AI) and scrolls to About with the focus ring on it. On General the
  headings ABOUT YOU, JUKA AI, DATE & TIME, WEATHER, NOTIFICATIONS, STARTUP stand over their rows with no overlap at
  100 % and at 145 % text size; Down from the last row of a group brings the next heading into view with its first
  row. Turning Weather off removes the two rows under it, turning it on brings them back, and the focus stays on the
  switch. Performance lists Automatic CPU speed first and Heat limit / Fan last; Games & emulators ends with
  RetroAchievements; Emulation ends with GameCube & Wii, PlayStation 2, Xbox. In Kid mode the one locked page has no
  headings. Y, "weather" lists the Weather group's rows; a result still lands on its row.
- **The ffmpeg install downloads the bundle once, unpacks FFmpeg-Builds' wide-window archive and does not start
  over by itself** (CHANGELOG Fixed, 2026-12-06). On a Smart Pro, delete `required/ffmpeg`,
  `required/ffprobe` and any `required/.ffmpeg-bundle.tar.xz`, then restart JukaHub (the boot check starts the
  install). "Installing ffmpeg" downloads about 52 MB once, "Unpacking — this can take a minute" then runs to
  100 % (a minute or so) and both tools land in `required/`. The log has one `[TOOLS] downloading ffmpeg from`,
  then `[TOOLS] ffmpeg installed`, and a `mem: freed … for unpacking .ffmpeg-bundle.tar.xz` line when memory had
  to be found. Pressing Play on a video during the download must not start a second one after it. With the
  offline AI loaded and little memory left the card may read "Not enough free memory to unpack (about 300 MB
  needed)"; A then unpacks the kept download without fetching it again.

- **The stick lights stay dark through a power-button sleep and come back with the screen** (CHANGELOG Fixed,
  2026-12-03). On the Smart Pro, once with JukaHub's Stick lights off and the stock LED on, once with Stick
  lights on in a colour: sleep with a short power press, wake after 10 s, sleep again within 10 s of that wake
  (the refused-try case), wake. The rings stay dark all the time the screen is off and come back as they were.
  The log names what lit them (`stick lights: lit by something else while the screen is off; dark again node=…`)
  and counts it at the wake (`put out again during the sleep times=…`). Over SSH during a sleep
  `cat /sys/class/led_anim/max_scale*` reads 0; after the wake the old values, and `/tmp/jukahub-sleep-leds` is gone.
- **Two downloads at once** (CHANGELOG Changed, 2026-12-03). Start a Ports store port and a Get Homebrew game
  (or two homebrew games) together: the install card shows two rows with their own percent, the strip two chips
  whose X each stops only its own, the bell two live rows, and both land. A third waits ("Waiting for another
  download") and starts when one ends. Save two YouTube videos from Media at once: each bar fills once (no jump
  back to 0 for the sound) and the Downloads header shows their speed together.
- **A power-button sleep really suspends, comes back, and a crash in the middle of one leaves a lit menu with working buttons** (CHANGELOG Fixed, 2026-12-03).
  On the Smart Pro with Wi-Fi joined: sleep with a short power press, wait 10 s, wake; then sleep again within 10 s
  of the wake, wait, wake. The log has `awake after …` for both. Where the kernel refused a try it has `the kernel
  did not suspend: …` and `the kernel's log: …` (send that line: it names the driver), then `Wi-Fi switched off for
  the sleep`, `awake after …` and `Wi-Fi switched back on after the wake`, and Wi-Fi is joined again within about
  15 s. After each wake the pad works at once, and over SSH `/tmp/system_suspend` is not left behind.
  Crash leftovers, over SSH with JukaHub closed: `touch /tmp/system_suspend /tmp/jukahub-system-suspend`, then
  `./JukaHub --sleep-restore` in its folder prints `sleep-restore: switched back on the firmware's input daemon`
  and both files are gone. With JukaHub open, a `kill -9 $(pidof JukaHub)` while the panel is dark in a screen-off
  sleep brings the stock menu back lit with working buttons (errors.txt: `JukaHub ended with the backlight, the
  pad or Wi-Fi still switched off…` and `sleep-restore: switched back on the backlight`). A sleep the kernel keeps
  refusing goes dark with `screen-off sleep until the next power press (the kernel is asked again every 2m0s)`.
- **A Brick wakes to a live lock screen, not a stopped clock and dead buttons** (CHANGELOG Fixed, 2026-12-05).
  With the startup lock set to **Wake** and a button code (not a password), sleep with the power button, wait 10 s,
  press it again: the lock screen appears and its clock moves with every passing minute, the pad's buttons enter
  the code, and the device unlocks without a reboot. Repeat three times, including one sleep less than 10 s after
  the last wake. The log has `going to sleep (…)` followed by `parking the panel before the suspend (the sleep)`,
  and `the panel draws again (the wake)` before the lock screen returns; a firmware that sleeps on the key itself
  logs `parking the panel before the suspend (the power key)` instead. If the panel still freezes, the
  log's `stall: UI thread has not finished a frame …` stack (and `the panel was still drawing after 2s`) names
  where, and should be sent as a new report. Not checked: no Brick here.
- **A card with large disc images keeps JukaHub running; the ROM organizer's duplicate check runs in the background** (CHANGELOG Fixed, 2026-12-03, JH-8V5CP8).
  On a handheld whose card holds a game over 500 MB (a PS1, PSP or PS2 disc image), start JukaHub, open Games and
  go back Home a few times over a minute or two: JukaHub stays up and its log has no `out of memory`. Then Settings
  → General → Features hub → ROM organizer: Duplicates reads `not checked yet`; Detect duplicates shows
  `checking…`, the menus stay responsive, and a toast gives the count when it ends (the log has
  `duplicate check: N of M games are copies of another (…)`). Copy one ROM into a second Roms folder, let the
  library rescan and Detect again: `1 game is a copy of another`, and this second check reads only the new copy
  and its twin. A game started during a check plays without stutter (the check waits for it).

- **Voice calls without feedback: the call microphone's echo, noise and howl cleaning** (CHANGELOG Fixed, 2026-12-02).
  Two handhelds (or a handheld and a PC with Mumble) in the same voice room, in different rooms, both microphones on,
  speakers at a normal volume: one talks for 10 s while the other stays quiet. After the first second or two the talker
  hears nothing of their own voice come back, and when both stop there is silence, not a ringing or a howl. The log has
  `voice: the microphone hears the speaker N ms later; that echo is taken out` (N usually 40–200) within a few seconds
  of the other side talking, and when the call ends `voice: cleaning over … s: the speaker came back N ms late …`.
  With headphones it says `no echo of the speaker found (headphones?)` and talking over each other works both ways. A fan
  near the microphone is much quieter to the other side than with `JUKAHUB_VOICE_CLEAN=0`. Two handhelds in one room: a
  whistle that starts is gone within a second (`voice: a feedback tone at … Hz is cut out`). `voice: encoding takes …`
  should stay well under 20 ms a frame.
- **OldBits games with the handheld to themselves, `LBHUB_WRAP=1` and nice −19** (CHANGELOG Added, 2026-12-02).
  On a Smart Pro with OldBits Hub, a game installed and Heavy-game boost on, start the game from Games → OldBits:
  the toast says JukaHub closes while it plays, and the log's last lines have `oldbits: <game> gets the handheld
  to itself: hand-off script pid … runs /bin/sh -- …/OldBits - <game>.sh once JukaHub has closed (stopped SSH
  server (pid …) until it ends)`. While it plays `ps` lists no JukaHub and no `sshd`/`dropbear`, the game's
  nice (`cut -d' ' -f19 /proc/<pid>/stat`) is -19, `/proc/sys/kernel/printk` starts with 1, and `free -m` shows
  about 110 MB more free than the same game with Heavy-game boost off. Quit with OldBits' own quit: JukaHub comes
  back on Games → OldBits with the game selected, SSH answers again with its own settings, and the log has
  `oldbits: back from <game> after …` with the steps (`page cache dropped and memory compacted`, `console log
  level 8 -> 1`, `SSH server started again`). A game that ends at once gets the launch card with the port log's
  lines (the game's `#<code>`). With SSH off in the firmware, SSH stays off after the game (the old script's
  exit trap started it). With Heavy-game boost off the game starts beside JukaHub, and `ps -o pid,nice,comm`
  shows the game at -19, not -5 (`priority left to OldBits' launcher line` in the `xbox` line).
- **Free memory for apps & games, and swap at launch** (CHANGELOG Added,
  2026-12-02). On a Smart Pro with CrossMix (SSH, SMB and SFTPGo switched on in
  System Tools) start an app from Apps (Moonlight, say): the log has `mem: free
  memory for …: … stopped SSH server (pid …), Samba (pid …), SFTPGo (pid …)
  until it ends … swap: …`, and none of them runs while the app does (an SSH
  session opened before the start keeps SSH up: `SSH server kept: a connection
  to it is open`). Quit the app: three seconds later `free memory for … over
  after …: … SSH server started again …`, and SSH, `\\TSP` and SFTPGo answer
  again with their own settings. Then `kill -9` JukaHub while an app runs:
  `errors.txt` has `putting back what JukaHub stopped for an app` and the
  servers are back. Within two minutes of power-on, with `jukahub.swap`
  already on the card, a game's start logs `swap: On: … swap file on the card`
  (`cat /proc/swaps`); start a game while the file is still being written and
  the log says `… MB kept for the next quiet moment`, later `carrying on with
  the … swap file at … MB`. With the row off, nothing stops.
- **Voice room delay, UDP path and microphone card** (CHANGELOG Changed,
  2026-12-01). On a Smart Pro and on Windows, join Chat → Voice with a phone in
  the same room (Mumla) and talk both ways: the delay should feel like a phone
  call (well under half a second) and speech should not stutter. The header
  reads `Connected · NN ms`; within a few seconds of joining the log has
  `voice: UDP gets through (NN ms)` (or `no answer over UDP` on a network that
  blocks it — the voice must still work), and after about ten seconds of
  talking `voice: encoding takes X ms a 20 ms frame` (well under 20 ms on the
  handheld; if not, lower the complexity in `chatvoice_opus.go`) and
  `voice: decoding takes …`. The card under Mute names the microphone and its
  meter moves with your voice; with the microphone muted in the system it warns
  "gives no sound" after about 3 s. Turn Wi-Fi off for 3 s mid-sentence: the
  call should come back at its normal delay within about a second, not stay
  behind.

- **Smart Pro S motor + fan at JukaHub start** (CHANGELOG Changed, 2026-12-01).
  On a TG5050 (stock and JukaMixOS): open JukaHub and move around the Home
  screen — each step gives one short tick and the shell is still between
  steps; `cat /sys/class/motor/level` reads 0 when idle and after quitting;
  `ls /sys/class/gpio` shows no `gpio236` JukaHub exported; Settings → About →
  Device check prints "Vibration motor: /sys/class/motor/level, which is the
  motor's own switch (0 = off)" (or the enable switch). With Fan on Auto and
  nothing else driving it, `cur_state` never exceeds `user_max_state` below
  85 °C. If the motor does not tick at all, the level node is not the motor on
  that firmware: send the Device check.

- **WOFF2 fonts, conic and repeating gradients, LAN page scripts** (CHANGELOG
  Added, 2026-11-26). On a handheld, a site that serves its fonts as WOFF2
  only (most self-hosted fonts; a Read the Docs page with Lato and Roboto
  Slab) shows its own typeface once the fonts arrive, and its Font Awesome
  icons; the log has no "WOFF2 font not read". A page with a pie chart drawn
  as `conic-gradient()` shows its slices, a progress bar or warning tape made
  of `repeating-linear-gradient()` shows stripes. Open the router's admin page
  by its name (router.asus.com, a Home Assistant name your network's DNS
  answers with a 192.168.x.x address): its pages that load data with scripts
  fill in.
- **PlayStation 2: Roms/PS2, the tile, and a start that draws** (CHANGELOG
  Fixed, 2026-11-26). On each model in turn — Smart Pro (stock and CrossMix),
  Smart Pro S, Brick, Hammer, Brick Pro — with PlayStation 2 on: after a start
  the card has `Roms/PS2`, and the Emulators page has a **PlayStation 2** tile
  saying "A sets it up". A on it, online: the install card downloads only the
  core (no handheld archive), the toast names `Roms/PS2` and `Bios/PS2`, and
  `data/armsx2.json` has `release`, `releaseDate` and `retroArchVulkan`
  (expected `yes` on TrimUI's RetroArch). Copy a BIOS into `Bios/PS2` and the
  test homebrew into `Roms/PS2` — `JukaHub PS2 Test ELF.elf` and `… Disc.iso`, made by
  `tmp/ps2-device-check/mkps2test.py` (git-ignored; its README shows the
  expected screen) — rescan, start each: the log has `PS2: ARMSX2 draws with
  Vulkan`, RetroArch's log (`data/gamediag/retroarch.log`) has "Requesting
  Vulkan context" and "Using HW render, vulkan driver forced", and the screen
  shows a border, eight colour bars in order, "JUKAHUB" / "PS2 OK" and a
  bouncing orange square (the BIOS intro is skipped). Then a real game. On the
  A133P models the launch line says it starts on JukaHub's glibc. If the
  screen stays black: leave with the menu key — the card must say "ARMSX2 will
  draw with the software renderer next time" (a "Null GS" line), and the next
  start must draw (slowly). **PS2 renderer** set to OpenGL ES, then Software,
  then Automatic: each start's log line names the one chosen. A `.cue` + `.bin`
  CD game starts with the `.bin` on RetroArch's command line.
- **Angled and radial gradients, calc() widths, linked sheets for scripts**
  (CHANGELOG Added, 2026-11-26). On a handheld, a page with a diagonal hero
  (`linear-gradient(135deg, …)`, e.g. stripe.com or a Bootstrap landing page)
  shows the ramp running corner to corner, a page with a radial glow shows a
  soft round light instead of a flat tint, and rounded buttons keep their
  corners. A WordPress page with a sidebar shows the main column beside it.
  A page whose menu or tabs a script shows with jQuery (`.show()`, `.toggle()`)
  on a panel the site's stylesheet hides opens it on A.
- **Every emulator auto-updates; only emulators that run are offered**
  (CHANGELOG Added and Changed, 2026-11-26). On a stock Smart Pro with
  Dolphin, ARMSX2, the Godot port and a J2ME game set up through JukaHub,
  **Emulator updates** on *Install automatically*: leave it on the charger for
  a few minutes after start; the log's `[patch] emulator updates:` lines name
  Dolphin, ARMSX2, the Godot port and FreeJ2ME-Plus (each "is current" or
  "installing …"), and a Dolphin core from the buildbot younger than a week
  logs `Dolphin: the buildbot's … build waits until a week after …`. **L1** on
  the Emulators page lists them in its summary too. The page's downloadable
  tiles show no Mupen64Plus-Next, ParaLLEl N64, Flycast, PPSSPP core, HW
  PlayStation core or Yaba Sanshiro (the firmware's own GPU cores stay listed
  and play), **Get more cores** fetches none of them, and with a `Roms/N64`
  folder but no N64 core on the card, A on its tile says the core is not
  installed here because it draws with desktop OpenGL. MAME 2010 is updated by
  the daily pass; MAME 2003-Plus and FBNeo are left for a press. The pass's
  toast names held GPU cores as "the builds made for this GPU" without sending
  you to the Emulators page.
- **Browser on the GPU, early page with pictures, no jumps** (CHANGELOG
  Added, 2026-11-26). On a Smart Pro: the log's `reader tune: …` line ends in
  `10 page tiles` (12 on the Smart Pro S). Open a long news front page
  (cnn.com, bbc.com): the page as sent appears within about a second with its
  first pictures loading, a thin line sweeps along its top until the load
  ends, and the finished page replaces it without moving the paragraph at the
  top of the view; scrolling up and down a fully loaded page stays smooth, a
  sticky header stays pinned, and a page with a fixed cookie or chat bar keeps
  it in place. Follow a link to another page of the same site: it appears
  faster than the first (its style sheets are remembered). Reading halfway down
  an article while its pictures arrive, the text stays put. With
  `JUKAHUB_WEB_TILES=0` the same pages draw the same way (painted directly).
- **Media player motion and feedback** (CHANGELOG Changed and Fixed,
  2026-11-26). On a handheld: play a film from Media; three seconds after the
  last press the bar and the title fade away (in the window too) and the
  subtitles drop towards the foot. **Left** brings them back with the ring on
  play/pause, and a second **Left** slides the ring on. **A** pauses at once
  with the bar away (the paused button pops in) and resumes (the play glyph
  blooms out). **R1** three times quickly: "+30 s" on the picture, the handle
  and the clock jump at once with the time in a bubble, the video moves once,
  a spinner sits on the picture until it does, and the bar does not jump back
  afterwards. **Up/Down** show the volume pill without the bar, and the next
  video starts at that level. A slow pan looks even, with no hitch every few
  seconds. With a PC mouse: drag the handle (the video jumps on release), click
  the picture to pause, double-click for full screen, turn the wheel over the
  picture for the volume; queue a video in Up Next and watch its card count
  down over the last ten seconds.
- **Videos play on the page; long pages load every picture** (CHANGELOG
  Fixed, 2026-11-26). On a handheld, open an article with a YouTube embed,
  focus its play card and press **A**: after the loading card the video plays
  in the card (a toast names A and B once) and scrolls with the page; scrolled
  off the screen it goes on in the corner window, and back in its card when
  scrolled back. **A** again opens the media player at the same point; **Back**
  returns to the page, at the same place, with the video in its card; **B**
  stops it. A long page full of pictures (a Wikipedia list article, a photo
  blog) shows them to its foot, and a page with an embedded map or post shows
  an "Embedded: …" link that opens it.
- **Radio stops; the player's controls take the pad** (CHANGELOG Fixed,
  2026-11-26). On a handheld: Music → Radio → Radio directory → **A** on a
  station opens the player with a ring on Play, which shows a Stop mark; **A**
  stops the radio at once (the status bar's headphone chip goes) and **A**
  again tunes in; **X** does the same. **B** back to the directory: a Now
  playing row is on top and the station's row says Playing; **A** on either
  stops it, **X** on the Now playing row opens the player. In the player
  **Left/Right** on the station list say it cannot be skipped through. On a
  local album, **Up** from the first track rings Play / Pause; **Left/Right**
  walk the controls, **A** presses (Next skips, Stop stops), **Down** returns
  to the list and **Up** from the controls reaches the top bar.
- **Caption size, audio language, `<audio>` cards** (CHANGELOG Fixed,
  2026-11-26). On a handheld: a film with subtitles shows visibly different
  sizes for Accessibility → Caption size Small/Medium/Large, and with Caption
  background off the text has a dark edge; with Settings → Media & playback →
  Audio language set to a film's second language (an MKV with two audio
  tracks), it starts in that language; a page with an `<audio>` tag shows a
  play card that opens the music player.
- **Wine on the Smart Pro** (CHANGELOG Fixed, 2026-11-25, JH-JMGVDB). Windows
  Apps → **Wine Test (built in)** → **A**: the "Wine is working!" window opens
  (the first start after the Windows folder was made can take a minute). Its
  log (`data/windows-runtime/logs/winetest-*.log`) has `display: westonwrap.sh's
  HOME is /tmp/jukahub-weston-home`, no `device_info.txt` or `lscpu` lines (no
  PortMaster `control.txt` ran), `display: WestonPack started the program
  after …`, and after "Running your command" no `command not found`. No
  `Failed to load module: … libpng16.so.16: undefined symbol: inflateValidate,
  version ZLIB_1.2.9` either: the log has `display: xwayland.so asks libz.so.1
  for inflateValidate (ZLIB_1.2.9), which this firmware's copy does not have;
  JukaHub's libz.so.1 in … answers it, with the firmware's library underneath`
  (JH-6G5TZF, JH-2S4CSH), and `data/windows-runtime/weston-libs/libz.so.1` is
  that shim. Then
  **Notepad++ (64-bit)** and **(32-bit)**; after each one closes, JukaHub's
  screen comes back and `ps` shows no `sdl2imgshow`, `wp_weston` or `seatd`.
  The watch: put `JUKAHUB_WESTON_MODE=drm gl nosuch system` in
  `data/windows-runtime/weston.env` (Weston cannot load that shell), start the
  Wine test: within about ten seconds the *Couldn't launch* card says
  WestonPack's display stopped while it was starting (before: the handheld
  stayed on the list's picture for good); remove the line afterwards.
- **A launch stopped by an old library says which one** (CHANGELOG Fixed,
  2026-11-27, JH-6G5TZF, JH-2S4CSH). On the Smart Pro, empty
  `data/windows-runtime/weston-libs` of `libz.so.1` and make the folder
  read-only (`chmod 555`), then start **Wine Test (built in)**: the *Couldn't
  launch* card reads `libz.so.1 is too old: no inflateValidate (ZLIB_1.2.9)`
  and names `libpng16.so.16`, not only that the display stopped; JukaHub's log
  has the same sentence on its `display: …` line, and **Submit report** files
  an issue whose first finding names the library, the function and the
  version. `chmod 755` the folder afterwards, so the next launch gets its shim
  back.
- **Download links, nested layers, consent banners** (CHANGELOG Fixed,
  2026-11-25). On a handheld: a GitHub release's `.zip` asset link starts a
  download (Downloads panel) without a second press; a site with a cookie
  banner (a European news site) shows no banner; a modal or header with a
  close button at its corner shows the button there, not as a line of text.
- **cnn.com loads** (CHANGELOG Fixed, 2026-11-25). On a Smart Pro, open
  cnn.com: the front page appears within a few seconds (before its scripts
  finish), is replaced by the full page later, and stays on screen even when
  the pictures are slow; the log shows "showing … as sent while its scripts
  run". A light page (wikipedia.org) shows no preview flash.
- **GreenOvercast on a FAT32/exFAT card** (CHANGELOG Fixed, 2026-11-25,
  JH-AT4EEE). On the Smart Pro S with the NextUI card: start GreenOvercast.
  Its launch log (`data/gamediag/ports/GreenOvercast.log`) has the note
  "GreenOvercast settings folder: /mnt/UDISK/jukahub/config/greenovercast
  (internal storage …)", and that folder holds GreenOvercast's files with
  `artwork` a link to `.userdata/tg5050/.config/greenovercast/artwork` on the
  card. GreenOvercast shows a sign-in code instead of closing; sign in, quit,
  start again: it is still signed in. If it still closes after 3 s, the card
  says "Its saved sign-in could not be read" (not "did not find PortMaster")
  and the next start's log notes the files set aside; send that report.
  Confirm the software decoder's picture at 720p/30 fps.

- **PPSSPP from its Emulators tile** (CHANGELOG Fixed, 2026-11-25, JH-FRF8NW).
  On a stock Smart Pro without JukaHub's PPSSPP: the PSP tile's line says
  "X: install PPSSPP 1.20.3" and the footer says Install; **A** opens
  PPSSPP's own menu (game browser) instead of the "didn't start" card, and its
  Exit returns to JukaHub. **X** → Install PPSSPP 1.20.3, then **A** again
  opens 1.20.3's menu (its About screen says 1.20.3). With "Give PSP games the
  screen to themselves" on, **A** closes JukaHub, opens the menu, and Exit
  brings JukaHub back on the Emulators page with the PSP tile selected.
- **Wikipedia lists** (CHANGELOG Fixed, 2026-11-25). On en.wikipedia.org's Main
  Page: "Recently featured:" and its three links are one line, In the news's
  "Ongoing:" and "Recent deaths:" lines keep their names on the same line, the
  "Archive · By email · …" footers read with dots between, and the bullets of
  In the news / Did you know / On this day sit left of each item with the text
  lined up under the first line's start.
- 2026-11-25 (JH-CA8ZMU): start a PSP game on a stock Smart Pro with JukaHub's
  PPSSPP. `jukahub-ppsspp.status` should say "cleared PPSSPP's memory of a failed
  graphics back end" the first time, the game should start with sound, and the
  log should have no "setterm: not found" or "Secondary instance". Also import an
  AmneziaWG 3.1 file (HeaderProtectionKey, RandomTrailers) and check that the
  handshake completes and data flows.
- **Browser tables and web fonts** (CHANGELOG Added and Fixed, 2026-11-25).
  On a handheld: news.ycombinator.com shows the orange bar, then the stories
  one per row (rank, arrow, title; points line under the title), and a
  comment page shows each comment's paragraphs stacked in one column; a
  Wikipedia article's infobox rows with lists stay two columns; a page on a
  Google Font (fonts.google.com itself, or a blog using Roboto/Lora) redraws
  in it within a few seconds of loading; a site with Font Awesome icons
  (fontawesome.com) shows the icons in its buttons. With JavaScript off,
  lite.duckduckgo.com still lays out as before.
- **Launch-failure card with Submit report** (CHANGELOG Added and Fixed,
  2026-11-25). On a handheld, two failures that change nothing on the card's
  emulators: (1) an empty `Roms/GBA/empty.gba`, rescanned and started
  (Game Ready may hold it first: X plays it anyway) — RetroArch quits within
  seconds; (2) a game whose file you deleted from a PC since the last scan —
  "ROM is missing". Each
  time the card says why, its Bug report section fills in (Collecting the
  launch details… then the details), and **Submit report** is focused: A
  sends it, the card closes, and Notifications shows *Bug report sent ·
  issue #…*; the issue has the `launch-failure` label and an open **Launch
  details** block with the command, environment, files (`MISSING` for the
  deleted game), the launcher's output, RetroArch's log and JukaHub's log.
  Start the same game again: the card says it was reported at HH:MM; choose
  **Cancel** (Left, then A, or B) and nothing is sent. On the Emulators page,
  a tile whose launcher is a `#!/bin/bash` script or an extensionless program
  opens; a tile whose emulator quits at once gets the card too. Offline,
  Submit queues the report (it goes when online). A time limit, "one moment"
  and a network drive that is offline stay toasts. On Windows: Enter/Esc, the
  wheel and a click on either button work.
- **Words in other scripts in the browser** (CHANGELOG Fixed, 2026-11-25).
  On Windows open wikipedia.org: 日本語, 中文, Русский and فارسی read in their
  own letters (the Persian word joined and right to left), and no donation
  bar is laid out under "Read Wikipedia in your language". On a handheld with
  Settings → General → Language set to 日本語 once (so the Noto face is on
  the card), the Japanese and Chinese names draw too; without it they stay
  "…". A Latin-only page is unchanged.
- **html5test.co header and index menu** (CHANGELOG Fixed, 2026-11-25).
  Open html5test.co: no blue index menu covers the left of the page; "your
  browser", "other browsers" and "compare" sit in one row on the left and
  "about the test" on one line at the right. A site whose menu list is reset
  to `padding: 0` shows its items flush with the column, and a page with a
  skip link or a slide-in drawer shows neither until it is opened.
- **CPU frequency set by hand** (CHANGELOG Added, 2026-11-25). On a Smart Pro
  open Settings → Power & battery → CPU frequency: A lists Automatic and the
  chip's clocks (2000 … 408 MHz). Pick 1200 MHz: within a second the row reads
  "1200 MHz in menus and games · now 1200 MHz", `cat
  /sys/devices/system/cpu/cpu0/cpufreq/scaling_{min,max}_freq` gives 1200000
  twice, the log has `CPU frequency set by hand: 1200 MHz`, and pressing around
  Home no longer lifts the clock (Faster menus says "Resting"). Start a GBA and
  an N64 game: about 3 s in both read 1200000 (CPU boost's row says "Resting"),
  and on exit the hub is back at 1200 MHz. Turn **Slow down when idle** on: on
  Home the min goes back to the firmware's value and `scaling_cur_freq` drops
  while idle. Set **CPU frequency for** → Games only: Home goes back to
  Automatic (Automatic CPU speed's row shows its own line again). Leave the idle
  screen up 5 s and wake it: the clock comes back. Pick Automatic: the min file
  returns to the firmware's value, the max to the level the Automatic CPU speed
  row names, and the log says `CPU frequency: automatic again`. On a Smart Pro
  S check both clusters (`policy0`, `policy4`) follow.
  A game with its own CPU limit in its options sheet keeps that limit.

- **Notes on the on-screen keyboard, as files and on the phone** (CHANGELOG
  Added, 2026-11-25). On a Smart Pro with no keyboard: Notes → **Y** opens the
  keyboard on the new note's title with "New Note" selected; type a title,
  **Next** moves to the body; type two lines with **New line** between them and
  a sentence long enough to wrap — the note above the sheet shows both lines,
  wrapped, the caret where the next letter goes, and the sheet's field shows the
  caret's line; **Start** closes and the list shows the note. Reopen it: **A**
  on the body, **B** on the keyboard, **B** again — nothing typed is lost.
  **L1/R1** move it between folders. **Y** in the note → **Save as file**:
  `SD card/Notes/<folder>/<title>.txt` exists and opens on a PC; save again
  after renaming the title — the old file is gone, the new one there. Select on
  the list → **Open on phone**: the phone's camera opens the Notes page at the
  list; edit a note there and save — the handheld's list shows it at once; with
  that note open (and untouched) on the handheld its editor follows; type on
  both and save on the handheld last — a "… (phone copy)" note appears. Add a
  `.txt` file from the phone, download one note and the `.zip`. **X** on the
  list asks before deleting.
- **QR maker Save image** (CHANGELOG Added, 2026-11-25). Tools → QR maker, any
  text, **Show**, then **X**: a toast names `screenshots/qr_….png`; the file is
  a clean black-on-white code a phone scans from a PC screen. The pairing code
  (Home's header QR) has no Save hint and **X** closes it.
- **Theme wallpapers** (CHANGELOG Added, 2026-11-25). On a Smart Pro with no
  wallpaper picked: Settings → Theme & look → Theme presets → Synthwave — Neon
  Horizon is under the glass (toast "… · Neon Horizon wallpaper"); Paper → Paper
  Garden; Dark → the glass backdrop again. Restart: the theme's wallpaper is
  still there. Pick your own picture in Wallpaper, then Midnight: yours stays.
  The picker's **JukaHub wallpapers** row lists the eight. On a Brick the
  pictures are cropped, not squeezed. Experience → Retro Arcade brings Neon
  Horizon; Undo puts back what was there.
- **Wine test** (CHANGELOG Added, 2026-11-25). With the Windows runtime
  installed, Windows Apps lists **Wine Test (built in)**; **A** opens a
  full-screen window "Wine is working!" with the Wine version, Linux and the
  kernel, Windows 10, x64 · translated by Box64, 1280 × 720 and the memory; the
  ball moves and the clock ticks; the stick moves the pointer and **A**/**B**/
  **X**/L2/R2/D-pad/Start/L1/R1 are named on the "Last input" line; a chime
  plays (or the sound line says why not); **Y**, the Close button or Select +
  Start closes it and a toast says "Wine test passed…". The app's log has the
  `jukahub-winetest:` lines. Try the 1024 × 768 Brick too (it scales and
  centres).
- **Video memory (VRAM)** (CHANGELOG Added, 2026-11-25). On a Smart Pro set
  Settings → Games & emulators → Video memory (VRAM) to 512 MB, scroll the
  library's covers and open a web page, then start a PlayStation or SNES game
  (one Heavy-game boost leaves alone). With less than 512 MB free the log has
  `video memory: 512 MB assigned, … JukaHub's textures and caches emptied` and
  `freed … for video memory`, and back on Home the row reads "Made room for the
  last game: … free"; with room already it reads "The last game started with …
  free". Covers and an animated wallpaper come back (it animates again) and the
  game ran as before; with Auto there is no `video memory` line. Start the Wine
  test in Windows Apps with 256 MB set: the log says `Windows programs see 256
  MB of video memory`.
- **Smart Home tab** (CHANGELOG Added, 2026-11-25). On the Smart Pro and on
  Windows, with an old Kasa plug, a Tapo plug or bulb and a Nest speaker or
  Chromecast on the same Wi-Fi: the Smart Home tab sits after Entertainment;
  within a few seconds the Kasa plug and the speaker appear by name and the
  Tapo device says "Sign in with your TP-Link ID". Add devices › TP-Link ›
  Sign in on this device (the password shows as dots), and once from the phone
  page: a wrong password is refused naming the device, the right one makes the
  Tapo device switchable. A on a plug or bulb switches it (the tile at once,
  the device right after); X on a bulb: Brighter, Dimmer, Warm white; A on the
  speaker while music plays: Pause, Play, Volume up and down, Mute, Stop.
  Unplug a device: its tile says Not answering. Hide one and bring it back from
  Add devices › Hidden devices. After a restart the devices are listed at once.
  Home Assistant from the phone page: a wrong token is refused, a right one
  adds its lights and switches. A Tapo device on the newest firmware says
  "Needs Third-Party Compatibility" and works after that switch in the Tapo
  app and Find devices. On another Home layout, Start → Smart Home lists the
  same devices in the panel.
- **DuckDuckGo Lite results** (CHANGELOG Fixed, 2026-11-25). In the
  browser search "hello", "cnn.com" and "google chrome" with DuckDuckGo: each
  title is one line, one row tall, right beside its number; the snippet and
  the green address start under the title; results are parted by a blank
  line; "10." is whole. The top "Next Page >" button sits at the left edge
  (not mid-screen). The search box is a grey-rimmed pill as tall as the blue
  Search pill, whose label lines up with the box's text; the region and time
  selects are two rimmed pills; there is a gap above the logo and between
  the logo, the form and the results. A page with a plain table, and a
  form with a text field and a button, still look as before.
- **First-run tour fits its card** (CHANGELOG Fixed, 2026-11-25). Settings →
  General → Replay tour on Windows (1280×720), on a Brick (1024×768 canvas) and
  once at Accessibility text size 145 %: on all 13 pages no text runs past the
  card or across a row's border, "Open date & time settings" is whole, and the
  controls hint under the card stays clear of it.
- **Unpacking through a rooted folder** (CHANGELOG Changed, 2026-11-25). On
  the Smart Pro and on Windows: a self-update, a package from the Patch
  screen, a port and the Remote Play helpers still install; the log shows no
  `open staging dir` or `path escapes` error.
- **Leaving a screen stops its downloads** (CHANGELOG Changed, 2026-11-25).
  Open Smart Home (with Home Assistant set up) or the community theme gallery
  on a slow connection and leave at once: no "unreachable" or error line
  greets the next visit, and it loads again. In the Dictionary, type a word
  and leave before it answers: the next visit shows no "Network error".
- **Windows: a network changed outside JukaHub** (CHANGELOG Added,
  2026-11-25). Unplug the cable or pick another Wi-Fi network in Windows'
  own menu: JukaHub's network status follows within about a second.
- **Windows: started from another folder** (CHANGELOG Fixed, 2026-11-25).
  With Start JukaHub at login on, sign out and in, or start `JukaHub.exe`
  from a terminal in another folder: it loads the config beside the
  executable, and the log says "working from the executable's folder".
- **Windows brightness on real machines** (from the backlog, 2026-11-25). On
  a laptop (and a ROG Ally or Legion Go class handheld) the brightness card
  moves the same level as Windows' slider and follows it while open; on a
  desktop with a DDC/CI monitor it moves the monitor; with neither (a VM,
  Remote Desktop) the card says it dims JukaHub only, the dim survives a
  restart and now covers the boot and the goodbye screen; no console window
  flashes, and the first frame is not delayed.
- **Xenia Canary and xemu on a Windows PC** (from the backlog, 2026-11-25).
  Xenia Canary: the newest release installs (`xenia_canary_windows.7z`), a
  later build shows as an update and R1 restores the one before; an `.iso` in
  `Roms\XBOX360`, an extracted game (one entry under its folder's name, with
  its cover) and a `.zar` start full screen; the Visual C++ hint shows only
  without the redistributable (Windows on ARM too). xemu: v0.8.139 or newer
  installs the non-debug build (ARM64 from a windows/arm64 JukaHub), the HDD
  image lands in `BIOS\xbox`, BIOS files dropped there turn green on the open
  sheet within seconds, an ISO is refused with "xemu needs …" until they are
  there and then starts full screen with `-dvd_path`, and a portable xemu
  whose `xemu.toml` uses relative paths launches with that file unchanged.
- **An update restore cut short** (CHANGELOG Fixed, 2026-11-24). On a
  handheld over SSH, with an update on probation whose build does not start
  (a sideloaded build that hangs, `JUKAHUB_PROBATION_LIMIT=3`), wait for
  errors.txt's `update check: … putting … back` line and `kill -9` launch.sh
  at once, then start JukaHub from the menu: errors.txt says `a restore of
  the previous version was interrupted; finishing it`, no `*.rescue-tmp` is
  left in `Apps/JukaHub`, and the previous version starts with its "didn't
  start, so JukaHub put back the version you had" card.
- **Continue a game while a sync runs** (CHANGELOG Fixed, 2026-11-24). Two
  paired handhelds: on one start Sync › the other › Sync now, then at once
  continue a game the other one offers: the toast says "Waiting for the sync
  in progress…", the Sync page then shows "Bringing saves from <device>…",
  and the game starts with the other device's newest saves.
- **Dates in another language** (CHANGELOG Changed, 2026-11-24). With
  Settings → Language → Deutsch and the date format on day first, the mail
  list shows "Gestern" and "Mo." for the last days, the reader "Montag, 9.
  November 2026 · 15:04", the clock's calendar line "Morgen 09:00", and the
  Ports store and Steam their dates the same way; with the 12-hour clock on,
  each time ends in AM or PM.
- **Azahar from JukaHub on a Windows PC** (CHANGELOG Added, 2026-11-24). On a
  PC without Azahar, A on the Azahar tile installs the newest release's
  `azahar-windows-msvc-<version>.zip` into `Emulators\Azahar`
  (`.jukahub-emu.json` names the tag and the asset), a `.3ds` in `Roms\3DS`
  starts full screen from the Games Library, and once a newer Azahar is
  published the tile offers the update and R1 puts the previous one back.

- **GameCube with the buildbot's Dolphin and the libXi stand-in** (CHANGELOG
  Fixed, 2026-11-24). On a TrimUI whose RetroArch is on the card, online,
  press the Emulators page's GameCube tile (or A on a GameCube game): while
  JukaHub's own build is unpublished the setup takes the buildbot's, and the
  log reads `device libraries for RetroArch on JukaHub's glibc: JukaHub's
  stand-ins … libXi.so.6 (N functions) …`, `data/private-glibc/devlibs/devlibs.json`
  lists `libXi.so.6` beside `libusb-1.0.so.0`, and the install ends with
  "Dolphin is ready". A game then starts in RetroArch on JukaHub's glibc with
  no `libXi.so.6: cannot open shared object file` in its log; a card that
  refused the 2026-11-24 build before ("was refused here before: … needs
  libXi.so.6 and libusb-1.0.so.0") fetches it again. Log what the game does
  next (picture, speed, the video driver dolphin_video.go settles on).
- **hakuX's build for the screen at an Xbox game's start** (CHANGELOG Fixed,
  2026-11-24). On a Brick Pro (or Brick, Hammer, Smart Pro S) whose hakuX
  JukaHub installed before spruceUI's build was used — its
  `Emus/XBOX/.jukahub-hakux.json` has no `screen_build` — start an Xbox game
  from the library online: the install card reads "Getting hakuX for this
  screen", the log says which file it replaced (`hakuX: … replaced with
  spruceUI/hakuX-spruce's beta-main build`), the provenance file gains
  `screen_build`, and the game starts by itself: JukaHub closes (`screen handed
  to helper pid …` in errors.txt) and hakuX's own picture fills the panel. Its
  menu takes the buttons, Menu opens hakuX's settings, Start + Select held
  about 1.2 s quits back to JukaHub, and the log has `back from <game> after
  …`. Offline, the first start says what it waits for and the second plays.
  If the picture still does not show with JukaHub gone, send
  `Apps/JukaHub/data/gamediag/launcher.log` and errors.txt.
- **In-game indicators** ([Configuration](CONFIGURATION.md#in-game-indicators-ingamehud),
  2026-11-24). Needs a package whose `bin/` has `libjukaosd.so` (its block in
  `bin/BUILDINFO.txt`). Turn Settings → Games & emulators → In-game indicators
  on, start a RetroArch game and a standalone PPSSPP game from the library:
  the volume keys show a Volume card with a bar at the top, Menu + volume a
  Brightness card, each fading out after about 1.5 s; RetroArch's own FPS
  readout shows no drop while a card is up or after; a notification (with
  Notifications while playing set to Over the game) appears as a card; a port
  or a Wine program runs exactly as before; switching the setting off and
  launching again leaves the picture alone. Log a game's `LD_PRELOAD` line and
  any card that does not show (which emulator, which video driver). In the
  in-game menu, **Performance** steps Auto → Battery saver → Balanced →
  Performance, `scaling_governor` follows at once, the game's options sheet
  shows the new CPU profile, and the hub's governor is back after the game.
- **Ghost Challenges between two handhelds** ([Ghost Challenges](GHOST_CHALLENGES.md),
  2026-11-24): with Nearby devices paired, play Flappy on one, **Y** on the
  game-over card → Send to the other: the other gets a toast and **Play** in
  the bell; racing shows the same pipes and the ghost bird; the result reaches
  the screen's row ("Beaten"). Save as a file, copy the `.jghost` to the other
  card's `Ghosts` folder: it is taken in when Ghost Challenges opens.
- **Japanese, Korean and Chinese** ([Configuration](CONFIGURATION.md),
  2026-11-24): online, pick 日本語 (shown as "Japanese"), 한국어 and 简体中文 in
  Settings → General → Language: each downloads its Noto Sans (JP 4.5 MB, KR
  4.6 MB, SC about 8.4 MB) from noto-cjk's Sans2.004 subsets and switches when
  it lands; Home, Settings and the Start menu read in the language with no
  "…" and no label running off its row; dates read 2026年11月24日; offline the
  pick stays English and switches once Wi-Fi is back. Note any clipped label.

- **Universal instant resume** ([Never lose a session](SESSION_SAFETY.md),
  2026-11-24). Settings → Power & battery → save level 10 % makes these quick.
  (1) A port or a Wine program at the save level off the charger: the device
  buzzes and sleeps with the game stopped; plug in, press power — the game
  carries on where it was. Again without a charger: after about ten minutes it
  wakes, the port quits (its own save written) and the device powers off; the
  bell names the hold. Woken without a charger, the guard closes it 45 s later.
  (2) A RetroArch game at the save level: saved and suspended; wake it and
  power off from the menu without starting another game, then power on — it
  resumes. Start another game first and it does not.
  (3) JukaHub's own PPSSPP build (PPSSPP card → **Resume PSP games after a power
  off**): Power off mid-game; the log shows "asked PPSSPP for a save state", a
  `.ppst` and `.ppst.done` ("ok") appear in `data/emulators/ppsspp/resume/`,
  and the next power-on starts the game at that point (`jukahub-ppsspp.status`:
  "resuming from …"). Check that the build's release notes carry
  `Resume: save-on-request` and that PSP saves and the player's own state slots
  are untouched. (4) The same PSP game with the screen to itself (hand-off) at
  the save level: JukaHub comes back, its log says the game "was closed by its
  battery watch" with the state kept, and it powers off; the next power-on
  resumes the game. (5) An
  Android game: logged as "This Android game", held like a port.
- **Browser ads removed** ([Browser](BROWSER.md), 2026-11-24): open a news page
  with ads (cnn.com, theguardian.com, a recipe blog) and a DuckDuckGo search with
  sponsored results. No ad slot, "Advertisement" or "Ad Feedback" line,
  sponsored card, blank picture placeholder or empty band is drawn; the
  paragraphs round a removed ad meet, a card grid has no hole, and an article
  beside a removed ad rail spans the page. Site info → **Allow ads on this site**
  brings the slots back and **Block ads on this site** removes them again. A
  classifieds site (OLX, Gumtree) keeps every listing.
- **Sync, one code** ([Sync](SYNC.md), 2026-11-24): with Nearby devices off on
  two handhelds, open Tools → Sync on both; each lists the other under Found on
  this Wi-Fi within seconds. Pair once from a screen and once from the phone's
  `/sync` page (the code shows on the phone and on the other screen; Codes match
  on both); afterwards Nearby devices is on on both and the first background
  sync runs about half a minute later. Play a game on one, exit, start it on the
  other: "Saves updated from …" and the newer save; a save changed on both says
  "changed here and on …" and copies nothing; with Automatic sync off nothing
  moves by itself. On the phone page: Google's code and link appear after Sign
  in; WebDAV connects; a RomM 4.8+ Pair device code connects RomM (a pasted
  token still works); Syncthing turns on, shows its ID and a PC's request is
  accepted from the phone. The big code on the handheld closes when the phone
  opens the page.
- **Live Builder:** Enable it in Settings → Network and push from a laptop's
  builder at `http://localhost`. An ordinary design applies; one with a program
  waits for approval; another push gets 409 while approval is pending; New
  pairing code works. On Windows, the builder reaches `localhost:8422`, and
  `JUKAHUB_LIVE_LAN=1` opens the LAN.
- **File transfer:** With Windows Explorer and FileZilla, sign in to FTP as
  `juka`, list folders, upload into a share and confirm `Roms/Ports` is refused.
  Idle and network changes stop FTP with a toast. When started before Wi-Fi on a
  cold boot, it stays up through network time correction and stops 15 minutes
  after last use. Check SFTP's card root and “Share whole system…” separately.
- **Input and layout:** On a Brick's 1024×768 canvas, check the date/time picker
  and first-run Wi-Fi and time-zone buttons. On a Smart Pro and Brick, the
  Controller test lights X for the printed X; disabling **Swap X and Y** restores
  the old mapping. Check the phone remote's X/Y, charging bolt on plug/unplug,
  volume button and card with pad and USB keyboard (wheel on Windows), the Home
  pairing QR preview and restored backlight, and the PS Remote Play pairing
  keyboard with pad and USB keyboard.
- **Windows launchers:** Launch `.bat` files and ROM names containing `&`, spaces
  or parentheses, and check that `%` is refused.
- **CrossMix games:** PSP and NDS show Available with the scripts named by
  `config.json` (`ppsspp_*.sh`, `drastic.sh`). Launch both from the Games library;
  CrossMix's `common_launcher.sh` receives an absolute ROM path. LAN play finds
  `ra64.trimui` and starts RetroArch with its own config. Stick Calibration
  edits the played PPSSPP build's ini; Save Manager lists saves under
  `Emus/PSP/PPSSPP_<version>/`.
- **Brick Pro:** With CrossMix, launch a PSP and a RetroArch game from Games.
  On failure, the launch card appears promptly with the script tail, signal and
  free memory; `errors.txt` records the start and end lines.
- **JavaScript:** On Smart Pro and Brick, check pages built by scripts, including
  a framework app, jQuery site and lazy images. Turning JavaScript off and
  pressing Reload shows the server's page. A public page cannot fetch from the
  LAN and the debug log names the refusal; `JUKAHUB_LOG_LEVEL=debug` writes one
  `scripts on …` line per page.
