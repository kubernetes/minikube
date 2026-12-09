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

package node

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sync/errgroup"
	"k8s.io/minikube/pkg/drivers/kic"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/download"
	"k8s.io/minikube/pkg/minikube/driver"
	"k8s.io/minikube/pkg/minikube/localpath"
)

func TestBeginDownloadKicBaseImageAllRegistriesFail(t *testing.T) {
	t.Setenv(localpath.MinikubeHome, t.TempDir())

	origMock := download.DownloadMock
	t.Cleanup(func() {
		download.DownloadMock = origMock
	})

	pullErr := errors.New("registry unavailable")
	var attempted []string
	download.DownloadMock = func(src, _ string) error {
		attempted = append(attempted, src)
		return pullErr
	}

	cc := &config.ClusterConfig{
		Driver:       driver.Docker,
		KicBaseImage: kic.BaseImage,
	}

	var g errgroup.Group
	beginDownloadKicBaseImage(&g, cc, true)
	err := g.Wait()
	if err == nil {
		t.Fatalf("expected error when all registry pulls fail, got nil")
	}
	if !errors.Is(err, pullErr) {
		t.Errorf("expected error to wrap %v, got: %v", pullErr, err)
	}
	if !strings.Contains(err.Error(), "failed to download kic base image or any fallback image") {
		t.Errorf("unexpected error message: %v", err)
	}

	wantAttempted := append([]string{kic.BaseImage}, kic.FallbackImages...)
	if !slices.Equal(attempted, wantAttempted) {
		t.Errorf("attempted downloads = %v, want %v", attempted, wantAttempted)
	}
}
