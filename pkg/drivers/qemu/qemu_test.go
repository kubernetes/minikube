package qemu

import (
	"testing"

	"github.com/docker/machine/libmachine/state"
)

func TestQMPStatusToState(t *testing.T) {
	tests := []struct {
		name   string
		status interface{}
		want   state.State
	}{
		{name: "running", status: "running", want: state.Running},
		{name: "paused", status: "paused", want: state.Paused},
		{name: "shutdown", status: "shutdown", want: state.Stopped},
		{name: "unknown", status: "prelaunch", want: state.None},
		{name: "nil", status: nil, want: state.None},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := qmpStatusToState(tt.status); got != tt.want {
				t.Fatalf("qmpStatusToState(%v) = %v, want %v", tt.status, got, tt.want)
			}
		})
	}
}
