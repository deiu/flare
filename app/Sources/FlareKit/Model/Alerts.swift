import Foundation

// The model of the alerts that the engine gives: the banner and the
// notifications of a scan that records (`flare-engine scan --notify`), and
// the daily summary (`flare-engine summary --format json`). The app shows
// only the words of the banner (app stages design, section 2), so it never
// builds an alert text of its own from these fields.

/// Banner is the one macOS notification of a scan or of a daily summary, in
/// the engine's words (internal/finding/banner.go, internal/engine/summary.go).
/// The decode is the synthesized one: the three JSON names are the property
/// names, and a banner without one of them is not one that the app can post.
public struct Banner: Decodable, Sendable, Equatable {
    public let title: String
    public let body: String
    /// The number of alerts or new problems that the banner stands for.
    public let count: Int
}

/// EngineNotification is one alert of the engine (finding.Notification in
/// internal/finding/output.go). The name avoids Foundation.Notification,
/// which every file of the app sees.
public struct EngineNotification: Decodable, Sendable, Equatable {
    public let vulnID: String
    public let title: String
    public let action: String
    /// The keys of the due findings of the alert. The app finds the thing of
    /// a notification by them (ruling R182).
    public let findingKeys: [String]
    /// True when no due finding of the alert is certain (ruling R66).
    public let notSure: Bool
    /// True for the reminder of a host browser engine that looks stuck
    /// (ruling R67).
    public let reminder: Bool
    public let malicious: Bool
    public let exploited: Bool

    enum CodingKeys: String, CodingKey {
        case title, action, reminder, malicious, exploited
        case vulnID = "vuln_id"
        case findingKeys = "finding_keys"
        case notSure = "not_sure"
    }
}

// The decode is in an extension, so the struct keeps its memberwise init for
// the tests that compare a decoded alert with an expected one.
extension EngineNotification {
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        vulnID = try c.decode(String.self, forKey: .vulnID)
        title = try c.decode(String.self, forKey: .title)
        action = try c.decode(String.self, forKey: .action)
        // Go writes a nil key list as null, and the engine leaves each flag
        // out when it is false (omitempty); both read as none.
        findingKeys = try c.decodeIfPresent([String].self, forKey: .findingKeys) ?? []
        notSure = try c.decodeIfPresent(Bool.self, forKey: .notSure) ?? false
        reminder = try c.decodeIfPresent(Bool.self, forKey: .reminder) ?? false
        malicious = try c.decodeIfPresent(Bool.self, forKey: .malicious) ?? false
        exploited = try c.decodeIfPresent(Bool.self, forKey: .exploited) ?? false
    }
}

/// SummaryOutput is the daily summary of the last saved scan (ruling R69),
/// as `flare-engine summary --format json` writes it.
public struct SummaryOutput: Decodable, Sendable {
    /// True when the summary must be shown now.
    public let due: Bool
    /// True for a summary that is due only because a week went by.
    public let weekly: Bool
    /// The items that the person was not told yet.
    public let new: [EngineNotification]
    /// The number of due items, told or not, that are still open.
    public let open: Int
    /// The words of the notification; nil when the summary is not due, and
    /// from an engine older than the summary banner (ruling R185).
    public let banner: Banner?

    enum CodingKeys: String, CodingKey {
        case due, weekly, new, open, banner
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        // The engine always writes these three; a summary without them is
        // not one that the app can trust to say "not due".
        due = try c.decode(Bool.self, forKey: .due)
        weekly = try c.decode(Bool.self, forKey: .weekly)
        open = try c.decode(Int.self, forKey: .open)
        // Go writes a nil list as null when nothing is new.
        new = try c.decodeIfPresent([EngineNotification].self, forKey: .new) ?? []
        banner = try c.decodeIfPresent(Banner.self, forKey: .banner)
    }
}

/// decodeSummary reads the JSON of `flare-engine summary --format json`. As
/// decodeScanOutput, it writes the JSON names out and sets no key strategy,
/// and any output that it cannot read gives OutputError.unreadable. The
/// summary has no schema field, so there is no schema check. It has no time
/// field now either, but it shares EngineNotification with the scan output,
/// so it takes the same date rule: a time added later then decodes in both.
public func decodeSummary(_ data: Data) throws -> SummaryOutput {
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .custom(decodeEngineDate)
    do {
        return try decoder.decode(SummaryOutput.self, from: data)
    } catch {
        throw OutputError.unreadable
    }
}
