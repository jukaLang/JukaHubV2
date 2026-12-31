package main

// downloadthrottle.go — caps background downloads to a configured share of the
// link so play and media keep priority. The limit is read from
// variables.Custom.download_bandwidth_limit_kbps (0 or missing = unlimited).

import (
	"io"
	"strings"
	"time"
)

// downloadSpeedLimitKBps maps the saved choice to KB/s: off=0, 1/2/5 MB/s.
func downloadSpeedLimitKBps(choice string) int {
	switch strings.TrimSpace(strings.ToLower(choice)) {
	case "1", "1mb", "1mb/s", "1 mb/s":
		return 1024
	case "2", "2mb", "2mb/s", "2 mb/s":
		return 2048
	case "5", "5mb", "5mb/s", "5 mb/s":
		return 5120
	}
	return 0
}

// downloadBandwidthLimitKBps returns the configured cap in KB/s, or 0 for
// unlimited. It reads the new "downloadSpeedLimit" choice first, then the
// older "download_bandwidth_limit_kbps" key.
func downloadBandwidthLimitKBps() int {
	if appConfig == nil || appConfig.Variables.Custom == nil {
		return 0
	}
	if v, ok := appConfig.Variables.Custom["downloadSpeedLimit"]; ok {
		if s, ok := v.(string); ok {
			if kbps := downloadSpeedLimitKBps(s); kbps > 0 {
				return kbps
			}
			// "off" or unknown → unlimited.
			if strings.EqualFold(strings.TrimSpace(s), "off") || strings.TrimSpace(s) == "" {
				return 0
			}
		}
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
	case string:
		if kbps := downloadSpeedLimitKBps(t); kbps > 0 {
			return kbps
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
// downloadSpeedLimitOptions are the setting's stops.
func downloadSpeedLimitOptions() []setOption {
	return []setOption{
		{Value: "off", Label: "Off"},
		{Value: "1", Label: "1 MB/s"},
		{Value: "2", Label: "2 MB/s"},
		{Value: "5", Label: "5 MB/s"},
	}
}

// downloadSpeedLimitSetting reads the stored choice; anything unknown is Off.
func downloadSpeedLimitSetting(c *Config) string {
	if c == nil || c.Variables.Custom == nil {
		return "off"
	}
	v, _ := customString(c.Variables.Custom, "downloadSpeedLimit")
	for _, o := range downloadSpeedLimitOptions() {
		if o.Value == v {
			return v
		}
	}
	return "off"
}

// downloadSpeedLimitLabel is a choice's words.
func downloadSpeedLimitLabel(v string) string {
	for _, o := range downloadSpeedLimitOptions() {
		if o.Value == v {
			return o.Label
		}
	}
	return "Off"
}

// downloadSpeedLimitSettingsRow is Settings → ... → Download speed limit.
func downloadSpeedLimitSettingsRow() setRow {
	return setRow{
		ID: "downloadSpeedLimit", Label: "Download speed limit", Kind: setKindChoice,
		Detail: func(*Config) string {
			return "Cap download bandwidth for media and browser downloads"
		},
		Options: func(*Config) []setOption { return downloadSpeedLimitOptions() },
		Current: func(c *Config) int {
			cur := downloadSpeedLimitSetting(c)
			for i, o := range downloadSpeedLimitOptions() {
				if o.Value == cur {
					return i
				}
			}
			return 0
		},
		Value: func(c *Config) string { return downloadSpeedLimitLabel(downloadSpeedLimitSetting(c)) },
		Choose: func(c *Config, value string) {
			setStoreString(c, "downloadSpeedLimit", value)
			setToast("Download speed limit: " + downloadSpeedLimitLabel(value))
		},
	}
}
