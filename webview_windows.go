//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	swHide               = 0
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
	blackBrush           = 4
	dwmwaWindowCorner    = 33
	dwmwcpDoNotRound     = 1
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
}

// splashOverlay owns the pre-warmed transparent borderless WebView2 splash window.
type splashOverlay struct {
	hwnd           uintptr
	chromium       *edge.Chromium
	ready          bool
	pendingPlay    bool
	pendingRect    *winRect
	pendingFocus   bool
	active         bool
	focusAfter     bool
	failsafeTimer  *time.Timer
	onFinished     func(reason string)
	getSettings    func() Settings
}

var globalOverlay *splashOverlay

func enableHighDPI() {
	procSetProcessDpiAwarenessContext.Call(dpiAwarePerMonitorV2)
}

func initCOMApartment() {
	const coinitApartmentThreaded = 0x2
	procCoInitializeEx.Call(0, coinitApartmentThreaded)
}

func newSplashOverlay(getSettings func() Settings, onFinished func(reason string)) (*splashOverlay, error) {
	ov := &splashOverlay{
		getSettings: getSettings,
		onFinished:  onFinished,
	}
	globalOverlay = ov

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("HelloHuahaiSplashWindow")

	wc := wndClassExW{
		Size:       uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:    syscall.NewCallback(splashWndProc),
		Instance:   hInst,
		ClassName:  className,
		Background: 0,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	title, _ := syscall.UTF16PtrFromString("hello 花海！")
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

	// Enable DWM sheet-of-glass transparency so WebView2 per-pixel alpha renders cleanly.
	margins := dwmMargins{-1, -1, -1, -1}
	procDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&margins)))

	// Disable Windows 11 automatic corner clipping so our CSS rounded card + soft drop-shadow show fully.
	cornerPref := uint32(dwmwcpDoNotRound)
	procDwmSetWindowAttribute.Call(
		hwnd,
		dwmwaWindowCorner,
		uintptr(unsafe.Pointer(&cornerPref)),
		unsafe.Sizeof(cornerPref),
	)

	// Pre-warm WebView2 inside the hidden window for instant zero-flash playback.
	cr := edge.NewChromium()
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData != "" {
		cr.DataPath = filepath.Join(localAppData, appID, "WebView2")
	}
	cr.SetErrorCallback(func(e error) {
		// Log gracefully instead of killing the tray app on transient WebView2 glitches.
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
	_ = cr.Hide()

	ov.chromium = cr
	cr.NavigateToString(embeddedSplashHTML)
	return ov, nil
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
		ov.ready = true
		if ov.pendingPlay {
			ov.playNowOnUIThread()
		}
	case "finished":
		ov.hideNowOnUIThread(msg.Reason)
	}
}

// requestPlay may be called from any goroutine; marshals safely onto the UI thread.
func (ov *splashOverlay) requestPlay(targetRect *winRect, focusCodexAfter bool) {
	if targetRect != nil {
		cp := *targetRect
		ov.pendingRect = &cp
	} else {
		ov.pendingRect = nil
	}
	ov.pendingFocus = focusCodexAfter
	ov.pendingPlay = true
	procPostMessageW.Call(ov.hwnd, wmAppPlaySplash, 0, 0)
}

func (ov *splashOverlay) computeSplashBounds(target *winRect) winRect {
	const shadowPad = 26
	var hMon uintptr
	if target != nil {
		hMon, _, _ = procMonitorFromRect.Call(uintptr(unsafe.Pointer(target)), monitorDefaultToNear)
	} else {
		var pt winPoint
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		// Pack POINT (x, y) into 64-bit value for MonitorFromPoint on amd64.
		packed := uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
		hMon, _, _ = procMonitorFromPoint.Call(packed, monitorDefaultToNear)
	}

	var mi monitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	work := mi.Work
	workW := work.Right - work.Left
	workH := work.Bottom - work.Top
	if workW <= 0 || workH <= 0 {
		work = winRect{0, 0, 1920, 1040}
		workW, workH = 1920, 1040
	}

	// If Codex window rect is known, overlay cleanly matching its frame; otherwise use a refined ~78% centered card.
	var w, h, left, top int32
	if target != nil && (target.Right-target.Left) >= 640 && (target.Bottom-target.Top) >= 420 {
		w = (target.Right - target.Left) + shadowPad*2
		h = (target.Bottom - target.Top) + shadowPad*2
		left = target.Left - shadowPad
		top = target.Top - shadowPad
	} else {
		cardW := int32(float64(workW) * 0.74)
		cardH := int32(float64(workH) * 0.78)
		if cardW > 1180 {
			cardW = 1180
		}
		if cardW < 760 {
			cardW = 760
		}
		if cardH > 760 {
			cardH = 760
		}
		if cardH < 480 {
			cardH = 480
		}
		w = cardW + shadowPad*2
		h = cardH + shadowPad*2
		left = work.Left + (workW-w)/2
		top = work.Top + (workH-h)/2
	}

	// Clamp to monitor work area cleanly.
	if w > workW {
		w = workW
	}
	if h > workH {
		h = workH
	}
	if left < work.Left {
		left = work.Left
	}
	if top < work.Top {
		top = work.Top
	}
	if left+w > work.Right {
		left = work.Right - w
	}
	if top+h > work.Bottom {
		top = work.Bottom - h
	}
	return winRect{Left: left, Top: top, Right: left + w, Bottom: top + h}
}

func (ov *splashOverlay) playNowOnUIThread() {
	if !ov.ready || ov.chromium == nil {
		ov.pendingPlay = true
		return
	}
	ov.pendingPlay = false
	ov.active = true
	ov.focusAfter = ov.pendingFocus

	bounds := ov.computeSplashBounds(ov.pendingRect)
	w := bounds.Right - bounds.Left
	h := bounds.Bottom - bounds.Top

	procSetWindowPos.Call(
		ov.hwnd,
		hwndTopmost,
		uintptr(bounds.Left),
		uintptr(bounds.Top),
		uintptr(w),
		uintptr(h),
		swpNoActivate|swpShowWindow,
	)
	ov.chromium.Resize()
	_ = ov.chromium.Show()
	procShowWindow.Call(ov.hwnd, swShowNA)

	cfg := ov.getSettings()
	fastJS := "false"
	if cfg.FastMode {
		fastJS = "true"
	}
	script := fmt.Sprintf(`window.__codexSplash && window.__codexSplash.play({ mascot: %q, fastMode: %s });`, cfg.Mascot, fastJS)
	ov.chromium.Eval(script)

	// Failsafe auto-hide timer so the overlay can never get stuck on screen.
	if ov.failsafeTimer != nil {
		ov.failsafeTimer.Stop()
	}
	ov.failsafeTimer = time.AfterFunc(9500*time.Millisecond, func() {
		procPostMessageW.Call(ov.hwnd, wmAppHideSplash, 0, 0)
	})
}

func (ov *splashOverlay) hideNowOnUIThread(reason string) {
	if ov.failsafeTimer != nil {
		ov.failsafeTimer.Stop()
		ov.failsafeTimer = nil
	}
	if !ov.active {
		return
	}
	ov.active = false
	if ov.chromium != nil {
		_ = ov.chromium.Hide()
	}
	procShowWindow.Call(ov.hwnd, swHide)

	if ov.focusAfter {
		go func() {
			time.Sleep(40 * time.Millisecond)
			focusCodexWindow()
		}()
	}
	if ov.onFinished != nil {
		ov.onFinished(reason)
	}
}
