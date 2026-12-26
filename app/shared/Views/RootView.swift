// RootView is the first screen before any household, Scan, and the household's screens after:
// five tabs (Lists, Cards, Homes, Trip, Family).
import SwiftUI

struct RootView: View {
    @Environment(Session.self) private var session
    /// A browser's code the system handed to doma, shown on Scan while the phone vouches.
    @State private var openedCode: OpenedCode?

    struct OpenedCode: Identifiable {
        let id = UUID()
        let text: String
    }

    var body: some View {
        Group {
            if let problem = session.storeProblem {
                // the store did not open: say so, and show nothing that could be written to
                VStack(spacing: Tokens.space5) {
                    Mark(size: 48)
                    ProblemLine(text: problem)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, Tokens.space5)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .accessibilityIdentifier("store-problem")
            } else if session.hasHousehold {
                MainView()
            } else {
                ScanView()
            }
        }
        .tint(Tokens.accent)
        .background(Tokens.ground)
        .lockable()
        .onOpenURL { url in
            // doma://vouch/<host>#<code> from the browser's Almost page: Scan takes it and says
            // how it went; doma://invite#<token> from the invite page joins
            guard session.storeProblem == nil else { return }
            if VouchLink(url.absoluteString) != nil {
                openedCode = OpenedCode(text: url.absoluteString)
                return
            }
            Task { try? await session.accept(url.absoluteString, displayName: session.context?.displayName ?? "") }
        }
        .sheet(item: $openedCode) { code in
            NavigationStack { ScanView(asSheet: true, opened: code.text) }
        }
    }
}
