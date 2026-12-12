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

package machine

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"k8s.io/minikube/pkg/libmachine/drivers"
	"k8s.io/minikube/pkg/libmachine/host"
	"k8s.io/minikube/pkg/minikube/driver"
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/tests"
)

func TestWriteSSHConfigForSSHDriver(t *testing.T) {
	for _, tc := range []struct {
		name    string
		keyPath string
		wantKey bool
	}{
		{name: "with key", keyPath: filepath.Join(t.TempDir(), "ssh-key"), wantKey: true},
		{name: "without key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(localpath.MinikubeHome, t.TempDir())
			name := "minikube-ssh"
			d := &tests.MockDriver{BaseDriver: drivers.BaseDriver{SSHUser: "user", SSHKeyPath: tc.keyPath}, Port: 10022}
			h := &host.Host{Name: name, DriverName: driver.SSH, Driver: d}
			if err := WriteSSHConfig(h); err != nil {
				t.Fatal(err)
			}

			path := filepath.Join(localpath.MachinePath(name), "ssh.config")
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range []string{"Host " + name + "\n", "HostName \"localhost\"\n", "User \"user\"\n", "Port 10022\n"} {
				if !strings.Contains(string(got), entry) {
					t.Errorf("ssh.config lacks %q: %q", entry, got)
				}
			}
			if tc.wantKey {
				if !strings.Contains(string(got), "IdentityFile ") || !strings.Contains(string(got), "IdentitiesOnly yes\n") {
					t.Errorf("ssh.config lacks configured SSH identity: %q", got)
				}
			} else if strings.Contains(string(got), "IdentityFile ") || strings.Contains(string(got), "IdentitiesOnly ") {
				t.Errorf("ssh.config should leave identity selection to OpenSSH defaults: %q", got)
			}
		})
	}
}

func TestWriteSSHConfigOmitsBareMetalDrivers(t *testing.T) {
	for _, driverName := range []string{driver.None, driver.Mock} {
		t.Run(driverName, func(t *testing.T) {
			t.Setenv(localpath.MinikubeHome, t.TempDir())
			name := "minikube-" + driverName
			h := &host.Host{Name: name, DriverName: driverName, Driver: &tests.MockDriver{Port: 10022}}
			if err := WriteSSHConfig(h); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(localpath.MachinePath(name), "ssh.config")
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("ssh.config should not exist for %q, stat error: %v", driverName, err)
			}
		})
	}
}

func TestWriteSSHConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.config")
	d := &tests.MockDriver{BaseDriver: drivers.BaseDriver{SSHUser: "docker", SSHKeyPath: filepath.Join(t.TempDir(), "key % name")}, Port: 10022}
	if err := writeSSHConfig(path, "minikube-m02", d); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := sshConfigHeader + "Host minikube-m02\n    HostName \"localhost\"\n    User \"docker\"\n    Port 10022\n    IdentityFile \"" + strings.ReplaceAll(filepath.ToSlash(d.SSHKeyPath), "%", "%%") + "\"\n    IdentitiesOnly yes\n"
	if string(got) != want {
		t.Fatalf("ssh.config = %q, want %q", got, want)
	}

	// A restart can allocate a new forwarded port.
	d.Port = 10023
	if err := writeSSHConfig(path, "minikube-m02", d); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "Port 10023\n") || strings.Contains(string(got), "Port 10022\n") {
		t.Fatalf("SSH port was not refreshed: %q", got)
	}
	if _, err := exec.LookPath("ssh"); err == nil {
		output, err := exec.Command("ssh", "-G", "-F", path, "minikube-m02").Output()
		if err != nil {
			t.Fatalf("OpenSSH cannot parse generated config: %v", err)
		}
		parsed := strings.ReplaceAll(string(output), "\r\n", "\n")
		for _, entry := range []string{"hostname localhost\n", "user docker\n", "port 10023\n", "identitiesonly yes\n"} {
			if !strings.Contains(parsed, entry) {
				t.Errorf("OpenSSH output lacks %q", entry)
			}
		}
		if strings.Contains(parsed, "hostkeyalias ") {
			t.Error("generated config must use OpenSSH's default host key lookup")
		}
	}

	d.HostError = true
	if err := writeSSHConfig(path, "minikube-m02", d); err == nil {
		t.Fatal("expected hostname error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("stale SSH config remains after failed refresh: %v", err)
	}
}

func TestWriteSSHConfigRejectsExpandableIdentityFile(t *testing.T) {
	t.Setenv("MINIKUBE_TEST_SSH_IDENTITY", filepath.Join(t.TempDir(), "expanded-key"))
	for _, keyPath := range []string{
		filepath.Join(t.TempDir(), "key ${MINIKUBE_TEST_SSH_IDENTITY}"),
		"~/key",
		"~user/key",
		"none",
		"None",
		"NONE",
	} {
		t.Run(keyPath, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ssh.config")
			d := &tests.MockDriver{BaseDriver: drivers.BaseDriver{SSHUser: "docker", SSHKeyPath: keyPath}, Port: 10022}
			if err := writeSSHConfig(path, "minikube", d); err == nil {
				t.Fatalf("expected unsupported IdentityFile value %q to be rejected", keyPath)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("ssh.config should not be written for unsupported IdentityFile value %q: %v", keyPath, err)
			}
		})
	}
}

func TestWriteSSHConfigRejectsExpandableSSHUser(t *testing.T) {
	t.Setenv("MINIKUBE_TEST_SSH_USER", "expanded-user")
	path := filepath.Join(t.TempDir(), "ssh.config")
	d := &tests.MockDriver{BaseDriver: drivers.BaseDriver{SSHUser: "${MINIKUBE_TEST_SSH_USER}"}, Port: 10022}
	if err := writeSSHConfig(path, "minikube", d); err == nil {
		t.Fatal("expected environment-variable username to be rejected")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("ssh.config should not be written for an expandable username: %v", err)
	}
}

func TestWriteSSHConfigPreservesUnmanagedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.config")
	const original = "Host personal\n    HostName example.com\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	d := &tests.MockDriver{Port: 22}
	if err := writeSSHConfig(path, "minikube", d); err == nil {
		t.Fatal("expected unmanaged file error")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("unmanaged SSH config changed: %q", got)
	}
}

func TestInvalidateSSHConfig(t *testing.T) {
	for _, tc := range []struct {
		name       string
		content    string
		wantRemove bool
	}{
		{name: "generated", content: sshConfigHeader + "Host minikube\n", wantRemove: true},
		{name: "unmanaged", content: "Host personal\n    HostName example.com\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(localpath.MinikubeHome, t.TempDir())
			const machineName = "minikube"
			path := filepath.Join(localpath.MachinePath(machineName), "ssh.config")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			if err := invalidateSSHConfig(machineName); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if tc.wantRemove {
				if !os.IsNotExist(err) {
					t.Fatalf("generated config should be removed, read error: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.content {
				t.Fatalf("unmanaged config changed: %q", got)
			}
		})
	}
}

func TestQuoteSSHConfigValue(t *testing.T) {
	got, err := quoteSSHConfigValue("a b%\\\"c")
	if err != nil {
		t.Fatal(err)
	}
	if want := "\"a b%%\\\\\\\"c\""; got != want {
		t.Fatalf("quoted value = %q, want %q", got, want)
	}
	for _, value := range []string{"", "a\nb", "a\rb", "a\x00b"} {
		if _, err := quoteSSHConfigValue(value); err == nil {
			t.Errorf("expected invalid value %q to fail", value)
		}
	}
}

func TestSSHConfigRejectsNonRegularFiles(t *testing.T) {
	for _, kind := range []string{"directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv(localpath.MinikubeHome, t.TempDir())
			path := filepath.Join(localpath.MachinePath("minikube"), "ssh.config")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "target")
			if err := os.WriteFile(target, []byte(sshConfigHeader), 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "directory" {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink(target, path); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("creating symlinks requires Windows privileges: %v", err)
				}
				t.Fatal(err)
			}
			if err := writeSSHConfig(path, "minikube", &tests.MockDriver{Port: 22}); err == nil {
				t.Fatal("expected non-regular file to be rejected")
			}
			if err := invalidateSSHConfig("minikube"); err == nil {
				t.Fatal("expected non-regular file to be rejected during invalidation")
			}
			if got, err := os.ReadFile(target); err != nil || string(got) != sshConfigHeader {
				t.Fatalf("target changed: %q, %v", got, err)
			}
		})
	}
}

func TestSSHConfigPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file permissions are controlled by ACLs")
	}
	path := filepath.Join(t.TempDir(), "ssh.config")
	d := &tests.MockDriver{BaseDriver: drivers.BaseDriver{SSHUser: "docker"}, Port: 22}
	if err := writeSSHConfig(path, "minikube", d); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("SSH config permissions = %o, want 600", got)
	}
}

func TestSSHConfigDetectsConcurrentReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.config")
	if err := os.WriteFile(path, []byte(sshConfigHeader), 0600); err != nil {
		t.Fatal(err)
	}
	before, managed, err := inspectSSHConfig(path)
	if err != nil || !managed {
		t.Fatalf("inspect managed file: %t, %v", managed, err)
	}
	replaced := make(chan error, 1)
	go func() {
		if err := os.Rename(path, path+".old"); err != nil {
			replaced <- err
			return
		}
		replaced <- os.WriteFile(path, []byte("Host personal\n"), 0600)
	}()
	if err := <-replaced; err != nil {
		t.Fatal(err)
	}
	if err := checkSSHConfigUnchanged(path, before); err == nil {
		t.Fatal("replacement was not detected")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "Host personal\n" {
		t.Fatalf("replacement was changed: %q, %v", got, err)
	}
}

func TestSSHConfigDetectsInPlaceChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.config")
	if err := os.WriteFile(path, []byte(sshConfigHeader), 0600); err != nil {
		t.Fatal(err)
	}
	before, managed, err := inspectSSHConfig(path)
	if err != nil || !managed {
		t.Fatalf("inspect managed file: %t, %v", managed, err)
	}
	if err := os.WriteFile(path, []byte(sshConfigHeader+"Host personal\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkSSHConfigUnchanged(path, before); err == nil {
		t.Fatal("in-place modification was not detected")
	}
}
