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

package node

import (
	"testing"

	"k8s.io/minikube/pkg/minikube/constants"
)

func TestUpdateKicImageRepo(t *testing.T) {
	const (
		mirror = "mirror.example.com/images"
		suffix = ":v1.0.0@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	)
	tests := []struct {
		name  string
		image string
		repo  string
		want  string
	}{
		{
			name:  "GCR",
			image: "gcr.io/k8s-minikube/kicbase" + suffix,
			repo:  mirror,
			want:  mirror + "/k8s-minikube/kicbase" + suffix,
		},
		{
			name:  "Quay",
			image: "quay.io/minikube/build/kicbase" + suffix,
			repo:  mirror,
			want:  mirror + "/minikube/build/kicbase" + suffix,
		},
		{
			name:  "Docker Hub",
			image: "docker.io/minikube/kicbase" + suffix,
			repo:  mirror,
			want:  mirror + "/minikube/kicbase" + suffix,
		},
		{
			name:  "GCR to Aliyun",
			image: "gcr.io/k8s-minikube/kicbase" + suffix,
			repo:  constants.AliyunMirror,
			want:  constants.AliyunMirror + "/kicbase" + suffix,
		},
		{
			name:  "Quay to Aliyun",
			image: "quay.io/minikube/build/kicbase" + suffix,
			repo:  constants.AliyunMirror,
			want:  constants.AliyunMirror + "/kicbase" + suffix,
		},
		{
			name:  "Docker Hub to Aliyun",
			image: "docker.io/minikube/kicbase" + suffix,
			repo:  constants.AliyunMirror,
			want:  constants.AliyunMirror + "/kicbase" + suffix,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := updateKicImageRepo(tt.image, tt.repo); got != tt.want {
				t.Errorf("updateKicImageRepo(%q, %q) = %q, want %q", tt.image, tt.repo, got, tt.want)
			}
		})
	}
}
