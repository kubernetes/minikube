/*
Copyright 2016 The Kubernetes Authors All rights reserved.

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
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"k8s.io/minikube/pkg/libmachine/drivers/plugin/localbinary"

	"k8s.io/minikube/pkg/minikube/driver"
	_ "k8s.io/minikube/pkg/minikube/registry/drvs/virtualbox"
	"k8s.io/minikube/pkg/minikube/run"
	testutil "k8s.io/minikube/pkg/minikube/tests"
)

const vboxConfig = `
{
        "IPAddress": "192.168.59.101",
        "MachineName": "minikube",
        "SSHUser": "docker",
        "SSHPort": 33627,
        "SSHKeyPath": "/home/sundarp/.minikube/machines/minikube/id_rsa",
        "StorePath": "/home/sundarp/.minikube",
        "SwarmMaster": false,
        "SwarmHost": "",
        "SwarmDiscovery": "",
        "VBoxManager": {},
        "HostInterfaces": {},
        "CPU": 4,
        "Memory": 16384,
        "DiskSize": 20000,
        "NatNicType": "82540EM",
        "Boot2DockerURL": "file:///home/sundarp/.minikube/cache/iso/minikube-v1.0.6.iso",
        "Boot2DockerImportVM": "",
        "HostDNSResolver": false,
        "HostOnlyCIDR": "192.168.59.1/24",
        "HostOnlyNicType": "82540EM",
        "HostOnlyPromiscMode": "deny",
        "UIType": "headless",
        "HostOnlyNoDHCP": false,
        "NoShare": false,
        "DNSProxy": true,
        "NoVTXCheck": false
}
`

func TestLocalClientNewHost(t *testing.T) {
	c, err := NewAPIClient(&run.CommandOptions{})
	if err != nil {
		t.Fatal(err)
	}

	var tests = []struct {
		description string
		driver      string
		rawDriver   []byte
		err         bool
	}{
		{
			description: "host vbox correct",
			driver:      driver.VirtualBox,
			rawDriver:   []byte(vboxConfig),
		},
		{
			description: "host vbox incorrect",
			driver:      driver.VirtualBox,
			rawDriver:   []byte("?"),
			err:         true,
		},
	}

	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			t.Parallel()
			host, err := c.NewHost(test.driver, test.rawDriver)
			// A few sanity checks that we can do on the host
			if host != nil {
				if host.DriverName != test.driver {
					t.Errorf("Host driver name is not correct.  Expected: %s, got: %s", test.driver, host.DriverName)
				}
				if host.Name != host.Driver.GetMachineName() {
					t.Errorf("Host name is not correct.  Expected :%s, got: %s", host.Driver.GetMachineName(), host.Name)
				}
			}
			if err != nil && !test.err {
				t.Errorf("Unexpected error: %v", err)
			}
			if err == nil && test.err {
				t.Errorf("No error returned, but expected err")
			}
		})
	}
}

func TestRunNotDriver(t *testing.T) {
	testutil.MakeTempDir(t)
	StartDriver(&run.CommandOptions{})
	if !localbinary.CurrentBinaryIsDockerMachine {
		t.Fatal("CurrentBinaryIsDockerMachine not set. This will break driver initialization.")
	}
}

func TestRunDriver(t *testing.T) {
	if os.Getenv("MINIKUBE_TEST_DRIVER_HELPER") == "exit-2" {
		os.Exit(2)
	}
	if os.Getenv("MINIKUBE_TEST_DRIVER_HELPER") == "1" {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			os.Exit(42)
		}()
		StartDriver(&run.CommandOptions{})
		os.Exit(2)
	}
	// This test is a bit complicated. It verifies that when the root command is
	// called with the proper environment variables, we setup the libmachine driver.
	testutil.MakeTempDir(t)

	t.Setenv(localbinary.PluginEnvKey, localbinary.PluginEnvVal)
	t.Setenv(localbinary.PluginEnvDriverName, driver.VirtualBox)

	t.Setenv("MINIKUBE_TEST_DRIVER_HELPER", "1")
	cmd := exec.Command(os.Args[0], "-test.run=^TestRunDriver$")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := stopTestDriver(cmd, stdin); err != nil {
			t.Error(err)
		}
	})
	type addressResult struct {
		address string
		err     error
	}
	result := make(chan addressResult, 1)
	go func() {
		address, err := bufio.NewReader(stdout).ReadString('\n')
		result <- addressResult{address: address, err: err}
	}()
	var addr string
	select {
	case r := <-result:
		if r.err != nil {
			t.Fatalf("read driver address: %v", r.err)
		}
		addr = strings.TrimSpace(r.address)
	case <-time.After(5 * time.Second):
		_ = stdout.Close()
		<-result
		t.Fatal("timed out waiting for driver address")
	}
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatalf("driver not listening: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Errorf("close driver connection: %v", err)
	}
}

// stopTestDriver asks the helper to exit with a distinctive status. If Kill
// is rejected, Wait cannot be guaranteed to finish and the process may remain.
func stopTestDriver(cmd *exec.Cmd, stdin io.WriteCloser) error {
	closeErr := stdin.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if closeErr != nil {
			return fmt.Errorf("close driver stdin: %w (wait: %v)", closeErr, err)
		}
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 42 {
			return nil
		}
		return fmt.Errorf("unexpected driver exit: %v", err)
	case <-time.After(5 * time.Second):
		killErr := cmd.Process.Kill()
		select {
		case waitErr := <-done:
			return fmt.Errorf("driver shutdown timed out; close: %v; kill: %v; wait: %v", closeErr, killErr, waitErr)
		case <-time.After(5 * time.Second):
			return fmt.Errorf("driver shutdown timed out; close: %v; kill: %v; wait still pending for pid %d", closeErr, killErr, cmd.Process.Pid)
		}
	}
}

func TestStopTestDriverReportsUnexpectedExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRunDriver$")
	cmd.Env = append(os.Environ(), "MINIKUBE_TEST_DRIVER_HELPER=exit-2")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// EOF establishes that the helper has closed stdout before cleanup.
	readDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, stdout)
		readDone <- err
	}()
	timedOut := false
	select {
	case err := <-readDone:
		if err != nil {
			t.Errorf("read helper output: %v", err)
		}
	case <-ctx.Done():
		timedOut = true
		_ = stdout.Close()
	}
	err = stopTestDriver(cmd, stdin)
	if timedOut || ctx.Err() != nil {
		t.Fatalf("timed out waiting for helper; cleanup: %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "exit status 2") {
		t.Fatalf("stopTestDriver() = %v, want unexpected exit status 2", err)
	}
}
