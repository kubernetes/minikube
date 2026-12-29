/*
Copyright 2020 The Kubernetes Authors All rights reserved.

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

package download

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"k8s.io/minikube/pkg/minikube/build"
	"k8s.io/minikube/pkg/minikube/constants"
	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/localpath"
)

// Force download tests to run in serial.
func TestDownload(t *testing.T) {
	t.Run("BinaryDownloadPreventsMultipleDownload", testBinaryDownloadPreventsMultipleDownload)
	t.Run("PreloadDownloadPreventsMultipleDownload", testPreloadDownloadPreventsMultipleDownload)
	t.Run("ImageToCache", testImageToCache)
	t.Run("ImageExistsInDaemon", testImageExistsInDaemon)
	t.Run("PreloadNotExists", testPreloadNotExists)
	t.Run("PreloadExistsCaching", testPreloadExistsCaching)
	t.Run("PreloadWithCachedSizeZero", testPreloadWithCachedSizeZero)
	t.Run("DownloadPreloadWithoutChecksum", testDownloadPreloadWithoutChecksum)
}

func TestKicbaseArtifact(t *testing.T) {
	const (
		buildPrimary     = "oci://quay.io/minikube/build/kicbase"
		releasePrimary   = "oci://quay.io/minikube/kicbase"
		releaseSecondary = "oci://docker.io/minikube/kicbase"
		index            = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	)
	releaseDigests := build.Digests{
		Index: index,
		Images: map[string]string{
			"amd64":   "sha256:2222222222222222222222222222222222222222222222222222222222222222",
			"arm64":   "sha256:3333333333333333333333333333333333333333333333333333333333333333",
			"ppc64le": "sha256:4444444444444444444444444444444444444444444444444444444444444444",
			"s390x":   "sha256:5555555555555555555555555555555555555555555555555555555555555555",
		},
	}
	for _, tc := range []struct {
		name  string
		input build.Artifact
		want  Artifact
	}{
		{
			name: "build",
			input: build.Artifact{
				Version: "v1.40.0-1797875850-24339",
				Sources: []string{buildPrimary},
				Digests: build.Digests{Index: index},
			},
			want: Artifact{
				Version: "v1.40.0-1797875850-24339",
				Sources: []string{buildPrimary},
				Digests: &Digests{Index: index},
			},
		},
		{
			name: "release",
			input: build.Artifact{
				Version: "v1.40.0",
				Sources: []string{releasePrimary, releaseSecondary},
				Digests: releaseDigests,
			},
			want: Artifact{
				Version: "v1.40.0",
				Sources: []string{
					releasePrimary,
					releaseSecondary,
					kicbaseTarballURL("v1.40.0"),
				},
				Digests: &Digests{
					Index: index,
					Image: releaseDigests.Images[runtime.GOARCH],
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := KicbaseArtifact(tc.input)
			if diff := cmp.Diff(tc.want, got, cmpopts.IgnoreUnexported(Artifact{})); diff != "" {
				t.Fatalf("KicbaseArtifact() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestGHKicbaseTarballToCache(t *testing.T) {
	const index = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	t.Run("release", func(t *testing.T) {
		setupTestMiniHome(t)
		var cachePath string
		DownloadMock = func(_, dst string) error {
			cachePath = dst
			return nil
		}
		artifact := build.Artifact{
			Version: "v1.40.0",
			Sources: []string{
				"oci://quay.io/minikube/kicbase",
				"oci://docker.io/minikube/kicbase",
			},
			Digests: build.Digests{Index: index},
		}
		got, err := GHKicbaseTarballToCache(artifact)
		if err != nil {
			t.Fatal(err)
		}
		if want := "quay.io/minikube/kicbase:v1.40.0"; got != want {
			t.Errorf("image reference = %q, want %q", got, want)
		}
		if want := filepath.Join(detect.KICCacheDir(), "kicbase_v1.40.0.tar"); cachePath != want {
			t.Errorf("download destination = %q, want %q", cachePath, want)
		}
	})

	t.Run("build", func(t *testing.T) {
		setupTestMiniHome(t)
		DownloadMock = func(_, _ string) error {
			t.Fatal("attempted to download a tarball for a build version")
			return nil
		}
		artifact := build.Artifact{
			Version: "v1.40.0-1797875850-24339",
			Sources: []string{"oci://quay.io/minikube/build/kicbase"},
			Digests: build.Digests{Index: index},
		}
		if _, err := GHKicbaseTarballToCache(artifact); err == nil {
			t.Error("accepted a build version")
		}
	})
}

func TestHasKicbaseRelease(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"v1.39.0", true},
		{"v1.39.0-1797875850-24318", false},
		{"v1.39.0-beta.0", false},
		{"v1.39.0+build", false},
		{"", false},
	} {
		if got := HasKicbaseRelease(tc.version); got != tc.want {
			t.Errorf("HasKicbaseRelease(%q) = %t, want %t", tc.version, got, tc.want)
		}
	}
}

// Returns a mock function that sleeps before incrementing `downloadsCounter` and creates the requested file.
func mockSleepDownload(downloadsCounter *int) func(src, dst string) error {
	return func(src, dst string) error {
		// Sleep for 200ms to assure locking must have occurred.
		time.Sleep(time.Millisecond * 200)
		*downloadsCounter++
		return CreateDstDownloadMock(src, dst)
	}
}

// setupTestMiniHome gives each test a fresh MINIKUBE_HOME without creating the
// cache directory and restores the shared download/preload mocks afterward.
func setupTestMiniHome(t *testing.T) {
	t.Helper()
	tmpHome := t.TempDir()
	t.Setenv(localpath.MinikubeHome, tmpHome)
	origDownloadMock := DownloadMock
	origCheckCache := checkCache
	origCheckPreloadExists := checkPreloadExists
	origGetChecksumGCS := getChecksumGCS
	origGetChecksumGithub := getChecksumGithub
	t.Cleanup(func() {
		DownloadMock = origDownloadMock
		checkCache = origCheckCache
		checkPreloadExists = origCheckPreloadExists
		getChecksumGCS = origGetChecksumGCS
		getChecksumGithub = origGetChecksumGithub
	})
}

func testBinaryDownloadPreventsMultipleDownload(t *testing.T) {
	setupTestMiniHome(t)
	downloadNum := 0
	DownloadMock = mockSleepDownload(&downloadNum)

	checkCache = func(_ string) (fs.FileInfo, error) {
		if downloadNum == 0 {
			return nil, errors.New("some error")
		}
		return nil, nil
	}

	var group sync.WaitGroup
	group.Add(2)
	dlCall := func() {
		if _, err := Binary("kubectl", "v1.20.2", "linux", "amd64", ""); err != nil {
			t.Errorf("Failed to download binary: %+v", err)
		}
		group.Done()
	}

	go dlCall()
	go dlCall()

	group.Wait()

	if downloadNum != 1 {
		t.Errorf("Expected only 1 download attempt but got %v!", downloadNum)
	}
}

func testPreloadDownloadPreventsMultipleDownload(t *testing.T) {
	setupTestMiniHome(t)

	downloadNum := 0
	DownloadMock = mockSleepDownload(&downloadNum)
	f, err := os.CreateTemp("", "preload")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	defer os.Remove(f.Name())
	if _, err := f.Write([]byte("data")); err != nil {
		t.Fatalf("failed to write to temp file: %v", err)
	}

	checkCache = func(_ string) (fs.FileInfo, error) {
		if downloadNum == 0 {
			return nil, errors.New("some error")
		}
		return os.Stat(f.Name())
	}
	checkPreloadExists = func(_, _, _ string, _ ...bool) bool { return true }
	getChecksumGCS = func(_, _ string) ([]byte, error) { return []byte("check"), nil }

	var group sync.WaitGroup
	group.Add(2)
	dlCall := func() {
		if err := Preload(constants.DefaultKubernetesVersion, constants.Docker, "docker"); err != nil {
			t.Logf("Failed to download preload: %+v (may be ok)", err)
		}
		group.Done()
	}

	go dlCall()
	go dlCall()

	group.Wait()

	if downloadNum != 1 {
		t.Errorf("Expected only 1 download attempt but got %v!", downloadNum)
	}
}

func testPreloadNotExists(t *testing.T) {
	setupTestMiniHome(t)
	downloadNum := 0
	DownloadMock = mockSleepDownload(&downloadNum)

	checkCache = func(_ string) (fs.FileInfo, error) { return nil, errors.New("cache not found") }
	checkPreloadExists = func(_, _, _ string, _ ...bool) bool { return false }
	getChecksumGCS = func(_, _ string) ([]byte, error) { return []byte("check"), nil }

	err := Preload(constants.DefaultKubernetesVersion, constants.Docker, "docker")
	if err != nil {
		t.Errorf("Expected no error when preload exists")
	}

	if downloadNum != 0 {
		t.Errorf("Expected no download attempt but got %v!", downloadNum)
	}
}

func testImageToCache(t *testing.T) {
	setupTestMiniHome(t)
	downloadNum := 0
	DownloadMock = mockSleepDownload(&downloadNum)

	checkImageExistsInCache = func(_ string) bool { return downloadNum > 0 }

	var group sync.WaitGroup
	group.Add(2)
	dlCall := func() {
		if err := ImageToCache("testimg"); err != nil {
			t.Errorf("Failed to download preload: %+v", err)
		}
		group.Done()
	}

	go dlCall()
	go dlCall()

	group.Wait()

	if downloadNum != 1 {
		t.Errorf("Expected only 1 download attempt but got %v!", downloadNum)
	}
}

func testImageExistsInDaemon(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake Docker CLI requires a POSIX shell")
	}
	// Only the reference present in the fake daemon resolves.
	const docker = `#!/bin/sh
case "$*" in
  "image inspect "*" $LOCAL_REF") echo "$PLATFORM" ;;
  *) exit 1 ;;
esac
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	const tag = "example.com/kicbase:v1"
	digest := "@sha256:" + strings.Repeat("a", 64)
	pinned, digestOnly := tag+digest, "example.com/kicbase"+digest
	platform := "linux/" + runtime.GOARCH
	for _, tc := range []struct {
		name, ref, local, platform string
		want                       bool
	}{
		{"pinned without local tag", pinned, pinned, platform, true},
		{"digest only", digestOnly, digestOnly, platform, true},
		{"tag only", tag, tag, platform, true},
		{"missing digest with local tag", pinned, tag, platform, false},
		{"wrong architecture", pinned, pinned, "linux/other", false},
		{"wrong OS", pinned, pinned, "windows/" + runtime.GOARCH, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LOCAL_REF", tc.local)
			t.Setenv("PLATFORM", tc.platform)
			if got := ImageExistsInDaemon(tc.ref); got != tc.want {
				t.Errorf("ImageExistsInDaemon(%q) = %t, want %t", tc.ref, got, tc.want)
			}
		})
	}
}

// Validates that preload existence checks correctly caches values retrieved by remote checks.
// testPreloadExistsCaching verifies the caching semantics of PreloadExists when
// the local cache is absent and remote existence checks are required.
// In summary, this test enforces that:
// - PreloadExists performs remote checks only on cache misses.
// - Negative and positive results are cached per (k8sVersion, containerRuntime) key.
// - GCS is only consulted when GitHub reports the preload as not existing.
// - Global state is correctly restored after the test.
func testPreloadExistsCaching(t *testing.T) {
	setupTestMiniHome(t)
	checkCache = func(_ string) (fs.FileInfo, error) {
		return nil, errors.New("cache not found")
	}
	doesPreloadExistGCS := false
	doesPreloadExistGH := false
	gcsCheckCalls := 0
	ghCheckCalls := 0
	savedGCSCheck := checkRemotePreloadExistsGCS
	savedGHCheck := checkRemotePreloadExistsGitHub
	preloadStates = make(map[string]map[string]preloadState)
	checkRemotePreloadExistsGCS = func(_, _ string) bool {
		gcsCheckCalls++
		return doesPreloadExistGCS
	}
	checkRemotePreloadExistsGitHub = func(_, _ string) bool {
		ghCheckCalls++
		return doesPreloadExistGH
	}
	t.Cleanup(func() {
		checkRemotePreloadExistsGCS = savedGCSCheck
		checkRemotePreloadExistsGitHub = savedGHCheck
		preloadStates = make(map[string]map[string]preloadState)
	})

	existence := PreloadExists("v1", "c1", "docker", true)
	if existence || gcsCheckCalls != 1 || ghCheckCalls != 1 {
		t.Errorf("Expected preload not to exist and checks to be performed. Existence: %v, GCS Calls: %d, GH Calls: %d", existence, gcsCheckCalls, ghCheckCalls)
	}
	gcsCheckCalls = 0
	ghCheckCalls = 0
	existence = PreloadExists("v1", "c1", "docker", true)
	if existence || gcsCheckCalls != 0 || ghCheckCalls != 0 {
		t.Errorf("Expected preload not to exist and no checks to be performed. Existence: %v, GCS Calls: %d, GH Calls: %d", existence, gcsCheckCalls, ghCheckCalls)
	}
	doesPreloadExistGCS = true
	doesPreloadExistGH = false
	gcsCheckCalls = 0
	ghCheckCalls = 0
	existence = PreloadExists("v2", "c1", "docker", true)
	if !existence || gcsCheckCalls != 1 || ghCheckCalls != 1 {
		t.Errorf("Expected preload to exist via GCS failover. Existence: %v, GCS Calls: %d, GH Calls: %d", existence, gcsCheckCalls, ghCheckCalls)
	}
	doesPreloadExistGCS = false
	doesPreloadExistGH = true
	gcsCheckCalls = 0
	ghCheckCalls = 0
	existence = PreloadExists("v3", "c1", "docker", true)
	if !existence || gcsCheckCalls != 0 || ghCheckCalls != 1 {
		t.Errorf("Expected preload to exist via GitHub without GCS check. Existence: %v, GCS Calls: %d, GH Calls: %d", existence, gcsCheckCalls, ghCheckCalls)
	}
	doesPreloadExistGCS = true
	doesPreloadExistGH = false
	gcsCheckCalls = 0
	ghCheckCalls = 0
	existence = PreloadExists("v2", "c2", "docker", true)
	if !existence || gcsCheckCalls != 1 || ghCheckCalls != 1 {
		t.Errorf("Expected preload to exist via GCS for new runtime. Existence: %v, GCS Calls: %d, GH Calls: %d", existence, gcsCheckCalls, ghCheckCalls)
	}
	gcsCheckCalls = 0
	ghCheckCalls = 0
	existence = PreloadExists("v2", "c2", "docker", true)
	if !existence || gcsCheckCalls != 0 || ghCheckCalls != 0 {
		t.Errorf("Expected preload to exist and no checks to be performed. Existence: %v, GCS Calls: %d, GH Calls: %d", existence, gcsCheckCalls, ghCheckCalls)
	}
}

func testPreloadWithCachedSizeZero(t *testing.T) {
	setupTestMiniHome(t)

	downloadNum := 0
	DownloadMock = mockSleepDownload(&downloadNum)
	f, err := os.CreateTemp("", "preload")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}

	checkCache = func(_ string) (fs.FileInfo, error) { return os.Stat(f.Name()) }
	checkPreloadExists = func(_, _, _ string, _ ...bool) bool { return true }
	getChecksumGCS = func(_, _ string) ([]byte, error) { return []byte("check"), nil }

	if err := Preload(constants.DefaultKubernetesVersion, constants.Docker, "docker"); err != nil {
		t.Errorf("Expected no error with cached preload of size zero")
	}

	if downloadNum != 1 {
		t.Errorf("Expected only 1 download attempt but got %v!", downloadNum)
	}
}

// A failed checksum lookup must not prevent caching a preload on a fresh install
// where the preload cache directory does not exist yet.
func testDownloadPreloadWithoutChecksum(t *testing.T) {
	setupTestMiniHome(t)
	targetPath := TarballPath(constants.DefaultKubernetesVersion, constants.Containerd)

	getChecksumGithub = func(_, _ string) ([]byte, error) {
		return nil, errors.New("403 API rate limit exceeded")
	}

	const contents = "preload data"
	DownloadMock = func(_, dst string) error {
		return os.WriteFile(dst, []byte(contents), 0o600)
	}

	err := downloadPreload(
		constants.DefaultKubernetesVersion,
		constants.Containerd,
		preloadSourceGitHub,
		targetPath,
	)
	if err != nil {
		t.Fatalf("downloadPreload failed: %v", err)
	}

	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("failed to read cached preload: %v", err)
	}
	if string(got) != contents {
		t.Errorf("cached preload = %q, want %q", got, contents)
	}
}
