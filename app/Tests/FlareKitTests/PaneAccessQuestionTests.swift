import Foundation
import Testing

@testable import FlareKit

// The question before agent access goes on, in the Agent Access tab of the
// pane (R838, point 7). Only "Turn On" turns access on. "Cancel", a tab
// change and a close of Settings answer no, and each answer ends the wait of
// the model, so its switch is never left disabled. A close of the panel keeps
// the question, as it keeps Settings (point 4). The engine is a fake.

/// QuestionAnswer is what the person does while the question waits.
enum QuestionAnswer: Sendable {
    case turnOn, cancel, tabChange, done, escape
    /// The panel closes, then the person presses "Turn On" at the next open.
    case leaveThenTurnOn
}

@MainActor
@Test(arguments: [
    ("Turn On turns access on", QuestionAnswer.turnOn, true),
    ("Cancel leaves access off", .cancel, false),
    ("a tab change answers no", .tabChange, false),
    ("Done answers no", .done, false),
    ("Escape answers no", .escape, false),
    ("a close of the panel keeps the question", .leaveThenTurnOn, true),
] as [(String, QuestionAnswer, Bool)])
func onlyTurnOnInThePaneTurnsAccessOn(name: String, answer: QuestionAnswer, on: Bool) async throws {
    let model = PanelModel()
    let (presenter, _) = try healthPresenter("clean")
    model.openSettings(tab: .agent)
    let runner = FakeSettingsRunner(stored: [])
    let agent = AgentModel(
        runner: runner, confirmer: model.accessQuestion,
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"))
    await agent.load()
    let turning = Task { await agent.turnOn() }
    await eventually("\(name): the question shows") { model.accessQuestion.asking }

    switch answer {
    case .turnOn:
        model.accessQuestion.answer(true)
    case .cancel:
        model.accessQuestion.answer(false)
    case .tabChange:
        pressSettingsTab(.general, model: model)
    case .done:
        pressSettingsDone(model: model)
    case .escape:
        let keys = presenter.panelSight(model: model, held: nil, notice: false).keys
        pressEscape(keys: keys, model: model)
    case .leaveThenTurnOn:
        leavePanel(model: model, checks: nil)
        await settle()
        #expect(model.accessQuestion.asking, "\(name): the close of the panel ended the question")
        #expect(model.settings != nil, "\(name): the close of the panel closed Settings")
        model.accessQuestion.answer(true)
    }
    await eventually("\(name): the model stops waiting") { !agent.busy }
    // A broken rule leaves the question waiting; the no ends it, so the
    // test fails on the checks below and does not hang.
    model.accessQuestion.answer(false)
    await turning.value
    #expect(!model.accessQuestion.asking, "\(name)")
    #expect(runner.agentCalls == (on ? [true] : []), "\(name): the engine got \(runner.agentCalls)")
    #expect(agent.on == on, "\(name)")
}

// A new question answers no to a question that still waits, so no wait is
// ever left behind. The model cannot ask twice (it is busy), so the test
// asks the question itself.
@MainActor
@Test func aNewQuestionAnswersNoToTheOneThatWaits() async {
    let question = PaneAccessQuestion()
    let first = Task { await question.confirmAccess() }
    await eventually("the first question shows") { question.asking }
    let second = Task { await question.confirmAccess() }
    #expect(await first.value == false)
    await eventually("the second question shows") { question.asking }
    question.answer(true)
    #expect(await second.value == true)
}
