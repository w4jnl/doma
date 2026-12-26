// RootView is the first screen before any household, Scan, and the household's screens after:
// five tabs (Lists, Cards, Homes, Trip, Family).
import SwiftUI

struct RootView: View {
    @Environment(Session.self) private var session
    /// A link the system handed to doma, an invite or a browser's code: Scan takes it, asks
    /// what it has to ask and says how it went.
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
            // doma://invite/<host>#<token> from the invite page and doma://vouch/<host>#<code>
            // from the browser's Almost page: Scan takes either, asks the name on a first join
            // and before a browser is signed in, and says what went wrong
            guard session.storeProblem == nil else { return }
            openedCode = OpenedCode(text: url.absoluteString)
        }
        .sheet(item: $openedCode) { code in
            NavigationStack { ScanView(asSheet: true, opened: code.text) }
        }
    }
}
