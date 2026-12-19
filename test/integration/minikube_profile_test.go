/*
Copyright 2022 The Kubernetes Authors All rights reserved.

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
	"strings"
	"testing"

	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/constants"
)

// profileJSON is the output of `minikube profile list -ojson`
type profileJSON struct {
	Valid   []config.Profile `json:"valid"`
	Invalid []config.Profile `json:"invalid"`
}

func TestMinikubeProfile(t *testing.T) {
	MaybeSkipDockerRuntime(t)
	// 1. Setup two minikube cluster profiles
	profiles := [2]string{UniqueProfileName("first"), UniqueProfileName("second")}
	ctx, cancel := context.WithTimeout(context.Background(), Minutes(10))
	// TODO(@vharsh): Figure out why go vet complains when this is moved into a loop
	defer CleanupWithLogs(t, profiles[0], cancel)
	defer CleanupWithLogs(t, profiles[1], cancel)
	for _, p := range profiles {
		c := []string{"start", "-p", p}
		c = append(c, StartArgs()...)
		rr, err := Run(t, exec.CommandContext(ctx, Target(), c...))
		if err != nil {
			t.Fatalf("test pre-condition failed. args %q: %v", rr.Command(), err)
		}
	}
	// 2. Change minikube profile
	for _, p := range profiles {
		rr, err := Run(t, exec.CommandContext(ctx, Target(), "profile", p))
		if err != nil {
			t.Fatalf("cmd: %s failed with error: %v\n", rr.Command(), err)
		}
		r, err := Run(t, exec.CommandContext(ctx, Target(), "profile", "list", "-ojson"))
		if err != nil {
			t.Fatalf("cmd: %s failed with error: %v\n", r.Command(), err)
		}
		var profile profileJSON
		err = json.NewDecoder(r.Stdout).Decode(&profile)
		if err != nil {
			t.Fatalf("unmarshalling %s cmd output failed with error: %v\n", r.Command(), err)
		}
		// 3. Assert minikube profile is set to the correct profile in JSON
		for _, s := range profile.Valid {
			if s.Name == p && !s.Active {
				t.Errorf("minikube profile %s is not active\n", p)
			} else if s.Name != p && s.Active {
				t.Errorf("minikube profile %s should not have been active but is active\n", p)
			}
		}
	}

	// 4. Assert "minikube profile" prints the active profile
	active := profiles[1]
	if got := activeProfile(ctx, t); got != active {
		t.Errorf("active profile = %q, want %q", got, active)
	}

	// 5. Selecting a profile that does not exist keeps the active profile
	rr, err := Run(t, exec.CommandContext(ctx, Target(), "profile", UniqueProfileName("missing")))
	if err != nil {
		t.Fatalf("cmd: %s failed with error: %v\n", rr.Command(), err)
	}
	if got := activeProfile(ctx, t); got != active {
		t.Errorf("active profile after selecting a missing profile = %q, want %q", got, active)
	}

	// 6. Deleting another profile keeps the active profile
	rr, err = Run(t, exec.CommandContext(ctx, Target(), "delete", "-p", profiles[0]))
	if err != nil {
		t.Fatalf("cmd: %s failed with error: %v\n", rr.Command(), err)
	}
	if got := activeProfile(ctx, t); got != active {
		t.Errorf("active profile after deleting %q = %q, want %q", profiles[0], got, active)
	}

	// 7. Deleting the active profile resets the active profile to the default
	rr, err = Run(t, exec.CommandContext(ctx, Target(), "delete", "-p", active))
	if err != nil {
		t.Fatalf("cmd: %s failed with error: %v\n", rr.Command(), err)
	}
	if got := activeProfile(ctx, t); got != constants.DefaultClusterName {
		t.Errorf("active profile after deleting %q = %q, want %q", active, got, constants.DefaultClusterName)
	}
}

// activeProfile returns the output of "minikube profile".
func activeProfile(ctx context.Context, t *testing.T) string {
	t.Helper()
	rr, err := Run(t, exec.CommandContext(ctx, Target(), "profile"))
	if err != nil {
		t.Fatalf("cmd: %s failed with error: %v\n", rr.Command(), err)
	}
	return strings.TrimSpace(rr.Stdout.String())
}
