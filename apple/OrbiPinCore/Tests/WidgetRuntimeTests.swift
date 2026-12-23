import XCTest
@testable import OrbiPinCore

final class WidgetRuntimeTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private let counter = """
    function onAction(ctx) {
      ctx.state.n = (ctx.state.n ?? 0) + 1
      if (ctx.action === "broken") ctx.state.invalid = true
    }
    function render(ctx) {
      if (ctx.state.invalid) return {version:2, root:{type:"not-a-node"}}
      const text = ctx.data.label + ":" + (ctx.state.n ?? 0) + ":" + ctx.now
      return {version:2, root:{type:"text",text}, variants:{widgetSmall:{type:"text",text}}}
    }
    """

    private func surface(_ source: String) -> Surface {
        Surface(id: "one", title: "Widget", presentations: [.widget],
                view: ViewDocument(root: ViewNode(kind: .text(TextNode(text: "fallback")))),
                status: .active, version: 1, createdAt: "", updatedAt: "", script: source,
                data: .object(["label": .string("A")]))
    }

    private func directory() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return dir
    }

    private func text(_ view: ViewDocument) -> String {
        if case .text(let node) = view.root.kind { return node.text }
        XCTFail("Expected text")
        return ""
    }

    func testSingleSynchronousActionRendersAllVariantsWithImmutableInput() throws {
        let item = surface("""
        let renders = 0
        function onAction(ctx) {
          ctx.state.n = Number(ctx.params.step)
          ctx.state.action = ctx.action
        }
        function render(ctx) {
          if (++renders !== 1) throw Error("duplicate render")
          const data = {word:ctx.data.label, number:String(ctx.state.n)}
          return {version:2, data, root:{type:"text",text:{$ref:"word"}},
            variants:{widgetSmall:{type:"text",text:{$ref:"number"}}}, onTap:{actionId:"again"}}
        }
        """)
        let result = try WidgetRuntime.trial(item, action: "add", params: ["step": "4"], state: [:], now: now)
        XCTAssertEqual(result.state, ["n": .number(4), "action": .string("add")])
        XCTAssertEqual(text(result.view), "A")
        XCTAssertEqual(result.view.variants?.widgetSmall?.kind, .text(TextNode(text: "4")))
        XCTAssertEqual(result.view.onTap, .action(actionId: "again", params: nil))
        let wire = try JSONDecoder().decode(Surface.self, from: JSONEncoder().encode(item))
        XCTAssertEqual(wire, item)
        XCTAssertEqual(text(wire.view), "fallback")
    }

    func testScriptRejectsDynamicCodeJobsAndNativeOperations() {
        for source in [
            "async function render(ctx) { return {} }",
            "function render(ctx) { return import('missing') }",
            "function render(ctx) { return {then(){}} }",
            "function render(ctx) { return Promise.resolve(1) }",
            "function render(ctx) { queueMicrotask(()=>{}); return {version:2,root:{type:'text',text:'ok'}} }",
            "function render(ctx) { new Uint8Array(1); return {version:2,root:{type:'text',text:'ok'}} }",
            "function render(ctx) { return {version:2,root:{type:'button',label:'Add',actionId:'add'}} }",
            "function render(ctx) { return {version:2, root:{type:'text',text:String(eval('1'))}} }",
            "function render(ctx) { return {version:2, root:{type:'text',text:String(Function('return 1')())}} }",
            "function render(ctx) { return ctx.system('timer.start', {}) }",
            "function render(ctx) { return ctx.fetch('https://example.org') }",
            "function render(ctx) { return fetch('https://example.org') }"
        ] {
            XCTAssertThrowsError(try WidgetRuntime.render(surface(source), state: [:]), source)
        }
        let script = "function render(){return {version:2, root:{type:'text', text:'ok'}}}"
        for action in ["async function onAction(ctx){}", "function onAction(ctx){return {then(){}}}",
                       "function onAction(ctx){ctx.data.label='X'}", "function onAction(ctx){ctx.data={}}",
                       "function onAction(ctx){ctx.state = []}", "function onAction(ctx){ctx.state.value=NaN}",
                       "function onAction(ctx){ctx.state.value='x'.repeat(65536)}"] {
            XCTAssertThrowsError(try WidgetRuntime.simulate(surface(script + action), action: "add", state: [:]), action)
        }
    }

    func testRenderingCannotChangeInputOrPersistNonJSON() {
        for expression in ["ctx.data.label = 'X'", "ctx.state.n = 1", "ctx.state = {}",
                           "ctx.state.nested[0].key = 'x'"] {
            let script = "function render(ctx){\(expression);return {version:2,root:{type:'text',text:'ok'}}}"
            XCTAssertThrowsError(try WidgetRuntime.render(surface(script), state: [
                "nested": .array([.object(["key": .string("original")])])
            ]), expression)
        }
    }

    func testVMReportsErrorsAndSurvivesFailure() throws {
        XCTAssertThrowsError(try WidgetRuntime.render(surface("function render(){throw Error('missing word')}"), state: [:])) {
            XCTAssertTrue($0.localizedDescription.contains("missing word"), $0.localizedDescription)
        }
        for source in ["function render(){while(true){}}", "function render(){return 'x'.repeat(100000000)}",
                       "function render(){return render()}", "function render(){"] {
            let start = Date()
            XCTAssertThrowsError(try WidgetRuntime.render(surface(source), state: [:]))
            XCTAssertLessThan(Date().timeIntervalSince(start), 2)
        }
        XCTAssertEqual(text(try WidgetRuntime.render(surface(counter), state: [:], now: now)), "A:0:1800000000000")
    }

    func testNoScriptMayOwnAnAutomationOrLiveActivity() throws {
        var item = surface(counter)
        item.programId = "cloud"
        XCTAssertThrowsError(try WidgetRuntime.render(item, state: [:]))
        item.programId = nil
        item.presentations.append(.liveActivity)
        XCTAssertFalse(item.supportsLiveActivity)
        XCTAssertThrowsError(try WidgetRuntime.render(item, state: [:]))
        item.script = nil
        XCTAssertTrue(item.supportsLiveActivity)
        XCTAssertEqual(try WidgetRuntime.resolve(item), item)
    }

    func testInvalidAndHiddenLocalOutputIsRejected() throws {
        for object in [
            "{version:1, root:{type:'text', text:'X'}}",
            "{version:2, root:{type:'button', label:'add', actionId:'add', local:true}}",
            "{version:2, root:{type:'text',text:'x'},variants:{wrong:{type:'text',text:'x'}}}",
            "{version:2, root:{type:'text',text:'x'},onTap:{url:'file:///etc'}}",
            "{version:2, root:{type:'text',text:'x'},onTap:{actionId:'add', local:true}}",
            "{version:2, root:{type:'text',text:'x', frame:{width:1}}}",
            "{version:2, root:{type:'vstack', children:Array(25).fill({type:'divider'})}}",
            "{version:2, root:{type:'progress',value:2}}",
            "{version:2, root:{type:'image',source:{kind:'url',url:'https://example.org'},frame:{width:32,height:32}}}",
            "{version:2, root:{type:'vstack', children:[{type:'text',text:'x',when:{ref:'hidden'},gap:5}]}}",
            "{version:2, root:Array(13).fill(0).reduce(n=>({type:'hstack',children:[n]}),{type:'divider'})}",
            "{version:2, root:{type:'grid',children:Array(11).fill({type:'vstack',children:Array(24).fill({type:'divider'})})}}"
        ] {
            let source = "function render(ctx){return \(object)}"
            XCTAssertThrowsError(try WidgetRuntime.render(surface(source), state: [:]), object)
        }
        let link = surface("function render(){return {version:2,root:{type:'button',label:'Open',url:'https://example.org'}}}")
        guard case .link = try WidgetRuntime.render(link, state: [:]).root.kind else {
            return XCTFail("An explicit navigation target must remain a link")
        }
    }

    func testTapAliasesNormalizeAfterAnActionAcrossAllVariants() throws {
        let item = surface("""
        function onAction(ctx) { ctx.state.ready = true }
        function render(ctx) {
          if (!ctx.state.ready) return {version:2, root:{type:'text', text:'waiting'}}
          return {version:2, data:{id:'7', run:'retry', page:'https://example.org'},
                  root:{type:'button', label:'Open', onTap:{url:{$ref:'page'}}},
                  onTap:{actionId:'tap'},
                  variants:{widgetMedium:{type:'link',label:'Retry',
                            onTap:{actionId:{$ref:'run'},params:{id:{$ref:'id'}}}}}}
        }
        """)
        let result = try WidgetRuntime.trial(item, action: "go", state: [:])
        XCTAssertEqual(result.view.onTap, .action(actionId: "tap", params: nil))
        XCTAssertEqual(result.view.root.kind, .link(LinkNode(label: "Open", url: "https://example.org", style: .secondary)))
        XCTAssertEqual(result.view.variants?.widgetMedium?.kind,
                       .button(ButtonNode(label: "Retry", actionId: "retry", params: ["id": "7"], style: .plain)))
        let saved = try JSONEncoder().encode(result.view)
        XCTAssertEqual(try JSONDecoder().decode(ViewDocument.self, from: saved), result.view)
        for bad in [
            "{type:'button',label:'X',onTap:{url:'https://example.org'},actionId:'retry'}",
            "{type:'link',label:'X',onTap:{actionId:'a',url:'https://example.org'}}",
            "{type:'button',label:'X',onTap:{actionId:'a',local:true}}",
            "{type:'text',text:'X',onTap:{actionId:'a'}}"
        ] {
            let source = "function render(){return {version:2,root:\(bad)}}"
            XCTAssertThrowsError(try WidgetRuntime.render(surface(source), state: [:]))
        }
    }

    func testCacheDoesNotReexecuteForAnotherSizeOrMetadataOnlyChange() throws {
        let root = try directory()
        var item = surface(counter)
        let cache = WidgetCache(root: root, device: "device", id: item.id)
        let first = try cache.read(item, now: now)
        XCTAssertEqual(text(first), "A:0:1800000000000")
        item.version += 1
        let later = now.addingTimeInterval(20)
        XCTAssertEqual(try cache.read(item, now: later), first)
        XCTAssertEqual(try cache.read(item, now: later).variants?.widgetSmall?.kind, first.root.kind)
        let tapped = try cache.commit(item, action: "add", now: later)
        XCTAssertEqual(text(tapped), "A:1:1800000020000")
        XCTAssertTrue(cache.needsLocalTimeline(now: later))
        XCTAssertTrue(cache.needsLocalTimeline(now: later.addingTimeInterval(1)))
        XCTAssertFalse(cache.needsLocalTimeline(now: later.addingTimeInterval(10)))
        item.data = .object(["label": .string("B")])
        XCTAssertEqual(text(try cache.read(item, now: later)), "B:1:1800000020000")
        item.script = counter.replacingOccurrences(of: "ctx.data.label", with: "'new'")
        XCTAssertEqual(text(try cache.read(item, now: later)), "new:1:1800000020000")
        let other = WidgetCache(root: root, device: "other", id: item.id)
        XCTAssertEqual(text(try other.read(item, now: later)), "new:0:1800000020000")
        cache.discard()
        XCTAssertEqual(text(try cache.read(item, now: later)), "new:0:1800000020000")
    }

    func testRebuildOfBrokenViewRetainsDecodableState() throws {
        let root = try directory()
        let item = surface(counter)
        let cache = WidgetCache(root: root, device: "one", id: item.id)
        try cache.commit(item, action: "add", now: now)
        let files = try FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)
        let saved = try XCTUnwrap(files.first { $0.pathExtension.isEmpty })
        try Data(#"{"state":{"n":7},"view":false}"#.utf8).write(to: saved, options: .atomic)
        XCTAssertEqual(text(try cache.read(item, now: now)), "A:7:1800000000000")
        XCTAssertEqual(text(try cache.commit(item, action: "add", now: now)), "A:8:1800000000000")
    }

    func testBadRenderAndStaleCommitPreserveBothStateAndView() throws {
        let root = try directory()
        let item = surface(counter)
        let cache = WidgetCache(root: root, device: "a", id: item.id)
        let first = try cache.commit(item, action: "add", now: now)
        XCTAssertThrowsError(try cache.commit(item, action: "broken", now: now))
        var checked = false
        let stale = WidgetCache(root: root, device: "a", id: item.id) {
            if checked { throw WidgetFailure.changed }
            checked = true
        }
        XCTAssertThrowsError(try stale.commit(item, action: "add", now: now))
        XCTAssertEqual(try cache.read(item, now: now), first)
        XCTAssertEqual(text(try cache.commit(item, action: "add", now: now)), "A:2:1800000000000")
    }

    func testConcurrentTapsReadLatestStateUnderOneLock() throws {
        let root = try directory()
        let item = surface(counter)
        let time = now
        DispatchQueue.concurrentPerform(iterations: 8) { _ in
            let cache = WidgetCache(root: root, device: "a", id: item.id)
            do { try cache.commit(item, action: "add", now: time) }
            catch { XCTFail("Tap failed: \(error)") }
        }
        let cache = WidgetCache(root: root, device: "a", id: item.id)
        XCTAssertEqual(text(try cache.read(item, now: now)), "A:8:1800000000000")
    }

    func testCountdownExpiresOnceEvenWhenOnlyPresentInVariant() throws {
        let item = surface("""
        function render(ctx) {
          const root = {type:"text", text:String(ctx.now)}
          const end = 1800000005000
          const timer = {type:"timer",target:new Date(end).toISOString()}
          return {version:2,root,variants:{widgetSmall:ctx.now < end ? timer : root}}
        }
        """)
        let cache = WidgetCache(root: try directory(), device: "a", id: item.id)
        let first = try cache.read(item, now: now)
        XCTAssertEqual(first.countdownDeadline(after: now), now.addingTimeInterval(5))
        XCTAssertEqual(try cache.read(item, now: now.addingTimeInterval(4)), first)
        XCTAssertTrue(cache.needsLocalTimeline(now: now.addingTimeInterval(5)))
        let next = try cache.read(item, now: now.addingTimeInterval(5))
        XCTAssertEqual(text(next), "1800000005000")
        XCTAssertEqual(try cache.read(item, now: now.addingTimeInterval(6)), next)
    }

    func testSurfaceCacheRechecksCredentialsAndSharedBytes() throws {
        let suite = "orbipin.tests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let vault = MemoryVault()
        let app = SharedStore(defaults: defaults, credentials: vault)
        let widget = SharedStore(defaults: defaults, credentials: vault)
        try app.saveSession(token: "test", deviceId: "one")
        var sample = surface(counter)
        app.saveSurfaces([sample])
        XCTAssertEqual(widget.activeSurfaces(), [sample])
        XCTAssertEqual(widget.activeSurfaces(), [sample])
        sample.data = .object(["label": .string("B")])
        app.upsertSurface(sample)
        XCTAssertEqual(widget.activeSurfaces(), [sample])
        vault.clear(account: "one")
        XCTAssertTrue(widget.activeSurfaces().isEmpty)
        try app.saveSession(token: "second", deviceId: "two")
        XCTAssertTrue(widget.activeSurfaces().isEmpty)
    }
}
