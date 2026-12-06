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

package download

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"

	"k8s.io/klog/v2"
	"k8s.io/minikube/pkg/version"
)

const (
	githubReleasesBaseURL = "https://github.com/kubernetes/minikube/releases"
	gcsReleasesBaseURL    = "https://storage.googleapis.com/minikube/releases"
)

// licensesTarballURL returns the URL for the licenses tarball,
// with a fallback to Google Cloud Storage.
func licensesTarballURL() string {
	return licensesTarballURLForVersion(version.GetVersion(), http.DefaultClient, githubReleasesBaseURL)
}

func licensesTarballURLForVersion(ver string, client *http.Client, githubBaseURL string) string {
	var githubURL, gcsURL string
	// When version is unset (e.g. shallow CI clones or local `go build`), fetch the latest release's licenses.
	if ver == "" || ver == version.UnsetVersion {
		githubURL = fmt.Sprintf("%s/latest/download/licenses.tar.gz", githubBaseURL)
		gcsURL = fmt.Sprintf("%s/latest/licenses.tar.gz", gcsReleasesBaseURL)
	} else {
		githubURL = fmt.Sprintf("%s/download/%s/licenses.tar.gz", githubBaseURL, ver)
		gcsURL = fmt.Sprintf("%s/%s/licenses.tar.gz", gcsReleasesBaseURL, ver)
	}

	// Try GitHub first. (check if the URL is reachable without downloading the file)
	resp, err := client.Head(githubURL)
	if err == nil {
		defer func() {
			if closeErr := resp.Body.Close(); closeErr != nil {
				klog.Warningf("Failed to close response body: %v", closeErr)
			}
		}()
		if resp.StatusCode == http.StatusOK {
			return githubURL
		}
		klog.Warningf("Failed to find licenses on GitHub (HTTP %d), falling back to Google Cloud Storage", resp.StatusCode)
	} else {
		klog.Warningf("Failed to find licenses on GitHub (%s), falling back to Google Cloud Storage", err)
	}

	// Fallback to Google Cloud Storage.
	return gcsURL
}

// Licenses downloads the licenses tarball and extracts its contents to the specified directory.
func Licenses(dir string) error {
	url := licensesTarballURL()

	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("failed to download licenses from %s: %v", url, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			klog.Warningf("Failed to close response body: %v", err)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download request to %s did not return a 200, received: %d", url, resp.StatusCode)
	}

	tempFile, err := os.CreateTemp("", "licenses-*.tar.gz")
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %v", err)
	}
	defer func() {
		if err := os.Remove(tempFile.Name()); err != nil {
			klog.Warningf("Failed to remove temp file %s: %v", tempFile.Name(), err)
		}
	}()
	defer func() {
		if err := tempFile.Close(); err != nil {
			klog.Warningf("Failed to close temp file %s: %v", tempFile.Name(), err)
		}
	}()

	if _, err := io.Copy(tempFile, resp.Body); err != nil {
		return fmt.Errorf("failed to copy downloaded content from %s: %v", url, err)
	}

	// Create the directory if it doesn't exist
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory %s: %v", dir, err)
	}

	if err := exec.Command("tar", "-xvzf", tempFile.Name(), "-C", dir).Run(); err != nil {
		return fmt.Errorf("failed to untar licenses: %v", err)
	}

	return nil
}
