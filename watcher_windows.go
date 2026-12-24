//go:build windows

package main

import (
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	dwmwaCloaked = 14
)

var (
	modUser32W = windows.NewLazySystemDLL("user32.dll")
	modDwmApiW = windows.NewLazySystemDLL("dwmapi.dll")

	procEnumWindows              = modUser32W.NewProc("EnumWindows")
	procIsWindowVisible          = modUser32W.NewProc("IsWindowVisible")
	procIsIconic                 = modUser32W.NewProc("IsIconic")
	procGetWindowRect            = modUser32W.NewProc("GetWindowRect")
	procGetWindowThreadProcessId = modUser32W.NewProc("GetWindowThreadProcessId")
	procGetForegroundWindow      = modUser32W.NewProc("GetForegroundWindow")
	procSetForegroundWindow      = modUser32W.NewProc("SetForegroundWindow")
	procShowWindowW              = modUser32W.NewProc("ShowWindow")
	procDwmGetWindowAttribute    = modDwmApiW.NewProc("DwmGetWindowAttribute")
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type codexWindowInfo struct {
	HWND uintptr
	PID  uint32
	Rect winRect
}

// isCodexImagePath returns true for the Windows OpenAI Codex desktop app binary
// without matching standalone ChatGPT or unrelated apps.
func isCodexImagePath(imagePath string) bool {
	lower := strings.ToLower(imagePath)
	if strings.Contains(lower, `\openai.codex`) &&
		(strings.HasSuffix(lower, `\chatgpt.exe`) || strings.HasSuffix(lower, `\codex.exe`)) {
		return true
	}
	if strings.HasSuffix(lower, `\codex.exe`) {
		return true
	}
	return false
}

func getProcessImagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 512)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

func isWindowCloaked(hwnd uintptr) bool {
	var cloaked uint32
	r, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		dwmwaCloaked,
		uintptr(unsafe.Pointer(&cloaked)),
		unsafe.Sizeof(cloaked),
	)
	return r == 0 && cloaked != 0
}

// isForegroundCodex returns true if the currently focused top-level window belongs to OpenAI Codex.
func isForegroundCodex() (codexWindowInfo, bool) {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 {
		return codexWindowInfo{}, false
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(fg, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return codexWindowInfo{}, false
	}
	if !isCodexImagePath(getProcessImagePath(pid)) {
		return codexWindowInfo{}, false
	}
	var rc winRect
	procGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&rc)))
	if (rc.Right-rc.Left) < 420 || (rc.Bottom-rc.Top) < 300 {
		return codexWindowInfo{}, false
	}
	return codexWindowInfo{HWND: fg, PID: pid, Rect: rc}, true
}

// findCodexMainWindow scans top-level windows to locate the active OpenAI Codex window.
func findCodexMainWindow() (info codexWindowInfo, visible bool, minimized bool) {
	pidCache := make(map[uint32]bool)
	var found codexWindowInfo
	var foundVisible bool
	var foundMin bool

	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		if isWindowCloaked(hwnd) {
			return 1
		}

		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			return 1
		}

		isCodex, cached := pidCache[pid]
		if !cached {
			isCodex = isCodexImagePath(getProcessImagePath(pid))
			pidCache[pid] = isCodex
		}
		if !isCodex {
			return 1
		}

		iconic, _, _ := procIsIconic.Call(hwnd)
		if iconic != 0 {
			foundMin = true
			found = codexWindowInfo{HWND: hwnd, PID: pid}
			return 1
		}

		var rc winRect
		procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		w := rc.Right - rc.Left
		h := rc.Bottom - rc.Top
		if w >= 420 && h >= 300 {
			found = codexWindowInfo{HWND: hwnd, PID: pid, Rect: rc}
			foundVisible = true
			return 0
		}
		return 1
	})

	procEnumWindows.Call(cb, 0)
	return found, foundVisible, foundMin
}

// launchCodex launches the installed OpenAI.Codex MSIX app via shell:AppsFolder without modifying it.
func launchCodex(aumid string) {
	if aumid == "" {
		aumid = defaultCodexAUMID
	}
	cmd := exec.Command("explorer.exe", `shell:AppsFolder\`+aumid)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
}

// focusCodexWindow restores and brings Codex to foreground after splash finishes.
func focusCodexWindow() {
	info, visible, minimized := findCodexMainWindow()
	if !visible && !minimized {
		return
	}
	if minimized {
		const swRestore = 9
		procShowWindowW.Call(info.HWND, swRestore)
	}
	procSetForegroundWindow.Call(info.HWND)
}

// codexWatcher monitors OpenAI.Codex launch, tray reopen, minimized-taskbar restore,
// and optional return-to-foreground activation.
type codexWatcher struct {
	mu              sync.Mutex
	suppressUntil   time.Time
	lastTriggerTime time.Time
	isOverlayBusy   func() bool
	getSettings     func() Settings
	onCodexOpened   func(rect *winRect)
	stopCh          chan struct{}
}

func newCodexWatcher(getSettings func() Settings, isOverlayBusy func() bool, onOpened func(rect *winRect)) *codexWatcher {
	return &codexWatcher{
		getSettings:   getSettings,
		isOverlayBusy: isOverlayBusy,
		onCodexOpened: onOpened,
		stopCh:        make(chan struct{}),
	}
}

// suppressNext avoids double-triggering when our own app launches or refocuses Codex.
func (w *codexWatcher) suppressNext(d time.Duration) {
	w.mu.Lock()
	until := time.Now().Add(d)
	if until.After(w.suppressUntil) {
		w.suppressUntil = until
	}
	w.mu.Unlock()
}

func (w *codexWatcher) start() {
	go w.loop()
}

func (w *codexWatcher) stop() {
	close(w.stopCh)
}

func (w *codexWatcher) tryFire(rect winRect) {
	w.mu.Lock()
	now := time.Now()
	suppressed := now.Before(w.suppressUntil)
	coolingDown := now.Sub(w.lastTriggerTime) < 4*time.Second
	if !suppressed && !coolingDown {
		w.lastTriggerTime = now
	}
	w.mu.Unlock()

	if !suppressed && !coolingDown && w.onCodexOpened != nil {
		rc := rect
		w.onCodexOpened(&rc)
	}
}

func (w *codexWatcher) loop() {
	// Track whether a Codex window is already open or minimized so plain window switching
	// or minimizing/restoring does NOT re-trigger. Only real launch or close-to-tray reopen fires!
	_, initVisible, initMinimized := findCodexMainWindow()
	wasPresent := initVisible || initMinimized
	_, wasForeground := isForegroundCodex()
	awaySince := time.Time{}
	if !wasForeground {
		awaySince = time.Now()
	}

	ticker := time.NewTicker(220 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-w.stopCh:
			return
		case <-ticker.C:
			if w.isOverlayBusy != nil && w.isOverlayBusy() {
				continue
			}

			info, visible, minimized := findCodexMainWindow()
			nowPresent := visible || minimized
			fgInfo, isFg := isForegroundCodex()

			// 1) Trigger ONLY on real Codex launch or reopen after being closed (not on taskbar minimize/restore).
			if visible && !wasPresent {
				logDebug("watcher detected Codex launch/reopen")
				w.tryFire(info.Rect)
				wasPresent = true
				wasForeground = isFg
				if isFg {
					awaySince = time.Time{}
				}
				continue
			}

			// 2) Optional opt-in foreground return trigger (disabled by default).
			if isFg && !wasForeground {
				if w.getSettings != nil && w.getSettings().TriggerOnFocus {
					if !awaySince.IsZero() && time.Since(awaySince) >= 8*time.Second {
						logDebug("watcher detected Codex foreground return (opt-in)")
						w.tryFire(fgInfo.Rect)
					}
				}
				awaySince = time.Time{}
			} else if !isFg && wasForeground {
				awaySince = time.Now()
			}

			wasPresent = nowPresent
			wasForeground = isFg
		}
	}
}
