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
	"fmt"
	"net/netip"
	"os/exec"
	"strings"

	"github.com/kballard/go-shellquote"
	"k8s.io/klog/v2"
	"k8s.io/minikube/pkg/minikube/command"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/driver"
	"k8s.io/minikube/pkg/minikube/out"
)

// primaryInterface is the main network interface in the buildroot-based minikube ISO.
// Update this if the ISO switches to a different distro or naming scheme.
const primaryInterface = "eth0"

// configureDNS configures static DNS servers on the VM, overriding DHCP-provided
// DNS settings, and DNS search domains. Static DNS servers fix DNS resolution on
// managed Macs where network extensions block DNS traffic from the VM bridge to
// the host resolver.
//
// We configure systemd-resolved with up to three settings:
//
//  1. DNS servers (resolvectl dns eth0 8.8.8.8 1.1.1.1):
//     Sets DNS servers that are reachable from the VM, bypassing the
//     host's broken DNS path.
//
//  2. Routing domain (resolvectl domain eth0 "~."):
//     The "~." syntax tells systemd-resolved to route ALL DNS queries through
//     eth0's DNS servers. The "~" prefix marks it as a routing domain (not a
//     search domain), and "." matches the root domain (everything). Without
//     this, systemd-resolved might still try other interfaces' DNS servers.
//
//  3. Search domains (resolvectl domain eth0 corp.example.com), from --dns-search:
//     systemd-resolved writes them to /etc/resolv.conf and to the resolv.conf
//     that kubelet reads. "resolvectl domain" replaces all the domains of the
//     interface, so the routing domain and the search domains are set together.
func configureDNS(runner command.Runner, servers []netip.Addr, searchDomains []string) {
	script := resolvedScript(servers, searchDomains)
	if script == "" {
		return
	}

	cmd := exec.Command("sudo", "bash", "-o", "errexit", "-c", script)
	if _, err := runner.RunCmd(cmd); err != nil {
		klog.Warningf("Failed to configure systemd-resolved: %v", err)
		if len(servers) > 0 {
			out.WarningT("Failed to configure static DNS servers")
		}
		if len(searchDomains) > 0 {
			out.WarningT("Failed to configure DNS search domains")
		}
		return
	}

	klog.Infof("Configured systemd-resolved: static DNS servers %q, DNS search domains %q", joinAddrs(servers), searchDomains)
}

// resolvedScript returns the commands that configure systemd-resolved with the
// DNS servers and search domains, or "" when there is nothing to configure.
func resolvedScript(servers []netip.Addr, searchDomains []string) string {
	if len(servers) == 0 && len(searchDomains) == 0 {
		return ""
	}
	var script strings.Builder
	var domains []string
	if len(servers) > 0 {
		fmt.Fprintf(&script, "resolvectl dns %s %s\n", primaryInterface, joinAddrs(servers))
		domains = append(domains, `"~."`)
	}
	if len(searchDomains) > 0 {
		domains = append(domains, shellquote.Join(searchDomains...))
	}
	fmt.Fprintf(&script, "resolvectl domain %s %s\n", primaryInterface, strings.Join(domains, " "))
	script.WriteString("resolvectl flush-caches\n")
	return script.String()
}

// joinAddrs returns the addresses separated by spaces.
func joinAddrs(addrs []netip.Addr) string {
	values := make([]string, len(addrs))
	for i, addr := range addrs {
		values[i] = addr.String()
	}
	return strings.Join(values, " ")
}

// vmDNSSearch returns the DNS search domains to configure with systemd-resolved.
// Only the VMs that minikube manages run it; container drivers pass the domains
// to the node container when it is created (see kic.DNSSearchEnvs).
func vmDNSSearch(cfg *config.ClusterConfig) []string {
	if !driver.IsVM(cfg.Driver) || driver.IsSSH(cfg.Driver) {
		return nil
	}
	return config.StoredDNSSearch(cfg.DNSSearch)
}

// configureMDNS enables mDNS (.local address resolution) on the VM by configuring
// systemd-resolved. This allows the guest to resolve other machines on the local
// network that advertise via mDNS.
func configureMDNS(runner command.Runner, enabled bool) {
	if !enabled {
		return
	}
	cmd := exec.Command("sudo", "resolvectl", "mdns", primaryInterface, "yes")
	if _, err := runner.RunCmd(cmd); err != nil {
		klog.Warningf("Failed to enable mDNS on %s: %v", primaryInterface, err)
		out.WarningT("Failed to enable mDNS on {{.iface}}", out.V{"iface": primaryInterface})
		return
	}
	klog.Infof("Enabled mDNS on %s", primaryInterface)
}
