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

package build

import (
	"reflect"
	"testing"
)

func TestKicbase(t *testing.T) {
	metadata, err := Kicbase()
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Version == "" || len(metadata.Sources) == 0 || metadata.Digests == nil || metadata.Digests.Index == "" {
		t.Fatalf("missing version, sources, or index digest in kicbase metadata: %+v", metadata)
	}
	if source := metadata.Sources[0]; source.Type != SourceOCI || source.Repository == "" {
		t.Errorf("primary kicbase source is not an OCI repository: %+v", source)
	}
}

func TestParseISOMetadata(t *testing.T) {
	got, err := parseMetadata("iso.json", []byte(`{
		"version": "v1.40.0",
		"sources": [
			{"type": "oci", "repository": "quay.io/minikube/iso"},
			{"type": "oci", "repository": "docker.io/minikube/iso"},
			{"type": "https", "template": "https://example.com/minikube-{version}-{arch}.iso"}
		],
		"digests": {
			"index": "sha256:index",
			"images": {"amd64": "sha256:amd64", "arm64": "sha256:arm64"}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Metadata{
		Version: "v1.40.0",
		Sources: []Source{
			{Type: SourceOCI, Repository: "quay.io/minikube/iso"},
			{Type: SourceOCI, Repository: "docker.io/minikube/iso"},
			{Type: SourceHTTPS, Template: "https://example.com/minikube-{version}-{arch}.iso"},
		},
		Digests: &Digests{
			Index:  "sha256:index",
			Images: map[string]string{"amd64": "sha256:amd64", "arm64": "sha256:arm64"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseMetadata() = %#v, want %#v", got, want)
	}
}
