# Browser

The stock TrimUI firmware has no web browser, so links in the app (GitHub
issues, release notes, documentation) had nowhere to open. **Browser** is
JukaHub's own built-in browser, on the handheld and on a PC alike. It needs no
X11, Wayland, WebKit or Chromium, and it does not use WPE: it fetches a page
over HTTPS and draws it with JukaHub's SDL renderer. Every Browser entry and
every link elsewhere in JukaHub (chat, Wi-Fi sign-in pages) opens here.

Open it from **Apps → Browser** or **Start → Browser**.

## Full screen and the Select menu

The page fills the screen. There is no address bar, toolbar, chip row, top bar
or footer around it: on the Smart Pro's 720-line panel those took nearly half of
the height a page had. Everything they did is in the **Select menu** — press
**Select** (**M** or the Menu key on a keyboard, a right click with a mouse) and
a sheet opens at the right, with the page still in view beside it.

Across its top are **Back**, **Forward**, **Reload** and **Home**. Under them, in
this order: **Go to address**, **Search the web** (with the engine's name),
**Links on this page** (with their count), **Play video on this page** (see
[Videos and yt-dlp playback](#videos-and-yt-dlp-playback)), **Find on this
page**, **Zoom**,
**Link mode**, **Save this page**, **Saved pages**, **Open on your phone**
(**Open in WPE browser** on a handheld with it, **Open in web browser** on a
PC; see
[Taking a page elsewhere](#taking-a-page-elsewhere)), **Site info**, **Ad &
tracker filter**, **Dev tools**, **Signed-in sites**, **Forget sign-ins**,
**Full-screen pages**, **Browser settings**, **JukaHub issues** and **Close
browser**. The rows
never move: one that cannot act on the page on screen (Back with no history,
Site info with no page) is dimmed rather than removed, so the other rows stay
where your thumb learned them. The menu opens on Back — **Select** then **A**
goes back a page — or on Go to address when there is nothing to go back to. Up and
Down wrap round (Close browser is one press up from the top), L1/R1 jump five
rows, **A** acts and closes the menu, **B** or Select closes it. Two rows change
in place instead: on **Zoom**, Left/Right step the text size and **A** puts it
back to 100%; on **Find**, while a search runs, Left/Right step through its
matches and **A** starts a new one. **Forget sign-ins** asks twice, as the chip
did. A row's own shortcut on the page is named at its right — **Y** to search,
**X** for the links, **L2/R2** to zoom, and **F**, **Tab** and **I** while you
are using a keyboard — and the footer carries the clock and the battery level,
which the full-screen page has no top bar for.

What the toolbar showed is still on the page, in the top-right corner. For a
couple of seconds after a page loads a pill names its site, with a padlock for
the connection and the button that opens the menu; it comes back while the
mouse (or the right-stick pointer) is near the top of the screen, and clicking
it opens the menu. Under it sit the find count while a search runs (click it for
the next match) and **Link mode** while the D-pad walks the page's links (click
it to go back to scrolling). With a keyboard, **Backspace** or **Alt+←** goes
back, **Alt+→** forward and **F5** reloads, as in a desktop browser.

The classic layout is one switch away: **Settings → Browser → Full-screen
pages**, or the **Full-screen pages** row of the menu. Off, the address bar, the
toolbar chips, the cookie strip, the chip row and the shared bars come back as
they were, and Select still opens the menu. The choice is the
`browserFullScreen` key in `jukauser.json` (see
[Configuration](CONFIGURATION.md)).

## What it can do

* Open a URL from the address bar, with or without `https://`. The bar opens
  with the current address selected, so typing replaces it (BACKSPACE clears
  it) instead of appending to the old one.
* Follow links on the page without typing: press **X** (or `L`) to open the
  link picker, choose with the D-pad, and press **A**. Or press **Tab** (a
  keyboard) or pick **Link mode** in the Select menu (a gamepad; **B** goes
  back to scrolling) to switch the D-pad from scrolling to walking the page's
  links: Left/Right follow reading order,
  Up/Down follow the rows and pick the nearest column, and **A** opens the
  outlined link. The toolbar's **SCROLL** / **LINKS** chip names the mode you
  are in, so the D-pad's job is readable a frame later instead of living only in
  the toast that announced the switch; the chip is also a tap target, so touch
  can switch modes without the keyboard. Full screen, a **Link mode** pill in
  the top-right corner says the same, and the menu's **Link mode** row switches.
* Go **Back** through visited pages and **Reload** the current one. Back and
  Forward are served from an in-memory page cache (up to eight pages, 32 MiB
  of text and images), so returning to a page is instant instead of
  re-downloading it. **Reload** always asks the server again and replaces that
  cached copy.
* Open on the home page: out of the box DuckDuckGo Lite
  (`lite.duckduckgo.com/lite/`), whose page is built for a simple browser and
  so stays readable in the text browser, with the search box the first thing
  on screen — or the engine and the page chosen in **Settings → Browser** (see
  [Search engine and home page](#search-engine-and-home-page)). The first open
  in a run always goes there: a page the last run left behind in the saved
  config is not something this session chose. **Home** returns to the home page
  at any time, **Search** (Y) searches with the chosen engine, and **Issues**
  jumps to `jukaLang/JukaHubV2`'s issue list.
* Hand a page the built-in reader cannot draw to a browser that can: the
  desktop's own on a PC, the WPE browser once it is installed on a handheld
  (see [Taking a page elsewhere](#taking-a-page-elsewhere) and
  [The WPE browser](#the-wpe-browser)).
* Draw the first part of a big page instead of refusing it: a page larger than
  8 MiB is cut at the cap and the top of the page says so.
* Read GitHub issues, release notes, README files, documentation sites and
  other server-rendered HTML.
* Run the page's own JavaScript, so content a script builds — a framework app,
  a list fetched as JSON, lazy-loaded images, web components — is drawn too.
  See [JavaScript](#javascript).
* Draw what modern pages are built from: SVG logos and icons (inline, as
  `<img>` files and in CSS backgrounds), pictures inside lines of text (README
  badges, emoji, the icon in a link), inline-block nav bars, pagination and
  button rows side by side, icon tiles and avatars drawn at the width and
  height their CSS asks for, a sized pill whose label is too long keeping its
  width while the label clips or takes an ellipsis (Tailwind's `truncate`) —
  including a rounded pill, one inside an `opacity` group, one in a positioned
  layer, one beside a float, one in a sticky/fixed bar and one in a table cell
  — and a badge sized inside a sized button keeping its own, real bold and monospace
  code, soft shadows and
  inner shadows (the sunken well of a search field, an input's inner glow),
  `filter: drop-shadow()` shading cards, icons and buttons outside their box,
  and round avatars, with every line set on one baseline. Inline SVG draws its
  `<text>` and `<tspan>` labels as real glyphs (fill or stroke, alignment,
  baselines and letter spacing) and measures them for scripts through
  `SVGTextContentElement` (`getComputedTextLength`, `getSubStringLength`,
  `getStartPositionOfChar`, `getEndPositionOfChar`, `getExtentOfChar`), scales
  data-URI and remote `<image>` sources
  into their boxes (relative remote URLs resolve against the page, SVG file or
  sprite sheet), clips shapes with `<clipPath>` (including
  `clipPathUnits="objectBoundingBox"`), draws HTML inside `<foreignObject>`
  (text, blocks, inline CSS and data-URI pictures, clipped to its box and
  painted through SVG masks and filters), masks
  them with `<mask>` (luminance or
  alpha, solid or gradient masks), filters them with `<filter>` effects
  (Gaussian blur, offset, drop-shadow, flood, colour matrix, composite, blend
  and merge; CSS `filter: url(#id)` uses the same filters on HTML elements)
  and fills or strokes them with `<pattern>` tiles and `stroke-dasharray` dashes. Markers on paths, lines, polylines and polygons draw arrowheads and dots. External SVG sprite sheets
  (`<use href="icons.svg#id">`) are fetched and their symbols drawn too. CSS masks (`mask-image`,
  `-webkit-mask-image` and the `mask` shorthand, with up to four comma-separated
  layers combined by `mask-composite`: add, subtract, intersect or exclude)
  fade an element's background, text and children through linear, radial or
  conic gradients or picture masks, by alpha or luminance per layer, so a
  hero's fade-out edge, a soft image mask or a cut-out icon mask draws as the
  page asks. `clip-path` clips the element's surface to `inset()`, `circle()`,
  `ellipse()`, `polygon()`, an SVG `path()` with nonzero or evenodd fill, or
  a local inline SVG `<clipPath>` through `url(#id)`. [CSS_SUPPORT.md](../player/CSS_SUPPORT.md) lists
  exactly what is drawn.
* Decode a page's pictures in process — PNG, JPEG, GIF, BMP, SVG, WebP and
  AVIF — so a WebP hero picture or card photo draws even where SDL_image has
  no libwebp: a Windows `SDL2_image.dll` without `libwebpdemux-2.dll`, or
  stock Smart Pro firmware (`player/webpbuiltin.go`). AVIF decodes through a
  pure-Go port of dav1d (`gav1d/avif`), with no library to load at run time,
  so picture CDNs that answer with AVIF draw like any other format.
* Draw older and simpler pages the way a desktop browser does: table
  colours, widths, borders, padding, spacing and background pictures written
  as HTML attributes (`bgcolor`, `width`, `border`, `cellpadding`,
  `cellspacing`, `background`, `nowrap`), `<font>` colours and sizes,
  `<center>` and `align` (a centred table sits in the middle), numbered lists
  that start where the page says, footnote markers set small and raised,
  headings sized from the text around them, `rem` sizes that follow the page's
  root size, gradient headings swept across their letters (a horizontal
  `background-clip: text` ramp colours each glyph at its place in the
  element's box), and card titles cut with "…"
  after the lines the page allows (`line-clamp`).
* Set tables like a browser: every cell of a row reaches the row's bottom
  (backgrounds and borders included), and a cell's content sits in the middle
  of a taller row unless `vertical-align` or `valign` puts it at the top or
  the bottom. A cell with nothing in it (`<td>&nbsp;</td>`) keeps its column,
  so DuckDuckGo Lite's titles sit beside their numbers with the snippet
  under them, and a narrow column keeps its longest word whole while a long
  one beside it wraps.
* Draw serif text in a serif face (Georgia, Times and Wikipedia's headings;
  on the handhelds the embedded Lora), and break long words at their soft
  hyphens (`&shy;`) with a hyphen, as German and Dutch pages expect.
* Use the whole screen: the page is laid out at the full width of the view,
  as a desktop or tablet browser lays it out at its window's width, and the
  page's `@media` rules answer for that width.
* Stack the page the way a browser does: an absolutely positioned card,
  caption or badge is one layer with its heading, text and buttons, placed
  over the photo or section it belongs to (or, without insets, where its
  markup puts it); a `position: fixed` header, bottom bar or button is
  pinned to the screen while the page scrolls under it, and a sticky header
  is pinned whole (logo, menu and buttons) until its section ends (a sticky
  table header stays with its table). Layers, floats and sticky bars paint
  in `z-index` order inside their stacking contexts (each level of a nested
  chain decides for the layers under it). Two layers that tie on `z-index`
  — a positioned card at `z-index: 0` and a transformed or isolated section
  next to it, say — paint in the order their elements appear in the markup,
  never in the order the flow happens to reach them, which is the rule CSS
  states for equal `z-index` entries; a `z-index: -1` child paints inside
  the context it belongs to — over that context's own surface and under its
  words, the way CSS stacks a context as one unit — rather than under the
  whole page's text, an element that creates a stacking context without being
  positioned (a `transform` or `translate`, a `filter` or `backdrop-filter`,
  `isolation: isolate`, `will-change` naming one of those,
  `contain: paint`/`layout`/`strict`, or the `z-index` of a flex or grid item)
  is painted as one piece where the flow reaches it — its surface, its negative
  children and its own words together, after the page's text and floats and
  before a positioned layer with a positive `z-index` — so a line of the
  paragraph before it can never appear between its parts, and a `z-index: 5`
  flex item inside it sorts among that group instead of over the page. Three
  cases deliberately keep their older flow behaviour instead of becoming such a
  group: an element with an `opacity` below 1 (the reader fades it element by
  element), a box with `mix-blend-mode` (it takes the page's own ink as its
  backdrop), and a context whose subtree holds an absolutely positioned inline
  badge that has to stay in its line. An element without a height of its own is
  left alone too, since a group's content leaves the flow and its box height is
  what holds its place,
  a section's background stays under
  the code block or note inside it,
  and a card's surface reaches behind its photo.   A rotation or a scale paints: the element's layer is rasterised into an
  offscreen surface the size of its box and that surface is composited
  through the element's 2D matrix (rotate, scale, skew, `matrix()`, and the
  individual `rotate`/`scale` properties) about the element's
  `transform-origin` — the box's centre unless the page names a corner, a
  length or a percentage of the box — so a turned badge really is
  turned and a scaled card really covers the room it covers — while the box's
  place in the flow, its width and height and the text around it stay exactly
  where they are, because a transform never changes layout. Two shapes are
  nested: a transformed layer inside a transformed ancestor is composited
  through the chain of matrices, each applied about its own `transform-origin`,
  so a rotated badge inside a rotated card lands where the two rotations put it
  rather than where its own alone would. Two nesting shapes are still
  also painted inside their ancestor's surface — a negative `z-index` child,
  and a box inside a group whose element is translucent *and* transformed — use
  their own 2D transform there too: the surface already carries the ancestor's
  rotation, so the child's matrix is applied inside it, about the child's own
  box centre. That surface is larger than the ancestor's box by the margins
  its own matrix and the layers inside it need, so a child that reaches past
  the ancestor's bounds with the default `overflow` keeps its whole composed
  footprint instead of being cut off at the ancestor's edge; an ancestor that
  really clips (`overflow: hidden`, `scroll` or `clip`) still clips, at the
  ancestor's padding box, because that clip is applied when the layer is
  composited. A translucent element that also has a rotation or scale now
  becomes one such group surface (faded once, then turned), instead of being
  faded element by element with its transform dropped. A box inside an `opacity`
  group whose element is not itself a layer (a plain translucent wrapper without
  a height) keeps its old element-by-element painting.

  Three dimensions are composited too (`player/webpage_transform3d.go`): a
  layer with `rotateX()`, `rotateY()`, `rotateZ()`, `rotate3d()`,
  `translateZ()`, `translate3d()`, `scaleZ()`, `scale3d()`, `matrix3d()`, the
  individual `rotate`/`scale`/`translate` properties with a z component, or
  `perspective()` in its transform list paints into its surface and that
  surface is projected as a textured triangle mesh through its 4x4 matrix with
  perspective-correct texture coordinates. A parent's `perspective` and
  `perspective-origin` project transformed child layers — including a
  2D-transformed child — toward the eye point, so a `translateZ()` child grows
  and a `rotateY()` card becomes a trapezoid while its place in the layout
  stays fixed. `backface-visibility: hidden` drops a surface turned away from
  the viewer, `transform-origin` takes a third z value, `transform-box:
  content-box`/`fill-box`/`view-box` picks the origin box, and
  `transform-style: preserve-3d` chains nested 3D layers through their
  ancestors' matrices.

  A child of a translucent element that becomes a layer of its own — an
  absolutely or relatively positioned badge, a translated card or badge — is
  painted inside the group's surface and fades with the group, instead of
  painting at full opacity over the page. A child that carries its own
  rotation, scale or skew, blend mode, `filter`, `clip-path` or `mask` keeps its own
  paint pass, through its composed ancestor matrices, as before. A group too
  large for an offscreen surface collects no child, so its content is drawn
  element by element rather than disappearing.

  A positioned box that holds only positioned children paints its own surface
  again: a `position:relative` container with a background and one absolutely
  positioned child draws the child and the container's colour behind it. The
  container's only block was a layer marker, which paints nothing, so before
  this the container had no box on the page and its background never reached
  `layout.Backgrounds` — the page showed through the card. `layerSpacer`
  (`player/webpage_layers.go`) now keeps the container's line in that shape: a
  frame whose only blocks are markers, whose content therefore all left the
  flow, and which has a size and a surface of its own (a `height`, `min-height`
  or `aspect-ratio`, plus a background or border) gets one line that carries
  its box, with the character itself clear. The line is a line of the flow, so
  the container's surface paints where CSS puts it: before its negative
  `z-index` children in the page's context, and under its in-flow and positioned
  content. A box with no size of its own stays out of the list: in CSS it is
  only its padding, and a line would move the page. Measured by
  `player/webpage_layers_container_test.go` (pixels from the headless render):
  the red container with only a positioned child, the same box with one word of
  text (the control), a negative child of a plain container (red stays above
  it), a negative child of an absolute container, a negative child of a
  `z-index: 0` context (blue over the context) and an isolated box.

  The same rule covers the empty box the page sized: a spacer div, a skeleton
  bar, a coloured plate, a media frame whose only content did not load. In flow
  these elements generated no block at all, so a `height:100px` reached neither
  the flow nor the paint — the paragraph after it began at its top and its
  background was never laid. `boxSpacer` (`player/webpage.go`) now gives a block
  element that laid nothing out one line of its own when the page sized it
  (`height`, `min-height` or a ratio) and it is not positioned, floated, a flex
  item, a table part or an inline box; the character is clear, and the block
  keeps the element's own width, margins, padding, background, gradient,
  image, border, radius and shadow. The block is the element's direct block
  (`OwnsBox`), so the container pass does not paint a second copy over it. An
  empty element with no size of its own is still left alone: the old clearfix
  `<div style="clear:both"></div>` opens no line.

  A positioned box that is *sized by its insets* and holds only paint — a hero's
  scrim (`position:absolute; inset:0` with a colour or a gradient), a colour
  wash over a photo, a border-only frame — takes its width and height from its
  containing block, not from its own CSS. The layer engine measured that size, but its
  own-paint pass (`webLayerOwnPaint`) asked the style for a width and a height,
  found zeros, and returned: the overlay never painted, so a caption sat on an
  undarkened picture. The resolved size is passed in for a box stretched
  between opposite insets, and a background fill no longer answers
  `webPaintHasBoxEdges`, which had hidden the same box's border. Measured on the
  headless render (`player/webpage_layers_inset_test.go`): the red `inset:0`
  overlay now fills its 300 px hero (pixels at its top, middle and foot), keeps
  its blue 6 px border on all four edges, and stays inside a card 100 px from
  the left instead of painting across the page. With the size change off the
  tests find no overlay surface at all; with the edge change off the fill
  paints and its border does not.

  A `position:fixed; inset:0` overlay whose ancestor is a transformed, filtered
  or contained box belongs to that box, not to the screen (CSS makes the
  ancestor its containing block). It had the same empty surface, one branch
  over, and the ancestor often holds no text, so no run measured a rectangle to
  anchor it to. The layout now hands a containment ancestor's box to the fixed
  layers nested in it, and the overlay fills that box. Measured by
  `TestBrowserHeadlessContainedFixedInsetOverlayPaints`: with   the fallback off the overlay paints no surface and the test fails; with it on
  the overlay sits below its ancestor's 120 px band, is as tall as that
  ancestor, and the paragraph after the ancestor stays below it.


  `aspect-ratio` on a block now sizes its box and the flow under it. A box with
  the ratio and no height of its own is as tall as its width over the ratio —
  its declared `width` (capped by `max-width`), else its column, with the
  horizontal padding taken out for content-box sizing and put back
  (`webBoxUsedWidth`, `webBoxRatioHeight`) — whether its children fill it or
  not: `closeBox` pads the flow's rows to that height, `paintContainerBoxes`
  paints the wrapper at its declared width and ratio height (a 200 px wrapper
  around a paragraph used to paint the whole column), and `webBoxRect` keeps
  the layer pass in step. Ratio heights land on the text-row grid, so a 300 px
  box can be one row taller. Measured on the bundled fixtures: the boxes these
  rules size paint 4.1 M px² on CNN (was 150 k) and 173 k px² on Tailwind (was
  11 k); rows 1561 → 1603 on CNN and 854 → 870 on Tailwind, and per-frame
  layout and paint on CNN are not slower (40-run minima: layout 94 ms after vs
  113 ms before, paint 88 ms vs 104 ms). Pinned by
  `player/webpage_aspect_ratio_test.go`, whose three box tests fail when the
  change is switched off.

  `mix-blend-mode` blends: `multiply`, `screen` and `difference` are painted
  through the CSS compositing and blending spec's blend-then-source-over formula
  (`Co = αs·((1-αb)·Cs + αb·B(Cb,Cs)) + (1-αs)·αb·Cb`, with `αo = αs + αb·(1-αs)`),
  the layer's own `opacity` scaling `αs`, and `normal` unchanged: a red backdrop
  under a green `multiply` layer is black, `screen` lightens to yellow, and
  `difference` is the absolute difference per channel. All sixteen standard
  keywords (`overlay`, `darken`, `lighten`, `color-dodge`, `color-burn`,
  `hard-light`, `soft-light`, `exclusion`, `hue`, `saturation`, `color`,
  `luminosity`) now composite through the same formula, with `normal`
  unchanged. The backdrop is **the pixels already in the render target when the
  layer is composited**, which is what gives the isolation rule: a layer painted
  inside an ancestor's surface (a transform, an `opacity` below 1, a filter or
  `isolation: isolate` ancestor, and the page's own root) blends with that
  surface only — content painted outside it, and anything a later stacking
  context paints afterwards, can never be its backdrop. The group element's own
  paint belongs *inside* that surface, so it is part of the backdrop and not
  page ink behind the group: `webLiftGroupBackgrounds` moves an isolating
  ancestor that holds a blended descendant — its backgrounds, borders and images,
  marked `Lifted` so the page pass skips them — out of the flow paint and into
  the ancestor's own float, so the transform surface, the `opacity` group's
  target and `drawWebGroupSurface`'s target all contain it at the layer's own
  coordinates; an ancestor that is only `isolation: isolate` (no transform, no
  fade) gets such a surface from that pass. An ancestor whose only paint *is*
  its own background — an empty positioned box holding nothing but layers —
  never reaches the flow paint pass at all, so there is no record to lift; its
  background is built from its own box style (size, colour, radius) and painted
  into the group surface first, before any descendant. For a layer that does emit
  paint records, `webLayerOwnPaint` fills in the box's own background (colour,
  gradient or background image, with its radius) and its border edges — from the
  same style fields the flow pass reads, so widths, styles and colours match what
  a non-isolating box paints — and only for the parts of that box the paint does
  not already carry, attributed by the `BoxID` the flow pass stamps on every
  background and edge it emits (below). A partly transparent
  ancestor background therefore blends only where that backdrop has alpha. One limit is
  stated rather than hidden: a blend costs one read-back of the layer's own
  drawing area, so it is paid only by layers that ask for it. A layer that emits no paint blocks *and* no
  rows — an isolating box whose only paint is its own background or border, with
  nothing inside it at all — is laid out too: `layoutLayers` gives every layer
  without a paint group of its own a group, `syntheticLayerBlocks` builds the one
  root paint block it needs (the box's own style, and its enclosing boxes walked
  back through `webBoxInfo.parent` so `layerAnchor` can place it against its
  containing block), and `webLayerOwnPaint` then paints that box's own
  background and border exactly as a non-isolating box's are painted — so such an
  ancestor composites its own paint into the page once and nothing else. A box's
  own border also paints *before* the layers nested in it (`drawWebLayer` paints
  backgrounds, then borders, then `webPaintNestedLayers`), which is CSS's order
  and what lets a blended child blend against the border as part of the group
  backdrop. An edge with no colour of its own is resolved as currentColor through
  `webCurrentColor(st, doc)` — the element's computed `color`, not whatever text
  sits in the layer — and a background image or gradient is emitted as the same
  tiles the flow pass paints (`webBackgroundLayerGeometry`, `webBackgroundTiles`,
  `webFadeColor`/`webFadeGradient`, `webPaintOpacity`), so size, position and
  repeat are read from the style rather than stretched over the box. That agreement is
  measured, not assumed: `TestBrowserHeadlessIsolatingOwnPaintMatchesFlowControl`
  paints an isolating box and an identical non-isolating control with the same
  repeating ramp and requires the same tile rects (same sizes, same offsets from
  each box's own origin) and the same pixels at the same offsets. The surface does
  not build those tiles a second time — the block paint that builds it already did,
  with the flow pass's geometry — so `webLayerOwnPaint` only adds the box's own
  background colour when the surface carries no background layers at all. Painting
  both was a defect this closed: every tile was emitted twice, and the flat
  average-colour fill landed after the tiles it sits beneath, covering them.

  The flow paint stamps `BoxID` on every background and edge it emits, and
  `webPaintHasBoxBackgrounds` / `webPaintHasBoxEdges` attribute by that stamp, so a
  group surface paints exactly the parts of its own box the paint does not already
  carry. An isolating ancestor's border is left to the surface: `l.surfaceOwnsEdges`
  suppresses the block's edge emission when the block's box is the root of an
  isolating layer with an explicit size, so that edge has one emission and one colour
  source — `webCurrentColor(st, doc)` in `webLayerOwnPaint`.
  
  A rect's colour is the only source of an edge's colour: the rect loop paints
  `bg.Color` and nothing else (`webpage.go`), so there is no draw-time
  re-derivation from the style and no second colour path. That resolution is
  load-bearing, and the reason it once was not is fixed at the root: the style resolver used to bake currentColor into `BorderColor` while parsing
  (`if !st.HasBorderColor && st.HasColor { st.BorderColor, st.HasBorderColor = st.Color, true }`
  in `applyDecls`), so every uncoloured edge arrived at the paint with a colour
  already attached and no emitter ever asked `webCurrentColor`. That bake is gone;
  an uncoloured border stays uncoloured in the style and each emitter resolves it, as
  CSS does. Measured on the fixture (`border:12px solid`, `color:#0000ff`, a
  `mix-blend-mode:multiply` child over it): the band's centre at `(44,177)` is
  `{0,0,0}` — blue multiplied by the child's green — and the identical page without
  the border is `{255,255,255}` at the same offset; the layer carries the box's four blue
  edges (the test asserts the count and colour). Forcing `webCurrentColor(st, doc)` to a
  transparent colour in `webLayerOwnPaint` makes both border tests fail
  (`the surface's own border rects carry 0 blue edges`, `no blended pixel along the
  currentColor border at y=177`), and restoring it makes them pass with those numbers.
  
  The tile path is load-bearing too, and proved from the isolating box alone:
  `TestBrowserHeadlessIsolatingOwnPaintMatchesFlowControl` reads five tiles of period
  60 px off the isolating surface, requires consecutive full tiles to paint the same
  colour one period apart, and compares the whole set — sizes, offsets from each box's
  own origin and 27 sampled pixels — with an identical non-isolating control.
  Collapsing `webBackgroundTiles` to a single box-sized tile makes it fail (`the
  isolating surface carries 1 background tiles: the ramp was not repeated`) and
  restoring it makes it pass again.

  Four stacking tests ride with this work but are not proof of it:
  `TestBrowserHeadlessGroupKeepsPrecedingInlineTextOut`,
  `…IsolateGroupPaintsOverPrecedingFloat`, `…FlexItemZIndexStaysInItsGroup` and
  `…EqualZIndexKeepsTreeOrder` (all in `player/webpage_layers_stack_test.go`)
  assert the flow-placement key — they read `layout.Floats` for the group's
  `Phase`, `Z` and `Root` and check the pixel bands that placement produces.
  Measured: bypassing `drawWebGroupSurface`, bypassing `drawWebLayerGroup`,
  reversing the equal-`z-index` tree tie-break in `webPaintSortOrder`, and moving
  the in-flow group float from `webLayerAbove` to `webLayerFloat` each left all
  four PASS, so they do not depend on the group surface path or on the tie-break;
  the own-paint and currentColor claims above rest on the border and tile tests
  named there.

  A news card whose cover is `picture img{position:absolute;
  inset:0}` in a 16:9 frame stays in that frame — it is clipped to the card's
  column and drawn under the card's own headline, not across the page. Screen-reader-only headings and skip links no longer
  appear over the page, carousel slides outside their frame are hidden, and
  links and fields inside overlays, pinned bars and floated boxes are
  reachable with the D-pad and by tap (and, except on pinned bars, by
  find-in-page).
* Layer the page like a browser in the cases a modern page leans on: a hero's
  heading and buttons (`relative z-10`) stay over its `absolute inset-0`
  picture, which fills the hero instead of keeping its own height, and the
  badge, figure or video it floats or holds rises over that picture with it; a
  "Sale" or duration badge written as an absolutely positioned `<span>` sits
  on the card's corner instead of reading as a word before it; a `-z-10` picture in
  an `isolate` section shows over the section's colour; a pinned sticky
  header keeps its absolutely positioned logo, badges and floated parts; and
  a carousel's frame clips the captions of the slides inside its track.
* Draw the page's colours as written: every CSS colour form (the exact named
  colours, `hsl()`, `oklch()` as Tailwind 4 writes its palette, `color-mix()`,
  `light-dark()`, relative colours), black text on white and blue links when a
  page sets none, translucent text and surfaces as they look on what is behind
  them, and the page's light theme rather than its dark one. A link takes the
  link colour unless the page colours it, `<code>` and `<pre>` get no panel a
  browser would not draw, and the reader only replaces a text colour that would
  vanish into the surface it knows for it — never text over a photo.
* Put items where the page puts them: flex items as wide as their content, so
  `justify-content` sends a header's menu to the far end and centres a lone
  button; items centred to the pixel in a taller line or a fixed-height bar or
  hero; a row of cards ending level; a centred column (`align-items: center`)
  with its heading and button in the middle; an overlay's caption at the foot of
  its photo (`inset: 0`); and `transform: translate()` and relative offsets
  moving a box together with its background. A grid cell belongs to the element
  that asks for it, never to the boxes inside it: CNN's card list is itself a
  grid item, but its cards still take one line each, every headline and
  summary under the card above it, instead of stacking onto one cell and
  printing over each other.
* Draw the page's form widgets: `<progress>` and `<meter>` as rounded bars with
  their value centred in them, the fill in the page's `accent-color` when it
  sets one (else blue, or a meter's green/amber/red from `low`, `high` and
  `optimum`), and the track in the page's own `background` colour; a `<details>`
  summary opens and closes its section (the marker or the summary's own words,
  with the body kept out of the layout while closed), and a closed `<dialog>`
  stays hidden until it has `open`.
* Show the page's words, not invented ones: a search bar's magnifier built as an
  empty `<button>` with a background icon stays a button with no label (a
  `<input type="submit">` with no value keeps its HTML default, "Submit"), so a
  header or Yahoo-style search pill adds no stray "Submit" to its line.
* Generate a box only where the page does: an element that names no box of its
  own and has nothing to lay out (no text, picture, float, spacer or height) —
  the `<hr>` between a header's two bars, a `display: contents` wrapper, a
  hidden element the parser gave neither a box nor text — sits inside the boxes
  already open and does not end them. Closing the chain there padded the flow
  out to an ancestor's `min-height` in the middle of the page: CNN's
  `html { min-height: 480px }` floor ended at the header's rule and put 13 blank
  rows (468 px) above the first story. A block that does name boxes still ends
  them where it leaves them, so a wrapper's bottom padding and a `min-height`
  section still hold the space they declare.
* Size boxes as the page's CSS says: a padded button, badge, tag or inline
  `<code>` takes the room its padding and border take, with its background,
  rounded corners and border drawn round the text, and moves to the next line
  whole; links and labels straight inside a flex row are boxes of their own;
  a `width: fit-content` box is as wide as its text; and the cascade decides
  as a browser's does: `@layer` order (Tailwind 4), the later of
  `padding: 1rem` and `padding-top: 0`, and a reset's `margin: 0` on quotes
  and figures.
* Float figures, infoboxes and sidebars like a browser: a floated figure keeps
  its picture and caption together at the side of the text (Wikipedia's
  thumbnails and infobox, WordPress captions, the columns of a float grid),
  each line beside it is only as much shorter as the float needs, and the
  text has the whole width again below it. A box that cannot run under a
  float (a panel with a background, a picture, a table) sits beside it or
  below it, and clearfixes, `overflow: hidden` boxes, flex items and table
  cells keep their floats inside them. A padded card or panel is drawn at its
  full width, so its right padding is back and its lines stay inside its
  border.
* Keep the page's shape: type scale, colours, boxes and rules, flex rows and
  simple CSS grids (cards and icon+label pairs side by side), wrapped into
  further rows when needed, and positioned layers painted in their stacking
  order. Flex rows wrap at each card's stated
  width, basis or min-content floor, share spare space according to `flex-grow`,
  shrink down only to the longest unbreakable word unless `min-width: 0`
  removes that floor, and keep nested rows inside their parent cards. A row
  whose items still do not fit the column ends at the page edge: a row inside a
  fixed-height box (a header bar, a shelf of cards in a capped container) takes
  the excess out of every item in proportion to its width, the way a browser
  shrinks `minmax(0,1fr)` tracks below their content minimum, and lays each
  item out again at its narrowed width so its text wraps; a row that is not
  height-capped stacks into the column, as before. The reader has no horizontal
  scroll, and the cards kept the width and height measured for the row, so both
  kinds of row used to paint their last card past the right edge or overlap it. CSS grids keep their empty trailing columns
  and rows, reserve explicit `grid-template-rows` heights, and let items span
  or be placed across either axis (`grid-column: span 2`, `grid-row: 1 / 3`,
  `grid-row: 2`). Named `grid-template-areas` place cards by name
  (`grid-area: header`). `minmax()` floors and caps tracks; column
  `minmax(auto, <length>)` floors use the placed items' measured min-content
  width, and `repeat(auto-fit/auto-fill, ...)` computes its repetition count
  from the container measure. `grid-auto-columns` and `grid-auto-rows` size
  implicit tracks, and `justify-items`/`justify-self` align items across the
  inline axis as `align-items`/`align-self` do down the block axis.
  `align-content` distributes or stretches rows inside a taller grid
  container; `justify-content` does the same for columns. `space-between`,
  `space-around`, `space-evenly`, `stretch`, start, end and center all keep
  item alignment inside the resulting row areas.
  `grid-auto-flow: column` and `dense` fill columns and earlier holes instead
  of only appending rows. Row and column gaps count
  inside a multi-track span, and auto-placement walks into free cells around
  pinned items. Adjacent
  images directly under a flex row occupy separate cells. A card with several
  paragraphs stays one item.
* Paint a container at its own width, not at a descendant's. A card whose box
  owns no block has no laid rect of its own, so its surface comes from the
  union of its descendant text and pictures. A run may lend its box width only
  to the box that laid it (the innermost box it names): card 1 of CNN's hero
  took a deep descendant block's 491 px width — measured at the hero row's
  wider pass — and painted through card 2. A recorded box width also counts
  only when it fits the box's own `max-width`; a wider record is a measure pass,
  not a placement, and the descendant extent is used instead.
* Read streamed content where it stands. A React streaming-SSR page parks each
  finished part in `<div hidden id="S:n">` and ships a `$RC("B:n","S:n")`
  call that moves it into its `B:n` placeholder on load. The reader does not run
  that call, so a chunk would stay `[hidden]` and the page would lose its main
  column — Yahoo's homepage parks its top stories that way and rendered as a
  shell. When the page carries the swap call, an `S:`+digits element is shown
  with its `hidden` attribute and the sheet's own `[hidden]` rule ignored; a
  page without the call keeps `[hidden]` hidden. The paired
  `<template id="B:n">` placeholder is the same evidence, and it is the half
  the reader can always see: the pass that closes a page's tags writes script
  bodies out, so a rebuilt Yahoo arrives without the `$RC(` text and its
  stories used to be dropped again. A plain `<div id="B:n">` placeholder is
  not the streaming form and does not count. The chunk's blocks move to
  the block index of its `<template id="B:n">` slot, so it paints where the
  page's script would put it, not at the end of the document.
* Paint the page before its scripts. A load no longer holds the first paint
  until the script pass ends: the page as sent is published at once, its
  pictures and fonts start, and the pass runs beside it with a hard cap
  (`browserScriptWait`, 30 s), stopped by `webJSStopGeneration` when the cap is
  reached. When the preview is already a readable whole page (at least 48
  blocks and 1,200 bytes of text) and is not a site app, the cap is 4 s from
  the pass's start (`browserRichScriptWait`): pages such as BBC News and
  GitHub stop waiting for a long hydrate and keep the readable preview. The
  pass's result replaces the page only when the visible text or
  the number of pictures changed; a page whose scripts arrive at the same page
  (CNN) is never laid out twice. The legacy pass that re-parses
  `document.write` output is skipped when the page has no `document.write`
  literal.
* An ad leaves no space behind. The ad pass cuts the ad, its placeholder and a
  wrapper that held only ads and their labels, or only loading skeletons
  (a shimmer box is closed up like an ad's rubble but is not counted in the
  reader's tally). Layout also takes away every size of a box left with no
  text and no picture — height, min-height, max-height, aspect-ratio, width,
  min-width, max-width, the flex basis, the fill, the vertical padding and the
  vertical margins — even when the page set them inline or with a class: an
  emptied slot takes no row and no column. A box whose class or id names an ad
  slot or a skeleton also loses its own horizontal padding (the indent) and its
  horizontal margins, so those cannot shift its neighbours either; a box with
  any other name keeps them, because a list's indent is carried there. The
  placeholder line such a box leaves behind (the tiny invisible dot an empty
  element gets) is dropped in layout, so it paints nothing.
  A gradient, rule, border, outline or shadow still keeps its box, a background
  picture keeps it, a contentless shimmer banner the page paints with a real
  gradient keeps it, and so does a positioned or clipping frame with a layer
  inside it (the 16:9 media frame), or any box with a child box. An emptied
  wrapper that names itself an ad slot in its class or id collapses even when
  it is `position:relative` or `overflow:hidden`.
  The rendered proof is `TestWebEmptiedAdSlotLeavesNoRect`: an empty ad slot
  with inline width, min-width, max-width, height, min-height, flex basis,
  padding and margins sits between two paragraphs, the next line sits at the
  same X and Y and the page paints the same surfaces and rows as a control page
  without the slot. `TestWebEmptiedAdSlotCollapseIsWhyTheSpaceGoes` reruns the
  same page with `webSlotCollapseDisabled` (a test hook, never set in a build)
  and needs the slot page to take rows again: it measured 10 rows against the
  control's 3, so the collapse is what keeps the space. The flex-row test also
  fails with the collapse off, but for a different reason: the slot's box keeps
  its own size (`w=300 h=200 min-width=300 basis=300`), so the failure comes
  from the box measure, while the paragraph's left edge stays put because a
  flex row drops a child that paints nothing anyway. The block-flow test above
  is therefore the one that proves the row space is the collapse's doing.
* A narrow card holds its children inside its own box. CNN's top carousel
  shipped five 212px cards; two per row cut the headlines and a card's inner
  strip met its neighbour, so a card below 340px is laid out full width, one per
  row, and wide cards keep their single line. The cause is fixed as well: a flex
  item's blocks after the item's root are measured against the root's content
  box (its width minus its left and right padding), not the row's measure, and a
  wrapper's painted surface now grows to cover the rects of the boxes nested in
  it, so a card's height counts a strip below its text. A wrapper the page
  sized or clipped (`height`, `max-height`, `overflow` other than visible)
  keeps its own box and clips its content instead of growing over it
  (`TestWebFixedHeightCardKeepsItsBox`). Measured in a two-card
  wrapped row (`width:300px` each, 450px at the reader's 1.5 text scale): before
  the fix the card was `{18 41 450 181}` and its strip `{30 180 450 90}` — 12px
  past the card's right edge and 48px below its bottom; after it the strip is
  `{30 180 426 90}` and the card `{18 41 450 229}`, so the strip sits inside its
  card on all four sides while both cards stay side by side. `TestWebNarrowCards`
  `KeepTheirChildrenInside` (`player/webpage_carouselrow_test.go`) asserts both
  cards' widths, no overlap, every inner strip inside its own card, and every
  headline word inside a card; it fails without the two changes and passes with
  them.
* What a live load measures (normal scripts-enabled load, app width 986 px,
  first screen painted and saved as a PNG; run of 2026-12-12, fifth pass):
  Yahoo loaded in 9.674 s, 144 rows, page height 5184. Its first screen has a
  blank band of 540 px. The box dump names box 68, in block 0, as the only box
  over that band: it is **`position:fixed`** (the reader's `webPositionFixed`),
  CSS `width:320`, `height:480` (720 device px at the page's 1.5 scale),
  `display:flex`, column direction, `gap:24`, 8 child boxes, no text run and no
  image block. Its box rect reads `{24 36 438 720}` and the hero picture starts
  at `{30 756 926 520}`, while the Mail bar ends at y=216. Its grid span is
  `startGrid 1` to `endGrid 20`, 19 rows (684 px), and `Float` is false. That is
  a candidate, not a proof: the dump prints the box 68 line from the fixed
  layer's own sublayout (only a footer line reported the page pass), so
  `{24 36 438 720}` is that pass's local rect. A guard that cut the fixed
  block's rows out of the flow changed nothing: the page still laid out 144
  rows and the hero still started at y=756, so the fixed block is not what
  reserves the band. The next measurement is one render that splits the two
  passes by pointer and prints each main-pass block's `startGrid`, `endGrid`
  and box, to name the block or host placeholder that holds rows 6..21. No flow
  fix ships this pass and the band is still in the first screen; the earlier
  first-screen media prefetch bought no pixel and was reverted, CNN was not
  re-rendered, and the web suite was not run to an exit code.
* A raised element's own background stays under the text that follows it. A
  positioned element that overlaps a later layer is lifted into that layer so
  it is not hidden under it. Its own background would then paint above content
  that comes later in the document and is not inside it — Yahoo's page-wide
  wrapper, raised for a later layer, covered every story card below it in its
  own beige surface. The background now stays in the flow pass when later text
  lies in its rectangle and the text's ink meets it sideways; content that
  comes before it still lifts, so a card or a menu still covers what is behind
  it. This exception is only for a layer raised over an earlier layer: an
  earlier relatively positioned sibling with a higher z-index than a later
  one is lifted over it and its surface covers the later sibling's text. A
  static flex or grid item with a z-index paints in that same order when its
  grid cell overlaps a later sibling's cell. On the Yahoo capture this moves
  one background of the raised layer and keeps the layer itself, so the page
  still counts 4 layers, widest 980 px.
* Read the typography and box properties real sheets actually use: `font-size`,
  the `font` shorthand (`font: italic 700 18px/1.8 Georgia, serif` sets the
  size, weight, style and leading in one declaration; the family is the one part
  the reader drops), `font-weight`, `font-style`, `line-height` (number,
  percentage or length), `text-align`, `text-indent`, `text-transform`,
  `text-decoration`, `white-space`, `color`, `background-color`,
  `background-image` gradients, the `padding`/`margin` shorthands plus their
  per-side longhands, the logical spacing forms (`margin-inline`,
  `padding-block`, `margin-inline-start`, ...), two-axis logical inset
  shorthands (`inset-block`, `inset-inline`), `border` shorthands with their
  widths and colours, `border-radius`, `opacity`, and `list-style-type`
  (`decimal`, letters, roman numerals, `disc`, `circle`, `square`, `none`).
* Draw each border on the edge the sheet named: `border-left` and
  `border-right` are separate side bars, `border-top`/`border-bottom` are rules,
  `border` is an outline, and every one of them keeps the declared width (1px
  stays a hairline, 4px stays heavy) and the declared colour, including the
  colour carried by a shorthand (`border-bottom: 3px solid #c00`). An `<hr>`
  keeps its styling too: a coloured, weighted rule rather than the reader's own
  hairline.
* Approximate the properties a row grid cannot honour exactly, rather than drop
  them: a **linear gradient is painted as a real multi-stop ramp** (positions,
  `to top`/`to left` mirroring and angles are honoured; a ramp is drawn band by
  band, up to 96 bands, so a tall hero card stays cheap), while a radial or
  conic gradient — not a ramp — falls back to the average of its stops.
  `opacity` is blended into the colours that get painted, `border-radius`
  rounds the box (clamped to half its shorter side), and `line-height` becomes
  extra row slots so paragraphs get the leading the design asked for.
  `text-align: justify` is drawn left-aligned, because justification needs
  per-word spacing control the row grid does not have.
* Keep the cookies a site hands out, for the rest of the session. See
  [Cookies](#cookies).
* Resolve the value layer most sites build their theme on: custom properties
  (`:root { --brand: #0af }`, `var(--brand, #fff)`), `!important`, and `calc()`
  over `px`, `em`, `rem` and viewport units. A page whose palette lives in
  `--custom` properties keeps its colours instead of falling back to the
  reader's paper, and `getComputedStyle` resolves those custom properties plus
  SVG presentation attributes and inherited typography properties.
* Break long words and URLs when a page uses `overflow-wrap`, `word-wrap`, or
  `word-break`, and honour `text-overflow: clip` or `ellipsis` for one-line text.
  `flex-flow` and `place-content` shorthands control card wrapping and alignment.
* Apply the stylesheet rules that describe a screen. Linked sheets and inline
  `<style>` blocks share a 24 MiB allowance and follow their order in the page.
  Large sheets contribute complete rules up to that allowance instead of being
  discarded. Every `<style>` block applies to the whole page, as in a browser.
  `@media` width, height, orientation and aspect-ratio queries are answered in
  CSS pixels after the reader's text scaling. Page scripts see the same size,
  so a site's paired "phone" and "desktop" copies of a block keep exactly one; other
  feature queries apply. Blocks that only target `print` or `speech` are
  dropped: a print sheet hides the navigation with `display: none` and repaints
  the page for paper, which on screen reads as a page with its menu missing.
  `@supports` and `@layer` blocks are kept, because this reader does implement
  the properties they gate.
* Read native CSS nesting: a component rule can hold its own child rules,
  `&` refers to each parent selector, and nested `@media`/`@supports`/
  `@container`/`@layer` blocks keep their conditions. This is the form modern
  component CSS is written in, so a card's internal rules no longer disappear
  with the parent's declarations.
* Match selectors where it decides what is shown. Attribute selectors
  (`[hidden]`, `[data-theme=dark]`, Vue's `[v-cloak]`, Alpine's `[x-cloak]`) are
  evaluated, and so are the pseudo-classes a static page can answer (`:root`,
  `:link`, `:checked`, `:disabled`, `:not()`, `:is()`, `:where()`, `:target` …).
  `:is()` takes the specificity of its most specific argument even when that
  argument is the one that does not match, while `:where()` adds none. `:hover` and
  `:focus` never hold for styling, but a rule that *reveals* content through
  them (a CSS-only sub-menu or tooltip) still applies, since the handheld has
  no pointer to hover with. Rules for `::before`/`::after` boxes are skipped
  (the reader draws no generated content), and specificity counts as it does in
  CSS. A rule that would hide an element (`display: none`, `visibility:
  hidden`, `opacity: 0`) applies only when its selector certainly matches: the
  reader used to read every `[attribute]` and `:pseudo` selector as a match, so a
  site's `[hidden] { display: none }` or a cloak rule blanked the whole page.
  An element with the `hidden` attribute stays hidden, as in a browser, and a
  tag with a stray quote in it (`<img alt=don't>`) no longer stops the page from
  loading.

* Fold what the page folds. A `<details>` section draws its summary and its
  `[+]` / `[-]` marker, and keeps the body out of the layout until the marker is
  pressed — which is what a browser does, and what makes a GitHub issue whose
  crash log or screenshot sits behind one read as the issue instead of the log.
  The body is parsed and kept, so opening it is a re-measure rather than a
  second download; a section that ships `open` starts expanded, and nesting
  follows the outer section: a closed one keeps an open section inside it
  hidden too.

The HTML allowance scales with free memory from 8 to 64 MiB, with a matching
20 to 76-second download timeout. Anything past the chosen allowance is drawn
partially with a note at the top. The parsed page is shown before its image
pass finishes: each picture appears in place as its bytes arrive. The image
pass considers up to 600 page images and 64 video thumbnails and keeps 16 to
64 MiB of encoded image data, chosen from available memory, with an 8 MiB limit
for one image. It and the web-font pass beside it have 45 seconds of their own
from when the page is shown, not what is left of the load's budget, so the
pictures near the top arrive without waiting on the load's deadline; pictures
below the first screen arrive as the reader scrolls to them. Leaving the page
stops both. A page keeps up to 1.5 MiB of text, 8 000 blocks and 30 000 lines;
past that it stops.

### Pictures, hints and caching

* **Pictures below the first screen wait.** The first image pass fetches the
  pictures near the top of the page, plus any marked `loading="eager"` or
  `fetchpriority="high"`. Every other `<img>` — with or without
  `loading="lazy"` — is fetched the first time its box is painted, so a long
  front page does not download the story thumbnails below the fold. The fetch
  runs in the background with a few downloads at once and the page's own byte
  allowance; the placeholder is drawn until the bytes arrive. Scrolling back
  to a picture that already loaded draws it from memory.
* **The first pictures start with the page.** The raw markup's first few
  `<img>` pictures (up to 8, in document order, lazy and hidden ones left for
  the scroll) start downloading as soon as the HTML arrives, beside the style
  sheets and the script pass, as a browser's preload scanner does. The preview
  and the finished page take those bytes from the load's picture cache instead
  of fetching them again, so a hero picture is already on the wire while the
  site's CSS is still arriving.
* **Preconnect, dns-prefetch and preload hints start with the page.** A `<link
  rel="preconnect">` opens a connection to the host and keeps it in the
  browser's pooled transport; `rel="dns-prefetch"` resolves the name; a `rel="preload"`
  of an image, style sheet or font fetches that file before the parse or the
  first paint needs it. A preloaded image is also recorded on the page, so it
  is fetched even when its box is below the fold. Hints for blocked ad and
  tracker hosts are skipped, and a hint that fails never fails the page.
* **Answers arrive compressed with Brotli when a site offers it.** Every
  browser request — the page, its style sheets, its pictures and fonts, and
  the fetches and scripts a page's own code asks for — offers `gzip, deflate,
  br` and decodes the answer in process (`player/browser_compression.go`).
  Sites that serve Brotli send less than with gzip alone (Instagram's Explore
  HTML is 95 KB instead of 118 KB), so a page's document, sheets and scripts
  spend less time on the wire. A request that sets its own `Accept-Encoding`, a
  `Range` request and a `HEAD` keep their plain encoding rules.
* **Subresources have an HTTP cache.** Pictures and web font files keep their
  `ETag`, `Last-Modified` and `Cache-Control` with the bytes; linked style
  sheets use it too once their 15-minute memory entry has expired. A fresh
  entry (`max-age`, `Expires`) is served without a request. A stale one sends
  `If-None-Match` or `If-Modified-Since`, and a `304 Not Modified` reuses the
  stored copy; a `no-store` response is never kept. The cache is bounded to
  16 MiB on a PC and 8 MiB on a handheld, with 4 MiB / 1 MiB for one file, and
  it is emptied when the Browser lets its memory go. **Reload** skips it and
  fetches everything again.

### Redirects

A redirect reaches the reader in three shapes, and all of them are followed:

* **HTTP 3xx.** The client follows up to five hops, and every hop must stay on
  HTTP or HTTPS: a site cannot send the reader to a scheme this app cannot draw.
  The hops share the load's cookie jar, so a `Set-Cookie` on the first hop is
  already in hand on the next.
* **A page's own `<meta http-equiv="refresh">`.** "This page has moved" stubs and
  locale or login bounces arrive with a 200 and a body, so nothing follows them
  on its own — the reader would be left on the stub, whose telltale link is
  stripped along with the page's scripts. A load follows up to three of these,
  resolving the target against the page it came from and accepting it quoted,
  unquoted, spaced or as `URL=` in any case. While page scripts are on, a
  refresh inside `<noscript>` is not followed, just as a browser that runs
  JavaScript never reads `<noscript>`: that is where sites park the bounce to a
  "turn on JavaScript" or `/nojs` page, and the reader runs the page itself
  instead. With JavaScript off it follows them as before.
* **A script that navigates.** A page whose script sets `location.href`, calls
  `location.replace()`, opens `window.open(…, '_self')`, clicks a link or
  submits a GET form while the page loads goes where the script sent it (see
  [JavaScript](#javascript)), under a refresh's rules: three hops at most, never
  back to an address this load already showed, and only while three seconds of
  the load's budget are left. A site on the internet cannot send the reader to a
  LAN or `localhost` address this way.

Only a real redirect is followed. A refresh that names no target, names a
non-web scheme, asks to reload the same page, or waits longer than two seconds
(a page asking to be refreshed periodically) is left alone; a pair of pages that
point at each other stops at the hop limit instead of loading forever. All the
hops share the load's one 20-second budget, so a slow chain cannot extend it.

When a load ends somewhere other than the address it started from, the address
bar and the current Back entry move to the URL that actually loaded, and the
landing page is cached under it so Back is a map lookup rather than a second
walk through the redirect. The move happens during the render pass, never while
the address bar is being edited, and a correction for a page the reader has
already navigated past is dropped.

## JavaScript

A page's own scripts run before it is drawn, against a document the reader
builds from the page. They can read and change it (`querySelector`,
`innerHTML`, `createElement`, `classList`, `style` …), fetch data, set timers
and define web components, and what they leave behind is what the reader draws:
an article a framework renders into an empty `<div id="app">`, a list fetched
as JSON, lazy-loaded images, a cookie banner a script dismisses, `document.write`
output. The reader used to give scripts a stand-in document whose every lookup
answered `null`, so pages like that came out empty.

### What runs

* Classic scripts in document order — inline ones and downloaded ones, fetched
  side by side while the earlier ones run — then `defer` scripts,
  `DOMContentLoaded`, `async` and script-inserted scripts, `load`, and whatever
  those schedule. `document.write` inserts where the writing script stands, so
  old "write a script tag" loaders still work; a write after the page has loaded
  is ignored, as browsers do for asynchronous scripts.
* `<script type="module">` with `import`/`export`, `import()`, import maps and
  JSON or CSS modules. The embedded engine has no modules of its own, so each
  one is rewritten into a function before it runs; imported names stay live
  bindings to the exporting module, including across an import cycle, and a
  name the module has not defined yet reads as `undefined` until its definition
  runs. `nomodule` scripts are skipped, as in any browser with modules.
* `async` generator functions and methods (`async function*`, `async *m()`),
  `for await … of` and `yield*`. The embedded engine has no async generators of
  its own, so they are rewritten into plain generators driven by a small
  adapter: each `next()`/`throw()`/`return()` runs the body one step, `await`
  and `yield*` of an async iterable wait between steps, and `for await` reads
  both async and sync iterables.
* Timers and animation frames run on a virtual clock: a page that waits three
  seconds before showing its content costs no time, because the reader skips
  ahead to the next timer whenever nothing else is happening, and `Date` moves
  with it. A timer that asked for more than ten seconds is never skipped to —
  that is a "your session expired" notice or the next slide of a carousel, not
  content — each phase of the load skips at most 15 seconds, and one interval
  (or a timeout that re-arms itself) runs at most 100 times.
* `fetch` and `XMLHttpRequest`; `document.cookie`; `localStorage` and
  `sessionStorage`, kept in memory per site while JukaHub runs and never written
  to the card; `MutationObserver`; `IntersectionObserver`, which reports every
  element as visible — that is what makes lazy images load; `ResizeObserver`;
  custom elements with shadow DOM and slots; `history.pushState`; `URL`,
  `URLPattern`, `TextEncoder`; `ReadableStream` (including byte streams and
  BYOB readers), `WritableStream`, `TransformStream`, `TextEncoderStream`,
  `TextDecoderStream`, `CompressionStream` and `DecompressionStream` (the
  framework RSC and data-loader streams); `Request`/`Response` bodies from a
  `ReadableStream`; `crypto.getRandomValues`, `crypto.randomUUID` and
  `crypto.subtle` (digest, HMAC, AES-CBC/CTR/GCM, ECDSA P-256/384/521,
  ECDH, PBKDF2 and HKDF, with raw/JWK/SPKI/PKCS#8 import and export and
  `wrapKey`/`unwrapKey`); `ClipboardItem`, `navigator.mediaDevices` and
  permissive `trustedTypes` policies; and a stand-in for `Intl`, which the
  engine lacks, that formats numbers and dates the US-English way.
* `<canvas>` 2D drawing: `getContext('2d')` returns a real software 2D context
  (paths, rects, arcs, solid colours and linear/radial gradients, strokes with
  caps and joins and line dashes through `setLineDash`/`lineDashOffset`,
  `globalAlpha`, transforms, `clip`, `fillText`/`strokeText`/
  `measureText`, `drawImage` from images and other canvases, `clearRect` and
  `toDataURL`). Each canvas is an in-memory RGBA bitmap sized by its
  `width`/`height` attributes (default 300×150) or CSS, clipped to its box and
  serialized as a PNG image the reader lays out with the page, so its stacking,
  opacity and border radius follow the normal image path. `requestAnimationFrame`
  and `setTimeout` redraws show the last frame the script paints within the
  pass's budgets. Unsupported calls (patterns, conic gradients, `getImageData`,
  shadows, WebGL, `OffscreenCanvas`) are safe no-ops that leave the page and the
  rest of the script running; canvas text uses the reader's own Inter/serif
  faces rather than web fonts. See `player/CSS_SUPPORT.md` for the full surface
  and limits.
* Layout questions get plausible answers: an element that is shown reports a
  size on screen, so "has it scrolled into view yet?" checks pass, and
  `getComputedStyle` sees inline styles, the page's own `<style>` sheets and
  its linked stylesheet files, which start downloading beside the scripts and
  are waited for (up to 1.5 s) the first time a script asks — so jQuery's
  `.show()` shows a panel the site's stylesheet hides.

A shadow root a component attached is drawn in its element's place, with the
light-DOM children in their slots. The declarative form
(`<template shadowrootmode="open">`) and lazy images that keep their real
address in `data-src`, `data-srcset` or one of their cousins behind a
placeholder `src` are unfolded even on a page without scripts, as long as
JavaScript is on.

### Limits

Everything is bounded for the handheld's 1 GB and four slow cores:

| Limit | Value | Past it |
|-------|-------|---------|
| The whole script pass | 25 s of script work, up to 30 s (`browserScriptWait`) for the result, network waits included; 4 s (`browserRichScriptWait`) when the server preview is already a readable whole page (site apps keep 30 s or 35 s); less when the load's own deadline is near | the pass stops and the page stays as it was already painted |
| One script or task | 20 s | that script is stopped and the page goes on |
| A slow request | 5 s | the pass stops waiting for it, so a long-poll that never answers cannot hold the page (script downloads are waited for until the pass ends) |
| One regular-expression match | 2 s | the match throws a `RangeError` instead of freezing the load |
| Memory | 384 MiB of growth | the page is drawn as it arrived |
| Page size | 4 MiB, 60 000 nodes | the old `document.write`-only pass runs instead |
| Scripts | 256 runs, 16 MiB of code | further scripts are skipped |
| Requests | 160 per page, 24 MiB in all, 6 at a time, 15 s and 4 MiB each (12 MiB for a script) | the request fails as a network error |
| Pages running scripts | 2 | opening a new page stops the scripts of the page you left |
| Canvas bitmaps | 48 canvases per pass, 2048 px per side, 1.5 M pixels each | the size is clamped; a canvas over the image limit keeps its placeholder box |

A page that arrived with a fair amount of text and lost more than two thirds of
it to its scripts is drawn as it arrived: a script that tears down the server's
content and fails to rebuild it should not cost you the article. When the pass
cannot start at all, the old `document.write`-only pass runs instead, so a page
that defeats the new engine still shows what it showed before.

Browser requests carry a current Chrome identity. Device client hints stay
opt-in: after a secure origin sends `Accept-CH` for `Sec-CH-Viewport-Width`,
`Sec-CH-Viewport-Height` or `Sec-CH-DPR`, later requests to that origin send
the negotiated values. The viewport width and height are the same CSS-pixel
size the page's media queries and `innerWidth`/`innerHeight` use, so a server
and the layout do not disagree.

### What a page cannot do

The reader runs other people's code on whatever network the handheld is on, so
page scripts are kept on a short leash:

* **No local network from a public site.** A page from the internet cannot make
  requests to this device — where JukaHub's own Live Builder and companion
  services listen — or to the LAN (`192.168.x.x`, `10.x.x.x`, `.local` and
  `.lan` names …), and cannot navigate there either. The address is checked
  when the connection opens, so a site whose name starts resolving to a LAN
  address mid-visit gains nothing. A page opened from the LAN may reach the
  LAN — one with a LAN address or name, and one whose server turned out to be
  on the LAN when the page was fetched (a router's or a home server's page
  under a public-looking name the home network's DNS answers privately); only
  a page on `localhost` may reach `localhost`.
* **Cookies stay with their site.** A script's own requests carry cookies only
  for the page's own site, the way browsers treat `SameSite=Lax` cookies; a
  response from another origin reaches the script only when that server allows
  it (CORS), and `Set-Cookie` headers never do. `document.cookie` leaves out
  `HttpOnly` cookies and cannot overwrite them, only an https page can set a
  `Secure` cookie, and an https page cannot load anything over plain http.
* **Workers share the page's runtime; no sockets or databases.** `Worker` is a
  same-runtime compatibility layer rather than a separate thread: a blob or URL
  script runs in a dedicated worker global with `self`, `postMessage`, message
  listeners, timers, `fetch`, `crypto`, `URL` and `Blob`, structured-clone
  messages delivered through the page task queue, error events and `terminate`.
  Real service workers, IndexedDB and the Cache API are absent (service worker
  registration resolves to an inert registration so PWA boots do not throw), so
  pages that check for them take their fallback; `WebSocket` and `EventSource`
  exist but never connect; `<canvas>`
  has 2D drawing but no WebGL, `OffscreenCanvas` or pixel readback; media
  elements refuse to play (the reader's play
  card plays the video instead, see
  [Videos and yt-dlp playback](#videos-and-yt-dlp-playback)); and
  permission requests (notifications, location) are answered "no".
* Every locale formats as US English, and the only real time zones are UTC, the
  device's own and the fixed `Etc/GMT±N` ones.
* Sites that check whether a full browser is visiting — Cloudflare's "checking
  your browser", Google Search (see [Google needs a full
  web browser](#google-needs-a-full-web-browser)) and other bot walls — still stop at
  their check.

The ad and tracker filter applies to everything scripts request (see
[Ads and trackers](#ads-and-trackers)).

### Turning it off

**Settings → Browser → JavaScript** switches page scripts off and on. Off,
every page is drawn as its server sent it — which is also the quickest way to
tell whether something odd on a page came from its scripts: turn JavaScript off
and press **Reload** (Back and Forward show the copy that was cached when the
page loaded). The change applies from the next page load. The setting is
`browserJavaScript` in `jukauser.json` (see [Configuration](CONFIGURATION.md)).

With debug logging on (the default on a PC; `JUKAHUB_LOG_LEVEL=debug` on the
handheld), every page that ran scripts leaves a summary line in `logs.txt`,

```text
scripts on https://example.com/news: 14 run (1 failed), 212 tasks, 37 timers, 6 requests (180 KiB, 2 blocked), 2311 nodes, 640ms
```

followed by its first few script errors (`script error on …`), console output
(`js error: …`, at most 40 lines a page) and the reason when the pass stopped
early, took the old path, or a script navigation was not followed. Unhandled
promise rejections fire the page's `unhandledrejection` and `rejectionhandled`
events and appear in the log as `unhandled rejection: …`. Addresses in these
lines never include the query string, where tokens and search terms live.

## Site apps: Instagram and Facebook

**Instagram** and **Facebook** are site apps: shortcuts that open the built-in
Browser as a small container for one site. Find them on the Tabs Home **Main**
tab and in **Start → Tools**.

* Each app opens on its own start page: `https://www.instagram.com/explore/`
  for Instagram and `https://m.facebook.com/` for Facebook. Instagram's root
  page is a sign-up splash in the reader (its posts are built after a
  sign-in), while Explore loads topics, profiles and reels without an account;
  its Home, Direct, Reels and Profile links stay in the app. mbasic now
  redirects to Facebook's phone sign-in page, the same page www.facebook.com
  opens on a phone. The home and Start menu use each site's own glyph: the
  Instagram camera square and the Facebook "f".
* Facebook's sign-in page loads with the phone identity: the browser sends the
  Fetch Metadata headers Chrome sends (`Sec-Fetch-Mode: navigate` and its
  siblings), so the server does not answer with its "Error Facebook" page.
  The page shows its phone sign-in screen with the email and password fields.
  Its page script points the form at an XHR-only address
  (`/login/device-based/login/async/`), which answers a plain POST with a
  script payload instead of a page. The reader sends the same fields to
  Facebook's regular login address (`/login/device-based/regular/login/`, the
  one its no-script form uses), so the server handles the sign-in and its
  answer — the login page with its error, or the next page after a sign-in —
  loads like any other page (`siteapps.go siteAppFormAction`).
  The page writes its **Log in** button as `type="button"`, because its page
  script sends the form, and the reader does not run a `<button>`'s click
  handler (a script-drawn `div` button on an app page is pressed through its
  handler; see the Instagram bullet below).
  The reader drew that button as a plain label, so the form had nothing to
  press. Inside a Facebook form, a `type="button"` button that carries a
  `name` or `value` is read as a submit button (`siteapps.go
  siteAppButtonType`), so the page has three controls: email, password and
  **Log in**. The press sends the typed fields, the page's hidden inputs and
  the button's own name and value.
  Facebook's blue wordmark is a separate SVG file that the reader drew as a
  gray placeholder box. The Facebook sheet hides that logo image and draws the
  wordmark as blue "facebook" text above the form, and hides the empty globe
  button beside the language links
  (`webpage_adremove.go webFacebookCleanCSS`).
* Watch, profiles and posts open with the current mobile Chrome identity,
  because the older identity that gets the classic sign-in page receives
  Facebook's "This browser isn't supported" page on those addresses. The
  signed-out Watch page is a Bloks MComponents screen: the sheet removes its
  fixed bars, resets the fixed Bloks widths, heights and padding so the page
  uses the handheld's width, hides the icon-font glyphs that draw as dots, and
  wraps the sideways Reels scrollers into a two-column grid of cards with their
  pictures and view counts. Video posts span the column with the picture
  cropped to fit (`webFacebookCleanCSS`). The logged-out profile page
  (`m.facebook.com/@name`) is a Bloks page with a "Get the full experience"
  app-install dialog over it and a fixed Log in / Open app bar. The sheet
  hides both, caps the cover photo at 260px so it does not fill the screen, and
  keeps the profile photo overlapping the cover's bottom edge: the page uses a
  negative top margin for that overlap, so the sheet keeps only the avatar's
  60px net flow height and paints the picture as a circle over the cover,
  leaving the profile name where it belongs instead of pushing it down. It also
  lets the avatar layer paint past the Bloks page frame's `overflow:hidden`.
  The sheet keeps the login overflow rule on `#login_form` alone: applying it to every
  `#viewport` child had shown the page's hidden measurement copies, repeating
  the profile and tabs four times. It also hides the page's hidden measurement
  copies — Bloks writes them inline with no space after the colon
  (`height:0px`, `opacity:0`), as well as the older `visibility: hidden` form —
  and the `data-nosnippet` icon-font `<span>` glyphs, while the profile's tab
  strip, whose visible `All`, `Photos`, `Reels` and `Mentions` wrappers also
  carry `data-nosnippet` on a `<div>`, stays visible. It hides the mask-only
  icon images that drew as solid squares, so action counts show once and the
  Follow and Message labels fit in their buttons. The profile's name, followers, actions, intro, Photos and
  Posts then show once in reading order.
* Instagram's sign-in page is built by its Bloks scripts as nested flex boxes.
  Its language selector row carries a very large Bloks height, and the sign-in
  card behind it says `flex-shrink:100`, so the reader shrank the card to a
  thin column: the fields showed only “…” and **Log in** was a dot. The
  reader's sheet for Instagram pages hides the language selector
  (`webpage_adremove.go webInstagramCleanCSS`), and the card shows its two
  fields, the blue **Log in** button, **Forgot password?** and **Create new
  account**. The page has no `<form>`: **Log in**, **Forgot password?** and
  **Create new account** are script-drawn `div` buttons (`role="button"`).
  The script pass marks such buttons for taps: it writes `data-jh-node="n"` on
  the element (`webdom/90_host.js hostNodeAttrs`), the reader makes the
  element's text a tap target (`webclick.go collectWebClicks`), and a press
  (tap or **A**) runs the page's own script session again with `mousedown`,
  `mouseup` and `click` events on that element for up to 4 seconds
  (`webclick.go browserClickPageNode`). The page's script updates the page and
  the reader shows the result; a handler that sends the page to another
  address opens that address. On the real sign-in page the script pass marks
  **Log in**, **Forgot password?** and **Create new account**, and pressing
  **Log in** runs its handler and updates the page. The two fields accept
  typing.
  On the sign-in address (`accounts/login`), the reader's sheet also repairs the
  nested boxes the reader's flex layout leaves off (`webpage_adremove.go
  webInstagramLoginCleanCSS`): the 44px buttons take their height from 10px top
  and bottom padding so the labels sit centred in the pills, the field
  wrappers keep their 56px height so the two fields no longer overlap,
  **Forgot password?** is centred, the Meta mark box is 60px wide, and the
  wordmark gets an 80x108 box with `object-fit: contain`, so the picture keeps
  its own size with room above it and before the first field. A flex column
  item with a height and an aspect ratio now takes its width from that
  ratio (`webpage_flow.go flexColumnCross`), so the absolutely positioned Meta
  picture stays 90x18 instead of stretching across the page.
* A page's script session (its DOM, timers and script state) stays in memory
  only after a finished script pass on a site app page (`siteapps.go
  siteAppForURL`), one at a time; a load of another page, or stopping the page,
  closes it. Only a site app's page gets script-button hits (`webpage.go`,
  next to `collectWebClicks`): on any other page the marked words stay plain
  text, and its links, buttons and fields keep the hits they had before. On
  a site app page, when the session is gone, a press on a marked button shows
  a short "not ready yet" note and the page stays as loaded. `<a href>` links,
  `<button>` controls and form fields keep their normal reader behaviour.
* Explore's sideways rows (the topic pills and the “Pop culture moments”,
  “Profiles to look out for” cards) are plain flex rows inside a div with
  `overflow-x:auto`. The reader used to squeeze them onto one line, cut every
  pill to “P…” and pile the cards over each other. A plain flex row directly
  inside a sideways scroller now keeps each item's own width and wraps its
  items into lines (`webpage.go webFlexRowInScroller`, `webpage_flow.go
  scrollWrapItemWidth`), so the pills read whole across a few lines and the
  cards sit side by side and wrap to the next line. A card whose wrapper box
  declares a fixed width keeps that width (`scrollWrapItemBoxWidth`), so the
  166px Explore cards line up in an even row with an 8px gap; a thumbnail
  whose thumbnail sits in a fixed-width aspect-ratio frame keeps the frame's
  height instead of the portrait cap (`webpage_image.go
  webImageDimsFromBlock`), so the 9:16 picture fills its card and the caption
  follows right below it. The Instagram sheet also
  hides the site's fixed bars — the phone header and the bottom tab bar
  (`webpage_adremove.go webInstagramCleanCSS`) — which used to paint as a
  narrow strip over the page's top-left corner.
* The logged-out profile shows its avatar. The picture sits inside
  `<object type="nested/pressable">`, which the parser read as one opaque
  replaced box. On Instagram pages that wrapper becomes a plain `div`
  (`webpage_adremove.go webInstagramMarkup`), and the sheet shows the 96px
  round picture, puts the verified mark next to the user name instead of at the
  far right, and keeps a space between a count and its label ("684M
  followers"). The header is one row: the avatar keeps a 108px frame on the
  left and the name, display name and stats column fills the space beside it,
  left aligned, while the other header sections wrap below at full width. The
  name span and the count spans are inline, so the verified badge stays on the
  name's line and the counts sit side by side instead of centered across the
  header. Each Reel's `<video>` has no `poster` attribute: its first-frame
  picture is the `<img>` in the Video player group right after it. The same
  repair copies that address to the video's `poster` attribute, so the image
  pass fetches it and the play card shows the real frame instead of an empty
  dark box. Reels cards give the video box the card's 420px height, so the
  cover-cropped Reel fills its card instead of a 16:9 box, and a tap on a Reel
  plays it in the card like A in link mode; a second tap opens the player.
* Inside the container, requests for the site and its pictures and scripts,
  and the `navigator` identity page scripts read, are a phone's, so the site
  serves its mobile layout and its scripts take the phone path. Other pages
  keep the normal desktop identity.
* A site app's start page gets a longer script pass than other pages: 30 seconds
  of script work and a browser wait of up to 35 seconds for it (other pages:
  25 and 30 seconds; one script call is limited to 20 seconds on every page).
  Instagram's app bundle is 5 MB of JavaScript and needs the time on the
  handheld. The server's page (Instagram's logo screen) shows meanwhile, and
  the built page replaces it when the scripts finish.
* **Home** in the Select menu returns to the app's start page while the page on
  screen belongs to the site. Opening a page on another site leaves the
  container, and Home goes to the Browser home page again. Inside the Instagram
  app, the site's own **Home** link (its root page, a sign-up splash when
  signed out) opens Explore instead (`siteapps.go siteAppHomeRedirect`), so the
  page's bottom bar stays on content the reader can show.
* After the first frame, a background task waits 4 seconds, then fetches each
  app's start page into the Browser page cache and HTTP cache, one at a time
  and only while online. Each fetch has a 55-second limit, the same as opening
  a site app page (the 20-second fetch timeout plus the 35-second script wait),
  so a slow script pass still finishes into the cache. A page that redirects
  off the site is not cached. Opening the app then shows the cached start page
  at once.
* Sign-ins stay in the Browser's normal cookie jar, so **Signed-in sites** and
  **Forget sign-ins** work as they do for other sites.

These sites rely heavily on JavaScript and sign-in checks. If one shows a
sign-in wall or an empty page, use the site's own light pages in the address
bar, or open the site on a phone.

## Search engine and home page

**Settings → Browser** chooses where a search goes and which page **Home**
opens. A change applies at once, everywhere a search starts: the address bar
(words with a space, or a word with no dot, are a search), the **Search** chip
and **Y** (whose keyboard names the engine: "Search Google"), the **Search the
web** row in Home search (its second line names the engine too), and the
**Search the web** button on the "Site not found" card.

| Engine | Results address | Without JavaScript |
|--------|-----------------|--------------------|
| DuckDuckGo (the default) | `lite.duckduckgo.com/lite/?q=` | Results: the Lite page is made for simple browsers |
| Startpage | `www.startpage.com/sp/search?query=` | May show a verification challenge, including on its home page |
| Google | `www.google.com/search?q=` | No results — see [Google needs a full web browser](#google-needs-a-full-web-browser) |
| Bing | `www.bing.com/search?q=` | Results; its links are unwrapped (see [Result links](#result-links)) |
| Brave Search | `search.brave.com/search?q=` | One result and empty space: its scripts draw the list |
| Yahoo | `search.yahoo.com/search?p=` | Results |
| Mojeek | `www.mojeek.com/search?q=` | Results |
| Wikipedia | `en.m.wikipedia.org/w/index.php?search=` | Opens the article when a title matches |
| Custom | the address you type | Whatever that site serves without scripts |

Wikipedia redirects its mobile address to `en.wikipedia.org`. The reader keeps
a mobile browser identity for that site so the redirect still returns its
mobile layout; closed navigation drawers stay out of the page's reading flow.
Its main-page cards use the single-column breakpoint at handheld text sizes.

Search engines change what they send a small browser without notice. JukaHub
recognizes Startpage's current verification page and offers DuckDuckGo Lite or
a full browser instead of displaying a page stuck at “Verifying your request”.
That alternate engine is DuckDuckGo Lite because its results page renders
completely here, while a search sent to Brave Search comes back as one result
above an empty column: its list is drawn by scripts this reader only partly
runs.
DuckDuckGo and Mojeek can also show puzzles after many searches from one
address; the column is what each sent when this was written, not a promise.

The **Search engine** row steps through the engines with Left/Right; **A** opens
the list with a line about each, plus **Custom address…**, which opens the
keyboard on a results address of your own: write `%s` where the words go
(`https://searx.example/search?q=%s`), or end it with `=` and the words are
added at the end; the strip above the keys offers `https://`, `www.` and `.com`.
A custom engine is named after its site's host. The address counts when you
press **Save**, and only if it is usable — `http` or `https`, a real host (one
with a dot, an IP address or `localhost`) and a place for the words. Anything
else is refused with a note and the engine stays what it was; **B** leaves it
untouched too. A custom address that stops being usable (edited by hand in
`jukauser.json`) sends searches to DuckDuckGo Lite, and the row says so.

**Home page** follows the search engine out of the box: its start page, so the
DuckDuckGo default makes **Home** open `lite.duckduckgo.com/lite/`, and choosing
Google makes it open google.com. The row's list also offers the
page the Browser has open, every saved page, and **Type an address…**. **Y** in
**Saved pages** (the **Marks** chip) makes the highlighted page home without
leaving the Browser, and that page's row says **Home** beside its date. A typed
address opens holding the current home page, selected, so the first key typed
replaces it; it applies on **Save** only, and **B** keeps the old one. Without a
scheme it gains `https://`; text that is not a web address (a single word,
another scheme) is refused with a note rather than turned into a search. The
last address typed stays in the list and among the row's Left/Right stops after
another choice, so going back to it needs no retyping. Leaving the field empty
and pressing **Save** returns Home to the engine's start page.

The values live in `jukauser.json` as `browserSearchEngine`,
`browserSearchCustom`, `browserHomePage` and `browserHomeTyped` (see
[Configuration](CONFIGURATION.md)).

### Startpage verification

Startpage returns an Anubis verification challenge to JukaHub's reader for its
home page and results pages. That answer is a real page — a heading, the
sentence asking the browser to prove it is not a robot, the page's own footer —
so the reader loads it and reads it like any other page, with one sentence above
it naming the check and saying it cannot be completed here. Its scripts are not
run: what the check asks for is a proof of work in the browser's own scripting
environment, which this reader does not have, so the attempt would only spend
the page's whole script budget on a handheld and still not pass. The words,
pictures and links the service sent are what is shown, and no results appear
behind the check.

When Startpage answers with no page at all — a 429, or an empty body — the
reader shows a card instead: **Open DuckDuckGo** opens DuckDuckGo Lite's home
page from a challenged Startpage home page; **Search on DuckDuckGo** carries
over the words from a challenged Startpage search. A challenged search that
did send its page keeps that one-press way out too: the sentence above the page
ends with a **Search on DuckDuckGo** link for the same words. **Always use DuckDuckGo**
changes the search engine. A PC can open Startpage in its web browser. Reload
asks Startpage again in case its response changes.

### Google needs a full web browser

Since January 2025 Google's results page is not a page of results but a robot
check (Google calls it SearchGuard): a script that inspects the browser running
it, built to admit full desktop and phone browsers and turn away everything
else. A browser without JavaScript is sent to "turn on JavaScript"; one that
does run scripts but is not a full browser — scrapers, headless tools, and this
reader's small engine (see [JavaScript](#javascript)) — fails the check the same
way, or is sent to the "unusual traffic" puzzle. The reader already sends a
current Chrome user-agent and Chrome's client hints, so this is not something
one more identity header buys: the check runs inside the page's own script
environment and against the connection it arrives on. From a flagged address
Google answers a plain request with a 200 at `/search` whose only usable part
is a meta refresh to its "enable JavaScript to use search" page, and a desktop
Chrome on that same connection can be sent to Google's `/sorry` CAPTCHA too.
Passing either means disguising the reader as Chrome, which is exactly what the
check exists to catch, so the reader does not try.

The `/sorry` answer is a page in its own right — a heading, the "unusual
traffic" sentence, a picture and the widget's container — so the reader loads
it and puts one sentence above it naming the check, with the widget's own
304×78 box kept where the page mounts it and the service's name inside that
box, so the words under it sit where Chrome puts them. Solving it still needs
a full browser; the reader can read the page, not pass the test. Only an answer
with no page in it (the 429 that ends the redirect, or an empty body) falls back
to the card.

For the enable-JavaScript results wall the reader recognises Google's answer
before running any of its scripts — they would only spend the page's script
budget to end on the same wall — and shows a card instead:

* On the handheld, **Search on DuckDuckGo** runs the same words on DuckDuckGo
  Lite, whose page is made for a simple browser; **Always use DuckDuckGo** also
  makes it the search engine; **Change engine** opens Settings → Browser. The
  card also carries the WPE browser: **Open in WPE browser** when it is
  installed, or **Get the WPE browser**, which asks before it downloads
  anything (see [Taking a page elsewhere](#taking-a-page-elsewhere)).
* On a PC, **Open in web browser** hands the search to the desktop's own
  browser, which runs Google's scripts; **Search on DuckDuckGo** and **Change
  engine** follow it.

Google stays on the list because its home page loads (so it works as a home
page) and because the PC path makes it useful there. The card is never cached:
**Reload** asks Google again, should that ever change.

### Result links

Search engines wrap their result links in click-tracking hops. Before a link is
loaded, the reader reads the destination out of DuckDuckGo's `/l/?uddg=`,
Google's `/url?q=`, Bing's `/ck/a?u=a1…` (the address in base64) and Yahoo's
`…/RU=…/RK=…`, and opens the page itself: one request sooner, and the engine is
not told which result was chosen. Bing's hop is a script page this reader could
not follow at all, so on Bing this is what makes a result open. A destination
that is not an `http` or `https` page with a host (a `javascript:` link) is not
followed, and a wrapped YouTube link still plays in Media. Facebook's,
Messenger's and Instagram's leaving-the-site hops (`l.facebook.com/l.php?u=`,
`lm.facebook.com/l.php?u=`, `l.messenger.com/l.php?u=`, `l.instagram.com/?u=`,
and Facebook's plain-host `www.facebook.com/l.php?u=`, which redirects to an
`m.facebook.com/l.php` address that answers with HTTP 400) are unwrapped the
same way, so a wrapped link opens the page it names instead of the site's
script-drawn "Leaving Facebook" warning (`browser_facebook.go`).
A `tg:` link (Telegram's "View in Telegram") stays in the page's link list so
the browser hands it to the Telegram screen (`browser_telegram.go`).

## Taking a page elsewhere

Some sites only work in a full desktop-class browser: Google's robot check, web
apps, sites built entirely in script. JukaHub's own Browser stays the default
everywhere — every link opens it — but it is not the only browser a page can
end up in. The Select menu's row after **Saved pages** gives the page a way
out, and what it offers depends on the device:

* On a PC it reads **Open in web browser** and hands the current page to the
  desktop's own browser.
* On a handheld with the **WPE browser** installed it reads **Open in WPE
  browser** and hands the page to WPE, a real WebKit (see
  [The WPE browser](#the-wpe-browser)). WPE takes over the screen the way a
  game does; when it closes, JukaHub is still on the same page.
* On a handheld without it, the row reads **Open on your phone**: the page's
  address fills the screen as a QR code, at full backlight like JukaHub's
  other QR cards, so a phone camera can open the page there. The caption names
  only the site (a search address carries what was searched for). **A** or
  **B** closes the card and you are back on the same page. An address too long
  for one QR code says so instead.

The row is dimmed until a page is on screen.

### Switching between Official and WPE

On a TrimUI handheld the Browser's Select menu has **Switch to WPE browser** as
its first list row. It opens WPE on the page on screen and makes WPE the default
browser; while WPE is the default, the same row reads **Switch to Official
browser** and puts the built-in browser back as the default. When WPE is not
installed the row reads **Get the WPE browser** and opens the download question:
**Download & switch** installs WPE once, makes it the default browser and opens
it on the page on screen.

**Settings → Browser → Default browser** holds the same choice: **Official
(built-in)** or **WPE browser**. When WPE is the default, links and the Browser
app open WPE; the official browser is still one switch away.

## The WPE browser

The WPE browser ([wpe-tsp](https://github.com/matweew/wpe-tsp)) is WPE WebKit
2.54 built for the TrimUI Smart Pro, Brick and Brick Pro: pages drawn on the
GPU, WebGL, `<video>` and YouTube in the page, and its own gamepad-driven
menus, address bar and keyboard. JukaHub does not bundle it — it is a whole
self-contained app — and it does not open it first: JukaHub's Browser stays
the default, and WPE is the alternative for the pages the built-in reader
cannot draw.

It is offered, never pushed. **Settings → Browser → Default browser** switches
between the official built-in browser and WPE once WPE is installed.
**Settings → Browser → WPE browser** names it and asks — *"Download the WPE browser?"*, with the size, the project it comes from
and what installing changes — before anything is fetched; a download starts
only when **Download** is pressed. The same question sits on every page that
needs a full browser (the search-wall card's **Get the WPE browser**), which
is the moment the browser is actually wanted. An installed browser is updated
and removed from the same row, and both refuse while WPE itself is running.

The release arrives over HTTPS from the project's own GitHub releases, is
checked against the SHA-256 GitHub records for the file, and is unpacked into
`Apps/WPE` — the folder the package itself requires, so the firmware's Apps
menu lists WPE Browser like any other app, and so does JukaHub's. An update
keeps the browser's own state: its `settings.conf`, and the `yt-dlp` it keeps
current itself. Removing it deletes the app folder and the browsing data it
kept on the device's internal storage; nothing else on the card is touched.

A copy installed by hand — unpacked onto the card before JukaHub ever offered
it — is a full citizen: the menu hands pages to it, and the Settings row
opens, updates (which installs the latest release over it, settings kept) and
removes it. JukaHub only knows the version of a release it installed itself.

## Ads and trackers

Every subresource the reader would fetch — linked stylesheets, images and
scripts — passes through an ad/tracker filter before a connection is opened, so
a blocked request costs nothing at all: no DNS lookup, no TLS handshake, no
bytes. The filter is two lists:

* **Hosts** that only serve advertising, measurement or session replay:
  DoubleClick, Google Ads/Analytics/GTM, Criteo, Taboola, Outbrain, ad exchanges,
  mobile ad SDKs, Hotjar, Mixpanel and similar — about 370 of them: JukaHub's
  own curated list of ad exchanges and ad servers, native-ad and recommendation
  widgets, pop-under and affiliate networks, data brokers, attribution SDKs,
  analytics, session replay, A/B testing and the big regional networks.
  Matching is by host suffix on dot boundaries, so an entry for
  `doubleclick.net` covers `ads.g.doubleclick.net`, and `notdoubleclick.net` is
  not mistaken for it.
* **URL paths** that only exist to serve ads or pixels (`/ads/`, `/pagead/`,
  `/adserver`, `/gtag/js`, `/gtm.js`, `/tracking/`, `/pixel/`, `/beacon/`,
  `/collect?`). Slashes are part of the pattern, so a genuine `/tracks/` page is
  left alone.

Ad `<script>` tags are also removed from the page source before the script pass,
so they are never downloaded and their inline fallback never runs. What a
page's scripts request on their own — `fetch`, `XMLHttpRequest`, the scripts
and modules they load — passes the same filter, on every redirect hop. The
address bar's rightmost chip reports how many requests the page load skipped
(`12 BLOCKED`, or `0 BLOCKED` when nothing was in the way; it caps at
`99+ BLOCKED`). The plain-text fallback carries the same count
(`Blocked: 3 ad/tracker request(s)`). A page you navigate to directly is never
blocked — that is an explicit request — only its subresources are.

A listed host is blocked only on someone else's page. On its own site — reading
criteo.com, or twitter.com loading analytics.twitter.com — its files load as
the site's own. The URL-path patterns apply everywhere, so an `/ads/` folder is
blocked on any site.

### Ads are taken out of the page

Blocking the requests leaves the room a page keeps for its ads: an empty
250-pixel slot under an "Advertisement" line, a sponsored card in a grid, a
picture from an ad server drawn as a blank placeholder. So before the reader
reads a page — after its scripts have run, before its text, links, style sheets
and layout — every ad is cut out of the markup with everything inside it
(`player/webpage_adremove.go`). Nothing of it is drawn, linked, focused or
downloaded, and the page closes up where it was: the paragraphs around it meet,
a grid's other cards move up, text no longer wraps round an empty slot. A grid
that lost an ad item closes the columns nothing is left in, so an article beside
a removed ad rail spans the page instead of leaving a blank column.

What counts as an ad: the markers ad code itself writes (AdSense's
`adsbygoogle`, Google Publisher Tag's `div-gpt-ad…` slots and ad frames,
`data-ad-client`, AMP's `<amp-ad>`, Taboola, Outbrain, Ezoic, AdThrive and
similar widgets, the ad blocks of DuckDuckGo, Bing, Yahoo and Google), pictures,
videos and frames from the blocked servers above, tracking pixels, links into ad
click servers, elements named *advertisement*, *sponsored* or *advertorial*,
and elements named for an ad (`ad-slot`, `top-ad`, `AdContainer`, `data-ad-…`)
that hold nothing but ad furniture. A label on a line of its own —
"Advertisement", "Sponsored", "Story continues below advertisement", "Ad
Feedback", "Anzeige", "Publicidad", "広告" — goes too, and so does the frame
round an ad that holds nothing else. A box named for an ad that carries a
"Sponsored" label is a native ad and goes whole.

What stays: anything with real content in it is judged by that content, not by
its name. A classifieds listing whose card is called `ad-card` keeps its title,
price and photo; a page flagged `has-ads` or `ad-free`, an `ad-title` or
`ad-price`, a Drupal teaser marked `node--promoted` and a country flag `fi-ad`
are not ads; the word "advertisement" inside a sentence is left alone; an
element whose tag was never closed and runs on into the article is kept. Every
removed element counts toward the page's **BLOCKED** total, and the removal
follows the request filter's switches: **Allow ads on this site** and
**Settings → Browser → Block ads and trackers** turn it off too.

### Turning filtering off for one site

A page that needs the very script the filter drops (a consent wall, a checkout,
a login widget) is not a dead end. The **Filter** chip in the bottom button row,
or a tap on the toolbar counter, turns filtering off for that page's host and
reloads it. The chip then reads **FILTER OFF** in amber, and pressing it again
restores filtering.

The exception is per host (`example.com` and `www.example.com` share one
switch) and is saved in `data/browser-block.json`, so it survives a restart.
Only sites you excepted are listed; every other page stays filtered. The file
is plain JSON if you want to clear the list by hand:

```json
{
  "schemaVersion": 1,
  "disabledSites": ["example.com"]
}
```

**Site info** (the Select menu, `I` on a keyboard, or the padlock) shows the
page's count on a line of its own — "14 ads and trackers blocked" — with **Allow
ads on this site** (**X**) beside it: the same per-site exception, and the page
reloads under it. On an excepted site it reads **Block ads on this site**.

### Turning filtering off everywhere

**Settings → Browser → Block ads and trackers** (on by default) turns the filter
off for every site: pages load every subresource they ask for and keep their ad
boxes, the counter reads **FILTER OFF**, and the per-site switches have nothing to do until it is back
on. The setting is the `browserBlockAds` key in `jukauser.json` (see
[Configuration](CONFIGURATION.md)).

This is a curated list, not EasyList (whose licence and cosmetic rules do not
fit a reader): it targets the networks that dominate ad-heavy pages without
breaking sites that load their own assets — no CDNs, font or library hosts, or
video hosts are on it. An ad a site serves from its own domain is still removed
from the page when its markup says it is an ad (see above).
A page's images are given at most six seconds in total, so photo-heavy pages
show their text promptly and draw any image that missed the budget as a plain
placeholder. Laying out a very long article (1,500+ rows) takes a moment once,
then scrolling reuses that layout.

### Rule lists

The built-in list is fixed, and ad networks move. **Settings → Browser →
Update rule lists** fetches rule lists from the web so blocking keeps up
without a JukaHub update: one list (EasyList) is pre-seeded, and **Add a rule
list** types any other list's `https://` address — an Adblock Plus–style file,
the format the filter community publishes. **Update rule lists
automatically** (on) refreshes every list weekly when the Browser opens, in
the background; **Update rule lists** fetches now, and **Remove a rule list**
takes an address back off the round.

The parser takes the network rules a reader can honour exactly: `||host^`
host rules with an optional path prefix, `@@` exceptions that stop that list's
own rules for a host, and `$third-party`. Element hiding (`##`) and rules with
options the reader cannot mean (`$image`, `$domain=`, `$redirect=`) are
skipped rather than applied too broadly — for a reading browser, breaking a
page is worse than letting an ad through. Lists are fetched over HTTPS only,
without the cookie jar, and the store (`data/browser-adblock-rules.json`) is
capped per list and in total.

## Dev tools

When a page renders wrong, the question is what its requests did and what its
scripts said. **Dev tools** (the Select menu) keeps both for the page on
screen: a **Network** tab of every request — the document, each stylesheet,
picture, script and `fetch()`, with the status, the size, the wire time, and
**blocked** for what the ad filter refused or **cache** for what the reader
answered from its disk cache — and a **Console** tab of the page's own
`console.log`/`warn`/`error` output. The D-pad walks the entries, Left and
Right switch tabs, and **A** copies a network entry's full address. The record
resets at the next navigation, so the sheet always describes the page on
screen, and nothing is kept after the launcher closes.

## Captcha solving through a service

Some checks a reader cannot complete by itself. **Settings → Browser →
Captcha solver** opts a form's check into an external solving service
(**2Captcha** or **Anti-Captcha** — both are paid services; Off, the default,
solves nothing): when a page's form carries a CAPTCHA the reader has boxed,
the configured service is asked to solve it, and the token it answers is put
where the site's own handler reads it (`g-recaptcha-response` and friends), so
the form submits the way it always does. The page's address and the widget's
site key go to the service — that is what solving means — and the service's
key is stored encrypted on the device. A page that *is* the check (Google's
/sorry, Cloudflare's interstitial) is not solved here: its answer must reach
the service's own endpoint, not a form field.

## Web app manifests

A page that declares a web app manifest (`<link rel="manifest">`) names
itself: the reader fetches the manifest once after the page lands and keeps
its names, start address, icon and colours beside the page, and says so in a
toast. **Save this page** is how an app is kept — the offline copy (see
[Saved pages](#saved-pages)) opens without the network. Page scripts that ask
for a service worker get honest answers instead of a crash: `register`
resolves to a registration whose worker slots are empty (the reader runs no
service workers), `getRegistrations` reports none, and a PWA that boots with that
runs here; one that needs its worker's fetches fails the way it would
offline.

## Cookies

A page load is several requests: the HTML, then its stylesheets, images and
scripts. Many sites only work when those share one cookie store — a consent
answer, an age gate, or a redirect that only sticks once the session cookie is
sent back — so every browser request carries the same jar, and the redirect
hops of one load see the cookies each earlier hop set.

The jar is scoped the way a browser's is: a cookie belongs to the host that set
it (including `Domain=` subdomains, the `Path=` prefix, `Secure` and expiry) and
is never offered to a different site.

Page scripts see the jar through `document.cookie`, without the `HttpOnly`
cookies a script must never read, and they cannot overwrite those either. The
requests a script makes carry cookies only for the page's own site (see
[JavaScript](#javascript)).

### A session survives a relaunch

The jar is saved to `data/browser-cookies.json`, so a page that handed out a
session — a consent answer, an age gate, a "continue as guest" redirect, a
search whose results only render with the cookie — still works after the
launcher restarts. That is not a small thing on this device: the app is quit
every time the handheld sleeps, and retyping anything on a D-pad is miserable.

What the file holds, per cookie: the host it belongs to, an optional `Domain`,
the path, the name and value, the `Secure`/`HttpOnly` flags, the expiry when the
site set one, and the moment the cookie was first stored (`firstSeen`, which the
retention setting below ages it against). Nothing else is written — no page
addresses, no titles, no visit times. The document's other timestamp is
`savedAt`, which says when the file was last written, not when anything was
visited.

| Rule | Why |
|------|-----|
| Written `0600` | The file holds session tokens; nothing else on the card should be able to read it (FAT/exFAT keep no mode bits, so on the handheld's own card this only matters on a shared Linux install) |
| Session cookies (no expiry) are saved too | A session that ends with the process is exactly what this file exists to prevent |
| Expired cookies are never written, and are dropped on load | A cookie that died while the app was closed must not come back |
| A page's sign-out (`Set-Cookie` with a past expiry or `Max-Age=0`) removes it from the file | Otherwise the next launch signs the user back in |
| At most 256 cookies, sorted before the cut | A broken or hostile site cannot grow the file without bound; the same file is rewritten the same way |
| A corrupt file costs the session and nothing else | It is logged and ignored, and the next cookie saves over it |

Only the browser uses the jar — feeds, update checks and the podcast fetcher
have their own clients, so a page's cookie cannot ride along on an unrelated
request. Clearing the page cache (**Clear cache** in Tools) does not touch the
jar; signing out is a deliberate press, below.

### Dropping them after a while

Settings → General → **Saved cookies** cycles a retention window: **Keep** (the
shipped default), 7, 14, 30 or 90 days, then back to Keep. With a window set, a
cookie that was first stored longer ago than that is not restored when the
session is loaded, so a consent gate answered once for a page you will never
open again does not sit on the card indefinitely. The row shows the current
stop and when the session it measures was first stored —
`Cookies · 30d · since Oct 12` — so "30 days" has a reference point instead of
being measured from whenever a page was last visited. The date is the oldest
first-seen stamp still on the card; it is re-read when Settings → General is
entered and after a prune that drops it, and it disappears with the session
itself when you press **Forget now** (the window is shortened to `30d` so the
date fits beside it). The press that changes the window also says how many
cookies it just removed — choosing 7 days prunes the 10-day-old ones
immediately, rather than waiting for the next launch, so the count on the
Browser's Forget chip never promises more than the setting keeps.

Both numbers — when the session began and the window it is kept under — are
written into the diagnostics bundle (**Patch → Export diagnostics**) as a
`Saved cookies` section, so a bug report about being signed out arrives with
the date (with its age in days) and the policy that pruned it instead of a
description of them.

Age is measured from when a cookie was **first** stored, not from its last
refresh: a site that re-issues its token on every visit must not look new
forever. A file written before this field existed has no per-cookie stamp, so
nothing in it is dropped on the first launch after the upgrade — its clock
starts then — and the file is rewritten once with the stamps in place. The
setting lives in `jukauser.json` as `cookieRetentionDays`; deleting that key is
the same as choosing **Keep**.

### Forgetting them

The chip carries the count before anything is pressed: **Forget**, or
**Forget 3** while three cookies are saved, capped at **Forget 99+** so the
label always fits its share of the toolbar row. The number is refreshed as the
page is drawn, so a login that just set a cookie appears in the toolbar without
leaving the screen, and the chip falls back to the plain word the moment the jar
is emptied. Nothing is read from the card for this: the count is the jar the
browser is already holding, which is restored from the saved session on first
use.

A count on its own does not say *where* the session is. The strip at the bottom
of the page panel names the hosts: **Saved cookie: youtube.com**, **Saved
cookies: youtube.com, github.com**, and **+N more** after the first three, so a
busy jar stays one line. It reads the same records the count does, sorted by how
many cookies each host holds (ties by name, so the line does not shuffle), and
an empty jar says **No saved cookies** rather than leaving the strip blank —
that is the chip's plain **Forget** explained. A cookie scoped to a domain is
named by that domain, not by the page that set it (a `.google.com` cookie reads
as `google.com`), and a `www.` prefix is dropped. The strip is reserved for the
whole session, so the page does not reflow the moment a login arrives, and
nothing but hosts is stored or shown: no URLs, no page titles.

**Browser → Forget** drops every cookie, in memory and on the card, then
reloads the page so what is on screen stops being the signed-in copy. It asks
twice: the first press arms the chip and a toast names how many cookies would go
("Press Forget again to drop 3 cookies"), and a second press within five seconds
does it. This is the same two-press rule the Wi-Fi picker uses before forgetting
a saved network: losing a login on a handheld means retyping it on a controller.
With no cookies stored the chip says so instead of asking, and once the jar is
empty the file is deleted rather than left behind as a second place to look.

The same drop is one press away from Settings: **Settings → General → Forget
now**, in the bottom-right cluster above **Save**, beside the retention row it
belongs with. It runs the Browser's forget — same two-press window, same toast,
same deletion of the file — so an arm from either place can be completed at the
other, and there is only ever one "was that on purpose" state to reason about.
It exists because the old way to clear a session meant opening the Browser,
finding the toolbar chip and waiting for a page reload, which is a lot of D-pad
travel to undo a login from a menu that already offers to expire it.

### Forgetting one site

A whole-jar Forget is the wrong size for the common case — signing one site out,
or resetting one consent gate, otherwise costs every other login on the card.
**Sites** in the toolbar opens a picker listing the hosts the jar holds, one row
each with its count and its own session start — `2 cookies · since Oct 12`, the
oldest first-seen stamp among that host's cookies alone — so the age of one
site's login is visible before the press that forgets it. (The Settings row
quotes the same kind of stamp for the jar as a whole; this is that date per
host.) A host with no stamp shows its count alone rather than a date it does
not know. **Forget all N cookies** sits at the bottom, without a date: it is
not a site, and the whole jar's start is the Settings row's to quote. The same
panel opens when the strip under the page is tapped, because the strip is
already the line that names those hosts: on the Smart Pro's touchscreen the
label and the way to act on it are the same tap.

A row asks twice, exactly like the chip: the first press arms it and the header
line says what would go (**Press A again to drop the cookies from
youtube.com**), the second press inside the same five seconds drops that site's
cookies and reloads the page. The rest of the jar is untouched — in memory and
in `data/browser-cookies.json`, which is rewritten with what is left, or deleted
when that site was the last one. An arm belongs to one row: arming
`youtube.com`, moving to `github.com` and pressing there arms `github.com`
rather than dropping it. **Forget all** keeps the chip's own confirm window, so
an arm taken on the chip can be finished in the picker and vice versa. **B**
closes the picker without touching anything.

The picker is part of the injected Browser scene like the rest of the toolbar;
the action behind the chip is the `browser_cookie_sites` trigger, so a config
with its own Browser scene can put it on any button.


**Forget** is part of the Browser scene the app injects. A config that ships its
own Browser scene keeps it, so that scene does not get the chip — the action
behind it is the `browser_forget_cookies` trigger, which any button can carry.

A tracking pixel that the ad filter already drops is not fetched at all, cookie
or not, so the count in the toolbar still reflects what was kept off the wire.

## Saved pages

A page you were sent back to — a support link in an issue, a release-notes page, a
doc someone pasted in chat — is otherwise a full retyping session on a D-pad to
reach a second time. **Save** puts the page on screen on the saved list, named
from the page's own title (or its host when the page had none). When the page is
already on the list, the chip reads **Saved** instead, and pressing it again
refreshes the title and moves the entry back to the top rather than adding a
second copy of it.

**Marks** opens that list and carries its size in the label (`Marks 3`), so a
page saved from a link is visible on the chip that opens it. In the panel the
D-pad chooses, **A** opens, **X** removes one entry, **Y** makes it the home
page (its row then says **Home** beside the date; see
[Search engine and home page](#search-engine-and-home-page)), and **B** closes
it. Saved pages are the user's own data, so nothing ages them out or prunes them
behind your back; the only thing that removes one is a press.

The list lives in `data/browser-bookmarks.json`, written through the durable
path (temp file, fsync, rename) with the previous version kept as `.bak`, so a
power cut mid-write cannot leave half a document and a damaged file comes back
as the last good list. Clearing the last bookmark deletes the backup with it. It
is capped at 64 entries, newest first, so a runaway save cannot grow the file
without bound.

## Finding text on a page

On a five-inch screen a long issue or release page is a minute of paging to
reach one paragraph. **Find** (or `f` on a keyboard) opens the keyboard on its
own buffer — the address bar and the web search are left alone — and jumps the
page to the first line that contains what you typed. `n` and `p` step to the
next and previous match, wrapping at both ends; **Esc** clears the search before
it means "go back", so the press that dismisses the highlight does not also
leave the browser.

Matching is per **rendered line**, because that is what the reader holds: the
text is already wrapped, so a phrase that spans a line break is not found. A
query that matches nothing says so instead of silently doing nothing, and an
empty query clears the search.

## Section links and anchors

An in-page `#section` link (a table of contents entry, a citation's back-link)
jumps within the page instead of navigating: the address bar and the history
entry gain the `#section` fragment, and Back returns to the section the reader
came from. The Back/Forward cache keys a page without its fragment — a
fragment names a place on the page, not a different page — so Back, Forward
and a fresh address with another section all reuse the page already in memory
and only move the view; nothing is fetched again. Opening a page with a
`#fragment` in its address — typed, followed from another page, or restored —
scrolls to that section as soon as the page is laid out.

The jump keeps the page's own header gap: the reader parses `scroll-margin-top`
on the target and `scroll-padding-top` on the root element, and moves the
section up by their sum (plus the `scroll-margin`/`scroll-padding` shorthand's
first value and the `-block-start` forms). A heading on Wikipedia's desktop
skin, for example, has a 75 px `scroll-margin-top` and the page a 50 px
`scroll-padding-top`, so the section lands 125 px below the top edge and the
sticky 50 px header covers none of it. A heading whose page sets no CSS gap
lands at the top of the view, and a fragment that names no element on the page
leaves the view where it is — only the address changes, as in a browser.

## Videos and yt-dlp playback

A `<video>` element or a video-bearing embed (YouTube, Vimeo, Dailymotion,
Twitch, or a direct `.mp4`/`.webm`/`.m3u8`/`.mkv`/`.mov` URL) stops being
skipped markup: the reader reserves a 16:9 play card on the same row grid
images use, with a play glyph and the video's title, and lists it among the
page's links so the D-pad reaches it exactly like an anchor. YouTube embeds
show the video's real thumbnail on the card — the video id maps to a URL on
the image CDN, which the page's own image pass fetches under the same limits;
anything else (and any failed fetch) falls back to the dark chrome card.

Activating the card (A, a tap or a click) never navigates, and it does not
leave the page: the video plays in the card itself and scrolls with the page,
with its subtitles, a progress line along its foot and two round buttons —
close at the top right, expand at the bottom right. A again on the card, a tap
on the picture or the expand button opens it in the media player, where all
its controls are; Back from the player returns to the page with the video still
playing in its card. B or the close button stops it. While the card is off the
screen (scrolled away, or another page open) the video carries on in the corner
window, and it goes back into its card when the card is on screen again. What
starts it is the ordinary playback path — `playSmartURL` streams direct media
files in the embedded player and sends everything else (YouTube, Twitter/X,
TikTok, Instagram, Reddit, Vimeo, ...) through yt-dlp into the same player —
with the change to the player's screen left out (`player/brw_inline_video.go`).
An `<audio>` card opens the music player. An element with no resolvable source
draws nothing at all, and an `<iframe>` that is not a video (a map, a post, a
form) is a link, **Embedded: …**, to the page it shows; tracking pixels,
hidden frames and frames from blocked servers stay out.

YouTube pages also work without YouTube's page scripts: the reader reads the
video, channel and Shorts cards from the page's `ytInitialData` JSON and draws
them as linked rows with real JPEG thumbnails from `i.ytimg.com`
(`hqdefault.jpg` for videos and `frame0.jpg` for Shorts). The plain thumbnail
paths are used because YouTube answers the signed thumbnail URLs in its JSON
with AVIF, which the reader cannot decode. Each row is an ordinary link, so
choosing it still plays the video in Media. YouTube's anonymous home page keeps
its "Try searching to get started" nudge.

A CAPTCHA widget is the exception, in both shapes it arrives in: a frame, or
the container the service's script fills (`class="g-recaptcha"`,
`class="h-captcha"`, `class="cf-turnstile"`, with their `data-sitekey`; the
container can be a div, span, section or label, not just a div). reCAPTCHA, hCaptcha, Cloudflare
Turnstile, Arkose, GeeTest, Yandex SmartCaptcha and a page's own captcha keep
the box Chrome gives the variant the page asked for — reCAPTCHA 304×78,
hCaptcha 303×78, Turnstile 300×65, the compact checkbox (164×144, Turnstile
150×140), Turnstile's flexible 100%×65, and the page's own `width`/`height`
winning — as a panel with its border and radius, dark when the widget asks for
`data-theme="dark"`, and the service is named inside that box. An invisible
widget (`data-size="invisible"`, Turnstile's execute and interaction-only
appearances) takes no room, exactly as Chrome leaves none. The element's own
margins are kept, so a form's `.g-recaptcha{margin:16px 0}` moves the page as
it does in a browser. That is what keeps a form's button and the words after it
exactly where the page put them: the box is the widget's height and nothing is
added below it. The reader does not solve the widget's challenge, and every
panel says so where the widget is: its caption carries the sentence that the
check cannot be completed inside this browser, because it needs a full
browser's scripting environment, and a link that finds the page (or, on a
challenged search, the same words) on DuckDuckGo Lite. An invisible widget
reserves no space but gets the same note in its place, so a form is never left
looking unchecked without an explanation. A container that holds the page's
own picture or sentence (a hand-made "type the code" box) is left to the page
rather than replaced.

A link straight to a video, a song or a live playlist — an address ending in
`.mp4`, `.m4v`, `.webm`, `.mkv`, `.mov`, `.avi`, `.flv`, `.wmv`, `.mpg`,
`.mpeg`, `.m3u8`, `.mp3`, `.m4a`, `.aac`, `.ogg`, `.oga`, `.opus`, `.flac` or
`.wav` — plays instead of loading: a song in the music player, the rest in the
video player, and leaving the player comes back to the page where you were. So
does such an address typed into **Go to address**, a saved page, or a link
another screen opens in the Browser. A code host's page about a file
(`…/blob/main/clip.mp4`) still opens as a page, and so does `.ts`, which on the
web is more often TypeScript than a video.

An address that shows what it is only when the server answers — a video or
audio type, an HLS or DASH playlist, a playlist sent as plain text — gets the
**Can't show this file** card with **Play** first, then **Download file** and
**Try again**.

A download link saves its file to Downloads at once, as in any browser: an
`<a download>` link, a link to an archive, an installer, a disk image or a game
file (`.zip`, `.7z`, `.apk`, `.exe`, `.iso`, `.chd`, `.gba`, …), and an address
whose server answers with such a file or asks for a download (`Content-
Disposition: attachment`). The Downloads panel shows its progress; the card
that stays on screen can save another copy.

**Select → Play video on this page** (the row counts the page's play cards)
plays the page's first play card; on a page whose player is built by its
scripts, where the reader finds no `<video>`, it hands the page's address to
yt-dlp, whose site extractors and generic scan find the video most sites
serve. What plays is what the site serves any browser: services that protect
their streams with DRM (Netflix, Disney+, Prime Video) cannot play on these
handhelds, and no torrent or scraper source is wired in (see
[Movies & TV](MOVIES_TV.md#streaming-from-the-browser)). The code is
`player/brw_stream.go`.

**Lunar episode pages** (`lunarx.cz/anime/…`) are Next.js app-router pages.
The script pass runs them as a browser does — the DOM prelude's Web Streams
and Web Crypto implementations give the framework bundles the streaming RSC
reader and hashing they need — so the real episode page, its navigation,
episode list and player embed are drawn. The embedded FlixCloud player is a
play card: playing it, **Select → Play video on this page**, or a pasted
episode link resolves the episode through Lunar's API to the embed's HLS
playlists and hands them to the video player. The playlists are decrypted and
relayed through the local media relay, which also supplies the Referer the
segment CDN requires; the sound is a second HLS playlist, played by the sound
decoder as with YouTube's split streams. The code is `player/brw_lunarx.go`,
`player/lunarx_flix.go` and `player/webdom/71_streams.js`.

## Forms

The reader used to drop every `<input>` as a void tag, so a search page came out
with no box to type into — the one thing a reader needs from DuckDuckGo Lite.
A form is now content: each control is drawn where it sits in the page, listed
among the page's links so the D-pad and the link picker reach it, and it does
what its kind says when it is activated.

| Control | Drawn as | A / tap does |
|---------|----------|--------------|
| `<input type=text>` and the text-ish types (search, email, url, tel, number) | a filled field chip showing its value, else its placeholder dimmed toward the page, else **Tap to type** | opens the keyboard on that field and submits what is typed |
| `<input type=password>` | the same chip, with the value drawn as dots (it is still what gets sent) | the same |
| `<textarea>` | a field chip with the text between its tags | same, and the value it sends is the field's own text |
| `<select>` | one chip showing the chosen option's label, with ▼ | steps to the next option in place (wrapping), so the list needs no keyboard and no dropdown |
| `<input type=checkbox>` / `radio` | a drawn box, □ or ■ (○ or ●), beside the label the page already had | toggles in place; a radio clears the rest of its group |
| `<input type=submit>` / `<button type=submit>` | its label, as a button chip | sends the form; on an empty form it opens the first field instead of sending an empty search |
| `<input type=range>` | one chip showing its current number, with ▼ | steps to the next value in place (wrapping to the minimum after the maximum), following its `min`, `max` and `step` (defaults 0, 100 and 1) |
| `<input type=color>` | one chip showing its `#rrggbb` value, with ▼ (missing or malformed values read as `#000000`) | steps to the next of sixteen basic colours in place (wrapping), because a handheld has no native colour picker; the form sends the `#rrggbb` value |
| `<input type=reset>` / `<button type=reset>` | its label ("Reset" by default), as a button chip | restores that form's controls to their starting values (text, select, range, colour, tick boxes and file) without sending the form |
| `<input type=hidden>` | nothing — but it is still submitted | — |
| `<input type=file>` | a chip asking for or naming the chosen file | opens the file picker |

The symbols are the ones the bundled face actually has: the ballot box and the
circled dot (U+2610, U+25C9) are not in Inter, and the reader's font sanitiser
would replace each with an ellipsis — a tick box would have drawn "…".

What a form sends is every named control in it — including its hidden inputs
(the `ie=utf-8`, site-key and locale constants a search handler expects) — plus
the button's own name when the button has one. Two forms on one page stay two
forms even when they point at the same action. A GET form sends those fields in
the address, as search pages expect. A form with `method=post` sends them in the
request body as `application/x-www-form-urlencoded`, or as text parts when it
declares `multipart/form-data`. The response replaces the page, and cookies set
by a redirect are kept for the landing page. A POST body is never stored in the
address bar, history or page cache. File inputs are still not available, so a
form that requires an uploaded file cannot be completed here.

On a POST form, filling a field leaves it on the page so another field can be
filled; press its submit button to send. This is how a username and password can
be entered together. A password field on a GET form is refused because its value
would enter the address. A password form targeting plain HTTP is refused because
it would send the value without encryption.

A field opens holding whatever the page prefilled, **selected** the way the
address bar is: the first character typed replaces it, so correcting a prefilled
search is one press rather than a hold-to-delete. Typing goes into its own
buffer (`browser_form_value`), so filling a field cannot overwrite the page
behind the keyboard — which is exactly what it used to do.

## Controls

| Input | Action |
|-------|--------|
| Select · M / Menu key · right click | Open (or close) the Select menu, which holds every action below; see [Full screen and the Select menu](#full-screen-and-the-select-menu) |
| Backspace · Alt+← / Alt+→ · F5 | Back / Forward / Reload (keyboard) |
| D-pad Up / Down | Scroll the page (link mode: nearest link on the row above/below) |
| D-pad Left / Right | Walk the page's links in reading order |
| Tab · Select menu → Link mode | Cycle scroll ⇄ link mode (**SCROLL** / **LINKS** chip shows which); **B** leaves link mode |
| L1 / R1 | Scroll up / down by a page |
| L2 / R2 · `-` / `+` · zoom chip | Zoom the page text out / in (75%–160%). The toolbar chip is the one place the scale is shown and changed: it names the current scale, is highlighted when off 100%, and steps up on a tap (wrapping). Remembered across pages and relaunches. |
| A / Enter | Edit the address bar, open the outlined link in link mode, or work the focused form control |
| `f` · **Find** chip | Find on the page; `n` / `p` step to the next / previous match, **Esc** clears the search |
| **Save** chip | Save the page on screen (**Saved** when it is already on the list) |
| **Marks** chip | Open the saved-page list, with its count in the label |
| Y in the saved-page list | Make the highlighted page the home page |
| **Home** chip | Open the home page (Settings → Browser chooses it, and the search engine) |
| X / `x` / `l` | Open the link picker |
| B / Esc | Go back to the previous screen (link mode: back to scroll mode) |
| Back / Forward / Reload | Return to a page — and to the paragraph you were on — instead of the top (session-only; a fresh link or typed address starts at the top) |
| **Filter** chip | Turn ad/tracker filtering off (or back on) for the current site |
| **Forget** chip | Saved-cookie count in its label (capped at 99+); drop every saved cookie and the file on the card (press twice) |
| Cookie strip | Under the page: the hosts the saved cookies belong to, or **No saved cookies** |
| Touch / mouse | Tap the address bar, **GO**, the filter counter, the mode chip, the zoom chip, a link row, or a form control |

The chips, the address bar and the cookie strip in this table are the classic
layout's (**Full-screen pages** off); full screen, the same actions are rows of
the Select menu; a tap on the page follows links and works forms, and a tap on
the site pill, the find count or **Link mode** in its corner does what that
pill does.

In the link picker: D-pad chooses, **A** or Enter opens, **B** or Esc closes.

## Speed on the handhelds

The reader sets its pace by the handheld it runs on, and the log says which
pace it chose (`browser` line `reader tune: …`):

| Device | Picture threads | Decoded ahead / behind | New pictures per frame | Downloads at once | Page tiles | Laid out again at most every | Early page after |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Smart Pro S (A523, eight cores) | 4 | 2 screens / 1 screen | 8 MB | 10 | 12 | 250 ms | 0.9 s |
| Smart Pro, Brick, Brick Pro, Hammer (A133P, four cores) | 2 | 1 screen / ½ screen | 4 MB | 8 | 10 | 400 ms | 0.8 s |
| PC | on the drawing thread, as before | — | — | 8 | none (painted directly) | at once | 1.5 s |

On a handheld a picture is never decoded in the middle of a frame. A decoding
thread opens it and scales it down to the size its box has on this screen
(never larger than the picture, never longer than the GPU's texture limit), so
a 4000×3000 photo in a 600-pixel box costs a 600×450 texture; the box stays
empty for the moment that takes. Pictures within the window above and below
the screen are decoded before they scroll in, and a picture the page no longer
shows (a page left, a picture flicked past) is dropped before it starts. Zooming
in decodes a sharper copy and draws the smaller one until it arrives. A picture
whose canvas is larger than 24 megapixels is drawn as a placeholder instead
of being decoded.

Text is drawn a stretch at a time: the words of a line that share their look
are one string, measured once, rather than one picture per word, and rounded
boxes, borders, shadows and gradients are drawn as geometry rather than as
pictures made for each size.

`JUKAHUB_WEB_DECODE=0` puts a handheld back on the old path (pictures decoded
when drawn) for one run; `JUKAHUB_WEB_DECODE=4` sets the number of threads.

### The page on the GPU

Painting a page used to mean every box, corner, border, gradient, picture and
line of text as a draw call of its own on every frame — three to five hundred
on a busy front page, and a blurred card shadow is a stack of translucent
layers — and on the A133P's PowerVR GPU each draw call costs the CPU time the
page's own scripts, layout and picture decoding need while it loads. On the
handhelds the page is now painted once into tiles, textures 256 pixels tall and
as wide as the page that the GPU keeps, and each frame copies the three or four
the view covers; a scroll copies them from a new place. Only what moves on its
own is drawn every frame over them: `position: fixed` bars, sticky headers
while they are pinned, a video playing in its card, the link cursor and the
find marks. A tile is painted again when what it shows changes — a new layout
(pictures sized, a web font, zoom, a form edit), the finished page replacing the
early one, a picture it was waiting for — and the tiles just outside the view
are painted ahead on quiet frames, so a scroll finds them ready. A page whose
background is a gradient, or with a fixed layer under its content, is painted
directly as before (`player/webpage_tiles.go`). `JUKAHUB_WEB_TILES=0` turns the
tiles off for one run; `JUKAHUB_WEB_TILES=N` keeps N of them, on a PC too.

### Fast first, then complete

A page appears in steps, as in a desktop browser, and each step keeps the
reader where they are:

* **Its style sheets start at once.** The sheets the server's markup links
  begin downloading the moment it arrives, beside the page's scripts, rather
  than after them; whoever needs a sheet first (the early page or the
  finished one) gets that download, and nobody starts a second.
* **The early page has pictures.** When the scripts take longer than the
  table's "early page after", the page as its server sent it is drawn
  meanwhile — and now its pictures and web fonts load too. The finished page
  takes over what that pass fetched instead of fetching it again.
* **What is on screen comes first.** The picture downloads follow the boxes the
  screen is drawing, then the page's order.
* **Pictures keep arriving after the page result is in.** A page's picture
  and web-font pass runs on the page's own lifetime, not on the download's: a
  picture still on the wire when the page result is published finishes and
  takes its box. Opening another page or leaving the Browser stops the pass.
* **Recent pages' files are remembered.** A site's style sheets (8 MB in all)
  are kept for 15 minutes, so the next page of the same site does not fetch
  them again. Pictures and web font files live in the HTTP cache, which keeps
  their validators and revalidates a stale file with the site instead of
  downloading it again. A blocked address is never served from either, Reload
  fetches everything again, and leaving the Browser lets both go.
* **A picture arriving does not stop the screen.** Laying out a long page is a
  pause a handheld can show, and a front page's pictures land one after another
  for seconds; the page is laid out again at most every 250 ms (Smart Pro S) or
  400 ms (A133P models) while they do, not once per picture.
* **The page does not jump.** When the page on screen is laid out again or
  replaced by its finished version, the first line with text at the top of the
  view is found in the new layout and the page stays on it (scroll anchoring,
  `player/browser_anchor.go`).
* **A page still loading says so.** A thin line sweeps along the top of the page
  until its scripts, pictures and web fonts are in
  (`player/browser_progress.go`).

## What it cannot do

This is a reading browser, not a full web engine. It runs a page's scripts
against a small document model of its own (see [JavaScript](#javascript)),
which brings most script-built content onto the page, but there is no layout
for scripts to measure, no WebGL, separate worker threads or sockets, and the scripts get
up to 25 seconds (30 for the Instagram and Facebook site apps); page `Worker`s run as a same-runtime compatibility layer, and `<canvas>` 2D drawing is rendered through the reader's software
rasterizer (shapes, paths, gradients, text, images, transforms, clipping and
animated frame updates; see [JavaScript](#javascript) and
`player/CSS_SUPPORT.md`), but a heavy web app can still come out empty, and
sites that test for a full browser stop at their test. A CAPTCHA is read, not solved by the reader itself: the page a
check arrives as is on screen with its words and its widget's frame in place,
but the widget's challenge needs a full browser's scripting and network
behaviour. An opt-in external solver can complete a form's check (see
[Captcha solving through a service](#captcha-solving-through-a-service)); without it, a form behind one
cannot be submitted from here. It can fill and
POST ordinary text forms, but
cannot upload a file or complete sign-ins that depend on browser features
outside its page model (see
[Forms](#forms)). Cookies survive a relaunch (see [Cookies](#cookies)); a session
is only saved if the site handed one out itself. A `calc()` that mixes a percentage with lengths (`calc(100% - 300px)`,
`min(100%, 40rem)`) in a width, a flex basis or a left/right inset is the
percentage it comes to in the parent's modelled width, which the layout then
scales with the column the box really gets; anywhere else it is left
unresolved; viewport units (`vw`, `vh`, and the
modern `svh`/`dvh`/`lvh` forms) resolve against the reader's own screen, so a
full-height hero does not collapse to its text. `columns` still lays out as a
plain block: the reader stacks content one column deep. Gradients are drawn
on the GPU — linear at any angle, radial and conic, repeating ones as stripes
and rings, hard stops as hard edges — but inline `<span>`/`<a>` backgrounds
stay flat fills rather than ramps.
`@container` queries are answered against the nearest modelled size container;
when a page's container structure depends on layout the reader does not model,
it can still pick the wrong branch. Column flow grows implicit rows when the
block axis is indefinite, and `auto-fit` removes the gaps belonging to
tracks it collapses. A non-rectangular `grid-template-areas` matrix still uses
the bounding box of its cells. A page's own fonts (`@font-face`) are
downloaded when they come as TrueType, OpenType, WOFF or WOFF2 (unpacked by the
reader's own Brotli decoder), regular and bold only (Material Icons' ligature
names and anything past the handheld's caps keep the app's face, a monospace
one or a serif one); Font Awesome style icon fonts draw their icons. SVG text, embedded and remote pictures, clip paths, masks, filters, patterns and dashes are
drawn; SVG markers draw on paths, lines, polylines and polygons (marker
overflow, external marker files and `context-fill`/`context-stroke` are not
modelled). Object-bounding-box clip paths scale to shapes, images and groups;
clip paths on text or nested `<svg>`/`<symbol>` `<use>` targets are skipped.
HTML inside `<foreignObject>` draws text, blocks, inline CSS and data-URI
pictures, but remote pictures and web fonts in it are not fetched, linked
stylesheets are not loaded, and overflow is clipped rather than scrollable.
SVG masks and filters apply to the whole `<foreignObject>` composite, whether
set on the object or on a surrounding `<g>`: a user-space luminance or alpha
mask hides or fades the HTML (a black area hides it, partial alpha fades it),
and the SVG renderer's supported filters run over it (the new pixel tests
cover colour-matrix colour change, feFlood/feComposite and feGaussianBlur),
with the filter applied before the mask. Inline SVG, SVG files loaded as `<img>`, CSS background SVGs
and external sprite symbols all share this path. The existing mask and filter
limits still apply inside this object: masks with
`maskContentUnits="objectBoundingBox"` or a mask region, filters with
`primitiveUnits="objectBoundingBox"`, filter regions or unsupported
primitives, and definitions in another document leave the HTML unmasked or
unfiltered; SVG mask/filter attributes on HTML children inside the object do
not reach the outer SVG `<defs>`, and the effect applies to the whole object,
not to each HTML child. Filter regions and object-bounding-box filter primitive units are not
modelled, and filter primitives outside the supported set pass their input
through. A cell's content moves within its row by
whole text rows, so `vertical-align: middle` centres it to the nearest row.
A fixed box too big to pin (taller than the screen, or most of it across the
width) scrolls with the page, and one that covers the whole screen (a modal
backdrop or cookie wall, whose close button the reader cannot press) keeps
its content in the page instead; a sticky bar taller than two fifths of the
screen across most of its width scrolls too.
GitHub issue pages and
release pages work, and so do most pages that render their content with
JavaScript; a page whose scripts need more than the reader has (WebGL or
canvas pixel readback, a live socket feed, a browser check) still shows little
or no text. Google's search
results are one such page (see
[Google needs a full web browser](#google-needs-a-full-web-browser)). The companion app is the way to send a link from a
phone if typing on the handheld is awkward.

If a page fails, the error is shown in the content area. Check Wi-Fi first, then
try the repository URL directly:

```text
https://github.com/jukaLang/JukaHubV2
```