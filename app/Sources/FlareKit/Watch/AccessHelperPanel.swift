import AppKit
import Foundation
import SwiftUI

// The AppKit side of the drag helper (R770 to R774, R786): the floating
// panel with Flare's icon, its drag, and the macOS calls of `HelperSystem`.
// The rules of when it shows, where and until when (also the close at a
// drop) are in `AccessHelper.swift`, where the tests reach them with fakes.
// The curved arrow between the icon and the line shows that the icon, not
// the panel, is what to drag (R783). No test makes this panel, because a
// test process must not put a window on the owner's screen; the render test
// draws only its content view, in a window that never shows. The colors and
// the type are those of the two-part panel (`PanelTheme`, plan Task 15).

/// HelperWords are the words of the helper (R770).
enum HelperWords {
    /// The one line of the helper. It names the list as System Settings
    /// names it, because the helper can show at the bottom of the screen and
    /// not under the list, and it says to check the switch, because nobody
    /// has checked whether a drop adds Flare with its switch on.
    static let line = "Drag Flare into the Full Disk Access list. Make sure its switch is on."
    /// The VoiceOver label of the icon.
    static let icon = "Flare app icon. Drag it into the Full Disk Access list."
    /// The VoiceOver label and tooltip of the close button.
    static let close = "Close"
}

/// LiveHelperSystem is the `HelperSystem` of the app.
@MainActor
final class LiveHelperSystem: HelperSystem {
    func settingsWindowBounds() -> CGRect? {
        let pids = Set(
            NSRunningApplication.runningApplications(withBundleIdentifier: AccessHelper.settingsBundleID)
                .map(\.processIdentifier))
        guard !pids.isEmpty,
            let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]]
        else { return nil }
        return settingsWindow(in: list, pids: pids)
    }

    func screens() -> [HelperScreen] {
        // NSScreen.screens starts with the screen that holds the menu bar,
        // whose top-left corner is the CG origin (R771).
        NSScreen.screens.map { HelperScreen(frame: $0.frame, visible: $0.visibleFrame) }
    }

    func makePanel(
        onClose: @escaping @MainActor () -> Void, onDragEnd: @escaping @MainActor (_ accepted: Bool) -> Void
    ) -> any HelperPanelShowing {
        // The drag gives the bundle of the running app, so the list gets the
        // Flare that asks for the access, wherever it is installed.
        HelperPanel(
            icon: NSApp.applicationIconImage, bundle: Bundle.main.bundleURL, onClose: onClose, onDragEnd: onDragEnd)
    }

    func watchSettingsQuit(_ onQuit: @escaping @MainActor @Sendable () -> Void) -> @MainActor () -> Void {
        // Launches and quits of apps post only on the workspace's own
        // center, never on NotificationCenter.default.
        let center = NSWorkspace.shared.notificationCenter
        let token = center.addObserver(
            forName: NSWorkspace.didTerminateApplicationNotification, object: nil, queue: .main
        ) { note in
            let app = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication
            guard app?.bundleIdentifier == AccessHelper.settingsBundleID else { return }
            MainActor.assumeIsolated { onQuit() }
        }
        return { center.removeObserver(token) }
    }
}

/// HelperPanel is the floating window of the helper. It never becomes key or
/// main, and it never activates Flare, so System Settings keeps the focus
/// while the person drags (R774).
@MainActor
final class HelperPanel: NSPanel, HelperPanelShowing {
    private let onClose: @MainActor () -> Void

    init(
        icon: NSImage, bundle: URL, onClose: @escaping @MainActor () -> Void,
        onDragEnd: @escaping @MainActor (_ accepted: Bool) -> Void
    ) {
        self.onClose = onClose
        super.init(
            contentRect: NSRect(x: 0, y: 0, width: 340, height: 80),
            styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: true)
        // Above the System Settings window, which sits at the normal level,
        // and below menus and the popover (R774).
        level = .floating
        isFloatingPanel = true
        // An NSPanel hides when its app is not active, and Flare is never
        // the active app while the helper shows.
        hidesOnDeactivate = false
        becomesKeyOnlyIfNeeded = true
        isReleasedWhenClosed = false
        // With the default Space behavior, the helper stays on the Space
        // where it first shows, the Space of System Settings: it does not
        // follow the person to other Spaces, where System Settings is not,
        // and a Flare window on another Space (Settings) does not pull it
        // there. It may show over a full-screen System Settings (R774).
        collectionBehavior = [.fullScreenAuxiliary]
        isOpaque = false
        backgroundColor = .clear
        hasShadow = true
        // The panel passes the end of a drag up as it is; `AccessHelper`
        // decides whether the helper closes (R786).
        contentView = HelperContent(
            icon: icon, bundle: bundle, onClose: { [weak self] in self?.onClose() }, onDragEnd: onDragEnd)
        if let content = contentView {
            content.layoutSubtreeIfNeeded()
            setContentSize(content.fittingSize)
        }
    }

    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }

    var size: CGSize { frame.size }

    var origin: CGPoint {
        get { frame.origin }
        set { setFrameOrigin(newValue) }
    }

    func show() {
        // orderFrontRegardless shows the panel without making Flare the
        // active app; makeKeyAndOrderFront or NSApp.activate would take the
        // focus from System Settings.
        orderFrontRegardless()
        // The window is clear and its content rounded, so the shadow is
        // made again from what is drawn now, with round corners too.
        invalidateShadow()
    }

    override func close() {
        orderOut(nil)
        super.close()
    }
}

/// HelperContent lays out the icon, the line and the close button on a
/// rounded background. It is internal and not private only so that
/// `AccessHelperRenderTests` can draw it alone, with no panel on screen.
@MainActor
final class HelperContent: NSView {
    init(
        icon: NSImage, bundle: URL, onClose: @escaping @MainActor () -> Void,
        onDragEnd: @escaping @MainActor (_ accepted: Bool) -> Void
    ) {
        super.init(frame: .zero)
        // A solid ground, the ground of the panel's pane, and no blur of
        // what lies behind: the owner saw the grey blur look out of place
        // under System Settings (owner, 2026-11-24; R774). The layer rounds
        // the corners for real, and the hairline that the prototype gives
        // each floating surface (`--line-2`, as the note of an Ignore has)
        // and the window shadow set the panel off from what is behind it.
        wantsLayer = true
        layer?.cornerRadius = helperCornerRadius
        layer?.masksToBounds = true
        layer?.borderWidth = 1

        let iconView = HelperIconView(icon: icon, bundle: bundle, onDragEnd: onDragEnd)
        let arrow = HelperArrowView()
        let label = NSTextField(wrappingLabelWithString: HelperWords.line)
        // The body type of the panel, `PanelTheme.font(.body)`, as an
        // NSFont: the system font at the same size and the regular weight.
        label.font = .systemFont(ofSize: PanelTextSize.body.points)
        // A dynamic color: the field resolves it under its own appearance
        // each time it draws, so it follows a change of "Appearance".
        label.textColor = NSColor(PanelTheme.t1)
        label.preferredMaxLayoutWidth = 220
        let close = FirstClickButton(onPress: onClose)
        for view in [iconView, arrow, label, close] as [NSView] {
            view.translatesAutoresizingMaskIntoConstraints = false
            addSubview(view)
        }
        NSLayoutConstraint.activate([
            iconView.widthAnchor.constraint(equalToConstant: 56),
            iconView.heightAnchor.constraint(equalToConstant: 56),
            iconView.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 14),
            iconView.topAnchor.constraint(equalTo: topAnchor, constant: 12),
            iconView.bottomAnchor.constraint(lessThanOrEqualTo: bottomAnchor, constant: -12),
            // The arrow leaves the icon at its middle height and rises
            // toward System Settings, above the panel (R783).
            arrow.leadingAnchor.constraint(equalTo: iconView.trailingAnchor, constant: 2),
            arrow.widthAnchor.constraint(equalToConstant: helperArrowSize.width),
            arrow.heightAnchor.constraint(equalToConstant: helperArrowSize.height),
            arrow.bottomAnchor.constraint(equalTo: iconView.centerYAnchor, constant: 4),
            label.leadingAnchor.constraint(equalTo: arrow.trailingAnchor, constant: 6),
            label.centerYAnchor.constraint(equalTo: iconView.centerYAnchor),
            label.widthAnchor.constraint(equalToConstant: 220),
            label.topAnchor.constraint(greaterThanOrEqualTo: topAnchor, constant: 12),
            label.bottomAnchor.constraint(lessThanOrEqualTo: bottomAnchor, constant: -12),
            close.leadingAnchor.constraint(equalTo: label.trailingAnchor, constant: 8),
            close.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -8),
            close.topAnchor.constraint(equalTo: topAnchor, constant: 8),
            close.widthAnchor.constraint(equalToConstant: 18),
            close.heightAnchor.constraint(equalToConstant: 18),
        ])
    }

    required init?(coder: NSCoder) { nil }

    override var wantsUpdateLayer: Bool { true }

    override func updateLayer() {
        // A layer keeps a CGColor, which does not follow Light and Dark mode
        // by itself, so the colors are read again under the view's own
        // appearance each time it changes.
        effectiveAppearance.performAsCurrentDrawingAppearance {
            layer?.backgroundColor = NSColor(PanelTheme.ink1).cgColor
            layer?.borderColor = NSColor(PanelTheme.line2).cgColor
        }
    }
}

/// The corner radius of the helper, in points. It is near the corners of
/// the System Settings window on macOS 15; macOS 26 rounds its windows more,
/// and a radius per version is not worth the code for a small panel (R774).
let helperCornerRadius: CGFloat = 12

/// The size of the arrow of the helper, in points: about half the icon.
let helperArrowSize = CGSize(width: 28, height: 30)

/// HelperArrowShape is the curved arrow: it leaves the icon at the left,
/// bends and points up, toward the System Settings window over the panel.
/// A vector path, so it is sharp on any display scale; an SF Symbol such as
/// `arrow.turn.left.up` has a fixed look and weight and sits less well
/// beside the icon (R783).
struct HelperArrowShape: Shape {
    func path(in rect: CGRect) -> Path {
        let tip = CGPoint(x: rect.maxX - 7, y: rect.minY + 2)
        var path = Path()
        path.move(to: CGPoint(x: rect.minX + 1, y: rect.maxY - 3))
        path.addCurve(
            to: tip,
            control1: CGPoint(x: rect.midX, y: rect.maxY - 3),
            control2: CGPoint(x: tip.x, y: rect.midY + 4))
        // The head follows the last part of the curve, which runs straight up.
        path.move(to: CGPoint(x: tip.x - 4.5, y: tip.y + 6.5))
        path.addLine(to: tip)
        path.addLine(to: CGPoint(x: tip.x + 4.5, y: tip.y + 6.5))
        return path
    }
}

/// HelperArrowView hosts the arrow. It is decoration: it takes no click, so
/// a press on it reaches the panel and starts no drag, and VoiceOver skips
/// it. Only the icon is the drag source (R783).
@MainActor
private final class HelperArrowView: NSView {
    init() {
        super.init(frame: .zero)
        setAccessibilityElement(false)
        let host = NSHostingView(
            rootView: HelperArrowShape()
                .stroke(PanelTheme.accent, style: StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round))
                .accessibilityHidden(true))
        host.translatesAutoresizingMaskIntoConstraints = false
        addSubview(host)
        NSLayoutConstraint.activate([
            host.leadingAnchor.constraint(equalTo: leadingAnchor),
            host.trailingAnchor.constraint(equalTo: trailingAnchor),
            host.topAnchor.constraint(equalTo: topAnchor),
            host.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
    }

    required init?(coder: NSCoder) { nil }

    override func hitTest(_ point: NSPoint) -> NSView? { nil }
}

/// FirstClickButton is the close button. The panel is never key, so a
/// normal button would spend the first click on the window; this one acts on
/// the first click.
@MainActor
private final class FirstClickButton: NSButton {
    private let onPress: @MainActor () -> Void

    init(onPress: @escaping @MainActor () -> Void) {
        self.onPress = onPress
        super.init(frame: .zero)
        image = NSImage(systemSymbolName: "xmark.circle.fill", accessibilityDescription: HelperWords.close)
        imagePosition = .imageOnly
        isBordered = false
        // The quiet tone of the panel's icon buttons (`ListHeader.swift`).
        contentTintColor = NSColor(PanelTheme.t3)
        toolTip = HelperWords.close
        setAccessibilityLabel(HelperWords.close)
        target = self
        action = #selector(press)
    }

    required init?(coder: NSCoder) { nil }

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    @objc private func press() { onPress() }
}

/// HelperIconView draws Flare's icon and is the drag source. The drag holds
/// the file URL of the running app bundle, which the Full Disk Access list
/// takes as a drop of an app from the Finder (R770).
@MainActor
private final class HelperIconView: NSView, NSDraggingSource {
    private let icon: NSImage
    private let bundle: URL
    private let onDragEnd: @MainActor (_ accepted: Bool) -> Void

    init(icon: NSImage, bundle: URL, onDragEnd: @escaping @MainActor (_ accepted: Bool) -> Void) {
        self.icon = icon
        self.bundle = bundle
        self.onDragEnd = onDragEnd
        super.init(frame: .zero)
        setAccessibilityElement(true)
        setAccessibilityRole(.image)
        setAccessibilityLabel(HelperWords.icon)
        toolTip = HelperWords.icon
    }

    required init?(coder: NSCoder) { nil }

    override func draw(_ dirtyRect: NSRect) {
        icon.draw(in: bounds)
    }

    // The open hand says that the icon can be dragged (R783). Cursor rects
    // are a hint, and a panel that is never key may not show them; nothing
    // depends on it.
    override func resetCursorRects() {
        addCursorRect(bounds, cursor: .openHand)
    }

    // The panel is never key and Flare is not active, so the first press
    // must reach this view: else it would only go to the window, and the
    // person would have to press twice to start a drag. There is no
    // override of `shouldDelayWindowOrdering`: the panel floats in front
    // already, and as a non-activating panel its order never activates
    // Flare.
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func mouseDown(with event: NSEvent) {
        // The drag starts in mouseDragged; a plain click does nothing.
    }

    override func mouseDragged(with event: NSEvent) {
        let item = NSDraggingItem(pasteboardWriter: bundle as NSURL)
        item.setDraggingFrame(bounds, contents: icon)
        beginDraggingSession(with: [item], event: event, source: self)
    }

    nonisolated func draggingSession(
        _ session: NSDraggingSession, sourceOperationMaskFor context: NSDraggingContext
    ) -> NSDragOperation {
        // Copy only, in every context. The Finder can take generic as a
        // move, so a drop on the Trash or a folder could move the running
        // Flare.app; move, delete, generic and link are never offered.
        // Nobody has checked what a drop on the Finder, the Trash or the
        // Dock does, or whether the Full Disk Access list takes a copy-only
        // drop; `docs/QA.md` section 4bl checks it (R770).
        .copy
    }

    nonisolated func ignoreModifierKeys(for session: NSDraggingSession) -> Bool { true }

    nonisolated func draggingSession(
        _ session: NSDraggingSession, endedAt screenPoint: NSPoint, operation: NSDragOperation
    ) {
        // The mask offers copy only, so an operation that is not empty is a
        // drop that took the drag; an empty one is a drop that failed or a
        // release over nothing, and the person may try again (R786). Only
        // the Bool crosses to the main actor, not the session. The hop is a
        // task and not `MainActor.assumeIsolated`, so the panel never closes
        // inside its own drag callback; `AccessHelper` ignores a call that
        // comes after its helper closed.
        let accepted = !operation.isEmpty
        Task { @MainActor [weak self] in self?.onDragEnd(accepted) }
    }
}
