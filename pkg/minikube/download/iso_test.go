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

package download

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"k8s.io/minikube/pkg/minikube/build"
	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/version"
)

const testISOURL = "https://example.com/minikube-v1.40.0-amd64.iso"

// testISOPath returns where testISOURL is cached.
func testISOPath() string {
	return filepath.Join(detect.ISOCacheDir(), "minikube-v1.40.0-amd64.iso")
}

// checkISO checks that ISO() returned the cached file and that it has content.
func checkISO(t *testing.T, got, content string) {
	t.Helper()
	want := fileURI(testISOPath())
	if got != want {
		t.Errorf("ISO() = %q, want %q", got, want)
	}
	data, err := os.ReadFile(testISOPath())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Errorf("cached ISO content = %q, want %q", data, content)
	}
}

func TestISOArtifact(t *testing.T) {
	v := version.GetISOVersion()
	arch := runtime.GOARCH
	want := Artifact{
		Version: v,
		Sources: []build.Source{
			{
				Type: build.SourceHTTPS,
				URL:  "https://storage.googleapis.com/minikube-builds/iso/24243/minikube-" + v + "-" + arch + ".iso",
			},
			{
				Type: build.SourceHTTPS,
				URL:  "https://github.com/kubernetes/minikube/releases/download/" + v + "/minikube-" + v + "-" + arch + ".iso",
			},
			{
				Type: build.SourceHTTPS,
				URL:  "https://kubernetes.oss-cn-hangzhou.aliyuncs.com/minikube/iso/minikube-" + v + "-" + arch + ".iso",
			},
		},
		externalChecksum: true,
	}
	if got := ISOArtifact(); !reflect.DeepEqual(got, want) {
		t.Errorf("ISOArtifact() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestISOFile(t *testing.T) {
	setupTestMiniHome(t)
	DownloadMock = func(_, _ string) error {
		return errors.New("file URLs must not be downloaded")
	}

	isoURL := "file:///path/to/minikube-amd64.iso"
	iso := Artifact{Sources: []build.Source{{Type: build.SourceFile, URL: isoURL}}}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	if got != isoURL {
		t.Errorf("ISO() = %q, want %q", got, isoURL)
	}
}

func TestISOCached(t *testing.T) {
	setupTestMiniHome(t)
	DownloadMock = func(_, _ string) error {
		return errors.New("cached ISO must not be downloaded")
	}
	if err := os.MkdirAll(filepath.Dir(testISOPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testISOPath(), []byte("cached"), 0o644); err != nil {
		t.Fatal(err)
	}

	iso := Artifact{Sources: []build.Source{{Type: build.SourceHTTPS, URL: testISOURL}}}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	checkISO(t, got, "cached")
}

func TestISONoChecksum(t *testing.T) {
	setupTestMiniHome(t)
	DownloadMock = func(src, dst string) error {
		if src != testISOURL {
			t.Errorf("downloaded %q, want %q", src, testISOURL)
		}
		return os.WriteFile(dst, []byte("iso"), 0o644)
	}

	iso := Artifact{Sources: []build.Source{{Type: build.SourceHTTPS, URL: testISOURL}}}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	checkISO(t, got, "iso")
}

func TestISOExternalChecksum(t *testing.T) {
	setupTestMiniHome(t)
	want := testISOURL + "?checksum=file:" + testISOURL + ".sha256"
	DownloadMock = func(src, dst string) error {
		if src != want {
			t.Errorf("downloaded %q, want %q", src, want)
		}
		return os.WriteFile(dst, []byte("iso"), 0o644)
	}

	iso := Artifact{
		Sources:          []build.Source{{Type: build.SourceHTTPS, URL: testISOURL}},
		externalChecksum: true,
	}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	checkISO(t, got, "iso")
}

func TestISODigest(t *testing.T) {
	setupTestMiniHome(t)
	want := testISOURL + "?checksum=sha256:abc"
	DownloadMock = func(src, dst string) error {
		if src != want {
			t.Errorf("downloaded %q, want %q", src, want)
		}
		return os.WriteFile(dst, []byte("iso"), 0o644)
	}

	// The digest is used instead of the external checksum.
	iso := Artifact{
		Sources:          []build.Source{{Type: build.SourceHTTPS, URL: testISOURL}},
		Digests:          &Digests{Image: "sha256:abc"},
		externalChecksum: true,
	}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	checkISO(t, got, "iso")
}

func TestISONextSource(t *testing.T) {
	setupTestMiniHome(t)
	first := true
	DownloadMock = func(_, dst string) error {
		if first {
			first = false
			return errors.New("no download for you!")
		}
		return os.WriteFile(dst, []byte("content of the second url"), 0o644)
	}

	iso := Artifact{Sources: []build.Source{
		{Type: build.SourceHTTPS, URL: "https://mirror1.example.com/minikube-v1.40.0-amd64.iso"},
		{Type: build.SourceHTTPS, URL: "https://mirror2.example.com/minikube-v1.40.0-amd64.iso"},
	}}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	checkISO(t, got, "content of the second url")
}

func TestISOAllSourcesFail(t *testing.T) {
	setupTestMiniHome(t)
	DownloadMock = func(_, _ string) error {
		return errors.New("no download for you!")
	}

	iso := Artifact{Sources: []build.Source{{Type: build.SourceHTTPS, URL: testISOURL}}}
	if _, err := ISO(iso); err == nil {
		t.Fatal("ISO() did not fail")
	}
	if _, err := os.Stat(testISOPath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ISO was cached after a failed download: %v", err)
	}
}
