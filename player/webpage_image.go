package main

// webpage_image.go — real images in the reader.
//
// The styled web reader used to render every <img> as its alt text: the page
// text read fine, but a recipe without photographs, a docs page without
// diagrams and a store page without box art were all just words. This module
// turns <img> into content:
//
//   * the parser records every loadable image as a block (with the resolved
//     URL or the data: URI) and keeps alt text only when nothing can be drawn;
//   * the page-load pass fetches the images once, concurrently and under
//     strict per-page and per-byte limits, and records the natural sizes the
//     layout needs. The parsed page is already on screen, so each image is
//     committed to the document as it arrives instead of holding the first
//     paint behind the slowest hero banner;
//   * the layout reserves row slots for every image, like the rule and rects
//     it already reserved space for;
//   * draw paints each image through the shared texture cache, falling back
//     to a calm placeholder card when an image could not be fetched.
//
// Everything here is bounded: a page of twenty 4K hero banners must not be
// able to starve a 1 GB handheld.

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/img"
	"github.com/veandco/go-sdl2/sdl"
)

// Collect/fetch limits. The 1 GB handheld shares its RAM with the system and
// decoded textures, so the encoded image budget scales with free memory. The
// count still bounds requests from pages with thousands of tiny images.
const (
	webMaxImagesPerPage      = 600
	webMaxImageBytes         = 8 << 20  // 8 MiB per image
	webMinImagesBytes        = 16 << 20 // floor when little free memory is reported
	webMaxImagesBytes        = 64 << 20 // ceiling for encoded images on one page
	webMaxVideoThumbsPerPage = 64
	webImageFetchTimeout     = 10 * time.Second
	webImageFetchWorkers     = 8 // concurrent image downloads per page
	// webImagePassTimeout bounds the whole image pass, not one image. The page
	// is already readable when this pass starts, so slow hero banners must not
	// keep the loading card up; anything still in flight when it expires is
	// drawn as a placeholder and the next visit can try again.
	webImagePassTimeout = 45 * time.Second
	webMinImagePx       = 16 // smallest drawable image
	// webImageFirstScreenPx is how much of the page's content the initial
	// pass treats as "on screen": pictures past it wait until the reader
	// scrolls them into view. It is the layout's CSS pixels, estimated from
	// the parsed blocks because the image pass runs before the first layout.
	webImageFirstScreenPx = 1600.0
	// webImageEagerMax bounds the pictures the first pass starts before a
	// paint can ask for the ones actually in view.
	webImageEagerMax    = 12
	webLazyImageWorkers = 4 // paint-time downloads at once per page
)

func webImagePageBudgetFor(availableMB uint64) int64 {
	mb := availableMB / 6
	if mb < webMinImagesBytes>>20 {
		return webMinImagesBytes
	}
	if mb > webMaxImagesBytes>>20 {
		return webMaxImagesBytes
	}
	return int64(mb) << 20
}

func webImagePageBudgetBytes() int64 {
	return webImagePageBudgetFor(freeMemoryMB())
}

// webImageFetchPlan splits the page's <img> sources into the ones the initial
// pass fetches and the ones it leaves to the painter. The first screen is
// estimated from the parsed blocks: the image pass runs before the page has a
// layout, so it cannot measure real image boxes. Explicit loading="lazy"
// always waits for paint; loading="eager", fetchpriority="high" and a
// <link rel="preload" as="image"> hint fetch even below the fold.
func webImageFetchPlan(doc *webDocument) (eager, lazy map[string]bool) {
	eager = make(map[string]bool, webImageEagerMax)
	lazy = make(map[string]bool, 16)
	if doc == nil {
		return eager, lazy
	}
	height := 0.0
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.Image {
			if b.ImageSrc == "" {
				continue
			}
			// Inline <svg> rasters cost no fetch: they are painted from the
			// page's own bytes, like the fetch pass that skips them. Letting
			// them spend the first-screen budget pushed a hero banner past a
			// nav full of icons and made it wait for a scroll it never gets.
			if strings.HasPrefix(b.ImageSrc, webSVGInlinePrefix) {
				continue
			}
			if height < webImageFirstScreenPx && len(eager) < webImageEagerMax {
				eager[b.ImageSrc] = true
			}
			h := b.ImageH
			if h <= 0 {
				// No height attribute: a card or hero picture is the usual
				// shape, and overestimating one keeps the pass conservative.
				h = 320
			}
			height += h + 12
			continue
		}
		if b.Video {
			height += 280
			continue
		}
		if b.Rule {
			height += 24
			continue
		}
		chars, font := 0, 0.0
		for _, r := range b.Runs {
			chars += len(r.Text)
			if r.Style.FontPx > font {
				font = r.Style.FontPx
			}
		}
		if chars == 0 {
			height += 10
			continue
		}
		if font <= 0 {
			font = 16
		}
		line := font * 1.35
		if line < 18 {
			line = 18
		}
		lines := float64((chars + 39) / 40)
		height += b.MarginTop + b.MarginBot + lines*line
	}
	// The author's own priority wins over the position estimate.
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.Image && b.ImageSrc != "" && b.ImageEager {
			eager[b.ImageSrc] = true
		}
	}
	for src := range doc.PreloadImages {
		if src != "" {
			eager[src] = true
		}
	}
	// loading="lazy" is a promise to the author, even beside a high
	// fetch priority.
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.Image && b.ImageSrc != "" && b.ImageLazy {
			lazy[b.ImageSrc] = true
			delete(eager, b.ImageSrc)
		}
	}
	return eager, lazy
}

// webImageMeta is one image's decoded-at-fetch natural size. No HasSize means
// "we could not read the pixel size", and the layout falls back to ratios.
type webImageMeta struct {
	HasSize bool
	W       int
	H       int
}

// webImagePos is one image in a laid-out page: its key (resolved URL or data
// URI) and the rect reserved for it, in layout-local coordinates like Rects.
type webImagePos struct {
	Key            string
	Rect           sdl.Rect
	ObjectFit      int
	ObjectPosition string
	// CropX0..CropY1 select a normalized sub-rectangle of the texture (0..1)
	// for a background tile clipped from a larger layer, such as a CSS sprite.
	// Zero width/height means the whole texture.
	CropX0, CropY0, CropX1, CropY1 float64
	Invisible                      bool
	Clip           sdl.Rect
	HasClip        bool
	Opacity        float64
	// Radius rounds the picture itself, in device pixels and already clamped
	// to half the shorter side: border-radius on an <img> (a circular avatar,
	// a rounded thumbnail) or on a background layer that covers its whole
	// box. Zero draws the square texture.
	Radius int32
	// Boxes are the container boxes around the picture (its block's), so a
	// card's surface and a containing block reach around it
	// (webpage_layers.go). Shared with the block; read only.
	Boxes []int
	// Lifted marks a picture a lifted layer draws instead of the flow
	// (webLiftPositioned).
	Lifted bool
	// Href is the anchor this picture belongs to, so a link made only of an
	// image is a cursor stop and a tap target (collectWebImageLinks). Alt is
	// the picture's text alternative, which names that stop.
	Href string
	Alt  string
	// PointerEventsNone marks a picture taps pass through (pointer-events:
	// none on it or on an ancestor).
	PointerEventsNone bool
	// Icon paints a mask-image icon box instead of a picture (webpage_icons.go).
	Icon *webIconPaint
}

// webSrcsetTargetWidth is the design-pixel width a responsive image should
// cover on the handheld. The reader lays pages out around this width, so a
// "1280w" candidate is a better fit than the tiny fallback many pages put in
// src for old browsers.
const (
	webSrcsetTargetWidth   = 960.0
	webSrcsetTargetDensity = 2.0
)

// webSrcsetCandidate is one entry from an img srcset attribute. Exactly one of
// W (a "640w" width descriptor) and D (a "2x" density descriptor) is usually
// set; an entry without a descriptor is treated as 1x.
type webSrcsetCandidate struct {
	URL string
	W   float64
	D   float64
}

// webSplitSrcset splits entries the way HTML's "parse a srcset attribute"
// does. A URL runs to the next space, so a comma inside a URL is part of the
// URL and not a separator: CNN writes image addresses like
// "...?c=16x9&q=h_720,w_1280,c_fill/f_webp 1x, ... 2x", and a data URI's base64
// payload has commas of its own. A comma only ends a candidate after the URL
// and its optional descriptor (or directly after a URL that ends in a comma).
func webSplitSrcset(srcset string) []string {
	var entries []string
	i, n := 0, len(srcset)
	for i < n {
		for i < n && (webAttrSpaceByte(srcset[i]) || srcset[i] == ',') {
			i++
		}
		if i >= n {
			break
		}
		start := i
		for i < n && !webAttrSpaceByte(srcset[i]) {
			i++
		}
		if strings.HasSuffix(srcset[start:i], ",") {
			if url := strings.TrimRight(srcset[start:i], ","); url != "" {
				entries = append(entries, url)
			}
			continue
		}
		depth := 0
		for i < n {
			c := srcset[i]
			if c == '(' {
				depth++
			} else if c == ')' && depth > 0 {
				depth--
			} else if c == ',' && depth == 0 {
				break
			}
			i++
		}
		if entry := strings.TrimSpace(srcset[start:i]); entry != "" {
			entries = append(entries, entry)
		}
		if i < n && srcset[i] == ',' {
			i++
		}
	}
	return entries
}

// webSrcsetPick chooses the srcset entry closest to the reader's width. Width
// descriptors win over density descriptors when both appear (mixed srcsets are
// invalid HTML). If every candidate is narrower than the target, the widest is
// still better than the fallback; if every one is wider, the smallest wastes
// the least bandwidth.
func webSrcsetCandidates(srcset string) []webSrcsetCandidate {
	var candidates []webSrcsetCandidate
	for _, entry := range webSplitSrcset(srcset) {
		fields := strings.Fields(entry)
		if len(fields) == 0 {
			continue
		}
		c := webSrcsetCandidate{URL: fields[0], D: 1}
		if len(fields) > 1 {
			desc := strings.ToLower(fields[1])
			switch {
			case strings.HasSuffix(desc, "w"):
				if n, err := strconv.ParseFloat(strings.TrimSuffix(desc, "w"), 64); err == nil && n > 0 {
					c.W, c.D = n, 0
				}
			case strings.HasSuffix(desc, "x"):
				if n, err := strconv.ParseFloat(strings.TrimSuffix(desc, "x"), 64); err == nil && n > 0 {
					c.D = n
				}
			}
		}
		candidates = append(candidates, c)
	}
	return candidates
}

func webSrcsetPick(srcset string, targetW float64) string {
	candidates := webSrcsetCandidates(srcset)
	if len(candidates) == 0 {
		return ""
	}

	best := candidates[0]
	for _, c := range candidates[1:] {
		if c.W > 0 {
			if best.W <= 0 || (best.W < targetW && c.W > best.W) || (c.W >= targetW && c.W < best.W) {
				best = c
			}
			continue
		}
		if best.W <= 0 && c.W <= 0 {
			if best.D < webSrcsetTargetDensity && c.D > best.D {
				best = c
			} else if best.D >= webSrcsetTargetDensity && c.D >= webSrcsetTargetDensity && c.D < best.D {
				best = c
			}
		}
	}
	return best.URL
}

// webSrcsetHasWidth reports whether a srcset uses width descriptors. Only
// those need a `sizes` target; a density srcset is chosen independently of the
// rendered width.
func webSrcsetHasWidth(srcset string) bool {
	for _, c := range webSrcsetCandidates(srcset) {
		if c.W > 0 {
			return true
		}
	}
	return false
}

// webSizesLengthIn is webSizesLength with the dimensions of the nearest query
// container. With no container, callers pass the viewport, which is the CSS
// fallback for container-relative units.
func webSizesLengthIn(value string, vw, vh, cw, ch float64) (float64, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || value == "auto" {
		return 0, false
	}
	// sizes accepts the full CSS math family. Evaluating it through the calc
	// parser also covers min/max/clamp nested inside calc and nested functions
	// inside their arguments, with viewport and container units available.
	for _, name := range []string{"calc(", "min(", "max(", "clamp("} {
		if strings.HasPrefix(value, name) && strings.HasSuffix(value, ")") {
			if px, ok := webEvalCalcContainer(value, 16, vw, vh, cw, ch); ok && px >= 0 {
				return px, true
			}
			return 0, false
		}
	}
	unit := func(suffix string) (float64, bool) {
		if !strings.HasSuffix(value, suffix) {
			return 0, false
		}
		n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(value, suffix)), 64)
		return n, err == nil && n >= 0
	}
	switch {
	case strings.HasSuffix(value, "vw"):
		if n, ok := unit("vw"); ok {
			return vw * n / 100, true
		}
	case strings.HasSuffix(value, "vh"):
		if n, ok := unit("vh"); ok {
			return vh * n / 100, true
		}
	case strings.HasSuffix(value, "vmin"):
		if n, ok := unit("vmin"); ok {
			return min(vw, vh) * n / 100, true
		}
	case strings.HasSuffix(value, "vmax"):
		if n, ok := unit("vmax"); ok {
			return max(vw, vh) * n / 100, true
		}
	case strings.HasSuffix(value, "cqw"), strings.HasSuffix(value, "cqi"):
		suffix := "cqw"
		if strings.HasSuffix(value, "cqi") {
			suffix = "cqi"
		}
		if n, ok := unit(suffix); ok {
			return cw * n / 100, true
		}
	case strings.HasSuffix(value, "cqh"), strings.HasSuffix(value, "cqb"):
		suffix := "cqh"
		if strings.HasSuffix(value, "cqb") {
			suffix = "cqb"
		}
		if n, ok := unit(suffix); ok {
			return ch * n / 100, true
		}
	case strings.HasSuffix(value, "cqmin"):
		if n, ok := unit("cqmin"); ok {
			return min(cw, ch) * n / 100, true
		}
	case strings.HasSuffix(value, "cqmax"):
		if n, ok := unit("cqmax"); ok {
			return max(cw, ch) * n / 100, true
		}
	}
	if px := webLength(value, 16); px > 0 {
		return px, true
	}
	return 0, false
}

// webSizesEntry separates a sizes entry into its optional media condition and
// its length. A condition can contain parentheses and the length can be a math
// function, so the split is on the matching top-level close parenthesis.
func webSizesEntry(entry string) (condition, value string, ok bool) {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return "", "", false
	}
	if entry[0] != '(' {
		return "", entry, true
	}
	depth := 0
	for i := 0; i < len(entry); i++ {
		switch entry[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return entry[:i+1], strings.TrimSpace(entry[i+1:]), true
			}
		}
	}
	return "", "", false
}

// webSizesTargetIn evaluates sizes with viewport dimensions for media
// conditions and container dimensions for cq* lengths.
func webSizesTargetIn(sizes string, vw, vh, cw, ch float64) float64 {
	fallback := 0.0
	for _, part := range webSplitSelectorList(sizes) {
		condition, value, ok := webSizesEntry(part)
		if !ok {
			continue
		}
		px, valid := webSizesLengthIn(value, vw, vh, cw, ch)
		if !valid {
			continue
		}
		if condition == "" {
			fallback = px
			continue
		}
		if webMediaQueryApplies(condition, vw, vh) {
			return px
		}
	}
	return fallback
}

// webSrcsetPickSized applies sizes only to width-descriptor srcsets. A dense
// srcset keeps the fixed target, because its descriptors are already relative
// to the output density rather than to the rendered width.
func webSrcsetPickSized(srcset, sizes string) string {
	vw, vh := webMediaViewport()
	return webSrcsetPickSizedIn(srcset, sizes, vw, vh)
}

// webSrcsetPickSizedIn selects with explicit container dimensions. The sizes
// list still judges media conditions against the viewport, as CSS does.
func webSrcsetPickSizedIn(srcset, sizes string, cw, ch float64) string {
	target := webSrcsetTargetWidth
	if webSrcsetHasWidth(srcset) {
		vw, vh := webMediaViewport()
		if rendered := webSizesTargetIn(sizes, vw, vh, cw, ch); rendered > 0 {
			target = rendered
		}
	}
	return webSrcsetPick(srcset, target)
}

// webImageContainerSize resolves the nearest query container around the image
// being parsed. Widths follow the ancestor chain the way an auto-width block
// does; without a container, the small viewport is the CSS fallback.
func (p *webParser) webImageContainerSize() (w, h float64) {
	w, h = webMediaViewport()
	idx := -1
	for i := len(p.stack) - 1; i >= 0; i-- {
		if p.stack[i].style.ContainerType != 0 {
			idx = i
			break
		}
	}
	if idx < 0 {
		return w, h
	}
	for i := 0; i <= idx; i++ {
		st := p.stack[i].style
		if st.WidthPct > 0 {
			w = w * st.WidthPct / 100
		} else if st.Width > 0 {
			w = st.Width
		}
		if st.Height > 0 {
			h = st.Height
		}
	}
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	return w, h
}

func (p *webParser) webSrcsetPickForImage(srcset, sizes string) string {
	cw, ch := p.webImageContainerSize()
	return webSrcsetPickSizedIn(srcset, sizes, cw, ch)
}

// webImageTypeSupported reports whether the <source type> MIME is one this
// build can actually decode. Picture art direction must not pick an AVIF
// source only to render the placeholder. SVG is drawn by the reader itself
// (webpage_svg.go); WebP and AVIF decode in process (webpbuiltin.go).
func webImageTypeSupported(value string) bool {
	mime := strings.ToLower(strings.TrimSpace(strings.SplitN(value, ";", 2)[0]))
	switch mime {
	case "image/png", "image/apng", "image/jpeg", "image/jpg", "image/gif", "image/bmp", "image/svg+xml", "image/avif", "image/avif-sequence":
		return true
	case "image/webp":
		return webpDecodable()
	}
	return false
}

// considerPictureSource evaluates one <source> in document order. A matching
// source stays chosen and later sources are ignored; a source whose media or
// type does not match, or whose srcset cannot be resolved, lets the walk move
// on to the next one.
func (p *webParser) considerPictureSource(attrs string) {
	n := len(p.pictures)
	if n == 0 || p.pictures[n-1].selected {
		return
	}
	if media := htmlAttrValue(htmlTagAttribute(attrs, "media")); media != "" && !webMediaBlockApplies(media) {
		return
	}
	if typ := htmlAttrValue(htmlTagAttribute(attrs, "type")); typ != "" && !webImageTypeSupported(typ) {
		return
	}
	srcset := webImageAttrValue(attrs, "data-srcset", "srcset")
	if srcset == "" {
		return
	}
	picked := p.webSrcsetPickForImage(srcset, webImageAttrValue(attrs, "data-sizes", "sizes"))
	if picked == "" {
		return
	}
	if resolved := p.webImageURL(picked); resolved != "" {
		p.pictures[n-1].chosen = resolved
		p.pictures[n-1].selected = true
	}
}

// webImageSource picks the URL an <img> should use: the matching <picture>
// source first, then its own srcset, then src. A bad srcset candidate falls
// back to src rather than dropping the image entirely.
func (p *webParser) webImageSource(attrs string) string {
	if n := len(p.pictures); n > 0 && p.pictures[n-1].selected {
		return p.pictures[n-1].chosen
	}
	// Lazy-loading markup keeps the real rendition in data-* attributes and
	// leaves src/srcset pointing at a tiny placeholder (often a transparent
	// GIF). Prefer the data attributes so the reader paints the actual image
	// instead of an empty box, then fall back to the ordinary source.
	if srcset := webImageAttrValue(attrs, "data-srcset", "srcset"); srcset != "" {
		picked := p.webSrcsetPickForImage(srcset, webImageAttrValue(attrs, "data-sizes", "sizes"))
		if resolved := p.webImageURL(picked); picked != "" && resolved != "" {
			return resolved
		}
	}
	for _, name := range []string{"data-src", "data-original", "data-lazy-src", "src"} {
		if resolved := p.webImageURL(htmlAttrValue(htmlTagAttribute(attrs, name))); resolved != "" {
			return resolved
		}
	}
	return ""
}

// webImageAttrValue returns the first non-empty HTML attribute among names.
// Lazy loaders use several spellings for the same image URL; checking them in
// one place keeps <img>, <source> and their data-* forms in agreement.
func webImageAttrValue(attrs string, names ...string) string {
	for _, name := range names {
		if value := htmlAttrValue(htmlTagAttribute(attrs, name)); value != "" {
			return value
		}
	}
	return ""
}

// webImageURL resolves an img src into either a data:image/...;base64 URI, an
// SVG data URI in any encoding (CSS backgrounds percent-encode them), or an
// http(s) URL relative to the document. Anything else (ftp, javascript, or a
// relative URL on a base-less page) returns "", which keeps alt text rendering
// instead of a dead weight in the layout.
func (p *webParser) webImageURL(src string) string {
	src = strings.TrimSpace(src)
	if src == "" {
		return ""
	}
	if strings.HasPrefix(src, "data:image/") || webIsSVGDataURI(src) {
		if strings.Contains(src, ";base64,") || webIsSVGDataURI(src) {
			return src
		}
		return ""
	}
	base, err := url.Parse(p.doc.URL)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(src)
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(ref)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	return abs.String()
}

// webImageCacheKey turns an image key into a thumbnail-cache key. Data URIs
// are far too large to be cache keys, so everything hashes. The hash is
// remembered per address: every picture on screen asked for it again every
// frame, a SHA-1 and two allocations each.
func webImageCacheKey(src string) string {
	webImageKeyMemo.Lock()
	if key, ok := webImageKeyMemo.keys[src]; ok {
		webImageKeyMemo.Unlock()
		return key
	}
	webImageKeyMemo.Unlock()
	sum := sha1.Sum([]byte(src))
	key := "webimg:" + hex.EncodeToString(sum[:])
	if len(src) <= webImageKeyMemoMaxLen {
		webImageKeyMemo.Lock()
		if webImageKeyMemo.keys == nil || len(webImageKeyMemo.keys) >= webImageKeyMemoMax {
			webImageKeyMemo.keys = make(map[string]string, 256)
		}
		webImageKeyMemo.keys[src] = key
		webImageKeyMemo.Unlock()
	}
	return key
}

// webImageKeyMemo is webImageCacheKey's memory: address → key. It is emptied
// when it fills and when a page is released (webDecodeReset). Data URIs past
// webImageKeyMemoMaxLen are hashed every time rather than kept as map keys.
var webImageKeyMemo struct {
	sync.Mutex
	keys map[string]string
}

const (
	webImageKeyMemoMax    = 2048
	webImageKeyMemoMaxLen = 4096
)

// fetchLazyImage fetches one below-screen image on demand, the first time it
// scrolls into view. It is a no-op if the image was already fetched or a fetch
// for it is already running. The bytes land in the document under imageMu and
// a repaint is requested, so the picture appears without re-laying-out the
// page. A handful fetch at once, under the page's byte allowance; the rest
// wait for a free slot instead of starting a download per visible card.
func (d *webDocument) fetchLazyImage(key string) {
	if d == nil || key == "" {
		return
	}
	// An inline <svg> has no address to fetch: the image pass rasterises it
	// locally. A painter that asks before that pass lands must not send the
	// synthetic key to the network.
	if strings.HasPrefix(key, webSVGInlinePrefix) {
		return
	}
	d.lazyFetchMu.Lock()
	if d.lazyFetching == nil {
		d.lazyFetching = make(map[string]bool)
	}
	if d.lazyFetching[key] {
		d.lazyFetchMu.Unlock()
		return
	}
	d.lazyFetching[key] = true
	if d.lazyFetchSem == nil {
		d.lazyFetchSem = make(chan struct{}, webLazyImageWorkers)
	}
	sem := d.lazyFetchSem
	d.lazyFetchMu.Unlock()
	go func() {
		defer func() {
			d.lazyFetchMu.Lock()
			delete(d.lazyFetching, key)
			d.lazyFetchMu.Unlock()
		}()
		select {
		case sem <- struct{}{}:
		case <-time.After(webImagePassTimeout):
			// No slot arrived before the page's own picture deadline. Settle
			// the key like a failed download, or the painter would start a
			// fresh goroutine and timer for it every frame.
			d.imageMu.Lock()
			if d.ImageMeta == nil {
				d.ImageMeta = make(map[string]webImageMeta)
			}
			d.ImageMeta[key] = webImageMeta{}
			d.imageMu.Unlock()
			return
		}
		defer func() { <-sem }()
		// Reserve from the page's picture allowance before downloading. A
		// page that spent it keeps placeholders rather than grow without
		// bound as the reader scrolls.
		d.imageMu.Lock()
		if d.lazyBudget <= 0 {
			d.lazyBudget = webImagePageBudgetBytes()
		}
		reserve := int64(webMaxImageBytes)
		if remaining := d.lazyBudget - d.lazyBytes; remaining < reserve {
			reserve = remaining
		}
		if reserve <= 0 {
			// Settle it so the painter does not ask every frame.
			if d.ImageMeta == nil {
				d.ImageMeta = make(map[string]webImageMeta)
			}
			d.ImageMeta[key] = webImageMeta{}
			d.imageMu.Unlock()
			return
		}
		d.lazyBytes += reserve
		loads := d.loadCaches
		d.imageMu.Unlock()
		ctx := context.Background()
		if loads != nil {
			// Use the load's picture cache, so a preload hint's download is
			// handed over instead of fetched a second time.
			ctx = context.WithValue(ctx, webLoadCachesKey{}, loads)
		}
		body := webLoadImageBytes(ctx, d.URL, key, reserve)
		var m webImageMeta
		if len(body) > 0 && webSVGLooksLike(body) {
			if raster, sm, ok := webRasterizeSVGWithRemoteImages(ctx, d.URL, webSVGResolveSpriteRef(d.URL, key), body); ok {
				body, m = raster, sm
			} else {
				body = nil
			}
		} else if len(body) > 0 {
			m = decodeWebImageMeta(body)
		}
		d.imageMu.Lock()
		d.lazyBytes -= reserve - int64(len(body))
		if d.Images == nil {
			d.Images = make(map[string][]byte)
		}
		if d.ImageMeta == nil {
			d.ImageMeta = make(map[string]webImageMeta)
		}
		if len(body) > 0 {
			d.Images[key] = body
		}
		// Record an entry either way so we do not retry a failed image forever.
		d.ImageMeta[key] = m
		d.imageMu.Unlock()
		webPaintGen.Add(1)
		if len(body) > 0 {
			// The page may already be in the Back/Forward cache; its weight
			// just grew. Keep the cache's byte promise honest.
			browserCacheRebalance()
		}
		if m.HasSize {
			d.noteSizesArrived()
		}
	}()
}

// imageBytes returns one image's fetched bytes under the image mutex.
func (d *webDocument) imageBytes(key string) []byte {
	if d == nil {
		return nil
	}
	d.imageMu.Lock()
	defer d.imageMu.Unlock()
	if d.Images == nil {
		return nil
	}
	return d.Images[key]
}

// awaitImage reports whether key's bytes may still arrive — an image pass is
// running for the document and has not settled key (fetched it, or given up
// on it) yet — and asks that pass to fetch it next: a box on screen is
// waiting for it. Render thread.
func (d *webDocument) awaitImage(key string) bool {
	if d == nil {
		return false
	}
	d.imageMu.Lock()
	defer d.imageMu.Unlock()
	if d.imagePasses <= 0 {
		return false
	}
	if _, settled := d.ImageMeta[key]; settled {
		return false
	}
	for _, want := range d.imageWant {
		if want == key {
			return true
		}
	}
	if len(d.imageWant) >= webImageWantMax {
		d.imageWant = d.imageWant[1:]
	}
	d.imageWant = append(d.imageWant, key)
	return true
}

// webImageWantMax bounds the pictures a page's boxes wait for at once.
const webImageWantMax = 48

// nextWantedImage returns the longest-waiting picture a box on screen asked
// for that ok accepts, dropping the ones it does not (taken already, or not
// this pass's to fetch).
func (d *webDocument) nextWantedImage(ok func(string) bool) (string, bool) {
	d.imageMu.Lock()
	defer d.imageMu.Unlock()
	for len(d.imageWant) > 0 {
		src := d.imageWant[0]
		d.imageWant = d.imageWant[1:]
		if ok(src) {
			return src, true
		}
	}
	return "", false
}

// imageMeta returns one image's recorded natural size under the image mutex.
func (d *webDocument) imageMeta(key string) (webImageMeta, bool) {
	if d == nil {
		return webImageMeta{}, false
	}
	d.imageMu.Lock()
	defer d.imageMu.Unlock()
	m, ok := d.ImageMeta[key]
	return m, ok
}

// decodeWebImageMeta learns an image's natural size: the layout needs two small
// integers, not pixels. PNG, JPEG and GIF answer from their header and WebP
// from its RIFF chunk, so nothing is decoded; only an exotic format falls back
// to a full decode. That fallback used to be the only path, and it never freed
// the surface — every picture on every page leaked its decoded pixels.
func decodeWebImageMeta(data []byte) webImageMeta {
	if len(data) == 0 {
		return webImageMeta{}
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return webImageMeta{HasSize: true, W: cfg.Width, H: cfg.Height}
	}
	if w, h, ok := webpImageSize(data); ok {
		return webImageMeta{HasSize: true, W: w, H: h}
	}
	rwops, err := sdl.RWFromMem(data)
	if err != nil {
		return webImageMeta{}
	}
	// freesrc=true: SDL closes the RWops, on failure too.
	surface, err := img.LoadRW(rwops, true)
	if err != nil || surface == nil {
		return webImageMeta{}
	}
	defer surface.Free()
	return webImageMeta{HasSize: true, W: int(surface.W), H: int(surface.H)}
}

// webpImageSize reads a WebP's canvas size from its first chunk (lossy VP8,
// lossless VP8L or extended VP8X) without decoding it.
func webpImageSize(data []byte) (int, int, bool) {
	if len(data) < 30 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	var w, h int
	switch string(data[12:16]) {
	case "VP8 ":
		// Frame tag (3 bytes) and start code (3 bytes) precede two 14-bit sizes.
		if data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0, false
		}
		w = int(data[26]) | int(data[27]&0x3f)<<8
		h = int(data[28]) | int(data[29]&0x3f)<<8
	case "VP8L":
		if data[20] != 0x2f {
			return 0, 0, false
		}
		b0, b1, b2, b3 := int(data[21]), int(data[22]), int(data[23]), int(data[24])
		w = 1 + (b0 | (b1&0x3f)<<8)
		h = 1 + (b1>>6 | b2<<2 | (b3&0x0f)<<10)
	case "VP8X":
		w = 1 + (int(data[24]) | int(data[25])<<8 | int(data[26])<<16)
		h = 1 + (int(data[27]) | int(data[28])<<8 | int(data[29])<<16)
	default:
		return 0, 0, false
	}
	if w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// decodeWebImageDataURI decodes a data:image/...;base64 URI into raw bytes
// (plus its meta) without touching the network. An SVG data URI comes back
// rasterised to PNG, with the SVG's intrinsic size as its meta.
func decodeWebImageDataURI(src string) ([]byte, webImageMeta, bool) {
	if webIsSVGDataURI(src) {
		markup, ok := webSVGDataURIBytes(src)
		if !ok {
			return nil, webImageMeta{}, false
		}
		return webRasterizeSVG(markup, webSVGOptions{})
	}
	comma := strings.Index(src, ";base64,")
	if comma < 0 {
		return nil, webImageMeta{}, false
	}
	b64 := src[comma+len(";base64,"):]
	if b64 == "" || len(b64) > webMaxImageBytes*2 {
		return nil, webImageMeta{}, false
	}
	// Standard padding first; URI-safe alphabets (a common CDN slip, often
	// unpadded) fall back so nobody's images fail on a naming detail.
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(b64)
	}
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(b64)
	}
	if err != nil {
		raw, err = base64.RawURLEncoding.DecodeString(b64)
	}
	if err != nil || len(raw) == 0 || len(raw) > webMaxImageBytes {
		return nil, webImageMeta{}, false
	}
	return raw, decodeWebImageMeta(raw), true
}

// webImageDimsFromBlock works out the layout-time box for one image. scale is
// the reader's CSS→device factor (baseSize/16), the one text and block widths
// already use, so a 120px image sits beside 16px text the way it does in a
// browser instead of at two thirds of that. CSS width/height win; the
// width/height attributes come next, because they are presentational hints
// for CSS width/height (a 400px avatar file behind width="40" draws 40 CSS
// px, not 400); only an image with neither falls back to its natural size,
// which webImageMeta records in CSS px at 1x.
func webImageDimsFromBlock(b webBlock, doc *webDocument, scale float64, contentW int32) (w, h int32) {
	if scale <= 0 {
		scale = 1
	}
	var meta webImageMeta
	if doc != nil {
		meta, _ = doc.imageMeta(b.ImageSrc)
	}
	ratio := 0.0
	if b.ImageW > 0 && b.ImageH > 0 {
		ratio = b.ImageH / b.ImageW
	}
	if ratio == 0 && meta.HasSize && meta.W > 0 {
		ratio = float64(meta.H) / float64(meta.W)
	}
	aspect := b.Style.AspectRatio
	// An image filling a clipped aspect-ratio wrapper takes the wrapper's
	// visible shape. The HTML width/height attributes often describe the
	// source file (a square CNN thumbnail), while CSS crops it into a 16:9
	// card. Reserving the source ratio instead leaves a huge blank square.
	// That wrapper already reserves the picture's height in the flow.
	framed := false
	if aspect <= 0 && b.Style.WidthPct >= 99 && doc != nil {
		for i := len(b.Boxes) - 1; i >= 0; i-- {
			info, ok := doc.Boxes[b.Boxes[i]]
			if !ok {
				continue
			}
			st := info.style
			if st.AspectRatio > 0 && (st.OverflowX != 0 || st.OverflowY != 0) {
				aspect = st.AspectRatio
				framed = true
				break
			}
		}
	}
	// A picture inside an aspect-ratio frame that declares the same ratio and
	// a fixed width (Instagram's 166px 9:16 Explore card wrapper) already has
	// its height reserved in the flow too. Keep that height; the portrait cap
	// below still cuts every other picture, including a lone one whose only
	// ratio is its own CSS aspect-ratio.
	if aspect > 0 && !framed && doc != nil {
		for i := len(b.Boxes) - 1; i >= 0; i-- {
			info, ok := doc.Boxes[b.Boxes[i]]
			if !ok {
				continue
			}
			st := info.style
			if st.Width > 0 && st.AspectRatio > 0 && math.Abs(st.AspectRatio-aspect) < 0.01 {
				framed = true
				break
			}
		}
	}
	cssW, cssH := int32(0), int32(0)
	if b.Style.WidthPct > 0 {
		cssW = int32(float64(contentW) * b.Style.WidthPct / 100)
	} else if b.Style.Width > 0 {
		cssW = int32(math.Round(b.Style.Width * scale))
	}
	if b.Style.Height > 0 {
		cssH = int32(math.Round(b.Style.Height * scale))
	}
	attrW, attrH := int32(0), int32(0)
	if b.ImageW > 0 {
		attrW = int32(math.Round(b.ImageW * scale))
	}
	if b.ImageH > 0 {
		attrH = int32(math.Round(b.ImageH * scale))
	}
	w = cssW
	if w <= 0 {
		w = attrW
	}
	// No width yet: a definite height (CSS first, then the attribute) and a
	// known shape give it, the way `height: 40px` sizes a logo in a browser
	// instead of stretching the file's natural width under a short box.
	heightHint := cssH
	if heightHint <= 0 {
		heightHint = attrH
	}
	if w <= 0 && heightHint > 0 {
		switch {
		case aspect > 0:
			w = int32(float64(heightHint) * aspect)
		case ratio > 0:
			w = int32(float64(heightHint) / ratio)
		}
	}
	if w <= 0 && meta.HasSize && meta.W > 0 {
		w = int32(math.Round(float64(meta.W) * scale))
	}
	if w <= 0 {
		// No size hint at all: a comfortable reading width beats a sliver.
		w = contentW
	}
	if w > contentW {
		w = contentW
	}
	if w < webMinImagePx {
		w = webMinImagePx
	}
	switch {
	case aspect > 0 && cssH > 0:
		h = cssH
	case aspect > 0:
		h = int32(float64(w) / aspect)
	case cssH > 0:
		h = cssH
	case ratio > 0:
		h = int32(float64(w) * ratio)
	case attrH > 0:
		h = attrH
	default:
		h = w * 3 / 4
	}
	// width/min-width/max-width and the height constraints apply to the
	// replaced element's box too. Keep the source ratio when one side moves.
	scaleF := scale
	if b.Style.BoxSizing == 1 && (b.Style.Width > 0 || b.Style.WidthPct > 0) {
		w -= int32((b.Indent + b.Style.IndentRight) * scaleF)
		if w < webMinImagePx {
			w = webMinImagePx
		}
	}
	resizeW := func(next int32) {
		if next == w || w <= 0 || next < webMinImagePx {
			return
		}
		h = int32(float64(h) * float64(next) / float64(w))
		w = next
	}
	resizeH := func(next int32) {
		if next == h || h <= 0 || next < webMinImagePx {
			return
		}
		w = int32(float64(w) * float64(next) / float64(h))
		h = next
		if w > contentW {
			w = contentW
		}
	}
	if maxW := webConstraintLength(b.Style.MaxWidth, b.Style.MaxWidthPct, contentW, scaleF); maxW > 0 && float64(w)/scaleF > maxW {
		resizeW(int32(math.Round(maxW * scaleF)))
	}
	if minW := webConstraintLength(b.Style.MinWidth, b.Style.MinWidthPct, contentW, scaleF); minW > 0 && float64(w)/scaleF < minW {
		resizeW(int32(math.Round(minW * scaleF)))
	}
	if maxH := b.Style.MaxHeight * scaleF; maxH > 0 && float64(h) > maxH {
		resizeH(int32(math.Round(maxH)))
	}
	if minH := b.Style.MinHeight * scaleF; minH > 0 && float64(h) < minH {
		resizeH(int32(math.Round(minH)))
	}
	// A portrait photograph taller than a couple of screens pushes a hundred
	// blank rows onto a page the reader scrolls through empty. Cap the box
	// and keep the ratio. A picture whose height an aspect-ratio frame already
	// reserves (a 9:16 Explore card in its fixed-width wrapper) keeps its full
	// height: cutting it to the cap leaves its caption blank rows away and
	// makes the picture narrower than the card.
	maxH := contentW * 4 / 3
	if maxH < 360 {
		maxH = 360
	}
	if h > maxH && !framed {
		h = maxH
		switch {
		case aspect > 0:
			w = int32(float64(h) * aspect)
		case ratio > 0:
			w = int32(float64(h) / ratio)
		}
		if w > contentW {
			w = contentW
		}
	}
	if h < webMinImagePx {
		h = webMinImagePx
	}
	return w, h
}

// browserFaviconURL resolves a page's declared icon, falling back to the
// origin's conventional favicon. Never downgrade an HTTPS page to HTTP.
func browserFaviconURL(source string, base *url.URL) string {
	if base == nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" {
		return ""
	}
	pos := 0
	for pos < len(source) {
		i := webIndexFold(source[pos:], "<link")
		if i < 0 {
			break
		}
		start := pos + i
		end := findTextBrowserTagEnd(source, start+1)
		if end < 0 {
			break
		}
		tag := source[start+1 : end]
		pos = end + 1
		found := false
		for _, rel := range strings.Fields(strings.ToLower(htmlTagAttribute(tag, "rel"))) {
			if rel == "icon" {
				found = true
			}
		}
		if !found {
			continue
		}
		ref, err := url.Parse(htmlAttrValue(htmlTagAttribute(tag, "href")))
		if err != nil || ref.String() == "" {
			continue
		}
		icon := base.ResolveReference(ref)
		if (icon.Scheme == "http" || icon.Scheme == "https") && icon.Hostname() != "" && icon.User == nil && !(base.Scheme == "https" && icon.Scheme != "https") {
			return icon.String()
		}
	}
	return base.ResolveReference(&url.URL{Path: "/favicon.ico"}).String()
}

func drawBrowserFavicon(r *sdl.Renderer, config *Config, doc *webDocument, rect sdl.Rect) {
	if doc != nil && doc.Favicon != "" && len(doc.imageBytes(doc.Favicon)) > 0 {
		drawWebImage(r, config, doc, webImagePos{Key: doc.Favicon, Rect: rect, Opacity: 1}, rect.X, rect.Y)
		return
	}
	// A neutral globe is the fallback, not a claim about site identity.
	r.SetDrawColor(155, 170, 195, 255)
	strokeCircle(r, rect.X+rect.W/2, rect.Y+rect.H/2, 7, sdl.Color{R: 155, G: 170, B: 195, A: 255})
	r.DrawLine(rect.X+4, rect.Y+rect.H/2, rect.X+rect.W-4, rect.Y+rect.H/2)
}

// fetchWebSVGSprites fetches the external SVG sprite sheets referenced by
// <use href="sprite.svg#id"> and returns their markup keyed by resolved URL.
// A sheet already fetched by an earlier pass is reused; each request is bounded
// by the image pass deadline and the per-page sprite byte cap.
func fetchWebSVGSprites(ctx context.Context, doc *webDocument) map[string]string {
	out := make(map[string]string)
	if doc == nil || len(doc.SVGSprites) == 0 {
		return out
	}
	doc.imageMu.Lock()
	for url, markup := range doc.SVGSpritesMarkup {
		out[url] = markup
	}
	doc.imageMu.Unlock()
	var missing []string
	for _, url := range doc.SVGSprites {
		if out[url] == "" {
			missing = append(missing, url)
		}
	}
	if len(missing) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, url := range missing {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var body []byte
			if strings.HasPrefix(strings.ToLower(url), "data:") {
				body, _ = webSVGDataURIBytes(url)
			} else {
				body = webLoadImageBytes(ctx, doc.URL, url, int64(webSVGMaxMarkup))
			}
			if len(body) == 0 || len(body) > webSVGMaxMarkup || !webSVGLooksLike(body) {
				return
			}
			mu.Lock()
			total := 0
			for _, have := range out {
				total += len(have)
			}
			if total+len(body) <= webSVGMaxExternalBytes {
				out[url] = string(body)
			}
			mu.Unlock()
		}(url)
	}
	wg.Wait()
	doc.imageMu.Lock()
	if doc.SVGSpritesMarkup == nil {
		doc.SVGSpritesMarkup = make(map[string]string)
	}
	for url, markup := range out {
		if markup != "" && doc.SVGSpritesMarkup[url] == "" {
			doc.SVGSpritesMarkup[url] = markup
		}
	}
	doc.imageMu.Unlock()
	return out
}

// fetchWebImages loads every <img> in a parsed document once, concurrently
// and under the per-page/per-byte limits. It also records the natural sizes
// the layout needs, and always stores an entry per key so the layout never
// has to probe a second time.
// Test seam (ARCH-8): only tests call it.
func fetchWebImages(doc *webDocument) {
	fetchWebImagesContext(context.Background(), doc)
}

func fetchWebImagesContext(parent context.Context, doc *webDocument) {
	fetchWebImagesPass(parent, doc, false)
}

// fetchWebImagesPass is the image pass. preview marks the pass of the page
// drawn while its scripts run (browserPreview): it starts no new picture once
// the finished page's own pass has begun, which takes over what it fetched
// through the load's picture cache (webLoadImageBytes).
func fetchWebImagesPass(parent context.Context, doc *webDocument, preview bool) {
	if doc == nil {
		return
	}
	loads := webLoadCachesFrom(parent)
	if loads != nil && !preview {
		loads.final.Store(true)
	}
	// While the pass runs, a picture it has not settled yet is still coming:
	// a page tile painted without it waits for it, and a box on screen asks
	// for it first (webDocument.awaitImage).
	doc.imageMu.Lock()
	doc.imagePasses++
	if loads != nil {
		// Paint-time lazy fetches use the same picture cache: a preload hint
		// already fetched this load's pictures, and one download serves both.
		doc.loadCaches = loads
	}
	doc.imageMu.Unlock()
	defer func() {
		doc.imageMu.Lock()
		doc.imagePasses--
		doc.imageMu.Unlock()
		webPaintGen.Add(1)
	}()
	// Pictures below the first screen, and every <img loading="lazy">, wait
	// for the painter: drawWebImage starts the download when the box first
	// scrolls into view (webDocument.fetchLazyImage). This pass fetches only
	// the first screen plus the pictures the author marked eager or preloaded
	// (webImageFetchPlan), so a long page does not download what the reader
	// never sees. Their boxes stay without a size entry, which is exactly the
	// signal drawWebImage uses to start the lazy download.
	eagerSrc, lazySrc := webImageFetchPlan(doc)
	seen := make(map[string]bool)
	srcs := make([]string, 0, webMaxImagesPerPage)
	for _, b := range doc.Blocks {
		if !b.Image || b.ImageSrc == "" || seen[b.ImageSrc] {
			continue
		}
		// Inline <svg> keys are local raster jobs, not addresses: they cost
		// no network fetch and no page byte budget, and every icon on the page
		// needs them, including the ones below the first screen. Treating them
		// like lazy <img> left every below-fold icon (verified badges, dismiss
		// buttons, footer chevrons) as a placeholder after a failed fetch of
		// its jhsvg: key.
		if strings.HasPrefix(b.ImageSrc, webSVGInlinePrefix) {
			continue
		}
		if lazySrc[b.ImageSrc] || !eagerSrc[b.ImageSrc] {
			continue
		}
		if len(srcs) >= webMaxImagesPerPage {
			break
		}
		seen[b.ImageSrc] = true
		srcs = append(srcs, b.ImageSrc)
	}
	inlineKeys := make([]string, 0, len(doc.SVGInline))
	for key := range doc.SVGInline {
		if !seen[key] {
			inlineKeys = append(inlineKeys, key)
		}
	}
	sort.Strings(inlineKeys)
	for _, key := range inlineKeys {
		seen[key] = true
		srcs = append(srcs, key)
	}
	addBackground := func(st webStyle) {
		add := func(src string) {
			if src == "" || seen[src] || len(srcs) >= webMaxImagesPerPage {
				return
			}
			seen[src] = true
			srcs = append(srcs, src)
		}
		add(st.BackgroundImage)
		for i := 0; i < st.BackgroundLayerCount && i < webMaxBackgroundLayers; i++ {
			add(st.BackgroundLayers[i].Image)
		}
		if st.HasMask {
			for i := 0; i < st.MaskLayerCount && i < webMaxMaskLayers; i++ {
				add(st.MaskLayers[i].Image)
			}
			if st.MaskLayerCount == 0 {
				add(st.MaskLayer.Image)
			}
		}
	}
	for _, b := range doc.Blocks {
		addBackground(b.Style)
	}
	// A wrapper with a background image usually produces no block of its
	// own (a hero section is exactly that), so its style lives only in the
	// document's box table. Missing that table left CSS images unfetched.
	for _, box := range doc.Boxes {
		addBackground(box.style)
	}
	// Video play cards (YouTube embeds) carry a thumbnail URL on the block;
	// the same pass fetches it so a card paints the video's real artwork with
	// no extra round-trips beyond what <img> already paid.
	thumbSrcs := make([]string, 0, webMaxVideoThumbsPerPage)
	thumbSeen := make(map[string]bool)
	for _, b := range doc.Blocks {
		if !b.Video || b.VideoThumb == "" || thumbSeen[b.VideoThumb] {
			continue
		}
		if len(thumbSrcs) >= webMaxVideoThumbsPerPage {
			break
		}
		thumbSeen[b.VideoThumb] = true
		thumbSrcs = append(thumbSrcs, b.VideoThumb)
	}
	srcs = append(srcs, thumbSrcs...)
	if doc.Favicon != "" && !seen[doc.Favicon] && !thumbSeen[doc.Favicon] {
		srcs = append(srcs, doc.Favicon)
	}
	if len(srcs) == 0 {
		return
	}

	images := make(map[string][]byte, len(srcs))
	fetched := make(map[string]webImageMeta, len(srcs))
	// The page may already be on screen when this pass runs. Publish each
	// picture into its document as it arrives, then invalidate the cached
	// layout only when the natural size changes, so a late image does not
	// rewrite every row on the page. Holds imageMu only for the map writes;
	// invalidateFormState takes the document lock, and taking both in the
	// other order would deadlock a concurrent layout pass.
	commitDoc := func(src string, body []byte, m webImageMeta) {
		doc.imageMu.Lock()
		if doc.Images == nil {
			doc.Images = make(map[string][]byte)
		}
		if doc.ImageMeta == nil {
			doc.ImageMeta = make(map[string]webImageMeta)
		}
		if len(body) > 0 {
			doc.Images[src] = body
		}
		doc.ImageMeta[src] = m
		doc.imageMu.Unlock()
		// A page tile painted without this picture is painted again
		// (webpage_tiles.go); a size lays the page out again soon, not at
		// once for every picture (layoutFor).
		webPaintGen.Add(1)
		if m.HasSize {
			doc.noteSizesArrived()
		}
	}
	budget := webImagePageBudgetBytes()
	var mu sync.Mutex
	available := sync.NewCond(&mu)
	inFlight := 0
	var wg sync.WaitGroup
	ctx, cancel := context.WithTimeout(parent, webImagePassTimeout)
	defer cancel()

	// External SVG sprite sheets must be on hand before an inline icon that
	// <use>s them is rasterised below. Remote <image> pictures inside those
	// sheets, the page's inline SVGs and its SVG definitions are fetched too.
	sprites := fetchWebSVGSprites(ctx, doc)
	svgImages := fetchWebSVGImages(ctx, doc, sprites)
	var remote []string
	// The page's sprite sheets are parsed once for all of its inline icons.
	var svgDefs, svgSprites []*webSVGDoc
	svgDefsParsed := false
	for _, src := range srcs {
		// An inline <svg> is drawn here from the markup the parser kept; its
		// key is not an address and never goes to the network.
		if strings.HasPrefix(src, webSVGInlinePrefix) {
			if !svgDefsParsed {
				svgDefs = webSVGParseDefs(doc.SVGDefs)
				svgSprites = webSVGParseExternalDefs(sprites)
				svgDefsParsed = true
			}
			data, m, ok := doc.rasterizeInlineSVG(src, svgDefs, svgSprites, svgImages)
			if ok && int64(len(data)) <= budget {
				budget -= int64(len(data))
				images[src] = data
				fetched[src] = m
				commitDoc(src, data, m)
			} else {
				fetched[src] = webImageMeta{}
			}
			continue
		}
		// Data URIs need no network but still occupy the page's image budget.
		if data, m, ok := decodeWebImageDataURI(src); ok {
			if int64(len(data)) <= budget {
				budget -= int64(len(data))
				images[src] = data
				fetched[src] = m
				commitDoc(src, data, m)
			} else {
				fetched[src] = webImageMeta{}
			}
			continue
		}
		remote = append(remote, src)
	}
	// A few workers, each reserving the worst case from the page budget before
	// it downloads and handing back what the image did not use. The budget
	// used to be read only when a fetch was scheduled — and every fetch was
	// scheduled before the first one finished, so all of them ran and the
	// page cap never held.
	//
	// Each worker takes the next picture from next(): first one a box on
	// screen is waiting for (drawWebImage asks, webDocument.awaitImage), then
	// the page's own order — a browser fetches what is in view first too.
	inRemote := make(map[string]bool, len(remote))
	for _, src := range remote {
		inRemote[src] = true
	}
	taken := make(map[string]bool, len(remote))
	nextAt := 0
	var pick sync.Mutex
	next := func() (string, bool) {
		pick.Lock()
		defer pick.Unlock()
		if ctx.Err() != nil || (preview && loads != nil && loads.final.Load()) {
			return "", false
		}
		if src, ok := doc.nextWantedImage(func(src string) bool { return inRemote[src] && !taken[src] }); ok {
			taken[src] = true
			return src, true
		}
		for nextAt < len(remote) {
			src := remote[nextAt]
			nextAt++
			if !taken[src] {
				taken[src] = true
				return src, true
			}
		}
		return "", false
	}
	workers := webImageFetchWorkers
	if n := webTuneNow().FetchWorkers; n > 0 {
		// The Smart Pro S's Wi-Fi 6 and eight cores take a few more at once.
		workers = n
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				src, ok := next()
				if !ok {
					return
				}
				mu.Lock()
				// Reservations are temporary. Wait for the in-flight images to
				// return their unused bytes before deciding that the page has
				// spent its allowance. Otherwise the sixth worker can drain the
				// queue as placeholders while five tiny images are downloading.
				for budget < webMaxImageBytes && inFlight > 0 {
					available.Wait()
				}
				reserve := int64(webMaxImageBytes)
				if budget < reserve {
					reserve = budget
				}
				if reserve <= 0 {
					// Budget spent: the key still gets an entry so the layout
					// reserves its box and the painter draws a placeholder.
					fetched[src] = webImageMeta{}
					mu.Unlock()
					continue
				}
				budget -= reserve
				inFlight++
				mu.Unlock()

				body := webLoadImageBytes(ctx, doc.URL, src, reserve)
				var m webImageMeta
				if len(body) > 0 && webSVGLooksLike(body) {
					// SDL_image may not read SVG at all: the reader draws it
					// and hands the picture on as a PNG.
					if raster, sm, ok := webRasterizeSVGWithRemoteImages(ctx, doc.URL, webSVGResolveSpriteRef(doc.URL, src), body); ok {
						body, m = raster, sm
					} else {
						body = nil
					}
				} else if len(body) > 0 {
					m = decodeWebImageMeta(body)
				}
				mu.Lock()
				inFlight--
				budget += reserve - int64(len(body))
				if len(body) > 0 {
					images[src] = body
				}
				fetched[src] = m
				available.Broadcast()
				mu.Unlock()
				commitDoc(src, body, m)
			}
		}()
	}
	wg.Wait()

	// Anything scheduled but never fetched still needs an entry so the layout
	// reserves a box (and drawWebImage knows to placeholder it).
	mu.Lock()
	for _, src := range srcs {
		if _, ok := fetched[src]; !ok {
			fetched[src] = webImageMeta{}
		}
	}
	mu.Unlock()

	// Merge, not replace: a paint-time lazy fetch may have landed while this
	// pass ran, and replacing the maps would throw those bytes away.
	doc.imageMu.Lock()
	if doc.Images == nil {
		doc.Images = make(map[string][]byte, len(images))
	}
	if doc.ImageMeta == nil {
		doc.ImageMeta = make(map[string]webImageMeta, len(fetched))
	}
	for src, body := range images {
		doc.Images[src] = body
	}
	for src, m := range fetched {
		doc.ImageMeta[src] = m
	}
	doc.imageMu.Unlock()
}

// fetchWebImageBytes downloads one image with the reader's browser identity
// and only accepts bytes the device can decode as an image, so an HTML error
// page never reaches the decoder and a text response never eats the budget.
// The caller's context bounds the whole pass; this one only caps one request.
func fetchWebImageBytes(parent context.Context, pageURL, address string, maxBytes int64) []byte {
	if maxBytes <= 0 {
		return nil
	}
	if maxBytes > webMaxImageBytes {
		maxBytes = webMaxImageBytes
	}
	// Ad images and tracking pixels are dropped before a connection is opened:
	// a 1x1 pixel still costs a TLS handshake on handheld Wi-Fi. A page the
	// user excepted fetches its images too.
	if browserRequestBlocked(pageURL, address) {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, webImageFetchTimeout)
	defer cancel()
	// The HTTP cache revalidates a stale picture with its ETag or
	// Last-Modified instead of downloading it again (browser_httpcache.go).
	res, ok := browserHTTPGetCached(ctx, pageURL, address, "image", browserImageAccept(), maxBytes,
		func(ct string) bool { return ct == "" || strings.Contains(ct, "image") })
	if !ok || len(res.Body) == 0 {
		return nil
	}
	return res.Body
}

// layoutImage reserves a page layout's rows for one image block and records
// the box the painter draws into. It runs inside layoutBlocks' block loop, so
// margins, alignment and the webMaxRows cap behave exactly like text.
func (l *webLayouter) layoutImage(b webBlock, padX, contentW int32) {
	layout, rowH := l.layout, l.rowH
	if rowH <= 0 || contentW <= 0 {
		return
	}
	scale := l.baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	w, h := webImageDimsFromBlock(b, l.doc, scale, contentW)
	idx := int32(len(layout.Rows))
	slots := int32((h + rowH - 1) / rowH)
	if slots < 1 {
		slots = 1
	}
	if idx+slots > webMaxRows {
		slots = webMaxRows - idx
		if slots < 1 {
			return
		}
		h = slots * rowH
	}
	x := padX
	switch b.Align {
	case 1: // center
		x = padX + (contentW-w)/2
	case 2: // right
		x = padX + (contentW - w)
	}
	if x < padX {
		x = padX
	}
	l.emitImageBox(b, sdl.Rect{X: x, Y: l.baseY + idx*rowH, W: w, H: h})
	for i := int32(0); i < slots && len(layout.Rows) < webMaxRows; i++ {
		layout.Rows = append(layout.Rows, webRow{Y: l.baseY + (idx+i)*rowH})
	}
}

// emitImageBox records the paint of one image whose box is already placed in
// layout-local coordinates, and reserves no rows: layoutImage owns the flow
// of a block image, the line builder the flow of an image inside a text line.
// A replaced element still paints its own shadow, background and border. The
// background is visible with object-fit: contain, where the letterbox belongs
// to the element's background rather than the image's transparent margin. The
// picture keeps the element's border-radius, so a `border-radius: 50%`
// avatar is a circle rather than a square on a round background.
func (l *webLayouter) emitImageBox(b webBlock, box sdl.Rect) {
	layout := l.layout
	if layout == nil || box.W <= 0 || box.H <= 0 {
		return
	}
	scale := l.baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	paper := sdl.Color{R: 255, G: 255, B: 255, A: 255}
	if l.doc != nil {
		paper = l.doc.Paper
	}
	radius := int32(math.Round(b.Style.Radius * scale))
	if half := min32(box.W, box.H) / 2; radius > half {
		radius = half
	}
	if radius < 0 {
		radius = 0
	}
	// The picture's own shadow, background and border are content inside the
	// box around it: they paint over that box's surface (webSortPaintOrder),
	// and the box's container pass never takes them for its own.
	rectStart, bgStart := len(layout.Rects), len(layout.Backgrounds)
	defer func() {
		for i := rectStart; i < len(layout.Rects); i++ {
			layout.Rects[i].Inner = true
		}
		for i := bgStart; i < len(layout.Backgrounds); i++ {
			layout.Backgrounds[i].Inner = true
		}
	}()
	// An icon box fills its own box with its colour and mask, so it paints no
	// surface of its own (webpage_icons.go).
	if !b.Style.Invisible && b.Icon == nil {
		l.emitBoxShadow(b.Style, box, radius, b.ZIndex)
		if b.Style.HasBg {
			layout.Backgrounds = append(layout.Backgrounds, webBackgroundPaint{
				Rect: box, Color: webFadeColor(b.Style.Background, paper, b.Style),
				Radius: radius, Z: b.ZIndex,
			})
		}
		if b.Style.HasGradient && b.Gradient.Stops != nil {
			layout.Backgrounds = append(layout.Backgrounds, webBackgroundPaint{
				Rect: box, Color: webGradientAverage(b.Gradient),
				Gradient:    webFadeGradient(b.Gradient, paper, b.Style),
				HasGradient: true, Radius: radius, Z: b.ZIndex,
			})
		}
		if b.BoxBorder || b.BorderLeft || b.BorderRight || b.BorderTop || b.BorderBottom {
			color := webCurrentColor(b.Style, l.doc)
			if b.HasBorderColor {
				color = b.BorderColor
			}
			thickness := int32(math.Round(b.BorderWidth * scale))
			if thickness < 1 {
				thickness = 1
			}
			layout.Rects = append(layout.Rects, webRect{
				Rect: box, Color: webFadeColor(color, paper, b.Style),
				Stroke: true, Thickness: thickness, Radius: radius,
				BorderStyle: b.BorderStyle, Z: b.ZIndex,
			})
		}
	}
	var icon *webIconPaint
	if b.Icon != nil {
		copy := *b.Icon
		copy.Scale = scale
		copy.Key = webIconCacheKey(&copy, box.W, box.H)
		icon = &copy
	}
	layout.Images = append(layout.Images, webImagePos{
		Key:               b.ImageSrc,
		Rect:              box,
		Href:              b.Style.Href,
		Alt:               b.ImageAlt,
		PointerEventsNone: b.Style.PointerEventsNone,
		ObjectFit:         b.Style.ObjectFit,
		ObjectPosition:    b.Style.ObjectPosition,
		Invisible:         b.Style.Invisible,
		Opacity:           webPaintOpacity(b.Style),
		Radius:            radius,
		Boxes:             b.Boxes,
		Icon:              icon,
	})
}

// htmlTagAttributeFloat reads a numeric HTML attribute ("100px", "100" or a
// percentage-looking "100%" number) as a plain float. Zero for anything
// absent or nonsense, so the layout falls back to the natural size.
func htmlTagAttributeFloat(attrs, name string) float64 {
	raw := strings.TrimSpace(htmlTagAttribute(attrs, name))
	raw = strings.TrimSuffix(strings.TrimSuffix(raw, "px"), "%")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	var v float64
	if _, err := fmt.Sscanf(raw, "%g", &v); err != nil {
		return 0
	}
	if v < 0 {
		return 0
	}
	return v
}

// drawWebImage paints one laid-out image. Bytes come from the document itself
// (the fetch already ran), decoding happens once through the shared texture
// cache, and a missing image draws the same calm placeholder the layout
// reserved a box for.
func drawWebImage(r *sdl.Renderer, config *Config, doc *webDocument, im webImagePos, x, y int32) {
	if im.Icon != nil {
		webDrawIcon(r, config, doc, im, x, y)
		return
	}
	rect := sdl.Rect{X: x, Y: y, W: im.Rect.W, H: im.Rect.H}
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	key := webImageCacheKey(im.Key)
	cache := getThumbnailTextures()
	if doc != nil && doc.paintImageCache != nil {
		cache = doc.paintImageCache
	}
	async := webDecodeAsync() && (doc == nil || !doc.paintSync)
	if tex := cache.Get(key); tex != nil {
		// A box larger than the texture was made for (the page zoomed in) asks
		// for a sharper decode; this one draws until then, and a page tile
		// painted with it is painted again when it lands (webPaintPartial).
		if async && webDecodeWants(doc, im.Key, key, rect, im.ObjectFit) {
			webPaintPartial = true
		}
		_ = drawWebImagePicture(r, tex, rect, im)
		return
	}
	data := doc.imageBytes(im.Key)
	if len(data) == 0 {
		if doc.paintSync {
			// A foreignObject's HTML paints on an offscreen renderer; it has
			// no render-thread queue to wait on, so a missing picture is a
			// placeholder rather than a lazy download.
			drawWebImagePlaceholder(r, config, rect)
			return
		}
		// A lazy image that has scrolled into view starts its download now,
		// the first time it is painted; the placeholder shows until it lands.
		if _, metaOk := doc.imageMeta(im.Key); !metaOk {
			doc.fetchLazyImage(im.Key)
		}
		if doc.awaitImage(im.Key) {
			webPaintPartial = true
		}
		drawWebImagePlaceholder(r, config, rect)
		return
	}
	if async {
		// Decoded off the render thread at the size this box needs
		// (webpage_decode.go); the box stays empty until the texture lands.
		if webDecodeRequest(doc, im.Key, key, rect, im.ObjectFit, true) == webDecodeFailed {
			drawWebImagePlaceholder(r, config, rect)
		} else {
			webPaintPartial = true
		}
		return
	}
	// A small file can declare a canvas of gigabytes; refuse it before the
	// decoder allocates it.
	if m, ok := doc.imageMeta(im.Key); ok && m.HasSize && int64(m.W)*int64(m.H) > webTuneNow().MaxPixels {
		drawWebImagePlaceholder(r, config, rect)
		return
	}
	rwops, err := sdl.RWFromMem(data)
	if err != nil || rwops == nil {
		drawWebImagePlaceholder(r, config, rect)
		return
	}
	tex, err := img.LoadTextureRW(r, rwops, false)
	rwops.Close()
	if err != nil || tex == nil {
		// SDL_image cannot read everything (WebP without libwebp on Windows
		// or on stock handheld firmware): the same bytes go through Go's
		// decoders before the box becomes a placeholder.
		tex = webGoTexture(r, data, webPicturePixelLimit())
	}
	if tex == nil {
		drawWebImagePlaceholder(r, config, rect)
		return
	}
	tw, th := int32(0), int32(0)
	if _, _, qw, qh, qerr := tex.Query(); qerr == nil {
		tw, th = qw, qh
	}
	cache.Put(key, tex, tw, th)
	if err := drawWebImagePicture(r, tex, rect, im); err != nil {
		drawWebImagePlaceholder(r, config, rect)
	}
}

// drawWebImagePicture draws one decoded picture: with its rounded corners when
// it has a radius and the renderer can draw geometry, else square.
func drawWebImagePicture(r *sdl.Renderer, tex *sdl.Texture, rect sdl.Rect, im webImagePos) error {
	if im.Radius > 0 && drawWebImageRounded(r, tex, rect, im) {
		return nil
	}
	return drawWebImageTextureCrop(r, tex, rect, im.ObjectFit, im.ObjectPosition, im.Opacity, im.CropX0, im.CropY0, im.CropX1, im.CropY1)
}

// webImageGeomFailed is set the first time SDL_RenderGeometry refuses (an SDL
// older than 2.0.18, or a renderer without it): rounded pictures then draw
// square, as they always did.
var webImageGeomFailed bool

// drawWebImageRounded draws tex into rect with rounded corners of im.Radius:
// a triangle fan around the rounded outline whose texture coordinates follow
// object-fit and object-position, so a `border-radius: 50%` avatar is a circle
// instead of a square on a round background. It reports false when the
// caller should draw the picture square.
func drawWebImageRounded(r *sdl.Renderer, tex *sdl.Texture, rect sdl.Rect, im webImagePos) bool {
	if webImageGeomFailed || r == nil || tex == nil || rect.W <= 0 || rect.H <= 0 {
		return false
	}
	_, _, tw, th, err := tex.Query()
	if err != nil || tw <= 0 || th <= 0 {
		return false
	}
	posX, posY := webObjectPositionFraction(im.ObjectPosition, rect.W, rect.H)
	dst := rect
	u0, v0, u1, v1 := 0.0, 0.0, 1.0, 1.0
	switch im.ObjectFit {
	case webObjectFitFill:
	case webObjectFitContain:
		dst = webObjectFitBoxAt(rect, tw, th, false, posX, posY)
	case webObjectFitNone, webObjectFitScaleDown:
		// Natural-size pictures are rare behind a radius; keep the square path.
		return false
	default:
		// cover (and the reader's own default): crop the source to the box.
		target := float64(rect.W) / float64(rect.H)
		source := float64(tw) / float64(th)
		if source > target {
			span := target / source
			u0 = (1 - span) * posX
			u1 = u0 + span
		} else if source < target {
			span := source / target
			v0 = (1 - span) * posY
			v1 = v0 + span
		}
	}
	if dst.W <= 0 || dst.H <= 0 {
		return false
	}
	radius := float64(im.Radius)
	if half := float64(min32(dst.W, dst.H)) / 2; radius > half {
		radius = half
	}
	steps := int(radius/2) + 3
	if steps > 16 {
		steps = 16
	}
	alpha := uint8(255)
	if im.Opacity < 0.999 {
		alpha = uint8(math.Round(math.Max(0, im.Opacity) * 255))
	}
	color := sdl.Color{R: 255, G: 255, B: 255, A: alpha}
	x0, y0 := float64(dst.X), float64(dst.Y)
	w, h := float64(dst.W), float64(dst.H)
	vertex := func(px, py float64) sdl.Vertex {
		return sdl.Vertex{
			Position: sdl.FPoint{X: float32(px), Y: float32(py)},
			Color:    color,
			TexCoord: sdl.FPoint{X: float32(u0 + (px-x0)/w*(u1-u0)), Y: float32(v0 + (py-y0)/h*(v1-v0))},
		}
	}
	verts := make([]sdl.Vertex, 0, 4*(steps+1)+1)
	verts = append(verts, vertex(x0+w/2, y0+h/2))
	corners := [4][3]float64{
		{x0 + w - radius, y0 + radius, -math.Pi / 2}, // top right
		{x0 + w - radius, y0 + h - radius, 0},        // bottom right
		{x0 + radius, y0 + h - radius, math.Pi / 2},  // bottom left
		{x0 + radius, y0 + radius, math.Pi},          // top left
	}
	for _, c := range corners {
		for i := 0; i <= steps; i++ {
			t := c[2] + math.Pi/2*float64(i)/float64(steps)
			verts = append(verts, vertex(c[0]+radius*math.Cos(t), c[1]+radius*math.Sin(t)))
		}
	}
	n := int32(len(verts) - 1)
	indices := make([]int32, 0, 3*n)
	for i := int32(1); i <= n; i++ {
		next := i + 1
		if next > n {
			next = 1
		}
		indices = append(indices, 0, i, next)
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	if err := r.RenderGeometry(tex, verts, indices); err != nil {
		webImageGeomFailed = true
		logWarn("browser", "RenderGeometry is unavailable (%v): rounded pictures draw square", err)
		return false
	}
	return true
}

// drawWebImageTexture applies object-fit to one decoded texture. Fill is the
// reader's historic stretch; contain letterboxes inside the reserved box,
// cover crops the source centre, and none/scale-down preserve the natural
// pixel size when it fits.
func drawWebImageTexture(r *sdl.Renderer, tex *sdl.Texture, rect sdl.Rect, fit int, position string, opacity float64) error {
	return drawWebImageTextureCrop(r, tex, rect, fit, position, opacity, 0, 0, 0, 0)
}

func drawWebImageTextureCrop(r *sdl.Renderer, tex *sdl.Texture, rect sdl.Rect, fit int, position string, opacity, cropX0, cropY0, cropX1, cropY1 float64) error {
	if tex == nil || rect.W <= 0 || rect.H <= 0 {
		return nil
	}
	if opacity < 0.999 {
		_ = tex.SetAlphaMod(uint8(math.Round(opacity * 255)))
		defer tex.SetAlphaMod(255)
	}
	tw, th := int32(0), int32(0)
	if _, _, qw, qh, err := tex.Query(); err == nil {
		tw, th = qw, qh
	}
	if tw <= 0 || th <= 0 {
		return r.Copy(tex, nil, &rect)
	}
	if cropX1 > cropX0 && cropY1 > cropY0 {
		src := sdl.Rect{
			X: int32(math.Round(cropX0 * float64(tw))),
			Y: int32(math.Round(cropY0 * float64(th))),
			W: int32(math.Round((cropX1 - cropX0) * float64(tw))),
			H: int32(math.Round((cropY1 - cropY0) * float64(th))),
		}
		if src.W < 1 {
			src.W = 1
		}
		if src.H < 1 {
			src.H = 1
		}
		if src.X < 0 {
			src.X = 0
		}
		if src.Y < 0 {
			src.Y = 0
		}
		if src.X+src.W > tw {
			src.W = tw - src.X
		}
		if src.Y+src.H > th {
			src.H = th - src.Y
		}
		if src.W > 0 && src.H > 0 {
			return r.Copy(tex, &src, &rect)
		}
	}
	posX, posY := webObjectPositionFraction(position, rect.W, rect.H)
	switch fit {
	case webObjectFitAuto, webObjectFitCover:
		copyWebImageCoverAt(r, tex, rect, posX, posY)
		return nil
	case webObjectFitFill:
		return r.Copy(tex, nil, &rect)
	case webObjectFitContain:
		dst := webObjectFitBoxAt(rect, tw, th, false, posX, posY)
		return r.Copy(tex, nil, &dst)
	case webObjectFitNone:
		dst := sdl.Rect{
			X: rect.X + int32(math.Round(float64(rect.W-tw)*posX)),
			Y: rect.Y + int32(math.Round(float64(rect.H-th)*posY)),
			W: tw, H: th,
		}
		return r.Copy(tex, nil, &dst)
	case webObjectFitScaleDown:
		if tw > rect.W || th > rect.H {
			dst := webObjectFitBoxAt(rect, tw, th, false, posX, posY)
			return r.Copy(tex, nil, &dst)
		}
		dst := sdl.Rect{
			X: rect.X + int32(math.Round(float64(rect.W-tw)*posX)),
			Y: rect.Y + int32(math.Round(float64(rect.H-th)*posY)),
			W: tw, H: th,
		}
		return r.Copy(tex, nil, &dst)
	default:
		copyWebImageCover(r, tex, rect)
		return nil
	}
}

// webObjectPositionFraction resolves the common object-position keywords,
// percentages and pixel lengths against the fitted box. The default is the
// centre, which is the previous behaviour.
func webObjectPositionFraction(value string, boxW, boxH int32) (float64, float64) {
	x, y := 0.5, 0.5
	fields := strings.Fields(strings.ReplaceAll(value, ",", " "))
	if len(fields) == 0 {
		return x, y
	}
	parse := func(token string, extent int32) (float64, bool, int) {
		switch strings.ToLower(strings.TrimSpace(token)) {
		case "left":
			return 0, true, 0
		case "right":
			return 1, true, 0
		case "top":
			return 0, true, 1
		case "bottom":
			return 1, true, 1
		case "center":
			return 0.5, true, -1
		}
		if pct, ok := webPercentValue(token); ok {
			return math.Max(0, math.Min(1, pct/100)), true, -1
		}
		if strings.HasSuffix(strings.ToLower(token), "px") {
			if extent <= 0 {
				extent = 1
			}
			if px := webLength(token, 16); px != 0 {
				return math.Max(0, math.Min(1, px/float64(extent))), true, -1
			}
		}
		return 0, false, -1
	}
	if len(fields) == 1 {
		f, ok, axis := parse(fields[0], boxW)
		if !ok {
			return x, y
		}
		if axis == 1 {
			y = f
		} else {
			x = f
		}
		return x, y
	}
	for i := 0; i < 2; i++ {
		extent := boxW
		if i == 1 {
			extent = boxH
		}
		f, ok, axis := parse(fields[i], extent)
		if !ok {
			continue
		}
		if axis == 0 {
			x = f
		} else if axis == 1 {
			y = f
		} else if i == 0 && x == 0.5 {
			x = f
		} else {
			y = f
		}
	}
	return x, y
}

func webObjectFitBoxAt(box sdl.Rect, tw, th int32, cover bool, posX, posY float64) sdl.Rect {
	if tw <= 0 || th <= 0 || box.W <= 0 || box.H <= 0 {
		return box
	}
	sx := float64(box.W) / float64(tw)
	sy := float64(box.H) / float64(th)
	scale := math.Min(sx, sy)
	if cover {
		scale = math.Max(sx, sy)
	}
	w := int32(math.Round(float64(tw) * scale))
	h := int32(math.Round(float64(th) * scale))
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return sdl.Rect{
		X: box.X + int32(math.Round(float64(box.W-w)*posX)),
		Y: box.Y + int32(math.Round(float64(box.H-h)*posY)),
		W: w, H: h,
	}
}

// copyWebImageCoverAt blits one texture across an image/video card, cropping
// the source around object-position so a narrower source covers the target
// without letterboxing.
func copyWebImageCoverAt(r *sdl.Renderer, tex *sdl.Texture, rect sdl.Rect, posX, posY float64) {
	tw, th := int32(0), int32(0)
	if _, _, qw, qh, qerr := tex.Query(); qerr == nil {
		tw, th = qw, qh
	}
	var src *sdl.Rect
	if tw > 0 && th > 0 {
		targetAspect := float64(rect.W) / float64(rect.H)
		srcAspect := float64(tw) / float64(th)
		if srcAspect > targetAspect { // source too wide: crop its sides
			sw := int32(float64(th)*targetAspect + 0.5)
			src = &sdl.Rect{X: int32(math.Round(float64(tw-sw) * posX)), Y: 0, W: sw, H: th}
		} else if srcAspect < targetAspect { // source too tall: crop top/bottom
			sh := int32(float64(tw)/targetAspect + 0.5)
			src = &sdl.Rect{X: 0, Y: int32(math.Round(float64(th-sh) * posY)), W: tw, H: sh}
		}
	}
	_ = r.Copy(tex, src, &rect)
}

func copyWebImageCover(r *sdl.Renderer, tex *sdl.Texture, rect sdl.Rect) {
	copyWebImageCoverAt(r, tex, rect, 0.5, 0.5)
}

// drawWebImagePlaceholder fills a failed image's reserved box with quiet
// chrome: the same greys the horizontal rule uses, so a broken image reads as
// "unloaded here" instead of flashing black or disappearing entirely.
func drawWebImagePlaceholder(r *sdl.Renderer, config *Config, rect sdl.Rect) {
	if rect.W <= 0 || rect.H <= 0 || r == nil {
		return
	}
	_ = config
	webPaintFill(r, rect.X, rect.Y, rect.W, rect.H, 2, sdl.Color{R: 236, G: 239, B: 244, A: 255})
	webPaintStroke(r, rect.X, rect.Y, rect.W, rect.H, 2, 1, sdl.Color{R: 200, G: 206, B: 216, A: 255})
}
