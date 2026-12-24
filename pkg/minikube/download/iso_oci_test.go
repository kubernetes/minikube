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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// Test ISO images published for the OCI ISO design, see
// https://github.com/kubernetes/minikube/issues/24232
const (
	// testOCIISO is a multi-platform index with the version annotation.
	testOCIISO = "oci://quay.io/minikube/test/iso@sha256:b86365c6eaad9bf8db0a92b807e609fdf2b34261b1e8b67c253f788623186f11"

	// testOCIISOVersion is the version annotation of testOCIISO.
	testOCIISOVersion = "v1.40.0"

	// testOCIISONoVersion is an older index without the version annotation.
	testOCIISONoVersion = "oci://quay.io/minikube/test/iso@sha256:04325e94128cd43d5a52cef51d9093e1473e88eb5d30239a14705e7509aa24be"
)

// testOCIISODigests are the ISO layer digests in testOCIISO.
var testOCIISODigests = map[string]string{
	"amd64": "sha256:34991dc2250a452795c8c880adf0285efa04f019cb664b1634b06e4515a9ce00",
	"arm64": "sha256:c4e8efc346dd5add73475ea57924b8380bee7911443ef4d3ebfd1ceab5bcced3",
}

func TestPlatformDescriptor(t *testing.T) {
	amd64 := ocispec.Descriptor{Digest: "sha256:aaaa", Platform: &ocispec.Platform{OS: "linux", Architecture: "amd64"}}
	arm64 := ocispec.Descriptor{Digest: "sha256:bbbb", Platform: &ocispec.Platform{OS: "linux", Architecture: "arm64"}}
	noPlatform := ocispec.Descriptor{Digest: "sha256:cccc"}
	index := ocispec.Index{Manifests: []ocispec.Descriptor{noPlatform, amd64, arm64}}

	t.Run("valid", func(t *testing.T) {
		for _, tc := range []struct {
			os, arch string
			want     ocispec.Descriptor
		}{
			{"linux", "amd64", amd64},
			{"linux", "arm64", arm64},
		} {
			got, err := platformDescriptor(index, tc.os, tc.arch)
			if err != nil {
				t.Fatalf("platformDescriptor(%s/%s) failed: %v", tc.os, tc.arch, err)
			}
			if got.Digest != tc.want.Digest {
				t.Errorf("platformDescriptor(%s/%s) = %s, want %s", tc.os, tc.arch, got.Digest, tc.want.Digest)
			}
		}
	})

	t.Run("invalid", func(t *testing.T) {
		for _, tc := range []struct{ os, arch string }{
			{"linux", "s390x"},
			{"darwin", "arm64"},
		} {
			if got, err := platformDescriptor(index, tc.os, tc.arch); err == nil {
				t.Errorf("platformDescriptor(%s/%s) = %s, want error", tc.os, tc.arch, got.Digest)
			}
		}
	})
}

// TestISOVersion checks that the version annotation must be a semantic
// version, and is returned with a v prefix since it names the cache file.
func TestISOVersion(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		for version, want := range map[string]string{
			"v1.40.0":                  "v1.40.0",
			"1.40.0":                   "v1.40.0",
			"v1.39.0-1797028166-24224": "v1.39.0-1797028166-24224",
		} {
			index := ocispec.Index{Annotations: map[string]string{ocispec.AnnotationVersion: version}}
			got, err := isoVersion(index)
			if err != nil {
				t.Fatalf("isoVersion(%q) failed: %v", version, err)
			}
			if got != want {
				t.Errorf("isoVersion(%q) = %q, want %q", version, got, want)
			}
		}
	})

	t.Run("invalid", func(t *testing.T) {
		for name, annotations := range map[string]map[string]string{
			"missing":    nil,
			"empty":      {ocispec.AnnotationVersion: ""},
			"not semver": {ocispec.AnnotationVersion: "v1.40"},
			"path":       {ocispec.AnnotationVersion: "v1.40.0/../../evil"},
			"backslash":  {ocispec.AnnotationVersion: `v1.40.0\evil`},
		} {
			index := ocispec.Index{Annotations: annotations}
			if got, err := isoVersion(index); err == nil {
				t.Errorf("%s: isoVersion() = %q, want error", name, got)
			}
		}
	})
}

// TestOCIReference checks that --iso-url sources are used as is, and that
// internal sources without a tag or digest get the index digest or version.
func TestOCIReference(t *testing.T) {
	for _, tc := range []struct {
		name string
		iso  Artifact
		want string
	}{
		{
			name: "user source with tag",
			iso:  Artifact{Sources: []string{"oci://quay.io/minikube/iso:v1.40.0"}},
			want: "quay.io/minikube/iso:v1.40.0",
		},
		{
			name: "user source with digest",
			iso:  Artifact{Sources: []string{"oci://quay.io/minikube/iso@sha256:" + sha256Hex("index")}},
			want: "quay.io/minikube/iso@sha256:" + sha256Hex("index"),
		},
		{
			name: "internal source with index digest",
			iso: Artifact{
				Version: "v1.40.0",
				Sources: []string{"oci://quay.io/minikube/iso"},
				Digests: &Digests{Index: "sha256:" + sha256Hex("index")},
			},
			want: "quay.io/minikube/iso@sha256:" + sha256Hex("index"),
		},
		{
			name: "internal source with version",
			iso: Artifact{
				Version: "v1.40.0",
				Sources: []string{"oci://quay.io/minikube/iso"},
			},
			want: "quay.io/minikube/iso:v1.40.0",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ociReference(tc.iso.Sources[0], tc.iso)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("ociReference() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestOCIReferenceMissingTag checks that a --iso-url source without a tag or
// digest is rejected, since there is no version or digest to select the image.
func TestOCIReferenceMissingTag(t *testing.T) {
	iso := Artifact{Sources: []string{"oci://quay.io/minikube/iso"}}
	if got, err := ociReference(iso.Sources[0], iso); err == nil {
		t.Errorf("ociReference() = %q, want error", got)
	}
}

// TestISOOCICached checks that a cached ISO is used for an internal OCI source
// without accessing the registry, so minikube can start offline.
func TestISOOCICached(t *testing.T) {
	setupTestMiniHome(t)
	dst := isoCachePath("v1.40.0")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("cached"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The registry does not exist, so accessing it fails the test.
	iso := Artifact{
		Version: "v1.40.0",
		Sources: []string{"oci://registry.invalid/minikube/iso"},
	}
	got, err := ISO(iso)
	if err != nil {
		t.Fatal(err)
	}
	if want := fileURI(dst); got != want {
		t.Errorf("ISO() = %q, want %q", got, want)
	}
}

// TestISOOCIMissingTag checks that ISO() fails for a --iso-url source without
// a tag or digest, before accessing the registry or the http downloader.
func TestISOOCIMissingTag(t *testing.T) {
	setupTestMiniHome(t)
	DownloadMock = func(_, _ string) error {
		return errors.New("OCI sources must not use the http download")
	}

	iso := Artifact{Sources: []string{"oci://quay.io/minikube/iso"}}
	if got, err := ISO(iso); err == nil {
		t.Errorf("ISO() = %q, want error", got)
	}
}

// TestISOFromRegistry checks that the ISO for the host architecture is pulled
// from a multi-platform index in a real registry, verified, and cached under
// the version from the index annotation.
func TestISOFromRegistry(t *testing.T) {
	wantDigest, ok := testOCIISODigests[runtime.GOARCH]
	if !ok {
		t.Skipf("skipping, the test image has no ISO for %s", runtime.GOARCH)
	}
	setupTestMiniHome(t)

	got, err := ISO(Artifact{Sources: []string{testOCIISO}})
	if err != nil {
		t.Fatalf("failed to download %s: %v", testOCIISO, err)
	}

	isoPath := isoCachePath(testOCIISOVersion)
	if want := fileURI(isoPath); got != want {
		t.Errorf("ISO() = %q, want %q", got, want)
	}

	f, err := os.Open(isoPath)
	if err != nil {
		t.Fatalf("failed to open ISO: %v", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatalf("failed to read ISO: %v", err)
	}
	if gotDigest := "sha256:" + hex.EncodeToString(h.Sum(nil)); gotDigest != wantDigest {
		t.Errorf("ISO digest = %s, want %s", gotDigest, wantDigest)
	}
}

// TestISOFromRegistryMissingVersion checks that an index without the version
// annotation fails, since the cache file cannot be named.
func TestISOFromRegistryMissingVersion(t *testing.T) {
	setupTestMiniHome(t)

	if got, err := ISO(Artifact{Sources: []string{testOCIISONoVersion}}); err == nil {
		t.Fatalf("ISO() = %q, want error", got)
	}
}

// sha256Hex returns a valid sha256 hex digest for test references.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
