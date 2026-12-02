import Combine

// The question before agent access goes on, drawn in the Agent Access tab of
// the pane (R838, point 7). The menu bar panel cannot hold the sheet of
// `makeAccessAlert`, so on both surfaces of the panel the tab draws the same
// title and paragraphs with "Cancel" and "Turn On". The welcome window keeps
// its sheet (`accessQuestionWay`).

/// PaneAccessQuestion asks the question in the pane and waits for the
/// answer. `AgentModel.turnOn` waits on `confirmAccess` while the model is
/// busy, so every way out of the question must answer it exactly once, or the
/// switch stays disabled: "Turn On" answers yes; "Cancel", a tab change, a
/// close of Settings and a new question answer no (`PanelModel.settings`).
/// A close of the panel answers nothing: Settings stays over it (R838, point
/// 4), and so does the question.
@MainActor
public final class PaneAccessQuestion: ObservableObject, AccessConfirming {
    /// True while the question waits for its answer; the tab draws it then.
    @Published public private(set) var asking = false
    /// The wait of `confirmAccess`, while the question shows.
    private var waiting: CheckedContinuation<Bool, Never>?

    public init() {}

    /// confirmAccess shows the question and gives the answer. A question
    /// that still waits answers no first, so no wait is ever left behind.
    public func confirmAccess() async -> Bool {
        answer(false)
        return await withCheckedContinuation { continuation in
            waiting = continuation
            asking = true
        }
    }

    /// answer ends the question with `yes`. With no question it does
    /// nothing, so every way out may call it.
    public func answer(_ yes: Bool) {
        guard let waiting else { return }
        self.waiting = nil
        asking = false
        waiting.resume(returning: yes)
    }
}
