import Cocoa
import WebKit

// MARK: - Persistent Settings

struct SplashSettings: Codable {
    var name: String = "codex"           // custom greeting name shown after "hello " (empty => "hello!")
    var fontStyle: String = "autograph"  // "autograph" (default), "whisper", "cursive", or "apple"
    var mascot: String = "codex"         // "codex" or "cloud"
    var fastMode: Bool = false
    var triggerOnFocus: Bool = false     // disabled by default: only trigger on real launch/reopen
    var targetBundleIds: [String] = ["com.openai.codex"]
    var targetAppNames: [String] = ["Codex"]

    private static var fileURL: URL {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        return appSupport
            .appendingPathComponent("HelloCodexSplash", isDirectory: true)
            .appendingPathComponent("settings.json")
    }

    static func sanitizeName(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return String(trimmed.prefix(20))
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let defaults = SplashSettings()
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? defaults.name
        fontStyle = try c.decodeIfPresent(String.self, forKey: .fontStyle) ?? defaults.fontStyle
        mascot = try c.decodeIfPresent(String.self, forKey: .mascot) ?? defaults.mascot
        fastMode = try c.decodeIfPresent(Bool.self, forKey: .fastMode) ?? defaults.fastMode
        triggerOnFocus = try c.decodeIfPresent(Bool.self, forKey: .triggerOnFocus) ?? defaults.triggerOnFocus
        targetBundleIds = try c.decodeIfPresent([String].self, forKey: .targetBundleIds) ?? defaults.targetBundleIds
        targetAppNames = try c.decodeIfPresent([String].self, forKey: .targetAppNames) ?? defaults.targetAppNames
    }

    var formattedGreeting: String {
        let clean = Self.sanitizeName(name)
        if clean.isEmpty { return "hello!" }
        let lower = clean.lowercased()
        let cjkPrefixes = ["你好", "您好", "哈喽", "嗨", "早安", "早上好", "下午好", "晚上好", "欢迎"]
        let isCJKGreeting = cjkPrefixes.contains(where: { lower.hasPrefix($0) })
        let isLatinGreeting = lower.range(
            of: #"^(hello|hi|hey|welcome)\b"#,
            options: .regularExpression
        ) != nil
        if isCJKGreeting || isLatinGreeting {
            return (clean.hasSuffix("!") || clean.hasSuffix("！")) ? clean : "\(clean)！"
        }
        return "hello \(clean)!"
    }

    static func load() -> SplashSettings {
        guard let data = try? Data(contentsOf: fileURL),
              let decoded = try? JSONDecoder().decode(SplashSettings.self, from: data) else {
            return SplashSettings()
        }
        var cfg = decoded
        cfg.name = sanitizeName(cfg.name)
        if cfg.fontStyle == "signature" { cfg.fontStyle = "whisper" }
        if !["autograph", "whisper", "cursive", "apple"].contains(cfg.fontStyle) {
            cfg.fontStyle = "autograph"
        }
        if cfg.mascot != "codex" && cfg.mascot != "cloud" {
            cfg.mascot = "codex"
        }
        return cfg
    }

    func save() {
        let url = Self.fileURL
        try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        if let data = try? JSONEncoder().encode(self) {
            try? data.write(to: url, options: .atomic)
        }
    }
}

// MARK: - LaunchAgent Auto-Start Helper

enum LaunchAgentManager {
    private static let label = "com.codex.hello-splash"

    private static var plistURL: URL {
        FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/LaunchAgents", isDirectory: true)
            .appendingPathComponent("\(label).plist")
    }

    static var isEnabled: Bool {
        FileManager.default.fileExists(atPath: plistURL.path)
    }

    static func setEnabled(_ enabled: Bool) {
        let fm = FileManager.default
        if !enabled {
            try? fm.removeItem(at: plistURL)
            return
        }
        guard let execPath = Bundle.main.executablePath else { return }
        let dir = plistURL.deletingLastPathComponent()
        try? fm.createDirectory(at: dir, withIntermediateDirectories: true)

        let plist: [String: Any] = [
            "Label": label,
            "ProgramArguments": [execPath, "--background"],
            "RunAtLoad": true,
            "KeepAlive": false
        ]
        if let data = try? PropertyListSerialization.data(fromPropertyList: plist, format: .xml, options: 0) {
            try? data.write(to: plistURL, options: .atomic)
        }
    }
}

// MARK: - Transparent Floating Splash Panel

final class SplashPanel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
    var onCancelKey: (() -> Void)?

    override func cancelOperation(_ sender: Any?) {
        onCancelKey?()
    }
}

final class SplashOverlayController: NSObject, WKScriptMessageHandler {
    private let panel: SplashPanel
    private let webView: WKWebView
    private var isReady = false
    private var pendingPlay = false
    private var pendingTargetRect: NSRect?
    private var playSeq: UInt64 = 0
    private var revealedForSeq: UInt64 = 0
    private(set) var isActive = false
    private var revealFallbackWorkItem: DispatchWorkItem?
    private var failsafeWorkItem: DispatchWorkItem?
    private let getSettings: () -> SplashSettings
    private let onFinished: () -> Void

    init(getSettings: @escaping () -> SplashSettings, onFinished: @escaping () -> Void) {
        self.getSettings = getSettings
        self.onFinished = onFinished

        let rect = NSRect(x: 0, y: 0, width: 1080, height: 700)
        panel = SplashPanel(
            contentRect: rect,
            styleMask: [.borderless, .nonactivatingPanel],
            backing: .buffered,
            defer: false
        )
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = false
        panel.level = .floating
        panel.ignoresMouseEvents = false
        panel.hidesOnDeactivate = false
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .transient]

        let userContent = WKUserContentController()
        let config = WKWebViewConfiguration()
        config.userContentController = userContent
        config.preferences.setValue(false, forKey: "developerExtrasEnabled")

        webView = WKWebView(frame: rect, configuration: config)
        webView.autoresizingMask = [.width, .height]
        webView.setValue(false, forKey: "drawsBackground")

        super.init()

        userContent.add(self, name: "codexSplash")
        panel.contentView = webView
        panel.onCancelKey = { [weak self] in
            self?.webView.evaluateJavaScript("window.__codexSplash && window.__codexSplash.dismiss();", completionHandler: nil)
        }

        loadSplashDocument()
    }

    private func loadSplashDocument() {
        if let resURL = Bundle.main.url(forResource: "splash", withExtension: "html") {
            webView.loadFileURL(resURL, allowingReadAccessTo: resURL.deletingLastPathComponent())
            return
        }
        let cwdURL = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
            .appendingPathComponent("assets/splash.html")
        if FileManager.default.fileExists(atPath: cwdURL.path) {
            webView.loadFileURL(cwdURL, allowingReadAccessTo: cwdURL.deletingLastPathComponent())
        }
    }

    func play(targetRect: NSRect? = nil) {
        DispatchQueue.main.async { [weak self] in
            self?.pendingTargetRect = targetRect
            self?.playOnMain()
        }
    }

    private func encodeJSONString(_ s: String) -> String {
        if let data = try? JSONSerialization.data(withJSONObject: [s], options: []),
           let arr = String(data: data, encoding: .utf8),
           arr.count >= 2 {
            return String(arr.dropFirst().dropLast())
        }
        return "\"\""
    }

    private func playOnMain() {
        guard isReady else {
            pendingPlay = true
            return
        }
        guard let layout = computeBounds(targetRect: pendingTargetRect) else {
            return
        }
        pendingPlay = false
        isActive = true
        playSeq &+= 1
        let currentSeq = playSeq

        let frame = layout.frame
        let fitJS = layout.fitWindow ? "true" : "false"
        panel.setFrame(frame, display: false)
        webView.frame = NSRect(origin: .zero, size: frame.size)

        let cfg = getSettings()
        let fastJS = cfg.fastMode ? "true" : "false"
        let mascotJS = cfg.mascot == "cloud" ? "cloud" : "codex"
        let fontJS = ["autograph", "whisper", "cursive", "apple"].contains(cfg.fontStyle) ? cfg.fontStyle : "autograph"
        let nameJS = encodeJSONString(cfg.name)
        let js = "window.__codexSplash && window.__codexSplash.play({ mascot: '\(mascotJS)', fastMode: \(fastJS), name: \(nameJS), fontStyle: '\(fontJS)', fitWindow: \(fitJS) });"
        webView.evaluateJavaScript(js, completionHandler: nil)

        // Wait for JS "frameReady" before revealing so stale/unresized frames never flash,
        // with a 320ms safety fallback matching the Windows overlay.
        revealFallbackWorkItem?.cancel()
        let revealItem = DispatchWorkItem { [weak self] in
            self?.revealOnMain(for: currentSeq)
        }
        revealFallbackWorkItem = revealItem
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.32, execute: revealItem)

        failsafeWorkItem?.cancel()
        let item = DispatchWorkItem { [weak self] in
            self?.hideOnMain()
        }
        failsafeWorkItem = item
        DispatchQueue.main.asyncAfter(deadline: .now() + 9.5, execute: item)
    }

    private func revealOnMain(for seq: UInt64) {
        revealFallbackWorkItem?.cancel()
        revealFallbackWorkItem = nil
        guard isActive, seq == playSeq, revealedForSeq != seq else { return }
        revealedForSeq = seq
        panel.orderFrontRegardless()
        panel.makeKey()
    }

    private func hideOnMain() {
        revealFallbackWorkItem?.cancel()
        revealFallbackWorkItem = nil
        failsafeWorkItem?.cancel()
        failsafeWorkItem = nil
        guard isActive else { return }
        isActive = false
        panel.orderOut(nil)
        onFinished()
    }

    private func targetScreen() -> NSScreen? {
        let mouse = NSEvent.mouseLocation
        for screen in NSScreen.screens where screen.frame.contains(mouse) {
            return screen
        }
        return NSScreen.main ?? NSScreen.screens.first
    }

    private func screenContaining(_ rect: NSRect) -> NSScreen? {
        var bestScreen: NSScreen?
        var bestArea: CGFloat = 0
        for screen in NSScreen.screens {
            let inter = screen.frame.intersection(rect)
            let area = inter.isNull ? 0 : inter.width * inter.height
            if area > bestArea {
                bestArea = area
                bestScreen = screen
            }
        }
        return bestScreen ?? targetScreen()
    }

    private func computeBounds(targetRect: NSRect?) -> (frame: NSRect, fitWindow: Bool)? {
        // When overlaying a real Codex main window, match its exact bounds edge-to-edge (matching Windows).
        if let target = targetRect, target.width >= 720, target.height >= 520 {
            guard let screen = screenContaining(target) else { return nil }
            let isFullScreen = target.width >= screen.frame.width - 4 && target.height >= screen.frame.height - 4
            let limit = isFullScreen ? screen.frame : screen.visibleFrame
            let clamped = target.intersection(limit)
            if !clamped.isNull, clamped.width >= 720, clamped.height >= 520 {
                return (clamped.integral, true)
            }
        }

        // Standalone preview mode: proportional centered floating card without cramped pixel caps.
        guard let screen = targetScreen() else { return nil }
        let vis = screen.visibleFrame
        let pad: CGFloat = 26
        let cardW = max(vis.width * 0.72, 780)
        let cardH = max(vis.height * 0.76, 500)
        let totalW = min(cardW + pad * 2, vis.width)
        let totalH = min(cardH + pad * 2, vis.height)
        let x = vis.origin.x + (vis.width - totalW) * 0.5
        let y = vis.origin.y + (vis.height - totalH) * 0.5
        return (NSRect(x: x.rounded(), y: y.rounded(), width: totalW.rounded(), height: totalH.rounded()), false)
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        guard let body = message.body as? [String: Any],
              let type = body["type"] as? String else {
            return
        }
        switch type {
        case "ready":
            isReady = true
            let cfg = getSettings()
            let fontJS = ["autograph", "whisper", "cursive", "apple"].contains(cfg.fontStyle) ? cfg.fontStyle : "autograph"
            let nameJS = encodeJSONString(cfg.name)
            webView.evaluateJavaScript("window.__codexSplash && window.__codexSplash.prefetch({ name: \(nameJS), fontStyle: '\(fontJS)' });", completionHandler: nil)
            if pendingPlay {
                playOnMain()
            }
        case "frameReady":
            revealOnMain(for: playSeq)
        case "finished":
            hideOnMain()
        default:
            break
        }
    }
}

// MARK: - Menu-Bar Application Delegate

final class AppDelegate: NSObject, NSApplicationDelegate {
    private var settings = SplashSettings.load()
    private var statusItem: NSStatusItem!
    private var overlay: SplashOverlayController!

    private var suppressUntil = Date.distantPast
    private var lastAutoTrigger = Date.distantPast
    private var codexAwaySince: Date? = Date().addingTimeInterval(-15)
    private var codexHadVisibleWindow = false
    private var isPreviewOnly = false
    private var focusCodexOnFinish = false

    private var itemEditName: NSMenuItem!
    private var itemFontAutograph: NSMenuItem!
    private var itemFontWhisper: NSMenuItem!
    private var itemFontCursive: NSMenuItem!
    private var itemFontApple: NSMenuItem!
    private var itemCodexMascot: NSMenuItem!
    private var itemCloudMascot: NSMenuItem!
    private var itemFastMode: NSMenuItem!
    private var itemTriggerOnFocus: NSMenuItem!
    private var itemAutoStart: NSMenuItem!

    func applicationDidFinishLaunching(_ notification: Notification) {
        let args = CommandLine.arguments
        let isBackground = args.contains("--background")
        isPreviewOnly = args.contains("--preview")

        if let idx = args.firstIndex(of: "--mascot"), idx + 1 < args.count {
            let v = args[idx + 1]
            if v == "codex" || v == "cloud" { settings.mascot = v }
        }
        if let idx = args.firstIndex(of: "--name"), idx + 1 < args.count {
            settings.name = SplashSettings.sanitizeName(args[idx + 1])
        }
        if let idx = args.firstIndex(of: "--font"), idx + 1 < args.count {
            let f = args[idx + 1]
            if ["autograph", "whisper", "cursive", "apple"].contains(f) { settings.fontStyle = f }
        }
        if args.contains("--fast") {
            settings.fastMode = true
        }

        overlay = SplashOverlayController(
            getSettings: { [weak self] in self?.settings ?? SplashSettings() },
            onFinished: { [weak self] in
                guard let self = self else { return }
                self.suppressUntil = Date().addingTimeInterval(4.0)
                if self.focusCodexOnFinish {
                    self.focusCodexOnFinish = false
                    self.activateRunningCodex()
                }
                if self.isPreviewOnly {
                    NSApp.terminate(nil)
                }
            }
        )

        if !isPreviewOnly {
            if let bid = Bundle.main.bundleIdentifier {
                let selfPID = ProcessInfo.processInfo.processIdentifier
                let others = NSRunningApplication.runningApplications(withBundleIdentifier: bid)
                    .filter { $0.processIdentifier != selfPID && !$0.isTerminated }
                if !others.isEmpty {
                    NSApp.terminate(nil)
                    return
                }
            }
            codexHadVisibleWindow = hasVisibleCodexWindow()
            setupStatusItem()
            observeCodexLifecycle()
        }

        if isPreviewOnly {
            overlay.play()
        } else if args.contains("--launch") {
            launchCodexWithSplash()
        } else if !isBackground {
            overlay.play()
        }
    }

    private func setupStatusItem() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        if let button = statusItem.button {
            if let img = NSImage(systemSymbolName: "cloud.fill", accessibilityDescription: "Hello Codex") {
                img.isTemplate = true
                button.image = img
            } else {
                button.title = "☁️"
            }
            button.toolTip = "\(settings.formattedGreeting) — Codex 启动动画助手"
        }

        let menu = NSMenu()

        let openItem = NSMenuItem(title: "打开 Codex（带开屏动画）", action: #selector(onOpenCodex), keyEquivalent: "o")
        openItem.target = self
        menu.addItem(openItem)

        let previewItem = NSMenuItem(title: "重新预览动画", action: #selector(onPreview), keyEquivalent: "p")
        previewItem.target = self
        menu.addItem(previewItem)

        itemEditName = NSMenuItem(title: "自定义名称...", action: #selector(onEditName), keyEquivalent: "e")
        itemEditName.target = self
        menu.addItem(itemEditName)

        menu.addItem(.separator())

        itemFontAutograph = NSMenuItem(title: "字体：流光斜体手写（推荐）", action: #selector(onSelectFontAutograph), keyEquivalent: "")
        itemFontAutograph.target = self
        menu.addItem(itemFontAutograph)

        itemFontWhisper = NSMenuItem(title: "字体：优雅钢笔签名（龙藏）", action: #selector(onSelectFontWhisper), keyEquivalent: "")
        itemFontWhisper.target = self
        menu.addItem(itemFontWhisper)

        itemFontCursive = NSMenuItem(title: "字体：飘逸草书签名（毛草）", action: #selector(onSelectFontCursive), keyEquivalent: "")
        itemFontCursive.target = self
        menu.addItem(itemFontCursive)

        itemFontApple = NSMenuItem(title: "字体：苹果极细体", action: #selector(onSelectFontApple), keyEquivalent: "")
        itemFontApple.target = self
        menu.addItem(itemFontApple)

        menu.addItem(.separator())

        itemCodexMascot = NSMenuItem(title: "图案：Codex 3D 徽标", action: #selector(onSelectCodexMascot), keyEquivalent: "")
        itemCodexMascot.target = self
        menu.addItem(itemCodexMascot)

        itemCloudMascot = NSMenuItem(title: "图案：3D 透明小云朵", action: #selector(onSelectCloudMascot), keyEquivalent: "")
        itemCloudMascot.target = self
        menu.addItem(itemCloudMascot)

        menu.addItem(.separator())

        itemFastMode = NSMenuItem(title: "快速播放模式", action: #selector(onToggleFastMode), keyEquivalent: "")
        itemFastMode.target = self
        menu.addItem(itemFastMode)

        itemTriggerOnFocus = NSMenuItem(title: "切回 Codex 前台时也触发", action: #selector(onToggleTriggerOnFocus), keyEquivalent: "")
        itemTriggerOnFocus.target = self
        menu.addItem(itemTriggerOnFocus)

        itemAutoStart = NSMenuItem(title: "随 Mac 登录启动", action: #selector(onToggleAutoStart), keyEquivalent: "")
        itemAutoStart.target = self
        menu.addItem(itemAutoStart)

        menu.addItem(.separator())

        let quitItem = NSMenuItem(title: "退出", action: #selector(onQuit), keyEquivalent: "q")
        quitItem.target = self
        menu.addItem(quitItem)

        statusItem.menu = menu
        refreshMenuStates()
    }

    private func refreshMenuStates() {
        let nameLabel = settings.name.isEmpty ? "仅 hello！" : settings.name
        itemEditName?.title = "自定义名称（当前：\(nameLabel)）..."
        itemFontAutograph?.state = (settings.fontStyle == "autograph") ? .on : .off
        itemFontWhisper?.state = (settings.fontStyle == "whisper") ? .on : .off
        itemFontCursive?.state = (settings.fontStyle == "cursive") ? .on : .off
        itemFontApple?.state = (settings.fontStyle == "apple") ? .on : .off
        itemCodexMascot?.state = (settings.mascot == "codex") ? .on : .off
        itemCloudMascot?.state = (settings.mascot == "cloud") ? .on : .off
        itemFastMode?.state = settings.fastMode ? .on : .off
        itemTriggerOnFocus?.state = settings.triggerOnFocus ? .on : .off
        itemAutoStart?.state = LaunchAgentManager.isEnabled ? .on : .off
        statusItem?.button?.toolTip = "\(settings.formattedGreeting) — Codex 启动动画助手"
    }

    private func observeCodexLifecycle() {
        let nc = NSWorkspace.shared.notificationCenter
        nc.addObserver(
            self,
            selector: #selector(onWorkspaceAppLaunched(_:)),
            name: NSWorkspace.didLaunchApplicationNotification,
            object: nil
        )
        nc.addObserver(
            self,
            selector: #selector(onWorkspaceAppLaunched(_:)),
            name: NSWorkspace.didUnhideApplicationNotification,
            object: nil
        )
        nc.addObserver(
            self,
            selector: #selector(onWorkspaceAppActivated(_:)),
            name: NSWorkspace.didActivateApplicationNotification,
            object: nil
        )
        nc.addObserver(
            self,
            selector: #selector(onWorkspaceAppDeactivated(_:)),
            name: NSWorkspace.didDeactivateApplicationNotification,
            object: nil
        )
        nc.addObserver(
            self,
            selector: #selector(onWorkspaceAppTerminated(_:)),
            name: NSWorkspace.didTerminateApplicationNotification,
            object: nil
        )
    }

    // Find the main layer-0 window bounds in AppKit screen coordinates without reading kCGWindowName
    // (no Screen Recording TCC needed). Filters out small tray popovers / quick bars (< 720x520).
    private func findMainWindowFrame(for pid: pid_t) -> NSRect? {
        let opts: CGWindowListOption = [.optionOnScreenOnly, .excludeDesktopElements]
        guard let list = CGWindowListCopyWindowInfo(opts, kCGNullWindowID) as? [[String: Any]],
              let primaryHeight = NSScreen.screens.first?.frame.height else {
            return nil
        }
        var bestRect: NSRect?
        var bestArea: CGFloat = 0
        for info in list {
            guard (info[kCGWindowOwnerPID as String] as? Int32) == pid,
                  (info[kCGWindowLayer as String] as? Int) == 0,
                  let bounds = info[kCGWindowBounds as String] as? [String: Any],
                  let qx = bounds["X"] as? Double,
                  let qy = bounds["Y"] as? Double,
                  let qw = bounds["Width"] as? Double,
                  let qh = bounds["Height"] as? Double,
                  qw >= 720, qh >= 520 else {
                continue
            }
            let area = CGFloat(qw * qh)
            if area > bestArea {
                bestArea = area
                let appY = primaryHeight - CGFloat(qy + qh)
                bestRect = NSRect(x: CGFloat(qx), y: appY, width: CGFloat(qw), height: CGFloat(qh))
            }
        }
        return bestRect
    }

    private func findCodexMainWindowFrame() -> NSRect? {
        for app in NSWorkspace.shared.runningApplications where isCodexApp(app) {
            if let rect = findMainWindowFrame(for: app.processIdentifier) {
                return rect
            }
        }
        return nil
    }

    private func hasVisibleWindow(for pid: pid_t) -> Bool {
        return findMainWindowFrame(for: pid) != nil
    }

    private func hasVisibleCodexWindow() -> Bool {
        return findCodexMainWindowFrame() != nil
    }

    private func isCodexApp(_ app: NSRunningApplication) -> Bool {
        if let bid = app.bundleIdentifier?.lowercased() {
            if settings.targetBundleIds.contains(where: { $0.lowercased() == bid }) {
                return true
            }
            if bid.contains("openai") && bid.contains("codex") {
                return true
            }
        }
        if let name = app.localizedName?.lowercased() {
            if settings.targetAppNames.contains(where: { $0.lowercased() == name }) {
                return true
            }
        }
        return false
    }

    private func triggerSplashIfAllowed(targetRect: NSRect? = nil) {
        guard !overlay.isActive else { return }
        let now = Date()
        guard now >= suppressUntil, now.timeIntervalSince(lastAutoTrigger) >= 4.0 else {
            return
        }
        lastAutoTrigger = now
        focusCodexOnFinish = true
        overlay.play(targetRect: targetRect ?? findCodexMainWindowFrame())
    }

    private func triggerWhenMainWindowAppears(pid: pid_t, remainingAttempts: Int) {
        if let rect = findMainWindowFrame(for: pid) {
            codexHadVisibleWindow = true
            triggerSplashIfAllowed(targetRect: rect)
            return
        }
        if remainingAttempts <= 0 {
            triggerSplashIfAllowed(targetRect: nil)
            return
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.06) { [weak self] in
            self?.triggerWhenMainWindowAppears(pid: pid, remainingAttempts: remainingAttempts - 1)
        }
    }

    @objc private func onWorkspaceAppLaunched(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              isCodexApp(running) else {
            return
        }
        codexAwaySince = nil
        codexHadVisibleWindow = true
        triggerWhenMainWindowAppears(pid: running.processIdentifier, remainingAttempts: 6)
    }

    @objc private func onWorkspaceAppActivated(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              isCodexApp(running) else {
            return
        }
        let away = codexAwaySince
        codexAwaySince = nil
        let hadWindow = codexHadVisibleWindow
        let pid = running.processIdentifier

        if !hadWindow {
            // Handle macOS Dock reopen after closing the last Codex window with red X (process stayed alive).
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.12) { [weak self] in
                guard let self = self else { return }
                if let rect = self.findMainWindowFrame(for: pid) {
                    self.codexHadVisibleWindow = true
                    self.triggerSplashIfAllowed(targetRect: rect)
                }
            }
            return
        }

        let currentRect = findMainWindowFrame(for: pid)
        codexHadVisibleWindow = (currentRect != nil)
        if settings.triggerOnFocus, let since = away, Date().timeIntervalSince(since) >= 8.0 {
            triggerSplashIfAllowed(targetRect: currentRect)
        }
    }

    @objc private func onWorkspaceAppDeactivated(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              isCodexApp(running) else {
            return
        }
        codexAwaySince = Date()
        codexHadVisibleWindow = hasVisibleWindow(for: running.processIdentifier)
    }

    @objc private func onWorkspaceAppTerminated(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              isCodexApp(running) else {
            return
        }
        codexHadVisibleWindow = false
        codexAwaySince = Date()
    }

    private func resolveCodexAppURL() -> URL? {
        for bid in settings.targetBundleIds {
            if let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: bid) {
                return url
            }
        }
        let candidates = [
            "/Applications/Codex.app",
            "\(NSHomeDirectory())/Applications/Codex.app"
        ]
        for path in candidates where FileManager.default.fileExists(atPath: path) {
            return URL(fileURLWithPath: path)
        }
        return nil
    }

    private func activateRunningCodex() {
        for app in NSWorkspace.shared.runningApplications where isCodexApp(app) {
            if #available(macOS 14.0, *) {
                app.activate()
            } else {
                app.activate(options: [.activateIgnoringOtherApps])
            }
            return
        }
    }

    private func launchCodexWithSplash() {
        suppressUntil = Date().addingTimeInterval(8.0)
        focusCodexOnFinish = true
        overlay.play(targetRect: findCodexMainWindowFrame())

        if let appURL = resolveCodexAppURL() {
            let config = NSWorkspace.OpenConfiguration()
            config.activates = true
            NSWorkspace.shared.openApplication(at: appURL, configuration: config, completionHandler: nil)
        } else {
            activateRunningCodex()
        }
    }

    // MARK: - Menu Actions

    @objc private func onOpenCodex() {
        launchCodexWithSplash()
    }

    @objc private func onPreview() {
        suppressUntil = Date().addingTimeInterval(7.0)
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onEditName() {
        suppressUntil = Date().addingTimeInterval(30.0)
        if #available(macOS 14.0, *) {
            NSApp.activate()
        } else {
            NSApp.activate(ignoringOtherApps: true)
        }

        let alert = NSAlert()
        alert.messageText = "自定义开屏名称"
        alert.informativeText = "输入你的昵称或专属文案（支持中文、英文，留空则显示 hello！），保存后立即预览。"
        alert.addButton(withTitle: "保存并预览")
        alert.addButton(withTitle: "取消")

        let input = NSTextField(frame: NSRect(x: 0, y: 0, width: 260, height: 24))
        input.stringValue = settings.name
        input.placeholderString = "例如：codex、yuan、星河、你的名字"
        alert.accessoryView = input
        alert.window.initialFirstResponder = input

        if alert.runModal() == .alertFirstButtonReturn {
            settings.name = SplashSettings.sanitizeName(input.stringValue)
            settings.save()
            refreshMenuStates()
            suppressUntil = Date().addingTimeInterval(7.0)
            focusCodexOnFinish = false
            overlay.play()
        } else {
            suppressUntil = Date().addingTimeInterval(2.0)
        }
    }

    @objc private func onSelectFontAutograph() {
        settings.fontStyle = "autograph"
        settings.save()
        refreshMenuStates()
        suppressUntil = Date().addingTimeInterval(7.0)
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onSelectFontWhisper() {
        settings.fontStyle = "whisper"
        settings.save()
        refreshMenuStates()
        suppressUntil = Date().addingTimeInterval(7.0)
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onSelectFontCursive() {
        settings.fontStyle = "cursive"
        settings.save()
        refreshMenuStates()
        suppressUntil = Date().addingTimeInterval(7.0)
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onSelectFontApple() {
        settings.fontStyle = "apple"
        settings.save()
        refreshMenuStates()
        suppressUntil = Date().addingTimeInterval(7.0)
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onSelectCodexMascot() {
        settings.mascot = "codex"
        settings.save()
        refreshMenuStates()
        suppressUntil = Date().addingTimeInterval(7.0)
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onSelectCloudMascot() {
        settings.mascot = "cloud"
        settings.save()
        refreshMenuStates()
        suppressUntil = Date().addingTimeInterval(7.0)
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onToggleFastMode() {
        settings.fastMode.toggle()
        settings.save()
        refreshMenuStates()
    }

    @objc private func onToggleTriggerOnFocus() {
        settings.triggerOnFocus.toggle()
        settings.save()
        refreshMenuStates()
    }

    @objc private func onToggleAutoStart() {
        let next = !LaunchAgentManager.isEnabled
        LaunchAgentManager.setEnabled(next)
        refreshMenuStates()
    }

    @objc private func onQuit() {
        NSApp.terminate(nil)
    }
}

// MARK: - Main Entrypoint

let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let delegate = AppDelegate()
app.delegate = delegate
app.run()
