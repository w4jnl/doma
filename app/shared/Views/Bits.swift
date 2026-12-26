// The small pieces every screen shares: the offline badge, the armed button and the armed pill
// for anything that cannot be taken back, the primary button, relative times, the hairline.
import SwiftUI

/// One small badge in the toolbar when the family's doma is out of reach; never an alert. It
/// arrives and leaves like weather, and after an offline spell it says "caught up" once, for
/// a breath, when everything went up.
struct OfflineBadge: View {
    @Environment(Session.self) private var session
    @State private var now = Date()

    private var caughtUp: Bool {
        guard let at = session.syncer.caughtUpAt else { return false }
        return now.timeIntervalSince(at) < 1.5
    }

    var body: some View {
        Group {
            if session.syncer.offline {
                HStack(spacing: Tokens.space1) {
                    Symbol.unknown.image
                    Text("offline")
                    // after a minute, how long: "offline, 3m ago" reads as since when
                    if let at = session.syncer.lastSyncedAt, now.timeIntervalSince(at) > 60 {
                        Text(verbatim: ",")
                        RelativeText(millis: millis(at))
                    }
                }
                .accessibilityLabel(Text("offline"))
                .accessibilityIdentifier("offline")
                .transition(.opacity)
            } else if caughtUp {
                HStack(spacing: Tokens.space1) {
                    Symbol.done.image
                    Text("caught up")
                }
                .accessibilityLabel(Text("caught up"))
                .transition(.opacity)
            }
        }
        .font(.footnote)
        .imageScale(.small)
        .foregroundStyle(Tokens.inkMuted)
        .accessibilityElement(children: .combine)
        .animation(.easeInOut(duration: Tokens.motionBase), value: session.syncer.offline)
        .animation(.easeInOut(duration: Tokens.motionBase), value: caughtUp)
        .task(id: session.syncer.caughtUpAt) {
            guard session.syncer.caughtUpAt != nil else { return }
            now = Date()
            try? await Task.sleep(for: .seconds(1.5))
            now = Date()
        }
        .task(id: session.syncer.offline) {
            // while offline, the badge's clock ticks once a minute
            while session.syncer.offline, !Task.isCancelled {
                now = Date()
                try? await Task.sleep(for: .seconds(60))
            }
        }
    }
}

/// A destructive action arms in place: the first tap turns the button into "Really …?", the
/// second does it, and it disarms by itself after a few seconds.
struct ArmedButton: View {
    var title: LocalizedStringKey
    var armedTitle: LocalizedStringKey
    var role: ButtonRole? = .destructive
    /// The unarmed word's colour: muted, as a destructive verb is until it is armed; Clear,
    /// which finishes a shop, passes the accent.
    var tint: Color = Tokens.inkMuted
    var action: () -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var armed = false
    @State private var fired = 0
    @State private var disarm: Task<Void, Never>?

    var body: some View {
        Button(role: armed ? role : nil) {
            if armed {
                armed = false
                fired += 1
                disarm?.cancel()
                action()
            } else {
                armed = true
                disarm?.cancel()
                disarm = Task {
                    try? await Task.sleep(for: .seconds(4))
                    if !Task.isCancelled { armed = false }
                }
            }
        } label: {
            if armed {
                Text(armedTitle)
                    .foregroundStyle(Tokens.onOut)
                    .padding(.horizontal, Tokens.space2)
                    .padding(.vertical, Tokens.space1)
                    .background(Tokens.out, in: RoundedRectangle(cornerRadius: Tokens.radiusSM))
                    .scaleEffect(reduceMotion ? 1 : 1)
                    .transition(reduceMotion ? .opacity : .scale(scale: 0.96).combined(with: .opacity))
            } else {
                Text(title)
                    .transition(.opacity)
            }
        }
        .buttonStyle(.plain)
        .foregroundStyle(armed ? Tokens.onOut : tint)
        // arming warns in the hand, the second tap has weight; the 4 s disarm fades back
        .animation(Motion.of(reduceMotion, .spring(duration: Tokens.motionBase, bounce: 0.2)), value: armed)
        .sensoryFeedback(.warning, trigger: armed) { _, now in now }
        .sensoryFeedback(.impact(weight: .medium), trigger: fired)
        .accessibilityHint(armed ? Text("Tap again to confirm") : Text(""))
    }
}

/// What is armed on a screen: one thing at a time, by its id, and unarmed by itself after
/// four seconds. Arming warns in the hand and the second tap has weight, as ArmedButton does
/// for a button that stays where it is; this is for a pill that shows up in a row.
@MainActor @Observable
final class Arming {
    private(set) var armed: String?
    @ObservationIgnored private var disarm: Task<Void, Never>?

    func arm(_ id: String) {
        armed = id
        UINotificationFeedbackGenerator().notificationOccurred(.warning)
        disarm?.cancel()
        disarm = Task {
            try? await Task.sleep(for: .seconds(4))
            if !Task.isCancelled, armed == id { armed = nil }
        }
    }

    /// The second tap: unarmed, with the weight of something done.
    func fire() {
        cancel()
        UIImpactFeedbackGenerator(style: .medium).impactOccurred()
    }

    func cancel() {
        armed = nil
        disarm?.cancel()
    }
}

/// "Really …?" where the thing is, on `out`: the second tap of an armed action.
struct ArmedPill: View {
    var title: LocalizedStringKey
    var font: Font = .footnote
    let arming: Arming
    var action: () -> Void

    var body: some View {
        Button {
            arming.fire()
            action()
        } label: {
            Text(title)
                .font(font)
                .foregroundStyle(Tokens.onOut)
                .padding(.horizontal, Tokens.space2)
                .padding(.vertical, Tokens.space1)
                .background(Tokens.out, in: RoundedRectangle(cornerRadius: Tokens.radiusSM))
        }
        .buttonStyle(.borderless)
        .transition(.opacity)
        .accessibilityHint(Text("Tap again to confirm"))
    }
}

/// The one prominent button on a screen: the accent with the label that is made for it, in
/// both appearances. The system's prominent style writes white on the accent, which the dark
/// theme's accent is too light for.
struct PrimaryButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    @Environment(\.controlSize) private var size

    func makeBody(configuration: Configuration) -> some View {
        let large = size == .large || size == .extraLarge
        configuration.label
            .font(.body)
            .foregroundStyle(Tokens.onAccent)
            .tint(Tokens.onAccent)
            .padding(.horizontal, large ? Tokens.space5 - Tokens.space1 : Tokens.space3)
            .padding(.vertical, large ? Tokens.space3 + 2 : Tokens.space2 - 1)
            .background(Tokens.accent, in: Capsule())
            .opacity(enabled ? (configuration.isPressed ? 0.8 : 1) : 0.4)
            .contentShape(Capsule())
    }
}

/// The colours behind a swipe's words. The system writes them in white, which the dark theme's
/// accent, muted ink and out are too light for: in the dark each action wears the deep token of
/// its family, in the light the token itself. Tokens only, in a pairing of their own.
enum SwipeTint {
    /// The token behind each action, in the dark and in the light; TokensTests holds every one
    /// to 4.5:1 under white.
    nonisolated static let tokens: [(dark: String, light: String)] = [("accent-soft", "accent"), ("ink-faint", "ink-muted"), ("out-soft", "out")]

    static let edit = pair(tokens[0])
    static let quiet = pair(tokens[1])
    static let remove = pair(tokens[2])

    private static func pair(_ t: (dark: String, light: String)) -> Color {
        Color(uiColor: UIColor { traits in
            Tokens.uiColor(traits.userInterfaceStyle == .dark ? t.dark : t.light).resolvedColor(with: traits)
        })
    }
}

/// The system's page for this app, where the camera and notifications are allowed.
@MainActor
enum SystemSettings {
    static func open() {
        if let url = URL(string: UIApplication.openSettingsURLString) {
            UIApplication.shared.open(url)
        }
    }
}

/// A section's word over its rows: subheadline, muted, never shouting.
struct SectionHeader: View {
    var text: LocalizedStringKey

    init(_ text: LocalizedStringKey) {
        self.text = text
    }

    var body: some View {
        Text(text)
            .font(.subheadline)
            .foregroundStyle(Tokens.inkMuted)
            .padding(.top, Tokens.space4)
            .padding(.bottom, Tokens.space1)
            .textCase(nil)
    }
}

/// "3 wk ago", "yesterday", "in 2 days", with the absolute time for VoiceOver and on hover.
struct RelativeText: View {
    var millis: Int64
    @Environment(\.locale) private var locale

    /// What "now" is; the snapshot tests pin it.
    nonisolated(unsafe) static var now: @Sendable () -> Date = { Date() }

    var date: Date { Date(timeIntervalSince1970: Double(millis) / 1000) }

    var body: some View {
        Text(Self.string(for: date, locale: locale))
            .font(Tokens.mono(.footnote))
            .foregroundStyle(Tokens.inkMuted)
            .accessibilityLabel(Text(date, format: .dateTime.day().month().hour().minute()))
    }

    nonisolated(unsafe) private static var formatters: [Locale: RelativeDateTimeFormatter] = [:]

    static func string(for date: Date, locale: Locale) -> String {
        let f: RelativeDateTimeFormatter
        if let have = formatters[locale] {
            f = have
        } else {
            f = RelativeDateTimeFormatter()
            f.locale = locale
            f.unitsStyle = .abbreviated
            f.dateTimeStyle = .named
            formatters[locale] = f
        }
        return f.localizedString(for: date, relativeTo: now())
    }
}

/// A line of help under a title, in the voice of the design system.
struct HelpLine: View {
    var text: LocalizedStringKey

    var body: some View {
        Text(text)
            .font(.subheadline)
            .foregroundStyle(Tokens.inkMuted)
            .multilineTextAlignment(.center)
    }
}

/// One line for what went wrong, next to the thing; no apologies, no codes.
struct ProblemLine: View {
    var text: String?

    var body: some View {
        if let text, !text.isEmpty {
            Text(text)
                .font(.footnote)
                .foregroundStyle(Tokens.out)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

extension View {
    /// Row height from the tokens, taller in shop mode.
    func rowHeight(_ h: CGFloat = Tokens.rowH) -> some View {
        frame(minHeight: h)
    }
}

/// The app's version for About.
enum AppInfo {
    static var version: String {
        let v = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0"
        let b = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "0"
        return "\(v) (\(b))"
    }
}

/// A small dot in accent that says "new here": next to a count, or on an entry's symbol.
struct UnseenDot: View {
    var body: some View {
        Circle()
            .fill(Tokens.accent)
            .frame(width: Tokens.space2, height: Tokens.space2)
            .accessibilityHidden(true)
    }
}

/// The dot before a list's name, in the list's colour; the default list wears the accent.
struct ListDot: View {
    var colour: String

    var body: some View {
        Circle()
            .fill(Tokens.listColor(colour))
            .frame(width: Tokens.space3, height: Tokens.space3)
            .accessibilityHidden(true)
    }
}

/// The six list colours as a row of dots; the chosen one wears a ring in ink.
struct ColourDots: View {
    @Binding var colour: String

    var body: some View {
        HStack(spacing: Tokens.space3) {
            ForEach(Tokens.listColours, id: \.self) { c in
                Button {
                    colour = c
                } label: {
                    Circle()
                        .fill(Tokens.listColor(c))
                        .frame(width: Tokens.space5, height: Tokens.space5)
                        .padding(Tokens.space1)
                        .overlay(Circle().strokeBorder(Tokens.ink, lineWidth: colour == c ? 2 : 0))
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Self.name(c))
                .accessibilityAddTraits(colour == c ? [.isSelected] : [])
            }
        }
    }

    static func name(_ c: String) -> Text {
        switch c {
        case "list-1": Text("Teal")
        case "list-2": Text("Sky")
        case "list-3": Text("Violet")
        case "list-4": Text("Plum")
        case "list-5": Text("Gold")
        default: Text("Moss")
        }
    }
}

/// The accent disc at the head of an add bar: with something typed it adds it, as return does;
/// with nothing typed it calls the keyboard up.
struct AddDisc: View {
    var empty: Bool
    var add: () -> Void
    var focus: () -> Void

    var body: some View {
        Button {
            if empty { focus() } else { add() }
        } label: {
            ZStack {
                Circle()
                    .fill(Tokens.accent)
                    .frame(width: Tokens.space5, height: Tokens.space5)
                Image(systemName: "plus")
                    .font(.footnote.bold())
                    .foregroundStyle(Tokens.onAccent)
            }
            // a thumb's width to hit, in the room the disc already has
            .frame(minHeight: Tokens.rowH)
            .padding(.horizontal, Tokens.space2 + 2)
            .contentShape(Rectangle())
            .padding(.horizontal, -(Tokens.space2 + 2))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text("Add"))
        .accessibilityIdentifier("add-button")
    }
}

/// The way to put the keyboard down from an add bar, there while the bar's field has it up.
struct KeyboardDownButton: View {
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "keyboard.chevron.compact.down")
                .font(.body)
                .foregroundStyle(Tokens.inkMuted)
                .frame(minWidth: Tokens.rowH, minHeight: Tokens.rowH)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text("Hide the keyboard"))
        .accessibilityIdentifier("keyboard-down")
        .transition(.opacity)
    }
}
