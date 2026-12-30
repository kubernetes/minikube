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
	"reflect"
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

// sha256Hex returns a valid sha256 hex digest for test references.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
