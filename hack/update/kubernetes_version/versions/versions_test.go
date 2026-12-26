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

package versions

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOldestSupportedVersion(t *testing.T) {
	tests := []struct {
		name          string
		stableVersion string
		want          string
	}{
		{
			name:          "v1.37.0 yields v1.35.0",
			stableVersion: "v1.37.0",
			want:          "v1.35.0",
		},
		{
			name:          "patch release preserves patch 0 for oldest",
			stableVersion: "v1.37.4",
			want:          "v1.35.0",
		},
		{
			name:          "v1.38.0 yields v1.36.0",
			stableVersion: "v1.38.0",
			want:          "v1.36.0",
		},
		{
			name:          "v1.39.2 yields v1.37.0",
			stableVersion: "v1.39.2",
			want:          "v1.37.0",
		},
		{
			name:          "minimum supported minor boundary",
			stableVersion: "v1.2.0",
			want:          "v1.0.0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := OldestSupportedVersion(tc.stableVersion)
			if err != nil {
				t.Fatalf("OldestSupportedVersion(%q) unexpected error: %v", tc.stableVersion, err)
			}
			if got != tc.want {
				t.Errorf("OldestSupportedVersion(%q) = %q, want %q", tc.stableVersion, got, tc.want)
			}
		})
	}
}

func TestOldestSupportedVersionInvalid(t *testing.T) {
	tests := []struct {
		name          string
		stableVersion string
	}{
		{
			name:          "minor too small",
			stableVersion: "v1.1.0",
		},
		{
			name:          "missing v prefix",
			stableVersion: "1.38.0",
		},
		{
			name:          "empty version",
			stableVersion: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := OldestSupportedVersion(tc.stableVersion); err == nil {
				t.Errorf("OldestSupportedVersion(%q) = %q, want error", tc.stableVersion, got)
			}
		})
	}
}

func TestPruneOldTestData(t *testing.T) {
	dir := t.TempDir()

	// Create versioned directories, an unrelated directory, and a regular file.
	for _, sub := range []string{"v1.9", "v1.34", "v1.35", "v1.36", "v1.37", "v1.38", "v1.39", "misc"} {
		subDir := filepath.Join(dir, sub)
		if err := os.Mkdir(subDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
		if err := os.WriteFile(filepath.Join(subDir, "default.yaml"), []byte("test"), 0o644); err != nil {
			t.Fatalf("write file in %s: %v", sub, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("keep"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}

	pruned, err := PruneOldTestData(dir, "v1.36.0")
	if err != nil {
		t.Fatalf("PruneOldTestData() error = %v", err)
	}

	wantPruned := []string{"v1.34", "v1.35", "v1.9"}
	if !reflect.DeepEqual(pruned, wantPruned) {
		t.Errorf("PruneOldTestData() pruned = %v, want %v", pruned, wantPruned)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(): %v", err)
	}
	var remaining []string
	for _, e := range entries {
		remaining = append(remaining, e.Name())
	}
	wantRemaining := []string{"README.md", "misc", "v1.36", "v1.37", "v1.38", "v1.39"}
	if !reflect.DeepEqual(remaining, wantRemaining) {
		t.Errorf("remaining entries = %v, want %v", remaining, wantRemaining)
	}
}

func TestPruneOldTestDataInvalidVersion(t *testing.T) {
	dir := t.TempDir()
	if _, err := PruneOldTestData(dir, "not-a-version"); err == nil {
		t.Fatal("PruneOldTestData() error = nil, want error for invalid version")
	}
}
