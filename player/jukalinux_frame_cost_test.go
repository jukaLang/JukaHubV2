package main

import (
	"runtime"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxFrameCostRig is a headless desktop at 640x360 for the per-frame cost
// measurement. It is deliberately smaller than a handheld panel: the cost
// measured is the Go work of a frame, and a smaller surface keeps the software
// renderer quick enough to run many frames.
type jlxFrameCostRig struct {
	renderer *sdl.Renderer
	surface  *sdl.Surface
	cfg      *Config
	frame    func()
}

func newJlxFrameCostRig(tb testing.TB) *jlxFrameCostRig {
	tb.Helper()
	// Setup is not part of a frame: keep it out of the benchmark's allocation
	// totals (the benchmark restarts the timer after this returns).
	if b, ok := tb.(*testing.B); ok {
		b.StopTimer()
		defer b.StartTimer()
	}
	legibleTestInitFonts(tb)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		tb.Fatalf("SDL video: %v", err)
	}
	const w, h = int32(640), int32(360)
	surface, err := sdl.CreateRGBSurface(0, w, h, 32, 0, 0, 0, 0)
	if err != nil {
		tb.Fatalf("surface: %v", err)
	}
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		surface.Free()
		tb.Fatalf("software renderer: %v", err)
	}
	cursorPackClearCache()
	oldW, oldH := screenWidth, screenHeight
	oldPanel := jlxPanelHW
	oldApp, oldUI, oldCursor := appConfig, jlx, vcursor
	screenWidth, screenHeight = w, h
	jlxPanelHW = func() (int32, int32, float64, bool) { return w, h, 0, false }
	jlxMetricsReset()
	appConfig = &Config{}
	jlx = jlxUI{active: true, screen: jlxScreenDesktop, state: jlxState{Taskbar: "bottom"}, paths: jlxPathsFor(tb.TempDir())}
	if err := jlx.paths.ensure(); err != nil {
		tb.Fatalf("paths: %v", err)
	}
	jlxNc.reset()
	jlxNotifyLive.Store(true)
	jlxPointerHide()
	tb.Cleanup(func() {
		jlxWinCloseAll()
		jlxWallpaperRelease()
		jlxNotifyLive.Store(false)
		jlxNc.reset()
		appConfig, jlx, vcursor = oldApp, oldUI, oldCursor
		screenWidth, screenHeight = oldW, oldH
		jlxPanelHW = oldPanel
		jlxMetricsReset()
		cursorPackClearCache()
		_ = renderer.Destroy()
		surface.Free()
	})
	rig := &jlxFrameCostRig{renderer: renderer, surface: surface, cfg: appConfig}
	rig.frame = func() {
		_ = renderer.SetDrawColor(0, 0, 0, 255)
		_ = renderer.Clear()
		jlxRender(renderer, appConfig)
		renderer.Present()
	}
	// One warm frame builds the caches a still desktop reuses (fonts, icon
	// atlas, wallpaper texture and scrim).
	rig.frame()
	rig.frame()
	return rig
}

// BenchmarkJukaLinuxDesktopFrame measures the per-frame cost of the desktop:
// wallpaper, desktop icons, widgets, shelf, top bar and the focus repair.
func BenchmarkJukaLinuxDesktopFrame(b *testing.B) {
	rig := newJlxFrameCostRig(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rig.frame()
	}
}

// allocBytesPerRun reports how many Go heap bytes one call allocates, on
// average over n calls. It is the byte figure the benchmark's B/op shows.
func allocBytesPerRun(n int, fn func()) float64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := 0; i < n; i++ {
		fn()
	}
	runtime.ReadMemStats(&after)
	return float64(after.TotalAlloc-before.TotalAlloc) / float64(n)
}

// TestJukaLinuxDesktopFrameAllocations measures the same path for the plain
// test run and logs the per-frame allocation count and bytes, then breaks the
// frame down into the pieces that build fresh data every frame.
func TestJukaLinuxDesktopFrameAllocations(t *testing.T) {
	rig := newJlxFrameCostRig(t)
	allocs := testing.AllocsPerRun(10, rig.frame)
	bytes := allocBytesPerRun(10, rig.frame)
	t.Logf("JukaLinux desktop frame: %.1f heap allocations, %.0f bytes per frame", allocs, bytes)

	jlxResetHits()
	logPart := func(name string, n int, fn func()) {
		objs := testing.AllocsPerRun(n, func() {
			jlxResetHits()
			fn()
		})
		b := allocBytesPerRun(n, func() {
			jlxResetHits()
			fn()
		})
		t.Logf("  %-22s %.1f allocs, %.0f bytes", name, objs, b)
	}
	L := jlxPaletteNow()
	logPart("wallpaper", 20, func() { jlxDrawWallpaper(rig.renderer, rig.cfg, L) })
	logPart("desktop apps list", 20, func() { jlxDesktopApps(rig.cfg) })
	logPart("shelf items list", 20, func() { jlxShelfItems(rig.cfg) })
	logPart("tray", 20, func() { jlxTrayNow(rig.cfg) })
	logPart("shelf draw", 10, func() { jlxDrawShelf(rig.renderer, rig.cfg, L) })
	logPart("top bar draw", 10, func() { jlxDrawGlobalBar(rig.renderer, rig.cfg, L) })
}

// TestJukaLinuxDesktopFrameReusesBrandLogo locks in the fix for the largest
// per-frame allocation: the shelf's Start button and the top bar draw the
// brand mark at two different sizes, and the logo cache kept only one texture,
// so every frame destroyed it, resampled the artwork twice and uploaded it
// again. Consecutive frames over the same desktop must not resample it.
func TestJukaLinuxDesktopFrameReusesBrandLogoAndStaysSmall(t *testing.T) {
	rig := newJlxFrameCostRig(t)
	builds := brandLogo.builds
	rig.frame()
	rig.frame()
	if brandLogo.builds != builds {
		t.Fatalf("two still frames resampled the brand logo %d times, want 0", brandLogo.builds-builds)
	}
	if len(brandLogo.entries) < 2 {
		t.Fatalf("brand logo cache holds %d size(s), want the shelf and top-bar sizes kept together", len(brandLogo.entries))
	}
	allocs := testing.AllocsPerRun(10, rig.frame)
	bytes := allocBytesPerRun(10, rig.frame)
	t.Logf("still desktop frame: %.1f allocs, %.0f bytes per frame", allocs, bytes)
	if brandLogo.builds != builds {
		t.Fatalf("measured frames resampled the brand logo %d times", brandLogo.builds-builds)
	}
	// Before the multi-size logo cache this path allocated about 684 kB per
	// frame; the ceiling leaves room for a different renderer or font state
	// while still failing if the artwork is resampled per frame again.
	if bytes > 150*1024 {
		t.Fatalf("a still desktop frame allocated %.0f bytes, want under 150 kB", bytes)
	}
}
