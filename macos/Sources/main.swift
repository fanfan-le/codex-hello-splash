import Cocoa
import WebKit

// MARK: - Persistent Settings

struct SplashSettings: Codable {
    var mascot: String = "codex"   // "codex" or "cloud"
    var fastMode: Bool = false
    var targetBundleIds: [String] = ["com.openai.codex"]
    var targetAppNames: [String] = ["Codex"]

    private static var fileURL: URL {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        return appSupport
            .appendingPathComponent("HelloHuahaiCodex", isDirectory: true)
            .appendingPathComponent("settings.json")
    }

    static func load() -> SplashSettings {
        guard let data = try? Data(contentsOf: fileURL),
              let decoded = try? JSONDecoder().decode(SplashSettings.self, from: data) else {
            return SplashSettings()
        }
        var cfg = decoded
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
    private static let label = "com.huahai.codex-splash"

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
}

final class SplashOverlayController: NSObject, WKScriptMessageHandler {
    private let panel: SplashPanel
    private let webView: WKWebView
    private var isReady = false
    private var pendingPlay = false
    private var isActive = false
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

        loadSplashDocument()
    }

    private func loadSplashDocument() {
        if let resURL = Bundle.main.url(forResource: "splash", withExtension: "html") {
            webView.loadFileURL(resURL, allowingReadAccessTo: resURL.deletingLastPathComponent())
            return
        }
        // Fallback when running unbundled during local development
        let cwdURL = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
            .appendingPathComponent("assets/splash.html")
        if FileManager.default.fileExists(atPath: cwdURL.path) {
            webView.loadFileURL(cwdURL, allowingReadAccessTo: cwdURL.deletingLastPathComponent())
        }
    }

    func play() {
        DispatchQueue.main.async { [weak self] in
            self?.playOnMain()
        }
    }

    private func playOnMain() {
        guard isReady else {
            pendingPlay = true
            return
        }
        pendingPlay = false
        isActive = true

        let screen = targetScreen()
        let frame = computeCardFrame(on: screen)
        panel.setFrame(frame, display: true)
        webView.frame = NSRect(origin: .zero, size: frame.size)
        panel.orderFrontRegardless()

        let cfg = getSettings()
        let fastJS = cfg.fastMode ? "true" : "false"
        let mascotJS = cfg.mascot == "cloud" ? "cloud" : "codex"
        let js = "window.__codexSplash && window.__codexSplash.play({ mascot: '\(mascotJS)', fastMode: \(fastJS) });"
        webView.evaluateJavaScript(js, completionHandler: nil)

        failsafeWorkItem?.cancel()
        let item = DispatchWorkItem { [weak self] in
            self?.hideOnMain()
        }
        failsafeWorkItem = item
        DispatchQueue.main.asyncAfter(deadline: .now() + 9.5, execute: item)
    }

    private func hideOnMain() {
        failsafeWorkItem?.cancel()
        failsafeWorkItem = nil
        guard isActive else { return }
        isActive = false
        panel.orderOut(nil)
        onFinished()
    }

    private func targetScreen() -> NSScreen {
        let mouse = NSEvent.mouseLocation
        for screen in NSScreen.screens where screen.frame.contains(mouse) {
            return screen
        }
        return NSScreen.main ?? NSScreen.screens.first!
    }

    private func computeCardFrame(on screen: NSScreen) -> NSRect {
        let vis = screen.visibleFrame
        let pad: CGFloat = 26
        let cardW = min(max(vis.width * 0.76, 760), 1160)
        let cardH = min(max(vis.height * 0.78, 480), 740)
        let totalW = min(cardW + pad * 2, vis.width)
        let totalH = min(cardH + pad * 2, vis.height)
        let x = vis.origin.x + (vis.width - totalW) * 0.5
        let y = vis.origin.y + (vis.height - totalH) * 0.5
        return NSRect(x: x.rounded(), y: y.rounded(), width: totalW.rounded(), height: totalH.rounded())
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        guard let body = message.body as? [String: Any],
              let type = body["type"] as? String else {
            return
        }
        switch type {
        case "ready":
            isReady = true
            if pendingPlay {
                playOnMain()
            }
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
    private var isPreviewOnly = false
    private var focusCodexOnFinish = false

    private var itemCodexMascot: NSMenuItem!
    private var itemCloudMascot: NSMenuItem!
    private var itemFastMode: NSMenuItem!
    private var itemAutoStart: NSMenuItem!

    func applicationDidFinishLaunching(_ notification: Notification) {
        let args = CommandLine.arguments
        let isBackground = args.contains("--background")
        isPreviewOnly = args.contains("--preview")

        if let idx = args.firstIndex(of: "--mascot"), idx + 1 < args.count {
            let v = args[idx + 1]
            if v == "codex" || v == "cloud" { settings.mascot = v }
        }
        if args.contains("--fast") {
            settings.fastMode = true
        }

        overlay = SplashOverlayController(
            getSettings: { [weak self] in self?.settings ?? SplashSettings() },
            onFinished: { [weak self] in
                guard let self = self else { return }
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
            setupStatusItem()
            observeCodexLaunch()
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
            if let img = NSImage(systemSymbolName: "cloud.fill", accessibilityDescription: "hello 花海！") {
                img.isTemplate = true
                button.image = img
            } else {
                button.title = "☁️"
            }
            button.toolTip = "hello 花海！ — Codex 启动动画助手"
        }

        let menu = NSMenu()

        let openItem = NSMenuItem(title: "打开 Codex（带开屏动画）", action: #selector(onOpenCodex), keyEquivalent: "o")
        openItem.target = self
        menu.addItem(openItem)

        let previewItem = NSMenuItem(title: "重新预览动画", action: #selector(onPreview), keyEquivalent: "p")
        previewItem.target = self
        menu.addItem(previewItem)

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
        itemCodexMascot?.state = (settings.mascot == "codex") ? .on : .off
        itemCloudMascot?.state = (settings.mascot == "cloud") ? .on : .off
        itemFastMode?.state = settings.fastMode ? .on : .off
        itemAutoStart?.state = LaunchAgentManager.isEnabled ? .on : .off
    }

    private func observeCodexLaunch() {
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

    @objc private func onWorkspaceAppLaunched(_ note: Notification) {
        guard let running = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
              isCodexApp(running) else {
            return
        }
        let now = Date()
        guard now >= suppressUntil, now.timeIntervalSince(lastAutoTrigger) >= 5.0 else {
            return
        }
        lastAutoTrigger = now
        focusCodexOnFinish = true
        overlay.play()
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
        suppressUntil = Date().addingTimeInterval(7.0)
        focusCodexOnFinish = true
        overlay.play()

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
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onSelectCodexMascot() {
        settings.mascot = "codex"
        settings.save()
        refreshMenuStates()
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onSelectCloudMascot() {
        settings.mascot = "cloud"
        settings.save()
        refreshMenuStates()
        focusCodexOnFinish = false
        overlay.play()
    }

    @objc private func onToggleFastMode() {
        settings.fastMode.toggle()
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
