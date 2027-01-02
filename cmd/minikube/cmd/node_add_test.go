/*
Copyright 2027 The Kubernetes Authors All rights reserved.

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

package cmd

import (
	"testing"

	"k8s.io/minikube/pkg/minikube/config"
)

func TestValidateNodeAddStaticIP(t *testing.T) {
	tests := []struct {
		description string
		cc          *config.ClusterConfig
		expectError bool
	}{
		{"no static IP", &config.ClusterConfig{}, false},
		{"static IP set", &config.ClusterConfig{StaticIP: "192.168.200.200"}, true},
	}
	for _, tt := range tests {
		err := validateNodeAddStaticIP(tt.cc)
		if tt.expectError && err == nil {
			t.Errorf("%s: validateNodeAddStaticIP() = nil, expected an error", tt.description)
		}
		if !tt.expectError && err != nil {
			t.Errorf("%s: validateNodeAddStaticIP() = %v, expected nil", tt.description, err)
		}
	}
}
