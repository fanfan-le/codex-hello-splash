import Foundation

// Codex writes the primary renderer's successful app_start after the native
// window has appeared. A ready-to-show event alone still includes its loader.
struct CodexStartup {
    let pid: Int32
    let launched: Date

    static func isReady(_ text: String, since launch: Date) -> Bool {
        for line in text.split(separator: "\n") where line.contains(" client.performance.span ") {
            guard line.contains(" name=app_start "), line.contains(" outcome=success "),
                  line.contains(" rendererWindowAppearance=primary ") else { continue }
            let iso = ISO8601DateFormatter()
            iso.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            if let time = iso.date(from: String(line.prefix(24))), time >= launch { return true }
        }
        return false
    }

    // Only inspect bounded startup data for this process. Never copy log lines
    // into helper.log. Missing or changed diagnostics fall back to the JS timeout.
    func ready(in root: URL) -> Bool {
        let day = DateFormatter()
        day.locale = Locale(identifier: "en_US_POSIX")
        day.timeZone = TimeZone(secondsFromGMT: 0)
        day.dateFormat = "yyyy/MM/dd"
        let folder = root.appendingPathComponent(day.string(from: launched))
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: folder.path) else { return false }
        for name in names where name.hasPrefix("codex-desktop-") && name.contains("-\(pid)-t0-") && name.hasSuffix(".log") {
            guard let file = try? FileHandle(forReadingFrom: folder.appendingPathComponent(name)) else { continue }
            defer { try? file.close() }
            if let data = try? file.read(upToCount: 512 * 1024),
               Self.isReady(String(decoding: data, as: UTF8.self), since: launched) { return true }
        }
        return false
    }
}
