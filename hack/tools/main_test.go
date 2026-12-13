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
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestPin(t *testing.T) {
	f, err := os.Open("../tools.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	pins, err := readPins(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64", "windows/arm64"} {
		t.Run(platform, func(t *testing.T) {
			goos, goarch, _ := strings.Cut(platform, "/")
			a, ok := pins["sonobuoy"].Assets[platform]
			if platform == "windows/arm64" {
				if ok {
					t.Fatal("unexpected upstream Windows arm64 asset")
				}
				return
			}
			want := "sonobuoy"
			if goos == "windows" {
				want += ".exe"
			}
			if !ok || a.Member != want || len(a.SHA256) != sha256.Size*2 ||
				!strings.HasSuffix(a.URL, "_"+goos+"_"+goarch+".tar.gz") {
				t.Fatalf("invalid asset: %+v", a)
			}
		})
	}
}

func TestReleaseArchive(t *testing.T) {
	const data = "tool binary"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	if err := w.WriteHeader(&tar.Header{Name: "sonobuoy", Mode: 0o755, Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Write(buf.Bytes())
	}))
	defer server.Close()
	digest := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	b, err := fetch(t.Context(), server.Client(), server.URL, digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fetch(t.Context(), server.Client(), server.URL, "sha256:wrong"); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
	var out bytes.Buffer
	if err := extract(&out, b, "sonobuoy"); err != nil || out.String() != data {
		t.Fatalf("extract = %q, %v", out.String(), err)
	}
	out.Reset()
	if err := extract(&out, b, "missing"); err == nil || out.Len() != 0 {
		t.Fatalf("missing member = %q, %v", out.String(), err)
	}
}
