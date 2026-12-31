package main

// lyricsviz.go — the six lyric stages.
//
// musicviz.go draws what the speaker plays. These draw what the singer says:
// the synced .lrc line, laid out one glyph at a time over an audio-reactive
// picture, in the same four dithered shades as the other visualizers.
//
// A stage is two layers. The backdrop is painted into the shared brightness
// canvas from the same 48-band analysis every other style uses; the type is
// then drawn over the copied picture through the app's text cache, glyph by
// glyph, so each letter can carry its own size, height and shade.
//
// The stages are appended to musicVizNames, so Left/Right in the full-screen
// visualizer (and the iPod layout's own list) reach them like any other style.
// With no lyrics for the track the backdrop still runs and the stage says so
// in the middle instead of drawing an empty rectangle.
//
// Nothing here allocates per frame: the glyph plan is rebuilt into one reused
// slice and rune strings are interned once (lyricRuneStrings).

import (
	"math"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	// lyricStageFirst is the index of the first lyric stage in musicVizNames.
	lyricStageFirst = 10
	// lyricStagePerChar is how long a letter waits behind the one before it:
	// a 40-letter line has arrived 1.8 s after its LRC stamp.
	lyricStagePerChar = 0.045
	// lyricStageEnter is a letter's own rise and brightening.
	lyricStageEnter = 0.18
	// lyricFitFloor is the smallest a line is squeezed to before it is wrapped
	// in two instead.
	lyricFitFloor = 0.62
)

// lyricStageNames are the six stages, in the order Left/Right reaches them
// after the ten sound styles.
var lyricStageNames = []string{
	"Aurora Script", "Neon Karaoke", "Particle Choir",
	"Holo Grid", "Vapor Bloom", "Prism Type",
}

// lyricStage is what the stage draws: the snapshot of the lyrics and the clock
// taken once per frame on the render thread.
type lyricStage struct {
	lines    []lyricLine
	pos      float64
	duration float64
	title    string
	live     bool
	idx      int // the active line, -1 before the first one
}

// lyricStageNow snapshots the lyrics and the playback clock. The slice header
// is copied, not the lines: only the render thread appends to it.
func lyricStageNow() lyricStage {
	st := lyricStage{idx: -1}
	music.mu.Lock()
	st.lines = music.lyrics
	st.pos = music.position
	st.duration = music.duration
	st.live = musicLiveLocked()
	if cur := music.current; cur >= 0 && cur < len(music.tracks) {
		st.title = strings.TrimSuffix(music.tracks[cur].Name, extOf(music.tracks[cur].Name))
	}
	music.mu.Unlock()
	st.idx = lyricIndexAt(st.lines, st.pos)
	return st
}

// extOf is path.Ext without the import, kept tiny because the stage only trims
// a display name.
func extOf(name string) string {
	for i := len(name) - 1; i >= 0 && name[i] != '/'; i-- {
		if name[i] == '.' {
			return name[i:]
		}
	}
	return ""
}

// ──────────────────────────────────────────────────────────────────────
// Timing, layout and the other pure parts (tested headless)
// ──────────────────────────────────────────────────────────────────────

// lyricRevealCount is how many letters of a line are showing at age seconds
// after its stamp. The letters appear in place, so the line never re-centres
// while it types itself in.
func lyricRevealCount(age float64, n int) int {
	if n <= 0 || age <= 0 {
		return 0
	}
	if age >= float64(n-1)*lyricStagePerChar+lyricStageEnter {
		return n
	}
	count := 0
	for i := 0; i < n; i++ {
		if age < float64(i)*lyricStagePerChar {
			break
		}
		count = i + 1
	}
	return count
}

// lyricLetterEnter is a single letter's 0..1 arrival, for its rise and shade.
func lyricLetterEnter(age float64, i int) float64 {
	if age <= 0 {
		return 0
	}
	v := (age - float64(i)*lyricStagePerChar) / lyricStageEnter
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// lyricLineProgress is how far through its own line the track is, 0..1: the
// karaoke fill. A line owns the time until the next one; the last line owns
// what is left of the track, or four seconds when the duration is unknown.
func lyricLineProgress(lines []lyricLine, idx int, pos, duration float64) float64 {
	if idx < 0 || idx >= len(lines) {
		return 0
	}
	start := lines[idx].At
	end := start + 4
	if idx+1 < len(lines) {
		end = lines[idx+1].At
	} else if duration > start {
		end = duration
	}
	if end <= start {
		return 1
	}
	p := (pos - start) / (end - start)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

// lyricFitScale squeezes a line into the stage instead of clipping it. It
// never enlarges type: a short line keeps the face's own size.
func lyricFitScale(naturalW, stageW int32) float64 {
	if naturalW <= 0 || stageW <= 0 {
		return 1
	}
	// Ten per cent of the stage is margin: a glyph's texture is a little wider
	// than its advance, and the stages shift letters a few pixels on the beat.
	limit := float64(stageW) * 0.90
	if float64(naturalW) <= limit {
		return 1
	}
	s := limit / float64(naturalW)
	if s < lyricFitFloor {
		return lyricFitFloor
	}
	return s
}

// lyricWrapSplit is where a line too long for one row breaks: the space
// nearest its middle, as a rune index. It returns -1 when the line already
// fits or has nowhere sensible to break, so the caller keeps one row.
func lyricWrapSplit(text string, naturalW, stageW int32) int {
	if stageW <= 0 || naturalW <= int32(float64(stageW)*0.94) {
		return -1
	}
	runes := []rune(text)
	middle := len(runes) / 2
	best, bestDist := -1, len(runes)+1
	for i, r := range runes {
		if r != ' ' {
			continue
		}
		d := i - middle
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			best, bestDist = i, d
		}
	}
	if best <= 0 || best >= len(runes)-1 {
		return -1
	}
	return best
}

// lyricWrap2 is lyricWrapSplit as two strings.
func lyricWrap2(text string, naturalW, stageW int32) (string, string) {
	k := lyricWrapSplit(text, naturalW, stageW)
	if k < 0 {
		return text, ""
	}
	runes := []rune(text)
	return strings.TrimSpace(string(runes[:k])), strings.TrimSpace(string(runes[k+1:]))
}

// rowWidth is the natural width of one run of advances.
func rowWidth(advances []int32) int32 {
	w := int32(0)
	for _, a := range advances {
		w += a
	}
	return w
}

func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// lyricGlitchShift is the Holo Grid stage's sideways tear for one column at
// time t. It is a hash, not a random number, so the same frame always draws
// the same picture and the stage can be tested.
func lyricGlitchShift(col int32, t float64) int32 {
	h := uint32(col)*2654435761 ^ uint32(int64(t*12)&0xffff)
	h ^= h >> 13
	h *= 1274126177
	h ^= h >> 16
	switch h % 9 {
	case 0:
		return 2
	case 1:
		return -2
	case 2, 3:
		return 1
	}
	return 0
}

// lyricEmptyCaption is what the middle of the stage says when there is no line
// to show. Empty means the active line exists.
func lyricEmptyCaption(st lyricStage) string {
	if len(st.lines) > 0 && st.idx >= 0 && st.idx < len(st.lines) {
		return ""
	}
	if !st.live {
		return "Nothing playing"
	}
	if len(st.lines) == 0 {
		return "No lyrics for this track"
	}
	return "…"
}

// lyricStops are the palette's four shades sorted from darkest to lightest.
// The darkest is the canvas background, and the three above it are the ink: a
// light iPod theme puts its page colour in pal[3], so the order cannot be
// assumed from the array alone.
func lyricStops(pal [4]sdl.Color) (bg, dim, mid, hot sdl.Color) {
	arr := [4]sdl.Color{pal[0], pal[1], pal[2], pal[3]}
	lum := func(c sdl.Color) int {
		return int(c.R)*299 + int(c.G)*587 + int(c.B)*114
	}
	for i := 1; i < len(arr); i++ {
		for j := i; j > 0 && lum(arr[j]) < lum(arr[j-1]); j-- {
			arr[j], arr[j-1] = arr[j-1], arr[j]
		}
	}
	return arr[0], arr[1], arr[2], arr[3]
}

// lyricShade picks a letter's ink from how far into its arrival it is.
func lyricShade(dim, mid, hot sdl.Color, enter float64) sdl.Color {
	switch {
	case enter >= 0.9:
		return hot
	case enter >= 0.45:
		return mid
	}
	return dim
}

// lyricGlyph is one letter's place in the plan, in screen pixels.
type lyricGlyph struct {
	text  string
	x, y  int32
	w     int32
	scale float64
}

// lyricRowLayout centres a measured row in dst at y. The plan slice is reused
// by the render loop; callers pass plan[:0].
func lyricRowLayout(plan []lyricGlyph, runes []string, advances []int32, dst sdl.Rect, scale float64, y int32) []lyricGlyph {
	total := int32(0)
	for _, a := range advances {
		total += a
	}
	x := float64(dst.X) + (float64(dst.W)-float64(total)*scale)/2
	for i, s := range runes {
		w := int32(float64(advances[i]) * scale)
		plan = append(plan, lyricGlyph{text: s, x: int32(x), y: y, w: w, scale: scale})
		x += float64(advances[i]) * scale
	}
	return plan
}

// ──────────────────────────────────────────────────────────────────────
// Drawing
// ──────────────────────────────────────────────────────────────────────

// Reused per frame by the render loop (render thread only).
var lyricDraw = struct {
	runes    []string
	advances []int32
	plan     []lyricGlyph
	byRune   map[rune]string
	shift    []uint8
}{}

// lyricRuneStrings splits text into one string per rune, interning each rune
// so the per-frame path does not allocate a string per letter.
func lyricRuneStrings(text string) []string {
	out := lyricDraw.runes[:0]
	if lyricDraw.byRune == nil {
		lyricDraw.byRune = make(map[rune]string, 96)
	}
	for _, r := range text {
		s, ok := lyricDraw.byRune[r]
		if !ok {
			s = string(r)
			lyricDraw.byRune[r] = s
		}
		out = append(out, s)
	}
	lyricDraw.runes = out
	return out
}

// lyricMeasure advances fills out with the width of each rune string. Spaces
// with no advance in the face fall back to a quarter em so words keep apart.
func lyricMeasure(font *ttf.Font, runes []string, out []int32) []int32 {
	out = out[:0]
	space := int32(float64(font.Height()) * 0.28)
	for _, s := range runes {
		w, _ := measureTextRaw(font, s)
		if w == 0 && strings.TrimSpace(s) == "" {
			w = space
		}
		out = append(out, w)
	}
	lyricDraw.advances = out
	return out
}

// lyricGlyphTexture is drawTextRun's cache lookup without the draw, so one
// letter can be copied at its own size and place.
func lyricGlyphTexture(renderer *sdl.Renderer, font *ttf.Font, s string, col sdl.Color) *sdl.Texture {
	cache := GetTextCache()
	if entry := cache.Get(font, s, col); entry != nil {
		return entry.texture
	}
	tex, w, h, err := renderLabelTexture(renderer, font, s, col)
	if err != nil || tex == nil || w <= 0 || h <= 0 {
		if tex != nil {
			tex.Destroy()
		}
		return nil
	}
	cache.Put(font, s, col, tex, w, h)
	return tex
}

// lyricCopyGlyph copies one letter, scaled about its top-left corner.
func lyricCopyGlyph(renderer *sdl.Renderer, font *ttf.Font, s string, col sdl.Color, x, y int32, scale float64) {
	if renderer == nil || font == nil || s == "" || scale <= 0 || strings.TrimSpace(s) == "" {
		return
	}
	w, h := measureTextRaw(font, s)
	if w <= 0 || h <= 0 {
		return
	}
	dw, dh := int32(float64(w)*scale), int32(float64(h)*scale)
	if dw < 1 || dh < 1 {
		return
	}
	tex := lyricGlyphTexture(renderer, font, s, col)
	if tex == nil {
		return
	}
	_ = renderer.Copy(tex, nil, &sdl.Rect{X: x, Y: y, W: dw, H: dh})
}

// lyricStageFace is the face the type is set in: the big role, opened at a
// size that follows the stage so a 1280-wide canvas gets poster type and the
// iPod's small page still gets a lyric line that fits.
func lyricStageFace(config *Config, stageH int32) *ttf.Font {
	if config == nil || stageH <= 0 {
		return nil
	}
	size := int(float64(stageH) * 0.32)
	if size < 26 {
		size = 26
	}
	if size > 104 {
		size = 104
	}
	return getFontSized(config, "big", size)
}

// lyricDrawStage draws the type layer of a lyric stage over an already copied
// backdrop. style is the stage index (0..5); dst is the stage on screen.
func lyricDrawStage(renderer *sdl.Renderer, config *Config, dst sdl.Rect, style int, pal [4]sdl.Color) {
	st := lyricStageNow()
	bg, dim, mid, hot := lyricStops(pal)

	if caption := lyricEmptyCaption(st); caption != "" {
		font, _ := getCachedFont(config, "medium")
		if font == nil {
			return
		}
		w, h := measureTextRaw(font, caption)
		renderTextRaw(renderer, config, font, caption, mid,
			dst.X+(dst.W-w)/2, dst.Y+(dst.H-h)/2)
		return
	}

	font := lyricStageFace(config, dst.H)
	if font == nil {
		return
	}
	fontH := int32(font.Height())
	text := strings.TrimSpace(st.lines[st.idx].Text)
	if text == "" {
		// An instrumental break between stanzas: a note that breathes with the
		// beat rather than an empty stage.
		note := "♪"
		w, h := measureTextRaw(font, note)
		scale := 1 + 0.12*viz.pulse
		lyricCopyGlyph(renderer, font, note, hot,
			dst.X+(dst.W-int32(float64(w)*scale))/2,
			dst.Y+(dst.H-int32(float64(h)*scale))/2, scale)
		return
	}

	age := st.pos - st.lines[st.idx].At
	if age < 0 {
		age = 0
	}
	fill := lyricLineProgress(st.lines, st.idx, st.pos, st.duration)

	runes := lyricRuneStrings(text)
	advances := lyricMeasure(font, runes, lyricDraw.advances)
	total := rowWidth(advances)

	// One row when the line fits; two when squeezing it would make it too
	// small to read. Both rows share the rune and advance slices.
	rows, split := 1, -1
	if s := lyricFitScale(total, dst.W); s < 1 && s <= lyricFitFloor {
		if split = lyricWrapSplit(text, total, dst.W); split >= 0 {
			rows = 2
		}
	}
	scale := lyricFitScale(total, dst.W)
	rowFontH := fontH
	if rows == 2 {
		// Two rows are set smaller as well as squeezed: the face fits the
		// longest row, then the pair is centred as one block, so neither row
		// can run into the next line or off the bottom.
		scale = lyricFitScale(maxInt32(rowWidth(advances[:split]), rowWidth(advances[split+1:])), dst.W) * 0.72
		rowFontH = int32(float64(fontH) * scale)
	}
	lineGap := rowFontH / 4
	rowStep := rowFontH + lineGap
	blockH := int32(rows)*rowFontH + int32(rows-1)*lineGap
	top := dst.Y + int32(float64(dst.H)*0.40) - blockH/2
	reveal := lyricRevealCount(age, len(runes))

	// The line after this one: where the song is going, quiet, right under the
	// block and never off the bottom of the stage.
	if st.idx+1 < len(st.lines) {
		if next := strings.TrimSpace(st.lines[st.idx+1].Text); next != "" {
			if ghostFont, _ := getCachedFont(config, "medium"); ghostFont != nil {
				ghostH := int32(ghostFont.Height())
				next = fitTextCachedRaw(ghostFont, next, dst.W-40)
				nw, _ := measureTextRaw(ghostFont, next)
				// The next line keeps its own strip below the words, where
				// lyricDimTypeBand has dimmed the picture (0.74 of the height).
				ghostY := dst.Y + int32(float64(dst.H)*0.74) - ghostH/2
				if ghostY < top+blockH {
					ghostY = top + blockH
				}
				if ghostY+ghostH > dst.Y+dst.H-2 {
					ghostY = dst.Y + dst.H - ghostH - 2
				}
				lyricCopyGlyph(renderer, ghostFont, next, mid, dst.X+(dst.W-nw)/2, ghostY, 1)
			}
		}
	}

	for r := 0; r < rows; r++ {
		from, to := 0, len(runes)
		if rows == 2 {
			if r == 0 {
				to = split
			} else {
				from = split + 1
			}
		}
		y := top + int32(r)*rowStep
		plan := lyricRowLayout(lyricDraw.plan[:0], runes[from:to], advances[from:to], dst, scale, y)
		lyricDraw.plan = plan
		for i, g := range plan {
			idx := from + i
			if idx >= reveal {
				continue
			}
			enter := lyricLetterEnter(age, idx)
			col := lyricShade(dim, mid, hot, enter)
			if style == 1 { // Neon Karaoke: the fill leads the line
				if float64(idx)/float64(len(runes)) <= fill {
					col = hot
				} else {
					col = dim
				}
				if idx == int(fill*float64(len(runes))) {
					col = mid
				}
			}
			x, gy := g.x, g.y
			scaleG := g.scale * (0.90 + 0.10*enter)
			switch style {
			case 0: // Aurora Script: letters ride a slow wave
				gy += int32(math.Sin(viz.t*2.1+float64(idx)*0.42) * 4)
			case 2: // Particle Choir: letters lift with the melody
				gy -= int32(6 * viz.pulse * lyricBandAt(idx))
			case 3: // Holo Grid: a tear, and a doubled ghost
				x += lyricGlitchShift(int32(idx)*7, viz.t) * 2
				gy += int32(math.Sin(viz.t*9+float64(idx)) * 1.5)
			case 4: // Vapor Bloom: chromatic split under each letter
				lyricCopyGlyph(renderer, font, g.text, mid, x-2, gy, scaleG)
				lyricCopyGlyph(renderer, font, g.text, mid, x+2, gy, scaleG)
			case 5: // Prism Type: letters pop with their own band
				scaleG *= 1 + 0.14*viz.pulse*lyricBandAt(idx)
			}
			// A one-pixel shadow keeps a letter readable where the backdrop is
			// at its brightest; on the dark part of the canvas it vanishes.
			lyricCopyGlyph(renderer, font, g.text, bg, x+1, gy+1, scaleG)
			lyricCopyGlyph(renderer, font, g.text, col, x, gy, scaleG)
		}
	}
}

// lyricBandAt is the analysis band under the i-th letter, for the stages that
// give each letter its own motion (0..1).
func lyricBandAt(i int) float64 {
	if vizBands <= 0 {
		return 0
	}
	b := (i * 3) % vizBands
	return viz.bands[b]
}

// ──────────────────────────────────────────────────────────────────────
// Backdrops
// ──────────────────────────────────────────────────────────────────────

// lyricDimTypeBand darkens the strips the words are set in. It works on the
// canvas, not over the screen, so the falloff is made of the picture's own four
// shades and has no rectangle edge; the type is drawn after the upload, so the
// dimming never touches the letters themselves.
func lyricDimTypeBand(c *vizCanvas) {
	type band struct{ center, half, ramp, depth float64 }
	bands := [2]band{
		{center: 0.40, half: 0.22, ramp: 0.08, depth: 0.30}, // the words
		{center: 0.74, half: 0.06, ramp: 0.05, depth: 0.42}, // the next line
	}
	for y := 0; y < c.h; y++ {
		fy := float64(y) / float64(c.h)
		k := 1.0
		for _, b := range bands {
			f := math.Abs(fy - b.center)
			var kb float64
			switch {
			case f <= b.half:
				kb = b.depth
			case f >= b.half+b.ramp:
				continue
			default:
				kb = b.depth + (1-b.depth)*((f-b.half)/b.ramp)
			}
			if kb < k {
				k = kb
			}
		}
		if k >= 1 {
			continue
		}
		row := y * c.w
		for x := 0; x < c.w; x++ {
			c.pix[row+x] = uint8(float64(c.pix[row+x]) * k)
		}
	}
}

// lyricBackdrop paints a stage's picture into the brightness canvas. withType
// is whether type will be drawn over it, which is when the bands behind the
// words are dimmed.
func lyricBackdrop(c *vizCanvas, style int, withType bool) {
	if c == nil {
		return
	}
	switch style {
	case 0:
		lyricBackdropAurora(c)
	case 1:
		lyricBackdropKaraoke(c)
	case 2:
		lyricBackdropChoir(c)
	case 3:
		lyricBackdropHolo(c)
	case 4:
		lyricBackdropBloom(c)
	case 5:
		lyricBackdropPrism(c)
	default:
		lyricBackdropAurora(c)
	}
	if withType {
		lyricDimTypeBand(c)
	}
}

// lyricBand is a band's energy, clamped to the table.
func lyricBand(b int) float64 {
	if b < 0 {
		b = 0
	}
	if b >= vizBands {
		b = vizBands - 1
	}
	return viz.bands[b]
}

// lyricHash and lyricFrac are the stage's deterministic noise: the same index
// and time always give the same value, so nothing flickers between frames or
// between runs (and the tests can predict it).
func lyricHash(n uint32) uint32 {
	n ^= n >> 16
	n *= 0x7feb352d
	n ^= n >> 15
	n *= 0x846ca68b
	n ^= n >> 16
	return n
}

func lyricFrac(n uint32) float64 { return float64(lyricHash(n)&0xffff) / 65535 }

// lyricCircle paints a one-pixel ring brighter than what is under it.
func lyricCircle(c *vizCanvas, cx, cy, r float64, v uint8) {
	if r < 1 {
		return
	}
	steps := int(r * 6)
	if steps < 24 {
		steps = 24
	}
	for k := 0; k < steps; k++ {
		a := 2 * math.Pi * float64(k) / float64(steps)
		c.plot(int(cx+r*math.Cos(a)), int(cy+r*math.Sin(a)), v)
	}
}

// lyricArc paints a ring segment from a0 to a1 radians, two pixels deep: the
// canvas is only as tall as the stage's shape, so a single-pixel arc turns into
// a dashed line once it is scaled up.
func lyricArc(c *vizCanvas, cx, cy, r, a0, a1 float64, v uint8) {
	if r < 1 || a1 <= a0 {
		return
	}
	steps := int((a1 - a0) * r / 2)
	if steps < 6 {
		steps = 6
	}
	for k := 0; k <= steps; k++ {
		a := a0 + (a1-a0)*float64(k)/float64(steps)
		a2 := a0 + (a1-a0)*float64(k+1)/float64(steps)
		c.line(int(cx+r*math.Cos(a)), int(cy+r*math.Sin(a)),
			int(cx+(r+1)*math.Cos(a2)), int(cy+(r+1)*math.Sin(a2)), v)
	}
}

// lyricRay is a line from the origin that is three pixels wide at its base and
// tapers: a spectrum spoke, not a hairline.
func lyricRay(c *vizCanvas, cx, cy, r, ang float64, v uint8) {
	steps := int(r) / 3
	if steps < 4 {
		steps = 4
	}
	x, y := cx, cy
	for k := 1; k <= steps; k++ {
		t := float64(k) / float64(steps)
		nx := cx + r*t*math.Cos(ang)
		ny := cy + r*t*math.Sin(ang)
		thin := uint8(float64(v) * (1 - 0.35*t))
		c.line(int(x), int(y), int(nx), int(ny), thin)
		c.plot(int(nx), int(ny)+1, thin)
		x, y = nx, ny
	}
}

// lyricScanlines dims every third row: the LCD look the other styles get from
// their own drawing.
func lyricScanlines(c *vizCanvas) {
	for y := 0; y < c.h; y += 3 {
		row := y * c.w
		for x := 0; x < c.w; x++ {
			if v := c.pix[row+x]; v > 14 {
				c.pix[row+x] = v - v/6
			}
		}
	}
}

// lyricVignette darkens the corners so the type in the middle has a light to
// stand in.
func lyricVignette(c *vizCanvas) {
	fx, fy := float64(c.w)/2, float64(c.h)/2
	for y := 0; y < c.h; y++ {
		dy := (float64(y) - fy) / fy
		row := y * c.w
		for x := 0; x < c.w; x++ {
			dx := (float64(x) - fx) / fx
			d := dx*dx + dy*dy
			if d < 1.05 {
				continue
			}
			c.pix[row+x] = uint8(float64(c.pix[row+x]) * 0.45)
		}
	}
}

// 1. Aurora Script: curtains of light over a still horizon, with a star field
// that answers the treble and a horizon that breathes with the bass.
func lyricBackdropAurora(c *vizCanvas) {
	w, h := c.w, c.h
	c.fade(0.88, 1, 0)
	// Curtains: bands of light leaning across the top, each with a bright hem
	// where it meets the air. Three curtains drift at different speeds.
	for x := 0; x < w; x++ {
		band := lyricBand(x * vizBands / maxInt(w, 1))
		for k := 0; k < 3; k++ {
			phase := viz.t*(0.55+0.15*float64(k)) + float64(k)*2.1
			base := float64(h)*0.46 + math.Sin(float64(x)*0.018+phase)*float64(h)*0.07
			amp := float64(h) * (0.14 + 0.42*band) * (1 + 0.35*viz.pulse)
			amp *= 0.65 + 0.35*math.Sin(float64(x)*0.045+phase*1.7)
			for y := 0; y < int(amp); y++ {
				f := float64(y) / amp
				c.plot(x, int(base)-y, uint8(20+215*(1-f)*(1-f)))
			}
			if band > 0.22 {
				c.plot(x, int(base), 240)
			}
		}
	}
	for i := 0; i < 70; i++ {
		sx := int(lyricFrac(uint32(i)*7+1) * float64(w))
		sy := int(lyricFrac(uint32(i)*13+5) * float64(h) * 0.42)
		tw := 0.35 + 0.65*math.Abs(math.Sin(viz.t*(0.7+lyricFrac(uint32(i))*1.6)+float64(i)))
		c.plot(sx, sy, uint8(70+150*tw*(0.4+viz.treble)))
	}
	hy := int(float64(h) * 0.91)
	for y := hy - 1; y <= hy+1; y++ {
		c.fillRect(0, y, w, y+1, uint8(45+130*viz.bass))
	}
	lyricVignette(c)
}

// 2. Neon Karaoke: a synthwave floor, a horizon on the beat, and a slatted sun
// sitting on it. The karaoke fill itself is the type layer's job.
func lyricBackdropKaraoke(c *vizCanvas) {
	w, h := c.w, c.h
	c.fade(0.84, 1, 0)
	horizon := int(float64(h) * 0.88)
	// The sun sits high, above the line, so the words are never read off its
	// face; its slats turn with the treble.
	cx, cy, r := float64(w)/2, float64(h)*0.18, float64(h)*0.15
	c.disc(cx, cy, r, 95)
	for y := 0; y < int(r); y += 6 {
		if lyricFrac(uint32(y)+uint32(viz.t*3)) > 0.75 {
			continue
		}
		c.fillRect(int(cx-r*0.92), int(cy)+y, int(cx+r*0.92), int(cy)+y+2, 6)
	}
	// The floor: a few receding lines and the spokes that join them.
	for k := 0; k < 7; k++ {
		z := math.Mod(float64(k)/7+viz.t*0.06*(0.4+viz.bass), 1)
		y := horizon + int(float64(h-horizon)*z*z)
		c.line(0, y, w-1, y, uint8(26+110*z))
	}
	for k := 0; k <= 10; k++ {
		xb := int(float64(w) * float64(k) / 10)
		c.line(w/2, horizon, xb, h-1, 30)
	}
	// The neon horizon itself: one bright line with a glow that follows the bass.
	for y := horizon - 2; y <= horizon+1; y++ {
		v := uint8(40 + 120*viz.bass)
		if y == horizon {
			v = 250
		}
		c.fillRect(0, y, w, y+1, v)
	}
	lyricScanlines(c)
	lyricVignette(c)
}

// 3. Particle Choir: one column per band, each lifting particles that rise and
// fade with the band's own energy.
func lyricBackdropChoir(c *vizCanvas) {
	w, h := c.w, c.h
	c.fade(0.90, 1, 0)
	for b := 0; b < vizBands; b++ {
		band := lyricBand(b)
		if band < 0.10 {
			continue
		}
		x0 := float64(w) * (float64(b) + 0.5) / float64(vizBands)
		n := 1 + int(band*3)
		for k := 0; k < n; k++ {
			seed := uint32(b)*97 + uint32(k)*13
			spd := 0.22 + 0.50*lyricFrac(seed)
			y := math.Mod(lyricFrac(seed+3)+viz.t*spd, 1.0)
			// The choir stands at the bottom of the stage; its voices rise
			// into the lower two thirds and fade as they go.
			yy := float64(h) * (1 - y*0.70)
			xx := x0 + math.Sin(viz.t*1.7+float64(seed))*float64(w)*0.008
			// A voice brightens as it rises, so the bottom of the stage is not a
			// solid bar of light.
			c.disc(xx, yy, 0.7+band*1.4, uint8(40+180*band*y))
		}
		if band > 0.20 {
			c.fillRect(int(x0)-1, h-2, int(x0)+2, h, uint8(50+140*band))
		}
		// A column of breath behind the voices: what makes it a choir rather
		// than rain, and what fills the stage under the words.
		if band > 0.35 {
			top := int(float64(h) * (1 - 0.55*band))
			for y := top; y < h; y++ {
				f := float64(y-top) / float64(h-top+1)
				c.plot(int(x0), y, uint8(18+70*band*f))
			}
		}
	}
	for i := 0; i < 40; i++ {
		x := int(lyricFrac(uint32(i)*31+7) * float64(w))
		y := int(math.Mod(lyricFrac(uint32(i)*17+2)*float64(h)+viz.t*float64(4+i%5), float64(h)))
		c.plot(x, y, uint8(30+110*viz.treble))
	}
	lyricScanlines(c)
}

// 4. Holo Grid: a sonar ring on every beat, a grid scrolling under it, and the
// scanline tear the beat also causes (the shifted rows are a copy of the frame,
// so the tear is per frame and never accumulates).
func lyricBackdropHolo(c *vizCanvas) {
	w, h := c.w, c.h
	c.fade(0.78, 1, 0)
	if viz.pulse > 0.02 {
		lyricCircle(c, float64(w)/2, float64(h)*0.42,
			float64(h)*(0.62-0.44*viz.pulse), uint8(50+200*viz.pulse))
	}
	for k := 0; k < 12; k++ {
		z := math.Mod(float64(k)/12+viz.t*0.10, 1)
		y := int(z * z * float64(h))
		c.line(0, y, w-1, y, uint8(20+70*z))
	}
	for k := 0; k <= 16; k++ {
		x := int(float64(w) * float64(k) / 16)
		c.line(x, 0, x, h-1, 16)
	}
	if viz.pulse > 0.45 {
		if len(lyricDraw.shift) < w {
			lyricDraw.shift = make([]uint8, w)
		}
		for y := 0; y < h; y++ {
			sh := lyricGlitchShift(int32(y), viz.t)
			if sh == 0 {
				continue
			}
			row := y * c.w
			copy(lyricDraw.shift[:w], c.pix[row:row+w])
			for x := 0; x < w; x++ {
				sx := x + int(sh)
				if sx < 0 || sx >= w {
					continue
				}
				if v := lyricDraw.shift[sx]; v > c.pix[row+x] {
					c.pix[row+x] = v
				}
			}
		}
	}
	sweep := int(math.Mod(viz.t*0.35, 1.0) * float64(h))
	for y := sweep; y < sweep+6 && y < h; y++ {
		row := y * c.w
		for x := 0; x < w; x++ {
			if v := c.pix[row+x]; v < 230 {
				c.pix[row+x] = v + 25
			}
		}
	}
	lyricScanlines(c)
}

// 5. Vapor Bloom: a spectrum bloom around a point below the type, breathing
// with the beat, over drifting dust.
func lyricBackdropBloom(c *vizCanvas) {
	w, h := c.w, c.h
	c.fade(0.87, 1, 0)
	// The bloom rises from below the stage, so its fan of rays crosses the
	// words from underneath instead of sitting behind them.
	cx, cy := float64(w)/2, float64(h)*1.02
	for b := 0; b < vizBands; b++ {
		band := lyricBand(b)
		ang := math.Pi + math.Pi*(float64(b)+0.5)/float64(vizBands)
		r := float64(h) * (0.16 + 0.62*band)
		lyricRay(c, cx, cy, r, ang, uint8(60+195*band))
	}
	// The core the rays come out of: one disc and a ring, both breathing.
	r := float64(h) * 0.10 * (1 + 0.25*viz.pulse)
	c.disc(cx, cy, r, uint8(120+120*viz.energy))
	lyricCircle(c, cx, cy, r*1.5, uint8(80+120*viz.energy))
	for i := 0; i < 50; i++ {
		x := int(lyricFrac(uint32(i)*19+3) * float64(w))
		y := int(math.Mod(lyricFrac(uint32(i)*23+9)*float64(h)+viz.t*(3+float64(i%7)), float64(h)))
		c.plot(x, y, uint8(50+140*viz.treble))
	}
	lyricScanlines(c)
	lyricVignette(c)
}

// 6. Prism Type: the spectrum as arcs, brightest where the music is, with
// sparkles on the treble.
func lyricBackdropPrism(c *vizCanvas) {
	w, h := c.w, c.h
	c.fade(0.86, 1, 0)
	cx, cy := float64(w)/2, float64(h)*1.10
	for b := 0; b < vizBands; b++ {
		band := lyricBand(b)
		r := float64(h) * (0.26 + 0.52*band)
		a := math.Pi + math.Pi*float64(b)/float64(vizBands)
		step := math.Pi / float64(vizBands)
		lyricArc(c, cx, cy, r, a, a+step, uint8(40+215*band))
		if band > 0.35 {
			lyricArc(c, cx, cy, r*0.86, a, a+step, uint8(40+150*band))
		}
	}
	for i := 0; i < 60; i++ {
		if lyricFrac(uint32(i)*11+1) > 0.25+viz.treble {
			continue
		}
		x := int(lyricFrac(uint32(i)*29+4) * float64(w))
		y := int(lyricFrac(uint32(i)*37+8) * float64(h) * 0.55)
		c.plot(x, y, uint8(90+165*math.Abs(math.Sin(viz.t+float64(i)))))
	}
	lyricScanlines(c)
}

// maxInt is the larger of two ints (the backdrop indexes bands by column).
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
