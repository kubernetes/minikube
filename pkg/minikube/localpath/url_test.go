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

package localpath

import (
	"net/url"
	"runtime"
	"testing"
)

func TestFromURL(t *testing.T) {
	type urlTest struct {
		url  string
		want string
	}
	var tests []urlTest
	if runtime.GOOS == "windows" {
		tests = []urlTest{
			{"file://C:/dir/minikube.iso", `C:\dir\minikube.iso`},
			{"file:///C:/dir/minikube.iso", `C:\dir\minikube.iso`},
			{"file://server/share/minikube.iso", `\\server\share\minikube.iso`},
		}
	} else {
		tests = []urlTest{
			{"file:///dir/minikube.iso", "/dir/minikube.iso"},
			{"file:///dir/with%20space.iso", "/dir/with space.iso"},
		}
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			u, err := url.Parse(tt.url)
			if err != nil {
				t.Fatal(err)
			}
			got, err := FromURL(u)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("FromURL(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

func TestFromURLHost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a host is a UNC share on windows")
	}
	u, err := url.Parse("file://server/dir/minikube.iso")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FromURL(u); err == nil {
		t.Fatal("FromURL() did not fail")
	}
}
