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
	"net/http"
	"net/http/httptest"
	"testing"

	"k8s.io/minikube/pkg/version"
)

func TestLicensesTarballURLForVersion(t *testing.T) {
	tests := []struct {
		name         string
		ver          string
		githubStatus int
		wantPath     string
		wantGCSPath  string
	}{
		{
			name:         "unset version uses latest GitHub release when reachable",
			ver:          version.UnsetVersion,
			githubStatus: http.StatusOK,
			wantPath:     "/latest/download/licenses.tar.gz",
		},
		{
			name:         "unset version falls back to latest GCS when GitHub returns 404",
			ver:          version.UnsetVersion,
			githubStatus: http.StatusNotFound,
			wantGCSPath:  "/latest/licenses.tar.gz",
		},
		{
			name:         "empty version uses latest GitHub release when reachable",
			ver:          "",
			githubStatus: http.StatusOK,
			wantPath:     "/latest/download/licenses.tar.gz",
		},
		{
			name:         "released version uses GitHub when reachable",
			ver:          "v1.39.0",
			githubStatus: http.StatusOK,
			wantPath:     "/download/v1.39.0/licenses.tar.gz",
		},
		{
			name:         "released version falls back to GCS when GitHub returns 404",
			ver:          "v1.39.0",
			githubStatus: http.StatusNotFound,
			wantGCSPath:  "/v1.39.0/licenses.tar.gz",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodHead {
					t.Errorf("expected HEAD request, got %s", r.Method)
				}
				w.WriteHeader(tc.githubStatus)
			}))
			defer srv.Close()

			got := licensesTarballURLForVersion(tc.ver, srv.Client(), srv.URL)

			var want string
			if tc.wantGCSPath != "" {
				want = gcsReleasesBaseURL + tc.wantGCSPath
			} else {
				want = srv.URL + tc.wantPath
			}
			if got != want {
				t.Errorf("licensesTarballURLForVersion(%q) = %q, want %q", tc.ver, got, want)
			}
		})
	}
}
