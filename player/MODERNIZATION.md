# JukaHub engineering backlog

Open tasks: **11**.

Open work an agent can finish and check without a person at the device —
builds, tests, static checks, scripted probes, screenshots it can read — plus
an ideas list. Tasks rejected in the 2026-11-30 pass are listed at the end,
with the exact reason each could not be finished here. Finished work goes to the [changelog](../CHANGELOG.md); checks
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

### I18N-1 — Six UI measurements in the shared community file (P1, S) [DONE 2026-12-04]
**Where.** `community.go`: the Community panel's row hint (`row.hint`) and
footer, and the diagnostics QR panel's "Scan to download" label, no-link
message, "Saved locally" line and footer — six direct `font.SizeUTF8` /
`medium.SizeUTF8` calls.
**Done.** All six measure through `measureUIText`, and the guard's six-site
community exception is gone (`TestNoUnmarkedRawTextMeasurement`: 329
translated sites, 71 raw content sites, nothing exempt). The row's value is
also clipped to the room the right-aligned hint leaves
(`communityRowValueWidth`), so a long value ends in "…" instead of drawing
under the hint and past the card. The hint and the footers were measured
after `hintLine` had translated their labels, so those four keep their
pixels; the QR label, its message and the "Saved locally" line are laid out
at their translated width. Not checked on a handheld: no screen was
available.

### I18N-4 — Input methods (P2, L)
**Done when.** The on-screen keyboard has pinyin and kana composition with a
candidate strip (`vkeyboard.go` already has a suggestion strip); physical
keyboards get `SDL_TEXTEDITING` handling.

## Security and privacy (SEC)

---

## Rejected this pass — 2026-11-30

Every remaining open task was reviewed for a result that could be implemented
end to end and verified in code here. None was taken, and no partial edits were
left behind:

- **PERF-7** (L, [WIN]) needs goja, gopsutil and zeroconf split behind build
  tags plus per-package size and cold-cache build-time measurements (its Verify
  asks for those, not an ARM64 build); that is a week-sized dependency change,
  not a same-pass fix.
- **PERF-12** (M) is defined by a 60 s idle pprof profile showing 0 allocs/frame
  on Home, Library and Downloads. The tree has a headless first-frame startup
  bench (`startup-bench.sh`) and an alloc-free frame-decision benchmark
  (`dirtyframe_test.go`), but no mode that measures allocations across 60 s of
  real Home/Library/Downloads frames; a layout probe would not prove the
  running frame. Smallest next slice: add that 60 s allocation mode to the
  dummy-driver loop, then record Home's baseline before optimizing.
- **GPU-2 / GPU-3** (M) are settled by render-target switches and frame-time
  histograms on the device; neither can be measured to the task's acceptance
  criterion without the handheld or a GPU-capture session.
- **ARCH-3 / ARCH-5** (L) move packages out of `main` and split a 7,800-line
  `core.go` without behaviour change. Both are multi-day, high-regression
  refactors and would be unsafe to land in one shared-tree pass. Smallest
  verifiable ARCH-5 slice: extract the pace phase into its own file.
- **BUILD-6, TEST-16, REL-8** (S/M, [NET]) need GitHub runners, a release
  artifact, or a checksum-verified OpenSSL/Box64 build to prove their done
  conditions; they cannot be verified on this machine and no partial CI edit
  was left.
- **I18N-4** (L) needs pinyin and kana composition with an on-screen candidate
  strip, plus `SDL_TEXTEDITING` handling. The editor has no composition engine
  and the task does not define a smaller complete slice; a kana-only or
  editing-only slice would not meet its done condition, so it was skipped. A
  later pass could open a separate SDL_TEXTEDITING task once the composition
  model is designed; it would not be described as I18N-4 done.
- **I18N-1** is explicitly blocked: its six UI measurements live in the shared
  `community.go`, which this pass must not finish.

The measurement sweep is unchanged by this triage: 398 direct `.SizeUTF8`
sites = 321 translated + 71 raw content + 6 blocked UI in `community.go`.

