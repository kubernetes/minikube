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
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	binDir       = "out/tools/bin"
	maxAssetSize = 128 << 20
)

type pin struct {
	Version     string
	VersionArgs []string `yaml:"version_args"`
	Repo        string
	Digests     map[string]string
}

func (p pin) asset(name, platform string) (archive, member string) {
	stem := name + "-" + p.Version + "-" + strings.ReplaceAll(platform, "/", "-")
	if strings.HasPrefix(platform, "windows/") {
		return stem + ".zip", stem + "/" + name + ".exe"
	}
	return stem + ".tar.gz", stem + "/" + name
}

func readPins(r io.Reader) (map[string]pin, error) {
	var config struct{ Tools map[string]pin }
	decoder := yaml.NewDecoder(r)
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil {
		return nil, err
	}
	if len(config.Tools) == 0 {
		return nil, errors.New("no tools configured")
	}
	for name, p := range config.Tools {
		if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" ||
			!filepath.IsLocal(name) || p.Repo == "" || len(p.Digests) == 0 || p.Version == "" || len(p.VersionArgs) == 0 {
			return nil, fmt.Errorf("invalid tool pin %q", name)
		}
	}
	return config.Tools, nil
}

func fetch(ctx context.Context, client *http.Client, url, digest string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if req.URL.Scheme != "https" {
		return nil, errors.New("release URL must use HTTPS")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAssetSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxAssetSize {
		return nil, errors.New("download exceeds size limit")
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != digest {
		return nil, fmt.Errorf("checksum mismatch: got %s, want %s", got, digest)
	}
	return b, nil
}

// Copy only the known executable, never using archive names as disk paths.
func extract(dst io.Writer, data []byte, name string) error {
	if strings.HasSuffix(name, ".exe") {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return err
		}
		for _, f := range z.File {
			if f.Name != name {
				continue
			}
			if !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > maxAssetSize {
				return fmt.Errorf("invalid archive member %q", name)
			}
			r, err := f.Open()
			if err != nil {
				return err
			}
			defer r.Close()
			_, err = io.Copy(dst, r)
			return err
		}
		return fmt.Errorf("archive member %q not found", name)
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer z.Close()
	r := tar.NewReader(z)
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("archive member %q not found", name)
		}
		if err != nil {
			return err
		}
		if h.Name != name {
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > maxAssetSize {
			return fmt.Errorf("invalid archive member %q", name)
		}
		_, err = io.Copy(dst, r)
		return err
	}
}

func check(ctx context.Context, root *os.Root, bin string, p pin) error {
	info, err := root.Lstat(bin)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", bin)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Join(root.Name(), bin), p.VersionArgs...).Output()
	if err != nil {
		return err
	}
	if got := strings.TrimPrefix(strings.TrimSpace(string(out)), "v"); got != p.Version {
		return fmt.Errorf("found %q; want %q", got, p.Version)
	}
	return nil
}

func install(ctx context.Context, root *os.Root, name string, p pin, platform, digest string) error {
	client := &http.Client{
		Timeout: 2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || len(via) >= 10 {
				return errors.New("invalid release redirect")
			}
			return nil
		},
	}
	archive, member := p.asset(strings.TrimSuffix(name, ".exe"), platform)
	url := fmt.Sprintf("https://github.com/%s/releases/download/v%s/%s", p.Repo, p.Version, archive)
	data, err := fetch(ctx, client, url, digest)
	if err != nil {
		return err
	}
	if err := root.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(binDir, ".install-"+rand.Text()+filepath.Ext(name))
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	extractErr := extract(f, data, member)
	if err := errors.Join(extractErr, f.Close()); err != nil {
		return err
	}
	if err := check(ctx, root, tmp, p); err != nil {
		return fmt.Errorf("verify download: %w", err)
	}
	return root.Rename(tmp, filepath.Join(binDir, name))
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "install" && args[0] != "check" && args[0] != "update") {
		return errors.New("usage: go run -C hack ./tools <install|check|update> [tool ...]")
	}
	f, err := os.Open("tools.yaml")
	if err != nil {
		return err
	}
	pins, err := readPins(f)
	f.Close()
	if err != nil {
		return err
	}
	names := args[1:]
	if len(names) == 0 {
		for name := range pins {
			names = append(names, name)
		}
		slices.Sort(names)
	}
	for _, name := range names {
		if _, ok := pins[name]; !ok {
			return fmt.Errorf("unknown tool %q", name)
		}
	}
	if args[0] == "update" {
		return update(ctx, pins, names)
	}
	root, err := os.OpenRoot("..")
	if err != nil {
		return err
	}
	defer root.Close()
	platform := runtime.GOOS + "/" + runtime.GOARCH
	for _, name := range names {
		p := pins[name]
		digest, ok := p.Digests[platform]
		if !ok {
			return fmt.Errorf("%s: no release pinned for %s", name, platform)
		}
		filename := name
		if runtime.GOOS == "windows" {
			filename += ".exe"
		}
		bin := filepath.Join(binDir, filename)
		err := check(ctx, root, bin, p)
		if err != nil && args[0] == "install" {
			err = install(ctx, root, filename, p, platform, digest)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Printf("%s %s (%s)\n", name, p.Version, bin)
	}
	return nil
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
