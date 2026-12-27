/*
Copyright 2025 The Kubernetes Authors All rights reserved.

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

package addons

import (
	"context"
	"strings"
	"testing"

	"k8s.io/minikube/pkg/minikube/assets"
	"k8s.io/minikube/pkg/minikube/config"
)

func TestHelmCommand(t *testing.T) {
	tests := []struct {
		description string
		chart       *assets.HelmChart
		enable      bool
		expected    string
		mode        string
	}{
		{
			description: "enable an addon",
			chart: &assets.HelmChart{
				Name:       "addon-name",
				Repo:       "addon-repo/addon-chart",
				Namespace:  "addon-namespace",
				Values:     []string{"key=value"},
				ValueFiles: []string{"/etc/kubernetes/addons/values.yaml"},
			},
			enable:   true,
			expected: "sudo KUBECONFIG=/var/lib/minikube/kubeconfig helm upgrade --install addon-name addon-repo/addon-chart --create-namespace --namespace addon-namespace --set key=value --values /etc/kubernetes/addons/values.yaml",
		},
		{
			description: "enable an addon without namespace",
			chart: &assets.HelmChart{
				Name:       "addon-name",
				Repo:       "addon-repo/addon-chart",
				Values:     []string{"key=value"},
				ValueFiles: []string{"/etc/kubernetes/addons/values.yaml"},
			},
			enable:   true,
			expected: "sudo KUBECONFIG=/var/lib/minikube/kubeconfig helm upgrade --install addon-name addon-repo/addon-chart --create-namespace --set key=value --values /etc/kubernetes/addons/values.yaml",
		},
		{
			description: "disable an addon",
			chart: &assets.HelmChart{
				Name:      "addon-name",
				Namespace: "addon-namespace",
			},
			enable:   false,
			expected: "sudo KUBECONFIG=/var/lib/minikube/kubeconfig helm uninstall addon-name --namespace addon-namespace",
			mode:     "cpu",
		},
	}

	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			command := helmUninstallOrInstall(context.Background(), test.chart, test.enable)
			actual := strings.Join(command.Args, " ")
			if actual != test.expected {
				t.Errorf("helm command mismatch:\nexpected: %s\nactual:   %s", test.expected, actual)
			}
		})
	}
}

func TestHelmChartForAddonHTTPS(t *testing.T) {
	baseChart := &assets.HelmChart{
		Name:      "traefik",
		Repo:      "oci://ghcr.io/traefik/helm/traefik",
		Namespace: "kube-system",
		Values:    []string{"api.insecure=true"},
	}

	got := helmChartForAddon(&config.ClusterConfig{HTTPS: true}, "traefik", baseChart, true)
	if len(got.Values) != 2 || got.Values[1] != "tlsStore.default.defaultCertificate.secretName=minikube-tls" {
		t.Fatalf("expected TLSStore value when HTTPS enabled, got %v", got.Values)
	}
	// Ensure original chart values slice was not mutated.
	if len(baseChart.Values) != 1 {
		t.Fatalf("expected baseChart.Values to remain unmodified, got %v", baseChart.Values)
	}

	disabled := helmChartForAddon(&config.ClusterConfig{HTTPS: false}, "traefik", baseChart, true)
	if len(disabled.Values) != 1 {
		t.Fatalf("expected no TLSStore value when HTTPS disabled, got %v", disabled.Values)
	}
}
