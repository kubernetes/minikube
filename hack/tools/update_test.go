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

package main

import (
	"strings"
	"testing"
)

func TestRefresh(t *testing.T) {
	p := pin{Version: "2.15.0", Digests: map[string]string{"windows/amd64": "old", "linux/amd64": "old"}}
	digest := strings.Repeat("ab", 32)
	r := release{Tag: "v2.16.0", Assets: []releaseAsset{{"golangci-lint-2.16.0-linux-amd64.tar.gz", "sha256:" + digest}}}
	const name = "golangci-lint"
	if _, err := p.refreshed(name, r); err == nil {
		t.Fatal("accepted missing Windows release")
	}
	r.Assets = append(r.Assets, releaseAsset{"golangci-lint-2.16.0-windows-amd64.zip", "sha256:" + digest})
	next, err := p.refreshed(name, r)
	if err != nil || next.Version != "2.16.0" || next.Digests["windows/amd64"] != digest || next.Digests["linux/amd64"] != digest || p.Digests["windows/amd64"] != "old" {
		t.Fatalf("refresh = %+v, %v", next, err)
	}
	for _, tag := range []string{"v2.14.1", "v3.0.0", "v2.16.0-rc.1"} {
		r.Tag = tag
		if _, err := p.refreshed(name, r); err == nil {
			t.Fatalf("accepted %s", tag)
		}
	}
}
