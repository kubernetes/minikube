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
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/klog/v2"
)

// The limits are the ones kubelet checks in the resolv.conf of a node. Pods
// get the 3 cluster search domains followed by the domains of the node, and
// kubelet keeps at most 32 domains and 2048 characters for a pod, so a pod may
// lose the last domains of a node whose domains are close to 2048 characters.
const (
	// maxDNSSearchDomains is the maximum number of search domains of a node.
	maxDNSSearchDomains = 29
	// maxDNSSearchListChars is the maximum length of the search domains of a
	// node, separated by spaces.
	maxDNSSearchListChars = 2048
)

// ValidateDNSSearch checks DNS search domains and returns them without
// duplicates. It requires at least one domain, at most 29 domains and at most
// 2048 characters.
func ValidateDNSSearch(domains []string) ([]string, error) {
	if len(domains) == 0 {
		return nil, errors.New("at least one domain is required")
	}
	var valid []string
	for _, d := range domains {
		if err := validateDNSSearchDomain(d); err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(valid, func(v string) bool { return DNSSearchKey(v) == DNSSearchKey(d) }) {
			valid = append(valid, d)
		}
	}
	if len(valid) > maxDNSSearchDomains {
		return nil, fmt.Errorf("at most %d domains are allowed, got %d", maxDNSSearchDomains, len(valid))
	}
	if n := len(strings.Join(valid, " ")); n > maxDNSSearchListChars {
		return nil, fmt.Errorf("the domains are %d characters long, at most %d are allowed", n, maxDNSSearchListChars)
	}
	return valid, nil
}

// StoredDNSSearch returns the DNS search domains stored in a cluster config,
// validated again because a profile can be edited by hand. It logs a warning
// and returns nil if they are not valid.
func StoredDNSSearch(domains []string) []string {
	if len(domains) == 0 {
		return nil
	}
	valid, err := ValidateDNSSearch(domains)
	if err != nil {
		klog.Warningf("Ignoring invalid DNS search domains in the cluster config: %v", err)
		return nil
	}
	return valid
}

// EqualDNSSearch reports whether two lists of DNS search domains are the same,
// ignoring case and a trailing dot.
func EqualDNSSearch(a, b []string) bool {
	return slices.EqualFunc(a, b, func(x, y string) bool { return DNSSearchKey(x) == DNSSearchKey(y) })
}

// DNSSearchKey returns the form of a domain used to compare domains.
func DNSSearchKey(domain string) string {
	return strings.ToLower(strings.TrimSuffix(domain, "."))
}

// validateDNSSearchDomain returns an error if domain is not a valid DNS
// subdomain as defined in RFC 1123: ASCII letters, digits, '-' and '.', labels
// of at most 63 characters and 253 characters in all. Upper case letters and
// a trailing dot are accepted.
func validateDNSSearchDomain(domain string) error {
	if domain == "" {
		return errors.New("empty domain")
	}
	if strings.ContainsFunc(domain, func(r rune) bool { return r > unicode.MaxASCII }) {
		return fmt.Errorf("%q is not a valid DNS domain: it contains non-ASCII characters", domain)
	}
	name := DNSSearchKey(domain)
	if len(validation.IsDNS1123Subdomain(name)) > 0 {
		return fmt.Errorf("%q is not a valid DNS domain", domain)
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) > validation.DNS1123LabelMaxLength {
			return fmt.Errorf("%q is not a valid DNS domain: a label is longer than %d characters", domain, validation.DNS1123LabelMaxLength)
		}
	}
	return nil
}
