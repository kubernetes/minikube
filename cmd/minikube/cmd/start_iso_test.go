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

package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/spf13/viper"
	"k8s.io/minikube/pkg/minikube/download"
)

// setISOURLs sets --iso-url for one test.
func setISOURLs(t *testing.T, urls ...string) {
	t.Helper()
	orig := viper.Get(isoURL)
	viper.Set(isoURL, urls)
	t.Cleanup(func() { viper.Set(isoURL, orig) })
}

func TestGetISOArtifactDefault(t *testing.T) {
	setISOURLs(t)
	got, err := getISOArtifact()
	if err != nil {
		t.Fatal(err)
	}
	if want := download.ISOArtifact(); !reflect.DeepEqual(got, want) {
		t.Errorf("getISOArtifact() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestGetISOArtifactURLs(t *testing.T) {
	isoPath := filepath.Join(t.TempDir(), "minikube.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileURL := "file://" + filepath.ToSlash(isoPath)

	setISOURLs(t,
		"oci://quay.io/minikube/iso@sha256:0000000000000000000000000000000000000000000000000000000000000000",
		"https://example.com/minikube.iso?token=x",
		"http://example.com/minikube.iso",
		fileURL,
	)
	got, err := getISOArtifact()
	if err != nil {
		t.Fatal(err)
	}

	// User URLs are kept as is and in order, with no version, digests or
	// checksum.
	want := download.Artifact{
		Sources: []string{
			"oci://quay.io/minikube/iso@sha256:0000000000000000000000000000000000000000000000000000000000000000",
			"https://example.com/minikube.iso?token=x",
			"http://example.com/minikube.iso",
			fileURL,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("getISOArtifact() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestGetISOArtifactMissingFile(t *testing.T) {
	setISOURLs(t, "file://"+filepath.ToSlash(filepath.Join(t.TempDir(), "missing.iso")))
	if _, err := getISOArtifact(); err == nil {
		t.Fatal("getISOArtifact() did not fail")
	}
}

// TestGetISOArtifactInvalidURL checks that --iso-url fails when parsing the
// flags for a URL that is not valid for its scheme.
func TestGetISOArtifactInvalidURL(t *testing.T) {
	for _, isoURL := range []string{
		"https://example.com/%zz",
		"https:///minikube.iso",
		"http:///minikube.iso",
		"oci://quay.io/minikube/iso",
		"oci://quay.io/minikube/iso@sha256:abc",
	} {
		t.Run(isoURL, func(t *testing.T) {
			setISOURLs(t, isoURL)
			if got, err := getISOArtifact(); err == nil {
				t.Fatalf("getISOArtifact() = %+v, want error", got)
			}
		})
	}
}

// TestGetISOArtifactUnsupportedScheme checks that --iso-url fails when parsing
// the flags for a scheme the download package does not support.
func TestGetISOArtifactUnsupportedScheme(t *testing.T) {
	for _, isoURL := range []string{
		"ftp://example.com/minikube.iso",
		"docker://quay.io/minikube/iso:v1.40.0",
	} {
		t.Run(isoURL, func(t *testing.T) {
			setISOURLs(t, isoURL)
			if got, err := getISOArtifact(); err == nil {
				t.Fatalf("getISOArtifact() = %+v, want error", got)
			}
		})
	}
}

// TestGetISOArtifactUseHTTP checks that --iso-use-http is passed to the
// download package with the --iso-url sources.
func TestGetISOArtifactUseHTTP(t *testing.T) {
	setISOURLs(t, "oci://localhost:5000/minikube/iso:v1.40.0")
	orig := viper.Get(isoUseHTTP)
	viper.Set(isoUseHTTP, true)
	t.Cleanup(func() { viper.Set(isoUseHTTP, orig) })

	got, err := getISOArtifact()
	if err != nil {
		t.Fatal(err)
	}
	if !got.UseHTTP {
		t.Error("getISOArtifact() UseHTTP = false, want true")
	}
}
