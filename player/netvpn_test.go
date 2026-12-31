package main

// netvpn_test.go — the network tools with a VPN up. A VPN that routes
// everything adds a default route over its tunnel; the gateway port scan and
// the connection check must still name the home router, and a device with no
// Wi-Fi behind the tunnel must still have an address to advertise.

import "testing"

// /proc/net/route as a full-tunnel VPN leaves it: the tunnel's default route
// comes first.
const routesWithTunnelFirst = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
wg0	00000000	0100000A	0003	0	0	0	00000000	0	0	0
wlan0	00000000	0101A8C0	0003	0	0	600	00000000	0	0	0
wlan0	0001A8C0	00000000	0001	0	0	600	00FFFFFF	0	0	0
`

func TestGatewayFromRoutesSkipsTheTunnel(t *testing.T) {
	if got := gatewayFromRoutes(routesWithTunnelFirst); got != "192.168.1.1" {
		t.Fatalf("gateway = %q, want the router 192.168.1.1, not the VPN peer", got)
	}
	// Tunnel only: no router route is there, and the VPN peer is not offered
	// as one.
	tunnelOnly := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"wg0\t00000000\t0100000A\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"
	if got := gatewayFromRoutes(tunnelOnly); got != "" {
		t.Fatalf("tunnel-only gateway = %q, want none", got)
	}
}

func TestGatewayFromRoutesTakesTheLowestMetric(t *testing.T) {
	two := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0A01A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n"
	if got := gatewayFromRoutes(two); got != "192.168.1.10" {
		t.Fatalf("gateway = %q, want the lower-metric 192.168.1.10", got)
	}
}

func TestVPNRestartOnWake(t *testing.T) {
	suspend := wakeEvent{Suspend: true}
	if !vpnRestartOnWake(suspend, true, true, false, false, true) {
		t.Fatal("a suspend did not restart the handheld tunnel")
	}
	tests := []struct {
		name                                  string
		ev                                    wakeEvent
		auto, enabled, safe, held, hasProfile bool
	}{
		{"stopped process", wakeEvent{Suspend: false}, true, true, false, false, true},
		{"Windows service owns wake", suspend, false, true, false, false, true},
		{"VPN off", suspend, true, false, false, false, true},
		{"safe mode", suspend, true, true, true, false, true},
		{"erase holds it", suspend, true, true, false, true, true},
		{"no profile", suspend, true, true, false, false, false},
	}
	for _, c := range tests {
		if vpnRestartOnWake(c.ev, c.auto, c.enabled, c.safe, c.held, c.hasProfile) {
			t.Errorf("%s: tunnel restarted, want no restart", c.name)
		}
	}
}

func TestNetIfaceIsTunnel(t *testing.T) {
	for _, name := range []string{"tun0", "wg0", "tailscale0", "utun3", "ppp0", "nordlynx", "ztabc123"} {
		if !netIfaceIsTunnel(name) {
			t.Errorf("%s was not read as a tunnel", name)
		}
	}
	for _, name := range []string{"wlan0", "eth0", "usb0", "rndis0", "enp3s0", "lo"} {
		if netIfaceIsTunnel(name) {
			t.Errorf("%s was read as a tunnel", name)
		}
	}
}
