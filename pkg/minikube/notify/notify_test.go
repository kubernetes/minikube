/*
Copyright 2016 The Kubernetes Authors All rights reserved.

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

package notify

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/blang/semver/v4"
	"github.com/spf13/viper"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/run"
	"k8s.io/minikube/pkg/minikube/tests"
	"k8s.io/minikube/pkg/version"
)

func TestShouldCheckURLVersion(t *testing.T) {
	tempDir := tests.MakeTempDir(t)

	lastUpdateCheckFilePath := filepath.Join(tempDir, "last_update_check")

	// test that if users disable update notification in config, the URL version does not get checked
	viper.Set(config.WantUpdateNotification, false)
	if shouldCheckURLVersion(lastUpdateCheckFilePath, &run.CommandOptions{}) {
		t.Fatalf("shouldCheckURLVersion returned true even though config had WantUpdateNotification: false")
	}

	// test that if users want update notification, the URL version does get checked
	viper.Set(config.WantUpdateNotification, true)
	if !shouldCheckURLVersion(lastUpdateCheckFilePath, &run.CommandOptions{}) {
		t.Fatalf("shouldCheckURLVersion returned false even though there was no last_update_check file")
	}

	// test that update notifications get triggered if it has been longer than 24 hours
	viper.Set(config.ReminderWaitPeriodInHours, 24)

	// time.Time{} returns time -> January 1, year 1, 00:00:00.000000000 UTC.
	if err := writeTimeToFile(lastUpdateCheckFilePath, time.Time{}); err != nil {
		t.Errorf("write failed: %v", err)
	}
	if !shouldCheckURLVersion(lastUpdateCheckFilePath, &run.CommandOptions{}) {
		t.Fatalf("shouldCheckURLVersion returned false even though longer than 24 hours since last update")
	}

	// test that update notifications do not get triggered if it has been less than 24 hours
	if err := writeTimeToFile(lastUpdateCheckFilePath, time.Now().UTC()); err != nil {
		t.Errorf("write failed: %v", err)
	}
	if shouldCheckURLVersion(lastUpdateCheckFilePath, &run.CommandOptions{}) {
		t.Fatalf("shouldCheckURLVersion returned true even though less than 24 hours since last update")
	}

}

func TestShouldCheckURLBetaVersion(t *testing.T) {
	viper.Set("interactive", true)
	tempDir := tests.MakeTempDir(t)

	lastUpdateCheckFilePath := filepath.Join(tempDir, "last_update_check")
	viper.Set(config.WantUpdateNotification, true)

	// test if the user disables beta update notification in config, the URL version does not get checked
	viper.Set(config.WantBetaUpdateNotification, false)
	if shouldCheckURLBetaVersion(lastUpdateCheckFilePath, &run.CommandOptions{}) {
		t.Fatalf("shouldCheckURLBetaVersion returned true even though config had WantBetaUpdateNotification: false")
	}

	// test if the user enables beta update notification in config, the URL version does get checked
	viper.Set(config.WantBetaUpdateNotification, true)
	if !shouldCheckURLBetaVersion(lastUpdateCheckFilePath, &run.CommandOptions{}) {
		t.Fatalf("shouldCheckURLBetaVersion returned false even though config had WantBetaUpdateNotification: true")
	}
}

type URLHandlerCorrect struct {
	releases []Release
}

func (h *URLHandlerCorrect) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	b, err := json.Marshal(h.releases)
	if err != nil {
		fmt.Println(err)
		return
	}
	w.Header().Set("Content-Type", "application/javascript")
	_, err = fmt.Fprint(w, string(b))
	if err != nil {
		fmt.Println(err)
		return
	}
}

func TestLatestVersionFromURLCorrect(t *testing.T) {
	// test that the version is correctly parsed if valid JSON is returned by the url endpoint
	versionFromURL := "0.0.0-dev"
	handler := &URLHandlerCorrect{
		releases: []Release{{Name: version.VersionPrefix + versionFromURL}},
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	latestVersion, err := latestVersionFromURL(server.URL)
	if err != nil {
		t.Fatal(err.Error())
	}
	expectedVersion, _ := semver.Make(versionFromURL)
	if latestVersion.Compare(expectedVersion) != 0 {
		t.Fatalf("Expected latest version from URL to be %s, it was instead %s", expectedVersion, latestVersion)
	}
}

type URLHandlerNone struct{}

func (h *URLHandlerNone) ServeHTTP(_ http.ResponseWriter, _ *http.Request) {
}

func TestLatestVersionFromURLNone(t *testing.T) {
	// test that an error is returned if nothing is returned at the url endpoint
	handler := &URLHandlerNone{}
	server := httptest.NewServer(handler)
	defer server.Close()

	_, err := latestVersionFromURL(server.URL)
	if err == nil {
		t.Fatalf("No version value was returned from URL but no error was thrown")
	}
}

type URLHandlerMalformed struct{}

func (h *URLHandlerMalformed) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript")
	fmt.Fprintf(w, "Malformed JSON")
}

func TestLatestVersionFromURLMalformed(t *testing.T) {
	// test that an error is returned if malformed JSON is at the url endpoint
	handler := &URLHandlerMalformed{}
	server := httptest.NewServer(handler)
	defer server.Close()

	_, err := latestVersionFromURL(server.URL)
	if err == nil {
		t.Fatalf("Malformed version value was returned from URL but no error was thrown")
	}
}

func TestExtractTagFromReleaseLocation(t *testing.T) {
	tests := []struct {
		name     string
		location string
		want     string
		wantErr  bool
	}{
		{
			name:     "standard github url",
			location: "https://github.com/kubernetes/minikube/releases/tag/v1.40.0",
			want:     "v1.40.0",
		},
		{
			name:     "relative location with owner and repo",
			location: "/kubernetes/minikube/releases/tag/v1.40.0",
			want:     "v1.40.0",
		},
		{
			name:     "relative location without leading slash",
			location: "releases/tag/v1.40.2",
			want:     "v1.40.2",
		},
		{
			name:     "trailing slash with query string and fragment",
			location: "https://github.com/kubernetes/minikube/releases/tag/v1.40.0/?utm_source=test#notes",
			want:     "v1.40.0",
		},
		{
			name:     "url-encoded build metadata in tag",
			location: "https://github.com/kubernetes/minikube/releases/tag/v1.40.0%2Bbuild.1",
			want:     "v1.40.0+build.1",
		},
		{
			name:     "missing releases tag path",
			location: "https://github.com/kubernetes/minikube/releases",
			wantErr:  true,
		},
		{
			name:     "empty tag",
			location: "https://github.com/kubernetes/minikube/releases/tag/",
			wantErr:  true,
		},
		{
			name:     "extra path segment after tag",
			location: "https://github.com/kubernetes/minikube/releases/tag/v1.40.0/extra",
			wantErr:  true,
		},
		{
			name:     "nested releases tag path",
			location: "https://github.com/kubernetes/minikube/releases/tag/foo/releases/tag/v1.40.0",
			wantErr:  true,
		},
		{
			name:     "url-encoded slash in tag",
			location: "https://github.com/kubernetes/minikube/releases/tag/iso%2Fv1.40.0",
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extractTagFromReleaseLocation(tc.location)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("extractTagFromReleaseLocation(%q) = %q, want error", tc.location, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("extractTagFromReleaseLocation(%q) unexpected error: %v", tc.location, err)
			}
			if got != tc.want {
				t.Fatalf("extractTagFromReleaseLocation(%q) = %q, want %q", tc.location, got, tc.want)
			}
		})
	}
}

func TestLatestVersionFromGitHubURL(t *testing.T) {
	t.Run("redirect does not follow target and uses HEAD with minikube User-Agent", func(t *testing.T) {
		var targetHits atomic.Int32
		var gotMethod atomic.Value
		var gotUserAgent atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/kubernetes/minikube/releases/tag/v1.40.0" {
				targetHits.Add(1)
				w.WriteHeader(http.StatusOK)
				return
			}
			gotMethod.Store(r.Method)
			gotUserAgent.Store(r.Header.Get("User-Agent"))
			w.Header().Set("Location", "http://"+r.Host+"/kubernetes/minikube/releases/tag/v1.40.0")
			w.WriteHeader(http.StatusFound)
		}))
		defer server.Close()

		got, err := latestVersionFromGitHubURL(server.URL + "/kubernetes/minikube/releases/latest")
		if err != nil {
			t.Fatalf("latestVersionFromGitHubURL returned unexpected error: %v", err)
		}
		want := semver.MustParse("1.40.0")
		if !got.Equals(want) {
			t.Fatalf("got version %s, want %s", got, want)
		}
		if method, _ := gotMethod.Load().(string); method != http.MethodHead {
			t.Fatalf("got HTTP method %q, want %q", method, http.MethodHead)
		}
		wantUA := fmt.Sprintf("minikube/%s", version.GetVersion())
		if ua, _ := gotUserAgent.Load().(string); ua != wantUA {
			t.Fatalf("got User-Agent %q, want %q", ua, wantUA)
		}
		if targetHits.Load() != 0 {
			t.Fatalf("redirect target was requested %d times, want 0", targetHits.Load())
		}
	})

	redirectStatuses := []int{
		http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect,
	}
	for _, status := range redirectStatuses {
		t.Run(fmt.Sprintf("HTTP %d redirect", status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", "https://github.com/kubernetes/minikube/releases/tag/v1.40.0")
				w.WriteHeader(status)
			}))
			defer server.Close()

			got, err := latestVersionFromGitHubURL(server.URL)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if want := semver.MustParse("1.40.0"); !got.Equals(want) {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}

	errorCases := []struct {
		name     string
		status   int
		location string
	}{
		{name: "http 200 non-redirect", status: http.StatusOK},
		{name: "http 404 not found", status: http.StatusNotFound},
		{name: "http 500 internal server error", status: http.StatusInternalServerError},
		{name: "redirect missing Location header", status: http.StatusFound},
		{name: "redirect without releases tag path", status: http.StatusFound, location: "https://github.com/kubernetes/minikube/releases"},
		{name: "redirect with invalid semver tag", status: http.StatusFound, location: "https://github.com/kubernetes/minikube/releases/tag/not-a-semver"},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.location != "" {
					w.Header().Set("Location", tc.location)
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()

			if got, err := latestVersionFromGitHubURL(server.URL); err == nil {
				t.Fatalf("expected error, got version %s", got)
			}
		})
	}
}

func TestLatestBetaVersionFromAtomURL(t *testing.T) {
	t.Run("uses GET with minikube User-Agent and picks highest numeric beta", func(t *testing.T) {
		var gotMethod atomic.Value
		var gotUserAgent atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod.Store(r.Method)
			gotUserAgent.Store(r.Header.Get("User-Agent"))
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = fmt.Fprint(w, buildAtomFeedXML("v1.39.0", "v1.40.0-beta.2", "v1.40.0-beta.10", "non-semver-tag", "v1.38.0-beta.0"))
		}))
		defer server.Close()

		got, found, err := latestBetaVersionFromAtomURL(server.URL)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !found {
			t.Fatalf("expected prerelease to be found")
		}
		if want := semver.MustParse("1.40.0-beta.10"); !got.Equals(want) {
			t.Fatalf("got %s, want %s", got, want)
		}
		if method, _ := gotMethod.Load().(string); method != http.MethodGet {
			t.Fatalf("got HTTP method %q, want %q", method, http.MethodGet)
		}
		wantUA := fmt.Sprintf("minikube/%s", version.GetVersion())
		if ua, _ := gotUserAgent.Load().(string); ua != wantUA {
			t.Fatalf("got User-Agent %q, want %q", ua, wantUA)
		}
	})

	feedCases := []struct {
		name      string
		tags      []string
		wantFound bool
		wantVer   string
	}{
		{
			name:      "accepts alpha beta and rc channels in numeric semver order",
			tags:      []string{"v1.40.0-alpha.1", "v1.40.0-beta.0", "v1.40.0-rc.2", "v1.40.0-rc.10"},
			wantFound: true,
			wantVer:   "1.40.0-rc.10",
		},
		{
			name:      "ignores non-release prereleases and non-v tags",
			tags:      []string{"v1.40.0-1796120686-24158", "v1.40.0-beta.0-1796120686-24158", "v1.40.0-beta2", "v1.40.0-iso.0", "1.45.0-beta.0"},
			wantFound: false,
		},
		{
			name:      "only stable releases returns not found without error",
			tags:      []string{"v1.39.0", "v1.38.1"},
			wantFound: false,
		},
		{
			name:      "empty feed returns not found without error",
			tags:      nil,
			wantFound: false,
		},
	}

	for _, tc := range feedCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, buildAtomFeedXML(tc.tags...))
			}))
			defer server.Close()

			got, found, err := latestBetaVersionFromAtomURL(server.URL)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if found != tc.wantFound {
				t.Fatalf("found = %t (ver=%s), want %t", found, got, tc.wantFound)
			}
			if tc.wantFound {
				if want := semver.MustParse(tc.wantVer); !got.Equals(want) {
					t.Fatalf("got %s, want %s", got, want)
				}
			}
		})
	}

	t.Run("rejects slash-containing tags and entries missing link", func(t *testing.T) {
		atomXML := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <link rel="alternate" type="text/html" href="https://github.com/kubernetes/minikube/releases/tag/iso%2Fv1.40.0-beta.0"/>
  </entry>
  <entry>
    <id>tag:github.com,2008:Repository/56353740/v1.41.0-beta.0</id>
  </entry>
</feed>`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, atomXML)
		}))
		defer server.Close()

		got, found, err := latestBetaVersionFromAtomURL(server.URL)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if found {
			t.Fatalf("expected invalid/missing-link entries to be ignored, got %s", got)
		}
	})

	t.Run("respects link rel attribute and ignores non-alternate or empty-href links", func(t *testing.T) {
		atomXML := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <link rel="self" type="application/atom+xml" href="https://github.com/kubernetes/minikube/releases/tag/v9.9.9-beta.0"/>
    <link rel="enclosure" href="https://github.com/kubernetes/minikube/releases/tag/v8.8.8-beta.0"/>
    <link rel="alternate" type="text/html"/>
    <link rel="alternate" type="text/html" href="https://github.com/kubernetes/minikube/releases/tag/v1.40.0-beta.1"/>
  </entry>
</feed>`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, atomXML)
		}))
		defer server.Close()

		got, found, err := latestBetaVersionFromAtomURL(server.URL)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !found {
			t.Fatalf("expected prerelease to be found")
		}
		if want := semver.MustParse("1.40.0-beta.1"); !got.Equals(want) {
			t.Fatalf("got %s, want %s", got, want)
		}
	})

	errorCases := []struct {
		name   string
		status int
		body   string
	}{
		{name: "malformed xml", status: http.StatusOK, body: `<feed><entry><id>unclosed`},
		{name: "empty response body", status: http.StatusOK, body: ``},
		{name: "non-atom html document", status: http.StatusOK, body: `<html><body>not a feed</body></html>`},
		{name: "http 404 error", status: http.StatusNotFound, body: `Not Found`},
		{name: "http 500 error", status: http.StatusInternalServerError, body: `Internal Server Error`},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()

			if _, _, err := latestBetaVersionFromAtomURL(server.URL); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestIsMinikubePreRelease(t *testing.T) {
	tests := []struct {
		ver  string
		want bool
	}{
		// Accepted channels (strict lowercase channel + numeric identifier)
		{ver: "1.40.0-alpha.0", want: true},
		{ver: "1.40.0-alpha.1", want: true},
		{ver: "1.40.0-beta.0", want: true},
		{ver: "1.40.0-beta.10", want: true},
		{ver: "1.40.0-rc.1", want: true},

		// Rejected shapes
		{ver: "1.40.0", want: false},
		{ver: "1.40.0-beta", want: false},
		{ver: "1.40.0-beta2", want: false},
		{ver: "1.40.0-beta10", want: false},
		{ver: "1.40.0-rc1", want: false},
		{ver: "1.40.0-Beta.2", want: false},
		{ver: "1.40.0-betamax.1", want: false},
		{ver: "1.40.0-rcx", want: false},
		{ver: "1.40.0-alphabet", want: false},
		{ver: "1.40.0-beta.0-1796120686-24158", want: false},
		{ver: "1.40.0-beta.0.1", want: false},
		{ver: "1.40.0-beta.foo", want: false},
		{ver: "1.40.0-beta.0+build1", want: false},
		{ver: "1.40.0-1796120686-24158", want: false},
		{ver: "1.40.0-iso.0", want: false},
		{ver: "1.40.0-dev.1", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.ver, func(t *testing.T) {
			v := semver.MustParse(tc.ver)
			if got := isMinikubePreRelease(v); got != tc.want {
				t.Errorf("isMinikubePreRelease(%q) = %t, want %t", tc.ver, got, tc.want)
			}
		})
	}
}

func buildAtomFeedXML(tags ...string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom">` + "\n")
	for _, tag := range tags {
		fmt.Fprintf(&b, `  <entry><id>tag:github.com,2008:Repository/56353740/%s</id><link rel="alternate" type="text/html" href="https://github.com/kubernetes/minikube/releases/tag/%s"/><title>%s</title></entry>`+"\n", tag, tag, tag)
	}
	b.WriteString(`</feed>`)
	return b.String()
}

func TestMaybePrintUpdateText(t *testing.T) {
	currentVersion := version.GetVersion()
	// v0.0.0-alpha.0 sorts below both v0.0.0-unset (bare go test) and any release version (make test).
	olderBetaTag := "v0.0.0-alpha.0"

	var tc = []struct {
		wantUpdateNotification     bool
		wantBetaUpdateNotification bool
		nonInteractive             bool
		jsonOutput                 bool
		recentLastUpdateCheck      bool
		latestFullTag              string
		atomTags                   []string
		description                string
		want                       string
		wantStableRequests         int32
		wantBetaRequests           int32
	}{
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: true,
			latestFullTag:              "v99.0.0",
			atomTags:                   []string{"v99.0.0", "v99.0.0-beta.0"},
			description:                "latest full version greater",
			want:                       "99.0.0 ",
			wantStableRequests:         1,
			wantBetaRequests:           1,
		},
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: true,
			latestFullTag:              "v97.0.0",
			atomTags:                   []string{"v98.0.0-beta.0", "v97.0.0"},
			description:                "latest beta version greater",
			want:                       "98.0.0-beta.0",
			wantStableRequests:         1,
			wantBetaRequests:           1,
		},
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: true,
			latestFullTag:              "v99.0.0",
			atomTags:                   []string{"v99.0.0", "v98.0.0"},
			description:                "stable newer and atom feed has only stable releases",
			want:                       "99.0.0 ",
			wantStableRequests:         1,
			wantBetaRequests:           1,
		},
		{
			wantUpdateNotification:     false,
			wantBetaUpdateNotification: true,
			latestFullTag:              "v97.0.0",
			atomTags:                   []string{"v98.0.0-beta.0"},
			description:                "notification unwanted makes no network calls",
			wantStableRequests:         0,
			wantBetaRequests:           0,
		},
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: true,
			nonInteractive:             true,
			latestFullTag:              "v99.0.0",
			atomTags:                   []string{"v99.0.0-beta.0"},
			description:                "non-interactive makes no network calls",
			wantStableRequests:         0,
			wantBetaRequests:           0,
		},
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: true,
			jsonOutput:                 true,
			latestFullTag:              "v99.0.0",
			atomTags:                   []string{"v99.0.0-beta.0"},
			description:                "json output makes no network calls",
			wantStableRequests:         0,
			wantBetaRequests:           0,
		},
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: true,
			recentLastUpdateCheck:      true,
			latestFullTag:              "v99.0.0",
			atomTags:                   []string{"v99.0.0-beta.0"},
			description:                "within reminder wait period makes no network calls",
			wantStableRequests:         0,
			wantBetaRequests:           0,
		},
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: false,
			latestFullTag:              currentVersion,
			atomTags:                   []string{"v95.0.0-beta.0"},
			description:                "beta notification unwanted skips atom feed",
			wantStableRequests:         1,
			wantBetaRequests:           0,
		},
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: true,
			latestFullTag:              currentVersion,
			atomTags:                   []string{olderBetaTag},
			description:                "local version up-to-date with stable and beta",
			wantStableRequests:         1,
			wantBetaRequests:           1,
		},
		{
			wantUpdateNotification:     true,
			wantBetaUpdateNotification: true,
			latestFullTag:              currentVersion,
			atomTags:                   []string{"v1.39.0", "v1.38.0"},
			description:                "local version up-to-date and atom feed has only stable releases",
			wantStableRequests:         1,
			wantBetaRequests:           1,
		},
	}

	origReminderWait := viper.Get(config.ReminderWaitPeriodInHours)
	origWantUpdate := viper.Get(config.WantUpdateNotification)
	origWantBeta := viper.Get(config.WantBetaUpdateNotification)
	t.Cleanup(func() {
		viper.Set(config.ReminderWaitPeriodInHours, origReminderWait)
		viper.Set(config.WantUpdateNotification, origWantUpdate)
		viper.Set(config.WantBetaUpdateNotification, origWantBeta)
	})

	viper.Set(config.ReminderWaitPeriodInHours, 24)
	for _, tt := range tc {
		t.Run(tt.description, func(t *testing.T) {
			tempDir := tests.MakeTempDir(t)
			outputBuffer := tests.NewFakeFile()
			out.SetOutFile(outputBuffer)
			origJSON := out.JSON
			out.SetJSON(tt.jsonOutput)
			t.Cleanup(func() {
				out.SetJSON(origJSON)
				out.SetOutFile(os.Stdout)
			})

			viper.Set(config.WantUpdateNotification, tt.wantUpdateNotification)
			viper.Set(config.WantBetaUpdateNotification, tt.wantBetaUpdateNotification)

			var stableHits atomic.Int32
			stableServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				stableHits.Add(1)
				w.Header().Set("Location", "https://github.com/kubernetes/minikube/releases/tag/"+tt.latestFullTag)
				w.WriteHeader(http.StatusFound)
			}))
			defer stableServer.Close()

			var betaHits atomic.Int32
			betaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				betaHits.Add(1)
				_, _ = fmt.Fprint(w, buildAtomFeedXML(tt.atomTags...))
			}))
			defer betaServer.Close()

			lastCheckPath := filepath.Join(tempDir, "last_update_check")
			if tt.recentLastUpdateCheck {
				if err := writeTimeToFile(lastCheckPath, time.Now().UTC()); err != nil {
					t.Fatalf("writeTimeToFile failed: %v", err)
				}
			}

			origLatestURL := githubLatestReleaseURL
			origAtomURL := githubReleasesAtomURL
			origLastCheck := lastUpdateCheckFilePath
			githubLatestReleaseURL = stableServer.URL
			githubReleasesAtomURL = betaServer.URL
			lastUpdateCheckFilePath = lastCheckPath
			t.Cleanup(func() {
				githubLatestReleaseURL = origLatestURL
				githubReleasesAtomURL = origAtomURL
				lastUpdateCheckFilePath = origLastCheck
			})

			MaybePrintUpdateTextFromGithub(&run.CommandOptions{NonInteractive: tt.nonInteractive})
			got := outputBuffer.String()
			if (tt.want == "" && len(got) != 0) || (tt.want != "" && !strings.Contains(got, tt.want)) {
				t.Fatalf("Expected MaybePrintUpdateTextFromGithub to contain %q (current=%s, full=%s, atom=%v), got [%s]",
					tt.want, version.GetVersion(), tt.latestFullTag, tt.atomTags, got)
			}
			if stableHits.Load() != tt.wantStableRequests {
				t.Fatalf("stable endpoint requests = %d, want %d", stableHits.Load(), tt.wantStableRequests)
			}
			if betaHits.Load() != tt.wantBetaRequests {
				t.Fatalf("beta atom endpoint requests = %d, want %d", betaHits.Load(), tt.wantBetaRequests)
			}
		})
	}
}

func TestDownloadURL(t *testing.T) {
	const urlBase = "https://github.com/kubernetes/minikube/releases/download/"
	type args struct {
		ver  string
		os   string
		arch string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{"linux-amd64", args{"foo", "linux", "amd64"}, urlBase + "foo/minikube-linux-amd64"},
		{"linux-arm64", args{"foo", "linux", "arm64"}, urlBase + "foo/minikube-linux-arm64"},
		{"darwin-amd64", args{"foo", "darwin", "amd64"}, urlBase + "foo/minikube-darwin-amd64"},
		{"darwin-arm64", args{"foo", "darwin", "arm64"}, urlBase + "foo/minikube-darwin-arm64"},
		{"windows", args{"foo", "windows", "amd64"}, urlBase + "foo/minikube-windows-amd64.exe"},
		{"linux-unset", args{"foo-unset", "linux", "amd64"}, "https://github.com/kubernetes/minikube/releases"},
		{"linux-unset", args{"foo-unset", "windows", "arm64"}, "https://github.com/kubernetes/minikube/releases"},
		{"windows-zzz", args{"bar", "windows", "zzz"}, urlBase + "bar/minikube-windows-zzz.exe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DownloadURL(tt.args.ver, tt.args.os, tt.args.arch); got != tt.want {
				t.Errorf("DownloadURL() = %v, want %v", got, tt.want)
			}
		})
	}
}
