/*
Copyright 2026 The Kubernetes Authors All rights reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package https

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"slices"
	"testing"
	"time"
)

func TestGenerateCerts(t *testing.T) {
	profile := "test-profile"
	clusterIP := net.ParseIP("192.168.64.3")

	caCertPEM, serverCertPEM, serverKeyPEM, err := GenerateCerts(profile, clusterIP)
	if err != nil {
		t.Fatalf("GenerateCerts failed: %v", err)
	}

	if len(caCertPEM) == 0 {
		t.Errorf("expected non-empty caCertPEM")
	}
	if len(serverCertPEM) == 0 {
		t.Errorf("expected non-empty serverCertPEM")
	}
	if len(serverKeyPEM) == 0 {
		t.Errorf("expected non-empty serverKeyPEM")
	}

	// Parse CA Cert
	block, _ := pem.Decode(caCertPEM)
	if block == nil {
		t.Fatalf("failed to decode CA cert PEM")
	}
	caCert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("failed to parse CA cert: %v", err)
	}
	if caCert.Subject.CommonName != "minikube-test-profile" {
		t.Errorf("unexpected CA CN: got %q, want %q", caCert.Subject.CommonName, "minikube-test-profile")
	}
	if !caCert.IsCA {
		t.Errorf("expected CA cert to have IsCA=true")
	}

	// Parse Server Cert
	block, _ = pem.Decode(serverCertPEM)
	if block == nil {
		t.Fatalf("failed to decode Server cert PEM")
	}
	serverCert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("failed to parse Server cert: %v", err)
	}

	// Leaf cert validity must stay under macOS/Chrome 398-day limit.
	maxLeafLifetime := 397 * 24 * time.Hour
	if lifetime := serverCert.NotAfter.Sub(serverCert.NotBefore); lifetime > maxLeafLifetime {
		t.Errorf("server cert lifetime %v exceeds %v limit", lifetime, maxLeafLifetime)
	}

	// Verify scoped DNS SANs (no broad public wildcards like *.nip.io / *.sslip.io / *.local).
	wantDNS := []string{"*.test-profile.minikube.internal", "localhost"}
	if !slices.Equal(serverCert.DNSNames, wantDNS) {
		t.Errorf("unexpected DNS SANs: got %v, want %v", serverCert.DNSNames, wantDNS)
	}

	// Verify IP SANs include both 127.0.0.1 and clusterIP.
	for _, wantIP := range []net.IP{net.ParseIP("127.0.0.1"), clusterIP} {
		found := false
		for _, ip := range serverCert.IPAddresses {
			if ip.Equal(wantIP) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected IP SAN %v in server cert IP addresses: %v", wantIP, serverCert.IPAddresses)
		}
	}

	// Verify server cert is signed by CA cert
	roots := x509.NewCertPool()
	roots.AddCert(caCert)

	opts := x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: time.Now(),
		DNSName:     "app.test-profile.minikube.internal",
	}

	if _, err := serverCert.Verify(opts); err != nil {
		t.Errorf("server cert verification against CA failed: %v", err)
	}
}

func TestIsCertValidForIPRejectsExpiringCert(t *testing.T) {
	t.Setenv("MINIKUBE_HOME", t.TempDir())
	profile := "expiring-profile"
	ip := net.ParseIP("192.168.49.2")

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "minikube-expiring-server"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(10 * 24 * time.Hour), // Within 30-day renewal buffer
		IPAddresses:  []net.IP{ip},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("failed to create cert: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := SaveCertificates(profile, certPEM, certPEM, []byte("key")); err != nil {
		t.Fatalf("SaveCertificates failed: %v", err)
	}

	if IsCertValidForIP(profile, ip) {
		t.Errorf("expected IsCertValidForIP to return false for cert expiring within renewal buffer")
	}

	// Ensure invalid PEM is also rejected.
	if err := os.WriteFile(ServerCertPath(profile), []byte("not-pem"), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if IsCertValidForIP(profile, ip) {
		t.Errorf("expected IsCertValidForIP to return false for corrupt PEM")
	}
}
