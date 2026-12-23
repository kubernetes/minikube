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

	"k8s.io/minikube/pkg/minikube/constants"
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

//	point each subtest at an isolated MINIKUBE_HOME, pre-create the preload cache directory,
//
// and automatically restore the global download/preload mocks after each run.
// Applied the helper across all download-related tests
func setupTestMiniHome(t *testing.T) {
	t.Helper()
	tmpHome := t.TempDir()
	t.Setenv(localpath.MinikubeHome, tmpHome)
	if err := os.MkdirAll(targetDir(), 0o755); err != nil {
		t.Fatalf("failed to create preload cache dir: %v", err)
	}
	origDownloadMock := DownloadMock
	origCheckCache := checkCache
	origCheckPreloadExists := checkPreloadExists
	origGetChecksumGCS := getChecksumGCS
	t.Cleanup(func() {
		DownloadMock = origDownloadMock
		checkCache = origCheckCache
		checkPreloadExists = origCheckPreloadExists
		getChecksumGCS = origGetChecksumGCS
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

// Record every Docker call to catch list queries, pulls and tag-only retries.
func testImageExistsInDaemon(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake Docker CLI requires a POSIX shell")
	}

	dir := t.TempDir()
	const docker = `#!/bin/sh
echo "$*" >> "$CALLS"
[ -n "$PLATFORM" ] || exit 1
echo "$PLATFORM"
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	const tag = "example.com/kicbase:v1"
	digest := "@sha256:" + strings.Repeat("a", 64)
	platform := "linux/" + runtime.GOARCH
	for _, tc := range []struct {
		name, ref, platform string
		want                bool
	}{
		{"pinned without local tag", tag + digest, platform, true},
		{"digest only", "example.com/kicbase" + digest, platform, true},
		{"tag only", tag, platform, true},
		{"missing", tag + digest, "", false},
		{"wrong architecture", tag + digest, "linux/other", false},
		{"wrong OS", tag + digest, "windows/" + runtime.GOARCH, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			t.Setenv("CALLS", calls)
			t.Setenv("PLATFORM", tc.platform)
			if got := ImageExistsInDaemon(tc.ref); got != tc.want {
				t.Errorf("ImageExistsInDaemon(%q) = %t, want %t", tc.ref, got, tc.want)
			}
			got, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			if want := "image inspect --format {{.Os}}/{{.Architecture}} -- " + tc.ref + "\n"; string(got) != want {
				t.Errorf("docker calls = %q, want %q", got, want)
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
