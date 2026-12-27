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
	"context"
	"net"
	"os"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

type fakeTrustStore struct {
	installedSHA map[string]string
	installCalls int
	removeCalls  int
	installErr   error
	removeErr    error
}

func newFakeTrustStore() *fakeTrustStore {
	return &fakeTrustStore{
		installedSHA: make(map[string]string),
	}
}

func (f *fakeTrustStore) Install(caCertPath string, profile string) error {
	f.installCalls++
	if f.installErr != nil {
		return f.installErr
	}
	sha, err := CACertSHA1Hex(caCertPath)
	if err != nil {
		return err
	}
	f.installedSHA[profile] = sha
	return nil
}

func (f *fakeTrustStore) Remove(caCertPath string, profile string) error {
	f.removeCalls++
	if f.removeErr != nil {
		return f.removeErr
	}
	if sha, err := CACertSHA1Hex(caCertPath); err == nil {
		if f.installedSHA[profile] == sha {
			delete(f.installedSHA, profile)
		}
		return nil
	}
	delete(f.installedSHA, profile)
	return nil
}

func (f *fakeTrustStore) IsInstalled(caCertPath string, profile string) bool {
	sha, err := CACertSHA1Hex(caCertPath)
	if err != nil {
		return false
	}
	return f.installedSHA[profile] == sha
}

func TestSetupHTTPSAndCleanup(t *testing.T) {
	t.Setenv("MINIKUBE_HOME", t.TempDir())

	profile := "test-https-profile"
	caPath := CACertPath(profile)
	ip1 := net.ParseIP("192.168.49.2")
	ip2 := net.ParseIP("192.168.49.3")

	client := fake.NewClientset()
	ts := newFakeTrustStore()

	// Step 1: Initial setup generates certs, installs CA, creates secret.
	if err := setupHTTPS(profile, ip1, client, ts); err != nil {
		t.Fatalf("setupHTTPS failed: %v", err)
	}
	if !CertificatesExist(profile) {
		t.Errorf("expected certificate files to exist on disk for profile %s", profile)
	}
	if !IsCertValidForIP(profile, ip1) {
		t.Errorf("expected cert to be valid for IP %s", ip1)
	}
	if IsCertValidForIP(profile, ip2) {
		t.Errorf("expected cert NOT to be valid for IP %s yet", ip2)
	}
	if !ts.IsInstalled(caPath, profile) || ts.installCalls != 1 {
		t.Errorf("expected CA to be installed once, installed=%v calls=%d", ts.IsInstalled(caPath, profile), ts.installCalls)
	}

	secret, err := client.CoreV1().Secrets(SecretNamespace).Get(context.Background(), SecretName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("failed to retrieve TLS secret from cluster: %v", err)
	}
	if secret.Type != corev1.SecretTypeTLS {
		t.Errorf("expected secret type %v, got %v", corev1.SecretTypeTLS, secret.Type)
	}
	if len(secret.Data[corev1.TLSCertKey]) == 0 || len(secret.Data[corev1.TLSPrivateKeyKey]) == 0 {
		t.Errorf("secret data tls.crt or tls.key is empty")
	}

	// Step 2: Idempotent setup with same IP skips cert regeneration AND trust store reinstall.
	caStat1, _ := os.Stat(caPath)
	if err := setupHTTPS(profile, ip1, client, ts); err != nil {
		t.Fatalf("setupHTTPS second call failed: %v", err)
	}
	caStat2, _ := os.Stat(caPath)
	if caStat1.ModTime() != caStat2.ModTime() {
		t.Errorf("expected certificate files to be preserved on identical IP call")
	}
	if ts.installCalls != 1 {
		t.Errorf("expected trust store Install NOT to be called again when already installed, got %d calls", ts.installCalls)
	}

	// Step 3: If CA was manually removed or replaced in trust store, setup recovers without regenerating certs.
	ts.installedSHA[profile] = "STALE_HASH"
	if err := setupHTTPS(profile, ip1, client, ts); err != nil {
		t.Fatalf("setupHTTPS recovery call failed: %v", err)
	}
	if !ts.IsInstalled(caPath, profile) || ts.installCalls != 2 {
		t.Errorf("expected trust store Install to recover mismatched CA, installed=%v calls=%d", ts.IsInstalled(caPath, profile), ts.installCalls)
	}
	caStat3, _ := os.Stat(caPath)
	if caStat1.ModTime() != caStat3.ModTime() {
		t.Errorf("expected existing certs to be reused during trust store recovery")
	}

	// Step 4: Setup with new IP regenerates certs and reinstalls CA.
	if err := setupHTTPS(profile, ip2, client, ts); err != nil {
		t.Fatalf("setupHTTPS with new IP failed: %v", err)
	}
	if !IsCertValidForIP(profile, ip2) {
		t.Errorf("expected regenerated cert to be valid for new IP %s", ip2)
	}
	if ts.installCalls != 3 {
		t.Errorf("expected trust store Install to run on IP change, got %d calls", ts.installCalls)
	}

	// Step 5: Cleanup removes CA from trust store.
	if err := cleanupHTTPS(profile, ts); err != nil {
		t.Fatalf("cleanupHTTPS failed: %v", err)
	}
	if ts.IsInstalled(caPath, profile) {
		t.Errorf("expected CA to be removed from trust store after cleanupHTTPS")
	}
}

func TestDisableHTTPS(t *testing.T) {
	t.Setenv("MINIKUBE_HOME", t.TempDir())

	profile := "toggle-https-profile"
	ip := net.ParseIP("192.168.49.2")
	client := fake.NewClientset()
	ts := newFakeTrustStore()

	if err := setupHTTPS(profile, ip, client, ts); err != nil {
		t.Fatalf("setupHTTPS failed: %v", err)
	}

	if err := disableHTTPS(profile, client, ts); err != nil {
		t.Fatalf("disableHTTPS failed: %v", err)
	}

	if CertificatesExist(profile) {
		t.Errorf("expected certificate files to be removed after disableHTTPS")
	}
	if len(ts.installedSHA) != 0 {
		t.Errorf("expected trust store to be empty after disableHTTPS, got %v", ts.installedSHA)
	}
	_, err := client.CoreV1().Secrets(SecretNamespace).Get(context.Background(), SecretName, metav1.GetOptions{})
	if !apierrors.IsNotFound(err) {
		t.Errorf("expected minikube-tls secret to be deleted, got err=%v", err)
	}
}
