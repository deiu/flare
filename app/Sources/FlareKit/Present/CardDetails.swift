import Foundation

// The details block of the card of the main view (owner, 2026-11-19, ruling
// R749): the count chips and a few short lines of what the fix changes, in
// place of the fix steps and commands of R544 and R697. The owner found the
// steps of little help on the card, so the card says what is affected, how
// bad it is and how much work the fix is, and "Details" keeps every step and
// command. It holds no view code, so a test reads it without drawing.

/// CardDetails is what the details block of the card shows.
struct CardDetails: Equatable {
    /// The count chips of the thing whose words the card says (R696).
    let chips: [CountChip]
    /// At most cardFixLimit fix lines, then one line that counts the rest,
    /// then for the Docker group one line that counts its other entries.
    let lines: [CardDetail]
}

/// CardDetail is one line of the details block.
enum CardDetail: Equatable {
    /// One package of the fix plan of a repo, from the fields of the plan
    /// and never from a step title. `dev` is true when only development
    /// dependencies bring the package in, in every place of the plan.
    case package(name: String, from: String, to: String, malicious: Bool, dev: Bool)
    /// A fix of a thing with no plan that the title of the card does not
    /// already say: the title of one of its other actions.
    case fix(String)
    /// The fix lines that the card left out, which Details shows.
    case more(Int, of: CardMoreKind)
    /// The other entries of the Docker group, which its view shows.
    case otherEntries(Int)
}

/// CardMoreKind says what the line of the rest counts.
enum CardMoreKind: Equatable {
    case packages, fixes
}

/// The most fix lines that the block shows. With the chips (one or two
/// rows) and the line of the rest, the block stays as tall as the 4 step
/// lines of R544 were, so "Then" stays above the fold of a 13 inch screen.
let cardFixLimit = 2

/// cardDetails gives the details block of the card of `thing`. The Docker
/// group card takes the chips and the lines of its main entry, as it takes
/// its words (R571), and counts the other entries that show. A repo with a
/// plan (DetailView.showsPlan, so the card and the detail view agree on what
/// a plan is) gives its packages; any other thing gives the titles of its
/// other actions (cardFixTitles).
///
/// `lower: false` for the chips: the card shows the number of flaws nowhere
/// else, so it needs the chip of the total, and the chips of the levels
/// under high would only make the block taller (R696 leaves those to the
/// flaw rows of the detail view).
func cardDetails(_ thing: Thing, group: ShownDockerGroup? = nil) -> CardDetails {
    let words = group?.main ?? thing
    var lines = DetailView.showsPlan(words) ? cardPackageLines(words) : cardFixTitles(words)
    if let group, group.entries.count > 1 {
        lines.append(.otherEntries(group.entries.count - 1))
    }
    return CardDetails(chips: countChips(words, lower: false), lines: lines)
}

/// tierRank orders the tiers of the plan, the most urgent highest, as
/// `tierRank` in internal/things/things.go does; a tier that the app does not
/// know, and the "" of an older engine, rank last.
private let tierRank: [String: Int] = ["notify": 4, "top": 3, "list": 2, "hidden": 1]

/// cardPackageLines gives the package lines of a repo plan: each package
/// once, the most urgent tier first and then in the order of the plan, at
/// most cardFixLimit, and then the count of the rest.
///
/// A package counts once by its name and installed version: a package with
/// fixes in its own major and in another is in two steps (R608), with two
/// target versions, and the folders of the plan and their `same_in` worktree
/// folders repeat the same packages. The line kept is the one of the most
/// urgent tier, and with equal tiers the first in the plan, which is the
/// update in its own major, because the engine puts the update step before
/// the major step. Two installed versions of one name are two copies and two
/// lines.
private func cardPackageLines(_ thing: Thing) -> [CardDetail] {
    struct Row {
        var package: PlanPackage
        var name: String
        var rank: Int
        var index: Int
        var dev: Bool
    }
    var rows: [Row] = []
    var byKey: [String: Int] = [:]
    var index = 0
    for folder in thing.plan {
        for step in folder.steps {
            for package in step.packages {
                defer { index += 1 }
                let key = package.name + "\u{0}" + package.from
                let rank = tierRank[package.tier] ?? 0
                guard let at = byKey[key] else {
                    byKey[key] = rows.count
                    rows.append(Row(package: package, name: cardPackageName(package, step: step), rank: rank, index: index, dev: package.dev))
                    continue
                }
                // A package is dev only when no place of the plan brings it
                // in as a runtime dependency.
                rows[at].dev = rows[at].dev && package.dev
                if rank > rows[at].rank {
                    rows[at].package = package
                    rows[at].name = cardPackageName(package, step: step)
                    rows[at].rank = rank
                }
            }
        }
    }
    // The index breaks ties, so the order never depends on a stable sort.
    rows.sort { ($0.rank, -$0.index) > ($1.rank, -$1.index) }
    var lines: [CardDetail] = rows.prefix(cardFixLimit).map {
        .package(name: $0.name, from: $0.package.from, to: $0.package.to, malicious: $0.package.malicious, dev: $0.dev)
    }
    if rows.count > cardFixLimit {
        lines.append(.more(rows.count - cardFixLimit, of: .packages))
    }
    return lines
}

/// cardPackageName gives the name of a package line. The Go version of a
/// go.mod is the package `stdlib` (or `toolchain`) of the step of kind
/// `other` (internal/things/plan.go, goVersion and otherSteps, R651): the
/// detail view names it in the step title "Update Go to X", which the card
/// does not show, so the card names it "Go".
private func cardPackageName(_ package: PlanPackage, step: PlanStep) -> String {
    step.kind == "other" && (package.name == "stdlib" || package.name == "toolchain") ? "Go" : package.name
}

/// cardFixTitles gives the fix lines of a thing with no plan: the titles of
/// its actions that the title of the card does not already say. The card
/// title is the action title of every thing but a repo (rowTitle), so a
/// thing with one action gets no line, and the other actions (another major,
/// one formula of the Homebrew group) say what else the update changes. A
/// repo of an older engine has no plan, and its title is its name, so its
/// own action title is a line too.
///
/// The main view never shows a vulnerability ID (spec 2), so a title that
/// names a flaw of the thing or holds a link is not shown (isVisibleStep),
/// and neither is the title of a `check_advisory` action, which can name the
/// advisory. Such a title still counts in the line of the rest, so the card
/// never hides that Details holds more (hide-only-on-evidence).
private func cardFixTitles(_ thing: Thing) -> [CardDetail] {
    let shownTitle = rowTitle(thing).title
    var seen: Set<String> = [shownTitle]
    var candidates: [Action] = []
    for action in (thing.kind == "repo" ? [thing.action] : []) + DetailView.otherActions(of: thing) {
        if seen.insert(action.title).inserted {
            candidates.append(action)
        }
    }
    let shown = candidates.filter { $0.type != "check_advisory" && isVisibleStep($0.title, thing) }
        .prefix(cardFixLimit).map(\.title)
    var lines: [CardDetail] = shown.map { .fix($0) }
    if candidates.count > shown.count {
        lines.append(.more(candidates.count - shown.count, of: .fixes))
    }
    return lines
}

/// cardVersionWords gives the versions of a package line: "from → to".
/// The engine leaves `to` empty in more than one case: for every package of
/// a remove step (packageOf in internal/things/plan.go), and for a package
/// of an other step whose fix is unknown (the Go version, an advisory to
/// check, a last_affected bound; classify sets `to` to the fix of the action,
/// which is "" then). A malicious package says "remove", because the card
/// has no tag for it and the fix is known. Any other empty `to` gives only
/// the installed version and makes no claim about a fix: the `to` of a
/// package does not tell "no fix exists" from "the fix is unknown" (only the
/// kind of its step does), so "no fix yet" could be
/// false (R450, doubt-means-not-sure), and Details says which it is. An
/// empty installed version drops its side of the arrow.
func cardVersionWords(from: String, to: String, malicious: Bool) -> String {
    if malicious {
        return from.isEmpty ? "remove" : "\(from) · remove"
    }
    if to.isEmpty {
        return from
    }
    return from.isEmpty ? "\u{2192} \(to)" : "\(from) \u{2192} \(to)"
}

/// cardDetailWords gives the words of a line that is not a package line.
/// The words of the rest say "more" with a plus sign, the shortest form that
/// still says that Details has them; the Docker group names the label of its
/// card, "Docker images", because an entry can be an image, a container or a
/// Dockerfile.
func cardDetailWords(_ line: CardDetail) -> String {
    switch line {
    case .package(let name, let from, let to, let malicious, _):
        // Either part can be empty, so only the parts with words are joined.
        return [name, cardVersionWords(from: from, to: to, malicious: malicious)]
            .filter { !$0.isEmpty }.joined(separator: " ")
    case .fix(let title):
        return title
    case .more(let count, let kind):
        let noun = kind == .packages ? (count == 1 ? "package" : "packages") : (count == 1 ? "fix" : "fixes")
        return "+\(count) more \(noun)"
    case .otherEntries(let count):
        return "+\(count) more in Docker images"
    }
}
