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

package versionlist

import (
	"reflect"
	"testing"
)

func TestTrimKubernetesVersions(t *testing.T) {
	tests := []struct {
		name          string
		oldestVersion string
		releases      []string
		want          []string
	}{
		{
			name:          "keeps supported versions and newer prereleases",
			oldestVersion: "v1.35.0",
			releases: []string{
				"v1.39.0-alpha.1",
				"v1.38.0",
				"v1.37.4",
				"v1.36.8",
				"v1.35.12",
				"v1.35.0",
				"v1.35.0-rc.1",
				"v1.34.13",
			},
			want: []string{
				"v1.39.0-alpha.1",
				"v1.38.0",
				"v1.37.4",
				"v1.36.8",
				"v1.35.12",
				"v1.35.0",
			},
		},
		{
			name:          "after oldest version advances to v1.36.0",
			oldestVersion: "v1.36.0",
			releases: []string{
				"v1.39.0-alpha.1",
				"v1.38.0",
				"v1.38.0-alpha.1",
				"v1.37.0",
				"v1.36.4",
				"v1.36.0",
				"v1.36.0-rc.1",
				"v1.35.12",
			},
			want: []string{
				"v1.39.0-alpha.1",
				"v1.38.0",
				"v1.38.0-alpha.1",
				"v1.37.0",
				"v1.36.4",
				"v1.36.0",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := TrimKubernetesVersions(tt.releases, tt.oldestVersion)
			if err != nil {
				t.Fatalf("TrimKubernetesVersions() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("TrimKubernetesVersions() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTrimKubernetesVersionsInvalid(t *testing.T) {
	tests := []struct {
		name          string
		oldestVersion string
		releases      []string
	}{
		{
			name:          "invalid oldest version",
			oldestVersion: "not-a-version",
			releases:      []string{"v1.38.0"},
		},
		{
			name:          "no releases at or above oldest version",
			oldestVersion: "v1.38.0",
			releases:      []string{"v1.37.0", "v1.36.4"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := TrimKubernetesVersions(tt.releases, tt.oldestVersion); err == nil {
				t.Fatalf("TrimKubernetesVersions() = %v, want error", got)
			}
		})
	}
}
