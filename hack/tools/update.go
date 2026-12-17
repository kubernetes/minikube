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

package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/mod/semver"
)

type release struct {
	Tag    string `json:"tag_name"`
	Assets []releaseAsset
}

type releaseAsset struct{ Name, Digest string }

func (p pin) refreshed(name string, r release) (pin, error) {
	current := "v" + p.Version
	if !semver.IsValid(r.Tag) || semver.Prerelease(r.Tag) != "" || semver.Major(r.Tag) != semver.Major(current) || semver.Compare(r.Tag, current) < 0 {
		return pin{}, fmt.Errorf("unexpected release %q for %s", r.Tag, current)
	}
	if r.Tag == current {
		return p, nil
	}
	digests := map[string]string{}
	for _, a := range r.Assets {
		digests[a.Name] = a.Digest
	}
	p.Version = strings.TrimPrefix(r.Tag, "v")
	next := map[string]string{}
	for platform := range p.Digests {
		archive, _ := p.asset(name, platform)
		digest, ok := strings.CutPrefix(digests[archive], "sha256:")
		if _, err := hex.DecodeString(digest); !ok || len(digest) != 64 || err != nil {
			return pin{}, fmt.Errorf("missing or invalid SHA-256 for %s", archive)
		}
		next[platform] = strings.ToLower(digest)
	}
	p.Digests = next
	return p, nil
}

func latest(ctx context.Context, repo string) (release, error) {
	var r release
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return r, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return r, fmt.Errorf("%s: %s", repo, resp.Status)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&r)
	return r, err
}

func update(ctx context.Context, pins map[string]pin, names []string) error {
	changed := false
	for _, name := range names {
		p := pins[name]
		r, err := latest(ctx, p.Repo)
		if err != nil {
			return err
		}
		next, err := p.refreshed(name, r)
		if err != nil {
			return err
		}
		if next.Version != p.Version {
			fmt.Printf("%s: %s -> %s\n", name, p.Version, next.Version)
			changed = true
			pins[name] = next
		}
	}
	if !changed {
		return nil
	}
	f, err := os.CreateTemp(".", "tools-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := yaml.NewEncoder(f)
	enc.SetIndent(2)
	if err := enc.Encode(struct{ Tools map[string]pin }{pins}); err != nil {
		f.Close()
		return err
	}
	if err := enc.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0644); err != nil {
		return err
	}
	return os.Rename(f.Name(), "tools.yaml")
}
