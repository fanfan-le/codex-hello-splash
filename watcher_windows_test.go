//go:build windows

package main

import "testing"

// TestFindCodexMainWindowReusesCallback verifies that repeated EnumWindows scans reuse a single
// syscall.NewCallback slot instead of panicking past Go's 2000-slot Windows callback limit.
func TestFindCodexMainWindowReusesCallback(t *testing.T) {
	for i := 0; i < 2500; i++ {
		_, _, _ = findCodexMainWindow()
	}
}
