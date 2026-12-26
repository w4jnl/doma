// Settings: this device's name, the staleness for owners, the devices of this person with
// Revoke armed in place, and About with the server's name and the app's version.
import GRDB
import SwiftUI
import UserNotifications

struct SettingsView: View {
    var model: FamilyModel?
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var waiting: Live<Int>?
    @Environment(\.scenePhase) private var scenePhase
    /// The section whose last change the family's doma refused, so its word shows there.
    @State private var failed: Part?
    /// Why the lock could not be switched on.
    @State private var lockProblem: String?
    /// What this phone unlocks with, for the switch's words.
    @State private var lockKind = LockKind.current

    private enum Part { case notifications, flags, devices }

    /// The household in front's doma, as the syncer last found it.
    private var status: Syncer.ServerStatus {
        session.scope.map { session.syncer.status(for: $0.serverID) } ?? Syncer.ServerStatus()
    }
    @State private var homes: Live<[HomeRow]>?
    @State private var deviceInvite: Invite?
    @State private var makingDevice = false
    @State private var notifications: UNAuthorizationStatus?
    @State private var lists: Live<[ListSummary]>?
    @AppStorage("lock.biometrics") private var lockWithBiometrics = false
    @AppStorage("lock.after") private var lockAfter = LockAfter.immediately.rawValue
    @AppStorage(StrikeGuard.key) private var guardSeconds = StrikeGuard.defaultSeconds

    private var isOwner: Bool { session.current?.isOwner ?? false }
    /// Phase 1 brings the Homes tab and with it the flags setting.
    static let homesArrived = true

    var body: some View {
        List {
            Section {
                LabeledContent("Name") {
                    Text(model?.devices.first { $0.id == session.context?.credentialID }?.label ?? Session.deviceLabel)
                }
                if let c = session.context {
                    LabeledContent("You") { Text(c.displayName) }
                }
            } header: {
                SectionHeader("This device")
            }
            .listRowBackground(FamilyView.rowGround)
            .listRowSeparatorTint(Tokens.line)
            Section {
                LabeledContent("Notifications") {
                    switch notifications {
                    case .authorized, .provisional, .ephemeral:
                        Text("On")
                            .foregroundStyle(Tokens.inkMuted)
                    case .denied:
                        Button("Turn on in Settings") { openSystemSettings() }
                            .buttonStyle(.plain)
                            .foregroundStyle(Tokens.accent)
                    case .notDetermined:
                        Button("Allow") {
                            // the system asks; the row shows the answer when it is given
                            Task { notifications = await PushDelegate.ask() }
                        }
                        .buttonStyle(.plain)
                        .foregroundStyle(Tokens.accent)
                    default:
                        EmptyView()
                    }
                }
                if let m = model, let me = m.devices.first(where: { $0.id == session.context?.credentialID }) {
                    // which lists are worth a word, and whether a clear is
                    ForEach((lists?.value ?? []).filter { !$0.isPersonal }) { l in
                        Toggle(isOn: Binding(
                            get: { !me.mutedLists.contains(l.id) },
                            set: { on in
                                var muted = Set(me.mutedLists)
                                if on { muted.remove(l.id) } else { muted.insert(l.id) }
                                change(.notifications, m) { await m.setNotify(device: me.id, muted: Array(muted).sorted(), clears: me.notifyClears) }
                            })) {
                            HStack(spacing: Tokens.space3) {
                                ListDot(colour: l.colour)
                                    .frame(width: Tokens.space5)
                                Text(l.name)
                            }
                        }
                        .tint(Tokens.accent)
                    }
                    Toggle(isOn: Binding(
                        get: { me.notifyClears },
                        set: { on in change(.notifications, m) { await m.setNotify(device: me.id, muted: me.mutedLists, clears: on) } })) {
                        Text("When a list is cleared")
                    }
                    .tint(Tokens.accent)
                }
            } header: {
                SectionHeader("Notifications")
            } footer: {
                VStack(alignment: .leading, spacing: Tokens.space1) {
                    Text("A word when someone else adds to a list or clears it, at most every two minutes. Never for what you did yourself.")
                        .font(.footnote)
                        .foregroundStyle(Tokens.inkMuted)
                    ProblemLine(text: problem(.notifications))
                }
            }
            .listRowBackground(FamilyView.rowGround)
            .listRowSeparatorTint(Tokens.line)
            Section {
                Picker("Ignore taps after opening", selection: $guardSeconds) {
                    ForEach(StrikeGuard.choices, id: \.self) { choice in
                        Text(StrikeGuard.title(choice)).tag(choice)
                    }
                }
                .pickerStyle(.menu)
                .tint(Tokens.inkMuted)
            } header: {
                SectionHeader("Lists")
            } footer: {
                Text("A tap on a list in the first moment after doma comes to the front is ignored, so a pocket or a pickup strikes nothing.")
                    .font(.footnote)
                    .foregroundStyle(Tokens.inkMuted)
            }
            .listRowBackground(FamilyView.rowGround)
            .listRowSeparatorTint(Tokens.line)
            Section {
                // a closure, not the method itself: Swift 6.3 (Xcode 26) crashes making the thunk for a
                // method passed as a binding's setter
                Toggle(isOn: Binding(get: { lockWithBiometrics }, set: { on in setLock(on) })) {
                    Text((lockKind ?? .passcode).title)
                }
                .tint(Tokens.accent)
                if lockWithBiometrics {
                    Picker("Lock after", selection: $lockAfter) {
                        ForEach(LockAfter.allCases) { choice in
                            Text(choice.title).tag(choice.rawValue)
                        }
                    }
                    .pickerStyle(.menu)
                    .tint(Tokens.inkMuted)
                }
            } header: {
                SectionHeader("Privacy")
            } footer: {
                VStack(alignment: .leading, spacing: Tokens.space1) {
                    Text((lockKind ?? .passcode).footer)
                        .font(.footnote)
                        .foregroundStyle(Tokens.inkMuted)
                    ProblemLine(text: lockProblem)
                }
            }
            .listRowBackground(FamilyView.rowGround)
            .listRowSeparatorTint(Tokens.line)
            if Self.homesArrived, isOwner, !(homes?.value ?? []).isEmpty {
                Section {
                    // six choices; a value set elsewhere that is none of them is shown as it is.
                    // The household is written only when the person picks, never on opening
                    Picker("Ask again after", selection: Binding(get: { staleness }, set: { days in
                        guard days != staleness, let m = model else { return }
                        change(.flags, m) { await m.setStaleness(days: Int64(days)) }
                    })) {
                        ForEach(Self.stalenessChoices(with: staleness), id: \.self) { days in
                            Self.stalenessTitle(days).tag(days)
                        }
                    }
                    .pickerStyle(.menu)
                    .tint(Tokens.inkMuted)
                    .accessibilityIdentifier("staleness")
                } header: {
                    SectionHeader("Flags")
                } footer: {
                    VStack(alignment: .leading, spacing: Tokens.space1) {
                        Text("A flag older than this shows as unknown, and the home screen asks whether it is still there.")
                            .font(.footnote)
                            .foregroundStyle(Tokens.inkMuted)
                        ProblemLine(text: problem(.flags))
                    }
                }
                .listRowBackground(FamilyView.rowGround)
                .listRowSeparatorTint(Tokens.line)
            }
            if let m = model {
                Section {
                    ForEach(m.devices) { d in
                        HStack {
                            VStack(alignment: .leading) {
                                Text(d.label.isEmpty ? d.platform : d.label)
                                if let last = d.lastUsedAt {
                                    HStack(spacing: Tokens.space1) {
                                        Text("last seen")
                                            .font(.footnote)
                                            .foregroundStyle(Tokens.inkMuted)
                                        RelativeText(millis: last)
                                    }
                                }
                            }
                            Spacer()
                            if d.id != session.context?.credentialID {
                                ArmedButton(title: "Revoke", armedTitle: "Really revoke?") {
                                    change(.devices, m) { await m.revoke(device: d.id) }
                                }
                            } else {
                                Image(systemName: "checkmark")
                                    .font(.subheadline.weight(.semibold))
                                    .foregroundStyle(Tokens.accent)
                                    .accessibilityLabel(Text("this device"))
                            }
                        }
                    }
                    Button {
                        guard !makingDevice else { return }
                        makingDevice = true
                        change(.devices, m) {
                            deviceInvite = await m.deviceInvite()
                            makingDevice = false
                        }
                    } label: {
                        Label("Add a device", systemImage: "plus")
                            .foregroundStyle(Tokens.accent)
                    }
                    .buttonStyle(.plain)
                    .disabled(makingDevice)
                    .accessibilityIdentifier("add-device")
                } header: {
                    SectionHeader("Your devices")
                } footer: {
                    VStack(alignment: .leading, spacing: Tokens.space1) {
                        Text("Show the code to your new phone; it joins as you.")
                            .font(.footnote)
                            .foregroundStyle(Tokens.inkMuted)
                        ProblemLine(text: problem(.devices))
                    }
                }
                .listRowBackground(FamilyView.rowGround)
                .listRowSeparatorTint(Tokens.line)
            }
            if let m = model, !session.syncer.rejected.isEmpty {
                Section {
                    ForEach(Array(session.syncer.rejected.enumerated()), id: \.offset) { _, r in
                        Text(r.reason)
                            .font(.footnote)
                            .foregroundStyle(Tokens.inkMuted)
                    }
                } header: {
                    SectionHeader("Not accepted")
                }
                .listRowBackground(FamilyView.rowGround)
                .listRowSeparatorTint(Tokens.line)
                .onAppear { _ = m }
            }
            Section {
                // the one place the wordmark appears in the app
                HStack(spacing: Tokens.space3) {
                    Mark(size: 22)
                    Text(verbatim: "doma")
                        .font(Tokens.mono(.body, bold: true))
                        .foregroundStyle(Tokens.ink)
                    Spacer()
                    Text(AppInfo.version)
                        .font(Tokens.mono(.subheadline))
                        .foregroundStyle(Tokens.inkMuted)
                }
                .accessibilityElement(children: .combine)
                .accessibilityLabel(Text("doma, version \(AppInfo.version)"))
                LabeledContent("Family's doma") {
                    Text(session.context?.baseURL.host ?? "")
                        .font(Tokens.mono(.body))
                }
                if let at = status.lastSyncedAt ?? session.syncer.lastSyncedAt {
                    LabeledContent("Last refreshed") {
                        RelativeText(millis: millis(at))
                    }
                }
                if let n = waiting?.value, n > 0 {
                    LabeledContent("Waiting to go up") {
                        Text(verbatim: String(n))
                            .font(Tokens.mono(.body))
                    }
                    .accessibilityIdentifier("waiting")
                }
                // this doma's word; the one line every doma shares is the missing key
                ProblemLine(text: status.lastError ?? (session.key == nil ? session.syncer.lastError : nil))
            } header: {
                SectionHeader("About")
            }
            .listRowBackground(FamilyView.rowGround)
            .listRowSeparatorTint(Tokens.line)
        }
        .listStyle(.insetGrouped)
        .textCase(nil)
        .scrollContentBackground(.hidden)
        .background(Tokens.ground)
        .navigationTitle("Settings")
        .navigationDestination(item: $deviceInvite) { inv in
            InviteSheet(invite: inv)
        }
        .onAppear {
            Task { notifications = await PushDelegate.notificationsAllowed() }
        }
        // back from the system's Settings: what was allowed there shows here
        .onChange(of: scenePhase) { _, now in
            guard now == .active else { return }
            lockKind = LockKind.current
            Task { notifications = await PushDelegate.notificationsAllowed() }
        }
        .task(id: session.context?.serverID) {
            if let scope = session.scope {
                homes = Live(session.store, initial: []) { db in try Queries.homes(db, scope) }
                lists = Live(session.store, initial: []) { db in try Queries.lists(db, scope) }
            }
            guard let server = session.context?.serverID else { return }
            waiting = Live(session.store, initial: 0) { db in
                try Int.fetchOne(db, sql: "SELECT COUNT(*) FROM outbox WHERE server_id = ?", arguments: [server]) ?? 0
            }
        }
    }
}

extension SettingsView {
    /// The system's page for this app, where notifications are turned on or off.
    func openSystemSettings() {
        SystemSettings.open()
    }

    /// The household's staleness in days, as the family's doma last said it.
    var staleness: Int {
        Int(session.current?.stalenessDays ?? Int64(Staleness.defaultDays))
    }

    /// What "Ask again after" offers, in days: two weeks to a year.
    static let stalenessDays = [14, 30, 60, 90, 180, 365]

    /// The six, with the household's own value among them when it is none of them.
    static func stalenessChoices(with current: Int) -> [Int] {
        stalenessDays.contains(current) ? stalenessDays : (stalenessDays + [current]).sorted()
    }

    static func stalenessTitle(_ days: Int) -> Text {
        switch days {
        case 14: Text("2 weeks")
        case 30: Text("1 month")
        case 60: Text("2 months")
        case 90: Text("3 months")
        case 180: Text("6 months")
        case 365: Text("A year")
        default: Text("\(days) days")
        }
    }

    /// One change sent to the family's doma from a section; when it is refused, that section
    /// says why.
    private func change(_ part: Part, _ m: FamilyModel, _ work: @escaping @MainActor () async -> Void) {
        Task {
            m.clearProblem()
            await work()
            failed = m.problem == nil ? nil : part
        }
    }

    private func problem(_ part: Part) -> String? {
        failed == part ? model?.problem : nil
    }

    /// The lock goes on only when the phone has something to unlock with: without a passcode
    /// it would lock the person out of doma.
    private func setLock(_ on: Bool) {
        lockProblem = nil
        if on, LockKind.current == nil {
            lockProblem = String(localized: "Set a passcode on this phone first. doma unlocks with it.")
            return
        }
        lockWithBiometrics = on
    }
}
