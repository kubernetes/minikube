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
	"os"
	"path/filepath"
	"testing"

	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/localpath"
)

func TestISOReturnsLocalURL(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		isoURL := "file:///path/to/minikube-amd64.iso"
		got, err := ISO([]string{isoURL}, false)
		if err != nil {
			t.Fatalf("ISO(%q) failed: %v", isoURL, err)
		}
		if got != isoURL {
			t.Errorf("ISO(%q) = %q, want %q", isoURL, got, isoURL)
		}
	})

	t.Run("cached https", func(t *testing.T) {
		t.Setenv(localpath.MinikubeHome, t.TempDir())

		// The ISO is already cached, so ISO() must not contact the server.
		isoURL := "https://example.invalid/minikube/iso/minikube-v1.40.0-amd64.iso"
		cached := filepath.Join(detect.ISOCacheDir(), "minikube-v1.40.0-amd64.iso")
		if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cached, []byte("iso"), 0o644); err != nil {
			t.Fatal(err)
		}

		got, err := ISO([]string{isoURL}, false)
		if err != nil {
			t.Fatalf("ISO(%q) failed: %v", isoURL, err)
		}
		if want := "file://" + filepath.ToSlash(cached); got != want {
			t.Errorf("ISO(%q) = %q, want %q", isoURL, got, want)
		}
	})
}
