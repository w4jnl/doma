// What a person types into the add field, split into item, quantity, unit and note: the port of
// internal/domain/qty.go, with the same unit table, so the two sides read "500 g gehakt" alike.
import Foundation

struct ParsedEntry: Equatable, Sendable {
    var name: String
    /// nil when no quantity was typed.
    var qty: Double?
    var unit: String
    var note: String
}

enum EntryText {
    /// The units the parser recognises; anything else stays in the note. "×" reads as "x".
    static let units: Set<String> = ["x", "st", "stuks", "pcs", "g", "kg", "ml", "cl", "l", "pak", "fles", "zak", "blik", "bos"]

    private static let number = try! NSRegularExpression(pattern: "^([0-9]+(?:[.,][0-9]+)?)([^0-9\\s.,]*)$")

    /// "melk 2", "2 melk", "2x melk", "500 g gehakt", "1,5 l melk" and "melk (the small jar)"
    /// give the item melk or gehakt with qty 2 / 2 / 2 / 500 / 1.5 / none and unit x / x / x /
    /// g / l / none. Nothing typed is lost.
    static func parse(_ text: String) -> ParsedEntry {
        var e = ParsedEntry(name: "", qty: nil, unit: "", note: "")
        var s = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if let open = s.lastIndex(of: "("), open != s.startIndex, s.hasSuffix(")") {
            e.note = String(s[s.index(after: open)..<s.index(before: s.endIndex)]).trimmingCharacters(in: .whitespacesAndNewlines)
            s = String(s[..<open]).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        var toks = s.split(whereSeparator: { $0.isWhitespace || $0.isNewline }).map(String.init)
        if let (n, unit, used) = leadingQty(toks) {
            e.qty = n
            e.unit = unit
            toks.removeFirst(used)
        } else if let (n, unit, used) = trailingQty(toks) {
            e.qty = n
            e.unit = unit
            toks.removeLast(used)
        }
        e.name = toks.joined(separator: " ")
        if e.name.isEmpty, e.qty != nil {
            // a bare number is a name, not a quantity of nothing
            e.name = text.trimmingCharacters(in: .whitespacesAndNewlines)
            e.qty = nil
            e.unit = ""
        }
        if e.name.unicodeScalars.count > Limits.name {
            // a pasted paragraph: the name takes what a name may hold and the rest is the note
            let name = e.name.clamped(to: Limits.name)
            let rest = e.name.dropFirst(name.count).trimmingCharacters(in: .whitespaces)
            e.name = name.trimmingCharacters(in: .whitespaces)
            e.note = [rest, e.note].filter { !$0.isEmpty }.joined(separator: " ")
        }
        e.note = e.note.clamped(to: Limits.note)
        return e
    }

    /// The line a row would be typed as, for Edit: the name, the quantity and the note in
    /// brackets, "melk 2x (the small jar)", so that parse reads back what the row holds.
    static func line(name: String, qty: Double?, unit: String?, note: String) -> String {
        var s = name
        if let qty { s += " " + EntryRow.quantity(qty, unit) }
        if !note.isEmpty { s += " (" + note + ")" }
        return s
    }

    private static func parseNumber(_ tok: String) -> (Double, String)? {
        let t = tok.lowercased()
        let range = NSRange(t.startIndex..., in: t)
        guard let m = number.firstMatch(in: t, range: range),
              let numR = Range(m.range(at: 1), in: t), let sufR = Range(m.range(at: 2), in: t),
              let n = Double(t[numR].replacingOccurrences(of: ",", with: ".")),
              // a run of digits too long to be a quantity stays part of the name
              n.isFinite, n < Limits.quantity
        else { return nil }
        var suffix = String(t[sufR])
        if suffix == "×" { suffix = "x" }
        return (n, suffix)
    }

    /// "2 melk", "2x melk", "500 g gehakt", "1,5 l melk".
    private static func leadingQty(_ toks: [String]) -> (Double, String, Int)? {
        guard toks.count >= 2, let (n, suffix) = parseNumber(toks[0]) else { return nil }
        if !suffix.isEmpty {
            return units.contains(suffix) ? (n, suffix, 1) : nil
        }
        if let u = unitToken(toks[1]), toks.count > 2 {
            return (n, u, 2)
        }
        return (n, "x", 1)
    }

    /// "melk 2", "gehakt 500 g", "melk 2x".
    private static func trailingQty(_ toks: [String]) -> (Double, String, Int)? {
        guard toks.count >= 2 else { return nil }
        let last = toks[toks.count - 1]
        if let (n, suffix) = parseNumber(last) {
            if suffix.isEmpty { return (n, "x", 1) }
            return units.contains(suffix) ? (n, suffix, 1) : nil
        }
        if let u = unitToken(last), toks.count >= 3, let (n, suffix) = parseNumber(toks[toks.count - 2]), suffix.isEmpty {
            return (n, u, 2)
        }
        return nil
    }

    private static func unitToken(_ tok: String) -> String? {
        var t = tok.lowercased()
        if t == "×" { t = "x" }
        return units.contains(t) ? t : nil
    }
}

/// How long the server lets a text be (docs/event-schema.json), counted as it counts: an event
/// over these is refused, so what is written is cut to them first.
enum Limits {
    static let name = 200
    static let note = 500
    static let unit = 16
    static let colour = 32
    static let section = 40
    static let cardValue = 200
    static let domain = 200
    /// A typed number at or over this is no quantity.
    static let quantity: Double = 1_000_000

    /// The longest a payload's text field may be, by its key; nil for a field with no limit.
    static func length(of key: String) -> Int? {
        switch key {
        case "name": name
        case "note": note
        case "unit": unit
        case "colour": colour
        case "section": section
        case "value": cardValue
        case "domain": domain
        default: nil
        }
    }

    /// A payload with every text field cut to its limit.
    static func clamped(_ payload: JSONValue) -> JSONValue {
        guard case .object(var o) = payload else { return payload }
        for (key, value) in o {
            if case .string(let s) = value, let n = length(of: key), s.unicodeScalars.count > n {
                o[key] = .string(s.clamped(to: n))
            }
        }
        return .object(o)
    }
}

extension String {
    /// The start of the text that fits in n Unicode scalars, whole characters only.
    func clamped(to n: Int) -> String {
        guard unicodeScalars.count > n else { return self }
        var out = ""
        var used = 0
        for ch in self {
            used += ch.unicodeScalars.count
            if used > n { break }
            out.append(ch)
        }
        return out
    }
}
