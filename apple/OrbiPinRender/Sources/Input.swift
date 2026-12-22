import Foundation
import OrbiPinCore

struct PreviewError: Error, CustomStringConvertible {
    let description: String
    init(_ message: String) { description = message }
}

enum Appearance: String, CaseIterable {
    case light, dark
}

struct Options {
    static let usage = "orbipin-render <file.json|-> <output-directory> [--appearance light|dark|both]"
    let input: String
    let directory: URL
    let appearances: [Appearance]

    init(_ args: [String]) throws {
        guard args.count == 2 || (args.count == 4 && args[2] == "--appearance"),
              !args[0].isEmpty, !args[1].isEmpty else { throw PreviewError(Self.usage) }
        input = args[0]
        directory = URL(fileURLWithPath: args[1], isDirectory: true)
        let choice = args.count == 4 ? args[3] : "both"
        if choice == "both" { appearances = Appearance.allCases }
        else if let selected = Appearance(rawValue: choice) { appearances = [selected] }
        else { throw PreviewError(Self.usage) }
    }

    func read() throws -> Data {
        let limit = 1 << 20
        let file = try input == "-" ? FileHandle.standardInput : FileHandle(forReadingFrom: URL(fileURLWithPath: input))
        defer { if input != "-" { try? file.close() } }
        var bytes = Data()
        while let chunk = try file.read(upToCount: limit + 1 - bytes.count), !chunk.isEmpty {
            bytes.append(chunk)
            if bytes.count > limit { throw PreviewError("Input exceeds 1 MiB.") }
        }
        return bytes
    }
}

enum PreviewInput {
    private typealias Object = [String: Any]

    static func decode(_ data: Data) throws -> [Card] {
        guard let root = try? JSONSerialization.jsonObject(with: data) as? Object else {
            throw PreviewError("Expected a View v2 or v3 document, surface or {surfaces: [...]}.")
        }
        let drafts: [Object]
        if let items = root["surfaces"] {
            guard let surfaces = items as? [Object], (1...32).contains(surfaces.count) else {
                throw PreviewError("Provide 1–32 surfaces per preview.")
            }
            drafts = surfaces
        } else if root["view"] != nil {
            drafts = [root]
        } else {
            drafts = [["view": root, "presentations": ["widget", "live_activity"]]]
        }
        let surfaces = try drafts.enumerated().map { index, draft -> Surface in
            let source = "Surface \(index + 1)"
            guard let raw = draft["view"] as? Object else { throw PreviewError("\(source) needs a view.") }
            let encoded = try JSONSerialization.data(withJSONObject: raw)
            guard encoded.count <= (raw["version"] as? Int == 3 ? 512 : 32) * 1024 else { throw PreviewError("\(source) exceeds the document limit.") }
            // Bound nesting before the recursive SwiftUI and $ref decoders.
            try validate(raw, depth: 0)
            guard let view = try? JSONDecoder().decode(ViewDocument.self, from: encoded), [2,3].contains(view.version) else {
                throw PreviewError("\(source) is not a valid View v2 or v3 document. Check root, variants and bindings.")
            }
            guard let names = (draft["presentations"] ?? ["widget"]) as? [String],
                  !names.isEmpty, names.allSatisfy({ Presentation(rawValue: $0) != nil }) else {
                throw PreviewError("\(source) presentations must be widget or live_activity.")
            }
            let sequence = String(format: "%02d", index + 1)
            var surface = Surface(id: draft["id"] as? String ?? sequence,
                                  title: draft["title"] as? String ?? "OrbiPin",
                                  presentations: names.compactMap(Presentation.init),
                                  view: view, status: .active, version: 1, createdAt: sequence, updatedAt: sequence)
            surface.cardTitle = draft["cardTitle"] as? String
            surface.cardSymbol = draft["cardSymbol"] as? String
            if let id = draft["cardId"] as? String {
                surface.cardId = "card:\(id)"
            } else if let key = draft["cardKey"] as? String, !key.isEmpty {
                surface.cardId = "key:\(key)"
            } else {
                surface.cardId = "surface:\(sequence)"
            }
            return surface
        }
        // Preview the documents chosen by the app, including a widget and a
        // separate activity sharing the same card, in original input order.
        let cards = Card.group(surfaces).sorted {
            ($0.members.map(\.createdAt).min() ?? "") < ($1.members.map(\.createdAt).min() ?? "")
        }
        guard cards.count <= 12 else { throw PreviewError("Preview up to 12 cards at once.") }
        return cards
    }

    private static func validate(_ value: Any, depth: Int) throws {
        guard depth <= 32 else { throw PreviewError("View nesting exceeds the preview limit.") }
        if let object = value as? Object {
            for item in object.values { try validate(item, depth: depth + 1) }
        } else if let array = value as? [Any] {
            for item in array { try validate(item, depth: depth + 1) }
        }
    }
}
