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
	"os"
	"os/exec"
	"strings"
	"testing"

	"k8s.io/minikube/pkg/libmachine/auth"
	"k8s.io/minikube/pkg/libmachine/drivers/nodriver"
	"k8s.io/minikube/pkg/libmachine/host"
	"k8s.io/minikube/pkg/libmachine/version"

	"k8s.io/minikube/pkg/minikube/driver"
	"k8s.io/minikube/pkg/minikube/registry"
	_ "k8s.io/minikube/pkg/minikube/registry/drvs/virtualbox"
	"k8s.io/minikube/pkg/minikube/run"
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

func TestLocalClientRejectsDriverWithoutInitializer(t *testing.T) {
	const helperEnv = "MINIKUBE_TEST_MISSING_DRIVER_INITIALIZER"
	if os.Getenv(helperEnv) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLocalClientRejectsDriverWithoutInitializer$")
		cmd.Env = append(os.Environ(), helperEnv+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated test failed: %v\n%s", err, output)
		}
		return
	}

	const driverName = "test-driver-without-initializer"
	if err := registry.Register(registry.DriverDef{Name: driverName}); err != nil {
		t.Fatal(err)
	}

	storePath := t.TempDir()
	api, err := NewAPIClient(&run.CommandOptions{}, storePath)
	if err != nil {
		t.Fatal(err)
	}
	h := &host.Host{
		ConfigVersion: version.ConfigVersion,
		Driver:        nodriver.NewDriver("test-host", storePath),
		DriverName:    driverName,
		Name:          "test-host",
		HostOptions:   &host.Options{AuthOptions: &auth.Options{StorePath: storePath}},
	}
	if err := api.Save(h); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		run  func() error
	}{
		{"NewHost", func() error { _, err := api.NewHost(driverName, []byte(`{}`)); return err }},
		{"Load", func() error { _, err := api.Load(h.Name); return err }},
		{"Create", func() error { return api.Create(h) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); err == nil || !strings.Contains(err.Error(), `driver "`+driverName+`" has no initializer`) {
				t.Fatalf("got error %v, want missing initializer error", err)
			}
		})
	}
}
