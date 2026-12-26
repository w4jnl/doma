// Syncer moves the outbox up and the log down (docs/design.md, Client side): on foreground,
// 300 ms after an outbox write, every 10 s while a list screen is visible and every 5 s in shop
// mode, on a silent push, and on the background refresh, one request per server. A failure
// is one small offline badge; the next sync catches up. Only a 401 whose problem document says
// "revoked" means this device is revoked there, and the store for that server is wiped; a 401
// for a wrong clock says so in Settings, and any other 401 (a proxy's, a replay) is a failure
// like the rest: nothing on the device is touched.
import Foundation
import Observation

@MainActor @Observable
final class Syncer {
    /// The last sync did not reach the server.
    private(set) var offline = false
    private(set) var syncing = false
    private(set) var lastSyncedAt: Date?
    private(set) var lastError: String?
    /// When an offline spell ended with something going up: the badge says "caught up" once.
    private(set) var caughtUpAt: Date?
    /// Failed exchanges in a row; the badge waits for the second, so one dropped request in a
    /// shop does not flicker it.
    private var failures = 0

    /// The device has a family but no key to sign with: offline for good until it joins again,
    /// and Settings says why in the family's words.
    func noteMissingKey() {
        offline = true
        lastError = String(localized: "This device lost its key to the family's doma. Add it again from Settings on your phone.")
    }
    /// Events the server refused, kept for Settings and the log.
    private(set) var rejected: [(id: String, reason: String)] = []

    /// One server's last word, for the Settings of a household on it; the fields above are
    /// every server's together, for the badge.
    /// What the server said to the last picture it refused, for Settings.
    var uploadError: String?

    struct ServerStatus: Equatable {
        var lastSyncedAt: Date?
        var lastError: String?
        var offline = false
        var failures = 0
    }
    private(set) var byServer: [String: ServerStatus] = [:]

    /// The last word of one server.
    func status(for serverID: String) -> ServerStatus { byServer[serverID] ?? ServerStatus() }

    /// One family's doma: its client, the clock that stamps events there and the households.
    struct Server {
        var serverID: String
        var client: SyncClient
        var clock: HLCClock
        var scopes: [Scope]
    }

    let store: DomaStore
    private let servers: @MainActor () -> [Server]
    private let revoked: @MainActor (String) -> Void
    private let removed: @MainActor (Scope) -> Void
    private var debounce: Task<Void, Never>?
    private var poller: Task<Void, Never>?
    private var running: Task<Void, Never>?
    private var again = false
    /// The screens that want polling now, each by a token of its own: the list and the cards
    /// each ask and each let go, in whatever order the system shows and hides them.
    @ObservationIgnored private var polling: Set<UUID> = []
    /// Failed exchanges in a row of any kind: the poll waits longer after each.
    @ObservationIgnored private var misses = 0
    /// Until when a server asked to be left alone (429 with Retry-After).
    @ObservationIgnored private var notBefore: Date?
    /// Pending pictures the server did not know, by photo id: how often it said so.
    @ObservationIgnored var unknownPhotos: [String: Int] = [:]
    @ObservationIgnored var now: () -> Date = { Date() }

    static let eventsPerRequest = 2000
    static let debounceMilliseconds = 300
    static let pollSeconds: Double = 5
    static let pollSecondsMax: Double = 60

    init(store: DomaStore,
         servers: @escaping @MainActor () -> [Server],
         revoked: @escaping @MainActor (String) -> Void,
         removed: @escaping @MainActor (Scope) -> Void) {
        self.store = store
        self.servers = servers
        self.revoked = revoked
        self.removed = removed
    }

    /// After an outbox write: one sync, 300 ms after the last kick.
    func kick() {
        kick(after: Double(Self.debounceMilliseconds) / 1000)
    }

    private func kick(after seconds: Double) {
        debounce?.cancel()
        debounce = Task { [weak self] in
            try? await Task.sleep(for: .seconds(seconds))
            guard !Task.isCancelled else { return }
            await self?.sync()
        }
    }

    /// A screen wants polling while it shows: it begins and ends with its own token, and the
    /// polling runs while any screen still wants it.
    func beginPolling(_ token: UUID) {
        polling.insert(token)
        guard poller == nil else { return }
        poller = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(self?.pollInterval ?? Self.pollSeconds))
                guard !Task.isCancelled else { return }
                await self?.sync()
            }
        }
    }

    func endPolling(_ token: UUID) {
        polling.remove(token)
        guard polling.isEmpty else { return }
        poller?.cancel()
        poller = nil
    }

    var isPolling: Bool { poller != nil }

    /// Every 5 s while all is well; twice as long after each failed exchange, up to a minute.
    var pollInterval: Double {
        min(Self.pollSecondsMax, Self.pollSeconds * pow(2, Double(min(misses, 8))))
    }

    /// Stops the exchange under way, as when the system ends the background time: the request
    /// is cancelled and nothing is counted as a failure.
    func cancel() {
        again = false
        running?.cancel()
    }

    /// One full exchange: loops while the server has more or the outbox is not empty. A second
    /// call while one runs waits for it and runs once more. While a server asked to be left
    /// alone nothing is sent; one try follows when the wait is over.
    func sync() async {
        if let wait = notBefore?.timeIntervalSince(now()), wait > 0 {
            kick(after: wait)
            return
        }
        notBefore = nil
        if let running {
            again = true
            await running.value
            return
        }
        let task = Task { await self.exchange() }
        running = task
        await task.value
        running = nil
        if again {
            again = false
            await sync()
        }
    }

    private func exchange() async {
        let servers = servers().filter { $0.client.credentialID != nil && !$0.scopes.isEmpty }
        guard !servers.isEmpty else { return }
        syncing = true
        defer { syncing = false }
        var sentAny = false
        var ok = true
        var lost = false
        var problem: String?
        for server in servers {
            var status = byServer[server.serverID] ?? ServerStatus()
            do {
                if try await exchange(server) { sentAny = true }
                await uploadPending(server)
                status = ServerStatus(lastSyncedAt: Date())
            } catch is CancellationError {
                // stopped from outside: no word on how the family's doma is doing
                return
            } catch ClientError.unauthorized(let p) where p?.type == Self.problemRevoked {
                // this device is revoked there, in the server's own words: that server's store
                // goes; with no other, the app returns to Scan
                byServer[server.serverID] = nil
                revoked(server.serverID)
                continue
            } catch ClientError.unauthorized(let p) {
                // any other 401 keeps everything: a clock more than five minutes off is said in
                // the family's words, the rest (a proxy's answer, a replay) is a failed exchange
                ok = false
                lost = true
                status.failures += 1
                status.offline = status.failures >= 2
                status.lastError = p?.type == Self.problemClock
                    ? String(localized: "This phone's date and time look wrong. Check them in Settings.")
                    : p?.message ?? "Unexpected answer (401)"
                problem = problem ?? status.lastError
            } catch ClientError.rateLimited(let wait) {
                ok = false
                notBefore = max(notBefore ?? .distantPast, now().addingTimeInterval(wait))
                status.lastError = "Too many requests; waiting \(Int(wait)) s"
                problem = problem ?? status.lastError
            } catch let e as ClientError {
                ok = false
                if case .problem(let p) = e, p.status == 404, server.scopes.count > 1 {
                    // one household is no longer there (the admin deleted it): the others
                    // keep moving, one by one, until the person leaves the gone one
                    for scope in server.scopes {
                        if (try? await exchange(server, scopes: [scope])) == true { sentAny = true }
                    }
                    await uploadPending(server)
                }
                if e.isOffline {
                    lost = true
                    status.failures += 1
                }
                status.offline = status.failures >= 2
                if case .problem(let p) = e { status.lastError = p.message }
                if case .badResponse(let code) = e { status.lastError = "Unexpected answer (\(code))" }
                problem = problem ?? status.lastError
                let limit = Self.eventsPerRequest
                try? await store.db.write { db in
                    for scope in server.scopes {
                        try DomaStore.noteAttempt(db, scope, ids: try DomaStore.outbox(db, scope, limit: limit).map(\.eventID))
                    }
                }
            } catch {
                ok = false
                lost = true
                status.failures += 1
                status.offline = status.failures >= 2
                status.lastError = error.localizedDescription
                problem = problem ?? status.lastError
            }
            byServer[server.serverID] = status
        }
        if ok {
            if offline, sentAny { caughtUpAt = Date() }
            offline = false
            failures = 0
            misses = 0
            lastError = nil
            lastSyncedAt = Date()
        } else {
            misses += 1
            if lost { failures += 1 }
            offline = failures >= 2
            lastError = problem
        }
    }

    /// One server's exchange: the outbox up and the log down for each of its households, in
    /// rounds until nothing moves. Returns whether anything went up.
    private func exchange(_ server: Server, scopes: [Scope]? = nil) async throws -> Bool {
        let client = server.client
        let scopes = scopes ?? server.scopes
        var sentAny = false
        for _ in 0..<50 {
            try Task.checkCancellation()
            var request = SyncRequest(households: [])
            var sent: [String: [String]] = [:]
            let per = max(1, Self.eventsPerRequest / scopes.count)
            for scope in scopes {
                let (items, since) = try await store.db.read { db in (try DomaStore.outbox(db, scope, limit: per), try DomaStore.cursor(db, scope)) }
                sent[scope.householdID] = items.map(\.eventID)
                request.households.append(.init(id: scope.householdID, since: since, events: items.map(\.body)))
            }
            let response = try await client.sync(request)
            var progressed = false
            for hh in response.households {
                guard let scope = scopes.first(where: { $0.householdID == hh.id }) else { continue }
                let done = hh.accepted + hh.rejected.map(\.id)
                let refused = !hh.rejected.isEmpty
                try await store.db.write { db in
                    try DomaStore.dequeue(db, scope, ids: done)
                    // what a refused event did here must go with it: the household starts again
                    if refused { try DomaStore.restart(db, scope) }
                }
                for r in hh.rejected {
                    rejected.append((r.id, r.reason))
                }
                if !hh.accepted.isEmpty || !hh.rejected.isEmpty { progressed = true }
                // this answer's events were for the old cursor: the next round asks from the start
                if refused { continue }
                if let head = hh.head {
                    // a log that ends below this device's cursor is a doma restored from a
                    // backup: what this device wrote after it goes up again
                    let device = server.clock.device
                    if try await store.db.write({ db in try DomaStore.rewind(db, scope, head: head, device: device) }) {
                        progressed = true
                        continue
                    }
                }
                if let snap = hh.snapshot, let url = URL(string: snap) {
                    let doc = try await client.snapshot(url)
                    let seq = doc.seq ?? Int64(url.lastPathComponent) ?? 0
                    try await store.db.write { db in try DomaStore.importSnapshot(db, doc.tables, seq: seq, scope: scope) }
                    progressed = true
                    continue
                }
                let clock = server.clock
                let events = hh.events
                let next = hh.next
                let gone = events.contains { e in e.kind == Kind.memberRemoved && (try? JSONDecoder().decode(MemberRemoved.self, from: e.payload.data))?.personID == scope.personID }
                let moved = try await store.db.write { db -> Bool in
                    let since = try DomaStore.cursor(db, scope)
                    try DomaStore.applyRemote(db, events, scope: scope, clock: clock)
                    if gone { try DomaStore.removeHousehold(db, scope) }
                    if next > since {
                        try DomaStore.setCursor(db, scope, next)
                        return true
                    }
                    return false
                }
                if gone { removed(scope) }
                if moved { progressed = true }
            }
            if !progressed { break }
            sentAny = sentAny || sent.values.contains { !$0.isEmpty }
        }
        return sentAny
    }

    /// The problem types a 401 carries (internal/auth): the key is unknown or revoked, or the
    /// request's time is more than five minutes from the server's.
    static let problemRevoked = "revoked"
    static let problemClock = "clock"

    private struct MemberRemoved: Decodable {
        var personID: String
        enum CodingKeys: String, CodingKey {
            case personID = "person_id"
        }
    }
}
