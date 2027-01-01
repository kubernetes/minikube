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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/blang/semver/v4"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"k8s.io/klog/v2"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/registry"
	"oras.land/oras-go/v2/registry/remote"

	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/out"
)

const (
	// isoArtifactType is the artifact type of the manifest holding a minikube ISO.
	isoArtifactType = "application/vnd.io.k8s.minikube.iso.v1"

	// guestOS is the OS of the ISO which runs in the VM regardless of the host OS.
	guestOS = "linux"
)

// resolvedOCISource is an oci:// source resolved from the registry.
type resolvedOCISource struct {
	// source is the oci:// URL without tag or digest.
	source string

	// version is the ISO version from the index annotation.
	version string

	// index is the digest of the multi-platform index.
	index string
}

// newRepository returns the registry repository for ref. ISO pulls are anonymous.
func newRepository(ref string, useHTTP bool) (*remote.Repository, error) {
	repo, err := remote.NewRepository(ref)
	if err != nil {
		return nil, err
	}
	repo.PlainHTTP = useHTTP
	return repo, nil
}

// Resolve fills in the version and index digest for user-provided OCI sources
// and removes their tags or digests. Artifacts with a known version do not need
// resolution; artifacts without a version must also start without digests.
// Malformed URLs fail immediately. Unresolvable OCI sources are dropped and
// logged if other sources remain. Resolution fails if the sources disagree
// or no source is left.
func (a *Artifact) Resolve(ctx context.Context) error {
	if a.Version != "" {
		return nil
	}
	if a.Digests != nil {
		return errors.New("cannot resolve an artifact with digests but no version")
	}

	var version string
	var digests *Digests

	var sources []string
	var errs []error
	for _, s := range a.Sources {
		u, err := url.Parse(s)
		if err != nil {
			return fmt.Errorf("invalid URL %q: %w", s, err)
		}
		if u.Scheme != "oci" {
			sources = append(sources, s)
			continue
		}
		r, err := resolveOCIURL(ctx, u, a.UseHTTP)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s, err))
			continue
		}
		if digests == nil {
			version = r.version
			digests = &Digests{Index: r.index}
			klog.Infof("Resolved ISO source %s: version=%s index=%s", s, version, digests.Index)
		} else {
			if version != r.version {
				return fmt.Errorf("version mismatch for %q: got %s, want %s", s, r.version, version)
			}
			if digests.Index != r.index {
				return fmt.Errorf("index digest mismatch for %q: got %s, want %s", s, r.index, digests.Index)
			}
		}
		sources = append(sources, r.source)
	}

	if len(sources) == 0 {
		if err := errors.Join(errs...); err != nil {
			return fmt.Errorf("unable to resolve ISO sources: %w", err)
		}
		return errors.New("unable to resolve ISO sources")
	}
	for _, err := range errs {
		klog.Warningf("Skipping unresolved OCI source: %v", err)
	}

	a.Version = version
	a.Sources = sources
	a.Digests = digests

	return nil
}

// resolveOCIURL fetches the index of a user-provided oci:// URL by tag or digest.
func resolveOCIURL(ctx context.Context, u *url.URL, useHTTP bool) (resolvedOCISource, error) {
	ref, err := registry.ParseReference(u.Host + u.Path)
	if err != nil {
		return resolvedOCISource{}, err
	}
	if ref.Reference == "" {
		return resolvedOCISource{}, errors.New("missing tag or digest")
	}

	repo, err := newRepository(ref.String(), useHTTP)
	if err != nil {
		return resolvedOCISource{}, err
	}
	desc, idx, err := fetchIndex(ctx, repo)
	if err != nil {
		return resolvedOCISource{}, err
	}
	ver, err := isoVersion(idx)
	if err != nil {
		return resolvedOCISource{}, err
	}
	ref.Reference = ""
	return resolvedOCISource{
		source:  "oci://" + ref.String(),
		version: ver,
		index:   desc.Digest.String(),
	}, nil
}

// ociReference returns the registry reference for downloading a resolved
// oci:// source, pinned to the index digest, like quay.io/minikube/iso@sha256:...
func ociReference(u *url.URL, digest string) (string, error) {
	ref, err := registry.ParseReference(u.Host + u.Path)
	if err != nil {
		return "", err
	}
	if ref.Reference != "" {
		return "", fmt.Errorf("%q: unexpected tag or digest in resolved source", u)
	}
	if digest == "" {
		return "", fmt.Errorf("%q: missing index digest", u)
	}
	ref.Reference = digest
	if err := ref.ValidateReferenceAsDigest(); err != nil {
		return "", err
	}
	return ref.String(), nil
}

// downloadOCI downloads the ISO for the host architecture from a resolved
// oci:// source to dst, verifying it against the layer digest.
func downloadOCI(ctx context.Context, u *url.URL, iso Artifact, dst string) error {
	if iso.Digests == nil {
		return fmt.Errorf("%q: missing index digest", u)
	}
	ref, err := ociReference(u, iso.Digests.Index)
	if err != nil {
		return err
	}
	repo, err := newRepository(ref, iso.UseHTTP)
	if err != nil {
		return err
	}

	_, index, err := fetchIndex(ctx, repo)
	if err != nil {
		return fmt.Errorf("%q: %w", ref, err)
	}
	desc, err := platformDescriptor(index, guestOS, runtime.GOARCH)
	if err != nil {
		return fmt.Errorf("%q: %w", ref, err)
	}
	manifest, err := fetchPlatformManifest(ctx, repo, desc)
	if err != nil {
		return fmt.Errorf("%q: %w", ref, err)
	}
	layer := manifest.Layers[0]
	if iso.Digests.Image != "" && layer.Digest.String() != iso.Digests.Image {
		return fmt.Errorf("%q: ISO digest %s, want %s", ref, layer.Digest, iso.Digests.Image)
	}

	rc, err := repo.Fetch(ctx, layer)
	if err != nil {
		return fmt.Errorf("fetch %s from %q: %w", layer.Digest, ref, err)
	}
	defer rc.Close()

	klog.Infof("Downloading: %s (%s) -> %s", ref, layer.Digest, dst)
	// Show the cache file name, like the http download.
	progress := trackProgress(filepath.Base(dst), layer.Size, rc)
	defer progress.Close()

	tmpDst := dst + ".download"
	defer os.Remove(tmpDst)
	if err := writeVerified(tmpDst, progress, layer); err != nil {
		return err
	}
	return os.Rename(tmpDst, dst)
}

// fetchIndex returns the descriptor and the index the repository reference
// points to. When the reference is a digest, oras verifies the index against it.
func fetchIndex(ctx context.Context, repo *remote.Repository) (ocispec.Descriptor, ocispec.Index, error) {
	desc, data, err := oras.FetchBytes(ctx, repo, repo.Reference.Reference, oras.DefaultFetchBytesOptions)
	if err != nil {
		return ocispec.Descriptor{}, ocispec.Index{}, fmt.Errorf("fetch index: %w", err)
	}
	if desc.MediaType != ocispec.MediaTypeImageIndex {
		return ocispec.Descriptor{}, ocispec.Index{}, fmt.Errorf("unsupported media type %q, want %q", desc.MediaType, ocispec.MediaTypeImageIndex)
	}
	var index ocispec.Index
	if err := json.Unmarshal(data, &index); err != nil {
		return ocispec.Descriptor{}, ocispec.Index{}, fmt.Errorf("parse index: %w", err)
	}
	return desc, index, nil
}

// isoVersion returns the ISO version from the index annotations. The version
// must be a semantic version, with or without a v prefix, and is returned as is.
func isoVersion(index ocispec.Index) (string, error) {
	version, ok := index.Annotations[ocispec.AnnotationVersion]
	if !ok {
		return "", fmt.Errorf("index has no %q annotation", ocispec.AnnotationVersion)
	}
	if _, err := semver.Parse(strings.TrimPrefix(version, "v")); err != nil {
		return "", fmt.Errorf("invalid %q annotation %q: %w", ocispec.AnnotationVersion, version, err)
	}
	return version, nil
}

// platformDescriptor returns the descriptor of the manifest for goos/goarch in index.
func platformDescriptor(index ocispec.Index, goos, goarch string) (ocispec.Descriptor, error) {
	for _, m := range index.Manifests {
		if m.Platform != nil && m.Platform.OS == goos && m.Platform.Architecture == goarch {
			return m, nil
		}
	}
	return ocispec.Descriptor{}, fmt.Errorf("ISO build does not provide %s/%s", goos, goarch)
}

// fetchPlatformManifest returns the ISO manifest for desc, verified against the
// digest in desc.
func fetchPlatformManifest(ctx context.Context, repo *remote.Repository, desc ocispec.Descriptor) (ocispec.Manifest, error) {
	data, err := content.FetchAll(ctx, repo, desc)
	if err != nil {
		return ocispec.Manifest{}, fmt.Errorf("fetch manifest %s: %w", desc.Digest, err)
	}
	var manifest ocispec.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return ocispec.Manifest{}, fmt.Errorf("parse manifest %s: %w", desc.Digest, err)
	}
	if manifest.ArtifactType != isoArtifactType {
		return ocispec.Manifest{}, fmt.Errorf("unsupported artifact type %q, want %q", manifest.ArtifactType, isoArtifactType)
	}
	if len(manifest.Layers) != 1 {
		return ocispec.Manifest{}, fmt.Errorf("want exactly 1 layer, got %d", len(manifest.Layers))
	}
	return manifest, nil
}

// writeVerified copies r to path and fails if the content does not match desc.
func writeVerified(path string, r io.Reader, desc ocispec.Descriptor) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	// Closes the file on errors. The close error is reported only on success below.
	defer f.Close()

	vr := content.NewVerifyReader(r, desc)
	if _, err := io.Copy(f, vr); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := vr.Verify(); err != nil {
		return fmt.Errorf("verify %s: %w", desc.Digest, err)
	}
	return f.Close()
}

// trackProgress shows the same progress output as download(). Closing the
// returned reader does not close r, which is managed by the caller.
func trackProgress(src string, size int64, r io.Reader) io.ReadCloser {
	rc := io.NopCloser(r)
	if !out.IsTerminal(os.Stdout) || detect.GithubActionRunner() {
		return rc
	}
	if out.JSON {
		return DefaultJSONOutput.TrackProgress(src, 0, size, rc)
	}
	return DefaultProgressBar.TrackProgress(src, 0, size, rc)
}
