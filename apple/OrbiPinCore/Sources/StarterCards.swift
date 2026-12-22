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
    private let source: String
    private let data: JSONValue
    private let hosts: [String] = []
    private let operations: [String] = []
    private let detail = true
    private let fallback: ViewDocument

    private enum CodingKeys: String, CodingKey {
        case key, title, symbol, source, data, hosts, operations, detail, fallback
    }

    public init(id: Kind, language: Language) {
        self.id = id
        self.language = language
        key = "starter-" + id.rawValue
        let zh = language == .zh
        let caption: String
        switch id {
        case .focus:
            title = zh ? "专注计时" : "Focus Timer"
            symbol = "timer"
            caption = "25:00"
            source = Self.focus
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
            caption = "0"
            source = Self.counter
            data = .object(["label":.string(title), "reset":.string(zh ? "重置" : "Reset")])
        case .checklist:
            title = zh ? "出门清单" : "Before You Leave"
            symbol = "checklist"
            caption = "0 / 3"
            source = Self.checklist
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
            caption = "breeze"
            source = Self.word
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
        fallback = ViewDocument(root:ViewNode(kind:.vstack(VStackNode(children:[
            ViewNode(kind:.text(TextNode(text:title,style:.headline))),
            ViewNode(kind:.text(TextNode(text:caption,style:.title)))
        ]))))
    }

    public var card: Card {
        let stamp = ServerDate.string(from:Date(timeIntervalSinceReferenceDate:0))
        var surface = Surface(id:"offline-" + id.rawValue,key:key,title:title,presentations:[.widget],
                              view:fallback,status:.active,version:1,createdAt:stamp,updatedAt:stamp)
        surface.cardSymbol = symbol
        surface.localWidget = LocalWidgetDefinition(source:source,data:data,detail:detail)
        return Card(primary:surface,members:[surface])
    }

    private static let focus = """
    function render(ctx) {
      const d = ctx.data, s = ctx.state
      const left = s.end ? Math.max(0, Math.ceil((s.end - Date.now()) / 1000)) : (s.remaining ?? d.seconds)
      const running = s.end && left > 0
      const minutes = String(Math.floor(left/60)).padStart(2,"0")
      const seconds = String(left%60).padStart(2,"0")
      const compact = ["inline","menuBar","circular","rectangular"].includes(ctx.family)
      const clock = running ? Timer(new Date(s.end).toISOString()).style("countdown") : Text(minutes+":"+seconds)
      if (compact) return clock.font(15,"medium","monospaced")
      const button = running ? Button(d.pause).action("pause") :
        left > 0 && s.remaining ? Button(d.resume).action("resume") : Button(d.start).action("start")
      return VStack([
        clock.font(ctx.family === "small" ? 26 : 32,"semibold","monospaced"),
        HStack([button,Button(d.reset).action("reset")]).gap(6),
        ctx.family === "detail" && Text(left===0 ? d.done : d.note).font(14).color("secondary")
      ]).gap(9)
    }
    function onAction(ctx) {
      const s=ctx.state, now=Date.now()
      if (ctx.action==="reset") { ctx.state={}; return }
      if (ctx.action==="pause" && s.end) {
        s.remaining=Math.max(0,Math.ceil((s.end-now)/1000)); delete s.end
      } else if (ctx.action==="resume" && s.remaining>0) {
        s.end=now+s.remaining*1000; delete s.remaining
      } else if (ctx.action==="start" && !(s.end>now)) {
        ctx.state={end:now+ctx.data.seconds*1000}
      }
    }
    """

    private static let counter = """
    function render(ctx) {
      const n=ctx.state.count ?? 0, compact=["inline","menuBar","circular","rectangular"].includes(ctx.family)
      const count=Text(n).font(compact ? 15 : 36,"semibold","rounded").contentTransition("numeric")
      if (compact) return count
      const small=ctx.family==="small"
      return VStack([
        count,
        HStack([Button("−1").action("subtract"),Button("+1").action("add").style("primary"),
          !small && Button(ctx.data.reset).action("reset")]),
        ctx.family==="detail" && HStack([Button("−10").action("minusTen"),Button("+10").action("plusTen")])
      ]).gap(9)
    }
    function onAction(ctx) {
      const delta={add:1,subtract:-1,minusTen:-10,plusTen:10}[ctx.action]
      if (Number.isFinite(delta)) ctx.state.count=(ctx.state.count ?? 0)+delta
      if (ctx.action==="reset") ctx.state.count=0
    }
    """

    private static let checklist = """
    function render(ctx) {
      const items=ctx.data.items, checked=items.filter(item=>ctx.state[item.id]===true)
      const total=checked.length+" / "+items.length
      if (["inline","menuBar","rectangular","circular"].includes(ctx.family)) return Text(total).font(15)
      const controls=items.map(item=>Toggle(item.label,ctx.state[item.id]===true).id(item.id).action("toggle",{id:item.id}))
      if (ctx.family==="detail") {
        controls.unshift(HStack([Text(ctx.data.label).bold(),Spacer(),Text(total).color("secondary")]),
          Progress(checked.length/items.length).color("brand"))
        controls.push(Button(ctx.data.reset).action("reset"))
      }
      return VStack(controls).gap(ctx.family==="small" ? 4 : 8)
    }
    function onAction(ctx) {
      if (ctx.action==="reset") { ctx.state={}; return }
      if (ctx.action==="toggle" && ctx.data.items.some(item=>item.id===ctx.params.id)) {
        const id=ctx.params.id
        ctx.state[id]=ctx.params.value===undefined ? !ctx.state[id] : ctx.params.value==="true"
      }
    }
    """

    private static let word = """
    function render(ctx) {
      const d = ctx.data, i = (ctx.state.index || 0) % d.words.length, row = d.words[i]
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
}

extension ManagementClient {
    public func installStarter(_ example: StarterCard) async throws -> Surface {
        let widget: Surface = try await post("widgets", body:JSONEncoder().encode(example))
        guard widget.localWidget != nil, widget.key == example.key, widget.programId == nil,
              widget.localWidget?.automationId == nil, widget.isActive else { throw OrbiPinError.invalidResponse }
        return widget
    }
}
