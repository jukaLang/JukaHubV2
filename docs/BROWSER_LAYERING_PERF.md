# Browser layering performance on heavy JavaScript pages

This note records the repeatable heavy-JavaScript layering benchmark and the
before/after measurements for the layering/painting hot-path work.

## Harness

`player/webpage_layers_heavybench_test.go` builds a synthetic heavy page:

- 120 static cards plus 420 cards created and mutated by a page script
  (`createElement`, `appendChild`, `textContent`, `querySelectorAll`,
  `setAttribute`, `className`): 2640 laid-out blocks, 4407 boxes, 400 layers
  (the page layer cap), 940 floats and 5739 rows.
- Nested positioned layers with opacity, filter, clip-path, mask, transform,
  box-shadow and a fixed HUD.
- Each measured frame moves a spread of positioned layers (including the fixed
  HUD layers), invalidates the layout cache as a live style change does, then
  times the real layering pass (`browserPageLayout` / `layoutFor` /
  `computeLayoutAt`) and the real paint pass (`drawWebDocument` on the
  headless browser renderer) separately.

Run it with:

```
cd player
go test -vet=off -count=1 -run '^TestBrowserHeavyJSFrames$' -v .
```

The test also guards the hot path relative to the recorded baseline: a frame
must stay within **75% of the baseline** frame and layout times — at most
**596.97 ms/frame** and **516.40 ms/layout** (baseline: 795.96 ms/frame,
688.54 ms layout). The optimized run (190.76 ms/frame, 122.62 ms layout) has
about 3.1× and 4.2× headroom for machine noise; a run under heavy concurrent
build load measured 537.74 ms/frame and 366.14 ms/layout and still passed,
while a regression to the baseline fails both budgets. `TestBrowserHeavyJSGuardThreshold`
checks the threshold logic against the recorded baseline and optimized numbers
directly.

## Recorded runs (same harness, same machine)

Baseline, before any optimization:

```
HEAVYJS frames script=666ms ran=true parse=231ms firstLayout=559ms layers=400 floats=940 blocks=2640 boxes=4407 rows=5739 frames=6 moved=true avgLayout=688.538ms avgPaint=107.421ms avgFrame=795.960ms
```

After the optimizations:

```
HEAVYJS frames script=352ms ran=true parse=146ms firstLayout=151ms layers=400 floats=940 blocks=2640 boxes=4407 rows=5739 frames=6 moved=true avgLayout=122.621ms avgPaint=68.135ms avgFrame=190.757ms
```

Average per-frame layering + paint time dropped from **795.96 ms to 190.76 ms**
(about **4.2× faster**); layout alone dropped from **688.54 ms to 122.62 ms**
(about **5.6× faster**). Paint also dropped from 107.42 ms to 68.14 ms.

## Dominant cost fixed

CPU profiling (`go test -cpuprofile`) of the baseline showed
`(*webLayouter).boxFlowRectUncached.func1` at 27% flat / 31% cumulative of all
samples. For every containing-block lookup, `boxFlowRectUncached` walked every
row, run, picture and CSS float on the page, checked `webBoxesHave` for the
queried box, and called `run.Font.SizeUTF8` (a cgo/FreeType trip) for every
matching run. With hundreds of positioned layers and thousands of rows this
was O(boxes × rows × runs) per layout, and the same text was measured again on
every frame.

Fix in `player/webpage_flow.go` / `player/webpage.go`:

- `boxFlowEnsureScan` scans the page's rows, runs, pictures and CSS floats once
  per layout and builds the ink extent of every box in one pass, measuring each
  run's text once. `boxFlowRectUncached` then reads the box's extent from that
  map. During the flow pass (while rows are still being appended) it keeps the
  single-box scan, so the page-wide scan is never rebuilt per block.
- `webTextSize` in `player/webpage_fonts.go` caches `font.SizeUTF8` answers
  across layouts (bounded to 16384 entries, faces are never closed). All
  webpage layout/paint call sites use it, removing repeated cgo text
  measurement on every relayout.
- `webLiftPositioned` in `player/webpage_layers.go` now looks up positioned
  roots through a box-ID slice instead of a map per run, and does not call
  `ownerOfChain` twice per run.

The remaining profile is dominated by SDL's software renderer draw calls
(`SDL_RenderGeometry`, `RenderCopy`, `RenderFillRect`) in the headless test
harness, not by the layering bookkeeping.

## Further pass: layout bookkeeping, mask sampling and allocations

A second profile after the first fixes showed the remaining layout cost in
bookkeeping rather than text measurement, and a lot of GC work from copying
large `webBlock` values:

- `paintContainerBoxes` removed a wrapper's partial direct-block paints with
  `removeBoxPaints(id)` once per wrapper, and each call rescanned every rect
  and background on the page. It now collects all wrappers first and drops
  their old paints in one pass each over `Rects` and `Backgrounds`.
- `webLiftPositioned` tested every positioned element against every over-layer.
  It now sorts the over-layers by top edge and checks only layers whose vertical
  band can overlap the element.
- `boxFlowEnsureScan` reserved a map sized to the whole document for every
  nested layer sub-layout; it now sizes the extent map from the rows and images
  that sub-layout actually scans.
- During the flow pass (before the page-wide scan is ready), `boxFlowRect`
  scanned from row 0 for every box just opened. `layoutBlocks` now records each
  open box's starting row in `openBoxStart`, and the fallback scan starts there.
- `webApplyMaskToTexture` resolved a linear mask gradient per pixel. It now
  resolves the gradient once and builds a per-column or per-row factor table
  for axis-aligned linear masks (`to right` / `to bottom`).
- `layoutBlocks` copied a large `webBlock` per block and took its address for a
  few calls, forcing a heap allocation per block (about 250 MB over the heavy
  run). It now points `curBlock` and those calls at `blocks[i]`, pre-sizes the
  flow and float slices, and `layoutLayer` edits its own group's block copy in
  place instead of copying every layer's blocks again.

Measured after this pass (same harness; the machine had concurrent builds, so
treat frame wall times as noisy):

```
HEAVYJS frames script=482ms ran=true parse=201ms firstLayout=108ms layers=400 floats=940 blocks=2640 boxes=4407 rows=5739 frames=6 moved=true avgLayout=96.533ms avgPaint=76.905ms avgFrame=173.438ms
```

The layout-only time dropped from the earlier 122.62 ms to **96.53 ms** (-21%)
and the frame total from 190.76 ms to **173.44 ms** (-9%); the paint time is
within machine noise (68.14 ms before). A second run under heavier build load
measured `avgLayout=113.446ms avgPaint=119.435ms avgFrame=232.881ms` and still
passed the guard. Allocation profiling (`go test -memprofile`, `-alloc_space`)
showed total allocated bytes falling from **1202.25 MB to 776.52 MB** over the
heavy test after the `webBlock` copy fixes (-35%).

`TestBrowserHeavyJSFrames` and `TestBrowserHeavyJSGuardThreshold` pass, and the
full layering suite (nested effects, negative layers, opacity, stack, blend,
transform, group, mask, clip-path, filter and big-site tests) passed.

## GPU evaluation

The project's real targets use SDL's GPU-backed renderer (OpenGL ES on the
handhelds). The browser already uses GPU paths where they pay off:

- group surfaces for opacity, filter, clip-path, mask and transformed layers
  paint into `SDL_TEXTUREACCESS_TARGET` textures and composite them through
  `SDL_RenderGeometry` (`drawWebGroupSurface`, `drawWebLayerGroup`,
  `drawWebAffineLayer` in `player/webpage_layers.go`);
- unchanged pages on handhelds are painted once into GPU page tiles and copied
  each frame (`player/webpage_tiles.go`), with fixed/sticky layers drawn over
  them.

The headless test harness creates a software SDL renderer
(`sdl.CreateSoftwareRenderer`), so it cannot measure or exercise GPU raster
speed. No separate GPU raster path was added: the direct painter already issues
SDL draw calls that the device renderer executes on the GPU, and the heavy-JS
workload changes layout every frame, which invalidates page tiles. A further
GPU-only path (for example shader-based layer compositing or GPU-side
rasterization of filters/masks) would require renderer-specific OpenGL ES/Vulkan
code outside SDL's portable API and a real GPU test device to verify; neither is
available in this environment.

## Further pass: cached blurred box shadows

The next profile of the same heavy-JS frame benchmark found paint was now the
larger share: `drawWebDocument` held 0.48 s of CPU samples, and 0.35 s of that
(73%) was inside `drawWebBoxShadow` → `webPaintFill` →
`SDL_RenderGeometry` (`RenderGeometry` itself was 0.37 s). Every visible card's
`box-shadow: 0 3px 10px` built three large translucent rounded fans per frame,
and the software renderer blended all three over the card area even though the
card's opaque background covers it; a whole shadow was 350 ms of samples. Blend
mode, mask, filter and clip-path work in Go (`webApplyMaskToTexture`,
`webFilterColorMatrix`, `webApplyFilterToTexture`) was only ~0.03 s combined,
so the hot path was the repeated translucent geometry, not per-pixel Go code or
allocation.

`drawWebBoxShadow` in `player/webpage_paint.go` now renders the blurred layers
once into a renderer-local shape-cache texture (`shapeKindBoxShadow`, added in
`player/shapeCache.go`; helper `drawWebShadowTexture`). The cache key is the
shape rectangle, radius, blur and the full shadow colour including alpha. On a
miss the same layers paint in the same order into a transparent target; on every
matching card and later frame one blended `RenderCopy` composites the finished
texture instead of redrawing and blending all three fans. Source-over
compositing is associative, so the visible result is the same, and the direct
painter remains the fallback when targets are unavailable, the shadow exceeds
`shapeTextureMaxSize`, or a copy fails. Entries share the existing renderer-
local LRU shape budget and are dropped when the renderer changes.

Measured on the same machine and harness immediately before and after the
change (the machine still had concurrent builds):

```
before: HEAVYJS frames script=530ms ran=true parse=211ms firstLayout=99ms layers=400 floats=940 blocks=2640 boxes=4407 rows=5739 frames=6 moved=true avgLayout=83.763ms avgPaint=85.030ms avgFrame=168.793ms
after:  HEAVYJS frames script=694ms ran=true parse=249ms firstLayout=99ms layers=400 floats=940 blocks=2640 boxes=4407 rows=5739 frames=6 moved=true avgLayout=92.879ms avgPaint=49.861ms avgFrame=142.740ms
after (quieter repeat): HEAVYJS frames script=591ms ran=true parse=226ms firstLayout=109ms layers=400 floats=940 blocks=2640 boxes=4407 rows=5739 frames=6 moved=true avgLayout=92.827ms avgPaint=49.290ms avgFrame=142.118ms
```

Paint fell from **85.03 ms to 49.86 ms** (about **41%**, and a repeat measured
49.29 ms; another run under load measured 59.58 ms paint, still well below the
old range). The frame total fell from **168.79 ms to 142.74 ms** (repeat
142.12 ms), and is below the recorded 173.44 ms second-pass baseline by 18%; one
noisy repeat measured 176.31 ms with layout at 116.73 ms while paint stayed at
59.58 ms. A post-change paint profile shows `drawWebDocument` samples falling
from 0.48 s to 0.28 s, `drawWebBoxShadow` from 0.35 s to 0.11 s (now one
`RenderCopy` of the cached texture) and `RenderGeometry` from 0.37 s to 0.04 s.

`TestBoxShadowPaintsEveryOuterLayer` and `TestInsetBoxShadowPaintsInsideTheBox`
pass, as do `TestBrowserHeavyJSFrames`, `TestBrowserHeavyJSGuardThreshold` and
the full layering suite (`ok jukahub/JukaHub 34.256s`). `gofmt` is clean on the
changed files. **Not checked on a handheld or a live heavy JS site**: timings
are headless software-renderer numbers on this PC.

## Further pass: fewer copies of large layer blocks

A memory profile of the same heavy-JS harness showed the layout pass was still
copying every large `webBlock` twice on its way into the layer pass:

- `computeLayoutAt`'s `layoutOnce` split the page into a `flow` slice and a
  `floats` slice, copying every float block into `floats` first. `layoutLayers`
  then copied each float block again into its layer group, one block at a time
  (`[]webBlock{b}` plus repeated `append` growth of the large struct). With 940
  float blocks per frame this spent about 62 MB on the intermediate `floats`
  copy and grew each group's slice several times.
- `layoutLayers` ranged over `blocks` by value (`for _, b := range blocks`),
  copying each `webBlock` into the loop variable; `layoutLayer` did the same
  while looking for the block that carries the root's box chain, and
  `layerAnchor`/`containmentAnchor` took `first` by value, copying it again.

The pass now:

- keeps float blocks in the merged slice and gives `layoutLayers` that slice;
  `layoutLayers` skips hidden and non-float blocks and copies each float block
  exactly once into its layer group;
- counts each layer's float blocks first, so each group's block slice is
  allocated at its exact size once (no append growth), and lone (`Layer == 0`)
  blocks still get a one-block group;
- loops over blocks by index and passes the carrier block to `layerAnchor` by
  pointer, so no loop iteration or anchor call copies a `webBlock`.

Allocation profile (`-test.memprofile`, `-alloc_space`) for the heavy test:

```
before: 817.00 MB total; computeLayoutAt.func4 flat 210.86 MB (flow 148.37 + floats 62.34)
after:  755.22 MB total; computeLayoutAt.func4 flat 148.52 MB (flow only)
```

Total allocated bytes fell by about 62 MB (-7.6%), all of it the removed
intermediate float-block copy. Wall times on this PC are noisy (the same build
measured 84.83 / 121.20 / 93.29 / 148.81 ms layout and 44.07 / 68.22 / 49.05 /
64.78 ms paint across runs, with `avgFrame` 128.90 to 213.59 ms), so no
speedup is claimed from these runs; the removal is verified by the allocation
counts and by the tests. `TestBrowserHeavyJSFrames`,
`TestBrowserHeavyJSGuardThreshold` and the 114 layering, stacking, opacity,
blend, transform, mask, filter, clip-path, containment, sticky, inset and group
tests all pass.
