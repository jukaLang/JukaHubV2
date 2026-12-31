package main

// soundmusic.go — a track from the user's music as the sound a notification
// plays or the trophy chime rings.
//
// The sound settings name a sound-pack preset (soundpack.go), or a track:
// the same "file:" + path shape an alarm's ringtone uses (alarmtone.go), so
// the music folders, the scan and the decoder are the alarm's, not a second
// copy of them. The settings rows keep the presets on Left/Right and open the
// track list on A (soundMusicPickOpen); choosing a track warms it and plays it
// once, so the choice is made by ear.
//
// A track is decoded with the bundled ffmpeg, mono at the UI sound device's
// rate, at most musicSoundMaxSeconds of it (a notification is a short sound,
// not a song), and kept for the session: the settings page warms the chosen
// track and bootSfxBind warms the one in the config, so the first
// notification after a start does not have to wait for a decoder. A play that
// arrives before the decode has finished is skipped rather than played late;
// an alarm ringing owns the speaker either way.

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	// soundMusicPickID is the sound list's "My music…" entry, the one that
	// opens the track list. It is never stored: a track is stored as "file:".
	soundMusicPickID = "music"
	// soundMusicSheetTitle is the track list's title, and how the settings
	// page knows the open sheet is still the one it filled.
	soundMusicSheetTitle = "My music"
	// musicSoundMaxSeconds is how much of a track is decoded: long enough for
	// a notification or a trophy, short enough to keep in memory (about
	// 550 KB at 44.1 kHz).
	musicSoundMaxSeconds = 6
	// musicSoundDecodeTimeout bounds one decode, decoder start included.
	musicSoundDecodeTimeout = 20 * time.Second
)

// soundMusicIsTrack reports whether a sound setting names a track.
func soundMusicIsTrack(value string) bool { return alarmIsMusic(value) }

// soundMusicPath is the file a sound setting names, or "".
func soundMusicPath(value string) string { return alarmMusicPath(value) }

// soundMusicLabel is a track's name for the settings row.
func soundMusicLabel(value string) string {
	path := soundMusicPath(value)
	if path == "" {
		return ""
	}
	return alarmMusicName(path)
}

// soundChoiceSheetValue is the stop a row's sound marks in its list: the
// preset itself, or "My music…" for a track.
func soundChoiceSheetValue(value string) string {
	if soundMusicIsTrack(value) {
		return soundMusicPickID
	}
	return value
}

// soundChoiceSheetOptions is a sound row's list: the answer that stores
// nothing (the notification's by-event tocks, the trophy's tier chime — empty
// for a row that has none), every preset, and the entry that opens the user's
// music.
func soundChoiceSheetOptions(emptyLabel string) []setOption {
	out := make([]setOption, 0, len(soundPackScores)+2)
	if emptyLabel != "" {
		out = append(out, setOption{Label: emptyLabel})
	}
	out = append(out, notifSoundOptions()...)
	out = append(out, setOption{Value: soundMusicPickID, Label: "My music…", Note: "A track of your own"})
	return out
}

// ── The track list ───────────────────────────────────────────────────────

// soundMusicChoices is the track list's sheet options. Before the background
// scan has finished the list says so instead of claiming there is no music.
func soundMusicChoices(files []alarmMusicFile, ready bool) []setOption {
	if len(files) == 0 {
		if !ready {
			return []setOption{{Label: "Looking for music…", Note: "Scanning the music folders"}}
		}
		return []setOption{{Label: "No music found",
			Note: "Put MP3, OGG, WAV or FLAC files in a Music folder"}}
	}
	out := make([]setOption, 0, len(files))
	for _, f := range files {
		out = append(out, setOption{
			Value: alarmMusicPrefix + f.Path,
			Label: f.Name,
			Note:  filepath.Dir(f.Path),
		})
	}
	return out
}

// soundMusicPickKey is the setting the open track list chooses for:
// notifSoundKey or trophySoundKey, "" when the list is not open.
var soundMusicPickKey string

// soundMusicPickOpen opens the track list for one setting, on the track it
// already names, and starts a scan of the music folders.
func soundMusicPickOpen(c *Config, key string) {
	if key != notifSoundKey && key != trophySoundKey {
		return
	}
	alarmMusicRefresh(c)
	soundMusicPickKey = key
	current := soundMusicPath(soundKeyValue(c, key))
	files, ready := alarmMusicSnapshot()
	setSheetOpen(&setHub.sheet, soundMusicSheetTitle, "A track from your music plays as this sound",
		soundMusicChoices(files, ready), alarmMusicPrefix+current,
		func(value string) {
			if !soundMusicIsTrack(value) {
				return
			}
			soundMusicPickKey = ""
			soundKeySet(c, key, value)
			saveUserConfigDebounced(userConfigFromVariables(c))
			// Heard once now, and decoded for the notifications to come.
			musicSoundPlay(value)
		})
}

// soundMusicSheetTick keeps the open track list in step with the background
// scan: the sheet is filled when the settings page opens it, and the tracks
// arrive after that. It also forgets the list once it is closed by any other
// way (B, a tap outside, another sheet).
func soundMusicSheetTick() {
	if soundMusicPickKey == "" {
		return
	}
	s := &setHub.sheet
	if !s.open || s.title != soundMusicSheetTitle {
		soundMusicPickKey = ""
		return
	}
	files, ready := alarmMusicSnapshot()
	next := soundMusicChoices(files, ready)
	if len(next) == len(s.options) {
		return
	}
	subject := ""
	if s.cursor >= 0 && s.cursor < len(s.options) {
		subject = s.options[s.cursor].Value
	}
	s.options = next
	s.cursor = 0
	for i, o := range next {
		if subject != "" && o.Value == subject {
			s.cursor = i
			break
		}
	}
	setHub.dirty = true
}

// soundKeyValue reads one of the two sound settings.
func soundKeyValue(c *Config, key string) string {
	if key == trophySoundKey {
		return trophySoundIn(c)
	}
	return notifSoundIn(c)
}

// soundKeySet writes one of the two sound settings.
func soundKeySet(c *Config, key, value string) {
	if key == trophySoundKey {
		trophySoundSet(c, value)
		return
	}
	notifSoundSet(c, value)
}

// ── Decoding and playing ─────────────────────────────────────────────────

type musicSoundKey struct {
	path string
	rate int32
}

var musicSoundCache = struct {
	mu     sync.Mutex
	pcm    map[musicSoundKey][]byte
	busy   map[musicSoundKey]bool
	failed map[musicSoundKey]bool
}{
	pcm:    map[musicSoundKey][]byte{},
	busy:   map[musicSoundKey]bool{},
	failed: map[musicSoundKey]bool{},
}

// musicSoundPCM returns a track's samples as mono signed 16-bit little-endian
// at rate, decoding it in the background the first time it is asked for. A
// track that is not decoded yet (or could not be) returns nil: a sound played
// late is worse than one skipped.
func musicSoundPCM(value string, rate int32) []byte {
	path := soundMusicPath(value)
	if path == "" || rate <= 0 {
		return nil
	}
	key := musicSoundKey{path: path, rate: rate}
	c := &musicSoundCache
	c.mu.Lock()
	if pcm, ok := c.pcm[key]; ok {
		c.mu.Unlock()
		return pcm
	}
	if c.busy[key] || c.failed[key] {
		c.mu.Unlock()
		return nil
	}
	c.busy[key] = true
	c.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), musicSoundDecodeTimeout)
		defer cancel()
		pcm := musicSoundDecode(ctx, path, rate)
		c.mu.Lock()
		delete(c.busy, key)
		if len(pcm) > 0 {
			c.pcm[key] = pcm
		} else {
			c.failed[key] = true
		}
		c.mu.Unlock()
	}()
	return nil
}

// musicSoundWarm decodes a track for the notifications or trophies to come,
// so the first one does not have to wait for it. It is cheap to call: the
// cache answers at once once the track is decoded.
func musicSoundWarm(value string) {
	if soundMusicPath(value) == "" {
		return
	}
	bootSfxPrepare()
	musicSoundPCM(value, bootSfxBank.rate)
}

// musicSoundPlay queues a track on the UI sound device, at the user's UI
// sound volume and with the same rules as every other UI sound
// (bootSfxPlayPcm: Quiet Mode, a ringing alarm, the queue limit). A track not
// decoded yet starts decoding and plays from the next notification on.
func musicSoundPlay(value string) {
	musicSoundPlayAt(value, bootSfxVolume())
}

// musicSoundPlayAt is musicSoundPlay at a level of its own: the notification
// volume for a notification's track (the interface level stays with the
// clicks).
func musicSoundPlayAt(value string, percent int) {
	path := soundMusicPath(value)
	if path == "" {
		return
	}
	if bootSfxMuted.Load() || quietModeOn() || percent <= 0 {
		return
	}
	bootSfxPrepare()
	pcm := musicSoundPCM(value, bootSfxBank.rate)
	if len(pcm) == 0 {
		return
	}
	bootSfxPlayPcmAt(pcm, percent)
}

// musicSoundDecode decodes up to musicSoundMaxSeconds of path with the
// bundled ffmpeg, mono at rate. It uses only an ffmpeg that is already there:
// a notification must not start a download. Fewer than half a second of audio
// counts as a failure.
func musicSoundDecode(ctx context.Context, path string, rate int32) []byte {
	if rate <= 0 {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		logWarn("sound", "music sound %s: %v", filepath.Base(path), err)
		return nil
	}
	ffmpeg, ok := checkToolPresence("ffmpeg")
	if !ok {
		logWarn("sound", "music sound %s: no ffmpeg on this device", filepath.Base(path))
		return nil
	}
	args := []string{"-nostdin", "-v", "error", "-i", path, "-vn",
		"-t", strconv.Itoa(musicSoundMaxSeconds), "-f", "s16le", "-acodec", "pcm_s16le",
		"-ac", "1", "-ar", strconv.Itoa(int(rate)), "pipe:1"}
	out, err := P().CommandContext(ctx, ffmpeg, args...).Output()
	if err != nil {
		logWarn("sound", "music sound %s: %v", filepath.Base(path), err)
		return nil
	}
	if len(out) < int(rate) { // under half a second of samples
		logWarn("sound", "music sound %s: the decode produced nothing", filepath.Base(path))
		return nil
	}
	if len(out)%2 == 1 {
		out = out[:len(out)-1]
	}
	return out
}
