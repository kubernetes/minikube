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
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"runtime"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"k8s.io/klog/v2"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/registry/remote"

	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/out"
)

const (
	// ociScheme marks an ISO URL as a registry reference, e.g.
	// oci://quay.io/minikube/iso:v1.40.0 or oci://quay.io/minikube/iso@sha256:...
	ociScheme = "oci"

	// isoArtifactType is the artifact type of the manifest holding a minikube ISO.
	isoArtifactType = "application/vnd.io.k8s.minikube.iso.v1"

	// isoVersionAnnotation is the index annotation holding the ISO version.
	// The version names the cache file, so a digest reference needs no tag lookup.
	isoVersionAnnotation = "io.k8s.minikube.iso.version"

	// guestOS is the OS of the ISO which runs in the VM regardless of the host OS.
	guestOS = "linux"
)

// validISOVersion matches versions that are safe to use in a file name.
var validISOVersion = regexp.MustCompile(`^v[0-9A-Za-z][0-9A-Za-z._-]*$`)

// ociISO is an ISO in a registry, resolved for the guest platform.
type ociISO struct {
	repo    *remote.Repository
	ref     string
	version string
	layer   ocispec.Descriptor
}

// resolveOCIISO fetches the index and the platform manifest for the oci:// URL u
// and returns the ISO version and the ISO layer to download.
func resolveOCIISO(ctx context.Context, u *url.URL, useHTTP bool) (*ociISO, error) {
	ref := u.Host + u.Path
	repo, err := remote.NewRepository(ref)
	if err != nil {
		return nil, fmt.Errorf("invalid registry reference %q: %w", ref, err)
	}
	if repo.Reference.Reference == "" {
		return nil, fmt.Errorf("registry reference %q: missing tag or digest", ref)
	}
	repo.PlainHTTP = useHTTP

	index, err := fetchIndex(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", ref, err)
	}
	version, err := isoVersion(index)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", ref, err)
	}
	desc, err := platformDescriptor(index, guestOS, runtime.GOARCH)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", ref, err)
	}
	manifest, err := fetchPlatformManifest(ctx, repo, desc)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", ref, err)
	}

	return &ociISO{repo: repo, ref: ref, version: version, layer: manifest.Layers[0]}, nil
}

// download streams the ISO layer to dst, verifying it against the layer digest,
// so no separate checksum file is needed.
func (iso *ociISO) download(ctx context.Context, dst string) error {
	rc, err := iso.repo.Fetch(ctx, iso.layer)
	if err != nil {
		return fmt.Errorf("fetch %s from %q: %w", iso.layer.Digest, iso.ref, err)
	}
	defer rc.Close()

	klog.Infof("Downloading: %s (%s) -> %s", iso.ref, iso.layer.Digest, dst)
	tmpDst := dst + ".download"
	if err := writeVerified(tmpDst, trackProgress(iso.ref, iso.layer.Size, rc), iso.layer); err != nil {
		os.Remove(tmpDst)
		return err
	}
	return os.Rename(tmpDst, dst)
}

// fetchIndex returns the index the repository reference points to. When the
// reference is a digest, oras verifies the index against it.
func fetchIndex(ctx context.Context, repo *remote.Repository) (ocispec.Index, error) {
	desc, data, err := oras.FetchBytes(ctx, repo, repo.Reference.Reference, oras.DefaultFetchBytesOptions)
	if err != nil {
		return ocispec.Index{}, fmt.Errorf("fetch index: %w", err)
	}
	if desc.MediaType != ocispec.MediaTypeImageIndex {
		return ocispec.Index{}, fmt.Errorf("unsupported media type %q, want %q", desc.MediaType, ocispec.MediaTypeImageIndex)
	}
	var index ocispec.Index
	if err := json.Unmarshal(data, &index); err != nil {
		return ocispec.Index{}, fmt.Errorf("parse index: %w", err)
	}
	return index, nil
}

// isoVersion returns the ISO version from the index annotations.
func isoVersion(index ocispec.Index) (string, error) {
	version, ok := index.Annotations[isoVersionAnnotation]
	if !ok {
		return "", fmt.Errorf("index has no %q annotation", isoVersionAnnotation)
	}
	if !validISOVersion.MatchString(version) {
		return "", fmt.Errorf("invalid %q annotation %q", isoVersionAnnotation, version)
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

// trackProgress shows the same progress output as download().
func trackProgress(src string, size int64, rc io.ReadCloser) io.ReadCloser {
	if !out.IsTerminal(os.Stdout) || detect.GithubActionRunner() {
		return rc
	}
	if out.JSON {
		return DefaultJSONOutput.TrackProgress(src, 0, size, rc)
	}
	return DefaultProgressBar.TrackProgress(src, 0, size, rc)
}
