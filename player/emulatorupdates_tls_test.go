package main

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// emulatorTLSFailTransport returns one prepared failure, so the hint can be
// checked without a network or a real certificate.
type emulatorTLSFailTransport func(*http.Request) (*http.Response, error)

func (f emulatorTLSFailTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestEmulatorTLSHintNamesTheFix(t *testing.T) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://api.github.com/repos/trimui/x", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	cases := []struct {
		name  string
		cause error
		want  []string
	}{
		{
			name:  "no CA list",
			cause: x509.UnknownAuthorityError{},
			want:  []string{"unknown authority", "no certificate list", "cacert.pem"},
		},
		{
			name:  "system roots unavailable",
			cause: x509.SystemRootsError{},
			want:  []string{"no certificate list", "firmware"},
		},
		{
			name:  "clock behind the certificate",
			cause: x509.CertificateInvalidError{Reason: x509.Expired},
			want:  []string{"certificate", "clock is wrong", "Date & time"},
		},
		{
			name: "Wi-Fi sign-in page answering",
			cause: x509.HostnameError{
				Host:        "api.github.com",
				Certificate: &x509.Certificate{DNSNames: []string{"wifi.example"}},
			},
			want: []string{"another name", "intercepting"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := emulatorTLSTransport{base: emulatorTLSFailTransport(func(*http.Request) (*http.Response, error) {
				return nil, c.cause
			})}
			_, err := tr.RoundTrip(req)
			if err == nil {
				t.Fatal("a certificate failure came back as success")
			}
			lower := strings.ToLower(err.Error())
			for _, want := range c.want {
				if !strings.Contains(lower, strings.ToLower(want)) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
			// The cause stays in the chain, so callers that classify a
			// certificate error still see it.
			if !errors.Is(err, c.cause) {
				t.Errorf("hint %q no longer wraps its cause %v", err, c.cause)
			}
		})
	}
}

func TestEmulatorTLSHintLeavesOtherFailuresAlone(t *testing.T) {
	base := errors.New("connection reset by peer")
	if got := emulatorTLSHint(base); got != base {
		t.Fatalf("a plain network error became %q", got)
	}
	if got := emulatorTLSHint(nil); got != nil {
		t.Fatalf("nil became %v", got)
	}
}

// TestEmulatorUpdateClientUsesTheFirmwareCAFallback pins the transport the
// RetroArch install and core downloads go through: without it a Brick's card
// bundle is invisible to Go's system store and every GitHub fetch fails.
func TestEmulatorUpdateClientUsesTheFirmwareCAFallback(t *testing.T) {
	client := newEmulatorUpdateClient()
	tr, ok := client.Transport.(emulatorTLSTransport)
	if !ok {
		t.Fatalf("emulator client transport = %T, want the CA-aware transport", client.Transport)
	}
	if tr.base == nil {
		t.Fatal("CA-aware transport has no base")
	}
}
