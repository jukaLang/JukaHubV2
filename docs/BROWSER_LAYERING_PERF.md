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
