//go:build windows

package main

import "testing"

func TestExistingInstanceMessage(t *testing.T) {
	for _, tc := range []struct {
		background, launch bool
		want               uintptr
	}{
		{false, false, wmAppRemotePlay},
		{true, false, 0},
		{false, true, wmAppRemoteLaunch},
		{true, true, wmAppRemoteLaunch},
	} {
		if got := existingInstanceMessage(tc.background, tc.launch); got != tc.want {
			t.Errorf("background=%v launch=%v: got %d, want %d", tc.background, tc.launch, got, tc.want)
		}
	}
}
