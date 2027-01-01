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
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"errors"

	"github.com/cheggaaa/pb/v3"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/daemon"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/hashicorp/go-getter"
	"k8s.io/klog/v2"
	"k8s.io/minikube/pkg/minikube/build"
	"k8s.io/minikube/pkg/minikube/detect"
	"k8s.io/minikube/pkg/minikube/image"
	"k8s.io/minikube/pkg/minikube/localpath"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/out/register"
	"k8s.io/minikube/pkg/version"
)

var (
	defaultPlatform = v1.Platform{
		Architecture: runtime.GOARCH,
		OS:           "linux",
	}
)

// imagePathInCache returns path in local cache directory
func imagePathInCache(img string) string {
	f := filepath.Join(detect.KICCacheDir(), path.Base(img)+".tar")
	f = localpath.SanitizeCacheDir(f)
	return f
}

// ImageExistsInCache if img exist in local cache directory
func ImageExistsInCache(img string) bool {
	f := imagePathInCache(img)

	// Check if image exists locally
	klog.Infof("Checking for %s in local cache directory", img)
	if st, err := os.Stat(f); err == nil {
		if st.Size() > 0 {
			klog.Infof("Found %s in local cache directory, skipping pull", img)
			return true
		}
	}
	// Else, pull it
	return false
}

var checkImageExistsInCache = ImageExistsInCache

// ImageExistsInDaemon if img exist in local docker daemon
func ImageExistsInDaemon(img string) bool {
	// Check if image exists locally
	klog.Infof("Checking for %s in local docker daemon", img)
	cmd := exec.Command("docker", "images", "--format", "{{.Repository}}:{{.Tag}}@{{.Digest}}")
	output, err := cmd.Output()
	if err != nil {
		klog.Warningf("failed to list docker images: %v", err)
		return false
	}
	if !strings.Contains(string(output), image.TrimDockerIO(img)) {
		return false
	}
	correctArch, err := isImageCorrectArch(img)
	if err != nil {
		klog.Warning(err)
		return false
	}
	if !correctArch {
		klog.Warningf("image %s is of wrong architecture", img)
		return false
	}
	klog.Infof("Found %s in local docker daemon, skipping pull", img)
	return true
}

// isImageCorrectArch returns true if the image arch is the same as the binary
// arch. This is needed to resolve
// https://github.com/kubernetes/minikube/pull/19205
func isImageCorrectArch(img string) (bool, error) {
	ref, err := name.ParseReference(img)
	if err != nil {
		return false, fmt.Errorf("failed to parse reference: %v", err)
	}
	dImg, err := daemon.Image(ref)
	if err != nil {
		return false, fmt.Errorf("failed to get image from daemon: %v", err)
	}
	cfg, err := dImg.ConfigFile()
	if err != nil {
		return false, fmt.Errorf("failed to get config for %s: %v", img, err)
	}
	return cfg.Architecture == runtime.GOARCH, nil
}

// ImageToCache downloads img (if not present in cache) and writes it to the local cache directory
func ImageToCache(img string) error {
	f := imagePathInCache(img)
	fileLock := f + ".lock"

	releaser, err := lockDownload(fileLock)
	if releaser != nil {
		defer releaser.Release()
	}
	if err != nil {
		return err
	}

	if checkImageExistsInCache(img) {
		klog.Infof("%s exists in cache, skipping pull", img)
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(f), 0777); err != nil {
		return fmt.Errorf("making cache image directory: %s: %w", f, err)
	}

	if DownloadMock != nil {
		klog.Infof("Mock download: %s -> %s", img, f)
		return DownloadMock(img, f)
	}

	klog.Infof("Writing %s to local cache", img)
	ref, err := name.ParseReference(img)
	if err != nil {
		return fmt.Errorf("parsing reference: %w", err)
	}
	tag, err := name.NewTag(image.Tag(img))
	if err != nil {
		return fmt.Errorf("parsing tag: %w", err)
	}
	klog.V(3).Infof("Getting image %v", ref)
	i, err := remote.Image(ref, remote.WithPlatform(defaultPlatform))
	if err != nil {
		if strings.Contains(err.Error(), "GitHub Docker Registry needs login") {
			ErrGithubNeedsLogin := errors.New(err.Error())
			return ErrGithubNeedsLogin
		} else if strings.Contains(err.Error(), "UNAUTHORIZED") {
			ErrNeedsLogin := errors.New(err.Error())
			return ErrNeedsLogin
		}

		return fmt.Errorf("getting remote image: %w", err)
	}
	klog.V(3).Infof("Writing image %v", tag)
	errchan := make(chan error)
	// buffered channel
	c := make(chan v1.Update, 200)
	var p *pb.ProgressBar
	if out.JSON {
		register.PrintDownloadProgress(img, "0")
	} else {
		// if we need to print progress bar to stdout
		p = pb.Full.Start64(0)
		fn := image.Tag(ref.Name())
		// abbreviate filename for progress
		maxwidth := 30 - len("...")
		if len(fn) > maxwidth {
			fn = fn[0:maxwidth] + "..."
		}
		p.Set("prefix", "    > "+fn+": ")
		p.Set(pb.Bytes, true)

		// Just a hair less than 80 (standard terminal width) for aesthetics & pasting into docs
		p.SetWidth(79)
	}

	go func() {
		err = tarball.WriteToFile(f, tag, i, tarball.WithProgress(c))
		errchan <- err
	}()
	var update v1.Update
	previousTime := time.Now()
	for {
		select {
		case update = <-c:
			if out.JSON {
				now := time.Now()
				if update.Complete == update.Total || now.Sub(previousTime) > time.Second*5 {
					register.PrintDownloadProgress(img, fmt.Sprintf("%f", float64(update.Complete)/float64(update.Total)))
					previousTime = now
				}
			} else {
				p.SetCurrent(update.Complete)
				p.SetTotal(update.Total)
			}

		case err = <-errchan:
			if out.JSON {
				register.PrintDownloadProgress(img, "1")
			} else {
				p.Finish()
			}
			if err != nil {
				return fmt.Errorf("writing tarball image: %w", err)
			}
			return nil
		}
	}
}

// KicbaseArtifact returns download metadata for the current architecture from a validated kicbase artifact.
func KicbaseArtifact(artifact build.Artifact) Artifact {
	sources := slices.Clone(artifact.Sources)
	if HasKicbaseRelease(artifact.Version) {
		sources = append(sources, kicbaseTarballURL(artifact.Version))
	}
	return Artifact{
		Version: artifact.Version,
		Sources: sources,
		Digests: &Digests{
			Index: artifact.Digests.Index,
			Image: artifact.Digests.Images[runtime.GOARCH],
		},
	}
}

// HasKicbaseRelease reports whether a validated artifact belongs to this
// release. PR images carry an extra timestamp and PR number, even for betas.
func HasKicbaseRelease(kicBaseVersion string) bool {
	return matchesKicbaseRelease(kicBaseVersion, version.GetVersion())
}

func matchesKicbaseRelease(image, release string) bool {
	return image != "" && image == release && !strings.Contains(image, "+")
}

func kicbaseTarballURL(kicBaseVersion string) string {
	return fmt.Sprintf("https://github.com/kubernetes/minikube/releases/download/%s/kicbase-%s-%s.tar",
		version.GetVersion(), kicBaseVersion, runtime.GOARCH)
}

// GHKicbaseTarballToCache downloads a release tarball as a last resort and returns
// its tagged image reference. The caller supplies a validated kicbase artifact.
// The release tarball must contain the image tagged with the artifact's primary
// OCI repository and version.
func GHKicbaseTarballToCache(artifact build.Artifact) (string, error) {
	if !HasKicbaseRelease(artifact.Version) {
		return "", fmt.Errorf("no GitHub release fallback for kicbase %q", artifact.Version)
	}
	_, repository, _ := strings.Cut(artifact.Sources[0], "://")
	imageName := repository + ":" + artifact.Version
	f := imagePathInCache(imageName)
	fileLock := f + ".lock"

	releaser, err := lockDownload(fileLock)
	if err != nil {
		return "", err
	}
	if releaser != nil {
		defer releaser.Release()
	}

	downloadURL := kicbaseTarballURL(artifact.Version)
	// we don't want the tarball to be decompressed
	// so we pass client options to suppress this behavior
	if err := download(downloadURL, f, getter.WithDecompressors(map[string]getter.Decompressor{})); err != nil {
		return "", err
	}
	return imageName, nil
}

func parseImage(img string) (*name.Tag, name.Reference, error) {

	var ref name.Reference
	tag, err := name.NewTag(image.Tag(img))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse image reference: %w", err)
	}
	digest, err := name.NewDigest(img)
	if err != nil {
		_, ok := err.(*name.ErrBadName)
		if !ok {
			return nil, nil, fmt.Errorf("new ref: %w", err)
		}
		// ErrBadName means img contains no digest
		// It happens if its value is name:tag for example.
		ref = tag
	} else {
		ref = digest
	}
	return &tag, ref, nil
}

// CacheToDaemon loads image from tarball in the local cache directory to the local docker daemon
// It returns the img that was loaded into the daemon
// If online it will be: image:tag@sha256
// If offline it will be: image:tag
func CacheToDaemon(img string) (string, error) {
	p := imagePathInCache(img)

	tag, ref, err := parseImage(img)
	if err != nil {
		return "", err
	}
	// do not use cache if image is set in format <name>:latest
	if _, ok := ref.(name.Tag); ok {
		if tag.Name() == "latest" {
			return "", errors.New("can't cache 'latest' tag")
		}
	}

	i, err := tarball.ImageFromPath(p, tag)
	if err != nil {
		return "", fmt.Errorf("tarball: %w", err)
	}

	resp, err := daemon.Write(*tag, i)
	klog.V(2).Infof("response: %s", resp)
	if err != nil {
		return "", err
	}

	platform := fmt.Sprintf("linux/%s", runtime.GOARCH)
	cmd := exec.Command("docker", "pull", "--platform", platform, "--quiet", img)
	if output, err := cmd.CombinedOutput(); err != nil {
		klog.Warningf("failed to pull image digest (expected if offline): %s: %v", output, err)
		img = image.Tag(img)
	}

	return img, nil
}
