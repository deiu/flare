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
    #expect(welcomeDecision(shown: shown, started: started, databaseExists: database) == want)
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
