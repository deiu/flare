import Foundation
import Testing

@testable import FlareKit

@Test(arguments: [
    (true, false, false, WelcomeDecision.skip),
    (true, true, true, .skip),
    (false, true, true, .show),  // quit during the welcome; the first scan made the database
    (false, false, false, .show),  // a new person
    (false, false, true, .skipAndMark),  // a person of an older build
])
func theWelcomeShowsOnlyToANewPersonOrAfterAWelcomeThatDidNotEnd(
    shown: Bool, started: Bool, database: Bool, want: WelcomeDecision
) {
    #expect(
        welcomeDecision(
            shown: shown, started: started, databaseExists: database, loginPending: false, inApplications: true,
            loginOn: false) == want)
}

/// One row of the login part of the decision (R747): the welcome ended
/// while Flare ran outside the Applications folders, so the person never
/// had a working login switch.
struct LoginOnlyCase: Sendable, CustomTestStringConvertible {
    let name: String
    var shown = true
    var pending = true
    var inApplications = true
    var loginOn = false
    let want: WelcomeDecision

    var testDescription: String { name }
}

// The login page shows again only where it can work and is still needed:
// in an Applications folder, with the login item neither on nor waiting
// for approval. A login item that is on answers the question, so the mark
// goes. Outside Applications the mark waits for a later launch. A welcome
// that never ended shows in full, which holds the login page anyway.
@Test(arguments: [
    LoginOnlyCase(name: "pending, moved to Applications, login off", want: .loginOnly),
    LoginOnlyCase(name: "pending, moved to Applications, login on", loginOn: true, want: .skipAndClearLogin),
    LoginOnlyCase(name: "pending, still outside Applications", inApplications: false, want: .skip),
    LoginOnlyCase(
        name: "pending, still outside Applications, login on", inApplications: false, loginOn: true, want: .skip),
    LoginOnlyCase(name: "nothing pending", pending: false, want: .skip),
    LoginOnlyCase(name: "pending, welcome never ended", shown: false, want: .show),
])
func theLoginPageShowsAgainOnlyWhenItCanWorkAndIsStillNeeded(row: LoginOnlyCase) {
    #expect(
        welcomeDecision(
            shown: row.shown, started: true, databaseExists: true, loginPending: row.pending,
            inApplications: row.inApplications, loginOn: row.loginOn) == row.want)
}

@Test func theDatabaseIsWhereTheEngineKeepsIt() {
    let home = URL(filePath: "/Users/someone")
    #expect(
        engineDatabaseURL(home: home).path
            == "/Users/someone/Library/Application Support/Flare/engine/engine.db")
}

@Test func theRecordKeepsBothMarksInTheStore() {
    let store = DictStore()
    let record = WelcomeRecord(store: store)
    #expect(!record.started && !record.shown)
    record.markStarted()
    #expect(WelcomeRecord(store: store).started && !WelcomeRecord(store: store).shown)
    record.markShown()
    #expect(WelcomeRecord(store: store).shown)
}

// The end of a welcome marks it shown in every case. Outside the
// Applications folders the login switch could not work, so the login page
// is kept for a later launch; in Applications the question was asked, so
// an older mark goes (R747).
@Test(arguments: [
    (false, false, true),
    (true, false, false),
    (true, true, false),
    (false, true, true),
])
func theEndOfAWelcomeKeepsTheLoginPageOnlyOutsideApplications(
    inApplications: Bool, pendingBefore: Bool, pendingAfter: Bool
) {
    let store = DictStore()
    let record = WelcomeRecord(store: store)
    if pendingBefore { store.set("1", forKey: "welcomeLoginPending") }
    record.markEnded(inApplications: inApplications)
    #expect(WelcomeRecord(store: store).shown)
    #expect(WelcomeRecord(store: store).loginPending == pendingAfter)
}

@Test func clearingTheLoginMarkLeavesTheOtherMarks() {
    let store = DictStore()
    let record = WelcomeRecord(store: store)
    record.markStarted()
    record.markEnded(inApplications: false)
    #expect(record.loginPending)
    record.clearLoginPending()
    #expect(!record.loginPending)
    #expect(record.shown && record.started)
}
