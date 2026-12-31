# Wi-Fi network picker

JukaHub can scan, join and manage Wi-Fi networks without leaving the app. The
stock firmware's Wi-Fi screen is a separate application; some images ship
without one at all, and a handheld that boots straight into JukaHub otherwise
has no way to enter a new password when it moves to another network.

## Opening it

| From | How |
|------|-----|
| Status bar | tap the signal meter at the top right (Home and every scene) |
| D-pad | **Up** into the top bar, then **Left** onto the meter (on Home: **Up** from Settings reaches the clock, **Left** walks the weather chip and the meter); **A** opens the picker |
| Quick Settings | **Start → Quick Settings**, highlight **Wi-Fi Networks**, press **A** |
| Hardware scene | **Settings → Hardware → Wi-Fi** (the button is added in memory; the config file is not changed) |
| Config trigger | a button with `"trigger": "wifi_open"` on any scene |

The meter's tap target is deliberately larger than the bars it draws (it spans
the height of the top bar and extends into the empty space to its left), because
the icon itself is smaller than a fingertip.

## What the meter means

The corner shows three states, and only one of them is a signal strength:

| Corner | State |
|--------|-------|
| Four solid bars, green to red | a measured strength: the kernel's link quality from `/proc/net/wireless`, or the supplicant's RSSI from `wpa_cli signal_poll` when that table is missing |
| Four hollow bars outlined in the accent | the interface is up and neither source reports a number; connected, strength unknown |
| Hollow bars with a slash | no wireless link at all |

The slash is deliberate. An empty four-bar meter reads as *weak signal*, which is
the opposite of the truth when the radio is not associated, so the no-link state
is drawn as a crossed-out meter instead. Its ink is the warning colour when
nothing else is keeping the device online, and a muted grey when it is (an
Ethernet link, for instance): the mark is about Wi-Fi, and the text beside it
(`! Offline`) is about the internet.

The meter never invents a level. When no quality is readable it says *unknown*
rather than filling half the bars, so a strong link and an unmeasurable one do
not look the same.

### Where the number comes from

Two sources, in this order, because stock images differ:

1. **`/proc/net/wireless`** — the kernel's link quality on a 0..70 scale. Present
   on the stock Smart Pro and Brick kernels, and the fastest read (a file, no
   process).
2. **`wpa_cli -i <iface> signal_poll`** — the supplicant's own `RSSI` in dBm,
   mapped onto the same four bars. Images built without wireless extensions have
   no `/proc/net/wireless` at all, and some drivers list an interface with
   quality `0` while associated; both cases used to leave the meter *unknown*
   forever, and now show a real level.

The poll runs on a worker, never on the render loop: a supplicant that stops
answering would otherwise freeze the UI for the command timeout. The last answer
is cached for the same four seconds as the kernel read, so the first frames after
boot read *unknown* and become bars one refresh later. A non-negative `RSSI` (the
`0` a disconnected supplicant prints) is not treated as a measurement, and a
failed poll clears the cached level rather than leaving a stale one on screen.

The picker reuses this chain rather than reading the scan table for its own
network: the **CONNECTED** row draws its bars from the same meter reading, so an
image with no `/proc/net/wireless` shows a real level there too instead of the
single bar a driver's `0` used to produce. The other rows keep the RSSI from
`wpa_cli scan_results` — they are not the link the device is on, and the meter
does not measure them.

A read-only probe is one row away: **Tools → Wi-Fi signal** prints the same
numbers and names the source it used.

The Wi-Fi radio itself is still switched on and off in Quick Settings (**Wi-Fi**
row). The picker can also turn it on: with an empty list, pressing **A** switches
the radio on and scans.

## Controls

| Input | Action |
|-------|--------|
| D-pad Up/Down, arrows | move through networks |
| **A**, Enter, tap a row | join the highlighted network |
| tap **Reconnect** (or tap the row tagged CONNECTED) | drop the association and join it again with the saved key |
| **X**, `d` | disconnect (the saved network is kept) |
| **Y**, `r` | rescan |
| **SELECT**, `f` | forget the saved network (press twice) |
| **L1**, `i`, tap **Diagnostics** | open the diagnostics sheet (works even when no backend answered) |
| **B**, Esc, tap **Close** | close the picker, or leave the diagnostics sheet first |

Every one of those actions is also a pill along the bottom of the panel, so the
picker is fully usable by touch. The pills follow the state: Reconnect and
Disconnect appear only while connected, Forget only while a saved network is
selected.

Tapping the row that already shows **CONNECTED** reconnects it instead of doing
nothing. That is the useful retry when the panel says connected but a page still
will not load (a stale association, or a router that rebooted while the handheld
slept): the link is dropped and re-joined with the stored key.

Choosing a network the device has joined before reconnects it with the stored
key: no password prompt — unless that key is rejected, which opens the same
keyboard to retype it. A new secured network opens the on-screen keyboard,
where the password is masked and is not trimmed (a leading or trailing space is
part of the key). Open networks join immediately.

The password keyboard accepts a hardware keyboard too, and the panel never
blocks the rest of the app while it types: JukaHub's virtual keyboard is the top
layer, and closing it returns to the picker.

## How it works

The backend is `wpa_supplicant`. Commands reach it through `wpa_cli` when the
image ships that client, and otherwise over the supplicant's own control socket
(`wifi_ctrl.go`) — the pair of writes the CLI is a thin wrapper around. That
second route is what makes the picker work on TrimUI's TG5040 images (Brick and
Smart Pro), which run `wpa_supplicant` with `ctrl_interface=/etc/wifi/sockets`
and do not all include `wpa_cli`: without it the start menu dropped the Wi-Fi
row entirely on a device that was online. The socket also costs no process per
poll, which the status bar's signal read pays every interval.

The TrimUI images start their supplicant from the firmware's own Wi-Fi menu, not
at boot, so a device that has never had Wi-Fi on there has a radio and no
control socket at all. The picker therefore starts it when it has to: if the
image ships `wpa_supplicant` and a config and nothing is listening, opening the
picker (or pressing **A** on a list that says Wi-Fi is off) runs

```text
wpa_supplicant -B -D nl80211 -i <iface> -c /etc/wifi/wpa_supplicant.conf -O <ctrl dir>
```

once per interface per session, then waits briefly for the socket and scans. It
never does this while the radio is switched off — that decision belongs to the
radio switch — and a failed start is reported in its own words instead of being
retried every frame.

Whichever route is live, the commands, the parsers, the password rules and the
error text are the same:

* **Interface discovery.** Five sources, strongest evidence first, and the
  first that answers wins:

  1. an entry under `/sys/class/net` that holds a `wireless` or `phy80211`
     attribute (old vendor drivers create the first, cfg80211 drivers the
     second);
  2. the interface names in `/proc/net/wireless`, which the kernel fills in
     even when the driver creates neither attribute;
  3. a control socket in the supplicant's control directory, naming a radio the
     supplicant is already driving. The directory list is the `ctrl_interface`
     its own config declares first, then `/run/wpa_supplicant`,
     `/var/run/wpa_supplicant`, `/etc/wifi/sockets` (TrimUI's TG5040 images) and a
     `/tmp` variant, which is where images with a read-only root often put it.
     Discovery reads that list; it used to read only the conventional
     directories while the command path read the config, so the two could
     disagree about where the same device kept its socket. P2P-device sockets
     (`p2p-dev-wlan0`) and `<iface>_global` are skipped: both look like interface
     names, both sort ahead of `wlan0`, and neither can scan;
  4. the supplicant itself: when none of the three above named a radio, `wpa_cli
     interface` is asked which netdev it is driving (falling back to `wpa_cli -i
     <netdev> status` for each candidate, at most four, when the listing is
     empty or unusable). This is the
     only source that is ground truth rather than evidence on the card, and it
     is the one that answers an image whose `ctrl_interface` lives somewhere
     none of the known directories cover;
  5. a netdev named the way a Wi-Fi interface is (`wlan*`, `wlp*`, `wlx*`,
     `ra0`/`rai*`, `ath*`, `p2p*`).

  Source 4 runs a process, so its answer is cached for a minute — including the
  answer “none”. Discovery is read while the status bar draws, and an uncached
  probe would fork `wpa_cli` once per frame on a device with no radio. Opening
  the picker clears the cache, so plugging an adapter in and reopening the panel
  is enough. A probe never starts when an earlier source answered, so the common
  handheld image (marker in sysfs) pays nothing for it. The call that fills the
  cache does run on the caller's thread, so it is bounded: two seconds per
  `wpa_cli` call, three seconds for the whole probe, and at most four netdevs in
  the sweep.

  The entries under `/sys/class/net` are symlinks into the device tree, so the
  probe resolves them with `os.Stat` before asking whether the target is a
  directory. Testing the link itself called every real radio a non-directory,
  which is why the picker could report `No wireless network interface` on a
  handheld that was online. The status meter's "interface is up" check reads
  the same list, so it sees a `phy80211` radio too.

  Images whose radio has an unusual name can set `JUKAHUB_WIFI_IFACE` (letters,
  digits, `.`, `_`, `-` only; the override is never used as a command) and skip
  discovery entirely.
* **Control directory.** `wpa_cli` defaults to `/var/run/wpa_supplicant`, and an
  image that points `ctrl_interface` somewhere else answers *every* call with
  `Failed to connect to non-global ctrl_ifname` and exit status 255 — which the
  picker used to show verbatim. The directory is now resolved once (config
  `ctrl_interface=DIR=...` first, then the conventional directories, looking for
  the socket of the interface being driven) and passed as `-p <dir>` to every
  call. It is only passed when that socket was actually found, because a wrong
  `-p` fails where the default would have worked.
* **Error text.** A failed call reports what `wpa_cli` printed, not Go's
  `exit status 255`: a `FAIL` token as-is, `Failed to connect…` as *Wi-Fi control
  is unreachable — wpa_supplicant is not answering*, `Permission denied` as
  *Wi-Fi is not permitted for this app*, and anything else in the tool's own
  words. A silent non-zero exit says *wpa_cli did not answer* and keeps the
  exit status in parentheses.
* **Tool lookup.** `wpa_cli` and the DHCP clients are resolved on `PATH` first
  and then in the standard system directories (`/sbin`, `/usr/sbin`,
  `/usr/local/sbin`, `/bin`, `/usr/bin`), because a launcher's inherited `PATH`
  can miss the sbin folders where firmware images keep them — a tool that is
  on the card must not read as "not installed".
* **Scan.** `wpa_cli scan` is followed by polling `scan_results` until the list
  changes, so a cached scan is never presented as fresh. `FAIL-BUSY` — the
  supplicant is already scanning, which is ordinary on a device whose firmware
  scans on its own schedule — is not treated as a failure: the results already
  on their way are the answer. One row is shown per SSID: the strongest BSSID
  wins, and hidden networks (empty SSID) are omitted because two unnamed rows
  cannot be told apart. A scan that *does* fail costs the list, not the panel:
  the connected network and the saved entries still render, and the header says
  why the scan did not run.
* **Join.** A network entry is created, its SSID and key are written, it is
  selected, and `save_config` persists it. JukaHub then polls `status` until the
  requested SSID reports `COMPLETED`. Matching the name matters: a failed join
  leaves the previous network `COMPLETED`, which naive code reads as success.
* **Address.** The supplicant's `ip_address` is used when present. Otherwise
  JukaHub asks the firmware's DHCP client for a lease (`udhcpc` first, then
  `dhcpcd`, then `dhclient`) and re-reads the status.
* **Saved networks.** Reconnecting uses `select_network <id>` with the key the
  supplicant already holds; the password is never asked for again. An explicit
  reconnect issues `disconnect` first, because `select_network` is a no-op while
  the supplicant still believes it is associated — the exact state a reconnect
  is meant to clear.
* **Forget.** `remove_network` plus `save_config`; if the network was the
  current one, it is disconnected too, because its key is gone.
* **Failed joins** remove the half-created entry, so repeated attempts do not
  fill the supplicant's list with duplicates.
* **WPA3 and a changed router password.** A secured join offers `WPA-PSK SAE`
  alongside the default WPA-PSK key management (and optional management-frame
  protection), so transition and WPA3-only networks both join; a supplicant
  built without SAE answers FAIL and simply keeps its defaults. If the
  supplicant already holds the same SSID with a key the router rejects, the
  keyboard opens to retype it, and the new entry replaces the old one only
  after the new join works.

Everything that forks a process runs on a worker goroutine. The render loop
drains one result slot per frame, which is also why a slow scan or a wedged
supplicant cannot freeze the UI.

## After the handheld sleeps

The stock TrimUI firmware (since 1.0.4) and CrossMix turn Wi-Fi off while the
handheld sleeps — keeping it on is what used to wake the device by itself after
about 15 seconds — and there is no setting to keep it on. When the device
wakes, the firmware starts Wi-Fi again and it rejoins your network, usually in
five to ten seconds.

JukaHub notices the wake within a second (the kernel's boot-time clock runs on
through a sleep, the monotonic one does not) and checks the internet every 1.5
seconds until it answers. Meanwhile Chat says **Reconnecting to Wi-Fi…**
instead of **Offline**, a question for Juka waits and is sent the moment the
network is back, and the voice orb and voice typing hold what you said for up
to 15 seconds. The community chat reconnects at once and shows the messages
you missed.

If the radio is slow, JukaHub asks the supplicant to reconnect after 2 seconds
and rejoin after 10 seconds. If it still has not joined a saved network after
those nudges — 12 seconds when idle or scanning, 22 seconds while a handshake is
still running — JukaHub does what the Wi-Fi page's **Reset** does, once for that
wake: stops the supplicant, takes the link down and up, starts it again, scans,
and joins the preferred saved network in range. This needs saved networks on the
card and the same ownership checks as the stuck-scan restart below. If that
reset fails, or the handheld is offline with no wake — including just after
boot — the keeper tries the same reset once after its normal join attempts have
failed. It stops at one try until a link works, the user acts on the Wi-Fi page,
or the handheld wakes again, and it stays away from a hotspot, a user action and
the radio switch. The radio is never touched in the first 30 seconds after
JukaHub starts, so a boot that is still bringing Wi-Fi up is left alone.
Once joined, a missing address or route prompts a DHCP renewal. A supplicant
that remains in **SCANNING** for 40 seconds despite those requests is restarted
once,
provided Wi-Fi is on, no hotspot or user Wi-Fi action is in progress, and there
is no default route through Wi-Fi.
JukaHub first asks that unjoined process to exit and waits for it to go; it
never starts a second one beside it. If Wi-Fi is still down after 20 seconds,
you get one toast, **Wi-Fi is still reconnecting…**; open the Wi-Fi page to see
why (Diagnostics).
Each wake leaves one line in the log, for example
`wifi: back online 6.2 s after wake (reconnect sent)`.

Only a device sleep gets this treatment. If a heavy game starves JukaHub until
the system stops it for a while (the log says `wake: JukaHub was stopped for 17s
(the system kept running)`), the radio was never turned off: JukaHub asks the
connectivity probe for a fresh answer, but opens no reconnect window, sends no
supplicant nudge and cancels no request, and the keeper keeps watching the
radio instead of standing aside for a minute.

## Windows

Windows has no `wpa_supplicant`, no `/sys/class/net` and no `/proc/net/wireless`,
so there the picker drives `netsh` instead (`wifi_windows.go`). The interface,
the scan, the saved profiles, the join and the signal meter all come from
`netsh wlan …`:

* **Joining** writes a WLAN profile XML to a private temp file (`0600`), adds it
  with `netsh wlan add profile`, connects by name, and deletes the file as soon
  as netsh has read it. The passphrase lives in that file for one call and is
  never an argument.
* **The meter** uses the level Windows 11 prints in dBm when the report has
  one, and otherwise maps the quality percentage onto dBm (100% is -50 dBm, 0%
  counts as unmeasured), which is the scale the handheld's meter already uses.
  The CONNECTED row in the picker reads the same number as the meter.
* **One adapter is chosen out of the several Windows reports.** `netsh wlan show
  interfaces` lists the physical NIC together with the software adapters over the
  same radio (the Wi-Fi Direct one is called "Local Area Connection* 10"), and
  their order is not a promise — after a resume the disconnected virtual adapter
  can come first. Reading block zero therefore reported "no network" while the
  machine was already on one. The picker now prefers the linked adapter, then a
  real NIC over a virtual one, then the stronger reported signal, and falls back
  to the first block only when nothing distinguishes them. The status and signal
  reads re-read the report for a fresh association and match it back by adapter
  name, so a changing signal ranking cannot make the panel read a different
  adapter than the one it is showing.
* **An absent adapter is re-checked.** A present adapter is remembered for a
  minute; "there is no wireless interface" is only trusted for five seconds,
  because it is usually a driver still loading after boot or a dongle that was
  just plugged in. Opening the picker clears the answer outright and asks
  Windows again.
* **Scanning** reads the list Windows keeps current. There is no scan request to
  make, so the picker does not wait for one and a refresh is immediate.
* **The radio cannot be toggled** from the app: airplane mode and the hardware
  switch belong to Windows, so the panel offers no radio action there.
* **`netsh` is localized.** The parsers decide from structure wherever they can
  (a BSSID line means associated, a percentage is the signal, an `SSID …` line
  starts a row) and only use an English label for the adapter's name, so a
  German or Japanese Windows reports the same link.

## Security notes

* The passphrase is written to `wpa_cli`'s standard input, or sent as the quoted
  argument of a `set_network` command over the supplicant socket, and never to a
  process command line: `ps` shows every argument of every process. It is also
  never logged and never included in an error message.
* `wi-fi` passwords are masked in the keyboard field, and the buffer is cleared
  when the keyboard closes or submits.
* Network names and passwords are validated before they reach the supplicant:
  SSIDs are limited to 32 bytes with no control characters; WPA keys must be
  8–63 characters or exactly 64 hexadecimal digits.
* `wpa_cli` and the supplicant re-parse quoted strings, so backslashes and
  quotes in a network name or password are escaped rather than interpreted as
  new commands.

## Limits

* **A route to the supplicant is required.** `wpa_cli` is used when the image
  ships it, and the supplicant's control socket when it does not. An image with
  neither, and with no `wpa_supplicant` to start, opens the picker with an
  explanation instead of pretending to scan. The picker starts the supplicant
  itself when the image ships one and the radio is already on.
* **No WPA-Enterprise / 802.1X.** This is a home-network picker, not a corporate
  supplicant configuration screen.
* **Hidden networks are not listed.** Joining one by typed name is not exposed
  yet; add it to `wpa_supplicant.conf` on the card if you need it.
* **No static address or proxy settings.** DHCP is used, as on the stock
  firmware. To use other DNS servers than the network's (Cloudflare, AdGuard, a
  Pi-hole), see [DNS.md](DNS.md); to send traffic through a VPN (and its DNS),
  see [VPN.md](VPN.md).
* **SSID collapse.** On a mesh or dual-band network with one name, JukaHub keeps
  the strongest access point; it does not show one row per band.
* **Session-only saves are reported.** If the supplicant runs with
  `update_config=0`, `save_config` fails; the panel still reports the connection
  but warns that it will not survive a reboot.

## Preferred networks

A saved network can be marked **preferred** so the handheld joins it before
other saved networks when both are in range — the home network over a phone
hotspot, for example. Open the network's details on the Wi-Fi page and choose
**Prefer** (the pill then reads **Preferred**; press it again to stop
preferring); a preferred network also gets **Move up** and **Move down** pills
to set which one comes first. The list is kept in `data/preferred-wifi.json` and
follows the card.

The keeper joins the first preferred network in range on boot, on Home and after
a wake. A preferred network that is out of range, disabled, temporarily disabled
by the supplicant or held back after repeated failed joins is skipped, and the
next preferred one is tried. With no preferred network in range the strongest
saved network is joined, as before. Forgetting a network removes it from the
preferred list, and the details sheet shows **Preferred: Yes — #1 of 2 to
join** (or **No**).

## Metered networks and data use

A saved network can be marked **metered** so background downloads do not
spend its data. Open the network's details on the Wi-Fi page and choose
**Mark metered** (the pill toggles to **Mark unmetered**); the list is kept
in `data/metered-wifi.json` and follows the card.

While the handheld is connected to a metered network, the background
downloads that already respect Download quiet hours wait the same way:

- automatic box art (`boxart_auto.go`),
- the community theme updater (`themeupdate.go`),
- the emulator core, runtime and PPSSPP updates (`emulatorautoupdate.go`,
  `emuautoupdate_desktop.go`, `ppsspp_managed.go`).

A running pass stops after its current item and resumes at the next look once
the handheld is on an unmetered network (and the usual idle or charger
conditions hold). Nothing is stamped while it waits.

The connected network's details sheet shows **Metered: Yes/No** and the
bytes sent and received on the wireless interface this session (**Data used**),
read from `/proc/net/dev` against the reading taken when JukaHub started.
Quick Settings' **Wi-Fi Networks** row shows the same on one line: network
name, *Metered* when set, signal bars and the session data use.

## Diagnostics

The sheet behind **L1** / `i` / the **Diagnostics** pill answers "why is Wi-Fi
broken?" without a shell. It opens even when the picker cannot reach a backend,
which is the case it exists for, and it refreshes itself every 15 seconds while
it is open. **A** re-reads it immediately.

| Row | What it answers |
|-----|-----------------|
| **Interface** | the netdev commands are aimed at, or `none found` |
| **Found by** | which probe named it: `JUKAHUB_WIFI_IFACE`, a sysfs wireless marker, the kernel list in `/proc/net/wireless`, a supplicant control directory, `wpa_cli` asking the supplicant, or the interface-name convention. `nothing found` means all five were empty |
| **Backend** | how a command reaches the supplicant: `wpa_cli`, `wpa_supplicant socket`, or `none` |
| **Control dir** | the directory holding the supplicant's control socket — from its own `ctrl_interface` first, then the conventional places |
| **Control socket** | the exact socket path and whether it exists. `missing` with a `Control dir` present means nothing is serving that directory: the supplicant is not running |
| **Searched** | every directory `Ctrl dir` was resolved from, in order |
| **Supplicant config** | the config file the image ships, or `none found` |
| **Supplicant start** | what happened when JukaHub started the supplicant itself: `not attempted`, `started by JukaHub (ctrl_interface …)`, `started, but no control socket appeared in …`, or `failed: …` |
| **Radio** | `on`/`off` and whether that came from `rfkill` or `nmcli`; `unknown` when the image has neither. `rfkill` is the kernel's `/sys/class/rfkill` switch files first and the `rfkill` program only where the kernel lists no Wi-Fi switch |
| **Station** | `wpa_state` with the SSID and IP, straight from the supplicant |
| **Last error** | the most recent failure, the phase it came from (`command`, `supplicant start`) and how long ago it was |

Green is the expected answer, amber is a state the picker can work around, red
is the reason it cannot. A row that says `none` or `missing` is the one to quote
in a report.

**Copy** (the pill, `c`, or pad **Y**) is the report as text: the header, the
time it was collected and every row, aligned. It goes on the clipboard for a
chat window and into a diagnostics bundle on the card in the same press, so the
same facts are available however the report gets shared. The toast names both
halves, and a failure on one side (no clipboard on the platform, a full card)
does not cancel the other. Every bundle — this one, and **Export diagnostics**
in the update tools — also carries the sheet's last collection, redacted like
the log, because a "no networks" thread should not need a round trip to get
the radio's own answer.

## Troubleshooting

The messages below are what the panel's status line shows. When the panel says
one of them, open **Diagnostics** first: it names the interface, the control
directory, the socket, the backend and the last error, which is usually the
whole report.

| Message | Meaning |
|---------|---------|
| `Wi-Fi control needs wpa_cli or a wpa_supplicant control socket, and this image has neither` | a radio is present but neither route to the supplicant works: no `wpa_cli` on the card and no control socket in the known directories (which include the `ctrl_interface` the supplicant's own config names). Report the image with `ls /etc/wifi/sockets /var/run/wpa_supplicant` and the `ctrl_interface` line of its `/etc/wifi/wpa_supplicant.conf` |
| `Wi-Fi control on Windows needs netsh` | `netsh` is missing from `PATH`; unusual on Windows, but a stripped-down image can lack it |
| `Windows reports no wireless network interface` | no wireless adapter is present, or the WLAN service is off; wired networking is unaffected |
| `Wi-Fi is turned off — press A to turn it on` | the radio is soft-blocked (airplane mode or the Quick Settings switch). The picker stays reachable in this state and **A** switches the radio on, so this is not a dead end |
| `Wi-Fi is off — turn the radio on, then reopen this list` | the image has a Wi-Fi stack, but nothing is up yet and the picker could not start it: switch the radio on in Quick Settings, then reopen |
| `No wireless network interface on this device` | no radio is exposed to Linux at all — the driver has not created a netdev and the image has no supplicant to ask. Name the interface explicitly with `JUKAHUB_WIFI_IFACE` (e.g. `wlan0`) and report the image: discovery checks sysfs, `/proc/net/wireless`, the supplicant's control sockets, the supplicant's own answer through `wpa_cli` and the interface name |
| `could not join <name>: the password was rejected` | the key is wrong (the supplicant reached the 4-way handshake and failed) |
| `could not join <name> (disconnected)` | out of range or the access point refused the association |
| `no IP address was assigned; check DHCP on this network` | associated, but no lease: the network's DHCP server or the firmware's client is the problem |
| `this network could not be saved for the next boot` | `save_config` failed (`update_config=0`); the connection works until reboot |
| `Wi-Fi control is unreachable — wpa_supplicant is not answering` | `wpa_cli` could not open the supplicant's control socket. Either `wpa_supplicant` is not running on this image, or it lives in a directory not covered by the config/known list — report the image with the output of `wpa_cli -i <iface> status` |
| `Wi-Fi is not permitted for this app (… Permission denied)` | the control socket exists but this process may not open it: probably launched as a user that is not in the socket's group. Launch JukaHub the way the firmware's own launcher does |
| `wpa_cli did not answer (exit status 255)` | the tool exited non-zero and printed nothing at all; check that the `wpa_cli` on the card matches the supplicant's version |
| `Wi-Fi is still reconnecting…` (a toast) | the radio is still down 20 s after a wake. The log line `wifi: still offline … after wake (…)` says what was tried; `supplicant not running` means the firmware did not start Wi-Fi again — open the Wi-Fi page, which can start it |

The panel's status line is the source of truth. A toast reports the result of an
action, and the list is refreshed from the supplicant afterwards, so the row's
**CONNECTED** tag always comes from `wpa_cli status`, not from what the app
expected to happen.

## Tests

`wifi_test.go` covers the parsers (scan results, status, saved networks and the
supplicant's escaped SSIDs), the password rules, and the join and forget paths
against a stubbed `wpa_cli`: no test touches a radio, and one test asserts that
the passphrase never appears in any process argument.

The rest — the status meter's source chain, how the radio is found, the
supplicant control socket, the diagnostics sheet and the Windows `netsh`
backend — lost its tests in the November 2026 test cut; verify those on both
stock images (Smart Pro and Brick) and on Windows when you change them.

```sh
cd player
go test -run 'TestWiFi|TestParseWPA|TestValidateWiFiCredentials|TestWPAUnescape' -count=1 .
```
