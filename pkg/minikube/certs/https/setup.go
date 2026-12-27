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

package https

import (
	"context"
	"fmt"
	"net"
	"os"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes"
	"k8s.io/klog/v2"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/style"
)

// SetupHTTPS orchestrates the zero-configuration trusted HTTPS setup:
// 1. Checks if CA and cert exist, are not expired, and cover clusterIP.
// 2. Generates an in-memory CA and signs a cluster TLS cert when needed.
// 3. Installs the CA cert in the user-level trust store if not already installed.
// 4. Persists the CA cert & server cert/key in the profile directory (CA key is never written).
// 5. Installs the TLS secret (minikube-tls) in kube-system namespace.
// 6. Ensures Traefik's default TLSStore references minikube-tls when Traefik is installed.
func SetupHTTPS(profile string, clusterIP net.IP, client kubernetes.Interface) error {
	return setupHTTPS(profile, clusterIP, client, NewTrustStore())
}

func setupHTTPS(profile string, clusterIP net.IP, client kubernetes.Interface, ts TrustStore) error {
	caPath := CACertPath(profile)
	serverCertPath := ServerCertPath(profile)
	serverKeyPath := ServerKeyPath(profile)

	var caCertPEM, serverCertPEM, serverKeyPEM []byte
	var err error
	regenerated := false

	if CertificatesExist(profile) && IsCertValidForIP(profile, clusterIP) {
		klog.Infof("Existing HTTPS certificates for profile %q are valid for IP %s; skipping cert generation", profile, clusterIP)
		caCertPEM, err = os.ReadFile(caPath)
		if err != nil {
			return fmt.Errorf("failed to read CA cert: %w", err)
		}
		serverCertPEM, err = os.ReadFile(serverCertPath)
		if err != nil {
			return fmt.Errorf("failed to read server cert: %w", err)
		}
		serverKeyPEM, err = os.ReadFile(serverKeyPath)
		if err != nil {
			return fmt.Errorf("failed to read server key: %w", err)
		}
	} else {
		// Remove stale CA from trust store BEFORE overwriting caPath so hash-based
		// trust stores (macOS/Windows) can remove the exact previous certificate.
		_ = ts.Remove(caPath, profile)

		klog.Infof("Generating new HTTPS CA and TLS certificates for profile %q with IP %s", profile, clusterIP)
		caCertPEM, serverCertPEM, serverKeyPEM, err = GenerateCerts(profile, clusterIP)
		if err != nil {
			return fmt.Errorf("failed to generate HTTPS certificates: %w", err)
		}

		if err := SaveCertificates(profile, caCertPEM, serverCertPEM, serverKeyPEM); err != nil {
			return fmt.Errorf("failed to save HTTPS certificates: %w", err)
		}
		regenerated = true
	}

	// Install into the user trust store only when newly generated or missing/mismatched,
	// avoiding repeated OS trust prompts on subsequent starts.
	if regenerated || !ts.IsInstalled(caPath, profile) {
		if err := ts.Install(caPath, profile); err != nil {
			out.WarningT("Failed to install CA certificate into user trust store: {{.error}}", out.V{"error": err})
		} else {
			out.Step(style.Check, "Installed trusted CA {{.ca}} in the user trust store", out.V{"ca": CAName(profile)})
		}
	}

	if client != nil {
		if err := CreateOrUpdateTLSSecret(client, serverCertPEM, caCertPEM, serverKeyPEM); err != nil {
			out.WarningT("Failed to create/update minikube-tls secret in cluster: {{.error}}", out.V{"error": err})
		} else {
			out.Step(style.Check, "Installed TLS certificate for {{.ip}} in the cluster", out.V{"ip": clusterIP})
		}
		_ = EnsureTraefikTLSStore(client)
	}

	return nil
}

// EnsureTraefikTLSStore configures Traefik's default TLSStore to use the minikube-tls secret
// if Traefik's TLSStore CRD is present in the cluster.
func EnsureTraefikTLSStore(client kubernetes.Interface) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = nil
		}
	}()
	if client == nil || client.CoreV1() == nil || client.CoreV1().RESTClient() == nil {
		return nil
	}
	body := []byte(fmt.Sprintf(`{
		"apiVersion": "traefik.io/v1alpha1",
		"kind": "TLSStore",
		"metadata": {
			"name": "default",
			"namespace": %q
		},
		"spec": {
			"defaultCertificate": {
				"secretName": %q
			}
		}
	}`, SecretNamespace, SecretName))

	restClient := client.CoreV1().RESTClient()
	err = restClient.Post().
		AbsPath("/apis/traefik.io/v1alpha1/namespaces/"+SecretNamespace+"/tlsstores").
		SetHeader("Content-Type", "application/json").
		Body(body).
		Do(context.Background()).
		Error()
	if err != nil {
		if apierrors.IsAlreadyExists(err) || apierrors.IsNotFound(err) {
			return nil
		}
		klog.V(2).Infof("Traefik default TLSStore setup: %v", err)
	}
	return nil
}

// DisableHTTPS removes the CA from the user trust store, deletes the cluster TLS secret,
// and cleans up the profile's on-disk HTTPS certificate files (e.g., on `minikube start --https=false`).
func DisableHTTPS(profile string, client kubernetes.Interface) error {
	return disableHTTPS(profile, client, NewTrustStore())
}

func disableHTTPS(profile string, client kubernetes.Interface, ts TrustStore) error {
	_ = ts.Remove(CACertPath(profile), profile)
	if err := DeleteTLSSecret(client); err != nil {
		klog.Warningf("Failed to delete minikube-tls secret: %v", err)
	}
	return RemoveCertificates(profile)
}

// CleanupHTTPS removes the CA cert from the user-level trust store on cluster deletion.
func CleanupHTTPS(profile string) error {
	return cleanupHTTPS(profile, NewTrustStore())
}

func cleanupHTTPS(profile string, ts TrustStore) error {
	return ts.Remove(CACertPath(profile), profile)
}
