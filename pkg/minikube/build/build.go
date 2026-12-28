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
	_ "crypto/sha256" // Register SHA-256 for go-digest.
	_ "crypto/sha512" // Register SHA-384 and SHA-512 for go-digest.
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/blang/semver/v4"
	"github.com/distribution/reference"
	"github.com/opencontainers/go-digest"
)

// Artifact describes a build or release artifact.
type Artifact struct {
	// Version is the semantic version of the build or release, optionally prefixed with v.
	Version string `json:"version" yaml:"version"`

	// Sources lists one or more download locations in the order they should be tried.
	// Each source is an OCI URL naming a repository in registry/namespace/image
	// form, without a tag or digest, like oci://quay.io/minikube/iso.
	Sources []string `json:"sources" yaml:"sources"`

	// Digests contains the expected digests shared by the sources.
	Digests Digests `json:"digests" yaml:"digests"`
}

// Digests contains pins shared by the sources in a record.
type Digests struct {
	// Index is the required digest of the multi-platform OCI index shared by
	// the registry sources.
	Index string `json:"index" yaml:"index"`

	// Images maps each architecture to the digest of the artifact blob referenced
	// by its OCI platform manifest. Any fallback download must serve the same bytes.
	Images map[string]string `json:"images,omitempty" yaml:"images,omitempty"`
}

// ParseArtifact decodes and validates a JSON artifact record.
func ParseArtifact(data []byte) (Artifact, error) {
	var artifact Artifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return Artifact{}, fmt.Errorf("decode artifact: %w", err)
	}
	if err := validateArtifact(artifact); err != nil {
		return Artifact{}, fmt.Errorf("validate artifact: %w", err)
	}
	return artifact, nil
}

func validateArtifact(artifact Artifact) error {
	if _, err := semver.Parse(strings.TrimPrefix(artifact.Version, "v")); err != nil {
		return fmt.Errorf("invalid semantic version %q: %w", artifact.Version, err)
	}
	if len(artifact.Sources) == 0 {
		return errors.New("missing OCI sources")
	}
	for i, source := range artifact.Sources {
		if err := validateSource(source); err != nil {
			return fmt.Errorf("sources[%d]: %w", i, err)
		}
	}
	if _, err := digest.Parse(artifact.Digests.Index); err != nil {
		return fmt.Errorf("digests.index: %w", err)
	}
	for arch, image := range artifact.Digests.Images {
		if _, err := digest.Parse(image); err != nil {
			return fmt.Errorf("digests.images[%q]: %w", arch, err)
		}
	}
	return nil
}

// validateSource checks that source is a valid URL for its scheme.
func validateSource(source string) error {
	u, err := url.Parse(source)
	if err != nil {
		return fmt.Errorf("invalid source URL: %w", err)
	}
	switch u.Scheme {
	case "oci":
		if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return fmt.Errorf("OCI source %q must be a plain repository", source)
		}
		name := u.Host + u.Path
		repo, err := reference.WithName(name)
		if err != nil {
			return fmt.Errorf("invalid OCI repository %q: %w", name, err)
		}
		registry := reference.Domain(repo)
		// A bare first component other than localhost is interpreted as a
		// Docker Hub namespace, not an explicit registry.
		if registry != "localhost" && !strings.ContainsAny(registry, ".:") {
			return fmt.Errorf("OCI repository %q must include an explicit registry", name)
		}
		if !strings.Contains(reference.Path(repo), "/") {
			return fmt.Errorf("OCI repository %q must include a namespace and image name", name)
		}
	default:
		return fmt.Errorf("unsupported source scheme %q", u.Scheme)
	}
	return nil
}
