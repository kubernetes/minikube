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

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"k8s.io/minikube/pkg/libmachine/host"
	"k8s.io/minikube/pkg/libmachine/state"
	"k8s.io/minikube/pkg/minikube/cluster"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/style"
	"k8s.io/minikube/pkg/minikube/tests"
)

func TestPrintProfilesTableNoProfiles(t *testing.T) {
	for _, tc := range []struct {
		name         string
		mkProfileDir bool
	}{
		{name: "no profiles dir", mkProfileDir: false},
		{name: "empty profiles dir", mkProfileDir: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			td := t.TempDir()
			if tc.mkProfileDir {
				if err := os.MkdirAll(filepath.Join(td, ".minikube", "profiles"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv(localpath.MinikubeHome, td)

			old := isLight
			isLight = true
			defer func() { isLight = old }()

			// Must return instead of exiting the process.
			printProfilesTable(nil)
		})
	}
}

func TestProfileStatusNoControlPlane(t *testing.T) {
	p := &config.Profile{
		Name: "p1",
		Config: &config.ClusterConfig{
			Name:             "p1",
			Driver:           "docker",
			APIServerPort:    8443,
			KubernetesConfig: config.KubernetesConfig{APIServerHAVIP: "192.168.49.254"},
			Nodes:            []config.Node{{Name: "m02", IP: "192.168.49.3", Port: 8443, KubernetesVersion: "v1.34.0"}},
		},
	}

	st := profileStatus(p, nil)
	if st.StatusName != "Error" {
		t.Errorf("profileStatus() StatusName = %q, want %q", st.StatusName, "Error")
	}

	old := isDetailed
	isDetailed = true
	defer func() { isDetailed = old }()

	p.Status = st.StatusName
	rows := profilesToTableData([]*config.Profile{p})
	if len(rows) != 1 {
		t.Fatalf("profilesToTableData() returned %d rows, want 1", len(rows))
	}
	row := rows[0]
	for i, v := range row {
		row[i] = strings.TrimSuffix(strings.TrimPrefix(v, style.Red), style.Reset)
	}
	// Detailed columns: Profile, Driver, Runtime, IP, Port, Version, Status, ...
	if got := row[3]; got != "" {
		t.Errorf("IP column = %q, want empty", got)
	}
	if got := row[4]; got != "" {
		t.Errorf("Port column = %q, want empty", got)
	}
	if got := row[6]; got != "Error" {
		t.Errorf("Status column = %q, want %q", got, "Error")
	}
}

func TestProfileStatusGetStatusFails(t *testing.T) {
	cc := &config.ClusterConfig{
		Name:   "p1",
		Driver: "mock",
		Nodes:  []config.Node{{ControlPlane: true, KubernetesVersion: "v1.34.0"}},
	}
	p := &config.Profile{Name: "p1", Config: cc}

	// The host exists, but the driver fails to report its state.
	api := tests.NewMockAPI(t)
	name := config.MachineName(*cc, cc.Nodes[0])
	api.Hosts[name] = &host.Host{
		Name: name,
		Driver: &tests.MockDriver{
			CurrentState:  state.Running,
			NotExistError: true,
			T:             t,
		},
	}

	st := profileStatus(p, api)
	if st.StatusName != "Unknown" {
		t.Errorf("profileStatus() StatusName = %q, want %q", st.StatusName, "Unknown")
	}
	if st.StatusCode != cluster.Unknown {
		t.Errorf("profileStatus() StatusCode = %d, want %d", st.StatusCode, cluster.Unknown)
	}
}
