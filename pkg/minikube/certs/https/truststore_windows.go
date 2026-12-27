//go:build windows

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
	"os/exec"

	"k8s.io/klog/v2"
)

type windowsTrustStore struct{}

func newTrustStore() TrustStore {
	return &windowsTrustStore{}
}

func (s *windowsTrustStore) certutilPath() string {
	if p, err := exec.LookPath("certutil.exe"); err == nil {
		return p
	}
	return "certutil.exe"
}

func (s *windowsTrustStore) IsInstalled(caCertPath string, _ string) bool {
	sha1Hex, err := CACertSHA1Hex(caCertPath)
	if err != nil {
		return false
	}
	return exec.Command(s.certutilPath(), "-user", "-verifystore", "Root", sha1Hex).Run() == nil
}

func (s *windowsTrustStore) Install(caCertPath string, profile string) error {
	certutil := s.certutilPath()
	caName := CAName(profile)

	// Delete matching cert by exact SHA-1 thumbprint if already present.
	if sha1Hex, err := CACertSHA1Hex(caCertPath); err == nil {
		_ = exec.Command(certutil, "-user", "-delstore", "Root", sha1Hex).Run()
	}

	// Add to current user Root store (no Administrator privileges required).
	cmd := exec.Command(certutil, "-user", "-addstore", "Root", caCertPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to add CA to Windows user certificate store: %s: %w", string(out), err)
	}

	klog.Infof("Successfully installed CA %q into Windows user certificate store", caName)
	return nil
}

func (s *windowsTrustStore) Remove(caCertPath string, profile string) error {
	sha1Hex, err := CACertSHA1Hex(caCertPath)
	if err != nil {
		klog.V(2).Infof("Skipping Windows trust store removal for %q: %v", CAName(profile), err)
		return nil
	}
	if !s.IsInstalled(caCertPath, profile) {
		return nil
	}

	cmd := exec.Command(s.certutilPath(), "-user", "-delstore", "Root", sha1Hex)
	if out, err := cmd.CombinedOutput(); err != nil {
		klog.Warningf("Failed to remove CA %q from Windows user certificate store: %s", CAName(profile), string(out))
	} else {
		klog.Infof("Successfully removed CA %q from Windows user certificate store", CAName(profile))
	}
	return nil
}
