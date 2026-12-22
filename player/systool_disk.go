package main

// systool_disk.go — the Storage screen (config scene "DiskSpace") and the
// volume reader it shares with the Hardware screen and the legacy disk chart.
//
// The old reader ran `df -k /` — a process per reading, and on Windows, which
// has no df, a chart that read "Reading storage" for ever. Sizes now come from
// statfs on the handheld and Linux and from GetDiskFreeSpaceEx (through
// gopsutil) on Windows. The screen reads every volume as it opens, the one
// JukaHub lives on first, and re-reads every five seconds while it is up.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	sysinfo "jukahub/JukaHub/sysinfo"
)

// sysToolDiskRefresh is how often the open Storage screen re-reads the
// volumes: statfs is a cheap call, and five seconds is quick enough to watch a
// download fill the card.
const sysToolDiskRefresh = 5 * time.Second

// sysToolVolume is one filesystem the screen shows.
type sysToolVolume struct {
	Name  string
	Path  string
	Total uint64
	Free  uint64
	App   bool // JukaHub is installed on it
}

func (v sysToolVolume) used() uint64 {
	if v.Free > v.Total {
		return 0
	}
	return v.Total - v.Free
}

func (v sysToolVolume) frac() float64 {
	if v.Total == 0 {
		return 0
	}
	return float64(v.used()) / float64(v.Total)
}

// sysToolVolumeUsage reports the size and the free space of the filesystem
// holding path.
func sysToolVolumeUsage(path string) (total, free uint64, err error) {
	if runtime.GOOS == "windows" {
		return sysToolGopsutilUsage(path)
	}
	t, f, err := diskUsage(path)
	if err != nil {
		return 0, 0, err
	}
	if t <= 0 || f < 0 {
		return 0, 0, errors.New("the filesystem reported no size")
	}
	return uint64(t), uint64(f), nil
}

// sysToolGopsutilUsage asks gopsutil, which can panic on unusual systems; a
// panic is a missing reading, never a crash.
func sysToolGopsutilUsage(path string) (total, free uint64, err error) {
	defer func() {
		if r := recover(); r != nil {
			total, free, err = 0, 0, fmt.Errorf("disk usage: %v", r)
		}
	}()
	u, err := sysinfo.DiskUsage(path)
	if err != nil {
		return 0, 0, err
	}
	if u == nil || u.Total == 0 {
		return 0, 0, errors.New("the drive reported no size")
	}
	return u.Total, u.Free, nil
}

// sysToolAppVolumePath is where JukaHub lives: the volume the benchmark
// measures and the Hardware screen reports.
func sysToolAppVolumePath() string {
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return wd
	}
	if runtime.GOOS == "windows" {
		return `C:\`
	}
	return "/"
}

// sysToolVolumes lists the volumes worth showing on this system.
func sysToolVolumes() []sysToolVolume {
	appDir := sysToolAppVolumePath()
	if runtime.GOOS == "windows" {
		return sysToolWindowsVolumes(appDir)
	}
	return sysToolUnixVolumes(appDir)
}

// sysToolWindowsVolumes lists the drives that have a size (an empty card
// reader has none).
func sysToolWindowsVolumes(appDir string) (out []sysToolVolume) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
		}
	}()
	parts, err := sysinfo.DiskPartitions(false)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	upperApp := strings.ToUpper(appDir)
	for _, p := range parts {
		mount := strings.TrimRight(p.Mountpoint, `\`)
		key := strings.ToUpper(mount)
		if mount == "" || seen[key] {
			continue
		}
		seen[key] = true
		total, free, err := sysToolVolumeUsage(mount + `\`)
		if err != nil || total == 0 {
			continue
		}
		out = append(out, sysToolVolume{
			Name:  "Drive " + key,
			Path:  mount + `\`,
			Total: total,
			Free:  free,
			App:   upperApp != "" && strings.HasPrefix(upperApp, key),
		})
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// sysToolUnixVolumes lists the handheld's SD card, its internal storage and
// the system partition — or a desktop's system, home and JukaHub folders —
// skipping the ones that turn out to be the same filesystem.
func sysToolUnixVolumes(appDir string) []sysToolVolume {
	type candidate struct{ name, path string }
	var cands []candidate
	if sd := strings.TrimSpace(trimuiSDRootFn()); sd != "" || IsTrimuiDevice() {
		if sd == "" {
			sd = "/mnt/SDCARD"
		}
		cands = append(cands, candidate{"SD card", sd}, candidate{"Internal storage", "/mnt/UDISK"}, candidate{"System", "/"})
	} else {
		home, _ := os.UserHomeDir()
		cands = append(cands, candidate{"System", "/"}, candidate{"Home", home}, candidate{"JukaHub folder", appDir})
	}
	var out []sysToolVolume
	seen := map[[2]uint64]bool{}
	bestApp, bestLen := -1, -1
	for _, c := range cands {
		if c.path == "" {
			continue
		}
		if _, err := os.Stat(c.path); err != nil {
			continue
		}
		total, free, err := sysToolVolumeUsage(c.path)
		if err != nil || total == 0 {
			continue
		}
		key := [2]uint64{total, free}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, sysToolVolume{Name: c.name, Path: c.path, Total: total, Free: free})
		prefix := strings.TrimRight(c.path, "/") + "/"
		if appDir != "" && (appDir == c.path || strings.HasPrefix(appDir, prefix)) && len(c.path) > bestLen {
			bestApp, bestLen = len(out)-1, len(c.path)
		}
	}
	if bestApp >= 0 {
		out[bestApp].App = true
	}
	return out
}

// sysToolDiskRow is a volume with its words, formatted when it is read.
type sysToolDiskRow struct {
	vol  sysToolVolume
	pct  string
	line string
}

type sysToolDiskData struct {
	loaded bool
	rows   []sysToolDiskRow
	at     time.Time
}

type sysToolDiskState struct {
	mu      sync.Mutex
	version uint64
	d       sysToolDiskData
}

var sysToolDisk sysToolDiskState

// sysToolDiskRead reads the volumes and publishes them, the app's first.
func sysToolDiskRead() {
	vols := sysToolVolumes()
	rows := make([]sysToolDiskRow, 0, len(vols))
	for _, v := range vols {
		row := sysToolDiskRow{
			vol:  v,
			pct:  fmt.Sprintf("%d%%", int(v.frac()*100+0.5)),
			line: formatBytes(v.Free) + " free of " + formatBytes(v.Total),
		}
		if v.App {
			rows = append([]sysToolDiskRow{row}, rows...)
		} else {
			rows = append(rows, row)
		}
	}
	sysToolDisk.mu.Lock()
	sysToolDisk.d = sysToolDiskData{loaded: true, rows: rows, at: time.Now()}
	sysToolDisk.version++
	sysToolDisk.mu.Unlock()
}

// sysToolDiskEnter reads the volumes now and every few seconds while the
// screen is up.
func sysToolDiskEnter() {
	runSceneTask(func(ctx context.Context) {
		storageKindsReadNow()
		counted := false
		for {
			sysToolDiskRead()
			if !counted { // the read as the screen opens; the 5 s refreshes are not counted
				counted = true
				trophyEvent(tkDiskScan)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(sysToolDiskRefresh):
			}
		}
	})
}

// sysToolDiskAgain is X: read again right away.
func sysToolDiskAgain() {
	PlayActivateSound()
	runSceneTask(func(ctx context.Context) {
		if ctx.Err() == nil {
			sysToolDiskRead()
			storageKindsReadNow()
			trophyEvent(tkDiskScan)
		}
	})
}

var sysToolDiskView struct {
	version uint64
	built   bool
	d       sysToolDiskData
	status  string
	runRect sdl.Rect
	useRect sdl.Rect
	// byKind is the "By kind" view (storage_kinds.go): what the space goes
	// to, with one-press clean-ups for the kinds the app owns.
	byKind       bool
	kinds        []storageKindUse
	kindsVersion uint64
	kindCursor   int
	kindHits     []gameLibRowHit
}

// sysToolDiskSpaceUse is A: what fills the first drive (spaceuse_ui.go), the
// one JukaHub lives on.
func sysToolDiskSpaceUse(config *Config) {
	path := ""
	if rows := sysToolDiskView.d.rows; len(rows) > 0 {
		path = rows[0].vol.Path
	}
	PlayActivateSound()
	spaceUseOpen(config, path)
}

func sysToolDiskSync() {
	sysToolDisk.mu.Lock()
	if sysToolDiskView.built && sysToolDiskView.version == sysToolDisk.version {
		sysToolDisk.mu.Unlock()
		return
	}
	sysToolDiskView.version = sysToolDisk.version
	sysToolDiskView.d = sysToolDisk.d
	sysToolDisk.mu.Unlock()
	if uses, version, _ := storageKindsSnapshot(); version != sysToolDiskView.kindsVersion {
		sysToolDiskView.kindsVersion = version
		sysToolDiskView.kinds = uses
	}
	sysToolDiskView.built = true
	sysToolDiskView.status = ""
	if sysToolDiskView.d.loaded {
		sysToolDiskView.status = "Updated " + clockDigitsSeconds(nil, sysToolDiskView.d.at)
	}
}

// sysToolDiskFooterHints is the Storage screen's footer row.
func sysToolDiskFooterHints() []FooterHint {
	if sysToolDiskView.byKind {
		return []FooterHint{{Button: "A", Label: "Clean up"}, {Button: "Y", Label: "Drives"}, {Button: "X", Label: "Refresh"}, {Button: "B", Label: "Back"}}
	}
	return []FooterHint{{Button: "A", Label: "What's using space"}, {Button: "Y", Label: "By kind"}, {Button: "X", Label: "Refresh"}, {Button: "B", Label: "Back"}}
}

// sysToolDiskToggleKind is Y: the volume view and the by-kind view.
func sysToolDiskToggleKind() {
	sysToolDiskView.byKind = !sysToolDiskView.byKind
	sysToolDiskView.kindCursor = 0
	PlayNavSound()
	if !sysToolDiskView.byKind {
		return
	}
	if uses, _, at := storageKindsSnapshot(); len(uses) == 0 || time.Since(at) > time.Minute {
		runSceneTask(func(ctx context.Context) {
			if ctx.Err() == nil {
				storageKindsReadNow()
			}
		})
	}
}

// sysToolDiskCleanFocused is A in the by-kind view: one press empties the
// focused kind when the app owns it.
func sysToolDiskCleanFocused() {
	uses := sysToolDiskView.kinds
	if sysToolDiskView.kindCursor < 0 || sysToolDiskView.kindCursor >= len(uses) {
		return
	}
	use := uses[sysToolDiskView.kindCursor]
	if !use.Cleanable {
		ShowToast(use.Label+" are your files — nothing there is safe to clean", ToastKindInfo)
		return
	}
	PlayActivateSound()
	runSceneTask(func(ctx context.Context) {
		if ctx.Err() != nil {
			return
		}
		res := storageCleanRun(storageCleanPlanKind(use.ID))
		storageKindsReadNow()
		sysToolDiskRead()
		msg, kind := "Nothing to clean in "+use.Label, ToastKindInfo
		if res.Bytes > 0 {
			msg, kind = "Cleaned "+formatBytes(uint64(res.Bytes))+" from "+use.Label, ToastKindSuccess
		}
		tbxPost(func() { ShowToast(msg, kind) })
	})
}

// renderSysToolDiskKinds draws the by-kind list: a row per kind, its size and
// share, and "A Clean" on the kinds the app owns.
func renderSysToolDiskKinds(renderer *sdl.Renderer, config *Config, f sysToolFonts, body sdl.Rect) {
	v := &sysToolDiskView
	uses := v.kinds
	if len(uses) == 0 {
		UIEmptyState(renderer, config, body, "@disk", "Nothing counted yet", "The kinds appear once the card has been read.")
		return
	}
	if v.kindCursor >= len(uses) {
		v.kindCursor = len(uses) - 1
	}
	if v.kindCursor < 0 {
		v.kindCursor = 0
	}
	rowH := max32(int32(f.body.Height())+int32(f.label.Height())+24, 44)
	visible := int(body.H / rowH)
	if visible < 1 {
		visible = 1
	}
	start := 0
	if v.kindCursor >= visible {
		start = v.kindCursor - visible + 1
	}
	if start > len(uses)-visible {
		start = len(uses) - visible
		if start < 0 {
			start = 0
		}
	}
	var total int64
	for _, u := range uses {
		total += u.Bytes
	}
	v.kindHits = v.kindHits[:0]
	y := body.Y
	for i := start; i < len(uses); i++ {
		u := uses[i]
		rect := sdl.Rect{X: body.X, Y: y, W: body.W, H: rowH - 6}
		if rect.Y+rect.H > body.Y+body.H {
			break
		}
		UIListRow(renderer, rect, glassRowRadius, i == v.kindCursor, false)
		tx := rect.X + 18
		drawText(renderer, f.body, u.Label, tx, rect.Y+7, ColorTextPrimary(), textAlignLeft)
		line := formatBytes(uint64(u.Bytes))
		if total > 0 && u.Bytes > 0 {
			line += " · " + strconv.Itoa(int(u.Bytes*100/total)) + "%"
		}
		if u.Cleanable {
			line += " · A Clean"
		}
		drawText(renderer, f.label, ellipsize(f.label, line, rect.W-36), tx, rect.Y+7+int32(f.body.Height())+2, ColorTextSecondary(), textAlignLeft)
		v.kindHits = append(v.kindHits, gameLibRowHit{index: i, rect: rect})
		y += rowH
	}
}

// sysToolDiskDonut draws a usage ring with the percentage in its middle.
func sysToolDiskDonut(renderer *sdl.Renderer, config *Config, cx, cy, radius int32, frac float64, pct string) {
	if radius < 8 {
		return
	}
	inner := radius * 70 / 100
	drawDiskPieSector(renderer, cx, cy, radius, inner, 1, glassMix(ColorBackground, glassInk(), 0.14))
	drawDiskPieSector(renderer, cx, cy, radius, inner, frac, sysToolHeatColor(frac))
	if font := diskPiePercentFont(config, pct, inner); font != nil {
		w, h := measureText(font, pct)
		drawText(renderer, font, pct, cx-w/2, cy-h/2, ColorTextPrimary(), textAlignLeft)
	}
}

func renderSysToolDisk(renderer *sdl.Renderer, config *Config) {
	sysToolDiskSync()
	v := &sysToolDiskView
	status, statusColor := v.status, ColorTextTertiary()
	if warn := storageDiskWarning(v.d.rows); warn != "" {
		status, statusColor = warn, ColorWarning
	}
	area := sysToolDrawPage(renderer, config, "DiskSpace", sysToolPageSpec{
		Title:       "Storage",
		Subtitle:    "How full each drive is, and what the space goes to",
		Icon:        "disk",
		Status:      status,
		StatusColor: statusColor,
	})
	f, ok := sysToolLoadFonts(config)
	if !ok {
		sysToolFinishPage(renderer, config)
		return
	}
	v.runRect, v.useRect = sdl.Rect{}, sdl.Rect{}
	actionH := int32(f.body.Height()) + 22
	body := sdl.Rect{X: area.X, Y: area.Y, W: area.W, H: area.H - actionH - 16}
	rows := v.d.rows
	switch {
	case v.byKind:
		renderSysToolDiskKinds(renderer, config, f, body)
	case !v.d.loaded:
		phase := float64(time.Now().UnixMilli()%2000) / 1000
		UILoadingSkeleton(renderer, sdl.Rect{X: body.X, Y: body.Y, W: body.W * 44 / 100, H: body.H}, phase)
		UILoadingSkeleton(renderer, sdl.Rect{X: body.X + body.W*44/100 + 16, Y: body.Y, W: body.W - body.W*44/100 - 16, H: 96}, phase+0.2)
	case len(rows) == 0:
		UIEmptyState(renderer, config, body, "@disk", "No storage information", "This system did not report its drives.")
	default:
		gap := int32(16)
		heroW := body.W * 44 / 100
		if len(rows) == 1 {
			heroW = body.W
		}
		hero := sdl.Rect{X: body.X, Y: body.Y, W: heroW, H: body.H}
		sysToolCard(renderer, hero, false)
		primary := rows[0]
		textBlock := int32(f.value.Height()) + int32(f.body.Height()) + int32(f.label.Height()) + 40
		radius := (hero.H - textBlock - 48) / 2
		if maxR := (hero.W - 48) / 2; radius > maxR {
			radius = maxR
		}
		if radius > 120 {
			radius = 120
		}
		cx := hero.X + hero.W/2
		cy := hero.Y + 24 + radius
		sysToolDiskDonut(renderer, config, cx, cy, radius, primary.vol.frac(), primary.pct)
		ty := cy + radius + 18
		name := ellipsize(f.value, primary.vol.Name, hero.W-40)
		nw, nh := measureText(f.value, name)
		drawText(renderer, f.value, name, cx-nw/2, ty, ColorTextPrimary(), textAlignLeft)
		ty += nh
		lw, lh := measureText(f.body, primary.line)
		drawText(renderer, f.body, primary.line, cx-lw/2, ty, ColorTextSecondary(), textAlignLeft)
		ty += lh + 8
		if primary.vol.App {
			chip := "JukaHub is installed here"
			cw, ch := measureText(f.label, chip)
			fillRoundedRect(renderer, cx-cw/2-12, ty, cw+24, ch+8, (ch+8)/2, WithAlpha(glassAccent(), 40))
			drawText(renderer, f.label, chip, cx-cw/2, ty+4, ColorTextPrimary(), textAlignLeft)
		}

		// The other drives, one card each.
		x := hero.X + hero.W + gap
		w := body.X + body.W - x
		rowH := int32(96)
		y := body.Y
		for _, r := range rows[1:] {
			if y+rowH > body.Y+body.H {
				break
			}
			card := sdl.Rect{X: x, Y: y, W: w, H: rowH}
			sysToolCard(renderer, card, false)
			ring := int32(34)
			sysToolDiskDonut(renderer, config, card.X+18+ring, card.Y+rowH/2, ring, r.vol.frac(), r.pct)
			tx := card.X + 18 + 2*ring + 18
			tw := card.X + card.W - 18 - tx
			drawText(renderer, f.body, ellipsize(f.body, r.vol.Name, tw), tx, card.Y+16, ColorTextPrimary(), textAlignLeft)
			drawText(renderer, f.label, ellipsize(f.label, r.line, tw), tx, card.Y+16+int32(f.body.Height())+2, ColorTextSecondary(), textAlignLeft)
			UIProgressBar(renderer, sdl.Rect{X: tx, Y: card.Y + rowH - 22, W: tw, H: 6}, r.vol.frac(), glassA(18), sysToolHeatColor(r.vol.frac()))
			y += rowH + 12
		}
	}
	ay := area.Y + area.H - actionH
	aLabel := "What's using space"
	if v.byKind {
		aLabel = "Clean up"
	}
	v.useRect = sysToolAction(renderer, f, area.X, ay, "A", aLabel, true)
	v.runRect = sysToolAction(renderer, f, v.useRect.X+v.useRect.W+12, ay, "X", "Refresh", false)
	sysToolFinishPage(renderer, config)
}

func sysToolDiskPad(e *sdl.ControllerButtonEvent, config *Config) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		goBackScene(config)
	case sdl.CONTROLLER_BUTTON_X:
		sysToolDiskAgain()
	case sdl.CONTROLLER_BUTTON_Y:
		sysToolDiskToggleKind()
	case sdl.CONTROLLER_BUTTON_A:
		if sysToolDiskView.byKind {
			sysToolDiskCleanFocused()
		} else {
			sysToolDiskSpaceUse(config)
		}
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if !sysToolDiskView.byKind {
			return focusChromeBar()
		}
		if sysToolDiskView.kindCursor > 0 {
			sysToolDiskView.kindCursor--
			PlayNavSound()
		}
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		if sysToolDiskView.byKind && sysToolDiskView.kindCursor < len(sysToolDiskView.kinds)-1 {
			sysToolDiskView.kindCursor++
			PlayNavSound()
		}
	default:
		return false
	}
	return true
}

func sysToolDiskKey(e *sdl.KeyboardEvent, config *Config) bool {
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_b:
		goBackScene(config)
	case sdl.K_y:
		sysToolDiskToggleKind()
	case sdl.K_x, sdl.K_F5, sdl.K_r:
		sysToolDiskAgain()
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE, sdl.K_a:
		if sysToolDiskView.byKind {
			sysToolDiskCleanFocused()
		} else {
			sysToolDiskSpaceUse(config)
		}
	case sdl.K_UP:
		if !sysToolDiskView.byKind {
			return focusChromeBar()
		}
		if sysToolDiskView.kindCursor > 0 {
			sysToolDiskView.kindCursor--
			PlayNavSound()
		}
	case sdl.K_DOWN:
		if sysToolDiskView.byKind && sysToolDiskView.kindCursor < len(sysToolDiskView.kinds)-1 {
			sysToolDiskView.kindCursor++
			PlayNavSound()
		}
	default:
		return false
	}
	return true
}

func sysToolDiskClick(mx, my int32) bool {
	if sysToolDiskView.byKind {
		for _, hit := range sysToolDiskView.kindHits {
			if pointInRect(mx, my, hit.rect) {
				sysToolDiskView.kindCursor = hit.index
				sysToolDiskCleanFocused()
				return true
			}
		}
	}
	if sysToolDiskView.runRect.W > 0 && pointInRect(mx, my, sysToolDiskView.runRect) {
		sysToolDiskAgain()
		return true
	}
	if sysToolDiskView.useRect.W > 0 && pointInRect(mx, my, sysToolDiskView.useRect) {
		if sysToolDiskView.byKind {
			sysToolDiskCleanFocused()
		} else {
			sysToolDiskSpaceUse(appConfig)
		}
		return true
	}
	return false
}

// sysToolDiskScene is the registered module for the "DiskSpace" scene.
type sysToolDiskScene struct{ sceneBase }

func (sysToolDiskScene) render(r *sdl.Renderer, c *Config) bool { renderSysToolDisk(r, c); return true }

func (sysToolDiskScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	return sysToolDiskKey(e, c)
}

func (sysToolDiskScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return sysToolDiskPad(e, c)
}

func init() { registerScene(sysToolDiskScene{sceneBase{name: "DiskSpace"}}) }
