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
	"net/url"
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
		u, err := url.Parse(source)
		if err != nil {
			t.Errorf("sources[%d] = %q: %v", i, source, err)
			continue
		}
		if u.Scheme != "oci" {
			t.Errorf("sources[%d] = %q: scheme = %q, want oci", i, source, u.Scheme)
		}
	}
	if artifact.Digests == nil {
		t.Fatal("missing kicbase digests")
	}
	if artifact.Digests.Index == "" {
		t.Error("missing kicbase OCI index digest")
	}
}

func TestValidateSource(t *testing.T) {
	valid := []string{
		"oci://docker.io/minikube/kicbase",
		"oci://quay.io/minikube/build/kicbase",
		"oci://localhost:5000/minikube/kicbase",
		"OCI://quay.io/minikube/kicbase",
	}
	t.Run("valid", func(t *testing.T) {
		for _, source := range valid {
			if err := validateSource(source); err != nil {
				t.Errorf("valid source %q rejected: %v", source, err)
			}
		}
	})

	invalid := []string{
		"oci://minikube/kicbase",                // Missing registry.
		"oci://quay.io/kicbase",                 // Missing namespace.
		"oci://quay.io/minikube//kicbase",       // Empty path component.
		"oci://quay.io/minikube/kicbase:latest", // Includes a tag.
		"oci://quay.io/minikube/kicbase?x=1",    // Includes a query.
		"quay.io/minikube/kicbase",              // Missing scheme.
		"oci://quay.io/minikube/%zz",            // Invalid percent escape.
		"http://example.com/kicbase.tar",        // Unsupported scheme.
		"https://example.com/kicbase.tar",       // Unsupported scheme.
		"ftp://example.com/kicbase.tar",         // Unsupported scheme.
		"file:///tmp/kicbase.tar",               // Unsupported scheme.
	}
	t.Run("invalid", func(t *testing.T) {
		for _, source := range invalid {
			if err := validateSource(source); err == nil {
				t.Errorf("invalid source %q accepted", source)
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
		{"empty", `""`},
		{"no scheme", `"quay.io/minikube/kicbase"`},
		{"OCI with tag", `"oci://quay.io/minikube/kicbase:latest"`},
		{"unknown scheme", `"ftp://example.com/kicbase.tar"`},
		{"HTTP source", `"http://example.com/kicbase.tar"`},
		{"HTTPS source", `"https://example.com/kicbase.tar"`},
		{"local file", `"file:///tmp/kicbase.tar"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const primary = `"oci://quay.io/minikube/kicbase"`
			data := []byte(`{"version":"v1.40.0","sources":[` + primary + `,` + tc.source + `]}`)
			_, err := parseArtifact("kicbase.json", data)
			if err == nil || !strings.Contains(err.Error(), "sources[1]:") {
				t.Fatalf("parseArtifact() error = %v, want an error for the second source %s", err, tc.source)
			}
		})
	}
}
