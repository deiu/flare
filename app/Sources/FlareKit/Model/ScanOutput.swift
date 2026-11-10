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
    /// The signed time until which the feed's publisher vouches for the
    /// feed (feed hosting design, section 5.3); nil for a feed without it,
    /// such as the frozen test feed, or an engine older than this field.
    public let feedExpires: Date?
    /// The time of the last sync that read a valid manifest from the feed's
    /// host. A scan with `--no-sync` keeps the older time, so this is when
    /// Flare last read the feed, not when it last scanned. Nil from an
    /// engine older than this field.
    public let feedChecked: Date?
    /// Where the feed comes from: the host, with its port, of an `http(s)`
    /// feed, or the word "folder" for a folder on this Mac (ruling R317).
    /// It is never a path. Nil from an engine older than this field.
    public let feedSource: String?
    /// The areas whose scanner failed as a whole (ruling R73).
    public let failedAreas: [String]
    /// The feed shards that the sync of this scan could not update, with
    /// the reason for each. Their records may be old, so the engine counts
    /// the scan as not complete; the Health page says so.
    public let stale: [String: String]
    public let things: [Thing]
    /// The plain sentence of each reason and not checked code in this output.
    public let texts: [String: String]
    public let notChecked: [NotCheckedEntry]
    public let errors: [String]
    /// The one notification of a scan that recorded alerts (`--notify`);
    /// nil for a scan with no alert and for a dry scan.
    public let banner: Banner?
    /// The alerts that the banner stands for; empty for a dry scan.
    public let notifications: [EngineNotification]
    /// The things that the person ignored and that are not in `things`
    /// (popover redesign, R540). Empty from an engine, or a saved output,
    /// older than this field.
    public let ignored: [IgnoredThing]
    /// The Today things done and left, by place ("mac" and "code"). Empty
    /// from an output that has none.
    public let progress: [String: PlaceProgress]

    // The JSON names are written out and no key strategy is used, because
    // a key strategy of JSONDecoder may also rewrite the keys of the texts
    // map, which are reason codes such as "may_be_behind".
    enum CodingKeys: String, CodingKey {
        case schema, generated, things, texts, errors, banner, notifications, stale, ignored, progress
        case feedGenerated = "feed_generated"
        case feedExpires = "feed_expires"
        case feedChecked = "feed_checked"
        case feedSource = "feed_source"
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
        feedExpires = try c.decodeIfPresent(Date.self, forKey: .feedExpires)
        feedChecked = try c.decodeIfPresent(Date.self, forKey: .feedChecked)
        // The engine leaves the source out when it does not know it
        // (omitempty); "" also reads as nil, so the Health tab never shows
        // "Feed:" with no name after it.
        let source = try c.decodeIfPresent(String.self, forKey: .feedSource)
        feedSource = source?.isEmpty == false ? source : nil
        failedAreas = try c.decodeIfPresent([String].self, forKey: .failedAreas) ?? []
        stale = try c.decodeIfPresent([String: String].self, forKey: .stale) ?? [:]
        texts = try c.decodeIfPresent([String: String].self, forKey: .texts) ?? [:]
        notChecked = try c.decodeIfPresent([NotCheckedEntry].self, forKey: .notChecked) ?? []
        errors = try c.decodeIfPresent([String].self, forKey: .errors) ?? []
        // The engine leaves the banner out when no alert is due (omitempty).
        banner = try c.decodeIfPresent(Banner.self, forKey: .banner)
        notifications = try c.decodeIfPresent([EngineNotification].self, forKey: .notifications) ?? []
        // `flare-engine last` prints an output saved before these keys, so a
        // missing key, or a null, reads as none.
        ignored = try c.decodeIfPresent([IgnoredThing].self, forKey: .ignored) ?? []
        progress = try c.decodeIfPresent([String: PlaceProgress].self, forKey: .progress) ?? [:]
        // Things stay required: an output without them would show the
        // all-clear view for a scan that the app cannot read.
        things = try c.decode([Thing].self, forKey: .things)
    }
}

/// IgnoredThing is a thing that the person (or their agent) ignored, shown
/// in the "Ignored" list with "Show again" (internal/things/ignored.go).
/// Strings stay strings, as for Thing, so a later kind still shows.
public struct IgnoredThing: Decodable, Sendable, Identifiable, Equatable {
    public let id: String
    public let place: String
    public let kind: String
    public let name: String
    public let location: String
    public let when: String
    /// The newest mark date of the thing.
    public let ignoredAt: Date
    public let byAgent: Bool

    enum CodingKeys: String, CodingKey {
        case id, place, kind, name, location, when
        case ignoredAt = "ignored_at"
        case byAgent = "by_agent"
    }
}

/// PlaceProgress counts the Today things of one place (internal/things/progress.go).
public struct PlaceProgress: Decodable, Sendable, Equatable {
    /// The Today things of the place that a scan found done since the day began.
    public let done: Int
    /// The Today things of the place that are still left.
    public let left: Int

    /// Makes the counts by hand. The app decodes them from the engine output;
    /// the init is public so that a test can name the counts that it expects.
    public init(done: Int, left: Int) {
        self.done = done
        self.left = left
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
    /// The fix plan of a repo, one folder for each lock file, the most
    /// urgent folder first (repo fix plan design, section 3). Every other
    /// thing, and a repo from an older engine, has none.
    public let plan: [PlanFolder]
    /// The Dependabot page of a repo with a GitHub remote; nil for every
    /// other thing. Only an http or https link is kept, as for every link
    /// that the app opens (webLink).
    public let dependabotURL: URL?
    /// What an app is, in one line, from the feed; nil when the engine gives
    /// none. Named `about` because `description` reads as
    /// CustomStringConvertible.
    public let about: String?
    /// The release notes page of an app; only a web link is kept (R515).
    public let releaseNotesURL: URL?
    /// The keys of the active findings of the thing. A notification has no
    /// thing ID, so the app finds its thing by a shared key (ruling R182).
    public let findingKeys: [String]

    enum CodingKeys: String, CodingKey {
        case id, place, kind, name, location, when, reason, detail, effort
        case action, actions, flaws, critical, counts, note, plan
        case dependabotURL = "dependabot_url"
        case about = "description"
        case releaseNotesURL = "release_notes_url"
        case notSure = "not_sure"
        case tomorrowUntil = "tomorrow_until"
        case notChecked = "not_checked"
        case flawList = "flaw_list"
        case findingKeys = "finding_keys"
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
        plan = try c.decodeIfPresent([PlanFolder].self, forKey: .plan) ?? []
        dependabotURL = webLink(try c.decodeIfPresent(String.self, forKey: .dependabotURL) ?? "")
        let about = try c.decodeIfPresent(String.self, forKey: .about) ?? ""
        self.about = about.isEmpty ? nil : about
        releaseNotesURL = webLink(try c.decodeIfPresent(String.self, forKey: .releaseNotesURL) ?? "")
        // An engine older than the alerts leaves the keys out.
        findingKeys = try c.decodeIfPresent([String].self, forKey: .findingKeys) ?? []
    }
}

/// PlanFolder is the plan of one project folder: one lock file, one go.mod,
/// or the Dockerfiles of one folder (internal/things/plan.go). Every field
/// reads as none when it is missing, so a plan from a later engine with a
/// field less still shows.
public struct PlanFolder: Decodable, Sendable, Hashable {
    /// The absolute path of the folder.
    public let folder: String
    /// The folder relative to the repo, "" at the repo root. A folder
    /// outside the repo folder (a linked Git worktree outside the main
    /// folder) has its absolute path here, so the header shows that path.
    public let relative: String
    /// npm, pnpm, yarn, uv, poetry, pipenv, pip, go or docker, or "" when
    /// Flare does not know the tool of the lock file.
    public let tool: String
    /// The base name of the lock file, "" for a folder of Dockerfiles.
    public let lockFile: String
    public let steps: [PlanStep]
    /// The last line of the folder: test, commit and scan again.
    public let closing: String

    enum CodingKeys: String, CodingKey {
        case folder, relative, tool, steps, closing
        case lockFile = "lock_file"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        folder = try c.decodeIfPresent(String.self, forKey: .folder) ?? ""
        relative = try c.decodeIfPresent(String.self, forKey: .relative) ?? ""
        tool = try c.decodeIfPresent(String.self, forKey: .tool) ?? ""
        lockFile = try c.decodeIfPresent(String.self, forKey: .lockFile) ?? ""
        // Go writes a nil list as null; both read as none.
        steps = try c.decodeIfPresent([PlanStep].self, forKey: .steps) ?? []
        closing = try c.decodeIfPresent(String.self, forKey: .closing) ?? ""
    }
}

/// PlanStep is one step of a folder. Kind stays a string, because a kind
/// that a later engine adds must still show its title and commands.
public struct PlanStep: Decodable, Sendable, Hashable {
    /// remove, update, refresh, major or other.
    public let kind: String
    public let title: String
    /// The commands of the step, in the order the person runs them in the
    /// folder; empty when the tool has none. The app never runs them.
    public let commands: [String]
    /// The notes of the step as the engine gives them. A note that the
    /// engine joined for several packages holds `<name>` and `<version>`;
    /// each package row shows its own values.
    public let notes: [String]
    /// The optional checks of the step, run in the folder after the change;
    /// empty when there are none. Only a pip step has one, because its fix
    /// is the pin change in a note and it has no command (ruling R176).
    public let checks: [String]
    /// The override snippet of the tool for a refresh step, or "".
    public let override: String
    public let packages: [PlanPackage]

    enum CodingKeys: String, CodingKey {
        case kind, title, commands, notes, checks, override, packages
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        commands = try c.decodeIfPresent([String].self, forKey: .commands) ?? []
        notes = try c.decodeIfPresent([String].self, forKey: .notes) ?? []
        // An output saved by an engine older than the checks has no field.
        checks = try c.decodeIfPresent([String].self, forKey: .checks) ?? []
        override = try c.decodeIfPresent(String.self, forKey: .override) ?? ""
        packages = try c.decodeIfPresent([PlanPackage].self, forKey: .packages) ?? []
    }
}

/// PlanPackage is one package of a step: one name and installed version.
public struct PlanPackage: Decodable, Sendable, Hashable {
    public let name: String
    /// The installed version.
    public let from: String
    /// The version that fixes every flaw of the package, "" when no fix
    /// exists or the package is malicious.
    public let to: String
    /// The package that brings it in, the top of its chain, or "".
    public let via: String
    /// True when only development dependencies bring the package in.
    public let dev: Bool
    public let malicious: Bool
    /// The absolute path of the manifest of a direct package, or "".
    public let manifest: String
    /// The 1-based line of the package in the manifest, 0 when not found.
    public let line: Int
    /// The version list of a package that moves to a new major, or "".
    public let releaseURL: String

    enum CodingKeys: String, CodingKey {
        case name, from, to, via, dev, malicious, manifest, line
        case releaseURL = "release_url"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        from = try c.decodeIfPresent(String.self, forKey: .from) ?? ""
        to = try c.decodeIfPresent(String.self, forKey: .to) ?? ""
        // The engine leaves these out when they are empty (omitempty).
        via = try c.decodeIfPresent(String.self, forKey: .via) ?? ""
        dev = try c.decodeIfPresent(Bool.self, forKey: .dev) ?? false
        malicious = try c.decodeIfPresent(Bool.self, forKey: .malicious) ?? false
        manifest = try c.decodeIfPresent(String.self, forKey: .manifest) ?? ""
        line = try c.decodeIfPresent(Int.self, forKey: .line) ?? 0
        releaseURL = try c.decodeIfPresent(String.self, forKey: .releaseURL) ?? ""
    }
}

// The plan types give the prompt of "Copy prompt" what it needs
// (Places/Opener.swift, Copied.agentPrompt); their fields already have the
// names of the protocols.
extension PlanFolder: PromptPlanFolder {}
extension PlanStep: PromptPlanStep {}
extension PlanPackage: PromptPlanPackage {}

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
public struct NotCheckedEntry: Decodable, Sendable, Equatable {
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
/// with fractional seconds only when the time has them. On macOS 26 one
/// ISO8601FormatStyle reads both forms, but on macOS 15 the style with
/// fractional seconds refuses a time without them and the style without
/// refuses a fraction, so the app tries one style and then the other
/// (ruling R493). The fractional style goes first, so a fraction is kept.
@Sendable
func decodeEngineDate(_ decoder: any Decoder) throws -> Date {
    let text = try decoder.singleValueContainer().decode(String.self)
    if let date = try? Date(text, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: true)) {
        return date
    }
    do {
        return try Date(text, strategy: Date.ISO8601FormatStyle())
    } catch {
        throw DecodingError.dataCorrupted(
            .init(codingPath: decoder.codingPath, debugDescription: "not an RFC 3339 time: \(text)"))
    }
}
