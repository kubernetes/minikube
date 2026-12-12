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
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"k8s.io/minikube/pkg/version"
)

func TestDefaultISOURLsForArch(t *testing.T) {
	v := version.GetISOVersion()

	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			urls := DefaultISOURLsForArch(arch)
			if len(urls) == 0 {
				t.Fatalf("DefaultISOURLsForArch(%q) returned empty slice", arch)
			}

			wantSuffix := fmt.Sprintf("/minikube-%s-%s.iso", v, arch)
			for i, u := range urls {
				if !strings.HasSuffix(u, wantSuffix) {
					t.Errorf("urls[%d] = %q, want suffix %q", i, u, wantSuffix)
				}
				if !strings.HasPrefix(u, "https://") {
					t.Errorf("urls[%d] = %q, want https:// prefix", i, u)
				}
			}
		})
	}

	gotDefault := DefaultISOURLs()
	wantDefault := DefaultISOURLsForArch(runtime.GOARCH)
	if !slices.Equal(gotDefault, wantDefault) {
		t.Errorf("DefaultISOURLs() = %v; want %v", gotDefault, wantDefault)
	}
}
