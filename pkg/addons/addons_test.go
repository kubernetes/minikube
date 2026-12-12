/*
Copyright 2019 The Kubernetes Authors All rights reserved.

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

package addons

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"k8s.io/minikube/pkg/minikube/assets"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/run"
	"k8s.io/minikube/pkg/minikube/tests"
)

func createTestProfile(t *testing.T) string {
	t.Helper()
	td := t.TempDir()

	t.Setenv(localpath.MinikubeHome, td)

	// Not necessary, but it is a handy random alphanumeric
	name := filepath.Base(td)
	if err := os.MkdirAll(config.ProfileFolderPath(name), 0777); err != nil {
		t.Fatalf("error creating temporary directory")
	}

	cc := &config.ClusterConfig{
		Name:             name,
		CPUs:             2,
		Memory:           2500,
		KubernetesConfig: config.KubernetesConfig{},
		Nodes:            []config.Node{{ControlPlane: true}},
	}

	if err := config.DefaultLoader.WriteConfigToFile(name, cc); err != nil {
		t.Fatalf("error creating temporary profile config: %v", err)
	}
	return name
}

func TestIsAddonAlreadySet(t *testing.T) {
	cc := &config.ClusterConfig{
		Name:  "test",
		Nodes: []config.Node{{ControlPlane: true}},
	}

	if err := Set(cc, "registry", "true", &run.CommandOptions{}); err != nil {
		t.Errorf("unable to set registry true: %v", err)
	}
	if !assets.Addons["registry"].IsEnabled(cc) {
		t.Errorf("expected registry to be enabled")
	}

	if assets.Addons["ingress"].IsEnabled(cc) {
		t.Errorf("expected ingress to not be enabled")
	}

}

func TestDisableUnknownAddon(t *testing.T) {
	cc := &config.ClusterConfig{
		Name:  "test",
		Nodes: []config.Node{{ControlPlane: true}},
	}

	if err := Set(cc, "InvalidAddon", "false", &run.CommandOptions{}); err == nil {
		t.Fatalf("Disable did not return error for unknown addon")
	}
}

func TestEnableUnknownAddon(t *testing.T) {
	cc := &config.ClusterConfig{
		Name:  "test",
		Nodes: []config.Node{{ControlPlane: true}},
	}

	if err := Set(cc, "InvalidAddon", "true", &run.CommandOptions{}); err == nil {
		t.Fatalf("Enable did not return error for unknown addon")
	}
}

func TestSetAndSave(t *testing.T) {
	profile := createTestProfile(t)

	// enable
	if err := SetAndSave(profile, "dashboard", "true", &run.CommandOptions{}); err != nil {
		t.Errorf("Disable returned unexpected error: %v", err)
	}

	c, err := config.DefaultLoader.LoadConfigFromFile(profile)
	if err != nil {
		t.Errorf("unable to load profile: %v", err)
	}
	if c.Addons["dashboard"] != true {
		t.Errorf("expected dashboard to be enabled")
	}

	// disable
	if err := SetAndSave(profile, "dashboard", "false", &run.CommandOptions{}); err != nil {
		t.Errorf("Disable returned unexpected error: %v", err)
	}

	c, err = config.DefaultLoader.LoadConfigFromFile(profile)
	if err != nil {
		t.Errorf("unable to load profile: %v", err)
	}
	if c.Addons["dashboard"] != false {
		t.Errorf("expected dashboard to be enabled")
	}
}

func TestStartWithAddonsEnabled(t *testing.T) {
	// this test will write a config.json into MinikubeHome, create a temp dir for it
	tests.MakeTempDir(t)

	cc := &config.ClusterConfig{
		Name:             "start",
		CPUs:             2,
		Memory:           2500,
		KubernetesConfig: config.KubernetesConfig{},
		Nodes:            []config.Node{{ControlPlane: true}},
	}
	options := &run.CommandOptions{}
	toEnable := ToEnable(cc, map[string]bool{}, []string{"dashboard"})
	enabled := make(chan []string, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go Enable(&wg, cc, toEnable, enabled, options)
	wg.Wait()
	if ea, ok := <-enabled; ok {
		UpdateConfigToEnable(cc, ea, options)
	}

	if !assets.Addons["dashboard"].IsEnabled(cc) {
		t.Errorf("expected dashboard to be enabled")
	}
}

func TestStartWithAllAddonsDisabled(t *testing.T) {
	// this test will write a config.json into MinikubeHome, create a temp dir for it
	tests.MakeTempDir(t)

	cc := &config.ClusterConfig{
		Name:             "start",
		CPUs:             2,
		Memory:           2500,
		KubernetesConfig: config.KubernetesConfig{},
		Nodes:            []config.Node{{ControlPlane: true}},
	}

	UpdateConfigToDisable(cc, &run.CommandOptions{})

	for name := range assets.Addons {
		if assets.Addons[name].IsEnabled(cc) {
			t.Errorf("expected %s to be disabled", name)
		}
	}
}

func TestPreStartMessages(t *testing.T) {
	addons := []string{"ingress", "ambassador", "olm", "nvidia-gpu-device-plugin", "dashboard"}
	for _, a := range addons {
		// Should execute cleanly without panic
		preStartMessages(a, "true")
		preStartMessages(a, "false")
	}
}

func TestRunCallbacks(t *testing.T) {
	firstErr := errors.New("first failure")
	secondErr := errors.New("second failure")

	tests := []struct {
		name              string
		value             string
		validationResults []error
		callbackResults   []error
		wantCalls         []string
		wantCause         error
		wantMessages      []string
	}{
		{
			name:              "enable succeeds",
			value:             "true",
			validationResults: []error{nil, nil},
			callbackResults:   []error{nil, nil},
			wantCalls: []string{
				"validation-1", "validation-2",
				"callback-1", "callback-2",
			},
		},
		{
			name:              "disable succeeds",
			value:             "false",
			validationResults: []error{nil, nil},
			callbackResults:   []error{nil, nil},
			wantCalls: []string{
				"validation-1", "validation-2",
				"callback-1", "callback-2",
			},
		},
		{
			name:              "enable stops after validation error",
			value:             "true",
			validationResults: []error{nil, firstErr, secondErr},
			callbackResults:   []error{nil},
			wantCalls:         []string{"validation-1", "validation-2"},
			wantCause:         firstErr,
		},
		{
			name:              "disable collects validation errors",
			value:             "false",
			validationResults: []error{nil, firstErr, secondErr},
			callbackResults:   []error{nil},
			wantCalls: []string{
				"validation-1", "validation-2", "validation-3",
			},
			wantMessages: []string{
				"running validations:",
				firstErr.Error(),
				secondErr.Error(),
			},
		},
		{
			name:              "enable stops after callback error",
			value:             "true",
			validationResults: []error{nil},
			callbackResults:   []error{nil, firstErr, secondErr},
			wantCalls:         []string{"validation-1", "callback-1", "callback-2"},
			wantCause:         firstErr,
		},
		{
			name:              "disable collects callback errors",
			value:             "false",
			validationResults: []error{nil},
			callbackResults:   []error{nil, firstErr, secondErr},
			wantCalls: []string{
				"validation-1",
				"callback-1", "callback-2", "callback-3",
			},
			wantMessages: []string{
				"running callbacks:",
				firstErr.Error(),
				secondErr.Error(),
			},
		},
		{
			name:              "enable stops after validation skip",
			value:             "true",
			validationResults: []error{nil, ErrSkipThisAddon, nil},
			callbackResults:   []error{nil},
			wantCalls:         []string{"validation-1", "validation-2"},
			wantCause:         ErrSkipThisAddon,
		},
		{
			name:              "disable stops after validation skip",
			value:             "false",
			validationResults: []error{nil, ErrSkipThisAddon, nil},
			callbackResults:   []error{nil},
			wantCalls:         []string{"validation-1", "validation-2"},
			wantCause:         ErrSkipThisAddon,
		},
		{
			name:              "enable stops after callback skip",
			value:             "true",
			validationResults: []error{nil},
			callbackResults:   []error{nil, ErrSkipThisAddon, nil},
			wantCalls:         []string{"validation-1", "callback-1", "callback-2"},
			wantCause:         ErrSkipThisAddon,
		},
		{
			name:              "disable stops after callback skip",
			value:             "false",
			validationResults: []error{nil},
			callbackResults:   []error{nil, ErrSkipThisAddon, nil},
			wantCalls:         []string{"validation-1", "callback-1", "callback-2"},
			wantCause:         ErrSkipThisAddon,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string

			// Each fake function records its name and returns its configured result.
			makeFunctions := func(prefix string, results []error) []setFn {
				fns := make([]setFn, len(results))
				for i, result := range results {
					name := fmt.Sprintf("%s-%d", prefix, i+1)
					fns[i] = func(
						_ *config.ClusterConfig,
						_, _ string,
						_ *run.CommandOptions,
					) error {
						calls = append(calls, name)
						return result
					}
				}
				return fns
			}

			addon := &Addon{
				name:        "test-callback-policy",
				validations: makeFunctions("validation", tt.validationResults),
				callbacks:   makeFunctions("callback", tt.callbackResults),
			}

			// Restore the global registry after each case.
			// These tests must not run in parallel.
			originalAddons := Addons
			Addons = append([]*Addon{addon}, originalAddons...)
			t.Cleanup(func() {
				Addons = originalAddons
			})

			cc := &config.ClusterConfig{Name: "test-profile"}
			err := RunCallbacks(cc, addon.name, tt.value, &run.CommandOptions{})

			// Check exactly which functions ran and in what order.
			if diff := cmp.Diff(tt.wantCalls, calls); diff != "" {
				t.Errorf("call order mismatch (-want +got):\n%s", diff)
			}

			// Check whether an error was expected.
			wantError := tt.wantCause != nil || len(tt.wantMessages) > 0
			if (err != nil) != wantError {
				t.Fatalf("error = %v, want error: %t", err, wantError)
			}

			// Check preserved error identity for fail-fast and skip cases.
			if tt.wantCause != nil && !errors.Is(err, tt.wantCause) {
				t.Errorf("error = %v, want cause %v", err, tt.wantCause)
			}

			// invokeAll combines ordinary errors as text.
			for _, message := range tt.wantMessages {
				if !strings.Contains(err.Error(), message) {
					t.Errorf("error %q does not contain %q", err, message)
				}
			}
		})
	}
}
