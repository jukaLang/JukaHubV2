package main

// companion_mdns.go — the juka.local name for the Phone Companion.
//
// The companion listens on every interface, so a phone can reach it at the
// numeric IP. A small mDNS responder also answers for the name juka.local, so
// the phone can keep one address that survives a DHCP change. The numeric IP
// stays the default: some networks and phones block multicast DNS, so
// juka.local is an option beside it, not a replacement.

import (
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

const (
	companionMDNSHost      = "juka.local"
	companionMDNSInstance  = "JukaHub"
	companionMDNSService   = "_http._tcp"
	companionMDNSTTL       = 120
	companionAddressKey    = "companionAddress"
	companionAddressIP     = "ip"
	companionAddressLocal  = "local"
	companionMDNSDomain    = "local"
	companionMDNSServiceDN = "_http._tcp.local"
)

var companionMDNSGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

type companionMDNSResponder struct {
	conns []*net.UDPConn
	stop  chan struct{}
	wg    sync.WaitGroup
	port  int
}

var companionMDNS struct {
	mu sync.Mutex
	r  *companionMDNSResponder
}

// companionAddressMode is the saved Phone Companion address choice: the
// numeric IP by default, or juka.local.
func companionAddressMode(c *Config) string {
	if c != nil {
		if v, ok := c.Variables.Custom[companionAddressKey].(string); ok && v == companionAddressLocal {
			return companionAddressLocal
		}
	}
	return companionAddressIP
}

func companionAddressSet(c *Config, mode string) {
	if c == nil {
		return
	}
	if mode != companionAddressLocal {
		mode = companionAddressIP
	}
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	c.Variables.Custom[companionAddressKey] = mode
}

// companionAddressRow is the Settings row that picks the address the card and
// QR code use. The other address is still shown on the card, so switching is
// never the only way to read it.
func companionAddressRow() setRow {
	return setRow{
		ID: "companionAddress", Label: "Phone companion address", Kind: setKindChoice,
		Detail: func(*Config) string {
			if companionAddressMode(appConfig) == companionAddressLocal {
				return "juka.local: a name your phone can remember (mDNS). If a phone cannot find it, switch to the IP address."
			}
			return "IP address: works on every network. juka.local is advertised too and can be picked here."
		},
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: companionAddressIP, Label: "IP address", Note: "Works on every network"},
				{Value: companionAddressLocal, Label: "juka.local", Note: "A name the phone can remember (mDNS)"},
			}
		},
		Current: func(c *Config) int {
			if companionAddressMode(c) == companionAddressLocal {
				return 1
			}
			return 0
		},
		Value: func(c *Config) string {
			if companionAddressMode(c) == companionAddressLocal {
				return "juka.local"
			}
			return "IP address"
		},
		Choose: func(c *Config, value string) {
			if value != companionAddressIP && value != companionAddressLocal {
				return
			}
			companionAddressSet(c, value)
			companionRefreshURL()
		},
	}
}

// companionToggleAddress switches between the IP address and juka.local from
// the pairing card, and saves the choice.
func companionToggleAddress() {
	next := companionAddressLocal
	if companionAddressMode(appConfig) == companionAddressLocal {
		next = companionAddressIP
	}
	companionAddressSet(appConfig, next)
	if appConfig != nil {
		saveConfig(appConfig)
	}
	companionRefreshURL()
	if next == companionAddressLocal {
		showToast("Phone address: juka.local", ColorToastSuccess)
	} else {
		showToast("Phone address: IP address", ColorToastSuccess)
	}
}

// companionMDNSIPs are the addresses the juka.local name points at: the LAN
// address and, when one is active, the USB-network address.
func companionMDNSIPs() []net.IP {
	seen := map[string]bool{}
	var out []net.IP
	for _, raw := range []string{localIPv4(), localUSBIPv4()} {
		if raw == "" {
			continue
		}
		ip := net.ParseIP(raw).To4()
		if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || seen[ip.String()] {
			continue
		}
		seen[ip.String()] = true
		out = append(out, ip)
	}
	return out
}

func companionMDNSFQDN(name string) string {
	return strings.TrimSuffix(strings.TrimSpace(name), ".") + "."
}

func companionMDNSServiceFQDN() string {
	return companionMDNSServiceDN + "."
}

func companionMDNSInstanceFQDN() string {
	return companionMDNSInstance + "." + companionMDNSServiceFQDN()
}

// startCompanionMDNS joins the mDNS group on every multicast IPv4 interface
// and answers for juka.local. A failure is only logged: the companion still
// works by IP address.
func startCompanionMDNS(port int) {
	if port <= 0 || testing.Testing() {
		return
	}
	stopCompanionMDNS()
	ifaces, err := net.Interfaces()
	if err != nil {
		logInfo("companion", "mDNS unavailable: %v", err)
		return
	}
	var conns []*net.UDPConn
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagMulticast == 0 {
			continue
		}
		if !ifaceHasIPv4(&iface) {
			continue
		}
		conn, err := net.ListenMulticastUDP("udp4", &iface, companionMDNSGroup)
		if err != nil {
			continue
		}
		_ = conn.SetReadBuffer(64 * 1024)
		conns = append(conns, conn)
	}
	if len(conns) == 0 {
		if conn, err := net.ListenMulticastUDP("udp4", nil, companionMDNSGroup); err == nil {
			conns = append(conns, conn)
		}
	}
	if len(conns) == 0 {
		logInfo("companion", "mDNS unavailable: juka.local will not resolve; use the IP address")
		return
	}
	r := &companionMDNSResponder{conns: conns, stop: make(chan struct{}), port: port}
	companionMDNS.mu.Lock()
	companionMDNS.r = r
	companionMDNS.mu.Unlock()
	announce := companionMDNSMessage(port, companionMDNSIPs())
	for _, conn := range conns {
		r.wg.Add(1)
		go r.serve(conn)
		if len(announce) > 0 {
			_, _ = conn.WriteToUDP(announce, companionMDNSGroup)
		}
	}
	logInfo("companion", "mDNS name %s advertised on port %d", companionMDNSHost, port)
}

func stopCompanionMDNS() {
	companionMDNS.mu.Lock()
	r := companionMDNS.r
	companionMDNS.r = nil
	companionMDNS.mu.Unlock()
	if r == nil {
		return
	}
	close(r.stop)
	for _, conn := range r.conns {
		_ = conn.Close()
	}
	r.wg.Wait()
}

// companionMDNSAnnounce sends fresh A records after a DHCP change.
func companionMDNSAnnounce() {
	companionMDNS.mu.Lock()
	r := companionMDNS.r
	companionMDNS.mu.Unlock()
	if r == nil {
		return
	}
	msg := companionMDNSMessage(r.port, companionMDNSIPs())
	if len(msg) == 0 {
		return
	}
	for _, conn := range r.conns {
		_, _ = conn.WriteToUDP(msg, companionMDNSGroup)
	}
}

func (r *companionMDNSResponder) serve(conn *net.UDPConn) {
	defer r.wg.Done()
	buf := make([]byte, 9000)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-r.stop:
				return
			default:
				_ = conn.SetReadDeadline(time.Now().Add(time.Second))
				continue
			}
		}
		if n <= 0 {
			continue
		}
		resp := companionMDNSReply(buf[:n], r.port, companionMDNSIPs())
		if len(resp) == 0 {
			continue
		}
		_, _ = conn.WriteToUDP(resp, companionMDNSGroup)
	}
}

func ifaceHasIPv4(iface *net.Interface) bool {
	addrs, err := iface.Addrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipnet.IP.To4()
		if ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			return true
		}
	}
	return false
}

func mdnsHeader(name string, rrtype uint16, ttl uint32, flush bool) dns.RR_Header {
	class := uint16(dns.ClassINET)
	if flush {
		class |= 1 << 15
	}
	return dns.RR_Header{Name: companionMDNSFQDN(name), Rrtype: rrtype, Class: class, Ttl: ttl}
}

func mdnsAddressRecords(ips []net.IP, ttl uint32, flush bool) []dns.RR {
	out := make([]dns.RR, 0, len(ips))
	for _, ip := range ips {
		v4 := ip.To4()
		if v4 == nil {
			continue
		}
		out = append(out, &dns.A{Hdr: mdnsHeader(companionMDNSHost, dns.TypeA, ttl, flush), A: v4})
	}
	return out
}

func mdnsServiceRecords(port int, ttl uint32) (srv *dns.SRV, txt *dns.TXT) {
	host := companionMDNSFQDN(companionMDNSHost)
	srv = &dns.SRV{
		Hdr:    mdnsHeader(companionMDNSInstanceFQDN(), dns.TypeSRV, ttl, true),
		Port:   uint16(port),
		Target: host,
	}
	txt = &dns.TXT{
		Hdr: mdnsHeader(companionMDNSInstanceFQDN(), dns.TypeTXT, ttl, true),
		Txt: []string{"path=/"},
	}
	return srv, txt
}

// companionMDNSMessage is an unsolicited announcement: the A records for
// juka.local plus the _http._tcp service record.
func companionMDNSMessage(port int, ips []net.IP) []byte {
	if port <= 0 || len(ips) == 0 {
		return nil
	}
	msg := new(dns.Msg)
	msg.Response = true
	msg.Authoritative = true
	msg.RecursionDesired = false
	msg.Compress = true
	msg.Answer = append(msg.Answer, mdnsAddressRecords(ips, companionMDNSTTL, true)...)
	msg.Answer = append(msg.Answer, &dns.PTR{
		Hdr: mdnsHeader(companionMDNSServiceDN, dns.TypePTR, companionMDNSTTL, false),
		Ptr: companionMDNSInstanceFQDN(),
	})
	srv, txt := mdnsServiceRecords(port, companionMDNSTTL)
	msg.Extra = append(msg.Extra, srv, txt)
	msg.Extra = append(msg.Extra, mdnsAddressRecords(ips, companionMDNSTTL, false)...)
	out, err := msg.Pack()
	if err != nil {
		return nil
	}
	return out
}

// companionMDNSReply answers one mDNS query: A/ANY for juka.local, and the
// service records for browsers that browse _http._tcp.
func companionMDNSReply(query []byte, port int, ips []net.IP) []byte {
	if port <= 0 || len(query) == 0 {
		return nil
	}
	var req dns.Msg
	if err := req.Unpack(query); err != nil || req.Response {
		return nil
	}
	host := strings.ToLower(companionMDNSHost)
	service := strings.ToLower(companionMDNSServiceDN)
	instance := strings.ToLower(companionMDNSInstanceFQDN())
	meta := "_services._dns-sd._udp.local"

	resp := new(dns.Msg)
	resp.SetReply(&req)
	resp.Authoritative = true
	resp.RecursionDesired = false
	resp.Compress = true
	resp.Question = nil
	resp.Answer = nil
	resp.Extra = nil

	matches := func(qname string) string {
		return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(qname), "."))
	}
	for _, q := range req.Question {
		name := matches(q.Name)
		wantA := q.Qtype == dns.TypeA || q.Qtype == dns.TypeANY
		switch name {
		case host:
			if wantA {
				resp.Answer = append(resp.Answer, mdnsAddressRecords(ips, companionMDNSTTL, true)...)
			}
		case service:
			if q.Qtype == dns.TypePTR || q.Qtype == dns.TypeANY {
				resp.Answer = append(resp.Answer, &dns.PTR{
					Hdr: mdnsHeader(companionMDNSServiceDN, dns.TypePTR, companionMDNSTTL, false),
					Ptr: companionMDNSInstanceFQDN(),
				})
				srv, txt := mdnsServiceRecords(port, companionMDNSTTL)
				resp.Extra = append(resp.Extra, srv, txt)
				resp.Extra = append(resp.Extra, mdnsAddressRecords(ips, companionMDNSTTL, false)...)
			}
		case instance:
			if q.Qtype == dns.TypeSRV || q.Qtype == dns.TypeTXT || q.Qtype == dns.TypeANY {
				srv, txt := mdnsServiceRecords(port, companionMDNSTTL)
				if q.Qtype == dns.TypeSRV {
					resp.Answer = append(resp.Answer, srv)
				} else if q.Qtype == dns.TypeTXT {
					resp.Answer = append(resp.Answer, txt)
				} else {
					resp.Answer = append(resp.Answer, srv, txt)
				}
				resp.Extra = append(resp.Extra, mdnsAddressRecords(ips, companionMDNSTTL, false)...)
			}
		case meta:
			if q.Qtype == dns.TypePTR || q.Qtype == dns.TypeANY {
				resp.Answer = append(resp.Answer, &dns.PTR{
					Hdr: mdnsHeader(meta, dns.TypePTR, companionMDNSTTL, false),
					Ptr: companionMDNSServiceFQDN(),
				})
			}
		}
	}
	if len(resp.Answer) == 0 {
		return nil
	}
	out, err := resp.Pack()
	if err != nil {
		return nil
	}
	return out
}
