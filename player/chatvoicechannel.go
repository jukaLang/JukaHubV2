package main

// chatvoicechannel.go — native, live voice for Chat. The app captures, mixes
// and plays 20 ms PCM frames through the same SDL devices as the rest of the
// launcher. A call travels either through a free public Mumble server
// (chatvoice_mumble.go: the Voice tab's community room, and private Voice
// Channels when no relay is set) or through a self-hosted JukaHub relay
// (cmd/voice-relay). Discord only carries the invitation message, never the
// call's audio.
//
// Delay is what makes a call feel slow, so every stage keeps it short. The
// call's own pump goroutine reads the microphone every 10 ms from a 16 ms
// device buffer (the UI thread only opens and closes it), cleans it — the
// voice band only, without the speaker's echo, the background or a feedback
// howl (chatvoice_clean.go, 10 ms) — evens its level out (chatVoiceMicFilter)
// and hands each frame on the moment it is full. Each
// speaker heard gets a small jitter buffer (chatVoiceSlot): a talk spurt
// starts with 40 ms in reserve, the reserve grows only when the network
// actually ran it dry mid-sentence, and a backlog that a stalled connection
// delivered at once is dropped instead of keeping the call behind for good.
// The speaker device is fed from those buffers at its own pace, 40 ms ahead.

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/veandco/go-sdl2/sdl"
)

const (
	chatVoiceRelayKey   = "voiceRelayURL"
	chatVoiceInviteLine = "Join in JukaHub: "
	chatVoiceFrameBytes = 640 // 20 ms, 16 kHz mono, signed 16-bit PCM
	chatVoiceMaxMembers = 8
	chatVoiceAudioQueue = 256
	chatVoiceSendQueue  = 4
	// chatVoiceOutSamples is the speaker device's own buffer (16 ms), and
	// chatVoiceOutLead what playback keeps queued on it while anyone speaks:
	// 40 ms, more than a whole period of slack for a late wake-up of the
	// playback goroutine.
	chatVoiceOutSamples = 256
	chatVoiceOutLead    = 2 * chatVoiceFrameBytes
	// A speaker's jitter buffer keeps chatVoiceJitterStart frames in reserve
	// while a talk spurt plays, one more (up to chatVoiceJitterMax) each time
	// the network runs it dry mid-sentence, one fewer after ten calm seconds;
	// it holds chatVoiceQueueMax frames (500 ms) at most.
	chatVoiceJitterStart = 2
	chatVoiceJitterMax   = 8
	chatVoiceQueueMax    = 25
	// chatVoiceTrimEvery is how many frames (1 s) a speaker plays between
	// checks for a backlog to drop.
	chatVoiceTrimEvery = 50
	// chatVoiceMicGone is the status while the microphone will not open.
	chatVoiceMicGone = "Listening only — microphone unavailable"
)

var chatVoicePathRE = regexp.MustCompile(`^/voice/[0-9a-f]{32}$`)

type chatVoicePerson struct {
	Slot uint8  `json:"slot"`
	Name string `json:"name"`
	// Muted and Talking are filled in by JukaHub (Mumble rooms and the
	// snapshot), never read from a relay.
	Muted   bool `json:"-"`
	Talking bool `json:"-"`
}

type chatVoicePacket struct {
	slot uint8
	pcm  []byte
	// end: the sender marked this frame as its talk spurt's last.
	end bool
}

type chatVoiceSnapshot struct {
	Invite    string
	Status    string
	People    []chatVoicePerson
	Connected bool
	Muted     bool
	OwnSlot   uint8
	StartedAt time.Time
	// Ended: the server refused and the call stopped retrying.
	Ended bool
	// Community: this is the Voice tab's shared room (decided at join, so a
	// settings change mid-call does not relabel it).
	Community bool
	// The microphone, for the Voice page: open, has given any sound, has
	// stayed silent since it opened (muted or blocked), how loud it is now
	// (RMS 0..1, after the automatic gain) and which device records.
	MicOpen   bool
	MicHeard  bool
	MicSilent bool
	MicLevel  float64
	MicVia    string
	// PingMS is the round trip to the voice server (0: not known yet).
	PingMS int
}

type chatVoiceCall struct {
	mu           sync.RWMutex
	invite       string
	status       string
	people       []chatVoicePerson
	connected    bool
	speakerError bool
	muted        bool
	ownSlot      uint8
	startedAt    time.Time
	announce     []string
	announced    bool
	ctx          context.Context
	cancel       context.CancelFunc
	send         chan []byte
	receive      chan chatVoicePacket
	// heard is when each person's voice last arrived (by Slot), for the
	// talking dots on the Voice page.
	heard map[uint8]time.Time
	// nameTry and namePlain are touched only by the connection goroutine: a
	// Mumble server that says the name is taken gets a numbered one next
	// time, one that refuses its characters a plain JukaHub-xxxx name.
	nameTry   int
	namePlain bool
	// joinWaits counts connections in a row whose room request got no
	// answer at all (chatvoice_mumble.go reader), so a silent server ends
	// the call instead of retrying forever. Connection goroutine only.
	joinWaits int
	// ended is set (under mu) when the server refused and run gave up;
	// community marks the Voice tab's room.
	ended     bool
	community bool
	// micMu guards mic and pending between the UI thread, which opens and
	// closes the microphone (chatVoiceChannelTick), and the pump goroutine,
	// which reads it. mic itself is only ever set on the UI thread.
	micMu   sync.Mutex
	mic     *micStream
	pending []byte
	// UI thread only: failed opens in a row, and when to try again.
	micFails   int
	micRetryAt time.Time
	// Under mu, for the Voice page: the microphone (pump and
	// chatVoiceChannelTick) and the line to the server (chatvoice_mumble.go).
	micOpen  bool
	micHeard bool
	micSince time.Time
	micLevel float64
	micVia   string
	pingMS   int
	// playedAt is when playback last sent others' voices to the speaker
	// (unix ns): the microphone hears them too, and the gain must not
	// learn from them (pump).
	playedAt atomic.Int64
	// echo is what the speaker played, on the timeline the pump's cleaner
	// takes the speaker's echo out by (chatvoice_clean.go).
	echo *chatVoiceEchoRef
}

// The pointer itself is only changed on the UI thread. Background workers
// retain their own call pointer and never refer to a replacement call.
var chatVoiceCurrent *chatVoiceCall

func init() { Cleanup = append(Cleanup, chatVoiceLeave) }

func chatVoiceSnapshotNow() chatVoiceSnapshot {
	c := chatVoiceCurrent
	if c == nil {
		return chatVoiceSnapshot{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	people := append([]chatVoicePerson(nil), c.people...)
	for i := range people {
		people[i].Talking = time.Since(c.heard[people[i].Slot]) < 350*time.Millisecond
	}
	return chatVoiceSnapshot{Invite: c.invite, Status: c.status,
		People: people, Connected: c.connected,
		Muted: c.muted, OwnSlot: c.ownSlot, StartedAt: c.startedAt, Ended: c.ended, Community: c.community,
		MicOpen: c.micOpen, MicHeard: c.micHeard, MicLevel: c.micLevel, MicVia: c.micVia,
		MicSilent: c.micOpen && !c.micHeard && time.Since(c.micSince) > 3*time.Second,
		PingMS:    c.pingMS}
}

// setPing shows the round trip to the voice server (chatvoice_mumble.go); 0
// clears it.
func (c *chatVoiceCall) setPing(ms int) {
	c.mu.Lock()
	c.pingMS = ms
	c.mu.Unlock()
}

func (c *chatVoiceCall) setStatus(status string) {
	c.mu.Lock()
	c.status = status
	c.mu.Unlock()
}

func (c *chatVoiceCall) setConnected(connected bool, status string) {
	c.mu.Lock()
	c.connected = connected
	c.status = status
	c.mu.Unlock()
}

// markConnected is the moment a call is live: the status says so and a
// waiting invitation is posted.
func (c *chatVoiceCall) markConnected() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.markConnectedLocked()
}

func (c *chatVoiceCall) markConnectedLocked() {
	c.connected = true
	if c.speakerError {
		c.status = "Listening unavailable — speaker could not open"
	} else {
		c.status = "Connected"
	}
	if !c.announced {
		c.announced = true
		names := append([]string(nil), c.announce...)
		chatOnMain(func(*Config) {
			if chatVoiceCurrent == c {
				postChatMessageFiles(chatDisplayName(), chatVoiceInviteLabel(names)+"\n"+chatVoiceInviteLine+c.invite, nil, true)
			}
		})
	}
}

func (c *chatVoiceCall) markHeard(slot uint8) {
	if slot == 0 {
		return
	}
	c.mu.Lock()
	if c.heard == nil {
		c.heard = map[uint8]time.Time{}
	}
	c.heard[slot] = time.Now()
	c.mu.Unlock()
}

func (c *chatVoiceCall) setPeople(people []chatVoicePerson, own uint8) {
	c.mu.Lock()
	c.people = people
	c.ownSlot = own
	c.mu.Unlock()
}

func chatVoiceInCall() bool { return chatVoiceCurrent != nil }

// chatVoiceRelayBase allows encrypted Internet calls and plain sockets only
// to local/private addresses. An invitation never carries credentials.
func chatVoiceRelayBase(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.User != nil || u.Hostname() == "" ||
		u.RawQuery != "" || u.Fragment != "" || u.Path != "/voice" {
		return "", errors.New("enter a relay address like wss://voice.example.com/voice")
	}
	if u.Scheme != "wss" {
		if u.Scheme != "ws" || !chatVoiceLocalHost(u.Hostname()) {
			return "", errors.New("Internet voice relays need a secure wss:// address")
		}
	}
	return u.String(), nil
}

func chatVoiceLocalHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
	}
	return strings.HasSuffix(strings.ToLower(host), ".local") || strings.HasSuffix(strings.ToLower(host), ".lan")
}

func chatVoiceInviteURL(raw string) (string, bool) {
	if server, room, ok := chatVoiceMumbleInvite(raw); ok {
		return chatVoiceMumbleURL(server, room), true
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || !chatVoicePathRE.MatchString(u.Path) {
		return "", false
	}
	base := *u
	base.Path = "/voice"
	if _, err := chatVoiceRelayBase(base.String()); err != nil {
		return "", false
	}
	return u.String(), true
}

func chatVoiceInviteFromMessage(text string) (string, bool) {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, chatVoiceInviteLine) {
			return chatVoiceInviteURL(strings.TrimPrefix(line, chatVoiceInviteLine))
		}
	}
	return "", false
}

func chatVoiceRelayConfigured(config *Config) string {
	if env := strings.TrimSpace(os.Getenv("JUKAHUB_VOICE_RELAY")); env != "" {
		if base, err := chatVoiceRelayBase(env); err == nil {
			return base
		}
	}
	if config != nil && config.Variables.Custom != nil {
		if raw, ok := config.Variables.Custom[chatVoiceRelayKey].(string); ok {
			if base, err := chatVoiceRelayBase(raw); err == nil {
				return base
			}
		}
	}
	return ""
}

func chatVoiceSetRelay(config *Config, raw string) error {
	if strings.TrimSpace(raw) == "" {
		// No relay: private Voice Channels use the voice server.
		return chatVoiceSetCustom(config, chatVoiceRelayKey, "")
	}
	base, err := chatVoiceRelayBase(raw)
	if err != nil {
		return err
	}
	if config == nil {
		return errors.New("settings are not available")
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[chatVoiceRelayKey] = base
	saveUserConfigDebounced(userConfigFromVariables(config))
	return nil
}

func chatVoiceNewInvite(base string) (string, error) {
	base, err := chatVoiceRelayBase(base)
	if err != nil {
		return "", err
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	return base + "/" + hex.EncodeToString(id), nil
}

// chatVoiceStartFor opens a native call and announces the invitation in the
// community conversation. Names select who is asked; the room URL is a secret
// bearer link, visible to anyone who can read that channel. A room on a
// public Mumble server is also listed, by its random name, to everyone on
// that server.
func chatVoiceStartFor(config *Config, names []string) {
	if snap := chatVoiceSnapshotNow(); snap.Invite != "" && !snap.Ended && !snap.Community {
		// Already in a private call: ask these people into it.
		if len(names) > 0 {
			postChatMessageFiles(chatDisplayName(), chatVoiceInviteLabel(names)+"\n"+chatVoiceInviteLine+snap.Invite, nil, true)
		}
		chatVoiceOpenScene(config)
		return
	}
	// A new private room (the voice room, if joined, is left for it).
	var invite string
	var err error
	if base := chatVoiceRelayConfigured(config); base != "" {
		invite, err = chatVoiceNewInvite(base)
	} else {
		// No relay of one's own: a private room on the free voice server.
		invite, err = chatVoiceNewPrivateInvite(config)
	}
	if err != nil {
		showToast("Could not start the Voice Channel", ToastWarn())
		return
	}
	chatVoiceJoinWithAnnouncement(invite, names)
	chatVoiceOpenScene(config)
}

func chatVoicePromptRelay(config *Config, after func()) {
	seed := chatVoiceRelayConfigured(config)
	tbxOpenPrompt("Voice relay address", "wss://voice.example.com/voice", seed, func(value string) {
		if err := chatVoiceSetRelay(config, value); err != nil {
			showToast(err.Error(), ToastWarn())
			return
		}
		if after != nil {
			after()
		}
	})
}

func chatVoiceJoin(invite string) bool {
	return chatVoiceJoinInternal(invite, nil, false)
}

func chatVoiceJoinWithAnnouncement(invite string, names []string) bool {
	return chatVoiceJoinInternal(invite, names, true)
}

func chatVoiceJoinInternal(invite string, names []string, announce bool) bool {
	valid, ok := chatVoiceInviteURL(invite)
	if !ok {
		showToast("This Voice Channel invite is not valid", ToastWarn())
		return false
	}
	if snap := chatVoiceSnapshotNow(); chatVoiceCurrent != nil && snap.Invite == valid && !snap.Ended {
		return true
	}
	sendQueue := chatVoiceSendQueue
	if server, _, ok := chatVoiceMumbleInvite(valid); ok {
		if server != chatVoiceServerConfigured(appConfig) {
			// Everyone who should meet uses the server chosen in settings; an
			// invitation for another one is not followed silently.
			showToast("This invitation uses another voice server ("+server+"). Pick it under Voice → Voice server to join.", ToastWarn())
			return false
		}
		sendQueue = chatVoiceSendQueueMumble
	}
	if prev := chatVoiceSnapshotNow(); prev.Invite != "" && prev.Invite != valid {
		if prev.Community {
			showToast("Left the voice room", ToastInfo())
		} else {
			showToast("Left the previous Voice Channel", ToastInfo())
		}
	}
	chatVoiceLeave()
	ctx, cancel := context.WithCancel(context.Background())
	c := &chatVoiceCall{invite: valid, status: "Connecting…", startedAt: time.Now(),
		ctx: ctx, cancel: cancel, send: make(chan []byte, sendQueue),
		receive: make(chan chatVoicePacket, chatVoiceAudioQueue), announced: !announce,
		announce: append([]string(nil), names...), community: valid == chatVoiceCommunityInvite(appConfig),
		echo: newChatVoiceEchoRef()}
	chatVoiceCurrent = c
	go c.run(chatDisplayName())
	go c.playback()
	go c.pump()
	return true
}

// chatVoiceRetry starts a refused call again: the voice room by the current
// settings, a private channel with its invitation still owed.
func chatVoiceRetry(config *Config) {
	c := chatVoiceCurrent
	if c == nil {
		return
	}
	c.mu.RLock()
	invite, community, announced := c.invite, c.community, c.announced
	names := append([]string(nil), c.announce...)
	c.mu.RUnlock()
	if community {
		chatVoiceJoinCommunity(config)
		return
	}
	chatVoiceJoinInternal(invite, names, !announced)
}

func chatVoiceLeave() {
	c := chatVoiceCurrent
	if c == nil {
		return
	}
	chatVoiceCurrent = nil
	c.cancel()
	c.closeMic()
}

// closeMic stops the call's microphone (UI thread). The pump reaches it only
// under micMu, so once it is taken out here it is the UI thread's to close.
func (c *chatVoiceCall) closeMic() {
	c.micMu.Lock()
	m := c.mic
	c.mic = nil
	c.pending = c.pending[:0]
	c.micMu.Unlock()
	if m == nil {
		return
	}
	m.Close()
	c.mu.Lock()
	c.micOpen, c.micLevel = false, 0
	c.mu.Unlock()
}

// Other voice features get the microphone immediately. The live channel
// resumes capture after they finish, while remote audio remains audible.
func chatVoicePauseCapture() {
	if c := chatVoiceCurrent; c != nil {
		c.closeMic()
	}
}

func chatVoiceToggleMute() {
	c := chatVoiceCurrent
	if c == nil {
		return
	}
	c.mu.Lock()
	c.muted = !c.muted
	muted := c.muted
	c.mu.Unlock()
	if muted {
		c.closeMic()
		chatVoiceDiscardSend(c.send)
		return
	}
	// Unmuting tries the microphone again at once.
	c.micFails, c.micRetryAt = 0, time.Time{}
}

func chatVoiceDiscardSend(send chan []byte) {
	for {
		select {
		case <-send:
		default:
			return
		}
	}
}

func (c *chatVoiceCall) snapshotConnected() (connected, muted bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.connected, c.muted
}

// Called each frame on the UI thread: it opens the microphone while the call
// should hear it and closes it otherwise (muted, or another voice feature has
// it); the pump goroutine does the reading. Capture is not tied to the Voice
// Channel scene: people can return to Chat while still talking.
func chatVoiceChannelTick() {
	c := chatVoiceCurrent
	if c == nil {
		return
	}
	connected, muted := c.snapshotConnected()
	if !connected || muted || chatVoiceRecording() || vkVoiceActive() ||
		(c.mic == nil && micVoiceUsers.Load() > 0) {
		c.closeMic()
		if !connected || muted {
			chatVoiceDiscardSend(c.send)
		}
		return
	}
	if c.mic != nil || time.Now().Before(c.micRetryAt) {
		return
	}
	mic, err := micOpenLive()
	if err != nil {
		// Often the codec is still held by a device another feature closed a
		// moment ago: try twice more before the call goes on listening only.
		c.micFails++
		if c.micFails < 3 {
			c.micRetryAt = time.Now().Add(time.Duration(c.micFails) * 2 * time.Second)
			logInfo("chat", "voice: the microphone did not open (%v); trying again", err)
			return
		}
		c.micFails = 0
		logWarn("chat", "voice: no microphone for the call (%v); listening only", err)
		c.mu.Lock()
		c.status = chatVoiceMicGone
		c.muted = true
		c.mu.Unlock()
		return
	}
	c.micFails = 0
	c.micMu.Lock()
	c.mic = mic
	c.pending = c.pending[:0]
	c.micMu.Unlock()
	c.mu.Lock()
	c.micOpen, c.micHeard, c.micSince, c.micLevel, c.micVia = true, false, time.Now(), 0, mic.Via()
	if c.status == chatVoiceMicGone && c.connected {
		c.status = "Connected"
	}
	c.mu.Unlock()
}

// pump reads the microphone every 10 ms on its own goroutine and hands the
// connection each 20 ms frame the moment it is full, cleaned
// (chatVoiceCleaner) and evened out (chatVoiceMicFilter). Read once a UI
// frame, as before, the sound left in bursts as slow as the screen — 66 ms
// apart at the handheld's idle 15 fps — and every listener had to wait out
// the gaps.
func (c *chatVoiceCall) pump() {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	buf := make([]byte, micRate/5) // 100 ms of 16-bit mono
	var filter chatVoiceMicFilter
	filter.gain = math.Float64frombits(chatVoiceMicGain.Load())
	defer func() { chatVoiceMicGain.Store(math.Float64bits(filter.gain)) }()
	var clean *chatVoiceCleaner
	if os.Getenv("JUKAHUB_VOICE_CLEAN") != "0" {
		clean = newChatVoiceCleaner(c.echo)
		defer clean.logSummary()
	}
	// lastMic tells a reopened microphone: the UI thread emptied pending
	// for it, and its samples count from zero again.
	var lastMic *micStream
	var frames [][]byte
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-tick.C:
		}
		c.micMu.Lock()
		mic := c.mic
		if mic == nil {
			c.micMu.Unlock()
			continue
		}
		if mic != lastMic {
			lastMic = mic
			if clean != nil {
				clean.restart()
			}
		}
		for i := 0; i < 4; i++ {
			n := mic.Read(buf)
			if n <= 0 {
				break
			}
			c.pending = append(c.pending, buf[:n]...)
			if clean != nil {
				clean.arrived(n/2, time.Now())
			}
		}
		frames = frames[:0]
		off := 0
		for len(c.pending)-off >= chatVoiceFrameBytes {
			frames = append(frames, append([]byte(nil), c.pending[off:off+chatVoiceFrameBytes]...))
			off += chatVoiceFrameBytes
		}
		c.pending = c.pending[:copy(c.pending, c.pending[off:])]
		heard, via := mic.Heard(), mic.Via()
		c.micMu.Unlock()
		echo := time.Since(time.Unix(0, c.playedAt.Load())) < 400*time.Millisecond
		for _, f := range frames {
			if clean != nil {
				clean.frame(f)
			}
			filter.process(f, echo)
			c.queueFrame(f)
		}
		c.mu.Lock()
		c.micHeard, c.micVia, c.micLevel = heard, via, filter.meter()
		c.mu.Unlock()
	}
}

// queueFrame hands one frame to the connection. When the connection is
// behind, the oldest waiting frame goes: in a live call an old packet costs
// more than a lost one.
func (c *chatVoiceCall) queueFrame(frame []byte) {
	select {
	case c.send <- frame:
		return
	default:
	}
	select {
	case <-c.send:
	default:
	}
	select {
	case c.send <- frame:
	default:
	}
}

// chatVoiceSpeakerDev is the call's speaker virtual output while its playback
// is open, 0 when not. musicgame.go reads it at a game launch so a connected
// call keeps playing through the shared ALSA mix under the game.
var chatVoiceSpeakerDev atomic.Uint32

// chatVoiceSpeakerDevice is that output, 0 when no call plays to the speaker.
func chatVoiceSpeakerDevice() sdl.AudioDeviceID {
	return sdl.AudioDeviceID(chatVoiceSpeakerDev.Load())
}

// chatVoiceMicGain is the gain the last call's microphone settled on
// (float64 bits), where the next call starts.
var chatVoiceMicGain atomic.Uint64

const (
	// The automatic gain aims speech at chatVoiceMicTarget RMS (−20 dBFS),
	// between chatVoiceMicMinGain and chatVoiceMicMaxGain (−6…+20 dB).
	// A handheld's built-in microphone is quiet, so the top of the range is
	// high; the limiter and the cleaner keep that from clipping or roaring.
	chatVoiceMicTarget  = 0.10
	chatVoiceMicMinGain = 0.5
	chatVoiceMicMaxGain = 10.0
)

// chatVoiceMicFilter evens out the microphone before the voice gate and the
// codec. A DC blocker takes out a codec's offset and the rumble below about
// 40 Hz. An automatic gain brings a handheld's quiet little microphone (or a
// headset's hot one) to a steady speech level: it learns only from frames
// loud enough to be speech, falls fast and rises slowly, so pauses never
// pump the background up, and it holds still while others' voices play (the
// microphone hears them from the speaker). A limiter keeps the loudest
// syllables from clipping, for that frame only. Pump goroutine only.
type chatVoiceMicFilter struct {
	x1, y1  float64 // DC blocker state
	gain    float64 // where the gain is heading (0: not started)
	applied float64 // the gain at the end of the last frame, limiter included
	speech  float64 // recent speech level (RMS 0..1) before the gain
	floor   float64 // background level before the gain
	level   float64 // recent loudness after the gain, for the meter
}

// process filters one frame of 16-bit little-endian mono in place. echo:
// others' voices are playing.
func (f *chatVoiceMicFilter) process(frame []byte, echo bool) {
	var x [chatVoiceFrameBytes / 2]float64
	n := min(len(frame)/2, len(x))
	if n == 0 {
		return
	}
	if f.gain <= 0 {
		f.gain = 1
	}
	if f.applied <= 0 {
		f.applied = f.gain
	}
	sum, peak := 0.0, 0.0
	for i := 0; i < n; i++ {
		in := float64(int16(binary.LittleEndian.Uint16(frame[i*2:]))) / 32768
		y := in - f.x1 + 0.985*f.y1
		f.x1, f.y1 = in, y
		x[i] = y
		sum += y * y
		peak = math.Max(peak, math.Abs(y))
	}
	rms := math.Sqrt(sum / float64(n))
	if f.floor == 0 || rms < f.floor {
		f.floor = math.Max(rms, 1e-5)
	} else {
		f.floor += (rms - f.floor) * 0.002
	}
	if !echo && rms > math.Max(f.floor*3, 0.0015) {
		if f.speech == 0 {
			f.speech = rms
		} else {
			f.speech += (rms - f.speech) * 0.08
		}
		want := math.Min(math.Max(chatVoiceMicTarget/f.speech, chatVoiceMicMinGain), chatVoiceMicMaxGain)
		if want < f.gain {
			f.gain += (want - f.gain) * 0.3
		} else {
			f.gain += (want - f.gain) * 0.03
		}
	}
	to := f.gain
	if peak*to > 0.95 {
		to = 0.95 / peak
	}
	from := f.applied
	if to < from {
		from = to // down at once: gliding down could clip the frame's start
	}
	for i := 0; i < n; i++ {
		g := from + (to-from)*float64(i+1)/float64(n)
		s := math.Max(-1, math.Min(x[i]*g, 32767.0/32768))
		binary.LittleEndian.PutUint16(frame[i*2:], uint16(int16(s*32768)))
	}
	f.applied = to
	f.level = math.Max(rms*to, f.level*0.8)
}

// meter is the recent loudness after the gain (RMS 0..1), what the Voice
// page's meter shows (vmDrawMeter).
func (f *chatVoiceMicFilter) meter() float64 { return f.level }

func (c *chatVoiceCall) run(name string) {
	backoff := time.Second
	for c.ctx.Err() == nil {
		connectedAt := time.Now()
		err := c.connect(name)
		if c.ctx.Err() != nil {
			return
		}
		if time.Since(connectedAt) >= 10*time.Second {
			backoff = time.Second
		}
		c.mu.Lock()
		c.connected = false
		c.people = nil
		c.ownSlot = 0
		c.status = "Reconnecting…"
		var closeErr *websocket.CloseError
		if errors.As(err, &closeErr) && closeErr.Code == websocket.ClosePolicyViolation {
			c.status = "Channel full or relay unavailable — retrying"
		}
		var said chatVoiceErr
		stopped := false
		if errors.As(err, &said) {
			c.status, stopped = said.msg, said.stop
		}
		c.ended = stopped
		c.mu.Unlock()
		if err != nil {
			logWarn("chat", "voice channel disconnected: %v", err)
		}
		if stopped {
			// The server refuses; retrying cannot help. Cancelling closes the
			// speaker too; the call stays listed until Leave or Try again.
			c.cancel()
			return
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 8*time.Second {
			backoff *= 2
		}
	}
}

func (c *chatVoiceCall) connect(name string) error {
	if server, room, ok := chatVoiceMumbleInvite(c.invite); ok {
		return c.connectMumble(server, room, name)
	}
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(c.ctx, c.invite, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	closeOnCancel := make(chan struct{})
	go func() {
		select {
		case <-c.ctx.Done():
			conn.Close()
		case <-closeOnCancel:
		}
	}()
	defer close(closeOnCancel)
	if err := conn.WriteJSON(map[string]string{"type": "hello", "name": name}); err != nil {
		return err
	}
	chatVoiceDiscardSend(c.send)
	conn.SetReadLimit(4096)
	_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(45 * time.Second)) })
	writerDone := make(chan struct{})
	stopWriter := make(chan struct{})
	go func() {
		defer close(writerDone)
		ping := time.NewTicker(20 * time.Second)
		defer ping.Stop()
		for {
			select {
			case frame := <-c.send:
				// Sent the moment the pump hands it over.
				_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if conn.WriteMessage(websocket.BinaryMessage, frame) != nil {
					conn.Close()
					return
				}
			case <-ping.C:
				if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
					conn.Close()
					return
				}
			case <-stopWriter:
				return
			}
		}
	}()
	var readErr error
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			readErr = err
			break
		}
		switch kind {
		case websocket.TextMessage:
			c.readStatus(data)
		case websocket.BinaryMessage:
			if len(data) != chatVoiceFrameBytes+1 || data[0] == 0 || data[0] > chatVoiceMaxMembers {
				continue
			}
			packet := chatVoicePacket{slot: data[0], pcm: append([]byte(nil), data[1:]...)}
			select {
			case c.receive <- packet:
			default:
			}
		}
	}
	close(stopWriter)
	conn.Close()
	<-writerDone
	return readErr
}

func (c *chatVoiceCall) readStatus(data []byte) {
	var msg struct {
		Type   string            `json:"type"`
		Slot   uint8             `json:"slot"`
		People []chatVoicePerson `json:"people"`
	}
	if json.Unmarshal(data, &msg) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch msg.Type {
	case "welcome":
		c.ownSlot = msg.Slot
		c.markConnectedLocked()
	case "presence":
		c.people = append([]chatVoicePerson(nil), msg.People...)
	}
}

func (c *chatVoiceCall) playback() {
	want := sdl.AudioSpec{Freq: micRate, Format: sdl.AUDIO_S16SYS, Channels: 1, Samples: chatVoiceOutSamples}
	var got sdl.AudioSpec
	device, err := outOpen(&want, &got, 0)
	if err != nil || device == 0 {
		c.mu.Lock()
		c.speakerError = true
		c.status = "Listening unavailable — speaker could not open"
		c.mu.Unlock()
		return
	}
	defer outClose(device)
	chatVoiceSpeakerDev.Store(uint32(device))
	defer chatVoiceSpeakerDev.Store(0)
	outPause(device, false)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	var mixer chatVoiceMixer
	for {
		select {
		case <-c.ctx.Done():
			return
		case pkt := <-c.receive:
			mixer.add(pkt)
			continue
		case <-tick.C:
		}
		// The device sets the pace: a frame is mixed whenever its queue runs
		// below the lead, so playback follows the sound card's clock, not
		// this goroutine's timer, and never builds a backlog of its own.
		// Each frame also goes on the echo timeline, where the device will
		// play it: behind what was queued already.
		for {
			queued := outQueued(device)
			if queued >= chatVoiceOutLead {
				break
			}
			mixed := mixer.frame()
			if mixed == nil || outQueue(device, mixed) != nil {
				break
			}
			now := time.Now()
			c.playedAt.Store(now.UnixNano())
			c.echo.played(mixed, now, int(queued))
		}
	}
}

// chatVoiceSlot is one speaker's jitter buffer (playback goroutine only).
type chatVoiceSlot struct {
	q       [][]byte
	playing bool
	ended   bool // the newest frame ended the sender's talk spurt
	target  int  // frames held in reserve while a spurt plays
	low     int  // fewest frames left after playing one, since the last check
	played  int  // frames played since the last check
	calm    int  // checks in a row that never ran dry
}

// chatVoiceMixer is every speaker's jitter buffer.
type chatVoiceMixer struct {
	slots [chatVoiceMaxMembers + 1]chatVoiceSlot
}

// add queues one speaker's frame. A packet without sound only marks the end
// of the speaker's talk spurt.
func (mx *chatVoiceMixer) add(p chatVoicePacket) {
	if p.slot == 0 || int(p.slot) > chatVoiceMaxMembers {
		return
	}
	s := &mx.slots[p.slot]
	if len(p.pcm) != chatVoiceFrameBytes {
		s.ended = s.ended || p.end
		return
	}
	if s.target == 0 {
		s.target = chatVoiceJitterStart
	}
	s.q = append(s.q, p.pcm)
	s.ended = p.end
	if over := len(s.q) - chatVoiceQueueMax; over > 0 {
		s.q = append(s.q[:0], s.q[over:]...)
	}
}

// frame mixes the next 20 ms — one frame from each speaker who is playing,
// summed with saturation — or returns nil when nobody is.
func (mx *chatVoiceMixer) frame() []byte {
	// A spurt that starts while nobody plays fills the device's lead first,
	// so it waits for that much more before its own reserve counts.
	lead := chatVoiceOutLead / chatVoiceFrameBytes
	for i := 1; i <= chatVoiceMaxMembers; i++ {
		if mx.slots[i].playing {
			lead = 0
			break
		}
	}
	var sum [chatVoiceFrameBytes / 2]int32
	active := false
	for i := 1; i <= chatVoiceMaxMembers; i++ {
		pcm := mx.slots[i].next(lead)
		if pcm == nil {
			continue
		}
		active = true
		for j := range sum {
			sum[j] += int32(int16(binary.LittleEndian.Uint16(pcm[j*2:])))
		}
	}
	if !active {
		return nil
	}
	out := make([]byte, chatVoiceFrameBytes)
	for j, v := range sum {
		binary.LittleEndian.PutUint16(out[j*2:], uint16(int16(min(max(v, -32768), 32767))))
	}
	return out
}

// next plays the speaker's next frame, or returns nil while the speaker is
// not playing. lead is how many frames more a spurt needs to start (frame).
func (s *chatVoiceSlot) next(lead int) []byte {
	if !s.playing {
		// A spurt starts once its reserve is there, or at once when the
		// sender already ended it (a short word).
		if len(s.q) == 0 || (len(s.q) < s.target+lead && !s.ended) {
			return nil
		}
		s.playing, s.low, s.played = true, len(s.q), 0
	}
	if len(s.q) == 0 {
		s.playing = false
		if !s.ended {
			// Ran dry mid-sentence: this network is jumpier than the reserve.
			s.target = min(s.target+1, chatVoiceJitterMax)
			s.calm = 0
		}
		return nil
	}
	pcm := s.q[0]
	s.q[0] = nil
	s.q = s.q[1:]
	s.low = min(s.low, len(s.q))
	s.played++
	if s.played < chatVoiceTrimEvery {
		return pcm
	}
	// Frames that stayed queued past the reserve for a whole second were
	// never needed against jitter: a backlog that a stalled connection
	// delivered at once. They go, so the delay does not stay with the call.
	if extra := s.low - s.target; extra >= 2 {
		s.q = append(s.q[:0], s.q[extra:]...)
	}
	s.calm++
	if s.calm >= 10 && s.target > chatVoiceJitterStart {
		// Ten calm seconds: one frame less in reserve from the next spurt on.
		s.target--
		s.calm = 0
	}
	s.low, s.played = len(s.q), 0
	return pcm
}

func chatVoiceInviteLabel(names []string) string {
	if len(names) == 0 {
		return "Voice Channel is open"
	}
	return fmt.Sprintf("Voice Channel for %s", strings.Join(names, ", "))
}
