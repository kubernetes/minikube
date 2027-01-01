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
	"net/netip"
	"reflect"
	"testing"

	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/driver"
)

func TestResolvedScript(t *testing.T) {
	servers := []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("1.1.1.1")}
	search := []string{"corp.example.com", "eng.example.com"}
	const flush = "resolvectl flush-caches\n"

	cases := []struct {
		name    string
		servers []netip.Addr
		search  []string
		want    string
	}{
		{name: "nothing to configure", want: ""},
		{name: "DNS servers only", servers: servers,
			want: "resolvectl dns eth0 8.8.8.8 1.1.1.1\nresolvectl domain eth0 \"~.\"\n" + flush},
		{name: "one search domain", search: search[:1],
			want: "resolvectl domain eth0 corp.example.com\n" + flush},
		{name: "two search domains", search: search,
			want: "resolvectl domain eth0 corp.example.com eng.example.com\n" + flush},
		// "resolvectl domain" replaces all the domains of the interface: the
		// routing domain and the search domains must be set in the same call.
		{name: "DNS servers and search domains", servers: servers[1:], search: search,
			want: "resolvectl dns eth0 1.1.1.1\nresolvectl domain eth0 \"~.\" corp.example.com eng.example.com\n" + flush},
		{name: "search domain that needs quoting", search: []string{"x;reboot"},
			want: "resolvectl domain eth0 x\\;reboot\n" + flush},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolvedScript(tt.servers, tt.search); got != tt.want {
				t.Errorf("resolvedScript() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestVMDNSSearch(t *testing.T) {
	search := []string{"corp.example.com"}
	for _, drv := range []string{driver.QEMU2, driver.KVM2, driver.VFKit, driver.Krunkit, driver.HyperV, driver.VirtualBox, driver.VMware, driver.Parallels} {
		if got := vmDNSSearch(&config.ClusterConfig{Driver: drv, DNSSearch: search}); !reflect.DeepEqual(got, search) {
			t.Errorf("vmDNSSearch() with driver %s = %q, want %q", drv, got, search)
		}
	}
	for _, drv := range []string{driver.Docker, driver.Podman, driver.SSH, driver.None} {
		if got := vmDNSSearch(&config.ClusterConfig{Driver: drv, DNSSearch: search}); got != nil {
			t.Errorf("vmDNSSearch() with driver %s = %q, want nil", drv, got)
		}
	}
	// Domains from a profile edited by hand are validated again.
	for _, bad := range [][]string{{""}, {"#corp.example.com"}, {"corp.example.com\nnameserver 6.6.6.6"}, {"corp.example.com", "#bad"}} {
		if got := vmDNSSearch(&config.ClusterConfig{Driver: driver.QEMU2, DNSSearch: bad}); got != nil {
			t.Errorf("vmDNSSearch() with DNSSearch %q = %q, want nil", bad, got)
		}
	}
}
