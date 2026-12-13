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

func TestRelativizeSiteLinks(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "no site URL",
			in:   "creates a route to services, see https://kubernetes.io/docs/",
			want: "creates a route to services, see https://kubernetes.io/docs/",
		},
		{
			name: "path without trailing slash",
			in:   "For a detailed example see https://minikube.sigs.k8s.io/docs/handbook/accessing",
			want: "For a detailed example see [https://minikube.sigs.k8s.io/docs/handbook/accessing](/docs/handbook/accessing)",
		},
		{
			name: "fragment",
			in:   "instructions: https://minikube.sigs.k8s.io/docs/tutorials/docker_desktop_replacement/#steps",
			want: "instructions: [https://minikube.sigs.k8s.io/docs/tutorials/docker_desktop_replacement/#steps](/docs/tutorials/docker_desktop_replacement/#steps)",
		},
		{
			name: "trailing punctuation stays outside the link",
			in:   "Use the registry add-on: https://minikube.sigs.k8s.io/docs/handbook/registry/.",
			want: "Use the registry add-on: [https://minikube.sigs.k8s.io/docs/handbook/registry/](/docs/handbook/registry/).",
		},
		{
			name: "multiple URLs",
			in:   "see https://minikube.sigs.k8s.io/docs/start/ and https://minikube.sigs.k8s.io/docs/drivers/\n",
			want: "see [https://minikube.sigs.k8s.io/docs/start/](/docs/start/) and [https://minikube.sigs.k8s.io/docs/drivers/](/docs/drivers/)\n",
		},
		{
			name: "existing Markdown link is unchanged",
			in:   "see [the handbook](https://minikube.sigs.k8s.io/docs/handbook/)",
			want: "see [the handbook](https://minikube.sigs.k8s.io/docs/handbook/)",
		},
		{
			name: "autolink is unchanged",
			in:   "see <https://minikube.sigs.k8s.io/docs/handbook/>",
			want: "see <https://minikube.sigs.k8s.io/docs/handbook/>",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := relativizeSiteLinks(tc.in); got != tc.want {
				t.Errorf("relativizeSiteLinks(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestGenMarkdownSiteLinks(t *testing.T) {
	long := "For a detailed example see https://minikube.sigs.k8s.io/docs/handbook/accessing"
	example := "  # https://minikube.sigs.k8s.io/docs/start/\n  minikube start"
	cmd := &cobra.Command{
		Use:     "tunnel",
		Long:    long,
		Example: example,
		Run:     func(*cobra.Command, []string) {},
	}
	var buf bytes.Buffer
	if err := GenMarkdown(cmd, &buf); err != nil {
		t.Fatalf("GenMarkdown: %v", err)
	}
	got := buf.String()
	wantLink := "[https://minikube.sigs.k8s.io/docs/handbook/accessing](/docs/handbook/accessing)"
	if !strings.Contains(got, wantLink) {
		t.Errorf("synopsis missing relative link %q:\n%s", wantLink, got)
	}
	// Examples are rendered in a code block, so URLs there must stay plain text.
	if !strings.Contains(got, "# https://minikube.sigs.k8s.io/docs/start/\nminikube start") {
		t.Errorf("example code block was modified:\n%s", got)
	}
	if cmd.Long != long {
		t.Errorf("cmd.Long was modified: %q", cmd.Long)
	}
}
