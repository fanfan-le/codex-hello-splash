//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

const (
	wsPopup              = 0x80000000
	wsExTopmost          = 0x00000008
	wsExToolWindow       = 0x00000080
	wsExLayered          = 0x00080000
	lwaAlpha             = 0x00000002
	swHide               = 0
	swShow               = 5
	swShowNA             = 8
	swpNoActivate        = 0x0010
	swpShowWindow        = 0x0040
	hwndTopmost          = ^uintptr(0) // -1
	wmDestroy            = 0x0002
	wmSize               = 0x0005
	wmPaint              = 0x000F
	wmEraseBkgnd         = 0x0014
	wmApp                = 0x8000
	wmAppPlaySplash      = wmApp + 11
	wmAppHideSplash      = wmApp + 12
	wmAppEditName        = wmApp + 13
	wmAppReleaseApp      = wmApp + 14
	blackBrush           = 4
	dwmwaWindowCorner    = 33
	dwmwcpDoNotRound     = 1
	dwmwcpRound          = 2
	monitorDefaultToNear = 2
	dpiAwarePerMonitorV2 = ^uintptr(3) // -4
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	modDwmApi   = windows.NewLazySystemDLL("dwmapi.dll")
	modOle32    = windows.NewLazySystemDLL("ole32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW              = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW               = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW                = modUser32.NewProc("DefWindowProcW")
	procSetWindowPos                  = modUser32.NewProc("SetWindowPos")
	procShowWindow                    = modUser32.NewProc("ShowWindow")
	procSetLayeredWindowAttributes    = modUser32.NewProc("SetLayeredWindowAttributes")
	procBeginPaint                    = modUser32.NewProc("BeginPaint")
	procEndPaint                      = modUser32.NewProc("EndPaint")
	procFillRect                      = modUser32.NewProc("FillRect")
	procGetStockObject                = modGdi32.NewProc("GetStockObject")
	procMonitorFromPoint              = modUser32.NewProc("MonitorFromPoint")
	procMonitorFromRect               = modUser32.NewProc("MonitorFromRect")
	procGetMonitorInfoW               = modUser32.NewProc("GetMonitorInfoW")
	procGetCursorPos                  = modUser32.NewProc("GetCursorPos")
	procPostMessageW                  = modUser32.NewProc("PostMessageW")
	procSetProcessDpiAwarenessContext = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procDwmExtendFrameIntoClientArea  = modDwmApi.NewProc("DwmExtendFrameIntoClientArea")
	procDwmSetWindowAttribute         = modDwmApi.NewProc("DwmSetWindowAttribute")
	procCoInitializeEx                = modOle32.NewProc("CoInitializeEx")
	procGetModuleHandleW              = modKernel32.NewProc("GetModuleHandleW")
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type paintStruct struct {
	HDC         uintptr
	Erase       int32
	Paint       winRect
	Restore     int32
	IncUpdate   int32
	RGBReserved [32]byte
}

type dwmMargins struct {
	Left   int32
	Right  int32
	Top    int32
	Bottom int32
}

type winPoint struct {
	X int32
	Y int32
}

type monitorInfo struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
}

type splashMessage struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
	Name   string `json:"name"`
	Style  string `json:"style"`
	Family string `json:"family"`
	Loaded bool   `json:"loaded"`
}

// splashOverlay owns the pre-warmed transparent borderless WebView2 splash & rename overlay.
type splashOverlay struct {
	hwnd          uintptr
	chromium      *edge.Chromium
	ready         bool
	pendingPlay   bool
	pendingEdit   bool
	pendingRect   *winRect
	pendingFocus  bool
	busyFlag      atomic.Bool
	active        bool
	editing       bool
	focusAfter    bool
	readyWaitStop chan struct{}
	failsafeTimer *time.Timer
	onFinished    func(reason string)
	onNameSaved   func(newName string)
	getSettings   func() Settings
}

var globalOverlay *splashOverlay

func enableHighDPI() {
	procSetProcessDpiAwarenessContext.Call(dpiAwarePerMonitorV2)
}

func initCOMApartment() {
	const coinitApartmentThreaded = 0x2
	procCoInitializeEx.Call(0, coinitApartmentThreaded)
}

func newSplashOverlay(
	getSettings func() Settings,
	onFinished func(reason string),
	onNameSaved func(newName string),
) (*splashOverlay, error) {
	ov := &splashOverlay{
		getSettings: getSettings,
		onFinished:  onFinished,
		onNameSaved: onNameSaved,
	}
	globalOverlay = ov

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("HelloCodexSplashWindow")

	wc := wndClassExW{
		Size:       uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:    syscall.NewCallback(splashWndProc),
		Instance:   hInst,
		ClassName:  className,
		Background: 0,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	title, _ := syscall.UTF16PtrFromString("Hello Codex")
	// Keep WS_EX_LAYERED off so DwmExtendFrameIntoClientArea gives WebView2 true per-pixel alpha
	// rounded corners & floating Phase-4 handoff without square clipping.
	hwnd, _, err := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		0, 0, 1040, 680,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return nil, fmt.Errorf("create splash window failed: %w", err)
	}
	ov.hwnd = hwnd

	margins := dwmMargins{-1, -1, -1, -1}
	procDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&margins)))

	cornerPref := uint32(dwmwcpDoNotRound)
	procDwmSetWindowAttribute.Call(
		hwnd,
		dwmwaWindowCorner,
		uintptr(unsafe.Pointer(&cornerPref)),
		unsafe.Sizeof(cornerPref),
	)

	cr := edge.NewChromium()
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData != "" {
		cr.DataPath = filepath.Join(localAppData, appID, "WebView2")
	}
	cr.SetErrorCallback(func(e error) {
		fmt.Fprintf(os.Stderr, "[WebView2] %v\n", e)
	})
	cr.MessageCallback = func(msg string, _ *edge.ICoreWebView2, _ *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		ov.handleWebMessage(msg)
	}

	if !cr.Embed(hwnd) {
		return nil, fmt.Errorf("failed to embed WebView2 runtime")
	}

	cr.SetBackgroundColour(0, 0, 0, 0)
	if settings, sErr := cr.GetSettings(); sErr == nil && settings != nil {
		_ = settings.PutAreDefaultContextMenusEnabled(false)
		_ = settings.PutAreDevToolsEnabled(false)
		_ = settings.PutIsStatusBarEnabled(false)
		_ = settings.PutIsZoomControlEnabled(false)
		_ = settings.PutAreDefaultScriptDialogsEnabled(false)
	}
	_ = cr.PutIsSwipeNavigationEnabled(false)
	// Keep controller visible inside the hidden parent HWND so WebView2 never throttles initial load/ready.
	_ = cr.Show()
	cr.Resize()

	ov.chromium = cr
	cr.NavigateToString(embeddedSplashHTML)
	logDebug("webview embedded and NavigateToString started")
	return ov, nil
}

func (ov *splashOverlay) isBusy() bool {
	return ov.busyFlag.Load()
}

func splashWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		brush, _, _ := procGetStockObject.Call(blackBrush)
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ps.Paint)), brush)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmSize:
		if globalOverlay != nil && globalOverlay.chromium != nil {
			globalOverlay.chromium.Resize()
		}
		return 0
	case wmAppPlaySplash:
		if globalOverlay != nil {
			globalOverlay.playNowOnUIThread()
		}
		return 0
	case wmAppHideSplash:
		if globalOverlay != nil {
			globalOverlay.hideNowOnUIThread("timeout")
		}
		return 0
	case wmAppEditName:
		if globalOverlay != nil {
			globalOverlay.openNameEditorOnUIThread()
		}
		return 0
	case wmAppReleaseApp:
		if globalOverlay != nil && globalOverlay.chromium != nil && globalOverlay.active {
			logDebug("releasing splash hold: raising Codex behind splash & starting cross-fade")
			raiseCodexBehindSplash(globalOverlay.hwnd)
			globalOverlay.chromium.Eval(`window.__codexSplash && window.__codexSplash.releaseApp();`)
		}
		return 0
	case wmDestroy:
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (ov *splashOverlay) handleWebMessage(raw string) {
	var msg splashMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		return
	}
	switch msg.Type {
	case "ready":
		logDebug("webview ready received")
		ov.ready = true
		ov.prefetchCurrentFont()
		if ov.pendingEdit {
			ov.openNameEditorOnUIThread()
		} else if ov.pendingPlay {
			ov.playNowOnUIThread()
		}
	case "frameReady":
		if ov.active && !ov.editing {
			ov.chromium.Resize()
			procShowWindow.Call(ov.hwnd, swShowNA)
			logDebug("frameReady: splash window revealed at full size")
		}
	case "finished":
		logDebug("webview finished reason=" + msg.Reason)
		ov.hideNowOnUIThread(msg.Reason)
	case "fontStatus":
		logDebug(fmt.Sprintf("fontStatus style=%s family=%q loaded=%v", msg.Style, msg.Family, msg.Loaded))
	case "saveName":
		ov.editing = false
		if ov.onNameSaved != nil {
			ov.onNameSaved(msg.Name)
		}
		// Immediately play preview with the newly saved custom name!
		ov.pendingRect = nil
		ov.pendingFocus = false
		ov.playNowOnUIThread()
	case "cancelEdit":
		ov.editing = false
		ov.hideNowOnUIThread("cancelEdit")
	}
}

func (ov *splashOverlay) requestPlay(targetRect *winRect, focusCodexAfter bool) {
	if ov.hwnd == 0 {
		return
	}
	// Mark busy immediately on the caller goroutine so the watcher never re-triggers
	// before wmAppPlaySplash is dequeued by the Win32 UI thread.
	ov.busyFlag.Store(true)
	if targetRect != nil {
		cp := *targetRect
		ov.pendingRect = &cp
	} else {
		ov.pendingRect = nil
	}
	ov.pendingFocus = focusCodexAfter
	ov.pendingEdit = false
	ov.pendingPlay = true
	procPostMessageW.Call(ov.hwnd, wmAppPlaySplash, 0, 0)
}

func (ov *splashOverlay) requestEditName() {
	if ov.hwnd == 0 {
		return
	}
	ov.busyFlag.Store(true)
	ov.pendingEdit = true
	ov.pendingPlay = false
	procPostMessageW.Call(ov.hwnd, wmAppEditName, 0, 0)
}

func (ov *splashOverlay) currentMonitorWorkArea(target *winRect) winRect {
	var hMon uintptr
	if target != nil {
		hMon, _, _ = procMonitorFromRect.Call(uintptr(unsafe.Pointer(target)), monitorDefaultToNear)
	} else {
		var pt winPoint
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		packed := uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
		hMon, _, _ = procMonitorFromPoint.Call(packed, monitorDefaultToNear)
	}

	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	work := mi.Work
	if (work.Right-work.Left) <= 0 || (work.Bottom-work.Top) <= 0 {
		return winRect{0, 0, 1920, 1040}
	}
	return work
}

func (ov *splashOverlay) computeSplashBounds(target *winRect) (bounds winRect, fitWindow bool) {
	const shadowPad = 26
	work := ov.currentMonitorWorkArea(target)
	workW := work.Right - work.Left
	workH := work.Bottom - work.Top

	// When overlaying a real Codex main window, match its exact visible DWM bounds with a 1px inset.
	// That invisible 1px perimeter keeps Chromium's NativeWindowOcclusionTrackerWin from marking Codex
	// as OCCLUDED, while visually covering Codex edge-to-edge with crisp Windows 11 rounded corners!
	if target != nil && (target.Right-target.Left) >= 720 && (target.Bottom-target.Top) >= 520 {
		left := target.Left + 1
		top := target.Top + 1
		right := target.Right - 1
		bottom := target.Bottom - 1
		if left < work.Left {
			left = work.Left
		}
		if top < work.Top {
			top = work.Top
		}
		if right > work.Right {
			right = work.Right
		}
		if bottom > work.Bottom {
			bottom = work.Bottom
		}
		return winRect{Left: left, Top: top, Right: right, Bottom: bottom}, true
	}

	// Standalone preview mode (not attached to Codex window): proportional centered floating card
	// scaling cleanly across 1080p, 2K, and 4K displays without cramped pixel caps.
	cardW := int32(float64(workW) * 0.72)
	cardH := int32(float64(workH) * 0.76)
	if cardW < 780 {
		cardW = 780
	}
	if cardH < 500 {
		cardH = 500
	}
	w := cardW + shadowPad*2
	h := cardH + shadowPad*2
	if w > workW {
		w = workW
	}
	if h > workH {
		h = workH
	}
	left := work.Left + (workW-w)/2
	top := work.Top + (workH-h)/2
	return winRect{Left: left, Top: top, Right: left + w, Bottom: top + h}, false
}

func (ov *splashOverlay) openNameEditorOnUIThread() {
	if !ov.ready || ov.chromium == nil {
		ov.pendingEdit = true
		return
	}
	if ov.failsafeTimer != nil {
		ov.failsafeTimer.Stop()
		ov.failsafeTimer = nil
	}
	ov.pendingEdit = false
	ov.active = true
	ov.editing = true
	ov.busyFlag.Store(true)

	work := ov.currentMonitorWorkArea(nil)
	workW := work.Right - work.Left
	workH := work.Bottom - work.Top
	const dlgW, dlgH int32 = 540, 420
	left := work.Left + (workW-dlgW)/2
	top := work.Top + (workH-dlgH)/2

	// Reset corner preference for frameless glass dialog
	cornerPref := uint32(dwmwcpDoNotRound)
	procDwmSetWindowAttribute.Call(ov.hwnd, dwmwaWindowCorner, uintptr(unsafe.Pointer(&cornerPref)), unsafe.Sizeof(cornerPref))

	procSetWindowPos.Call(
		ov.hwnd,
		hwndTopmost,
		uintptr(left),
		uintptr(top),
		uintptr(dlgW),
		uintptr(dlgH),
		swpShowWindow,
	)
	ov.chromium.Resize()
	_ = ov.chromium.Show()
	procShowWindow.Call(ov.hwnd, swShow)
	procSetForegroundWindow.Call(ov.hwnd)
	ov.chromium.Focus()

	cfg := ov.getSettings()
	nameJSON, _ := json.Marshal(cfg.Name)
	script := fmt.Sprintf(`window.__codexSplash && window.__codexSplash.openNameEditor(%s);`, string(nameJSON))
	ov.chromium.Eval(script)
}

func (ov *splashOverlay) prefetchCurrentFont() {
	if ov.chromium == nil {
		return
	}
	cfg := ov.getSettings()
	nameJSON, _ := json.Marshal(cfg.Name)
	script := fmt.Sprintf(
		`window.__codexSplash && window.__codexSplash.prefetch({ name: %s, fontStyle: %q });`,
		string(nameJSON), cfg.FontStyle,
	)
	ov.chromium.Eval(script)
}

func (ov *splashOverlay) playNowOnUIThread() {
	if ov.chromium == nil {
		ov.busyFlag.Store(false)
		return
	}
	if !ov.ready {
		logDebug("playNow deferred until webview ready")
		_ = ov.chromium.Show()
		ov.pendingPlay = true
		return
	}
	logDebug("playNow starting animation")
	ov.pendingPlay = false
	ov.editing = false
	ov.active = true
	ov.busyFlag.Store(true)
	ov.focusAfter = ov.pendingFocus

	bounds, fitWindow := ov.computeSplashBounds(ov.pendingRect)
	w := bounds.Right - bounds.Left
	h := bounds.Bottom - bounds.Top

	// Always keep DWMWCP_DONOTROUND on WS_POPUP DWM glass windows so CSS border-radius renders
	// crisp rounded corners with zero square DWM drop-shadow halo.
	cornerPref := uint32(dwmwcpDoNotRound)
	procDwmSetWindowAttribute.Call(
		ov.hwnd,
		dwmwaWindowCorner,
		uintptr(unsafe.Pointer(&cornerPref)),
		unsafe.Sizeof(cornerPref),
	)

	if ov.focusAfter {
		raiseCodexBehindSplash(ov.hwnd)
	}

	// Position & resize WHILE STILL HIDDEN (no swpShowWindow!), then let JS paint frame 0 at full size
	// and reveal cleanly upon "frameReady" (eliminates the tiny top-left pre-resize flash!).
	procSetWindowPos.Call(
		ov.hwnd,
		hwndTopmost,
		uintptr(bounds.Left),
		uintptr(bounds.Top),
		uintptr(w),
		uintptr(h),
		swpNoActivate,
	)
	ov.chromium.Resize()
	_ = ov.chromium.Show()

	cfg := ov.getSettings()
	fastJS := "false"
	if cfg.FastMode {
		fastJS = "true"
	}
	fitJS := "false"
	if fitWindow {
		fitJS = "true"
	}
	holdJS := "false"
	if ov.focusAfter {
		holdJS = "true"
		ov.startCodexReadyMonitor()
	} else {
		ov.stopCodexReadyMonitor()
	}
	nameJSON, _ := json.Marshal(cfg.Name)
	script := fmt.Sprintf(
		`window.__codexSplash && window.__codexSplash.play({ mascot: %q, fastMode: %s, name: %s, fontStyle: %q, holdForApp: %s, fitWindow: %s });`,
		cfg.Mascot, fastJS, string(nameJSON), cfg.FontStyle, holdJS, fitJS,
	)
	ov.chromium.Eval(script)

	// Safety reveal fallback in case frameReady message is delayed >300ms
	time.AfterFunc(320*time.Millisecond, func() {
		if ov.busyFlag.Load() {
			procShowWindow.Call(ov.hwnd, swShowNA)
		}
	})

	if ov.failsafeTimer != nil {
		ov.failsafeTimer.Stop()
	}
	ov.failsafeTimer = time.AfterFunc(15500*time.Millisecond, func() {
		procPostMessageW.Call(ov.hwnd, wmAppHideSplash, 0, 0)
	})
}

func (ov *splashOverlay) stopCodexReadyMonitor() {
	if ov.readyWaitStop != nil {
		close(ov.readyWaitStop)
		ov.readyWaitStop = nil
	}
}

// startCodexReadyMonitor waits until the handwriting & spark trace finish (3.6s) before sampling
// Codex via PrintWindow so DWM readbacks NEVER cause frame drops during the opening calligraphy!
func (ov *splashOverlay) startCodexReadyMonitor() {
	ov.stopCodexReadyMonitor()
	stopCh := make(chan struct{})
	ov.readyWaitStop = stopCh
	hwnd := ov.hwnd

	go func() {
		// Let Phases 1-2 animate at full silky 60/120fps with zero PrintWindow DWM stalls.
		select {
		case <-stopCh:
			return
		case <-time.After(3600 * time.Millisecond):
		}

		checkNow := func() bool {
			info, visible, _ := findCodexMainWindow()
			if visible && isCodexUIPainted(info.HWND) {
				procPostMessageW.Call(hwnd, wmAppReleaseApp, 0, 0)
				return true
			}
			return false
		}
		if checkNow() {
			return
		}

		ticker := time.NewTicker(450 * time.Millisecond)
		defer ticker.Stop()
		deadline := time.After(7500 * time.Millisecond)

		for {
			select {
			case <-stopCh:
				return
			case <-deadline:
				procPostMessageW.Call(hwnd, wmAppReleaseApp, 0, 0)
				return
			case <-ticker.C:
				if checkNow() {
					return
				}
			}
		}
	}()
}

func (ov *splashOverlay) hideNowOnUIThread(reason string) {
	ov.stopCodexReadyMonitor()
	if ov.failsafeTimer != nil {
		ov.failsafeTimer.Stop()
		ov.failsafeTimer = nil
	}
	if !ov.active && !ov.editing {
		ov.busyFlag.Store(false)
		return
	}
	// Keep ov.busyFlag == true throughout focusCodexWindow(), Hide(), and onFinished()
	// so the background watcher never sees transient HWND_TOPMOST states or races suppressNext().
	ov.active = false
	ov.editing = false

	if ov.focusAfter && reason != "cancelEdit" {
		// Focus Codex synchronously on the UI thread (which owns a real Win32 message queue for AttachThreadInput!)
		// BEFORE hiding our splash so handoff is instantaneous with zero flash of background windows.
		focusCodexWindow()
	}
	if ov.chromium != nil {
		_ = ov.chromium.Hide()
	}
	procShowWindow.Call(ov.hwnd, swHide)
	if ov.onFinished != nil {
		ov.onFinished(reason)
	}
	ov.busyFlag.Store(false)
}
