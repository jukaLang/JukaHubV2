package main

import "time"

// Wrong sign-in guesses were unlimited: a four-digit PIN could be tried
// 10,000 times from the pad. After jlxLoginFreeTries misses in a row an
// account waits, the wait doubling with each further miss up to a cap. The
// count lives in memory (a restart resets it): it slows a person at the device
// down, it is not a defence of the stored hash.

const (
	jlxLoginFreeTries = 5
	jlxLoginWaitBase  = 30 * time.Second
	jlxLoginWaitMax   = 10 * time.Minute
)

type jlxLoginTrack struct {
	misses int
	until  time.Time
}

var jlxLoginTracks = map[string]*jlxLoginTrack{}

// jlxLoginWait is how long the account must still wait, 0 when it may be tried.
func jlxLoginWait(id string, now time.Time) time.Duration {
	if t := jlxLoginTracks[id]; t != nil && now.Before(t.until) {
		return t.until.Sub(now)
	}
	return 0
}

// jlxLoginMiss records a wrong guess and starts the wait once the free tries
// are used.
func jlxLoginMiss(id string, now time.Time) {
	t := jlxLoginTracks[id]
	if t == nil {
		t = &jlxLoginTrack{}
		jlxLoginTracks[id] = t
	}
	t.misses++
	if t.misses < jlxLoginFreeTries {
		return
	}
	wait := jlxLoginWaitBase
	for i := jlxLoginFreeTries; i < t.misses && wait < jlxLoginWaitMax; i++ {
		wait *= 2
	}
	if wait > jlxLoginWaitMax {
		wait = jlxLoginWaitMax
	}
	t.until = now.Add(wait)
}

func jlxLoginClear(id string) { delete(jlxLoginTracks, id) }
