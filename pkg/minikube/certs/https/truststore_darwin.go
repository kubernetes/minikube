//go:build darwin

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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"k8s.io/client-go/util/homedir"
	"k8s.io/klog/v2"
)

type darwinTrustStore struct{}

func newTrustStore() TrustStore {
	return &darwinTrustStore{}
}

func (s *darwinTrustStore) getKeychainPath() string {
	loginDb := filepath.Join(homedir.HomeDir(), "Library", "Keychains", "login.keychain-db")
	if _, err := os.Stat(loginDb); err == nil {
		return loginDb
	}
	return filepath.Join(homedir.HomeDir(), "Library", "Keychains", "login.keychain")
}

func (s *darwinTrustStore) IsInstalled(caCertPath string, profile string) bool {
	securityPath, err := exec.LookPath("security")
	if err != nil {
		return false
	}
	sha1Hex, err := CACertSHA1Hex(caCertPath)
	if err != nil {
		return false
	}
	keychain := s.getKeychainPath()
	// Match exact SHA-1 hash from `find-certificate -a -Z` to avoid substring CN collisions
	// between profiles like "minikube" and "minikube-2".
	out, err := exec.Command(securityPath, "find-certificate", "-a", "-Z", "-c", CAName(profile), keychain).Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToUpper(string(out)), sha1Hex)
}

func (s *darwinTrustStore) Install(caCertPath string, profile string) error {
	securityPath, err := exec.LookPath("security")
	if err != nil {
		return fmt.Errorf("security CLI tool not found: %w", err)
	}

	keychain := s.getKeychainPath()
	caName := CAName(profile)

	// Remove matching cert by exact SHA-1 hash if already present.
	if sha1Hex, err := CACertSHA1Hex(caCertPath); err == nil {
		_ = exec.Command(securityPath, "delete-certificate", "-Z", sha1Hex, keychain).Run()
	}

	// Add to login keychain as user-level trusted root (no -d, so root/admin is not required)
	cmd := exec.Command(securityPath, "add-trusted-cert", "-r", "trustRoot", "-k", keychain, caCertPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to add CA to macOS keychain: %s: %w", string(out), err)
	}

	klog.Infof("Successfully installed CA %q into macOS Login Keychain", caName)
	return nil
}

func (s *darwinTrustStore) Remove(caCertPath string, profile string) error {
	securityPath, err := exec.LookPath("security")
	if err != nil {
		return nil
	}

	keychain := s.getKeychainPath()
	caName := CAName(profile)

	sha1Hex, err := CACertSHA1Hex(caCertPath)
	if err != nil {
		// Without the on-disk CA cert we cannot safely delete by hash without risking
		// substring CN collisions with other profiles.
		klog.V(2).Infof("Skipping macOS keychain removal for %q: %v", caName, err)
		return nil
	}

	if !s.IsInstalled(caCertPath, profile) {
		return nil
	}

	cmd := exec.Command(securityPath, "delete-certificate", "-Z", sha1Hex, keychain)
	if out, err := cmd.CombinedOutput(); err != nil {
		klog.Warningf("Failed to remove CA %q from macOS keychain: %s", caName, string(out))
	} else {
		klog.Infof("Successfully removed CA %q from macOS Login Keychain", caName)
	}
	return nil
}
