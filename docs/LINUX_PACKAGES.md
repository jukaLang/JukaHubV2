# Linux packages (apt for the TrimUI)

Stock TrimUI firmware is a small Linux (kernel 4.9, glibc 2.33) with no
package manager, no Python and no Perl. **Linux packages** installs Ubuntu
24.04 ("noble") arm64 programs onto the SD card and runs them there, without
changing the firmware: Python 3, Perl, git, curl, wget, htop, nano, less, tree,
jq, ripgrep, fzf, fd, bat, rsync, the OpenSSH client, tmux, aria2, pv, unzip
and zip, bsdtar, ncdu, Nmap, netcat (nc.openbsd), tcpdump, lsof, strace, John
the Ripper,
Aircrack-ng, SQLite, and anything else in Ubuntu's `main` and `universe` that
works without a desktop or services.

It is available on ARM64 TrimUI handhelds only. On Windows and on a Linux PC,
`apt` says it is the handheld's package manager (a PC's own `apt` is used
instead when it has one).

Code: `player/linuxpkg_*.go` (`_index` trust chain and index, `_install`
resolver and unpacking, `_runtime` wrappers, `_cli` commands, `_ui` page,
`_version` Debian versions and dependencies).

## Where to use it

- **Tools → Linux packages** (also Home search "linux packages", "apt",
  "python"…): what is installed and how much space it takes, **Check for
  updates** / **Update all**, a search with the on-screen keyboard (**Y**), a
  short list of useful programs with one-press install, and what you
  installed, each with **Remove**. Pressing **A** on a package first works out
  what it would bring in and how big that is. Where Ubuntu's binary has a
  different name from the package, the row says so — **ripgrep (rg)**, **fd
  (fdfind)**, **bat (batcat)**, **aria2 (aria2c)**, **bsdtar
  (libarchive-tools)** — because that is the command you type in the Terminal.
  Ubuntu's `7zip` package is not on the list: its launchers (`7z`, `7za`,
  `7zr`, `p7zip`) are shell scripts that run `exec /usr/lib/7zip/…` by
  absolute path, which is the server's path, not the card's — they install but
  cannot start. `bsdtar` reads 7z, RAR, ZIP and tar archives and is a real
  binary.
- **Terminal**: `apt update | upgrade | install | remove | autoremove | search
  | show | list --installed | list --upgradable | clean` (see
  [Terminal](TERMINAL.md#apt-linux-packages-on-the-handheld)).
- **JukaLinux → Package Manager**: the desktop's graphical software manager
  uses this same handheld apt for its command-line tools (Python 3, git, curl,
  htop, nano) alongside Flatpak, system apt and JukaHub's Windows runtime for
  desktop programs such as LibreOffice and Notepad++ (see
  [JukaLinux](JUKALINUX.md#package-manager-flatpak-and-windows-programs)).
- **SSH shell on the device**: `<JukaHub>/data/linux/bin/apt …` (it runs
  `JukaHub apt …`, which needs no display), and `. <JukaHub>/data/linux/env.sh`
  puts the installed programs on that shell's `PATH`.
- **Audit toolkit**: installing sqlmap or Nikto installs Python 3 or Perl
  first when the handheld has none, with Nikto's Perl modules; Nmap, John the
  Ripper, Aircrack-ng, testssl.sh (with `bash`), sslscan, ssh-audit, tcpdump,
  YARA and Binwalk install from here (see
  [Toolbox](TOOLBOX.md#on-the-handheld-trimui)). Aircrack-ng is installed
  without the helper programs its package brings for capturing (below).
- **The daily Emulator updates pass** (in *Install automatically*) installs
  Python 3, Perl and the Audit toolkit's Perl modules at a quiet moment when
  they are missing (`audit_interp_auto.go`) — only ones it has never had, so
  a package you remove stays removed.
- **Not the device libraries a RetroArch core links** (the libretro
  buildbot's Dolphin links libusb and libudev). For one morning (2026-11-22)
  JukaHub installed `libusb-1.0-0` and `libudev1` from here for them; it now
  writes its own stand-ins instead, with no download
  ([COMPATIBILITY](COMPATIBILITY.md#fetching-newer-builds)), and replaces
  those copies the first time. Packages installed then stay listed here and
  can be removed.

## How downloads are checked

The chain is apt's, with exactly one trusted key — the Ubuntu Archive
Automatic Signing Key (2018), fingerprint
`F6EC B376 2474 EDA9 D21B 7022 8719 20D1 991B C93C`, built into JukaHub
(`player/linuxpkg-ubuntu-archive-2018.asc`):

1. `dists/<suite>/Release` and `Release.gpg` are fetched for `noble`,
   `noble-updates` and `noble-security` from `ports.ubuntu.com/ubuntu-ports`.
   The detached signature must verify against that key; nothing else is
   accepted.
2. Each component's `Packages.xz` (or `.gz`) must match the SHA-256 and size in
   the verified Release (fetched by hash when the archive offers it, so a
   mirror update in between cannot mismatch).
3. Every `.deb` must match the SHA-256 and size in the verified `Packages`
   index; a mismatch is deleted before it is opened.

Because of that chain, plain HTTP is acceptable, as it is for apt. HTTPS is
tried first; stock TrimUI firmware's certificate bundle cannot validate
`ports.ubuntu.com`, so after a transport failure the rest of the session uses
HTTP — but no unverified byte is ever unpacked or trusted. Two more checks:

- The device clock may be wrong until NTP. The signature's time check uses the
  later of the clock and the Release's own date plus a day (the archive key has
  no expiry, so this cannot let anything expired through).
- A Release older than the one already accepted for that suite is refused, so
  a replayed old (validly signed) index cannot roll the card back to older,
  vulnerable versions. Ubuntu sets no `Valid-Until`, so freshness beyond that
  depends on running **Check for updates**.

The newest version of each package across the three suites wins (Debian version
order: epochs, `~`, letters before symbols, numeric runs).

## Where the files live

Everything is under `<JukaHub>/data/linux/` on the card:

| Path | What |
|---|---|
| `root/` | The unpacked packages (`usr/`, `etc/` …) |
| `bin/` | One small `#!/bin/sh` wrapper per program, `.jpkg-env`, and `apt` / `jpkg` |
| `libexec/git-core/` | Wrappers for git's helper programs (`GIT_EXEC_PATH`) |
| `env.sh` | `. env.sh` in a firmware shell puts `bin/` first on `PATH` |
| `status.json` | Installed packages: version, chosen by you or pulled in, size, dependencies |
| `info/<package>.list` | Every file and link a package owns, so remove and upgrade delete exactly those |
| `index/packages.tsv`, `index/meta.json` | The compact index (one line per package) and each suite's accepted Release date |
| `lists/` | The verified `Packages` files, reused while their SHA-256 is unchanged |
| `cache/` | Downloads until they are unpacked (`apt clean` empties it) |
| `lock` | Held while something changes (the page, the Terminal, the Audit toolkit and an SSH `apt` share it) |

## How programs run

Ubuntu's programs need glibc 2.39; the kernel would load the firmware's 2.33
for them. So nothing in `root/` is started directly. Each program has a wrapper
in `bin/` that runs Ubuntu's own loader from the card:

```
ld-linux-aarch64.so.1 --inhibit-cache --library-path <root lib dirs> --argv0 "$0" <program> "$@"
```

Only that process — and what it starts through other wrappers — uses the
card's libraries. `LD_LIBRARY_PATH` is never set, so firmware tools keep the
firmware's libraries; a firmware `LD_PRELOAD` is dropped for these programs.
A script from a package (`#!/usr/bin/python3`, `#!/usr/bin/perl`) gets a
wrapper that runs it with the wrapped interpreter. `bin/.jpkg-env` sets what
relocated programs need, only for what is installed: `PYTHONHOME`, `PERL5LIB`
(Ubuntu perl's `@INC` under the root), `GCONV_PATH`, `TERMINFO_DIRS`,
`SSL_CERT_FILE` / `CURL_CA_BUNDLE` / `GIT_SSL_CAINFO`, `OPENSSL_CONF`, `TZDIR`,
`GIT_EXEC_PATH`, `GIT_TEMPLATE_DIR`, `NMAPDIR`, `TESTSSL_INSTALL_DIR`, `MAGIC`,
and `LC_ALL=C.UTF-8` when another locale is asked for (only the C locales exist
here). The loader is started once after `libc6` is installed, as the proof that
it runs on this kernel; the result is in the log (`linuxpkg`).

John the Ripper needs one file more than the environment can give it. Ubuntu's
build has `/etc/john/john.conf` compiled in and no option to move it, while the
package's copy is unpacked into `root/etc/john`; on the firmware's read-only
`/etc` the built-in path never exists, which is the
`fopen: /etc/john/john.conf: No such file or directory` error. So the config is
copied to `~/.john/john.conf`, the private file john reads before that path,
with `$JOHN/` spelled out as `root/usr/share/john` (where `john-data`'s
charsets and `password.lst` are). A `john.conf` that did not come from JukaHub
is never replaced. The folder is the one the password database gives for the
user john runs as (`getpwuid`), not `$HOME`.

The Terminal puts `bin/` first on `PATH` for its commands. Nothing else in
JukaHub or the firmware sees it.

`libc6` itself is installed from the verified index like any package (same
release line as the programs). The pinned runtime GreenOvercast uses
([Private C runtime](PRIVATE_GLIBC.md)) is separate and unchanged.

## What is different from a real Ubuntu

- **No maintainer scripts.** There is no dpkg; `postinst` and friends never
  run. The two things they would do that matter here are done in Go: the CA
  bundle (`etc/ssl/certs/ca-certificates.crt` from Mozilla's roots in
  `ca-certificates`) and links. `update-alternatives` does not exist, so names
  such as `editor` or `awk` that Ubuntu makes with it are missing; shared
  libraries that Ubuntu reaches through alternatives (BLAS, LAPACK) are on the
  loader's path directly.
- **No services or daemons.** Nothing starts at boot, no users are added, and
  systemd units and init scripts are not unpacked.
- **A small "system" set is never installed**: `dpkg`, `debconf`
  (`debconf-2.0`), `cdebconf`, `ucf`, `install-info`, `init-system-helpers`,
  `init`, `systemd`, `systemd-sysv`, `sysvinit-utils`, `lsb-base`, `adduser`,
  `passwd`, `login`, `base-files`, `base-passwd`, `usr-is-merged`, `usrmerge`,
  `libc-bin`, plus every package Ubuntu marks *Essential* (coreutils, bash,
  tar … — the firmware's busybox stands in) except `perl-base` (it holds
  `/usr/bin/perl`) and `ncurses-base` (terminal descriptions). Recommends are
  not followed; `ca-certificates` comes with OpenSSL/GnuTLS and `ncurses-base`
  with ncurses, because nothing would work over TLS or in a terminal without
  them.
- **exFAT/FAT cards.** No symbolic links and no Unix modes beyond the mount's.
  Ubuntu's merged `/usr` is applied while unpacking (`bin/`, `sbin/`, `lib/` go
  into `usr/`), so the big folder links are never needed. A link to a file is a
  real symlink where the card can hold one, otherwise a copy of its target made
  after the whole run is unpacked (and made again when the target's package is
  upgraded). A program's other names (`python3` → `python3.12`, git's builtins)
  are not copied: their wrappers start the target under that name. Links to
  folders are left out. Names FAT cannot hold (`Foo::Bar.3pm`, a backslash as
  in systemd's `dev-disk-by\x2dlabel.mount`) and control characters are
  skipped rather than failing the package; a path that leaves the root still
  fails it. The card ignores case, so file ownership is compared
  case-insensitively, and a file whose name is already a folder (another
  package's `Foo/` against `foo`), or a folder whose name is already a file
  (with what it holds), is left out with a log line instead of stopping the
  install.
- **Wrappers.** One wrapper the card refuses does not stop the others: every
  program still gets its own, and the first failure is reported. An install
  whose program has no wrapper afterwards (a run that ended before they were
  written) writes them again and, if that does not help, says which package
  put the program on the card and why it cannot be started.
- **Dependencies left out on purpose.** A caller can install a package
  without some of its Depends (`linuxPkgEnsureSkipping`; the Audit toolkit's
  Aircrack-ng leaves out `ethtool`, `hwloc`, `iw`, `python3`, `rfkill`,
  `usbutils` and `wireless-tools`). The set is recorded with the package in
  `status.json` (`skip_deps`): `apt upgrade`, the repair of a half-installed
  package, `remove` and `autoremove` leave those out for it too, and the same
  package needed by something else is still installed. A left-out package that
  an earlier run left half-installed is not repaired by that install, nor is
  any other dependency left half-installed that no installed or planned
  package needs (`apt install <name>` repairs it, `apt autoremove` removes
  it); an install without left-out dependencies repairs them all.
- **Less on the card.** Documentation, manual pages, info pages, translations,
  lintian overrides and bug-report helpers are not unpacked.
- **Space.** A first `apt update` downloads about 20 MB of index (kept, so later
  updates fetch only what changed) and the compact index takes about 30 MB.
  Python 3 is roughly 25 MB downloaded and 80–100 MB on the card with its
  dependencies; Perl about 30 MB on the card. Every install checks free space
  first.
- **Interrupted runs.** A package whose files were being written when a run
  stopped (X in the Terminal, leaving the Terminal, a pulled card) is marked
  half-installed and unpacked again by the next install or upgrade. Programs
  that are running keep their old files: new files are written beside them and
  renamed into place.
- **ffmpeg** is not in the page's list: Ubuntu's build pulls in a desktop's worth
  of audio, video and GPU libraries. JukaHub installs its own static ffmpeg
  where it needs one. `apt install ffmpeg` still works if you want it.

## Status

Written 2026-11-18 without a Go toolchain: statically checked, not yet built,
and unverified on a device. To confirm on a TrimUI: glibc 2.39's loader on
kernel 4.9 from the exFAT card (the GreenOvercast probe suggests it works),
Python 3.12 and Perl 5.38 starting through the wrappers, the HTTP fallback,
the zstd/xz `.deb` decoding speed on the A133, and the space a Python install
really takes.

2026-11-19 (unbuilt, unverified on a device): dependencies left out per
package (`skip_deps`), unwritable member names and file/folder clashes skipped
instead of failing the package, wrappers written past a failure, the Audit
toolkit's failure sheet and `audit: … install failed` log line, Nikto's Perl
modules, and the quiet-moment Python/Perl install. To confirm on a TrimUI:
Aircrack-ng installs from the Audit toolkit and its **Version** answers; Nikto
installed before this update gets XML::Writer and JSON on its first
**Terminal** or **Version** and then starts; Python and Perl arrive by
themselves after the first start on an idle device (log: `audit: installing
… for the Audit toolkit at a quiet moment`).

## Installing with apt-get on a development machine (proved 2026-12-05)

The sections above describe JukaHub's own installer on the TrimUI. This one is
the other path: plain `apt-get` on a real Ubuntu, which is how the catalogue's
packages and commands are checked while no handheld is attached. It was run on
this machine's WSL distro (`Ubuntu-24.04`, `apt 2.8.4`, amd64, default user
root) on 2026-12-05.

**Commands, in order.** Nothing else was needed — no repair step:

```sh
df -h /                                  # headroom first (see below)
apt-get clean                            # drop downloaded .debs from an earlier run
apt-get update                           # exit 0, 6.2 MB of index fetched
dpkg --audit                             # empty: no half-configured package
DEBIAN_FRONTEND=noninteractive apt-get install -y cowsay sl pv htop   # exit 0
```

apt said: `0 upgraded, 7 newly installed, 0 to remove and 48 not upgraded.
Need to get 456 kB of archives. After this operation, 1351 kB of additional
disk space will be used.` The four asked for plus three dependencies
(`libncurses6`, `libnl-3-200`, `libnl-genl-3-200`).

**Verified installed and running** (not just "would install"):

| Package | `dpkg -s` | Running it |
|---|---|---|
| `htop` | `Status: install ok installed`, `Version: 3.3.0-4build1` | `htop --version` → `htop 3.3.0` |
| `pv` | `Status: install ok installed`, `Version: 1.8.5-2build1` | `pv --version` → `pv 1.8.5` |
| `cowsay` | `Status: install ok installed`, `Version: 3.03+dfsg2-8` | `echo hi \| cowsay` drew the cow |
| `sl` | `Status: install ok installed`, `Version: 5.02-1` | `/usr/games/sl` ran its animation |

`apt-get update` finished with exit status 0, no `dpkg` or lock errors, and
`dpkg --audit` printed nothing before and after the install.

**Repairs needed: none.** The previous session's 100 %-full disk had not left a
broken apt behind: no `dpkg was interrupted`, no half-configured package, no
stale lock (the three `/var/lib/dpkg/lock*` files were empty and owned by root,
which is normal) and the package lists were intact. If that state does happen,
the order that fixes it is:

```sh
dpkg --configure -a          # finish whatever was interrupted
apt-get --fix-broken install # then let apt settle the rest
apt-get update               # and only then install
```

**Disk space this needs.** The index under `/var/lib/apt/lists` is about 30 MB
after `apt-get update`; downloads land in `/var/cache/apt/archives` and briefly
take the size of every .deb being installed (this batch: 456 kB), and the
installed files take a little more than that (1.4 MB here). A single small tool
is therefore tens of megabytes at worst, but `apt-get upgrade` on a fresh noble
image can pull several hundred — so keep **at least 1 GB free** before a batch
install (2 GB comfortable) and run `apt-get clean` afterwards. On this Windows
host the room came from the Go build cache and its temp directories
(`go clean -cache`, `%LOCALAPPDATA%\Temp\go-build*` and `go-link*`), which are
pure build output and hold no user data; together they took C: from 20 GB to
22 GB free. Nothing in a user's home directory, documents or game saves is
touched by any of this.

Note that this installs into the WSL distro, not onto a TrimUI: it proves the
commands, the mirror and the disk arithmetic, not the handheld's own installer.
