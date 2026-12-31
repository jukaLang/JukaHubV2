# How well GameCube, Wii, Nintendo 3DS, PlayStation 2 and Xbox games run

This is the open record of how well games for the five heaviest consoles are
expected to run in JukaHub, what that is based on, and what was not tested. It
ships in the app (the game page's **More → How well it runs** row), as
[`console-support.json`](../console-support.json), and in the compatibility
panel. The machine source is
[`player/console_support.json`](../player/console_support.json), updated
2026-12-30.

These are hardware expectations for this chip, not a promise for every game. A
game can run better or worse than its console's tier. A community game report,
where a pack has one, wins over the hardware tier.

## How to read the tiers

| Tier | What it means |
| --- | --- |
| **SOLID** | Runs at full speed. |
| **MIXED** | Game-dependent: some games hold full speed, others do not. |
| **HEAVY** | Mostly below full speed. |
| **POOR** | Games do not reach playable speed. |
| **EXPERIMENTAL** | Many games do not boot, and those that do often run slowly. |

A133P is the chip in the Smart Pro, Brick, Brick Pro and Hammer. A523 is the
Smart Pro S. A PC shows the A133P baseline in the compatibility panel.

## The record

| Console | Chip | Emulator | Tier | What it does in practice | Basis | Still untested |
| --- | --- | --- | --- | --- | --- | --- |
| **GameCube** | A133P | Dolphin | HEAVY | Most games run at half speed or less. | Hardware expectation; a Smart Pro user report of about 1.87 FPS in one intro (from the project notes); an x86 host benchmark of about 27 FPS on llvmpipe that does not predict handheld speed. | No full game-by-game handheld record. Frame pacing, sound, boot time and stability were not recorded for most games. |
| **GameCube** | A523 | Dolphin | MIXED | Lighter games run at or near full speed; heavy 3D runs well below it. | Hardware expectation for the Smart Pro S. No measured Smart Pro S frame counts are on record. | Which games count as light is not listed; frame pacing, sound and stability were not recorded. |
| **Wii** | A133P | Dolphin | POOR | Games do not reach playable speed. | Hardware expectation: Wii games are heavier than GameCube games and the A133P cannot keep up. No measured handheld frame counts are on record. | No game-by-game results; which games boot and how slow they run were not recorded. |
| **Wii** | A523 | Dolphin | HEAVY | Only a few games reach playable speed. | Hardware expectation for the Smart Pro S. No measured Smart Pro S frame counts are on record. | The few games that may play are not listed; frame pacing, sound and stability were not recorded. |
| **Nintendo 3DS** | A133P | Pocket Native | MIXED | The tested games (Pokémon Omega Ruby and Alpha Sapphire, Animal Crossing: New Leaf, Mario Kart 7) run at or near full speed; heavy 3D runs below it, and a game nobody has tried may not boot. | Pocket Native's own compatibility work: its handhelds table names the TrimUI Brick, Brick Pro and Smart Pro as played by testers, and its game list names the tested and playable titles. No measured handheld frame counts are on record. Azahar's libretro core, which a player installs by hand, reaches playable speed only on the lightest games. | No game-by-game speed, sound or stability record on a JukaHub handheld. Which heavy 3D games stay playable is not listed; battery drain was not recorded. |
| **Nintendo 3DS** | A523 | Pocket Native | MIXED | The tested games run at or near full speed; heavy 3D runs below it, and a game nobody has tried may not boot. | Hardware expectation for the Smart Pro S's faster chip and extra cores, beside Pocket Native's own compatibility work. No measured Smart Pro S frame counts are on record. | No game-by-game speed, sound or stability record on a Smart Pro S. Which heavy 3D games stay playable is not listed. |
| **PlayStation 2** | A133P | ARMSX2 | MIXED | Light games (2D, menus, simple 3D) run at or near full speed; most 3D games run well below it. | Hardware expectation based on ARMSX2's needs and the A133P's cores and RAM. No measured handheld frame counts are on record. | No game-by-game list of which 3D games stay fast; frame pacing, sound and stability were not recorded. |
| **PlayStation 2** | A523 | ARMSX2 | MIXED | Light games run at or near full speed; most 3D games run well below it, a little better than on the A133P. | Hardware expectation for the Smart Pro S. No measured Smart Pro S frame counts are on record. | No game-by-game list; frame pacing, sound and stability were not recorded. |
| **Xbox** | A133P | hakuX | EXPERIMENTAL | Many games do not boot, and those that do often run slowly. | hakuX is an experimental port on a 1 GB, four-core handheld. No handheld boot list or frame counts are on record. On a PC, xemu runs far more games. | Which games boot, which run at playable speed and how stable they are are not recorded. Use xemu on a PC for games that fail here. |
| **Xbox** | A523 | hakuX | EXPERIMENTAL | Many games do not boot, and those that do often run slowly. | hakuX is experimental and JukaHub only sets it up on the Smart Pro today. No Smart Pro S boot list or frame counts are on record. On a PC, xemu runs far more games. | Not tested on a Smart Pro S; boot list, speed and stability are not recorded. |

## Faster loading for these consoles

**Settings → Games & emulators → Faster game loading** (`fastGameLoad`,
default on) helps the wait before play:

* **GameCube and Wii (Dolphin):** fast disc speed, the GameCube boot animation
  skipped, and a Wii disc boots the game and not the Wii menu. These write at
  every launch, including Dolphin's own speed level.
* **PlayStation 2 (ARMSX2):** fast boot, so the BIOS intro is skipped.
* **All five:** the warm-up reads the start of a disc image larger than 64 MB
  into memory ahead of time: 48 MB normally, 128 MB when at least 600 MB is
  free. Xbox is read this way too, but hakuX exposes no loading setting JukaHub
  can write.

## Keeping this record honest

* Only a real handheld run changes a tier or adds a measured frame count.
* A hardware expectation stays labelled as an expectation until games are
  measured on that chip.
* A host benchmark (such as `docs/DOLPHIN_BENCH.md`) is never shown as a
  handheld result.
* The tiers are checked against the compatibility panel by
  `TestConsoleSupportTiersMatchCompat`; update `player/console_support.json`
  and `console-support.json` together.
