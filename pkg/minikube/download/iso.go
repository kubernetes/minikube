/*
Copyright 2020 The Kubernetes Authors All rights reserved.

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
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"k8s.io/klog/v2"
	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/style"
	"k8s.io/minikube/pkg/util/lock"
	"k8s.io/minikube/pkg/version"
)

const fileScheme = "file"

// ISOOptions configures optional ISO version metadata and checksum verification.
type ISOOptions struct {
	ISOVersion     string
	ExpectedSHA256 string
	VerifySidecar  bool
}

// DefaultISOURLs returns a list of ISO URL's to consult by default, in priority order
func DefaultISOURLs() []string {
	v := version.GetISOVersion()
	isoBucket := "minikube-builds/iso/24243"

	return []string{
		fmt.Sprintf("https://storage.googleapis.com/%s/minikube-%s-%s.iso", isoBucket, v, runtime.GOARCH),
		fmt.Sprintf("https://github.com/kubernetes/minikube/releases/download/%s/minikube-%s-%s.iso", v, v, runtime.GOARCH),
		fmt.Sprintf("https://kubernetes.oss-cn-hangzhou.aliyuncs.com/minikube/iso/minikube-%s-%s.iso", v, runtime.GOARCH),
	}
}

// LocalISOResource returns a local file:// URI equivalent for a local or remote ISO path
func LocalISOResource(isoURL string) string {
	u, err := url.Parse(isoURL)
	if err != nil {
		fake := "file://" + filepath.ToSlash(isoURL)
		klog.Errorf("%s is not a URL! Returning %s", isoURL, fake)
		return fake
	}

	if u.Scheme == fileScheme {
		return isoURL
	}

	return fileURI(localISOPath(u))
}

// fileURI returns a file:// URI for a path
func fileURI(filePath string) string {
	return "file://" + filepath.ToSlash(filePath)
}

// localISOPath returns where an ISO should be stored locally
func localISOPath(u *url.URL) string {
	if u.Scheme == fileScheme {
		return u.String()
	}

	return filepath.Join(detect.ISOCacheDir(), path.Base(u.Path))
}

// ISO downloads and caches an ISO from the first succeeding URL in urls.
func ISO(urls []string, opts ISOOptions) (string, error) {
	errs := map[string]string{}

	for _, u := range urls {
		if err := downloadISO(u, opts); err != nil {
			klog.Errorf("Unable to download %s: %v", u, err)
			errs[u] = err.Error()
			continue
		}
		return u, nil
	}

	var msg strings.Builder
	msg.WriteString("unable to cache ISO: \n")
	for u, err := range errs {
		fmt.Fprintf(&msg, "  %s: %s\n", u, err)
	}

	return "", errors.New(msg.String())
}

// downloadISO downloads an ISO URL and optionally verifies its SHA-256 digest.
func downloadISO(isoURL string, opts ISOOptions) error {
	u, err := url.Parse(isoURL)
	if err != nil {
		return fmt.Errorf("url.parse %q: %w", isoURL, err)
	}

	// It's already downloaded
	if u.Scheme == fileScheme {
		return nil
	}

	var expectedHex string
	if strings.TrimSpace(opts.ExpectedSHA256) != "" {
		expectedHex, err = parseSHA256Digest(opts.ExpectedSHA256)
		if err != nil {
			return fmt.Errorf("invalid expected sha256: %w", err)
		}
	}

	// Lock before we check for existence to avoid thundering herd issues
	dst := localISOPath(u)
	cacheDir := filepath.Dir(dst)
	if err := os.MkdirAll(cacheDir, 0o777); err != nil {
		return fmt.Errorf("making cache image directory: %s: %w", dst, err)
	}
	spec := lock.PathMutexSpec(dst)
	spec.Timeout = 10 * time.Minute
	klog.Infof("acquiring lock: %+v", spec)
	releaser, err := lock.Acquire(spec)
	if err != nil {
		return fmt.Errorf("unable to acquire lock for %+v: %w", spec, err)
	}
	defer releaser.Release()

	if _, err := os.Stat(dst); err == nil {
		return nil
	}

	out.Step(style.ISODownload, "Downloading VM boot image ...")

	if expectedHex == "" && opts.VerifySidecar {
		expectedHex, err = fetchSidecarSHA256(u, cacheDir)
		if err != nil {
			return fmt.Errorf("fetching checksum sidecar: %w", err)
		}
	}

	stagingFile, err := os.CreateTemp(cacheDir, filepath.Base(dst)+".staging-*")
	if err != nil {
		return fmt.Errorf("create staging iso: %w", err)
	}
	stagingDst := stagingFile.Name()
	if err := stagingFile.Close(); err != nil {
		return fmt.Errorf("close staging iso: %w", err)
	}
	defer func() {
		_ = os.Remove(stagingDst)
		_ = os.Remove(stagingDst + ".download")
	}()

	if err := download(isoURL, stagingDst); err != nil {
		return err
	}

	if expectedHex != "" {
		if err := verifyFileSHA256(stagingDst, expectedHex); err != nil {
			return fmt.Errorf("verifying %s: %w", isoURL, err)
		}
	}

	return os.Rename(stagingDst, dst)
}

func fetchSidecarSHA256(isoParsedURL *url.URL, workDir string) (string, error) {
	sidecarURL := *isoParsedURL
	sidecarURL.Path += ".sha256"

	tmpFile, err := os.CreateTemp(workDir, "iso-checksum-*")
	if err != nil {
		return "", fmt.Errorf("create checksum temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("close checksum temp file: %w", err)
	}
	defer func() {
		_ = os.Remove(tmpPath)
		_ = os.Remove(tmpPath + ".download")
	}()

	if err := download(sidecarURL.String(), tmpPath); err != nil {
		return "", err
	}

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return "", fmt.Errorf("read checksum file: %w", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return "", errors.New("empty sha256 checksum file")
	}
	return parseSHA256Digest(fields[0])
}

func parseSHA256Digest(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(strings.ToLower(trimmed), "sha256:")
	decoded, err := hex.DecodeString(trimmed)
	if err != nil {
		return "", fmt.Errorf("decode hex digest: %w", err)
	}
	if len(decoded) != sha256.Size {
		return "", fmt.Errorf("unexpected digest byte length %d (want %d)", len(decoded), sha256.Size)
	}
	return trimmed, nil
}

func verifyFileSHA256(filePath, expectedHex string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open downloaded iso: %w", err)
	}
	defer func() {
		_ = f.Close()
	}()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hash downloaded iso: %w", err)
	}
	actualHex := hex.EncodeToString(h.Sum(nil))
	if actualHex != expectedHex {
		return fmt.Errorf("sha256 checksum mismatch: got %s, want %s", actualHex, expectedHex)
	}
	return nil
}
