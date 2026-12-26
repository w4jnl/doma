// Cards (docs/design.md, "Cards"): the family's loyalty cards, one row per card with the shop's
// logo or its initials in the card's colour, the card last shown first; a tap shows the Card,
// the barcode large on white with the digits under it, bright and awake while it is in front;
// + adds one by camera, by a pasted picture or by typing, with the shop's name suggested from
// the bundled table; Edit, Share with the family and Remove behind a swipe. Every shopping list
// carries the card glyph that opens this screen, so the till is two taps from the list.
import AVFoundation
import SwiftUI
import UniformTypeIdentifiers
import UIKit

/// The route a list's card glyph and the Lists overview push.
struct CardsRoute: Hashable {}
struct CardRoute: Hashable { var id: String }

struct CardsView: View {
    @Environment(Session.self) private var session
    @State private var cards: Live<[CardRow]>?
    @State private var arming = Arming()
    @State private var adding = false
    @State private var editing: CardRow?
    /// This screen's claim on the syncer's polling.
    @State private var pollToken = UUID()

    var body: some View {
        let all = CardsShown.ordered(cards?.value ?? [], session: session)
        List {
            if all.isEmpty {
                Section {
                    HelpLine(text: "No cards yet. Add the first with +.")
                        .listRowBackground(Tokens.ground)
                        .listRowSeparator(.hidden)
                        .listRowInsets(EdgeInsets(top: 0, leading: Tokens.space4, bottom: 0, trailing: Tokens.space4))
                }
            } else {
                Section {
                    ForEach(all) { c in row(c) }
                }
            }
        }
        .listStyle(.plain)
        .textCase(nil)
        .scrollContentBackground(.hidden)
        .background(Tokens.ground)
        .environment(\.defaultMinListRowHeight, ListView.rowHeight)
        .navigationTitle("Cards")
        .navigationBarTitleDisplayMode(.large)
        .navigationDestination(for: CardRoute.self) { r in CardView(cardID: r.id) }
        .navigationDestination(isPresented: $adding) { AddCardView(editing: nil) }
        .navigationDestination(item: $editing) { c in AddCardView(editing: c.id) }
        .toolbar {
            ToolbarItem(placement: .automatic) { OfflineBadge() }
            ToolbarItem(placement: .primaryAction) {
                Button {
                    adding = true
                } label: {
                    Label("Add a card", systemImage: "plus")
                }
                .accessibilityIdentifier("add-card")
            }
        }
        .onAppear {
            observe()
            // a card's logo lands a moment after the card: sync as a list does while this is in front
            session.syncer.beginPolling(pollToken)
            session.syncer.kick()
        }
        .onDisappear { session.syncer.endPolling(pollToken) }
        .onChange(of: session.scope) { observe() }
    }

    private func observe() {
        guard let scope = session.scope else { return }
        cards = Live(session.store, initial: []) { db in try Queries.cards(db, scope) }
    }

    /// What is armed for a card's Share with the family, beside its id for Remove.
    static let sharing = "share:"

    private func row(_ c: CardRow) -> some View {
        NavigationLink(value: CardRoute(id: c.id)) {
            HStack(spacing: Tokens.space3) {
                CardTile(card: c, size: Tokens.rowH)
                VStack(alignment: .leading, spacing: 2) {
                    Text(c.name)
                        .foregroundStyle(Tokens.ink)
                    if c.isPersonal {
                        Text("Just me")
                            .font(.footnote)
                            .foregroundStyle(Tokens.inkMuted)
                    }
                }
                Spacer(minLength: Tokens.space2)
                if arming.armed == Self.sharing + c.id {
                    // sharing cannot be taken back: the family sees the card from then on
                    ArmedPill(title: "Really share?", arming: arming) { _ = try? CardActions.share(c, in: session) }
                        .accessibilityIdentifier("share-card-" + c.name)
                } else if arming.armed == c.id {
                    ArmedPill(title: "Really remove?", arming: arming) {
                        try? CardActions.archive(c, in: session)
                    }
                    .accessibilityIdentifier("remove-card-" + c.name)
                }
            }
            .padding(.vertical, Tokens.space1)
            .frame(minHeight: ListView.rowHeight)
        }
        .accessibilityIdentifier("card-" + c.name)
        .listRowBackground(Tokens.ground)
        .listRowSeparatorTint(Tokens.line)
        .listRowInsets(EdgeInsets(top: 0, leading: Tokens.space4, bottom: 0, trailing: Tokens.space4))
        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
            Button("Remove", role: .destructive) { arming.arm(c.id) }
                .tint(SwipeTint.remove)
            if c.isPersonal {
                Button("Share with the family") { arming.arm(Self.sharing + c.id) }
                    .tint(SwipeTint.quiet)
            }
            Button("Edit") { editing = c }
                .tint(SwipeTint.edit)
        }
    }

}

/// Which cards were shown last, per household on this device, so the one the family uses most
/// sits first.
@MainActor
enum CardsShown {
    static func key(_ session: Session) -> String { "cards.shown." + (session.currentRef?.key ?? "") }

    static func list(_ session: Session) -> [String] {
        UITestHooks.testing ? [] : (UserDefaults.standard.stringArray(forKey: key(session)) ?? [])
    }

    static func touch(_ id: String, session: Session) {
        guard !UITestHooks.testing else { return }
        var ids = list(session).filter { $0 != id }
        ids.insert(id, at: 0)
        UserDefaults.standard.set(Array(ids.prefix(50)), forKey: key(session))
    }

    static func ordered(_ cards: [CardRow], session: Session) -> [CardRow] {
        let shown = list(session)
        let rank = Dictionary(uniqueKeysWithValues: shown.enumerated().map { ($1, $0) })
        return cards.sorted { a, b in
            switch (rank[a.id], rank[b.id]) {
            case let (ra?, rb?): return ra < rb
            case (_?, nil): return true
            case (nil, _?): return false
            default: return a.name.localizedStandardCompare(b.name) == .orderedAscending
            }
        }
    }
}

/// The shop's logo, or its initials in the card's colour.
struct CardTile: View {
    var card: CardRow
    var size: CGFloat
    @Environment(Session.self) private var session

    var body: some View {
        Group {
            if let logoID = card.logoID, let cg = session.photos.logo(cardID: card.id, logoID: logoID) {
                // a logo is drawn for white: the same white tile and the same margin for every shop,
                // in both appearances
                Image(decorative: cg, scale: 1)
                    .resizable()
                    .scaledToFit()
                    .padding(size / 9)
                    .frame(width: size, height: size)
                    .background(Color.white, in: RoundedRectangle(cornerRadius: Tokens.radiusSM))
                    .overlay(RoundedRectangle(cornerRadius: Tokens.radiusSM).strokeBorder(Tokens.line))
            } else {
                Text(card.initials)
                    .font(Tokens.mono(fixed: size * 0.4, bold: true))
                    .foregroundStyle(Tokens.onAccent)
                    .frame(width: size, height: size)
                    .background(Tokens.listColor(card.colour), in: RoundedRectangle(cornerRadius: Tokens.radiusSM))
            }
        }
        .accessibilityHidden(true)
    }
}

// MARK: - Card

/// The barcode large on white, the digits under it; bright and awake while in front.
struct CardView: View {
    var cardID: String
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @State private var card: Live<CardRow?>?
    @State private var brightnessBefore: CGFloat?
    @State private var arming = Arming()
    @State private var editing = false

    var body: some View {
        let c = card?.value ?? nil
        ZStack {
            Tokens.ground.ignoresSafeArea()
            if let c {
                VStack(spacing: Tokens.space3) {
                    // Share and Remove from the More menu ask once more here, over the card
                    if arming.armed == CardsView.sharing + c.id {
                        ArmedPill(title: "Really share?", arming: arming) {
                            _ = try? CardActions.share(c, in: session)
                            dismiss()
                        }
                    } else if arming.armed == c.id {
                        ArmedPill(title: "Really remove?", arming: arming) {
                            try? CardActions.archive(c, in: session)
                            dismiss()
                        }
                        .accessibilityIdentifier("really-remove-card")
                    }
                    VStack(spacing: 0) {
                        // the band: the shop's logo or initials and its name, in the card's colour
                        HStack(spacing: Tokens.space3) {
                            CardTile(card: c, size: Tokens.rowH)
                            Text(c.name)
                                .font(.title3.weight(.semibold))
                                .foregroundStyle(Tokens.onAccent)
                            Spacer()
                        }
                        .padding(Tokens.space4)
                        .background(Tokens.listColor(c.colour))
                        // the code on white, whatever the appearance, with room around it
                        VStack(spacing: Tokens.space3) {
                            if let cg = Barcode.image(c.value, format: c.format) {
                                Image(decorative: cg, scale: 1)
                                    .interpolation(.none)
                                    .resizable()
                                    .aspectRatio(contentMode: .fit)
                                    .frame(maxWidth: Barcode.isLinear(c.format) ? 360 : 240)
                                    .accessibilityIdentifier("barcode")
                            } else {
                                Text("This code cannot be drawn; show the number.")
                                    .font(.footnote)
                                    .foregroundStyle(.black.opacity(0.6))
                            }
                            Text(c.value)
                                .font(Tokens.mono(.title3))
                                .foregroundStyle(.black)
                                .textSelection(.enabled)
                                .accessibilityIdentifier("card-number")
                            Text(Barcode.name(of: c.format))
                                .font(.footnote)
                                .foregroundStyle(.black.opacity(0.5))
                        }
                        .frame(maxWidth: .infinity)
                        .padding(.horizontal, Tokens.space5)
                        .padding(.vertical, Tokens.space6)
                        .background(Color.white)
                    }
                    .clipShape(RoundedRectangle(cornerRadius: Tokens.radiusMD))
                    .frame(maxWidth: 480)
                }
                .padding(.horizontal, Tokens.space4)
                .padding(.top, Tokens.space4)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .animation(.easeOut(duration: Tokens.motionQuick), value: arming.armed)
            }
        }
        .navigationTitle("")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .automatic) { OfflineBadge() }
            if let c {
                ToolbarItem(placement: .primaryAction) {
                    // what a swipe on the card's row offers, where it can be seen
                    Menu {
                        Button("Edit") { editing = true }
                        if c.isPersonal {
                            Button("Share with the family") { arming.arm(CardsView.sharing + c.id) }
                        }
                        Button("Remove", role: .destructive) { arming.arm(c.id) }
                    } label: {
                        Label("More", systemImage: "ellipsis.circle")
                    }
                    .accessibilityIdentifier("card-more")
                }
            }
        }
        .navigationDestination(isPresented: $editing) { AddCardView(editing: cardID) }
        .onAppear {
            observe()
            CardsShown.touch(cardID, session: session)
            if scenePhase == .active { brighten() }
        }
        .onDisappear(perform: dim)
        // bright and awake only while doma is in front with the card: leaving doma from here
        // gives the phone its own brightness back
        .onChange(of: scenePhase) { _, now in
            if now == .active { brighten() } else { dim() }
        }
        .onChange(of: session.scope) { observe() }
    }

    private func brighten() {
        UIApplication.shared.isIdleTimerDisabled = true
        guard brightnessBefore == nil, let screen = Self.screen, !UITestHooks.testing else { return }
        brightnessBefore = screen.brightness
        screen.brightness = 1
    }

    private func dim() {
        UIApplication.shared.isIdleTimerDisabled = false
        if let before = brightnessBefore, let screen = Self.screen {
            screen.brightness = before
        }
        brightnessBefore = nil
    }

    private func observe() {
        guard let scope = session.scope else { return }
        let id = cardID
        card = Live(session.store, initial: nil) { db in try Queries.card(db, scope, id: id) }
    }

    private static var screen: UIScreen? {
        UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first?.screen
    }
}

// MARK: - Add a card

/// Add a card, or edit one: the camera at the top until a code is read, Paste for a picture on
/// the clipboard, the number with its format, the shop's name with the bundled table's
/// suggestions under it, and whose card it is. One screen, two fields: the one exception to
/// the one-field rule beside Scan.
struct AddCardView: View {
    var editing: String?
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var value = ""
    @State private var format = "code128"
    @State private var formatChosen = false
    @State private var name = ""
    @State private var domain: String?
    @State private var pickedName: String?
    @State private var personal = false
    @State private var scanned = false
    @State private var suggestions: [Shop] = []
    @State private var problem: String?
    @State private var card: CardRow?
    @FocusState private var focus: Field?

    enum Field { case number, shop }

    /// The device's country, which picks a chain's local website.
    private static var region: String? { Locale.current.region?.identifier }

    private var canSave: Bool {
        !name.trimmingCharacters(in: .whitespaces).isEmpty && !CardActions.cleaned(value).isEmpty
    }

    var body: some View {
        List {
            if editing == nil, QRScanner.isAvailable, !scanned {
                Section {
                    CameraGate(help: "Point the camera at the card's barcode.") {
                        QRScanner(found: { _ in }, types: Barcode.cameraTypes, foundType: { code, type in take(code, type) })
                            .frame(height: 200)
                            .clipShape(RoundedRectangle(cornerRadius: Tokens.radiusMD))
                            .overlay(RoundedRectangle(cornerRadius: Tokens.radiusMD).strokeBorder(Tokens.line))
                            .accessibilityLabel(Text("Camera"))
                    }
                    .frame(maxWidth: .infinity)
                    .listRowBackground(Tokens.ground)
                    .listRowSeparator(.hidden)
                    .listRowInsets(EdgeInsets(top: 0, leading: Tokens.space4, bottom: 0, trailing: Tokens.space4))
                }
            }
            Section {
                HStack(spacing: Tokens.space3) {
                    TextField("Number", text: $value)
                        .textFieldStyle(.plain)
                        .font(Tokens.mono(.body))
                        .focused($focus, equals: .number)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.characters)
                        .submitLabel(.next)
                        .onSubmit { focus = .shop }
                        .accessibilityIdentifier("card-value")
                    PasteButton(supportedContentTypes: [.image, .plainText]) { providers in
                        paste(providers)
                    }
                    .labelStyle(.iconOnly)
                    .buttonBorderShape(.capsule)
                    .controlSize(.small)
                    .accessibilityIdentifier("paste-picture")
                }
                .listRowBackground(ListsView.rowGround)
                Picker("Format", selection: $format) {
                    ForEach(Barcode.formats, id: \.id) { f in
                        Text(f.name).tag(f.id)
                    }
                }
                .pickerStyle(.menu)
                .onChange(of: format) { formatChosen = true }
                .listRowBackground(ListsView.rowGround)
            } header: {
                SectionHeader("Barcode")
            } footer: {
                ProblemLine(text: problem)
            }
            Section {
                TextField("Shop", text: $name)
                    .textFieldStyle(.plain)
                    .focused($focus, equals: .shop)
                    .submitLabel(.done)
                    .onSubmit(save)
                    .accessibilityIdentifier("card-shop")
                    .listRowBackground(ListsView.rowGround)
                ForEach(suggestions) { s in
                    Button {
                        name = s.name
                        pickedName = s.name
                        domain = s.domain(for: Self.region)
                        suggestions = []
                    } label: {
                        HStack {
                            Text(s.name)
                                .foregroundStyle(Tokens.ink)
                            Spacer()
                            if let d = s.domain(for: Self.region) {
                                Text(d)
                                    .font(Tokens.mono(.footnote))
                                    .foregroundStyle(Tokens.inkMuted)
                            }
                        }
                    }
                    .buttonStyle(.plain)
                    .listRowBackground(Tokens.surfaceSunk)
                    .accessibilityIdentifier("shop-" + s.name)
                }
                if editing == nil {
                    Picker("Who sees it", selection: $personal) {
                        Text("Household").tag(false)
                        Text("Just me").tag(true)
                    }
                    .pickerStyle(.segmented)
                    .listRowBackground(ListsView.rowGround)
                }
            } header: {
                SectionHeader("Shop")
            }
        }
        .listStyle(.insetGrouped)
        .textCase(nil)
        .scrollContentBackground(.hidden)
        .background(Tokens.ground)
        .navigationTitle(editing == nil ? "Add a card" : "Edit card")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button(editing == nil ? "Add" : "Save", action: save)
                    .disabled(!canSave)
                    .accessibilityIdentifier("save-card")
            }
        }
        .onChange(of: value) { _, now in
            problem = nil
            if !formatChosen { format = CardActions.guessFormat(for: now) }
        }
        .onChange(of: name) { _, now in
            if pickedName != now { domain = nil }
            suggestions = pickedName == now ? [] : Shops.suggest(now)
        }
        .onAppear(perform: load)
    }

    private func load() {
        if let editing, let scope = session.scope, let c = try? session.store.read(scope, { db, s in try Queries.card(db, s, id: editing) }) {
            card = c
            value = c.value
            format = c.format
            formatChosen = true
            name = c.name
            pickedName = c.name
            domain = c.domain
            personal = c.isPersonal
        }
        // the caret blinks, so a picture of this screen is taken with no field focused
        guard !UITestHooks.testing else { return }
        focus = editing == nil && QRScanner.isAvailable ? nil : (editing == nil ? .number : .shop)
    }

    /// A code the camera read.
    private func take(_ code: String, _ type: AVMetadataObject.ObjectType) {
        guard !scanned else { return }
        guard let f = Barcode.format(of: type, value: code) else {
            problem = String(localized: "doma cannot draw this kind of code.")
            return
        }
        value = code
        format = f
        formatChosen = true
        scanned = true
        problem = nil
        focus = .shop
    }

    /// The clipboard: a picture, read for its barcode, which is the way out of another wallet;
    /// or a number copied from somewhere, taken as typed.
    private func paste(_ providers: [NSItemProvider]) {
        guard let p = providers.first else { return }
        Task {
            if p.hasItemConformingToTypeIdentifier(UTType.image.identifier) {
                let data = await Self.data(from: p, as: .image)
                guard let data, let cg = PhotoLoader.decode(data), let read = Barcode.read(cg) else {
                    problem = String(localized: "No barcode in the picture.")
                    return
                }
                value = read.value
                format = read.format
                formatChosen = true
                scanned = true
                problem = nil
                focus = .shop
            } else if let data = await Self.data(from: p, as: .plainText), let text = String(data: data, encoding: .utf8) {
                let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
                guard !t.isEmpty else { return }
                formatChosen = false
                value = t
                problem = nil
                focus = .shop
            }
        }
    }

    private static func data(from provider: NSItemProvider, as type: UTType) async -> Data? {
        await withCheckedContinuation { cont in
            _ = provider.loadDataRepresentation(for: type) { data, _ in cont.resume(returning: data) }
        }
    }

    private func save() {
        guard canSave else { return }
        guard let v = Barcode.normalized(value, format: format) else {
            problem = String(localized: "That is not a valid \(Barcode.name(of: format)).")
            return
        }
        do {
            if let card {
                try CardActions.edit(card, name: name, format: format, value: v, domain: domain, in: session)
            } else {
                let all = (try? session.scope.flatMap { scope in try session.store.read(scope) { db, s in try Queries.cards(db, s) } }) ?? []
                try CardActions.add(name: name, format: format, value: v, domain: domain, personal: personal, colour: CardActions.nextColour(all), in: session)
            }
            dismiss()
        } catch {
            problem = error.localizedDescription
        }
    }
}
