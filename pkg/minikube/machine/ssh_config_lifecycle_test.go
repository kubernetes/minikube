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
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"k8s.io/minikube/pkg/libmachine/host"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/driver"
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/tests"
)

// sshConfigWarningMockAPI uses the regular mock start path, then marks the
// saved host as a VM so StartHost exercises its best-effort SSH config refresh.
// The mock driver is otherwise treated as bare metal and WriteSSHConfig skips it.
type sshConfigWarningMockAPI struct {
	*tests.MockAPI
}

func (api *sshConfigWarningMockAPI) Create(h *host.Host) error {
	d, ok := h.Driver.(*tests.MockDriver)
	if !ok {
		return fmt.Errorf("host driver has type %T, want *tests.MockDriver", h.Driver)
	}
	d.HostError = true
	return api.MockAPI.Create(h)
}

func (api *sshConfigWarningMockAPI) Save(h *host.Host) error {
	if err := api.MockAPI.Save(h); err != nil {
		return err
	}
	h.DriverName = driver.VirtualBox
	return nil
}

func TestStartHostWarnsButSucceedsWhenSSHConfigGenerationFails(t *testing.T) {
	const helperEnv = "MINIKUBE_TEST_START_HOST_SSH_CONFIG_HELPER"
	if os.Getenv(helperEnv) == "1" {
		testStartHostWarnsButSucceedsWhenSSHConfigGenerationFails(t)
		return
	}

	// out.SetErrFile mutates package globals with no getter to restore their
	// previous values. Run the assertion in a child test process so those
	// changes cannot leak into other tests in this process.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStartHostWarnsButSucceedsWhenSSHConfigGenerationFails$")
	for _, env := range os.Environ() {
		keyEnd := strings.IndexByte(env, '=')
		if keyEnd < 0 || !strings.EqualFold(env[:keyEnd], helperEnv) {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, helperEnv+"=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child test failed: %v\n%s", err, output)
	}
}

func testStartHostWarnsButSucceedsWhenSSHConfigGenerationFails(t *testing.T) {
	t.Setenv(localpath.MinikubeHome, t.TempDir())
	RegisterMockDriver(t)

	api := &sshConfigWarningMockAPI{MockAPI: tests.NewMockAPI(t)}
	warnings := tests.NewFakeFile()
	out.JSON = false
	out.SetErrFile(warnings)

	cfg := defaultClusterConfig
	cfg.Name = "ssh-config-warning"
	node := config.Node{Name: "minikube"}

	h, existed, err := StartHost(api, &cfg, &node)
	if err != nil {
		t.Fatalf("StartHost() error = %v, want successful startup", err)
	}
	if h == nil {
		t.Fatal("StartHost() returned a nil host")
	}
	if existed {
		t.Fatal("StartHost() reported that the host existed before startup")
	}
	if got := warnings.String(); !strings.Contains(got, "Unable to update SSH config") || !strings.Contains(got, "error getting host") {
		t.Fatalf("warning output = %q, want SSH config warning with generation error", got)
	}
}
