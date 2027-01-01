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
	"fmt"

	"golang.org/x/mod/semver"
)

// TrimKubernetesVersions keeps valid semantic versions at or above oldestVersion,
// preserving the input order. Versions newer than the default release (such as
// upcoming prereleases) are retained.
func TrimKubernetesVersions(versions []string, oldestVersion string) ([]string, error) {
	if !semver.IsValid(oldestVersion) {
		return nil, fmt.Errorf("invalid oldest Kubernetes version %q", oldestVersion)
	}

	trimmed := make([]string, 0, len(versions))
	for _, version := range versions {
		if !semver.IsValid(version) {
			continue
		}
		if semver.Compare(version, oldestVersion) >= 0 {
			trimmed = append(trimmed, version)
		}
	}
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("no Kubernetes releases found at or above %s", oldestVersion)
	}
	return trimmed, nil
}
