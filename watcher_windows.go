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
	dwmwaExtendedFrameBounds = 9
	dwmwaCloaked             = 14
)

var (
	modUser32W = windows.NewLazySystemDLL("user32.dll")
	modDwmApiW = windows.NewLazySystemDLL("dwmapi.dll")

	procEnumWindows              = modUser32W.NewProc("EnumWindows")
	procIsWindowVisible          = modUser32W.NewProc("IsWindowVisible")
	procIsIconic                 = modUser32W.NewProc("IsIconic")
	procGetWindowRect            = modUser32W.NewProc("GetWindowRect")
	procGetWindowLongW           = modUser32W.NewProc("GetWindowLongW")
	procGetWindow                = modUser32W.NewProc("GetWindow")
	procGetWindowTextLengthW     = modUser32W.NewProc("GetWindowTextLengthW")
	procGetWindowThreadProcessId = modUser32W.NewProc("GetWindowThreadProcessId")
	procGetForegroundWindow      = modUser32W.NewProc("GetForegroundWindow")
	procSetForegroundWindow      = modUser32W.NewProc("SetForegroundWindow")
	procBringWindowToTop         = modUser32W.NewProc("BringWindowToTop")
	procAttachThreadInput        = modUser32W.NewProc("AttachThreadInput")
	procShowWindowW              = modUser32W.NewProc("ShowWindow")
	procPrintWindow              = modUser32W.NewProc("PrintWindow")
	procGetDC                    = modUser32W.NewProc("GetDC")
	procReleaseDC                = modUser32W.NewProc("ReleaseDC")
	procGetCurrentThreadId       = modKernel32.NewProc("GetCurrentThreadId")
	procCreateCompatibleDC       = modGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC                 = modGdi32.NewProc("DeleteDC")
	procCreateDIBSection         = modGdi32.NewProc("CreateDIBSection")
	procSelectObject             = modGdi32.NewProc("SelectObject")
	procDeleteObject             = modGdi32.NewProc("DeleteObject")
	procDwmGetWindowAttribute    = modDwmApiW.NewProc("DwmGetWindowAttribute")
)

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

// isCodexUIPainted uses PrintWindow(PW_RENDERFULLCONTENT) to check whether Codex's real workspace UI
// (sidebar, buttons, text) has finished rendering rather than still showing the flat dark loading spinner.
func isCodexUIPainted(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	var rc winRect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w < 420 || h < 300 {
		return false
	}

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return false
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return false
	}
	defer procDeleteDC.Call(memDC)

	var bi bitmapInfo
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.BiWidth = int32(w)
	bi.Header.BiHeight = -int32(h) // top-down DIB
	bi.Header.BiPlanes = 1
	bi.Header.BiBitCount = 32

	var bits unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0, 0,
	)
	if hBmp == 0 || bits == nil {
		return false
	}
	defer procDeleteObject.Call(hBmp)

	oldBmp, _, _ := procSelectObject.Call(memDC, hBmp)
	defer procSelectObject.Call(memDC, oldBmp)

	const pwRenderFullContent = 2
	ok, _, _ := procPrintWindow.Call(hwnd, memDC, pwRenderFullContent)
	if ok == 0 {
		return false
	}

	// Sample the left sidebar & upper content strip (away from the center loading flower!).
	// On Codex's loading spinner screen this region is completely flat charcoal (spread < 12, brightPx = 0).
	// Once Codex mounts its workspace UI (sidebar, threads, controls), spread jumps > 35 and brightPx >= 12.
	pixels := unsafe.Slice((*byte)(bits), w*h*4)
	minL, maxL := 255, 0
	brightPx := 0
	maxY := h - 30
	if maxY > 480 {
		maxY = 480
	}
	maxX := w - 30
	if maxX > 280 {
		maxX = 280
	}
	for y := 64; y < maxY; y += 8 {
		rowOff := y * w * 4
		for x := 24; x < maxX; x += 8 {
			off := rowOff + x*4
			b := int(pixels[off])
			g := int(pixels[off+1])
			r := int(pixels[off+2])
			luma := (r*299 + g*587 + b*114) / 1000
			if luma < minL {
				minL = luma
			}
			if luma > maxL {
				maxL = luma
			}
			if luma > 68 {
				brightPx++
			}
		}
	}
	spread := maxL - minL
	return spread >= 28 && brightPx >= 10
}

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

// getVisibleWindowFrame returns the exact visible DWM frame rect (excluding invisible Windows 11 shadow borders).
func getVisibleWindowFrame(hwnd uintptr) winRect {
	var rc winRect
	r, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		dwmwaExtendedFrameBounds,
		uintptr(unsafe.Pointer(&rc)),
		unsafe.Sizeof(rc),
	)
	if r == 0 && (rc.Right-rc.Left) > 0 && (rc.Bottom-rc.Top) > 0 {
		return rc
	}
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	return rc
}

// isMainCodexAppWindow filters out Codex tray popovers, quick bars, and untitled companion
// windows so only the genuine top-level main Codex workspace window triggers the splash.
func isMainCodexAppWindow(hwnd uintptr) bool {
	const (
		gwlStyle       = ^uintptr(15) // -16
		gwlExStyle     = ^uintptr(19) // -20
		gwOwner        = 4
		wsMinimizeBox  = 0x00020000
		wsExTopmostBit = 0x00000008
		wsExToolWinBit = 0x00000080
	)
	owner, _, _ := procGetWindow.Call(hwnd, gwOwner)
	if owner != 0 {
		return false
	}
	exStyle, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	if (exStyle&wsExToolWinBit) != 0 || (exStyle&wsExTopmostBit) != 0 {
		return false
	}
	style, _, _ := procGetWindowLongW.Call(hwnd, gwlStyle)
	if (style & wsMinimizeBox) == 0 {
		return false
	}
	titleLen, _, _ := procGetWindowTextLengthW.Call(hwnd)
	return titleLen > 0
}

// isForegroundCodex returns true if the currently focused top-level window is the main OpenAI Codex window.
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
	if !isMainCodexAppWindow(fg) {
		return codexWindowInfo{}, false
	}
	var rc winRect
	procGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&rc)))
	if (rc.Right-rc.Left) < 720 || (rc.Bottom-rc.Top) < 520 {
		return codexWindowInfo{}, false
	}
	return codexWindowInfo{HWND: fg, PID: pid, Rect: rc}, true
}

var (
	enumCodexMu       sync.Mutex
	enumCodexOnce     sync.Once
	enumCodexCallback uintptr
	enumCodexState    struct {
		pidCache     map[uint32]bool
		found        codexWindowInfo
		foundVisible bool
		foundMin     bool
	}
)

// enumCodexWindowProc is registered once via syscall.NewCallback so periodic EnumWindows scans
// never exhaust Go's 2000-slot Windows callback table during long-running tray sessions.
func enumCodexWindowProc(hwnd uintptr, _ uintptr) uintptr {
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

	isCodex, cached := enumCodexState.pidCache[pid]
	if !cached {
		isCodex = isCodexImagePath(getProcessImagePath(pid))
		enumCodexState.pidCache[pid] = isCodex
	}
	if !isCodex {
		return 1
	}

	if !isMainCodexAppWindow(hwnd) {
		return 1
	}

	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		enumCodexState.foundMin = true
		enumCodexState.found = codexWindowInfo{HWND: hwnd, PID: pid}
		return 1
	}

	rc := getVisibleWindowFrame(hwnd)
	w := rc.Right - rc.Left
	h := rc.Bottom - rc.Top
	if w >= 720 && h >= 520 {
		enumCodexState.found = codexWindowInfo{HWND: hwnd, PID: pid, Rect: rc}
		enumCodexState.foundVisible = true
		return 0
	}
	return 1
}

// findCodexMainWindow scans top-level windows to locate the active OpenAI Codex main workspace window.
func findCodexMainWindow() (info codexWindowInfo, visible bool, minimized bool) {
	enumCodexOnce.Do(func() {
		enumCodexCallback = syscall.NewCallback(enumCodexWindowProc)
	})

	enumCodexMu.Lock()
	defer enumCodexMu.Unlock()

	enumCodexState.pidCache = make(map[uint32]bool)
	enumCodexState.found = codexWindowInfo{}
	enumCodexState.foundVisible = false
	enumCodexState.foundMin = false

	procEnumWindows.Call(enumCodexCallback, 0)
	return enumCodexState.found, enumCodexState.foundVisible, enumCodexState.foundMin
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

// raiseCodexBehindSplash lifts Codex above all other normal apps directly underneath our topmost splash
// using AttachThreadInput on the UI thread so Windows foreground lock never blocks raising Codex!
func raiseCodexBehindSplash(splashHWND uintptr) {
	info, visible, minimized := findCodexMainWindow()
	if !visible && !minimized {
		return
	}
	if minimized {
		const swRestore = 9
		procShowWindowW.Call(info.HWND, swRestore)
	}
	const (
		hwndNoTopmost = ^uintptr(1) // -2
		swpNoMove     = 0x0002
		swpNoSize     = 0x0001
	)
	fg, _, _ := procGetForegroundWindow.Call()
	var fgTid, targetTid uintptr
	if fg != 0 {
		fgTid, _, _ = procGetWindowThreadProcessId.Call(fg, 0)
	}
	targetTid, _, _ = procGetWindowThreadProcessId.Call(info.HWND, 0)
	curTid, _, _ := procGetCurrentThreadId.Call()

	if fgTid != 0 && fgTid != curTid {
		procAttachThreadInput.Call(curTid, fgTid, 1)
		defer procAttachThreadInput.Call(curTid, fgTid, 0)
	}
	if targetTid != 0 && targetTid != curTid && targetTid != fgTid {
		procAttachThreadInput.Call(curTid, targetTid, 1)
		defer procAttachThreadInput.Call(curTid, targetTid, 0)
	}

	procSetWindowPos.Call(info.HWND, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize)
	procSetWindowPos.Call(info.HWND, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize)
	procBringWindowToTop.Call(info.HWND)
	procSetForegroundWindow.Call(info.HWND)
	if splashHWND != 0 {
		procSetWindowPos.Call(splashHWND, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
}

// focusCodexWindow reliably brings Codex to foreground even from a background tray process
// by temporarily attaching thread input with the current foreground window.
func focusCodexWindow() {
	info, visible, minimized := findCodexMainWindow()
	if !visible && !minimized {
		return
	}
	if minimized {
		const swRestore = 9
		procShowWindowW.Call(info.HWND, swRestore)
	}

	const (
		hwndNoTopmost = ^uintptr(1) // -2
		swpNoMove     = 0x0002
		swpNoSize     = 0x0001
	)

	fg, _, _ := procGetForegroundWindow.Call()
	var fgTid, targetTid uintptr
	if fg != 0 {
		fgTid, _, _ = procGetWindowThreadProcessId.Call(fg, 0)
	}
	targetTid, _, _ = procGetWindowThreadProcessId.Call(info.HWND, 0)
	curTid, _, _ := procGetCurrentThreadId.Call()

	if fgTid != 0 && fgTid != curTid {
		procAttachThreadInput.Call(curTid, fgTid, 1)
		defer procAttachThreadInput.Call(curTid, fgTid, 0)
	}
	if targetTid != 0 && targetTid != curTid && targetTid != fgTid {
		procAttachThreadInput.Call(curTid, targetTid, 1)
		defer procAttachThreadInput.Call(curTid, targetTid, 0)
	}

	procSetWindowPos.Call(info.HWND, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize)
	procSetWindowPos.Call(info.HWND, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize)
	procBringWindowToTop.Call(info.HWND)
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

// codexPresenceTracker debounces Codex window presence so transient 1-2 tick glitches
// (e.g., HWND_TOPMOST focus toggles, DWM cloaking, or Electron window repaints) never
// falsely reset presence and trigger duplicate splash playback.
type codexPresenceTracker struct {
	wasPresent         bool
	absentTicks        int
	wasBusy            bool
	absentThreshold    int
}

func newCodexPresenceTracker(initialPresent bool) *codexPresenceTracker {
	return &codexPresenceTracker{
		wasPresent:      initialPresent,
		absentThreshold: 4, // 4 * 220ms = 880ms genuine absence required before treating next show as reopen
	}
}

// step advances the state machine by one tick and returns true only on a genuine launch/reopen.
func (t *codexPresenceTracker) step(overlayBusy bool, visible bool, minimized bool) bool {
	if overlayBusy {
		t.wasBusy = true
		t.absentTicks = 0
		return false
	}

	nowPresent := visible || minimized

	// Right after an overlay finishes hiding, resync presence directly without triggering.
	if t.wasBusy {
		t.wasBusy = false
		t.wasPresent = nowPresent
		t.absentTicks = 0
		return false
	}

	if nowPresent {
		t.absentTicks = 0
		if visible && !t.wasPresent {
			t.wasPresent = true
			return true
		}
		t.wasPresent = true
		return false
	}

	// Only clear wasPresent after Codex has stayed genuinely absent for >= absentThreshold ticks.
	if t.wasPresent {
		t.absentTicks++
		if t.absentTicks >= t.absentThreshold {
			t.wasPresent = false
		}
	}
	return false
}

func (w *codexWatcher) loop() {
	// Track whether a Codex window is already open or minimized so plain window switching
	// or minimizing/restoring does NOT re-trigger. Only real launch or close-to-tray reopen fires!
	_, initVisible, initMinimized := findCodexMainWindow()
	tracker := newCodexPresenceTracker(initVisible || initMinimized)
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
			busy := w.isOverlayBusy != nil && w.isOverlayBusy()
			if busy {
				tracker.step(true, false, false)
				continue
			}

			info, visible, minimized := findCodexMainWindow()
			fgInfo, isFg := isForegroundCodex()

			// 1) Trigger ONLY on real Codex launch or reopen after being closed (not on taskbar minimize/restore).
			if tracker.step(false, visible, minimized) {
				logDebug("watcher detected Codex launch/reopen")
				w.tryFire(info.Rect)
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

			wasForeground = isFg
		}
	}
}
