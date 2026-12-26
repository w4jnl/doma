// The syncer and the session against a stub transport: which 401 wipes and which does not, what
// a refused event leaves behind, the polling's claims and its waits, an exchange stopped from
// outside, a picture that will never go up, and what the session does at launch and when the
// households are asked for again.
import GRDB
import XCTest
@testable import Doma

@MainActor
final class SyncerTests: XCTestCase {
    let scope = Scope(serverID: "S1", householdID: "H1", personID: "pa")
    var photos: URL!

    /// What the stub saw, from whatever thread it answered on.
    final class Seen: @unchecked Sendable {
        var requests = 0
        var sinces: [Int64] = []
        var uploads = 0
    }

    nonisolated static let nothingNew = Data(#"{"households":[{"id":"H1","accepted":[],"rejected":[],"events":[],"next":0,"snapshot":null}]}"#.utf8)

    override func setUp() async throws {
        StubProtocol.handler = nil
        StubProtocol.hang = false
        // the session signs with the device's key, kept under the tests' own name
        DeviceKey.forget()
        _ = try DeviceKey.loadOrMake()
        photos = FileManager.default.temporaryDirectory.appendingPathComponent("doma-syncer-" + ULID.make(), isDirectory: true)
        PhotoFiles.overrideRoot = photos
    }

    override func tearDown() async throws {
        StubProtocol.handler = nil
        StubProtocol.hang = false
        DeviceKey.forget()
        PhotoFiles.overrideRoot = nil
        try? FileManager.default.removeItem(at: photos)
    }

    /// A member of one household on one doma, with a list that is still in the outbox.
    func session() throws -> Session {
        let store = try DomaStore.inMemory()
        try store.saveContext(ServerContext(serverID: "S1", baseURL: URL(string: "https://doma.example")!, credentialID: "C1", personID: "pa", displayName: "Jaro", createdAt: 1))
        try store.upsertHousehold(HouseholdRow(serverID: "S1", id: "H1", name: "De Vries", timezone: "Europe/Amsterdam", stalenessDays: nil, role: "owner"))
        let s = Session(store: store, transport: StubProtocol.session())
        // straight into the store: the session's own record would start a sync of its own
        try store.record(Kind.listCreated, ListPayload(listID: "L1", name: "Shopping", isDefault: true), scope: scope, clock: try XCTUnwrap(s.clock))
        return s
    }

    // MARK: 401

    func testA401ThatSaysRevokedWipesThatDoma() async throws {
        let s = try session()
        StubProtocol.handler = { _ in (401, Data(#"{"type":"revoked","title":"Unauthorized","status":401,"detail":"This device is no longer part of the family."}"#.utf8), [:]) }
        await s.syncer.sync()
        XCTAssertTrue(try s.store.contexts().isEmpty, "the server said revoked: its store goes")
        XCTAssertFalse(s.hasHousehold)
        XCTAssertEqual(try s.store.outboxCount(scope), 0)
        XCTAssertEqual(try s.store.tables(scope), Tables())
    }

    func testA401ForAWrongClockKeepsEverythingAndSaysSo() async throws {
        let s = try session()
        StubProtocol.handler = { _ in (401, Data(#"{"type":"clock","title":"Unauthorized","status":401,"detail":"timestamp out of range"}"#.utf8), [:]) }
        await s.syncer.sync()
        XCTAssertEqual(try s.store.contexts().count, 1)
        XCTAssertTrue(s.hasHousehold)
        XCTAssertEqual(try s.store.outboxCount(scope), 1, "what was not sent still waits")
        XCTAssertEqual(try s.store.tables(scope).lists.map(\.name), ["Shopping"])
        XCTAssertEqual(s.syncer.lastError, "This phone's date and time look wrong. Check them in Settings.")
        XCTAssertEqual(s.syncer.status(for: "S1").lastError, s.syncer.lastError)
        XCTAssertFalse(s.syncer.offline, "one failed exchange is no badge yet")
        await s.syncer.sync()
        XCTAssertTrue(s.syncer.offline, "the second in a row is")
        XCTAssertEqual(try s.store.outboxCount(scope), 1)
    }

    func testA401ThatIsNoProblemDocumentKeepsEverything() async throws {
        let s = try session()
        // a proxy in front of the family's doma answering with its own page
        StubProtocol.handler = { _ in (401, Data("<html><body>Sign in</body></html>".utf8), ["Content-Type": "text/html"]) }
        await s.syncer.sync()
        XCTAssertEqual(try s.store.contexts().count, 1)
        XCTAssertTrue(s.hasHousehold)
        XCTAssertEqual(try s.store.outboxCount(scope), 1)
        XCTAssertEqual(try s.store.tables(scope).lists.map(\.name), ["Shopping"])
        XCTAssertNotNil(s.syncer.lastError)
        // and a 401 with a problem document of another kind, a replay or a bad signature
        StubProtocol.handler = { _ in (401, Data(#"{"type":"unauthorized","title":"Unauthorized","status":401}"#.utf8), [:]) }
        await s.syncer.sync()
        XCTAssertEqual(try s.store.contexts().count, 1)
        XCTAssertEqual(try s.store.outboxCount(scope), 1)
    }

    // MARK: refused events

    /// The server refuses one event and takes another: the refused one leaves the outbox and the
    /// log, what it did here goes, and the household comes back from the start as the server
    /// has it.
    func testARefusedEventLeavesTheLogAndWhatItDidGoes() async throws {
        let s = try session()
        let clock = try XCTUnwrap(s.clock)
        let first = try XCTUnwrap(try s.store.outbox(scope, limit: 10).first)
        // the list is on the server already and this device is up to it
        try s.store.dequeue(scope, ids: [first.eventID])
        let household = scope
        try await s.store.db.write { db in
            try db.execute(sql: "UPDATE events SET seq = 1 WHERE id = ?", arguments: [first.eventID])
            try DomaStore.setCursor(db, household, 1)
        }
        let refused = try s.store.record(Kind.listCreated, ListPayload(listID: "L2", name: "Refused"), scope: scope, clock: clock)
        let taken = try s.store.record(Kind.listCreated, ListPayload(listID: "L3", name: "Taken"), scope: scope, clock: clock)
        let waiting = try s.store.record(Kind.listCreated, ListPayload(listID: "L4", name: "Waiting"), scope: scope, clock: clock)
        XCTAssertEqual(try s.store.tables(scope).lists.map(\.name).sorted(), ["Refused", "Shopping", "Taken", "Waiting"])
        let shopping = SyncEvent(seq: 1, id: first.eventID, personID: "pa", hlc: first.body["hlc"]?.stringValue ?? "", kind: Kind.listCreated, payload: first.body["payload"] ?? .null)
        let echo = SyncEvent(seq: 2, id: taken.id, personID: "pa", hlc: taken.hlc.description, kind: taken.kind, payload: taken.payload)
        func answer(accepted: [String], rejected: [(String, String)], events: [SyncEvent], next: Int64) -> Data {
            let evs = events.map { #"{"seq":\#($0.seq),"id":"\#($0.id)","person_id":"\#($0.personID)","hlc":"\#($0.hlc)","kind":"\#($0.kind)","payload":\#($0.payload.string)}"# }.joined(separator: ",")
            let acc = accepted.map { "\"\($0)\"" }.joined(separator: ",")
            let rej = rejected.map { #"{"id":"\#($0.0)","reason":"\#($0.1)"}"# }.joined(separator: ",")
            return Data(#"{"households":[{"id":"H1","accepted":[\#(acc)],"rejected":[\#(rej)],"events":[\#(evs)],"next":\#(next),"snapshot":null}]}"#.utf8)
        }
        let first1 = answer(accepted: [taken.id], rejected: [(refused.id, "name: too long")], events: [echo], next: 2)
        let whole = answer(accepted: [], rejected: [], events: [shopping, echo], next: 2)
        let quiet = answer(accepted: [], rejected: [], events: [], next: 2)
        let seen = Seen()
        StubProtocol.handler = { req in
            seen.requests += 1
            let since = (try? JSONDecoder().decode(Asked.self, from: StubProtocol.body(req)))?.households.first?.since ?? -1
            seen.sinces.append(since)
            if seen.requests == 1 { return (200, first1, [:]) }
            return (200, since == 0 ? whole : quiet, [:])
        }
        await s.syncer.sync()
        XCTAssertEqual(Array(seen.sinces.prefix(2)), [1, 0], "after a refusal the household is asked for from the start")
        XCTAssertEqual(s.syncer.rejected.map(\.id), [refused.id])
        // "Waiting" was never answered: it is still in the outbox and still on the screen
        XCTAssertEqual(try s.store.outbox(scope, limit: 10).map(\.eventID), [waiting.id])
        XCTAssertEqual(try s.store.tables(scope).lists.map(\.name).sorted(), ["Shopping", "Taken", "Waiting"], "what the refused event did is gone")
        let logged = try await s.store.db.read { db in try String.fetchAll(db, sql: "SELECT id FROM events") }
        XCTAssertFalse(logged.contains(refused.id), "and it is not in the log")
        XCTAssertEqual(try s.store.cursor(scope), 2)
        XCTAssertNil(s.syncer.lastError)
    }

    private struct Asked: Decodable {
        struct Household: Decodable {
            var since: Int64
            var events: [Sent]
        }
        struct Sent: Decodable { var id: String }
        var households: [Household]
    }

    /// The family's doma came back from a backup older than this phone's cursor: what this
    /// phone wrote after the backup goes up again, what others wrote stays here, and the phone
    /// asks from the start again.
    func testADomaRestoredFromABackupGetsThisPhonesEventsAgain() async throws {
        let s = try session()
        let clock = try XCTUnwrap(s.clock)
        let first = try XCTUnwrap(try s.store.outbox(scope, limit: 10).first)
        let mine = try s.store.record(Kind.listCreated, ListPayload(listID: "L2", name: "Mine, after the backup"), scope: scope, clock: clock)
        try s.store.dequeue(scope, ids: [first.eventID, mine.id])
        let household = scope
        let theirs = SyncEvent(seq: 6, id: "theirs", personID: "pb", hlc: "\(millis(Date())):0:b", kind: Kind.listCreated, payload: ListPayload(listID: "L3", name: "Theirs, after the backup").jsonValue)
        try await s.store.db.write { db in
            try db.execute(sql: "UPDATE events SET seq = 1 WHERE id = ?", arguments: [first.eventID])
            try db.execute(sql: "UPDATE events SET seq = 5 WHERE id = ?", arguments: [mine.id])
            try DomaStore.applyRemote(db, [theirs], scope: household, clock: nil)
            try DomaStore.setCursor(db, household, 6)
        }
        XCTAssertEqual(try s.store.outboxCount(scope), 0)
        let shopping = #"{"seq":1,"id":"\#(first.eventID)","person_id":"pa","hlc":"\#(first.body["hlc"]?.stringValue ?? "")","kind":"list.created","payload":\#((first.body["payload"] ?? .null).string)}"#
        let echo = #"{"seq":2,"id":"\#(mine.id)","person_id":"pa","hlc":"\#(mine.hlc.description)","kind":"list.created","payload":\#(mine.payload.string)}"#
        let seen = Seen()
        let sent = Sent()
        StubProtocol.handler = { req in
            seen.requests += 1
            let asked = (try? JSONDecoder().decode(Asked.self, from: StubProtocol.body(req)))?.households.first
            seen.sinces.append(asked?.since ?? -1)
            sent.ids.append(asked?.events.map(\.id) ?? [])
            if seen.requests == 1 {
                // the restored log ends at 1; the server starts this phone again there
                return (200, Data(#"{"households":[{"id":"H1","accepted":[],"rejected":[],"events":[],"next":1,"snapshot":null,"head":1}]}"#.utf8), [:])
            }
            if asked?.since == 0 {
                return (200, Data(#"{"households":[{"id":"H1","accepted":["\#(mine.id)"],"rejected":[],"events":[\#(shopping),\#(echo)],"next":2,"snapshot":null,"head":2}]}"#.utf8), [:])
            }
            return (200, Data(#"{"households":[{"id":"H1","accepted":[],"rejected":[],"events":[],"next":2,"snapshot":null,"head":2}]}"#.utf8), [:])
        }
        await s.syncer.sync()
        XCTAssertEqual(Array(seen.sinces.prefix(2)), [6, 0], "a cursor above the log's end starts again")
        XCTAssertEqual(Array(sent.ids.prefix(2)), [[], [mine.id]], "what this phone wrote after the backup is sent again, and only that")
        XCTAssertEqual(try s.store.outboxCount(scope), 0)
        XCTAssertEqual(try s.store.cursor(scope), 2)
        XCTAssertEqual(try s.store.tables(scope).lists.map(\.name).sorted(), ["Mine, after the backup", "Shopping", "Theirs, after the backup"], "nothing on the phone is lost")
        let seqs = try await s.store.db.read { db in try Row.fetchAll(db, sql: "SELECT id, seq FROM events").reduce(into: [String: Int64?]()) { $0[$1["id"]] = $1["seq"] } }
        XCTAssertEqual(seqs[mine.id], 2, "and it has its new place in the log")
        XCTAssertNil(s.syncer.lastError)
        // a doma that says nothing about its log's end changes nothing
        try s.store.setCursor(scope, 9)
        StubProtocol.handler = { _ in (200, Data(#"{"households":[{"id":"H1","accepted":[],"rejected":[],"events":[],"next":2,"snapshot":null}]}"#.utf8), [:]) }
        await s.syncer.sync()
        XCTAssertEqual(try s.store.cursor(scope), 9)
        XCTAssertEqual(try s.store.outboxCount(scope), 0)
    }

    final class Sent: @unchecked Sendable {
        var ids: [[String]] = []
    }

    // MARK: polling, waits, a stop

    func testPollingRunsWhileAnyScreenWantsIt() throws {
        let s = try session()
        let list = UUID(), cards = UUID()
        XCTAssertFalse(s.syncer.isPolling)
        s.syncer.beginPolling(list)
        s.syncer.beginPolling(cards)
        // the list goes while the cards show: the cards still poll
        s.syncer.endPolling(list)
        XCTAssertTrue(s.syncer.isPolling)
        s.syncer.endPolling(list)
        XCTAssertTrue(s.syncer.isPolling, "letting go twice takes nobody else's claim")
        s.syncer.beginPolling(cards)
        s.syncer.endPolling(cards)
        XCTAssertFalse(s.syncer.isPolling, "asking twice is one claim")
    }

    func testThePollWaitsLongerAfterEachFailure() async throws {
        let s = try session()
        XCTAssertEqual(s.syncer.pollInterval, 5)
        StubProtocol.handler = { _ in (500, Data(), [:]) }
        await s.syncer.sync()
        XCTAssertEqual(s.syncer.pollInterval, 10)
        await s.syncer.sync()
        XCTAssertEqual(s.syncer.pollInterval, 20)
        for _ in 0..<4 { await s.syncer.sync() }
        XCTAssertEqual(s.syncer.pollInterval, 60, "never longer than a minute")
        StubProtocol.handler = { _ in (200, Self.nothingNew, [:]) }
        await s.syncer.sync()
        XCTAssertEqual(s.syncer.pollInterval, 5)
    }

    func testRetryAfterIsHonoured() async throws {
        let s = try session()
        let seen = Seen()
        StubProtocol.handler = { _ in
            seen.requests += 1
            return (429, Data(), ["Retry-After": "30"])
        }
        await s.syncer.sync()
        XCTAssertEqual(seen.requests, 1)
        await s.syncer.sync()
        await s.syncer.sync()
        XCTAssertEqual(seen.requests, 1, "asked to wait: nothing is sent")
        XCTAssertEqual(try s.store.outboxCount(scope), 1)
        // half a minute on, the next one goes
        s.syncer.now = { Date().addingTimeInterval(31) }
        StubProtocol.handler = { _ in
            seen.requests += 1
            return (200, Self.nothingNew, [:])
        }
        await s.syncer.sync()
        XCTAssertEqual(seen.requests, 2)
    }

    func testAnExchangeStoppedFromOutsideIsNoFailure() async throws {
        let s = try session()
        StubProtocol.hang = true
        let run = Task { await s.syncer.sync() }
        for _ in 0..<100 where !s.syncer.syncing { try await Task.sleep(for: .milliseconds(10)) }
        XCTAssertTrue(s.syncer.syncing)
        try await Task.sleep(for: .milliseconds(50))
        s.syncer.cancel()
        await run.value
        XCTAssertFalse(s.syncer.syncing)
        XCTAssertFalse(s.syncer.offline)
        XCTAssertNil(s.syncer.lastError)
        XCTAssertEqual(s.syncer.pollInterval, 5)
        XCTAssertEqual(try s.store.outboxCount(scope), 1)
    }

    // MARK: pictures

    func testAPictureTheServerWillNeverKnowIsGivenUp() async throws {
        let s = try session()
        let seen = Seen()
        StubProtocol.handler = { req in
            if req.url?.path.hasPrefix("/photos/") == true {
                seen.uploads += 1
                return (404, Data(#"{"status":404,"title":"Not Found"}"#.utf8), [:])
            }
            return (200, Self.nothingNew, [:])
        }
        let clock = try XCTUnwrap(s.clock)
        // one picture whose photo.added still waits, one whose event is gone
        try PhotoFiles.savePending(Data([0xFF, 0xD8, 0xFF]), server: "S1", household: "H1", photoID: "WAITS")
        try s.store.record(Kind.photoAdded, PhotoPayload(photoID: "WAITS", spotID: "SP1", bytes: 3, width: 1, height: 1), scope: scope, clock: clock)
        try PhotoFiles.savePending(Data([0xFF, 0xD8, 0xFF]), server: "S1", household: "H1", photoID: "LOST")
        for round in 1...PhotoFiles.lostAfterMisses {
            XCTAssertEqual(PhotoFiles.pending(server: "S1").map(\.photoID), ["LOST", "WAITS"], "round \(round)")
            await s.syncer.sync()
        }
        XCTAssertEqual(PhotoFiles.pending(server: "S1").map(\.photoID), ["WAITS"], "the one with no event behind it is dropped, the other waits on")
        let before = seen.uploads
        await s.syncer.sync()
        XCTAssertEqual(seen.uploads, before + 1, "and is not sent again")
        XCTAssertTrue(PhotoFiles.isLost(misses: 1, age: PhotoFiles.lostAfterSeconds + 1), "a day old is lost at the first such answer")
        XCTAssertFalse(PhotoFiles.isLost(misses: 1, age: 60))
    }

    // MARK: the session

    /// Stamps stay in order across launches: a new session's clock starts after the newest
    /// stamp in the log, even one ahead of this phone's wall clock.
    func testTheClockStartsAfterTheNewestStampInTheLog() throws {
        let store = try DomaStore.inMemory()
        try store.saveContext(ServerContext(serverID: "S1", baseURL: URL(string: "https://doma.example")!, credentialID: "C1", personID: "pa", displayName: "Jaro", createdAt: 1))
        try store.upsertHousehold(HouseholdRow(serverID: "S1", id: "H1", name: "De Vries", timezone: "", stalenessDays: nil, role: "owner"))
        let ahead = HLC(wall: millis(Date()) + 3_600_000, counter: 7, device: "C1")
        try store.applyRemote([SyncEvent(seq: 1, id: "l1", personID: "pa", hlc: ahead.description, kind: Kind.listCreated, payload: ListPayload(listID: "L1", name: "Shopping", isDefault: true).jsonValue)], scope: scope, clock: nil)
        XCTAssertEqual(try store.newestStamp(serverID: "S1"), ahead)
        XCTAssertNil(try store.newestStamp(serverID: "S2"))
        let relaunched = Session(store: store)
        let minted = try XCTUnwrap(relaunched.clock).next()
        XCTAssertGreaterThan(minted, ahead, "the next stamp is after what this device already wrote")
        XCTAssertEqual(minted.device, "C1")
    }

    func testAStoreThatDoesNotOpenIsSaidAndNotReplaced() throws {
        let broken = Session.live(path: { "/dev/null/doma.sqlite" })
        XCTAssertNotNil(broken.storeProblem)
        XCTAssertFalse(broken.hasHousehold)
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("doma-live-" + ULID.make(), isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let fine = Session.live(path: { dir.appendingPathComponent("doma.sqlite").path })
        XCTAssertNil(fine.storeProblem)
    }

    /// The households are asked for while a join is under way: the answer does not know the
    /// new one yet, and it stays; one that was here before and is not in the answer goes.
    func testAJoinDuringTheMembershipRefreshSurvives() async throws {
        let s = try session()
        try s.store.upsertHousehold(HouseholdRow(serverID: "S1", id: "H3", name: "Left", timezone: "", stalenessDays: nil, role: "member"))
        s.reload()
        XCTAssertEqual(s.households.map(\.id).sorted(), ["H1", "H3"])
        let store = s.store
        StubProtocol.handler = { req in
            if req.url?.path == "/api/v1/me" {
                try? store.upsertHousehold(HouseholdRow(serverID: "S1", id: "H2", name: "Joined just now", timezone: "", stalenessDays: nil, role: "member"))
                return (200, Data(#"{"person":{"id":"pa","display_name":"Jaro"},"memberships":[{"household_id":"H1","household_name":"De Vries","role":"owner"}]}"#.utf8), [:])
            }
            return (200, Data(#"{"members":[]}"#.utf8), [:])
        }
        await s.refreshMemberships()
        XCTAssertEqual(s.households.map(\.id).sorted(), ["H1", "H2"])
    }

    /// A read that fails says nothing about what is there: the households stay and nothing is wiped.
    func testAFailedReadOfTheHouseholdsWipesNothing() throws {
        let s = try session()
        try s.store.db.write { db in try db.execute(sql: "ALTER TABLE households RENAME TO households_away") }
        XCTAssertThrowsError(try s.store.households(serverID: "S1"))
        s.reload()
        XCTAssertTrue(s.hasHousehold)
        XCTAssertEqual(try s.store.contexts().count, 1)
        XCTAssertEqual(try s.store.outboxCount(scope), 1)
        try s.store.db.write { db in try db.execute(sql: "ALTER TABLE households_away RENAME TO households") }
        s.reload()
        XCTAssertEqual(s.households.map(\.id), ["H1"])
    }
}
