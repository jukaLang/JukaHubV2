package main

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// --- UI sound effects ---
//
// The interface's sounds are soft "tocks" in the iOS manner, not beeps. Each one
// is a short sine body (a little triangle mixed in for presence) whose pitch
// glides down from the attack, an exponential decay, and about a millisecond of
// band-passed noise on the leading edge: the tap a finger makes on glass. The
// old navigation sound was a flat sine with a linear envelope, which the
// handheld's small speaker turned into a hard click.
//
// The six variants are one family: navigate is the lightest and shortest,
// activate the fullest, back a softer step down, toggle a two-part click-clack,
// error two low falling knocks and success a tock answered by a brighter, longer
// tone. Every buffer starts and ends at silence (a 1.5 ms raised-cosine attack,
// a 3 ms fade to zero), so nothing clicks.
//
// They are synthesised once, when the device opens (bootSfxPrepare, a boot
// step), at the device's own rate. A key press then only copies a finished
// buffer into SDL's queue: no maths and no allocation on the press.
//
// The device is a plain SDL2 queue (SDL_QueueAudio) in mono S16 — the format
// the trophy chime and the alarm queue too. Every function here is
// non-blocking and silent when no audio device is available, so the app never
// hangs or crashes on mute hardware.
//
// Every output here goes through outOpen/outQueue/... (audioroute.go) rather
// than SDL directly, so it can move to a Bluetooth headset and back.

var (
	audioInitOnce   sync.Once
	audioDev        sdl.AudioDeviceID
	audioSampleRate int32 = 48000
	audioAvailable  bool
	audioMutex      sync.Mutex
)

// initAudioDevice lazily opens the default output device. It runs once and
// only ever touches SDL audio APIs; if opening fails, audioAvailable stays
// false and all subsequent calls are no-ops.
//
// 48 kHz is asked for because it is what the video device and most mixers run
// at (no resampling in ALSA's plug layer) and a 512-sample buffer is then about
// 11 ms of latency. Only the rate may change: everything queued here is mono
// S16, and a device that came up stereo (the old AUDIO_ALLOW_CHANNELS_CHANGE)
// played every sound an octave high and half as long, so SDL converts the
// channel count itself instead.
func initAudioDevice() {
	desired := sdl.AudioSpec{
		Freq:     audioSampleRate,
		Format:   sdl.AUDIO_S16SYS,
		Channels: 1,
		Samples:  512,
	}
	var obtained sdl.AudioSpec
	id, err := outOpen(&desired, &obtained, sdl.AUDIO_ALLOW_FREQUENCY_CHANGE)
	if err != nil || id == 0 {
		logWarn("audio", "no UI sound device: %v", err)
		return
	}
	outPause(id, false)
	audioDev = id
	if obtained.Freq > 0 {
		audioSampleRate = obtained.Freq
	}
	audioAvailable = true
}

// ── UI sound settings ────────────────────────────────────────────────────

const (
	// bootSfxEnabledKey and bootSfxVolumeKey are the Custom settings for the
	// UI sounds: on/off (missing means on) and a 0..100 volume (missing means
	// 100, the level the sounds were designed at). Settings shows them as
	// "Interface sounds" (setmodel.go); the trophy chime follows them too
	// (trophy_sound.go). The alarm is not a UI sound and never reads them.
	bootSfxEnabledKey = "uiSounds"
	bootSfxVolumeKey  = "uiSoundVolume"
	// notifSoundKey names the sound a notification plays: a sound-pack name
	// (soundpack.go — "chime", "confirm", "cancel", "trophy", "alarm" and
	// their quiet "-soft" variants), or "" for the by-event answer (the error
	// tock for error/warning notifications, the success tock for success and
	// scene-switch ones). Missing means by event.
	notifSoundKey = "notifSound"
	// trophySoundKey names the trophy chime's sound: a sound-pack name, or ""
	// for the tier chime (bronze..platinum) the game handed over. Missing means
	// the tier chime.
	trophySoundKey = "trophySound"
)

var (
	// bootSfxMuted is the inverse of the on/off setting, so its zero value is
	// "sounds on" before any config has been read.
	bootSfxMuted atomic.Bool
	// bootSfxLevel is the volume in percent; bootSfxLevelSet tells a stored 0
	// (muted by the slider) from "not read yet".
	bootSfxLevel    atomic.Int32
	bootSfxLevelSet atomic.Bool
)

// bootSfxBind reads the two settings from config. It is cheap (two map
// lookups) and runs on the main thread once a second (alarmCheck), so a switch
// flipped in Settings — config scene or Go-owned page — applies within a second
// without either having to call into this file.
func bootSfxBind(config *Config) {
	if config == nil {
		return
	}
	quietModeBind(config)
	// Video over games: the live switch the launch plans read (videopip.go).
	videoOverGameBind(config)
	on := true
	if v, ok := customValue(config.Variables.Custom, bootSfxEnabledKey); ok {
		on = bootSfxParseBool(v, true)
	}
	pct := 100
	if v, ok := customValue(config.Variables.Custom, bootSfxVolumeKey); ok {
		if n, ok := bootSfxParsePercent(v); ok {
			pct = n
		}
	}
	bootSfxApply(on, pct)
	notifVolumeBind(config)
	// A notification or trophy sound that is a track from the user's music is
	// decoded ahead of the first notification that needs it (soundmusic.go).
	musicSoundWarm(notifSoundIn(config))
	musicSoundWarm(trophySoundIn(config))
	// Spatial audio's settings ride the same bind (spatial.go), and so do
	// the music-in-games ones (musicgame.go).
	spatialBind(config)
	musicGameBind(config)
}

// bootSfxApply sets the live state without touching any config.
func bootSfxApply(on bool, pct int) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	bootSfxMuted.Store(!on)
	bootSfxLevel.Store(int32(pct))
	bootSfxLevelSet.Store(true)
}

// bootSfxSetPrefs is the setter a settings page calls: it writes both values
// into config (as the strings a toggle writes) and applies them at once. Saving
// the user config is the caller's job, through its usual save path.
func bootSfxSetPrefs(config *Config, on bool, pct int) {
	bootSfxApply(on, pct)
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[bootSfxEnabledKey] = strconv.FormatBool(on)
	config.Variables.Custom[bootSfxVolumeKey] = strconv.Itoa(bootSfxVolume())
}

// bootSfxEnabled reports whether UI sounds play at all.
func bootSfxEnabled() bool { return !bootSfxMuted.Load() && bootSfxVolume() > 0 }

// notifVolumeKey is how loud a notification is: its own percent, so a message
// can be heard over a game's music while the interface clicks stay quiet.
// Missing means the interface sound level, the answer before this setting.
const notifVolumeKey = "notifVolume"

var (
	// notifLevel is the notification volume in percent, notifLevelSet telling
	// "not set yet" from a stored 0 (notifications off).
	notifLevel    atomic.Int32
	notifLevelSet atomic.Bool
)

// notifVolumePercent is the notification volume in percent of full scale.
// With nothing stored it follows the interface sound level, so a device that
// never touched the setting sounds exactly as it did before.
func notifVolumePercent() int {
	if !notifLevelSet.Load() {
		return bootSfxVolume()
	}
	return int(notifLevel.Load())
}

// notifVolumeBind reads the notification volume from config; bootSfxBind runs
// it once a second, so a change applies without a restart.
func notifVolumeBind(c *Config) {
	pct := bootSfxVolume()
	set := false
	if c != nil {
		if v, ok := customValue(c.Variables.Custom, notifVolumeKey); ok {
			if n, ok := bootSfxParsePercent(v); ok {
				pct, set = n, true
			}
		}
	}
	notifLevel.Store(int32(pct))
	notifLevelSet.Store(set)
}

// notifVolumeSetPrefs writes the notification volume and applies it at once.
func notifVolumeSetPrefs(config *Config, pct int) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	notifLevel.Store(int32(pct))
	notifLevelSet.Store(true)
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[notifVolumeKey] = strconv.Itoa(pct)
}

// bootSfxVolume is the UI sound volume in percent.
func bootSfxVolume() int {
	if !bootSfxLevelSet.Load() {
		return 100
	}
	return int(bootSfxLevel.Load())
}

// bootSfxParseBool reads a switch value in any of the shapes a config holds
// (bool, "true"/"on"/"yes", a number); anything unreadable keeps def.
func bootSfxParseBool(v interface{}, def bool) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case int:
		return t != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true", "on", "yes", "1":
			return true
		case "false", "off", "no", "0":
			return false
		}
	}
	return def
}

// bootSfxParsePercent reads a 0..100 volume: a number, a numeric string, with
// or without a trailing %, or a 0..1 fraction. Only a value written as one is a
// fraction — a number strictly between 0 and 1, or a string with a decimal
// point and no % ("0.5", "1.0") — so "1" stays 1% while "1.0" is full volume.
func bootSfxParsePercent(v interface{}) (int, bool) {
	var f float64
	fraction := false
	switch t := v.(type) {
	case float64:
		f = t
		fraction = t > 0 && t < 1
	case int:
		f = float64(t)
	case string:
		s := strings.TrimSpace(t)
		percent := strings.HasSuffix(s, "%")
		s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
		parsed, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, false
		}
		f = parsed
		fraction = !percent && strings.Contains(s, ".") && parsed <= 1
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if fraction {
		f *= 100
	}
	if f < 0 {
		f = 0
	}
	if f > 100 {
		f = 100
	}
	return int(math.Round(f)), true
}

// notifSoundIn returns the notification sound's name from the config, or ""
// for the by-event answer.
func notifSoundIn(c *Config) string {
	if c == nil {
		return ""
	}
	s, _ := customString(c.Variables.Custom, notifSoundKey)
	return s
}

// notifSoundSet writes the notification sound's name into the config.
func notifSoundSet(c *Config, name string) {
	if c == nil {
		return
	}
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	c.Variables.Custom[notifSoundKey] = name
}

// trophySoundIn returns the trophy chime's sound name from the config, or ""
// for the tier chime.
func trophySoundIn(c *Config) string {
	if c == nil {
		return ""
	}
	s, _ := customString(c.Variables.Custom, trophySoundKey)
	return s
}

// trophySoundSet writes the trophy chime's sound name into the config.
func trophySoundSet(c *Config, name string) {
	if c == nil {
		return
	}
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	c.Variables.Custom[trophySoundKey] = name
}

// notifSoundScore resolves the notification sound the config asks for into a
// rendered score; ok is false for the by-event answer ("", or an unknown name),
// which keeps the error/success tocks.
func notifSoundScore(c *Config) (soundScore, bool) {
	name := notifSoundIn(c)
	if name == "" {
		return soundScore{}, false
	}
	score, err := soundPackScore(name)
	if err != nil {
		return soundScore{}, false
	}
	return score, true
}

// trophySoundScore resolves the trophy chime's sound the config asks for into
// a rendered score; ok is false for "" (the tier chime).
func trophySoundScore(c *Config) (soundScore, bool) {
	name := trophySoundIn(c)
	if name == "" {
		return soundScore{}, false
	}
	score, err := soundPackScore(name)
	if err != nil {
		return soundScore{}, false
	}
	return score, true
}

// ── Synthesis ────────────────────────────────────────────────────────────

// bootSfxKind names one UI sound.
type bootSfxKind int

const (
	bootSfxNav bootSfxKind = iota
	bootSfxActivate
	bootSfxBack
	bootSfxToggle
	bootSfxError
	bootSfxSuccess
	// JukaLand's own feedback: digging, building and finding ore sound like
	// the world, not like a menu row. They ride the same switch, volume and
	// Quiet Mode as every other interface sound, and carry no haptic — digging
	// repeats every sixth of a second, which would buzz the handheld.
	bootSfxDig
	bootSfxPlace
	bootSfxOre
	// bootSfxJoin is a friend walking into the world: a soft two-note ping
	// going up, quieter than an ore so it never interrupts a dig.
	bootSfxJoin
	bootSfxKindCount
)

// bootSfxTock is one tap of a UI sound.
type bootSfxTock struct {
	at      float64 // start, seconds from the beginning of the sound
	startHz float64 // pitch at the attack
	endHz   float64 // pitch the glide settles on
	glide   float64 // time constant of the downward glide, seconds
	decay   float64 // time constant of the body's decay, seconds
	length  float64 // seconds until the tail has been faded to silence
	level   float64 // peak of the body, fraction of full scale
	click   float64 // level of the noise transient, relative to level
	tri     float64 // 0 = pure sine body, 1 = triangle (more presence)
}

// bootSfxScore is the family. Levels stay well under full scale: the handheld's
// speaker is small and close to the face, and a tap that is felt more than
// heard is the point.
func bootSfxScore(kind bootSfxKind) []bootSfxTock {
	switch kind {
	case bootSfxActivate:
		return []bootSfxTock{{0, 285, 172, 0.007, 0.011, 0.042, 0.30, 0.45, 0.25}}
	case bootSfxBack:
		return []bootSfxTock{{0, 238, 150, 0.008, 0.010, 0.038, 0.24, 0.30, 0.15}}
	case bootSfxToggle:
		return []bootSfxTock{
			{0, 320, 232, 0.004, 0.006, 0.024, 0.22, 0.50, 0.30},
			{0.032, 262, 196, 0.005, 0.008, 0.030, 0.17, 0.35, 0.20},
		}
	case bootSfxError:
		return []bootSfxTock{
			{0, 228, 160, 0.010, 0.014, 0.052, 0.30, 0.30, 0.35},
			{0.088, 198, 128, 0.012, 0.018, 0.062, 0.28, 0.25, 0.35},
		}
	case bootSfxSuccess:
		return []bootSfxTock{
			{0, 300, 252, 0.006, 0.012, 0.046, 0.24, 0.35, 0.15},
			{0.074, 452, 392, 0.006, 0.030, 0.112, 0.20, 0.22, 0.05},
		}
	case bootSfxDig:
		// An earthy thunk: a low body and a lot of grit. A held mine repeats
		// it every 170 ms, so it stays short and well under full scale.
		return []bootSfxTock{{0, 150, 98, 0.012, 0.022, 0.080, 0.30, 0.60, 0.45}}
	case bootSfxPlace:
		// A wooden tap: shorter and brighter than the dig, so building is
		// told apart from breaking with the speaker alone.
		return []bootSfxTock{{0, 540, 396, 0.005, 0.009, 0.040, 0.24, 0.55, 0.35}}
	case bootSfxOre:
		// Two bright notes going up: the world saying that one was worth the
		// climb down.
		return []bootSfxTock{
			{0, 668, 640, 0.006, 0.030, 0.105, 0.22, 0.20, 0.05},
			{0.085, 1000, 956, 0.006, 0.045, 0.155, 0.18, 0.12, 0},
		}
	case bootSfxJoin:
		// A friend arriving: two soft notes a fourth apart, going up. Lower
		// and quieter than the ore chime, so it is a greeting rather than a
		// reward.
		return []bootSfxTock{
			{0, 587, 594, 0.008, 0.032, 0.105, 0.18, 0.10, 0.10},
			{0.068, 784, 792, 0.008, 0.045, 0.150, 0.15, 0.08, 0.05},
		}
	}
	return []bootSfxTock{{0, 310, 205, 0.006, 0.008, 0.030, 0.20, 0.35, 0.15}}
}

const (
	bootSfxAttack  = 0.0015 // raised-cosine attack, seconds
	bootSfxRelease = 0.003  // fade to zero at the end of every tock, seconds
	bootSfxTapTau  = 0.0012 // decay of the noise transient, seconds
)

// bootSfxPCM synthesises one UI sound as mono signed 16-bit little-endian
// samples at rate. The noise is a fixed xorshift sequence, so a sound is the
// same buffer on every launch and the tests can pin it.
func bootSfxPCM(rate int32, kind bootSfxKind) []byte {
	if rate <= 0 {
		return nil
	}
	sr := float64(rate)
	score := bootSfxScore(kind)
	total := 0.0
	for _, t := range score {
		if end := t.at + t.length; end > total {
			total = end
		}
	}
	n := int(math.Ceil(total * sr))
	if n <= 0 {
		return nil
	}
	mix := make([]float64, n)
	seed := uint32(0x9E3779B9) ^ uint32(kind+1)*0x85EBCA6B
	// One-pole filter coefficients: a low-pass near 3.5 kHz and a slower one
	// near 600 Hz; their difference is the band the tap sits in.
	lpFast := 1 - math.Exp(-2*math.Pi*3500/sr)
	lpSlow := 1 - math.Exp(-2*math.Pi*600/sr)
	for _, tk := range score {
		start := int(tk.at * sr)
		length := int(tk.length * sr)
		phase := 0.0
		fast, slow := 0.0, 0.0
		for i := 0; i < length && start+i < n; i++ {
			t := float64(i) / sr
			freq := tk.endHz + (tk.startHz-tk.endHz)*math.Exp(-t/tk.glide)
			phase += 2 * math.Pi * freq / sr
			sine := math.Sin(phase)
			body := sine
			if tk.tri > 0 {
				body = (1-tk.tri)*sine + tk.tri*(2/math.Pi)*math.Asin(sine)
			}
			env := math.Exp(-t / tk.decay)
			if t < bootSfxAttack {
				env *= 0.5 - 0.5*math.Cos(math.Pi*t/bootSfxAttack)
			}
			if rest := tk.length - t; rest < bootSfxRelease {
				if rest < 0 {
					rest = 0
				}
				env *= 0.5 - 0.5*math.Cos(math.Pi*rest/bootSfxRelease)
			}
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			noise := float64(seed)/float64(math.MaxUint32)*2 - 1
			fast += lpFast * (noise - fast)
			slow += lpSlow * (noise - slow)
			tapEnv := math.Exp(-t / bootSfxTapTau)
			if t < bootSfxAttack/3 {
				tapEnv *= t / (bootSfxAttack / 3)
			}
			mix[start+i] += tk.level * (body*env + tk.click*(fast-slow)*2*tapEnv*env)
		}
	}
	out := make([]byte, n*2)
	for i, v := range mix {
		// A gentle soft clip: never reached at these levels, but a future
		// louder variant still cannot wrap around.
		if v > 0.98 {
			v = 0.98
		} else if v < -0.98 {
			v = -0.98
		}
		s := int16(math.Round(v * 32767))
		out[i*2] = byte(s)
		out[i*2+1] = byte(s >> 8)
	}
	return out
}

// bootSfxBank holds every UI sound rendered for the device's rate, plus one
// scratch buffer for the volume-scaled copy, so a press never allocates.
var bootSfxBank struct {
	once    sync.Once
	rate    int32
	pcm     [bootSfxKindCount][]byte
	scratch []byte
}

// bootSfxPrepare opens the device and renders the bank. The boot queue runs it
// on a goroutine during the splash; a press before that finished waits on the
// same Once (a few milliseconds) instead of rendering twice.
func bootSfxPrepare() {
	bootSfxBank.once.Do(func() {
		audioInitOnce.Do(initAudioDevice)
		if !audioAvailable {
			return
		}
		rate := audioSampleRate
		longest := 0
		for k := bootSfxKind(0); k < bootSfxKindCount; k++ {
			bootSfxBank.pcm[k] = bootSfxPCM(rate, k)
			if len(bootSfxBank.pcm[k]) > longest {
				longest = len(bootSfxBank.pcm[k])
			}
		}
		bootSfxBank.scratch = make([]byte, longest)
		bootSfxBank.rate = rate
	})
}

// bootSfxMaxQueued is how much audio may already be waiting before a UI sound
// is dropped instead of queued: a held D-pad must not build a backlog that
// keeps ticking after the key is let go.
const bootSfxMaxQueued = 150 * time.Millisecond

// bootSfxPlay queues one UI sound at the user's volume.
func bootSfxPlay(kind bootSfxKind) {
	bootSfxPlayKindAt(kind, bootSfxVolume())
}

// bootSfxPlayKindAt plays one of the family at percent of full scale: a
// notification has a volume of its own (notifVolumeKey), so its by-event tock
// does not have to follow the interface clicks' level.
func bootSfxPlayKindAt(kind bootSfxKind, percent int) {
	if kind < 0 || kind >= bootSfxKindCount {
		return
	}
	bootSfxPrepare()
	if !audioAvailable {
		return
	}
	bootSfxPlaySound(bootSfxBank.pcm[kind], percent)
}

// bootSfxScale applies the UI sound level to a rendered sound, same curve as
// the synthesized tocks (the slider's lower half stays useful instead of all of
// it sounding the same).
func bootSfxScale(pcm []byte, level int) []byte {
	if level >= 100 || len(pcm) == 0 {
		return pcm
	}
	if level <= 0 {
		return nil
	}
	gain := float64(level) / 100
	gain *= gain
	out := make([]byte, len(pcm))
	for i := 0; i+1 < len(pcm); i += 2 {
		s := int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8)
		v := int16(math.Round(float64(s) * gain))
		out[i] = byte(v)
		out[i+1] = byte(uint16(v) >> 8)
	}
	return out
}

// bootSfxPlayPcmAt is bootSfxPlayPcm at a level of its own: the shared queue,
// level, TTS mix and LED sync, scaled to percent of full scale.
func bootSfxPlayPcmAt(pcm []byte, percent int) {
	bootSfxPrepare()
	if !audioAvailable {
		return
	}
	bootSfxPlaySound(pcm, percent)
}

// bootSfxPlaySound queues one rendered UI sound at percent of full scale. It
// answers to the interface-sounds switch and Quiet Mode, never to the level:
// a sound at 0 percent is simply not played (bootSfxScale), which is what
// keeps the interface clicks silent at level 0 without also silencing a
// notification that has a volume of its own.
func bootSfxPlaySound(pcm []byte, percent int) {
	if len(pcm) == 0 || percent <= 0 {
		return
	}
	if bootSfxMuted.Load() || quietModeOn() {
		return
	}
	// A ringing alarm owns the speaker: its own snooze/dismiss sounds play once
	// the ring has stopped.
	if alarmFiringActive() {
		return
	}
	bootSfxPrepare()
	if !audioAvailable {
		return
	}
	data := bootSfxScale(pcm, percent)
	if len(data) == 0 {
		return
	}
	if ttsMixUISound(data) {
		return
	}
	rate := bootSfxBank.rate
	audioMutex.Lock()
	defer audioMutex.Unlock()
	if limit := uint32(float64(rate) * 2 * bootSfxMaxQueued.Seconds()); outQueued(audioDev) > limit {
		return
	}
	publishAudioLevel(data, int(rate), 1)
	_ = outQueue(audioDev, data)
}

// bootSfxPlayScore renders one of the sound family's scores and plays it on
// the UI sound device at the user's volume — the path a notification's chosen
// sound takes (notifPlayFeedback).
func bootSfxPlayScore(score soundScore) {
	bootSfxPlayScoreAt(score, bootSfxVolume())
}

// bootSfxPlayScoreAt is bootSfxPlayScore at a level of its own (the
// notification volume).
func bootSfxPlayScoreAt(score soundScore, percent int) {
	bootSfxPrepare()
	if !audioAvailable {
		return
	}
	wav, err := renderSoundScore(score, int(bootSfxBank.rate))
	if err != nil {
		return
	}
	// renderSoundScore returns a whole WAV; the speaker queue wants the samples.
	if len(wav) < 44 || string(wav[0:4]) != "RIFF" {
		return
	}
	bootSfxPlayPcmAt(wav[44:], percent)
}

// Each Play* helper also fires the matching vibration pulse from haptics.go.
// These six functions are where every button, touch and toast already lands,
// so feedback stays consistent without adding haptics at call sites. The
// vibration follows its own switch, not the UI-sound one.

// PlayNavSound plays on focus movement (D-pad / arrows).
func PlayNavSound() {
	bootSfxPlay(bootSfxNav)
	playHaptic(hapticNavPulse)
}

// PlayActivateSound plays when an action is triggered (A / Enter / click).
func PlayActivateSound() {
	bootSfxPlay(bootSfxActivate)
	playHaptic(hapticActivatePulse)
}

// PlayBackSound plays when navigating back (B / Escape).
func PlayBackSound() {
	bootSfxPlay(bootSfxBack)
	playHaptic(hapticBackPulse)
}

// PlayToggleSound plays when a toggle switch flips.
func PlayToggleSound() {
	bootSfxPlay(bootSfxToggle)
	playHaptic(hapticTogglePulse)
}

// PlaySuccessSound plays for success / scene-switch toasts.
func PlaySuccessSound() {
	bootSfxPlay(bootSfxSuccess)
	playHaptic(hapticSuccessPulse)
}

// PlayErrorSound plays for error and warning toasts.
func PlayErrorSound() {
	bootSfxPlay(bootSfxError)
	playHaptic(hapticErrorPulse)
}

// notifPlayFeedback plays the sound a notification raises. Error and warning
// notifications get the error tock, success and scene-switch ones the success
// tock — unless the user chose another sound with the notification-sound
// setting (notifSound), which is then rendered from its score and played like
// any other UI sound; the haptic follows the same error/success switch.
//
// All of it plays at the notification volume (notifVolumeKey), which is its
// own setting: a message can be loud while the interface clicks stay quiet.
func notifPlayFeedback(c *Config, kind ToastKind) {
	level := notifVolumePercent()
	// A track from the user's music, when the setting names one: it is
	// decoded in the background (soundmusic.go), so it plays from the next
	// notification after the setting is made and not on the render thread's
	// time.
	if track := notifSoundIn(c); soundMusicIsTrack(track) {
		musicSoundPlayAt(track, level)
		switch kind {
		case ToastKindError, ToastKindWarning:
			playHaptic(hapticErrorPulse)
		case ToastKindSuccess, ToastKindSwitch:
			playHaptic(hapticSuccessPulse)
		}
		return
	}
	var score soundScore
	var haveScore bool
	if sc, found := notifSoundScore(c); found {
		score, haveScore = sc, true
	}
	switch kind {
	case ToastKindError, ToastKindWarning:
		if haveScore {
			bootSfxPlayScoreAt(score, level)
			playHaptic(hapticErrorPulse)
			return
		}
		bootSfxPlayKindAt(bootSfxError, level)
		playHaptic(hapticErrorPulse)
	case ToastKindSuccess, ToastKindSwitch:
		if haveScore {
			bootSfxPlayScoreAt(score, level)
			playHaptic(hapticSuccessPulse)
			return
		}
		bootSfxPlayKindAt(bootSfxSuccess, level)
		playHaptic(hapticSuccessPulse)
	}
}

// notifChatScore is the sound a chat message makes while the panel is idle
// when the setting names no sound of its own: a soft chime, because a message
// is neither an error nor a success. ok is false when a track is chosen
// instead (the caller plays the file).
func notifChatScore(c *Config) (soundScore, bool) {
	if soundMusicIsTrack(notifSoundIn(c)) {
		return soundScore{}, false
	}
	if score, found := notifSoundScore(c); found {
		return score, true
	}
	score, err := soundPackScore("chime")
	if err != nil {
		return soundScore{}, false
	}
	return score, true
}

// notifPlayChatNote is the sound an incoming chat message makes while the
// panel is idle (screensaver.go's note feed): the notification sound at the
// notification volume, or the soft chime above when the setting is by event.
// It is called from the chat goroutines, so nothing here waits on a decoder or
// on the render thread.
func notifPlayChatNote(c *Config) {
	level := notifVolumePercent()
	if !bootSfxMuted.Load() && !quietModeOn() && level > 0 {
		if track := notifSoundIn(c); soundMusicIsTrack(track) {
			musicSoundPlayAt(track, level)
			return
		}
		if score, ok := notifChatScore(c); ok {
			bootSfxPlayScoreAt(score, level)
		}
	}
}

// --- Video playback audio ---
//
// The embedded video player decodes audio with ffmpeg to s16le stereo at
// the sample rate the SDL device actually obtained. A dedicated output
// device matches that format exactly so no resampling is needed; UI beeps
// keep using the mono device above.

// videoAudioRate is the actual sample rate the device was opened at.
// ffmpeg decodes at this exact rate so there is zero pitch drift.
var videoAudioRate int32

// videoMaxQueuedBytes returns ~1 s of stereo S16 at the actual device rate.
func videoMaxQueuedBytes() int {
	rate := GetVideoAudioRate()
	return int(rate) * 2 * 2 // bytes/sec = rate × channels × bytes_per_sample
}

var (
	videoAudioInitOnce sync.Once
	videoAudioDev      sdl.AudioDeviceID
	videoAudioOK       bool
	videoAudioMutex    sync.Mutex
	// videoAudioFed counts every byte the device took, and videoAudioSkipped
	// every byte QueueVideoAudio could not hand it (a stalled or dead device),
	// which the listener skips just the same. Neither ever resets: less what
	// is still queued, they are the clock the video's picture follows
	// (avsync.go), each session counting from its own mark. A clear leaves
	// the discarded bytes in videoAudioFed, so they count as played — they
	// are behind the listener for good. Guarded by videoAudioMutex.
	videoAudioFed     int64
	videoAudioSkipped int64
	// videoAudioChunk is the device's own buffer (SDL's Samples), which plays
	// after the queue has let go of it.
	videoAudioChunk time.Duration
)

// initVideoAudioDevice lazily opens a stereo S16 output device for decoded
// video PCM. It tries 48 kHz first (standard for video content and the
// native rate on most TSP hardware), then falls back to 44.1 kHz. The
// obtained rate is stored in videoAudioRate so ffmpeg can match it exactly.
func initVideoAudioDevice() {
	// Preferred rates in quality order.
	for _, rate := range []int32{48000, 44100, 22050} {
		desired := sdl.AudioSpec{
			Freq:     rate,
			Format:   sdl.AUDIO_S16SYS,
			Channels: 2,
			Samples:  4096, // ~85 ms at 48 kHz — smooth on low-end ARM64
		}
		var obtained sdl.AudioSpec
		id, err := outOpen(&desired, &obtained, 0)
		if err != nil || id == 0 {
			continue
		}
		outPause(id, false)
		videoAudioDev = id
		videoAudioOK = true
		videoAudioRate = obtained.Freq
		videoAudioChunk = audioChunkDuration(obtained)
		logDebug("audio", "video device opened: %d Hz stereo S16 (wanted %d)", obtained.Freq, rate)
		return
	}
	// Last resort: allow SDL to resample. Audio quality may suffer.
	desired := sdl.AudioSpec{
		Freq:     48000,
		Format:   sdl.AUDIO_S16SYS,
		Channels: 2,
		Samples:  4096,
	}
	var obtained sdl.AudioSpec
	id, err := outOpen(&desired, &obtained,
		sdl.AUDIO_ALLOW_FREQUENCY_CHANGE)
	if err != nil || id == 0 {
		logWarn("audio", "failed to open any video audio device")
		return
	}
	outPause(id, false)
	videoAudioDev = id
	videoAudioOK = true
	videoAudioRate = obtained.Freq
	videoAudioChunk = audioChunkDuration(obtained)
	logDebug("audio", "video device (fallback): %d Hz stereo S16 (wanted %d) — resampling active", obtained.Freq, desired.Freq)
}

// GetVideoAudioRate returns the actual sample rate the video audio device
// is running at. The caller should pass this to ffmpeg -ar so the decoded
// PCM matches the hardware exactly.
func GetVideoAudioRate() int32 {
	videoAudioInitOnce.Do(initVideoAudioDevice)
	if videoAudioRate <= 0 {
		return 44100 // safe default if device failed to open
	}
	return videoAudioRate
}

// QueueVideoAudio feeds decoded stereo S16 PCM to the video audio device,
// applying the player volume. It blocks briefly while the queue is full so
// the decoder paces itself instead of dropping samples; this runs on the
// decoder goroutine, never on the render loop.
func QueueVideoAudio(pcm []byte, volume float64) {
	if len(pcm) == 0 {
		return
	}
	videoAudioInitOnce.Do(initVideoAudioDevice)
	if !videoAudioOK {
		return
	}
	// A game holds the sound card and no shared mix keeps this output (a
	// Bluetooth headset, a firmware that routes its own sound, or a game
	// started without the video mix): the buffer is not heard. Wait out its
	// playing time and count it as played, so the video plays on at its normal
	// speed, silently, and the picture's clock stays at real time (videopip.go;
	// avsync.go).
	if !outPlays(videoAudioDev) {
		rate := videoAudioRate
		if rate <= 0 {
			rate = 48000
		}
		if d := time.Duration(float64(len(pcm)) / float64(rate*4) * float64(time.Second)); d > 0 {
			time.Sleep(d)
		}
		videoAudioMutex.Lock()
		videoAudioFed += int64(len(pcm))
		videoAudioMutex.Unlock()
		return
	}
	if volume < 0 {
		volume = 0
	}
	if volume > 1 {
		volume = 1
	}
	// A muted buffer is still queued (as silence, below): the wait for room is
	// what paces both decoders to real time. Returning early at volume 0 let
	// music race through whole playlists in silence and an audiobook "finish"
	// — losing its resume point — while muted.
	maxQ := videoMaxQueuedBytes()
	deadline := time.Now().Add(2 * time.Second)
	for {
		videoAudioMutex.Lock()
		if int(outQueued(videoAudioDev)) <= maxQ {
			break // keep the lock for the queueing below
		}
		videoAudioMutex.Unlock()
		// The lock is not held while waiting: pause, resume and clear take it
		// from the UI thread. A paused device never drains, and a wait that
		// held the lock froze the whole UI on the next pause, stop or skip. A
		// device still full at the deadline (paused, stalled) gets this buffer
		// dropped instead; the decoders check their session and pause state
		// between buffers.
		if time.Now().After(deadline) {
			// Skipped, so the clock counts it as played: the picture
			// keeps its place in the video rather than the sound's.
			videoAudioMutex.Lock()
			videoAudioSkipped += int64(len(pcm))
			videoAudioMutex.Unlock()
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	defer videoAudioMutex.Unlock()
	// While Juka speaks, the music and the video play softer (tts_play.go).
	volume *= ttsMediaDuck()
	// Spatial audio (spatial.go) runs here, under the lock. It applies the
	// volume itself, before its limiter, so the loop below then has nothing to
	// do; off, pcm comes back unprocessed, cut to whole frames (a read that
	// ended mid-frame keeps its last bytes for the next call, which also keeps
	// the loop below from pairing bytes across samples).
	pcm, spatialScaled := spatialQueueHook(pcm, videoAudioRate, volume)
	if spatialScaled {
		volume = 1
	}
	if len(pcm) == 0 {
		return
	}
	pcm = a11yProcessAudio(pcm)
	if len(pcm) == 0 {
		return
	}
	if volume < 0.999 {
		n := len(pcm) / 2
		for i := 0; i < n; i++ {
			s := int16(uint16(pcm[i*2]) | uint16(pcm[i*2+1])<<8)
			v := int32(float64(s) * volume)
			if v > 32767 {
				v = 32767
			} else if v < -32768 {
				v = -32768
			}
			pcm[i*2] = byte(uint16(int16(v)))
			pcm[i*2+1] = byte(uint16(int16(v)) >> 8)
		}
	}
	// Video and music share this path, so one publish covers both. The buffer is
	// stereo S16 at the device's rate; the analyser reads at most 2048 frames.
	publishAudioLevel(pcm, int(videoAudioRate), 2)
	// The visualizers read what is heard, by the device's byte count (musicviz.go).
	musicScopeWrite(pcm, videoAudioFed, videoAudioRate)
	if err := outQueue(videoAudioDev, pcm); err != nil {
		videoAudioSkipped += int64(len(pcm))
	} else {
		videoAudioFed += int64(len(pcm))
	}
}

// videoAudioClock reports the video PCM the device has consumed (taken and
// played, or cleared) and the bytes skipped, both counted since the device
// opened, with what is still queued, the bytes per second and the device's own
// buffer. ok is false when there is no device. The picture keeps to this clock
// (avsync.go).
func videoAudioClock() (consumed, skipped, queued int64, bytesPerSec float64, chunk time.Duration, ok bool) {
	videoAudioInitOnce.Do(initVideoAudioDevice)
	if !videoAudioOK || videoAudioRate <= 0 {
		return 0, 0, 0, 0, 0, false
	}
	videoAudioMutex.Lock()
	queued = int64(outQueued(videoAudioDev))
	consumed, skipped = videoAudioFed-queued, videoAudioSkipped
	videoAudioMutex.Unlock()
	if consumed < 0 {
		consumed = 0
	}
	return consumed, skipped, queued, float64(videoAudioRate) * 4, videoAudioChunk, true
}

// audioChunkDuration is how long one buffer of an opened device plays.
func audioChunkDuration(spec sdl.AudioSpec) time.Duration {
	if spec.Freq <= 0 || spec.Samples == 0 {
		return 0
	}
	return time.Duration(spec.Samples) * time.Second / time.Duration(spec.Freq)
}

// a11yProcessAudio applies the Accessibility audio settings in place: Audio
// channels (a mono downmix into both ears or one, audiochannels.go) and a
// left/right balance. It works on the stereo S16 frames the video decoder and
// the music decoder both feed into QueueVideoAudio. UI sounds use the
// separate mono device and stay centred there.
func a11yProcessAudio(pcm []byte) []byte {
	ch := a11y.audioChannels
	if ch == audioChStereo && a11y.audioBalance == 0 {
		return pcm
	}
	if ch == audioChMonoLeft || ch == audioChMonoRight {
		// One ear on headphones; both speakers on the speaker.
		ch = audioChannelsEffective(ch, audioOutputOnSpeaker())
	}
	left, right := 1.0, 1.0
	if a11y.audioBalance < 0 {
		right = 1 + float64(a11y.audioBalance)/100
	} else if a11y.audioBalance > 0 {
		left = 1 - float64(a11y.audioBalance)/100
	}
	for i := 0; i+3 < len(pcm); i += 4 {
		l := int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8)
		r := int16(uint16(pcm[i+2]) | uint16(pcm[i+3])<<8)
		l, r = audioChannelsDownmix(ch, l, r)
		l = int16(float64(l) * left)
		r = int16(float64(r) * right)
		pcm[i] = byte(l)
		pcm[i+1] = byte(uint16(l) >> 8)
		pcm[i+2] = byte(r)
		pcm[i+3] = byte(uint16(r) >> 8)
	}
	return pcm
}

// PauseVideoAudio pauses/resumes playback of the queued video audio device.
func PauseVideoAudio(paused bool) {
	videoAudioInitOnce.Do(initVideoAudioDevice)
	if !videoAudioOK {
		return
	}
	videoAudioMutex.Lock()
	defer videoAudioMutex.Unlock()
	outPause(videoAudioDev, paused)
}

// ClearVideoAudioQueue discards any still-queued video PCM (used on stop and
// seek so old audio never bleeds into the next playback position).
func ClearVideoAudioQueue() {
	// Music playing bit-perfect queues on its own DAC device: every pause
	// (alarm, voice, sleep) drops that too (usbdac_bitperfect.go).
	dacExclusiveClear()
	videoAudioInitOnce.Do(initVideoAudioDevice)
	if !videoAudioOK {
		return
	}
	videoAudioMutex.Lock()
	defer videoAudioMutex.Unlock()
	outClear(videoAudioDev)
	// A new stream starts: no reverb tail or held byte from the old one.
	spatialResetLocked()
}

// ClearVideoAudioQueueMark clears the queue like ClearVideoAudioQueue and
// returns the clock's count at that moment: a video session's sound starts
// there (avsync.go).
func ClearVideoAudioQueueMark() int64 {
	videoAudioInitOnce.Do(initVideoAudioDevice)
	if !videoAudioOK {
		return 0
	}
	videoAudioMutex.Lock()
	defer videoAudioMutex.Unlock()
	outClear(videoAudioDev)
	spatialResetLocked()
	return videoAudioFed + videoAudioSkipped
}
