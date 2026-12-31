package main

// chatvoice_opus.go — the Opus codec for Voice rooms (chatvoice_mumble.go).
//
// Mumble servers and apps speak Opus. github.com/thesyncim/gopus is a pure-Go
// Opus encoder and decoder (no cgo), so the TrimUI and Windows builds need no
// extra library. Everything that touches the codec's API is in this file.
//
// Audio stays 16 kHz mono, the rate the microphone and the call mixer already
// use (chatvoicechannel.go): Opus accepts it directly, and a 20 ms frame is
// 320 samples. A Mumble app may send 10–60 ms per packet; the decoder hands
// back whatever length the packet holds.

import (
	"encoding/binary"
	"math"
	"runtime"

	"github.com/thesyncim/gopus"
)

const (
	chatOpusRate    = micRate
	chatOpusSamples = chatVoiceFrameBytes / 2 // one 20 ms frame
	// chatOpusMaxOut is 120 ms at 48 kHz, the longest packet Opus allows at
	// its highest rate, so the decoder never runs short of room.
	chatOpusMaxOut    = 5760
	chatOpusMaxPacket = 1500
)

type chatOpusEncoder struct {
	enc *gopus.Encoder
	in  []float32
	out []byte
}

// newChatOpusEncoder makes an encoder for speech at bitrate bits a second.
// gopus starts at 64 kbit/s: far more than speech at 16 kHz needs, and with
// the packet headers over many servers' limit per person, past which the
// server drops packets (chatMumbleBitrate picks a rate under the limit).
func newChatOpusEncoder(bitrate int) (*chatOpusEncoder, error) {
	enc, err := gopus.NewEncoder(gopus.EncoderConfig{SampleRate: chatOpusRate, Channels: 1, Application: gopus.ApplicationVoIP})
	if err != nil {
		return nil, err
	}
	enc.SetBitrate(bitrate)
	// The codec is plain Go and a handheld's cores are slow: a lighter search
	// keeps each frame's encoding far inside its 20 ms, at little cost to
	// speech.
	if runtime.GOARCH == "arm64" || runtime.GOARCH == "arm" {
		enc.SetComplexity(5)
	} else {
		enc.SetComplexity(8)
	}
	return &chatOpusEncoder{enc: enc, in: make([]float32, chatOpusSamples), out: make([]byte, chatOpusMaxPacket)}, nil
}

// encode turns one 20 ms frame of 16-bit little-endian PCM into an Opus
// packet. It returns nil while the encoder is still filling its look-ahead.
// The packet is only valid until the next call.
func (e *chatOpusEncoder) encode(pcm []byte) ([]byte, error) {
	if len(pcm) < chatOpusSamples*2 {
		return nil, nil
	}
	for i := range e.in {
		e.in[i] = float32(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32768
	}
	n, err := e.enc.Encode(e.in, e.out)
	if err != nil || n <= 0 {
		return nil, err
	}
	return e.out[:n], nil
}

type chatOpusDecoder struct {
	dec *gopus.Decoder
	out []float32
}

func newChatOpusDecoder() (*chatOpusDecoder, error) {
	dec, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(chatOpusRate, 1))
	if err != nil {
		return nil, err
	}
	return &chatOpusDecoder{dec: dec, out: make([]float32, chatOpusMaxOut)}, nil
}

// decode appends one packet's audio to dst as 16-bit little-endian PCM.
func (d *chatOpusDecoder) decode(packet, dst []byte) ([]byte, error) {
	n, err := d.dec.Decode(packet, d.out)
	if err != nil {
		return dst, err
	}
	return chatOpusAppendPCM(dst, d.out[:max(0, min(n, len(d.out)))]), nil
}

// conceal appends the codec's guess for samples of audio lost on the way
// (Opus packet loss concealment: the voice carries on instead of clicking
// off), or silence where the codec has nothing to go on. Either keeps the
// talker's timing.
func (d *chatOpusDecoder) conceal(samples int, dst []byte) []byte {
	samples = min(samples, len(d.out))
	if samples <= 0 {
		return dst
	}
	n, err := d.dec.Decode(nil, d.out[:samples])
	if err != nil || n <= 0 {
		return append(dst, make([]byte, samples*2)...)
	}
	return chatOpusAppendPCM(dst, d.out[:min(n, samples)])
}

// chatOpusAppendPCM appends float samples to dst as 16-bit little-endian PCM.
func chatOpusAppendPCM(dst []byte, samples []float32) []byte {
	for _, v := range samples {
		switch {
		case math.IsNaN(float64(v)):
			v = 0
		case v > 1:
			v = 1
		case v < -1:
			v = -1
		}
		dst = binary.LittleEndian.AppendUint16(dst, uint16(int16(v*32767)))
	}
	return dst
}
