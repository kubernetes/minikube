/*
Copyright 2023 The Kubernetes Authors All rights reserved.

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

package cni

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"k8s.io/minikube/pkg/minikube/command"
	"k8s.io/minikube/pkg/minikube/config"
)

func TestChooseDefault(t *testing.T) {
	tests := []struct {
		driver           string
		containerRuntime string
		version          string
		want             string
	}{
		{"docker", "docker", "v1.23.0", "Disabled"},
		{"docker", "docker", "v1.27.0", "bridge CNI"},
		{"docker", "containerd", "v1.23.0", "CNI"},
		{"docker", "containerd", "v1.27.0", "CNI"},
		{"qemu", "docker", "v1.23.0", "Disabled"},
		{"qemu", "docker", "v1.27.0", "bridge CNI"},
		{"qemu", "containerd", "v1.23.0", "bridge CNI"},
		{"qemu", "containerd", "v1.27.0", "bridge CNI"},
	}
	for _, tc := range tests {
		cc := config.ClusterConfig{
			Driver: tc.driver,
			KubernetesConfig: config.KubernetesConfig{
				ContainerRuntime:  tc.containerRuntime,
				KubernetesVersion: tc.version,
			},
		}
		got := chooseDefault(cc).String()
		if got != tc.want {
			t.Errorf("chooseDefault(%+v) = %s; want = %s", cc, got, tc.want)
		}
	}
}

// scriptRecorder keeps the shell script of each "find ... -exec sh -c <script> ;" command.
type scriptRecorder struct {
	command.Runner
	scripts []string
}

func (r *scriptRecorder) RunCmd(cmd *exec.Cmd) (*command.RunResult, error) {
	r.scripts = append(r.scripts, cmd.Args[len(cmd.Args)-2])
	return &command.RunResult{}, nil
}

func TestConfigureBridgeCNIsSubnet(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the script needs GNU sed, as found on the node")
	}
	r := &scriptRecorder{}
	if err := configureAllBridgeCNIs(r, "10.244.0.0/16"); err != nil {
		t.Fatal(err)
	}
	for name, ranges := range map[string]string{
		"ipv4 only":     `[{ "subnet": "10.85.0.0/16" }]`,
		"ipv4 and ipv6": "[{ \"subnet\": \"10.85.0.0/16\" }],\n[{ \"subnet\": \"1100:200::/24\" }]",
	} {
		t.Run(name, func(t *testing.T) {
			conf := filepath.Join(t.TempDir(), "bridge.conflist")
			if err := os.WriteFile(conf, []byte(ranges+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			script := strings.ReplaceAll(strings.TrimPrefix(r.scripts[0], "sudo "), "{}", filepath.ToSlash(conf))
			if out, err := exec.Command("sh", "-c", script).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			got, err := os.ReadFile(conf)
			if err != nil {
				t.Fatal(err)
			}
			if want := `[{ "subnet": "10.244.0.0/16" }]`; strings.TrimSpace(string(got)) != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}
