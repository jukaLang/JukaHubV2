package main

// mic_mute.go — mute the microphone at the system level from Quick Settings
// (MustardOS's microphone mute).
//
// The codec's capture-side microphone switches (the same ones micPrepareMixer
// in voicemic.go turns on for voice features) are switched off with amixer.
// Every program on the handheld then reads silence from the built-in
// microphone, not only JukaHub. Switching the tile off turns those switches
// back on. The choice is saved and put back when JukaHub starts; JukaHub's own
// voice features report "microphone is muted" at once instead of opening a
// device that cannot hear.

import (
	"errors"
	"runtime"
	"strconv"
	"sync"
)

const micMuteKey = "micMute"

// errMicMuted is what a voice feature gets while the microphone is muted.
var errMicMuted = errors.New("microphone is muted")

// micMuteMu keeps a startup restore and a Quick Settings toggle from writing
// the mixer at the same time.
var micMuteMu sync.Mutex

// micMuteEnabled reports the saved mute switch.
func micMuteEnabled(config *Config) bool {
	if config == nil {
		return false
	}
	return customBool(config.Variables.Custom, micMuteKey, false)
}

// micMuteSupported reports whether the mixer backend exists on this host.
func micMuteSupported() bool {
	return runtime.GOOS == "linux" && micHaveAmixer()
}

// micMuteSet switches the codec's microphone inputs, then saves the choice.
// Main thread (Quick Settings). The mixer write runs under micMuteMu.
func micMuteSet(config *Config, on bool) error {
	micMuteMu.Lock()
	err := micMuteSwitches(!on)
	micMuteMu.Unlock()
	if err != nil {
		return err
	}
	if config != nil {
		if config.Variables.Custom == nil {
			config.Variables.Custom = map[string]interface{}{}
		}
		setStoreBool(config, micMuteKey, on)
	}
	if on {
		ledMicClose()
	}
	return nil
}

// micMuteRestoreAtStart puts the saved mute back on the codec, off the
// startup path. Main thread: the config is read here, before the goroutine.
func micMuteRestoreAtStart(config *Config) {
	if !micMuteEnabled(config) || !micMuteSupported() {
		return
	}
	go func() {
		micMuteMu.Lock()
		err := micMuteSwitches(false)
		micMuteMu.Unlock()
		if err != nil {
			logInfo("mic", "could not restore the microphone mute at start: %v", err)
		}
	}()
}

// micMuteSwitches turns every capture-side microphone switch on (muted=false)
// or off (muted=true). It returns an error when no such switch was found.
func micMuteSwitches(muted bool) error {
	if runtime.GOOS != "linux" {
		return errors.New("only on Linux")
	}
	if !micHaveAmixer() {
		return errors.New("amixer is not installed")
	}
	found := 0
	for _, card := range micCaptureCards(micALSACapturePCMs()) {
		cardArg := strconv.Itoa(card)
		out, err := systemCommandRunner("amixer", "-c", cardArg, "contents")
		if err != nil {
			logInfo("mic", "amixer -c %d contents: %v", card, err)
			continue
		}
		for _, ctl := range micParseAmixerContents(out) {
			if !ctl.boolean || !micMixerSwitchWanted(ctl.name) {
				continue
			}
			found++
			if muted && !ctl.on {
				continue
			}
			if !muted {
				allOn := len(ctl.values) > 0
				for _, v := range ctl.values {
					if v != "on" {
						allOn = false
						break
					}
				}
				if allOn {
					continue
				}
			}
			word := "on"
			if muted {
				word = "off"
			}
			val := micRepeatValue(word, ctl.count)
			id := ctl.ident()
			if _, err := systemCommandRunner("amixer", "-q", "-c", cardArg, "cset", id, val); err != nil {
				logInfo("mic", "could not set %q to %s (card %d): %v", ctl.name, val, card, err)
				continue
			}
			logInfo("mic", "set %q to %s (card %d) for microphone mute %t", ctl.name, val, card, muted)
		}
	}
	if found == 0 {
		return errors.New("no microphone switch found")
	}
	return nil
}

// micMuteRow is the Quick Settings switch's truth.
func micMuteRowValue(config *Config) bool { return micMuteEnabled(config) }
