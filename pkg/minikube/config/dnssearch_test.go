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

package config

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestValidateDNSSearch(t *testing.T) {
	// numbered returns n different domains.
	numbered := func(n int) []string {
		domains := make([]string, n)
		for i := range domains {
			domains[i] = fmt.Sprintf("d%d.example.com", i)
		}
		return domains
	}
	// longest has 8 domains of 253 characters, the longest allowed, and one of
	// 16 characters: with the spaces between them, 2048 characters.
	var longest []string
	for _, c := range "abcdefgh" {
		label := strings.Repeat(string(c), 63)
		longest = append(longest, label+"."+label+"."+label+"."+label[:61])
	}
	longest = append(longest, "sixteen.chars.io")

	cases := []struct {
		name    string
		domains []string
		want    []string
		wantErr bool
	}{
		{name: "no domain (nil)", domains: nil, wantErr: true},
		{name: "empty domain", domains: []string{""}, wantErr: true},
		{name: "root only", domains: []string{"."}, wantErr: true},
		{name: "one domain", domains: []string{"corp.example.com"}, want: []string{"corp.example.com"}},
		{name: "two domains", domains: []string{"corp.example.com", "eng.example.com"}, want: []string{"corp.example.com", "eng.example.com"}},
		{name: "space before a domain", domains: []string{"corp.example.com", " eng.example.com"}, wantErr: true},
		{name: "space after a domain", domains: []string{"corp.example.com "}, wantErr: true},
		{name: "upper case", domains: []string{"Corp.Example.COM"}, want: []string{"Corp.Example.COM"}},
		{name: "trailing dot", domains: []string{"corp.example.com."}, want: []string{"corp.example.com."}},
		{name: "single label", domains: []string{"corp"}, want: []string{"corp"}},
		{name: "duplicates", domains: []string{"corp.example.com", "CORP.example.com.", "eng.example.com"}, want: []string{"corp.example.com", "eng.example.com"}},
		{name: "trailing empty entry", domains: []string{"corp.example.com", ""}, wantErr: true},
		{name: "space inside a domain", domains: []string{"corp example.com"}, wantErr: true},
		{name: "newline", domains: []string{"corp.example.com\nnameserver 6.6.6.6"}, wantErr: true},
		{name: "comment", domains: []string{"#corp.example.com"}, wantErr: true},
		{name: "shell metacharacters", domains: []string{"example.com;reboot"}, wantErr: true},
		{name: "underscore", domains: []string{"_tcp.example.com"}, wantErr: true},
		{name: "non-ASCII", domains: []string{"\u212aorp.example.com"}, wantErr: true},
		{name: "label longer than 63", domains: []string{strings.Repeat("a", 64) + ".example.com"}, wantErr: true},
		{name: "longer than 253", domains: []string{strings.Repeat("a.", 127) + "com"}, wantErr: true},
		{name: "29 domains", domains: numbered(29), want: numbered(29)},
		{name: "30 domains", domains: numbered(30), wantErr: true},
		{name: "29 domains and duplicates", domains: append(numbered(29), "d0.example.com"), want: numbered(29)},
		{name: "2048 characters", domains: longest, want: longest},
		{name: "2049 characters", domains: append(longest[:8:8], "seventeen.char.io"), wantErr: true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidateDNSSearch(tt.domains)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ValidateDNSSearch(%q) = %q, want an error", tt.domains, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateDNSSearch(%q) returned error %v", tt.domains, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ValidateDNSSearch(%q) = %q, want %q", tt.domains, got, tt.want)
			}
		})
	}
}

func TestEqualDNSSearch(t *testing.T) {
	cases := []struct {
		a, b []string
		want bool
	}{
		{a: nil, b: nil, want: true},
		{a: []string{"corp.example.com"}, b: nil, want: false},
		{a: []string{"corp.example.com", "eng.example.com"}, b: []string{"corp.example.com", "eng.example.com"}, want: true},
		{a: []string{"Corp.Example.com", "eng.example.com."}, b: []string{"corp.example.com", "eng.example.com"}, want: true},
		{a: []string{"eng.example.com", "corp.example.com"}, b: []string{"corp.example.com", "eng.example.com"}, want: false},
		{a: []string{"corp.example.com"}, b: []string{"corp.example.com", "eng.example.com"}, want: false},
		{a: []string{"other.example.com"}, b: []string{"corp.example.com"}, want: false},
	}
	for _, tc := range cases {
		if got := EqualDNSSearch(tc.a, tc.b); got != tc.want {
			t.Errorf("EqualDNSSearch(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
