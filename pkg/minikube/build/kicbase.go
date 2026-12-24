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

package build

import (
	_ "embed"
	"fmt"
	"sync"
)

//go:embed kicbase.json
var kicbaseJSON []byte

var loadKicbase = sync.OnceValues(func() (Artifact, error) {
	artifact, err := parseArtifact(kicbaseJSON)
	if err != nil {
		return Artifact{}, fmt.Errorf("kicbase.json: %w", err)
	}
	return artifact, nil
})

// Kicbase returns the embedded kicbase artifact record. Callers must not modify it.
func Kicbase() (Artifact, error) {
	return loadKicbase()
}
