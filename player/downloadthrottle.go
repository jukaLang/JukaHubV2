package main

// downloadthrottle.go — caps background downloads to a configured share of the
// link so play and media keep priority. The limit is read from
// variables.Custom.download_bandwidth_limit_kbps (0 or missing = unlimited).

import (
	"io"
	"time"
)

// downloadBandwidthLimitKBps returns the configured cap in KB/s, or 0 for
// unlimited.
func downloadBandwidthLimitKBps() int {
	if appConfig == nil || appConfig.Variables.Custom == nil {
		return 0
	}
	v, ok := appConfig.Variables.Custom["download_bandwidth_limit_kbps"]
	if !ok {
		return 0
	}
	switch t := v.(type) {
	case float64:
		if t > 0 {
			return int(t)
		}
	case int:
		if t > 0 {
			return t
		}
	}
	return 0
}

// throttledReader caps the read rate of r to limitKBps KB/s. A limit of 0
// leaves r untouched (returns r).
type throttledReader struct {
	r       io.Reader
	limit   int64 // bytes per second
	start   time.Time
	bytes   int64
	started bool
}

func newThrottledReader(r io.Reader, limitKBps int) io.Reader {
	if limitKBps <= 0 {
		return r
	}
	return &throttledReader{r: r, limit: int64(limitKBps) * 1024}
}

func (t *throttledReader) Read(b []byte) (int, error) {
	if !t.started {
		t.start = time.Now()
		t.started = true
	}
	n, err := t.r.Read(b)
	t.bytes += int64(n)
	if t.limit > 0 && n > 0 {
		// expected elapsed for bytes read so far
		expected := time.Duration(float64(t.bytes) / float64(t.limit) * float64(time.Second))
		elapsed := time.Since(t.start)
		if expected > elapsed {
			time.Sleep(expected - elapsed)
		}
	}
	return n, err
}