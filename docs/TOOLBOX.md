# Toolbox

Tools → **Toolbox** installs a small, curated set of popular command-line tools
on the card and runs them from the app. It exists because the useful half of
"just copy the binary on there" is deciding *which* binary matches the device,
fetching it safely and remembering what you installed.

## What is in the catalog

| Tool | Use it for | Licence |
|---|---|---|
| `rclone` | Sync saves or folders to a cloud, an SSH host or another card | MIT |
| `jq` | Filter and reshape JSON in a script or a snippet | MIT |
| `ripgrep` (`rg`) | Search a ROM folder or a config tree quickly | MIT / Unlicense |
| `fd` | Find files by name without `find` syntax | MIT / Apache-2.0 |
| `pandoc` | Convert Markdown, HTML and EPUB between formats | GPL-2.0 |
| `age` | Encrypt a save file or a note with a passphrase or a key | BSD-3-Clause |
| `yq` | Read and change YAML and JSON with one query language | MIT |
| `fzf` | Fuzzy-find a file, a game or a line in a long list | MIT |
| `bat` | Show a config or a script with colours and line numbers | MIT / Apache-2.0 |
| `zoxide` | Jump between folders it remembers you use | MIT |
| `croc` | Send a ROM, a save or a clip to a PC or phone with one code | MIT |
| `qrcp` | Send or receive a file by scanning a QR code with a phone | MIT |
| `kopia` | Snapshot saves and folders to a cloud, SSH or local repository | Apache-2.0 |
| `naabu` | Scan a host or a LAN range for open TCP ports | MIT |
| `httpx` | Check which hosts answer HTTP, with status, title and server | MIT |
| `dnsx` | Resolve names and walk DNS records for a host | MIT |

The last three send traffic to other machines, so they are the only entries in
the catalog behind the one-time prompt described in
[Network scanning](#network-scanning).

The three helper tools JukaHub needs for media (`yt-dlp`, `ffmpeg`,
`ffprobe`) are separate: those install themselves on first need. `ffplay` is
no longer fetched — the embedded player decodes with `ffmpeg`, and BtbN's
`ffplay` needs X11, which the handheld does not have. See
[DEPENDENCIES.md](DEPENDENCIES.md).

## Installing and running

Open **Tools → Toolbox** (the Tools card on Home, or the `tools_open` trigger).

| Button | What it does |
|---|---|
| **A** | Installs the highlighted tool the first time; runs it afterwards |
| **X** | Opens the on-screen keyboard for the argument line, then runs |
| **Y** | Copies the installed path to the clipboard |
| **B** | Back, then closes |

The output opens in the same viewer the network probes use: **Up/Down** scroll,
**X** switches to a hex view, **Y** pretty-prints JSON, **B** goes back to the
toolbox. A run is bounded by the snippet timeout, so a tool waiting for stdin
cannot hang the panel.

Arguments are split without a shell: whitespace separates, `"…"` and `'…'` group
words, and a backslash escapes the next character. Nothing is expanded, so a
`;`, a `|`, a `*` or a `$(…)` reaches the tool as literal text. That is the
reason there is no "shell command" field here — Power tools → **Script snippets**
is the deliberate shell, and it asks you to save the command first.

The typed line is remembered for the session only. Close the app and each tool
goes back to its catalog example (`--version`, `version`), because an argument
line can hold a path or a passphrase and a stale one from last week is worse than
a default.

## Network scanning

`naabu`, `httpx` and `dnsx` are recon tools: they work by sending packets to
hosts other than the one in your hand. Installing them is harmless and is not
gated; **running** one asks first.

On the first run of any of the three, the row shows a toast — *"Only scan
networks you own or may test — press again to accept"* — and does not start.
Pressing the same button again within five seconds records
`networkScanAuthorized: true` in `jukauser.json` and runs the tool. From then on
every scanning tool runs immediately, and the prompt never returns. Deleting
that key from `jukauser.json` (or setting it to `false`) brings the prompt back,
which is what to do before handing the card to somebody else. The row itself
always carries the warning: `… · scans other hosts`.

Each tool's default run is `-version`, because with no arguments `httpx` and
`dnsx` read from stdin and would sit until the snippet timeout. Actual use is
typed in the **X** argument editor. Examples, all against a host you control:

```
naabu  -host 192.168.1.10 -top-ports 100
naabu  -host 192.168.1.0/24 -top-ports 20 -silent
httpx  -u 192.168.1.10 -title -status-code -server
dnsx   -d example.com -a -resp
```

The tools run with the app's own privileges. A TCP connect scan (the default)
needs no privileges; `naabu`'s SYN mode (`-s s`) needs raw sockets, which the
app does not have, so it will refuse rather than silently do something else.
`httpx` and `dnsx` are pure Go builds with no runtime library needs; `naabu`'s
SYN support may link `libpcap`, which the stock images are not guaranteed to
carry — that is the one entry whose runtime on the handheld has not been
verified, and the troubleshooting table says what a loader error means.
There is no Nmap, no OS fingerprinting and no exploit catalog here: this is
port, HTTP and DNS recon, nothing that claims to find or use a vulnerability.

What you scan is your responsibility. The acknowledgement exists so that the
feature cannot be used by accident out of the box, not because the app can tell
whether a target is yours — it cannot, and it does not try.

## Audit toolkit

**Tools → Audit toolkit** (also **Power tools → Audit toolkit**) lists security
tools for systems you own or may test, sorted by what this device can do with
them: the ones already here, the ones that install here, and the ones that
cannot run here, with the reason on the row. Every tool has a recipe per
platform: winget or the project's own build on Windows, a verified GitHub
release or Ubuntu's packages on the handheld, the package-manager line on
desktop Linux.

| Tool | Category | Found by |
|---|---|---|
| Burp Suite | Web & API | `burpsuite`, or the Community/Professional install folder |
| OWASP ZAP | Web & API | `zap.sh`, `zaproxy`, `zap`, or the ZAP install folder |
| sqlmap | Web & API | `sqlmap`, `sqlmap.py` |
| Nikto | Web & API | `nikto`, `nikto.pl` |
| Nuclei | Web & API | `nuclei` |
| testssl.sh | TLS & SSH | `testssl`, `testssl.sh` |
| sslscan | TLS & SSH | `sslscan` |
| ssh-audit | TLS & SSH | `ssh-audit`, `ssh-audit.py` |
| Nmap | Network | `nmap`, or the Nmap install folder |
| Wireshark | Network | `wireshark`, or `C:\Program Files\Wireshark` |
| tcpdump | Network | `tcpdump` |
| Aircrack-ng | Network | `aircrack-ng` |
| OSV-Scanner | Code & dependencies | `osv-scanner` |
| Gitleaks | Code & dependencies | `gitleaks` |
| YARA | Files & firmware | `yara`, `yara64`, or winget's links folder |
| Binwalk | Files & firmware | `binwalk` |
| Metasploit Framework | Validation | `msfconsole`, `msfvenom` |
| Hashcat | Validation | `hashcat` |
| John the Ripper | Validation | `john`, `john-the-ripper` |

| Button | What it does |
|---|---|
| **A** on a tool | Opens its sheet: how it installs on this system and how the download is checked, anything worth knowing first, and the actions that apply — **Install**, **Terminal** or **Open**, **Version**, **Update**, **Remove**, or the official download page (a QR code on the handheld) |
| **X** on an installed tool | **Terminal** for a command-line tool (its help command typed in, waiting for Enter) or **Open** for a desktop tool |

Detection is what JukaHub installed first, then PATH, then the absolute paths
the vendor installers use, so a GUI application that never touched PATH is
still found. Nothing installs without a press and nothing starts with a target:
**Version** runs the tool's own version report, and **Terminal** types its help
command and waits. Tools that talk to other hosts sit behind the same one-time
"systems you own or may test" acknowledgement as the Toolbox scanners. A real
run against a host you own belongs in the Terminal or **Power tools → Script
snippets**, where the whole command line is visible before it starts.

The catalog leaves out command-and-control platforms and autonomous
exploitation drivers on purpose: an app that starts those on a button press is a
different trust decision from an app that starts a scanner's version report. The
list is `secAuditCatalog` in `player/secaudit.go`; adding a tool there is one
entry with a recipe per platform (a GitHub release's repo also goes on
`allowedToolRepos` in `player/tools.go`).

### On the handheld (TrimUI)

The stock firmware has no Python and no Perl, and most of these projects
publish no ARM64 Linux builds. On a TrimUI the tools come one of two ways,
neither of which touches the firmware: Nuclei, OSV-Scanner and Gitleaks as the
project's static arm64 release from GitHub, checked against the SHA-256 list
the release publishes; everything else from [Linux packages](LINUX_PACKAGES.md)
— Ubuntu 24.04's own arm64 packages, verified against Ubuntu's signed index and
run from the card with Ubuntu's C library:

| Tool | On the handheld |
|---|---|
| sqlmap | **Install** first installs Ubuntu's `python3` (if no Python is found), then sqlmap's source from GitHub, all on the same install bar |
| Nikto | **Install** first installs `perl`, `libnet-ssleay-perl` and `libio-socket-ssl-perl` (HTTPS targets need the last two) and the modules Nikto checks for at start, `libxml-writer-perl` (XML::Writer) and `libjson-perl` (JSON), then Nikto's source |
| Nmap | Ubuntu's `nmap` package; JukaHub runs as root, so SYN scans and OS detection are available |
| John the Ripper | Ubuntu's `john` package (the core edition, CPU only — not the "jumbo" build); its configuration is written to `~/.john/john.conf`, since the build looks for `/etc/john/john.conf` and the firmware's `/etc` is untouched |
| Aircrack-ng | Ubuntu's `aircrack-ng` package, **analysis only**: the handheld's Wi-Fi chip has no monitor mode, so it works on captures copied to the card. The package's adapter set-up helpers (`ethtool`, `iw`, `rfkill`, `usbutils`, `wireless-tools`), `hwloc`'s viewer (which brings cairo, X11 and fonts) and `python3` for its scripts are left out; the libraries the programs link come along |
| testssl.sh | Ubuntu's `testssl.sh` package (the command is `testssl`) with Ubuntu's `bash`, since the firmware's shell cannot run the script; its cipher mapping and CA stores are found through `TESTSSL_INSTALL_DIR`. **Remove** leaves `bash` for the Terminal |
| sslscan | Ubuntu's `sslscan` package |
| ssh-audit | Ubuntu's `ssh-audit` package, on Ubuntu's Python 3, which comes along; **Version** shows its help screen, which starts with the version |
| tcpdump | Ubuntu's `tcpdump` package. Ubuntu builds it to switch to a `tcpdump` user, which the handheld does not have, so start captures with `-Z root` (`tcpdump -Z root -i wlan0 -w /mnt/SDCARD/capture.pcap`) and open the file in Wireshark on a computer |
| YARA | Ubuntu's `yara` package; it brings no rules — copy `.yar` files you trust to the card |
| Binwalk | Ubuntu's `binwalk` package; signature scans work as installed, while extracting (`-e`) needs the matching unpacker (for example `squashfs-tools`) from Linux packages |
| Nuclei, OSV-Scanner, Gitleaks | The project's arm64 release from GitHub, checked against its SHA-256 list. OSV-Scanner looks up the names and versions of the packages it finds (not your code) on OSV.dev; Gitleaks' `git` mode needs `git` from Linux packages |
| Burp Suite, ZAP, Metasploit, Wireshark, Hashcat | Still not available, with the reason on the row (desktop/Java applications, Ruby and a full system, a GPU with OpenCL) |

Two well-known auditors stay out on purpose: Lynis stops when it runs as root
unless its include files have modes such as 640, and the card's exFAT keeps no
per-file modes to set; ClamAV's signature set needs more memory than the Smart
Pro has.

**Update** on a Linux-packages tool checks Ubuntu's index first and installs a
newer version when there is one; **Remove** deletes the package and the
dependencies nothing else needs. The same packages can be managed with `apt` in
the Terminal or on the **Tools → Linux packages** page.

A script tool installed before one of its modules was known (Nikto before
XML::Writer and JSON were added) needs no reinstall: **Terminal** or
**Version** on it first installs what is missing on the install bar, then
opens it. The tool's sheet lists what is missing. **Update** on sqlmap or
Nikto brings the interpreter and modules up to date as well.

Python and Perl (with Nikto's modules) also arrive by themselves: with
**Emulator updates** on *Install automatically* (the default), the daily
quiet-moment pass installs whichever of them is missing — on the first start
after this update too, never over a game or another install, and only with at
least 400 MB free on the card. A failed attempt is tried again at a later
pass. Where the firmware has its own Python, Ubuntu's is not added. The pass
remembers what it has had (`audit-interp.json` beside the pass's record):
Python or Perl you remove is not brought back (**Install** on the tool does),
while a module a later recipe adds still arrives.

When an install fails, the sheet shows the reason (which package, and what
went wrong with it) and the last lines Linux packages printed, and the log
gets one line: `audit: aircrack-ng install failed: …`. A version report that
ends in Perl's "module not found" gets the command that installs it (`apt
install -y lib…-perl` on the handheld, `cpanm …` with Strawberry Perl on
Windows, which ships JSON but may lack XML::Writer).

## Using a tool from the rest of the app

Installed tools are placed on `PATH` for **Power tools → Script snippets**, so a
tool becomes a button in two steps:

1. Toolbox → install `rclone`, **Y** copies `/…/required/rclone`.
2. Power tools → Script snippets → save `rclone copy /Roms/Backups nas:/handheld`.

Plugins run with the same environment, so a plugin script can call an installed
tool by name as well. Snippets and plugins run with the app's own privileges;
only install and run what you trust ([SECURITY.md](../SECURITY.md)).

## Where the files go

- The tools folder is `required/` next to the JukaHub binary — the same folder
  the bundled helpers use. On the TrimUI package that is
  `Apps/JukaHub/required/`.
- Downloads are staged in that folder, not in `/tmp` (a small tmpfs on the
  handheld), and the finished binary is renamed into place. An existing file is
  never overwritten: a running tool would fail with `ETXTBSY` otherwise.
- A zero-byte file (an interrupted install) is treated as missing, so pressing
  **A** again repairs it.

## What it verifies, and what it does not

| Check | Done |
|---|---|
| Only allowlisted repos are contacted | yes — `allowedToolRepos` in `tools.go`, no free-text repo or URL in the UI |
| Asset choice is platform-correct | yes — catalog patterns per `goos/goarch`, matched on stable name parts |
| Checksum and signature files are skipped | yes — a `.sha256`/`.sig` side-car is never selected as the download (`naabu-checksums.txt` in a scanner release included) |
| A scanning tool runs at most after one explicit acknowledgement | yes — `networkScanAuthorized` in `jukauser.json`, checked on every run path |
| Download size is bounded | yes — 512 MB cap, and a file below 4 KB is treated as truncated |
| Archive entries stay inside the destination | yes — the shared extraction checks |
| Upstream hash or signature | **no** — the trust boundary is GitHub TLS, the upstream project and the allowlist |

That last row is the honest gap: the Patch/package path has its own signed index,
and the toolbox does not. The reasoning, and what to do instead if that matters
for your deployment, is in
[SECURITY.md](../SECURITY.md#toolbox-and-helper-tool-downloads).

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| "Offline — connect WiFi to install" | The install is refused rather than failed; join a network and press **A** again |
| "github api rate limit exceeded" | Unauthenticated GitHub API calls are limited per address; wait for the retry window |
| "no asset in … matched …" | The upstream renamed its files. The error names the patterns; update `toolboxCatalog` and the asset-picking tests in `toolbox_test.go` |
| "archive did not contain <name>" | The upstream changed the binary's name inside the archive; same fix as above |
| The row still says Not installed | Check free space on the card; the install card reports the first useful error instead of a generic one |
| The tool runs but finds no files | It runs with the app's working directory; pass absolute paths |
| `naabu` exits with a loader error naming `libpcap` | The upstream arm64 build may link `libpcap` for its SYN scanner. Connect scans need no library, but if the loader refuses the binary it cannot start at all on that image; `httpx` and `dnsx` are pure Go and unaffected |

## Adding a tool

One entry in `toolboxCatalog` (`player/toolbox.go`) and one line in
`allowedToolRepos` (`player/tools.go`), plus a case in
`TestToolboxPatternsMatchRealAssetNames`. Set `NetworkScan: true` if the tool
sends traffic to other hosts — that flag is what puts a run behind the one-time
acknowledgement and adds the warning to its row. Keep it to tools whose upstream ships
official release binaries for `linux/arm64` and `windows/amd64`: anything else
turns into a per-device problem this catalog cannot solve. The security review
of a new entry is the same as for a new dependency — the repo becomes something
the app will download from and execute.
