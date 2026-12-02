package main

import (
	"bytes"
	"crypto/aes"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"
)

func TestChatVoiceInvitesRequireSecureRelayAndRoom(t *testing.T) {
	base := "wss://voice.example.com/voice"
	invite, err := chatVoiceNewInvite(base)
	if err != nil || !strings.HasPrefix(invite, base+"/") {
		t.Fatalf("invite = %q, %v", invite, err)
	}
	if parsed, ok := chatVoiceInviteFromMessage("Voice Channel for Alex\n" + chatVoiceInviteLine + invite); !ok || parsed != invite {
		t.Fatalf("message invite = %q, %v", parsed, ok)
	}
	if second, err := chatVoiceNewInvite(base); err != nil || second == invite {
		t.Fatalf("second invite = %q, %v", second, err)
	}
	for _, raw := range []string{
		"ws://voice.example.com/voice",
		"https://voice.example.com/voice",
		"wss://user:pass@voice.example.com/voice",
		"wss://voice.example.com/voice?token=x",
		"wss://voice.example.com/other",
	} {
		if _, err := chatVoiceRelayBase(raw); err == nil {
			t.Errorf("accepted invalid relay %q", raw)
		}
	}
	if base, err := chatVoiceRelayBase("ws://127.0.0.1:8790/voice"); err != nil || base == "" {
		t.Fatalf("local relay = %q, %v", base, err)
	}
	if _, ok := chatVoiceInviteURL("wss://voice.example.com/voice/not-a-room"); ok {
		t.Fatal("accepted invalid room")
	}
}

func TestChatVoiceMixerWaitsForJitterAndClips(t *testing.T) {
	var mx chatVoiceMixer
	positive := make([]byte, chatVoiceFrameBytes)
	negative := make([]byte, chatVoiceFrameBytes)
	negativeSample := int16(-10000)
	for i := 0; i < chatVoiceFrameBytes; i += 2 {
		binary.LittleEndian.PutUint16(positive[i:], uint16(int16(25000)))
		binary.LittleEndian.PutUint16(negative[i:], uint16(negativeSample))
	}
	play := func() int16 {
		frame := mx.frame()
		if len(frame) != chatVoiceFrameBytes {
			t.Fatalf("played %d bytes", len(frame))
		}
		return int16(binary.LittleEndian.Uint16(frame))
	}
	// Nobody plays yet: a spurt waits for its reserve and the device's lead.
	start := chatVoiceJitterStart + chatVoiceOutLead/chatVoiceFrameBytes
	for i := 0; i < start-1; i++ {
		mx.add(chatVoicePacket{slot: 1, pcm: positive})
	}
	if got := mx.frame(); got != nil {
		t.Fatal("played before jitter lead")
	}
	mx.add(chatVoicePacket{slot: 1, pcm: positive})
	if got := play(); got != 25000 {
		t.Fatalf("single speaker sample = %d", got)
	}
	// A second speaker joining a call in progress needs only its reserve.
	for i := 0; i < chatVoiceJitterStart; i++ {
		mx.add(chatVoicePacket{slot: 2, pcm: negative})
	}
	if got := play(); got != 15000 {
		t.Fatalf("mixed sample = %d", got)
	}
	mx.add(chatVoicePacket{slot: 2, pcm: positive})
	play() // the second speaker's last quiet frame
	if got := play(); got != 32767 {
		t.Fatalf("clipped sample = %d", got)
	}
}

// Mumble's UDP voice encryption: OCB2-AES128 against the vectors of
// draft-krovetz-ocb-00 (Mumble's own TestCrypt uses them), then the packet
// layer — late packets taken, lost ones counted, replays and tampering
// refused.
func TestChatVoiceMumbleCrypt(t *testing.T) {
	key := make([]byte, aes.BlockSize)
	for i := range key {
		key[i] = byte(i)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	var nonce [aes.BlockSize]byte
	copy(nonce[:], key)
	for _, v := range []struct {
		n      int
		c, tag string
	}{
		{0, "", "bf3108130773ad5ec70ec69e7875a7b0"},
		{16, "52e48f5d19fe2d9869f0c4a4b3d2be57", "f7ee49ae7aa5b5e6645db6b3966136f9"},
		{40, "f75d6bc8b4dc8d66b836a2b08b32a6369f1cd3c5228d79fd6c267f5f6aa7b231c7dfb9d59951ae9c",
			"9db0cdf880f73e3e10d4eb3217766688"},
	} {
		plain := make([]byte, v.n)
		for i := range plain {
			plain[i] = byte(i)
		}
		sealed := make([]byte, v.n)
		tag := mumbleOCBEncrypt(block, sealed, plain, &nonce)
		if hex.EncodeToString(sealed) != v.c || hex.EncodeToString(tag[:]) != v.tag {
			t.Errorf("%d bytes: %x, tag %x", v.n, sealed, tag)
		}
		opened := make([]byte, v.n)
		if back, ok := mumbleOCBDecrypt(block, opened, sealed, &nonce); !ok || back != tag || !bytes.Equal(opened, plain) {
			t.Errorf("%d bytes: did not open again", v.n)
		}
	}
	// One side's client nonce is the other side's server nonce.
	cn, sn := bytes.Repeat([]byte{7}, aes.BlockSize), bytes.Repeat([]byte{9}, aes.BlockSize)
	var tx, rx mumbleCrypt
	if !tx.setKey(key, cn, sn) || !rx.setKey(key, sn, cn) {
		t.Fatal("setKey refused 16-byte values")
	}
	var packets [][]byte
	for i := 0; i < 40; i++ {
		packets = append(packets, tx.encrypt(nil, []byte{byte(i), 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}))
	}
	buf := make([]byte, 64)
	open := func(p []byte) bool {
		n, ok := rx.decrypt(buf, p)
		return ok && n == len(p)-4 && buf[1] == 1 && buf[n-1] == byte(n-1)
	}
	for _, i := range []int{0, 1, 3, 2, 4, 9, 5} { // 2 and 5 late, 6–8 lost
		if !open(packets[i]) {
			t.Errorf("packet %d refused", i)
		}
	}
	if open(packets[5]) {
		t.Error("a replayed packet was accepted")
	}
	if !open(packets[39]) || rx.lost != 3+29 { // 6–8 and 10–38
		t.Errorf("after a gap: lost %d", rx.lost)
	}
	tampered := tx.encrypt(nil, []byte("voice"))
	tampered[len(tampered)-1] ^= 1
	if open(tampered) {
		t.Error("a tampered packet was accepted")
	}
}

func TestChatVoiceMumbleParsersRejectBadInput(t *testing.T) {
	invite := chatVoiceMumbleURL(chatVoiceDefaultServer, chatVoiceDefaultRoom)
	if server, room, ok := chatVoiceMumbleInvite(invite); !ok || server != chatVoiceDefaultServer || room != chatVoiceDefaultRoom {
		t.Fatalf("invite %q = %q %q %v", invite, server, room, ok)
	}
	if got, ok := chatVoiceInviteFromMessage("Voice Channel is open\n" + chatVoiceInviteLine + invite); !ok || got != invite {
		t.Fatalf("message invite = %q, %v", got, ok)
	}
	for _, raw := range []string{
		"mumble://user:pw@mumble.example.com/Room",
		"mumble://mumble.example.com:99999/Room",
		"mumble://mumble.example.com/",
		"mumble://mumble.example.com/Room/../../x",
		"mumble://mumble.example.com/" + strings.Repeat("a", 65),
		"http://mumble.example.com/Room",
	} {
		if _, _, ok := chatVoiceMumbleInvite(raw); ok {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, v := range []uint64{0, 0x7f, 0x80, 0x3fff, 0x4000, 0x1fffff, 0x200000, 0xfffffff, 0x10000000, 0xffffffff, 1 << 40} {
		b := mumbleAppendVarint(nil, v)
		if got, n := mumbleReadVarint(b); got != v || n != len(b) {
			t.Errorf("varint %#x: got %#x, %d of %d bytes", v, got, n, len(b))
		}
		if _, n := mumbleReadVarint(b[:len(b)-1]); len(b) > 1 && n != 0 {
			t.Errorf("varint %#x: short read accepted", v)
		}
	}
	// A server's packet: header, session 7, sequence 300, three Opus bytes
	// that end the talk spurt.
	pkt := []byte{mumbleVoiceOpus << 5}
	pkt = mumbleAppendVarint(pkt, 7)
	pkt = mumbleAppendVarint(pkt, 300)
	pkt = mumbleAppendVarint(pkt, 3|mumbleOpusTerminator)
	pkt = append(pkt, 1, 2, 3)
	v, ok := mumbleParseVoice(pkt)
	if !ok || v.session != 7 || string(v.opus) != "\x01\x02\x03" || !v.last {
		t.Fatalf("voice = %+v, %v", v, ok)
	}
	if _, ok := mumbleParseVoice(pkt[:len(pkt)-1]); ok {
		t.Error("accepted a cut voice packet")
	}
	// A user_id field that is present but zero still marks a registered user.
	if u, err := mumbleParseUser(mumbleRegisterBody(5)); err != nil || u.session != 5 || !u.hasUserID || u.hasChannel {
		t.Errorf("user state = %+v, %v", u, err)
	}
	if pbEach([]byte{0x1a, 0x05, 'a'}, func(pbField) {}) == nil {
		t.Error("accepted a field longer than the message")
	}
}
