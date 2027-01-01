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
	"fmt"
	"os/exec"
	"path"
	"strings"
	"testing"
	"time"

	"k8s.io/minikube/pkg/minikube/vmpath"
	"k8s.io/minikube/pkg/util/retry"
)

// TestAutoPauseDisableRestoresKubeconfigOnError verifies that a failed
// manifest deletion does not prevent the later callback from restoring
// kubeconfig to the normal API endpoint.
func TestAutoPauseDisableRestoresKubeconfigOnError(t *testing.T) {
	if NoneDriver() || SSHDriver() {
		t.Skip("requires an isolated machine because the test removes a guest manifest")
	}
	if *forceProfile != "" {
		t.Skip("requires a new profile instead of a supplied existing profile")
	}

	MaybeParallel(t)

	profile := UniqueProfileName("auto-pause-cleanup")
	ctx, cancel := context.WithTimeout(context.Background(), Minutes(20))
	t.Cleanup(func() {
		CleanupWithLogs(t, profile, cancel)
	})

	// Read local kubeconfig without requiring the API server to be reachable.
	readEndpoint := func() string {
		t.Helper()

		rr, err := Run(t, exec.CommandContext(
			ctx, KubectlBinary(),
			"--context", profile,
			"config", "view", "--minify",
			"-o", "jsonpath={.clusters[0].cluster.server}",
		))
		if err != nil {
			t.Fatalf("reading kubeconfig endpoint: %v", err)
		}

		endpoint := strings.TrimSpace(rr.Stdout.String())
		if endpoint == "" {
			t.Fatal("kubeconfig endpoint is empty")
		}
		return endpoint
	}

	// Allow the proxy and API server time to become available.
	waitForAPI := func() {
		t.Helper()

		check := func() error {
			_, err := Run(t, exec.CommandContext(
				ctx, KubectlBinary(),
				"--context", profile,
				"--request-timeout=5s",
				"get", "--raw=/readyz",
			))
			return err
		}

		if err := retry.Expo(check, 500*time.Millisecond, Minutes(2)); err != nil {
			t.Fatalf("waiting for API readiness: %v", err)
		}
	}

	// Start a dedicated cluster and prevent automatic pausing during the test.
	startArgs := append([]string{
		"start", "-p", profile,
		"--memory=3072",
		"--alsologtostderr",
	}, StartArgs()...)
	startArgs = append(startArgs, "--auto-pause-interval=24h")

	rr, err := Run(t, exec.CommandContext(ctx, Target(), startArgs...))
	if err != nil {
		t.Fatalf("starting cluster: %v", err)
	}

	normalEndpoint := readEndpoint()
	t.Logf("Normal API endpoint: %s", normalEndpoint)

	// Enable auto-pause and verify that kubeconfig now uses its proxy.
	rr, err = Run(t, exec.CommandContext(
		ctx, Target(),
		"-p", profile,
		"addons", "enable", "auto-pause",
		"--alsologtostderr", "-v=1",
	))
	if err != nil {
		t.Fatalf("enabling auto-pause: %v", err)
	}

	proxyEndpoint := readEndpoint()
	t.Logf("Auto-pause proxy endpoint: %s", proxyEndpoint)
	if proxyEndpoint == normalEndpoint {
		t.Fatal("enabling auto-pause did not change the kubeconfig endpoint")
	}
	waitForAPI()

	// Disabling reads the installed manifests with kubectl delete -f.
	// Removing this file makes the first disable callback return an error.
	manifestPath := path.Join(vmpath.GuestAddonsDir, "auto-pause.yaml")
	rr, err = Run(t, exec.CommandContext(
		ctx, Target(),
		"-p", profile, "ssh",
		fmt.Sprintf("sudo rm -- %s", manifestPath),
	))
	if err != nil {
		t.Fatalf("removing the manifest to induce failure: %v", err)
	}

	// A command failure is expected, but it must be the missing-manifest error.
	rr, err = Run(t, exec.CommandContext(
		ctx, Target(),
		"-p", profile,
		"addons", "disable", "auto-pause",
		"--alsologtostderr", "-v=1",
	))
	if err == nil {
		t.Fatal("expected disable to fail because its manifest is missing")
	}
	if rr.ExitCode == 0 {
		t.Fatalf("disable did not report a nonzero process exit: %v", err)
	}

	wantError := fmt.Sprintf("the path %q does not exist", manifestPath)
	if !strings.Contains(rr.Output(), wantError) {
		t.Fatalf(
			"disable failed for an unexpected reason; want %q:\n%s",
			wantError, rr.Output(),
		)
	}

	// The later callback must still restore the normal API endpoint.
	restoredEndpoint := readEndpoint()
	t.Logf("Endpoint after failed disable: %s", restoredEndpoint)
	if restoredEndpoint != normalEndpoint {
		t.Fatalf(
			"endpoint after failed disable = %q, want %q",
			restoredEndpoint, normalEndpoint,
		)
	}
	waitForAPI()
}
