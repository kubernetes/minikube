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

package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const validSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseSHA256(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		expectedFile string
		want         string
		wantErr      bool
	}{
		{
			name:         "bare lowercase hex with trailing newline",
			raw:          validSHA + "\n",
			expectedFile: "minikube-v1.40.0-amd64.iso",
			want:         validSHA,
		},
		{
			name:         "uppercase hex normalized to lowercase",
			raw:          strings.ToUpper(validSHA),
			expectedFile: "minikube-v1.40.0-amd64.iso",
			want:         validSHA,
		},
		{
			name:         "GNU sha256sum format matching filename",
			raw:          validSHA + "  minikube-v1.40.0-amd64.iso\n",
			expectedFile: "minikube-v1.40.0-amd64.iso",
			want:         validSHA,
		},
		{
			name:         "GNU sha256sum binary mode matching filename",
			raw:          validSHA + " *minikube-v1.40.0-amd64.iso\n",
			expectedFile: "minikube-v1.40.0-amd64.iso",
			want:         validSHA,
		},
		{
			name:         "GNU sha256sum relative ./ prefix matching filename",
			raw:          validSHA + " ./minikube-v1.40.0-amd64.iso\n",
			expectedFile: "minikube-v1.40.0-amd64.iso",
			want:         validSHA,
		},
		{
			name:         "GNU sha256sum with directory prefix rejected",
			raw:          validSHA + " *out/minikube-v1.40.0-amd64.iso\n",
			expectedFile: "minikube-v1.40.0-amd64.iso",
			wantErr:      true,
		},
		{
			name:         "GNU sha256sum with wrong filename rejected",
			raw:          validSHA + "  minikube-v1.40.0-arm64.iso\n",
			expectedFile: "minikube-v1.40.0-amd64.iso",
			wantErr:      true,
		},
		{
			name:    "empty body rejected",
			raw:     "   \n",
			wantErr: true,
		},
		{
			name:    "HTML error page rejected",
			raw:     "<html>\n<body>404 Not Found</body>\n</html>",
			wantErr: true,
		},
		{
			name:    "invalid hex characters rejected",
			raw:     strings.Repeat("z", 64),
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseSHA256(tc.raw, tc.expectedFile)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseSHA256(%q) succeeded with %q, want error", tc.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseSHA256(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("parseSHA256(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestVerifyISOURL(t *testing.T) {
	tests := []struct {
		name          string
		isoStatus     int
		isoLen        string
		shaStatus     int
		shaBody       string
		wantErrSubstr string
	}{
		{
			name:      "valid ISO and checksum",
			isoStatus: http.StatusOK,
			isoLen:    "1048576",
			shaStatus: http.StatusOK,
			shaBody:   validSHA + "\n",
		},
		{
			name:      "omitted Content-Length accepted",
			isoStatus: http.StatusOK,
			isoLen:    "",
			shaStatus: http.StatusOK,
			shaBody:   validSHA + "\n",
		},
		{
			name:          "empty ISO (Content-Length: 0) rejected",
			isoStatus:     http.StatusOK,
			isoLen:        "0",
			shaStatus:     http.StatusOK,
			shaBody:       validSHA + "\n",
			wantErrSubstr: "Content-Length: 0",
		},
		{
			name:          "missing ISO returns error",
			isoStatus:     http.StatusNotFound,
			wantErrSubstr: "HTTP 404",
		},
		{
			name:          "missing checksum returns error",
			isoStatus:     http.StatusOK,
			isoLen:        "1024",
			shaStatus:     http.StatusNotFound,
			wantErrSubstr: "HTTP 404",
		},
		{
			name:          "invalid checksum body returns error",
			isoStatus:     http.StatusOK,
			isoLen:        "1024",
			shaStatus:     http.StatusOK,
			shaBody:       "not-a-checksum",
			wantErrSubstr: "validating checksum",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, ".sha256") {
					if r.Method != http.MethodGet {
						t.Errorf("expected GET for %s, got %s", r.URL.Path, r.Method)
						w.WriteHeader(http.StatusMethodNotAllowed)
						return
					}
					w.WriteHeader(tc.shaStatus)
					_, _ = w.Write([]byte(tc.shaBody))
					return
				}
				if r.Method != http.MethodHead {
					t.Errorf("expected HEAD for %s, got %s", r.URL.Path, r.Method)
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				if tc.isoLen != "" {
					w.Header().Set("Content-Length", tc.isoLen)
				}
				w.WriteHeader(tc.isoStatus)
			}))
			defer srv.Close()

			got, err := verifyISOURL(context.Background(), srv.Client(), srv.URL+"/minikube-v1.40.0-amd64.iso")
			if tc.wantErrSubstr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErrSubstr)
				}
				if !strings.Contains(err.Error(), tc.wantErrSubstr) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != validSHA {
				t.Fatalf("got sha %q, want %q", got, validSHA)
			}
		})
	}
}

func TestVerifyArches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/primary/minikube-v1.40.0-amd64.iso", "/primary/minikube-v1.40.0-arm64.iso",
			"/mirror/minikube-v1.40.0-arm64.iso":
			w.Header().Set("Content-Length", "2048")
			w.WriteHeader(http.StatusOK)
		case "/primary/minikube-v1.40.0-amd64.iso.sha256", "/primary/minikube-v1.40.0-arm64.iso.sha256",
			"/mirror/minikube-v1.40.0-arm64.iso.sha256":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(validSHA + "\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Run("verifies all arches on primary URL", func(t *testing.T) {
		var outBuf, errBuf bytes.Buffer
		urlsForArch := func(arch string) []string {
			return []string{srv.URL + "/primary/minikube-v1.40.0-" + arch + ".iso"}
		}
		if err := verifyArches(context.Background(), srv.Client(), "v1.40.0", []string{"amd64", "arm64"}, urlsForArch, &outBuf, &errBuf); err != nil {
			t.Fatalf("verifyArches unexpected error: %v", err)
		}
		out := outBuf.String()
		if !strings.Contains(out, "amd64") || !strings.Contains(out, "arm64") {
			t.Fatalf("expected both arches in output, got:\n%s", out)
		}
	})

	t.Run("falls back to next URL when primary returns 404", func(t *testing.T) {
		var outBuf, errBuf bytes.Buffer
		urlsForArch := func(arch string) []string {
			if arch == "arm64" {
				return []string{
					srv.URL + "/missing/minikube-v1.40.0-arm64.iso",
					srv.URL + "/mirror/minikube-v1.40.0-arm64.iso",
				}
			}
			return []string{srv.URL + "/primary/minikube-v1.40.0-" + arch + ".iso"}
		}
		if err := verifyArches(context.Background(), srv.Client(), "v1.40.0", []string{"amd64", "arm64"}, urlsForArch, &outBuf, &errBuf); err != nil {
			t.Fatalf("expected fallback URL to succeed, got error: %v", err)
		}
		if !strings.Contains(outBuf.String(), "/mirror/minikube-v1.40.0-arm64.iso") {
			t.Fatalf("expected mirror URL in output, got:\n%s", outBuf.String())
		}
		if !strings.Contains(errBuf.String(), "trying next URL") {
			t.Fatalf("expected fallback log on stderr, got:\n%s", errBuf.String())
		}
	})

	t.Run("fails when all URLs fail", func(t *testing.T) {
		var outBuf, errBuf bytes.Buffer
		urlsForArch := func(arch string) []string {
			if arch == "arm64" {
				return []string{
					srv.URL + "/missing1/minikube-v1.40.0-arm64.iso",
					srv.URL + "/missing2/minikube-v1.40.0-arm64.iso",
				}
			}
			return []string{srv.URL + "/primary/minikube-v1.40.0-" + arch + ".iso"}
		}
		err := verifyArches(context.Background(), srv.Client(), "v1.40.0", []string{"amd64", "arm64"}, urlsForArch, &outBuf, &errBuf)
		if err == nil {
			t.Fatal("expected error when all URLs return 404, got nil")
		}
		if !strings.Contains(err.Error(), "arch=arm64") {
			t.Fatalf("expected arm64 failure in error, got: %v", err)
		}
	})
}
