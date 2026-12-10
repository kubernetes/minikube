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
	"net/url"
	"path/filepath"
	"testing"

	"k8s.io/minikube/pkg/minikube/detect"
)

func TestLocalISOPathOCI(t *testing.T) {
	tests := []struct {
		ref  string
		want string
	}{
		{"oci://quay.io/minikube/iso:v1.39.0", "iso-v1.39.0.iso"},
		{"oci://localhost:5000/minikube/iso:test", "iso-test.iso"},
	}
	for _, tc := range tests {
		t.Run(tc.ref, func(t *testing.T) {
			u, err := url.Parse(tc.ref)
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(detect.ISOCacheDir(), tc.want)
			if got := localISOPath(u); got != want {
				t.Errorf("localISOPath(%q) = %q, want %q", tc.ref, got, want)
			}
		})
	}
}

func TestIsLoopback(t *testing.T) {
	tests := map[string]bool{
		"localhost":      true,
		"localhost:5000": true,
		"127.0.0.1:5000": true,
		"[::1]:5000":     true,
		"quay.io":        false,
		"docker.io":      false,
	}
	for registry, want := range tests {
		if got := isLoopback(registry); got != want {
			t.Errorf("isLoopback(%q) = %v, want %v", registry, got, want)
		}
	}
}
