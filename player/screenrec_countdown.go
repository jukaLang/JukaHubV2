package main

// screenrec_countdown.go — the optional three-second countdown before Record
// screen starts, and the optional microphone track in the recording.
//
// Two Custom switches drive them, both off by default:
//
//	screenRecCountdown  wait three seconds before ffmpeg starts; the REC pill
//	                    counts down and Stop cancels without making a file.
//	screenRecMic        add the handheld microphone as a second ffmpeg input
//	                    (raw PCM from arecord on pipe:3) and encode it as AAC
//	                    beside the video. When no microphone or arecord is
//	                    available the recording still starts, video only, with
//	                    a short toast.
//
// The microphone uses the same backend helpers as voice memos and calls:
// micPrepareMixer before opening, micALSACapturePCMs for the kernel capture
// PCMs, and micLastGood when it names a working ALSA PCM. Main thread only for
// starting and applying settings; the ffmpeg process and its arecord helper
// run in their own process groups and are reaped by screenRecSession.

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	screenRecCountdownKey = "screenRecCountdown"
	screenRecMicKey       = "screenRecMic"
	screenRecCountdownLen = 3 * time.Second
	screenRecMicRate      = 48000
	screenRecMicChannels  = 2
)

var (
	// screenRecPending is true while the countdown waits to start.
	screenRecPending atomic.Bool
	// screenRecCountdownUntil is the Unix-nano time the countdown ends.
	screenRecCountdownUntil atomic.Int64
)

// screenRecCountdownEnabled reads Settings → Display → Recording countdown.
func screenRecCountdownEnabled(c *Config) bool {
	if c == nil {
		return false
	}
	return customBool(c.Variables.Custom, screenRecCountdownKey, false)
}

// screenRecMicEnabled reads Settings → Display → Record microphone.
func screenRecMicEnabled(c *Config) bool {
	if c == nil {
		return false
	}
	return customBool(c.Variables.Custom, screenRecMicKey, false)
}

// screenRecCountdownActive reports whether a countdown is waiting to start.
func screenRecCountdownActive() bool { return screenRecPending.Load() }

// screenRecAudioNote says what a new recording will capture: the microphone
// track too when Record microphone is on, else video only.
func screenRecAudioNote(c *Config) string {
	if screenRecMicEnabled(c) {
		return "with microphone when available"
	}
	return "video only"
}

// screenRecCountdownRemainingSeconds is the countdown's whole seconds, 1..3.
func screenRecCountdownRemainingSeconds() int {
	if !screenRecPending.Load() {
		return 0
	}
	until := screenRecCountdownUntil.Load()
	if until == 0 {
		return 0
	}
	d := time.Until(time.Unix(0, until))
	sec := int((d + time.Second - 1) / time.Second)
	if sec < 1 {
		sec = 1
	}
	if max := int(screenRecCountdownLen / time.Second); sec > max {
		sec = max
	}
	return sec
}

// screenRecCountdownSettingsRow is Settings → Display → Screen recording countdown.
func screenRecCountdownSettingsRow() setRow {
	return setRow{
		ID:     screenRecCountdownKey,
		Label:  "Screen recording countdown",
		Kind:   setKindToggle,
		Detail: setStatic("Wait three seconds before recording JukaHub screens; the REC pill counts down and Stop cancels it. Game recordings start at once"),
		Visible: func(*Config) bool {
			return screenRecSupported()
		},
		Get: screenRecCountdownEnabled,
		Set: func(c *Config, on bool) {
			setStoreBool(c, screenRecCountdownKey, on)
			setToast("Screen recording countdown: " + setOnOff(on))
		},
	}
}

// screenRecMicSettingsRow is Settings → Display → Screen recording microphone.
func screenRecMicSettingsRow() setRow {
	return setRow{
		ID:     screenRecMicKey,
		Label:  "Screen recording microphone",
		Kind:   setKindToggle,
		Detail: setStatic("Add the handheld microphone to new screen recordings; if the microphone is muted or missing, recordings stay video only"),
		Visible: func(*Config) bool {
			return screenRecSupported()
		},
		Get: screenRecMicEnabled,
		Set: func(c *Config, on bool) {
			setStoreBool(c, screenRecMicKey, on)
			setToast("Screen recording microphone: " + setOnOff(on))
		},
	}
}

// screenRecBeginCountdown puts a three-second countdown in front of the start
// and posts the real start to the main thread when it finishes. The returned
// error is for a second recording started while this one is waiting. Main
// thread.
func screenRecBeginCountdown(config *Config, title, gamePath string) error {
	screenRec.mu.Lock()
	if screenRec.cur != nil || screenRec.pendingStop != nil {
		screenRec.mu.Unlock()
		return errors.New("a recording is already running")
	}
	stop := make(chan struct{})
	screenRec.pendingStop = stop
	screenRec.pendingTitle, screenRec.pendingGamePath = title, gamePath
	screenRec.mu.Unlock()
	screenRecPending.Store(true)
	screenRecCountdownUntil.Store(time.Now().Add(screenRecCountdownLen).UnixNano())
	logInfo("screenrec", "recording starts in %d seconds", int(screenRecCountdownLen/time.Second))

	go func() {
		timer := time.NewTimer(screenRecCountdownLen)
		defer timer.Stop()
		select {
		case <-timer.C:
			tbxPost(func() {
				screenRec.mu.Lock()
				if screenRec.pendingStop != stop {
					screenRec.mu.Unlock()
					return
				}
				titleNow, pathNow := screenRec.pendingTitle, screenRec.pendingGamePath
				if titleNow == "" {
					titleNow = title
				}
				if pathNow == "" {
					pathNow = gamePath
				}
				screenRec.pendingStop = nil
				screenRec.pendingTitle, screenRec.pendingGamePath = "", ""
				screenRec.mu.Unlock()
				screenRecPending.Store(false)
				screenRecCountdownUntil.Store(0)
				cfg := config
				if cfg == nil {
					cfg = appConfig
				}
				if _, err := screenRecStartNow(cfg, titleNow, pathNow); err != nil {
					logWarn("screenrec", "could not record after the countdown: %v", err)
					ShowToast("Could not record: "+firstLine(err.Error()), ToastKindWarning)
					qsSetToggleValue(qsActionScreenRec, false)
				}
			})
		case <-stop:
		}
	}()
	return nil
}

// screenRecArgsWithMic is the recording command with the microphone pipe input.
func screenRecArgsWithMic(device, out string, deg, fbW, fbH int) []string {
	return screenRecArgsFor(device, out, deg, fbW, fbH, true)
}

// screenRecMicBackend finds arecord and the ALSA capture PCM to record from.
// Empty paths mean the microphone cannot be used and the recording stays video
// only. Main thread.
func screenRecMicBackend(config *Config) (arecord, device string) {
	if runtime.GOOS != "linux" {
		return "", ""
	}
	if micMuteEnabled(config) {
		return "", ""
	}
	arecord = micArecordPath()
	if arecord == "" {
		return "", ""
	}
	micPrepareMixer()
	pcms := micALSACapturePCMs()
	if len(pcms) == 0 {
		return "", ""
	}
	micMemoMu.Lock()
	good := micLastGood
	micMemoMu.Unlock()
	if good.set && good.c.kind == micKindArecord && strings.TrimSpace(good.c.name) != "" {
		return arecord, good.c.name
	}
	return arecord, pcms[0].plug()
}

// screenRecTryMic starts arecord on a pipe when Record microphone is on and a
// microphone is available. It returns the arecord process, the read end to
// pass to ffmpeg as pipe:3, and a channel closed when arecord is reaped. On a
// missing microphone or a failed start the recording still goes ahead video
// only, with a toast that says why. Main thread.
func screenRecTryMic(config *Config) (audioCmd *exec.Cmd, readEnd *os.File, done chan struct{}, ok bool) {
	if !screenRecMicEnabled(config) {
		return nil, nil, nil, false
	}
	arecord, dev := screenRecMicBackend(config)
	if arecord == "" || dev == "" {
		logInfo("screenrec", "microphone unavailable; recording video only")
		ShowToast("Microphone unavailable — recording video only", ToastKindWarning)
		return nil, nil, nil, false
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		logWarn("screenrec", "microphone pipe failed: %v", err)
		ShowToast("Microphone unavailable — recording video only", ToastKindWarning)
		return nil, nil, nil, false
	}
	cmd := hiddenCommand(arecord, "-q", "-D", dev, "-t", "raw", "-f", "S16_LE",
		"-r", strconv.Itoa(screenRecMicRate), "-c", strconv.Itoa(screenRecMicChannels))
	screenRecConfigure(cmd)
	cmd.Stdout = pw
	cmd.Stderr = &castTail{}
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		logWarn("screenrec", "microphone start failed (%s): %v", dev, err)
		ShowToast("Microphone could not start — recording video only", ToastKindWarning)
		return nil, nil, nil, false
	}
	_ = pw.Close()
	return cmd, pr, make(chan struct{}), true
}

// screenRecAbortAudio stops arecord when ffmpeg did not start, before the
// session's reaper goroutine exists. Main thread.
func screenRecAbortAudio(cmd *exec.Cmd, readEnd *os.File, _ chan struct{}) {
	if readEnd != nil {
		_ = readEnd.Close()
	}
	if cmd == nil {
		return
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
}

// stopAudio stops and reaps the microphone helper. The session's run goroutine
// calls it on the way out, after ffmpeg has closed the pipe.
func (s *screenRecSession) stopAudio() {
	if s == nil || s.audio == nil {
		return
	}
	if s.audio.Process != nil {
		_ = s.audio.Process.Kill()
	}
	if s.audioDone != nil {
		select {
		case <-s.audioDone:
		case <-time.After(time.Second):
		}
	}
}
