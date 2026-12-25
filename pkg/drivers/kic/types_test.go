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

package kic_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"k8s.io/minikube/pkg/drivers/kic"
	"k8s.io/minikube/pkg/minikube/build"
)

func TestImages(t *testing.T) {
	const index = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	for _, tc := range []struct {
		name  string
		input build.Artifact
		want  []string
	}{
		{
			name: "build",
			input: build.Artifact{
				Version: "v1.40.0-1797875850-24339",
				Sources: []string{"oci://quay.io/minikube/build/kicbase"},
				Digests: build.Digests{Index: index},
			},
			want: []string{
				"quay.io/minikube/build/kicbase:v1.40.0-1797875850-24339@" + index,
				"quay.io/minikube/build/kicbase:v1.40.0-1797875850-24339",
			},
		},
		{
			name: "release",
			input: build.Artifact{
				Version: "v1.40.0",
				Sources: []string{
					"oci://quay.io/minikube/kicbase",
					"oci://docker.io/minikube/kicbase",
				},
				Digests: build.Digests{Index: index},
			},
			want: []string{
				"quay.io/minikube/kicbase:v1.40.0@" + index,
				"docker.io/minikube/kicbase:v1.40.0@" + index,
				"quay.io/minikube/kicbase:v1.40.0",
				"docker.io/minikube/kicbase:v1.40.0",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.want, kic.Images(tc.input)); diff != "" {
				t.Errorf("image retry order (-want +got):\n%s", diff)
			}
		})
	}
}
