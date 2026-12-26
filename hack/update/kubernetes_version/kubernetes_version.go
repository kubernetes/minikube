/*
Copyright 2020 The Kubernetes Authors All rights reserved.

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

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"golang.org/x/mod/semver"
	"k8s.io/klog/v2"

	"k8s.io/minikube/hack/update"
	"k8s.io/minikube/hack/update/kubernetes_version/versions"

	"k8s.io/minikube/pkg/minikube/constants"
)

const (
	// default context timeout
	cxTimeout = 5 * time.Minute
)

var (
	schema = map[string]update.Item{
		"pkg/minikube/constants/constants.go": {
			Replace: map[string]string{
				`DefaultKubernetesVersion = ".*`: `DefaultKubernetesVersion = "{{.StableVersion}}"`,
				`NewestKubernetesVersion = ".*`:  `NewestKubernetesVersion = "{{.LatestVersion}}"`,
				`OldestKubernetesVersion = ".*`:  `OldestKubernetesVersion = "{{.OldestVersion}}"`,
			},
		},
		"site/content/en/docs/commands/start.md": {
			Replace: map[string]string{
				`'stable' for .*,`:  `'stable' for {{.StableVersion}},`,
				`'latest' for .*\)`: `'latest' for {{.LatestVersion}})`,
			},
		},
	}
)

// Data holds greatest current stable release and greatest latest rc or beta pre-release Kubernetes versions
type Data struct {
	StableVersion   string
	LatestVersion   string
	OldestVersion   string
	LatestVersionMM string // LatestVersion in <major>.<minor> format
	// for testdata: if StableVersion greater than 'LatestVersionMM.0' exists, LatestVersionP0 is 'LatestVersionMM.0', otherwise LatestVersionP0 is LatestVersion.
	LatestVersionP0  string
	CurrentVersionMM string
	CurrentVersionP0 string
}

func main() {
	// set a context with defined timeout
	ctx, cancel := context.WithTimeout(context.Background(), cxTimeout)
	defer cancel()

	// get Kubernetes versions from GitHub Releases
	stable, latest, latestMM, latestP0, err := k8sVersions(ctx, "kubernetes", "kubernetes")
	if err != nil || !semver.IsValid(stable) || !semver.IsValid(latest) || !semver.IsValid(latestMM) || !semver.IsValid(latestP0) {
		klog.Fatalf("Unable to get Kubernetes versions: %v", err)
	}
	oldest, err := versions.OldestSupportedVersion(stable)
	if err != nil {
		klog.Fatalf("Unable to calculate oldest supported Kubernetes version: %v", err)
	}
	data := Data{
		StableVersion:   stable,
		LatestVersion:   latest,
		OldestVersion:   oldest,
		LatestVersionMM: latestMM,
		LatestVersionP0: latestP0,
	}

	addTestDataItemsToSchema(latestMM, "{{.LatestVersionMM}}", "{{.LatestVersionP0}}")
	updateCurrentTestDataFiles(latestMM, &data)

	// Print PR title for GitHub action.
	fmt.Printf("Bump Kubernetes version default: %s and latest: %s\n", data.StableVersion, data.LatestVersion)

	if err := update.Apply(schema, data); err != nil {
		klog.Fatalf("unable to apply update: %v", err)
	}

	testdataDir := filepath.Join(update.FSRoot, "pkg/minikube/bootstrapper/bsutil/testdata")
	pruned, err := versions.PruneOldTestData(testdataDir, data.OldestVersion)
	for _, dir := range pruned {
		klog.Infof("Pruned old testdata directory: %s", dir)
	}
	if err != nil {
		klog.Fatalf("unable to prune old testdata: %v", err)
	}
}

// k8sVersions returns Kubernetes versions.
func k8sVersions(ctx context.Context, owner, repo string) (stable, latest, latestMM, latestP0 string, err error) {
	// get Kubernetes versions from GitHub Releases
	stableRls, latestRls, _, err := update.GHReleases(ctx, owner, repo)
	stable = stableRls.Tag
	latest = latestRls.Tag
	if err != nil || !semver.IsValid(stable) || !semver.IsValid(latest) {
		return "", "", "", "", err
	}
	latestMM = semver.MajorMinor(latest)
	latestP0 = latestMM + ".0"
	if semver.Compare(stable, latestP0) == -1 {
		latestP0 = latest
	}
	return stable, latest, latestMM, latestP0, nil
}

// addTestDataItemsToSchema populates the schema map with testdata file targets for a given major-minor version.
func addTestDataItemsToSchema(versionMM string, mmVar string, p0Var string) {
	tmplDir := "update/kubernetes_version/templates/v1beta4"
	if semver.Compare(versionMM, "v1.36") >= 0 {
		tmplDir = "update/kubernetes_version/templates/v1beta4-v1.36+"
	}

	files := []string{
		"containerd-api-port.yaml",
		"containerd-pod-network-cidr.yaml",
		"containerd.yaml",
		"crio-options-gates.yaml",
		"crio.yaml",
		"default.yaml",
		"dns.yaml",
		"etcd-extra-args.yaml",
		"image-repository.yaml",
		"options.yaml",
	}

	for _, f := range files {
		targetPath := fmt.Sprintf("pkg/minikube/bootstrapper/bsutil/testdata/%s/%s", mmVar, f)
		schema[targetPath] = update.Item{
			Content: update.Loadf(fmt.Sprintf("%s/%s", tmplDir, f)),
			Replace: map[string]string{
				`kubernetesVersion:.*`: fmt.Sprintf("kubernetesVersion: %s", p0Var),
			},
		}
	}
}

// updateCurrentTestDataFiles the point of this function it to update the testdata files for the current `NewestKubernetesVersion`
// otherwise, we can run into an issue where there's a new Kubernetes minor version, so the existing testdata files are ignored
// but they're not ending in `.0` and are potentially ending with a prerelease tag such as `v1.29.0-rc.2`, resulting in the unit
// tests failing and requiring manual intervention to correct the testdata files.
func updateCurrentTestDataFiles(latestMM string, data *Data) {
	currentMM := semver.MajorMinor(constants.NewestKubernetesVersion)

	// if we're still on the same version, skip and we're already going to update these testdata files
	if currentMM == latestMM {
		return
	}

	data.CurrentVersionMM = currentMM
	data.CurrentVersionP0 = currentMM + ".0"

	addTestDataItemsToSchema(currentMM, "{{.CurrentVersionMM}}", "{{.CurrentVersionP0}}")
}
