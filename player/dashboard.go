package main

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// ──────────────────────────────────────────────────────────────────────
// Live System Dashboard — animated gauges
// ──────────────────────────────────────────────────────────────────────

type gaugeData struct {
	Value   float64 // 0..100
	Max     float64
	Label   string
	Unit    string
	Current string // formatted display string
	Color   sdl.Color
	AnimVal float64 // smoothly animated value
}

type dashboardState struct {
	gauges    [5]gaugeData // CPU, RAM, Temp, Disk, Uptime
	inited    bool
	lastPoll  time.Time
	startTime time.Time
	cpuPrev   uint64
	cpuIdle   uint64
}

var dash dashboardState

func dashInit() {
	dash.startTime = time.Now()
	// The gauge hues come from the theme where a colour carries a meaning
	// (the accent, the temperature warning, the link's status) and keep their
	// own otherwise; the arc lifts every one to 3:1 before it is painted.
	dash.gauges = [5]gaugeData{
		{Label: "CPU", Unit: "%", Color: ColorAccent},
		{Label: "RAM", Unit: "%", Color: sdl.Color{R: 100, G: 220, B: 140, A: 255}},
		{Label: "Temp", Unit: "°C", Max: 80, Color: ColorWarning},
		{Label: "Disk", Unit: "%", Color: sdl.Color{R: 200, G: 100, B: 255, A: 255}},
		{Label: "Net", Unit: "", Color: ColorInfo},
	}
	dash.lastPoll = time.Now()
	dash.inited = true
	dashPoll()
}

func dashPoll() {
	now := time.Now()
	if now.Sub(dash.lastPoll) < 2*time.Second {
		return
	}
	dash.lastPoll = now

	// CPU usage from /proc/stat (Linux only).
	if runtime.GOOS == "linux" {
		if data, err := os.ReadFile("/proc/stat"); err == nil {
			lines := strings.SplitN(string(data), "\n", 2)
			if len(lines) > 0 {
				fields := strings.Fields(lines[0])
				if len(fields) >= 5 {
					user, _ := strconv.ParseUint(fields[1], 10, 64)
					nice, _ := strconv.ParseUint(fields[2], 10, 64)
					system, _ := strconv.ParseUint(fields[3], 10, 64)
					idle, _ := strconv.ParseUint(fields[4], 10, 64)
					total := user + nice + system + idle
					dTotal := total - dash.cpuPrev
					dIdle := idle - dash.cpuIdle
					dash.cpuPrev = total
					dash.cpuIdle = idle
					if dTotal > 0 {
						pct := float64(dTotal-dIdle) / float64(dTotal) * 100
						dash.gauges[0].Value = pct
						dash.gauges[0].Current = fmt.Sprintf("%.0f%%", pct)
					}
				}
			}
		}
	} else {
		// On Windows, approximate with a random-ish value based on goroutines.
		dash.gauges[0].Value = float64(runtime.NumGoroutine()) / 50.0 * 100
		if dash.gauges[0].Value > 100 {
			dash.gauges[0].Value = 100
		}
		dash.gauges[0].Current = fmt.Sprintf("%.0f%%", dash.gauges[0].Value)
	}

	// RAM usage.
	if runtime.GOOS == "linux" {
		var total, avail int64
		if data, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					total = parseMemKB(line)
				} else if strings.HasPrefix(line, "MemAvailable:") {
					avail = parseMemKB(line)
				}
			}
		}
		if total > 0 {
			used := total - avail
			pct := float64(used) / float64(total) * 100
			dash.gauges[1].Value = pct
			usedMB := used / 1024 / 1024
			totalMB := total / 1024 / 1024
			dash.gauges[1].Current = fmt.Sprintf("%d/%d MB", usedMB, totalMB)
		}
	}

	// Temperature: the hottest CPU/GPU zone, the same read as everywhere else
	// (cpuTempValueC), so the gauge and the fan agree on the A523's clusters.
	if runtime.GOOS == "linux" {
		if celsius, ok := cpuTempValueC(); ok {
			dash.gauges[2].Value = celsius
			dash.gauges[2].Current = fmt.Sprintf("%.1f°C", celsius)
		}
	}

	// Disk usage.
	if runtime.GOOS == "linux" {
		total, used, _ := getDiskInfo()
		if total > 0 {
			pct := float64(used) / float64(total) * 100
			dash.gauges[3].Value = pct
			usedGB := float64(used) / (1024 * 1024 * 1024)
			totalGB := float64(total) / (1024 * 1024 * 1024)
			dash.gauges[3].Current = fmt.Sprintf("%.1f/%.1f GB", usedGB, totalGB)
		}
	}

	// Network status.
	if IsOnline() {
		dash.gauges[4].Value = 100
		dash.gauges[4].Current = "Online"
		dash.gauges[4].Color = ColorSuccess
	} else {
		dash.gauges[4].Value = 0
		dash.gauges[4].Current = "Offline"
		dash.gauges[4].Color = ColorDanger
	}
}

func parseMemKB(line string) int64 {
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return 0
	}
	v, _ := strconv.ParseInt(parts[1], 10, 64)
	return v * 1024 // kB to bytes
}

// renderDashboard draws the full-screen system dashboard.
func renderDashboard(renderer *sdl.Renderer, config *Config) {
	if !dash.inited {
		dashInit()
	}
	dashPoll()

	// Home's backdrop, the one every screen stands on (ui_glass.go).
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)

	font, _ := getCachedFont(config, "small")
	bigFont, _ := getCachedFont(config, "big")
	if bigFont == nil {
		bigFont, _ = getCachedFont(config, "medium")
	}
	medFont, _ := getCachedFont(config, "medium")
	if medFont == nil {
		medFont = font
	}

	// Title.
	title := "System Monitor"
	if medFont != nil {
		tw, _, _ := measureUIText(medFont, title)
		renderText(renderer, config, medFont, title, ColorTextPrimary(),
			(screenWidth-int32(tw))/2, 20)
	}

	// Animated gauges — 5 in a row.
	gaugeR := int32(68)
	gaugeGap := int32(140)
	totalW := gaugeGap * 4
	startX := (screenWidth - totalW) / 2
	gaugeY := int32(160)

	for i := range dash.gauges {
		g := &dash.gauges[i]

		// Smooth animation toward target.
		diff := g.Value - g.AnimVal
		g.AnimVal += diff * 0.08
		if math.Abs(diff) < 0.5 {
			g.AnimVal = g.Value
		}

		gx := startX + int32(i)*gaugeGap
		gy := gaugeY

		// Gauge track: the glass tint, so the ring reads on a light page as
		// well as a dark one.
		renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
		for ring := int32(0); ring < 3; ring++ {
			a := uint8(100 - ring*30)
			track := glassA(a)
			renderer.SetDrawColor(track.R, track.G, track.B, track.A)
			strokeCircle(renderer, gx, gy, gaugeR+ring, track)
		}

		// Inner fill.
		fillCircle(renderer, gx, gy, gaugeR-3, ColorSurfaceAlt)

		// Progress arc — sweep from -90° (top) clockwise.
		var pct float64
		if g.Max > 0 {
			pct = g.AnimVal / g.Max
		} else {
			pct = g.AnimVal / 100.0
		}
		if pct > 1 {
			pct = 1
		}
		if pct < 0 {
			pct = 0
		}
		if pct > 0.005 {
			// Draw arc as filled sectors. Each gauge keeps its own hue; the
			// ink is lifted to 3:1 against this theme's surfaces so a bright
			// arc still reads on a light page.
			arcColor := FocusInk(g.Color)
			// Warn colors for high values.
			if pct > 0.85 && (i == 0 || i == 1 || i == 3) {
				arcColor = FocusInk(ColorDanger)
			}
			renderCircleSectorColor(renderer, gx, gy, gaugeR, gaugeR-8,
				-math.Pi/2, -math.Pi/2+2*math.Pi*pct, arcColor)
		}

		// Glow behind value text.
		glowA := uint8(30 * pct)
		if glowA > 0 {
			renderer.SetDrawColor(g.Color.R, g.Color.G, g.Color.B, glowA)
			renderer.FillRect(&sdl.Rect{X: gx - 30, Y: gy - 14, W: 60, H: 28})
		}

		// Value text in center.
		if bigFont != nil && g.Current != "" {
			vw, vh, _ := measureUIText(bigFont, g.Current)
			vx := gx - int32(vw)/2
			vy := gy - int32(vh)/2
			renderText(renderer, config, bigFont, g.Current, ColorTextPrimary(), vx, vy)
		}

		// Label below gauge.
		if font != nil {
			lw, _, _ := measureUIText(font, g.Label)
			renderText(renderer, config, font, g.Label,
				WithAlpha(ColorTextTertiary(), 200),
				gx-int32(lw)/2, gy+gaugeR+12)
		}
	}

	// Detailed info grid below gauges.
	infoY := gaugeY + gaugeR + 50
	infoX := int32(60)
	infoW := int32(screenWidth - 120)
	infoH := int32(200)

	drawCard(renderer, infoX, infoY, infoW, infoH, 16)

	if font != nil {
		col1X := infoX + 24
		col2X := infoX + infoW/2 + 12
		lineH := int32(22)
		y := infoY + 16

		// Column 1: system info
		infoLines := []string{
			fmt.Sprintf("OS:       %s", runtime.GOOS),
			fmt.Sprintf("Arch:     %s", runtime.GOARCH),
			fmt.Sprintf("CPUs:     %d", runtime.NumCPU()),
			fmt.Sprintf("Platform: %s", P().Name()),
		}
		for _, line := range infoLines {
			renderText(renderer, config, font, line,
				WithAlpha(ColorTextSecondary(), 200), col1X, y)
			y += lineH
		}

		// Column 2: live stats
		y2 := infoY + 16
		uptime := time.Since(dash.startTime)
		uStr := fmt.Sprintf("Uptime:   %dh %dm %ds", int(uptime.Hours()), int(uptime.Minutes())%60, int(uptime.Seconds())%60)
		renderText(renderer, config, font, uStr,
			WithAlpha(ColorTextSecondary(), 200), col2X, y2)
		y2 += lineH

		memStr := fmt.Sprintf("RAM:      %s", dash.gauges[1].Current)
		renderText(renderer, config, font, memStr,
			WithAlpha(ColorTextSecondary(), 200), col2X, y2)
		y2 += lineH

		diskStr := fmt.Sprintf("Disk:     %s", dash.gauges[3].Current)
		renderText(renderer, config, font, diskStr,
			WithAlpha(ColorTextSecondary(), 200), col2X, y2)
		y2 += lineH

		tempStr := fmt.Sprintf("Temp:     %s", dash.gauges[2].Current)
		renderText(renderer, config, font, tempStr,
			WithAlpha(ColorTextSecondary(), 200), col2X, y2)
	}

	// Controls hint.
	if font != nil {
		hint := hintLine(FooterHint{"B / Esc", "Back"})
		hw, _, _ := measureUIText(font, hint)
		renderText(renderer, config, font, hint,
			WithAlpha(ColorTextTertiary(), 170),
			(screenWidth-int32(hw))/2, screenHeight-30)
	}
}

// handleDashInput processes keyboard input for the dashboard scene.
func handleDashInput(e *sdl.KeyboardEvent, config *Config) {
	if e == nil || e.Type != sdl.KEYDOWN {
		return
	}
	if e.Keysym.Sym == sdl.K_ESCAPE || e.Keysym.Sym == sdl.K_b {
		goBackScene(config)
		PlayBackSound()
	}
}

// Scene controller mapping, moved here from controller.go so the scene owns
// its own input.

func ctrlDashboard(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e.Button == sdl.CONTROLLER_BUTTON_B || e.Button == sdl.CONTROLLER_BUTTON_BACK {
		goBackScene(config) // plays the back sound itself
		return true
	}
	return false
}

// Scene registration.
type dashboardScene struct{ sceneBase }

func (dashboardScene) render(r *sdl.Renderer, c *Config) bool { renderDashboard(r, c); return true }

func (dashboardScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	handleDashInput(e, c)
	return true
}

func (dashboardScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return ctrlDashboard(e, c)
}

func init() { registerScene(dashboardScene{sceneBase{name: "Dashboard"}}) }
