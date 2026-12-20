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
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"k8s.io/minikube/pkg/minikube/download"
	"k8s.io/minikube/pkg/version"
)

const (
	maxChecksumBytes = 4096
	sha256HexLen     = 64
)

var defaultArches = []string{"amd64", "arm64"}

func main() {
	isoVersion := version.GetISOVersion()
	if isoVersion == "" || isoVersion == version.UnsetVersion {
		fmt.Fprintln(os.Stderr, "error: ISO version is unset; invoke via 'make verify-iso' or pass -ldflags=\"$(MINIKUBE_LDFLAGS)\"")
		os.Exit(1)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	if err := verifyArches(context.Background(), client, isoVersion, defaultArches, download.DefaultISOURLsForArch, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "ISO verification failed:\n%v\n", err)
		os.Exit(1)
	}
}

// parseSHA256 validates a checksum file body in either bare 64-hex format
// ("<64-hex>") or GNU sha256sum format ("<64-hex>  <filename>" / "<64-hex> *<filename>").
func parseSHA256(raw, expectedFilename string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("empty SHA-256 checksum")
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return "", errors.New("expected single-line SHA-256 checksum")
	}

	fields := strings.Fields(trimmed)
	if len(fields) == 0 || len(fields) > 2 {
		return "", fmt.Errorf("unexpected SHA-256 checksum format (%d fields)", len(fields))
	}

	sha := fields[0]
	if len(sha) != sha256HexLen {
		return "", fmt.Errorf("expected %d-character SHA-256 hex digest, got %d characters", sha256HexLen, len(sha))
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return "", fmt.Errorf("invalid SHA-256 hex digest: %w", err)
	}

	if len(fields) == 2 && expectedFilename != "" {
		switch fields[1] {
		case expectedFilename, "*" + expectedFilename, "?" + expectedFilename, "./" + expectedFilename:
		default:
			return "", fmt.Errorf("checksum filename %q does not match expected %q", fields[1], expectedFilename)
		}
	}

	return strings.ToLower(sha), nil
}

func verifyISOURL(ctx context.Context, client *http.Client, isoURL string) (string, error) {
	parsedURL, err := url.Parse(isoURL)
	if err != nil {
		return "", fmt.Errorf("parsing ISO URL %s: %w", isoURL, err)
	}
	expectedFilename := path.Base(parsedURL.Path)

	headReq, err := http.NewRequestWithContext(ctx, http.MethodHead, isoURL, nil)
	if err != nil {
		return "", fmt.Errorf("creating HEAD request for %s: %w", isoURL, err)
	}
	headResp, err := client.Do(headReq)
	if err != nil {
		return "", fmt.Errorf("HEAD %s failed: %w", isoURL, err)
	}
	_, _ = io.Copy(io.Discard, headResp.Body)
	_ = headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HEAD %s returned HTTP %d", isoURL, headResp.StatusCode)
	}
	if headResp.ContentLength == 0 {
		return "", fmt.Errorf("HEAD %s returned empty file (Content-Length: 0)", isoURL)
	}

	shaURL := isoURL + ".sha256"
	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, shaURL, nil)
	if err != nil {
		return "", fmt.Errorf("creating GET request for %s: %w", shaURL, err)
	}
	getResp, err := client.Do(getReq)
	if err != nil {
		return "", fmt.Errorf("GET %s failed: %w", shaURL, err)
	}
	defer func() { _ = getResp.Body.Close() }()
	if getResp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, getResp.Body)
		return "", fmt.Errorf("GET %s returned HTTP %d", shaURL, getResp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(getResp.Body, maxChecksumBytes))
	if err != nil {
		return "", fmt.Errorf("reading %s failed: %w", shaURL, err)
	}

	sha, err := parseSHA256(string(body), expectedFilename)
	if err != nil {
		return "", fmt.Errorf("validating checksum from %s: %w", shaURL, err)
	}
	return sha, nil
}

func verifyArches(ctx context.Context, client *http.Client, isoVersion string, arches []string, urlsForArch func(string) []string, out, errOut io.Writer) error {
	var failures []string
	for _, arch := range arches {
		urls := urlsForArch(arch)
		if len(urls) == 0 {
			failures = append(failures, fmt.Sprintf("arch=%s: no ISO URLs configured", arch))
			continue
		}
		var archErrs []string
		verified := false
		for i, u := range urls {
			sha, err := verifyISOURL(ctx, client, u)
			if err == nil {
				fmt.Fprintf(out, "Verified ISO for %s (%s): %s (sha256: %s)\n", arch, isoVersion, u, sha)
				verified = true
				break
			}
			archErrs = append(archErrs, err.Error())
			if i+1 < len(urls) {
				fmt.Fprintf(errOut, "arch=%s: %s unavailable (%v); trying next URL\n", arch, u, err)
			}
		}
		if !verified {
			failures = append(failures, fmt.Sprintf("arch=%s: no reachable ISO URL:\n  - %s", arch, strings.Join(archErrs, "\n  - ")))
		}
	}
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "\n"))
	}
	return nil
}
