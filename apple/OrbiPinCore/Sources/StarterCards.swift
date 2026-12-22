import Foundation

/// A bundled snapshot is display data only. Installation sends the selected
/// example ID and language, never source code or an arbitrary client document.
public struct StarterCard: Identifiable, Sendable {
    public enum Kind: String, Decodable, CaseIterable, Sendable {
        case focus, counter, checklist
    }

    public enum Language: String, Sendable {
        case en, zh

        public init(localization: String?) {
            self = Locale.Language(identifier: localization ?? "en").languageCode?.identifier == "zh" ? .zh : .en
        }
    }

    public let id: Kind
    public let card: Card
    public let language: Language

    public static func load(_ data: Data, language: Language, now: Date = Date()) throws -> [StarterCard] {
        struct Template: Decodable {
            let id: Kind
            let surface: JSONValue
        }
        let decoder = JSONDecoder()
        let templates = try decoder.decode([String: [Template]].self, from: data)
        guard let entries = templates[language.rawValue], !entries.isEmpty,
              Set(entries.map(\.id)).count == entries.count else { throw OrbiPinError.invalidResponse }

        return try entries.map { entry in
            guard case let .object(fields) = entry.surface,
                  case let .string(stamp) = fields["createdAt"],
                  let reference = ServerDate.parse(stamp) else { throw OrbiPinError.invalidResponse }

            let shifted = entry.surface.shiftingDates(by: now.timeIntervalSince(reference))
            let surface = try decoder.decode(Surface.self, from: JSONEncoder().encode(shifted))
            guard surface.presentations.contains(.widget) else { throw OrbiPinError.invalidResponse }
            let card = Card(primary: surface, members: [surface])
            return StarterCard(id: entry.id, card: card, language: language)
        }
    }
}

private extension JSONValue {
    /// Keep the original duration across widgets, the Lock Screen and the
    /// island. Literal text (even a date-shaped string) must not be rewritten.
    func shiftingDates(by offset: TimeInterval) -> JSONValue {
        switch self {
        case .array(let values):
            return .array(values.map { $0.shiftingDates(by: offset) })
        case .object(let object):
            var result = object
            for (key, value) in object {
                if ["createdAt", "updatedAt", "expiresAt", "date", "target"].contains(key),
                   case let .string(raw) = value, let date = ServerDate.parse(raw) {
                    result[key] = .string(ServerDate.string(from: date.addingTimeInterval(offset)))
                } else {
                    result[key] = value.shiftingDates(by: offset)
                }
            }
            return .object(result)
        default:
            return self
        }
    }
}

public struct StarterReceipt: Decodable, Sendable {
    public let programId: String
    public let jobId: String?

    /// Only show the card published by the acknowledged program, even if
    /// another program writes an identically named card in the meantime.
    public func cardID(in cards: [Card]) -> String? {
        cards.first { $0.primary.programId == programId }?.id
    }

    public func failed(in events: [Event]) -> Bool {
        guard let jobId else { return false }
        return events.contains { event in
            guard event.programId == programId, event.type == "program.failed" || event.type == "job.skipped",
                  case let .object(fields) = event.data else { return false }
            return fields["jobId"] == .string(jobId)
        }
    }
}

extension ManagementClient {
    public func installStarter(_ kind: StarterCard.Kind, language: StarterCard.Language) async throws -> StarterReceipt {
        let receipt: StarterReceipt = try await post("examples/" + kind.rawValue,
            body: JSONEncoder().encode(["language": language.rawValue]))
        guard !receipt.programId.isEmpty, receipt.jobId?.isEmpty != true else { throw OrbiPinError.invalidResponse }
        return receipt
    }
}

/// This interactive example uses exactly the script and data that get installed.
/// A guest supplies an in-memory state dictionary and never writes to the account.
public struct WordStarter: Sendable, Encodable {
    public static let widgetKey = "starter-word"
    private let key = widgetKey
    private let symbol = "book.closed"
    private let source = """
    function render(ctx) {
      const d = ctx.data, i = ctx.state.index || 0, row = d.words[i]
      const current = (i + 1) + " / " + d.words.length
      const answer = ctx.state.revealed ? row[2] : row[1]
      if (ctx.family === "circular") return Text(current)
      if (ctx.family === "inline" || ctx.family === "menuBar") return Text(row[0])
      if (ctx.family === "rectangular") return VStack([Text(row[0]).bold(), Text(answer)])
      const controls = [Button(ctx.state.revealed ? d.hide : d.show).action("flip"), Button(d.next).action("next")]
      const small = ctx.family === "small"
      const body = [
        HStack([Text(row[0]).font(small ? 18 : 26, "semibold", "serif"), Spacer(), Text(current).color("muted").font(12)]),
        Text(answer).color("muted").font(15),
        small ? VStack(controls).gap(4) : HStack(controls)
      ]
      if (ctx.family === "detail") {
        body.push(Divider(), Text(d.list).bold())
        for (const word of d.words) body.push(HStack([Text(word[0]), Spacer(), Text(word[2]).color("muted")]))
      }
      return VStack(body).gap(small ? 5 : 12)
    }
    function onAction(ctx) {
      if (ctx.action === "flip") ctx.state.revealed = !ctx.state.revealed
      if (ctx.action === "next") {
        ctx.state.index = ((ctx.state.index || 0) + 1) % ctx.data.words.length
        ctx.state.revealed = false
      }
    }
    """
    private let data: JSONValue
    private let title: String
    private let detail = true
    private let hosts: [String] = []
    private let operations: [String] = []
    private let fallback: ViewDocument

    public init(language: StarterCard.Language) {
        let zh = language == .zh
        title = zh ? "今日单词" : "Word Cards"
        let words = [
            ["breeze", "/briːz/", zh ? "微风" : "a light wind"],
            ["glimpse", "/ɡlɪmps/", zh ? "一瞥" : "a brief look"],
            ["mellow", "/ˈmeləʊ/", zh ? "柔和的" : "soft and warm"],
            ["kindle", "/ˈkɪndl/", zh ? "点燃" : "to start a fire"]
        ]
        data = .object([
            "words": .array(words.map { .array($0.map { .string($0) }) }),
            "show": .string(zh ? "查看释义" : "Reveal"), "hide": .string(zh ? "隐藏释义" : "Hide"),
            "next": .string(zh ? "下一个" : "Next"), "list": .string(zh ? "今日词表" : "Today’s words")
        ])
        fallback = ViewDocument(root: ViewNode(kind: .vstack(VStackNode(children: [
            ViewNode(kind: .text(TextNode(text: words[0][0], style: .title, weight: .semibold))),
            ViewNode(kind: .text(TextNode(text: words[0][2])))
        ]))))
    }

    public var card: Card {
        let stamp = ServerDate.string(from: Date(timeIntervalSinceReferenceDate: 0))
        var surface = Surface(id: "offline-word", key: key, title: title, presentations: [.widget],
                              view: fallback, status: .active, version: 1, createdAt: stamp, updatedAt: stamp)
        surface.cardSymbol = symbol
        surface.localWidget = LocalWidgetDefinition(source: source, data: data, hosts: hosts,
                                                    operations: operations, detail: detail)
        return Card(primary: surface, members: [surface])
    }
}

extension ManagementClient {
    public func installWordWidget(_ starter: WordStarter) async throws -> Surface {
        let widget: Surface = try await post("widgets", body: JSONEncoder().encode(starter))
        guard widget.localWidget != nil, widget.key == WordStarter.widgetKey,
              widget.programId == nil, widget.isActive else { throw OrbiPinError.invalidResponse }
        return widget
    }
}
