package main

// ledsync.go — Ambilight-style LED sync driven by the audio the player is
// already sending to SDL.
//
// Audio side: both the video decoder and the music player hand stereo S16 PCM
// to QueueVideoAudio, and the UI beeps build their buffer in playTone. Both
// publish a tiny analysis (RMS amplitude plus a zero-crossing frequency
// estimate) into audioBus; the publish is a bounded loop over at most 2048
// frames, so the decoder never waits on the lights.
//
// Light side: /sys/class/leds, plus the TrimUI stick rings' own driver
// /sys/class/led_anim (ledanim.go), are the only trees touched. Each LED is classified
// once by the files it exposes — multi_intensity (the kernel multicolor class),
// color (per-driver hex), or brightness (single channel). Only colour-capable
// LEDs and LEDs whose names look like stick/ring lights are used, so a power or
// keyboard LED is never pulsed. Values are quantised before writing and
// unchanged frames are skipped, because this loop runs 25 times a second on a
// handheld with an SD card for a root filesystem.
//
// This file deliberately imports no SDL so its logic can be tested on its own.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// ledRootDir is the LED class the writer scans (ledAnimDir is the other
	// directory it may touch).
	ledRootDir = "/sys/class/leds"
	// ledFrameInterval is the animation step. 25 fps is smooth for a glow and
	// keeps sysfs traffic low.
	ledFrameInterval = 40 * time.Millisecond
	// ledSilenceAfter is how long an audio sample stays valid. When playback
	// stops the Music mode settles to its rest glow (ledMusicRest) instead of
	// freezing on the last frame.
	ledSilenceAfter = 220 * time.Millisecond
	// ledAnalysisFrames caps how much PCM one publish inspects.
	ledAnalysisFrames = 2048
)

// ── Audio analysis ─────────────────────────────────────────────────────────

// audioSample is the latest slice of audio the player has produced.
type audioSample struct {
	RMS  float64 // 0..1, full scale = 1
	Freq float64 // rough dominant frequency in Hz, 0 when unknown
	At   time.Time
}

var audioBus struct {
	mu sync.Mutex
	s  audioSample
}

// publishAudioLevel analyses PCM (signed 16-bit little-endian, interleaved) and
// stores the result for the LED loop. It is called from the decoder and mixer
// paths, so it must stay cheap and must never block on the LED side.
func publishAudioLevel(pcm []byte, rate, channels int) {
	if len(pcm) < 4 || channels <= 0 {
		return
	}
	frames := len(pcm) / (2 * channels)
	if frames > ledAnalysisFrames {
		frames = ledAnalysisFrames
	}
	if frames <= 0 {
		return
	}
	s := audioSample{
		RMS:  rmsPCM16(pcm, frames, channels),
		Freq: zeroCrossHz(pcm, rate, channels),
		At:   time.Now(),
	}
	audioBus.mu.Lock()
	audioBus.s = s
	audioBus.mu.Unlock()
}

func currentAudioSample() audioSample {
	audioBus.mu.Lock()
	defer audioBus.mu.Unlock()
	return audioBus.s
}

// rmsPCM16 returns the root-mean-square level of interleaved S16 samples in the
// range 0..1. Pure.
func rmsPCM16(pcm []byte, frames, channels int) float64 {
	if frames <= 0 || channels <= 0 {
		return 0
	}
	samples := frames * channels
	if samples*2 > len(pcm) {
		samples = len(pcm) / 2
	}
	if samples <= 0 {
		return 0
	}
	var sum float64
	for i := 0; i < samples; i++ {
		v := int16(uint16(pcm[i*2]) | uint16(pcm[i*2+1])<<8)
		f := float64(v) / 32768.0
		sum += f * f
	}
	return math.Sqrt(sum / float64(samples))
}

// zeroCrossHz estimates the dominant frequency from the zero-crossing rate of
// the first channel. It is coarse on purpose: the lights need a colour band,
// not a spectrum, and this costs one pass over the buffer. Pure.
func zeroCrossHz(pcm []byte, rate, channels int) float64 {
	if rate <= 0 || channels <= 0 {
		return 0
	}
	frames := len(pcm) / (2 * channels)
	if frames < 2 {
		return 0
	}
	crossings := 0
	var prev int16
	havePrev := false
	for i := 0; i < frames; i++ {
		off := i * 2 * channels
		if off+1 >= len(pcm) {
			break
		}
		s := int16(uint16(pcm[off]) | uint16(pcm[off+1])<<8)
		// Ignore tiny values so DAC noise around zero does not read as treble.
		if s > -64 && s < 64 {
			continue
		}
		if havePrev {
			if (prev < 0 && s >= 0) || (prev >= 0 && s < 0) {
				crossings++
			}
		}
		prev = s
		havePrev = true
	}
	return float64(crossings) * float64(rate) / (2 * float64(frames))
}

// levelFromRMS maps amplitude onto 0..1 with a noise gate and a log curve, so
// quiet passages do not flicker and loud ones saturate progressively. Pure.
func levelFromRMS(rms float64) float64 {
	const gate = 0.004 // about -48 dBFS
	if rms <= gate {
		return 0
	}
	if rms >= 0.5 {
		return 1
	}
	lvl := (math.Log10(rms) - math.Log10(gate)) / (math.Log10(0.5) - math.Log10(gate))
	if lvl < 0 {
		return 0
	}
	if lvl > 1 {
		return 1
	}
	return lvl
}

// hueForFrequency maps a band onto the colour wheel: bass runs red/orange, mids
// green/cyan, treble violet. Pure.
func hueForFrequency(hz float64) float64 {
	switch {
	case hz <= 0:
		return 0.58 // cool blue when the frequency is unknown
	case hz < 120:
		return 0.00 // red
	case hz < 400:
		return 0.08 // orange
	case hz < 1200:
		return 0.33 // green
	case hz < 3000:
		return 0.50 // cyan
	default:
		return 0.75 // violet
	}
}

// hsvToRGB converts hue (0..1), saturation and value (0..1) to 8-bit RGB. Pure.
func hsvToRGB(h, s, v float64) (uint8, uint8, uint8) {
	if s < 0 {
		s = 0
	}
	if s > 1 {
		s = 1
	}
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	h = math.Mod(h, 1)
	if h < 0 {
		h += 1
	}
	i := int(math.Floor(h * 6))
	f := h*6 - float64(i)
	p := v * (1 - s)
	q := v * (1 - f*s)
	t := v * (1 - (1-f)*s)
	var r, g, b float64
	switch i % 6 {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	default:
		r, g, b = v, p, q
	}
	return uint8(math.Round(r * 255)), uint8(math.Round(g * 255)), uint8(math.Round(b * 255))
}

// ledColorFor turns one audio sample into the colour the LEDs should show. A
// silent sample is black, which the writer treats as "off". Pure.
func ledColorFor(level, hz float64) (uint8, uint8, uint8) {
	if level <= 0 {
		return 0, 0, 0
	}
	// Keep a floor of 25% so a quiet passage still shows its band colour.
	return hsvToRGB(hueForFrequency(hz), 1, 0.25+0.75*level)
}

const (
	// ledMusicRest is the Music mode's glow with nothing playing. The mode
	// used to go dark between sounds, so every menu click lit the sticks for
	// a fifth of a second: a blink per button press.
	ledMusicRest = 0.25
	// ledMusicAttackSec and ledMusicReleaseSec ease the level like the
	// Microphone mode's: a beat swells the glow, a pause lets it settle.
	ledMusicAttackSec  = 0.06
	ledMusicReleaseSec = 0.45
	// ledMusicBandHold is how long a new frequency band must hold before the
	// colour follows it, ledMusicBandGap the least time between two changes:
	// the band of a single buffer flipped the colour several times a second.
	ledMusicBandHold = 1500 * time.Millisecond
	ledMusicBandGap  = 3 * time.Second
)

// ledMusic is the Music mode's eased level and settled colour band. LED loop
// (locked: a loop started right after a stop may overlap the old one).
var ledMusic struct {
	mu        sync.Mutex
	at        time.Time
	level     float64
	band      float64
	bandSet   bool
	bandAt    time.Time
	cand      float64
	candSet   bool
	candSince time.Time
}

// ledMusicColor is one frame of the Music mode: a steady glow that swells with
// whatever plays, in the colour of the music's settled band — or, on TrimUI
// rings where a colour change costs a dip (ledAnimHueCostly), in one colour:
// the one picked under Colour, else the cool blue. LED loop.
func ledMusicColor(s ledLoopSettings, now time.Time) (uint8, uint8, uint8) {
	sample := currentAudioSample()
	target, hz := 0.0, 0.0
	if age := now.Sub(sample.At); age >= 0 && age <= ledSilenceAfter {
		target, hz = levelFromRMS(sample.RMS), sample.Freq
	}
	m := &ledMusic
	m.mu.Lock()
	dt := now.Sub(m.at).Seconds()
	m.at = now
	if dt < 0 || dt > 1 {
		dt = 1 // the first frame, or after a pause: no slow fade from stale state
	}
	tau := ledMusicReleaseSec
	if target > m.level {
		tau = ledMusicAttackSec
	}
	m.level += (target - m.level) * (1 - math.Exp(-dt/tau))
	if target > 0 && hz > 0 {
		band := hueForFrequency(hz)
		switch {
		case !m.bandSet:
			m.band, m.bandSet, m.bandAt = band, true, now
		case band == m.band:
			m.candSet = false
		case !m.candSet || band != m.cand:
			m.cand, m.candSet, m.candSince = band, true, now
		case now.Sub(m.candSince) >= ledMusicBandHold && now.Sub(m.bandAt) >= ledMusicBandGap:
			m.band, m.bandAt, m.candSet = band, now, false
		}
	}
	band, level := hueForFrequency(0), m.level
	if m.bandSet {
		band = m.band
	}
	m.mu.Unlock()
	v := ledMusicRest + (1-ledMusicRest)*level
	if ledAnimHueCostly.Load() {
		if s.r != 0 || s.g != 0 || s.b != 0 {
			hue, _ := ledAnimSplit(s.r, s.g, s.b)
			ch := func(c uint8) uint8 { return uint8(math.Round(float64(c) * v)) }
			return ch(hue[0]), ch(hue[1]), ch(hue[2])
		}
		band = hueForFrequency(0)
	}
	return hsvToRGB(band, 1, v)
}

// ── Policies ───────────────────────────────────────────────────────────────
//
// Audio sync is one policy, not the whole feature. The others are device
// state the handheld already exposes: charge level, whether it is charging and
// the SoC temperature. They share the same writer and the same loop, so a new
// policy is a colour function, not a second LED stack.

const (
	ledPolicyAudio       = "audio"
	ledPolicyMic         = "mic" // the microphone (ledmic.go)
	ledPolicyBattery     = "battery"
	ledPolicyCharging    = "charging"
	ledPolicyTemperature = "temperature"
	ledPolicyCustom      = "custom"
)

// The stored keys live in the config's Custom map, where the Quick Settings
// row and a hand-edited config can both write them.
const (
	ledKeyPolicy = "led_policy"
	ledKeyColor  = "led_color"
	ledKeyEffect = "led_effect"
	// ledKeyBrightness is a percentage applied to the colour the policy chose;
	// see ledApplyBrightness in ledpanel.go.
	ledKeyBrightness = "led_brightness"
)

var ledPolicyOrder = []struct {
	key   string
	label string
}{
	{ledPolicyAudio, "Audio"},
	{ledPolicyMic, "Microphone"},
	{ledPolicyBattery, "Battery"},
	{ledPolicyCharging, "Charging"},
	{ledPolicyTemperature, "Temperature"},
	{ledPolicyCustom, "Custom"},
	{ledPolicyScreen, "Screen colours"}, // the picture's colours, in games too (ledscreen.go)
}

// ledPolicyKey normalises a stored policy; an unknown value falls back to audio
// rather than leaving the lights frozen.
func ledPolicyKey(raw string) string {
	wanted := strings.ToLower(strings.TrimSpace(raw))
	for _, p := range ledPolicyOrder {
		if p.key == wanted {
			return p.key
		}
	}
	return ledPolicyAudio
}

func ledPolicyLabel(key string) string {
	wanted := ledPolicyKey(key)
	for _, p := range ledPolicyOrder {
		if p.key == wanted {
			return p.label
		}
	}
	return "Audio"
}

func ledPolicyIndex(key string) int {
	wanted := ledPolicyKey(key)
	for i, p := range ledPolicyOrder {
		if p.key == wanted {
			return i
		}
	}
	return 0
}

func nextLEDPolicy(key string, dir int) string {
	i := ledPolicyIndex(key)
	if dir < 0 {
		i = (i + len(ledPolicyOrder) - 1) % len(ledPolicyOrder)
	} else {
		i = (i + 1) % len(ledPolicyOrder)
	}
	return ledPolicyOrder[i].key
}

// ledPolicyFromConfig reads the stored policy. A nil config is the startup/test
// case and gets the historical behaviour.
func ledPolicyFromConfig(config *Config) string {
	if config == nil {
		return ledPolicyAudio
	}
	if raw, ok := customString(config.Variables.Custom, ledKeyPolicy); ok {
		return ledPolicyKey(raw)
	}
	return ledPolicyAudio
}

// parseLEDHex accepts "#rrggbb" or "rrggbb"; anything else is rejected so a
// typo leaves the default colour instead of a black LED.
func parseLEDHex(raw string) (r, g, b uint8, ok bool) {
	s := strings.TrimPrefix(strings.TrimSpace(strings.ToLower(raw)), "#")
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8(v >> 16), uint8(v >> 8), uint8(v), true
}

// ledPulse is the Pulse effect's curve: a two-second cycle between about 35%
// and full brightness. Pure.
func ledPulse(now time.Time) float64 {
	phase := math.Sin(float64(now.UnixMilli()) / 1000.0 * math.Pi)
	return 0.35 + 0.65*(phase+1)/2
}

const (
	// ledSmoothPeriodMs is one slow breath of the Smooth effect (and of the
	// Charging lights): three times Pulse's, so it reads as a glow that
	// swells and settles, not a blink.
	ledSmoothPeriodMs = 6000
	// ledSmoothFloor is the dimmest point of a Smooth breath in perceived
	// brightness (0..1): the lights never go near dark.
	ledSmoothFloor = 0.7
	// ledSmoothGamma turns perceived brightness into LED level. An LED's
	// output looks roughly like level^(1/2.2) to the eye, so a curve eased
	// in perceived brightness has no fast-looking end.
	ledSmoothGamma = 2.2
)

// ledSmooth is the Smooth effect's curve: a raised cosine over
// ledSmoothPeriodMs, eased in perceived brightness from ledSmoothFloor to full
// and back, with no corner anywhere for the eye to catch. Returns the LED
// level, about 0.46..1. Pure.
func ledSmooth(now time.Time) float64 {
	phase := math.Mod(float64(now.UnixMilli()), ledSmoothPeriodMs) / ledSmoothPeriodMs
	if phase < 0 {
		phase++
	}
	ease := (1 - math.Cos(2*math.Pi*phase)) / 2
	return math.Pow(ledSmoothFloor+(1-ledSmoothFloor)*ease, ledSmoothGamma)
}

// ledHueLerp maps a value in [lo, hi] onto a hue in [from, to]. Values outside
// the band clamp, so a 2% battery is as red as 0%. Pure.
func ledHueLerp(value, lo, hi, from, to float64) float64 {
	if hi == lo {
		return to
	}
	t := (value - lo) / (hi - lo)
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return from + (to-from)*t
}

// ledPolicyColor is the pure core of every non-audio policy. Battery runs
// red → green across 10–80%, charging breathes, temperature runs green → red
// across 45–80 °C, and custom uses the stored colour with an optional pulse.
func ledPolicyColor(policy string, batteryPct int, charging bool, tempC float64, effect string, r, g, b uint8, now time.Time) (uint8, uint8, uint8) {
	switch policy {
	case ledPolicyBattery:
		pct := float64(batteryPct)
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		hue := ledHueLerp(pct, 10, 80, 0, 0.33)
		return hsvToRGB(hue, 1, 0.9)
	case ledPolicyCharging:
		if !charging {
			return 0, 0, 0
		}
		// The slow Smooth breath: on the old two-second pulse the charging
		// sticks looked like they were blinking.
		return hsvToRGB(0.33, 1, ledSmooth(now))
	case ledPolicyTemperature:
		hue := ledHueLerp(tempC, 45, 80, 0.33, 0)
		return hsvToRGB(hue, 1, 0.9)
	case ledPolicyCustom:
		switch strings.ToLower(strings.TrimSpace(effect)) {
		case "smooth":
			// Only the level moves, never the hue: the TrimUI rings re-arm
			// (a visible blink) on a hue change, not on a level change.
			level := ledSmooth(now)
			return uint8(math.Round(float64(r) * level)), uint8(math.Round(float64(g) * level)), uint8(math.Round(float64(b) * level))
		case "pulse":
			level := ledPulse(now)
			return uint8(float64(r) * level), uint8(float64(g) * level), uint8(float64(b) * level)
		case "rainbow":
			if ledAnimHueCostly.Load() {
				// The TrimUI rings would dip for every step of a turning
				// wheel: a colour at a time instead, each fading through dark
				// into the next.
				return ledRainbowSteps(now)
			}
			// One full turn every twelve seconds: a glow, not a strobe.
			phase := math.Mod(float64(now.UnixMilli())/12000.0, 1)
			if phase < 0 {
				phase += 1
			}
			return hsvToRGB(phase, 1, 0.9)
		}
		return r, g, b
	}
	return 0, 0, 0
}

const (
	// ledRainbowStepMs is how long the stepped Rainbow holds each of its six
	// colours, ledRainbowEdgeMs how long it takes to fade out of one (and into
	// the next).
	ledRainbowStepMs = 6000
	ledRainbowEdgeMs = 600
)

// ledRainbowSteps is the Rainbow effect where a colour change costs the rings
// a dip: six pure colours in turn, each held, the change made at dark so the
// rings never re-arm a lit colour. Pure.
func ledRainbowSteps(now time.Time) (uint8, uint8, uint8) {
	ms := math.Mod(float64(now.UnixMilli()), 6*ledRainbowStepMs)
	if ms < 0 {
		ms += 6 * ledRainbowStepMs
	}
	step := math.Floor(ms / ledRainbowStepMs)
	in := ms - step*ledRainbowStepMs
	edge := math.Min(in, ledRainbowStepMs-in)
	level := 0.9
	if edge < ledRainbowEdgeMs {
		e := edge / ledRainbowEdgeMs
		level *= e * e * (3 - 2*e)
	}
	// Whole sixths of the wheel are pure colours, whose hue no level rounds
	// away.
	return hsvToRGB(step/6, 1, level)
}

// ── LED devices ────────────────────────────────────────────────────────────

type ledMode int

const (
	ledModeMultiIntensity ledMode = iota // /sys/class/leds/<dev>/multi_intensity
	ledModeColor                         // /sys/class/leds/<dev>/color
	ledModeBrightness                    // /sys/class/leds/<dev>/brightness only
	ledModeAnim                          // /sys/class/led_anim, the TrimUI stick rings (ledanim.go)
)

type ledDevice struct {
	Name          string
	Dir           string
	Mode          ledMode
	Max           int
	HasBrightness bool
}

// addressableLEDName reports whether a brightness-only LED looks like a stick or
// ring light. Colour-capable LEDs are accepted regardless of name; a plain
// brightness LED is only pulsed when the device says it is decorative.
func addressableLEDName(name string) bool {
	n := strings.ToLower(name)
	for _, hint := range []string{"rgb", "joy", "stick", "stk", "ring", "gamepad", "analog"} {
		if strings.Contains(n, hint) {
			return true
		}
	}
	return false
}

// discoverLEDs lists the LEDs the sync may drive. Only direct children of root
// are considered (sysfsClassChildren: the kernel's class links are followed,
// plain files are not devices), and every candidate must be writable by this
// process.
func discoverLEDs(root string) []ledDevice {
	var devs []ledDevice
	if root == ledRootDir {
		// The TrimUI rings live outside the LED class (ledanim.go).
		if dev, ok := classifyLEDAnim(ledAnimDir); ok {
			devs = append(devs, dev)
		}
	}
	names, err := sysfsClassChildren(root)
	if err != nil {
		return devs
	}

	if devs == nil {
		devs = make([]ledDevice, 0, len(names))
	}
	for _, name := range names {
		dir := filepath.Join(root, name)
		dev, ok := classifyLED(dir, name)
		if !ok {
			continue
		}
		devs = append(devs, dev)
	}
	return devs
}

// classifyLED decides how one LED is written. Pure filesystem reads.
func classifyLED(dir, name string) (ledDevice, bool) {
	dev := ledDevice{Name: name, Dir: dir, Max: 255}
	dev.HasBrightness = canWriteFile(filepath.Join(dir, "brightness"))
	if v, ok := readLEDInt(filepath.Join(dir, "max_brightness")); ok && v > 0 {
		dev.Max = v
	}
	if canWriteFile(filepath.Join(dir, "multi_intensity")) {
		dev.Mode = ledModeMultiIntensity
		return dev, true
	}
	if canWriteFile(filepath.Join(dir, "color")) {
		dev.Mode = ledModeColor
		return dev, true
	}
	if dev.HasBrightness && addressableLEDName(name) {
		dev.Mode = ledModeBrightness
		return dev, true
	}
	return ledDevice{}, false
}

func readLEDInt(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, false
	}
	return v, true
}

// applyLED writes one colour to one device. Brightness-mode devices show the
// brightest channel; colour-capable devices get the full RGB value. r==g==b==0
// means "off", which also clears brightness because some multicolor drivers keep
// showing the intensity while brightness is non-zero.
func applyLED(dev ledDevice, r, g, b uint8) error {
	off := r == 0 && g == 0 && b == 0
	switch dev.Mode {
	case ledModeAnim:
		return applyLEDAnim(dev, r, g, b)
	case ledModeMultiIntensity:
		if err := writeLEDFile(filepath.Join(dev.Dir, "multi_intensity"),
			fmt.Sprintf("%d %d %d", r, g, b)); err != nil {
			return err
		}
		if dev.HasBrightness {
			level := 0
			if !off {
				level = dev.Max
			}
			return writeLEDFile(filepath.Join(dev.Dir, "brightness"), strconv.Itoa(level))
		}
		return nil
	case ledModeColor:
		if err := writeLEDFile(filepath.Join(dev.Dir, "color"),
			fmt.Sprintf("#%02x%02x%02x", r, g, b)); err != nil {
			return err
		}
		if dev.HasBrightness {
			level := 0
			if !off {
				level = dev.Max
			}
			return writeLEDFile(filepath.Join(dev.Dir, "brightness"), strconv.Itoa(level))
		}
		return nil
	default:
		level := 0
		if !off {
			peak := r
			if g > peak {
				peak = g
			}
			if b > peak {
				peak = b
			}
			level = int(math.Round(float64(dev.Max) * float64(peak) / 255))
			if level < 1 {
				level = 1
			}
		}
		return writeLEDFile(filepath.Join(dev.Dir, "brightness"), strconv.Itoa(level))
	}
}

func writeLEDFile(path, value string) error {
	return os.WriteFile(path, []byte(value), 0o644)
}

// ledSyncAvailable reports whether this device has any LED the sync can drive.
func ledSyncAvailable() bool {
	return len(discoverLEDs(ledRootDir)) > 0
}

// ── Loop ───────────────────────────────────────────────────────────────────

var (
	ledSyncMu      sync.Mutex
	ledSyncStop    chan struct{}
	ledSyncDevices []ledDevice
	// ledSyncDone is closed when the newest loop has finished handing the
	// lights back; a loop started right after a stop waits for the old one.
	ledSyncDone chan struct{}
)

// LEDSyncRunning reports whether the animation loop is active.
func LEDSyncRunning() bool {
	ledSyncMu.Lock()
	defer ledSyncMu.Unlock()
	return ledSyncStop != nil
}

// SetLEDSync starts or stops the animation. Starting fails when there is nothing
// to drive, which the caller surfaces instead of pretending it worked.
func SetLEDSync(on bool) error {
	ledSyncMu.Lock()
	defer ledSyncMu.Unlock()
	if !on {
		if ledSyncStop != nil {
			close(ledSyncStop)
			ledSyncStop = nil
			ledSyncDevices = nil
			// Wait (briefly) for the loop to hand the lights back: the exit
			// paths call this and the process is often gone a moment later,
			// which left the TrimUI rings on JukaHub's last colour.
			select {
			case <-ledSyncDone:
			case <-time.After(ledStopWait):
			}
		}
		return nil
	}
	if ledSyncStop != nil {
		return nil
	}
	devs := discoverLEDs(ledRootDir)
	if len(devs) == 0 {
		return fmt.Errorf("no addressable LED under %s", ledRootDir)
	}
	// The loop reads a copy of the settings, never the config (see
	// ledLoopSettings); publish it before the first frame.
	syncLEDLoopSettings(appConfig)
	stop := make(chan struct{})
	done := make(chan struct{})
	prev := ledSyncDone
	ledSyncStop = stop
	ledSyncDone = done
	ledSyncDevices = devs
	go runLEDLoop(stop, done, prev, devs)
	startLEDWakeWatch()
	return nil
}

// ledStopWait bounds how long stopping waits for the loop's hand-back.
const ledStopWait = 250 * time.Millisecond

// StartLEDSyncIfEnabled restores the saved setting at launch.
func StartLEDSyncIfEnabled(config *Config) {
	// The panel's saved contrast/saturation/exposure/colour temperature ride
	// on this startup hook (displaytune.go); they need no lights.
	displayTuneApplyStartup(config)
	if config == nil || !config.Variables.LEDSync {
		return
	}
	if err := SetLEDSync(true); err != nil {
		LogScene("led").Warn("LED sync unavailable", "err", err)
	}
}

// ledTempCache keeps the thermal-zone read off the 25 fps path: temperature
// moves slowly, and a sysfs read per frame on the handheld is pure waste.
var ledTempState struct {
	sync.Mutex
	value float64
	at    time.Time
}

func ledTemperatureC() float64 {
	ledTempState.Lock()
	defer ledTempState.Unlock()
	if time.Since(ledTempState.at) < 2*time.Second {
		return ledTempState.value
	}
	if v, ok := cpuTempValueC(); ok {
		ledTempState.value = v
	} else {
		ledTempState.value = 0
	}
	ledTempState.at = time.Now()
	return ledTempState.value
}

// ledLoopSettings is the part of the config the LED loop needs. The loop runs on
// its own goroutine while the LED panel, Quick Settings and a config reload write
// config.Variables.Custom — a plain map — on the render thread, and a map read
// racing a write is a fatal runtime error, not a stale value. The loop therefore
// never touches the config: it reads this copy, which syncLEDLoopSettings
// refreshes from the render thread.
type ledLoopSettings struct {
	policy     string
	effect     string
	r, g, b    uint8
	brightness int
	// micSensitivity is read by ledMicTick on the main thread, kept here so
	// the mode and its sensitivity come from one published copy.
	micSensitivity string
}

// ledLoopSettingsRefresh is how often the main loop republishes the settings
// while the lights run: a panel change shows within a quarter second, and the
// render thread does not re-parse four config values every frame.
const ledLoopSettingsRefresh = 250 * time.Millisecond

const (
	// ledRetryAfter is the wait before a device whose write failed is tried
	// again.
	ledRetryAfter = 2 * time.Second
	// ledKeyAnim marks a ring device in lastKey; no 24-bit colour equals it.
	ledKeyAnim = 1 << 24
	// ledSteadyFrames of one colour (a second at 25 fps) slow the loop to
	// ledIdleInterval until the colour moves: lights that are not animating
	// need not wake the CPU 25 times a second. Rings mid-dip or mid-probe keep
	// the fast clock (ledAnimBusy).
	ledSteadyFrames = 25
	ledIdleInterval = 200 * time.Millisecond
)

var ledLoopState struct {
	sync.Mutex
	settings ledLoopSettings
	synced   time.Time
}

// ledLoopSettingsFrom reads the LED settings out of config. Render thread (or a
// test that owns the config) only.
func ledLoopSettingsFrom(config *Config) ledLoopSettings {
	s := ledLoopSettings{
		policy:         ledPolicyFromConfig(config),
		effect:         "solid",
		brightness:     ledBrightnessFromConfig(config),
		micSensitivity: ledMicSensitivityFromConfig(config),
	}
	if config != nil {
		s.effect, _ = customString(config.Variables.Custom, ledKeyEffect)
		if hex, ok := customString(config.Variables.Custom, ledKeyColor); ok {
			if r, g, b, ok := parseLEDHex(hex); ok {
				s.r, s.g, s.b = r, g, b
			}
		}
	}
	return s
}

// syncLEDLoopSettings publishes config's LED settings to the loop. Render thread.
func syncLEDLoopSettings(config *Config) {
	s := ledLoopSettingsFrom(config)
	// Follow screen brightness, and Celebrate achievements (ledsilky.go).
	s.brightness = ledSilkyPublish(config, s.brightness)
	ledLoopState.Lock()
	ledLoopState.settings = s
	ledLoopState.synced = time.Now()
	ledLoopState.Unlock()
	// The indicators' and Screen colours' settings (ledindicators.go).
	ledExtrasPublish(config)
	// Lights in games (power_options.go).
	powerOptLEDPublish(config)
}

// syncLEDLoopSettingsIfDue is the main loop's throttled refresh, so every writer
// of the LED keys (panel, Quick Settings, hot reload) reaches the lights without
// each one needing its own hook. Free when the lights are off.
func syncLEDLoopSettingsIfDue(config *Config, now time.Time) {
	if !LEDSyncRunning() {
		return
	}
	ledLoopState.Lock()
	due := now.Sub(ledLoopState.synced) >= ledLoopSettingsRefresh
	ledLoopState.Unlock()
	if due {
		syncLEDLoopSettings(config)
	}
}

// currentLEDLoopSettings is the loop's read of the published copy.
func currentLEDLoopSettings() ledLoopSettings {
	ledLoopState.Lock()
	defer ledLoopState.Unlock()
	return ledLoopState.settings
}

// ledFrameColor returns the colour for one loop tick under the given settings.
// Audio keeps its own analysis path; every other policy reads device state.
// Extracted so the policy maths is testable without a loop or a device.
func ledFrameColor(s ledLoopSettings, now time.Time) (uint8, uint8, uint8) {
	r, g, b := ledFrameColorRaw(s, now)
	return ledApplyBrightness(r, g, b, s.brightness)
}

// ledFrameColorRaw is the colour before the style panel's brightness trim.
func ledFrameColorRaw(s ledLoopSettings, now time.Time) (uint8, uint8, uint8) {
	if s.policy == ledPolicyAudio {
		return ledMusicColor(s, now)
	}
	if s.policy == ledPolicyScreen {
		if s.brightness <= 0 {
			return 0, 0, 0 // Off: the picture is not read for a dark ring
		}
		return ledScreenColor(now) // the picture's edges (ledscreen.go)
	}
	if s.policy == ledPolicyMic {
		// Already gated, scaled and smoothed on the main thread (ledmic.go).
		sample := currentLEDMicSample()
		level := 0.0
		if time.Since(sample.At) <= ledMicStaleAfter {
			level = sample.Level
		}
		// Always on, brighter with a voice (ledmic.go).
		return ledMicColor(s, level, now)
	}
	temp := 0.0
	if s.policy == ledPolicyTemperature {
		temp = ledTemperatureC()
	}
	// The charger reading settled (ledChargingSteady): one that flaps at a
	// full battery made the Charging mode blink dark and green.
	return ledPolicyColor(s.policy, getBatteryPercent(), ledChargingSteady(now), temp, s.effect, s.r, s.g, s.b, now)
}

// runLEDLoop animates the lights until stop is closed, then blanks them (the
// TrimUI rings get the firmware's colour back) so the device does not sit
// frozen on the last colour.
// done is closed once that is finished; prev, the previous loop's done, is
// waited for (briefly) before the first frame, so its hand-back cannot land on
// top of this loop's first colour.
func runLEDLoop(stop <-chan struct{}, done chan<- struct{}, prev <-chan struct{}, devs []ledDevice) {
	defer close(done)
	if prev != nil {
		select {
		case <-prev:
		case <-time.After(time.Second):
		}
	}
	ticker := time.NewTicker(ledFrameInterval)
	defer ticker.Stop()

	lastKey := make(map[string]uint32, len(devs))
	// failing marks the devices whose last write failed, so a broken LED logs
	// once, not 25 times a second.
	failing := make(map[string]bool, len(devs))
	// retryAt holds a failed device back for ledRetryAfter: a write that
	// failed (a node busy while the handheld wakes) is tried again, instead of
	// leaving the light wrong until its colour next changes.
	retryAt := make(map[string]time.Time, len(devs))
	var lastRaw [3]uint8
	steady, slow := 0, false
	for {
		select {
		case <-stop:
			for _, dev := range devs {
				if dev.Mode == ledModeAnim {
					// The rings go back to the firmware's colour, not dark.
					releaseLEDAnim(dev)
					continue
				}
				_ = applyLED(dev, 0, 0, 0)
			}
			// Screen colours' framebuffer reader (ledscreen.go).
			ledScreenRelease()
			return
		case <-ticker.C:
			// While a game owns the screen there is no JukaHub UI to light: keep
			// the frame clock but stop writing sysfs thirty times a second. See
			// backgroundwork.go. The one exception is Juka over a paused game
			// (the in-game assistant): its layer draws until it has faded out
			// (ledjuka.go).
			// So do the indicators and Screen colours in a game
			// (ledindicators.go).
			now := time.Now()
			overGame := backgroundPaused()
			settings := currentLEDLoopSettings()
			layers := ledLayersNow(settings, now, overGame)
			// Lights in games Off (power_options.go): over a game only the
			// indicators light, and a frame with none is dark, not handed back.
			layers, gameDark := ledGamesOffLayers(layers, now)
			if overGame && !gameDark && !ledJukaHolds(now) && !layers.holds() {
				// Hand the lights back once instead of leaving them frozen on
				// the last frame: the rings get the firmware's colour, the
				// others go dark. The first frame back repaints everything.
				if len(lastKey) > 0 {
					for _, dev := range devs {
						if dev.Mode == ledModeAnim {
							releaseLEDAnim(dev)
						} else {
							_ = applyLED(dev, 0, 0, 0)
						}
					}
					clear(lastKey)
				}
				continue
			}
			// The user's mode, with Juka's layer over it (ledjuka.go) and the
			// indicators over both (ledindicators.go).
			rawR, rawG, rawB := ledLayersFrame(settings, layers, now, overGame)
			if gameDark {
				rawR, rawG, rawB = 0, 0, 0
			}
			if cur := [3]uint8{rawR, rawG, rawB}; cur == lastRaw && len(retryAt) == 0 {
				steady++
			} else {
				lastRaw, steady = cur, 0
			}
			if want := steady >= ledSteadyFrames && !ledAnimBusy(devs); want != slow {
				slow = want
				if slow {
					ticker.Reset(ledIdleInterval)
				} else {
					ticker.Reset(ledFrameInterval)
				}
			}
			// Quantise to 32 steps per channel: visually identical, far fewer
			// sysfs writes.
			r, g, b := quantiseLEDChannel(rawR), quantiseLEDChannel(rawG), quantiseLEDChannel(rawB)
			key := uint32(r)<<16 | uint32(g)<<8 | uint32(b)
			for _, dev := range devs {
				if failing[dev.Dir] && now.Before(retryAt[dev.Dir]) {
					continue
				}
				var err error
				if dev.Mode == ledModeAnim {
					// The rings' writer splits hue from level and skips what
					// did not change itself; it gets the colour before
					// quantising (a quantised dim colour has a different hue)
					// and every frame: its dips, read-backs and steady check
					// run on this clock.
					err = applyLED(dev, rawR, rawG, rawB)
					lastKey[dev.Dir] = ledKeyAnim
				} else {
					if lastKey[dev.Dir] == key {
						continue
					}
					// One unwritable LED must not stop the others.
					err = applyLED(dev, r, g, b)
					if err == nil {
						lastKey[dev.Dir] = key
					}
				}
				if err != nil {
					delete(lastKey, dev.Dir)
					retryAt[dev.Dir] = now.Add(ledRetryAfter)
					if !failing[dev.Dir] {
						failing[dev.Dir] = true
						LogScene("led").Warn("LED write failed", "device", dev.Name, "err", err)
					}
					continue
				}
				failing[dev.Dir] = false
				delete(retryAt, dev.Dir)
			}
		}
	}
}

// quantiseLEDChannel snaps an 8-bit channel to 32 steps. The result is clamped
// because rounding 255 up to 256 would wrap to 0 and switch the LED off at full
// volume.
func quantiseLEDChannel(v uint8) uint8 {
	q := (int(v) + 4) / 8 * 8
	if q > 255 {
		q = 255
	}
	return uint8(q)
}
