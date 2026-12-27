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
	"bytes"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"k8s.io/client-go/util/homedir"
	"k8s.io/klog/v2"
)

type linuxTrustStore struct{}

func newTrustStore() TrustStore {
	return &linuxTrustStore{}
}

func (s *linuxTrustStore) getNSSDBDir() string {
	return filepath.Join(homedir.HomeDir(), ".pki", "nssdb")
}

// firefoxNSSDBDirs discovers existing Firefox profile directories containing cert9.db
// across native packages (including XDG ~/.config/mozilla), Ubuntu Snap, and Flatpak installations.
func (s *linuxTrustStore) firefoxNSSDBDirs() []string {
	home := homedir.HomeDir()
	patterns := []string{
		filepath.Join(home, ".mozilla", "firefox", "*"),
		filepath.Join(home, ".config", "mozilla", "firefox", "*"),
		filepath.Join(home, "snap", "firefox", "common", ".mozilla", "firefox", "*"),
		filepath.Join(home, ".var", "app", "org.mozilla.firefox", ".mozilla", "firefox", "*"),
	}

	var dirs []string
	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		for _, m := range matches {
			if st, err := os.Stat(filepath.Join(m, "cert9.db")); err == nil && !st.IsDir() {
				dirs = append(dirs, m)
			}
		}
	}
	return dirs
}

func (s *linuxTrustStore) ensureNSSDB(certutilPath string) error {
	dbDir := s.getNSSDBDir()
	if err := os.MkdirAll(dbDir, 0700); err != nil {
		return fmt.Errorf("failed to create NSS DB directory %s: %w", dbDir, err)
	}

	certDB := filepath.Join(dbDir, "cert9.db")
	if _, err := os.Stat(certDB); os.IsNotExist(err) {
		// Initialize empty NSS DB without password
		dbPath := fmt.Sprintf("sql:%s", dbDir)
		cmd := exec.Command(certutilPath, "-d", dbPath, "-N", "--empty-password")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("failed to initialize NSS database at %s: %s: %w", dbDir, string(out), err)
		}
	}
	return nil
}

func certMatchesInNSSDB(certutilPath, dbDir, caName string, wantDER []byte) bool {
	dbPath := fmt.Sprintf("sql:%s", dbDir)
	out, err := exec.Command(certutilPath, "-d", dbPath, "-L", "-a", "-n", caName).Output()
	if err != nil {
		return false
	}
	block, _ := pem.Decode(out)
	if block == nil {
		return false
	}
	return bytes.Equal(block.Bytes, wantDER)
}

func (s *linuxTrustStore) IsInstalled(caCertPath string, profile string) bool {
	certutilPath, err := exec.LookPath("certutil")
	if err != nil {
		return false
	}
	wantDER, err := certDER(caCertPath)
	if err != nil {
		return false
	}
	caName := CAName(profile)

	if !certMatchesInNSSDB(certutilPath, s.getNSSDBDir(), caName, wantDER) {
		return false
	}
	for _, ffDir := range s.firefoxNSSDBDirs() {
		if !certMatchesInNSSDB(certutilPath, ffDir, caName, wantDER) {
			return false
		}
	}
	return true
}

func installInNSSDB(certutilPath, dbDir, caName, caCertPath string) error {
	dbPath := fmt.Sprintf("sql:%s", dbDir)
	// Remove existing cert with the same nickname if any
	_ = exec.Command(certutilPath, "-d", dbPath, "-D", "-n", caName).Run()

	// Add cert to NSS database trusted only as an SSL/TLS server CA ("C,,")
	cmd := exec.Command(certutilPath, "-d", dbPath, "-A", "-t", "C,,", "-n", caName, "-i", caCertPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to add CA to NSS trust store %s: %s: %w", dbDir, string(out), err)
	}
	return nil
}

func (s *linuxTrustStore) Install(caCertPath string, profile string) error {
	certutilPath, err := exec.LookPath("certutil")
	if err != nil {
		return fmt.Errorf(
			"certutil not found in PATH; install it to automatically trust the CA in browsers:\n"+
				"  - Debian/Ubuntu: sudo apt install libnss3-tools\n"+
				"  - Fedora/RHEL:   sudo dnf install nss-tools\n"+
				"  - Arch Linux:    sudo pacman -S nss\n"+
				"Then re-run 'minikube start --https', or import %s manually in your browser",
			caCertPath,
		)
	}

	if err := s.ensureNSSDB(certutilPath); err != nil {
		return err
	}

	caName := CAName(profile)
	dbDir := s.getNSSDBDir()
	if err := installInNSSDB(certutilPath, dbDir, caName, caCertPath); err != nil {
		return err
	}
	klog.Infof("Successfully installed CA %q into Linux NSS trust store (%s)", caName, dbDir)

	for _, ffDir := range s.firefoxNSSDBDirs() {
		if err := installInNSSDB(certutilPath, ffDir, caName, caCertPath); err != nil {
			klog.Warningf("Failed to install CA %q into Firefox profile %s: %v", caName, ffDir, err)
		} else {
			klog.Infof("Successfully installed CA %q into Firefox profile (%s)", caName, ffDir)
		}
	}
	return nil
}

func removeFromNSSDB(certutilPath, dbDir, caName string) {
	dbPath := fmt.Sprintf("sql:%s", dbDir)
	if exec.Command(certutilPath, "-d", dbPath, "-L", "-n", caName).Run() != nil {
		return
	}
	cmd := exec.Command(certutilPath, "-d", dbPath, "-D", "-n", caName)
	if out, err := cmd.CombinedOutput(); err != nil {
		klog.Warningf("Failed to remove CA %q from NSS trust store %s: %s", caName, dbDir, string(out))
	} else {
		klog.Infof("Successfully removed CA %q from NSS trust store (%s)", caName, dbDir)
	}
}

func (s *linuxTrustStore) Remove(_ string, profile string) error {
	certutilPath, err := exec.LookPath("certutil")
	if err != nil {
		return nil // If certutil is not installed, nothing to remove
	}

	caName := CAName(profile)
	removeFromNSSDB(certutilPath, s.getNSSDBDir(), caName)
	for _, ffDir := range s.firefoxNSSDBDirs() {
		removeFromNSSDB(certutilPath, ffDir, caName)
	}
	return nil
}
