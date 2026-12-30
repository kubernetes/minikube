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

package cmd

import (
	"slices"
	"strconv"
	"testing"
	"text/template"
)

func TestServiceTunnelURLs(t *testing.T) {
	httpsFlag := serviceCmd.Flags().Lookup("https")
	if httpsFlag == nil {
		t.Fatal("https flag not found")
	}

	oldTemplate, oldHTTPS := serviceURLTemplate, https
	t.Cleanup(func() {
		serviceURLTemplate, https = oldTemplate, oldHTTPS
	})
	serviceURLTemplate = template.Must(template.New("serviceURL").Parse(defaultServiceFormatTemplate))

	// The tunnel returns one HTTP URL per forwarded port, even with --https.
	for _, tc := range []struct {
		https bool
		want  []string
	}{
		{false, []string{"http://127.0.0.1:55533", "http://127.0.0.1:55532"}},
		{true, []string{"https://127.0.0.1:55533", "https://127.0.0.1:55532"}},
	} {
		value := strconv.FormatBool(tc.https)
		t.Run("--https="+value, func(t *testing.T) {
			if err := httpsFlag.Value.Set(value); err != nil {
				t.Fatal(err)
			}
			urls := []string{"http://127.0.0.1:55533", "http://127.0.0.1:55532"}
			got, err := mutateURLs("web", urls)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("mutateURLs() = %v, want %v", got, tc.want)
			}
		})
	}
}
