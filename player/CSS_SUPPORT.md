# Web CSS support

The built-in reader is a text-and-box engine, not Chromium. This file is the
contract for what its CSS layer renders and what it deliberately does not. A
property that is accepted by the parser but listed as unsupported is a known
gap, not a silent promise.

## Rendered

### Stylesheet loading

- Linked stylesheets and `@import` inside them, and `@import` inside inline
  `<style>` blocks. Imports resolve relative to the page or the imported
  sheet, are bounded and cycle-safe, and keep media-qualified wrappers. Their
  `url(...)` references resolve against the imported stylesheet.
- Up to 64 linked sheets per page (16 MiB together, 4 MiB per source file),
  fetched eight at a time within a 20-second pass. A sheet past its share
  keeps complete leading rules instead of being dropped. Linked and inline
  rules share a 24 MiB budget and apply in page order; inline `<style>` blocks
  retain at least 8 MiB when linked sheets fill their allowance.
- A link's `media` query is honoured: `media="print"` is not fetched, other
  queries wrap the sheet in `@media`. `rel="alternate stylesheet"` and
  `disabled` links are skipped. The async-CSS loaders count as the sheet they
  become: `rel="preload" as="style" onload="this.rel='stylesheet'"` and
  `media="print" onload="this.media='all'"`.

### Selectors and generated content

- Type, class, id, attribute, descendant/child/sibling selectors.
- Native CSS nesting, including `&` parent references, relative descendant
  selectors and nested `@media`, `@supports`, `@container` and `@layer`
  blocks.
- `:root`, `:link`, `:visited`, `:hover`, `:focus`, `:target`, `:checked`,
  `:disabled`, `:enabled`, `:required`, `:optional`, `:read-only`,
  `:placeholder-shown`, `:empty`, `:defined`, `:lang()`, `:dir()`.
- `:not()`, `:is()`, `:where()`, `:has()`, `:first-child`, `:last-child`,
  `:only-child`, `:first-of-type`, `:last-of-type`, `:only-of-type`,
  `:is()` contributes the specificity of its most specific argument and
  `:where()` contributes none,
  `:nth-child()` with `odd`, `even`, integers and `An+B`.
- `::before`, `::after` and `::marker` with text `content`.
- `content` strings (including CSS escapes and concatenation), `attr()`,
  `counter()`, `counters()`, `open-quote`/`close-quote` and the quote negations.
- `counter-reset`, `counter-increment`, `counter-set`, nested counter scopes,
  and `counter()` number styles (`decimal`, `decimal-leading-zero`,
  `lower-alpha`, `upper-alpha`, `lower-roman`, `upper-roman`).
- `::marker` text and paint style (`color`, `font-size`, inherited typography).
  The reader has no marker background/border layer.

### Cascade

- Cascade layers: `@layer` blocks, `@layer a, b;` order statements, nested
  and anonymous layers, and `@import` with `layer` or `layer(name)`. Earlier
  layers lose to later ones and every layer loses to unlayered rules; for
  `!important` declarations the order is reversed, as in CSS (Tailwind 4 and
  many resets ship in layers).
- Margin and padding shorthands, the logical pairs (`padding-inline`,
  `margin-block`) and single sides (`padding-top`, `padding-inline-start`)
  settle side by side: the declaration that comes last in the cascade wins
  that side, so Tailwind's `p-4 pt-2` pads the top by 8px, not 24px.
- The UA sheet's side margins of `blockquote`, `figure` and `dd` (40px) give
  way to the page's own `margin` on that side, so a reset's
  `blockquote, figure { margin: 0 }` sets them flush.

### Box and layout

- `display: block`, `flex`, `grid` (including explicit
  `grid-template-columns`/`grid-template-rows` tracks,
  `minmax(0, 1fr)`, `minmax(220px, 1fr)` and `minmax(auto, 300px)`,
  `repeat(auto-fit/auto-fill, ...)` with container-relative repetition
  counts (auto-fit collapses unused tracks and their gaps, auto-fill keeps
  them), named `grid-template-areas` with `grid-area: header`, item
  placement with `grid-column`/`grid-column-start`/`grid-column-end` and
  `grid-row`/`grid-row-start`/`grid-row-end` (`span 2`, `2 / 4`, `1 / 3` and
  `1 / -1`), `grid-auto-flow: row|column|dense`, implicit-track sizing with
  `grid-auto-columns`/`grid-auto-rows`, and `justify-items`/`justify-self`
  (`place-self` too) on top of `align-items`/`align-self`, plus
  `justify-content` and `align-content` track distribution). Column
  `minmax(auto, <length>)` minima come from the placed items' measured
  min-content width and remain clamped by the maximum; row auto minima come
  from content height. Placement belongs to the element that declares it and
  is not inherited (as in CSS): a card list that is itself a grid item
  (`grid-area: 1/1/auto/-1` on the wrapping `<ul>`, CNN's standard card list)
  places its cards, not every link and heading inside them — those are auto-
  placed, so the cards stack instead of asking for one cell and drawing their
  headlines over each other. The table display modes
  `table`, `table-row`, `table-cell`, `table-header-group`, `table-row-group`,
  `table-footer-group`, `table-caption`.
- Flex direction, wrap, justify, align, gap, grow, shrink, basis, order,
  including `flex-flow` and `place-content` shorthands.
  `min-width: auto` gives each item a min-content floor measured from its
  longest unbreakable word; the floor participates in basis resolution,
  wrapping and the shrink pass, while `min-width: 0` disables it.
  An item with no width, basis or grow of its own is as wide as its content
  (`flex-basis: auto`), so `justify-content` places the room left over — a
  header's logo at one end and its menu at the other, a row of tags packed to
  the start — and content wider than the row shrinks in proportion to each
  item's width; items the reader cannot measure (a nested row, a picture of
  unknown size) share the row. `space-evenly` is distinct from
  `space-around`, and `safe`/`unsafe` alignment keywords are read. A lone item
  is placed too (`justify-content: center` centres a single button).
- Cross-axis alignment is in pixels: an item is as tall as what it paints, a
  line as tall as its tallest item or as the container's definite `height` /
  `min-height` (a 64px header bar, a full-screen hero), and `align-items` /
  `align-self` `center` and `end` drop an item inside it — a nav's links sit
  in the middle of a taller logo. `stretch` (the default) gives every item the
  line's height, so a row of cards ends level. In a column container with a
  definite height, `justify-content` distributes the spare rows, and
  `align-items` `center`/`end` put an item without a width of its own in the
  middle or at the end of the column at its content's width.
- Width (lengths, percentages, and `fit-content`, `max-content`,
  `min-content` and `stretch` with their vendor spellings: a fitted box is as
  wide as its longest line or widest word, its padding included, and
  `margin: 0 auto` centres it), `height`/`min-height`/`max-height` in
  pixels and percentages against a definite parent height, `min-width`/`max-width`, the logical sizing spellings (`inline-size`,
  `block-size`, `min-inline-size`/`max-inline-size`,
  `min-block-size`/`max-block-size`) as the width and the height of this
  horizontal, left-to-right axis, with the physical property winning where a
  page sets both (the same precedence the logical borders take),
  `box-sizing: content-box/border-box` (padding is included in border-box
  width and height), aspect ratio on
  replaced media, margins, paddings, logical margin/padding variants, auto
  margins on width-constrained blocks and on flex/grid items (main and cross
  axes), text indent, border radius. A margin or padding takes at most eight
  text rows (about 180 CSS px at the reader's size).
- `aspect-ratio` on a block in the flow: a box with no height of its own is as
  tall as its width over its ratio — its own `width`/`min-width`/`max-width`,
  else the column it sits in, with padding taken out and put back for
  content-box sizing — whether its children fill it or not. The height reaches
  both the box's paint (a 16:9 frame holding one line of text paints 16:9) and
  the flow after it: the next block starts under the ratio box, not under the
  line inside it (`webBoxUsedWidth`, `webBoxRatioHeight` and `closeBox` in
  `player/webpage.go`, the container pass in `player/webpage_flow.go`). Ratio
  heights land on the reader's text-row grid, so a 300 px box can be one row
  taller (324 px at a 36 px row). A ratio on a flex item or a positioned layer
  keeps its own rule (the item is sized by its container).
- An empty element the page sized keeps its place: a spacer div, a skeleton
  bar, a coloured plate, a media frame whose only content did not load, with
  `height`, `min-height` or a ratio, gets one line of its own whose character
  is clear (`boxSpacer` in `player/webpage.go`). Without it the element
  generated no block at all — its background and border were never painted and
  the block after it started at its top. An empty element with no size of its
  own stays out of the flow, so a clearfix `<div style="clear:both"></div>`
  still adds no gap. Measured on the bundled fixtures: the boxes these two
  rules size paint 4.1 M px² on CNN (was 150 k) and 173 k px² on Tailwind (was
  11 k). Pinned by `player/webpage_aspect_ratio_test.go`.
- The children of a flex or grid container are blockified, as in CSS: a link,
  a span or a label straight inside a flex row is an item with its own
  padding, background, border and radius (the buttons, pills and badges of
  most toolbars).
- Multi-column layout (`webpage_columns_test.go`): `column-count` (1 to 6) and
  `column-width` (as many columns of that width as the measure holds), with
  `column-gap` and the `columns` shorthand in either order.
  `column-count: 1` is the ordinary flow. A container's children are balanced
  across the columns by whole blocks — a column break falls between two
  blocks, never inside one — and every column gets its own measure, so text,
  lists, images, floats and nested boxes wrap and paint at the column's width.
  The gap is the page's `column-gap`, or CSS's 1em when the page sets none;
  the count shrinks until each column can hold a readable line (96px here),
  and the band stays inside the container's own width, `max-width` and
  padding, with the container's background spanning all the columns. A
  container the reader cannot balance — one child — keeps the ordinary flow,
  and content past the last column stacks under the band instead of being
  dropped. `column-rule`, with its `column-rule-width`/`-style`/`-color`
  longhands, paints a divider centred in each gutter *between* two columns at
  the parsed width (CSS's `medium`, 3px, when none is declared) and colour
  (currentColor by default), and nothing at the band's outer edges, nothing
  for a band that resolved to one column and nothing for
  `column-rule-style: none`. `column-span: all` on a child lifts it out of the
  columns to the container's whole measure, so the siblings before and after
  it are columnized into two separate balanced bands; `column-span: none` is
  ordinary column flow.
- Inline boxes (`webpage_inlinebox.go`): an inline element's horizontal
  margin, border and padding take their room before its first word and after
  its last, its background chip covers its padding and border on every side
  with its `border-radius`, and its border is drawn (a box broken over two
  lines has no side edge at the break). Elements and `::before`/`::after`
  content inside the box share its chip. An `inline-block` / `inline-flex`
  inline element (and every `<button>` and submit input, which an unstyled
  page draws with the browser's padding) is atomic: the line may break at its
  edges without a space and the box moves to the next line whole; once its
  vertical padding and border outgrow the row's spacing the line grows to
  hold them, while a plain inline box's padding overlaps the lines around it.
  An inline-level box's own `width`/`min-width`/`max-width` and `height` are
  its size: the box is as wide as the page says whatever its label measures
  (percentages of the block's content width, `box-sizing` honoured, the unused
  room standing after the label or split by `text-align`), as tall as its
  `height` asks with the label centred in it, and the text after it starts at
  its edge (`webInlineBoxWidth`). A label wider than the box no longer widens
  it: the box keeps its declared outer width and the text after it still starts
  at that edge, the label hanging out of the box where its `overflow` is
  `visible` and being trimmed at the box's padding edge for
  `hidden`/`clip`/`auto`/`scroll` — with an ellipsis under `text-overflow:
  ellipsis` (`webSizeInlineBox`). A `max-width` alone caps a box that has no
  width of its own once its label grows past it, and a box sized inside a sized
  box keeps its own width instead of taking its parent's. The declared size
  survives the ways the box is painted: a rounded, clipping box keeps its width
  and rounds its chip without shortening it, a box inside an `opacity` group
  keeps its width while the group's fade reaches its label ink, boxes in
  overlapping positioned layers each keep their own width and paint in
  `z-index` order, a box beside a `float` starts after the float and the float
  keeps its own width, a box in a `position: fixed` bar keeps its width at the
  top of the view and after scrolling, and a box inside a `table` cell is
  clipped inside the cell's content box
  (`webpage_inlineblock_paint_combinations_test.go`). What stays partial there:
  the fade reaches the label's ink but not the box's own background or border
  (the reader has no compositing layer, so a translucent group does not
  composite its boxes as a whole), `overflow: auto`/`scroll` trims like
  `hidden` and draws no scrollbar, and a percentage width resolves against the
  container's content width rather than the room left on the line.
- Viewport units `vw`, `vh`, `vmin`, `vmax`, their logical aliases `vi`/`vb`,
  and the modern `sv*`, `dv*` and `lv*` forms (`svh`, `dvh`, `lvh`, ...). They
  resolve against the reader's screen, including inside `calc()`, `min()`,
  `max()` and `clamp()`.
- `float: left/right` and the logical `inline-start`/`inline-end` spellings
  (`webpage_floats.go`). A floated block element floats with everything in it
  — a figure with its picture and caption, an infobox table, a caption box, a
  float grid's column, a sidebar — at its `width`, or as wide as its widest
  picture, line or row (a `display: table-caption` caption wraps under the
  picture instead of widening the figure; a box inside with a width of its own
  sets it), with its margins as the gap to the text. The lines beside a float
  are shortened by exactly the part its margin box covers and the lines below
  it have the whole measure again; a line with no room left beside it goes
  below it. A box that cannot run under a float — a background or border of
  its own, a picture, a rule, a flex row, a grid, a table (moved clear of it at
  its own width) — sits beside it, or below it when the room is too narrow.
  Floats stack: a second left float stands right of the first, a right float
  left of the earlier one, and a float that does not fit beside them drops
  below. `clear: left/right/both` (and the logical spellings) moves a block —
  its children too — below the floats; on a float it moves only the float. A
  clearfix (`::after { content: ""; clear: both }`), `<br clear="all">`, an
  element with `overflow: hidden/auto/scroll` or `display: flow-root`, every
  flex or grid item, table cell, positioned layer and float, and the page
  itself hold their floats: what follows starts below them.
- The page is laid out at the full width of the view, as a browser lays a
  page out at its window's width, and `@media` and `vw` answer for that same
  width (no narrower reading column).
- `position: relative/absolute/fixed`, physical and logical inset properties
  including the `inset-block`/`inset-inline` two-axis shorthands, z-index. An
  absolutely positioned box is one layer with everything in it: its heading,
  paragraphs, buttons and pictures are measured together and placed at its
  insets in the nearest positioned ancestor (or the page), whose text and
  pictures give it its rectangle. A box without insets keeps its static
  position, where its markup would have put it in the flow. A layer without a
  width shrinks to its widest line; one with both inline edges set stretches
  between them; both insets with a width and `margin: auto` centre it. An
  absolute box held by both its `top` and `bottom` (`inset: 0`) with no height
  of its own is as tall as the room between them: its surface fills it, and
  its own flex or grid container gets that height, so an overlay's caption
  sits at the foot of its photo and a play button in its middle; a box that
  is only a picture (`absolute inset-0` around an `h-full w-full
  object-cover` image) fills that room with it, cropped. A positioned
  container whose children all left the flow keeps a line and its height of
  its own; so does one holding nothing but an absolutely positioned picture
  (`picture img{position:absolute;inset:0}`, a news card's cover), which sits
    in the frame's own `aspect-ratio` or height box instead of the page's.
  An absolutely or fixed positioned inline element (a `<span>`
  badge, ribbon or label) leaves its line too and is placed at its insets,
  while the text around it stays one line; a link, a label, a form control,
  a visually hidden label and one whose containing block is a positioned
  inline element keep their place in the line.
- `position: fixed` boxes are layers pinned to the screen — at their top or
  bottom inset, centred by `margin: auto`, or at their static place — and stay
  there while the page scrolls under them; their links and fields are tapped
  where they are drawn.
- Section links: an in-page `#fragment` link, or a page loaded with a
  `#fragment` in its address, scrolls the view to the element with that `id`
  (or `<a name>`). The jump moves the element up by its `scroll-margin-top`
  plus the root element's `scroll-padding-top` (with the first value of the
  `scroll-margin`/`scroll-padding` shorthands and the `-block-start` forms,
  lengths in px/em/rem), so a sticky or fixed header does not cover it. A
  fragment with no matching element leaves the view where it is.
- Stacking: the page paints as CSS stacks it — layers with a negative
  z-index, the flow's surfaces in tree order (a box's own background under the
  boxes and pictures nested in it, and around its pictures: a card's surface
  reaches behind the photo at its top), floats, the flow's pictures and text,
  then positioned layers and pinned sticky bars by z-index. A negative layer
  whose stacking context stays in the flow paints after that context's own
  surface and before the flow surfaces that follow it, as CSS paints a
  negative context. A z-index orders a
  layer inside the stacking context of a positioned ancestor with a z-index, a
  fixed or sticky one, a translucent or transformed one, one with
  `isolation: isolate`, a `filter` or `backdrop-filter`, a `mix-blend-mode`,
  `will-change`, `contain: paint`/`layout`, `perspective`, a `clip-path` or a
  mask, or a flex or grid item with a z-index, so a badge's `z-index: 9999`
  inside a `z-index: 1` card stays under a `z-index: 2` header, even when
  several contexts nest between the two, and a layer at `z-index: 10` inside a
  positioned card with no `z-index` of its own still paints over a `z-index: 5`
  panel beside the card, because the card starts no stacking context, and a
  `-z-10` picture in an `isolate` hero stays over the hero's background. A box
  that establishes containment without positioning — any `transform` or the
  individual `translate`/`rotate`/`scale`, a `filter` or `backdrop-filter`,
  `perspective`, `contain: layout`/`paint`, `will-change` of one of those,
  `content-visibility` or `container-type` — is the containing block of the
  positioned boxes inside it, as CSS says, so a badge in a
  `transform: translateZ(0)` or `contain: paint` card sits on the card instead
  of at the page's corner, and a `position: fixed` bar inside a filtered
  wrapper stays in that wrapper instead of pinning to the screen. A
  relatively positioned element of the flow is painted, with everything in
  it, in that order with the layers wherever it overlaps one, so a hero's
  `relative z-10` heading is over its `absolute inset-0` picture. Two
  overlapping relatively positioned siblings also keep their z-index order:
  an earlier one with a higher stacking key is lifted over a later sibling
  with a lower key. A static flex or grid item with a z-index does the same
  when its cell overlaps a sibling's cell. An `overflow: hidden` containing
  block, or a box around it, clips its layers
  (a carousel's frame clips the captions of the slides in its track). A layer
  wholly outside the page or its clip (a skip link parked above the page, an
  off-canvas drawer, a carousel's next slide), a fully transparent positioned
  block and a screen-reader-only one (the 1×1 px `sr-only`/`visually-hidden`
  box) are not painted, nor is a fixed box parked wholly past the screen's
  left, top or right edge even inside another positioned box (html5test's
  `left: -240px` index menu). Links and fields inside layers and floats are D-pad
  and tap targets, a tap goes to the topmost one, and find-in-page searches
  their text.
- `calc()` over `px`, `em`, `rem`, percentages and viewport units, plus
  `min()`, `max()` and `clamp()` in ordinary lengths. A `width`, `min-width`,
  `max-width`, `flex-basis` (or the `flex` shorthand's basis), `left` or
  `right` that mixes a percentage with lengths (`calc(100% - 300px)`,
  `min(100%, 40rem)`) is the percentage it comes to in the parent's modelled
  width, so it still scales with the column the box gets; `round()` and the
  other stepped functions over a percentage are left as written.
- Container queries and container-relative units.
- Images, video, forms and details/summary layout. An inline-level image
  (not `display: block`, floated, positioned or a flex/grid item) is an
  unbreakable box inside its line: it wraps like a word, stands on the
  baseline or follows `vertical-align: middle/top/bottom`, and a link made of
  images is a D-pad stop. Image sizes are CSS px on the same scale as text;
  `width`/`height` attributes win over the file's natural size.
- `display: inline-block` (and `inline-flex`/`inline-grid`) on block-level
  elements: consecutive siblings form a wrapping row, each box as wide as its
  content (or its `width`), justified like the parent's `text-align`, with
  its own padding, background, border and radius. A block-level sibling ends
  the row. An `<li>` with `display: inline` or `inline-block` has no marker.
- `transform: translate()`, `translateX()`, `translateY()` and
  `translate3d()` (lengths and percentages of the box), after its size is
  known: a positioned layer moves by it, and so does a box in the flow without
  leaving its place there (`left: 50%; transform: translateX(-50%)` centres a
  relatively positioned block; a card pulled up into a hero overlaps it).
  The individual `translate` property (`translate: -50% -50%`, Tailwind 4's
  centring utility) adds to it. Percentage insets resolve against the containing
  block; a relative `left`/`right` in percent against its width. A relatively positioned block moves with its background.
- 3D transforms and perspective (`webpage_transform3d.go`): `rotateX()`,
  `rotateY()`, `rotateZ()`, `rotate3d()`, `translateZ()`, `translate3d()`,
  `scaleZ()`, `scale3d()` and `matrix3d()`, the individual `rotate`/`scale`/
  `translate` properties with a z component, and the CSS `perspective` and
  `perspective-origin` properties (also the `-webkit-` forms) are composited
  through a 4x4 matrix. A layer whose element or ancestor carries a 3D
  transform or perspective paints into its surface and projects that surface
  as a textured triangle mesh subdivided per cell, with perspective-correct
  UVs; a 2D-transformed layer under a perspective/3D ancestor is projected
  the same way. `backface-visibility: hidden` culls a surface turned away
  from the viewer, `transform-origin` takes a z value, `transform-box:
  content-box`/`fill-box`/`view-box` selects the origin box, and nested
  layers inside a perspective parent are projected inside its surface.

- `line-clamp` and `-webkit-line-clamp` (on `display: -webkit-box` with
  `-webkit-box-orient: vertical`, the only place browsers honour the prefixed
  form): the element keeps that many lines of its text, and the last kept
  line ends in "…" when text was cut. Such a legacy vertical box is laid out
  as a block of lines, not as a flex row of its inline children.
- `text-align: -webkit-center` (also `<center>` and `align="center"` on a div
  or table part) centres narrower boxes as well as text. A table narrower than
  its column is centred by it or by `margin: auto` / `align="center"`; a rule
  (`<hr>`) narrower than its column sits in the middle. A table cell keeps
  start text alignment when the centring comes from `<center>` or
  `align="center"` on an ancestor; the cell's own `text-align` or `align`
  attribute still applies.
- `border-spacing: 0` (and `cellspacing="0"`) means no gap; only a table
  with no spacing at all gets the 2px default.
- CSS masks: `mask-image` / `-webkit-mask-image`, the `mask` / `-webkit-mask`
  shorthand, and the longhands `mask-size`, `mask-position`, `mask-repeat` and
  `mask-mode`, drawn on the element's group surface (`webpage_mask.go`). The
  first mask layer is a linear, radial or conic gradient (repeating forms
  included) or a `url()` picture (PNG, JPEG, GIF, WebP or an SVG data URI,
  fetched with the page's images and decoded in process). It is sampled into
  the element's border box and fades the whole surface — background, borders,
  text, pictures and positioned children — by its alpha (`mask-mode: alpha`,
  the default and `match-source`), or by luminance (`mask-mode: luminance`)
  where black hides and white shows. `mask-size` (`auto`, `cover`, `contain`,
  lengths and percentages), `mask-position` and `mask-repeat` (`repeat`,
  `repeat-x`, `repeat-y`, `no-repeat`) place the mask tile; pixels outside a
  `no-repeat` tile or the border box are hidden. Up to four mask layers
  stack, combined through the Porter-Duff operators of `mask-composite`
  (`add`, `subtract`, `intersect`, `exclude`); the longhands take
  comma-separated lists matched to the layers by index. `mask-origin`/
  `mask-clip` other than border-box and `mask-border` are not modelled. An
  empty inline-block box with a width or height, a fill colour and a
  `mask-image` is drawn as a masked icon box (`webpage_icons.go`).
- SVG: inline `<svg>`, `<img src>` SVG files, SVG `<picture>` sources and
  `data:image/svg+xml` URIs (base64, percent-encoded or utf8, including in
  CSS `url()`), rasterised by `webpage_svg.go`: paths (every command, arcs
  included), rect/circle/ellipse/line/polyline/polygon, groups, nested
  `<svg>`,   `<use>` and `<symbol>` (also from sprite sheets elsewhere on the
  page, hidden ones included, and from external `sprite.svg#id` sheets fetched
  with the page's images), transforms, presentation attributes,

  `style=""`, simple `<style>` rules (tag, `.class`, `#id`), `currentColor`
  (the element's text colour), the page's CSS `fill`/`stroke` on the
  `<svg>`, fill/stroke opacity, `fill-rule`, caps, joins and miter limits,
  linear/radial gradients (with `href` inheritance),   `<pattern>` fills and
  strokes, `stroke-dasharray`/`stroke-dashoffset` dashes, `<clipPath>`
  clipping (`clip-path="url(#id)"`, user-space and
  `clipPathUnits="objectBoundingBox"` clip paths, nested clips intersect), `<foreignObject>` HTML (text, blocks, inline CSS and data-URI pictures, laid out by the page painter, clipped to the object box and painted through SVG `<mask>` and `<filter>` effects), `<mask>` masks (`mask="url(#id)"`: luminance by default,
  `mask-type: alpha` when set; solid, gradient, pattern or grouped mask
  content drawn in the element's user space), and SVG `<filter>` effects
  (`filter="url(#id)"`: `feGaussianBlur`, `feOffset`, `feDropShadow`,
  `feFlood`, `feColorMatrix`, `feComposite`, `feBlend` and `feMerge`, with
  named `result`/`in`/`in2` wiring), and markers (`marker-start`,
  `marker-mid` and `marker-end` on paths, lines, polylines and polygons, with
  `markerUnits`, `orient`, `refX`/`refY`, `viewBox` and
  `preserveAspectRatio`). `<text>`/`<tspan>` are set in the reader's faces as glyph
  outlines under the element's transform, with `x`/`y`/`dx`/`dy` lists,
  `text-anchor`, `dominant-baseline`, `font-size`, `font-weight` and
  `letter-spacing`; they fill and stroke like any other shape. `<image>`
  `href` data URIs and remote http(s)/relative pictures (PNG, JPEG, GIF or
  SVG) draw scaled into their box with `preserveAspectRatio` (`meet`/`none`,
  and `slice` clipped to the box); relative remote URLs resolve against the
  page, SVG file or external sprite-sheet address. An `<svg>` without a size takes its
  `viewBox` size.
- Tables: row/cell flow, `colspan`/`rowspan` (clamped to 32 tracks and the
  remaining rows), `<colgroup>`/`<col>` widths and `span` values matched
  left-to-right, `table-layout: auto/fixed`, direct cell widths, empty rows
  retained for rowspan gaps, and `border-collapse: separate/collapse` with
  `border-spacing`. Every cell's background, borders and shadow reach the
  bottom of its row, and its content sits by `vertical-align` (or `valign`)
  given on the table, a row group, the row or the cell, cascaded as a
  browser does: `middle` by default in an HTML table (the UA sheet's
  `tbody`, also the implicit one), `inherit` taking the table's value
  (Bootstrap 5), `top`/`bottom` (`text-top`/`text-bottom` count as those),
  and an explicit `baseline` — as CSS resets write it — read as `top`, which
  is also where CSS table boxes (`display: table-cell`) start. A cell's own
  `vertical-align` places its content; it no longer raises or drops the
  cell's text as an inline offset. Collapsed borders resolve
  conflicts by width, style priority (hidden > double > solid > dashed >
  dotted > none), then cell over row over table, and each interior edge
  paints once. A cell with nothing to draw (`<td></td>`, `<td>&nbsp;</td>`)
  still takes its column, one blank line tall when it holds a no-break space
  or a `<br>`. An auto table measures a cell's text on one line (its
  max-content width) and, when the columns want more than the table has,
  each keeps its longest word and gives up the room above it in proportion,
  as a browser's automatic table layout does. A column whose cells are all
  empty is a 2 px sliver and takes none of the spare room.

### Typography and paint

- Words in a script the reader's face lacks (CJK, Arabic, Hebrew, Indic,
  Thai…) are set in a fallback face that has them — a downloaded Noto CJK
  face, a Noto font in JukaHub's fonts folder, or the machine's own — at the
  run's size and weight (`webpage_script.go`). Right-to-left words are
  reversed and Arabic letters joined through Unicode's presentation forms;
  there is no full bidi reordering of phrases and no Indic shaping.
- Colour, background colour, linear/radial/conic gradients and opacity, with
  every CSS colour form (`webpage_color.go`): hex, the 148 named colours at
  their exact values (`red` is #ff0000), the system colours (`Canvas`,
  `CanvasText`, `LinkText`, `ButtonFace`, `Mark`, …) as a light-mode Chrome
  has them, `rgb()`/`hsl()`/`hwb()` in the comma and space syntaxes,
  `lab()`/`lch()`/`oklab()`/`oklch()` (Tailwind CSS 4's palette), `color()`
  in the predefined spaces (display-p3 and the rest mapped into sRGB),
  `color-mix()` (Tailwind 4's opacity modifiers, mixed with premultiplied
  alpha), `light-dark()` (the light value) and relative colours
  (`rgb(from var(--brand) r g b / 50%)`).
- A page that sets no colours is black text on white, links #0000ee. Only an
  `<a>` with an `href` is a link: its colour is the link colour unless the
  page colours the link itself — the colour of the text around it does not
  reach it, as in a browser — and `color: inherit` / `currentColor` takes the
  surrounding colour (Tailwind's reset). `<a name>` is plain text. An
  unstyled link on a dark surface takes Chrome's dark-scheme link colour.
- Translucent colours are what they look like on their backdrop: a text
  colour such as `rgba(0,0,0,.54)` is drawn as that grey, a translucent fill
  (`rgba(255,255,255,.06)` on a dark page) is judged as the colour it shows,
  a background with alpha 0 (`rgba(0,0,0,0)`, `transparent`) is no surface,
  and a translucent page colour is composited over white. `color:
  transparent` keeps the words' room and paints nothing. A transparent
  gradient stop fades its neighbour in or out (premultiplied), not through
  grey.
- The reader keeps the author's text colour. It only replaces one that would
  all but vanish into the surface the reader knows for it (contrast under
  1.5:1 — the page assumed a background the reader could not draw); text over
  a picture (a covering background image, or a positioned overlay on an
  `<img>`) and text with a contrasting shadow are never changed.
- Borders and outlines without a colour are drawn in `currentColor`; a
  transparent one (Bootstrap's `.btn` and nav tabs, Tailwind's
  `outline-none`) draws nothing, and a `border-color` later in the cascade
  replaces the colour of a `border` shorthand (`.btn-outline-primary`).
  `text-shadow` inherits; `text-shadow: none` ends an inherited one.
- Font size (up to twice the body size), weight (a real bold face: Inter
  SemiBold, or an emboldened copy of a picked UI face; numeric weights from
  600 up are bold), text transform, text align (including `justify`), line
  height, `font-style: italic/oblique` (synthetic italic face),
  `letter-spacing`, and `word-spacing`. A font size in `em` or `%` is
  relative to the parent's size (not to the tag's default), `rem` follows the
  root element's size (`html { font-size: 62.5% }` makes 1rem 10px), and
  `inherit`/`unset` on font-size, font-weight, font-style and text-align take
  the parent's value even on a heading or `<th>`.
- Gradient text: with `background-clip: text` (or the `-webkit-` spelling)
  the background ramp paints the glyphs and no background box is painted. A
  horizontal ramp — `to right`, `90deg`, the form these headings are written
  in — colours every glyph at its own place across the element's own content
  box (`webpage_textclip.go`), so line two of a wrapped heading continues the
  sweep; the run is split into colour spans once, when its row's paint runs
  are built, and one stretch of one colour stays one draw call. A ramp down,
  off the axes, radial or conic keeps the average colour, because one glyph is
  one solid colour and those ramps need a mask of the glyph shapes. A visible
  `-webkit-text-fill-color` is the glyph colour.
- `vertical-align: super` and `sub` raise and drop the baseline by a third and
  a fifth of the parent's size, and a relatively positioned inline box moves
  by its `top`/`bottom` (normalize.css and Bootstrap draw `<sup>` that way).
  Inline descendants move with the box, so the link inside a footnote
  `<sup>` is raised too.
- `transform-origin`: the point a rotation, scale or skew turns about, as
  `left`/`center`/`right`/`top`/`bottom`, percentages or lengths (one or two
  values, and the three/four-value keyword-plus-offset form — `left 10px top`,
  `right 20% bottom 5px`), with the `-webkit-` spelling. The individual
  `rotate` and `scale` properties turn about the same point, and the offscreen
  surface a transformed layer is composited from grows to cover that footprint.
  Percentages resolve against the box's painted area — the union of its
  background, gradient and image tiles and its border edges, so a tiled
  background still measures the whole box — and fall back to the layer's
  extent when the box paints nothing of its own. `transform-box` and
  three-dimensional origins are not modelled.
- `font-family` chooses between three faces: the UI face; a monospace face
  for `monospace`, `ui-monospace`, the common code families (Menlo, Consolas,
  Courier New, Fira Code, JetBrains Mono, …) and `<pre>`, `<code>`, `<kbd>`,
  `<samp>`, `<tt>`, when the machine has one (`termPtyMonoFontPath`: a
  `*Mono*.ttf` in JukaHub's fonts folder, Consolas or Cascadia Mono on
  Windows, DejaVu, Liberation or Noto Sans Mono on Linux); and a serif face
  for `serif`, `ui-serif` and the common serif families (Georgia, Times,
  Linux Libertine, Cambria, Charter, Merriweather, Lora, "… Serif", "…
  Slab"): a `*Serif*.ttf` in JukaHub's fonts folder, Georgia or Times New
  Roman on Windows, DejaVu, Liberation or Noto Serif on Linux, and otherwise
  the embedded Library serif (Lora), so the handhelds have one too. A word the
  serif face cannot draw stays in the UI face; Legible reading font and Bold
  text keep every run in the UI face. Unknown families keep the inherited
  choice.
- Soft hyphens (`&shy;`) are break points: a word longer than the rest of its
  line breaks at the last one that fits and shows a hyphen there; elsewhere
  they are not drawn.
- Every line is set on one baseline: runs of different sizes and faces, and
  inline images, align as in a browser.
- Icon fonts: Private Use Area code points (Font Awesome and the like) are
  dropped instead of drawing as stray marks, and Material Icons / Material
  Symbols ligature names (by family or by the `material-icons*` /
  `material-symbols-*` classes) become the nearest glyph Inter has (arrows,
  ×, ✓, ‹ ›, ★, …) or nothing.
- `white-space: normal`, `nowrap`, `pre`, `pre-wrap`, `pre-line` and
  `break-spaces`. `nowrap` keeps one line and ellipsizes overflow; `pre` keeps
  authored spaces and newlines without wrapping; `pre-wrap` and `break-spaces`
  preserve both and still wrap; `pre-line` preserves newlines while collapsing
  spaces. Justified text stretches inter-word gaps on every line except the
  last, so non-final lines reach the right content edge.
- `overflow-wrap: anywhere`/`break-word`, the `word-wrap` alias, and
  `word-break: break-all`/`break-word` break long tokens into full-width text
  runs instead of replacing them with an ellipsis. `anywhere` and `break-all`
  also lower flex/grid min-content widths; `overflow-wrap: break-word` keeps
  the unbroken intrinsic floor. A single token can create at most 256
  fragments, and tokens over 8 KiB use the bounded fallback.
- `text-overflow: clip` and `ellipsis` choose how a non-wrapping block's last
  visible line ends. Without either declaration the reader keeps its existing
  ellipsis fallback.
- `text-decoration` underline/strikethrough, `text-decoration-color`, pixel
  `text-decoration-thickness`, and `solid`/`double`/`dotted`/`dashed`/`wavy`
  `text-decoration-style`. `text-underline-offset` moves the underline away
  from (`8px`, `0.2em`) or toward (`-2px`) the text; `auto` keeps the reader's
  own placement, as a browser's does. Strikethroughs are not moved by it.
- `font-variant-caps: small-caps`, `font-variant: small-caps` and the petite,
  unicase and titling spellings set lower-case letters as capitals a size
  smaller; other `font-variant` sub-properties are ignored.
- `text-shadow`: the first visible layer's offset and colour; its blur only
  softens the alpha.
- `box-shadow`: every visible outer layer, up to four, painted in CSS order
  (the first on top), each with its offset, blur (a soft falloff of layered
  translucent rects, up to 96 device px) and spread. Inset layers are painted
  too, up to four: the shadow an input, well, pressed button or sunken panel
  casts on its own inside edge. The hole a layer falls from is the padding box
  shrunk by a positive spread and moved by the offset, so `inset 0 2px` is a
  dark strip under the top edge and `inset 0 0 20px` an even glow round all
  four; a blurred layer is a stack of bands moving inward, fading away from
  the edge, and the bands keep the box's `border-radius`. The shadow paints
  over the element's own background and under its text and borders, as CSS
  orders them; a layer with a transparent colour paints nothing.
- Borders in `solid`, `dashed`, `dotted`, `double`, `none` and `hidden`
  styles; border width and colour; outlines as a separate box edge with
  `outline-offset` and the same line styles via `outline-style` (or the
  `outline` shorthand); list styles and list-style none. The logical spellings
  `border-inline`, `border-block`, `border-inline-start`/`-end`,
  `border-block-start`/`-end`, their `-width` longhands (one value or an
  inline/block start-then-end pair) and the four logical corner radii
  (`border-start-start-radius`, …) draw the physical edge this horizontal,
  left-to-right reader has: inline-start is the left edge and block-end the
  bottom one. A physical declaration the page also sets (`border-left`) wins
  over the logical shorthand, and a side beats the axis shorthand that covers
  it. A list whose page sets
  its start padding (`ul { padding: 0 }`) drops the reader's 18px item
  gutter, which stands in for the browser's 40px list padding.
- `visibility: hidden/collapse` keeps the element's flow and text metrics and
  suppresses its paint; a descendant with `visibility: visible` paints again.
- `object-fit: fill/contain/cover/none/scale-down` and `object-position`
  keywords, percentages and pixel lengths on images and video cards; when
  omitted, the reader keeps its historic centre-cover crop.
- Comma-separated `background-image` / `background` layer lists, with each
  layer keeping its own image/gradient, size, position and repeat. Layers are
  painted in CSS order (the first layer on top), with a cap of four layers and
  512 background tiles per block; anything beyond that is capped rather than
  allowed to hang layout.
- `background-image: url(...)` layers under the block content, with
  `background-size` (`auto`, `cover`, `contain`, explicit lengths/percentages)
  and `background-position` keywords/percentages/lengths resolved against the
  block paint box. `background-repeat` repeats image and gradient layers
  (`repeat`, `repeat-x`, `repeat-y`, `no-repeat`, and the two-value form),
  anchored at the positioned origin and clipped to the padding box. `space`
  keeps tile size and distributes equal gaps without far-edge clipping;
  `round` rescales tiles so an integer count fills the box. Gradients accept
  the same sizes, positions and repeats. A linear gradient is drawn at its
  real angle (`135deg`, and `to bottom right` with its angle from the box's
  shape), and a radial one as rings around its centre — circle or ellipse,
  `closest-side`/`farthest-side`/`closest-corner`/`farthest-corner` or
  explicit radii, `at` keywords, percentages or lengths — both as GPU
  geometry clipped to the box's rounded corners (`webpage_gradient.go`), and
  so is a conic one (`from` an angle, `at` a position, stops by angle or
  percentage: pie charts and colour wheels). `repeating-linear-gradient()` and
  `repeating-radial-gradient()` repeat their stops as stripes and rings; a stop
  with two positions (`red 0 25%`) or two stops at one place make a hard edge;
  a stop placed in px (`transparent 0, #000 40px`) is resolved against the box
  it is drawn in.
- `vertical-align` (`baseline`, `middle`, `top`, `bottom`, `text-top`,
  `text-bottom`, plus lengths/percentages) shifts the inline run inside its
  line slot; decorations move with it.
- `overflow`, `overflow-x` and `overflow-y` with `hidden`/`clip` clip the
  block's descendant runs, background/border rects, images and videos to its
  padding box at paint time.
- Box `opacity` multiplies into text, fills, borders, gradients, images and
  video card chrome/thumbnails; `opacity: 0.5` therefore paints a different
  alpha from `1`.
- `border-radius` on an image clips the picture itself (SDL_RenderGeometry;
  a renderer without it draws the picture square), so a `50%` avatar is a
  circle.
- Links, focus outlines and reader selection states.
- Media features beyond the viewport size are answered as a light-mode desktop
  Chrome on an sRGB screen with reduced motion: `prefers-color-scheme: light`,
  `prefers-reduced-motion: reduce` (content waiting for a fade-in is shown),
  `hover: hover`, `pointer: fine`, `scripting: enabled`, `forced-colors: none`,
  `prefers-contrast: no-preference`, `display-mode: browser`, `color`,
  `monochrome`, `grid` and `resolution` (the reader's CSS pixel scale). A dark
  palette written for `prefers-color-scheme: dark` no longer replaces the
  light one, and a `<picture>` source for dark mode is not picked.

## HTML elements

- Block flow: `body`, `p`, `div`, `section`, `article`, `main`, `header`,
  `footer`, `aside`, `nav`, `form`, `fieldset`, `figure`, `figcaption`,
  `address`, `dl`, `dt`, `dd`, `li`, `tr`, `details`, `summary`, `blockquote`,
  `pre`, `listing`, `h1`–`h6`, `dialog`, `hgroup`, `menu`, `search`,
  `center`.
- The browser's own defaults: `h1`–`h6` are 2, 1.5, 1.17, 1, 0.83 and 0.67
  times their parent's size with Chrome's em margins; `p`, `pre`,
  `blockquote` and `figure` have one em above and below; `blockquote` and
  `figure` are indented 40px on both sides (no rule), `dd` 40px on the left,
  unless the page sets that margin itself;
  `code`, `kbd`, `samp`, `tt` and `pre` are 13/16 of the surrounding size and
  monospace, with no background of their own; `mark` is yellow with black text;
  `small` and `sup`/`sub` are a step smaller, `big` a step larger; `th` is
  bold and centred; `q` is quoted (“ ”) unless the page's own `::before` /
  `::after` content replaces the quotes; `abbr[title]` has a dotted
  underline; `nobr` does not wrap.
- Lists: `ul`, `ol`, `li`, including nested lists and custom counters. Nested
  bulleted lists step from disc to circle to square; `<ol start>`,
  `<li value>` and the `type` attribute (`1`, `a`, `A`, `i`, `I`, `disc`,
  `circle`, `square`) number and mark the way the page says. The marker
  follows `list-style-type`, not the tag (`ul { list-style-type: decimal }`
  numbers): `disc`, `circle`, `square`, `decimal`, `decimal-leading-zero`,
  `lower/upper-alpha`/`-latin`, `lower/upper-roman`, `lower-greek`,
  `disclosure-open/closed`, a string (`"→ "`), and decimal for the
  numbering systems of other scripts. `<ol reversed>` counts down from its
  item count. Only a list item draws a marker: `li { display: block }` and a
  flex or grid `<li>` have none, and any element styled `display: list-item`
  has one. An item whose list's start padding the page sets hangs its marker
  left of its text (`list-style-position: outside`; `inside` keeps it in the
  line), and a list styled `display: inline` stays in its line.
- Newer CSS: the two-keyword `display` values (`block flex`, `inline grid`,
  `inline flow-root`, `block flow list-item`), `@scope (root) { … }` (rules
  apply inside the root, `:scope` is the root; the `to (…)` limit is not
  modelled), and the math functions `round()`, `mod()`, `rem()`, `abs()`,
  `sign()`, `pow()`, `sqrt()`, `hypot()`, `exp()`, `log()` and the constants
  `pi` and `e`, inside `calc()` or written bare.
- Inline and text: `a`, `span`, `strong`, `b`, `em`, `i`, `u`, `ins`, `s`,
  `del`, `strike`, `small`, `big`, `mark`, `code`, `kbd`, `samp`, `var`, `q`,
  `cite`, `abbr`, `time`, `sub`, `sup`, `font`, `nobr`, `br`, `wbr`, and
  unknown/custom tags (inline).
- Presentation attributes, as zero-specificity hints that any CSS rule
  overrides (`webpage_hints.go`): `bgcolor` (also written without `#`),
  `align` (text alignment; on `img`, `left`/`right` float and
  `middle`/`top` align; on a `table`, `center`), `width`/`height` on tables
  and cells, `width`/`size`/`color`/`noshade` on `hr`, a table's `border`
  (with `bordercolor`), `cellpadding` and `cellspacing`, `valign` on rows,
  row groups and cells, `nowrap` on cells, `background` (a picture) on the
  body, tables, rows and cells, `hspace`/`vspace` on images, `<font color
  size face>`, and `<body text link bgcolor background>`.
- Replaced/media: `img`, `picture`/`source`, `svg`, `hr`, `video`, `audio`,
  `iframe` embeds, and a CAPTCHA widget in one (reCAPTCHA, hCaptcha,
  Turnstile, Arkose, GeeTest, Yandex SmartCaptcha, a page's own captcha) or in
  the container the service's script fills (a `div`, `span`, `section` or
  `label` with `class="g-recaptcha"`, `"h-captcha"` or `"cf-turnstile"` and
  its site key),
  which keeps the box Chrome gives the variant the page asked for — the
  standard frame, the compact checkbox, Turnstile's flexible width, or nothing
  for an invisible widget — with the service named inside it instead of the
  embed link, plus the sentence that the check cannot be completed in this
  browser and a DuckDuckGo way forward (an invisible widget gets that note
  without a box). `canvas` that a page script draws into with `getContext('2d')`
  is painted from the canvas's own pixels (see **Canvas 2D** below); a canvas
  no script draws into, `object`, `embed`, an `<svg>` with nothing to draw but
  a background or border, and media without a playable source keep a real
  placeholder box with their resolved width, height, background and border.
  Their fallback content is not interpreted.
- Forms: `input` (text/password/checkbox/radio/submit/range/etc.), `textarea`,
  `select`/`option`, `button`, `label`, `legend`, `output`, `progress`, `meter`.
  A text field, textarea or select keeps the border and `border-radius` its
  page gives it, a field's `max-width` caps its `width`, a button's `height`
  sizes its box (label in the middle, at most three rows), a field's text
  stands on the line's baseline beside buttons and labels, and controls side
  by side are separate boxes. An `<input type="submit">` with no value shows
  its HTML default label ("Submit"); a `<button>` with no content (a search
  bar's magnifier drawn by a background image, an icon-only nav toggle) shows
  no word at all, since HTML gives it none — the reader does not invent one.
  `progress` and `meter` draw as rounded bars: their track takes the page's
  `background` colour when it sets one, their value label sits centred in the
  bar, and the filled share is CSS `accent-color` when the page names one —
  else blue for a progress and, for a meter, green in the optimum region,
  amber in a suboptimal one and red in the region opposite the optimum, from
  the element's `min`, `max`, `low`, `high`, `optimum` and `value` attributes.
  CSS `accent-color` (inherited) also colours the box or dot glyph of a ticked
  checkbox or radio.
- Table structure: `table`, `thead`, `tbody`, `tfoot`, `tr`, `td`, `th`,
  `caption` render rows and cells through the table grid; `caption` is a
  centred block above the rows. `colspan`/`rowspan` claim grid slots, direct
  `width` on cells sizes columns, fixed layout reads the first row, and
  `border-collapse: collapse` leaves one shared edge between neighbours.
  `colgroup`/`col` widths (including `span`) define column tracks in fixed and
  auto layout, with a cell's own width winning where CSS gives it precedence.
  A `<tr>` with no cells still reserves a row when rowspans occupy it.
  A cell holding several blocks (paragraphs, a list, a table) is one cell
  with its blocks stacked in it, its surface painted round all of them over
  the row's height; a table inside a cell or a flex/grid item is laid out at
  that cell's or item's width. Markup a page leaves unclosed (`<td>a<td>b`,
  `<li>` without `</li>`) is closed as HTML's parser closes it, with or
  without scripts.
- `<details>` draws its summary and `[+]`/`[-]` marker; the body is kept out
  of the layout until the marker or the summary's own words are activated.
  `<dialog>` stays hidden unless it carries `open` (an open one is a centred
  card sized to its content, white with a thin grey border and padding unless
  the page styles it).
- `head` metadata and `script`/`style`/`noscript`/`title` content are not
  painted. Raw-text containers (`svg`, `canvas`, `template`, `object`) are not
  interpreted as HTML.

### Canvas 2D

A `<canvas>` a page draws into with `getContext('2d')` is rendered through the
reader's own software 2D context (`player/webcanvas.go`,
`player/webcanvas_text.go`, prelude `webdom/72_canvas.js`). The canvas bitmap
is sized by its `width`/`height` attributes (default 300×150; changing either
clears it and resets the context, as in a browser) and by CSS when the page
styles it. Drawing is clipped to the canvas bitmap and, like an image, laid out
in the canvas's box with CSS sizing, `object-fit`, `border-radius`, `opacity`,
clipping and stacking order. A canvas is serialized as a PNG data URI on
`data-jh-canvas` and drawn as an image block, so a canvas inside a flex or grid
box, a transformed layer or a rounded card behaves like the picture it is.

Supported 2D surface:

- Rects: `fillRect`, `strokeRect`, `clearRect`.
- Paths: `beginPath`, `moveTo`, `lineTo`, `quadraticCurveTo`,
  `bezierCurveTo`, `closePath`, `arc`, `arcTo`, `ellipse`, `rect`,
  `roundRect`; `fill` and `stroke` honour `nonzero`/`evenodd` fill rules.
- Paint: solid CSS colours (all colour syntaxes the CSS parser reads, including
  `rgb()`, `hsl()`, `oklch()`, named colours and `transparent`) and
  `createLinearGradient` / `createRadialGradient` with colour stops
  (premultiplied interpolation, pad beyond the ends).
- Line settings: `lineWidth`, `lineCap` (`butt`, `round`, `square`),
  `lineJoin` (`miter`, `round`, `bevel`), `miterLimit`.
- Line dashes: `setLineDash` and `getLineDash` (an odd list repeats to make
  pairs and a negative or non-finite entry throws, as in a browser),
  `lineDashOffset`, on both `stroke()` and `strokeRect()`. Each dash takes the
  current `lineCap`, the pattern keeps running round a closed subpath, and
  `save`/`restore` keep the list and the offset.
- `globalAlpha` (0–1, applied to every draw).
- Transforms and state: `save`, `restore`, `translate`, `rotate`, `scale`,
  `transform`, `setTransform`, `resetTransform`, `getTransform`, `reset`.
- Clipping: `clip()` from the current path with `nonzero`/`evenodd`, honoured
  by every later draw and restored by `save`/`restore`.
- Text: `fillText`, `strokeText`, `measureText` with `font` (CSS pixel, pt, pc
  and em sizes; bold weight via the bundled Inter SemiBold or a synthetic
  emboldening pass), `textAlign` (`left`/`right`/`center`/`start`/`end`) and
  `textBaseline` (`alphabetic`, `top`, `hanging`, `middle`, `bottom`,
  `ideographic`); glyphs are vector outlines under the current transform, so
  rotated, scaled and gradient text works.
- Images: `drawImage` with 2, 4 or 8 coordinates from an `<img>`/`Image`
  (`data:` URIs decode directly; `http(s)` images are fetched with the page's
  CORS and network-budget rules) or from another `<canvas>`; it honours the
  current transform, scaling, cropping and `globalAlpha`.
- Export and animation: `toDataURL('image/png')` and `toBlob` return the
  current PNG; `requestAnimationFrame` and `setTimeout` redraws are captured —
  the page shows the last frame the script drew within the script pass's time
  and frame budgets.
- Canvas drawing that would fall outside the bitmap is discarded; an untouched
  `<canvas>` keeps the placeholder box above.

Not supported on `<canvas>` (calls are safe no-ops and never throw into page
scripts):

- WebGL (`getContext('webgl')` returns `null`), `OffscreenCanvas`,
  `ImageBitmap`/`createImageBitmap`, `transferControlToOffscreen`, and
  `canvas.captureStream()`.
- Patterns (`createPattern` paints nothing), conic gradients
  (`createConicGradient` paints nothing), and `Path2D` objects (the constructor
  exists with no-op path methods; `fill(path)`/`stroke(path)` draw the
  context's current path and `clip(path)` does nothing).
- Pixel access: `getImageData` returns a transparent `ImageData` of the
  requested (bounded) size, `createImageData` returns an empty one, and
  `putImageData` is a no-op.
- Shadows (`shadowColor`/`shadowBlur`/`shadowOffsetX`/`shadowOffsetY`),
  `filter`, `globalCompositeOperation` other than source-over (the property is
  accepted but drawing is always source-over), `isPointInPath`/`isPointInStroke`
  (return `false`), and `freeze`/`reset` of offscreen surfaces.
- Canvas text uses the reader's own faces (bundled Inter with the embedded
  serif as fallback) rather than downloading `@font-face` faces, ignores
  italic/oblique and `maxWidth` on `fillText`/`strokeText`, and does not do
  bidi or complex shaping.
- Bitmaps are bounded: at most 48 canvases per script pass, 2048 pixels per
  side and 1.5 million pixels per canvas (larger requests are clamped); PNG
  export over the 8 MiB image limit is dropped and the canvas keeps its
  placeholder box.

## Accepted but not rendered

These are the remaining visible gaps. They are listed here so they cannot be
mistaken for working CSS.

| Construct | Current behaviour |
| --- | --- |
| `font-family` and `@font-face` | A family of the page's `@font-face` rules is downloaded when the file is TrueType, OpenType, WOFF or WOFF2 (Brotli and the WOFF2 outline transforms unpacked by `webfont_brotli.go`/`webfont_woff2.go`; Google Fonts is asked for TrueType), only its regular and bold weights and only a subset holding Latin letters or private-use icons; italic is the face slanted, and past the per-run caps (8 files a page, 24 MB a run on a handheld) the reader's three faces set the text. Material Icons ligature names still become the nearest glyph the reader has. Font descriptors other than family, weight, style and `unicode-range` are ignored. |
| `display: inline-block` on inline elements (`a`, `span`, `button`) and other block/inline conversion | They are inline boxes kept whole on their line, with their padding, border, radius and background, and their own `width`/`min-width`/`max-width` and `height` are the box's size (see above). A label wider than the declared width stays on the box's one line and overflows or is trimmed by the box's `overflow`, so it never widens the box or moves the text after it; it does not wrap onto a second line inside the box, and a label wider than the whole line still breaks like text. A label spanning more than 16 runs keeps its box's declared width but the box is no longer kept whole on the line, and one spanning more than 64 runs leaves the box sized by its content. Nested boxes with different backgrounds that end together paint the outer box's right padding in the inner one's colour. A block-level element containing block children inside an inline row is one item; text between inline-block siblings joins the box before it. |
| Width/min-width/max-width on a flex/grid container | Accepted; item widths use the page measure because the container itself has no separate box in this engine. |
| Percentage heights (`height: 50%`, `min-height`, `max-height`) | Resolved when the containing block has a definite height, including `calc()`, `min()`, `max()` and `clamp()` with percentages. An auto-height ancestor leaves them content-sized. |
| `position: sticky` | Kept in normal flow and pinned as a copy of the element's whole subtree (a header's logo, menu and buttons, its floats and positioned children) once it scrolls past its inset, until its containing block (a table for a header cell) scrolls away; `bottom` alone sticks to the bottom edge. A bar taller than the view, or taller than two fifths of it across most of the width, scrolls; links in the pinned copy are reached at the bar's place in the page, and nested scroll containers are not modelled. |
| A negative z-index layer inside a stacking context | A context the reader draws as one layer paints the negative child with it, over that layer's surface and under its content. A context that stays in the flow (a positioned box with a z-index that owns no layer) paints the child after its own background and before the in-flow surfaces that follow it — or before the next surface when it has no background — so a `z-index: -1` decoration no longer covers a later sibling's background. The context's own border joins that surface pass, so it paints after the background and before the negative child; an outline is not moved, so it still paints in the later rect pass. A child collected into an opacity group stays with that group's layers. A flow context inside a positioned layer does the same in that layer's own paint lists: the layer's background, then the context's background and border, then the negative child, then the next in-flow background inside the layer. A positive layer inside a negative one joins that pass too, and layers there still order among themselves by their z-index. Under a positioned box that starts no stacking context a negative layer paints before the box's own surface, as CSS stacks it. A negative child of a fixed bar paints after the bar's background and border and under its words in the pinned bar, and it stays at the bar's place while the page scrolls. A negative child of a sticky bar gets the whole order once the bar pins: after the copy's background and border, under its words, and it stays at the pinned bar's place while the page scrolls. Before it pins, a layer inside the bar paints the child at the bar's flow place. The sticky copy leaves negative layers out of its flat paint lists and paints them from its own surface pass; the link pass finds a child's parent layer from its stacking key (or, for a sticky bar, the copy the child was collected into), so a fixed bar, a sticky bar before and after pinning, or a layer inside it needs no hint set by an earlier pass. A positive child of a negative layer paints after that layer's content. A positive descendant through a flow context inside a fixed or sticky bar's negative layer keeps that layer's chain and paints in its after-content pass too; the fixed bar and the sticky copy both paint their words over it, and a sticky copy does not copy it flat. While a sticky bar is pinned, its page backgrounds are not painted at its flow place: the copy paints the bar's whole surface. |
| `position: fixed` too big to pin, and boxes covering the screen | A fixed box taller than the view, or most of it across most of the width (a drawer, a consent panel), scrolls with the page (one on the bottom edge after its last line). A fixed box, or an absolute one with no positioned ancestor (a positioned `<html>`/`<body>` counts as none), that covers the whole screen (`inset: 0`, or most of the viewport both ways: a modal backdrop, a cookie wall) keeps its child blocks in the flow, since the reader cannot press its close button; only its own text is a layer. A positioned box inside another (a close button at a dialog's corner, a badge on a positioned card, a dropdown under a fixed header), up to four deep, is a layer of its own placed against the boxes of the layer it sits in and painted over it; a fixed box inside a layer moves with that layer. |
| Effects of `isolation`, `backdrop-filter`, `will-change`, `mix-blend-mode`, `perspective`, masks | They make stacking contexts (z-index nests inside them) and, for a transform or individual `translate`/`rotate`/`scale`, perspective or `content-visibility`, the containing block of the positioned boxes inside them. `mix-blend-mode` is drawn for all sixteen standard keywords on backgrounds, boxes, images and positioned layers through the CSS compositing and blending formula. `filter` is now drawn on an element's group surface for `blur`, `brightness`, `contrast`, `grayscale`, `sepia`, `saturate`, `hue-rotate`, `invert`, `opacity` and `drop-shadow` (the shadow is the element's own alpha silhouette in its colour — the element's text colour when the shadow names none — moved by the offsets and blurred by σ = radius/2, composited under the element; the surface grows past the box by the shadow's reach so it is not cut at the edge, while a `clip-path` on the same element keeps the box-sized surface because its shape is measured on the box; a declared height is required, as for `opacity` groups); `filter` also accepts `url(#id)` naming an inline SVG `<filter>` (the primitives listed in the SVG section above) and applies it to the element's group surface. `clip-path` is now drawn on an element's group surface for `inset()`, `circle()`, `ellipse()`, `polygon()` and `path()` (an SVG path string with an optional `nonzero`/`evenodd` fill rule, flattened into contours and filled by winding; a declared height is required, as for `opacity` groups); `clip-path: url(#id)` now resolves a local inline SVG `<clipPath>` (shapes, paths, groups and `<use>`, with `objectBoundingBox` and `userSpaceOnUse` units; external SVG references are not loaded). `mask-image` / `-webkit-mask-image` (and the `mask` shorthand with `mask-size`, `mask-position`, `mask-repeat`, `mask-mode` and `mask-composite`) is now drawn on the element's group surface: up to four linear, radial or conic gradient or `url()` layers are sampled into the border box and combined into one mask by alpha (default) or luminance, then fade the surface. `backdrop-filter` is now drawn for `blur`, `brightness`, `contrast`, `grayscale`, `sepia`, `saturate`, `hue-rotate`, `invert` and `opacity`: it filters the pixels behind the element's box before the element paints (a declared height is required, as for `opacity` groups). `contain: paint` (and `strict`/`content`, which include it) and `content-visibility: auto/hidden` now clip their descendants to the element's padding box, as `overflow: hidden` does. A relatively positioned element is painted over a layer only where it overlaps one; its floats and its play cards are painted with it, inside its own stacking context. |
| `mask-origin`/`mask-clip` other than border-box, `mask-border` | Up to four mask layers are drawn and combined by `mask-composite`; the mask is always clipped to the border box. |
| `text-shadow` blur; `box-shadow` bands | Every visible box-shadow layer is painted, outer and inset, up to four of each, the first on top. An inset shadow is drawn as edge bands, so its corners follow the box radius rather than the hole's, and a layer offset or spread wider than the box fills it. A text shadow's blur only lowers its alpha. |
| `transform` outside the 2D plane, `transform-box`, `transition`, `animation`, `filter`, `clip-path` | A 2D `translate`, `rotate`, `scale`, `skew` or `matrix` list, and the individual `translate`/`rotate`/`scale` properties, are drawn: translation moves the box and keeps its place in the flow, the other functions composite the layer's pixels about `transform-origin` without moving layout (a transformed box is a stacking context). 3D transforms and `perspective` are drawn through the 4x4 compositor described above (`rotateX/Y/Z/3d`, `translateZ/3d`, `scaleZ/3d`, `matrix3d`, `perspective-origin`, `backface-visibility`, `transform-style`, `transform-box`); `transition` and `animation` are accepted but not drawn as motion, an animation that holds its end state is drawn in that state; `filter` and `clip-path` are drawn on group surfaces as above. |
| SVG foreignObject limits | HTML inside `<foreignObject>` is laid out at the object's size and painted offscreen, then clipped to its box; text, blocks, inline CSS, data-URI pictures, backgrounds and borders draw, and the object's transform, clip path, mask and filter apply. Remote pictures and web fonts inside the HTML are not fetched (a picture stays a placeholder), linked stylesheets are not loaded, scrolling/overflow is clipped rather than scrollable, nested HTML `<svg>`/`<canvas>`/video content is not drawn, and a missing `width` or `height` skips the object. Very large objects are rasterised at up to 1024 px and scaled. |
| SVG foreignObject mask and filter limits | HTML inside `<foreignObject>` is masked and filtered as one composite through the shared SVG mask/filter engine: a user-space luminance or alpha mask (black hides, partial alpha fades) and the SVG renderer's supported filters apply whether set on the object or on a surrounding `<g>`, in inline SVG, SVG files loaded as `<img>`, CSS background SVGs and external sprite symbols (new pixel tests cover colour-matrix colour change, feFlood/feComposite and feGaussianBlur); the filter runs before the mask. Not supported inside this object: masks with `maskContentUnits="objectBoundingBox"` or a mask region, filters with `primitiveUnits="objectBoundingBox"`, filter regions or unsupported primitives, and mask/filter definitions in another document leave the HTML unmasked or unfiltered; SVG mask/filter attributes on HTML children inside the object do not reach the outer SVG `<defs>`, and the effect applies to the whole object, not to each HTML child. |
| SVG objectBoundingBox clip path limits | `clipPathUnits="objectBoundingBox"` scales a clip path to the element's bounding box for shapes, images, groups and `<use>` of a shape. Text and nested `<svg>`/`<symbol>` `<use>` targets have no modelled bounding box, so the clip is skipped; a path's box includes curve control points, and percentage lengths inside the clip path still resolve against the element's viewport, not the bounding box. CSS `clip-path: url(#id)` resolves the same local inline SVG `<clipPath>` definitions; an external or missing reference draws no clip. |
| SVG marker limits | `marker-start`/`marker-mid`/`marker-end` draw on paths, lines, polylines and polygons with `markerUnits` (`strokeWidth` or `userSpaceOnUse`), `orient` (`auto`, `auto-start-reverse` or an angle), `refX`/`refY`, `viewBox` and `preserveAspectRatio`. Marker overflow is not clipped to the marker viewport, `context-fill`/`context-stroke` are not resolved, an external marker file (`url(file.svg#id)`) is not fetched, and markers on `rect`/`circle`/`ellipse` are not drawn. |
| SVG remote image limits | Remote `<image>` pictures are fetched for inline SVGs, SVG files and external sprite sheets (each inline/sprite set and each SVG file is capped at 32 pictures and 16 MiB); a failed fetch or unsupported scheme draws nothing, a data-URI SVG picture resolves no relative refs, and nested SVG pictures are rasterised at most two levels deep. |
| SVG filter limits | Filter regions (`x`/`y`/`width`/`height`, `filterUnits`) are not applied: primitives work on the full picture canvas (a flood fills that canvas) and CSS `filter: url(#id)` grows the group surface by the filter's offset/blur reach. `primitiveUnits="objectBoundingBox"` is skipped (the element draws unfiltered), a filter on the root `<svg>` is not applied, unsupported primitives (`feImage`, `feMorphology`, `feTurbulence`, `feComponentTransfer`, `feConvolveMatrix`, `feDisplacementMap`, `feTile`, `feDiffuseLighting`, `feSpecularLighting` and their light sources) pass their input through unchanged, `color-interpolation-filters` always uses sRGB channel math, and CSS `filter: url(#id)` resolves only local inline `<filter>` ids (not external sprite sheets or `backdrop-filter: url()`). |
| SVG mask limits | `<mask>` content is rendered in the element's user space; `maskContentUnits="objectBoundingBox"` is skipped (the element draws unmasked), `mask` on the root `<svg>` and the mask region (`x`/`y`/`width`/`height`) are not applied, and a `mask` reference resolves only inside the document that uses it, not across external sprite sheets. |
| External SVG sprite limits | An external `<use href="sprite.svg#id">` is fetched (up to 16 sheets and 4 MiB per page) and only its `#id` target is drawn; an external `<use>` with no `#id`, a sprite that itself references a third sheet, and a failed fetch are skipped. |
| non-rectangular `grid-template-areas` matrices | Accepted; named areas use the bounding box of their cells. |
| Table row groups (`thead`/`tbody`/`tfoot`) as separate layout boxes; borders/backgrounds on `colgroup`/`col` | Rows share one table grid; column width and span are applied, but column-level borders/backgrounds are not painted. |
| `column-fill: auto` | Read but not modelled: columns are always balanced, so an `auto` container still balances its content rather than filling each column to the band's height in turn. |
| `list-style-image`, `list-style-position` | Markers are text only (an image marker draws the list's text marker). `list-style-position: outside` hangs the marker left of the text when the page sets the list's own start padding (Wikipedia's `ul { margin-left: 1.6em; padding: 0 }`); a list on the browser's default padding keeps the marker before the text inside its 40px gutter. A list styled `display: inline` stays in its line (Wikipedia's `.hlist.inline`). |
| `background-clip: text` | A horizontal ramp sweeps the glyphs across the element's content box (`webpage_textclip.go`); a ramp down, off the axes, radial or conic uses the average colour, and a background *image* keeps the text colour. No mask of the letter shapes is made, so a ramp past 512 glyphs on one run also keeps the average. |
| `line-clamp` on a wrapper whose text sits in child blocks | Only the element's own lines are clamped; a clamp on a wrapper of paragraphs does not count their lines. |
| `vertical-align: baseline` and lengths in table cells | Read as top. |
| Presentation attributes not listed above (`frame`/`rules`, a table's `align="left"/"right"`) | Ignored; CSS for the same properties works. |
| `::first-line`, `::selection`, `::placeholder`, `::backdrop`, scrollbar/form-control pseudo-elements | Not generated; their rules do not style the element. `::first-letter` is: the first letter (with the punctuation before it) of a block's text takes its colour, size, weight and face, but a floated drop cap stays in its line. |
| `content: url(...)` and image content | Skipped; generated content is text only. |
| `counter-reset`/`counter-increment` inside `::before`/`::after` | Parsed on the pseudo-element; counter operations are applied on elements, not generated boxes. |
| `@charset`, `@namespace` | Not applied. |
| `@keyframes`, `@page` (and `@font-face` beyond the row above) | Nothing moves: an animation that keeps its end state (`animation-fill-mode: forwards` or `both`, not infinite) is drawn in that state — its `to`/`100%` frame's opacity, visibility, transform, position and colours — so content that fades in shows and a loading screen that fades out goes; any other animation leaves the element as styled. `@page` is not modelled. `font-variant: small-caps` sets lower-case words as capitals a size smaller. `@media`, `@supports` and `@container` are evaluated, and `@layer` orders the cascade. |
| Floats inside a line, nested floated boxes, `shape-outside` | A floated inline element (`<span style="float:right">`) stays in its line, and a floated `<img>` floats on its own. Inside a floated box, inside a table cell, or past 600 floated boxes on a page, a floated element floats only its own text; a floated box is as wide as the floats inside it side by side (a floated menu of floated items). A block that holds its floats and starts beside a float has its lines wrapped one by one, not its whole box narrowed. `shape-outside` is ignored: floats are rectangles. |

## Draw-path fixture coverage

`player/webpage_headless_features_test.go` drives every row below through
`parseWebPage` → `fetchWebImages` → `setBrowserDocument` →
`browserPageLayout` → `drawWebDocument` on a software renderer. Each fixture
asserts on the rasterized pixels and the laid-out geometry, so a supported
feature that regresses paint or box flow fails the suite.

| Feature area | Fixture | Known limits exercised |
| --- | --- | --- |
| Inline `strong`/`em`/`code`/links, wrapping, `white-space` | `InlineFormattingAndWhitespace` and `WhiteSpaceModes` | Tabs in preserved text expand to `tab-size` spaces (default 8). |
| List markers, nesting, counters | `NestedLists` | Markers are text; no `list-style-image` or marker boxes. |
| Floats and `clear` | `FloatsAndClear` | Float shrink-to-fit uses the widest picture, line or table row; text beside a float wraps line by line. |
| Four-side borders, styles, radius | `BordersAndRadius` | Radius is clamped to the used box; no elliptical radii. |
| Opacity | `OpacityPaintsThrough` and `OpacityIsolatedGroup` | Opacity now composites the element's background, border, text and subtree as one isolated group (offscreen layer faded once); `OpacityPaintsThrough` still covers the per-element fade path for auto-height boxes. |
| Transforms | `TransformsStayInFlow` | `translate()` moves an in-flow box without taking it out of the flow; `rotate()` is not drawn, so content stays readable. |
| Text alignment, decoration, line height, letter spacing | `TextMetricsAndDecoration` and `JustifiedText` | Justification stretches automatic word gaps; a line with no gaps stays left-aligned. |
| Table borders, collapsed separators, padding, spans | `TableSpanPaddingAndBorders` | Column-level borders/backgrounds are not painted. |
| Image dimensions, natural size, `object-fit`/`max-width` | `ImageSizingAndFit` | Natural size is capped to the page width and four-thirds screen height. |
| Background colour/image layers, repeat, position | `BackgroundLayersRepeatAndPosition` | Four layers and 512 tiles per block are the cap. |
| Relative/absolute/fixed offsets | `PositionedOffsets` | `fixed` is pinned to the view (the fixture paints at scroll 0). A positioned subtree is one layer (`StickyHeaderAndOverlay`). |
| Media queries and meta viewport | `MediaQueriesAndViewportMeta` | Width-based `@media` is evaluated against the reader viewport; print queries do not apply, and device features (colour scheme, hover, pointer, motion) answer as a light-mode desktop browser with reduced motion. |
| Default and disabled form controls | `FormControlStates` | Native OS widgets are replaced by reader-drawn controls. |
| Canvas 2D: shapes, paths, gradients, alpha, text, `drawImage`, transforms, clip, animation | `TestBrowserHeadlessCanvas*` in `webpage_canvas_test.go` (runs `webJSRunPage` first, then the same parse → fetch → layout → raster path) | No WebGL, patterns, pixel readback, shadows/filters or compositing modes other than source-over; canvas text uses the reader's faces. |
| SVG text, data-URI and remote images, clip paths, masks, filters, patterns, dashes, markers, foreignObject HTML, external sprite `<use>` | `TestWebSVG*`, `TestBrowserHeadlessInlineSVGText` in `webpage_svg_test.go`, `TestWebSVGMask*`/`TestBrowserHeadlessSVGMaskInline` in `webpage_svg_mask_test.go`, `TestWebSVGFilter*`/`TestBrowserHeadlessInlineSVGFilter`/`TestBrowserHeadlessCSSFilterURL*` in `webpage_svg_filter_test.go`, `TestBrowserHeadlessSVG*Remote*` in `webpage_svg_remote_test.go`, `TestWebSVGMarker*`/`TestBrowserHeadless*Marker` in `webpage_svg_marker_test.go`, `TestWebSVGClipPathObjectBoundingBox*`/`TestBrowserHeadless*ClipPathObjectBoundingBox` in `webpage_svg_clipbbox_test.go`, `TestBrowserHeadless*ForeignObject` in `webpage_svg_foreign_test.go` and `TestBrowserHeadlessExternalSVG*` in `webpage_svg_external_test.go` | foreignObject HTML has the limits in its row; masks need user-space content and do not cover root `<svg>` or `objectBoundingBox` mask content; filters skip `primitiveUnits="objectBoundingBox"`, filter regions and unsupported primitives (see the SVG filter limits row); objectBoundingBox clip paths have the limits in their row; remote images have the caps in the SVG remote image limits row; markers have the limits in the SVG marker limits row; external sprites need an `#id` target and do not chain to a third sheet; SVG text uses the reader's faces. |
| CSS masks: gradient and image masks, `mask` shorthand, `mask-size`/`mask-position`/`mask-repeat`, `mask-mode` | `TestBrowserHeadlessMask*` in `webpage_mask_test.go` | First mask layer only; no `mask-composite`, `mask-origin`/`mask-clip` beyond border-box or `mask-border`; inline boxes without their own box are not masked. |

The full list of accepted-but-not-rendered CSS remains the table above; the
fixture column names the fallback each gap degrades to rather than an
unasserted promise.

## Adding support

A new property must do all three:

1. Parse into `webStyle` (and reset it if it is not inherited).
2. Change layout or paint, not just the style struct.
3. Add a render-output test (generated text, run geometry, layout rectangle or
   paint colour), not only a parse assertion.

The tests in `player/webpage_css_cascade_test.go` and
`player/webpage_flow_layout_test.go` are the examples to follow.
