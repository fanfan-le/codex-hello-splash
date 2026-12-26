//go:build windows

package main

import (
	_ "embed"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	logMu   sync.Mutex
	logFile *os.File
)

func initDebugLog() {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		return
	}
	p := filepath.Join(dir, appID, "helper.log")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err == nil {
		logFile = f
	}
}

func logDebug(msg string) {
	logMu.Lock()
	defer logMu.Unlock()
	if logFile == nil {
		return
	}
	_, _ = fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("15:04:05.000"), msg)
}

//go:embed assets/splash.html
var embeddedSplashHTML string

//go:embed assets/icon.ico
var embeddedIconICO []byte

const (
	trayClassName = "HelloCodexSplashTrayWindow"
	mutexName     = `Local\HelloCodexSplashSingleInstance`

	wmLButtonUp       = 0x0202
	wmLButtonDblClk   = 0x0203
	wmRButtonUp       = 0x0205
	wmContextMenu     = 0x007B
	wmAppTrayIcon     = wmApp + 1
	wmAppRemotePlay   = wmApp + 2
	wmAppQuit         = wmApp + 3
	wmAppRemoteLaunch = wmApp + 4

	nimAdd     = 0x00000000
	nimModify  = 0x00000001
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010
	niifInfo   = 0x00000001

	mfString       = 0x00000000
	mfChecked      = 0x00000008
	mfSeparator    = 0x00000800
	tpmRightAlign  = 0x0008
	tpmBottomAlign = 0x0020
	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	menuOpenCodex      = 1001
	menuPreview        = 1002
	menuEditName       = 1003
	menuFontAutograph  = 1004
	menuFontWhisper    = 1005
	menuFontCursive    = 1006
	menuFontApple      = 1007
	menuMascotCodex    = 1008
	menuMascotCloud    = 1009
	menuFastMode       = 1010
	menuTriggerOnFocus = 1011
	menuAutoStart      = 1012
	menuExit           = 1013
)

var (
	modShell32 = windows.NewLazySystemDLL("shell32.dll")

	procShellNotifyIconW    = modShell32.NewProc("Shell_NotifyIconW")
	procCreatePopupMenu     = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW         = modUser32.NewProc("AppendMenuW")
	procSetMenuDefaultItem  = modUser32.NewProc("SetMenuDefaultItem")
	procTrackPopupMenu      = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu         = modUser32.NewProc("DestroyMenu")
	procPostQuitMessage     = modUser32.NewProc("PostQuitMessage")
	procGetMessageW         = modUser32.NewProc("GetMessageW")
	procTranslateMessage    = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW    = modUser32.NewProc("DispatchMessageW")
	procFindWindowW         = modUser32.NewProc("FindWindowW")
	procCreateIconFromResEx = modUser32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon         = modUser32.NewProc("DestroyIcon")
	procLoadIconW           = modUser32.NewProc("LoadIconW")
)

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type appState struct {
	mu       sync.RWMutex
	cfg      Settings
	trayHWND uintptr
	trayIcon uintptr
	overlay  *splashOverlay
	watcher  *codexWatcher
	preview  bool
}

var app *appState

func (a *appState) getSettings() Settings {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg
}

func (a *appState) updateSettings(fn func(*Settings)) {
	a.mu.Lock()
	fn(&a.cfg)
	cfgCopy := a.cfg
	a.mu.Unlock()
	saveSettings(cfgCopy)
	a.refreshTrayTooltip()
}

func loadEmbeddedTrayIcon() uintptr {
	data := embeddedIconICO
	if len(data) < 6 {
		icon, _, _ := procLoadIconW.Call(0, 32512)
		return icon
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	bestIdx := -1
	bestScore := 999999
	for i := 0; i < count; i++ {
		off := 6 + i*16
		if off+16 > len(data) {
			break
		}
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		diff := w - 32
		if diff < 0 {
			diff = -diff
		}
		if diff < bestScore {
			bestScore = diff
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		off := 6 + bestIdx*16
		imgSize := binary.LittleEndian.Uint32(data[off+8 : off+12])
		imgOffset := binary.LittleEndian.Uint32(data[off+12 : off+16])
		if int(imgOffset+imgSize) <= len(data) {
			imgBytes := data[imgOffset : imgOffset+imgSize]
			hIcon, _, _ := procCreateIconFromResEx.Call(
				uintptr(unsafe.Pointer(&imgBytes[0])),
				uintptr(len(imgBytes)),
				1,
				0x00030000,
				32, 32,
				0,
			)
			if hIcon != 0 {
				return hIcon
			}
		}
	}
	icon, _, _ := procLoadIconW.Call(0, 32512)
	return icon
}

func copyUTF16(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := len(u)
	if n > len(dst) {
		n = len(dst)
		u[n-1] = 0
	}
	copy(dst[:n], u[:n])
}

func (a *appState) addTrayIcon(showBalloon bool) {
	cfg := a.getSettings()
	greeting := formatGreeting(cfg.Name)

	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.trayHWND
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmAppTrayIcon
	nid.HIcon = a.trayIcon
	copyUTF16(nid.SzTip[:], greeting+" — Codex 启动动画助手")

	if showBalloon {
		nid.UFlags |= nifInfo
		nid.DwInfoFlags = niifInfo
		copyUTF16(nid.SzInfoTitle[:], greeting+" 已就绪")
		copyUTF16(nid.SzInfo[:], "启动或关闭后重开 Codex 即可播放开屏动画；右键托盘图标可自定义名称、切换图案或开启自启。")
	}

	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (a *appState) refreshTrayTooltip() {
	if a.preview || a.trayHWND == 0 {
		return
	}
	cfg := a.getSettings()
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.trayHWND
	nid.UID = 1
	nid.UFlags = nifTip
	copyUTF16(nid.SzTip[:], formatGreeting(cfg.Name)+" — Codex 启动动画助手")
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (a *appState) removeTrayIcon() {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.trayHWND
	nid.UID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (a *appState) showTrayMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	cfg := a.getSettings()
	appendItem := func(flags uintptr, id uintptr, label string) {
		if label == "" {
			procAppendMenuW.Call(menu, mfSeparator, 0, 0)
			return
		}
		ptr, _ := syscall.UTF16PtrFromString(label)
		procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(ptr)))
	}

	nameLabel := cfg.Name
	if nameLabel == "" {
		nameLabel = "仅 hello！"
	}

	appendItem(mfString, menuOpenCodex, "打开 Codex（带开屏动画）")
	appendItem(mfString, menuPreview, "重新预览动画")
	appendItem(mfString, menuEditName, "自定义名称（当前："+nameLabel+"）...")
	appendItem(mfSeparator, 0, "")

	fAutoFlags := uintptr(mfString)
	fWhispFlags := uintptr(mfString)
	fCurFlags := uintptr(mfString)
	fAppFlags := uintptr(mfString)
	switch cfg.FontStyle {
	case "whisper":
		fWhispFlags |= mfChecked
	case "cursive":
		fCurFlags |= mfChecked
	case "apple":
		fAppFlags |= mfChecked
	default:
		fAutoFlags |= mfChecked
	}
	appendItem(fAutoFlags, menuFontAutograph, "字体：流光斜体手写（推荐）")
	appendItem(fWhispFlags, menuFontWhisper, "字体：优雅钢笔签名（龙藏）")
	appendItem(fCurFlags, menuFontCursive, "字体：飘逸草书签名（毛草）")
	appendItem(fAppFlags, menuFontApple, "字体：苹果极细体")
	appendItem(mfSeparator, 0, "")

	codexFlags := uintptr(mfString)
	cloudFlags := uintptr(mfString)
	if cfg.Mascot == "cloud" {
		cloudFlags |= mfChecked
	} else {
		codexFlags |= mfChecked
	}
	appendItem(codexFlags, menuMascotCodex, "图案：Codex 3D 徽标")
	appendItem(cloudFlags, menuMascotCloud, "图案：3D 透明小云朵")
	appendItem(mfSeparator, 0, "")

	fastFlags := uintptr(mfString)
	if cfg.FastMode {
		fastFlags |= mfChecked
	}
	focusFlags := uintptr(mfString)
	if cfg.TriggerOnFocus {
		focusFlags |= mfChecked
	}
	autoFlags := uintptr(mfString)
	if cfg.AutoStart {
		autoFlags |= mfChecked
	}
	appendItem(fastFlags, menuFastMode, "快速播放模式")
	appendItem(focusFlags, menuTriggerOnFocus, "切回 Codex 前台时也触发")
	appendItem(autoFlags, menuAutoStart, "随 Windows 开机自启")
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, menuExit, "退出")

	procSetMenuDefaultItem.Call(menu, menuOpenCodex, 0)

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(a.trayHWND)
	cmd, _, _ := procTrackPopupMenu.Call(
		menu,
		tpmRightAlign|tpmBottomAlign|tpmRightButton|tpmReturnCmd,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		a.trayHWND,
		0,
	)
	if cmd != 0 {
		a.handleMenuCommand(uint32(cmd))
	}
}

func (a *appState) launchCodexWithSplash() {
	if a.watcher != nil {
		a.watcher.suppressNext(8 * time.Second)
	}
	cfg := a.getSettings()
	info, visible, _ := findCodexMainWindow()
	var rectPtr *winRect
	if visible {
		rc := info.Rect
		rectPtr = &rc
	}
	a.overlay.requestPlay(rectPtr, true)
	go launchCodex(cfg.CodexAUMID)
}

func (a *appState) handleMenuCommand(id uint32) {
	switch id {
	case menuOpenCodex:
		a.launchCodexWithSplash()
	case menuPreview:
		if a.watcher != nil {
			a.watcher.suppressNext(7 * time.Second)
		}
		a.overlay.requestPlay(nil, false)
	case menuEditName:
		if a.watcher != nil {
			a.watcher.suppressNext(60 * time.Second)
		}
		a.overlay.requestEditName()
	case menuFontAutograph:
		a.updateSettings(func(c *Settings) { c.FontStyle = "autograph" })
		if a.watcher != nil {
			a.watcher.suppressNext(7 * time.Second)
		}
		a.overlay.requestPlay(nil, false)
	case menuFontWhisper:
		a.updateSettings(func(c *Settings) { c.FontStyle = "whisper" })
		if a.watcher != nil {
			a.watcher.suppressNext(7 * time.Second)
		}
		a.overlay.requestPlay(nil, false)
	case menuFontCursive:
		a.updateSettings(func(c *Settings) { c.FontStyle = "cursive" })
		if a.watcher != nil {
			a.watcher.suppressNext(7 * time.Second)
		}
		a.overlay.requestPlay(nil, false)
	case menuFontApple:
		a.updateSettings(func(c *Settings) { c.FontStyle = "apple" })
		if a.watcher != nil {
			a.watcher.suppressNext(7 * time.Second)
		}
		a.overlay.requestPlay(nil, false)
	case menuMascotCodex:
		a.updateSettings(func(c *Settings) { c.Mascot = "codex" })
		if a.watcher != nil {
			a.watcher.suppressNext(7 * time.Second)
		}
		a.overlay.requestPlay(nil, false)
	case menuMascotCloud:
		a.updateSettings(func(c *Settings) { c.Mascot = "cloud" })
		if a.watcher != nil {
			a.watcher.suppressNext(7 * time.Second)
		}
		a.overlay.requestPlay(nil, false)
	case menuFastMode:
		a.updateSettings(func(c *Settings) { c.FastMode = !c.FastMode })
	case menuTriggerOnFocus:
		a.updateSettings(func(c *Settings) { c.TriggerOnFocus = !c.TriggerOnFocus })
	case menuAutoStart:
		next := !a.getSettings().AutoStart
		if err := setAutoStart(next); err == nil {
			a.updateSettings(func(c *Settings) { c.AutoStart = next })
		}
	case menuExit:
		procPostMessageW.Call(a.trayHWND, wmAppQuit, 0, 0)
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmAppTrayIcon:
		switch uint32(lParam) {
		case wmRButtonUp, wmContextMenu:
			if app != nil {
				app.showTrayMenu()
			}
			return 0
		case wmLButtonDblClk:
			if app != nil {
				app.launchCodexWithSplash()
			}
			return 0
		case wmLButtonUp:
			if app != nil {
				if app.watcher != nil {
					app.watcher.suppressNext(7 * time.Second)
				}
				app.overlay.requestPlay(nil, false)
			}
			return 0
		}
	case wmAppRemoteLaunch:
		if app != nil {
			app.launchCodexWithSplash()
		}
		return 0
	case wmAppRemotePlay:
		if app != nil {
			if app.watcher != nil {
				app.watcher.suppressNext(7 * time.Second)
			}
			app.overlay.requestPlay(nil, false)
		}
		return 0
	case wmAppQuit:
		logDebug("received wmAppQuit")
		procPostQuitMessage.Call(0)
		return 0
	case wmDestroy:
		logDebug("received wmDestroy")
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func createTrayWindow(preview bool) (uintptr, error) {
	// A one-shot preview must never intercept commands for the resident tray.
	className := trayClassName
	if preview {
		className += "Preview"
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cls, _ := syscall.UTF16PtrFromString(className)
	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:   syscall.NewCallback(trayWndProc),
		Instance:  hInst,
		ClassName: cls,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(cls)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return 0, fmt.Errorf("create tray message window failed: %w", err)
	}
	return hwnd, nil
}

func existingInstanceMessage(background, launch bool) uintptr {
	if launch {
		return wmAppRemoteLaunch
	}
	if background {
		return 0
	}
	return wmAppRemotePlay
}

func ensureSingleInstance(allowMultiple bool, message uintptr) windows.Handle {
	if allowMultiple {
		return 0
	}
	namePtr, _ := windows.UTF16PtrFromString(mutexName)
	h, err := windows.CreateMutex(nil, false, namePtr)
	if err == windows.ERROR_ALREADY_EXISTS {
		cls, _ := syscall.UTF16PtrFromString(trayClassName)
		existing, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
		if existing != 0 && message != 0 {
			procPostMessageW.Call(existing, message, 0, 0)
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		os.Exit(0)
	}
	return h
}

func main() {
	runtime.LockOSThread()

	background := flag.Bool("background", false, "start silently in system tray without initial preview")
	previewOnce := flag.Bool("preview", false, "play splash preview once and exit")
	launchNow := flag.Bool("launch", false, "launch Codex with splash animation immediately")
	mascotFlag := flag.String("mascot", "", "override mascot for this run: codex or cloud")
	fontFlag := flag.String("font", "", "override font style: autograph, whisper, cursive, or apple")
	nameFlag := flag.String("name", "\x00", "override display name for this run (pass empty string for pure hello!)")
	fastFlag := flag.Bool("fast", false, "use fast playback for this run")
	flag.Parse()

	enableHighDPI()
	initCOMApartment()

	mutexHandle := ensureSingleInstance(*previewOnce, existingInstanceMessage(*background, *launchNow))
	if mutexHandle != 0 {
		defer windows.CloseHandle(mutexHandle)
	}

	cfg := loadSettings()
	if *mascotFlag == "codex" || *mascotFlag == "cloud" {
		cfg.Mascot = *mascotFlag
	}
	if *fontFlag == "autograph" || *fontFlag == "whisper" || *fontFlag == "cursive" || *fontFlag == "apple" {
		cfg.FontStyle = *fontFlag
	}
	if *nameFlag != "\x00" {
		cfg.Name = sanitizeName(*nameFlag)
	}
	if *fastFlag {
		cfg.FastMode = true
	}

	if !*previewOnce {
		initDebugLog()
		logDebug("Hello-Codex helper started")
	}

	trayHWND, err := createTrayWindow(*previewOnce)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	app = &appState{
		cfg:      cfg,
		trayHWND: trayHWND,
		preview:  *previewOnce,
	}

	ov, err := newSplashOverlay(
		app.getSettings,
		func(_ string) {
			if app.watcher != nil {
				app.watcher.suppressNext(4 * time.Second)
			}
			if app.preview {
				procPostMessageW.Call(app.trayHWND, wmAppQuit, 0, 0)
			}
		},
		func(newName string) {
			app.updateSettings(func(c *Settings) {
				c.Name = sanitizeName(newName)
				c.NameSet = true
			})
			if app.watcher != nil {
				app.watcher.suppressNext(7 * time.Second)
			}
		},
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	app.overlay = ov

	if !*previewOnce {
		app.trayIcon = loadEmbeddedTrayIcon()
		defer func() {
			app.removeTrayIcon()
			if app.trayIcon != 0 {
				procDestroyIcon.Call(app.trayIcon)
			}
		}()
		app.addTrayIcon(!*background)

		app.watcher = newCodexWatcher(
			app.getSettings,
			app.overlay.isBusy,
			func(rect *winRect) {
				app.overlay.requestPlay(rect, true)
			},
		)
		app.watcher.start()
		defer app.watcher.stop()
	}

	switch {
	case *previewOnce:
		app.overlay.requestPlay(nil, false)
	case *launchNow:
		app.launchCodexWithSplash()
	case !*background:
		app.overlay.requestPlay(nil, false)
	}

	var msg winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
