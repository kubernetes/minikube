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

package machine

import "testing"

func TestParseMemFree(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    int64
		wantErr bool
	}{
		{
			name: "free output",
			in: "               total        used        free      shared  buff/cache   available\n" +
				"Mem:            1987         706         194           1        1086        1173\n" +
				"Swap:              0           0           0\n",
			want: 1987,
		},
		{
			name: "no trailing newline",
			in: "               total        used        free      shared  buff/cache   available\n" +
				"Mem:            1987         706         194           1        1086        1173",
			want: 1987,
		},
		{name: "empty output", in: "", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseMemFree(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("parseMemFree() error = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("parseMemFree() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestParseDiskFree(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    int64
		wantErr bool
	}{
		{
			name: "df output",
			in: "Filesystem     1M-blocks  Used Available Use% Mounted on\n" +
				"tmpfs               3955     0      3955   0% /dev/shm\n" +
				"/dev/sda1          39643  3705     35922  10% /\n",
			want: 39643,
		},
		{
			name: "no trailing newline",
			in: "Filesystem     1M-blocks  Used Available Use% Mounted on\n" +
				"/dev/sda1          39643  3705     35922  10% /",
			want: 39643,
		},
		{name: "empty output", in: "", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseDiskFree(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("parseDiskFree() error = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("parseDiskFree() = %d, want %d", got, tc.want)
			}
		})
	}
}
