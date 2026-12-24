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

package build_test

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/google/go-cmp/cmp"
	"k8s.io/minikube/pkg/minikube/build"
)

func TestKicbase(t *testing.T) {
	artifact, err := build.Kicbase()
	if err != nil {
		t.Fatal(err)
	}
	if len(artifact.Sources) == 0 {
		t.Error("missing kicbase sources")
	}
	for i, source := range artifact.Sources {
		u, err := url.Parse(source)
		if err != nil {
			t.Errorf("sources[%d] = %q: %v", i, source, err)
			continue
		}
		if u.Scheme != "oci" {
			t.Errorf("sources[%d] = %q: scheme = %q, want oci", i, source, u.Scheme)
		}
	}
	if artifact.Digests.Index == "" {
		t.Error("missing kicbase OCI index digest")
	}
	if len(artifact.Digests.Images) != 0 {
		t.Errorf("kicbase image digests = %v, want none", artifact.Digests.Images)
	}
}

func TestParseArtifact(t *testing.T) {
	const source = "oci://quay.io/minikube/build/kicbase"
	valid := build.Artifact{
		Version: "v1.40.0",
		Sources: []string{
			source,
			"oci://docker.io/minikube/kicbase",
			"oci://localhost:5000/minikube/kicbase",
			"OCI://quay.io/minikube/kicbase",
		},
		Digests: build.Digests{
			Index: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
		},
	}

	withImages := valid
	withImages.Digests.Images = map[string]string{
		"amd64": "sha256:2222222222222222222222222222222222222222222222222222222222222222",
	}

	for _, tc := range []struct {
		name string
		want build.Artifact
	}{
		{"valid index only", valid},
		{"valid with images", withImages},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := build.ParseArtifact(marshalArtifact(t, tc.want))
			if err != nil {
				t.Fatalf("ParseArtifact() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ParseArtifact() mismatch (-want +got):\n%s", diff)
			}
		})
	}

	for _, version := range []string{"", "latest", "v1.40"} {
		t.Run("invalid version/"+version, func(t *testing.T) {
			invalid := valid
			invalid.Version = version
			if _, err := build.ParseArtifact(marshalArtifact(t, invalid)); err == nil {
				t.Errorf("ParseArtifact() accepted invalid version %q", version)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		source string
	}{
		{"empty", ""},
		{"missing scheme", "quay.io/minikube/kicbase"},
		{"missing registry", "oci://minikube/kicbase"},
		{"missing namespace", "oci://quay.io/kicbase"},
		{"empty path component", "oci://quay.io/minikube//kicbase"},
		{"tag", "oci://quay.io/minikube/kicbase:latest"},
		{"query", "oci://quay.io/minikube/kicbase?x=1"},
		{"invalid escape", "oci://quay.io/minikube/%zz"},
		{"HTTP", "http://example.com/kicbase.tar"},
		{"HTTPS", "https://example.com/kicbase.tar"},
		{"FTP", "ftp://example.com/kicbase.tar"},
		{"local file", "file:///tmp/kicbase.tar"},
	} {
		t.Run("invalid source/"+tc.name, func(t *testing.T) {
			invalid := valid
			invalid.Sources = []string{source, tc.source}
			if _, err := build.ParseArtifact(marshalArtifact(t, invalid)); err == nil {
				t.Errorf("ParseArtifact() accepted invalid second source %q", tc.source)
			}
		})
	}
}

func marshalArtifact(t *testing.T, artifact build.Artifact) []byte {
	t.Helper()
	data, err := json.Marshal(artifact)
	if err != nil {
		t.Fatalf("marshal artifact: %v", err)
	}
	return data
}
