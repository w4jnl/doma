// Scan: the first screen before any household, and Family's Join another. The camera
// full-bleed, the mark above it, one line of help, Paste a link as a text button; the display
// name is asked on the first join, and once more for a first join to another family's doma,
// filled in with the name used so far. Without a camera, the link field is what
// there is. A browser's sign-in code, scanned, pasted or opened from a link, is never acted on
// by itself: Scan asks, in place, whether to sign that browser in, and only the button does it.
import SwiftUI

struct ScanView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    var asSheet = false
    /// A link the system opened in doma, from the invite page or the browser's Almost page:
    /// taken as if scanned.
    var opened: String?
    /// A browser's code waiting for the person's yes.
    @State private var pending: VouchLink?
    @State private var pasting = false
    @State private var link = ""
    @State private var name = ""
    @State private var problem: String?
    @State private var busy = false
    @State private var scanned: String?
    @State private var nameAsked = false
    /// Set once a browser's code was accepted: the one line that says so.
    @State private var vouched = false
    /// The code the camera last handed over and when. The camera reads a code on every frame,
    /// so the same one is not taken again for a few seconds; a browser's code is single use and
    /// would otherwise come back as gone right after it worked.
    @State private var lastCode: (text: String, at: Date)?
    @FocusState private var focus: Field?

    enum Field { case link, name }

    private var needsName: Bool { session.needsName(for: link) }

    var body: some View {
        ZStack {
            Tokens.ground.ignoresSafeArea()
            VStack(spacing: Tokens.space5) {
                Mark(size: 48)
                    .padding(.top, Tokens.space6)
                if let pending {
                    confirm(pending)
                } else {
                    scan
                }
                ProblemLine(text: problem)
                    .padding(.horizontal, Tokens.space5)
                Spacer()
            }
        }
        .onAppear {
            if !QRScanner.isAvailable { focus = .link }
        }
        .task {
            if let opened, scanned == nil {
                scanned = opened
                accept(opened)
                return
            }
            // a UI test's QR, read as the camera would read it
            if let png = UITestHooks.qrPNG, scanned == nil, let code = UITestHooks.decodeQR(png: png) {
                scanned = code
                accept(code)
            }
        }
        .toolbar {
            if asSheet {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
        }
    }

    /// The question a browser's code asks, where the camera was: which doma, as whom, and the
    /// one button that signs the browser in. Nothing is sent before it, and nothing while the
    /// lock covers the app.
    private func confirm(_ v: VouchLink) -> some View {
        VStack(spacing: Tokens.space3) {
            Text("Sign in a browser on \(Self.host(v.server)) as \(session.context(for: v)?.displayName ?? "")?")
                .font(.headline)
                .foregroundStyle(Tokens.ink)
                .multilineTextAlignment(.center)
            HelpLine(text: "Only if it is the screen in front of you.")
            Button {
                vouch(v)
            } label: {
                if busy {
                    ProgressView()
                } else {
                    Text("Sign in the browser")
                }
            }
            .buttonStyle(PrimaryButtonStyle())
            .controlSize(.large)
            .frame(maxWidth: .infinity)
            .accessibilityIdentifier("vouch-confirm")
            .disabled(busy || session.locked)
            Button("Cancel") {
                pending = nil
                scanned = nil
                // the camera may still be on the code: it is not asked again right away
                if let last = lastCode { lastCode = (last.text, Date()) }
                // a link that opened doma has nothing else to do here
                if opened != nil { dismiss() }
            }
            .buttonStyle(.plain)
            .foregroundStyle(Tokens.inkMuted)
            .accessibilityIdentifier("vouch-cancel")
            .disabled(busy)
        }
        .padding(.horizontal, Tokens.space5)
        .frame(maxWidth: 480)
    }

    /// The doma's address as a person reads it: the host, with its port when it has one.
    static func host(_ server: URL) -> String {
        (server.host ?? "") + (server.port.map { ":\($0)" } ?? "")
    }

    /// The camera, the help line and the link field: Scan as it is until a code asks something.
    @ViewBuilder
    private var scan: some View {
        // a link that opened doma is the code already: no camera beside it
        if QRScanner.isAvailable, !pasting, opened == nil {
            CameraGate {
                QRScanner { code in
                    guard scanned == nil else { return }
                    if let last = lastCode, last.text == code, Date().timeIntervalSince(last.at) < 5 { return }
                    lastCode = (code, Date())
                    scanned = code
                    accept(code)
                }
                .frame(maxWidth: 480, maxHeight: 480)
                .clipShape(RoundedRectangle(cornerRadius: Tokens.radiusMD))
                .overlay(RoundedRectangle(cornerRadius: Tokens.radiusMD).strokeBorder(Tokens.line))
                .accessibilityLabel(Text("Camera"))
            }
            .padding(.horizontal, Tokens.space4)
        }
        if vouched {
            HelpLine(text: "The browser is signed in. Go back to it.")
                .accessibilityIdentifier("vouched")
        } else {
            HelpLine(text: asSheet ? "Scan the invite the owner shows you, or the code a browser shows to sign in." : "Scan your family's invite.")
        }
        if pasting || !QRScanner.isAvailable {
            VStack(spacing: Tokens.space3) {
                TextField("Invite link or code", text: $link)
                    .accessibilityIdentifier("invite-link")
                    .textFieldStyle(.plain)
                    .focused($focus, equals: .link)
                    .font(Tokens.mono(.body))
                    .padding(Tokens.space3)
                    .background(Tokens.surfaceSunk, in: RoundedRectangle(cornerRadius: Tokens.radiusSM))
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .keyboardType(.URL)
                    .onSubmit { if needsName { focus = .name } else { accept(link) } }
                if needsName {
                    TextField("Your name, as the family sees it", text: $name)
                        .accessibilityIdentifier("display-name")
                        .textFieldStyle(.plain)
                        .focused($focus, equals: .name)
                        .padding(Tokens.space3)
                        .background(Tokens.surfaceSunk, in: RoundedRectangle(cornerRadius: Tokens.radiusSM))
                        .onSubmit { accept(link) }
                }
                Button {
                    accept(link)
                } label: {
                    if busy {
                        ProgressView()
                    } else if VouchLink(link) != nil {
                        Text("Sign in the browser")
                    } else {
                        Text("Join")
                    }
                }
                .buttonStyle(PrimaryButtonStyle())
                .controlSize(.large)
                .frame(maxWidth: .infinity)
                .accessibilityIdentifier("join")
                .disabled(busy || link.trimmingCharacters(in: .whitespaces).isEmpty || (needsName && name.trimmingCharacters(in: .whitespaces).isEmpty))
            }
            .padding(.horizontal, Tokens.space5)
            .frame(maxWidth: 480)
        } else {
            Button("Paste a link") {
                pasting = true
                focus = .link
            }
            .buttonStyle(.plain)
            .foregroundStyle(Tokens.accent)
        }
    }

    /// Signs the browser in: the button's doing, and only with the app unlocked.
    private func vouch(_ v: VouchLink) {
        guard !busy, !session.locked else { return }
        busy = true
        problem = nil
        Task {
            do {
                try await session.vouch(v)
                vouched = true
                link = ""
                // the code is spent: the camera, still on it, must not send it again
            } catch {
                problem = error.localizedDescription
                scanned = nil
            }
            pending = nil
            busy = false
        }
    }

    private func accept(_ text: String) {
        guard !busy else { return }
        if let v = VouchLink(text) {
            // a browser's code only asks: the person answers with the button
            problem = nil
            vouched = false
            if session.context(for: v) == nil {
                problem = String(localized: "Join this doma first, then scan the browser's code.")
                scanned = nil
                return
            }
            focus = nil
            pending = v
            return
        }
        // a first join, here or to another family's doma, asks the name once: the field, with the
        // code in it and the name used so far
        if session.needsName(for: text), !nameAsked {
            nameAsked = true
            if name.trimmingCharacters(in: .whitespaces).isEmpty {
                name = session.contexts.first?.displayName ?? ""
            }
            link = text
            pasting = true
            focus = .name
            scanned = nil
            return
        }
        if session.needsName(for: text), name.trimmingCharacters(in: .whitespaces).isEmpty {
            focus = .name
            return
        }
        busy = true
        problem = nil
        Task {
            do {
                try await session.accept(text, displayName: name.trimmingCharacters(in: .whitespaces))
                if asSheet { dismiss() }
                // the one moment doma asks to show the family's adds: right after joining
                await PushDelegate.ask()
            } catch {
                problem = error.localizedDescription
                scanned = nil
            }
            busy = false
        }
    }
}
