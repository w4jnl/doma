// What the screens read and do, without the screens: the lists query's order and counts, the
// rows' order, the matches, Recent, and the add field's outcomes through a session on an
// in-memory store.
import XCTest
@testable import Doma

@MainActor
final class ScreenLogicTests: XCTestCase {
    func session() throws -> Session {
        let store = try DomaStore.inMemory()
        try store.saveContext(ServerContext(serverID: "S1", baseURL: URL(string: "https://doma.example")!, credentialID: "C1", personID: "pa", displayName: "Jaro", createdAt: 1))
        try store.upsertHousehold(HouseholdRow(serverID: "S1", id: "H1", name: "De Vries", timezone: "Europe/Amsterdam", stalenessDays: nil, role: "owner"))
        let s = Session(store: store)
        XCTAssertNotNil(s.scope)
        try s.record(Kind.listCreated, ListPayload(listID: "L1", name: "Shopping", isDefault: true))
        try s.record(Kind.homeCreated, HomePayload(homeID: "G", name: "Gouda"))
        return s
    }

    func lists(_ s: Session) throws -> [ListSummary] {
        try s.store.read(s.scope!) { db, sc in try Queries.lists(db, sc) }
    }

    func rows(_ s: Session, _ list: String = "L1") throws -> [EntryRow] {
        try s.store.read(s.scope!) { db, sc in try Queries.entries(db, sc, listID: list) }
    }

    func testAddMatchesTheCatalogOrMakesTheItem() throws {
        let s = try session()
        guard case .added(let melk) = try ListActions.add("melk 2", to: "L1", in: s) else { return XCTFail("not added") }
        guard case .added(let gehakt) = try ListActions.add("500 g gehakt", to: "L1", in: s) else { return XCTFail("not added") }
        XCTAssertNotEqual(melk, gehakt)
        // the same name again, differently cased: the item is reused and the row flashes
        let again = try ListActions.add("Melk", to: "L1", in: s)
        guard case .alreadyOpen(let entryID) = again else { return XCTFail("\(again)") }
        XCTAssertEqual(try rows(s).first { $0.itemID == melk }?.id, entryID)
        XCTAssertEqual(try rows(s).count, 2)
        XCTAssertEqual(try rows(s).first { $0.itemID == gehakt }?.detail, "500 g")
        XCTAssertEqual(try rows(s).first { $0.itemID == melk }?.detail, "2x")
        XCTAssertEqual(try ListActions.add("   ", to: "L1", in: s), .nothingTyped)
        // a note stays with the entry
        guard case .added(let eggs) = try ListActions.add("eieren 12 (vrije uitloop)", to: "L1", in: s) else { return XCTFail("not added") }
        XCTAssertEqual(try rows(s).first { $0.itemID == eggs }?.detail, "12x vrije uitloop")
        // the outbox holds item.named and entry.added pairs, and the fold made the catalog
        XCTAssertEqual(try s.store.outboxCount(s.scope!), 8)
        XCTAssertEqual(try s.store.tables(s.scope!).items.count, 3)
    }

    func testStrikeRestoreClearAndRecent() throws {
        let s = try session()
        _ = try ListActions.add("melk", to: "L1", in: s)
        _ = try ListActions.add("brood", to: "L1", in: s)
        let melk = try XCTUnwrap(rows(s).first { $0.name == "melk" })
        try ListActions.toggle(melk, on: "L1", in: s)
        var r = try rows(s)
        XCTAssertEqual(r.map(\.name), ["brood", "melk"], "struck rows sink below the open ones")
        XCTAssertTrue(r[1].isChecked)
        // adding a struck item restores it
        XCTAssertEqual(try ListActions.add("melk", to: "L1", in: s), .added(itemID: melk.itemID))
        r = try rows(s)
        XCTAssertFalse(r.first { $0.name == "melk" }!.isChecked)
        try ListActions.toggle(r.first { $0.name == "melk" }!, on: "L1", in: s)
        try ListActions.clear("L1", in: s)
        r = try rows(s)
        XCTAssertEqual(r.map(\.name), ["brood"])
        let recent = try s.store.read(s.scope!) { db, sc in try Queries.recent(db, sc, listID: "L1") }
        XCTAssertEqual(recent.map(\.name), ["melk"])
        // and re-adding from Recent opens a new era
        XCTAssertEqual(try ListActions.add(itemID: melk.itemID, to: "L1", in: s), .added(itemID: melk.itemID))
        XCTAssertEqual(try rows(s).count, 2)
        XCTAssertEqual(try s.store.tables(s.scope!).entries.count, 3, "the cleared one is the purchase record")
        XCTAssertEqual(try lists(s).first?.openCount, 2)
    }

    func testMatchesByUseThenRecency() throws {
        let s = try session()
        _ = try ListActions.add("melk", to: "L1", in: s)
        _ = try ListActions.add("melkchocolade", to: "L1", in: s)
        _ = try ListActions.add("halfvolle melk", to: "L1", in: s)
        _ = try ListActions.add("brood", to: "L1", in: s)
        // melk bought once makes it the top match
        let melk = try XCTUnwrap(rows(s).first { $0.name == "melk" })
        try ListActions.toggle(melk, on: "L1", in: s)
        try ListActions.clear("L1", in: s)
        _ = try ListActions.add("melk", to: "L1", in: s)
        let matches = try s.store.read(s.scope!) { db, sc in try Queries.matches(db, sc, prefix: "mel") }
        XCTAssertEqual(matches.first?.name, "melk")
        XCTAssertNotNil(matches.first?.lastBought)
        XCTAssertEqual(Set(matches.map(\.name)), ["melk", "melkchocolade", "halfvolle melk"], "any word's prefix matches")
        XCTAssertEqual(try s.store.read(s.scope!) { db, sc in try Queries.matches(db, sc, prefix: "x") }, [])
    }

    func testPersonalListsAreMineOnly() throws {
        let s = try session()
        let mine = try XCTUnwrap(ListActions.createList(named: "Weekend", personal: true, colour: "list-4", in: s))
        try ListActions.createList(named: "Hut", personal: false, colour: "list-2", in: s)
        // another person's personal list, as the server would never send it but the store could hold it
        try s.store.applyRemote([SyncEvent(seq: 99, id: "x", personID: "pb", hlc: "9999999999999:0:b", kind: Kind.listCreated, payload: ListPayload(listID: "L9", name: "Theirs", ownerPersonID: "pb").jsonValue)], scope: s.scope!, clock: nil)
        let all = try lists(s)
        XCTAssertEqual(all.map(\.name), ["Shopping", "Hut", "Weekend"], "shared first, the default list first of those, then mine")
        XCTAssertEqual(all.first { $0.id == mine }?.isPersonal, true)
        XCTAssertEqual(all.map(\.takesHome), [true, true, false], "a row says its home on the family's lists only")
        XCTAssertEqual(all.map(\.colour), ["", "list-2", "list-4"], "the default list has no colour of its own")
        try ListActions.renameList(mine, to: "Weekend away", colour: "list-4", in: s)
        XCTAssertEqual(try lists(s).first { $0.id == mine }.map { ($0.name, $0.colour) }?.0, "Weekend away")
        XCTAssertEqual(try lists(s).first { $0.id == mine }?.colour, "list-4", "a rename keeps the colour")
        try ListActions.archiveList(mine, in: s)
        XCTAssertEqual(try lists(s).map(\.name), ["Shopping", "Hut"])
    }

    func testSharingAPersonalListMovesWhatIsOpen() throws {
        let s = try session()
        let mine = try XCTUnwrap(ListActions.createList(named: "Weekend", personal: true, colour: "list-4", in: s))
        _ = try ListActions.add("2 kg appels (zoet)", to: mine, in: s)
        _ = try ListActions.add("kaas", to: mine, in: s)
        _ = try ListActions.add("wijn", to: mine, in: s)
        let wine = try XCTUnwrap(s.store.read(s.scope!) { db, sc in try Queries.entries(db, sc, listID: mine) }.first { $0.name == "wijn" })
        try ListActions.toggle(wine, on: mine, in: s)
        let shared = try XCTUnwrap(ListActions.shareList(try XCTUnwrap(lists(s).first { $0.id == mine }), in: s))
        let all = try lists(s)
        XCTAssertEqual(all.map(\.name), ["Shopping", "Weekend"], "the personal list is archived, the household one carries its name")
        let new = try XCTUnwrap(all.first { $0.id == shared })
        XCTAssertFalse(new.isPersonal)
        XCTAssertEqual(new.colour, "list-4")
        let rows = try s.store.read(s.scope!) { db, sc in try Queries.entries(db, sc, listID: shared) }
        XCTAssertEqual(rows.map(\.name), ["appels", "kaas"], "what was open moved, in order; the struck one stays with the history")
        XCTAssertEqual(rows.first.map { ($0.qty, $0.unit, $0.note) }.map { "\($0.0 ?? 0) \($0.1 ?? "") \($0.2)" }, "2.0 kg zoet")
        XCTAssertNil(try ListActions.shareList(new, in: s), "a household list has nowhere to go")
    }

    func testMenuActions() throws {
        let s = try session()
        _ = try ListActions.add("olijfolie", to: "L1", in: s)
        _ = try ListActions.add("olive oil", to: "L1", in: s)
        var r = try rows(s)
        let oil = r.first { $0.name == "olijfolie" }!
        try ListActions.setHome(oil, "G", on: "L1", in: s)
        XCTAssertEqual(try rows(s).first { $0.name == "olijfolie" }?.homeName, "Gouda")
        try ListActions.rename(oil, to: "Olijfolie extra", in: s)
        r = try rows(s)
        XCTAssertEqual(r.map(\.name).sorted(), ["Olijfolie extra", "olive oil"])
        try ListActions.merge(r.first { $0.name == "olive oil" }!, into: oil.itemID, in: s)
        r = try rows(s)
        XCTAssertEqual(r.count, 1, "one item now, one open entry")
        XCTAssertEqual(r[0].itemID, oil.itemID)
        try ListActions.toggle(r[0], on: "L1", in: s)
        try ListActions.edit(try rows(s)[0], text: "2 l", on: "L1", in: s)
        XCTAssertEqual(try rows(s)[0].detail, "2 l")
        XCTAssertTrue(try rows(s)[0].isChecked, "Bought keeps the check")
        let others = try s.store.read(s.scope!) { db, sc in try Queries.otherItems(db, sc, listID: "L1", except: oil.itemID) }
        XCTAssertEqual(others, [])
    }

    func testMoveSetsSortBetweenNeighbours() throws {
        let s = try session()
        _ = try ListActions.add("a", to: "L1", in: s)
        _ = try ListActions.add("b", to: "L1", in: s)
        _ = try ListActions.add("c", to: "L1", in: s)
        var r = try rows(s)
        XCTAssertEqual(r.map(\.name), ["a", "b", "c"])
        try ListActions.move(r, from: IndexSet(integer: 2), to: 0, on: "L1", in: s)
        r = try rows(s)
        XCTAssertEqual(r.map(\.name), ["c", "a", "b"])
        try ListActions.move(r, from: IndexSet(integer: 0), to: 3, on: "L1", in: s)
        XCTAssertEqual(try rows(s).map(\.name), ["a", "b", "c"])
    }

    /// A row just struck keeps its place among the open ones for a breath, and a drag counts
    /// the rows as they are shown: the row under the finger is the one that moves.
    func testMoveCountsTheRowsAsShown() throws {
        let s = try session()
        _ = try ListActions.add("a", to: "L1", in: s)
        _ = try ListActions.add("b", to: "L1", in: s)
        _ = try ListActions.add("c", to: "L1", in: s)
        let shown = try rows(s)
        try ListActions.toggle(shown[1], on: "L1", in: s)
        var held = shown
        held[1] = try XCTUnwrap(rows(s).first { $0.name == "b" })
        XCTAssertTrue(held[1].isChecked, "b is struck and still shown between a and c")
        // c, the third row on screen, is dragged to the top
        try ListActions.move(held, from: IndexSet(integer: 2), to: 0, on: "L1", in: s)
        XCTAssertEqual(try rows(s).filter { !$0.isChecked }.map(\.name), ["c", "a"])
        // offsets that fit no row do nothing
        let before = try s.store.outboxCount(s.scope!)
        try ListActions.move(held, from: IndexSet(integer: 7), to: 0, on: "L1", in: s)
        try ListActions.move([], from: IndexSet(integer: 0), to: 0, on: "L1", in: s)
        XCTAssertEqual(try s.store.outboxCount(s.scope!), before)
    }

    /// Edit, then Done with the line as it was: nothing is written, and above all the item is
    /// not renamed for the whole household. A changed quantity changes only that.
    func testEditWithTheLineUnchangedRenamesNothing() throws {
        let s = try session()
        _ = try ListActions.add("melk 2 (the small jar)", to: "L1", in: s)
        var row = try XCTUnwrap(rows(s).first)
        XCTAssertEqual(ListActions.editLine(of: row), "melk 2x (the small jar)")
        func kinds() throws -> [String] { try s.store.outbox(s.scope!, limit: 100).compactMap { $0.body["kind"]?.stringValue } }
        let before = try kinds()
        try ListActions.editLine(row, text: ListActions.editLine(of: row), home: row.forHomeID, on: "L1", in: s)
        XCTAssertEqual(try kinds(), before, "nothing changed, nothing recorded")
        try ListActions.editLine(row, text: "melk 3x (the small jar)", home: nil, on: "L1", in: s)
        row = try XCTUnwrap(rows(s).first)
        XCTAssertEqual([row.name, row.detail], ["melk", "3x the small jar"])
        XCTAssertFalse(try kinds().contains(Kind.itemRenamed))
        XCTAssertEqual(try s.store.tables(s.scope!).items.map(\.name), ["melk"])
        // a changed name is still a rename
        try ListActions.editLine(row, text: "volle melk 3x (the small jar)", home: nil, on: "L1", in: s)
        XCTAssertEqual(try rows(s).first?.name, "volle melk")
        // a name that would read differently typed fresh stays when its line is left alone,
        // and the home can still be set on it
        _ = try ListActions.add("cola", to: "L1", in: s)
        var cola = try XCTUnwrap(rows(s).first { $0.name == "cola" })
        try ListActions.rename(cola, to: "cola (zero)", in: s)
        cola = try XCTUnwrap(rows(s).first { $0.itemID == cola.itemID })
        XCTAssertEqual(ListActions.editLine(of: cola), "cola (zero)")
        try ListActions.editLine(cola, text: ListActions.editLine(of: cola), home: "G", on: "L1", in: s)
        cola = try XCTUnwrap(rows(s).first { $0.itemID == cola.itemID })
        XCTAssertEqual([cola.name, cola.note, cola.forHomeID ?? ""], ["cola (zero)", "", "G"])
    }

    /// The home is changed in Edit: a struck row stays struck, "No home" takes the home away,
    /// and an edit that leaves the home alone says nothing about it.
    func testEditingTheHomeOfAStruckRowLeavesItStruck() throws {
        let s = try session()
        _ = try ListActions.add("melk 2", to: "L1", in: s)
        try ListActions.toggle(try XCTUnwrap(rows(s).first), on: "L1", in: s)
        var row = try XCTUnwrap(rows(s).first)
        XCTAssertTrue(row.isChecked)
        try ListActions.editLine(row, text: ListActions.editLine(of: row), home: "G", on: "L1", in: s)
        row = try XCTUnwrap(rows(s).first)
        XCTAssertEqual([row.forHomeID ?? "", row.detail], ["G", "2x"])
        XCTAssertTrue(row.isChecked, "the row is still struck")
        try ListActions.editLine(row, text: "melk 3x", home: "G", on: "L1", in: s)
        row = try XCTUnwrap(rows(s).first)
        XCTAssertEqual([row.forHomeID ?? "", row.detail], ["G", "3x"], "an edit that does not touch the home keeps it")
        try ListActions.editLine(row, text: ListActions.editLine(of: row), home: nil, on: "L1", in: s)
        row = try XCTUnwrap(rows(s).first)
        XCTAssertNil(row.forHomeID, "No home takes it away")
        XCTAssertTrue(row.isChecked)
        let sent = try s.store.outbox(s.scope!, limit: 100).filter { $0.body["kind"]?.stringValue == Kind.entryEdited }.map { $0.body["payload"] ?? .null }
        XCTAssertEqual(sent.map { $0["for_home_id"] }, [.string("G"), nil, .null], "an id, nothing, an explicit null")
        XCTAssertFalse(try s.store.outbox(s.scope!, limit: 100).dropFirst(4).contains { $0.body["kind"]?.stringValue == Kind.entryAdded }, "never an add")
        let v = Validator(schema: EventSchemaTests.schema)
        for p in sent {
            XCTAssertEqual(v.check(p, against: EventSchemaTests.schema["kinds"]![Kind.entryEdited]!, at: "entry.edited"), [])
        }
    }

    /// What goes into the outbox is within the server's limits, so a pasted paragraph or a long
    /// code is not refused: the name is cut and its rest is the note, a card's value is cut.
    func testLongTextsAreCutBeforeTheyAreRecorded() throws {
        let s = try session()
        let paragraph = String(repeating: "lang ", count: 60).trimmingCharacters(in: .whitespaces)
        _ = try ListActions.add(paragraph, to: "L1", in: s)
        let row = try XCTUnwrap(rows(s).first)
        XCTAssertLessThanOrEqual(row.name.unicodeScalars.count, Limits.name)
        XCTAssertEqual((row.name + " " + row.note).split(separator: " ").count, 60, "the rest of the paragraph is the note")
        _ = try ListActions.createList(named: String(repeating: "n", count: 300), personal: false, colour: "list-1", in: s)
        _ = try HomeActions.createHome(named: String(repeating: "h", count: 300), in: s)
        _ = try CardActions.add(name: String(repeating: "c", count: 300), format: "qr", value: String(repeating: "v", count: 900), domain: nil, personal: false, colour: "list-1", in: s)
        let t = try s.store.tables(s.scope!)
        XCTAssertEqual(t.lists.map(\.name.count).max(), 200)
        XCTAssertEqual(t.homes.map(\.name.count).max(), 200)
        XCTAssertEqual(t.cards.first?.name.count, 200)
        XCTAssertEqual(t.cards.first?.value.count, 200)
        // every event waiting to go up passes the schema the server checks it against
        let v = Validator(schema: EventSchemaTests.schema)
        for item in try s.store.outbox(s.scope!, limit: 100) {
            let kind = try XCTUnwrap(item.body["kind"]?.stringValue)
            let rule = try XCTUnwrap(EventSchemaTests.schema["kinds"]?[kind], kind)
            XCTAssertEqual(v.check(item.body["payload"] ?? .null, against: rule, at: kind), [], kind)
        }
    }

    /// The lock's grace: how long away before doma asks again.
    func testLockAfterDue() throws {
        let left = Date(timeIntervalSince1970: 1_700_000_000)
        XCTAssertTrue(LockAfter.immediately.due(left: left, now: left))
        XCTAssertFalse(LockAfter.halfMinute.due(left: left, now: left.addingTimeInterval(29)))
        XCTAssertTrue(LockAfter.halfMinute.due(left: left, now: left.addingTimeInterval(30)))
        XCTAssertFalse(LockAfter.minute.due(left: left, now: left.addingTimeInterval(59)))
        XCTAssertTrue(LockAfter.minute.due(left: left, now: left.addingTimeInterval(60)))
        XCTAssertFalse(LockAfter.hour.due(left: left, now: left.addingTimeInterval(3599)))
        XCTAssertFalse(LockAfter.day.due(left: left, now: left.addingTimeInterval(86_399)))
        XCTAssertTrue(LockAfter.day.due(left: left, now: left.addingTimeInterval(86_400)))
        // until tomorrow: the same day stays open however long, the next day asks at once
        let morning = try XCTUnwrap(Calendar.current.date(bySettingHour: 0, minute: 1, second: 0, of: left))
        let night = try XCTUnwrap(Calendar.current.date(bySettingHour: 23, minute: 59, second: 30, of: left))
        XCTAssertFalse(LockAfter.untilTomorrow.due(left: morning, now: night))
        XCTAssertTrue(LockAfter.untilTomorrow.due(left: night, now: night.addingTimeInterval(60)))
        XCTAssertEqual(LockAfter(rawValue: 300), .fiveMinutes)
        XCTAssertEqual(Set(LockAfter.allCases.map(\.rawValue)).count, LockAfter.allCases.count)
    }

    /// The packing ticks of a trip are kept on the device until it arrives or is cancelled.
    func testPackingIsKeptPerTrip() {
        let trip = "T-" + ULID.make()
        XCTAssertEqual(TripPacking.load(trip), [])
        TripPacking.save(["I1", "I2"], for: trip)
        XCTAssertEqual(TripPacking.load(trip), ["I1", "I2"])
        XCTAssertEqual(TripPacking.load("T-other"), [])
        TripPacking.save([], for: trip)
        XCTAssertEqual(TripPacking.load(trip), [])
        TripPacking.save(["I3"], for: trip)
        TripPacking.clear(trip)
        XCTAssertEqual(TripPacking.load(trip), [])
    }

    /// "Ask again after" offers six choices and shows the household's own value when it is
    /// none of them.
    func testStalenessChoices() {
        XCTAssertEqual(SettingsView.stalenessChoices(with: 14), [14, 30, 60, 90, 180, 365])
        XCTAssertEqual(SettingsView.stalenessChoices(with: 45), [14, 30, 45, 60, 90, 180, 365])
        XCTAssertTrue(SettingsView.stalenessDays.allSatisfy { (14...365).contains($0) })
    }

    /// The unseen count rests on a query that must run against the real schema: a wrong column
    /// would come back as an empty screen, not an error.
    func testOpenMarksRunAndSkipOwnAdds() throws {
        let s = try session()
        let listID = try XCTUnwrap(lists(s).first?.id)
        _ = try ListActions.add("melk", to: listID, in: s)
        let marks = try s.store.read(s.scope!) { db, sc in try Queries.openMarks(db, sc) }
        XCTAssertTrue(marks.contains { $0.listID == listID && !$0.addedHLC.isEmpty }, "the add is an open mark")
        let me = try XCTUnwrap(s.context?.personID)
        XCTAssertTrue(marks.filter { $0.listID == listID }.allSatisfy { $0.addedBy == me })
        // nothing of mine is unseen; someone else's add after the mark is
        XCTAssertEqual(s.unseen(household: s.currentHouseholdID ?? "", in: marks)[listID] ?? 0, 0)
        let theirs = OpenMark(listID: listID, addedHLC: "9999999999999:0000:x", addedBy: "someone-else")
        XCTAssertEqual(s.unseen(household: s.currentHouseholdID ?? "", in: marks + [theirs])[listID], 1)
    }

    /// A second family's doma: its household joins the switcher under its own server, the
    /// scope, clock, client and names follow the household in front, an invite is routed by
    /// its address, and a server whose last household is gone leaves with it.
    func testTwoServersInOneSession() throws {
        let s = try session()
        try s.store.saveContext(ServerContext(serverID: "S2", baseURL: URL(string: "https://test.doma.example:8443")!, credentialID: "C9", personID: "pb", displayName: "", createdAt: 2))
        try s.store.upsertHousehold(HouseholdRow(serverID: "S2", id: "H1", name: "Proef", timezone: "", stalenessDays: nil, role: "member"))
        s.reload()
        XCTAssertEqual(s.contexts.map(\.serverID), ["S1", "S2"])
        XCTAssertEqual(s.households.map(\.ref.key), ["S1/H1", "S2/H1"], "the same household id on two servers is two households")
        XCTAssertEqual(s.scope?.serverID, "S1")
        XCTAssertEqual(s.scopes.count, 2)
        XCTAssertEqual(s.servers.map(\.serverID), [], "no device key under test, so nothing to sync with")

        let proef = try XCTUnwrap(s.households.first { $0.serverID == "S2" })
        s.select(proef)
        XCTAssertEqual(s.scope, Scope(serverID: "S2", householdID: "H1", personID: "pb"))
        XCTAssertEqual(s.context?.credentialID, "C9")
        XCTAssertEqual(s.clock?.device, "C9")
        XCTAssertEqual(s.currentHouseholdID, "H1")
        s.learn(names: ["pa": "Jaro", "px": "Ana"])
        XCTAssertEqual(s.name(of: "px"), "Ana")
        s.markSeen(household: "H1", list: "L1", upTo: "5")
        XCTAssertEqual(s.seenMark(household: "H1", list: "L1"), "5")

        s.select(try XCTUnwrap(s.households.first { $0.serverID == "S1" }))
        XCTAssertEqual(s.scope?.personID, "pa")
        XCTAssertNil(s.name(of: "px"), "names are per server")
        XCTAssertNil(s.seenMark(household: "H1", list: "L1"), "seen marks are per server")

        // routing an invite
        XCTAssertEqual(s.context(for: InviteLink("https://test.doma.example:8443/i/9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678")!)?.serverID, "S2")
        XCTAssertEqual(s.context(for: InviteLink("https://doma.example/i/9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678")!)?.serverID, "S1")
        XCTAssertNil(s.context(for: InviteLink("https://other.example/i/9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678")!))
        // a browser's code, as the page carries it and as its Open in doma button hands it over
        let web = VouchLink("https://test.doma.example:8443/app/v/9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678")
        XCTAssertEqual(web?.server.host, "test.doma.example")
        XCTAssertEqual(web?.server.port, 8443)
        let app = VouchLink("doma://vouch/test.doma.example:8443#9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678")
        XCTAssertEqual(app?.server.host, "test.doma.example")
        XCTAssertEqual(app?.server.port, 8443)
        XCTAssertEqual(app?.token, web?.token)
        XCTAssertNil(VouchLink("doma://vouch/doma.example#short"))
        XCTAssertNil(VouchLink("doma://invite#9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678"))
        XCTAssertNotNil(InviteLink("doma://invite#9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678"))
        XCTAssertEqual(s.context(for: InviteLink("9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678")!)?.serverID, "S1", "a bare code is for the household in front's doma")
        XCTAssertFalse(s.needsName(for: "https://doma.example/i/9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678"))
        XCTAssertTrue(s.needsName(for: "https://test.doma.example:8443/i/9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678"), "no name there yet")
        XCTAssertTrue(s.needsName(for: "https://other.example/i/9zSPFTrorRnHebdpwCbj7bgR1Vhzidzdkg012345678"))

        // the last household of a server goes, and the server with it
        try s.store.removeHousehold(Scope(serverID: "S2", householdID: "H1", personID: "pb"))
        s.reload()
        XCTAssertEqual(s.contexts.map(\.serverID), ["S1"])
        XCTAssertEqual(try s.store.contexts().count, 1)
        XCTAssertEqual(s.households.count, 1)
    }

    /// A tap in the first moment after the list came to the front is no strike; off, every
    /// tap counts.
    func testStrikeGuard() {
        let front = Date(timeIntervalSince1970: 1000)
        let g = StrikeGuard(since: front, seconds: 0.5)
        XCTAssertFalse(g.allows(front))
        XCTAssertFalse(g.allows(front.addingTimeInterval(0.4)))
        XCTAssertTrue(g.allows(front.addingTimeInterval(0.5)))
        XCTAssertTrue(g.allows(front.addingTimeInterval(60)))
        XCTAssertTrue(StrikeGuard(since: front, seconds: 0).allows(front), "off: every tap counts")
        XCTAssertFalse(StrikeGuard(since: front, seconds: 2).allows(front.addingTimeInterval(1.9)))
        XCTAssertEqual(StrikeGuard.choices.first, 0)
        XCTAssertTrue(StrikeGuard.choices.contains(StrikeGuard.defaultSeconds))
    }
}
