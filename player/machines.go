package main

import (
	"math"
	"strconv"

	"github.com/veandco/go-sdl2/sdl"
)

const machinesSceneName = "Machines"

type machinesBody struct {
	x, y   float64
	vx, vy float64
	w, h   float64
	r      float64
	angle  float64
	box    bool
	pinned bool
	color  sdl.Color
}

var machinesBodies []machinesBody
var machinesSelected int
var machinesPaused bool
var machinesGravity = 0.5

func machinesReset() {
	machinesBodies = []machinesBody{
		{x: 120, y: 120, w: 60, h: 60, box: true, color: sdl.Color{R: 120, G: 180, B: 255, A: 255}},
		{x: 260, y: 160, w: 40, h: 40, box: true, color: sdl.Color{R: 255, G: 180, B: 120, A: 255}},
		{x: 420, y: 100, r: 24, box: false, color: sdl.Color{R: 180, G: 255, B: 160, A: 255}},
		{x: 520, y: 140, r: 18, box: false, color: sdl.Color{R: 255, G: 160, B: 200, A: 255}},
	}
	machinesSelected = 0
}

func machinesEnsureScene(config *Config) {
	if config == nil || sceneIndexExact(config, machinesSceneName) >= 0 {
		return
	}
	config.Scenes = append(config.Scenes, SceneConfig{
		Name:        machinesSceneName,
		Icon:        "M",
		Description: "Physics sandbox with boxes and balls",
	})
}

func machinesCenter(b machinesBody) (float64, float64) {
	if b.box {
		return b.x + b.w/2, b.y + b.h/2
	}
	return b.x, b.y
}

func machinesUpdate() {
	if machinesPaused {
		return
	}
	ground := float64(screenHeight) - 80
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if b.pinned {
			continue
		}
		b.vy += machinesGravity
		b.x += b.vx
		b.y += b.vy
		// Ground.
		bottom := b.y
		if b.box {
			bottom += b.h
		} else {
			bottom += b.r
		}
		if bottom > ground {
			if b.box {
				b.y = ground - b.h
			} else {
				b.y = ground - b.r
			}
			b.vy = -b.vy * 0.5
			if math.Abs(b.vy) < 1 {
				b.vy = 0
			}
			b.vx *= 0.9
		}
		// Walls.
		left := b.x
		right := b.x
		if b.box {
			right += b.w
		} else {
			left -= b.r
			right += b.r
		}
		if left < 0 {
			if b.box {
				b.x = 0
			} else {
				b.x = b.r
			}
			b.vx = -b.vx * 0.5
		}
		if right > float64(screenWidth) {
			if b.box {
				b.x = float64(screenWidth) - b.w
			} else {
				b.x = float64(screenWidth) - b.r
			}
			b.vx = -b.vx * 0.5
		}
		b.vx *= 0.99
	}
	// Body collisions.
	for i := 0; i < len(machinesBodies); i++ {
		for j := i + 1; j < len(machinesBodies); j++ {
			a := &machinesBodies[i]
			c := &machinesBodies[j]
			// Circle-circle.
			if !a.box && !c.box {
				dx := c.x - a.x
				dy := c.y - a.y
				dist := math.Hypot(dx, dy)
				min := a.r + c.r
				if dist > 0 && dist < min {
					overlap := min - dist
					nx, ny := dx/dist, dy/dist
					if !a.pinned {
						a.x -= nx * overlap / 2
						a.y -= ny * overlap / 2
					}
					if !c.pinned {
						c.x += nx * overlap / 2
						c.y += ny * overlap / 2
					}
					va := a.vx*nx + a.vy*ny
					vc := c.vx*nx + c.vy*ny
					avg := (va + vc) / 2
					if !a.pinned {
						a.vx += (avg - va) * nx
						a.vy += (avg - va) * ny
					}
					if !c.pinned {
						c.vx += (avg - vc) * nx
						c.vy += (avg - vc) * ny
					}
				}
				continue
			}
			// Box-box AABB.
			if a.box && c.box {
				ax1, ay1 := a.x, a.y
				ax2, ay2 := a.x+a.w, a.y+a.h
				cx1, cy1 := c.x, c.y
				cx2, cy2 := c.x+c.w, c.y+c.h
				if ax1 < cx2 && ax2 > cx1 && ay1 < cy2 && ay2 > cy1 {
					ox := math.Min(ax2, cx2) - math.Max(ax1, cx1)
					oy := math.Min(ay2, cy2) - math.Max(ay1, cy1)
					if ox < oy {
						if ax1 < cx1 {
							if !a.pinned {
								a.x -= ox / 2
							}
							if !c.pinned {
								c.x += ox / 2
							}
						} else {
							if !a.pinned {
								a.x += ox / 2
							}
							if !c.pinned {
								c.x -= ox / 2
							}
						}
						if !a.pinned && !c.pinned {
							a.vx, c.vx = c.vx*0.5, a.vx*0.5
						} else if !a.pinned {
							a.vx = 0
						} else if !c.pinned {
							c.vx = 0
						}
					} else {
						if ay1 < cy1 {
							if !a.pinned {
								a.y -= oy / 2
							}
							if !c.pinned {
								c.y += oy / 2
							}
						} else {
							if !a.pinned {
								a.y += oy / 2
							}
							if !c.pinned {
								c.y -= oy / 2
							}
						}
						if !a.pinned && !c.pinned {
							a.vy, c.vy = c.vy*0.5, a.vy*0.5
						} else if !a.pinned {
							a.vy = 0
						} else if !c.pinned {
							c.vy = 0
						}
					}
				}
				continue
			}
			// Circle-box.
			var circ, box *machinesBody
			if a.box {
				box, circ = a, c
			} else {
				box, circ = c, a
			}
			cx := math.Max(box.x, math.Min(circ.x, box.x+box.w))
			cy := math.Max(box.y, math.Min(circ.y, box.y+box.h))
			dx := circ.x - cx
			dy := circ.y - cy
			dist := math.Hypot(dx, dy)
			if dist > 0 && dist < circ.r {
				overlap := circ.r - dist
				nx, ny := dx/dist, dy/dist
				if a == circ {
					if !circ.pinned {
						circ.x += nx * overlap
						circ.y += ny * overlap
					}
				} else {
					if !circ.pinned {
						circ.x += nx * overlap
						circ.y += ny * overlap
					}
				}
				if a == circ {
					if !circ.pinned {
						vn := circ.vx*nx + circ.vy*ny
						circ.vx -= 2 * vn * nx * 0.3
						circ.vy -= 2 * vn * ny * 0.3
					}
				} else {
					if !circ.pinned {
						vn := circ.vx*nx + circ.vy*ny
						circ.vx -= 2 * vn * nx * 0.3
						circ.vy -= 2 * vn * ny * 0.3
					}
				}
			}
		}
	}
}

func machinesDrawCircle(renderer *sdl.Renderer, cx, cy int32, r int32) {
	for dy := -r; dy <= r; dy++ {
		dx := int32(math.Sqrt(float64(r*r - dy*dy)))
		renderer.DrawLine(cx-dx, cy+dy, cx+dx, cy+dy)
	}
}

// machinesFillRotatedBox fills a rotated rectangle with scanlines, so rotated
// boxes match the solid look of axis-aligned ones.
func machinesFillRotatedBox(renderer *sdl.Renderer, cx, cy, w, h, angle float64, color sdl.Color) {
	hw, hh := w/2, h/2
	cos := math.Cos(angle)
	sin := math.Sin(angle)
	minX := int(cx - (hw + hh))
	maxX := int(cx + (hw + hh))
	minY := int(cy - (hw + hh))
	maxY := int(cy + (hw + hh))
	renderer.SetDrawColor(color.R, color.G, color.B, color.A)
	for y := minY; y <= maxY; y++ {
		left := maxX + 1
		right := minX - 1
		for x := minX; x <= maxX; x++ {
			lx := (float64(x)-cx)*cos + (float64(y)-cy)*sin
			ly := -(float64(x)-cx)*sin + (float64(y)-cy)*cos
			if math.Abs(lx) <= hw && math.Abs(ly) <= hh {
				if x < left {
					left = x
				}
				if x > right {
					right = x
				}
			}
		}
		if left <= right {
			renderer.DrawLine(int32(left), int32(y), int32(right), int32(y))
		}
	}
}

func renderMachines(renderer *sdl.Renderer, config *Config) {
	machinesUpdate()
	// The sandbox sits on the theme's page, with the grid and the ground line
	// drawn from its border tokens, so a light preset gets a light board with
	// dark rules instead of the fixed dark one.
	renderer.SetDrawColor(ColorBackground.R, ColorBackground.G, ColorBackground.B, 255)
	renderer.Clear()
	renderer.SetDrawColor(ColorBorderSubtle.R, ColorBorderSubtle.G, ColorBorderSubtle.B, 255)
	for x := int32(0); x <= int32(screenWidth); x += 40 {
		renderer.DrawLine(x, 0, x, int32(screenHeight))
	}
	for y := int32(0); y <= int32(screenHeight); y += 40 {
		renderer.DrawLine(0, y, int32(screenWidth), y)
	}
	// Ground line.
	renderer.SetDrawColor(ColorBorderDefault.R, ColorBorderDefault.G, ColorBorderDefault.B, 255)
	ground := int32(screenHeight) - 80
	renderer.DrawLine(0, ground, int32(screenWidth), ground)

	if len(machinesBodies) == 0 {
		if font, _ := getCachedFont(config, "small"); font != nil {
			msg := "No bodies. Press Space or A to spawn one."
			tw, th := measureText(font, msg)
			renderText(renderer, config, font, msg, ColorTextSecondary(),
				(int32(screenWidth)-int32(tw))/2, (int32(screenHeight)-int32(th))/2)
		}
	}

	for i := range machinesBodies {
		b := machinesBodies[i]
		if i == machinesSelected {
			// Selection outline.
			renderer.SetDrawColor(FocusInk(ColorAccent).R, FocusInk(ColorAccent).G, FocusInk(ColorAccent).B, 255)
			if b.box {
				r := sdl.Rect{X: int32(b.x) - 3, Y: int32(b.y) - 3, W: int32(b.w) + 6, H: int32(b.h) + 6}
				renderer.DrawRect(&r)
			} else {
				machinesDrawCircle(renderer, int32(b.x), int32(b.y), int32(b.r)+4)
			}
		}
		renderer.SetDrawColor(b.color.R, b.color.G, b.color.B, b.color.A)
		if b.box {
			if b.angle == 0 {
				r := sdl.Rect{X: int32(b.x), Y: int32(b.y), W: int32(b.w), H: int32(b.h)}
				renderer.FillRect(&r)
			} else {
				// Rotated box: fill it the same way as an axis-aligned box.
				machinesFillRotatedBox(renderer, b.x+b.w/2, b.y+b.h/2, b.w, b.h, b.angle, b.color)
			}
			if b.pinned {
				// Clearer pinned feedback: a bright outline around the whole body.
				renderer.SetDrawColor(FocusInk(ColorWarning).R, FocusInk(ColorWarning).G, FocusInk(ColorWarning).B, 255)
				r := sdl.Rect{X: int32(b.x) - 2, Y: int32(b.y) - 2, W: int32(b.w) + 4, H: int32(b.h) + 4}
				renderer.DrawRect(&r)
				r2 := sdl.Rect{X: int32(b.x) - 4, Y: int32(b.y) - 4, W: int32(b.w) + 8, H: int32(b.h) + 8}
				renderer.DrawRect(&r2)
				// Pin glyph: the ink that reads on the body's own colour.
				glyph := contrastText(b.color)
				renderer.SetDrawColor(glyph.R, glyph.G, glyph.B, glyph.A)
				cx := int32(b.x + b.w/2)
				cy := int32(b.y + b.h/2)
				renderer.DrawLine(cx-5, cy, cx+5, cy)
				renderer.DrawLine(cx, cy-5, cx, cy+5)
			}
		} else {
			machinesDrawCircle(renderer, int32(b.x), int32(b.y), int32(b.r))
			if b.pinned {
				// Clearer pinned feedback: a bright ring around the body.
				renderer.SetDrawColor(FocusInk(ColorWarning).R, FocusInk(ColorWarning).G, FocusInk(ColorWarning).B, 255)
				machinesDrawCircle(renderer, int32(b.x), int32(b.y), int32(b.r)+3)
				machinesDrawCircle(renderer, int32(b.x), int32(b.y), int32(b.r)+5)
				glyph := contrastText(b.color)
				renderer.SetDrawColor(glyph.R, glyph.G, glyph.B, glyph.A)
				renderer.DrawLine(int32(b.x-5), int32(b.y), int32(b.x+5), int32(b.y))
				renderer.DrawLine(int32(b.x), int32(b.y-5), int32(b.x), int32(b.y+5))
			}
		}
	}
	// Small HUD: state and controls summary.
	if font, _ := getCachedFont(config, "small"); font != nil {
		status := "Running"
		if machinesPaused {
			status = "Paused"
		}
		grav := "Gravity on"
		if machinesGravity == 0 {
			grav = "Gravity off"
		}
		hud := status + "  |  " + grav + "  |  Bodies: " + strconv.Itoa(len(machinesBodies))
		if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			b := machinesBodies[machinesSelected]
			kind := "Ball"
			if b.box {
				kind = "Box"
			}
			pin := ""
			if b.pinned {
				pin = " (pinned)"
			}
			hud += "  |  Selected: " + kind + pin
		}
		renderText(renderer, config, font, hud, ColorTextPrimary(), 12, 12)
		// Control hints, wrapped on narrow widths.
		hints := "Arrows: move  Space: spawn  Tab: select  Q/E: rotate  F: pin  P: pause  G: gravity  D: delete  C: clear  R: reset  B: back"
		lines := wrapTextLinesRaw(font, hints, int32(screenWidth)-24, 3)
		lh := int32(font.Height()) + 2
		baseY := int32(screenHeight) - int32(len(lines))*lh - 16
		for i, line := range lines {
			tw, _ := measureText(font, line)
			renderText(renderer, config, font, line, ColorTextTertiary(), int32(screenWidth)-int32(tw)-12, baseY+int32(i)*lh)
		}
	}
	renderStatusBar(renderer, config)
	renderFooter(renderer, config)
}

func machinesMoveSelected(dx, dy float64) {
	if machinesSelected < 0 || machinesSelected >= len(machinesBodies) {
		return
	}
	b := &machinesBodies[machinesSelected]
	b.vx += dx
	b.vy += dy
}

func machinesSpawn() {
	if len(machinesBodies)%2 == 0 {
		machinesBodies = append(machinesBodies, machinesBody{
			x: 100, y: 60, w: 50, h: 50, box: true, color: sdl.Color{R: 200, G: 200, B: 255, A: 255},
		})
	} else {
		machinesBodies = append(machinesBodies, machinesBody{
			x: 100, y: 60, r: 20, box: false, color: sdl.Color{R: 255, G: 220, B: 120, A: 255},
		})
	}
}

type machinesScene struct{ sceneBase }

func (machinesScene) render(r *sdl.Renderer, c *Config) bool {
	if len(machinesBodies) == 0 {
		machinesReset()
	}
	renderMachines(r, c)
	return true
}

func (machinesScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_LEFT:
		machinesMoveSelected(-4, 0)
	case sdl.K_RIGHT:
		machinesMoveSelected(4, 0)
	case sdl.K_UP:
		machinesMoveSelected(0, -4)
	case sdl.K_DOWN:
		machinesMoveSelected(0, 4)
	case sdl.K_SPACE:
		machinesSpawn()
	case sdl.K_p:
		machinesPaused = !machinesPaused
	case sdl.K_g:
		if machinesGravity == 0 {
			machinesGravity = 0.5
		} else {
			machinesGravity = 0
		}
	case sdl.K_d, sdl.K_DELETE:
		if len(machinesBodies) > 0 && machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies = append(machinesBodies[:machinesSelected], machinesBodies[machinesSelected+1:]...)
			if machinesSelected >= len(machinesBodies) {
				machinesSelected = len(machinesBodies) - 1
			}
			if machinesSelected < 0 {
				machinesSelected = 0
			}
		}
	case sdl.K_c:
		machinesBodies = machinesBodies[:0]
		machinesSelected = 0
	case sdl.K_q:
		if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies[machinesSelected].angle -= 0.2
		}
	case sdl.K_e:
		if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies[machinesSelected].angle += 0.2
		}
	case sdl.K_f:
		if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies[machinesSelected].pinned = !machinesBodies[machinesSelected].pinned
		}
	case sdl.K_TAB:
		if len(machinesBodies) > 0 {
			machinesSelected = (machinesSelected + 1) % len(machinesBodies)
		}
	case sdl.K_r:
		machinesReset()
	case sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_b:
		goBackScene(c)
	default:
		return true
	}
	return true
}

func (machinesScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	if e == nil {
		return false
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		machinesMoveSelected(-4, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		machinesMoveSelected(4, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		machinesMoveSelected(0, -4)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		machinesMoveSelected(0, 4)
	case sdl.CONTROLLER_BUTTON_A:
		machinesSpawn()
	case sdl.CONTROLLER_BUTTON_X:
		if len(machinesBodies) > 0 && machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies = append(machinesBodies[:machinesSelected], machinesBodies[machinesSelected+1:]...)
			if machinesSelected >= len(machinesBodies) {
				machinesSelected = len(machinesBodies) - 1
			}
			if machinesSelected < 0 {
				machinesSelected = 0
			}
		}
	case sdl.CONTROLLER_BUTTON_Y:
		machinesPaused = !machinesPaused
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies[machinesSelected].angle -= 0.2
		}
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies[machinesSelected].angle += 0.2
		}
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		goBackScene(c)
	default:
		return false
	}
	return true
}

func init() {
	machinesReset()
	registerScene(machinesScene{sceneBase{name: machinesSceneName}})
}
