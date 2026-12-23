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
	"k8s.io/minikube/pkg/minikube/build"
	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/style"
	"k8s.io/minikube/pkg/util/lock"
	"k8s.io/minikube/pkg/version"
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

// Digests holds the digests of an artifact for the current architecture.
type Digests struct {
	// Index is the digest of the multi-platform OCI index.
	Index string `json:"index,omitempty" yaml:"index,omitempty"`

	// Image is the digest of the image for the current architecture.
	Image string `json:"image,omitempty" yaml:"image,omitempty"`
}

// Artifact describes an artifact to download for the current architecture.
type Artifact struct {
	Version string         `json:"version,omitempty" yaml:"version,omitempty"`
	Sources []build.Source `json:"sources" yaml:"sources"`
	Digests *Digests       `json:"digests,omitempty" yaml:"digests,omitempty"`

	// externalChecksum is true if the download is verified with the .sha256
	// file next to it when there are no digests. Only built-in legacy
	// sources use it.
	externalChecksum bool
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
		iso.Sources = append(iso.Sources, build.Source{
			Type: build.SourceHTTPS,
			URL:  replacer.Replace(t),
		})
	}
	return iso
}

// ISO downloads the ISO from the first source in iso that works and returns
// a local file:// URL for it. A file:// URL is returned unchanged.
func ISO(iso Artifact) (string, error) {
	errs := map[string]string{}

	for _, s := range iso.Sources {
		if s.Type == build.SourceOCI {
			// OCI download is added in a later change.
			errs[s.Repository] = "oci sources are not supported yet"
			continue
		}
		localURL, err := downloadISO(s, iso.Digests, iso.externalChecksum)
		if err != nil {
			klog.Errorf("Unable to download %s: %v", s.URL, err)
			errs[s.URL] = err.Error()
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

// downloadISO downloads an ISO source and returns a local file:// URL for it.
// The download is verified with the digest if there is one, or with the
// .sha256 file if externalChecksum is true.
func downloadISO(s build.Source, digests *Digests, externalChecksum bool) (string, error) {
	u, err := url.Parse(s.URL)
	if err != nil {
		return "", fmt.Errorf("url.parse %q: %w", s.URL, err)
	}

	// It's already downloaded
	if u.Scheme == fileScheme {
		return s.URL, nil
	}

	// Lock before we check for existence to avoid thundering herd issues
	dst := localISOPath(u)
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

	src := s.URL
	switch {
	case digests != nil && digests.Image != "":
		src += "?checksum=" + digests.Image
	case externalChecksum:
		src += "?checksum=file:" + s.URL + ".sha256"
	}

	if err := download(src, dst); err != nil {
		return "", err
	}
	return fileURI(dst), nil
}
