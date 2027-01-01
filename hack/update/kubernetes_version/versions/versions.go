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
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

// SupportedMinorVersions is the number of Kubernetes minor releases supported
// by minikube, matching the upstream Kubernetes release support window (N, N-1, N-2).
const SupportedMinorVersions = 3

// OldestSupportedVersion computes OldestKubernetesVersion (N-2, patch 0) from
// the default stable Kubernetes version (N).
// For example, "v1.38.0" or "v1.38.4" returns "v1.36.0".
func OldestSupportedVersion(stableVersion string) (string, error) {
	if !semver.IsValid(stableVersion) {
		return "", fmt.Errorf("invalid stable Kubernetes version %q", stableVersion)
	}

	mm := semver.MajorMinor(stableVersion)
	parts := strings.Split(strings.TrimPrefix(mm, "v"), ".")
	if len(parts) != 2 {
		return "", fmt.Errorf("unexpected major.minor format %q from %q", mm, stableVersion)
	}

	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return "", fmt.Errorf("parsing major version in %q: %w", stableVersion, err)
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return "", fmt.Errorf("parsing minor version in %q: %w", stableVersion, err)
	}

	offset := SupportedMinorVersions - 1
	if minor < offset {
		return "", fmt.Errorf("cannot calculate oldest supported version from %q: minor version %d is smaller than %d", stableVersion, minor, offset)
	}

	return fmt.Sprintf("v%d.%d.0", major, minor-offset), nil
}

// PruneOldTestData removes versioned subdirectories (v<major>.<minor>) in
// testdataDir that are older than oldestVersion, returning the names of the
// pruned directories. Non-directory entries and directories that do not match
// a v<major>.<minor> version name are left untouched.
func PruneOldTestData(testdataDir, oldestVersion string) ([]string, error) {
	if !semver.IsValid(oldestVersion) {
		return nil, fmt.Errorf("invalid oldest Kubernetes version %q", oldestVersion)
	}

	oldestMM := semver.MajorMinor(oldestVersion)
	entries, err := os.ReadDir(testdataDir)
	if err != nil {
		return nil, fmt.Errorf("reading testdata directory %q: %w", testdataDir, err)
	}

	var pruned []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !semver.IsValid(name) || semver.MajorMinor(name) != name {
			continue
		}
		if semver.Compare(name, oldestMM) < 0 {
			if err := os.RemoveAll(filepath.Join(testdataDir, name)); err != nil {
				return pruned, fmt.Errorf("removing old testdata directory %q: %w", name, err)
			}
			pruned = append(pruned, name)
		}
	}

	return pruned, nil
}
