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
	_ "embed"
	"encoding/json"
	"fmt"
)

// SourceType identifies how to fetch an artifact.
type SourceType string

const (
	SourceOCI   SourceType = "oci"
	SourceHTTPS SourceType = "https"
	SourceHTTP  SourceType = "http"
	SourceFile  SourceType = "file"
)

// Metadata is the build or release record for a single artifact.
type Metadata struct {
	Version string   `json:"version,omitempty"`
	Sources []Source `json:"sources"` // In attempt order.
	Digests *Digests `json:"digests,omitempty"`
}

// Source identifies an artifact repository, a literal URL, or a URL template.
type Source struct {
	Type       SourceType `json:"type"`
	Repository string     `json:"repository,omitempty"`
	URL        string     `json:"url,omitempty"`
	Template   string     `json:"template,omitempty"`
}

// Digests contains pins shared by the sources in a record.
type Digests struct {
	Index  string            `json:"index,omitempty"`  // OCI index digest.
	Images map[string]string `json:"images,omitempty"` // Raw artifact digest by architecture.
}

//go:embed kicbase.json
var kicbaseJSON []byte

// Kicbase returns the embedded kicbase metadata.
func Kicbase() (Metadata, error) {
	return parseMetadata("kicbase.json", kicbaseJSON)
}

func parseMetadata(filename string, data []byte) (Metadata, error) {
	var metadata Metadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return Metadata{}, fmt.Errorf("decode %s: %w", filename, err)
	}
	return metadata, nil
}
