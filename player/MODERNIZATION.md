# JukaHub engineering backlog

Open tasks: **12**.

Open work an agent can finish and check without a person at the device —
builds, tests, static checks, scripted probes, screenshots it can read — plus
an ideas list. Finished work goes to the [changelog](../CHANGELOG.md); checks
on a handheld or a PC go to the
[hardware validation log](../docs/HARDWARE_VALIDATION.md).

Each task is `### ID — title (priority, size) [tags]` with **Where.** (the
files), **Done when.** (acceptance) and, where it is not obvious, **Verify.**
P0 blocks a release, P1 is current user pain, P2 planned value, P3 polish; S
is at most half a day, M two days, L a week (split anything bigger). [WIN]
needs a Windows build, [NET] the network, [OWNER] something only the owner has.

When a task is done: delete it, add the change under `[Unreleased]` in the
changelog, and put any device check in the hardware log. Every change keeps
`make check` and both release builds green. Ground rules: the 1 GiB Smart Pro
stays responsive (nothing blocking or allocating per frame on the render
thread); use the shared design and input-hint helpers; log with
`logDebug`/`logInfo`/`logWarn`/`logError`, never `log`; tests only for data
integrity, security, installers and outside parsers. See
[development](../docs/DEVELOPMENT.md) and [contributing](../CONTRIBUTING.md).

---

## Performance and graphics (PERF, GPU)

### PERF-7 — Trim heavy dependencies (P2, L) [WIN]
**Where.** goja (the Browser's DOM pass: `webdom*.go`, `webscript.go`),
gopsutil (`processes.go`, `systool_*.go`, `terminal.go`, `textbrowser.go`,
`plugnative.go`), zeroconf (`textbrowser.go`, `moonlight_discovery.go`,
`nas_ui.go`).
**Done when.** goja and the DOM pass sit behind a `//go:build !nojs` split (the
lite build shows pages as they arrived and hides Settings → Browser →
JavaScript); gopsutil gives way to `/proc` + `statfs` and two Win32 calls, and
zeroconf to a one-shot mDNS query that still finds Moonlight hosts and SMB
shares; features unchanged.
**Verify.** Size per package (`go tool nm -size -sort size`, the top ten) and
cold-cache build time before and after, in a new `docs/PERFORMANCE.md`.

### PERF-12 — Per-frame allocation sweep (P2, M) [WIN]
**Where.** `downloadsui.go`, list renderers, `textcache.go`.
**Done when.** `go test -bench` style allocation probes (temporary, not committed
as tests) show 0 allocs/frame on Home, Library and Downloads at rest.
**Verify.** pprof alloc profile of a 60 s idle session on Windows attached.

### GPU-2 — Fewer render-target switches (P2, M)
**Where.** `shapeCache.go`, `dynamicbg.go` (`bgGrads`), `iconatlas.go`,
`warmSceneCaches` in `bootwork.go`.
**Done when.** Bakes are batched (one target switch per cache per frame, or
software surfaces uploaded once), and a scene change on the device has no frame
> 50 ms caused by baking.
**Verify.** framestats histogram during scene changes before/after.

### GPU-3 — Geometry instead of textures for flat shapes (P3, M)
**Where.** `shapeCache.go`, `ui_glass.go`, `backgroundfx.go`; `glass_real.go`
and `liquidbg.go` show the allocation-free `RenderGeometry` pattern.
**Done when.** Backdrop glows and glass fills draw through geometry where a
measurement says it is cheaper; the texture path stays for the software
renderer.

---

## Architecture (ARCH)

### ARCH-3 — Package split, step 3: models and parsers (P2, L) [WIN]
**Where.** PDF (`pdfreader.go`, `pdfv_doc.go`), EPUB/HTML reader (`reader.go`),
web page model (`webpage*.go`: split layout from drawing), feeds/podcasts,
M3U playlists, patch engine (`patch_*.go`: journal, staging, signatures),
emulator catalogs (`emusystems.go`, compat tables), media library scanner
(`mlib.go`), JSON stores (atomic write + `.bak` from `config_health.go`).
**Done when.** Each moves with SDL-free code only; one PR per package.

### ARCH-5 — Shrink the main loop (P2, L) [WIN]
**Done when.** The loop body is a short sequence of named phases (input, update,
draw, present, pace) in their own files; `core.go` is split by responsibility
(render helpers, triggers, video entry points) without behaviour change.

---

## Build, tests and CI (BUILD, TEST)

CI runs two jobs on a push (`ci.yml`) and the slow checks weekly
(`weekly.yml`); new checks go to `weekly.yml` or to `make` targets, never to a
new per-push job.

### BUILD-6 — The Box64 pack reaches a release (P1, S) [NET]
**Where.** `.github/workflows/wine-runtime.yml`, `docker-image.yml`
(`build-wine-runtime`, `attach-wine-runtime`), `player/native/build-runtimes.sh`
(`wine`, `ALLOWED_NEEDED`), `.github/scripts/build-root.sh`.
**Done when.** A push's release carries `JukaHub-Wine-linux-arm64.zip` whose
BUILDINFO shows only `ALLOWED_NEEDED` libraries, nothing newer than GLIBC 2.31
and `box64 --version` 0.4.4; the advisory step prints `wine-10.0` or names the
next fix; a push with unchanged inputs says "Reused … from run N".

### TEST-16 — A supported OpenSSL in the Remote Play helpers (P2, S) [NET]
**Where.** `player/native/build-helpers.sh` (native mode), `remote-play-helpers.yml`
(add `perl` for OpenSSL's configure).
**Done when.** OpenSSL 3.0 or 3.5 LTS is built `no-shared` from a
checksum-verified tarball into `DEPS_PREFIX` and found through
`-DOPENSSL_ROOT_DIR`; `BUILDINFO.txt` names its version; NEEDED is unchanged.

---

## Reliability and updates (REL)

### REL-8 — One reproducible release pipeline with an SBOM (P1, M) [NET]
**Where.** `.github/workflows/release.yml` (tags) and `docker-image.yml` (each
push to main), `.github/scripts/trimui-build.sh`, `player/build.bat`,
`player/release.sh`.
**Done when.** One release workflow (pull requests build but never tag); every
release build uses `-trimpath`, `SOURCE_DATE_EPOCH` and pinned toolchains and
carries an SPDX SBOM and SLSA provenance; asset names match `patch_swap.go`;
release notes come from the tag's CHANGELOG section.

## Languages (I18N)

### I18N-1 — The string catalogue, finished (P1, M)
**Where.** `i18n.go`, `player/i18n/`, the `SizeUTF8` call sites, a check under
`tools/`.
**Done when.** Plurals follow CLDR rules for each shipped language; every
measurement goes through the translated text; the first start picks the OS or
firmware locale when a catalogue exists; a CI check lists untranslated strings
per language; missing translations fall back to English.

### I18N-4 — Input methods (P2, L)
**Done when.** The on-screen keyboard has pinyin and kana composition with a
candidate strip (`vkeyboard.go` already has a suggestion strip); physical
keyboards get `SDL_TEXTEDITING` handling.

## Security and privacy (SEC)

### SEC-30 — Startup lock, the remaining paths (P2, M)
**Where.** `peernet.go`, `livebuilder.go`, the Steam OpenID return,
`powersleep.go` and the parked game loop in `main.go`, Reset settings, backup
restore, config history, plugin startup hooks, `bootlock_ui.go`.
**Done when.** While locked, paired devices' sync and hand-off, the Live
Builder and a Steam sign-in are refused; a game paused by sleep stays paused
under the lock; Reset settings, a restore or a config rollback cannot change
the lock without the code; plugin startup actions wait for the unlock; a PC
mouse can click the lock's power choices; the PBKDF2 cost is timed on the A133
(under about a second, else fewer iterations for new hashes).

---

