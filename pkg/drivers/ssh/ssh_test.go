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

package ssh

import (
	"net"
	"strconv"
	"testing"

	"k8s.io/minikube/pkg/libmachine/drivers"
	"k8s.io/minikube/pkg/libmachine/state"
	"k8s.io/minikube/pkg/minikube/command"
)

func TestGetStateUnreachable(t *testing.T) {
	d := &Driver{
		BaseDriver: &drivers.BaseDriver{
			IPAddress: "127.0.0.1",
			SSHPort:   1, // unallocated port, should fail to dial
		},
	}

	st, err := d.GetState()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if st != state.Stopped {
		t.Errorf("expected state Stopped, got %s", st)
	}
}

func TestGetStateSSHReachable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on local port: %v", err)
	}
	defer l.Close()

	_, portStr, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatalf("failed to split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("failed to parse port: %v", err)
	}

	tests := []struct {
		name          string
		cmdOutput     map[string]string
		expectedState state.State
	}{
		{
			name: "stopped when apiserver and kubelet are inactive",
			cmdOutput: map[string]string{
				"systemctl --version": "systemd 245",
			},
			expectedState: state.Stopped,
		},
		{
			name: "running when kubelet is active",
			cmdOutput: map[string]string{
				"systemctl --version":                              "systemd 245",
				"sudo systemctl is-active --quiet service kubelet": "active",
			},
			expectedState: state.Running,
		},
		{
			// APIServerStatus returns Paused via freezer state; GetState should
			// report Running without consulting kubelet.
			name: "running when apiserver is up",
			cmdOutput: map[string]string{
				"sudo pgrep -xnf kube-apiserver.*minikube.*":                     "1234",
				`sudo egrep ^[0-9]+:freezer: /proc/1234/cgroup`:                  "12:freezer:/kubepods/podtest",
				"sudo cat /sys/fs/cgroup/freezer/kubepods/podtest/freezer.state": "FROZEN",
			},
			expectedState: state.Running,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runner := command.NewFakeCommandRunner()
			runner.SetCommandToOutput(tc.cmdOutput)

			d := &Driver{
				BaseDriver: &drivers.BaseDriver{
					MachineName: "test-ssh",
					IPAddress:   "127.0.0.1",
					SSHPort:     port,
				},
				exec: runner,
			}

			st, err := d.GetState()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if st != tc.expectedState {
				t.Errorf("expected state %s, got %s", tc.expectedState, st)
			}
		})
	}
}
