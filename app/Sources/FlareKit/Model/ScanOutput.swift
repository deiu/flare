import Foundation

// The model of the JSON that `flare-engine scan --format json` writes
// (internal/finding/output.go and internal/things/things.go). It decodes only
// the fields that the app uses, so a new engine field never breaks the app
// (app stages design, section 3).

/// The schema version of the engine output that this app knows. Any other
/// version gives "Flare needs an update" (app stages design, section 3).
let knownSchema = 3

/// ScanOutput is one scan of the engine, as the app reads it.
public struct ScanOutput: Decodable, Sendable {
    public let schema: Int
    public let generated: Date
    /// The publish time of the feed that the scan used; nil when the engine
    /// does not know it, or is older than this field.
    public let feedGenerated: Date?
    /// The areas whose scanner failed as a whole (ruling R73).
    public let failedAreas: [String]
    public let things: [Thing]
    /// The plain sentence of each reason and not checked code in this output.
    public let texts: [String: String]
    public let notChecked: [NotCheckedEntry]
    public let errors: [String]

    // The JSON names are written out and no key strategy is used, because
    // a key strategy of JSONDecoder may also rewrite the keys of the texts
    // map, which are reason codes such as "may_be_behind".
    enum CodingKeys: String, CodingKey {
        case schema, generated, things, texts, errors
        case feedGenerated = "feed_generated"
        case failedAreas = "failed_areas"
        case notChecked = "not_checked"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        schema = try c.decode(Int.self, forKey: .schema)
        generated = try c.decode(Date.self, forKey: .generated)
        // An older engine leaves these out, and Go writes a nil list or map
        // as null; both read as "none", so an older output still shows.
        feedGenerated = try c.decodeIfPresent(Date.self, forKey: .feedGenerated)
        failedAreas = try c.decodeIfPresent([String].self, forKey: .failedAreas) ?? []
        texts = try c.decodeIfPresent([String: String].self, forKey: .texts) ?? [:]
        notChecked = try c.decodeIfPresent([NotCheckedEntry].self, forKey: .notChecked) ?? []
        errors = try c.decodeIfPresent([String].self, forKey: .errors) ?? []
        // Things stay required: an output without them would show the
        // all-clear view for a scan that the app cannot read.
        things = try c.decode([Thing].self, forKey: .things)
    }
}

/// Thing is one unit that the person fixes in one sitting (things design,
/// section 3). Kind, place and when stay strings: a kind that a later engine
/// adds must still show, because a finding never drops out of the list
/// without a word.
public struct Thing: Decodable, Sendable, Identifiable {
    public let id: String
    public let place: String
    public let kind: String
    public let name: String
    public let location: String
    public let when: String
    public let reason: CodedLabel
    /// Why a reachable thing is reachable; nil for every other reason.
    public let detail: String?
    public let notSure: Bool
    public let effort: CodedLabel
    public let action: Action
    public let actions: [Action]
    public let flaws: Int
    public let critical: Int
    public let tomorrowUntil: Date?
    /// The code of why Flare did not check the place of the thing in this
    /// scan; nil when it did. The engine leaves it out for a checked thing
    /// (omitempty); "" also reads as nil only as a defense, so an empty code
    /// never shows as a reason.
    public let notChecked: String?
    /// The flaws of the thing by level, for the detail view; nil from an
    /// engine older than the stage 1 polish, which wrote only `flaws` and
    /// `critical`.
    public let counts: FlawCounts?
    /// Every flaw of the thing once, the most urgent first. An older engine
    /// leaves it out, and an older stored thing has null; both read as none.
    public let flawList: [Flaw]
    /// Why an update of a host browser may not fix its engine flaws; nil for
    /// every other thing.
    public let note: String?

    enum CodingKeys: String, CodingKey {
        case id, place, kind, name, location, when, reason, detail, effort
        case action, actions, flaws, critical, counts, note
        case notSure = "not_sure"
        case tomorrowUntil = "tomorrow_until"
        case notChecked = "not_checked"
        case flawList = "flaw_list"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        place = try c.decode(String.self, forKey: .place)
        kind = try c.decode(String.self, forKey: .kind)
        name = try c.decode(String.self, forKey: .name)
        location = try c.decode(String.self, forKey: .location)
        when = try c.decode(String.self, forKey: .when)
        reason = try c.decode(CodedLabel.self, forKey: .reason)
        detail = try c.decodeIfPresent(String.self, forKey: .detail)
        notSure = try c.decode(Bool.self, forKey: .notSure)
        effort = try c.decode(CodedLabel.self, forKey: .effort)
        action = try c.decode(Action.self, forKey: .action)
        actions = try c.decodeIfPresent([Action].self, forKey: .actions) ?? []
        flaws = try c.decode(Int.self, forKey: .flaws)
        critical = try c.decode(Int.self, forKey: .critical)
        tomorrowUntil = try c.decodeIfPresent(Date.self, forKey: .tomorrowUntil)
        let code = try c.decodeIfPresent(String.self, forKey: .notChecked) ?? ""
        notChecked = code.isEmpty ? nil : code
        counts = try c.decodeIfPresent(FlawCounts.self, forKey: .counts)
        flawList = try c.decodeIfPresent([Flaw].self, forKey: .flawList) ?? []
        let note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        self.note = note.isEmpty ? nil : note
    }
}

/// FlawCounts counts the flaws of a thing (internal/things/flaws.go). The
/// levels count every flaw once and add up to `flaws`; exploited and likely
/// are on top of the levels.
public struct FlawCounts: Decodable, Sendable, Equatable {
    public let exploited: Int
    public let likely: Int
    public let critical: Int
    public let high: Int
    public let medium: Int
    public let low: Int
    public let unknown: Int

    public init(exploited: Int = 0, likely: Int = 0, critical: Int = 0, high: Int = 0, medium: Int = 0, low: Int = 0, unknown: Int = 0) {
        self.exploited = exploited
        self.likely = likely
        self.critical = critical
        self.high = high
        self.medium = medium
        self.low = low
        self.unknown = unknown
    }

    /// True when every count is zero, as for a thing stored before the
    /// counts existed.
    public var isEmpty: Bool {
        exploited == 0 && likely == 0 && critical == 0 && high == 0 && medium == 0 && low == 0 && unknown == 0
    }
}

/// Flaw is one flaw of a thing, in the words that the engine gives for the
/// detail view.
public struct Flaw: Decodable, Sendable, Identifiable {
    /// The vulnerability ID. Only the flaw rows of the detail view and its
    /// full list show it (ruling of the stage 1 polish plan).
    public let id: String
    public let title: String
    /// critical, high, medium, low or unknown; a level that a later engine
    /// adds reads as unknown in the views.
    public let level: String
    public let exploited: Bool
    public let likely: Bool
    /// The version that fixes the flaw, or "" when none does.
    public let fixed: String
    /// The page with the details, or "".
    public let url: String
    /// The catalog page of a flaw used in real attacks, or "".
    public let attackURL: String
    /// The browser whose version `fixed` is ("Chrome", "Firefox") for an
    /// engine flaw of a host browser such as Arc; "" when `fixed` is a
    /// version of the thing itself.
    public let fixedIn: String
    /// True for a malicious package: it has no fixed version, and the fix
    /// is to remove the package.
    public let malicious: Bool

    enum CodingKeys: String, CodingKey {
        case id, title, level, exploited, likely, fixed, url, malicious
        case attackURL = "attack_url"
        case fixedIn = "fixed_in"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        title = try c.decode(String.self, forKey: .title)
        // A row needs only its ID and title; the other fields can be
        // missing without making the row wrong, so they read as none.
        level = try c.decodeIfPresent(String.self, forKey: .level) ?? "unknown"
        exploited = try c.decodeIfPresent(Bool.self, forKey: .exploited) ?? false
        likely = try c.decodeIfPresent(Bool.self, forKey: .likely) ?? false
        fixed = try c.decodeIfPresent(String.self, forKey: .fixed) ?? ""
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        attackURL = try c.decodeIfPresent(String.self, forKey: .attackURL) ?? ""
        fixedIn = try c.decodeIfPresent(String.self, forKey: .fixedIn) ?? ""
        malicious = try c.decodeIfPresent(Bool.self, forKey: .malicious) ?? false
    }
}

/// CodedLabel is a code that programs read and the words that the app
/// shows. It is not named Label, because SwiftUI.Label would clash with it in
/// every view file that imports both modules.
public struct CodedLabel: Decodable, Sendable {
    public let code: String
    public let label: String
}

/// Action is one fix that the app shows. The app never runs the command.
public struct Action: Decodable, Sendable {
    public let type: String
    public let title: String
    public let command: String
    public let steps: [String]

    enum CodingKeys: String, CodingKey {
        case type, title, command, steps
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        type = try c.decode(String.self, forKey: .type)
        title = try c.decode(String.self, forKey: .title)
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        // Go writes a nil list as null; an action without steps has none.
        steps = try c.decodeIfPresent([String].self, forKey: .steps) ?? []
    }
}

/// NotCheckedEntry is one input that Flare could not check, with the reason
/// code (for example `docker_not_running`).
public struct NotCheckedEntry: Decodable, Sendable {
    public let kind: String
    public let name: String
    public let location: String
    public let reason: String
}

/// OutputError says why the app cannot show an engine output.
public enum OutputError: Error, Equatable {
    /// The output has a schema version that this app does not know: the app
    /// shows "Flare needs an update".
    case unknownSchema(Int)
    /// The output is not the engine JSON that this app reads.
    case unreadable
}

/// decodeScanOutput reads the JSON of `flare-engine scan --format json`.
/// It reads the schema first and alone, so an output of a newer schema gives
/// unknownSchema even when its other fields changed shape.
public func decodeScanOutput(_ data: Data) throws -> ScanOutput {
    struct SchemaOnly: Decodable { let schema: Int }
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .custom(decodeEngineDate)
    let probe: SchemaOnly
    do {
        probe = try decoder.decode(SchemaOnly.self, from: data)
    } catch {
        throw OutputError.unreadable
    }
    guard probe.schema == knownSchema else {
        throw OutputError.unknownSchema(probe.schema)
    }
    do {
        return try decoder.decode(ScanOutput.self, from: data)
    } catch {
        throw OutputError.unreadable
    }
}

/// decodeEngineDate reads a Go time.Time, which is RFC 3339 with a zone and
/// with fractional seconds only when the time has them. ISO8601FormatStyle
/// reads both forms and keeps the fraction; ISO8601DateFormatter does not,
/// because one set of its options reads only one of the two forms.
@Sendable
private func decodeEngineDate(_ decoder: any Decoder) throws -> Date {
    let text = try decoder.singleValueContainer().decode(String.self)
    do {
        return try Date(text, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: true))
    } catch {
        throw DecodingError.dataCorrupted(
            .init(codingPath: decoder.codingPath, debugDescription: "not an RFC 3339 time: \(text)"))
    }
}
