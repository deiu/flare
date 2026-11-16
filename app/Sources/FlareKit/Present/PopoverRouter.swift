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
    @Published public var stack: [Route] {
        didSet { lastChangeOpened = stack.count > oldValue.count }
    }
    /// True when the last change of the stack opened a view, false when it
    /// went back. A view that opens slides in and a view that shows again
    /// fades (proposal 4.5).
    public private(set) var lastChangeOpened = true
    /// What the Docker group view keeps while the person goes to the detail
    /// of an entry and back: the open entry, the last check from the view and
    /// the row of the images that Flare cannot check. The popover sets it
    /// back when the group view opens from its card (controller ruling on
    /// Task 5).
    @Published public var docker = DockerViewState()

    /// Makes a router. The app starts with the main view; a render test
    /// opens a view on top, because a click cannot reach the popover in
    /// ImageRenderer.
    public init(stack: [Route] = []) {
        self.stack = stack
    }

    /// Opens the view that a click on a notification names (rulings R182
    /// and R183): the detail of the thing, or the main view for nil. The
    /// views that were open before are dropped, so back from the detail goes
    /// to the main view and not to a list that the person opened at another
    /// time. A thing that is gone when the person looks shows the view of
    /// R125.
    public func show(thing id: Thing.ID?) {
        stack = id.map { [.detail($0)] } ?? []
    }

    /// True from a click on "Flare cannot see" until the popover has opened
    /// the Health tab for it. Only a view can open the Settings window (it
    /// holds the `openSettings` action), so the router keeps the request for
    /// the popover to act on, also when the click launched Flare before the
    /// popover existed (ruling R703).
    @Published public private(set) var healthRequested = false

    /// Asks for the Health tab of the Settings window, and shows the main
    /// view in the popover behind it.
    public func openHealth() {
        stack = []
        healthRequested = true
    }

    /// The popover calls this once it has opened the Health tab.
    public func healthShown() {
        healthRequested = false
    }
}

/// DockerViewState is the state of the Docker group view (R697) that lives
/// in the router, so that the view keeps it across Back.
public struct DockerViewState {
    /// Which entry is open: the group's main entry, the one that the card
    /// shows (controller ruling on Task 5), an entry that the person opened,
    /// or none after the person closed the open one.
    public enum Open: Equatable {
        case main
        case entry(Thing.ID)
        case none
    }

    public var open: Open
    /// The entry of the last press of "Check again" in the view, so that its
    /// result still shows when its row leaves (DockerGroupView.lostResult).
    public var checked: Thing?
    /// True while the row of the images that Flare cannot check is open.
    public var notCheckedOpen: Bool

    public init(open: Open = .main, checked: Thing? = nil, notCheckedOpen: Bool = false) {
        self.open = open
        self.checked = checked
        self.notCheckedOpen = notCheckedOpen
    }
}

/// Route is one view opened on top of the main view. It is Hashable, so the
/// popover can give each view its own identity, and a view that opens gets
/// its transition (proposal 4.5).
public enum Route: Hashable {
    /// The whole list of one tab, from "N more after these ›" (R552).
    case list(UrgencyTab)
    case detail(Thing.ID)
    /// Every flaw of a thing, opened from its detail view.
    case flaws(Thing.ID)
    /// The ignored things of every tab, from "Ignored · N ›" (ruling R549).
    case ignored
}
