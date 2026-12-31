package main

import (
	"net"
	"testing"

	"github.com/miekg/dns"
)

func TestCompanionMDNSReplyAnswersHost(t *testing.T) {
	q := new(dns.Msg)
	q.SetQuestion("juka.local.", dns.TypeA)
	wire, err := q.Pack()
	if err != nil {
		t.Fatal(err)
	}
	ip := net.ParseIP("192.168.1.42").To4()
	resp := companionMDNSReply(wire, 8317, []net.IP{ip})
	if len(resp) == 0 {
		t.Fatal("no reply for A juka.local")
	}
	var got dns.Msg
	if err := got.Unpack(resp); err != nil {
		t.Fatal(err)
	}
	if !got.Response || !got.Authoritative {
		t.Fatalf("reply flags: response=%v authoritative=%v", got.Response, got.Authoritative)
	}
	found := false
	for _, rr := range got.Answer {
		if a, ok := rr.(*dns.A); ok && a.Hdr.Name == "juka.local." && a.A.Equal(ip) {
			found = true
		}
	}
	if !found {
		t.Fatalf("A record for juka.local not in %v", got.Answer)
	}
}

func TestCompanionMDNSReplyService(t *testing.T) {
	q := new(dns.Msg)
	q.SetQuestion("_http._tcp.local.", dns.TypePTR)
	wire, err := q.Pack()
	if err != nil {
		t.Fatal(err)
	}
	ip := net.ParseIP("192.168.1.42").To4()
	resp := companionMDNSReply(wire, 8317, []net.IP{ip})
	if len(resp) == 0 {
		t.Fatal("no reply for PTR _http._tcp.local")
	}
	var got dns.Msg
	if err := got.Unpack(resp); err != nil {
		t.Fatal(err)
	}
	served := false
	for _, rr := range got.Extra {
		if srv, ok := rr.(*dns.SRV); ok && srv.Port == 8317 && srv.Target == "juka.local." {
			served = true
		}
	}
	if !served {
		t.Fatalf("SRV record for _http._tcp not in %v", got.Extra)
	}
}

func TestCompanionAddressModeSetting(t *testing.T) {
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{}
	if got := companionAddressMode(cfg); got != companionAddressIP {
		t.Fatalf("default mode = %q, want ip", got)
	}
	row := companionAddressRow()
	row.Choose(cfg, companionAddressLocal)
	if got := companionAddressMode(cfg); got != companionAddressLocal {
		t.Fatalf("mode after choose = %q, want local", got)
	}
	if got := companionURL("juka.local", 80, "123456"); got != "http://juka.local/?p=123456" {
		t.Fatalf("local URL = %q", got)
	}
	if got := companionURL("juka.local", 8317, "123456"); got != "http://juka.local:8317/?p=123456" {
		t.Fatalf("local URL with port = %q", got)
	}
	row.Choose(cfg, companionAddressIP)
	if got := companionAddressMode(cfg); got != companionAddressIP {
		t.Fatalf("mode after choose back = %q, want ip", got)
	}
}
