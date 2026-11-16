import Testing

@testable import FlareKit

// After a copy on the card, or the open button of the detail view, the card
// offers "Check again" in words and folds "Copy prompt" to its icon, until a
// check of the thing ends or the thing leaves the output (ruling R704). A
// wrong flag here leaves the card in that look for good, or never shows it.

private struct StartRow: Sendable, CustomTestStringConvertible {
    enum Step: Sendable { case start(String), checkEnded(String), keep([String]) }

    let name: String
    let steps: [Step]
    let checking: Bool
    let words: Bool
    var testDescription: String { name }
}

@MainActor
@Test(arguments: [
    StartRow(name: "at rest the card keeps the owner's row", steps: [], checking: false, words: false),
    StartRow(name: "a copy offers Check again in words", steps: [.start("app|a")], checking: false, words: true),
    StartRow(name: "the words stay while the check runs", steps: [.start("app|a")], checking: true, words: true),
    StartRow(
        name: "a check that runs with no copy keeps the owner's row", steps: [], checking: true, words: false),
    StartRow(
        name: "the end of a check gives the owner's row back", steps: [.start("app|a"), .checkEnded("app|a")],
        checking: false, words: false),
    StartRow(
        name: "the end of a check of another thing changes nothing",
        steps: [.start("app|a"), .checkEnded("app|b")], checking: false, words: true),
    StartRow(
        name: "an output without the thing gives the owner's row back",
        steps: [.start("app|a"), .keep(["app|b"])], checking: false, words: false),
    StartRow(
        name: "an output that still has the thing keeps the words",
        steps: [.start("app|a"), .keep(["app|a", "app|b"])], checking: false, words: true),
])
private func aCopyMakesTheCardOfferCheckAgainInWords(row: StartRow) {
    let starts = FixStarts()
    for step in row.steps {
        switch step {
        case .start(let id): starts.started(id)
        case .checkEnded(let id): starts.checkEnded(id)
        case .keep(let ids): starts.keep(only: Set(ids))
        }
    }
    let look = CardRowLook.of(started: starts.hasStarted("app|a"), checking: row.checking)
    #expect(look.checkAgainWords == row.words)
    // "Copy prompt" folds exactly when "Check again" takes its words, so
    // the row keeps about the width of the owner's row.
    #expect(look.promptAsIcon == row.words)
}
