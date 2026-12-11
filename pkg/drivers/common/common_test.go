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

package common

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"k8s.io/minikube/pkg/minikube/tests"
)

func TestCreateRawDiskImage(t *testing.T) {
	tmpdir := tests.MakeTempDir(t)

	sshPath := filepath.Join(tmpdir, "ssh")
	if err := os.WriteFile(sshPath, []byte("mysshkey"), 0644); err != nil {
		t.Fatalf("writefile: %v", err)
	}
	diskPath := filepath.Join(tmpdir, "disk")

	sizeInMb := 100
	sizeInBytes := int64(104857600)
	if err := CreateRawDiskImage(sshPath, diskPath, sizeInMb); err != nil {
		t.Errorf("CreateRawDiskImage() error = %v", err)
	}
	fi, err := os.Lstat(diskPath)
	if err != nil {
		t.Errorf("Lstat() error = %v", err)
	}
	if fi.Size() != sizeInBytes {
		t.Errorf("Disk size is %v, want %v", fi.Size(), sizeInBytes)
	}
}

func TestWriteBootDiskImage(t *testing.T) {
	tmpdir := tests.MakeTempDir(t)

	sshPath := filepath.Join(tmpdir, "ssh")
	if err := os.WriteFile(sshPath, []byte("mysshkey"), 0644); err != nil {
		t.Fatalf("writefile: %v", err)
	}
	diskPath := filepath.Join(tmpdir, "disk")

	if err := WriteBootDiskImage(sshPath, diskPath); err != nil {
		t.Fatalf("WriteBootDiskImage() error = %v", err)
	}

	data, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("readfile: %v", err)
	}
	for _, want := range []string{"boot2docker, please format-me", ".ssh/authorized_keys", "mysshkey"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("disk image does not contain %q", want)
		}
	}

	fi, err := os.Stat(diskPath)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fi.Size() != int64(len(data)) {
		t.Errorf("WriteBootDiskImage() resized the image to %v bytes, want %v", fi.Size(), len(data))
	}
}

func TestWriteBootDiskImageOverwrites(t *testing.T) {
	tmpdir := tests.MakeTempDir(t)

	diskPath := filepath.Join(tmpdir, "disk")
	firstKey := filepath.Join(tmpdir, "ssh1")
	if err := os.WriteFile(firstKey, []byte("firstkey"), 0644); err != nil {
		t.Fatalf("writefile: %v", err)
	}
	if err := WriteBootDiskImage(firstKey, diskPath); err != nil {
		t.Fatalf("WriteBootDiskImage() error = %v", err)
	}

	secondKey := filepath.Join(tmpdir, "ssh2")
	if err := os.WriteFile(secondKey, []byte("secondkey"), 0644); err != nil {
		t.Fatalf("writefile: %v", err)
	}
	if err := WriteBootDiskImage(secondKey, diskPath); err != nil {
		t.Fatalf("WriteBootDiskImage() overwrite error = %v", err)
	}

	data, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("readfile: %v", err)
	}
	if bytes.Contains(data, []byte("firstkey")) {
		t.Error("disk image still contains the first SSH key")
	}
	if !bytes.Contains(data, []byte("secondkey")) {
		t.Error("disk image does not contain the second SSH key")
	}
}

func TestWriteBootDiskImageMissingKey(t *testing.T) {
	tmpdir := tests.MakeTempDir(t)

	err := WriteBootDiskImage(filepath.Join(tmpdir, "missing"), filepath.Join(tmpdir, "disk"))
	if err == nil {
		t.Error("WriteBootDiskImage() with a missing SSH key returned no error")
	}
}
