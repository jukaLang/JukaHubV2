package main

// chatvoiceclip_test.go — a chat voice clip is recorded at full band: 48 kHz
// mono, not the 16 kHz a call and voice typing need (chatvoiceclip.go,
// voicemic.go). Nothing here opens a device; it pins the numbers the capture
// and the WAV header are built from.

import (
	"encoding/binary"
	"testing"
)

// The clip's rate is the microphone's own, and above what a call uses.
func TestChatVoiceClipRecordsAtFullBand(t *testing.T) {
	if chatVoiceClipRate != micClipRate || micClipRate != 48000 {
		t.Fatalf("clip rate = %d, micClipRate = %d, want 48 kHz", chatVoiceClipRate, micClipRate)
	}
	if chatVoiceClipRate <= micRate {
		t.Fatalf("clip rate %d is not above the call's %d", chatVoiceClipRate, micRate)
	}
	// Two minutes of mono 16-bit at that rate must fit the smallest upload a
	// chat server takes (Discord's default is 20 MiB).
	bytes := chatVoiceClipRate * 2 * int(chatVoiceClipMax.Seconds())
	if bytes > chatUploadDefault {
		t.Fatalf("a full-length clip is %d bytes, over the %d-byte upload limit", bytes, chatUploadDefault)
	}
}

// A clip's WAV says 48 kHz, and its own length adds up to the time it holds.
func TestVoiceClipWAVCarriesItsRate(t *testing.T) {
	pcm := make([]byte, chatVoiceClipRate*2) // one second of mono 16-bit
	wav := vkEncodeWAV(pcm, chatVoiceClipRate)
	if got := binary.LittleEndian.Uint32(wav[24:]); got != chatVoiceClipRate {
		t.Fatalf("WAV rate = %d, want %d", got, chatVoiceClipRate)
	}
	if got := binary.LittleEndian.Uint32(wav[28:]); got != chatVoiceClipRate*2 {
		t.Fatalf("WAV byte rate = %d, want %d", got, chatVoiceClipRate*2)
	}
	if got := binary.LittleEndian.Uint32(wav[40:]); int(got) != len(pcm) {
		t.Fatalf("WAV data length = %d, want %d", got, len(pcm))
	}
	if got := len(wav); got-44 != chatVoiceClipRate*2 {
		t.Fatalf("WAV holds %d samples, want one second at %d", got-44, chatVoiceClipRate)
	}
}

// arecord's buffer keeps two seconds at whatever rate the stream records at.
func TestMicPipeKeepsTwoSecondsAtItsRate(t *testing.T) {
	if got := micPipeMaxBytesFor(0); got != micPipeMaxBytes {
		t.Fatalf("default pipe buffer = %d, want %d", got, micPipeMaxBytes)
	}
	if got := micPipeMaxBytesFor(micRate); got != micPipeMaxBytes {
		t.Fatalf("16 kHz pipe buffer = %d, want %d", got, micPipeMaxBytes)
	}
	if got, want := micPipeMaxBytesFor(chatVoiceClipRate), chatVoiceClipRate*micFrameBytes*2; got != want {
		t.Fatalf("48 kHz pipe buffer = %d, want two seconds (%d)", got, want)
	}
}

// The channel choice still takes half a second of voice at the stream's own
// rate, not at 16 kHz's idea of it.
func TestMicPickerDecidesInHalfASecondAtItsRate(t *testing.T) {
	const rate = chatVoiceClipRate
	frame := make([]byte, micFrameBytes)
	// A loud left channel, a silent right one: left carries the voice.
	binary.LittleEndian.PutUint16(frame[0:], 12000)
	dst := make([]byte, rate*2)
	half := rate / 2

	early := &micPicker{need: half}
	feed := func(p *micPicker, frames int) {
		src := make([]byte, 0, frames*micFrameBytes)
		for i := 0; i < frames; i++ {
			src = append(src, frame...)
		}
		if out := p.downmix(dst[:min(len(dst), frames*2)], src); out == 0 {
			t.Fatal("downmix wrote nothing")
		}
	}
	feed(early, half-1)
	if early.mode != 0 {
		t.Fatalf("the choice settled before half a second at %d Hz", rate)
	}
	feed(early, 2)
	if early.mode != micPickLeft {
		t.Fatalf("choice = %d, want the left channel once half a second at %d Hz was heard", early.mode, rate)
	}
	// A picker made without a rate (the zero value) still uses half a second
	// at the usual 16 kHz.
	if got := micDecideFrames; got != micRate/2 {
		t.Fatalf("micDecideFrames = %d, want half a second at %d Hz", got, micRate)
	}
}
