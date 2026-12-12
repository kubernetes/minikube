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
	"net"
	"os"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"k8s.io/klog/v2"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/registry/remote"

	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/out"
)

// ociScheme marks an ISO URL as a registry reference, e.g. oci://quay.io/minikube/iso:v1.39.0
const ociScheme = "oci"

// downloadISOFromRegistry pulls the ISO stored as an OCI artifact at ref (without the oci:// prefix) and writes it to dst. The artifact must have exactly one layer: the ISO.
// The layer is verified against its digest while it is written, so no separate checksum file is needed.
func downloadISOFromRegistry(ref, dst string) error {
	ctx := context.Background()

	repo, err := remote.NewRepository(ref)
	if err != nil {
		return fmt.Errorf("invalid registry reference %q: %w", ref, err)
	}
	repo.PlainHTTP = isLoopback(repo.Reference.Registry)

	desc, manifestBytes, err := oras.FetchBytes(ctx, repo, repo.Reference.Reference, oras.DefaultFetchBytesOptions)
	if err != nil {
		return fmt.Errorf("fetch manifest %q: %w", ref, err)
	}
	if desc.MediaType != ocispec.MediaTypeImageManifest {
		return fmt.Errorf("%q: unsupported media type %q, want %q", ref, desc.MediaType, ocispec.MediaTypeImageManifest)
	}
	var manifest ocispec.Manifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return fmt.Errorf("parse manifest %q: %w", ref, err)
	}
	if len(manifest.Layers) != 1 {
		return fmt.Errorf("%q: want exactly 1 layer, got %d", ref, len(manifest.Layers))
	}
	layer := manifest.Layers[0]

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

// writeVerified copies r to path and fails if the content does not match desc.
func writeVerified(path string, r io.Reader, desc ocispec.Descriptor) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	vr := content.NewVerifyReader(r, desc)
	if _, err := io.Copy(f, vr); err != nil {
		f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := vr.Verify(); err != nil {
		f.Close()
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

// isLoopback reports whether registry (host or host:port) is a local test registry, which is served over plain HTTP.
func isLoopback(registry string) bool {
	host, _, err := net.SplitHostPort(registry)
	if err != nil {
		host = registry
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
