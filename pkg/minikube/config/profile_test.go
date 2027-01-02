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

package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/out/register"
)

// TestListProfiles uses a different MINIKUBE_HOME with rest of tests since it relies on file list index
func TestListProfiles(t *testing.T) {
	miniDir, err := filepath.Abs("./testdata/profile/.minikube")
	if err != nil {
		t.Errorf("error getting dir path for ./testdata/.minikube : %v", err)
	}
	// test cases for valid profiles
	var testCasesValidProfs = []struct {
		index      int
		expectName string
		vmDriver   string
	}{
		{0, "p1", "vfkit"},
		{1, "p2_newformat", "virtualbox"},
	}

	// test cases for invalid profiles
	var testCasesInValidProfs = []struct {
		index      int
		expectName string
		vmDriver   string
	}{
		{0, "p3_empty", ""},
		{1, "p4_invalid_file", ""},
		{2, "p5_partial_config", ""},
	}

	DockerContainers = func() ([]string, error) {
		return []string{}, nil
	}
	val, inv, err := ListProfiles(miniDir)

	num := len(testCasesValidProfs) + len(testCasesInValidProfs)
	if num != len(val)+len(inv) {
		t.Errorf("ListProfiles length = %d, expected %d\nvalid: %v\ninvalid: %v\n", len(val)+len(inv), num, val, inv)
	}

	for _, tt := range testCasesValidProfs {
		if val[tt.index].Name != tt.expectName {
			t.Errorf("expected %s got %v", tt.expectName, val[tt.index].Name)
		}
		if val[tt.index].Config.Driver != tt.vmDriver {
			t.Errorf("expected %s got %v", tt.vmDriver, val[tt.index].Config.Driver)
		}

	}

	// making sure it returns the invalid profiles
	for _, tt := range testCasesInValidProfs {
		if inv[tt.index].Name != tt.expectName {
			t.Errorf("expected %s got %v", tt.expectName, inv[tt.index].Name)
		}
	}

	if err != nil {
		t.Errorf("error listing profiles %v", err)
	}
}

func TestKubeconfigFailureReason(t *testing.T) {
	err := fmt.Errorf("read: %w", &os.PathError{Op: "open", Path: "config", Err: os.ErrPermission})
	if got := kubeconfigFailureReason(err); got != os.ErrPermission.Error() {
		t.Fatalf("unexpected file error: %q", got)
	}
	if got := kubeconfigFailureReason(fmt.Errorf("decode data: private fixture")); got != "invalid kubeconfig format" {
		t.Fatalf("unexpected format error: %q", got)
	}
}

func TestBrokenKubeconfigOnlyAllowsDisplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("not: [valid"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	old := DockerContainers
	t.Cleanup(func() { DockerContainers = old })
	DockerContainers = func() ([]string, error) { return nil, nil }
	home := filepath.Join("testdata", "profile", ".minikube")
	if valid, invalid, err := ListProfiles(home); err == nil || valid != nil || invalid != nil {
		t.Fatalf("bulk callers must receive an error and no profiles: %v, %v, %v", valid, invalid, err)
	}
	valid, invalid, err := ListProfilesForDisplay(home)
	if err != nil || len(valid) != 2 || len(invalid) != 3 {
		t.Fatalf("display should retain local profiles: %v, %v, %v", valid, invalid, err)
	}
	for _, p := range valid {
		if p.ActiveKubeContext {
			t.Errorf("unexpected active context for %s", p.Name)
		}
	}
}

func TestBrokenKubeconfigJSONWarning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("not: [valid"), 0600); err != nil {
		t.Fatal(err)
	}
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	var events bytes.Buffer
	oldErr, oldJSON := os.Stderr, out.JSON
	t.Cleanup(func() {
		register.SetOutputFile(os.Stdout)
		os.Stderr = oldErr
		out.SetJSON(oldJSON)
		stderr.Close()
	})
	os.Stderr = stderr
	out.SetJSON(true)
	register.SetOutputFile(&events)
	if _, _, err := profilesFromNames(nil, "", path, true); err != nil {
		t.Fatal(err)
	}
	if events.Len() != 0 {
		t.Errorf("unexpected event before profile JSON: %s", events.String())
	}
	warning, err := os.ReadFile(stderr.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(warning), path) || !strings.Contains(string(warning), "invalid kubeconfig format") {
		t.Errorf("missing stderr warning: %q", warning)
	}
}

func TestProfilesFromNamesKubeconfig(t *testing.T) {
	home := filepath.Join("testdata", "profile", ".minikube")
	for _, tc := range []struct {
		name, config, wantContext string
	}{
		{"invalid", "not: [valid", ""},
		{"missing", "", ""},
		{"valid", "apiVersion: v1\nkind: Config\ncurrent-context: p2_newformat\n", "p2_newformat"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config")
			if tc.config != "" {
				if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
					t.Fatal(err)
				}
			}
			valid, invalid, err := profilesFromNames([]string{"p1", "p2_newformat", "p3_empty"}, "p1", path, true, home)
			if err != nil {
				t.Fatal(err)
			}
			if len(valid) != 2 || len(invalid) != 1 || invalid[0].Name != "p3_empty" {
				t.Fatalf("unexpected profiles: valid=%v invalid=%v", valid, invalid)
			}
			for _, p := range valid {
				if p.Active != (p.Name == "p1") || p.ActiveKubeContext != (p.Name == tc.wantContext) {
					t.Errorf("%s: active=%t, active context=%t", p.Name, p.Active, p.ActiveKubeContext)
				}
			}
		})
	}
}

func TestProfileNameValid(t *testing.T) {
	var testCases = map[string]bool{
		"profile":             true,
		"pro-file":            true,
		"profile1":            true,
		"pro-file1":           true,
		"1st-profile":         true,
		"1st-2nd-3rd-profile": true,
		"12567":               true,
		"111":                 true,

		"1":                false,
		"n":                false,
		"pro file":         false,
		"pro-file-":        false,
		"-profile":         false,
		"meaningful_name":  false,
		"meaningful_name@": false,
		"n_a_m_e_2":        false,
		"_name":            false,
		"N__a.M--E12567":   false,
	}

	for name, exp := range testCases {

		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := ProfileNameValid(name)
			if got != exp {
				t.Errorf("expected ProfileNameValid(%s)=%t but got %t ", name, exp, got)
			}
		})
	}
}

func TestProfileNameInReservedKeywords(t *testing.T) {
	var testCases = []struct {
		name     string
		expected bool
	}{
		{"start", true},
		{"stop", true},
		{"status", true},
		{"delete", true},
		{"config", true},
		{"open", true},
		{"profile", true},
		{"addons", true},
		{"cache", true},
		{"logs", true},
		{"myprofile", false},
		{"log", false},
	}
	for _, tt := range testCases {
		got := ProfileNameInReservedKeywords(tt.name)
		if got != tt.expected {
			t.Errorf("expected ProfileNameInReservedKeywords(%s)=%t but got %t ", tt.name, tt.expected, got)
		}
	}
}

func TestProfileExists(t *testing.T) {
	miniDir, err := filepath.Abs("./testdata/.minikube")
	if err != nil {
		t.Errorf("error getting dir path for ./testdata/.minikube : %v", err)
	}

	var testCases = []struct {
		name     string
		expected bool
	}{
		{"p1", true},
		{"p2_newformat", true},
		{"p3_empty", true},
		{"p4_invalid_file", true},
		{"p5_partial_config", true},
		{"p6_no_file", false},
	}
	for _, tt := range testCases {
		got := ProfileExists(tt.name, miniDir)
		if got != tt.expected {
			t.Errorf("expected ProfileExists(%q,%q)=%t but got %t ", tt.name, miniDir, tt.expected, got)
		}

	}

}

func TestCreateEmptyProfile(t *testing.T) {
	miniDir, err := filepath.Abs("./testdata/.minikube")
	if err != nil {
		t.Errorf("error getting dir path for ./testdata/.minikube : %v", err)
	}

	var testCases = []struct {
		name      string
		expectErr bool
	}{
		{"p13", false},
		{"p_13", false},
	}
	for _, tc := range testCases {
		n := tc.name // capturing  loop variable
		gotErr := CreateEmptyProfile(n, miniDir)
		if gotErr != nil && tc.expectErr == false {
			t.Errorf("expected CreateEmptyProfile not to error but got err=%v", gotErr)
		}

		defer func() { // tear down
			err := DeleteProfile(n, miniDir)
			if err != nil {
				t.Errorf("error test tear down %v", err)
			}
		}()

	}

}

func TestCreateProfile(t *testing.T) {
	miniDir, err := filepath.Abs("./testdata/.minikube")
	if err != nil {
		t.Errorf("error getting dir path for ./testdata/.minikube : %v", err)
	}

	var testCases = []struct {
		name      string
		cfg       *ClusterConfig
		expectErr bool
	}{
		{"p_empty_config", &ClusterConfig{}, false},
		{"p_partial_config", &ClusterConfig{KubernetesConfig: KubernetesConfig{
			ShouldLoadCachedImages: false}}, false},
		{"p_partial_config2", &ClusterConfig{
			KeepContext: false, KubernetesConfig: KubernetesConfig{
				ShouldLoadCachedImages: false}}, false},
	}
	for _, tc := range testCases {
		n := tc.name // capturing  loop variable
		gotErr := SaveProfile(n, tc.cfg, miniDir)
		if gotErr != nil && tc.expectErr == false {
			t.Errorf("expected CreateEmptyProfile not to error but got err=%v", gotErr)
		}

		defer func() { // tear down

			err := DeleteProfile(n, miniDir)
			if err != nil {
				t.Errorf("error test tear down %v", err)
			}
		}()
	}

}

func TestDeleteProfile(t *testing.T) {
	miniDir, err := filepath.Abs("./testdata/.minikube")
	if err != nil {
		t.Errorf("error getting dir path for ./testdata/.minikube : %v", err)
	}

	err = CreateEmptyProfile("existing_prof", miniDir)
	if err != nil {
		t.Errorf("error setting up TestDeleteProfile %v", err)
	}

	var testCases = []struct {
		name      string
		expectErr bool
	}{
		{"existing_prof", false},
		{"non_existing_prof", false},
	}
	for _, tc := range testCases {
		gotErr := DeleteProfile(tc.name, miniDir)
		if gotErr != nil && tc.expectErr == false {
			t.Errorf("expected CreateEmptyProfile not to error but got err=%v", gotErr)
		}
	}

}

func TestGetPrimaryControlPlane(t *testing.T) {
	miniDir, err := filepath.Abs("./testdata/.minikube")
	if err != nil {
		t.Errorf("error getting dir path for ./testdata/.minikube : %v", err)
	}

	var tests = []struct {
		description  string
		profile      string
		expectedIP   string
		expectedPort int
		expectedName string
	}{
		{"new style", "p2_newformat", "192.168.59.136", 8443, "m01"},
	}

	for _, tc := range tests {
		t.Run(tc.description, func(t *testing.T) {
			cc, err := DefaultLoader.LoadConfigFromFile(tc.profile, miniDir)
			if err != nil {
				t.Fatalf("Failed to load config for %s", tc.description)
			}

			// get control-plane node
			viper.Set(ProfileName, tc.profile)
			n, err := ControlPlane(*cc)
			if err != nil {
				t.Fatalf("Unexpected error getting primary control plane: %v", err)
			}

			if n.Name != tc.expectedName {
				t.Errorf("Unexpected name. expected: %s, got: %s", tc.expectedName, n.Name)
			}

			if n.IP != tc.expectedIP {
				t.Errorf("Unexpected name. expected: %s, got: %s", tc.expectedIP, n.IP)
			}

			if n.Port != tc.expectedPort {
				t.Errorf("Unexpected name. expected: %d, got: %d", tc.expectedPort, n.Port)
			}
		})
	}
}
