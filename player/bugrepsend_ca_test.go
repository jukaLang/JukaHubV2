package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testCACertificate makes a self-signed CA and returns it as DER and PEM, so a
// pool can be built without trusting anything real.
func testCACertificate(t *testing.T, name string, serial int64) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	block := &pem.Block{Type: "CERTIFICATE", Bytes: der}
	return der, pem.EncodeToMemory(block)
}

// TestBugrepRootCAsCompletesAPartialStore is the Brick case the old fallback
// missed: the firmware does offer a system root, but it does not trust GitHub,
// and the card's bundle does. The result must hold both, not skip the bundle
// because the store was non-empty.
func TestBugrepRootCAsCompletesAPartialStore(t *testing.T) {
	systemDER, _ := testCACertificate(t, "Firmware root", 1)
	systemCert, err := x509.ParseCertificate(systemDER)
	if err != nil {
		t.Fatalf("parse system certificate: %v", err)
	}
	system := x509.NewCertPool()
	system.AddCert(systemCert)

	_, bundlePEM := testCACertificate(t, "Card bundle root", 2)
	bundle := filepath.Join(t.TempDir(), "ca-certificates.crt")
	if err := os.WriteFile(bundle, bundlePEM, 0o600); err != nil {
		t.Fatalf("write bundle: %v", err)
	}

	got := bugrepRootCAsFrom(system, []string{filepath.Join(t.TempDir(), "missing.pem"), bundle})
	if got == nil {
		t.Fatal("a system root and a readable bundle produced no pool")
	}
	if n := len(got.Subjects()); n != 2 {
		t.Fatalf("pool has %d roots, want the firmware root and the card bundle (2)", n)
	}

	// The caller's system pool must not be changed: Go may share it.
	if n := len(system.Subjects()); n != 1 {
		t.Fatalf("the system pool was mutated: %d roots, want 1", n)
	}
}

// testTLSServer starts an HTTPS server whose leaf is signed by a fresh test
// CA, and returns the CA's PEM. A client that trusts that PEM must verify the
// connection; one that does not must fail. This is the handshake the Brick has
// to make to GitHub, without the internet.
func testTLSServer(t *testing.T) (*httptest.Server, []byte) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	ca := &x509.Certificate{
		SerialNumber:          big.NewInt(10),
		Subject:               pkix.Name{CommonName: "JukaHub test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create CA: %v", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatalf("parse CA: %v", err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate server key: %v", err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(11),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create server certificate: %v", err)
	}

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}}}
	srv.StartTLS()
	return srv, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
}

func TestBugrepRootCAsFromVerifiesATLSHandshake(t *testing.T) {
	srv, caPEM := testTLSServer(t)
	defer srv.Close()

	caFile := filepath.Join(t.TempDir(), "ca-certificates.crt")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatalf("write CA: %v", err)
	}
	pool := bugrepRootCAsFrom(nil, []string{caFile})
	if pool == nil {
		t.Fatal("the test CA produced no pool")
	}

	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs: pool, MinVersion: tls.VersionTLS12,
		}},
	}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("a client trusting the bundle could not verify the server: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	untrusted := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12,
		}},
	}
	if _, err := untrusted.Get(srv.URL); err == nil {
		t.Fatal("a client without the bundle verified the server too")
	}
}

func TestBugrepRootCAsNeedsAtLeastOneRoot(t *testing.T) {
	if got := bugrepRootCAsFrom(nil, nil); got != nil {
		t.Fatalf("no system store and no bundles produced %d roots", len(got.Subjects()))
	}
	if got := bugrepRootCAsFrom(x509.NewCertPool(), []string{filepath.Join(t.TempDir(), "absent.pem")}); got != nil {
		t.Fatalf("an empty store and a missing bundle produced %d roots", len(got.Subjects()))
	}
}
