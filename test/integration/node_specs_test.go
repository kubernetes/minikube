//go:build integration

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

package integration

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/constants"
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/reason"
)

// TestNodeSpecsLifecycle verifies that worker-first --node flags create a two-node Linux cluster whose topology survives a rejected change and a restart.
func TestNodeSpecsLifecycle(t *testing.T) {
	requireMultiNodeDriver(t)
	profile := UniqueProfileName("node-specs")
	if config.ProfileExists(profile) {
		t.Fatalf("test requires a fresh profile, but %q already exists", profile)
	}
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "kubeconfig"))
	ctx, cancel := context.WithTimeout(context.Background(), Minutes(30))
	defer CleanupWithLogs(t, profile, cancel)

	start := append([]string{"start", "-p", profile, "--wait=true", "--memory=3072"}, StartArgs()...)
	firstStart := append(slices.Clone(start), "--node=role=worker", "--node=role=control-plane")
	if _, err := Run(t, exec.CommandContext(ctx, Target(), firstStart...)); err != nil {
		t.Fatalf("start with worker-first node specs: %v", err)
	}
	requireNodeSpecsTopology(ctx, t, profile)

	rr, err := Run(t, exec.CommandContext(ctx, Target(), "start", "-p", profile, "--node=role=control-plane"))
	if err == nil || !strings.Contains(rr.Output(), "cannot change the topology") {
		t.Fatalf("expected a topology change error, got %v: %s", err, rr.Output())
	}
	requireNodeSpecsTopology(ctx, t, profile)

	if _, err := Run(t, exec.CommandContext(ctx, Target(), "stop", "-p", profile)); err != nil {
		t.Fatalf("stop %q: %v", profile, err)
	}
	if _, err := Run(t, exec.CommandContext(ctx, Target(), start...)); err != nil {
		t.Fatalf("restart %q without --node: %v", profile, err)
	}
	requireNodeSpecsTopology(ctx, t, profile)
}

// TestNodeSpecsRejectWindowsWorker verifies that requesting a Windows worker fails before a profile is saved.
func TestNodeSpecsRejectWindowsWorker(t *testing.T) {
	t.Setenv(localpath.MinikubeHome, t.TempDir())
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "kubeconfig"))
	profile := UniqueProfileName("node-specs-reject")
	ctx, cancel := context.WithTimeout(context.Background(), Minutes(1))
	defer cancel()
	rr, err := Run(t, exec.CommandContext(ctx, Target(), "start", "-p", profile, "--driver=fail",
		"--node=role=control-plane", "--node=role=worker,os=windows"))
	if err == nil || !strings.Contains(rr.Output(), "Windows worker provisioning is not available in this build") {
		t.Fatalf("expected Windows provisioning rejection, got %v: %s", err, rr.Output())
	}
	if config.ProfileExists(profile) {
		t.Fatalf("rejected Windows topology created a saved profile %q", profile)
	}
}

// TestNodeSpecsRejectMachineNameConflict verifies that a conflicting worker name is rejected before provisioning or saving a new profile.
func TestNodeSpecsRejectMachineNameConflict(t *testing.T) {
	requireMultiNodeDriver(t)
	t.Setenv(localpath.MinikubeHome, t.TempDir())
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "kubeconfig"))
	const profile = "node-specs"
	owner := &config.ClusterConfig{
		Name:   profile + "-m03",
		Driver: "mock",
		Nodes:  []config.Node{{ControlPlane: true, Worker: true, KubernetesVersion: constants.DefaultKubernetesVersion}},
	}
	if err := config.SaveProfile(owner.Name, owner); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), Minutes(1))
	defer cancel()
	args := append([]string{"start", "-p", profile, "--dry-run", "--memory=3072",
		"--node=role=worker", "--node=role=control-plane", "--node=role=worker"}, StartArgs()...)
	rr, err := Run(t, exec.CommandContext(ctx, Target(), args...))
	if rr.ExitCode != reason.ExProgramUsage || !strings.Contains(rr.Output(), owner.Name+" already exists in "+owner.Name+" profile") {
		t.Fatalf("expected a machine-name conflict, got %v: %s", err, rr.Output())
	}
	if config.ProfileExists(profile) {
		t.Errorf("rejected topology created a saved profile %q", profile)
	}
	got, err := config.Load(owner.Name)
	if err != nil || !reflect.DeepEqual(got, owner) {
		t.Errorf("existing profile changed: got %+v, error %v; want %+v", got, err, owner)
	}
}

func requireMultiNodeDriver(t *testing.T) {
	t.Helper()
	MaybeSkipDockerRuntime(t)
	if NoneDriver() {
		t.Skip("none driver does not support multinode")
	}
	if SSHDriver() {
		t.Skip("ssh driver does not support multinode")
	}
	if DockerDriver() {
		rr, err := Run(t, exec.Command("docker", "version", "-f", "{{.Server.Version}}"))
		if err != nil {
			t.Fatalf("docker is broken: %v", err)
		}
		if strings.Contains(rr.Stdout.String(), "azure") {
			t.Skip("kic containers are not supported on docker's azure")
		}
	}
}

func requireNodeSpecsTopology(ctx context.Context, t *testing.T, profile string) {
	t.Helper()
	cc := listedProfileConfig(ctx, t, profile)
	if len(cc.Nodes) != 2 {
		t.Fatalf("saved profile has %d nodes, want 2", len(cc.Nodes))
	}
	worker := profile + "-" + SecondNodeName
	for i, want := range []string{profile, worker} {
		n := cc.Nodes[i]
		if config.MachineName(*cc, n) != want || n.ControlPlane != (i == 0) || !n.Worker || n.Guest.IsWindows() {
			t.Fatalf("unexpected saved node %d: name=%q controlPlane=%t worker=%t guest=%q", i, n.Name, n.ControlPlane, n.Worker, n.Guest.Name)
		}
	}

	rr, err := Run(t, exec.CommandContext(ctx, KubectlBinary(), "--context", profile, "get", "nodes", "-o", "json"))
	if err != nil {
		t.Fatalf("get Kubernetes nodes: %v", err)
	}
	var nodes corev1.NodeList
	if err := json.Unmarshal(rr.Stdout.Bytes(), &nodes); err != nil {
		t.Fatalf("decode Kubernetes nodes: %v", err)
	}
	if len(nodes.Items) != 2 {
		t.Fatalf("Kubernetes has %d nodes, want 2", len(nodes.Items))
	}
	for i := range nodes.Items {
		n := &nodes.Items[i]
		_, cp := n.Labels["node-role.kubernetes.io/control-plane"]
		ready := slices.ContainsFunc(n.Status.Conditions, func(c corev1.NodeCondition) bool {
			return c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue
		})
		if (n.Name != profile && n.Name != worker) || cp != (n.Name == profile) || n.Labels[corev1.LabelOSStable] != "linux" || !ready {
			t.Fatalf("unexpected Kubernetes node %q: controlPlane=%t os=%q ready=%t", n.Name, cp, n.Labels[corev1.LabelOSStable], ready)
		}
	}
}

func listedProfileConfig(ctx context.Context, t *testing.T, profile string) *config.ClusterConfig {
	t.Helper()
	rr, err := Run(t, exec.CommandContext(ctx, Target(), "profile", "list", "--output", "json"))
	if err != nil {
		t.Fatalf("failed to list profiles with json format. args %q: %v", rr.Command(), err)
	}

	var jsonObject map[string][]config.Profile
	err = json.Unmarshal(rr.Stdout.Bytes(), &jsonObject)
	if err != nil {
		t.Fatalf("failed to decode json from profile list: args %q: %v", rr.Command(), err)
	}

	if invalidPs, ok := jsonObject["invalid"]; ok {
		for _, ps := range invalidPs {
			if strings.Contains(ps.Name, profile) {
				t.Errorf("expected the json of 'profile list' to not include profile or node in invalid profile but got *%q*. args: %q", rr.Stdout.String(), rr.Command())
			}
		}
	}
	for _, p := range jsonObject["valid"] {
		if p.Name == profile && p.Config != nil {
			return p.Config
		}
	}
	t.Fatalf("no valid config for %q in profile list: %s", profile, rr.Stdout.String())
	return nil
}
