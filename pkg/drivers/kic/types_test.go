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
	"net/url"
	"testing"

	"github.com/google/go-cmp/cmp"
	"k8s.io/minikube/pkg/drivers/kic"
	"k8s.io/minikube/pkg/minikube/build"
)

func TestImages(t *testing.T) {
	artifact, err := build.Kicbase()
	if err != nil {
		t.Fatal(err)
	}
	images, err := kic.Images()
	if err != nil {
		t.Fatal(err)
	}

	var tagged, pinned []string
	for _, source := range artifact.Sources {
		u, err := url.Parse(source)
		if err != nil {
			t.Fatal(err)
		}
		tag := u.Host + u.Path + ":" + artifact.Version
		tagged = append(tagged, tag)
		pinned = append(pinned, tag+"@"+artifact.Digests.Index)
	}
	if images.Version != artifact.Version {
		t.Errorf("image version = %q, want %q", images.Version, artifact.Version)
	}
	if diff := cmp.Diff(append(pinned, tagged...), images.References); diff != "" {
		t.Errorf("image retry order (-want +got):\n%s", diff)
	}
}
