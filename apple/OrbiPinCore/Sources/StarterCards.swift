import Foundation

/// Offline tryout and installation use the same local JS and immutable input.
/// Only the flat widget definition is posted. A user's trial state, credentials
/// and any similarly named legacy automations stay outside the request.
public struct StarterCard: Identifiable, Sendable, Encodable {
    public enum Kind: String, CaseIterable, Sendable { case focus, counter, checklist, word }
    public enum Language: String, Sendable {
        case en, zh
        public init(localization: String?) {
            self = Locale.Language(identifier: localization ?? "en").languageCode?.identifier == "zh" ? .zh : .en
        }
    }

    public let id: Kind
    public let language: Language
    public let key: String
    public let title: String
    private let symbol: String
    private let script: String
    private let data: JSONValue

    private enum CodingKeys: String, CodingKey {
        case key, title, script, data
        case symbol = "cardSymbol"
    }

    public init(id: Kind, language: Language) {
        self.id = id
        self.language = language
        key = "starter-" + id.rawValue
        let zh = language == .zh
        switch id {
        case .focus:
            title = zh ? "专注计时" : "Focus Timer"
            symbol = "timer"
            script = Self.focus
            data = .object([
                "label": .string(title), "seconds": .number(1500),
                "start": .string(zh ? "开始" : "Start"), "pause": .string(zh ? "暂停" : "Pause"),
                "resume": .string(zh ? "继续" : "Resume"), "reset": .string(zh ? "重置" : "Reset"),
                "done": .string(zh ? "本次专注已结束" : "Session complete"),
                "note": .string(zh ? "本机倒计时，结束时不响铃。" : "Local countdown. No alarm sounds when it ends.")
            ])
        case .counter:
            title = zh ? "计数器" : "Counter"
            symbol = "plusminus.circle"
            script = Self.counter
            data = .object(["label":.string(title), "reset":.string(zh ? "重置" : "Reset")])
        case .checklist:
            title = zh ? "出门清单" : "Before You Leave"
            symbol = "checklist"
            script = Self.checklist
            data = .object([
                "label":.string(title), "reset":.string(zh ? "重置" : "Reset"),
                "items":.array([
                    .object(["id":.string("keys"),"label":.string(zh ? "钥匙" : "Keys")]),
                    .object(["id":.string("phone"),"label":.string(zh ? "手机" : "Phone")]),
                    .object(["id":.string("wallet"),"label":.string(zh ? "钱包" : "Wallet")])
                ])
            ])
        case .word:
            title = zh ? "今日单词" : "Word Cards"
            symbol = "book.closed"
            script = Self.word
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
        }
    }

    public var card: Card {
        let stamp = ServerDate.string(from: Date(timeIntervalSinceReferenceDate: 0))
        let placeholder = ViewDocument(root: ViewNode(kind: .text(TextNode(text: title))))
        var surface = Surface(id: "offline-" + id.rawValue, key: key, title: title, presentations: [.widget],
                              view: placeholder, status: .active, version: 1, createdAt: stamp, updatedAt: stamp)
        surface.cardSymbol = symbol
        surface.script = script
        surface.data = data
        return Card(primary: surface, members: [surface])
    }

    private static let focus = """
    function render(ctx) {
      const d = ctx.data, s = ctx.state
      const left = s.end ? Math.max(0, Math.ceil((s.end - ctx.now) / 1000)) : (s.remaining ?? d.seconds)
      const running = left > 0 && s.end != null
      const minutes = String(Math.floor(left / 60)).padStart(2, "0")
      const seconds = String(left % 60).padStart(2, "0")
      const clock = running
        ? {type:"timer", target:new Date(s.end).toISOString(), direction:"down"}
        : {type:"text", text:minutes + ":" + seconds}
      const compact = {...clock, design:"monospaced", weight:"medium"}
      const time = {...compact, style:"largeTitle", weight:"semibold"}
      const action = running ? "pause" : (s.remaining > 0 ? "resume" : "start")
      const main = {type:"button", label:d[action], actionId:action, style:"primary"}
      const buttons = {type:"hstack", gap:8, children:[main, {type:"button", label:d.reset, actionId:"reset"}]}
      const note = {type:"text", text:left === 0 ? d.done : d.note, style:"caption", color:"muted"}
      return {version:2, root:{type:"vstack", gap:8, children:[time, buttons, note]}, variants:{
        widgetSmall:{type:"vstack", gap:8, children:[{...time, style:"title"}, main]},
        lockScreenInline:compact, lockScreenCircular:compact, lockScreenRectangular:compact
      }}
    }
    function onAction(ctx) {
      const s = ctx.state, now = ctx.now
      if (ctx.action === "reset") { ctx.state = {}; return }
      if (ctx.action === "pause" && s.end) {
        s.remaining = Math.max(0, Math.ceil((s.end - now) / 1000))
        delete s.end
      } else if (ctx.action === "resume" && s.remaining > 0) {
        s.end = now + s.remaining * 1000
        delete s.remaining
      } else if (ctx.action === "start" && !(s.end > now)) {
        ctx.state = {end:now + ctx.data.seconds * 1000}
      }
    }
    """

    private static let counter = """
    function render(ctx) {
      const number = {type:"text", text:String(ctx.state.count ?? 0), design:"rounded", weight:"bold"}
      const minus = {type:"button", label:"−1", actionId:"subtract"}
      const plus = {type:"button", label:"+1", actionId:"add", style:"primary"}
      const reset = {type:"button", label:ctx.data.reset, actionId:"reset"}
      const count = {...number, style:"largeTitle"}
      return {version:2, root:{type:"vstack", gap:8, children:[
        count, {type:"hstack", gap:8, children:[minus, plus, reset]}
      ]}, variants:{
        widgetSmall:{type:"vstack", gap:8, children:[count, {type:"hstack", gap:4, children:[minus, plus]}]},
        lockScreenInline:number, lockScreenCircular:number, lockScreenRectangular:number
      }}
    }
    function onAction(ctx) {
      const delta = {add:1, subtract:-1}[ctx.action]
      if (Number.isFinite(delta)) ctx.state.count = (ctx.state.count ?? 0) + delta
      if (ctx.action === "reset") ctx.state.count = 0
    }
    """

    private static let checklist = """
    function render(ctx) {
      const items = ctx.data.items
      const checked = items.filter(item => ctx.state[item.id] === true).length
      const total = {type:"text", text:checked + " / " + items.length, weight:"semibold"}
      const controls = items.map(item => ({
        type:"toggle", label:item.label, isOn:ctx.state[item.id] === true,
        actionId:"toggle", params:{id:item.id}
      }))
      const large = {type:"vstack", gap:12, children:[
        {type:"hstack", children:[{type:"text", text:ctx.data.label, style:"headline"}, {type:"spacer"}, total]},
        {type:"progress", value:checked/items.length}, ...controls,
        {type:"button", label:ctx.data.reset, actionId:"reset"}
      ]}
      return {version:2, root:{type:"vstack", gap:8, children:controls}, variants:{
        widgetSmall:{type:"vstack", gap:4, children:controls}, widgetLarge:large, widgetExtraLarge:large,
        lockScreenInline:total, lockScreenCircular:total, lockScreenRectangular:total
      }}
    }
    function onAction(ctx) {
      if (ctx.action === "reset") { ctx.state = {}; return }
      const id = ctx.params.id
      if (ctx.action === "toggle" && ctx.data.items.some(item => item.id === id)) {
        ctx.state[id] = ctx.params.value === undefined ? !ctx.state[id] : ctx.params.value === "true"
      }
    }
    """

    private static let word = """
    function render(ctx) {
      const d = ctx.data, i = (ctx.state.index || 0) % d.words.length, row = d.words[i]
      const current = {type:"text", text:(i + 1) + " / " + d.words.length, style:"caption", color:"muted"}
      const word = {type:"text", text:row[0], design:"serif", weight:"semibold"}
      const answer = {type:"text", text:ctx.state.revealed ? row[2] : row[1], color:"muted", style:"subheadline"}
      const flip = {type:"button", label:ctx.state.revealed ? d.hide : d.show, actionId:"flip"}
      const next = {type:"button", label:d.next, actionId:"next", style:"primary"}
      const body = [
        {type:"hstack", children:[{...word, style:"title"}, {type:"spacer"}, current]},
        answer, {type:"hstack", gap:8, children:[flip, next]}
      ]
      const large = {type:"vstack", gap:12, children:[...body,
        {type:"divider"}, {type:"text", text:d.list, style:"headline"},
        ...d.words.map(item => ({type:"hstack", children:[
          {type:"text", text:item[0]}, {type:"spacer"}, {type:"text", text:item[2], color:"muted"}
        ]}))
      ]}
      return {version:2, root:{type:"vstack", gap:8, children:body}, variants:{
        widgetSmall:{type:"vstack", gap:4, children:[{...word, style:"headline"}, answer, flip, next]},
        widgetLarge:large, widgetExtraLarge:large, lockScreenCircular:current,
        lockScreenRectangular:{type:"vstack", gap:4, children:[word, answer]},
        lockScreenInline:word
      }}
    }
    function onAction(ctx) {
      if (ctx.action === "flip") ctx.state.revealed = !ctx.state.revealed
      if (ctx.action === "next") {
        ctx.state.index = ((ctx.state.index || 0) + 1) % ctx.data.words.length
        ctx.state.revealed = false
      }
    }
    """
}

extension ManagementClient {
    public func installStarter(_ example: StarterCard) async throws -> Surface {
        let surface: Surface = try await post("surfaces", body: JSONEncoder().encode(example))
        guard surface.script != nil, surface.key == example.key, surface.programId == nil,
              surface.isActive else { throw OrbiPinError.invalidResponse }
        return surface
    }
}
