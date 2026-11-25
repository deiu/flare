import Foundation

// The model of the alerts that the engine gives: the banner and the
// notifications of a scan that records (`flare-engine scan --notify`), and
// the daily summary (`flare-engine summary --format json`). The app shows
// only the words of the banner (app stages design, section 2), so it never
// builds an alert text of its own from these fields. The settings of
// `flare-engine settings` are here too, because they share the engine's date
// rule and are as small.

/// Banner is the one macOS notification of a scan or of a daily summary, in
/// the engine's words (internal/finding/banner.go, internal/engine/summary.go).
/// A banner without its title, body or count is not one that the app can
/// post, so the decode requires them.
public struct Banner: Decodable, Sendable, Equatable {
    public let title: String
    public let body: String
    /// The number of cards, alerts or new problems that the banner stands
    /// for. It can be 1 while the banner holds several alerts of one card.
    public let count: Int
    /// True when an alert of a scan banner is a proven threat (malicious or
    /// exploited), a reminder of one too. Only then does the banner play a
    /// sound, and the words cannot say it (ruling R788). A var with a
    /// default, so the memberwise init can leave it out.
    public var threat = false

    enum CodingKeys: String, CodingKey {
        case title, body, count, threat
    }
}

// The decode is in an extension, so the struct keeps its memberwise init for
// the tests that compare a decoded banner with an expected one.
extension Banner {
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        title = try c.decode(String.self, forKey: .title)
        body = try c.decode(String.self, forKey: .body)
        count = try c.decode(Int.self, forKey: .count)
        // The engine leaves it out when false (omitempty), and an engine
        // older than R788 never writes it.
        threat = try c.decodeIfPresent(Bool.self, forKey: .threat) ?? false
    }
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
    /// The key of the finding whose action the alert shows, or "" from an
    /// engine older than it. The keys above are sorted, so the click looks
    /// for this one first: a Docker flaw in two images is in two entries of
    /// the group, and the action names one (the controller's ruling on Task
    /// 10). A var with a default, so the memberwise init can leave it out.
    public var key = ""
    /// True when no due finding of the alert is certain (ruling R66).
    public let notSure: Bool
    /// True for a reminder: the 3-day reminder of a told threat (ruling
    /// R69), or the reminder of a host browser engine that looks stuck
    /// (ruling R67).
    public let reminder: Bool
    public let malicious: Bool
    public let exploited: Bool

    enum CodingKeys: String, CodingKey {
        case title, action, reminder, malicious, exploited, key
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
        key = try c.decodeIfPresent(String.self, forKey: .key) ?? ""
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
    /// The number of items of `new` that are Urgent; the others are High
    /// (ruling R789). A click on a summary with news opens the Urgent tab
    /// when it is more than 0.
    public let newUrgent: Int
    /// The number of due items, told or not, that are still open.
    public let open: Int
    /// The words of the notification; nil when the summary is not due, and
    /// from an engine older than the summary banner (ruling R185).
    public let banner: Banner?

    enum CodingKeys: String, CodingKey {
        case due, weekly, new, open, banner
        case newUrgent = "new_urgent"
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
        // An engine older than R789 does not write it. The app bundle
        // carries its own engine, so that happens only in development, and
        // the click then opens the High tab.
        newUrgent = try c.decodeIfPresent(Int.self, forKey: .newUrgent) ?? 0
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

/// EngineSettings is what `flare-engine settings` prints (ruling R192): the
/// agent access, the time it was turned on, the code folders that a scan
/// given none reads, and whether the code scan reads linked Git worktrees
/// (R660). The Settings window shows them.
public struct EngineSettings: Decodable, Sendable, Equatable {
    /// True when a local agent may read Flare's results (engine design 12).
    public let agentAccess: Bool
    /// The time that agent access was turned on; nil while it is off.
    public let agentAccessSince: Date?
    /// The code folders as the engine stores them: absolute paths, in the
    /// order that the person added them.
    public let folders: [String]
    /// True when the code scan also reads each linked Git worktree; false
    /// when it reads only the main checkout of each repo and lists the
    /// worktrees as not checked (R660).
    public let scanWorktrees: Bool

    enum CodingKeys: String, CodingKey {
        case folders
        case agentAccess = "agent_access"
        case agentAccessSince = "agent_access_since"
        case scanWorktrees = "scan_worktrees"
    }
}

// The decode is in an extension, so the struct keeps its memberwise init for
// the fakes of the tests.
extension EngineSettings {
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agentAccess = try c.decode(Bool.self, forKey: .agentAccess)
        agentAccessSince = try c.decodeIfPresent(Date.self, forKey: .agentAccessSince)
        // The engine always writes the list, empty and never null. A missing
        // list is no answer: the app adds a chosen folder to the list that it
        // read, so reading "none" here would remove every stored folder at
        // the next add.
        folders = try c.decode([String].self, forKey: .folders)
        // The engine always writes the field. Only an engine of a build
        // before R660 leaves it out, and the app bundle carries its own
        // engine, so that happens only in development; the switch then shows
        // the default of the setting, off. A change sends the state that the
        // person chose, never one derived from this value.
        scanWorktrees = try c.decodeIfPresent(Bool.self, forKey: .scanWorktrees) ?? false
    }
}

/// decodeSettings reads the JSON of `flare-engine settings --format json`,
/// with the date rule of the scan output, because the engine writes the time
/// of agent access as a Go time.Time. Any output that it cannot read gives
/// OutputError.unreadable.
public func decodeSettings(_ data: Data) throws -> EngineSettings {
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .custom(decodeEngineDate)
    do {
        return try decoder.decode(EngineSettings.self, from: data)
    } catch {
        throw OutputError.unreadable
    }
}
