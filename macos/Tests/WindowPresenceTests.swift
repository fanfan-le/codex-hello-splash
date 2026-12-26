import CoreGraphics
import Foundation

@main
enum WindowPresenceTests {
    static func main() {
        let normal = CodexWindow(id: 1, rect: CGRect(x: 230, y: 170, width: 850, height: 582))
        let dock = CodexWindow(id: 1, rect: CGRect(x: 258, y: 103, width: 1322, height: 583))
        let opening = CodexWindow(id: 1, rect: CGRect(x: 236, y: 174, width: 838, height: 574))
        let newWindow = CodexWindow(id: 2, rect: normal.rect)
        var tracker = CodexPresenceTracker()
        func step(_ t: Double, _ window: CodexWindow?, busy: Bool = false) -> Bool {
            tracker.step(now: Date(timeIntervalSince1970: t), overlayBusy: busy, window: window)
        }
        precondition(step(0, normal))
        precondition(!step(1, nil, busy: true) && !step(2, normal))
        precondition(!step(3, nil) && !step(3.4, normal))
        precondition(!step(4, dock) && !step(4.2, nil) && !step(5.2, nil))
        precondition(!step(6, normal), "minimize animation followed by restore")
        precondition(!step(7, nil) && !step(8, nil) && !step(9, dock) && !step(9.2, normal))
        precondition(!step(11, nil) && !step(12, nil))
        precondition(step(13, opening) && !step(13.2, normal), "same-window reopen")
        precondition(!step(14, dock) && !step(14.2, nil) && !step(15.2, nil))
        precondition(step(16, newWindow), "different window must not inherit minimize state")
        tracker.markAbsentImmediately()
        precondition(step(17, normal))
        print("Window presence tests passed")
    }
}
