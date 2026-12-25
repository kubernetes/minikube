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
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"k8s.io/minikube/pkg/minikube/reason"
)

// createOnlyWarning is the warning printed when --dns-search would change the
// domains of an existing cluster.
const createOnlyWarning = "You cannot change the DNS search domains of an existing minikube cluster"

// TestDNSSearch tests the --dns-search flag. It checks that --dns-search
// without a domain is rejected before anything is created, then starts a
// cluster with two DNS search domains and checks the search domains of the
// node and of a new pod, after the first start and again after a stop and a
// plain start. Last, it checks with dry runs that the same domains are
// accepted and that other domains are refused with a warning.
func TestDNSSearch(t *testing.T) {
	MaybeSkipDockerRuntime(t)
	if NoneDriver() || SSHDriver() {
		t.Skip("skipping: --dns-search is not supported with the none and ssh drivers")
	}
	MaybeParallel(t)

	profile := UniqueProfileName("dns-search")
	defer CleanupWithLogs(t, profile, func() {})

	t.Run("NoDomain", func(t *testing.T) {
		ctx, cancel := ContextWithTimeout(t, 10*time.Second)
		defer cancel()
		args := append([]string{"start", "-p", profile, "--dry-run", "--dns-search="}, StartArgs()...)
		rr, err := Run(t, exec.CommandContext(ctx, Target(), args...))
		if err == nil || rr.ExitCode != reason.Usage.ExitCode {
			t.Fatalf("expected %q to fail with exit code %d, got %d: %v", rr.Command(), reason.Usage.ExitCode, rr.ExitCode, err)
		}
		// An unknown --dns-search flag gives the same exit code, so check the message too.
		if !strings.Contains(rr.Stderr.String(), "dns-search: at least one domain is required") {
			t.Errorf("expected minikube to reject --dns-search without a domain, got: %s", rr.Stderr.String())
		}
	})

	domains := []string{"corp.example.com", "eng.example.com"}

	rr := runDNSSearchStep(t, 2*time.Minute, Target(), append([]string{"start", "-p", profile, "--memory=3072", "--wait=true", "--dns-search=" + strings.Join(domains, ",")}, StartArgs()...)...)
	if strings.Contains(rr.Stderr.String(), "Failed to configure DNS search domains") {
		t.Errorf("unexpected failure to configure the DNS search domains: %s", rr.Stderr.String())
	}
	validateDNSSearch(t, profile, "dns-search-1", domains)

	// The domains are kept in the cluster config: start the cluster again
	// without any flag.
	runDNSSearchStep(t, 30*time.Second, Target(), "stop", "-p", profile)
	rr = runDNSSearchStep(t, 2*time.Minute, Target(), "start", "-p", profile)
	if strings.Contains(rr.Stderr.String(), createOnlyWarning) {
		t.Errorf("unexpected warning when starting the cluster without --dns-search: %s", rr.Stderr.String())
	}
	validateDNSSearch(t, profile, "dns-search-2", domains)

	// The same domains, in another case, with a trailing dot and a duplicate,
	// are not a change.
	rr = runDNSSearchStep(t, 10*time.Second, Target(), "start", "-p", profile, "--dry-run", "--dns-search=Corp.Example.com,eng.example.com.,corp.example.com")
	if strings.Contains(rr.Stderr.String(), createOnlyWarning) {
		t.Errorf("unexpected warning when passing the same DNS search domains: %s", rr.Stderr.String())
	}
	rr = runDNSSearchStep(t, 10*time.Second, Target(), "start", "-p", profile, "--dry-run", "--dns-search=other.example.com")
	if !strings.Contains(rr.Stderr.String(), createOnlyWarning) {
		t.Errorf("expected a warning that the DNS search domains cannot be changed, got: %s", rr.Stderr.String())
	}
}

// runDNSSearchStep runs bin with args, allowing 3 times the typical duration,
// and stops the test if it fails.
func runDNSSearchStep(t *testing.T, typical time.Duration, bin string, args ...string) *RunResult {
	t.Helper()
	ctx, cancel := ContextWithTimeout(t, typical)
	defer cancel()
	rr, err := Run(t, exec.CommandContext(ctx, bin, args...))
	if err != nil {
		t.Fatalf("failed to run %q: %v", rr.Command(), err)
	}
	return rr
}

// validateDNSSearch checks that the node searches exactly the given domains
// and that a new pod searches the 3 cluster domains followed by them.
func validateDNSSearch(t *testing.T, profile, pod string, want []string) {
	t.Helper()
	rr := runDNSSearchStep(t, 10*time.Second, Target(), "ssh", "-p", profile, "--", "cat /etc/resolv.conf")
	if got := searchDomains(rr.Stdout.String()); !slices.Equal(got, want) {
		t.Errorf("node /etc/resolv.conf search domains = %q, want %q. output: %s", got, want, rr.Output())
	}
	runDNSSearchStep(t, 10*time.Second, KubectlBinary(), "--context", profile, "run", pod, "--restart=Never",
		"--image="+busyboxImage, "--command", "--", "sh", "-c", "cat /etc/resolv.conf")
	ctx, cancel := ContextWithTimeout(t, 2*time.Minute)
	defer cancel()
	if _, err := PodWait(ctx, t, profile, "default", "run="+pod, Minutes(6)); err != nil {
		t.Fatalf("pod %s did not complete in time: %v", pod, err)
	}
	rr = runDNSSearchStep(t, 10*time.Second, KubectlBinary(), "--context", profile, "logs", pod)
	got := searchDomains(rr.Stdout.String())
	if len(got) != len(want)+3 || !slices.Equal(got[3:], want) {
		t.Errorf("pod /etc/resolv.conf search domains = %q, want the 3 cluster search domains followed by %q", got, want)
	}
}

// searchDomains returns the domains of the last search line of a resolv.conf,
// which is the one the resolver uses.
func searchDomains(resolvConf string) []string {
	var domains []string
	for _, line := range strings.Split(resolvConf, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0] == "search" {
			domains = fields[1:]
		}
	}
	return domains
}
