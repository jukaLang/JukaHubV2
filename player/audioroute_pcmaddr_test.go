package main

import "testing"

// The headset's address is read back out of the PCM when its stream stops
// playing, so BlueZ can be asked for the A2DP profile again.
func TestBluealsaPCMAddr(t *testing.T) {
	cases := []struct{ pcm, want string }{
		{"bluealsa:SRV=org.bluealsa,DEV=AA:BB:CC:DD:EE:FF,PROFILE=a2dp", "AA:BB:CC:DD:EE:FF"},
		{"jukahub_bluealsa:SRV=org.bluealsa.1,DEV=aa:bb:cc:dd:ee:ff,PROFILE=a2dp", "aa:bb:cc:dd:ee:ff"},
		{"bluealsa:SRV=org.bluealsa,PROFILE=a2dp", ""},
		{"bluealsa:SRV=org.bluealsa,DEV=not-a-mac,PROFILE=a2dp", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := bluealsaPCMAddr(c.pcm); got != c.want {
			t.Errorf("bluealsaPCMAddr(%q) = %q, want %q", c.pcm, got, c.want)
		}
	}
}
