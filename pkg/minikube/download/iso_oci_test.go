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
	"testing"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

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

func TestISOVersion(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		for _, version := range []string{
			"v1.40.0",
			"v1.39.0-1797028166-24224",
		} {
			index := ocispec.Index{Annotations: map[string]string{isoVersionAnnotation: version}}
			got, err := isoVersion(index)
			if err != nil {
				t.Fatalf("isoVersion(%q) failed: %v", version, err)
			}
			if got != version {
				t.Errorf("isoVersion(%q) = %q", version, got)
			}
		}
	})

	t.Run("invalid", func(t *testing.T) {
		for name, annotations := range map[string]map[string]string{
			"missing":   nil,
			"empty":     {isoVersionAnnotation: ""},
			"no v":      {isoVersionAnnotation: "1.40.0"},
			"path":      {isoVersionAnnotation: "v1.40.0/../../evil"},
			"backslash": {isoVersionAnnotation: `v1.40.0\evil`},
		} {
			index := ocispec.Index{Annotations: annotations}
			if got, err := isoVersion(index); err == nil {
				t.Errorf("%s: isoVersion() = %q, want error", name, got)
			}
		}
	})
}
