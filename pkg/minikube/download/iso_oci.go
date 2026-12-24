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
	"os"
	"runtime"
	"strings"

	"github.com/blang/semver/v4"
	"github.com/distribution/reference"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"k8s.io/klog/v2"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/registry/remote"

	"k8s.io/minikube/pkg/minikube/build"
	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/out"
)

const (
	// isoArtifactType is the artifact type of the manifest holding a minikube ISO.
	isoArtifactType = "application/vnd.io.k8s.minikube.iso.v1"

	// guestOS is the OS of the ISO which runs in the VM regardless of the host OS.
	guestOS = "linux"
)

// ociReference returns the registry reference for an oci:// source, like
// quay.io/minikube/iso:v1.40.0.
//
// Only internal sources (iso.Digests or iso.Version set) are changed: a
// repository without a tag or digest gets the index digest, or the version as
// a tag. Sources from --iso-url are used as is, and must have a tag or digest.
func ociReference(source string, iso Artifact) (string, error) {
	ref, ok := strings.CutPrefix(source, build.SchemeOCI+"://")
	if !ok {
		return "", fmt.Errorf("not an OCI source: %q", source)
	}
	parsed, err := reference.Parse(ref)
	if err != nil {
		return "", fmt.Errorf("invalid registry reference %q: %w", ref, err)
	}
	_, tagged := parsed.(reference.Tagged)
	_, digested := parsed.(reference.Digested)
	if tagged || digested {
		return ref, nil
	}
	switch {
	case iso.Digests != nil && iso.Digests.Index != "":
		return ref + "@" + iso.Digests.Index, nil
	case iso.Version != "":
		return ref + ":" + iso.Version, nil
	}
	return "", fmt.Errorf("registry reference %q: missing tag or digest", ref)
}

// ociRepository returns the registry repository for an oci:// source.
func ociRepository(source string, iso Artifact) (*remote.Repository, error) {
	ref, err := ociReference(source, iso)
	if err != nil {
		return nil, err
	}
	repo, err := remote.NewRepository(ref)
	if err != nil {
		return nil, fmt.Errorf("invalid registry reference %q: %w", ref, err)
	}
	repo.PlainHTTP = iso.UseHTTP
	return repo, nil
}

// fetchOCIVersion returns the ISO version from the index of an oci:// source.
func fetchOCIVersion(ctx context.Context, source string, iso Artifact) (string, error) {
	repo, err := ociRepository(source, iso)
	if err != nil {
		return "", err
	}
	index, err := fetchIndex(ctx, repo)
	if err != nil {
		return "", fmt.Errorf("%q: %w", repo.Reference, err)
	}
	version, err := isoVersion(index)
	if err != nil {
		return "", fmt.Errorf("%q: %w", repo.Reference, err)
	}
	return version, nil
}

// downloadOCI downloads the ISO for the host architecture from an oci://
// source to dst, verifying it against the layer digest.
func downloadOCI(ctx context.Context, source string, iso Artifact, dst string) error {
	repo, err := ociRepository(source, iso)
	if err != nil {
		return err
	}
	ref := repo.Reference.String()

	index, err := fetchIndex(ctx, repo)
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
	if iso.Digests != nil && iso.Digests.Image != "" && layer.Digest.String() != iso.Digests.Image {
		return fmt.Errorf("%q: ISO digest %s, want %s", ref, layer.Digest, iso.Digests.Image)
	}

	rc, err := repo.Fetch(ctx, layer)
	if err != nil {
		return fmt.Errorf("fetch %s from %q: %w", layer.Digest, ref, err)
	}
	defer rc.Close()

	klog.Infof("Downloading: %s (%s) -> %s", ref, layer.Digest, dst)
	tmpDst := dst + ".download"
	if err := writeVerified(tmpDst, trackProgress(ref, layer.Size, rc), layer); err != nil {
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

// isoVersion returns the ISO version from the index annotations. The version
// must be a semantic version, with or without a v prefix. It is returned with
// a v prefix, since it names the cache file.
func isoVersion(index ocispec.Index) (string, error) {
	version, ok := index.Annotations[ocispec.AnnotationVersion]
	if !ok {
		return "", fmt.Errorf("index has no %q annotation", ocispec.AnnotationVersion)
	}
	v, err := semver.Parse(strings.TrimPrefix(version, "v"))
	if err != nil {
		return "", fmt.Errorf("invalid %q annotation %q: %w", ocispec.AnnotationVersion, version, err)
	}
	return "v" + v.String(), nil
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
