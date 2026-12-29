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

package generate

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestDedent(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty",
			in:   "",
			want: "",
		},
		{
			name: "already unindented",
			in: `# List profiles
minikube profile list`,
			want: `# List profiles
minikube profile list`,
		},
		{
			name: "common indentation removed",
			in: `  # List profiles
  minikube profile list`,
			want: `# List profiles
minikube profile list`,
		},
		{
			name: "blank lines preserved",
			in: `  # List profiles
  minikube profile list

  # Show the current profile
  minikube profile`,
			want: `# List profiles
minikube profile list

# Show the current profile
minikube profile`,
		},
		{
			name: "relative indentation preserved",
			in: `    minikube start \
      --driver=docker
    minikube status`,
			want: `minikube start \
  --driver=docker
minikube status`,
		},
		// Whitespace-only lines and tabs are invisible in raw strings, so
		// these cases use escapes.
		{
			name: "whitespace-only lines become empty",
			in:   "  minikube start\n    \n  minikube status",
			want: "minikube start\n\nminikube status",
		},
		{
			name: "tabs",
			in:   "\tminikube ssh\n\t\tls",
			want: "minikube ssh\n\tls",
		},
		{
			name: "mixed indentation only strips shared prefix",
			in:   "\t minikube ssh\n\t\tls",
			want: " minikube ssh\n\tls",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := dedent(tc.in); got != tc.want {
				t.Errorf("dedent(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestGenMarkdownExamples(t *testing.T) {
	example := `  # List profiles
  minikube profile list`
	cmd := &cobra.Command{
		Use:     "profile",
		Example: example,
		Run:     func(*cobra.Command, []string) {},
	}
	var buf bytes.Buffer
	if err := GenMarkdown(cmd, &buf); err != nil {
		t.Fatalf("GenMarkdown: %v", err)
	}
	want := `### Examples

` + "```shell" + `
# List profiles
minikube profile list
` + "```" + `
`
	if !strings.Contains(buf.String(), want) {
		t.Errorf("generated markdown missing dedented shell example block:\n%s", buf.String())
	}
	if cmd.Example != example {
		t.Errorf("cmd.Example was modified: %q", cmd.Example)
	}
}
