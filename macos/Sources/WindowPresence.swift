import CoreGraphics
import Foundation

struct CodexWindow {
    let id: UInt32
    let rect: CGRect

    // WindowServer exposes the intermediate Dock animation frames to other processes.
    // A normal AppKit close/reopen also scales, but only by a few percent.
    func changedScale(from other: CodexWindow) -> Bool {
        abs(rect.size.width - other.rect.size.width) > other.rect.size.width * 0.12 ||
        abs(rect.size.height - other.rect.size.height) > other.rect.size.height * 0.12
    }
}

struct CodexPresenceTracker {
    private(set) var wasPresent: Bool
    private var lastWindow: CodexWindow?
    private var lastScaleChange = Date.distantPast
    private var absentSince: Date?
    private var wasBusy = false

    init(initialWindow: CodexWindow? = nil) {
        lastWindow = initialWindow
        wasPresent = initialWindow != nil
    }

    mutating func markAbsentImmediately() {
        self = CodexPresenceTracker()
    }

    mutating func step(now: Date = Date(), overlayBusy: Bool, window: CodexWindow?) -> Bool {
        if overlayBusy {
            wasBusy = true
            absentSince = nil
            return false
        }
        if wasBusy {
            self = CodexPresenceTracker(initialWindow: window)
            return false
        }
        guard let window else {
            if wasPresent {
                let since = absentSince ?? now
                absentSince = since
                if now.timeIntervalSince(since) >= 0.85 { wasPresent = false }
            }
            return false
        }

        // A minimized window and an ordered-out window look identical once hidden.
        // Match motion on either side of the gap, only for the same window ID.
        var restored = false
        if let previous = lastWindow, previous.id == window.id {
            let scaled = window.changedScale(from: previous)
            if let since = absentSince {
                restored = scaled || since.timeIntervalSince(lastScaleChange) < 0.55
                lastScaleChange = .distantPast
            } else if scaled {
                lastScaleChange = now
            }
        } else {
            lastScaleChange = .distantPast
        }
        let opened = !wasPresent && !restored
        lastWindow = window
        wasPresent = true
        absentSince = nil
        return opened
    }
}
