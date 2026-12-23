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

// Package build provides the metadata for artifacts shipped with minikube.
package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/blang/semver/v4"
	"github.com/distribution/reference"
)

// SourceType identifies how to fetch an artifact.
type SourceType string

const (
	SourceOCI   SourceType = "oci"
	SourceHTTPS SourceType = "https"
	SourceHTTP  SourceType = "http"
	SourceFile  SourceType = "file"
)

// Artifact describes a build or release artifact.
type Artifact struct {
	// Version is the semantic version of the build or release, optionally prefixed with v.
	Version string `json:"version,omitempty" yaml:"version,omitempty"`

	// Sources lists the download locations in the order they should be tried.
	Sources []Source `json:"sources" yaml:"sources"`

	// Digests contains the expected digests shared by the sources. A nil
	// value means the record does not pin the artifact.
	Digests *Digests `json:"digests,omitempty" yaml:"digests,omitempty"`
}

// Source describes where to download an artifact.
type Source struct {
	// Type identifies the transport used to fetch the artifact.
	Type SourceType `json:"type" yaml:"type"`

	// Repository is the OCI repository in registry/namespace/image form,
	// without a tag or digest. Only OCI sources use it.
	Repository string `json:"repository,omitempty" yaml:"repository,omitempty"`

	// URL is the literal download location for HTTP, HTTPS, and file sources.
	// Its scheme must match Type.
	URL string `json:"url,omitempty" yaml:"url,omitempty"`
}

// Validate checks that the source has a valid locator for its type.
func (s Source) Validate() error {
	switch s.Type {
	case SourceOCI:
		if s.Repository == "" || s.URL != "" {
			return errors.New("OCI source requires a repository and no URL")
		}
		repo, err := reference.WithName(s.Repository)
		if err != nil {
			return fmt.Errorf("invalid OCI repository %q: %w", s.Repository, err)
		}
		registry := reference.Domain(repo)
		// A bare first component other than localhost is interpreted as a
		// Docker Hub namespace, not an explicit registry.
		if registry != "localhost" && !strings.ContainsAny(registry, ".:") {
			return fmt.Errorf("OCI repository %q must include an explicit registry", s.Repository)
		}
		if !strings.Contains(reference.Path(repo), "/") {
			return fmt.Errorf("OCI repository %q must include a namespace and image name", s.Repository)
		}
	case SourceHTTP, SourceHTTPS, SourceFile:
		if s.URL == "" || s.Repository != "" {
			return fmt.Errorf("%s source requires a URL and no repository", s.Type)
		}
		u, err := url.Parse(s.URL)
		if err != nil {
			return fmt.Errorf("invalid source URL: %w", err)
		}
		if u.Scheme != string(s.Type) {
			return fmt.Errorf("%s source requires a %s URL, got scheme %q", s.Type, s.Type, u.Scheme)
		}
		if s.Type == SourceFile {
			if !strings.HasPrefix(u.Path, "/") {
				return errors.New("file source URL requires an absolute path")
			}
		} else if u.Hostname() == "" {
			return fmt.Errorf("%s source URL requires a host", s.Type)
		}
	default:
		return fmt.Errorf("unsupported source type %q", s.Type)
	}
	return nil
}

// Digests contains pins shared by the sources in a record.
type Digests struct {
	// Index is the digest of the multi-platform OCI index shared by the
	// registry sources.
	Index string `json:"index,omitempty" yaml:"index,omitempty"`

	// Images maps each architecture to the digest of the artifact blob referenced
	// by its OCI platform manifest. An HTTP(S) mirror must serve the same bytes.
	Images map[string]string `json:"images,omitempty" yaml:"images,omitempty"`
}

func parseArtifact(filename string, data []byte) (Artifact, error) {
	var artifact Artifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return Artifact{}, fmt.Errorf("decode %s: %w", filename, err)
	}
	if err := validateArtifact(artifact); err != nil {
		return Artifact{}, fmt.Errorf("validate %s: %w", filename, err)
	}
	return artifact, nil
}

func validateArtifact(artifact Artifact) error {
	if _, err := semver.Parse(strings.TrimPrefix(artifact.Version, "v")); err != nil {
		return fmt.Errorf("invalid semantic version %q: %w", artifact.Version, err)
	}
	for i, source := range artifact.Sources {
		if err := source.Validate(); err != nil {
			return fmt.Errorf("sources[%d]: %w", i, err)
		}
	}
	return nil
}
