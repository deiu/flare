import Foundation

// The model of the JSON that `flare-engine scan --format json` writes
// (internal/finding/output.go and internal/things/things.go). It decodes only
// the fields that the app uses, so a new engine field never breaks the app
// (app stages design, section 3).

/// The schema version of the engine output that this app knows. Any other
/// version gives "Flare needs an update" (app stages design, section 3).
/// Schema 4 put the Docker things into one group thing (Docker group design,
/// ruling R568), a change that is not additive: an app of schema 3 would
/// show the group as one thing with no entries.
let knownSchema = 4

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
    /// True when the docker area found no Docker on this Mac. The engine
    /// then lists no "Docker was not running" entry, and its images still
    /// count as not read. False from an engine older than this field.
    public let dockerNotInstalled: Bool
    /// The feed shards that the sync of this scan could not update, with
    /// the reason for each. Their records may be old, so the engine counts
    /// the scan as not complete; the Health page says so.
    public let stale: [String: String]
    /// `things`, `ignored` and `advisories` can be set only inside FlareKit,
    /// so that `previewed(_:as:now:)` can make a copy with fewer things and
    /// every other field as the engine gave it, also a field added later.
    public internal(set) var things: [Thing]
    /// The findings with no upgrade to run, excluded from `things` by the
    /// engine. Empty when absent or null (an older engine or no advisory).
    public internal(set) var advisories: [Advisory]
    /// Outgoing network events and passive leak-surface checks shown in the
    /// Network view, kept apart from CVE updates. Empty when absent or null.
    public internal(set) var networkItems: [NetworkItem]
    /// The plain sentence of each reason and not checked code in this output.
    public let texts: [String: String]
    public let notChecked: [NotCheckedEntry]
    public let errors: [String]
    /// The one notification of a scan that recorded alerts (`--notify`);
    /// nil for a scan with no alert and for a scan without `--notify`.
    public let banner: Banner?
    /// The alerts that the banner stands for; empty for a scan with
    /// `--keep-state` (R670).
    public let notifications: [EngineNotification]
    /// The things that the person ignored and that are not in `things`
    /// (popover redesign, R540). Empty from an engine, or a saved output,
    /// older than this field.
    public internal(set) var ignored: [IgnoredThing]
    /// The Today things done and left, by place ("mac" and "code"). Empty
    /// from an output that has none.
    public let progress: [String: PlaceProgress]
    /// The things that a scan found done (internal/things/progress.go). The
    /// app reads them for the result of a check: only a done row says that
    /// a thing is fixed (R674). Empty from an output that has none.
    public let done: [DoneThing]
    /// When each area's part of the output was scanned (R671). A check of
    /// one area merges into the saved output, so `generated` stays the time
    /// of the last full scan. Empty from an output with no such map, whose
    /// areas all count at `generated`.
    public let areaScans: [String: Date]
    /// The feed seq that the scan synced; 0 from an engine older than it.
    public let feedSeq: Int64
    /// Set only on the output of a check (R672); nil on every other output.
    public let check: CheckBlock?

    // The JSON names are written out and no key strategy is used, because
    // a key strategy of JSONDecoder may also rewrite the keys of the texts
    // map, which are reason codes such as "may_be_behind".
    enum CodingKeys: String, CodingKey {
        case schema, generated, things, advisories, texts, errors, banner, notifications, stale, ignored, progress, done,
            check
        case networkItems = "network"
        case areaScans = "area_scans"
        case feedSeq = "feed_seq"
        case feedGenerated = "feed_generated"
        case feedExpires = "feed_expires"
        case feedChecked = "feed_checked"
        case feedSource = "feed_source"
        case failedAreas = "failed_areas"
        case dockerNotInstalled = "docker_not_installed"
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
        // (omitempty); "" also reads as nil, so the status view never shows
        // "Feed:" with no name after it.
        let source = try c.decodeIfPresent(String.self, forKey: .feedSource)
        feedSource = source?.isEmpty == false ? source : nil
        failedAreas = try c.decodeIfPresent([String].self, forKey: .failedAreas) ?? []
        // The engine leaves the field out when Docker may be there
        // (omitempty).
        dockerNotInstalled = try c.decodeIfPresent(Bool.self, forKey: .dockerNotInstalled) ?? false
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
        done = try c.decodeIfPresent([DoneThing].self, forKey: .done) ?? []
        areaScans = try c.decodeIfPresent([String: Date].self, forKey: .areaScans) ?? [:]
        feedSeq = try c.decodeIfPresent(Int64.self, forKey: .feedSeq) ?? 0
        check = try c.decodeIfPresent(CheckBlock.self, forKey: .check)
        // Things stay required: an output without them would show the
        // all-clear view for a scan that the app cannot read.
        things = try c.decode([Thing].self, forKey: .things)
        // Advisories are optional in schema 4: an older output or null reads
        // as none.
        advisories = try c.decodeIfPresent([Advisory].self, forKey: .advisories) ?? []
        // Network items are optional in schema 4: an older output or null reads
        // as none.
        networkItems = try c.decodeIfPresent([NetworkItem].self, forKey: .networkItems) ?? []
    }
}

/// NetworkItem is one outgoing network event or passive leak-surface finding
/// decoded from `Output.Network` (`internal/network/item.go`). Keeping it
/// separate from `Thing` lets the Network view draw flow rows and a flow pane
/// without blending into CVE updates.
public struct NetworkItem: Decodable, Identifiable, Equatable, Sendable {
    public let id: String
    /// Only live rows carry the individual attempts the person can mark reviewed.
    /// They never go into the scan database.
    let occurrences: [UUID]
    /// A provider report can count many sightings under one review ID.
    let attemptCount: Int
    /// A tool row groups the exact destinations that can be reviewed separately.
    let destinations: [NetworkItem]
    /// `"event"` for runtime monitored runs, `"exposure"` for passive checks.
    public let kind: String
    /// Scan area (`"docker"`, `"code"`, `"mac"`).
    public let area: String
    /// `"blocked"`, `"observed"`, `"allowed"`, or `"passive"`.
    public let verdict: String
    public let urgent: Bool
    public let notSure: Bool
    public let target: String
    public let origin: String
    public let originSub: String
    public let targetSub: String
    public let flowLabel: String
    public let flowMeta: String
    public let badge: String
    public let summary: String
    public let seenAt: Date?
    public let details: [NetworkDetail]
    public let steps: [String]
    public let snippet: String
    public let host: String
    public let bytesSent: Int64
    public let bytesRecv: Int64
    public let thingID: String

    enum CodingKeys: String, CodingKey {
        case id, kind, area, verdict, urgent, target, origin, badge, summary, details, steps, snippet, host
        case notSure = "not_sure"
        case originSub = "origin_sub"
        case targetSub = "target_sub"
        case flowLabel = "flow_label"
        case flowMeta = "flow_meta"
        case seenAt = "seen_at"
        case bytesSent = "bytes_sent"
        case bytesRecv = "bytes_recv"
        case thingID = "thing_id"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        occurrences = []
        attemptCount = 0
        destinations = []
        id = try c.decode(String.self, forKey: .id)
        kind = try c.decode(String.self, forKey: .kind)
        area = try c.decode(String.self, forKey: .area)
        verdict = try c.decode(String.self, forKey: .verdict)
        urgent = try c.decodeIfPresent(Bool.self, forKey: .urgent) ?? false
        notSure = try c.decodeIfPresent(Bool.self, forKey: .notSure) ?? false
        target = try c.decode(String.self, forKey: .target)
        origin = try c.decode(String.self, forKey: .origin)
        originSub = try c.decodeIfPresent(String.self, forKey: .originSub) ?? ""
        targetSub = try c.decodeIfPresent(String.self, forKey: .targetSub) ?? ""
        flowLabel = try c.decodeIfPresent(String.self, forKey: .flowLabel) ?? ""
        flowMeta = try c.decodeIfPresent(String.self, forKey: .flowMeta) ?? ""
        badge = try c.decodeIfPresent(String.self, forKey: .badge) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        seenAt = try c.decodeIfPresent(Date.self, forKey: .seenAt)
        details = try c.decodeIfPresent([NetworkDetail].self, forKey: .details) ?? []
        steps = try c.decodeIfPresent([String].self, forKey: .steps) ?? []
        snippet = try c.decodeIfPresent(String.self, forKey: .snippet) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        bytesSent = try c.decodeIfPresent(Int64.self, forKey: .bytesSent) ?? 0
        bytesRecv = try c.decodeIfPresent(Int64.self, forKey: .bytesRecv) ?? 0
        thingID = try c.decodeIfPresent(String.self, forKey: .thingID) ?? ""
    }
}

/// NetworkDetail is one structured trace step or fact row in the Network detail pane.
public struct NetworkDetail: Decodable, Equatable, Sendable {
    public let label: String
    public let value: String
    /// `""`, `"stop"`, or `"warn"`.
    public let tone: String

    enum CodingKeys: String, CodingKey {
        case label, value, tone
    }

    public init(label: String, value: String, tone: String = "") {
        self.label = label
        self.value = value
        self.tone = tone
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        label = try c.decode(String.self, forKey: .label)
        value = try c.decode(String.self, forKey: .value)
        tone = try c.decodeIfPresent(String.self, forKey: .tone) ?? ""
    }
}

/// Advisory is a known vulnerability with no upgrade to run: Flare cannot
/// verify it against the installed version, or the version is affected and
/// the data names no upgrade target yet. The engine excludes these from
/// `things` and supplies them here, so the app shows them in their own
/// neutral list and never reclassifies them.
public struct Advisory: Decodable, Identifiable, Sendable {
    public let key: String
    /// Matches `Thing.id` (or a Docker entry's `id`) when the same item also
    /// has actionable updates in `things`.
    public let thingID: String
    /// The scan area (`mac`, `code`, `docker`).
    public let area: String
    /// The app, repo, Docker entry or formula name. A repo gives its name,
    /// not the package's.
    public let name: String
    /// The installed version, or empty when the items' copies differ.
    public let version: String
    /// Where Flare found the item (a repo or app path, or an image).
    public let location: String
    /// A quiet label such as Homebrew; empty for an app or a repo.
    public let context: String
    /// The flaws of this item, one for each vulnerability.
    public let flaws: [AdvisoryFlaw]

    public var id: String { key }

    enum CodingKeys: String, CodingKey {
        case key, area, name, version, location, context, flaws
        case thingID = "thing_id"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        key = try c.decode(String.self, forKey: .key)
        thingID = try c.decode(String.self, forKey: .thingID)
        area = try c.decode(String.self, forKey: .area)
        name = try c.decode(String.self, forKey: .name)
        version = try c.decode(String.self, forKey: .version)
        location = try c.decode(String.self, forKey: .location)
        context = try c.decode(String.self, forKey: .context)
        flaws = try c.decodeIfPresent([AdvisoryFlaw].self, forKey: .flaws) ?? []
    }
}

/// AdvisoryFlaw is one flaw of an advisory item, with the engine's reason for
/// it. `confirmed` is true only when Flare proved the installed copy is
/// affected (no upgrade target yet); it defaults to false (doubt) when absent,
/// so an output without it never claims a certainty.
public struct AdvisoryFlaw: Decodable, Identifiable, Sendable {
    public let flaw: Flaw
    public let confirmed: Bool
    /// The engine's plain-language explanation of this flaw.
    public let reason: String

    public var id: String { flaw.id }

    enum CodingKeys: String, CodingKey {
        case flaw, confirmed, reason
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        flaw = try c.decode(Flaw.self, forKey: .flaw)
        confirmed = try c.decodeIfPresent(Bool.self, forKey: .confirmed) ?? false
        reason = try c.decode(String.self, forKey: .reason)
    }
}

extension ScanOutput {
    /// Every thing of the output that the app can find by its ID: the
    /// things of the main list, then the entries of the Docker group. An
    /// entry is a thing of its own (ruling R553) that the output holds only
    /// inside the group (R568), and its open entry in the Docker pane, its
    /// Ignore and the click on a notification of its flaws all find it by
    /// its ID.
    public var allThings: [Thing] {
        things + things.flatMap { $0.docker?.entries ?? [] }
    }
}

extension ScanOutput {
    /// The time of the scan that made the part of the output that holds
    /// things of `kind`: the time of its area (R671), else `generated`.
    public func partTime(of kind: String) -> Date {
        areaScans[ScanArea.of(kind: kind).rawValue] ?? generated
    }
}

/// DoneThing is a thing that a scan found done (internal/things/progress.go).
public struct DoneThing: Decodable, Sendable, Equatable {
    public let id: String
    public let name: String
    public let place: String
    public let kind: String
    public let when: String
    public let doneAt: Date
    /// How many findings the thing had when it was last stored; nil for an
    /// output of an engine before R723. A finding is one flaw in one copy of
    /// a package, so this count can be higher than the flaw count of the
    /// thing (R734).
    public let findingCount: Int?
    /// True when the scan that found the thing done saves no state (a dry
    /// scan of an agent): `doneAt` is the time of that scan and moves with
    /// each such scan until the app records it (R723).
    public let notRecorded: Bool

    enum CodingKeys: String, CodingKey {
        case id, name, place, kind, when
        case doneAt = "done_at"
        case findingCount = "finding_count"
        case notRecorded = "not_recorded"
    }

    // The engine leaves `not_recorded` out when it is false (omitempty), and
    // an older engine gives neither key, so both are read as optional.
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decode(String.self, forKey: .name)
        place = try c.decode(String.self, forKey: .place)
        kind = try c.decode(String.self, forKey: .kind)
        when = try c.decode(String.self, forKey: .when)
        doneAt = try c.decode(Date.self, forKey: .doneAt)
        findingCount = try c.decodeIfPresent(Int.self, forKey: .findingCount)
        notRecorded = try c.decodeIfPresent(Bool.self, forKey: .notRecorded) ?? false
    }
}

/// CheckBlock is what a check of one area says about itself (R672): which
/// things of the area it could not check, with the reason of each.
public struct CheckBlock: Decodable, Sendable {
    /// The checked area; nil for an area that a later engine adds.
    public let area: ScanArea?
    /// The ID of each thing that the check kept as not checked, with its reason.
    public let notChecked: [String: String]
    /// The error lines of the check, with the area in front ("docker: ...").
    /// The merged output keeps the error lines of the last whole scan, so
    /// only these say that the check itself met an error.
    public let errors: [String]
    /// The feed seq that the check's sync stored.
    public let feedSeq: Int64

    enum CodingKeys: String, CodingKey {
        case area
        case notChecked = "not_checked"
        case errors
        case feedSeq = "feed_seq"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        area = try c.decodeIfPresent(String.self, forKey: .area).flatMap(ScanArea.init(rawValue:))
        notChecked = try c.decodeIfPresent([String: String].self, forKey: .notChecked) ?? [:]
        errors = try c.decodeIfPresent([String].self, forKey: .errors) ?? []
        feedSeq = try c.decodeIfPresent(Int64.self, forKey: .feedSeq) ?? 0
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
    /// The flaws of the thing by level, for the pane; nil from an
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
    /// The sections and entries of the Docker group; nil for every thing
    /// that is not the group (kind `docker`, ruling R568).
    public let docker: DockerGroup?
    /// What an entry of the Docker group says on top of its thing; nil for
    /// every thing that is not an entry (kind `docker_entry`).
    public let dockerEntry: DockerEntry?
    /// The installed version when the findings of the thing agree on one,
    /// else "". Only `updatedFrom` (the version before) and `updatedAt` (when
    /// the scan saw the change) mark an update. The "Updated" note of a
    /// check result needs all three.
    public let version: String
    public let updatedFrom: String
    public let updatedAt: Date?

    enum CodingKeys: String, CodingKey {
        case id, place, kind, name, location, when, reason, detail, effort, version
        case updatedFrom = "updated_from"
        case updatedAt = "updated_at"
        case action, actions, flaws, critical, counts, note, plan
        case dependabotURL = "dependabot_url"
        case about = "description"
        case releaseNotesURL = "release_notes_url"
        case notSure = "not_sure"
        case tomorrowUntil = "tomorrow_until"
        case notChecked = "not_checked"
        case flawList = "flaw_list"
        case findingKeys = "finding_keys"
        case docker
        case dockerEntry = "docker_entry"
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
        // The engine leaves both out of every other thing (omitempty).
        docker = try c.decodeIfPresent(DockerGroup.self, forKey: .docker)
        dockerEntry = try c.decodeIfPresent(DockerEntry.self, forKey: .dockerEntry)
        // The engine leaves `updatedFrom` and `updatedAt` out of a thing that was
        // not updated, and `version` out when the findings do not agree on one.
        version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
        updatedFrom = try c.decodeIfPresent(String.self, forKey: .updatedFrom) ?? ""
        updatedAt = try c.decodeIfPresent(Date.self, forKey: .updatedAt)
    }
}

/// PlanFolder is the plan of one project folder: one lock file or one go.mod
/// (internal/things/plan.go; the Dockerfiles moved to the Docker group,
/// ruling R566). Every field reads as none when it is missing, so a plan
/// from a later engine with a field less still shows.
public struct PlanFolder: Decodable, Sendable, Hashable {
    /// The absolute path of the folder.
    public let folder: String
    /// The folder relative to the repo, "" at the repo root. A folder
    /// outside the repo folder (a linked Git worktree outside the main
    /// folder) has its absolute path here, so the header shows that path.
    public let relative: String
    /// npm, pnpm, yarn, uv, poetry, pipenv, pip or go, or "" when Flare does
    /// not know the tool of the lock file.
    public let tool: String
    /// The base name of the lock file, or "" when the plan has none.
    public let lockFile: String
    public let steps: [PlanStep]
    /// The last line of the folder: test, commit and scan again.
    public let closing: String
    /// The absolute folders of linked Git worktrees that need the same steps
    /// as this folder, or none. The engine leaves them out as folders.
    public let sameIn: [String]
    /// What to do about a folder in a linked Git worktree that the engine kept
    /// as a folder of its own, with the branch of the worktree in the words,
    /// or "" for a folder of the main tree.
    public let worktreeNote: String

    enum CodingKeys: String, CodingKey {
        case folder, relative, tool, steps, closing
        case lockFile = "lock_file"
        case sameIn = "same_in"
        case worktreeNote = "worktree_note"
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
        sameIn = try c.decodeIfPresent([String].self, forKey: .sameIn) ?? []
        worktreeNote = try c.decodeIfPresent(String.self, forKey: .worktreeNote) ?? ""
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
    /// empty when there are none. A pip step has one, because its fix is
    /// the pin change in a note and it has no command (ruling R176), and the
    /// last step of an npm or pnpm folder has the test and build scripts of
    /// its package.json (ruling R721).
    public let checks: [String]
    /// The commands again, in the same order, in the form that keeps the
    /// cooldown of the repo (`--before`), and that cooldown in days; empty
    /// and 0 for a step with none, and from an older engine (ruling R728).
    /// The person runs one form of the commands, not both.
    public let cooldownCommands: [String]
    public let cooldownDays: Int
    /// The override snippet of the tool for a refresh step, or "".
    public let override: String
    public let packages: [PlanPackage]
    /// The most urgent tier of the packages of the step (`notify`, `top`,
    /// `list` or `hidden`), or "" from an engine that does not give it.
    public let tier: String

    enum CodingKeys: String, CodingKey {
        case kind, title, commands, notes, checks, override, packages, tier
        case cooldownCommands = "cooldown_commands"
        case cooldownDays = "cooldown_days"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        commands = try c.decodeIfPresent([String].self, forKey: .commands) ?? []
        notes = try c.decodeIfPresent([String].self, forKey: .notes) ?? []
        // An output saved by an engine older than the checks has no field.
        checks = try c.decodeIfPresent([String].self, forKey: .checks) ?? []
        cooldownCommands = try c.decodeIfPresent([String].self, forKey: .cooldownCommands) ?? []
        cooldownDays = try c.decodeIfPresent(Int.self, forKey: .cooldownDays) ?? 0
        override = try c.decodeIfPresent(String.self, forKey: .override) ?? ""
        packages = try c.decodeIfPresent([PlanPackage].self, forKey: .packages) ?? []
        tier = try c.decodeIfPresent(String.self, forKey: .tier) ?? ""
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
    /// The most urgent tier of the flaws that this step fixes for the
    /// package, or "". A package in two steps has one tier in each.
    public let tier: String

    enum CodingKeys: String, CodingKey {
        case name, from, to, via, dev, malicious, manifest, line, tier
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
        tier = try c.decodeIfPresent(String.self, forKey: .tier) ?? ""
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
/// flaws of the pane.
public struct Flaw: Decodable, Sendable, Identifiable {
    /// The vulnerability ID. Only the flaw rows of the pane show it (ruling
    /// of the stage 1 polish plan).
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
    /// True when Flare is not sure that the flaw applies to this thing; the
    /// engine leaves it out when it is sure.
    public let notSure: Bool
    /// True when the upgrade target is unknown in the data (check_advisory):
    /// `fixed` is empty in that case too, and the app must not call it "no
    /// fix yet" (ruling R450).
    public let fixUnknown: Bool

    enum CodingKeys: String, CodingKey {
        case id, title, level, exploited, likely, fixed, url, malicious
        case notSure = "not_sure"
        case fixUnknown = "fix_unknown"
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
        notSure = try c.decodeIfPresent(Bool.self, forKey: .notSure) ?? false
        fixUnknown = try c.decodeIfPresent(Bool.self, forKey: .fixUnknown) ?? false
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

/// DockerGroup is the view of the Docker group (internal/things/compose.go,
/// ruling R569): the Dockerfiles by repo, the containers and the Compose
/// lines that no container runs, the images built on this Mac with no repo,
/// the packages with no fix, the images whose use Flare cannot tell, the
/// unused images, and the FROM lines that Flare cannot check. Each entry is
/// a whole thing. Every list reads as none when it is missing, so a group
/// from a later engine with a section less still shows.
public struct DockerGroup: Decodable, Sendable {
    public let summary: DockerSummary
    public let repos: [DockerRepo]
    public let containers: [Thing]
    public let built: [Thing]
    public let noFix: [Thing]
    public let other: [Thing]
    public let unused: [Thing]
    public let notChecked: [DockerFrom]
    /// True when Docker did not answer in the scan: the image entries are
    /// the kept ones of the last scan that saw them, and the view says
    /// "Docker is not running" in place of the FROM lines not pulled.
    public let dockerOff: Bool
    /// The entry IDs in the engine's order, the most urgent first, which is
    /// not the order of the view. The main entry is the first of it that
    /// shows (shownDockerGroup). Empty from an engine older than it.
    public let order: [Thing.ID]

    enum CodingKeys: String, CodingKey {
        case summary, repos, containers, built, other, unused, order
        case noFix = "no_fix"
        case notChecked = "not_checked"
        case dockerOff = "docker_off"
    }
}

// The decoders sit in extensions, so each type keeps its memberwise init,
// which shownDockerGroup uses to make a group without the entries of the
// pending ignores.
extension DockerGroup {
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        summary = try c.decodeIfPresent(DockerSummary.self, forKey: .summary) ?? DockerSummary()
        repos = try c.decodeIfPresent([DockerRepo].self, forKey: .repos) ?? []
        containers = try c.decodeIfPresent([Thing].self, forKey: .containers) ?? []
        built = try c.decodeIfPresent([Thing].self, forKey: .built) ?? []
        noFix = try c.decodeIfPresent([Thing].self, forKey: .noFix) ?? []
        other = try c.decodeIfPresent([Thing].self, forKey: .other) ?? []
        unused = try c.decodeIfPresent([Thing].self, forKey: .unused) ?? []
        notChecked = try c.decodeIfPresent([DockerFrom].self, forKey: .notChecked) ?? []
        dockerOff = try c.decodeIfPresent(Bool.self, forKey: .dockerOff) ?? false
        order = try c.decodeIfPresent([Thing.ID].self, forKey: .order) ?? []
    }

    /// The entries of the group in the order of its view (ruling R569):
    /// each repo with its FROM lines and then the images built from it,
    /// then the containers, the images built with no repo, the packages
    /// with no fix, the other images and the unused images. It is the order
    /// of `Flatten` in internal/things/compose.go.
    public var entries: [Thing] {
        repos.flatMap { $0.lines.flatMap(\.entries) + $0.built } + containers + built + noFix + other + unused
    }
}

/// DockerSummary holds the counts of the short line of the group row
/// (ruling R569): the Dockerfiles and the repos with an entry, the running
/// and the stopped containers of the containers entries, and the images of
/// the unused entry.
public struct DockerSummary: Decodable, Sendable, Equatable {
    public var dockerfiles = 0
    public var repos = 0
    public var running = 0
    public var stopped = 0
    public var unusedImages = 0

    enum CodingKeys: String, CodingKey {
        case dockerfiles, repos, running, stopped
        case unusedImages = "unused_images"
    }
}

extension DockerSummary {
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dockerfiles = try c.decodeIfPresent(Int.self, forKey: .dockerfiles) ?? 0
        repos = try c.decodeIfPresent(Int.self, forKey: .repos) ?? 0
        running = try c.decodeIfPresent(Int.self, forKey: .running) ?? 0
        stopped = try c.decodeIfPresent(Int.self, forKey: .stopped) ?? 0
        unusedImages = try c.decodeIfPresent(Int.self, forKey: .unusedImages) ?? 0
    }
}

/// DockerRepo is one repo of the "Dockerfiles" section: its FROM lines, and
/// the images built on this Mac that Flare links to it (ruling R561).
public struct DockerRepo: Decodable, Sendable {
    public let name: String
    /// The absolute path of the repo folder.
    public let location: String
    public let lines: [DockerLine]
    public let built: [Thing]

    enum CodingKeys: String, CodingKey {
        case name, location, lines, built
    }
}

extension DockerRepo {
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        location = try c.decodeIfPresent(String.self, forKey: .location) ?? ""
        lines = try c.decodeIfPresent([DockerLine].self, forKey: .lines) ?? []
        built = try c.decodeIfPresent([Thing].self, forKey: .built) ?? []
    }
}

/// DockerLine is one FROM line of a Dockerfile with its tag and pull
/// entries (ruling R554). Two stages that start from one ref are two lines,
/// so a view keys a line by its Dockerfile, its stage ID and its ref.
public struct DockerLine: Decodable, Sendable {
    public let dockerfile: String
    /// The stage of the line, its name else its index; "" from an engine
    /// that does not write it.
    public let stageID: String
    /// The reference as the line writes it.
    public let ref: String
    /// `shipped`, or `build` for a stage that only builds ("Build stage, not
    /// shipped").
    public let stage: String
    public let entries: [Thing]

    enum CodingKeys: String, CodingKey {
        case dockerfile, ref, stage, entries
        case stageID = "stage_id"
    }
}

extension DockerLine {
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dockerfile = try c.decodeIfPresent(String.self, forKey: .dockerfile) ?? ""
        stageID = try c.decodeIfPresent(String.self, forKey: .stageID) ?? ""
        ref = try c.decodeIfPresent(String.self, forKey: .ref) ?? ""
        stage = try c.decodeIfPresent(String.self, forKey: .stage) ?? ""
        entries = try c.decodeIfPresent([Thing].self, forKey: .entries) ?? []
    }
}

/// DockerFrom is a FROM line whose image is not on this Mac (ruling R565),
/// with the `docker pull` that lets the next scan check it. The engine gives
/// one row for each stage, so two rows can name the same Dockerfile and ref:
/// they are no identity for a view.
public struct DockerFrom: Decodable, Sendable, Equatable {
    public let dockerfile: String
    public let ref: String
    public let repo: String
    /// The command, or "" when the ref fails the check of ruling R562.
    public let command: String

    enum CodingKeys: String, CodingKey {
        case dockerfile, ref, repo, command
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dockerfile = try c.decodeIfPresent(String.self, forKey: .dockerfile) ?? ""
        ref = try c.decodeIfPresent(String.self, forKey: .ref) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
    }
}

/// DockerEntry is what an entry of the Docker group says on top of its
/// thing (internal/things/docker.go): which FROM line, image or package it
/// is about, the containers of its image, the other entries that use its
/// images (ruling R555), and its commands. The app never runs a command.
public struct DockerEntry: Decodable, Sendable {
    /// The entry kind: from_tag, from_pull, containers, compose, built,
    /// no_fix, image or unused. It stays a string, so a kind that a later
    /// engine adds still shows.
    public let entry: String
    public let dockerfile: String
    public let repo: String
    public let ref: String
    /// `shipped` or `build` for a FROM line entry, "" for the others.
    public let stage: String
    /// The stage of a FROM line entry, its name else its index, or "".
    public let stageID: String
    /// The source package of a no_fix entry, or "".
    public let package: String
    public let images: [String]
    /// The IDs of the entries that own the findings of this entry's images.
    public let alsoUsedBy: [String]
    public let containers: [DockerContainer]
    public let commands: [DockerCommand]

    enum CodingKeys: String, CodingKey {
        case entry, dockerfile, repo, ref, stage, package, images, containers, commands
        case stageID = "stage_id"
        case alsoUsedBy = "also_used_by"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        // The engine leaves every empty field out (omitempty), and Go
        // writes a nil list as null; both read as none.
        entry = try c.decodeIfPresent(String.self, forKey: .entry) ?? ""
        dockerfile = try c.decodeIfPresent(String.self, forKey: .dockerfile) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        ref = try c.decodeIfPresent(String.self, forKey: .ref) ?? ""
        stage = try c.decodeIfPresent(String.self, forKey: .stage) ?? ""
        stageID = try c.decodeIfPresent(String.self, forKey: .stageID) ?? ""
        package = try c.decodeIfPresent(String.self, forKey: .package) ?? ""
        images = try c.decodeIfPresent([String].self, forKey: .images) ?? []
        alsoUsedBy = try c.decodeIfPresent([String].self, forKey: .alsoUsedBy) ?? []
        containers = try c.decodeIfPresent([DockerContainer].self, forKey: .containers) ?? []
        commands = try c.decodeIfPresent([DockerCommand].self, forKey: .commands) ?? []
    }
}

/// DockerContainer is one container of the image of an entry.
public struct DockerContainer: Decodable, Sendable, Equatable {
    public let name: String
    /// The state that Docker gives, such as `running` or `exited`.
    public let state: String
    /// The folder of its Compose project, or "".
    public let folder: String
    /// True when the container listens on an address other than loopback.
    public let exposed: Bool

    enum CodingKeys: String, CodingKey {
        case name, state, folder, exposed
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        folder = try c.decodeIfPresent(String.self, forKey: .folder) ?? ""
        exposed = try c.decodeIfPresent(Bool.self, forKey: .exposed) ?? false
    }
}

/// DockerCommand is one command of an entry and the folder to run it in.
/// The folder is never part of the command: the app copies the two as
/// `cd '<folder>' && <command>`, as for a plan (ruling R562).
public struct DockerCommand: Decodable, Sendable, Equatable {
    /// The folder, or "" for a command that runs anywhere.
    public let folder: String
    public let command: String

    enum CodingKeys: String, CodingKey {
        case folder, command
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        folder = try c.decodeIfPresent(String.self, forKey: .folder) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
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
