package main

import "testing"

func TestWifiDataSizeText(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"}, {512, "512 B"}, {2048, "2 KB"}, {1572864, "1.5 MB"}, {3 * 1024 * 1024 * 1024, "3.0 GB"},
	}
	for _, c := range cases {
		if got := wifiDataSizeText(c.n); got != c.want {
			t.Errorf("wifiDataSizeText(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

func TestWifiProcNetDevBytes(t *testing.T) {
	data := "Inter-|   Receive\n" +
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
		"    lo: 100 1 0 0 0 0 0 0 100 1 0 0 0 0 0 0\n" +
		"  wlan0: 1000 2 0 0 0 0 0 0 2000 3 0 0 0 0 0 0\n" +
		"  eth0: 9999 1 0 0 0 0 0 0 9999 1 0 0 0 0 0 0\n"
	got, ok := wifiProcNetDevBytes(data, []string{"wlan0"})
	if !ok || got != 3000 {
		t.Fatalf("wifiProcNetDevBytes = %d, %v; want 3000, true", got, ok)
	}
	if _, ok := wifiProcNetDevBytes(data, []string{"wlan9"}); ok {
		t.Fatal("unknown interface must report ok=false")
	}
}

func TestMeteredWifiToggleMemory(t *testing.T) {
	wifiMeteredState.mu.Lock()
	wifiMeteredState.loaded = true
	wifiMeteredState.ssids = map[string]bool{}
	wifiMeteredState.mu.Unlock()
	t.Cleanup(func() {
		wifiMeteredState.mu.Lock()
		wifiMeteredState.loaded = false
		wifiMeteredState.ssids = nil
		wifiMeteredState.mu.Unlock()
	})
	if meteredWifiIs("HomeNet") {
		t.Fatal("fresh list must not contain HomeNet")
	}
	if !meteredWifiToggle("HomeNet") {
		t.Fatal("toggle on must report true")
	}
	if !meteredWifiIs("HomeNet") {
		t.Fatal("HomeNet must be metered after toggle")
	}
	if meteredWifiToggle("HomeNet") {
		t.Fatal("toggle off must report false")
	}
	if meteredWifiIs("HomeNet") {
		t.Fatal("HomeNet must not be metered after the second toggle")
	}
}
