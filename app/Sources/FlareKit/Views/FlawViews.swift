import SwiftUI

// The flaws of a thing: the "What this fixes" part of the detail view
// and the full list that its "Show all" opens (stage 1 polish plan, Task 3).
// The owner found the two bare numbers of the old "Fixes" row of little use,
// so each flaw now says what it is, how serious, whether attackers use it,
// which version fixes it, and where to read more. The ID shows in small
// mono text under the title, because a developer searches by it (ruling of
// the stage 1 polish plan); the main view still never shows one.

/// FlawsSection is the part of the detail view under "What this fixes": the
/// counts line, the note of a host browser, the first flaws and a button
/// that opens all of them. The heading names no update, because the action
/// can also be to remove a package.
struct FlawsSection: View {
    let thing: Thing
    let showAll: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("What this fixes")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
            CountsText(thing: thing)
            if let note = thing.note {
                // The counts above keep their numbers; this line is the one
                // hedge of a host browser (doubt-means-not-sure).
                Text(note)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !thing.flawList.isEmpty {
                VStack(alignment: .leading, spacing: 14) {
                    ForEach(thing.flawList.prefix(Self.shown)) { flaw in
                        FlawRow(flaw: flaw, titleLines: 2)
                    }
                }
                .padding(.top, 4)
            }
            if thing.flawList.count > Self.shown {
                Button(action: showAll) {
                    Text("Show all \(thing.flawList.count) flaws")
                        .font(Theme.text(.bodyMedium))
                        .foregroundStyle(Theme.accent)
                        .frame(minHeight: 32)
                        .hoverFill(outset: 6)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 12)
        .padding(.bottom, 14)
    }

    /// How many flaws the detail view shows before "Show all": the most
    /// urgent ones, as the engine sorts them.
    static let shown = 3
}

/// FlawListView is every flaw of a thing, for the list that "Show all"
/// opens. The rows are lazy, because a real browser thing has hundreds of
/// flaws. The popover gives the header and the scroll view.
struct FlawListView: View {
    let thing: Thing

    var body: some View {
        LazyVStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 8) {
                RowTitleText(thing: thing, style: .bodyMedium, lighter: .body)
                    .foregroundStyle(Theme.soft)
                    .fixedSize(horizontal: false, vertical: true)
                CountsText(thing: thing)
            }
            .padding(.bottom, 2)
            ForEach(thing.flawList) { flaw in
                FlawRow(flaw: flaw, titleLines: 3)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }
}

/// CountsText is the counts line: "8 flaws: 3 high, 5 medium", with the
/// flaws used in real attacks in warm red.
struct CountsText: View {
    let thing: Thing

    var body: some View {
        let line = countsLine(thing)
        var text = Text(line.total).font(Theme.text(.bodyMedium)).foregroundStyle(Theme.text)
        for (index, part) in line.parts.enumerated() {
            let separator = Text(index == 0 ? ": " : ", ").foregroundStyle(Theme.soft)
            let words = Text(part.words).foregroundStyle(part.urgent ? Theme.urgent : Theme.soft)
            text = Text("\(text)\(separator)\(words)")
        }
        return text
            .font(Theme.text(.body))
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// FlawRow is one flaw: its level square, its title, its level and ID, its
/// tag when attackers use it or may soon, its fixed version and its links.
struct FlawRow: View {
    let flaw: Flaw
    /// The most lines the title takes: 2 in the detail view, 3 in the full
    /// list, where there is room to read more.
    let titleLines: Int

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            LevelSquare(level: flaw.level)
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
            VStack(alignment: .leading, spacing: 4) {
                Text(flaw.title)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.text)
                    .lineLimit(titleLines)
                    .truncationMode(.tail)
                    .fixedSize(horizontal: false, vertical: true)
                HStack(spacing: 5) {
                    Text(LevelSquare.word(flaw.level))
                        .font(Theme.text(.captionSemibold))
                        .foregroundStyle(LevelSquare.textColor(flaw.level))
                    Text("·").font(Theme.text(.caption)).foregroundStyle(Theme.faint)
                    Text(flaw.id)
                        .font(Theme.text(.code))
                        .foregroundStyle(Theme.quiet)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .textSelection(.enabled)
                }
                if flaw.exploited || flaw.likely || flaw.malicious {
                    HStack(spacing: 10) {
                        if flaw.malicious {
                            TagPill(words: "Malicious package", color: Theme.urgent)
                        }
                        if flaw.exploited {
                            TagPill(words: "Used in real attacks", color: Theme.urgent)
                            if let url = webLink(flaw.attackURL) {
                                WebLinkLabel(words: "Attack report", url: url)
                            }
                        } else if flaw.likely {
                            TagPill(words: "Likely to be used soon", color: Theme.apricot)
                        }
                    }
                }
                HStack(spacing: 10) {
                    Text(fixedWords(flaw.fixed, fixedIn: flaw.fixedIn, malicious: flaw.malicious))
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.muted)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer(minLength: 0)
                    if let url = webLink(flaw.url) {
                        WebLinkLabel(words: "Details", url: url)
                    }
                }
            }
        }
    }
}

/// LevelSquare is the small square of the level of a flaw. Warm red is not
/// used here: it is only for attacks and malicious software (README, "The
/// urgent color"), and the tag says when attackers use a flaw. The level
/// word beside it reads without color.
struct LevelSquare: View {
    let level: String

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 2, style: .continuous)
        Group {
            switch level {
            case "critical": shape.fill(Theme.apricot)
            case "high": shape.fill(Theme.apricot.opacity(0.7))
            case "medium": shape.fill(Theme.muted.opacity(0.6))
            case "low": shape.fill(Theme.faint.opacity(0.7))
            default: shape.strokeBorder(Theme.faint, style: StrokeStyle(lineWidth: 1.2, dash: [2, 1.5]))
            }
        }
        .frame(width: 8, height: 8)
    }

    /// word gives the level in words; a level that a later engine adds reads
    /// as not rated, as the counts line calls the unknown level.
    static func word(_ level: String) -> String {
        switch level {
        case "critical": "Critical"
        case "high": "High"
        case "medium": "Medium"
        case "low": "Low"
        default: "Not rated"
        }
    }

    static func textColor(_ level: String) -> Color {
        switch level {
        case "critical", "high": Theme.apricot
        default: Theme.muted
        }
    }
}

/// TagPill is a small soft label of a flaw, as the reason pill of a row but
/// smaller, because a flaw row is quieter than a thing row.
struct TagPill: View {
    let words: String
    let color: Color

    var body: some View {
        Text(words)
            .font(Theme.text(.captionSemibold))
            .foregroundStyle(color)
            .lineLimit(1)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(Capsule().fill(color.opacity(0.14)))
    }
}

/// WebLinkLabel opens a web page in the default browser; the app itself
/// makes no request. The pointer help shows the address, so the person sees
/// where the link goes before the click.
struct WebLinkLabel: View {
    let words: String
    let url: URL

    var body: some View {
        Link(destination: url) {
            Text("\(words) ↗")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.accent)
                .lineLimit(1)
                .hoverFill(outset: 6, outsetY: 3)
        }
        .buttonStyle(.plain)
        .help(url.absoluteString)
        .fixedSize()
    }
}
