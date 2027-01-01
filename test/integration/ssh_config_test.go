//go:build integration

/*
Copyright 2026 The Kubernetes Authors.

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

package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/localpath"
)

// TestDockerSSHConfig checks SSH and SCP on two nodes and verifies that restarting
// the cluster replaces edited SSH configs with the current Docker ports.
func TestDockerSSHConfig(t *testing.T) {
	MaybeSkipDockerRuntime(t)
	if !DockerDriver() {
		t.Skip("SSH config test requires the Docker driver")
	}
	sshBinary, err := exec.LookPath("ssh")
	if err != nil {
		t.Skipf("OpenSSH client is unavailable: %v", err)
	}
	scpBinary, err := exec.LookPath("scp")
	if err != nil {
		t.Skipf("OpenSSH scp client is unavailable: %v", err)
	}

	profile := UniqueProfileName("ssh-config")
	ctx, cancel := context.WithTimeout(context.Background(), Minutes(30))
	defer CleanupWithLogs(t, profile, cancel)

	startArgs := append([]string{"start", "-p", profile, "--nodes=2", "--memory=3072"}, StartArgs()...)
	if rr, err := Run(t, exec.CommandContext(ctx, Target(), startArgs...)); err != nil {
		t.Fatalf("start two-node cluster: %v; output: %s", err, rr.Output())
	}

	// This local test fixture gets each node's actual public host key directly
	// from its Docker container. It is isolated from the user's known_hosts.
	knownHosts := filepath.ToSlash(filepath.Join(t.TempDir(), "known_hosts"))
	wrongKnownHosts := filepath.ToSlash(filepath.Join(t.TempDir(), "known_hosts"))
	wrongKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, err := ssh.NewPublicKey(wrongKey)
	if err != nil {
		t.Fatal(err)
	}
	checkNodes := func(stage string) {
		t.Helper()
		p, err := config.LoadProfile(profile)
		if err != nil {
			t.Fatalf("%s: load profile: %v", stage, err)
		}
		if len(p.Config.Nodes) != 2 {
			t.Fatalf("%s: expected two nodes, got %d", stage, len(p.Config.Nodes))
		}
		var hostKeys []string
		var wrongHostKeys []string
		for _, n := range p.Config.Nodes {
			name := config.MachineName(*p.Config, n)
			sshConfig := filepath.Join(localpath.MachinePath(name), "ssh.config")
			if _, err := os.Stat(sshConfig); err != nil {
				t.Fatalf("%s: SSH config for %s: %v", stage, name, err)
			}
			rr, err := Run(t, exec.CommandContext(ctx, sshBinary, "-F", filepath.ToSlash(sshConfig), "-G", name))
			if err != nil {
				t.Fatalf("%s: resolve SSH config for %s: %v; output: %s", stage, name, err, rr.Output())
			}
			var hostname, port string
			for _, line := range strings.Split(rr.Stdout.String(), "\n") {
				fields := strings.Fields(line)
				if len(fields) != 2 {
					continue
				}
				switch fields[0] {
				case "hostname":
					hostname = fields[1]
				case "port":
					port = fields[1]
				}
			}
			if hostname == "" || port == "" {
				t.Fatalf("%s: missing hostname or port in SSH config for %s", stage, name)
			}
			if _, err := strconv.Atoi(port); err != nil {
				t.Fatalf("%s: invalid SSH port for %s: %q", stage, name, port)
			}
			rr, err = Run(t, exec.CommandContext(ctx, "docker", "port", name, "22/tcp"))
			if err != nil {
				t.Fatalf("%s: inspect published SSH port for %s: %v; output: %s", stage, name, err, rr.Output())
			}
			published := false
			for _, address := range strings.Fields(rr.Stdout.String()) {
				_, publishedPort, err := net.SplitHostPort(address)
				if err == nil && publishedPort == port {
					published = true
					break
				}
			}
			if !published {
				t.Fatalf("%s: SSH port %s for %s does not match Docker's published port: %s", stage, port, name, rr.Stdout.String())
			}
			rr, err = Run(t, exec.CommandContext(ctx, "docker", "exec", name, "cat", "/etc/ssh/ssh_host_ed25519_key.pub"))
			if err != nil {
				t.Fatalf("%s: read public host key of %s: %v; output: %s", stage, name, err, rr.Output())
			}
			parts := strings.Fields(rr.Stdout.String())
			if len(parts) < 2 || parts[0] != "ssh-ed25519" {
				t.Fatalf("%s: unexpected public host key for %s: %q", stage, name, rr.Stdout.String())
			}
			hostKeys = append(hostKeys, fmt.Sprintf("%s %s %s", knownHostsName(hostname, port), parts[0], parts[1]))
			wrongHostKeys = append(wrongHostKeys, knownHostsName(hostname, port)+" "+strings.TrimSpace(string(ssh.MarshalAuthorizedKey(publicKey))))
		}
		if err := os.WriteFile(knownHosts, []byte(strings.Join(hostKeys, "\n")+"\n"), 0600); err != nil {
			t.Fatalf("%s: write temporary known_hosts: %v", stage, err)
		}
		if err := os.WriteFile(wrongKnownHosts, []byte(strings.Join(wrongHostKeys, "\n")+"\n"), 0600); err != nil {
			t.Fatalf("%s: write incorrect host keys: %v", stage, err)
		}
		for _, n := range p.Config.Nodes {
			func() {
				name := config.MachineName(*p.Config, n)
				sshConfig := filepath.Join(localpath.MachinePath(name), "ssh.config")
				if _, err := os.Stat(sshConfig); err != nil {
					t.Fatalf("%s: SSH config for %s: %v", stage, name, err)
				}
				options := []string{
					"-F", filepath.ToSlash(sshConfig),
					"-o", "BatchMode=yes",
					"-o", knownHostsFileOption(knownHosts),
					"-o", "GlobalKnownHostsFile=none",
					"-o", "StrictHostKeyChecking=yes",
				}
				rr, err := Run(t, exec.CommandContext(ctx, sshBinary, append(options, name, "true")...))
				if err != nil {
					t.Fatalf("%s: SSH via generated config for %s: %v; output: %s", stage, name, err, rr.Output())
				}
				wrongOptions := []string{"-F", filepath.ToSlash(sshConfig), "-o", "BatchMode=yes", "-o", knownHostsFileOption(wrongKnownHosts), "-o", "GlobalKnownHostsFile=none", "-o", "StrictHostKeyChecking=yes"}
				wrongResult, wrongErr := Run(t, exec.CommandContext(ctx, sshBinary, append(wrongOptions, name, "true")...))
				if wrongErr == nil || !strings.Contains(wrongResult.Output(), "Host key verification failed") {
					t.Fatalf("%s: SSH did not reject the incorrect host key for %s: %v; output: %s", stage, name, wrongErr, wrongResult.Output())
				}

				rr, err = Run(t, exec.CommandContext(ctx, sshBinary, append(options, name, "mktemp -d /tmp/minikube-ssh-config.XXXXXXXX")...))
				if err != nil {
					t.Fatalf("%s: create remote temporary directory on %s: %v; output: %s", stage, name, err, rr.Output())
				}
				remoteDir := strings.TrimSpace(rr.Stdout.String())
				const remoteDirPrefix = "/tmp/minikube-ssh-config."
				if !strings.HasPrefix(remoteDir, remoteDirPrefix) || len(remoteDir) != len(remoteDirPrefix)+8 || !isASCIIAlphaNumeric(remoteDir[len(remoteDirPrefix):]) {
					t.Fatalf("%s: unexpected remote temporary directory on %s: %q", stage, name, remoteDir)
				}
				defer func() {
					if rr, err := Run(t, exec.CommandContext(ctx, sshBinary, append(options, name, "rm -rf -- "+remoteDir)...)); err != nil {
						t.Errorf("%s: remove remote temporary directory on %s: %v; output: %s", stage, name, err, rr.Output())
					}
				}()

				localDir := t.TempDir()
				payload := []byte("minikube SSH config round trip\x00\n")
				if err := os.WriteFile(filepath.Join(localDir, "payload"), payload, 0600); err != nil {
					t.Fatalf("%s: write local payload: %v", stage, err)
				}
				remoteFile := name + ":" + path.Join(remoteDir, "payload")
				copyOut := exec.CommandContext(ctx, scpBinary, append(options, "payload", remoteFile)...)
				copyOut.Dir = localDir
				if rr, err := Run(t, copyOut); err != nil {
					t.Fatalf("%s: SCP to %s: %v; output: %s", stage, name, err, rr.Output())
				}
				copyBack := exec.CommandContext(ctx, scpBinary, append(options, remoteFile, "roundtrip")...)
				copyBack.Dir = localDir
				if rr, err := Run(t, copyBack); err != nil {
					t.Fatalf("%s: SCP from %s: %v; output: %s", stage, name, err, rr.Output())
				}
				got, err := os.ReadFile(filepath.Join(localDir, "roundtrip"))
				if err != nil {
					t.Fatalf("%s: read round trip payload from %s: %v", stage, name, err)
				}
				if !bytes.Equal(got, payload) {
					t.Errorf("%s: SCP round trip payload differs for %s", stage, name)
				}
			}()
		}
	}
	checkNodes("initial start")

	if rr, err := Run(t, exec.CommandContext(ctx, Target(), "stop", "-p", profile)); err != nil {
		t.Fatalf("stop cluster: %v; output: %s", err, rr.Output())
	}
	p, err := config.LoadProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range p.Config.Nodes {
		name := config.MachineName(*p.Config, n)
		path := filepath.Join(localpath.MachinePath(name), "ssh.config")
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("stopped node %s still has an SSH config: %v", name, err)
		}
		// A restart must replace even a custom file without the generated header.
		if err := os.WriteFile(path, []byte("Host *\n    Port 1\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if rr, err := Run(t, exec.CommandContext(ctx, Target(), append([]string{"start", "-p", profile}, StartArgs()...)...)); err != nil {
		t.Fatalf("restart cluster: %v; output: %s", err, rr.Output())
	}
	checkNodes(fmt.Sprintf("restart of %s", profile))
}

func knownHostsName(hostname, port string) string {
	if port == "22" {
		return hostname
	}
	return fmt.Sprintf("[%s]:%s", hostname, port)
}

// knownHostsFileOption quotes a local path as an OpenSSH option value. OpenSSH
// expands percent tokens in this option, so literal percent signs must be doubled.
func knownHostsFileOption(filename string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(filepath.ToSlash(filename))
	return `UserKnownHostsFile="` + escaped + `"`
}

func isASCIIAlphaNumeric(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !('a' <= r && r <= 'z') && !('A' <= r && r <= 'Z') && !('0' <= r && r <= '9') {
			return false
		}
	}
	return true
}

// TestKnownHostsName checks OpenSSH host names for default and forwarded ports.
func TestKnownHostsName(t *testing.T) {
	tests := []struct {
		hostname string
		port     string
		want     string
	}{
		{"127.0.0.1", "22", "127.0.0.1"},
		{"127.0.0.1", "12345", "[127.0.0.1]:12345"},
		{"::1", "22", "::1"},
		{"::1", "12345", "[::1]:12345"},
	}
	for _, tt := range tests {
		if got := knownHostsName(tt.hostname, tt.port); got != tt.want {
			t.Errorf("knownHostsName(%q, %q) = %q, want %q", tt.hostname, tt.port, got, tt.want)
		}
	}
}

// TestKnownHostsFileOption checks quoting of paths with spaces and percent signs.
func TestKnownHostsFileOption(t *testing.T) {
	filename := filepath.Join("test user", "100%", "known_hosts")
	got := knownHostsFileOption(filename)
	want := `UserKnownHostsFile="` + strings.ReplaceAll(filepath.ToSlash(filename), "%", "%%") + `"`
	if got != want {
		t.Errorf("knownHostsFileOption() = %q, want %q", got, want)
	}
}

// TestIsASCIIAlphaNumeric checks the allowed suffixes of remote temporary directories.
func TestIsASCIIAlphaNumeric(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  bool
	}{
		{"aB012345", true},
		{"", false},
		{"abc-1234", false},
		{"abc\n1234", false},
		{"ábc12345", false},
	} {
		if got := isASCIIAlphaNumeric(tt.value); got != tt.want {
			t.Errorf("isASCIIAlphaNumeric(%q) = %t, want %t", tt.value, got, tt.want)
		}
	}
}
