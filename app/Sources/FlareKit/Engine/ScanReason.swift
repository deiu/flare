import Foundation

/// ScanReason says why the app started a scan (ruling R592). A scan can have
/// more than one, because a burst of events, a request while a scan runs and
/// a locked retry each join their reasons into one scan. The order of the
/// cases is the order in which the status view lists their words. A check of
/// one thing (R673) has `checkAgain` as its only reason: it never joins the
/// reasons of a full scan, so the app can tell the two apart.
public enum ScanReason: String, Codable, CaseIterable, Sendable {
    case launch, feed, apps, code, docker, daily, scanNow, folders, showAgain, summary, displayWoke, checkAgain
}

extension ScanReason {
    /// words is the reason in the words of the status view (R592). The spec
    /// names the first six; the next five are the paths that start a scan
    /// today, and a wrong word would be false. "the display woke" is the
    /// scan that the display held back while it slept (R735). "Check again"
    /// is the words of the check again design, section 5, for the logs; the
    /// status view keeps the reasons of the last full scan.
    public var words: String {
        switch self {
        case .launch: "Flare started"
        case .feed: "new feed data"
        case .apps: "an app changed"
        case .code: "a repo changed"
        case .docker: "Docker"
        case .daily: "daily"
        case .scanNow: "Scan now"
        case .folders: "the code folders changed"
        case .showAgain: "Show again"
        case .summary: "the daily summary"
        case .displayWoke: "the display woke"
        case .checkAgain: "Check again"
        }
    }
}

/// ScanReasonRecord is the reasons of the last scan with an output, kept in
/// the app's defaults with that scan's `generated` time (R592). The status
/// view of the panel shows the reasons only for the scan that they were
/// saved with, so a scan from a terminal or an agent shows none.
public struct ScanReasonRecord: Codable, Sendable, Equatable {
    public let generated: Date
    public let reasons: [ScanReason]

    public init(generated: Date, reasons: [ScanReason]) {
        self.generated = generated
        self.reasons = reasons
    }

    public static let key = "lastScanReasons"

    /// load reads the record; nil when none is stored or it cannot be read.
    public static func load(from store: any ChoiceStore) -> ScanReasonRecord? {
        guard let text = store.string(forKey: key), let data = text.data(using: .utf8) else { return nil }
        return try? JSONDecoder().decode(ScanReasonRecord.self, from: data)
    }

    /// save keeps the record. The default date coding is the exact number of
    /// seconds, so a time with a fraction still equals the scan time.
    public func save(to store: any ChoiceStore) {
        guard let data = try? JSONEncoder().encode(self), let text = String(data: data, encoding: .utf8) else { return }
        store.set(text, forKey: Self.key)
    }
}

/// reasonWords is the value of the Health row "Why the last scan ran" for
/// the scan shown at `lastScan` (R592, R701): the words in enum order,
/// joined with ", ", with a capital first letter because they stand alone
/// as a value. It is nil unless the record was saved with that scan's time,
/// or when it holds no reason, and the row then does not show: a scan from a
/// terminal or an agent has no reason that the app knows.
func reasonWords(_ record: ScanReasonRecord?, lastScan: Date?) -> String? {
    guard let record, let lastScan, record.generated == lastScan else { return nil }
    let words = ScanReason.allCases.filter { record.reasons.contains($0) }.map(\.words).joined(separator: ", ")
    guard let first = words.first else { return nil }
    return first.uppercased() + words.dropFirst()
}

/// EventScanSetting is the switch "Scan when something changes" (R598). It
/// is on until the person turns it off, so only `off` is stored.
public enum EventScanSetting {
    public static let key = "scanOnChange"

    public static func isOn(in store: any ChoiceStore) -> Bool {
        store.string(forKey: key) != "off"
    }

    public static func set(_ on: Bool, in store: any ChoiceStore) {
        store.set(on ? nil : "off", forKey: key)
    }
}
