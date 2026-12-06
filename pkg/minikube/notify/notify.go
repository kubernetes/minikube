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
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/blang/semver/v4"
	"github.com/spf13/viper"
	"k8s.io/klog/v2"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/run"
	"k8s.io/minikube/pkg/minikube/style"
	"k8s.io/minikube/pkg/util/lock"
	"k8s.io/minikube/pkg/version"
)

const (
	githubHTTPTimeout = 5 * time.Second
	maxAtomFeedBytes  = 10 << 20 // 10 MiB safety cap for GitHub releases Atom feed
	releaseTagMarker  = "/releases/tag/"
)

var (
	timeLayout              = time.RFC1123
	lastUpdateCheckFilePath = localpath.MakeMiniPath("last_update_check")
	githubLatestReleaseURL  = GithubMinikubeLatestReleaseURL
	githubReleasesAtomURL   = GithubMinikubeReleasesAtomURL
)

type versionFetcher func() (semver.Version, error)
type betaVersionFetcher func() (semver.Version, bool, error)

// MaybePrintUpdateTextFromGithub prints update text if needed, from github
func MaybePrintUpdateTextFromGithub(options *run.CommandOptions) {
	maybePrintUpdateText(
		LatestVersionFromGitHub,
		LatestBetaVersionFromGitHub,
		lastUpdateCheckFilePath,
		options,
	)
}

// MaybePrintUpdateTextFromAliyunMirror prints update text if needed, from Aliyun mirror
func MaybePrintUpdateTextFromAliyunMirror(options *run.CommandOptions) {
	maybePrintUpdateText(
		func() (semver.Version, error) {
			return latestVersionFromURL(GithubMinikubeReleasesAliyunURL)
		},
		func() (semver.Version, bool, error) {
			ver, err := latestVersionFromURL(GithubMinikubeBetaReleasesAliyunURL)
			if err != nil {
				return semver.Version{}, false, err
			}
			return ver, true, nil
		},
		lastUpdateCheckFilePath,
		options,
	)
}

func maybePrintUpdateText(fetchLatest versionFetcher, fetchBeta betaVersionFetcher, lastUpdatePath string, options *run.CommandOptions) {
	if !shouldCheckURLVersion(lastUpdatePath, options) {
		return
	}
	latestVersion, err := fetchLatest()
	if err != nil {
		klog.Warning(err)
		return
	}
	localVersion, err := version.GetSemverVersion()
	if err != nil {
		klog.Warning(err)
		return
	}
	if maybePrintBetaUpdateText(fetchBeta, localVersion, latestVersion, lastUpdatePath, options) {
		return
	}
	if localVersion.Compare(latestVersion) >= 0 {
		return
	}
	printUpdateText(latestVersion, lastUpdatePath)
}

// maybePrintBetaUpdateText returns true if update text is printed
func maybePrintBetaUpdateText(fetchBeta betaVersionFetcher, localVersion semver.Version, latestFullVersion semver.Version, lastUpdatePath string, options *run.CommandOptions) bool {
	if !shouldCheckURLBetaVersion(lastUpdatePath, options) {
		return false
	}
	latestBetaVersion, found, err := fetchBeta()
	if err != nil {
		klog.Warning(err)
		return false
	}
	if !found {
		return false
	}
	if latestFullVersion.Compare(latestBetaVersion) >= 0 {
		return false
	}
	if localVersion.Compare(latestBetaVersion) >= 0 {
		return false
	}
	printBetaUpdateText(latestBetaVersion, lastUpdatePath)
	return true
}

func printUpdateTextCommon(ver semver.Version, lastUpdatePath string) {
	if err := writeTimeToFile(lastUpdatePath, time.Now().UTC()); err != nil {
		klog.Errorf("write time failed: %v", err)
	}
	url := "https://github.com/kubernetes/minikube/releases/tag/v" + ver.String()
	out.Styled(style.Celebrate, `minikube {{.version}} is available! Download it: {{.url}}`, out.V{"version": ver, "url": url})
}

func printUpdateText(ver semver.Version, lastUpdatePath string) {
	printUpdateTextCommon(ver, lastUpdatePath)
	out.Styled(style.Tip, "To disable this notice, run: 'minikube config set WantUpdateNotification false'\n")
}

func printBetaUpdateText(ver semver.Version, lastUpdatePath string) {
	printUpdateTextCommon(ver, lastUpdatePath)
	out.Styled(style.Tip, "To disable beta notices, run: 'minikube config set WantBetaUpdateNotification false'")
	out.Styled(style.Tip, "To disable update notices in general, run: 'minikube config set WantUpdateNotification false'\n")
}

func shouldCheckURLVersion(filePath string, options *run.CommandOptions) bool {
	if !viper.GetBool(config.WantUpdateNotification) {
		return false
	}
	if options.NonInteractive {
		return false
	}
	if out.JSON {
		return false
	}
	lastUpdateTime := timeFromFileIfExists(filePath)
	return time.Since(lastUpdateTime).Hours() >= viper.GetFloat64(config.ReminderWaitPeriodInHours)
}

func shouldCheckURLBetaVersion(filePath string, options *run.CommandOptions) bool {
	if !viper.GetBool(config.WantBetaUpdateNotification) {
		return false
	}

	return shouldCheckURLVersion(filePath, options)
}

type operatingSystems struct {
	Darwin  string `json:"darwin,omitempty"`
	Linux   string `json:"linux,omitempty"`
	Windows string `json:"windows,omitempty"`
}

type checksums struct {
	AMD64   *operatingSystems `json:"amd64,omitempty"`
	ARM     *operatingSystems `json:"arm,omitempty"`
	ARM64   *operatingSystems `json:"arm64,omitempty"`
	PPC64LE *operatingSystems `json:"ppc64le,omitempty"`
	S390X   *operatingSystems `json:"s390x,omitempty"`
	operatingSystems
}

type Release struct {
	Checksums checksums `json:"checksums"`
	Name      string    `json:"name"`
}

type Releases struct {
	Releases []Release
}

func (r *Releases) UnmarshalJSON(p []byte) error {
	return json.Unmarshal(p, &r.Releases)
}

func getJSON(url string, target *Releases) error {
	client := &http.Client{}

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return fmt.Errorf("error creating new http request: %w", err)
	}
	ua := fmt.Sprintf("Minikube/%s Minikube-OS/%s Minikube-Arch/%s Minikube-Plaform/%s Minikube-Cloud/%s",
		version.GetVersion(), runtime.GOOS, runtime.GOARCH, platform(), cloud())

	req.Header.Set("User-Agent", ua)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("error with http GET for endpoint %s: %w", url, err)
	}

	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(target)
}

func platform() string {
	if detect.GithubActionRunner() {
		return "GitHub Action"
	}
	if detect.IsCloudShell() {
		return "Cloud Shell"
	}
	if detect.IsMicrosoftWSL() {
		return "WSL"
	}
	return "none"
}

func cloud() string {
	if detect.IsOnGCE() {
		return "GCE"
	}
	return "none"
}

func latestVersionFromURL(url string) (semver.Version, error) {
	r, err := AllVersionsFromURL(url)
	if err != nil {
		return semver.Version{}, err
	}
	return semver.Make(strings.TrimPrefix(r.Releases[0].Name, version.VersionPrefix))
}

// LatestVersionFromGitHub returns the latest stable minikube release version by
// inspecting the HTTP redirect from GitHub's /releases/latest endpoint without
// calling the rate-limited GitHub REST API.
func LatestVersionFromGitHub() (semver.Version, error) {
	return latestVersionFromGitHubURL(githubLatestReleaseURL)
}

func latestVersionFromGitHubURL(releaseURL string) (semver.Version, error) {
	klog.Info("Checking for updates...")
	client := &http.Client{
		Timeout: githubHTTPTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequest(http.MethodHead, releaseURL, nil)
	if err != nil {
		return semver.Version{}, fmt.Errorf("error creating http request for %s: %w", releaseURL, err)
	}
	req.Header.Set("User-Agent", fmt.Sprintf("minikube/%s", version.GetVersion()))

	resp, err := client.Do(req)
	if err != nil {
		return semver.Version{}, fmt.Errorf("error with http HEAD for %s: %w", releaseURL, err)
	}
	defer resp.Body.Close()

	if !isRedirectStatus(resp.StatusCode) {
		return semver.Version{}, fmt.Errorf("unexpected HTTP status %d from %s (expected redirect)", resp.StatusCode, releaseURL)
	}

	location := resp.Header.Get("Location")
	if location == "" {
		return semver.Version{}, fmt.Errorf("missing Location header in %d redirect from %s", resp.StatusCode, releaseURL)
	}

	tag, err := extractTagFromReleaseLocation(location)
	if err != nil {
		return semver.Version{}, fmt.Errorf("failed to extract release tag from %s: %w", releaseURL, err)
	}

	ver, err := semver.Make(strings.TrimPrefix(tag, version.VersionPrefix))
	if err != nil {
		return semver.Version{}, fmt.Errorf("invalid semver tag %q from %s: %w", tag, releaseURL, err)
	}
	return ver, nil
}

func isRedirectStatus(code int) bool {
	switch code {
	case http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func extractTagFromReleaseLocation(location string) (string, error) {
	parsed, err := neturl.Parse(strings.TrimSpace(location))
	if err != nil {
		return "", fmt.Errorf("invalid redirect location %q: %w", location, err)
	}

	path := parsed.Path
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	idx := strings.Index(path, releaseTagMarker)
	if idx == -1 {
		return "", fmt.Errorf("redirect location %q does not contain %q", location, releaseTagMarker)
	}

	tag := strings.TrimRight(path[idx+len(releaseTagMarker):], "/")
	if tag == "" || strings.Contains(tag, "/") {
		return "", fmt.Errorf("unable to extract release tag from location %q", location)
	}
	return tag, nil
}

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Links []atomLink `xml:"link"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

// LatestBetaVersionFromGitHub returns the highest pre-release semver version
// from the GitHub releases Atom feed. The boolean return is false (with a nil
// error) if the feed contains no pre-release entries.
func LatestBetaVersionFromGitHub() (semver.Version, bool, error) {
	return latestBetaVersionFromAtomURL(githubReleasesAtomURL)
}

func latestBetaVersionFromAtomURL(atomURL string) (semver.Version, bool, error) {
	client := &http.Client{
		Timeout: githubHTTPTimeout,
	}

	req, err := http.NewRequest(http.MethodGet, atomURL, nil)
	if err != nil {
		return semver.Version{}, false, fmt.Errorf("error creating http request for %s: %w", atomURL, err)
	}
	req.Header.Set("User-Agent", fmt.Sprintf("minikube/%s", version.GetVersion()))

	resp, err := client.Do(req)
	if err != nil {
		return semver.Version{}, false, fmt.Errorf("error with http GET for %s: %w", atomURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return semver.Version{}, false, fmt.Errorf("unexpected HTTP status %d from %s", resp.StatusCode, atomURL)
	}

	var feed atomFeed
	if err := xml.NewDecoder(io.LimitReader(resp.Body, maxAtomFeedBytes)).Decode(&feed); err != nil {
		return semver.Version{}, false, fmt.Errorf("error decoding atom feed from %s: %w", atomURL, err)
	}

	var latestBeta semver.Version
	found := false
	for _, entry := range feed.Entries {
		tag, ok := extractTagFromAtomEntry(entry)
		if !ok || !strings.HasPrefix(tag, version.VersionPrefix) {
			continue
		}
		ver, err := semver.Make(strings.TrimPrefix(tag, version.VersionPrefix))
		if err != nil {
			continue
		}
		if !isMinikubePreRelease(ver) {
			continue
		}
		if !found || ver.GT(latestBeta) {
			latestBeta = ver
			found = true
		}
	}

	return latestBeta, found, nil
}

// isMinikubePreRelease reports whether ver is a genuine minikube pre-release
// channel (alpha, beta, rc — optionally with a compact numeric suffix such as
// beta0/alpha1/rc1) rather than a non-release semver prerelease tag like
// per-PR ISO versions (e.g. v1.40.0-1796120686-24158) or dev/iso tags.
func isMinikubePreRelease(ver semver.Version) bool {
	if len(ver.Pre) == 0 || ver.Pre[0].IsNum {
		return false
	}
	channel := strings.ToLower(ver.Pre[0].VersionStr)
	for _, prefix := range []string{"alpha", "beta", "rc"} {
		if rest, ok := strings.CutPrefix(channel, prefix); ok {
			return isDigitsOrEmpty(rest)
		}
	}
	return false
}

func isDigitsOrEmpty(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func extractTagFromAtomEntry(entry atomEntry) (string, bool) {
	for _, link := range entry.Links {
		if link.Rel != "" && link.Rel != "alternate" {
			continue
		}
		if tag, err := extractTagFromReleaseLocation(link.Href); err == nil {
			return tag, true
		}
	}
	return "", false
}

// AllVersionsFromURL get all versions from a JSON URL
func AllVersionsFromURL(url string) (Releases, error) {
	var releases Releases
	klog.Info("Checking for updates...")
	if err := getJSON(url, &releases); err != nil {
		return releases, fmt.Errorf("Error getting json from minikube version url: %w", err)
	}
	if len(releases.Releases) == 0 {
		return releases, fmt.Errorf("There were no json releases at the url specified: %s", url)
	}
	return releases, nil
}

func writeTimeToFile(path string, inputTime time.Time) error {
	err := lock.WriteFile(path, []byte(inputTime.Format(timeLayout)), 0o644)
	if err != nil {
		return fmt.Errorf("Error writing current update time to file: : %w", err)
	}
	return nil
}

func timeFromFileIfExists(path string) time.Time {
	lastUpdateCheckTime, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}
	timeInFile, err := time.Parse(timeLayout, string(lastUpdateCheckTime))
	if err != nil {
		return time.Time{}
	}
	return timeInFile
}

// DownloadURL returns a URL to get minikube binary version ver for platform os/arch
func DownloadURL(ver, osName, arch string) string {
	if ver == "" || strings.HasSuffix(ver, "-unset") || osName == "" || arch == "" {
		return "https://github.com/kubernetes/minikube/releases"
	}
	sfx := ""
	if osName == "windows" {
		sfx = ".exe"
	}
	return fmt.Sprintf("https://github.com/kubernetes/minikube/releases/download/%s/minikube-%s-%s%s",
		ver, osName, arch, sfx)
}
