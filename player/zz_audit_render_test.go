package main

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// Scratch audit harness: renders HTML files through the browser page path and
// dumps the layout geometry. Not committed.
type auditRowDump struct {
	Index int     `json:"index"`
	Y     int32   `json:"y"`
	Text  string  `json:"text"`
	Runs  int     `json:"runs"`
	Kinds string  `json:"kinds,omitempty"`
}

type auditRectDump struct {
	X, Y, W, H int32  `json:"-"`
	XYWH       [4]int32 `json:"xywh"`
	Stroke     bool   `json:"stroke,omitempty"`
	Thickness  int32  `json:"thickness,omitempty"`
	Fill       bool   `json:"bgfill,omitempty"`
	BorderStyle int   `json:"borderstyle,omitempty"`
	BoxID      int    `json:"boxid,omitempty"`
	Radius     int32  `json:"radius,omitempty"`
	Z          int    `json:"z,omitempty"`
	IsBorder   bool   `json:"isborder,omitempty"`
	Shadow     bool   `json:"shadow,omitempty"`
	Gradient   bool   `json:"gradient,omitempty"`
	Color      string `json:"color,omitempty"`
}

type auditBgDump struct {
	XYWH        [4]int32 `json:"xywh"`
	BoxID       int      `json:"boxid,omitempty"`
	Radius      int32    `json:"radius,omitempty"`
	Z           int      `json:"z,omitempty"`
	Shadow      bool     `json:"shadow,omitempty"`
	InsetShadow bool     `json:"insetshadow,omitempty"`
	Gradient    bool     `json:"gradient,omitempty"`
	Image       bool     `json:"image,omitempty"`
	Color       string   `json:"color,omitempty"`
}

type auditFloatDump struct {
	Z     int    `json:"z"`
	X     int32  `json:"x"`
	Y     int32  `json:"y"`
	W     int32  `json:"w,omitempty"`
	H     int32  `json:"h,omitempty"`
	Pin   uint8  `json:"pin,omitempty"`
	Top   int32  `json:"top,omitempty"`
	Rows  int    `json:"rows"`
	Rects int    `json:"rects"`
	Box   [4]int32 `json:"box"`
	Layer int    `json:"layer,omitempty"`
	Root  int    `json:"root,omitempty"`
	Lift  bool   `json:"lift,omitempty"`
	Group bool   `json:"group,omitempty"`
	Nested bool  `json:"nested,omitempty"`
	Text  string `json:"text,omitempty"`
}

type auditBlockDump struct {
	Index     int     `json:"index"`
	Text      string  `json:"text"`
	BoxID     int     `json:"boxid,omitempty"`
	OwnsBox   bool    `json:"ownsbox,omitempty"`
	BoxOwner  int     `json:"boxowner,omitempty"`
	Float     bool    `json:"float,omitempty"`
	Layer     int     `json:"layer,omitempty"`
	Display   int     `json:"display,omitempty"`
	Position  int     `json:"position,omitempty"`
	Hidden    bool    `json:"hidden,omitempty"`
	DisplayInline bool `json:"inline,omitempty"`
	DisplayInlineBlock bool `json:"inlineblock,omitempty"`
	MarginTop float64 `json:"mt,omitempty"`
	MarginBot float64 `json:"mb,omitempty"`
	Width     float64 `json:"w,omitempty"`
	Height    float64 `json:"h,omitempty"`
	FlexGroup int     `json:"flexgroup,omitempty"`
	FlexItem  int     `json:"flexitem,omitempty"`
	GridCols  int     `json:"gridcols,omitempty"`
	Bg        bool    `json:"bg,omitempty"`
	Border    bool    `json:"border,omitempty"`
}

type auditDump struct {
	Width       int32             `json:"width"`
	RowH        int32             `json:"rowH"`
	BaseSize    float64           `json:"baseSize"`
	Height      int32             `json:"height"`
	PaintBottom int32             `json:"paintBottom"`
	RowCount    int               `json:"rowCount"`
	Rows        []auditRowDump    `json:"rows"`
	Rects       []auditRectDump   `json:"rects"`
	Backgrounds []auditBgDump     `json:"backgrounds"`
	Floats      []auditFloatDump  `json:"floats"`
	Blocks      []auditBlockDump  `json:"blocks"`
}

func auditColor(c sdl.Color) string {
	return "#" + strconv.Itoa(int(c.R)) + "," + strconv.Itoa(int(c.G)) + "," + strconv.Itoa(int(c.B)) + "," + strconv.Itoa(int(c.A))
}

func auditDumpLayout(layout *webLayout, doc *webDocument, width int32) auditDump {
	d := auditDump{Width: width, RowH: layout.RowH, BaseSize: layout.BaseSize, Height: layout.Height, PaintBottom: layout.PaintBottom}
	d.RowCount = len(layout.Rows)
	for i, row := range layout.Rows {
		var sb strings.Builder
		var kinds []string
		for _, run := range row.Runs {
			sb.WriteString(run.Text)
			if run.Control != nil {
				kinds = append(kinds, run.Control.Kind)
			}
		}
		d.Rows = append(d.Rows, auditRowDump{Index: i, Y: row.Y, Text: sb.String(), Runs: len(row.Runs), Kinds: strings.Join(kinds, ",")})
	}
	for _, r := range layout.Rects {
		d.Rects = append(d.Rects, auditRectDump{
			XYWH: [4]int32{r.Rect.X, r.Rect.Y, r.Rect.W, r.Rect.H},
			Stroke: r.Stroke, Thickness: r.Thickness, Fill: r.BackgroundFill, BorderStyle: r.BorderStyle,
			BoxID: r.BoxID, Radius: r.Radius, Z: r.Z, IsBorder: r.IsBorder, Shadow: r.Shadow, Gradient: r.HasGradient,
			Color: auditColor(r.Color),
		})
	}
	for _, b := range layout.Backgrounds {
		d.Backgrounds = append(d.Backgrounds, auditBgDump{
			XYWH: [4]int32{b.Rect.X, b.Rect.Y, b.Rect.W, b.Rect.H}, BoxID: b.BoxID, Radius: b.Radius, Z: b.Z,
			Shadow: b.Shadow, InsetShadow: b.InsetShadow, Gradient: b.HasGradient, Image: b.Image != "", Color: auditColor(b.Color),
		})
	}
	for _, f := range layout.Floats {
		var sb strings.Builder
		for _, r := range f.Rows {
			for _, run := range r.Runs {
				sb.WriteString(run.Text)
			}
		}
		text := sb.String()
		if len(text) > 40 {
			text = text[:40]
		}
		d.Floats = append(d.Floats, auditFloatDump{
			Z: f.Z, X: f.X, Y: f.Y, W: f.W, H: f.H, Pin: f.Pin, Top: f.Top, Rows: len(f.Rows), Rects: len(f.Rects),
			Box: [4]int32{f.Box.X, f.Box.Y, f.Box.W, f.Box.H}, Layer: f.Layer, Root: f.Root, Lift: f.Lift, Group: f.Group, Nested: f.Nested, Text: text,
		})
	}
	if doc != nil {
		for i, b := range doc.Blocks {
			var sb strings.Builder
			for _, run := range b.Runs {
				sb.WriteString(run.Text)
			}
			text := strings.TrimSpace(sb.String())
			if len(text) > 60 {
				text = text[:60]
			}
			d.Blocks = append(d.Blocks, auditBlockDump{
				Index: i, Text: text, OwnsBox: b.OwnsBox, BoxOwner: b.BoxOwner, Float: b.Float, Layer: b.Layer,
				Display: b.Style.Display, Position: b.Style.Position, Hidden: b.Style.Hidden,
				DisplayInline: b.Style.DisplayInline, DisplayInlineBlock: b.Style.DisplayInlineBlock,
				MarginTop: b.MarginTop, MarginBot: b.MarginBot, Width: b.Width, Height: b.Style.Height,
				FlexGroup: b.FlexGroup, FlexItem: b.FlexItem, GridCols: b.GridCols, Bg: b.HasBg || b.Style.HasBg, Border: b.BoxBorder,
			})
		}
	}
	return d
}

func auditRenderOne(t *testing.T, renderer *sdl.Renderer, surface *sdl.Surface, htmlPath, outBase string, w, hgt int32, start int) {
	raw, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read html %s: %v", htmlPath, err)
	}
	doc := parseWebPage(string(raw), "", "https://audit.jukahub.test/")
	if doc == nil {
		t.Fatalf("%s: parseWebPage returned nil", htmlPath)
	}
	fetchWebImages(doc)
	config := &Config{}
	elem := Element{
		Font:   "body",
		Width:  StringOrInt(strconv.Itoa(int(w))),
		Height: StringOrInt(strconv.Itoa(int(hgt))),
	}
	variable := "audit_browser"
	elem.Variable = variable
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	layout := browserPageLayout(config, elem)
	if layout == nil || len(layout.Rows) == 0 {
		t.Fatalf("%s: no layout (blocks=%d)", htmlPath, len(doc.Blocks))
	}
	t.Logf("%s: rows=%d rowH=%d height=%d paintBottom=%d rects=%d bg=%d floats=%d blocks=%d",
		filepath.Base(htmlPath), len(layout.Rows), layout.RowH, layout.Height, layout.PaintBottom,
		len(layout.Rects), len(layout.Backgrounds), len(layout.Floats), len(doc.Blocks))

	if outBase != "" {
		dump := auditDumpLayout(layout, doc, w-14)
		if data, err := json.MarshalIndent(dump, "", " "); err == nil {
			_ = os.WriteFile(outBase+".json", data, 0o644)
		}
	}

	GetTextCache().Clear()
	clearThumbnailCache()
	defer func() {
		GetTextCache().Clear()
		clearThumbnailCache()
	}()

	renderer.SetDrawColor(255, 255, 255, 255)
	renderer.Clear()
	rect := sdl.Rect{X: 7, Y: 0, W: w - 14, H: hgt}
	drawWebDocument(renderer, config, doc, layout, rect, start)
	renderer.Present()

	conv, err := surface.ConvertFormat(sdl.PIXELFORMAT_ABGR8888, 0)
	if err != nil || conv == nil {
		t.Fatalf("convert: %v", err)
	}
	defer conv.Free()
	sw, sh, pitch := int(conv.W), int(conv.H), int(conv.Pitch)
	src := conv.Pixels()
	img := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	for y := 0; y < sh; y++ {
		copy(img.Pix[y*img.Stride:y*img.Stride+sw*4], src[y*pitch:y*pitch+sw*4])
	}
	if outBase != "" {
		f, err := os.Create(outBase + ".png")
		if err != nil {
			t.Fatalf("create out: %v", err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("encode: %v", err)
		}
		f.Close()
		t.Logf("wrote %s.png (%dx%d)", outBase, sw, sh)
	}
}

func TestAuditRender(t *testing.T) {
	htmlPath := os.Getenv("AUDIT_HTML")
	htmlDir := os.Getenv("AUDIT_DIR")
	if htmlPath == "" && htmlDir == "" {
		t.Skip("AUDIT_HTML/AUDIT_DIR not set")
	}
	outBase := os.Getenv("AUDIT_OUT")
	outDir := os.Getenv("AUDIT_OUTDIR")
	w := int32(1000)
	if v := os.Getenv("AUDIT_W"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			w = int32(n)
		}
	}
	hgt := int32(1600)
	if v := os.Getenv("AUDIT_H"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			hgt = int32(n)
		}
	}
	start := 0
	if v := os.Getenv("AUDIT_START"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			start = n
		}
	}
	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("sdl init: %v", err)
	}
	surface, err := sdl.CreateRGBSurface(0, w, hgt, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("surface: %v", err)
	}
	defer surface.Free()
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		t.Fatalf("renderer: %v", err)
	}
	defer renderer.Destroy()

	if htmlDir != "" {
		entries, err := os.ReadDir(htmlDir)
		if err != nil {
			t.Fatalf("read dir: %v", err)
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".html") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			base := strings.TrimSuffix(name, ".html")
			ob := ""
			if outDir != "" {
				ob = filepath.Join(outDir, base)
			} else if outBase != "" {
				ob = outBase + "-" + base
			}
			auditRenderOne(t, renderer, surface, filepath.Join(htmlDir, name), ob, w, hgt, start)
		}
		return
	}
	auditRenderOne(t, renderer, surface, htmlPath, outBase, w, hgt, start)
}
