package main

import (
	"net"
	"testing"
)

// A friend on the same Wi-Fi is local even when the network hands out public
// addresses; the rest of the internet still is not.
func TestPartyHostAllowedOnSameSubnet(t *testing.T) {
	old := partyLocalNets
	defer func() { partyLocalNets = old }()
	net4 := func(s string) *net.IPNet {
		ip, n, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		return n
	}
	partyLocalNets = func() []*net.IPNet { return []*net.IPNet{net4("128.61.40.7/22"), net4("5.0.0.1/8")} }

	for host, want := range map[string]bool{
		"128.61.41.200":   true,  // same subnet
		"128.61.44.1":     false, // next subnet over
		"5.9.9.9":         false, // too wide to be one room
		"8.8.8.8":         false,
		"192.168.1.5":     true,
		"169.254.169.254": false,
	} {
		if got := partyHostAllowed(host); got != want {
			t.Errorf("partyHostAllowed(%s) = %v, want %v", host, got, want)
		}
	}
}
