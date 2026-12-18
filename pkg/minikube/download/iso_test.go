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
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"sync"
	"testing"
)

func allowHTTPDownloadsInTest(t *testing.T) {
	t.Helper()
	setupTestMiniHome(t)
	orig := allowHTTPInTest
	allowHTTPInTest = true
	t.Cleanup(func() {
		allowHTTPInTest = orig
	})
}

func startSignedISOServer(t *testing.T, isoPayload []byte, sidecarDigest string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var requestedURIs []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "token=test" {
			http.Error(w, "invalid signature query", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodGet {
			mu.Lock()
			requestedURIs = append(requestedURIs, r.URL.RequestURI())
			mu.Unlock()
		}
		switch r.URL.Path {
		case "/query-repro.iso":
			_, _ = w.Write(isoPayload)
		case "/query-repro.iso.sha256":
			_, _ = w.Write([]byte(sidecarDigest + "  query-repro.iso\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), requestedURIs...)
	}
}

func TestDownloadISO(t *testing.T) {
	isoPayload := []byte("signed-query-param-iso-payload")
	sum := sha256.Sum256(isoPayload)
	validHex := hex.EncodeToString(sum[:])

	t.Run("preserves query parameters with VerifySidecar enabled", func(t *testing.T) {
		allowHTTPDownloadsInTest(t)
		srv, requests := startSignedISOServer(t, isoPayload, validHex)

		isoURL := srv.URL + "/query-repro.iso?token=test"
		if _, err := ISO([]string{isoURL}, ISOOptions{ISOVersion: "v1.0.0", VerifySidecar: true}); err != nil {
			t.Fatalf("ISO(%q) failed: %v", isoURL, err)
		}

		want := []string{"/query-repro.iso.sha256?token=test", "/query-repro.iso?token=test"}
		if got := requests(); !reflect.DeepEqual(got, want) {
			t.Fatalf("requested URIs = %v, want %v", got, want)
		}

		u, err := url.Parse(isoURL)
		if err != nil {
			t.Fatalf("parse url: %v", err)
		}
		gotBytes, err := os.ReadFile(localISOPath(u))
		if err != nil {
			t.Fatalf("read cached ISO: %v", err)
		}
		if string(gotBytes) != string(isoPayload) {
			t.Fatalf("cached ISO = %q, want %q", gotBytes, isoPayload)
		}
	})

	t.Run("fails and does not cache on sidecar digest mismatch", func(t *testing.T) {
		allowHTTPDownloadsInTest(t)
		srv, _ := startSignedISOServer(t, isoPayload, "0000000000000000000000000000000000000000000000000000000000000000")

		isoURL := srv.URL + "/query-repro.iso?token=test"
		if _, err := ISO([]string{isoURL}, ISOOptions{VerifySidecar: true}); err == nil {
			t.Fatal("expected ISO to fail on sidecar checksum mismatch")
		}

		u, err := url.Parse(isoURL)
		if err != nil {
			t.Fatalf("parse url: %v", err)
		}
		if _, err := os.Stat(localISOPath(u)); !os.IsNotExist(err) {
			t.Fatalf("expected mismatched ISO not to be cached, stat err=%v", err)
		}
	})

	t.Run("verifies ExpectedSHA256 without fetching sidecar", func(t *testing.T) {
		allowHTTPDownloadsInTest(t)
		srv, requests := startSignedISOServer(t, isoPayload, "unused")

		isoURL := srv.URL + "/query-repro.iso?token=test"
		if _, err := ISO([]string{isoURL}, ISOOptions{
			ExpectedSHA256: "sha256:" + validHex,
			VerifySidecar:  true,
		}); err != nil {
			t.Fatalf("ISO with ExpectedSHA256 failed: %v", err)
		}

		want := []string{"/query-repro.iso?token=test"}
		if got := requests(); !reflect.DeepEqual(got, want) {
			t.Fatalf("requested URIs = %v, want %v", got, want)
		}
	})

	t.Run("rejects mismatched ExpectedSHA256", func(t *testing.T) {
		allowHTTPDownloadsInTest(t)
		srv, requests := startSignedISOServer(t, isoPayload, "unused")

		isoURL := srv.URL + "/query-repro.iso?token=test"
		if _, err := ISO([]string{isoURL}, ISOOptions{
			ExpectedSHA256: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		}); err == nil {
			t.Fatal("expected ISO to fail on ExpectedSHA256 mismatch")
		}

		want := []string{"/query-repro.iso?token=test"}
		if got := requests(); !reflect.DeepEqual(got, want) {
			t.Fatalf("requested URIs = %v, want %v", got, want)
		}
	})

	t.Run("skips checksum verification when VerifySidecar is false", func(t *testing.T) {
		allowHTTPDownloadsInTest(t)
		srv, requests := startSignedISOServer(t, isoPayload, "unused")

		isoURL := srv.URL + "/query-repro.iso?token=test"
		if _, err := ISO([]string{isoURL}, ISOOptions{}); err != nil {
			t.Fatalf("ISO without verification failed: %v", err)
		}

		want := []string{"/query-repro.iso?token=test"}
		if got := requests(); !reflect.DeepEqual(got, want) {
			t.Fatalf("requested URIs = %v, want %v", got, want)
		}
	})
}
