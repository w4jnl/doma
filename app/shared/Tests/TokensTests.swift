// The design tokens against their source of truth: docs/design-system/tokens.json, read by path
// from this file's place in the repository, so a change there fails here until Tokens.swift
// follows. Both apps run these.
import XCTest
@testable import Doma

final class TokensTests: XCTestCase {
    /// The repository root: app/shared/Tests/TokensTests.swift is three levels under it.
    static let root = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()

    func tokens() throws -> [String: Any] {
        let url = Self.root.appendingPathComponent("docs/design-system/tokens.json")
        let data = try Data(contentsOf: url)
        return try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
    }

    func testColoursMatch() throws {
        let color = try XCTUnwrap(tokens()["color"] as? [String: Any])
        let list = try XCTUnwrap(color["tokens"] as? [[String: Any]])
        var seen = Set<String>()
        for t in list {
            let name = try XCTUnwrap(t["name"] as? String)
            let value = try XCTUnwrap(t["value"] as? [String: String])
            let dark = try XCTUnwrap(value["dark"]), light = try XCTUnwrap(value["light"])
            guard dark.hasPrefix("#") else { continue } // shadow-drawer: the web pages' only
            seen.insert(name)
            let have = try XCTUnwrap(Tokens.colors[name], "Tokens.colors lacks \(name)")
            XCTAssertEqual(have.dark, hex(dark), "\(name) dark")
            XCTAssertEqual(have.light, hex(light), "\(name) light")
        }
        XCTAssertEqual(Set(Tokens.colors.keys), seen, "Tokens.colors has names tokens.json does not")
    }

    /// What is written on a colour can be read on it: the primary button's label on the accent,
    /// and white, which the system writes on a swipe's action, on each swipe colour; 4.5:1 in
    /// both appearances.
    func testLabelsCanBeReadOnTheirGrounds() throws {
        func luminance(_ hex: UInt32) -> Double {
            func channel(_ v: UInt32) -> Double {
                let c = Double(v & 0xFF) / 255
                return c <= 0.03928 ? c / 12.92 : pow((c + 0.055) / 1.055, 2.4)
            }
            return 0.2126 * channel(hex >> 16) + 0.7152 * channel(hex >> 8) + 0.0722 * channel(hex)
        }
        func contrast(_ a: UInt32, _ b: UInt32) -> Double {
            let la = luminance(a), lb = luminance(b)
            return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
        }
        let accent = try XCTUnwrap(Tokens.colors["accent"]), onAccent = try XCTUnwrap(Tokens.colors["on-accent"])
        XCTAssertGreaterThanOrEqual(contrast(accent.dark, onAccent.dark), 4.5, "primary button, dark")
        XCTAssertGreaterThanOrEqual(contrast(accent.light, onAccent.light), 4.5, "primary button, light")
        XCTAssertLessThan(contrast(accent.dark, 0xFFFFFF), 3, "which is why white on the dark accent is not used")
        for t in SwipeTint.tokens {
            XCTAssertGreaterThanOrEqual(contrast(try XCTUnwrap(Tokens.colors[t.dark]).dark, 0xFFFFFF), 4.5, "\(t.dark), dark")
            XCTAssertGreaterThanOrEqual(contrast(try XCTUnwrap(Tokens.colors[t.light]).light, 0xFFFFFF), 4.5, "\(t.light), light")
        }
    }

    func testSizesMatch() throws {
        let size = try XCTUnwrap(tokens()["size"] as? [String: Any])
        let list = try XCTUnwrap(size["tokens"] as? [[String: Any]])
        var seen = Set<String>()
        for t in list {
            let name = try XCTUnwrap(t["name"] as? String)
            let value = try XCTUnwrap(t["value"] as? String)
            guard value.hasSuffix("px"), let px = Double(value.dropLast(2)) else { continue }
            seen.insert(name)
            XCTAssertEqual(Tokens.sizes[name], CGFloat(px), name)
        }
        XCTAssertEqual(Set(Tokens.sizes.keys), seen)
    }

    func testMotionMatches() throws {
        let motion = try XCTUnwrap(tokens()["motion"] as? [String: Any])
        let list = try XCTUnwrap(motion["tokens"] as? [[String: Any]])
        var seen = Set<String>()
        for t in list {
            let name = try XCTUnwrap(t["name"] as? String)
            let value = try XCTUnwrap(t["value"] as? String)
            guard value.hasSuffix("ms"), let ms = Double(value.dropLast(2)) else { continue }
            seen.insert(name)
            XCTAssertEqual(Tokens.motions[name], ms, name)
        }
        XCTAssertEqual(Set(Tokens.motions.keys), seen)
        XCTAssertEqual(Tokens.motionQuick * 1000, Tokens.motions["motion-quick"])
        XCTAssertEqual(Tokens.motionBase * 1000, Tokens.motions["motion-base"])
        XCTAssertEqual(Tokens.motionSettle * 1000, Tokens.motions["motion-settle"])
    }

    func testGlyphsMatch() throws {
        let glyph = try XCTUnwrap(tokens()["glyph"] as? [String: Any])
        let list = try XCTUnwrap(glyph["tokens"] as? [[String: Any]])
        var seen = Set<String>()
        for t in list {
            let name = try XCTUnwrap(t["name"] as? String)
            seen.insert(name)
            XCTAssertEqual(Tokens.glyphs[name], t["value"] as? String, name)
        }
        XCTAssertEqual(Set(Tokens.glyphs.keys), seen)
    }

    /// The app ships an AccentColor set in the asset catalogue that must stay the accent token.
    func testAccentAssetMatchesTheToken() throws {
        try assetMatches("ios", "AccentColor", token: "accent")
        // the phone's launch colour is the ground
        try assetMatches("ios", "LaunchBackground", token: "ground")
    }

    private func assetMatches(_ platform: String, _ set: String, token: String) throws {
        let accent = try XCTUnwrap(Tokens.colors[token])
        do {
            let url = Self.root.appendingPathComponent("app/\(platform)/Doma/Assets.xcassets/\(set).colorset/Contents.json")
            let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
            let colors = try XCTUnwrap(json["colors"] as? [[String: Any]])
            XCTAssertEqual(colors.count, 2, platform)
            for c in colors {
                let dark = (c["appearances"] as? [[String: Any]])?.contains { $0["value"] as? String == "dark" } ?? false
                let comps = try XCTUnwrap((c["color"] as? [String: Any])?["components"] as? [String: String])
                var value: UInt32 = 0
                for key in ["red", "green", "blue"] {
                    let hex = try XCTUnwrap(comps[key]).dropFirst(2)
                    value = value << 8 | UInt32(try XCTUnwrap(UInt8(hex, radix: 16)))
                }
                XCTAssertEqual(value, dark ? accent.dark : accent.light, "\(platform) \(set) \(dark ? "dark" : "light")")
            }
        }
    }

    func testNamedConstantsMatchTheTable() {
        XCTAssertEqual(Tokens.space1, Tokens.sizes["space-1"])
        XCTAssertEqual(Tokens.space7, Tokens.sizes["space-7"])
        XCTAssertEqual(Tokens.radiusMD, Tokens.sizes["radius-md"])
        XCTAssertEqual(Tokens.rowH, Tokens.sizes["row-h"])
        XCTAssertEqual(Tokens.rowHList, Tokens.sizes["row-h-list"])
        XCTAssertEqual(Tokens.rowHCompact, Tokens.sizes["row-h-compact"])
        XCTAssertEqual(Tokens.thumb, Tokens.sizes["thumb"])
        XCTAssertEqual(Tokens.Glyph.out, Tokens.glyphs["out"])
        XCTAssertEqual(Tokens.Glyph.done, Tokens.glyphs["done"])
    }

    func testCustomSymbolsAreInTheBundle() {
        for s in Symbol.allCases {
            XCTAssertNotNil(UIImage(named: s.name), s.name)
        }
    }

    func testFontsAreInTheBundle() {
        for weight in ["400", "700"] {
            XCTAssertNotNil(Bundle.main.url(forResource: "JetBrainsMono-" + weight, withExtension: "woff2", subdirectory: "fonts"), weight)
        }
    }

    private func hex(_ s: String) -> UInt32 {
        UInt32(s.dropFirst(), radix: 16) ?? 0
    }
}
