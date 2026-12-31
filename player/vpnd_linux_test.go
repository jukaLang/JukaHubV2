//go:build linux

package main

import (
	"net"
	"testing"
)

func TestVPNDUplinkIPv4(t *testing.T) {
	addr := func(cidr string) net.Addr {
		ip, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		return n
	}
	up := net.FlagUp | net.FlagRunning
	tests := []struct {
		name  string
		flags net.Flags
		addrs []net.Addr
		want  string
	}{
		{"ready", up, []net.Addr{addr("192.168.1.23/24")}, "192.168.1.23"},
		{"no carrier", net.FlagUp, []net.Addr{addr("192.168.1.23/24")}, ""},
		{"interface down", net.FlagRunning, []net.Addr{addr("192.168.1.23/24")}, ""},
		{"no address", up, nil, ""},
		{"link-local only", up, []net.Addr{addr("169.254.4.5/16")}, ""},
		{"loopback only", up, []net.Addr{addr("127.0.0.1/8")}, ""},
		{"IPv6 only", up, []net.Addr{addr("fe80::1/64")}, ""},
		{"routable after link-local", up, []net.Addr{addr("169.254.4.5/16"), addr("10.0.0.8/24")}, "10.0.0.8"},
	}
	for _, c := range tests {
		if got := vpndUplinkIPv4(c.flags, c.addrs); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
