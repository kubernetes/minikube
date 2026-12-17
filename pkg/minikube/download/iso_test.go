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
	"runtime"
	"testing"

	"k8s.io/minikube/pkg/minikube/detect"
)

func TestLocalISOPath(t *testing.T) {
	for _, tc := range []struct {
		isoURL string
		want   string
	}{
		{
			isoURL: "https://storage.googleapis.com/minikube-builds/iso/24243/minikube-v1.40.0-amd64.iso",
			want:   filepath.Join(detect.ISOCacheDir(), "minikube-v1.40.0-amd64.iso"),
		},
		{
			isoURL: "file:///path/to/minikube-amd64.iso",
			want:   "file:///path/to/minikube-amd64.iso",
		},
	} {
		t.Run(tc.isoURL, func(t *testing.T) {
			u, err := url.Parse(tc.isoURL)
			if err != nil {
				t.Fatal(err)
			}
			if got := localISOPath(u); got != tc.want {
				t.Errorf("localISOPath(%q) = %q, want %q", tc.isoURL, got, tc.want)
			}
		})
	}
}

func TestLocalISOPathVersion(t *testing.T) {
	want := filepath.Join(detect.ISOCacheDir(), "minikube-v1.40.0-"+runtime.GOARCH+".iso")
	if got := localISOPathVersion("v1.40.0"); got != want {
		t.Errorf("localISOPathVersion(%q) = %q, want %q", "v1.40.0", got, want)
	}
}
