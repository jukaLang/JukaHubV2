# JukaLand

JukaLand is the small block-building game that ships inside JukaHub: a side-on
world of grass, stone, caves and ore that you walk around, dig into and build
on. It is also what the browser shows when a page will not load, so there is
something to do while the Wi-Fi comes back.

- **The world** is a 160 × 64 tile world generated from a seed and saved in
  `jukauser.json` as you play (every few seconds after a change, when you leave
  the screen, and when the app shuts down).
- **Several worlds.** **Start → Worlds…** lists the last five worlds you left
  behind; **New world** puts the world you are in there first, so a new world
  never costs an old build. Pick one to switch to: the world you leave takes
  its place in the archive, so both stay. The archive is saved in
  `jukauser.json` as `jukalandArchive`.
- **Building is creative** — every block is always available — so the game is
  about what you make, not about grinding for it. Building reaches farther than
  mining, so walls and floors can be laid from a distance. **V** (or
  **Start → Tools… → Build brush**) cycles the building brush: **Single block**
  places one block, **Line** draws a straight line and **Rectangle fill** fills
  a whole box. Line and rectangle use two Build presses — the first sets one
  end or corner, the second builds — and a ghost preview shows the cells before
  the second press. **V** also clears a pending first point when it changes the
  brush. The hotbar has ten slots;
  **Blocks…** (R3, Q, or Start → Blocks…) shows all thirty-seven placeable
  blocks (grass, dirt, stone, cobblestone, mossy cobble, sand, sandstone,
  gravel, snow, ice, planks, log, tree, leaves, brick, glass, bookshelf,
  ladder, flower, cactus, stone bricks, dungeon brick, pillar, wood door,
  fence, carpet, crate, TNT, spike trap, bounce block, cloud, torch, lamp and
  the four ores) and puts the one
  you pick into the selected hotbar slot. The hotbar is saved with the world.
- **Adventure.** Every world has a few small cabins on the surface, hidden
  chests on cave floors and up to two underground dungeons. A dungeon starts
  at a brick arch with a lamp on the grass: a ladder shaft leads down to a lit
  hall, two side rooms and three chests. Break a chest to open it, and it mends
  a heart; a dungeon chest also gives a diamond and shows a diamond burst.
  Spike traps guard the corridors and side rooms: standing on one takes a
  heart and knocks the player back, and mining the trap disarms it. Dungeon
  skeletons shamble after the player with a rusty blade; landing on one
  scatters its bones, and a skeleton fades away once the player leaves the
  dungeon.
  The top-left corner
  shows the player's five hearts, the ores mined and the chests opened. By day
  bunnies hop over the grass; caves and dungeons have fluttering bats; at night
  slimes bounce after the player. A slime
  that touches the player takes a heart and knocks them back, and landing on a
  slime pops it and mends a heart. At zero hearts the player faints and wakes
  at the spawn point with the world intact. Hearts come back on their own after
  a quiet spell.
  Up to two sky islands float high above the hills. Each has a long ladder down
  to the ground, a lamp, flowers and a chest; a sky chest gives a diamond.
- **Blocks that do something.** Ice is slippery — a player slides across it and
  takes a moment to stop. A ladder holds a player who touches it: holding jump
  climbs up, and letting go slides down slowly. Lamps light the dark around
  them like torches, but with a wider glow. TNT is a block you place and then
  break: the blast breaks nearby breakable blocks (not chests, water or
  bedrock) and knocks the player back if they stand too close; undo takes the
  changes back one cell at a time. Gravel, sandstone, mossy cobble and
  frozen lakes follow the seed: sandstone sits under desert sand, gravel
  pockets hide in the stone, mossy cobble lines caves, and a cold valley's lake
  freezes over. A Bounce Block throws a player who lands on it about five tiles
  high, so it is a quick lift to a roof or a sky island. Cloud is a soft,
  see-through block that makes floating roofs and bright decorations.
- **Juka AI Builder.** **Start → Tools… → AI Builder…** lets you describe a
  small build, such as a cozy wooden cabin, a stone tower, a flower garden, a
  sandstone pyramid, a shrine or a wall. Tap **Ask** to type a
  request, or pick one of the four idea rows; Juka AI designs it and builds it
  on flat dry ground near the player, a few tiles away. It uses your chosen AI
  provider when a key is set and the device is online, the built-in builder
  offline, and the installed offline model for freer requests; TNT is never
  placed. The build goes through normal edits, so it is saved and undo takes
  the whole build back too. A joiner cannot use the AI Builder.
- **Creative tools.** **Start → Tools…** offers tools that act at once, a
  brush switch and a treasure compass: **Build brush** cycles Single block,
  Line and Rectangle fill; **Pick aimed block** copies the block you are aiming
  at, if it is in reach and one you can build with, into the selected hotbar
  slot (**G** or a middle mouse click does the same); **Nearest treasure**
  shows how many tiles east or west and above or below the nearest unopened
  chest is; **Switch day and night** moves the clock to the next night or
  morning (**N** does the same); and **Return to spawn** puts you back where
  you started.
- **Undo and redo.** Ctrl+Z takes back your last block change and Ctrl+Y (or
  Ctrl+Shift+Z) puts it back again — up to 256 changes. **Start → Undo last
  change** and **Redo last change** do the same on a pad. Undo works alone and
  as host; a joiner's screen world belongs to the host, so it is refused there.
- **Day and night.** Every world runs a ten-minute cycle of sunrise, day,
  sundown and night; a new world opens at the peak of sunrise. The day is
  about five minutes of full light; sundown lasts about a minute and a half
  from 5:00, night about two minutes, and sunrise about a minute and a half
  before the day begins again. A toast says "Sundown" and "Sunrise" when
  each phase begins. The sun rises orange and large from a warm peach
  horizon, turns pale red and violet at sundown, and gives way to stars and
  the moon at night. Bats, slimes and lamps follow the dark. **N** or
  **Start → Tools… → Switch day and night** jumps to the middle of sundown
  or to the next sunrise.
- **Weather.** Each day of a world's clock picks clear sky, rain or snow from
  the world's seed, fading in and out over the first and last minutes of the
  day. Rain streaks and snowflakes are drawn over the world and the sky darkens
  under them; the weather never changes blocks or saves.
- **A session** shares the host's world with up to seven friends — on the same
  Wi-Fi, or from anywhere through a small relay — with block changes and
  positions live, and a chat that can also reach the JukaHub Discord channel.
  If the connection drops, a toast says so and the session sheet shows the
  error. A joiner can pick **Reconnect** to join the same session again.
  Block and chat sends retry briefly after a short drop, and a block send that
  still fails asks for the world again so both sides stay in step.
  What a player says also shows in a small bubble above their character for
  a few seconds.

## Controls

<p align="center">
  <img src="assets/controls.svg" width="960" alt="Control cheat sheet">
</p>

| Button | Action |
|---|---|
| D-pad | Move |
| A | Jump |
| Y | Mine the aimed block |
| X | Build with the selected block or brush |
| L1 / R1 | Previous / next block |
| Up / Down | Aim up and down the dial around you |
| Left / Right | Turn around |
| Left stick | Walk; click to put the aim dial back |
| Right stick | Move the aim cursor freely |
| **L2** (tap) | Chat: opens the virtual keyboard on a message |
| **L2** (hold) | Hide or show the chat feed |
| **R2** | The session sheet: host, join, chat |
| **R3** (right stick click) | Blocks sheet: pick any block for the selected hotbar slot |
| Start | Pause sheet (Resume, Multiplayer, New world, Worlds…, Blocks…, Undo, Redo, Tools…, Chat, Voice chat, Leave) |
| B | Leave JukaLand |

| Key | Action |
|---|---|
| A / D, Left / Right | Walk |
| Space / W | Jump |
| F | Mine |
| E | Build |
| 1–0 | Pick a block |
| Up / Down | Aim |
| Z / C | Previous / next block |
| Q | Blocks sheet: all placeable blocks |
| **G** | Pick the aimed block into the selected hotbar slot |
| **V** | Cycle the building brush: Single block, Line, Rectangle fill |
| **N** | Switch between day and night |
| Ctrl+Z / Ctrl+Y | Undo / redo (Ctrl+Shift+Z also redoes) |
| Tab | Mine / Build for the mouse's left button |
| **T** | Session chat (the keyboard, without opening a sheet) |
| **H** | Hide or show the chat feed |
| **M** | Session sheet |
| P | Pause |
| Esc | Leave |

With a mouse or a finger: hovering aims, a left press mines (or builds while
the **Build** switch is on), a right press builds, a middle press picks the
aimed block, and a press out of reach walks the character there and jumps the
steps on the way. A building brush builds on the same press: Line and Rectangle
fill wait for the second press at the other end or corner. The hotbar and the
Mine / Build switch answer their own taps.

Digging, building and finding ore each have a sound of their own — an earthy
thunk, a wooden tap and a two-note chime — rather than borrowing the menu's
clicks. They follow the app's interface-sound switch and volume, and Quiet Mode
silences them like everything else.

## The shared world online

When JukaHub can reach the community service, JukaLand opens the **shared
world** — the oldest row of `jukaland_worlds` (seed `1` when the table is
empty) — so every player lands in the same place and sees the same builds.
Everyone in it opens one live channel on Supabase Realtime, so players walk
beside each other with their movement arriving as it happens (about twenty
updates a second while moving, smoothed between frames), block changes show
up at once, and other people are drawn with their name above them even
without hosting a session. The top-right corner carries the shared world's
count (`Shared world · 3 in the world`), and the chat names how many players
are there when you join, then announces each player arriving or leaving.
Each player's position and facing are also kept in `jukaland_players` and
block changes in `jukaland_blocks`; those REST tables are polled as the
fallback when the live channel cannot connect. The shared world also has one
chat: a line typed in the game reaches every player in the world, in the
corner feed and in the chat box, and shows in a bubble above its speaker,
without hosting or joining a session. Chat lines are carried by the live
channel and stored in `jukaland_chat` when that table exists (the live
project does not have it yet, so chat is live-only there). A player whose
device has gone quiet for twelve seconds drops out of the REST roster. The
shared world's day and night follows the clock, so everyone sees the same
dusk and weather.

If the service cannot be reached, JukaLand keeps playing the world on this
device as before and keeps trying in the background. Block edits made while the
service is away are kept and uploaded when it comes back, so a short drop does
not leave a build out of everyone else's world. While the shared world is
active, **New world** and **Worlds…** stay put so this device stays in step
with everyone else; offline they work as they always did.

## Multiplayer: one world, several players

*For now there is a single world per host.* Hosting shares the world you are
already in — the same world you dig in alone, saved to the same card — and
every friend who joins lands in it.

**Host.** **Start → Multiplayer → Host a session** (or **R2**, **M**). The
panel shows the invite: the device's address and a five-character code, such as
`192.168.1.42:8320 H7KQ2`. Socket addresses are resolved on the LAN; nothing is
uploaded anywhere and no account is needed.

While the session is up, the world's top-right corner carries the chip —
`H7KQ2 · 3 in the world` while hosting (the code, so it can be read out
mid-dig), `In Alex's deck · 3 in the world` while joined, and nothing while
playing alone — so whether the session is still up is never a guess. A host on
their own reads `H7KQ2 · waiting for friends`, the same words as the sheet's
hint: the count is named in one place, so the two cannot disagree. A long
device name ellipsizes to the chip instead of running off the world, the chip
never starts off the world's edge on a narrow page, and the ore chips
underneath move down by its height so the two never share a line.

**Join.** Open the same panel on the other handheld. Sessions on the same Wi-Fi
are listed under the host's name with how many people are in the world, and
**A** joins one. **Join with a code** types an address and code instead, for a
network where broadcasts are filtered; a bare five-character code is looked up
among the sessions nearby.

**Getting back in.** The panel remembers the last session this device joined: a
**Join again** row carries its address and code and joins it with one press,
even after a restart. A join that does not work says why — nothing listening at
that address, the host did not answer, no session with that code — and leaves a
**Try again** row holding the invite that failed, so the address never has to be
typed twice.

Each row draws its value — the address and code, or a nearby room's name and
count — whole at the right edge and gives the label only the room left beside
it, at every row height, so no card size cuts the code; every row in one card
sits in the same row layout, so a card never mixes a left label with a centred
one. The invite `192.168.1.42:8320 H7KQ2` draws 212 px in a 592 px row at
1280×720 and in a 560 px row at 640×480, the longest invite the sheet ships —
`fe80::8c2d:71ff:fe13:9a4b:8320 K7QXZ` — holds its 329 px whole, and a long
label becomes `Restore the world you were playing…` beside the whole address.

**What is shared.**

- **Blocks.** Your press is applied at once and sent to the host; the host checks
  that your character could reach the block, applies it and numbers it, and
  every device applies it in the same order. Bedrock cannot be broken and no one
  may place it. A block the host refuses (two people reaching for the same cell,
  a character that has moved on) makes the joiner load the world again, so no
  one drifts.
- **Positions.** Everyone's character is drawn in their own colour with their
  name above it. People who have gone quiet for twelve seconds drop out of the
  world and the player count.
- **The clock.** The host's day and night is the session's, so everyone sees the
  same dusk.
- **Coming and going.** A friend walking in gets a soft two-note ping from the
  game's own sound family (so the interface-sounds switch, the volume and Quiet
  Mode govern it) and a `Session: … joined the world` line in the feed. Leaving
  adds a quiet line and no sound at all.

**Leaving.** **Leave the session** puts your own world back exactly as you left
it — joining never overwrites your world — and a host who stops hosting keeps
the world, including the blocks friends placed in it.

A session ends when the game is left (B, the header's Back pill, the Start
menu, or navigating away from the browser's offline card). The LAN listener is
plain HTTP guarded by the code and a random member ID, and it is not built to be
exposed to the internet: for another home, use the relay below rather than a
port forward.

## Multiplayer over the internet

Two handhelds on one Wi-Fi talk directly. Two handhelds in different homes
cannot: neither has a public address, and home routers refuse incoming
connections. An **internet session** goes through a *relay* — one HTTPS address
both devices can reach — so every connection is outgoing on both sides and
nothing has to be opened on a router.

The session itself does not change. A relay host keeps the room it already has
(same five-character code, same rules for edits, presence and chat) and keeps a
long-poll open with the relay; the relay hands it each request a friend makes
through `POST /v1/rooms/<code>/call`, the host answers it through its own session
handler, and the answer is carried back. The relay never reads a world or a
message: it moves a method, a path and a body, and it forgets a room thirty
minutes after the host stops calling.

**Nothing to set up: the host runs the relay.** Where Tailscale is signed in,
the session sheet offers **Host over the internet**. The hosting device then
runs the relay itself, on loopback, and publishes it with the Tailscale Funnel
that Screen Share's internet link already uses; the invite carries its address
as well as the code:

```
https://my-deck.tailnet-name.ts.net H7KQ2
```

The friend types that into **Join with a code** and needs no relay setting, no
account and no server of their own. The funnel is a public door, so it closes
when the session ends or hosting stops. Its first use needs Tailscale signed in
and Funnel allowed in the Tailscale admin console, the same two switches Screen
Share's internet link asks for; when Tailscale refuses, the app shows the admin
link it printed. The funnel serves one address on port 443, so a session and
Screen Share's public link do not run at the same time.

**Your own relay, if you run one:** *Session sheet → **Play over the
internet***, and type the relay's address (`https://relay.example.com`). The
address is stored in `jukauser.json` as `variables.custom.jlandRelay`, and
`JUKAHUB_JLAND_RELAY` works too (the setting wins). With a relay set, **Host on
the internet** registers the room there and the invite is just the code (there is
no address to read out); **Join with a code** on the other device looks that code
up at the relay instead of scanning the Wi-Fi. With no relay set, everything is
exactly as it was: the LAN listener, discovery and the address-and-code invite.

**Run the relay** — a small Go program in this repository, `cmd/jlandrelay`,
with no database and no account:

```sh
go run ./cmd/jlandrelay -addr :8325
```

Put it behind HTTPS (a reverse proxy, or its own certificate) on any VPS or free
host, and give both devices that address. Plain `http://` is accepted only for a
loopback or LAN address, because a session over the internet carries where
everyone is and what they say. The relay needs no storage: rooms live in memory
and expire.

A session still needs the host online — there is no server-side world.

| Variable | Effect |
|---|---|
| `JUKAHUB_JLAND_PORT` | Session port (default `8320`) |
| `JUKAHUB_JLAND_DISCOVERY_PORT` | UDP port hosts answer scans on (default the session port + 1) |

## Chat

JukaLand's chat is the session's chat, and it can also be the JukaHub Discord
channel: the app already ships a Community channel for the **Chat** screen, so
the same conversation can be used in game. A **Send to** row (and **Y**) picks
where the next message goes: **General chat** posts to Discord as well, while
**JukaLand only** keeps it among the players in JukaLand and never posts it to
the normal chat.

- **T** (or **L2**, a tap) opens the full chat box: an opaque window over the
  world with the recent conversation, scrolled with **L1/R1** (or Page Up/Down,
  or the mouse wheel),
  and **Say something…** to open the keyboard, **Send to: General chat** /
  **Send to: JukaLand only** to choose the destination, a quick phrase a pad can
  send with one press, and the **Discord chat** row in a session. **Y** switches
  the destination from anywhere in the box. The box shows the whole recent
  Discord community log even with no session running; in a session it also
  shows the session chat, with the sender's own Discord copies marked
  `(sending…)` or `(not sent)`. The **Chat** row on the session sheet and
  **Start → Chat** on the pause sheet open the same box; closing it from the
  pause sheet returns to the pause sheet.
- **Voice chat** on the pause sheet (**Start → Voice chat**) joins the
  community voice room from inside the world, without leaving JukaLand or the
  session. While a call is live the row shows its state and people
  ("Connected · 2 people · A mutes", "Muted", "Connecting…", "No microphone ·
  A retries"); **A** mutes or unmutes the call. The call keeps running when
  the game is left, and the **Chat** screen's **Voice** tab has the room's
  controls.
- **Discord chat: On** (the default) reads the community channel and shows what
  it says back in the world, marked with `#`. With **Send to: General chat**
  it also posts what you say there; **Send to: JukaLand only** never posts to
  Discord, even with this switch on, and the line stays in the session (or the
  shared world). Turn **Discord chat** off to stop reading and posting there
  altogether.
- With no session or shared world running, **JukaLand only** has no one to send
  to and says so; switch back to **General chat** to post to the community
  channel alone.
- Messages are capped at 120 characters, control characters are stripped, and
  one player may send at most one message every 0.6 seconds.
- The last few lines stay in the corner of the world the whole time a session is
  up, on opaque chips — they used to fade out twenty seconds after the last
  line, so a friend's message could land on a screen with nothing on it. **Hold
  L2** (or press **H**) to hide the feed; hold it again to bring it back, and a
  tap to chat always shows it. While it is hidden a small `Chat hidden · hold
  L2` chip says so.
- Saying something never waits for Discord. The line is in the world at once
  and the channel's copy is queued behind it, so the corner feed shows it as
  `(sending…)` until Discord takes it and `(not sent)` if it does not. A post
  that times out, is rate-limited (429) or gets a server error keeps its place
  and is tried a few times with a growing wait; after that the line says it was
  not sent and stays in the session. With no network it simply waits in the
  Chat screen's queue, as a message typed there does.
- The switch governs everything that has not reached Discord yet: turning it
  off stops new in-game lines being posted and stops reading the channel, and a
  line still in the queue — or waiting out a rate limit — is held, still shown
  as `(sending…)`, rather than posted or marked unsent. Turn it back on and the
  held line is posted once. Only a post already on the wire when the switch
  goes off is allowed to finish.
- A line that was not sent can be posted again without retyping it: the chat
  sheet grows a **Retry: …** row that names the line, queues it afresh and
  wakes the sender.
- Everything drawn is folded the same way, whichever way it arrived — a friend's
  line from the session, or a message from the channel. A line break becomes a
  space, control characters are dropped, and a long message is cut to 120
  characters, so a wall of text cannot push the corner feed or the sheet's rows
  across the HUD. Sender names are cut to 24.

Nothing about the chat needs a Discord account: the channel is the same one the
**Chat** screen uses, and if it cannot be reached a message waits in the Chat
tab's queue (marked *Pending*) and goes out when it can, exactly as a message
typed on that screen would.

A screenshot taken in JukaLand is shared the same way: it is saved exactly as
every other JukaHub screenshot is, and once it is saved the same PNG is posted
to the community chat with the caption "JukaLand screenshot", so it reaches
the Discord channel too. Offline it waits in the Chat tab as pending. A
screenshot taken anywhere else is only saved, as it always was.

## How a frame is drawn

The tiles are 16-pixel pixel art painted by code into one small atlas texture
(no image files to ship) and scaled by whole multiples so they stay crisp. A
frame is the sky with its day/night colours, the tiles, the players, water over
them, a darkness pass that turns caves and nights dark and torches into light,
the aim cursor, break particles, the hotbar and — while a session is up — its
chip in the top-right corner.

The darkness pass used to ask every visible cell about every light — 40 × 20
cells times every torch, each with a square root — which is the pass that got
slow once a world had torches in it. It now builds a light map once a frame:
each torch walks its own radius into a reused buffer and every other cell is
just the sky's arithmetic. Blocks over dry ground also skip the second pass that
puts water over the players. Both are measured in `player/jland_perf_test.go`
(`go test -bench JlandLightPass ./player`) and the light map is checked cell by
cell against the old formula, so the picture does not change.

## Files

| File | What it is |
|---|---|
| `player/jland_world.go` | the world, its generator, physics, lighting and save format — no SDL |
| `player/jland_render.go` | the atlas and everything drawn |
| `player/jland_input.go` | the session (input, camera, autosave) |
| `player/jland_ai.go` | the Juka AI Builder: prompt, plan parsing, site picker and build shapes |
| `player/jland_net.go` | the session's rules: players, the numbered edit log, chat |
| `player/jland_transport.go` | the LAN server, client and discovery |
| `player/jland_relay.go` | internet sessions: the relay client, the host's tunnel, the setting |
| `player/internal/jlandrelay/relay.go` | the relay itself (rooms and its HTTP API) |
| `player/cmd/jlandrelay/` | the relay's `main`: run it anywhere both players can reach |
| `player/jland_session.go` | the live session: polling, applying, the Discord mirror |
| `player/jland_session_ui.go` | the session and chat sheets, and their keyboard |
| `player/jland_supabase.go` | the shared online world: world discovery, block sync and player presence |
| `player/jukaland.go` | the JukaLand screen and its pause sheet |
| `player/jland_shotshare.go` | sharing a JukaLand screenshot to the community chat once it is saved |
