/*
Copyright 2019 The Kubernetes Authors All rights reserved.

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

package kic

import (
	"strings"

	"k8s.io/minikube/pkg/drivers/kic/oci"
	"k8s.io/minikube/pkg/minikube/build"
)

// ImageReferences describes the bundled kicbase version and pull order.
type ImageReferences struct {
	// Version is the version of the bundled kicbase image.
	Version string

	// References is the non-empty retry order: the digest-pinned primary,
	// digest-pinned mirrors, then tag-only references.
	References []string
}

// Images loads the bundled kicbase image references on demand.
func Images() (ImageReferences, error) {
	artifact, err := build.Kicbase()
	if err != nil {
		return ImageReferences{}, err
	}

	tagged := make([]string, 0, len(artifact.Sources))
	for _, source := range artifact.Sources {
		// build.Kicbase validates that each source is an OCI repository.
		_, repository, _ := strings.Cut(source, "://")
		tagged = append(tagged, repository+":"+artifact.Version)
	}

	images := make([]string, 0, len(tagged)*2)
	for _, ref := range tagged {
		images = append(images, ref+"@"+artifact.Digests.Index)
	}
	// Keep the legacy tag-only retries for #11068 after all pinned images.
	images = append(images, tagged...)

	return ImageReferences{
		Version:    artifact.Version,
		References: images,
	}, nil
}

// Config is configuration for the kic driver used by registry
type Config struct {
	ClusterName       string            // The cluster the container belongs to
	MachineName       string            // maps to the container name being created
	CPU               int               // Number of CPU cores assigned to the container
	Memory            int               // max memory in MB
	StorePath         string            // libmachine store path
	OCIBinary         string            // oci tool to use (docker, podman,...)
	ImageDigest       string            // image name with sha to use for the node
	Mounts            []oci.Mount       // mounts
	APIServerPort     int               // Kubernetes api server port inside the container
	PortMappings      []oci.PortMapping // container port mappings
	Envs              map[string]string // key,value of environment variables passed to the node
	KubernetesVersion string            // Kubernetes version to install
	ContainerRuntime  string            // container runtime kic is running
	Network           string            // network to run with kic
	Subnet            string            // subnet to be used on kic cluster
	StaticIP          string            // static IP for the kic cluster
	ExtraArgs         []string          // a list of any extra option to pass to oci binary during creation time, for example --expose 8080...
	ListenAddress     string            // IP Address to listen to
	GPUs              string            // add GPU devices to the container
}
