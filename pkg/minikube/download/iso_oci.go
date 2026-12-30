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
	"net/url"
	"strings"

	"github.com/blang/semver/v4"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"k8s.io/klog/v2"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/registry"
	"oras.land/oras-go/v2/registry/remote"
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
func newRepository(ref string) (*remote.Repository, error) {
	return remote.NewRepository(ref)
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
		r, err := resolveOCIURL(ctx, u)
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
func resolveOCIURL(ctx context.Context, u *url.URL) (resolvedOCISource, error) {
	ref, err := registry.ParseReference(u.Host + u.Path)
	if err != nil {
		return resolvedOCISource{}, err
	}
	if ref.Reference == "" {
		return resolvedOCISource{}, errors.New("missing tag or digest")
	}

	repo, err := newRepository(ref.String())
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
