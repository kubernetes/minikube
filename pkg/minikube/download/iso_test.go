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
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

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
		Sources: []string{
			"https://storage.googleapis.com/minikube-builds/iso/24243/minikube-" + v + "-" + arch + ".iso",
			"https://github.com/kubernetes/minikube/releases/download/" + v + "/minikube-" + v + "-" + arch + ".iso",
			"https://kubernetes.oss-cn-hangzhou.aliyuncs.com/minikube/iso/minikube-" + v + "-" + arch + ".iso",
		},
		externalChecksum: true,
	}
	if got := ISOArtifact(); !reflect.DeepEqual(got, want) {
		t.Errorf("ISOArtifact() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestArtifactFromURLs(t *testing.T) {
	isoPath := filepath.Join(t.TempDir(), "minikube.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := testValid.Sources[0]
	urls := []string{
		repo + "@" + testValid.Digests.Index,
		repo + ":" + testValid.Version,
		"OCI://quay.io/minikube/test/iso:" + testValid.Version,
		"http://example.com/minikube.iso",
		"https://example.com/minikube.iso?token=x",
		"HTTP://example.com/minikube.iso",
		"HTTPS://example.com/minikube.iso",
		fileURI(isoPath),
	}
	got, err := ArtifactFromURLs(urls)
	if err != nil {
		t.Fatal(err)
	}
	want := Artifact{Sources: urls}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ArtifactFromURLs() = %+v, want %+v", got, want)
	}
}

func TestArtifactFromURLsInvalid(t *testing.T) {
	repo := testValid.Sources[0]
	type testCase struct {
		name string
		urls []string
		want string
	}
	cases := []testCase{
		{"no sources", nil, "no sources"},
		{"bad URL escape", []string{"https://example.com/%zz"}, "invalid URL escape"},
		{"HTTPS missing host", []string{"https:///minikube.iso"}, "missing host"},
		{"HTTP missing host", []string{"http:///minikube.iso"}, "missing host"},
		{"OCI port without host", []string{"oci://:5000/minikube/iso:v1"}, "missing host"},
		{"OCI missing tag or digest", []string{repo}, "missing tag or digest"},
		{"OCI digest too short", []string{repo + "@sha256:abc"}, "invalid digest"},
		{"OCI tag contains a slash", []string{repo + ":v1/40"}, "invalid tag"},
		{"unsupported FTP scheme", []string{"ftp://example.com/minikube.iso"}, "unsupported URL"},
		{"unsupported Docker scheme", []string{"docker://quay.io/minikube/iso:v1.40.0"}, "unsupported URL"},
		{"missing scheme", []string{"minikube.iso"}, "unsupported URL"},
		{"missing file", []string{fileURI(filepath.Join(t.TempDir(), "missing.iso"))}, "failed to open file"},
		{"relative file", []string{"file:minikube.iso"}, "expected an absolute path"},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases, testCase{"drive-relative file", []string{"file:///C:minikube.iso"}, "expected an absolute path"})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ArtifactFromURLs(tc.urls); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ArtifactFromURLs() error = %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestISOFile(t *testing.T) {
	setupTestMiniHome(t)
	DownloadMock = func(_, _ string) error {
		return errors.New("file URLs must not be downloaded")
	}

	isoURL := "file:///path/to/minikube-amd64.iso"
	iso := Artifact{Sources: []string{isoURL}}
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

	iso := Artifact{Sources: []string{testISOURL}}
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

	iso := Artifact{Sources: []string{testISOURL}}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	checkISO(t, got, "iso")
}

func TestISOExternalChecksum(t *testing.T) {
	setupTestMiniHome(t)
	want := testISOURL + "?" + url.Values{"checksum": {"file:" + testISOURL + ".sha256"}}.Encode()
	DownloadMock = func(src, dst string) error {
		if src != want {
			t.Errorf("downloaded %q, want %q", src, want)
		}
		return os.WriteFile(dst, []byte("iso"), 0o644)
	}

	iso := Artifact{
		Sources:          []string{testISOURL},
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
	want := testISOURL + "?" + url.Values{"checksum": {"sha256:abc"}}.Encode()
	DownloadMock = func(src, dst string) error {
		if src != want {
			t.Errorf("downloaded %q, want %q", src, want)
		}
		return os.WriteFile(dst, []byte("iso"), 0o644)
	}

	// The digest is used instead of the external checksum for a built-in artifact.
	iso := Artifact{
		Version:          "v1.40.0",
		Sources:          []string{testISOURL},
		Digests:          &Digests{Image: "sha256:abc"},
		externalChecksum: true,
	}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	checkISO(t, got, "iso")
}

// TestISOQueryString checks that the query string of the ISO URL is kept when
// adding the checksum, so URLs that need it (like signed URLs) still work.
// Without a checksum the URL is used as is.
func TestISOQueryString(t *testing.T) {
	// Encoding the query again changes the order to "a=1&token=x".
	const source = testISOURL + "?token=x&a=1"
	for _, tc := range []struct {
		name string
		iso  Artifact
		want string
	}{
		{
			name: "no checksum",
			iso:  Artifact{Sources: []string{source}},
			want: source,
		},
		{
			name: "digest",
			iso:  Artifact{Version: "v1.40.0", Sources: []string{source}, Digests: &Digests{Image: "sha256:abc"}},
			want: testISOURL + "?a=1&checksum=sha256%3Aabc&token=x",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupTestMiniHome(t)
			DownloadMock = func(src, dst string) error {
				if src != tc.want {
					t.Errorf("downloaded %q, want %q", src, tc.want)
				}
				return os.WriteFile(dst, []byte("iso"), 0o644)
			}

			got, err := ISO(tc.iso)
			if err != nil {
				t.Fatal(err)
			}
			checkISO(t, got, "iso")
		})
	}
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

	iso := Artifact{Sources: []string{
		"https://mirror1.example.com/minikube-v1.40.0-amd64.iso",
		"https://mirror2.example.com/minikube-v1.40.0-amd64.iso",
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

	iso := Artifact{Sources: []string{testISOURL}}
	if _, err := ISO(iso); err == nil {
		t.Fatal("ISO() did not fail")
	}
	if _, err := os.Stat(testISOPath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ISO was cached after a failed download: %v", err)
	}
}

// TestISOUppercaseScheme checks that http and https sources with an uppercase
// scheme are downloaded and cached, since url.Parse makes the scheme lowercase.
func TestISOUppercaseScheme(t *testing.T) {
	for source, want := range map[string]string{
		"HTTPS://example.com/minikube-v1.40.0-amd64.iso": "https://example.com/minikube-v1.40.0-amd64.iso",
		"HTTP://example.com/minikube-v1.40.0-amd64.iso":  "http://example.com/minikube-v1.40.0-amd64.iso",
	} {
		t.Run(source, func(t *testing.T) {
			setupTestMiniHome(t)
			DownloadMock = func(src, dst string) error {
				if src != want {
					t.Errorf("downloaded %q, want %q", src, want)
				}
				return os.WriteFile(dst, []byte("iso"), 0o644)
			}

			got, err := ISO(Artifact{Sources: []string{source}})
			if err != nil {
				t.Fatal(err)
			}
			checkISO(t, got, "iso")
		})
	}
}
