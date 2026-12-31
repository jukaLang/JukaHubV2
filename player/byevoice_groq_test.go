package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// byeVoiceTestPlatform points JukaHub's data folder at a temp card for one test.
type byeVoiceTestPlatform struct {
	trimuiLinuxPlatform
	dir string
}

func (p byeVoiceTestPlatform) DataDir() (string, error) { return p.dir, nil }

func withByeVoiceTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prev := platform
	platform = byeVoiceTestPlatform{dir: dir}
	t.Cleanup(func() { platform = prev })
	return dir
}

// resetByeVoice clears the worker's state for one test and puts it back after.
func resetByeVoice(t *testing.T) {
	t.Helper()
	byeVoice.mu.Lock()
	prevWant, prevChanged, prevClips := byeVoice.want, byeVoice.changed, byeVoice.clips
	prevFailed, prevCleared := byeVoice.failed, byeVoice.cleared
	byeVoice.want, byeVoice.changed, byeVoice.clips = byeVoiceWant{}, time.Time{}, [byeVoiceKinds]byeVoiceClip{}
	byeVoice.failed, byeVoice.cleared = nil, false
	byeVoice.mu.Unlock()
	prevPruned := byeVoicePruned
	byeVoicePruned = ""
	t.Cleanup(func() {
		byeVoice.mu.Lock()
		byeVoice.want, byeVoice.changed, byeVoice.clips = prevWant, prevChanged, prevClips
		byeVoice.failed, byeVoice.cleared = prevFailed, prevCleared
		byeVoice.mu.Unlock()
		byeVoicePruned = prevPruned
	})
}

// setByeVoiceWant records w as the worker's current want, as byeVoiceTick does.
func setByeVoiceWant(w byeVoiceWant) {
	byeVoice.mu.Lock()
	byeVoice.want = w
	byeVoice.mu.Unlock()
}

func withNetOnlineForByeVoice(t *testing.T, online bool) {
	t.Helper()
	prevChecked, prevOnline, prevStale, prevWake := netMon.checked, netMon.online, netMon.stale, netMon.wake
	netMon.checked, netMon.online, netMon.stale, netMon.wake = true, online, false, netWakeWindow{}
	t.Cleanup(func() {
		netMon.checked, netMon.online, netMon.stale, netMon.wake = prevChecked, prevOnline, prevStale, prevWake
	})
}

func withLocalVoiceForByeVoice(t *testing.T, v ttsLocalVoice, ok bool) {
	t.Helper()
	ttsLocalState.mu.Lock()
	prevChecked, prevVoice, prevOK, prevFails := ttsLocalState.checked, ttsLocalState.voice, ttsLocalState.ok, ttsLocalState.fails
	ttsLocalState.checked, ttsLocalState.voice, ttsLocalState.ok, ttsLocalState.fails = true, v, ok, 0
	ttsLocalState.mu.Unlock()
	t.Cleanup(func() {
		ttsLocalState.mu.Lock()
		ttsLocalState.checked, ttsLocalState.voice, ttsLocalState.ok, ttsLocalState.fails = prevChecked, prevVoice, prevOK, prevFails
		ttsLocalState.mu.Unlock()
	})
}

// byeVoiceToneWAV is a short 24 kHz mono WAV with a clear tone in it.
func byeVoiceToneWAV() []byte {
	const rate, ms = 24000, 300
	n := rate * ms / 1000
	pcm := make([]byte, n*2)
	for i := 0; i < n; i++ {
		v := int16(8000)
		if i%2 == 1 {
			v = -8000
		}
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(v))
	}
	return append(ttsTestWAV(len(pcm)), pcm...)
}

type byeVoiceGroqRequest struct {
	path, auth, model, voice, input string
}

func withFakeGroqVoice(t *testing.T, respond func() (int, []byte)) *[]byeVoiceGroqRequest {
	t.Helper()
	var calls []byeVoiceGroqRequest
	old := ttsGroqHTTP
	ttsGroqHTTP = &http.Client{Transport: ttsRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		var payload struct {
			Model string `json:"model"`
			Input string `json:"input"`
			Voice string `json:"voice"`
		}
		_ = json.Unmarshal(body, &payload)
		calls = append(calls, byeVoiceGroqRequest{
			path: req.URL.Path, auth: req.Header.Get("Authorization"),
			model: payload.Model, voice: payload.Voice, input: payload.Input,
		})
		status, data := respond()
		return &http.Response{
			StatusCode: status,
			Header:     http.Header{"Content-Type": []string{"audio/wav"}},
			Body:       io.NopCloser(bytes.NewReader(data)),
		}, nil
	})}
	t.Cleanup(func() { ttsGroqHTTP = old })
	return &calls
}

func TestTTSGroqVoiceChoice(t *testing.T) {
	withLocalVoiceForByeVoice(t, ttsLocalVoice{name: "Piper", kind: "piper", path: "piper", model: "en.onnx"}, true)
	mk := func(custom map[string]interface{}) *Config {
		c := &Config{}
		c.Variables.Custom = custom
		c.Variables.TSPUsername = "Sam"
		return c
	}
	for _, tc := range []struct {
		name      string
		custom    map[string]interface{}
		wantKey   string
		wantVoice string
	}{
		{"groq on", map[string]interface{}{"groq_api_key": "gsk_test", ttsVoiceKey: "autumn"}, "gsk_test", "autumn"},
		{"default voice with key", map[string]interface{}{"groq_api_key": "gsk_test"}, "gsk_test", ttsGroqVoices[0]},
		{"device chosen", map[string]interface{}{"groq_api_key": "gsk_test", ttsVoiceKey: ttsVoiceDevice}, "", ""},
		{"no key", map[string]interface{}{ttsVoiceKey: "hannah"}, "", ""},
		{"no key, no voice", map[string]interface{}{}, "", ""},
	} {
		c := mk(tc.custom)
		key, voice := ttsGroqVoice(c)
		if key != tc.wantKey || voice != tc.wantVoice {
			t.Errorf("%s: ttsGroqVoice = %q/%q, want %q/%q", tc.name, key, voice, tc.wantKey, tc.wantVoice)
		}
		w := byeVoiceWantFor(c)
		if w.name != "Sam" || !w.on {
			t.Errorf("%s: want = %+v, want name Sam and on", tc.name, w)
		}
		if w.groqKey != tc.wantKey || w.groqVoice != tc.wantVoice {
			t.Errorf("%s: want groq = %q/%q, want %q/%q", tc.name, w.groqKey, w.groqVoice, tc.wantKey, tc.wantVoice)
		}
		if tc.wantVoice != "" && w.gender != ttsVoiceGender(tc.wantVoice) {
			t.Errorf("%s: gender = %q, want %q", tc.name, w.gender, ttsVoiceGender(tc.wantVoice))
		}
	}
}

// With Groq's voice on, the name lines come from Groq's speech API and are kept
// under Groq's voice id; the device's voice is not asked, and the greetings are
// put into the cache under the key the launch asks Groq's voice for.
func TestByeVoiceGroqMakesLinesAndCachesGreetings(t *testing.T) {
	const key, voice = "gsk_byevoice_test", "hannah"
	dir := withByeVoiceTestDir(t)
	resetByeVoice(t)
	withNetOnlineForByeVoice(t, true)
	withLocalVoiceForByeVoice(t, ttsLocalVoice{name: "Test", kind: "test-engine", path: "/nonexistent"}, true)
	ttsGateClear()
	t.Cleanup(ttsGateClear)

	wav := byeVoiceToneWAV()
	calls := withFakeGroqVoice(t, func() (int, []byte) { return http.StatusOK, wav })

	w := byeVoiceWant{name: "Sam", on: true, groqKey: key, groqVoice: voice, gender: ttsVoiceGender(voice)}
	setByeVoiceWant(w)
	if !byeVoiceSync(context.Background(), w, false) {
		t.Fatal("the lines were not made although Groq's voice answered")
	}
	if len(*calls) != byeVoiceKinds {
		t.Fatalf("Groq requests = %d, want one per line (%d)", len(*calls), byeVoiceKinds)
	}
	voiceID := ttsCacheGroqID(voice)
	voiceHash := byeVoiceHash(voiceID)
	for kind := 0; kind < byeVoiceKinds; kind++ {
		text := byeVoiceText(kind, "Sam")
		got := (*calls)[kind]
		if got.path != "/openai/v1/audio/speech" || got.auth != "Bearer "+key || got.model != ttsGroqModel ||
			got.voice != voice || got.input != strings.Join(ttsPrepare(text), " ") {
			t.Errorf("request %d = %+v, want the speech call for %q", kind, got, text)
		}
		if _, err := os.Stat(byeVoiceFile(kind, text, voiceHash)); err != nil {
			t.Errorf("kind %d: Groq's file is missing: %v", kind, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "voice-name"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != byeVoiceKinds {
		t.Fatalf("voice-name has %d files, want %d", len(entries), byeVoiceKinds)
	}
	byeVoice.mu.Lock()
	clip := byeVoice.clips[byeVoiceGoodbye]
	byeVoice.mu.Unlock()
	if clip.text != byeVoiceText(byeVoiceGoodbye, "Sam") || clip.voice != voiceHash || len(clip.samples) == 0 || clip.rate <= 0 {
		t.Fatalf("the goodbye clip = %+v, want Groq's sound", clip)
	}
	for _, kind := range []int{byeVoiceMorning, byeVoiceAfternoon, byeVoiceEvening} {
		chunk := byeVoiceChunk(byeVoiceText(kind, "Sam"))
		deadline := time.Now().Add(2 * time.Second)
		for !ttsCacheHas(voiceID, chunk) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if !ttsCacheHas(voiceID, chunk) {
			t.Errorf("%s greeting is not in the cache under Groq's voice", byeVoiceKindNames[kind])
		}
	}
}

// A Groq refusal rests the voice and is not asked again on the next look.
func TestByeVoiceGroqRefusalIsRemembered(t *testing.T) {
	const key, voice = "gsk_byevoice_refused", "diana"
	withByeVoiceTestDir(t)
	resetByeVoice(t)
	withNetOnlineForByeVoice(t, true)
	withLocalVoiceForByeVoice(t, ttsLocalVoice{}, false)
	ttsGateClear()
	t.Cleanup(ttsGateClear)

	calls := withFakeGroqVoice(t, func() (int, []byte) {
		return http.StatusTooManyRequests, []byte(`{"error":{"message":"rate limit reached, try again in 2m"}}`)
	})
	w := byeVoiceWant{name: "Sam", on: true, groqKey: key, groqVoice: voice, gender: ttsVoiceGender(voice)}
	setByeVoiceWant(w)
	if !byeVoiceSync(context.Background(), w, false) {
		t.Fatal("a failed line should not leave work pending")
	}
	if len(*calls) != 1 {
		t.Fatalf("Groq requests = %d, want 1 (the refusal rests the voice)", len(*calls))
	}
	if got := ttsGateCheck(ttsKeyID(key)); got != ttsFailLimit {
		t.Fatalf("gate = %v, want ttsFailLimit", got)
	}
	byeVoiceSync(context.Background(), w, false)
	if len(*calls) != 1 {
		t.Fatalf("Groq was asked again after the refusal: %d requests", len(*calls))
	}
	if entries, _ := os.ReadDir(byeVoiceDir()); len(entries) != 0 {
		t.Fatalf("files were kept without a voice: %d", len(entries))
	}
}
