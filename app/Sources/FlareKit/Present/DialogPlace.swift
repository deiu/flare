// Where the two dialogs of Settings show (R838, point 7): the folder dialog
// of "Add Folder…" and the question before agent access goes on. The menu
// bar panel cannot hold a sheet, and it closes when another window becomes
// key, so a dialog asked for there takes another way than one asked for on a
// normal window. These rules decide the way; the AppKit calls stay in
// `FlareApp.swift`, where no test reaches them.

/// DialogPlace is the window that was key when the person asked for a
/// dialog.
public enum DialogPlace: Equatable, Sendable {
    /// The panel under the menu bar icon.
    case menuBarPanel
    /// The window of "Keep open in a window", which holds the same content.
    case panelWindow
    /// Another normal window of Flare that can hold a sheet: the welcome
    /// window.
    case otherWindow
    /// No key window, or one that cannot hold a sheet (an open panel, an
    /// alert, a sheet).
    case none
}

/// FolderDialogWay is how the folder dialog of "Add Folder…" shows.
public enum FolderDialogWay: Equatable, Sendable {
    /// A sheet on the key window, which takes the window's look and blocks
    /// only that window.
    case sheet
    /// A window of its own, never app-modal. `reopensPanel` says whether the
    /// menu bar panel opens again when the dialog ends, also with Cancel.
    case ownWindow(reopensPanel: Bool)
}

/// folderDialogWay gives the way of the folder dialog asked for at `place`.
/// From the menu bar panel the dialog is a window of its own: the panel
/// cannot hold a sheet, and it closes when the dialog becomes key, so it
/// opens again when the dialog ends, on Settings, which stays over the close
/// (R838, points 4 and 7). The window of "Keep open in a window" and the
/// welcome window hold it as a sheet. With no window to hold a sheet the
/// dialog is a window of its own, and no panel was open to come back to.
public func folderDialogWay(at place: DialogPlace) -> FolderDialogWay {
    switch place {
    case .menuBarPanel: .ownWindow(reopensPanel: true)
    case .panelWindow, .otherWindow: .sheet
    case .none: .ownWindow(reopensPanel: false)
    }
}

/// AccessQuestionWay is where the question before agent access goes on
/// shows.
public enum AccessQuestionWay: Equatable, Sendable {
    /// Drawn in the Agent Access tab of the pane (`PaneAccessQuestion`).
    case pane
    /// The alert of `makeAccessAlert` as a sheet on the key window
    /// (`SheetAccessConfirmer` in the app).
    case sheet
}

/// accessQuestionWay gives where the question asked at `place` shows. On both
/// surfaces of the panel the Agent Access tab draws it in the pane (R838,
/// point 7): the menu bar panel cannot hold a sheet, and the same content on
/// the window shows it in the same way. The welcome window keeps its sheet.
/// With no such window the sheet confirmer answers no, as it did before.
public func accessQuestionWay(at place: DialogPlace) -> AccessQuestionWay {
    switch place {
    case .menuBarPanel, .panelWindow: .pane
    case .otherWindow, .none: .sheet
    }
}
