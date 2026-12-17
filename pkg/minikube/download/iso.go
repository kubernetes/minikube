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
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"errors"

	"k8s.io/klog/v2"
	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/style"
	"k8s.io/minikube/pkg/util/lock"
	"k8s.io/minikube/pkg/version"
)

const fileScheme = "file"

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

// localISOPathVersion returns where the ISO with isoVersion should be stored locally.
func localISOPathVersion(isoVersion string) string {
	return filepath.Join(detect.ISOCacheDir(), fmt.Sprintf("minikube-%s-%s.iso", isoVersion, runtime.GOARCH))
}

// ISO downloads the ISO from the first URL that works and returns the URL to use for it.
// For oci:// URLs this is the file:// URL of the cached ISO, since the cache file name
// comes from the registry and cannot be computed from the URL. useHTTP makes oci:// URLs
// use unencrypted HTTP instead of HTTPS.
func ISO(urls []string, skipChecksum, useHTTP bool) (string, error) {
	errs := map[string]string{}

	for _, u := range urls {
		isoURL, err := downloadISO(u, skipChecksum, useHTTP)
		if err != nil {
			klog.Errorf("Unable to download %s: %v", u, err)
			errs[u] = err.Error()
			continue
		}
		return isoURL, nil
	}

	var msg strings.Builder
	msg.WriteString("unable to cache ISO: \n")
	for u, err := range errs {
		fmt.Fprintf(&msg, "  %s: %s\n", u, err)
	}

	return "", errors.New(msg.String())
}

// downloadISO downloads an ISO URL and returns the URL to use for it.
func downloadISO(isoURL string, skipChecksum, useHTTP bool) (string, error) {
	u, err := url.Parse(isoURL)
	if err != nil {
		return "", fmt.Errorf("url.parse %q: %w", isoURL, err)
	}

	var dst string
	var fetch func() error

	switch u.Scheme {
	case fileScheme:
		// It's already downloaded
		return isoURL, nil
	case ociScheme:
		// The URL does not name the file, the name comes from the version in the index.
		iso, err := resolveOCIISO(context.Background(), u, useHTTP)
		if err != nil {
			return "", err
		}
		dst = localISOPathVersion(iso.version)
		fetch = func() error { return iso.download(context.Background(), dst) }
		isoURL = fileURI(dst)
	default:
		dst = localISOPath(u)
		urlWithChecksum := isoURL + "?checksum=file:" + isoURL + ".sha256"
		if skipChecksum {
			urlWithChecksum = isoURL
		}
		fetch = func() error { return download(urlWithChecksum, dst) }
	}

	// Lock before we check for existence to avoid thundering herd issues
	if err := os.MkdirAll(filepath.Dir(dst), 0777); err != nil {
		return "", fmt.Errorf("making cache image directory: %s: %w", dst, err)
	}
	spec := lock.PathMutexSpec(dst)
	spec.Timeout = 10 * time.Minute
	klog.Infof("acquiring lock: %+v", spec)
	releaser, err := lock.Acquire(spec)
	if err != nil {
		return "", fmt.Errorf("unable to acquire lock for %+v: %w", spec, err)
	}
	defer releaser.Release()

	if _, err := os.Stat(dst); err == nil {
		return isoURL, nil
	}

	out.Step(style.ISODownload, "Downloading VM boot image ...")

	if err := fetch(); err != nil {
		return "", err
	}
	return isoURL, nil
}
