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
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"k8s.io/minikube/pkg/minikube/build"
)

// Test ISO images published for the OCI ISO design, see
// https://github.com/kubernetes/minikube/issues/24232
var testValid = build.Artifact{
	Version: "v1.40.0",
	Sources: []string{"oci://quay.io/minikube/test/iso"},
	Digests: build.Digests{
		Index: "sha256:b86365c6eaad9bf8db0a92b807e609fdf2b34261b1e8b67c253f788623186f11",
		Images: map[string]string{
			"amd64": "sha256:34991dc2250a452795c8c880adf0285efa04f019cb664b1634b06e4515a9ce00",
			"arm64": "sha256:c4e8efc346dd5add73475ea57924b8380bee7911443ef4d3ebfd1ceab5bcced3",
		},
	},
}

// testInvalid describes an older index without a version annotation.
var testInvalid = build.Artifact{
	Sources: []string{"oci://quay.io/minikube/test/iso"},
	Digests: build.Digests{
		Index: "sha256:04325e94128cd43d5a52cef51d9093e1473e88eb5d30239a14705e7509aa24be",
	},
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
// version, and is returned as is.
func TestISOVersion(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		for version, want := range map[string]string{
			"v1.40.0":                  "v1.40.0",
			"1.40.0":                   "1.40.0",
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

// TestOCIReference checks that downloads from a resolved source are pinned to
// the index digest, so all sources download the same image.
func TestOCIReference(t *testing.T) {
	index := "sha256:" + sha256Hex("index")
	for _, tc := range []struct {
		name   string
		source string
	}{
		{"repository", "oci://quay.io/minikube/iso"},
		// url.Parse makes the scheme lowercase.
		{"uppercase scheme", "OCI://quay.io/minikube/iso"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ociReference(u, index)
			if err != nil {
				t.Fatal(err)
			}
			if want := "quay.io/minikube/iso@" + index; got != want {
				t.Errorf("ociReference() = %q, want %q", got, want)
			}
		})
	}
}

func TestOCIReferenceInvalid(t *testing.T) {
	repo := testValid.Sources[0]
	index := "sha256:" + sha256Hex("index")
	for _, tc := range []struct {
		name   string
		source string
		index  string
	}{
		{"missing index", repo, ""},
		{"invalid index", repo, "v1.40.0"},
		{"tagged source", repo + ":" + testValid.Version, index},
		{"digest in source", repo + "@" + testValid.Digests.Index, index},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := ociReference(u, tc.index); err == nil {
				t.Errorf("ociReference() = %q, want error", got)
			}
		})
	}
}

// TestArtifactResolve checks that the version and index digest are resolved
// from real registry sources, and that the sources are pinned to the same image.
func TestArtifactResolve(t *testing.T) {
	repo := testValid.Sources[0]
	resolved := func(sources ...string) Artifact {
		return Artifact{
			Version: testValid.Version,
			Sources: sources,
			Digests: &Digests{Index: testValid.Digests.Index},
		}
	}
	for _, tc := range []struct {
		name    string
		sources []string
		want    Artifact
	}{
		{
			name:    "tag",
			sources: []string{repo + ":" + testValid.Version},
			want:    resolved(repo),
		},
		{
			name:    "digest",
			sources: []string{repo + "@" + testValid.Digests.Index},
			want:    resolved(repo),
		},
		{
			// All sources must be the same image.
			name: "multiple sources",
			sources: []string{
				repo + ":" + testValid.Version,
				repo + "@" + testValid.Digests.Index,
			},
			want: resolved(repo, repo),
		},
		{
			// The registry does not exist, so the source is dropped.
			name: "first source unreachable",
			sources: []string{
				"oci://registry.invalid/minikube/iso:" + testValid.Version,
				repo + "@" + testValid.Digests.Index,
			},
			want: resolved(repo),
		},
		{
			// There is nothing to resolve for https sources.
			name: "https and oci",
			sources: []string{
				"https://example.com/minikube.iso",
				repo + "@" + testValid.Digests.Index,
			},
			want: resolved("https://example.com/minikube.iso", repo),
		},
		{
			// The oci source cannot be resolved, so only the https source is left.
			name: "oci unresolvable, https valid",
			sources: []string{
				testInvalid.Sources[0] + "@" + testInvalid.Digests.Index,
				testISOURL,
			},
			want: Artifact{Sources: []string{testISOURL}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			iso := Artifact{Sources: tc.sources}
			if err := iso.Resolve(ctx); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(iso, tc.want) {
				t.Fatalf("Resolve() =\n%+v %+v\nwant\n%+v %+v", iso, iso.Digests, tc.want, tc.want.Digests)
			}
			// The resolved sources no longer have a tag or digest to look up.
			if err := iso.Resolve(ctx); err != nil {
				t.Fatalf("second Resolve(): %v", err)
			}
			if !reflect.DeepEqual(iso, tc.want) {
				t.Errorf("second Resolve() =\n%+v %+v\nwant\n%+v %+v", iso, iso.Digests, tc.want, tc.want.Digests)
			}
		})
	}
}

// TestArtifactResolveInvalid checks that resolving fails for invalid artifacts,
// or when no source can be resolved.
func TestArtifactResolveInvalid(t *testing.T) {
	for _, tc := range []struct {
		name string
		iso  Artifact
	}{
		{
			// Malformed URLs fail even if another source is valid.
			name: "malformed url",
			iso:  Artifact{Sources: []string{"https://example.com/%zz", testISOURL}},
		},
		{
			// Digests are known only with a version.
			name: "digests without version",
			iso: Artifact{
				Sources: []string{testISOURL},
				Digests: &Digests{Image: "sha256:" + sha256Hex("image")},
			},
		},
		{
			// There is no version or digest to select the image.
			name: "missing tag",
			iso:  Artifact{Sources: []string{testValid.Sources[0]}},
		},
		{
			// The registry does not exist.
			name: "unreachable",
			iso:  Artifact{Sources: []string{"oci://registry.invalid/minikube/iso:" + testValid.Version}},
		},
		{
			// The cache file cannot be named without the version annotation.
			name: "missing version",
			iso: Artifact{Sources: []string{
				testInvalid.Sources[0] + "@" + testInvalid.Digests.Index,
			}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if err := tc.iso.Resolve(ctx); err == nil {
				t.Errorf("Resolve() = %+v, want error", tc.iso)
			}
		})
	}
}

// TestDownloadOCI checks that the ISO for the host architecture is pulled from a
// resolved source pinned to the index digest, and verified.
func TestDownloadOCI(t *testing.T) {
	wantDigest, ok := testValid.Digests.Images[runtime.GOARCH]
	if !ok {
		t.Skipf("skipping, the test image has no ISO for %s", runtime.GOARCH)
	}
	u, err := url.Parse(testValid.Sources[0])
	if err != nil {
		t.Fatal(err)
	}
	iso := Artifact{
		Version: testValid.Version,
		Sources: testValid.Sources,
		Digests: &Digests{Index: testValid.Digests.Index, Image: wantDigest},
	}
	dst := filepath.Join(t.TempDir(), "minikube.iso")

	// Downloading the 10 MiB test ISO takes about 2 seconds.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := downloadOCI(ctx, u, iso, dst); err != nil {
		t.Fatal(err)
	}
	if got := fileDigest(t, dst); got != wantDigest {
		t.Errorf("ISO digest = %s, want %s", got, wantDigest)
	}
	if _, err := os.Stat(dst + ".download"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temporary file was not removed: %v", err)
	}
}

// TestDownloadOCIImageMismatch checks that nothing is downloaded when the image
// in the registry does not match the expected image digest.
func TestDownloadOCIImageMismatch(t *testing.T) {
	u, err := url.Parse(testValid.Sources[0])
	if err != nil {
		t.Fatal(err)
	}
	iso := Artifact{
		Version: testValid.Version,
		Sources: testValid.Sources,
		Digests: &Digests{Index: testValid.Digests.Index, Image: "sha256:" + sha256Hex("other")},
	}
	dst := filepath.Join(t.TempDir(), "minikube.iso")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := downloadOCI(ctx, u, iso, dst); err == nil {
		t.Fatal("downloadOCI() succeeded with a wrong image digest")
	}
	for _, path := range []string{dst, dst + ".download"} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after a failed download: %v", path, err)
		}
	}
}

// fileDigest returns the sha256 digest of the file at path.
func fileDigest(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("failed to open %s: %v", path, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatalf("failed to read %s: %v", path, err)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// TestISOOCICached checks that a cached ISO is used for a resolved OCI source
// without accessing the registry, so minikube can start offline.
func TestISOOCICached(t *testing.T) {
	setupTestMiniHome(t)
	dst := localISOPathFromVersion("v1.40.0")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("cached"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The registry does not exist, so accessing it fails the test. url.Parse
	// makes the scheme lowercase, so both sources are OCI sources.
	for _, source := range []string{
		"oci://registry.invalid/minikube/iso",
		"OCI://registry.invalid/minikube/iso",
	} {
		t.Run(source, func(t *testing.T) {
			iso := Artifact{
				Version: "v1.40.0",
				Sources: []string{source},
				Digests: &Digests{Index: "sha256:" + sha256Hex("index")},
			}
			got, err := ISO(iso)
			if err != nil {
				t.Fatal(err)
			}
			if want := fileURI(dst); got != want {
				t.Errorf("ISO() = %q, want %q", got, want)
			}
		})
	}
}

// TestISOOCIMissingTag checks that ISO() fails for a --iso-url source without
// a tag or digest, before accessing the registry or the http downloader.
func TestISOOCIMissingTag(t *testing.T) {
	setupTestMiniHome(t)
	DownloadMock = func(_, _ string) error {
		t.Fatal("OCI sources must not use the http download")
		return nil
	}

	// The repository exists, so only the missing tag can fail the download.
	iso := Artifact{Sources: []string{testValid.Sources[0]}}
	got, err := ISO(iso)
	if err == nil {
		t.Fatalf("ISO() = %q, want error", got)
	}
	if want := "missing tag or digest"; !strings.Contains(err.Error(), want) {
		t.Errorf("ISO() error = %q, want error containing %q", err, want)
	}
}

// TestISOFromRegistry checks that the ISO for the host architecture is pulled
// from a multi-platform index in a real registry, verified, and cached under
// the version from the index annotation.
func TestISOFromRegistry(t *testing.T) {
	wantDigest, ok := testValid.Digests.Images[runtime.GOARCH]
	if !ok {
		t.Skipf("skipping, the test image has no ISO for %s", runtime.GOARCH)
	}
	setupTestMiniHome(t)

	source := testValid.Sources[0] + "@" + testValid.Digests.Index
	got, err := ISO(Artifact{Sources: []string{source}})
	if err != nil {
		t.Fatalf("failed to download %s: %v", source, err)
	}

	isoPath := localISOPathFromVersion(testValid.Version)
	if want := fileURI(isoPath); got != want {
		t.Errorf("ISO() = %q, want %q", got, want)
	}

	if gotDigest := fileDigest(t, isoPath); gotDigest != wantDigest {
		t.Errorf("ISO digest = %s, want %s", gotDigest, wantDigest)
	}
}

// TestISOFromRegistryMissingVersion checks that an index without the version
// annotation fails, since the cache file cannot be named.
func TestISOFromRegistryMissingVersion(t *testing.T) {
	setupTestMiniHome(t)

	source := testInvalid.Sources[0] + "@" + testInvalid.Digests.Index
	got, err := ISO(Artifact{Sources: []string{source}})
	if err == nil {
		t.Fatalf("ISO() = %q, want error", got)
	}

	const want = `index has no "org.opencontainers.image.version" annotation`
	if !strings.Contains(err.Error(), want) {
		t.Errorf("ISO() error = %q, want error containing %q", err, want)
	}
}

// sha256Hex returns a valid sha256 hex digest for test references.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
