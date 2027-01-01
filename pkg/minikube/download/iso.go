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
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/style"
	"k8s.io/minikube/pkg/util/lock"
	"k8s.io/minikube/pkg/version"
	"oras.land/oras-go/v2/registry"
)

const fileScheme = "file"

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

	return fileURI(localISOPathFromURL(u))
}

// fileURI returns a file:// URI for a path
func fileURI(filePath string) string {
	return "file://" + filepath.ToSlash(filePath)
}

// localISOPathFromURL returns where the ISO downloaded from u is stored locally.
func localISOPathFromURL(u *url.URL) string {
	if u.Scheme == fileScheme {
		return u.String()
	}

	return filepath.Join(detect.ISOCacheDir(), path.Base(u.Path))
}

// localISOPathFromVersion returns where the ISO with version ver is stored locally.
func localISOPathFromVersion(ver string) string {
	return filepath.Join(detect.ISOCacheDir(), fmt.Sprintf("minikube-%s-%s.iso", ver, runtime.GOARCH))
}

// Digests holds the digests of an artifact for the current architecture.
type Digests struct {
	// Index is the digest of the multi-platform OCI index.
	Index string `json:"index,omitempty" yaml:"index,omitempty"`

	// Image is the digest of the image for the current architecture.
	Image string `json:"image,omitempty" yaml:"image,omitempty"`
}

// Artifact describes an artifact to download for the current architecture.
// Use ArtifactFromURLs for user input. Callers that construct an Artifact
// directly are responsible for providing valid sources and metadata.
type Artifact struct {
	Version string   `json:"version,omitempty" yaml:"version,omitempty"`
	Sources []string `json:"sources" yaml:"sources"`
	Digests *Digests `json:"digests,omitempty" yaml:"digests,omitempty"`

	// UseHTTP makes OCI sources use unencrypted HTTP instead of HTTPS. It is
	// needed only for local test registries without TLS.
	UseHTTP bool `json:"use-http,omitempty" yaml:"use-http,omitempty"`

	// externalChecksum is true if the download is verified with the .sha256
	// file next to it when there are no digests. Only built-in legacy
	// sources use it.
	externalChecksum bool
}

// ArtifactFromURLs validates user-provided URLs and returns an artifact
// without resolving its sources. OCI URLs must include a tag or digest.
func ArtifactFromURLs(urls []string) (Artifact, error) {
	if len(urls) == 0 {
		return Artifact{}, errors.New("no sources")
	}

	for _, s := range urls {
		// All sources must be URLs
		u, err := url.Parse(s)
		if err != nil {
			return Artifact{}, fmt.Errorf("invalid URL %q: %w", s, err)
		}

		switch u.Scheme {
		case fileScheme:
			isoPath, err := localpath.FromURL(u)
			if err != nil {
				return Artifact{}, fmt.Errorf("invalid URL %q: %w", s, err)
			}
			if !filepath.IsAbs(isoPath) {
				return Artifact{}, fmt.Errorf("invalid URL %q: expected an absolute path", s)
			}
			f, err := os.Open(isoPath)
			if err != nil {
				return Artifact{}, fmt.Errorf("failed to open file for reading: %w", err)
			}
			f.Close()
		case "http", "https":
			if u.Hostname() == "" {
				return Artifact{}, fmt.Errorf("invalid URL %q: missing host", s)
			}
		case "oci":
			// Work around an ORAS bug: ParseReference accepts a port without a hostname (e.g. :5000).
			// TODO: Remove when we require an ORAS version with the fix.
			// https://github.com/oras-project/oras-go/issues/2052
			if u.Hostname() == "" {
				return Artifact{}, fmt.Errorf("invalid OCI URL %q: missing host", s)
			}
			ref, err := registry.ParseReference(u.Host + u.Path)
			if err != nil {
				return Artifact{}, fmt.Errorf("invalid OCI URL %q: %w", s, err)
			}
			if ref.Reference == "" {
				return Artifact{}, fmt.Errorf("missing tag or digest: %q", s)
			}
		default:
			return Artifact{}, fmt.Errorf("unsupported URL %q: scheme must be oci, https, http or file", s)
		}
	}
	return Artifact{Sources: urls}, nil
}

// isoTemplates are the built-in ISO URLs, with {version} and {arch}
// placeholders.
var isoTemplates = []string{
	"https://storage.googleapis.com/minikube-builds/iso/24243/minikube-{version}-{arch}.iso",
	"https://github.com/kubernetes/minikube/releases/download/{version}/minikube-{version}-{arch}.iso",
	"https://kubernetes.oss-cn-hangzhou.aliyuncs.com/minikube/iso/minikube-{version}-{arch}.iso",
}

// ISOArtifact returns the built-in ISO sources for the current ISO version
// and architecture.
func ISOArtifact() Artifact {
	replacer := strings.NewReplacer(
		"{version}", version.GetISOVersion(),
		"{arch}", runtime.GOARCH,
	)

	// There are no built-in digests yet, so use the .sha256 files.
	iso := Artifact{Version: version.GetISOVersion(), externalChecksum: true}
	for _, t := range isoTemplates {
		iso.Sources = append(iso.Sources, replacer.Replace(t))
	}
	return iso
}

// ISO downloads the ISO from the first source in iso that works and returns
// a local file:// URL for it. A file:// URL is returned unchanged.
func ISO(iso Artifact) (string, error) {
	if err := iso.Resolve(context.TODO()); err != nil {
		return "", err
	}

	errs := map[string]string{}

	for _, s := range iso.Sources {
		localURL, err := downloadISO(s, iso)
		if err != nil {
			klog.Errorf("Unable to download %s: %v", s, err)
			errs[s] = err.Error()
			continue
		}
		return localURL, nil
	}

	var msg strings.Builder
	msg.WriteString("unable to cache ISO: \n")
	for u, err := range errs {
		fmt.Fprintf(&msg, "  %s: %s\n", u, err)
	}

	return "", errors.New(msg.String())
}

// downloadISO downloads the ISO from source and returns a local file:// URL
// for it. A cached ISO is used without accessing the remote server.
func downloadISO(source string, iso Artifact) (string, error) {
	u, err := url.Parse(source)
	if err != nil {
		return "", fmt.Errorf("url.parse %q: %w", source, err)
	}

	// Find the cache file before taking the lock.
	var dst string
	switch u.Scheme {
	case fileScheme:
		// It's already downloaded
		return source, nil
	case "oci":
		// A resolved artifact always has a version.
		if iso.Version == "" {
			return "", fmt.Errorf("%q: missing ISO version", source)
		}
		dst = localISOPathFromVersion(iso.Version)
	case "https", "http":
		dst = localISOPathFromURL(u)
	default:
		return "", fmt.Errorf("unsupported ISO URL scheme %q", u.Scheme)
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
		return fileURI(dst), nil
	}

	out.Step(style.ISODownload, "Downloading VM boot image ...")

	if u.Scheme == "oci" {
		err = downloadOCI(context.TODO(), u, iso, dst)
	} else {
		err = downloadHTTP(u, iso, dst)
	}
	if err != nil {
		return "", err
	}
	return fileURI(dst), nil
}

// downloadHTTP downloads an http or https ISO URL to dst. The download is
// verified with the image digest if there is one, or with the .sha256 file if
// externalChecksum is true. The query string of the URL is kept.
func downloadHTTP(u *url.URL, iso Artifact, dst string) error {
	var checksum string
	switch {
	case iso.Digests != nil && iso.Digests.Image != "":
		checksum = iso.Digests.Image
	case iso.externalChecksum:
		// Only built-in sources use it, and they have no query string.
		checksum = "file:" + u.String() + ".sha256"
	}

	src := *u
	if checksum != "" {
		q := src.Query()
		q.Set("checksum", checksum)
		src.RawQuery = q.Encode()
	}
	return download(src.String(), dst)
}
