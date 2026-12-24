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

// TestCodexPresenceTrackerPreventsDoubleTrigger verifies that transient absent ticks,
// overlay finish resyncs, and taskbar minimize/restore never fire duplicate splash playback,
// while a genuine close (>= 4 absent ticks) followed by reopen fires exactly once.
func TestCodexPresenceTrackerPreventsDoubleTrigger(t *testing.T) {
	tr := newCodexPresenceTracker(false)

	// Cold launch triggers once.
	if !tr.step(false, true, false) {
		t.Fatalf("expected cold launch to trigger")
	}

	// Overlay plays, then finishes while Codex is visible: must NOT trigger again.
	if tr.step(true, false, false) {
		t.Fatalf("must not trigger while overlay is busy")
	}
	if tr.step(false, true, false) {
		t.Fatalf("must not re-trigger immediately after overlay finishes")
	}

	// Transient 1-3 absent ticks (e.g., HWND_TOPMOST toggle or Electron repaint) must NOT re-trigger.
	for i := 0; i < 3; i++ {
		if tr.step(false, false, false) {
			t.Fatalf("must not trigger while absent")
		}
	}
	if tr.step(false, true, false) {
		t.Fatalf("transient absence (< 4 ticks) must not trigger duplicate splash")
	}

	// Taskbar minimize and restore must NOT trigger.
	if tr.step(false, false, true) || tr.step(false, true, false) {
		t.Fatalf("minimize/restore must not trigger splash")
	}

	// Genuine close (>= 4 absent ticks) followed by reopen must trigger once.
	for i := 0; i < 4; i++ {
		if tr.step(false, false, false) {
			t.Fatalf("must not trigger while closed")
		}
	}
	if !tr.step(false, true, false) {
		t.Fatalf("expected reopen after genuine close to trigger once")
	}
	if tr.step(false, true, false) {
		t.Fatalf("expected subsequent visible tick not to trigger again")
	}
}
