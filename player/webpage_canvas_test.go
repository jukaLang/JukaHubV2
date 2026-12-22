
package main

// webpage_canvas_test.go — headless render tests for script-drawn <canvas> 2D
// content. Each test runs the page's scripts through the DOM pass
// (webJSRunPage), renders the serialized page through the browser's software
// renderer (newHeadlessBrowser), then inspects both the canvas bitmap inside
// the serialized data-jh-canvas PNG and the final page raster.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/url"
	"strings"
	"testing"
)

func headlessCanvasRun(t *testing.T, name, html string) (string, *image.NRGBA) {
	t.Helper()
	base, err := url.Parse("https://canvas.jukahub.test/" + name)
	if err != nil {
		t.Fatalf("%s: parse base URL: %v", name, err)
	}
	res := webJSRunPage(html, base)
	if res.Reason != "" {
		t.Logf("%s: script pass reason: %q", name, res.Reason)
	}
	if !strings.Contains(res.HTML, "data-jh-canvas=") {
		t.Logf("%s: serialized page has no data-jh-canvas attribute", name)
	}
	h := newHeadlessBrowser(t)
	h.load(name, res.HTML)
	raster := h.rasterize(name)
	return res.HTML, raster
}

// headlessCanvasPNG decodes the nth data-jh-canvas PNG in the serialized page.
func headlessCanvasPNG(t *testing.T, serialized string, nth int) *image.NRGBA {
	t.Helper()
	const marker = "data-jh-canvas=\"data:image/png;base64,"
	from := 0
	idx := -1
	for i := 0; i <= nth; i++ {
		j := strings.Index(serialized[from:], marker)
		if j < 0 {
			t.Fatalf("serialized page has canvas #%d missing (searched from %d, len=%d)", i, from, len(serialized))
		}
		idx = from + j
		from = idx + len(marker)
	}
	start := idx + len(marker)
	end := strings.IndexByte(serialized[start:], '"')
	if end < 0 {
		t.Fatalf("unterminated data-jh-canvas attribute")
	}
	b64 := serialized[start : start+end]
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("decode canvas base64: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode canvas PNG: %v", err)
	}
	out := image.NewNRGBA(image.Rect(0, 0, decoded.Bounds().Dx(), decoded.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	return out
}

func headlessColorAt(img *image.NRGBA, x, y int) color.NRGBA {
	return img.NRGBAAt(x, y)
}

func headlessIsNear(c color.NRGBA, r, g, b, a uint8, tol int) bool {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(c.R, r) <= tol && d(c.G, g) <= tol && d(c.B, b) <= tol && d(c.A, a) <= tol
}

// headlessCountNear counts pixels of the final raster within tolerance of a colour.
func canvasCountNear(img *image.NRGBA, r, g, b uint8, tol int) int {
	n := 0
	bnd := img.Bounds()
	for y := bnd.Min.Y; y < bnd.Max.Y; y++ {
		for x := bnd.Min.X; x < bnd.Max.X; x++ {
			if headlessIsNear(img.NRGBAAt(x, y), r, g, b, 255, tol) {
				n++
			}
		}
	}
	return n
}

// headlessBoundsNear returns the bounding box in the raster of pixels near a colour.
func canvasBoundsNear(img *image.NRGBA, r, g, b uint8, tol int) (minX, minY, maxX, maxY int, ok bool) {
	minX, minY = 1<<30, 1<<30
	maxX, maxY = -1, -1
	bnd := img.Bounds()
	for y := bnd.Min.Y; y < bnd.Max.Y; y++ {
		for x := bnd.Min.X; x < bnd.Max.X; x++ {
			if !headlessIsNear(img.NRGBAAt(x, y), r, g, b, 255, tol) {
				continue
			}
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
			ok = true
		}
	}
	return
}

// TestBrowserHeadlessCanvasShapesAndPaths draws filled/stroked rects, a
// triangle path, and an arc, and checks both the canvas bitmap and that the
// colours reach the rendered page.
func TestBrowserHeadlessCanvasShapesAndPaths(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="c" width="200" height="100"></canvas>
<script>
var ctx = document.getElementById('c').getContext('2d');
ctx.fillStyle = '#ff0000';
ctx.fillRect(0, 0, 50, 50);
ctx.fillStyle = '#00ff00';
ctx.beginPath();
ctx.moveTo(100, 10);
ctx.lineTo(190, 10);
ctx.lineTo(145, 90);
ctx.closePath();
ctx.fill();
ctx.strokeStyle = '#0000ff';
ctx.lineWidth = 8;
ctx.strokeRect(10, 60, 60, 30);
ctx.fillStyle = '#ffff00';
ctx.beginPath();
ctx.arc(160, 70, 20, 0, Math.PI * 2);
ctx.fill();
</script>
</body>`
	serialized, raster := headlessCanvasRun(t, "canvasshapes", html)
	bm := headlessCanvasPNG(t, serialized, 0)
	if bm.Bounds().Dx() != 200 || bm.Bounds().Dy() != 100 {
		t.Fatalf("canvas bitmap is %v, want 200x100", bm.Bounds())
	}
	if c := headlessColorAt(bm, 25, 25); !headlessIsNear(c, 255, 0, 0, 255, 12) {
		t.Fatalf("fillRect not red at (25,25): %v", c)
	}
	if c := headlessColorAt(bm, 85, 90); c.A > 8 {
		t.Fatalf("pixel outside every shape at (85,90) is not transparent: %v", c)
	}
	if c := headlessColorAt(bm, 145, 35); !headlessIsNear(c, 0, 255, 0, 255, 12) {
		t.Fatalf("triangle path fill not green at (145,35): %v", c)
	}
	if c := headlessColorAt(bm, 10, 75); !headlessIsNear(c, 0, 0, 255, 255, 20) {
		t.Fatalf("strokeRect not blue at left edge (10,75): %v", c)
	}
	if c := headlessColorAt(bm, 160, 70); !headlessIsNear(c, 255, 255, 0, 255, 12) {
		t.Fatalf("arc fill not yellow at (160,70): %v", c)
	}
	if c := headlessColorAt(bm, 185, 90); c.A > 8 {
		t.Fatalf("arc painted outside its radius at (185,90): %v", c)
	}
	for _, want := range [][3]uint8{{255, 0, 0}, {0, 255, 0}, {0, 0, 255}, {255, 255, 0}} {
		if n := canvasCountNear(raster, want[0], want[1], want[2], 12); n < 200 {
			t.Fatalf("colour %v appears in rendered page only %d times", want, n)
		}
	}
}

// TestBrowserHeadlessCanvasGradientsAndAlpha checks linear and radial
// gradients and a globalAlpha fill.
func TestBrowserHeadlessCanvasGradientsAndAlpha(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="c" width="200" height="180"></canvas>
<script>
var ctx = document.getElementById('c').getContext('2d');
var g = ctx.createLinearGradient(0, 0, 200, 0);
g.addColorStop(0, '#ff0000');
g.addColorStop(1, '#0000ff');
ctx.fillStyle = g;
ctx.fillRect(0, 0, 200, 80);
ctx.globalAlpha = 0.5;
ctx.fillStyle = '#00ff00';
ctx.fillRect(0, 80, 100, 30);
ctx.globalAlpha = 1;
var r = ctx.createRadialGradient(150, 140, 0, 150, 140, 40);
r.addColorStop(0, '#ffffff');
r.addColorStop(1, '#000000');
ctx.fillStyle = r;
ctx.fillRect(100, 90, 100, 90);
</script>
</body>`
	serialized, raster := headlessCanvasRun(t, "canvasgradients", html)
	bm := headlessCanvasPNG(t, serialized, 0)
	left := headlessColorAt(bm, 12, 40)
	mid := headlessColorAt(bm, 100, 40)
	right := headlessColorAt(bm, 188, 40)
	if left.R < 200 || left.B > 70 {
		t.Fatalf("linear gradient left end is not red: %v", left)
	}
	if right.B < 200 || right.R > 70 {
		t.Fatalf("linear gradient right end is not blue: %v", right)
	}
	if mid.R < 80 || mid.B < 80 || mid.R > 190 || mid.B > 190 {
		t.Fatalf("linear gradient middle is not a red/blue blend: %v", mid)
	}
	alpha := headlessColorAt(bm, 30, 95)
	if alpha.G < 200 || alpha.R > 40 || alpha.B > 40 {
		t.Fatalf("alpha rect is not green: %v", alpha)
	}
	if alpha.A < 100 || alpha.A > 155 {
		t.Fatalf("globalAlpha 0.5 rect alpha = %d, want about 128", alpha.A)
	}
	core := headlessColorAt(bm, 150, 140)
	edge := headlessColorAt(bm, 185, 140)
	if core.R < 200 || core.G < 200 || core.B < 200 {
		t.Fatalf("radial gradient centre is not white: %v", core)
	}
	if edge.R > 90 || edge.G > 90 || edge.B > 90 {
		t.Fatalf("radial gradient edge is not dark: %v", edge)
	}
	if n := canvasCountNear(raster, 255, 0, 0, 20); n < 100 {
		t.Fatalf("gradient red not visible in rendered page: %d pixels", n)
	}
}

// TestBrowserHeadlessCanvasText draws filled and stroked text with alignment
// and checks measureText works from the same font.
func TestBrowserHeadlessCanvasText(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="c" width="220" height="150"></canvas>
<div id="m"></div>
<script>
var ctx = document.getElementById('c').getContext('2d');
ctx.fillStyle = '#000000';
ctx.font = 'bold 40px sans-serif';
ctx.textAlign = 'center';
ctx.textBaseline = 'middle';
ctx.fillText('Hg', 110, 45);
ctx.strokeStyle = '#ff0000';
ctx.lineWidth = 2;
ctx.font = '28px sans-serif';
ctx.textAlign = 'left';
ctx.textBaseline = 'alphabetic';
ctx.strokeText('Hi', 15, 115);
var w = ctx.measureText('Hello').width;
document.getElementById('m').textContent = 'MW' + w.toFixed(1) + 'END';
</script>
</body>`
	serialized, raster := headlessCanvasRun(t, "canvastext", html)
	bm := headlessCanvasPNG(t, serialized, 0)
	dark := 0
	for y := 10; y < 90; y++ {
		for x := 40; x < 180; x++ {
			c := headlessColorAt(bm, x, y)
			if c.A > 200 && c.R < 70 && c.G < 70 && c.B < 70 {
				dark++
			}
		}
	}
	if dark < 120 {
		t.Fatalf("fillText drew only %d dark pixels in the text area", dark)
	}
	if c := headlessColorAt(bm, 4, 4); c.A > 8 {
		t.Fatalf("text painted outside its glyphs at (4,4): %v", c)
	}
	if c := headlessColorAt(bm, 180, 130); c.A > 8 {
		t.Fatalf("text painted far from its glyphs at (180,130): %v", c)
	}
	red := 0
	for y := 80; y < 130; y++ {
		for x := 5; x < 110; x++ {
			c := headlessColorAt(bm, x, y)
			if c.A > 150 && c.R > 160 && c.G < 100 && c.B < 100 {
				red++
			}
		}
	}
	if red < 30 {
		t.Fatalf("strokeText drew only %d red pixels", red)
	}
	if n := canvasCountNear(raster, 0, 0, 0, 40); n < 100 {
		t.Fatalf("canvas text not visible in rendered page: %d dark pixels", n)
	}
	if strings.Contains(serialized, "MW0.0END") || !strings.Contains(serialized, "MW") || !strings.Contains(serialized, "END") {
		t.Fatalf("measureText reported zero width (serialized page lacks a positive MW…END measurement)")
	}
}

// TestBrowserHeadlessCanvasDrawImage draws a data-URI image (scaled and
// cropped) and another canvas onto a destination canvas.
func TestBrowserHeadlessCanvasDrawImage(t *testing.T) {
	html := fmt.Sprintf(`<body style="margin:0">
<canvas id="src" width="30" height="30" style="display:none"></canvas>
<canvas id="dst" width="200" height="100"></canvas>
<script>
var sc = document.getElementById('src').getContext('2d');
sc.fillStyle = '#00ff00';
sc.fillRect(0, 0, 30, 30);
var ctx = document.getElementById('dst').getContext('2d');
var img = new Image();
var drew = false;
img.onload = function () {
  ctx.drawImage(img, 0, 0, 40, 40);
  ctx.drawImage(img, 0, 0, 8, 8, 50, 0, 80, 80);
  ctx.drawImage(document.getElementById('src'), 150, 10);
  drew = true;
};
img.src = '%s';
</script>
</body>`, headlessSwatch)
	serialized, raster := headlessCanvasRun(t, "canvasdrawimage", html)
	bm := headlessCanvasPNG(t, serialized, 1)
	if c := headlessColorAt(bm, 20, 20); !headlessIsNear(c, 224, 126, 42, 255, 20) {
		t.Fatalf("scaled drawImage(3 args) not orange at (20,20): %v", c)
	}
	if c := headlessColorAt(bm, 90, 40); !headlessIsNear(c, 224, 126, 42, 255, 20) {
		t.Fatalf("cropped drawImage(9 args) not orange at (90,40): %v", c)
	}
	if c := headlessColorAt(bm, 165, 25); !headlessIsNear(c, 0, 255, 0, 255, 20) {
		t.Fatalf("drawImage(canvas) not green at (165,25): %v", c)
	}
	if c := headlessColorAt(bm, 15, 80); c.A > 8 {
		t.Fatalf("drawImage painted outside its destination at (15,80): %v", c)
	}
	if n := canvasCountNear(raster, 224, 126, 42, 25); n < 200 {
		t.Fatalf("drawn image not visible in rendered page: %d orange pixels", n)
	}
}

// TestBrowserHeadlessCanvasTransformsAndClip checks translate/rotate/scale,
// save/restore, and clip().
func TestBrowserHeadlessCanvasTransformsAndClip(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="c" width="200" height="100"></canvas>
<script>
var ctx = document.getElementById('c').getContext('2d');
ctx.save();
ctx.translate(100, 50);
ctx.rotate(Math.PI / 4);
ctx.fillStyle = '#ff0000';
ctx.fillRect(-20, -20, 40, 40);
ctx.restore();
ctx.save();
ctx.scale(2, 2);
ctx.fillStyle = '#00ff00';
ctx.fillRect(5, 5, 20, 20);
ctx.restore();
ctx.save();
ctx.beginPath();
ctx.rect(100, 60, 50, 30);
ctx.clip();
ctx.fillStyle = '#0000ff';
ctx.fillRect(0, 0, 200, 100);
ctx.restore();
ctx.fillStyle = '#ffff00';
ctx.fillRect(160, 70, 20, 20);
</script>
</body>`
	serialized, raster := headlessCanvasRun(t, "canvastransformclip", html)
	bm := headlessCanvasPNG(t, serialized, 0)
	if c := headlessColorAt(bm, 100, 50); !headlessIsNear(c, 255, 0, 0, 255, 12) {
		t.Fatalf("rotated rect centre not red: %v", c)
	}
	if c := headlessColorAt(bm, 100, 35); !headlessIsNear(c, 255, 0, 0, 255, 12) {
		t.Fatalf("rotated rect upper diamond not red: %v", c)
	}
	if c := headlessColorAt(bm, 62, 50); c.A > 8 {
		t.Fatalf("rotated rect painted outside its rotated bounds at (62,50): %v", c)
	}
	if c := headlessColorAt(bm, 15, 15); !headlessIsNear(c, 0, 255, 0, 255, 12) {
		t.Fatalf("scaled rect not green at (15,15): %v", c)
	}
	if c := headlessColorAt(bm, 55, 15); c.A > 8 {
		t.Fatalf("scaled rect painted outside its scaled bounds at (55,15): %v", c)
	}
	if c := headlessColorAt(bm, 120, 70); !headlessIsNear(c, 0, 0, 255, 255, 12) {
		t.Fatalf("clipped fill not blue inside clip at (120,70): %v", c)
	}
	if c := headlessColorAt(bm, 90, 95); c.A > 8 {
		t.Fatalf("clipped fill leaked outside clip at (90,95): %v", c)
	}
	if c := headlessColorAt(bm, 170, 80); !headlessIsNear(c, 255, 255, 0, 255, 12) {
		t.Fatalf("fill after restore() not yellow at (170,80): %v", c)
	}
	if c := headlessColorAt(bm, 155, 75); c.A > 8 {
		t.Fatalf("draw after restore leaked at (155,75): %v", c)
	}
	if n := canvasCountNear(raster, 0, 0, 255, 20); n < 100 {
		t.Fatalf("clipped blue fill not visible in rendered page: %d pixels", n)
	}
	if n := canvasCountNear(raster, 255, 255, 0, 20); n < 80 {
		t.Fatalf("yellow fill after restore not visible in rendered page: %d pixels", n)
	}
}

// TestBrowserHeadlessCanvasOutsideClipped draws beyond every canvas edge,
// with CSS sizing the box smaller than the bitmap, and checks the page only
// shows the part inside the canvas box.
func TestBrowserHeadlessCanvasOutsideClipped(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="c" width="200" height="100" style="width:100px;height:50px"></canvas>
<script>
var ctx = document.getElementById('c').getContext('2d');
ctx.fillStyle = '#ff0000';
ctx.fillRect(-50, -50, 80, 80);
ctx.fillStyle = '#00ff00';
ctx.fillRect(180, 80, 100, 100);
</script>
</body>`
	serialized, raster := headlessCanvasRun(t, "canvasclippedges", html)
	bm := headlessCanvasPNG(t, serialized, 0)
	if c := headlessColorAt(bm, 10, 10); !headlessIsNear(c, 255, 0, 0, 255, 12) {
		t.Fatalf("negative-coordinate rect missing its visible corner at (10,10): %v", c)
	}
	if c := headlessColorAt(bm, 190, 90); !headlessIsNear(c, 0, 255, 0, 255, 12) {
		t.Fatalf("past-edge rect missing its visible corner at (190,90): %v", c)
	}
	if c := headlessColorAt(bm, 50, 50); c.A > 8 {
		t.Fatalf("outside-the-canvas drawing landed at (50,50): %v", c)
	}
	// The page box is 100x50 CSS px = 150x75 device px: the red corner is at
	// the top-left and the green corner at the bottom-right inside that box,
	// and nothing is drawn past it.
	rx0, ry0, rx1, ry1, rok := canvasBoundsNear(raster, 255, 0, 0, 12)
	gx0, gy0, gx1, gy1, gok := canvasBoundsNear(raster, 0, 255, 0, 12)
	if !rok || !gok {
		t.Fatalf("canvas corners missing from rendered page (red=%v green=%v)", rok, gok)
	}
	if rx1-rx0 > 55 || ry1-ry0 > 55 {
		t.Fatalf("red rect should show only a ~30px corner in the page box, got %dx%d", rx1-rx0+1, ry1-ry0+1)
	}
	if gy1-gy0 > 55 || gx1-gx0 > 55 {
		t.Fatalf("green rect should show only a ~30px corner in the page box, got %dx%d", gx1-gx0+1, gy1-gy0+1)
	}
	if gx1 > rx0+150+2 || gy1 > ry0+75+2 {
		t.Fatalf("canvas drawing spills outside its CSS box: red starts (%d,%d), green ends (%d,%d)", rx0, ry0, gx1, gy1)
	}
	// Nothing red or green anywhere to the right of the box.
	for y := 0; y < raster.Bounds().Dy(); y++ {
		for x := rx0 + 150 + 4; x < raster.Bounds().Dx(); x++ {
			c := raster.NRGBAAt(x, y)
			if (c.R > 200 && c.G < 80 && c.B < 80) || (c.G > 200 && c.R < 80 && c.B < 80) {
				t.Fatalf("canvas colour spilled to (%d,%d) right of the canvas box", x, y)
			}
		}
	}
}

// TestBrowserHeadlessCanvasAnimation draws frame one red, then in a
// requestAnimationFrame redraw snapshots frame one and fills green; a
// setTimeout canvas tests clearRect + later redraw. The saved page must show
// the later frames.
func TestBrowserHeadlessCanvasAnimation(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="c" width="100" height="60"></canvas>
<canvas id="snap" width="100" height="60"></canvas>
<canvas id="t" width="40" height="20"></canvas>
<div id="st">init</div>
<script>
var c = document.getElementById('c');
var ctx = c.getContext('2d');
var snap = document.getElementById('snap').getContext('2d');
var n = 0;
function draw() {
  n++;
  if (n === 1) {
    ctx.fillStyle = '#ff0000';
    ctx.fillRect(0, 0, 100, 60);
    requestAnimationFrame(draw);
    return;
  }
  snap.drawImage(c, 0, 0);
  ctx.fillStyle = '#00ff00';
  ctx.fillRect(0, 0, 100, 60);
  document.getElementById('st').textContent = 'frames' + n;
}
requestAnimationFrame(draw);
var tctx = document.getElementById('t').getContext('2d');
tctx.fillStyle = '#0000ff';
tctx.fillRect(0, 0, 40, 20);
setTimeout(function () {
  tctx.clearRect(0, 0, 40, 20);
  tctx.fillStyle = '#ffff00';
  tctx.fillRect(0, 0, 40, 20);
}, 100);
</script>
</body>`
	serialized, raster := headlessCanvasRun(t, "canvasanimate", html)
	main := headlessCanvasPNG(t, serialized, 0)
	snap := headlessCanvasPNG(t, serialized, 1)
	later := headlessCanvasPNG(t, serialized, 2)
	if c := headlessColorAt(main, 50, 30); !headlessIsNear(c, 0, 255, 0, 255, 12) {
		t.Fatalf("animated canvas final frame is not green: %v", c)
	}
	if c := headlessColorAt(snap, 50, 30); !headlessIsNear(c, 255, 0, 0, 255, 12) {
		t.Fatalf("snapshot of frame one is not red: %v", c)
	}
	if c := headlessColorAt(later, 20, 10); !headlessIsNear(c, 255, 255, 0, 255, 12) {
		t.Fatalf("setTimeout canvas after clearRect + redraw is not yellow: %v", c)
	}
	if !strings.Contains(serialized, "frames2") && !strings.Contains(serialized, "frames3") {
		t.Fatalf("requestAnimationFrame did not run a later frame (status div lacks frames2)")
	}
	if n := canvasCountNear(raster, 0, 255, 0, 20); n < 200 {
		t.Fatalf("final animated frame not visible in rendered page: %d green pixels", n)
	}
	// The green final frame must appear; the red frame only survives in the
	// snapshot canvas (not as the main canvas's final frame).
	if red, green := canvasCountNear(raster, 255, 0, 0, 20), canvasCountNear(raster, 0, 255, 0, 20); red == 0 || green == 0 {
		t.Fatalf("animation frames missing from rendered page (red=%d green=%d)", red, green)
	}
}

// TestBrowserHeadlessCanvasLineDash checks that setLineDash draws real gaps,
// that lineDashOffset moves the pattern, that strokeRect is dashed too, and
// that an odd dash list repeats and survives save/restore.
func TestBrowserHeadlessCanvasLineDash(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="a" width="200" height="40"></canvas>
<canvas id="b" width="200" height="40"></canvas>
<canvas id="c" width="200" height="40"></canvas>
<canvas id="d" width="200" height="40"></canvas>
<script>
function line(id, dash, offset, colour) {
  var ctx = document.getElementById(id).getContext('2d');
  ctx.strokeStyle = colour;
  ctx.lineWidth = 6;
  ctx.setLineDash(dash);
  ctx.lineDashOffset = offset;
  ctx.beginPath();
  ctx.moveTo(0, 20);
  ctx.lineTo(200, 20);
  ctx.stroke();
  return ctx;
}
line('a', [10, 10], 0, '#ff0000');
var b = line('b', [10, 10], 10, '#0000ff');
b.save();
b.setLineDash([2, 2]);
b.lineDashOffset = 5;
b.restore();
var c = document.getElementById('c').getContext('2d');
c.strokeStyle = '#00ff00';
c.lineWidth = 6;
c.setLineDash([10, 10]);
c.strokeRect(10, 5, 60, 30);
var d = line('d', [10], 0, '#ffff00');
if (b.getLineDash().join(',') !== '10,10' || b.lineDashOffset !== 10) {
  d.fillStyle = '#ff00ff';
  d.fillRect(0, 0, 20, 20);
}
</script>
</body>`
	serialized, raster := headlessCanvasRun(t, "canvasdash", html)
	a := headlessCanvasPNG(t, serialized, 0)
	if c := headlessColorAt(a, 5, 20); !headlessIsNear(c, 255, 0, 0, 255, 16) {
		t.Fatalf("dash on-run at (5,20) is not red: %v", c)
	}
	if c := headlessColorAt(a, 15, 20); c.A > 8 {
		t.Fatalf("dash gap at (15,20) is not empty: %v", c)
	}
	if c := headlessColorAt(a, 25, 20); !headlessIsNear(c, 255, 0, 0, 255, 16) {
		t.Fatalf("second dash at (25,20) is not red: %v", c)
	}
	b := headlessCanvasPNG(t, serialized, 1)
	if c := headlessColorAt(b, 5, 20); c.A > 8 {
		t.Fatalf("offset 10 should start in a gap at (5,20): %v", c)
	}
	if c := headlessColorAt(b, 15, 20); !headlessIsNear(c, 0, 0, 255, 255, 16) {
		t.Fatalf("offset 10 dash at (15,20) is not blue: %v", c)
	}
	cb := headlessCanvasPNG(t, serialized, 2)
	if c := headlessColorAt(cb, 14, 5); !headlessIsNear(c, 0, 255, 0, 255, 16) {
		t.Fatalf("dashed strokeRect top edge at (14,5) is not green: %v", c)
	}
	if c := headlessColorAt(cb, 25, 5); c.A > 8 {
		t.Fatalf("dashed strokeRect gap at (25,5) is not empty: %v", c)
	}
	d := headlessCanvasPNG(t, serialized, 3)
	if c := headlessColorAt(d, 5, 20); !headlessIsNear(c, 255, 255, 0, 255, 16) {
		t.Fatalf("odd dash list [10] should dash, (5,20) is not yellow: %v", c)
	}
	if c := headlessColorAt(d, 15, 20); c.A > 8 {
		t.Fatalf("odd dash list [10] should gap at (15,20): %v", c)
	}
	if n := canvasCountNear(d, 255, 0, 255, 16); n != 0 {
		t.Fatalf("getLineDash or save/restore lost the dash pattern (%d marker pixels)", n)
	}
	if n := canvasCountNear(raster, 255, 0, 0, 16); n < 300 {
		t.Fatalf("dashed line red pixels in rendered page: %d", n)
	}
}

// TestBrowserHeadlessCanvasUnsupportedCallsGraceful calls methods and
// properties the 2D surface does not implement and checks the rest of the
// script still draws.
func TestBrowserHeadlessCanvasUnsupportedCallsGraceful(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="c" width="120" height="40"></canvas>
<canvas id="g" width="40" height="40"></canvas>
<div id="err"></div>
<script>
try {
  var ctx = document.getElementById('c').getContext('2d');
  var pat = ctx.createPattern(document.createElement('img'), 'repeat');
  ctx.fillStyle = pat;
  ctx.fillRect(40, 0, 20, 20);
  ctx.setLineDash([4, 2]);
  ctx.getLineDash();
  ctx.fillStyle = ctx.createConicGradient(0, 0, 0);
  ctx.fillRect(0, 20, 10, 10);
  ctx.lineDashOffset = 3;
  ctx.shadowBlur = 8;
  ctx.shadowColor = '#000';
  ctx.filter = 'blur(3px)';
  ctx.imageSmoothingEnabled = false;
  ctx.isPointInPath(1, 1);
  ctx.putImageData({ width: 1, height: 1, data: [] }, 0, 0);
  ctx.getImageData(0, 0, 4, 4);
  ctx.createImageData(2, 2);
  ctx.measureText('abc');
  ctx.fillStyle = '#00ff00';
  ctx.fillRect(0, 0, 20, 20);
  ctx.fillStyle = '#ff0000';
  ctx.fillRect(90, 0, 20, 20);
} catch (e) {
  document.getElementById('err').textContent = 'ERR:' + e;
}
var wg = document.getElementById('g').getContext('webgl');
if (wg === null) {
  var g2 = document.getElementById('g').getContext('2d');
  g2.fillStyle = '#0000ff';
  g2.fillRect(0, 0, 40, 40);
} else {
  document.getElementById('err').textContent = 'ERR:webgl';
}
</script>
</body>`
	serialized, _ := headlessCanvasRun(t, "canvasunsupported", html)
	if strings.Contains(serialized, "ERR:") {
		t.Fatalf("unsupported canvas call broke the script: %s", serialized)
	}
	bm := headlessCanvasPNG(t, serialized, 0)
	if c := headlessColorAt(bm, 10, 10); !headlessIsNear(c, 0, 255, 0, 255, 12) {
		t.Fatalf("script stopped early: green rect after unsupported calls missing at (10,10): %v", c)
	}
	if c := headlessColorAt(bm, 100, 10); !headlessIsNear(c, 255, 0, 0, 255, 12) {
		t.Fatalf("red rect after unsupported calls missing at (100,10): %v", c)
	}
	if c := headlessColorAt(bm, 50, 10); c.A > 8 {
		t.Fatalf("pattern paint should draw nothing, found pixel at (50,10): %v", c)
	}
	webgl := headlessCanvasPNG(t, serialized, 1)
	if c := headlessColorAt(webgl, 20, 20); !headlessIsNear(c, 0, 0, 255, 255, 12) {
		t.Fatalf("2D canvas after null webgl context not blue: %v", c)
	}
}

// TestBrowserHeadlessCanvasNoCanvasUnchanged checks pages without canvas
// drawing behave as before: a plain <canvas> stays a placeholder block and a
// scripted page without canvas carries no canvas data.
func TestBrowserHeadlessCanvasNoCanvasUnchanged(t *testing.T) {
	doc := parseWebPage(`<body><canvas width="120" height="50">fallback text</canvas></body>`, "", "https://canvas.jukahub.test/plain")
	if doc == nil {
		t.Fatal("parseWebPage returned nil for plain canvas page")
	}
	placeholder := false
	for _, b := range doc.Blocks {
		if b.Placeholder {
			placeholder = true
		}
	}
	if !placeholder {
		t.Fatalf("plain <canvas> without script drawing is no longer a placeholder block")
	}
	html := `<body style="margin:0"><div id="x"></div><script>document.getElementById('x').textContent = 'scripted';</script></body>`
	serialized, raster := headlessCanvasRun(t, "canvasnone", html)
	if strings.Contains(serialized, "data-jh-canvas=") {
		t.Fatalf("page without canvas drawing gained a data-jh-canvas attribute")
	}
	if !strings.Contains(serialized, "scripted") {
		t.Fatalf("ordinary scripted page did not keep its script result")
	}
	_ = raster
}

// TestBrowserHeadlessCanvasMatchesDataURI is a direct check that the
// serialized canvas bitmap is a PNG data URI the reader can lay out like an
// image: the canvas block carries an image and is painted inside the page.
func TestBrowserHeadlessCanvasMatchesDataURI(t *testing.T) {
	html := `<body style="margin:0">
<canvas id="c" width="80" height="40"></canvas>
<script>
var c = document.getElementById('c');
var ctx = c.getContext('2d');
ctx.fillStyle = '#ff00ff';
ctx.fillRect(0, 0, 80, 40);
document.title = 'png:' + c.toDataURL('image/png').slice(0, 22);
</script>
</body>`
	serialized, raster := headlessCanvasRun(t, "canvasdatauri", html)
	if !strings.Contains(serialized, "data-jh-canvas=\"data:image/png;base64,") {
		t.Fatalf("serialized canvas lacks its PNG data URI attribute")
	}
	if strings.Contains(serialized, "data:,") {
		t.Fatalf("toDataURL returned the old empty placeholder")
	}
	if n := canvasCountNear(raster, 255, 0, 255, 20); n < 500 {
		t.Fatalf("magenta canvas not painted in rendered page: %d pixels", n)
	}
}
