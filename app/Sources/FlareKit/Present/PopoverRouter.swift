import Foundation

// The router holds the views that the popover opens on top of its main view
// (app stages 3 and 4 plan, Task 8). It lives outside the view, in the app
// model, so that code which is not a view can open a view: a click on a
// notification opens the detail of its thing (Task 9). The app keeps one
// router for its whole life, so the stack keeps its routes while the
// popover is closed, as the view's own state did before.

/// PopoverRouter is the stack of views opened on top of the popover's main
/// view.
@MainActor public final class PopoverRouter: ObservableObject {
    /// The views opened on top of the main view; the last one shows. Back
    /// removes the last one, and an empty stack shows the main view.
    @Published public var stack: [Route]

    /// Makes a router. The app starts with the main view; a render test
    /// opens a view on top, because a click cannot reach the popover in
    /// ImageRenderer.
    public init(stack: [Route] = []) {
        self.stack = stack
    }
}

/// Route is one view opened on top of the main view.
public enum Route: Equatable {
    case list(TimeList)
    case detail(Thing.ID)
    /// Every flaw of a thing, opened from its detail view.
    case flaws(Thing.ID)
}
