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
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	// Driver used by testdata
	"k8s.io/minikube/pkg/minikube/constants"
	"k8s.io/minikube/pkg/minikube/download"
	_ "k8s.io/minikube/pkg/minikube/registry/drvs/virtualbox"
	"k8s.io/minikube/pkg/minikube/run"

	"github.com/spf13/viper"
	"k8s.io/minikube/pkg/libmachine/drivers"
	"k8s.io/minikube/pkg/libmachine/host"
	"k8s.io/minikube/pkg/libmachine/mcnerror"
	"k8s.io/minikube/pkg/libmachine/provision"
	"k8s.io/minikube/pkg/libmachine/state"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/driver"
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/registry"
	"k8s.io/minikube/pkg/minikube/tests"
)

func createMockDriverHost(_ config.ClusterConfig, _ config.Node) (interface{}, error) {
	return nil, nil
}

func RegisterMockDriver(t *testing.T) {
	f := flag.Lookup("logtostderr")
	if f != nil {
		if err := f.Value.Set("true"); err != nil {
			t.Logf("unable to set logtostderr: %v", err)
		}
	}

	t.Helper()
	if !registry.Driver(driver.Mock).Empty() {
		return
	}
	err := registry.Register(registry.DriverDef{
		Name:   driver.Mock,
		Config: createMockDriverHost,
		Init:   func(_ *run.CommandOptions) drivers.Driver { return &tests.MockDriver{T: t} },
	})
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
}

var defaultClusterConfig = config.ClusterConfig{
	Name:      viper.GetString("profile"),
	Driver:    driver.Mock,
	DockerEnv: []string{"MOCK_MAKE_IT_PROVISION=true"},
	Nodes:     []config.Node{{Name: "minikube"}},
}

type failingStartMockDriver struct {
	*tests.MockDriver
}

func (d *failingStartMockDriver) Start() error {
	d.Port = 10023
	return errors.New("injected start failure")
}

type countingCreateMockAPI struct {
	*tests.MockAPI
	creates int
}

func (api *countingCreateMockAPI) Create(h *host.Host) error {
	api.creates++
	return api.MockAPI.Create(h)
}

type failingStopMockDriver struct {
	*tests.MockDriver
}

type failingExistsMockAPI struct {
	*tests.MockAPI
}

func (api *failingExistsMockAPI) Exists(string) (bool, error) {
	return false, errors.New("injected exists failure")
}

func (d *failingStopMockDriver) Stop() error {
	return errors.New("injected stop failure")
}

func TestCreateHost(t *testing.T) {
	tests.MakeTempDir(t)

	download.DownloadMock = download.CreateDstDownloadMock

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)

	exists, _ := api.Exists(viper.GetString("profile"))
	if exists {
		t.Fatal("Machine already exists.")
	}

	_, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"})
	if err != nil {
		t.Fatalf("Error creating host: %v", err)
	}
	exists, err = api.Exists(viper.GetString("profile"))
	if err != nil {
		t.Fatalf("exists failed for %q: %v", viper.GetString("profile"), err)
	}
	if !exists {
		t.Fatalf("%q does not exist, but should.", viper.GetString("profile"))
	}

	h, err := api.Load(viper.GetString("profile"))
	if err != nil {
		t.Fatalf("Error loading machine: %v", err)
	}

	if s, _ := h.Driver.GetState(); s != state.Running {
		t.Fatalf("Machine is not running. State is: %s", s)
	}

	found := false
	for _, def := range registry.List() {
		if h.DriverName == def.Name {
			found = true
			break
		}
	}

	if !found {
		t.Fatalf("Wrong driver name: %v. It should be among drivers %v", h.DriverName, registry.List())
	}
}

func TestStartHostExists(t *testing.T) {
	tests.MakeTempDir(t)

	download.DownloadMock = download.CreateDstDownloadMock

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)

	// Create an initial host.
	ih, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"})
	if err != nil {
		t.Fatalf("Error creating host: %v", err)
	}

	// Make sure the next call to Create will fail, to assert it doesn't get called again.
	api.CreateError = true
	if err := api.Create(&host.Host{}); err == nil {
		t.Fatal("api.Create did not fail, but should have.")
	}

	md := &tests.MockDetector{Provisioner: &tests.MockProvisioner{}}
	provision.SetDetector(md)

	mc := defaultClusterConfig
	mc.Name = ih.Name

	// This should pass without calling Create because the host exists already.
	h, _, err := StartHost(api, &mc, &(mc.Nodes[0]))
	if err != nil {
		t.Fatalf("Error starting host: %v", err)
	}
	if h.Name != viper.GetString("profile") {
		t.Fatalf("GetMachineName()=%q, want %q", viper.GetString("profile"), h.Name)
	}
	if s, _ := h.Driver.GetState(); s != state.Running {
		t.Fatalf("Machine not started.")
	}
}

func TestStartHostErrMachineNotExist(t *testing.T) {
	tests.MakeTempDir(t)
	download.DownloadMock = download.CreateDstDownloadMock
	RegisterMockDriver(t)
	api := &countingCreateMockAPI{MockAPI: tests.NewMockAPI(t)}
	api.NotExistError = true
	original, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"})
	if err != nil {
		t.Fatalf("create incomplete host: %v", err)
	}
	if _, err := original.Driver.GetState(); !errors.Is(err, constants.ErrMachineMissing) {
		t.Fatalf("initial host state error = %v, want missing machine", err)
	}
	provision.SetDetector(&tests.MockDetector{Provisioner: &tests.MockProvisioner{}})
	mc := defaultClusterConfig
	mc.Name = original.Name
	n := mc.Nodes[0]
	if got := config.MachineName(mc, n); got != original.Name {
		t.Fatalf("machine name = %q, want existing host %q", got, original.Name)
	}
	h, exists, err := StartHost(api, &mc, &n)
	if err != nil || !exists {
		t.Fatalf("recover host: exists = %t, error = %v", exists, err)
	}
	if h == nil || h == original || api.creates != 2 {
		t.Fatalf("host was not recreated: original = %p, recovered = %p, creates = %d", original, h, api.creates)
	}
	if _, ok := api.Hosts[original.Name]; ok && original.Name != h.Name {
		t.Fatalf("old host %q remains in store", original.Name)
	}
	if api.Hosts[h.Name] != h {
		t.Fatal("recreated host was not saved")
	}
	if gotState, err := h.Driver.GetState(); err != nil || gotState != state.Running {
		t.Fatalf("recreated host state = %s, error = %v", gotState, err)
	}

	mc.Name = h.Name
	api.CreateError = true
	if _, exists, err := StartHost(api, &mc, &n); err != nil || !exists {
		t.Fatalf("restart recovered host: exists = %t, error = %v", exists, err)
	}
	if api.creates != 2 {
		t.Fatalf("unexpected additional create: %d", api.creates)
	}
}

func TestStartStoppedHost(t *testing.T) {
	tests.MakeTempDir(t)

	download.DownloadMock = download.CreateDstDownloadMock

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)
	// Create an initial host.
	h, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"})
	if err != nil {
		t.Fatalf("Error creating host: %v", err)
	}
	d := tests.MockDriver{T: t}
	h.Driver = &d
	d.CurrentState = state.Stopped

	md := &tests.MockDetector{Provisioner: &tests.MockProvisioner{}}
	provision.SetDetector(md)
	mc := defaultClusterConfig
	mc.Name = h.Name
	n := config.Node{Name: h.Name}
	h, _, err = StartHost(api, &mc, &n)
	if err != nil {
		t.Fatal("Error starting host.")
	}
	if h.Name != viper.GetString("profile") {
		t.Fatalf("Machine created with incorrect name: %s", h.Name)
	}

	if s, _ := h.Driver.GetState(); s != state.Running {
		t.Fatalf("Machine not started.")
	}

	if !api.SaveCalled {
		t.Fatalf("Machine must be saved after starting.")
	}

}

func TestStartHost(t *testing.T) {
	tests.MakeTempDir(t)

	download.DownloadMock = download.CreateDstDownloadMock

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)

	md := &tests.MockDetector{Provisioner: &tests.MockProvisioner{}}
	provision.SetDetector(md)

	h, _, err := StartHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"})
	if err != nil {
		t.Fatal("Error starting host.")
	}
	if h.Name != viper.GetString("profile") {
		t.Fatalf("GetMachineName()=%q, want %q", viper.GetString("profile"), h.Name)
	}
	if exists, _ := api.Exists(h.Name); !exists {
		t.Fatal("Machine not saved.")
	}
	if s, _ := h.Driver.GetState(); s != state.Running {
		t.Fatalf("Machine not started.")
	}

	// Provision regenerates Docker certs. This happens automatically during create,
	// so we should only call it again if the host already exists.
	if md.Provisioner.Provisioned {
		t.Fatalf("Did not expect Provision to be called")
	}
}

func TestStartHostErrorInvalidatesOnlyManagedSSHConfig(t *testing.T) {
	for _, tc := range []struct {
		name       string
		content    string
		wantRemove bool
	}{
		{name: "generated", content: sshConfigHeader + "Host minikube\n", wantRemove: true},
		{name: "unmanaged", content: "Host personal\n    HostName example.com\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tests.MakeTempDir(t)
			RegisterMockDriver(t)
			cfg := defaultClusterConfig
			node := config.Node{Name: "minikube"}
			machineName := config.MachineName(cfg, node)
			configPath := filepath.Join(localpath.MachinePath(machineName), "ssh.config")
			if err := os.MkdirAll(filepath.Dir(configPath), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(configPath, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}

			api := tests.NewMockAPI(t)
			api.CreateError = true
			if _, _, err := StartHost(api, &cfg, &node); err == nil {
				t.Fatal("expected StartHost to fail")
			}

			got, err := os.ReadFile(configPath)
			if tc.wantRemove {
				if !os.IsNotExist(err) {
					t.Fatalf("managed config should be removed after StartHost failure, read error: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.content {
				t.Fatalf("unmanaged config changed after StartHost failure: %q", got)
			}
		})
	}
}

func TestStartHostExistingFailureInvalidatesStaleSSHConfig(t *testing.T) {
	t.Setenv(localpath.MinikubeHome, filepath.Join(t.TempDir(), ".minikube"))
	RegisterMockDriver(t)
	cfg := defaultClusterConfig
	node := config.Node{Name: "minikube"}
	machineName := config.MachineName(cfg, node)
	configPath := filepath.Join(localpath.MachinePath(machineName), "ssh.config")
	if err := os.MkdirAll(filepath.Dir(configPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(sshConfigHeader+"Host minikube\n    Port 10022\n"), 0600); err != nil {
		t.Fatal(err)
	}

	mockDriver := &tests.MockDriver{Port: 10022, CurrentState: state.Stopped, T: t}
	h := &host.Host{Name: machineName, DriverName: driver.Mock, Driver: &failingStartMockDriver{MockDriver: mockDriver}}
	api := tests.NewMockAPI(t)
	api.Hosts[machineName] = h
	if _, exists, err := StartHost(api, &cfg, &node); err == nil || !exists {
		t.Fatalf("StartHost() = (_, %t, %v), want existing host and start error", exists, err)
	}
	if mockDriver.Port != 10023 {
		t.Fatalf("driver SSH port = %d, want changed port 10023", mockDriver.Port)
	}
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("stale generated SSH config should be removed after existing host start failure, stat error: %v", err)
	}
}

func TestStartHostUnknownExistenceIsPreserved(t *testing.T) {
	t.Setenv(localpath.MinikubeHome, t.TempDir())
	RegisterMockDriver(t)
	cfg := defaultClusterConfig
	cfg.Name = "minikube"
	node := config.Node{Name: "minikube"}
	name := config.MachineName(cfg, node)
	path := filepath.Join(localpath.MachinePath(name), "ssh.config")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(sshConfigHeader), 0600); err != nil {
		t.Fatal(err)
	}
	api := &failingExistsMockAPI{MockAPI: tests.NewMockAPI(t)}
	original := &host.Host{Name: name, DriverName: driver.Mock, Driver: &tests.MockDriver{CurrentState: state.Running, T: t}}
	api.Hosts[name] = original
	_, exists, err := StartHost(api, &cfg, &node)
	if err == nil || !exists {
		t.Fatalf("StartHost() = (_, %t, %v), want conservative existence and an error", exists, err)
	}
	if api.Hosts[name] != original {
		t.Fatal("existing host changed when existence was unknown")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != sshConfigHeader {
		t.Fatalf("SSH config changed when existence was unknown: %q, %v", got, err)
	}
}

func TestStartHostConfig(t *testing.T) {
	tests.MakeTempDir(t)

	download.DownloadMock = download.CreateDstDownloadMock

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)

	md := &tests.MockDetector{Provisioner: &tests.MockProvisioner{}}
	provision.SetDetector(md)

	cfg := config.ClusterConfig{
		Driver:    driver.Mock,
		DockerEnv: []string{"FOO=BAR"},
		DockerOpt: []string{"param=value"},
	}

	h, _, err := StartHost(api, &cfg, &config.Node{Name: "minikube"})
	if err != nil {
		t.Fatal("Error starting host.")
	}

	// Verify that the expected Docker environment variables are set.
	// Note: We check if the expected variables are present in the actual slice rather than
	// performing a strict exact-index match because other variables (like proxy variables
	// e.g., NO_PROXY) may be automatically injected into EngineOptions.Env by minikube.
	for _, expected := range cfg.DockerEnv {
		if !slices.Contains(h.HostOptions.EngineOptions.Env, expected) {
			t.Fatalf("Docker env variable %q was not set! got %+v", expected, h.HostOptions.EngineOptions.Env)
		}
	}

	for i := range h.HostOptions.EngineOptions.ArbitraryFlags {
		if h.HostOptions.EngineOptions.ArbitraryFlags[i] != cfg.DockerOpt[i] {
			t.Fatal("Docker flags were not set!")
		}
	}

}

func TestStopHostError(t *testing.T) {
	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)
	if err := StopHost(api, viper.GetString("profile")); err == nil {
		t.Fatal("An error should be thrown when stopping non-existing machine.")
	}
}

func TestStopHost(t *testing.T) {
	tests.MakeTempDir(t)

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)
	h, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"})
	if err != nil {
		t.Errorf("createHost failed: %v", err)
	}

	cc := defaultClusterConfig
	cc.Name = viper.GetString("profile")
	m := config.MachineName(cc, config.Node{Name: "minikube"})
	if err := StopHost(api, m); err != nil {
		t.Fatalf("Unexpected error stopping machine: %v", err)
	}
	if s, _ := h.Driver.GetState(); s != state.Stopped {
		t.Fatalf("Machine not stopped. Currently in state: %s", s)
	}
}

func TestStopHostInvalidatesSSHConfig(t *testing.T) {
	for _, tc := range []struct {
		name       string
		content    string
		failStop   bool
		wantRemove bool
	}{
		{name: "successful stop", content: sshConfigHeader, wantRemove: true},
		{name: "failed stop", content: sshConfigHeader, failStop: true, wantRemove: true},
		{name: "unmanaged config", content: "Host personal\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(localpath.MinikubeHome, t.TempDir())
			RegisterMockDriver(t)
			const name = "minikube"
			path := filepath.Join(localpath.MachinePath(name), "ssh.config")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			mock := &tests.MockDriver{CurrentState: state.Running, T: t}
			var d drivers.Driver = mock
			if tc.failStop {
				d = &failingStopMockDriver{MockDriver: mock}
			}
			api := tests.NewMockAPI(t)
			api.Hosts[name] = &host.Host{Name: name, DriverName: driver.Mock, Driver: d}
			err := StopHost(api, name)
			if (err != nil) != tc.failStop {
				t.Fatalf("StopHost error = %v, want error: %t", err, tc.failStop)
			}
			got, err := os.ReadFile(path)
			if tc.wantRemove {
				if !os.IsNotExist(err) {
					t.Fatalf("managed SSH config remains: %v", err)
				}
			} else if err != nil || string(got) != tc.content {
				t.Fatalf("unmanaged SSH config changed: %q, %v", got, err)
			}
		})
	}
}

func TestDeleteHost(t *testing.T) {
	tests.MakeTempDir(t)

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)
	if _, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"}); err != nil {
		t.Errorf("createHost failed: %v", err)
	}

	cc := defaultClusterConfig
	cc.Name = viper.GetString("profile")

	if err := DeleteHost(api, config.MachineName(cc, config.Node{Name: "minikube"}), false); err != nil {
		t.Fatalf("Unexpected error deleting host: %v", err)
	}
}

type stalledStartAPI struct {
	*tests.MockAPI
	entered chan struct{}
	resume  chan struct{}
}

func (api *stalledStartAPI) Exists(string) (bool, error) {
	close(api.entered)
	<-api.resume
	return false, errors.New("interrupted start")
}

func TestDeleteHostDuringStart(t *testing.T) {
	t.Setenv(localpath.MinikubeHome, t.TempDir())
	RegisterMockDriver(t)
	cfg := defaultClusterConfig
	cfg.Name = "minikube"
	node := cfg.Nodes[0]
	name := config.MachineName(cfg, node)
	api := tests.NewMockAPI(t)
	api.Hosts[name] = &host.Host{Name: name, DriverName: driver.Mock, Driver: &tests.MockDriver{CurrentState: state.Running, T: t}}
	// Pause StartHost after it acquires its boot lock, before it touches the store.
	start := &stalledStartAPI{MockAPI: api, entered: make(chan struct{}), resume: make(chan struct{})}
	startDone := make(chan struct{})
	go func() {
		defer close(startDone)
		_, _, _ = StartHost(start, &cfg, &node)
	}()
	defer func() {
		close(start.resume)
		select {
		case <-startDone:
		case <-time.After(10 * time.Second):
			t.Error("start did not return after resume")
		}
	}()
	select {
	case <-start.entered:
	case <-startDone:
		t.Fatal("start returned before checking existence")
	case <-time.After(10 * time.Second):
		t.Fatal("start did not reach the existence check")
	}
	done := make(chan error, 1)
	go func() { done <- DeleteHost(api, name, false) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := api.Hosts[name]; ok {
			t.Fatal("host remains after delete")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("delete waited for the stalled start")
	}
}

func TestDeleteHostFailureInvalidatesSSHConfig(t *testing.T) {
	t.Setenv(localpath.MinikubeHome, t.TempDir())
	RegisterMockDriver(t)
	const name = "minikube"
	path := filepath.Join(localpath.MachinePath(name), "ssh.config")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(sshConfigHeader), 0600); err != nil {
		t.Fatal(err)
	}
	api := tests.NewMockAPI(t)
	api.Hosts[name] = &host.Host{Name: name, DriverName: driver.Mock, Driver: &tests.MockDriver{CurrentState: state.Running, RemoveError: true, T: t}}
	if err := DeleteHost(api, name, false); err == nil {
		t.Fatal("expected delete failure")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("SSH config remains after delete failure: %v", err)
	}
}

func TestDeleteOrphanInvalidatesOnlyManagedSSHConfig(t *testing.T) {
	for _, tc := range []struct {
		name       string
		content    string
		wantRemove bool
	}{
		{name: "managed", content: sshConfigHeader, wantRemove: true},
		{name: "unmanaged", content: "Host personal\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(localpath.MinikubeHome, t.TempDir())
			t.Setenv("PATH", t.TempDir()) // Do not invoke real Docker or Podman.
			const name = "missing-test-machine"
			path := filepath.Join(localpath.MachinePath(name), "ssh.config")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			var missing mcnerror.ErrHostDoesNotExist
			if err := DeleteHost(tests.NewMockAPI(t), name); !errors.As(err, &missing) || missing.Name != name {
				t.Fatalf("DeleteHost error = %v, want missing host %q", err, name)
			}
			got, err := os.ReadFile(path)
			if tc.wantRemove {
				if !os.IsNotExist(err) {
					t.Fatalf("managed SSH config remains: %v", err)
				}
			} else if err != nil || string(got) != tc.content {
				t.Fatalf("unmanaged SSH config changed: %q, %v", got, err)
			}
		})
	}
}

func TestDeleteHostErrorDeletingVM(t *testing.T) {
	tests.MakeTempDir(t)

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)
	h, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"})
	if err != nil {
		t.Errorf("createHost failed: %v", err)
	}

	d := &tests.MockDriver{RemoveError: true, T: t}
	h.Driver = d

	if err := DeleteHost(api, config.MachineName(defaultClusterConfig, config.Node{Name: "minikube"}), false); err == nil {
		t.Fatal("Expected error deleting host.")
	}
}

func TestDeleteHostErrorDeletingFiles(t *testing.T) {
	tests.MakeTempDir(t)

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)
	api.RemoveError = true
	if _, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"}); err != nil {
		t.Errorf("createHost failed: %v", err)
	}

	if err := DeleteHost(api, config.MachineName(defaultClusterConfig, config.Node{Name: "minikube"}), false); err == nil {
		t.Fatal("Expected error deleting host.")
	}
}

func TestDeleteHostErrMachineNotExist(t *testing.T) {
	tests.MakeTempDir(t)

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)
	// Create an incomplete host with machine does not exist error(i.e. User Interrupt Cancel)
	api.NotExistError = true
	_, err := createHost(api, &defaultClusterConfig, &config.Node{Name: "minikube"})
	if err != nil {
		t.Errorf("createHost failed: %v", err)
	}

	if err := DeleteHost(api, config.MachineName(defaultClusterConfig, config.Node{Name: "minikube"}), false); err == nil {
		t.Fatal("Expected error deleting host.")
	}
}

func TestStatus(t *testing.T) {
	tests.MakeTempDir(t)

	RegisterMockDriver(t)
	api := tests.NewMockAPI(t)

	cc := defaultClusterConfig
	cc.Name = viper.GetString("profile")

	m := config.MachineName(cc, config.Node{Name: "minikube"})

	checkState := func(expected string, machineName string) {
		s, err := Status(api, machineName)
		if err != nil {
			t.Fatalf("Unexpected error getting status: %v", err)
		}
		if s != expected {
			t.Fatalf("Expected status: %s, got: %s", expected, s)
		}
	}

	checkState(state.None.String(), m)

	if _, err := createHost(api, &cc, &config.Node{Name: "minikube"}); err != nil {
		t.Errorf("createHost failed: %v", err)
	}

	cc.Name = viper.GetString("profile")

	m = config.MachineName(cc, config.Node{Name: "minikube"})

	checkState(state.Running.String(), m)

	if err := StopHost(api, m); err != nil {
		t.Errorf("StopHost failed: %v", err)
	}
	checkState(state.Stopped.String(), m)
}

func TestGuestClockDelta(t *testing.T) {
	local := time.Now()
	h := tests.NewMockHost()
	// Truncate remote clock so that it is between 0 and 1 second behind
	h.CommandOutput["date +%s.%N"] = fmt.Sprintf("%d.0000", local.Unix())
	got, err := guestClockDelta(h, local)
	if err != nil {
		t.Fatalf("guestClock: %v", err)
	}
	if got > (0 * time.Second) {
		t.Errorf("unexpected positive delta (remote should be behind): %s", got)
	}
	if got < (-1 * time.Second) {
		t.Errorf("unexpectedly negative delta (remote too far behind): %s", got)
	}
}
