import Foundation

// The router holds the views that the popover opens on top of its main view
// (app stages 3 and 4 plan, Task 8). It lives outside the view, in the app
// model, so that code which is not a view can open a view: a click on a
// notification opens the detail of its thing (Task 9), or the main view on
// a tab (ruling R788). The app keeps one router for its whole life, so the
// stack keeps its routes while the popover is closed, as the view's own
// state did before.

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
    /// the row of the images that Flare cannot check (R697). The popover sets
    /// it back when the group view opens from its card.
    @Published public var docker = DockerViewState()

    /// Makes a router. The app starts with the main view; a render test
    /// opens a view on top, because a click cannot reach the popover in
    /// ImageRenderer.
    public init(stack: [Route] = []) {
        self.stack = stack
    }

    /// Opens the view that a click on a notification names (rulings R182
    /// and R794): the detail of the thing, or the main view for nil. The
    /// views that were open before are dropped, so back from the detail goes
    /// to the main view and not to a list that the person opened at another
    /// time. A thing that is gone when the person looks shows the view of
    /// R125.
    public func show(thing id: Thing.ID?) {
        stack = id.map { [.detail($0)] } ?? []
        // A tab request that the main view has not taken yet is from an
        // earlier click; it must not move the main view under this one.
        requestedTab = nil
    }

    /// The tab that a click on a notification asks the main view to show,
    /// until the main view takes it. Only the main view can choose its tab
    /// (it holds the presenter and the held check), so the router keeps the
    /// request, also when the click launched Flare before the popover
    /// existed.
    @Published public var requestedTab: UrgencyTab?

    /// Opens the main view on `tab`: a banner of several Urgent items, or a
    /// summary with more news than one item, names a tab and no one thing
    /// (spec Part 2, point 3, and Part 2b, point 4). The views that were
    /// open before are dropped, as for a thing.
    public func show(tab: UrgencyTab) {
        stack = []
        requestedTab = tab
    }

    /// next opens the detail of `next` in place of every view of `gone`, an
    /// item that a scan no longer lists ("Next" of the gone view, R734).
    /// Back from the new detail then goes where Back from the gone view
    /// went, and never to the detail or the flaw list of the gone item.
    public func next(_ next: Thing.ID, after gone: Thing.ID) {
        let kept = stack.filter { $0 != .detail(gone) && $0 != .flaws(gone) }
        // The next item can be the view under the gone one, as the Docker
        // group under a gone entry: it shows again and is not opened twice,
        // or Back would seem to do nothing.
        stack = kept.last == .detail(next) ? kept : kept + [.detail(next)]
        // A view that opens with no detail under it opens as from the card,
        // so the Docker group starts with the entry of its card open, as
        // "Details" on the card opens it (R697). A group view under the gone
        // entry keeps its state, so its open entry stays.
        if !kept.contains(where: { if case .detail = $0 { true } else { false } }) {
            docker = DockerViewState()
        }
        // The stack may be no longer than before, but a view opened, so it
        // slides in (proposal 4.5).
        lastChangeOpened = true
    }

    /// leaveIgnoredWhenEmpty goes to the main view when the "Ignored" view
    /// shows and no row is left in it. A list with no row has nothing more
    /// to do, and Back would be one more click for the person (owner,
    /// 2026-11-18). A view on top of the list, or any other view, stays:
    /// the person did not act on the list there. The change goes back, so
    /// the main view fades in as after Back (proposal 4.5).
    public func leaveIgnoredWhenEmpty(rowsLeft: Int) {
        guard stack.last == .ignored, rowsLeft == 0 else { return }
        stack = []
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
        requestedTab = nil
        healthRequested = true
    }

    /// The popover calls this once it has opened the Health tab.
    public func healthShown() {
        healthRequested = false
    }
}

/// waitForPanel waits until `shows` says that the popover's panel shows, with
/// `pause` between two checks, at most `maxPauses` pauses, and says whether
/// the panel showed. A click on "Flare cannot see" asks for the Health tab
/// and then opens the popover a turn later, so the popover can see the
/// request before its panel shows. Settings must open after the panel shows:
/// the open closes the popover first (R765), and a popover that opens after
/// that would cover the Settings window. When the panel never shows (the
/// menu bar icon had no place on a screen, R794), the caller still opens
/// Settings after the bound, but only when the popover's view exists.
/// Before the first show no view exists, so the request waits for the next
/// open.
@MainActor
public func waitForPanel(shows: () -> Bool, pause: () async -> Void, maxPauses: Int = 20) async -> Bool {
    for _ in 0..<maxPauses {
        if shows() { return true }
        await pause()
    }
    return shows()
}

/// DockerViewState is the state of the Docker group view (R697) that lives
/// in the router, so that the view keeps it across Back.
public struct DockerViewState {
    /// Which entry is open: the group's main entry, the one that the card
    /// shows (R697, controller ruling 1), an entry that the person opened,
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
