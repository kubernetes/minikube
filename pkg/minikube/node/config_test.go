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

package node

import (
	"os"
	"strings"
	"testing"

	"k8s.io/minikube/pkg/minikube/command"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/cruntime"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/tests"
)

func TestShowVersionInfoMasksProxyPasswords(t *testing.T) {
	cr, err := cruntime.New(cruntime.Config{Type: "docker", Runner: command.NewFakeCommandRunner()})
	if err != nil {
		t.Fatalf("cruntime.New: %v", err)
	}
	oldOpt, oldEnv := config.DockerOpt, config.DockerEnv
	t.Cleanup(func() { config.DockerOpt, config.DockerEnv = oldOpt, oldEnv })
	config.DockerOpt = []string{"HTTP_PROXY=http://jdoe:secret@proxy.example.com:3128"}
	config.DockerEnv = []string{"HTTPS_PROXY=http://jdoe:secret@proxy.example.com:3128"}

	f := tests.NewFakeFile()
	out.SetOutFile(f)
	t.Cleanup(func() { out.SetOutFile(os.Stdout) })
	showVersionInfo("v1.38.0", cr)

	got := f.String()
	if strings.Contains(got, "secret") {
		t.Fatalf("proxy password is not masked in:\n%s", got)
	}
	for _, want := range []string{"opt HTTP_PROXY=http://jdoe:*****@", "env HTTPS_PROXY=http://jdoe:*****@"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q not found in:\n%s", want, got)
		}
	}
}
