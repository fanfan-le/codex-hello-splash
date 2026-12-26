import Cocoa
import WebKit

// MARK: - Lightweight File Logger (mirrors Windows helper.log)

enum HelperLog {
    private static let queue = DispatchQueue(label: "com.codex.hello-splash.log")
    private static var fileHandle: FileHandle?
    private static let formatter: DateFormatter = {
        let f = DateFormatter()
        f.dateFormat = "HH:mm:ss.SSS"
        return f
    }()

    static func setup() {
        queue.sync {
            guard let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first else { return }
            let dir = appSupport.appendingPathComponent("HelloCodexSplash", isDirectory: true)
            let url = dir.appendingPathComponent("helper.log")
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            FileManager.default.createFile(atPath: url.path, contents: nil, attributes: nil)
            fileHandle = try? FileHandle(forWritingTo: url)
        }
    }

    static func write(_ msg: String) {
        let ts = formatter.string(from: Date())
        let line = "\(ts) \(msg)\n"
        queue.async {
            if let data = line.data(using: .utf8) {
                fileHandle?.write(data)
            }
        }
    }
}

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

final class SplashOverlayController: NSObject, WKScriptMessageHandler, WKNavigationDelegate {
    private let panel: SplashPanel
    private let webView: WKWebView
    private var isReady = false
    private var pendingPlay = false
    private var pendingTargetRect: NSRect?
    private var dynamicTracker: (() -> NSRect?)?
    private var startupProbe: (() -> CodexStartup?)?
    private var startupTask: Task<Void, Never>?
    private var trackingTimer: Timer?
    private var lastAppliedFrame: NSRect = .zero
    private var lastFitWindow = false
    private var lastCornerRadius: CGFloat = 0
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
        // Stay reliably above normal (0) and standard floating (3) windows, while remaining below menu bar (25).
        panel.level = NSWindow.Level(rawValue: Int(CGWindowLevelForKey(.floatingWindow)) + 1)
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
        webView.navigationDelegate = self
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

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        HelperLog.write("WebContent process terminated; reloading splash.html")
        isReady = false
        if isActive {
            hideOnMain()
        }
        loadSplashDocument()
    }

    func play(targetRect: NSRect? = nil, dynamicTracker: (() -> NSRect?)? = nil,
              startupProbe: (() -> CodexStartup?)? = nil) {
        let run = { [weak self] in
            guard let self = self else { return }
            self.pendingTargetRect = targetRect
            self.dynamicTracker = dynamicTracker
            self.startupProbe = startupProbe
            self.playOnMain()
        }
        if Thread.isMainThread {
            run()
        } else {
            DispatchQueue.main.async(execute: run)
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
            isActive = true
            return
        }
        let liveRect = dynamicTracker?() ?? pendingTargetRect
        guard let layout = computeBounds(targetRect: liveRect) else {
            isActive = false
            return
        }
        pendingPlay = false
        isActive = true
        playSeq &+= 1
        let currentSeq = playSeq

        let frame = layout.frame
        let fitJS = layout.fitWindow ? "true" : "false"
        let radiusJS = Int(layout.cornerRadius.rounded())
        lastAppliedFrame = frame
        lastFitWindow = layout.fitWindow
        lastCornerRadius = layout.cornerRadius
        panel.setFrame(frame, display: false)
        webView.frame = NSRect(origin: .zero, size: frame.size)
        applyNativeCornerMask(fitWindow: layout.fitWindow, cornerRadius: layout.cornerRadius)
        HelperLog.write("playOnMain seq=\(currentSeq) frame=\(frame) fitWindow=\(layout.fitWindow) radius=\(radiusJS)")

        let cfg = getSettings()
        let fastJS = cfg.fastMode ? "true" : "false"
        let mascotJS = cfg.mascot == "cloud" ? "cloud" : "codex"
        let fontJS = ["autograph", "whisper", "cursive", "apple"].contains(cfg.fontStyle) ? cfg.fontStyle : "autograph"
        let nameJS = encodeJSONString(cfg.name)
        let hold = startupProbe != nil
        let js = "window.__codexSplash && window.__codexSplash.play({ holdForApp: \(hold), mascot: '\(mascotJS)', fastMode: \(fastJS), name: \(nameJS), fontStyle: '\(fontJS)', fitWindow: \(fitJS), cornerRadius: \(radiusJS) });"
        webView.evaluateJavaScript(js, completionHandler: nil)

        startDynamicTrackingIfNeeded()
        startupTask?.cancel()
        if let probe = startupProbe {
            HelperLog.write("waiting for Codex startup")
            startupTask = Task { @MainActor [weak self] in
                let root = FileManager.default.homeDirectoryForCurrentUser
                    .appendingPathComponent("Library/Logs/com.openai.codex")
                try? await Task.sleep(nanoseconds: 2_000_000_000)
                while !Task.isCancelled {
                    if let startup = probe() {
                        let ready = await Task.detached(priority: .utility) { startup.ready(in: root) }.value
                        guard !Task.isCancelled, self?.playSeq == currentSeq else { return }
                        if ready {
                            HelperLog.write("Codex app_start complete; releasing splash")
                            _ = try? await self?.webView.evaluateJavaScript("window.__codexSplash.releaseApp()")
                            return
                        }
                    }
                    try? await Task.sleep(nanoseconds: 250_000_000)
                }
            }
        }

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
        DispatchQueue.main.asyncAfter(deadline: .now() + (hold ? 21 : 9.5), execute: item)
    }

    private func startDynamicTrackingIfNeeded() {
        stopDynamicTracking()
        guard dynamicTracker != nil else { return }
        let timer = Timer(timeInterval: 0.033, repeats: true) { [weak self] _ in
            self?.syncDynamicFrameOnMain(orderFront: true)
        }
        RunLoop.main.add(timer, forMode: .common)
        trackingTimer = timer
    }

    private func stopDynamicTracking() {
        trackingTimer?.invalidate()
        trackingTimer = nil
    }

    private func syncDynamicFrameOnMain(orderFront: Bool) {
        guard isActive, let liveRect = dynamicTracker?(),
              let layout = computeBounds(targetRect: liveRect) else {
            return
        }
        let frameChanged =
            abs(layout.frame.origin.x - lastAppliedFrame.origin.x) >= 0.5 ||
            abs(layout.frame.origin.y - lastAppliedFrame.origin.y) >= 0.5 ||
            abs(layout.frame.width - lastAppliedFrame.width) >= 0.5 ||
            abs(layout.frame.height - lastAppliedFrame.height) >= 0.5
        let fitChanged = (layout.fitWindow != lastFitWindow) || abs(layout.cornerRadius - lastCornerRadius) >= 0.5

        if frameChanged {
            lastAppliedFrame = layout.frame
            panel.setFrame(layout.frame, display: true)
            webView.frame = NSRect(origin: .zero, size: layout.frame.size)
        }
        if fitChanged {
            lastFitWindow = layout.fitWindow
            lastCornerRadius = layout.cornerRadius
            applyNativeCornerMask(fitWindow: layout.fitWindow, cornerRadius: layout.cornerRadius)
            let fitJS = layout.fitWindow ? "true" : "false"
            let radiusJS = Int(layout.cornerRadius.rounded())
            webView.evaluateJavaScript("window.__codexSplash && window.__codexSplash.setFitWindow(\(fitJS), \(radiusJS));", completionHandler: nil)
        }
        if orderFront && revealedForSeq == playSeq && (frameChanged || fitChanged) {
            panel.orderFrontRegardless()
        }
    }

    private func revealOnMain(for seq: UInt64) {
        revealFallbackWorkItem?.cancel()
        revealFallbackWorkItem = nil
        guard isActive, seq == playSeq, revealedForSeq != seq else { return }
        // Re-sync right before reveal so we cover Codex's latest geometry from frame 0.
        syncDynamicFrameOnMain(orderFront: false)
        revealedForSeq = seq
        panel.orderFrontRegardless()
        panel.makeKey()
        HelperLog.write("revealOnMain seq=\(seq) isVisible=\(panel.isVisible) frame=\(panel.frame)")
    }

    private func hideOnMain() {
        stopDynamicTracking()
        startupTask?.cancel()
        startupTask = nil
        startupProbe = nil
        dynamicTracker = nil
        revealFallbackWorkItem?.cancel()
        revealFallbackWorkItem = nil
        failsafeWorkItem?.cancel()
        failsafeWorkItem = nil
        guard isActive else { return }
        isActive = false
        panel.orderOut(nil)
        HelperLog.write("hideOnMain")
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

    // macOS 26+ (Tahoe/Liquid Glass) uses 16pt continuous window corners; macOS 13-15 uses 10pt.
    private static var nativeWindowCornerRadius: CGFloat {
        let major = ProcessInfo.processInfo.operatingSystemVersion.majorVersion
        return major >= 26 ? 16.0 : 10.0
    }

    // Clip WKWebView's backing CALayer with Apple's native continuous squircle so GPU-composited
    // <canvas> corners never bleed outside rounded macOS app windows.
    private func applyNativeCornerMask(fitWindow: Bool, cornerRadius: CGFloat) {
        webView.wantsLayer = true
        if fitWindow && cornerRadius > 0 {
            webView.layer?.cornerCurve = .continuous
            webView.layer?.cornerRadius = cornerRadius
            webView.layer?.masksToBounds = true
        } else {
            webView.layer?.cornerRadius = 0
            webView.layer?.masksToBounds = false
        }
    }

    private func computeBounds(targetRect: NSRect?) -> (frame: NSRect, fitWindow: Bool, cornerRadius: CGFloat)? {
        // When overlaying a real Codex main window, match its exact bounds edge-to-edge (matching Windows).
        if let target = targetRect, target.width >= 500, target.height >= 350 {
            guard let screen = screenContaining(target) else { return nil }
            let isFullScreen = target.width >= screen.frame.width - 4 && target.height >= screen.frame.height - 4
            let limit = isFullScreen ? screen.frame : screen.visibleFrame
            let clamped = target.intersection(limit)
            if !clamped.isNull, clamped.width >= 500, clamped.height >= 350 {
                let radius: CGFloat = isFullScreen ? 0.0 : Self.nativeWindowCornerRadius
                return (clamped.integral, true, radius)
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
        return (NSRect(x: x.rounded(), y: y.rounded(), width: totalW.rounded(), height: totalH.rounded()), false, 0.0)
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
    private var codexPIDs = Set<pid_t>()
    private var pendingStartup: CodexStartup?
    private var presenceTracker = CodexPresenceTracker()
    private var pollTimer: Timer?
    private var fastPollUntil = Date.distantPast
    private var currentPollInterval: TimeInterval = 0
    private var appNapActivity: NSObjectProtocol?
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
                let minSuppress = Date().addingTimeInterval(4.0)
                if minSuppress > self.suppressUntil {
                    self.suppressUntil = minSuppress
                }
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
            HelperLog.setup()
            // Prevent macOS App Nap from coalescing/pausing our watcher timer and pre-warmed WKWebView.
            appNapActivity = ProcessInfo.processInfo.beginActivity(
                options: .userInitiatedAllowingIdleSystemSleep,
                reason: "Monitor Codex launch for Hello Codex splash overlay"
            )
            refreshCodexPIDs()
            let initState = findCodexWindowState()
            presenceTracker = CodexPresenceTracker(initialWindow: initState)
            HelperLog.write("started pid=\(ProcessInfo.processInfo.processIdentifier) codexPIDs=\(Array(codexPIDs)) initVisible=\(initState != nil)")
            setupStatusItem()
            observeCodexLifecycle()
            schedulePollTimer(interval: 0.2)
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

    private func refreshCodexPIDs() {
        codexPIDs = Set(
            NSWorkspace.shared.runningApplications
                .filter { isCodexApp($0) }
                .map { $0.processIdentifier }
        )
    }

    // Query Codex on-screen layer-0 main windows without reading kCGWindowName (no Screen Recording TCC needed).
    // Uses .optionOnScreenOnly so windows hidden via orderOut(nil) on red-X close are properly treated as absent.
    // Reads cached codexPIDs (updated on workspace notifications) to keep idle CPU near 0%.
    private func findCodexWindowState() -> CodexWindow? {
        guard !codexPIDs.isEmpty,
              let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]],
              let primaryHeight = NSScreen.screens.first?.frame.height else {
            return nil
        }

        var bestWindow: CodexWindow?
        var bestVisibleArea: CGFloat = 0

        for info in list {
            guard let pid = info[kCGWindowOwnerPID as String] as? Int32,
                  codexPIDs.contains(pid),
                  let id = info[kCGWindowNumber as String] as? UInt32,
                  (info[kCGWindowLayer as String] as? Int) == 0,
                  (info[kCGWindowAlpha as String] as? Double ?? 1.0) > 0.01,
                  let bounds = info[kCGWindowBounds as String] as? [String: Any],
                  let qx = bounds["X"] as? Double,
                  let qy = bounds["Y"] as? Double,
                  let qw = bounds["Width"] as? Double,
                  let qh = bounds["Height"] as? Double,
                  qw >= 500, qh >= 350 else {
                continue
            }

            let area = CGFloat(qw * qh)
            if area > bestVisibleArea {
                bestVisibleArea = area
                let appY = primaryHeight - CGFloat(qy + qh)
                bestWindow = CodexWindow(id: id, rect: NSRect(x: CGFloat(qx), y: appY, width: CGFloat(qw), height: CGFloat(qh)))
            }
        }
        return bestWindow
    }

    private func isCodexApp(_ app: NSRunningApplication) -> Bool {
        // Ignore background/XPC/Electron helper processes so only the real GUI app triggers.
        guard app.activationPolicy == .regular else { return false }
        if let bid = app.bundleIdentifier?.lowercased() {
            if settings.targetBundleIds.contains(where: { $0.lowercased() == bid }) {
                return true
            }
            // Only infer related variants when the default target is enabled.
            if settings.targetBundleIds.contains(where: { $0.lowercased() == "com.openai.codex" }),
               bid.hasPrefix("com.openai.codex.") {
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

    private func schedulePollTimer(interval: TimeInterval) {
        if abs(currentPollInterval - interval) < 0.005, pollTimer != nil {
            return
        }
        pollTimer?.invalidate()
        currentPollInterval = interval
        let timer = Timer(timeInterval: interval, repeats: true) { [weak self] _ in
            self?.pollCodexPresence()
        }
        RunLoop.main.add(timer, forMode: .common)
        pollTimer = timer
    }

    private func boostFastPolling(seconds: TimeInterval = 3.5) {
        let target = Date().addingTimeInterval(seconds)
        if target > fastPollUntil {
            fastPollUntil = target
        }
        schedulePollTimer(interval: 0.04)
    }

    private func pollCodexPresence() {
        let now = Date()
        if now >= fastPollUntil && currentPollInterval < 0.15 {
            schedulePollTimer(interval: 0.2)
        }

        if overlay.isActive {
            _ = presenceTracker.step(overlayBusy: true, window: nil)
            return
        }

        let state = findCodexWindowState()
        if presenceTracker.step(now: now, overlayBusy: false, window: state) {
            HelperLog.write("presenceTracker fired rect=\(String(describing: state?.rect))")
            triggerSplashIfAllowed(targetRect: state?.rect, trackCodex: true)
        }
    }

    private func registerCodex(_ app: NSRunningApplication) {
        let pid = app.processIdentifier
        guard codexPIDs.insert(pid).inserted else { return }
        // Activation can precede didLaunch and launchDate can still be nil.
        pendingStartup = CodexStartup(pid: pid, launched: app.launchDate ?? Date())
    }

    private func takeStartup() -> CodexStartup? {
        defer { pendingStartup = nil }
        guard let startup = pendingStartup, Date().timeIntervalSince(startup.launched) < 60 else { return nil }
        return startup
    }

    private func triggerSplashIfAllowed(targetRect: NSRect?, trackCodex: Bool) {
        guard !overlay.isActive else { return }
        let now = Date()
        guard now >= suppressUntil, now.timeIntervalSince(lastAutoTrigger) >= 4.0 else {
            return
        }
        lastAutoTrigger = now
        let minSuppress = now.addingTimeInterval(4.0)
        if minSuppress > suppressUntil {
            suppressUntil = minSuppress
        }
        focusCodexOnFinish = true
        let tracker: (() -> NSRect?)? = trackCodex ? { [weak self] in
            self?.findCodexWindowState()?.rect
        } : nil
        let probe = takeStartup().map { startup in { startup } }
        overlay.play(targetRect: targetRect, dynamicTracker: tracker, startupProbe: probe)
    }

    @objc private func onWorkspaceAppLaunched(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              isCodexApp(running) else {
            return
        }
        registerCodex(running)
        codexAwaySince = nil
        HelperLog.write("didLaunch/Unhide codex pid=\(running.processIdentifier) bid=\(running.bundleIdentifier ?? "nil")")
        // Fast-poll so we catch the exact frame Codex's real main window appears and cover it edge-to-edge.
        boostFastPolling(seconds: 4.5)
        pollCodexPresence()
    }

    @objc private func onWorkspaceAppActivated(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              isCodexApp(running) else {
            return
        }
        registerCodex(running)
        let away = codexAwaySince
        codexAwaySince = nil
        HelperLog.write("didActivate codex pid=\(running.processIdentifier) wasPresent=\(presenceTracker.wasPresent)")

        // Always route cold launch / Dock reopen through the single presence state machine (never double-fire!).
        if !presenceTracker.wasPresent {
            boostFastPolling(seconds: 3.5)
            pollCodexPresence()
            return
        }

        if settings.triggerOnFocus, let since = away, Date().timeIntervalSince(since) >= 8.0 {
            let state = findCodexWindowState()
            if let rect = state?.rect {
                triggerSplashIfAllowed(targetRect: rect, trackCodex: true)
            }
        }
    }

    @objc private func onWorkspaceAppDeactivated(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              isCodexApp(running) else {
            return
        }
        codexAwaySince = Date()
    }

    @objc private func onWorkspaceAppTerminated(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              codexPIDs.contains(running.processIdentifier) || isCodexApp(running) else {
            return
        }
        codexPIDs.remove(running.processIdentifier)
        if pendingStartup?.pid == running.processIdentifier { pendingStartup = nil }
        HelperLog.write("didTerminate codex pid=\(running.processIdentifier) remaining=\(Array(codexPIDs))")
        if codexPIDs.isEmpty {
            presenceTracker.markAbsentImmediately()
        }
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
        let initialRect = findCodexWindowState()?.rect
        var startup = takeStartup()
        let cold = codexPIDs.isEmpty || startup != nil
        let probe: (() -> CodexStartup?)? = cold ? { [weak self] in
            if startup == nil { startup = self?.takeStartup() }
            return startup
        } : nil
        overlay.play(targetRect: initialRect, dynamicTracker: { [weak self] in
            self?.findCodexWindowState()?.rect
        }, startupProbe: probe)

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
