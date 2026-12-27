//go:build linux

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
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxTrustStoreIsolatedNSSAndFirefox(t *testing.T) {
	certutilPath, err := exec.LookPath("certutil")
	if err != nil {
		t.Skip("certutil not installed; skipping real NSS DB test")
	}

	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("MINIKUBE_HOME", filepath.Join(fakeHome, ".minikube"))

	// Create an isolated Firefox profile with an initialized cert9.db inside fakeHome.
	ffProfile := filepath.Join(fakeHome, ".mozilla", "firefox", "abc123.default-release")
	if err := os.MkdirAll(ffProfile, 0700); err != nil {
		t.Fatalf("MkdirAll firefox profile: %v", err)
	}
	if out, err := exec.Command(certutilPath, "-d", "sql:"+ffProfile, "-N", "--empty-password").CombinedOutput(); err != nil {
		t.Fatalf("failed to init firefox cert9.db: %s: %v", string(out), err)
	}

	// Generate certs for two profiles whose names share a prefix ("minikube" and "minikube-2").
	ip := net.ParseIP("192.168.49.2")
	for _, p := range []string{"minikube", "minikube-2"} {
		ca, srv, key, err := GenerateCerts(p, ip)
		if err != nil {
			t.Fatalf("GenerateCerts(%s): %v", p, err)
		}
		if err := SaveCertificates(p, ca, srv, key); err != nil {
			t.Fatalf("SaveCertificates(%s): %v", p, err)
		}
	}

	ts := &linuxTrustStore{}
	ca1 := CACertPath("minikube")
	ca2 := CACertPath("minikube-2")

	if err := ts.Install(ca1, "minikube"); err != nil {
		t.Fatalf("Install(minikube): %v", err)
	}
	if err := ts.Install(ca2, "minikube-2"); err != nil {
		t.Fatalf("Install(minikube-2): %v", err)
	}

	if !ts.IsInstalled(ca1, "minikube") {
		t.Errorf("expected minikube CA to be installed in both ~/.pki/nssdb and Firefox profile")
	}
	if !ts.IsInstalled(ca2, "minikube-2") {
		t.Errorf("expected minikube-2 CA to be installed in both ~/.pki/nssdb and Firefox profile")
	}

	// Exact DER verification: comparing ca2 against profile "minikube" must fail.
	if ts.IsInstalled(ca2, "minikube") {
		t.Errorf("expected IsInstalled to fail when on-disk CA does not match installed CA")
	}

	// Removing "minikube" must not disturb "minikube-2".
	if err := ts.Remove(ca1, "minikube"); err != nil {
		t.Fatalf("Remove(minikube): %v", err)
	}
	if ts.IsInstalled(ca1, "minikube") {
		t.Errorf("expected minikube CA to be removed from ~/.pki/nssdb and Firefox profile")
	}
	if !ts.IsInstalled(ca2, "minikube-2") {
		t.Errorf("expected minikube-2 CA to remain installed after removing minikube")
	}
}

func TestLinuxTrustStoreMissingCertutil(t *testing.T) {
	t.Setenv("PATH", "")
	ts := &linuxTrustStore{}
	err := ts.Install("/tmp/ingress-ca.crt", "minikube")
	if err == nil {
		t.Fatalf("expected error when certutil is missing from PATH")
	}
	for _, want := range []string{"libnss3-tools", "nss-tools", "pacman -S nss", "/tmp/ingress-ca.crt"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected error to contain %q, got:\n%s", want, err.Error())
		}
	}
}
