package main

// chatvoice_clean.go — what a call's microphone sends is the voice: not the
// speaker, not the fan, not a feedback howl.
//
// With two people's microphones on, each handheld's microphone heard its own
// speaker, so the other person's voice went back to them, their microphone
// heard it in turn, and the sound went round and round. The automatic gain
// made it worse (it lifts a quiet handheld microphone by up to
// chatVoiceMicMaxGain, the speaker's sound with it) and the voice gate let it
// through.
//
// chatVoiceCleaner takes each microphone frame of a call through, in order:
//
//   - a voice band filter, 100 Hz to 7 kHz (fourth-order high-pass,
//     second-order low-pass): rumble, hum and handling noise below, the hiss
//     and aliasing a cheap converter leaves near the top above;
//   - echo suppression keyed on what this device's speaker played. The
//     playback goroutine puts every frame it queues on a timeline in samples
//     where the device will play it (chatVoiceEchoRef), the pump puts the
//     microphone's samples on the same timeline as they arrive, and the
//     cleaner finds how far behind the speaker the microphone hears it
//     (0–470 ms, by the coherence of the two at 48 delays), learns for every
//     frequency how loud the speaker comes back, and takes that out, four
//     times over.
//     While the delay is unknown it takes out whatever the speaker could have
//     put in anywhere in that range, and a hop that the echo alone could
//     explain is turned down 20 dB more. With headphones nothing comes back:
//     the cleaner learns that within a few seconds of the other side talking,
//     and both directions stay open;
//   - noise suppression: a background followed slowly (fans, a room's hum)
//     is taken down by up to 14 dB, decision-directed so it does not warble;
//   - feedback tones: a pure tone standing 15 dB over its neighbours for a
//     quarter of a second is a howl going round, not a voice; it is notched
//     out for three seconds.
//
// It works in 10 ms hops (a 20 ms sqrt-Hann window, a 512-point FFT) and adds
// one hop, 10 ms, to the delay. The pump goroutine owns the cleaner; only the
// echo reference is shared, under its own lock. JUKAHUB_VOICE_CLEAN=0 turns
// the cleaning off, to compare.

import (
	"encoding/binary"
	"math"
	"slices"
	"sync"
	"time"
)

const (
	cleanHop  = 160 // 10 ms at micRate
	cleanWin  = 2 * cleanHop
	cleanFFT  = 512
	cleanBins = cleanFFT/2 + 1
	// cleanLags is how many 10 ms delays the echo is looked for at.
	cleanLags = 48
	// The delay is found from the coherence at cleanCoh bins: every second
	// bin from cleanCohLo (250 Hz) up.
	cleanCoh   = 64
	cleanCohLo = 8
	// cleanRing is how much of the speaker's timeline is kept (samples, a
	// power of two): two seconds.
	cleanRing = 1 << 15
	// A frame queued within cleanSnap samples of where the last one ended
	// follows straight on: the device plays a talk spurt without gaps.
	cleanSnap = 480
)

// The cleaner's tuning, from a model of it run against synthetic calls (two
// voices, a handheld speaker's distortion and echo, a room, timing jitter).
const (
	// cleanBeta is how many times the expected echo is taken out.
	cleanBeta = 4.0
	// cleanTail is how much of the last hop's echo is still expected (power):
	// a room rings on after the voice stops.
	cleanTail = 0.5
	// cleanRefActive is the speaker level (RMS) that counts as playing.
	cleanRefActive = 0.002
	// Coherence: smoothing per hop; what locks on a delay (for cleanLockHops
	// hops in a row), what keeps it, how many hops without it lose it, and
	// what makes a hop the echo's alone.
	cleanCohLam   = 0.9
	cleanLockCoh  = 0.25
	cleanKeepCoh  = 0.12
	cleanLockHops = 10
	cleanLostHops = 300
	cleanDomCoh   = 0.45
	// How loud the speaker comes back (power ratio per bin, learned in logs):
	// it starts at cleanH0 (loud, so nothing slips through while it learns);
	// hops that are the echo's alone move it up fast and down slowly (a high
	// percentile, since too little taken out is the worse mistake); other
	// hops only lower it; before a delay is known it settles low, but never
	// at the very lowest.
	cleanH0           = 4.0
	cleanHUp          = 0.15
	cleanHDown        = 0.03
	cleanHFall        = 0.02
	cleanHFallUnknown = 0.01
	cleanHRiseUnknown = 0.002
	cleanHMin         = 1e-4
	cleanHMax         = 300.0
	// cleanLearnShare: a bin learns only while it holds this share of the
	// speaker's power (none of it, nothing to learn from).
	cleanLearnShare = 1e-4
	// Noise: the gain's floor (-14 dB) and the decision-directed smoothing.
	cleanNoiseFloor = 0.2
	cleanDD         = 0.98
	// Feedback tones: a bin cleanHowlRatio times louder than its neighbours'
	// mean (3 to 8 bins away) and over cleanHowlPower, for cleanHowlHops hops
	// in a row, is notched (it and two bins either side, by cleanHowlGain)
	// for cleanHowlHold hops. Looked for from 500 Hz to 6.25 kHz.
	cleanHowlRatio = 30.0
	cleanHowlPower = 1e-3
	cleanHowlHops  = 25
	cleanHowlHold  = 300
	cleanHowlGain  = 0.05
	cleanHowlLo    = 16
	cleanHowlHi    = 200
	// Residual echo: a hop whose output is under cleanNLPRatio times the
	// echo it may still hold is turned down by cleanNLPGain.
	cleanNLPRatio = 2.0
	cleanNLPGain  = 0.1
)

// ── The speaker's timeline ───────────────────────────────────────────────

// chatVoiceEchoRef is what a call's speaker played, on a timeline in samples
// since the call began (micRate): the playback goroutine writes each frame
// where the device will play it, the pump reads the stretch a microphone hop
// covers. Where nothing played it reads silence.
type chatVoiceEchoRef struct {
	epoch time.Time
	mu    sync.Mutex
	ring  [cleanRing]float32
	end   int64 // just past the newest sample written
	has   bool
}

func newChatVoiceEchoRef() *chatVoiceEchoRef { return &chatVoiceEchoRef{epoch: time.Now()} }

// at is t on the timeline (the monotonic clock: a handheld setting its clock
// mid-call moves nothing).
func (r *chatVoiceEchoRef) at(t time.Time) int64 {
	return int64(float64(t.Sub(r.epoch)) * micRate / float64(time.Second))
}

// played puts a frame of 16-bit mono PCM on the timeline, queued on the
// speaker at now behind queued bytes. A frame that starts within cleanSnap of
// where the last one ended follows on from it.
func (r *chatVoiceEchoRef) played(pcm []byte, now time.Time, queued int) {
	n := len(pcm) / 2
	if r == nil || n == 0 {
		return
	}
	p := r.at(now) + int64(queued/2)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.has && p-r.end <= cleanSnap && r.end-p <= cleanSnap {
		p = r.end
	}
	if !r.has || p > r.end {
		// Silence since the last frame (at most the whole ring).
		from := r.end
		if !r.has || p-from > cleanRing {
			from = p - cleanRing
		}
		for q := from; q < p; q++ {
			r.ring[q&(cleanRing-1)] = 0
		}
	}
	for i := 0; i < n; i++ {
		r.ring[(p+int64(i))&(cleanRing-1)] = float32(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32768
	}
	r.end, r.has = p+int64(n), true
}

// window fills dst with the timeline's [end-len(dst), end).
func (r *chatVoiceEchoRef) window(dst []float64, end int64) {
	start := end - int64(len(dst))
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range dst {
		q := start + int64(i)
		if !r.has || q >= r.end || q < r.end-cleanRing {
			dst[i] = 0
			continue
		}
		dst[i] = float64(r.ring[q&(cleanRing-1)])
	}
}

// ── Filters ──────────────────────────────────────────────────────────────

// chatVoiceBiquad is one second-order section (RBJ's cookbook, transposed
// direct form II).
type chatVoiceBiquad struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func chatVoiceBiquadRBJ(highPass bool, f0, q float64) chatVoiceBiquad {
	w := 2 * math.Pi * f0 / micRate
	cw, sw := math.Cos(w), math.Sin(w)
	alpha := sw / (2 * q)
	b0, b1 := (1-cw)/2, 1-cw
	if highPass {
		b0, b1 = (1+cw)/2, -1-cw
	}
	a0 := 1 + alpha
	return chatVoiceBiquad{b0: b0 / a0, b1: b1 / a0, b2: b0 / a0, a1: -2 * cw / a0, a2: (1 - alpha) / a0}
}

func (b *chatVoiceBiquad) run(x float64) float64 {
	y := b.b0*x + b.z1
	b.z1 = b.b1*x - b.a1*y + b.z2
	b.z2 = b.b2*x - b.a2*y
	return y
}

// chatVoiceBand is the voice band: a fourth-order Butterworth high-pass at
// 100 Hz (two sections) and a second-order low-pass at 7 kHz.
func chatVoiceBand() [3]chatVoiceBiquad {
	return [3]chatVoiceBiquad{
		chatVoiceBiquadRBJ(true, 100, 0.5412),
		chatVoiceBiquadRBJ(true, 100, 1.3066),
		chatVoiceBiquadRBJ(false, 7000, 0.7071),
	}
}

// chatVoiceFFT is a radix-2 FFT of cleanFFT points.
type chatVoiceFFT struct {
	cos, sin [cleanFFT / 2]float64
	rev      [cleanFFT]int
}

func newChatVoiceFFT() *chatVoiceFFT {
	f := &chatVoiceFFT{}
	const bits = 9
	for i := 0; i < cleanFFT; i++ {
		r := 0
		for b := 0; b < bits; b++ {
			if i&(1<<b) != 0 {
				r |= 1 << (bits - 1 - b)
			}
		}
		f.rev[i] = r
	}
	for i := 0; i < cleanFFT/2; i++ {
		a := -2 * math.Pi * float64(i) / cleanFFT
		f.cos[i], f.sin[i] = math.Cos(a), math.Sin(a)
	}
	return f
}

// transform runs the FFT on re, im in place; inverse runs it the other way,
// unscaled.
func (f *chatVoiceFFT) transform(re, im *[cleanFFT]float64, inverse bool) {
	const n = cleanFFT
	for i := 0; i < n; i++ {
		if j := f.rev[i]; j > i {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		step := n / size
		for start := 0; start < n; start += size {
			for k := 0; k < half; k++ {
				wr, wi := f.cos[k*step], f.sin[k*step]
				if inverse {
					wi = -wi
				}
				a, b := start+k, start+k+half
				tr := re[b]*wr - im[b]*wi
				ti := re[b]*wi + im[b]*wr
				re[b], im[b] = re[a]-tr, im[a]-ti
				re[a] += tr
				im[a] += ti
			}
		}
	}
}

// ── The cleaner ──────────────────────────────────────────────────────────

// chatVoiceCleaner is one call's microphone cleaning (see the file comment).
// Pump goroutine only.
type chatVoiceCleaner struct {
	ref  *chatVoiceEchoRef
	fft  *chatVoiceFFT
	band [3]chatVoiceBiquad
	win  [cleanWin]float64

	in     [cleanWin]float64 // the last window of voice-band samples
	acc    [cleanWin]float64 // the output being overlap-added
	out    [cleanHop]float64
	refWin [cleanWin]float64
	re, im [cleanFFT]float64
	xr, xi [cleanBins]float64 // this hop's microphone spectrum
	pm     [cleanBins]float64 // and its power
	rs     [cleanBins]float64 // the speaker's power the microphone may hear now
	pe     [cleanBins]float64 // the echo power expected now
	pePrev [cleanBins]float64
	g, gs  [cleanBins]float64

	// By hop, in a ring of cleanLags (slot = hop % cleanLags): the speaker's
	// power, whether it played, and at the coherence bins its spectrum and
	// smoothed power.
	prHist       [cleanLags][cleanBins]float64
	ract         [cleanLags]bool
	rcRe, rcIm   [cleanLags][cleanCoh]float64
	ryyHist      [cleanLags][cleanCoh]float64
	ryy, sxx     [cleanCoh]float64
	sxyRe, sxyIm [cleanLags][cleanCoh]float64
	coh, sorted  [cleanLags]float64

	hops     int64
	refSeen  int64 // the last hop the speaker played
	micFloor float64

	// The echo's delay in hops, once found.
	locked    bool
	delay     int
	candidate int
	lockRun   int
	switchRun int
	lost      int
	foundAt   int64

	// logH is how loud the speaker comes back in each bin (log power ratio).
	logH [cleanBins]float64

	noise, smooth  [cleanBins]float64
	noiseSet       bool
	gnPrev, pmPrev [cleanBins]float64

	howlRun [cleanBins]int16
	notch   [cleanBins]int16
	howls   int
	nlp     float64

	// The microphone on the timeline: samples arrived and cleaned since it
	// opened, and where its sample 0 lies.
	arrivedN, doneN int64
	offset          float64
	offsetSet       bool
}

func newChatVoiceCleaner(ref *chatVoiceEchoRef) *chatVoiceCleaner {
	if ref == nil {
		ref = newChatVoiceEchoRef() // nothing played: no echo to take out
	}
	cl := &chatVoiceCleaner{ref: ref, fft: newChatVoiceFFT(), band: chatVoiceBand(), nlp: 1, refSeen: -1 << 40}
	for i := range cl.win {
		cl.win[i] = math.Sqrt(0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/cleanWin))
	}
	for k := range cl.logH {
		cl.logH[k] = math.Log(cleanH0)
		cl.gnPrev[k] = 1
	}
	return cl
}

// arrived notes n samples the microphone gave at now: they end on the
// timeline at about now (the microphone's own delay is part of what the echo
// search finds). The estimate follows the clock slowly, and jumps after a
// gap.
func (cl *chatVoiceCleaner) arrived(n int, now time.Time) {
	if n <= 0 {
		return
	}
	cl.arrivedN += int64(n)
	est := float64(cl.ref.at(now)) - float64(cl.arrivedN)
	if !cl.offsetSet || math.Abs(est-cl.offset) > 0.1*micRate {
		cl.offset, cl.offsetSet = est, true
		return
	}
	cl.offset += (est - cl.offset) * 0.01
}

// restart is a newly opened microphone: its samples count from zero again,
// and what is left of the old one's sound goes.
func (cl *chatVoiceCleaner) restart() {
	cl.arrivedN, cl.doneN, cl.offsetSet = 0, 0, false
	cl.in = [cleanWin]float64{}
	cl.acc = [cleanWin]float64{}
	cl.band = chatVoiceBand()
}

// frame cleans 16-bit little-endian mono in place, whole hops of it (the
// pump's frames are two). What comes out is one hop behind what went in.
func (cl *chatVoiceCleaner) frame(pcm []byte) {
	n := len(pcm) / 2
	for h := 0; h+cleanHop <= n; h += cleanHop {
		var x [cleanHop]float64
		for i := range x {
			v := float64(int16(binary.LittleEndian.Uint16(pcm[(h+i)*2:]))) / 32768
			for b := range cl.band {
				v = cl.band[b].run(v)
			}
			x[i] = v
		}
		cl.doneN += cleanHop
		out := cl.hop(&x, cl.doneN+int64(math.Round(cl.offset)))
		for i, v := range out {
			s := math.Max(-1, math.Min(v, 32767.0/32768))
			binary.LittleEndian.PutUint16(pcm[(h+i)*2:], uint16(int16(s*32768)))
		}
	}
}

// hop cleans one hop, x, whose last sample lies at end on the timeline, and
// returns the hop before it, cleaned.
func (cl *chatVoiceCleaner) hop(x *[cleanHop]float64, end int64) *[cleanHop]float64 {
	copy(cl.in[:], cl.in[cleanHop:])
	copy(cl.in[cleanHop:], x[:])
	cl.ref.window(cl.refWin[:], end)

	// One FFT for both: the microphone as the real part, the speaker as the
	// imaginary part, taken apart again by symmetry.
	micSum, refSum := 0.0, 0.0
	for i := 0; i < cleanFFT; i++ {
		cl.re[i], cl.im[i] = 0, 0
		if i < cleanWin {
			cl.re[i] = cl.in[i] * cl.win[i]
			cl.im[i] = cl.refWin[i] * cl.win[i]
			micSum += cl.in[i] * cl.in[i]
			refSum += cl.refWin[i] * cl.refWin[i]
		}
	}
	cl.fft.transform(&cl.re, &cl.im, false)
	slot := int(cl.hops % cleanLags)
	for k := 0; k < cleanBins; k++ {
		nk := (cleanFFT - k) % cleanFFT
		zr, zi, nr, ni := cl.re[k], cl.im[k], cl.re[nk], cl.im[nk]
		cl.xr[k], cl.xi[k] = (zr+nr)/2, (zi-ni)/2
		rr, ri := (zi+ni)/2, (nr-zr)/2
		cl.pm[k] = cl.xr[k]*cl.xr[k] + cl.xi[k]*cl.xi[k]
		cl.prHist[slot][k] = rr*rr + ri*ri
		if j := k - cleanCohLo; j >= 0 && j%2 == 0 && j/2 < cleanCoh {
			cl.rcRe[slot][j/2], cl.rcIm[slot][j/2] = rr, ri
		}
	}
	ract := math.Sqrt(refSum/cleanWin) > cleanRefActive
	cl.ract[slot] = ract
	if ract {
		cl.refSeen = cl.hops
	}
	micRMS := math.Sqrt(micSum / cleanWin)
	if cl.micFloor == 0 || micRMS < cl.micFloor {
		cl.micFloor = math.Max(micRMS, 1e-6)
	} else {
		cl.micFloor += (micRMS - cl.micFloor) * 0.002
	}
	micActive := micRMS > math.Max(2*cl.micFloor, 1e-4)

	valid := cleanLags
	if cl.hops+1 < cleanLags {
		valid = int(cl.hops + 1)
	}
	cl.findDelay(slot, valid, ract, micActive)
	act := cl.expectEcho(slot, valid)
	if act {
		cl.learn(slot, micActive)
	}
	cl.gains()
	cl.howl()

	cl.gs[0], cl.gs[cleanBins-1] = cl.g[0], cl.g[cleanBins-1]
	for k := 1; k < cleanBins-1; k++ {
		cl.gs[k] = 0.25*cl.g[k-1] + 0.5*cl.g[k] + 0.25*cl.g[k+1]
	}
	// What the echo alone could explain is turned down as a whole (a
	// speakerphone's "non-linear processor"): at once, and back up over a few
	// hops.
	target := 1.0
	if act {
		outP, resP := 0.0, 0.0
		for k := 0; k < cleanBins; k++ {
			g2 := cl.gs[k] * cl.gs[k]
			outP += g2 * cl.pm[k]
			resP += g2 * cleanBeta * cl.pe[k]
		}
		if outP < cleanNLPRatio*resP {
			target = cleanNLPGain
		}
	}
	if target < cl.nlp {
		cl.nlp = target
	} else {
		cl.nlp += (target - cl.nlp) * 0.5
	}

	// Back to sound. The spectrum is a real signal's: the upper half mirrors
	// the lower.
	for k := 0; k < cleanBins; k++ {
		g := cl.gs[k] * cl.nlp
		cl.re[k], cl.im[k] = cl.xr[k]*g, cl.xi[k]*g
	}
	for k := 1; k < cleanFFT/2; k++ {
		cl.re[cleanFFT-k], cl.im[cleanFFT-k] = cl.re[k], -cl.im[k]
	}
	cl.fft.transform(&cl.re, &cl.im, true)
	for i := 0; i < cleanWin; i++ {
		cl.acc[i] += cl.re[i] / cleanFFT * cl.win[i]
	}
	copy(cl.out[:], cl.acc[:cleanHop])
	copy(cl.acc[:], cl.acc[cleanHop:])
	for i := cleanHop; i < cleanWin; i++ {
		cl.acc[i] = 0
	}
	cl.hops++
	return &cl.out
}

// findDelay follows the coherence between the microphone and the speaker at
// every delay and locks on the one where the microphone clearly hears the
// speaker: it must stand out (three times the median) for cleanLockHops hops
// in a row. A locked delay moves only to one clearly better for as long, and
// is let go after cleanLostHops hops of both sounding without it.
func (cl *chatVoiceCleaner) findDelay(slot, valid int, ract, micActive bool) {
	const lam = cleanCohLam
	for c := 0; c < cleanCoh; c++ {
		k := cleanCohLo + 2*c
		rp := cl.rcRe[slot][c]*cl.rcRe[slot][c] + cl.rcIm[slot][c]*cl.rcIm[slot][c]
		cl.ryy[c] = lam*cl.ryy[c] + (1-lam)*rp
		cl.sxx[c] = lam*cl.sxx[c] + (1-lam)*cl.pm[k]
		cl.ryyHist[slot][c] = cl.ryy[c]
	}
	for d := 0; d < valid; d++ {
		j := (slot - d + cleanLags) % cleanLags
		sum := 0.0
		for c := 0; c < cleanCoh; c++ {
			k := cleanCohLo + 2*c
			// The microphone times the speaker's conjugate.
			cr := cl.xr[k]*cl.rcRe[j][c] + cl.xi[k]*cl.rcIm[j][c]
			ci := cl.xi[k]*cl.rcRe[j][c] - cl.xr[k]*cl.rcIm[j][c]
			cl.sxyRe[d][c] = lam*cl.sxyRe[d][c] + (1-lam)*cr
			cl.sxyIm[d][c] = lam*cl.sxyIm[d][c] + (1-lam)*ci
			num := cl.sxyRe[d][c]*cl.sxyRe[d][c] + cl.sxyIm[d][c]*cl.sxyIm[d][c]
			sum += num / (cl.sxx[c]*cl.ryyHist[j][c] + 1e-20)
		}
		cl.coh[d] = sum / cleanCoh
	}
	best := 0
	for d := 1; d < valid; d++ {
		if cl.coh[d] > cl.coh[best] {
			best = d
		}
	}
	s := cl.sorted[:valid]
	copy(s, cl.coh[:valid])
	slices.Sort(s)
	med := s[valid/2]
	if valid%2 == 0 {
		med = (s[valid/2-1] + s[valid/2]) / 2
	}
	recent := cl.hops-cl.refSeen < cleanLags
	cand := recent && micActive && cl.coh[best] >= cleanLockCoh && cl.coh[best] >= 3*med
	if !cl.locked {
		if !cand || (cl.lockRun > 0 && best != cl.candidate) {
			cl.lockRun = 0
			return
		}
		cl.lockRun++
		cl.candidate = best
		if cl.lockRun >= cleanLockHops {
			cl.locked, cl.delay, cl.lost = true, best, 0
			if cl.foundAt == 0 {
				cl.foundAt = cl.hops
				logInfo("chat", "voice: the microphone hears the speaker %d ms later; that echo is taken out", best*10)
			}
		}
		return
	}
	if cand && best != cl.delay && cl.coh[best] > cl.coh[cl.delay]+0.1 {
		cl.switchRun++
		if cl.switchRun >= cleanLockHops {
			cl.delay, cl.switchRun = best, 0
		}
	} else {
		cl.switchRun = 0
	}
	if !ract || !micActive {
		return
	}
	if cl.coh[cl.delay] >= cleanKeepCoh {
		cl.lost = 0
		return
	}
	cl.lost++
	if cl.lost >= cleanLostHops {
		cl.locked, cl.lockRun = false, 0
	}
}

// expectEcho fills rs with the speaker's power the microphone may be hearing
// now (at the delay, a hop either side; anywhere in the range while it is
// unknown) and pe with the echo that makes, and reports whether the speaker
// played then at all.
func (cl *chatVoiceCleaner) expectEcho(slot, valid int) bool {
	lo, hi := 0, valid-1
	if cl.locked {
		lo, hi = max(cl.delay-1, 0), min(cl.delay+1, valid-1)
	}
	act := false
	for k := range cl.rs {
		cl.rs[k] = 0
	}
	for d := lo; d <= hi; d++ {
		j := (slot - d + cleanLags) % cleanLags
		act = act || cl.ract[j]
		for k := 0; k < cleanBins; k++ {
			cl.rs[k] = math.Max(cl.rs[k], cl.prHist[j][k])
		}
	}
	for k := 0; k < cleanBins; k++ {
		cl.pe[k] = math.Max(math.Exp(cl.logH[k])*cl.rs[k], cl.pePrev[k]*cleanTail)
		cl.pePrev[k] = cl.pe[k]
	}
	return act
}

// learn moves logH towards how loud the speaker comes back in this hop
// (sums over three bins), while the speaker plays.
func (cl *chatVoiceCleaner) learn(slot int, micActive bool) {
	tot := 0.0
	for k := 0; k < cleanBins; k++ {
		tot += cl.rs[k]
	}
	dom := false
	if cl.locked {
		j := (slot - cl.delay + cleanLags) % cleanLags
		dom = micActive && cl.ract[j] && cl.coh[cl.delay] >= cleanDomCoh
	}
	lo, hi := math.Log(cleanHMin), math.Log(cleanHMax)
	for k := 0; k < cleanBins; k++ {
		r3, m3 := cl.rs[k], cl.pm[k]
		if k > 0 && k < cleanBins-1 {
			r3 = cl.rs[k-1] + cl.rs[k] + cl.rs[k+1]
			m3 = cl.pm[k-1] + cl.pm[k] + cl.pm[k+1]
		}
		if r3 <= tot*cleanLearnShare {
			continue
		}
		lr := math.Log(m3/math.Max(r3, 1e-20) + 1e-12)
		h := cl.logH[k]
		rate := 0.0
		switch {
		case dom && lr > h:
			rate = cleanHUp
		case dom:
			rate = cleanHDown
		case cl.locked && lr < h:
			rate = cleanHFall
		case cl.locked:
		case lr < h:
			rate = cleanHFallUnknown
		case lr > h:
			rate = cleanHRiseUnknown
		}
		cl.logH[k] = min(max(h+(lr-h)*rate, lo), hi)
	}
}

// gains sets g: the echo taken out, then the background.
func (cl *chatVoiceCleaner) gains() {
	if !cl.noiseSet {
		for k := 0; k < cleanBins; k++ {
			cl.noise[k] = cl.pm[k] + 1e-12
			cl.smooth[k] = cl.pm[k]
		}
		cl.noiseSet = true
	}
	for k := 0; k < cleanBins; k++ {
		pm := cl.pm[k]
		ge := (pm - cleanBeta*cl.pe[k]) / math.Max(pm, 1e-12)
		ge = min(max(ge, 0), 1)
		// The background: the smoothed power's slow minimum, with a gain
		// whose a priori SNR leans on the last hop's (decision-directed).
		cl.smooth[k] = 0.7*cl.smooth[k] + 0.3*pm
		if cl.smooth[k] < cl.noise[k] {
			cl.noise[k] += (cl.smooth[k] - cl.noise[k]) * 0.3
		} else {
			cl.noise[k] *= 1.003
		}
		cl.noise[k] = math.Max(cl.noise[k], 1e-12)
		n2 := 2 * cl.noise[k]
		gamma := pm / n2
		xi := cleanDD*cl.gnPrev[k]*cl.gnPrev[k]*cl.pmPrev[k]/n2 + (1-cleanDD)*math.Max(gamma-1, 0)
		gn := math.Max(xi/(1+xi), cleanNoiseFloor)
		cl.gnPrev[k] = gn
		cl.pmPrev[k] = pm
		cl.g[k] = ge * gn
	}
}

// howl notches feedback tones out of g (see the constants).
func (cl *chatVoiceCleaner) howl() {
	for k := cleanHowlLo; k <= cleanHowlHi; k++ {
		around := 0.0
		for d := 3; d <= 8; d++ {
			around += cl.pm[k-d] + cl.pm[k+d]
		}
		if cl.pm[k] <= cleanHowlRatio*around/12 || cl.pm[k] <= cleanHowlPower {
			cl.howlRun[k] = 0
			continue
		}
		if cl.howlRun[k] < math.MaxInt16 {
			cl.howlRun[k]++
		}
		if cl.howlRun[k] < cleanHowlHops {
			continue
		}
		if cl.notch[k] == 0 {
			cl.howls++
			if cl.howls <= 3 {
				logInfo("chat", "voice: a feedback tone at %d Hz is cut out", k*micRate/cleanFFT)
			}
		}
		for j := max(k-2, 0); j <= k+2; j++ {
			cl.notch[j] = cleanHowlHold
		}
	}
	for k := 0; k < cleanBins; k++ {
		if cl.notch[k] > 0 {
			cl.g[k] *= cleanHowlGain
			cl.notch[k]--
		}
	}
}

// logSummary says, at the end of a call, what the cleaning found.
func (cl *chatVoiceCleaner) logSummary() {
	if cl.hops < 100 {
		return
	}
	if cl.foundAt > 0 {
		logInfo("chat", "voice: cleaning over %d s: the speaker came back %d ms late (found after %.1f s); feedback tones cut %d",
			cl.hops/100, cl.delay*10, float64(cl.foundAt)/100, cl.howls)
		return
	}
	logInfo("chat", "voice: cleaning over %d s: no echo of the speaker found (headphones?); feedback tones cut %d",
		cl.hops/100, cl.howls)
}
