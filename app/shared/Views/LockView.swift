// The lock: when the person asked for it in Settings, the app covers itself as soon as it is
// not in front, so the app switcher shows the cover too, and on the way back asks Face ID,
// Touch ID or the passcode, whichever the phone has. The cover is the ground with the mark and
// one button; nothing of the lists shows through. Kept on the device only.
import LocalAuthentication
import SwiftUI

/// How long the app stays open after it went to the background, in seconds; 0 locks at once,
/// `untilTomorrow` locks when the date turns.
enum LockAfter: Int, CaseIterable, Identifiable {
    case immediately = 0, halfMinute = 30, minute = 60, fiveMinutes = 300, quarterHour = 900, hour = 3600, day = 86_400, untilTomorrow = -1

    var id: Int { rawValue }

    var title: LocalizedStringKey {
        switch self {
        case .immediately: "Immediately"
        case .halfMinute: "30 seconds"
        case .minute: "1 minute"
        case .fiveMinutes: "5 minutes"
        case .quarterHour: "15 minutes"
        case .hour: "1 hour"
        case .day: "24 hours"
        case .untilTomorrow: "Until tomorrow"
        }
    }

    /// Whether a return at `now`, after leaving at `left`, has to ask again.
    func due(left: Date, now: Date) -> Bool {
        switch self {
        case .untilTomorrow: !Calendar.current.isDate(left, inSameDayAs: now)
        default: now.timeIntervalSince(left) >= Double(rawValue)
        }
    }
}

/// What this phone unlocks with: its name in the words of Settings and its symbol.
enum LockKind {
    case faceID, touchID, passcode

    /// What the phone has now; nil when it has no passcode at all, and so nothing to lock with.
    static var current: LockKind? {
        let ctx = LAContext()
        guard ctx.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) else { return nil }
        // the biometry is known once a policy was asked about
        _ = ctx.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: nil)
        switch ctx.biometryType {
        case .faceID: return .faceID
        case .touchID: return .touchID
        default: return .passcode
        }
    }

    var symbol: String {
        switch self {
        case .faceID: "faceid"
        case .touchID: "touchid"
        case .passcode: "lock"
        }
    }

    /// The Settings switch.
    var title: LocalizedStringKey {
        switch self {
        case .faceID: "Lock with Face ID"
        case .touchID: "Lock with Touch ID"
        case .passcode: "Lock with the passcode"
        }
    }

    /// The line under the switch.
    var footer: LocalizedStringKey {
        switch self {
        case .faceID: "Face ID, or the passcode, when you come back to doma after that long away."
        case .touchID: "Touch ID, or the passcode, when you come back to doma after that long away."
        case .passcode: "The passcode, when you come back to doma after that long away."
        }
    }
}

struct Lock: ViewModifier {
    @AppStorage("lock.biometrics") private var enabled = false
    @AppStorage("lock.after") private var after = LockAfter.immediately.rawValue
    @Environment(\.scenePhase) private var phase
    @Environment(Session.self) private var session
    /// A launch starts locked, from its first frame; the ask follows once the scene is active.
    @State private var locked = UserDefaults.standard.bool(forKey: "lock.biometrics") && !UITestHooks.testing
    /// doma is not in front: the cover is up, so the app switcher's picture and the first frame
    /// on the way back show the mark and nothing of the lists.
    @State private var away = false
    @State private var asking = false
    /// When the app last went to the background; the grace runs from here.
    @State private var left: Date?

    private var covered: Bool { enabled && (locked || away) }

    func body(content: Content) -> some View {
        content
            .overlay {
                if covered {
                    cover
                        // up at once, away with a fade
                        .transition(.asymmetric(insertion: .identity, removal: .opacity))
                }
            }
            .animation(.easeOut(duration: Tokens.motionBase), value: covered)
            // the Face ID sheet itself takes the app to inactive and back, so only background
            // locks, and only a locked app asks on return
            .onChange(of: phase) { _, now in
                guard enabled else { locked = false; away = false; return }
                switch now {
                case .background:
                    away = true
                    if left == nil { left = Date() }
                case .inactive:
                    away = true
                case .active:
                    // back within the grace: stay open; past it, or at launch: ask
                    if let left, !locked {
                        let grace = LockAfter(rawValue: after) ?? .immediately
                        if grace.due(left: left, now: Date()) { locked = true }
                    }
                    left = nil
                    away = false
                    if locked { unlock() }
                default:
                    break
                }
            }
            .onChange(of: enabled) { _, on in if !on { locked = false } }
            // what a sheet above the cover reads: Scan signs no browser in while this is on
            .onChange(of: enabled && locked, initial: true) { _, on in session.locked = on }
            .onChange(of: ObjectIdentifier(session)) { session.locked = enabled && locked }
    }

    private var cover: some View {
        ZStack {
            Tokens.ground.ignoresSafeArea()
            VStack(spacing: Tokens.space5) {
                Mark(size: 48)
                if locked {
                    Button {
                        unlock()
                    } label: {
                        Label("Unlock", systemImage: (LockKind.current ?? .passcode).symbol)
                    }
                    .buttonStyle(PrimaryButtonStyle())
                    .controlSize(.large)
                    .accessibilityIdentifier("unlock")
                }
            }
        }
        .accessibilityAddTraits(.isModal)
    }

    /// One ask at a time; a failure keeps the cover and the button.
    private func unlock() {
        guard !asking, !UITestHooks.testing else { return }
        asking = true
        let ctx = LAContext()
        ctx.localizedCancelTitle = String(localized: "Cancel")
        Task { @MainActor in
            defer { asking = false }
            do {
                let ok = try await ctx.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: String(localized: "Unlock doma"))
                if ok { locked = false }
            } catch {
                // stays locked; the button asks again
            }
        }
    }
}

extension View {
    func lockable() -> some View { modifier(Lock()) }
}
