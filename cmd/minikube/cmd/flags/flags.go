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

package flags

import (
	"github.com/spf13/viper"
	"k8s.io/minikube/pkg/minikube/exit"
	"k8s.io/minikube/pkg/minikube/reason"
	"k8s.io/minikube/pkg/minikube/run"
)

// Flag names passed to minikube via run.CommandOptions.
const (
	Interactive  = "interactive"
	DownloadOnly = "download-only"
)

// CommandOptions returns minikube runtime options from command line flags.
// Flags that must be handled outside of the cmd package must be added to
// run.CommandOptions.
func CommandOptions() *run.CommandOptions {
	return &run.CommandOptions{
		NonInteractive: !viper.GetBool(Interactive),
		DownloadOnly:   viper.GetBool(DownloadOnly),
	}
}

// ValidateOutputFormat exits with a usage error if format is not a valid
// --output value.
func ValidateOutputFormat(format string) {
	if format != "text" && format != "json" {
		exit.Message(reason.Usage, "Sorry, please set the --output flag to one of the following valid options: [text,json]")
	}
}
