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
	"strings"
	"testing"
)

func TestKicbase(t *testing.T) {
	artifact, err := Kicbase()
	if err != nil {
		t.Fatal(err)
	}
	if len(artifact.Sources) == 0 {
		t.Error("missing kicbase sources")
	}
	for i, source := range artifact.Sources {
		if source.Type != SourceOCI {
			t.Errorf("sources[%d].Type = %q, want %q", i, source.Type, SourceOCI)
		}
	}
	if artifact.Digests == nil {
		t.Fatal("missing kicbase digests")
	}
	if artifact.Digests.Index == "" {
		t.Error("missing kicbase OCI index digest")
	}
}

func TestSourceValidate(t *testing.T) {
	valid := []Source{
		{Type: SourceOCI, Repository: "docker.io/minikube/kicbase"},
		{Type: SourceOCI, Repository: "quay.io/minikube/build/kicbase"},
		{Type: SourceOCI, Repository: "localhost:5000/minikube/kicbase"},
		{Type: SourceHTTP, URL: "http://example.com/kicbase.tar"},
		{Type: SourceHTTPS, URL: "https://example.com/kicbase.tar?download=1"},
		{Type: SourceFile, URL: "file:///tmp/kicbase.tar"},
		{Type: SourceFile, URL: "file:///C:/tmp/kicbase.tar"},
		{Type: SourceFile, URL: "file://C:/tmp/kicbase.tar"},
		{Type: SourceFile, URL: "file://server/share/kicbase.tar"},
	}
	t.Run("valid", func(t *testing.T) {
		for _, source := range valid {
			if err := source.Validate(); err != nil {
				t.Errorf("valid source %+v rejected: %v", source, err)
			}
		}
	})

	invalid := []Source{
		{Type: SourceOCI, Repository: "minikube/kicbase"},                // Missing registry.
		{Type: SourceOCI, Repository: "quay.io/kicbase"},                 // Missing namespace.
		{Type: SourceOCI, Repository: "quay.io/minikube//kicbase"},       // Empty path component.
		{Type: SourceOCI, Repository: "quay.io/minikube/kicbase:latest"}, // Includes a tag.
		{Type: SourceHTTPS, URL: "https://example.com/%zz"},              // Invalid percent escape.
		{Type: SourceHTTPS, URL: "http://example.com/kicbase.tar"},       // Scheme does not match the type.
		{Type: SourceHTTPS, URL: "ftp://example.com/kicbase.tar"},        // Unsupported scheme.
		{Type: SourceHTTPS, URL: "https:///kicbase.tar"},                 // Missing host.
		{Type: SourceFile, URL: "file:kicbase.tar"},                      // Relative file path.
	}
	t.Run("invalid", func(t *testing.T) {
		for _, source := range invalid {
			if err := source.Validate(); err == nil {
				t.Errorf("invalid source %+v accepted", source)
			}
		}
	})
}

func TestParseArtifactRejectsInvalidVersion(t *testing.T) {
	for _, version := range []string{"", "latest", "v1.40"} {
		t.Run(version, func(t *testing.T) {
			data := []byte(`{"version":"` + version + `"}`)
			if _, err := parseArtifact("kicbase.json", data); err == nil {
				t.Fatalf("parseArtifact() accepted invalid version %q", version)
			}
		})
	}
}

func TestParseArtifactRejectsInvalidSources(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
	}{
		{"both locators", `{"type":"oci","repository":"quay.io/minikube/kicbase","url":"https://example.com/kicbase.tar"}`},
		{"neither locator", `{"type":"oci"}`},
		{"OCI with URL", `{"type":"oci","url":"https://example.com/kicbase.tar"}`},
		{"HTTPS with repository", `{"type":"https","repository":"quay.io/minikube/kicbase"}`},
		{"unknown type", `{"type":"ftp","url":"ftp://example.com/kicbase.tar"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const primary = `{"type":"oci","repository":"quay.io/minikube/kicbase"}`
			data := []byte(`{"version":"v1.40.0","sources":[` + primary + `,` + tc.source + `]}`)
			_, err := parseArtifact("kicbase.json", data)
			if err == nil || !strings.Contains(err.Error(), "sources[1]:") {
				t.Fatalf("parseArtifact() error = %v, want an error for the second source %s", err, tc.source)
			}
		})
	}
}
