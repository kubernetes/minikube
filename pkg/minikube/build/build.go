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

// Scheme names how a source is fetched. It is the scheme of the source URL.
const (
	SchemeOCI   = "oci"
	SchemeHTTPS = "https"
	SchemeHTTP  = "http"
	SchemeFile  = "file"
)

// Schemes lists the supported source URL schemes.
var Schemes = []string{SchemeOCI, SchemeHTTPS, SchemeHTTP, SchemeFile}

// Artifact describes a build or release artifact.
type Artifact struct {
	// Version is the semantic version of the build or release, optionally prefixed with v.
	Version string `json:"version,omitempty" yaml:"version,omitempty"`

	// Sources lists the download locations in the order they should be tried.
	// Each source is a URL. An OCI source names a repository in
	// registry/namespace/image form, without a tag or digest, like
	// oci://quay.io/minikube/iso. Other sources name the file to download.
	Sources []string `json:"sources" yaml:"sources"`

	// Digests contains the expected digests shared by the sources. A nil
	// value means the record does not pin the artifact.
	Digests *Digests `json:"digests,omitempty" yaml:"digests,omitempty"`
}

// validateSource checks that source is a valid URL for its scheme.
func validateSource(source string) error {
	u, err := url.Parse(source)
	if err != nil {
		return fmt.Errorf("invalid source URL: %w", err)
	}
	switch u.Scheme {
	case SchemeOCI:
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
	case SchemeHTTPS, SchemeHTTP:
		if u.Hostname() == "" {
			return fmt.Errorf("%s source URL requires a host", u.Scheme)
		}
	case SchemeFile:
		if !strings.HasPrefix(u.Path, "/") {
			return errors.New("file source URL requires an absolute path")
		}
	default:
		return fmt.Errorf("unsupported source scheme %q, want one of %s", u.Scheme, strings.Join(Schemes, ", "))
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
		if err := validateSource(source); err != nil {
			return fmt.Errorf("sources[%d]: %w", i, err)
		}
	}
	return nil
}
