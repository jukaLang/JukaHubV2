package main

// chatvoice_mumble_udp.go — a Voice room's sound over UDP, the way Mumble's
// own apps send it.
//
// The TLS connection (chatvoice_mumble.go) can carry the voice and always
// gets through, but TCP delivers in order: one packet lost on Wi-Fi holds back
// every packet behind it until it is sent again, a quarter of a second or
// more, and then the backlog arrives at once — the call lags, then stutters.
// Mumble's apps send the voice as UDP datagrams to the server's same port
// instead, each sealed with the key the server hands out on the TLS
// connection (CryptSetup) in OCB2-AES128 with Mumble's 4-byte header, and use
// the TLS connection only while UDP does not get through. JukaHub does the
// same: it pings the server over UDP every second; while the answers come
// back its voice goes by UDP, and the server — which sends each person the
// room's voice the way that person's own voice last arrived — answers by UDP
// too. On a network that drops UDP everything stays on the TLS connection:
// once the pings go unanswered, a ping sent through it tells the server so,
// in case it had started sending by UDP.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// chatMumbleUDPPingEvery is how often the UDP path is checked, and
	// chatMumbleUDPDeadAfter how long it may go unanswered before the voice
	// moves back to the TLS connection.
	chatMumbleUDPPingEvery = time.Second
	chatMumbleUDPDeadAfter = 3500 * time.Millisecond
	// chatMumbleUDPMax bounds a datagram (Mumble's own limit is 1024 bytes).
	chatMumbleUDPMax = 2048
)

// ── Mumble's voice encryption ────────────────────────────────────────────

// mumbleCrypt is Mumble's CryptStateOCB2: AES-128 in OCB2 mode, a 16-byte
// nonce counted up by one per packet (little-endian), and a 4-byte header on
// each datagram — the nonce's low byte and the first three bytes of the tag.
// The receiver rebuilds the whole nonce from that byte, takes packets up to
// 30 places late, and refuses one it has seen. Callers lock.
type mumbleCrypt struct {
	block      cipher.Block
	encIV      [aes.BlockSize]byte
	decIV      [aes.BlockSize]byte
	history    [256]byte
	ready      bool
	good, lost uint32
}

// setKey starts the encryption from the server's CryptSetup: the key, this
// client's nonce (for sending) and the server's (for receiving).
func (cs *mumbleCrypt) setKey(key, clientNonce, serverNonce []byte) bool {
	if len(key) != 16 || len(clientNonce) != aes.BlockSize || len(serverNonce) != aes.BlockSize {
		return false
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return false
	}
	*cs = mumbleCrypt{block: block, ready: true}
	copy(cs.encIV[:], clientNonce)
	copy(cs.decIV[:], serverNonce)
	return true
}

// setDecryptIV takes the server's nonce after a resync.
func (cs *mumbleCrypt) setDecryptIV(serverNonce []byte) bool {
	if !cs.ready || len(serverNonce) != aes.BlockSize {
		return false
	}
	copy(cs.decIV[:], serverNonce)
	return true
}

// mumbleIVInc and mumbleIVDec count a nonce's bytes up or down by one,
// carrying into the next byte (little-endian).
func mumbleIVInc(b []byte) {
	for i := range b {
		b[i]++
		if b[i] != 0 {
			return
		}
	}
}

func mumbleIVDec(b []byte) {
	for i := range b {
		old := b[i]
		b[i]--
		if old != 0 {
			return
		}
	}
}

// encrypt seals plain into one datagram, written over dst's start.
func (cs *mumbleCrypt) encrypt(dst, plain []byte) []byte {
	mumbleIVInc(cs.encIV[:])
	out := append(dst[:0], make([]byte, 4+len(plain))...)
	tag := mumbleOCBEncrypt(cs.block, out[4:], plain, &cs.encIV)
	out[0] = cs.encIV[0]
	copy(out[1:4], tag[:3])
	return out
}

// decrypt opens a datagram into dst, which must hold len(src)-4 bytes, and
// reports the plaintext's length; false for a packet that is damaged,
// forged, too late, or one seen before.
func (cs *mumbleCrypt) decrypt(dst, src []byte) (int, bool) {
	if !cs.ready || len(src) < 4 || len(dst) < len(src)-4 {
		return 0, false
	}
	save := cs.decIV
	iv := src[0]
	restore, late := false, false
	lost := 0
	if cs.decIV[0]+1 == iv {
		// In order, as expected.
		if iv < cs.decIV[0] {
			mumbleIVInc(cs.decIV[1:])
		}
		cs.decIV[0] = iv
	} else {
		// Late, repeated, or after lost packets.
		diff := int(iv) - int(cs.decIV[0])
		if diff > 128 {
			diff -= 256
		} else if diff < -128 {
			diff += 256
		}
		switch {
		case iv < cs.decIV[0] && diff > -30 && diff < 0:
			// Late, from this round of the low byte.
			cs.decIV[0] = iv
			restore, late = true, true
		case iv > cs.decIV[0] && diff > -30 && diff < 0:
			// Late, from the round before it.
			cs.decIV[0] = iv
			mumbleIVDec(cs.decIV[1:])
			restore, late = true, true
		case iv > cs.decIV[0] && diff > 0:
			lost = int(iv) - int(cs.decIV[0]) - 1
			cs.decIV[0] = iv
		case iv < cs.decIV[0] && diff > 0:
			lost = 256 - int(cs.decIV[0]) + int(iv) - 1
			cs.decIV[0] = iv
			mumbleIVInc(cs.decIV[1:])
		default:
			return 0, false
		}
		if cs.history[cs.decIV[0]] == cs.decIV[1] {
			cs.decIV = save
			return 0, false
		}
	}
	n := len(src) - 4
	tag, ok := mumbleOCBDecrypt(cs.block, dst[:n], src[4:], &cs.decIV)
	if !ok || subtle.ConstantTimeCompare(tag[:3], src[1:4]) != 1 {
		cs.decIV = save
		return 0, false
	}
	cs.history[cs.decIV[0]] = cs.decIV[1]
	if restore {
		cs.decIV = save
	}
	cs.good++
	switch {
	case lost > 0:
		cs.lost += uint32(lost)
	case late && cs.lost > 0:
		cs.lost-- // counted lost when the gap showed, then it came
	}
	return n, true
}

// mumbleS2 doubles a block in GF(2^128), big-endian (OCB's "times x");
// mumbleS3 triples it.
func mumbleS2(b *[aes.BlockSize]byte) {
	carry := b[0] >> 7
	for i := 0; i < aes.BlockSize-1; i++ {
		b[i] = b[i]<<1 | b[i+1]>>7
	}
	b[aes.BlockSize-1] = b[aes.BlockSize-1]<<1 ^ carry*0x87
}

func mumbleS3(b *[aes.BlockSize]byte) {
	t := *b
	mumbleS2(b)
	subtle.XORBytes(b[:], b[:], t[:])
}

// mumbleSilentBlock reports whether a block's first fifteen bytes are zero.
func mumbleSilentBlock(p *[aes.BlockSize]byte) bool {
	for _, c := range p[:aes.BlockSize-1] {
		if c != 0 {
			return false
		}
	}
	return true
}

// mumbleOCBEncrypt is Mumble's OCB2-AES encryption of plain into dst (as
// long as plain); it returns the tag. Like Mumble since 1.3.1 it flips one
// bit of a second-to-last block whose first fifteen bytes are zero — digital
// silence makes such blocks — so no packet ever has the shape the 2019
// attack on OCB2 needs.
func mumbleOCBEncrypt(block cipher.Block, dst, plain []byte, nonce *[aes.BlockSize]byte) (tag [aes.BlockSize]byte) {
	var delta, checksum, tmp, pad [aes.BlockSize]byte
	block.Encrypt(delta[:], nonce[:])
	for len(plain) > aes.BlockSize {
		var p [aes.BlockSize]byte
		copy(p[:], plain)
		if len(plain) <= 2*aes.BlockSize && mumbleSilentBlock(&p) {
			p[0] ^= 1
		}
		mumbleS2(&delta)
		subtle.XORBytes(tmp[:], delta[:], p[:])
		block.Encrypt(tmp[:], tmp[:])
		subtle.XORBytes(dst[:aes.BlockSize], delta[:], tmp[:])
		subtle.XORBytes(checksum[:], checksum[:], p[:])
		plain, dst = plain[aes.BlockSize:], dst[aes.BlockSize:]
	}
	mumbleS2(&delta)
	tmp = [aes.BlockSize]byte{}
	tmp[aes.BlockSize-1] = byte(len(plain) * 8)
	subtle.XORBytes(tmp[:], tmp[:], delta[:])
	block.Encrypt(pad[:], tmp[:])
	copy(tmp[:], plain)
	copy(tmp[len(plain):], pad[len(plain):])
	subtle.XORBytes(checksum[:], checksum[:], tmp[:])
	subtle.XORBytes(tmp[:], pad[:], tmp[:])
	copy(dst, tmp[:len(plain)])
	mumbleS3(&delta)
	subtle.XORBytes(tmp[:], delta[:], checksum[:])
	block.Encrypt(tag[:], tmp[:])
	return tag
}

// mumbleOCBDecrypt reverses mumbleOCBEncrypt. ok is false for a packet with
// the shape of the 2019 attack (a last block equal to its offset), which no
// honest sender makes.
func mumbleOCBDecrypt(block cipher.Block, dst, enc []byte, nonce *[aes.BlockSize]byte) (tag [aes.BlockSize]byte, ok bool) {
	var delta, checksum, tmp, pad [aes.BlockSize]byte
	block.Encrypt(delta[:], nonce[:])
	for len(enc) > aes.BlockSize {
		mumbleS2(&delta)
		subtle.XORBytes(tmp[:], delta[:], enc[:aes.BlockSize])
		block.Decrypt(tmp[:], tmp[:])
		subtle.XORBytes(dst[:aes.BlockSize], delta[:], tmp[:])
		subtle.XORBytes(checksum[:], checksum[:], dst[:aes.BlockSize])
		enc, dst = enc[aes.BlockSize:], dst[aes.BlockSize:]
	}
	mumbleS2(&delta)
	tmp = [aes.BlockSize]byte{}
	tmp[aes.BlockSize-1] = byte(len(enc) * 8)
	subtle.XORBytes(tmp[:], tmp[:], delta[:])
	block.Encrypt(pad[:], tmp[:])
	tmp = [aes.BlockSize]byte{}
	copy(tmp[:], enc)
	subtle.XORBytes(tmp[:], tmp[:], pad[:])
	subtle.XORBytes(checksum[:], checksum[:], tmp[:])
	copy(dst, tmp[:len(enc)])
	ok = subtle.ConstantTimeCompare(tmp[:aes.BlockSize-1], delta[:aes.BlockSize-1]) != 1
	mumbleS3(&delta)
	subtle.XORBytes(tmp[:], delta[:], checksum[:])
	block.Encrypt(tag[:], tmp[:])
	return tag, ok
}

// ── The UDP side of one connection ───────────────────────────────────────

// mumbleUDP is one connection's UDP socket, its voice encryption and what
// the pings say about the path.
type mumbleUDP struct {
	conn *net.UDPConn
	// mu guards crypt and out: the writer seals, the UDP reader opens, the
	// TLS reader rekeys.
	mu    sync.Mutex
	crypt mumbleCrypt
	out   []byte
	// Unix nanoseconds of the first ping sent and of the last answer; rtt is
	// that answer's round trip in microseconds.
	firstPing atomic.Int64
	lastPong  atomic.Int64
	rtt       atomic.Int64
	// on: the voice goes by UDP now (the writer decides).
	on atomic.Bool
}

// chatMumbleDialUDP opens the UDP side toward the address the TLS connection
// reached: the same IP (a server knows whose datagrams arrive by the address
// that person's TLS connection came from) and the same port. nil when it
// cannot; the voice then stays on the TLS connection.
func chatMumbleDialUDP(remote net.Addr) *mumbleUDP {
	tcp, ok := remote.(*net.TCPAddr)
	if !ok || tcp == nil {
		return nil
	}
	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: tcp.IP, Port: tcp.Port, Zone: tcp.Zone})
	if err != nil {
		logInfo("chat", "voice: no UDP socket (%v); the voice stays on the TLS connection", err)
		return nil
	}
	return &mumbleUDP{conn: conn}
}

// cryptSetup applies a CryptSetup from the server: a key starts the UDP
// side, a lone server nonce answers our resync request, and an empty one asks
// for our nonce, which is the reply.
func (m *chatMumble) cryptSetup(body []byte) error {
	u := m.udp
	if u == nil {
		return nil
	}
	key, clientNonce, serverNonce, err := mumbleParseCryptSetup(body)
	if err != nil {
		return nil
	}
	u.mu.Lock()
	var reply []byte
	switch {
	case len(key) > 0:
		if !u.crypt.setKey(key, clientNonce, serverNonce) {
			logInfo("chat", "voice: the server's UDP key was not usable; the voice stays on the TLS connection")
		}
	case len(serverNonce) > 0:
		u.crypt.setDecryptIV(serverNonce)
	case u.crypt.ready:
		reply = append([]byte(nil), u.crypt.encIV[:]...)
	}
	u.mu.Unlock()
	if reply != nil {
		return m.send(mumbleMsgCryptSetup, mumbleCryptSetupBody(reply))
	}
	return nil
}

// ready reports whether the server has handed out the voice key.
func (u *mumbleUDP) ready() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.crypt.ready
}

// send seals one voice or ping packet and sends it.
func (u *mumbleUDP) send(plain []byte) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.crypt.ready {
		return errors.New("no voice key yet")
	}
	u.out = u.crypt.encrypt(u.out, plain)
	_, err := u.conn.Write(u.out)
	return err
}

// alive reports whether a ping came back lately.
func (u *mumbleUDP) alive(now time.Time) bool {
	last := u.lastPong.Load()
	return last != 0 && now.Sub(time.Unix(0, last)) < chatMumbleUDPDeadAfter
}

// chatMumbleUDPTick is the writer's own record of the UDP path.
type chatMumbleUDPTick struct {
	probe     []byte
	nextProbe time.Time
	toldTCP   time.Time // when a ping through TLS last told the server to answer there
}

// udpTick runs on the writer every 100 ms: a UDP ping each second, and the
// way the voice goes — by UDP while the answers come back, through the TLS
// connection once they stop. Moving back, a ping sent through the TLS
// connection tells the server to send there too (again every ten seconds
// while UDP stays silent). false: the TLS connection failed.
func (m *chatMumble) udpTick(u *mumbleUDP, now time.Time, t *chatMumbleUDPTick) bool {
	if !u.ready() {
		return true
	}
	if !now.Before(t.nextProbe) {
		t.nextProbe = now.Add(chatMumbleUDPPingEvery)
		t.probe = mumbleUDPPing(t.probe, uint64(now.UnixMicro()))
		if u.send(t.probe) == nil {
			u.firstPing.CompareAndSwap(0, now.UnixNano())
		}
	}
	alive := u.alive(now)
	if alive != u.on.Load() {
		u.on.Store(alive)
		if alive {
			logInfo("chat", "voice: UDP gets through (%d ms); the voice goes by UDP", u.rtt.Load()/1000)
		} else {
			logInfo("chat", "voice: UDP stopped answering; the voice goes through the TLS connection")
		}
	}
	if alive {
		t.toldTCP = time.Time{}
		return true
	}
	first := u.firstPing.Load()
	if first == 0 || now.Sub(time.Unix(0, first)) < chatMumbleUDPDeadAfter || now.Sub(t.toldTCP) < 10*time.Second {
		return true
	}
	if t.toldTCP.IsZero() && u.lastPong.Load() == 0 {
		logInfo("chat", "voice: no answer over UDP (blocked on this network?); the voice stays on the TLS connection")
	}
	t.toldTCP = now
	t.probe = mumbleUDPPing(t.probe, uint64(now.UnixMicro()))
	return m.send(mumbleMsgUDPTunnel, t.probe) == nil
}

// udpReader opens the server's datagrams until the socket is closed: ping
// answers (the path works, and how fast) and the room's voice.
func (m *chatMumble) udpReader(u *mumbleUDP) {
	buf := make([]byte, chatMumbleUDPMax)
	plain := make([]byte, chatMumbleUDPMax)
	failures, bad := 0, 0
	lastGood := time.Now()
	var resyncAt time.Time
	defer func() {
		u.mu.Lock()
		good, lost := u.crypt.good, u.crypt.lost
		u.mu.Unlock()
		if good > 0 {
			logInfo("chat", "voice: %d packets came by UDP, %d lost on the way", good, lost)
		}
	}()
	for {
		n, err := u.conn.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) || m.call.ctx.Err() != nil {
				return
			}
			// "Connection refused" after an ICMP answer, say: keep listening,
			// but not forever on a socket that only fails.
			failures++
			if failures > 100 {
				return
			}
			time.Sleep(20 * time.Millisecond)
			continue
		}
		failures = 0
		u.mu.Lock()
		size, ok := u.crypt.decrypt(plain, buf[:n])
		u.mu.Unlock()
		if !ok || size == 0 {
			// The nonces drifted apart (a long run of lost packets): after five
			// seconds of nothing readable ask the server for its nonce, as
			// Mumble's apps do.
			bad++
			if now := time.Now(); bad >= 8 && now.Sub(lastGood) > 5*time.Second && now.Sub(resyncAt) > 5*time.Second {
				resyncAt = now
				logInfo("chat", "voice: UDP packets from the server do not decrypt; asking it to resync")
				if m.send(mumbleMsgCryptSetup, nil) != nil {
					return
				}
			}
			continue
		}
		bad, lastGood = 0, time.Now()
		p := plain[:size]
		switch p[0] >> 5 {
		case mumbleVoicePing:
			if stamp, k := mumbleReadVarint(p[1:]); k > 0 {
				if rtt := lastGood.UnixMicro() - int64(stamp); rtt >= 0 && rtt < 30_000_000 {
					u.rtt.Store(rtt)
					u.lastPong.Store(lastGood.UnixNano())
				}
			}
		case mumbleVoiceOpus:
			m.voiceIn(p)
		}
	}
}
