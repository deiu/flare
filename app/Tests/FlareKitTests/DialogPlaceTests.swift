import Testing

@testable import FlareKit

// The two dialogs of Settings take their way from the window where the person
// asked for them (R838, point 7). The menu bar panel cannot hold a sheet and
// closes when the folder dialog becomes key, so from there the dialog is a
// window of its own and the panel opens again when it ends; the window of
// "Keep open in a window" and the welcome hold it as a sheet. The question
// before agent access goes on shows in the pane on both surfaces of the panel,
// and as a sheet on the welcome.
@Test(arguments: [
    ("the menu bar panel", DialogPlace.menuBarPanel, FolderDialogWay.ownWindow(reopensPanel: true),
     AccessQuestionWay.pane),
    ("the window of Keep open in a window", .panelWindow, .sheet, .pane),
    ("the welcome window", .otherWindow, .sheet, .sheet),
    ("no window that holds a sheet", .none, .ownWindow(reopensPanel: false), .sheet),
] as [(String, DialogPlace, FolderDialogWay, AccessQuestionWay)])
func eachDialogTakesTheWayOfTheWindowWhereItWasAsked(
    name: String, place: DialogPlace, folder: FolderDialogWay, question: AccessQuestionWay
) {
    #expect(folderDialogWay(at: place) == folder, "\(name)")
    #expect(accessQuestionWay(at: place) == question, "\(name)")
}
