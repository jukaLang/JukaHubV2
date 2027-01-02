# What Android apps JukaHub can actually run

This is the open record of Android apps that JukaHub actually tried, and what
happened. It is not a promise that another APK will run. The same record ships
in the app (**APK Store → Runtime → What was actually tested**), on each matching
Store title, and as [`apk-support.json`](../apk-support.json). The machine
source is [`player/apkstore_support.json`](../player/apkstore_support.json),
updated 2027-01-01.

## How to read the levels

| Level | What it means |
| --- | --- |
| **Played on a Smart Pro** | Used on a TrimUI Smart Pro with the AndroidRT build shipped with JukaHub. |
| **Started on a test host only** | Launched under AndroidRT on a PC (cross-built runtime, qemu-aarch64) and presented frames to a null graphics driver. No screen, controls or sound were verified. |
| **Checked only** | The APK or a test harness was inspected. It was not launched as an app. |
| **Listed only** | Shown in the Store for reference. No APK has been inspected or run for that entry. |
| **Known blocker** | A missing feature or hardware requirement stops it today. |

## Played on a Smart Pro (1)

| App | What was seen | Still untested |
| --- | --- | --- |
| **Penguin Dash** (`com.anathemasit.penguindash`) | Played on a TrimUI Smart Pro with AndroidRT: A enters the menus, the left stick steers, X jumps and B returns to JukaHub. | Sound and controllers other than the built-in pad. |

## Started on a test host only (12)

These titles opened a 1280×720 window and presented frames under AndroidRT on a
PC test host. The graphics driver was a null or mock one. Nobody has seen them
on a handheld screen or tested their controls or sound.

| App | Frames seen | Limits |
| --- | --- | --- |
| **Astro Strike** (`com.astrostrike.game`) | Godot runner: 5- and 30-frame runs exited 0 and delivered BUTTON_A input | Mock EGL/GLES driver; screen, controls, sound and handheld run |
| **SuperTuxKart (Android)** (`org.supertuxkart.stk`) | 25,080 frames in 240 s, no crash | Screen, touch, sound, handheld run |
| **Aerofoil (Glider PRO)** | 1,140 frames in 40 s, no crash | Screen, controls, sound, handheld run |
| **FlappyBird (native C)** | 596,340 frames in 25 s, no undefined symbols | Screen, controls, sound, handheld run |
| **Sonic Robo Blast 2** (`org.stjr.srb2`) | 1,500 frames in 90 s, no crash | 20 GL ES 1.1/OES calls answered zero; screen, controls, sound, handheld run |
| **Cataclysm: Dark Days Ahead** (`com.cleverraven.cataclysmdda.experimental`) | 1,140 frames in 90 s, no crash | 20 GL ES 1.1/OES calls answered zero; screen, controls, sound, handheld run |
| **Freeminer** (`org.freeminer.freeminer`) | 3,120 frames in 120 s, no crash | 20 GL ES 1.1/OES calls answered zero; screen, controls, sound, handheld run |
| **SuperTux** (`org.lethargik.supertux2`) | 2,940 frames in 150 s, no crash | Screen, controls, sound, handheld run |
| **Luanti (Minetest)** (`net.minetest.minetest`) | 1,920 frames in 40 s, no crash | 20 GL ES 1.1/OES calls answered zero; screen, controls, sound, handheld run |
| **OpenSweeper** (`com.dannyheskett.opensweeper`) | 2,220 frames in 40 s, no undefined symbols | Screen, controls, sound, handheld run |
| **Java and Kotlin activities** (category) | Host loader tests started Java activities, inflated XML layouts and drew their views at 60 fps. | No third-party Java or Kotlin app has been confirmed on a Smart Pro. Leanback TV apps, MediaCodec video and engines without a native runner still stop. |
| **Godot games** (category) | The Godot runner drove `libgodot_android.so`'s GodotLib natives for Astro Strike on a PC test host. | No Godot title has been run on a Smart Pro; graphics, sound and real controls were not verified. |

## Checked only — not run as an app (5)

| App | What was checked | Limits |
| --- | --- | --- |
| **Glory of Rome** (`com.danheskett.gloryofrome`) | ARM64 APK exports a NativeActivity entry and uses GLES2 and OpenSL ES. | Never launched; menus, controls, graphics, sound need a test. |
| **Cedinia file finder** (`io.github.qarmin.cedinia`) | ARM64 NativeActivity app with no Java code. | Touch UI, broad storage access and permissions are untested; AndroidRT has no Android permission system. |
| **Minecraft: Bedrock Edition** (`com.mojang.minecraftpe`) | AndroidRT ships a class pack and GameActivity support for the modern mcpelauncher-derived JNI surface; licence, store and Xbox checks answer unavailable. | Nobody has run a Minecraft APK on a handheld; needs GLES 3.0 and most of 1 GB RAM. |
| **Heroes of Might and Magic III (VCMI)** (`is.xyz.vcmi`) | ARM64 APK and launcher inspected; needs your own game data. | Never launched; controls, graphics, sound need a test. |
| **GameMaker games** (category) | A host harness with fake SDL/EGL drove the gamerunner loop, called libyoyo's RunnerJNILib natives directly and delivered pad, touch and axis events. | No real GameMaker title was loaded or seen in game. |

## Listed only — not tested (7)

OpenLara, NetHack-Android, Caesar III (julius), Black & White (openblack),
Jazz Jackrabbit (openjazz), System Shock (system-shock-android) and
Prehistorik 2 appear in the Store for reference. No APK has been inspected or
run by JukaHub for these entries. System Shock's upstream project reports a
test on a Retroid Pocket 5, not on a Smart Pro.

## Known blockers (10)

| App | Blocker | Route that works |
| --- | --- | --- |
| **SmartTube (Android TV)** | Not usable. A PC host loader test of SmartTube 32.97 on 2026-12-19 started BrowseActivity and drew a partial frame, but header rows, network content and video did not work. Leanback UI, YouTube access and MediaCodec video are missing. | JukaHub's Media screen for YouTube, or a full Android firmware / Android Translation Layer. |
| **Reset Generation Revived** | Needs Android AAudio, which AndroidRT does not provide. | Android device, or AAudio support in AndroidRT. |
| **ReChan** | Starts in a Java setup screen that imports a game disc. | Android device with your own supported disc image. |
| **Horizon (Minecraft Java client)** | Needs AAudio and about 2.2 GB RAM in a world; the Smart Pro has 1 GB. | A device with enough memory and the required resources. |
| **Downhill Revived (Android)** | SDL Java activity, needs Vulkan and at least 4 GB RAM. | A supported Android phone or tablet with your own disc. |
| **Terraria (mobile edition)** | C#/.NET on Mono inside a Java app; no Mono/.NET runtime. | Terraria PC through the PortMaster route. |
| **Unity games** | UnityPlayerActivity needs a Unity Java/GL surface bridge. | Linux builds through PortMaster where they exist. |
| **LÖVE games** | LÖVE for Android is a Java app around the `.love` file; AndroidRT has no LÖVE runner or View/GL bridge. | `.love` files through LÖVE for Linux (PortMaster) or a Linux build. |
| **Movie and TV streaming apps** | Java/Qt apps over Android's media framework; no MediaCodec decoder. | Media › Movies & TV. |
| **F-Droid Android client** | No NativeActivity/GameActivity entry and needs Android's package manager. | JukaHub's F-Droid tab. |

## Keeping this record honest

* Only a real handheld run changes an entry to **Played on a Smart Pro**.
* A host test reports frames presented and the graphics driver used; it never
  claims pixels were seen on a screen.
* A test harness with fake libraries is **Checked only**.
* Adding a title to the Store does not change its level; new titles start as
  **Listed only** until an APK is inspected or run.
* Update both `player/apkstore_support.json` and the public
  `apk-support.json` together; the test
  `TestApkStoreSupportRecordIsValid` checks that they match and that the
  evidence levels stay complete.
