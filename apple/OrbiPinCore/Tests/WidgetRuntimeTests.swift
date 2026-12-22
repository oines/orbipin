import XCTest
@testable import OrbiPinCore

final class WidgetRuntimeTests: XCTestCase {
    private func surface(_ source: String) -> Surface {
        var widget = Surface(id:"srf_one",title:"Real widget",presentations:[.widget],
            view:ViewDocument(root:ViewNode(kind:.text(TextNode(text:"fallback")))),status:.active,
            version:1,createdAt:"",updatedAt:"")
        widget.localWidget = LocalWidgetDefinition(source: source, data:.object(["day":.string("Sun")]), detail:true)
        return widget
    }

    func testDesktopIntentRoutingPreservesNativeAndCloudHosts() {
        var widget = surface("function render(){return Text('Hello')}")
        XCTAssertTrue(WidgetRuntime.canRunInWidgetExtension(widget, action: "next"))
        widget.localWidget?.automationId = "prg_feed"
        XCTAssertTrue(WidgetRuntime.canRunInWidgetExtension(widget, action: "next"))
        XCTAssertFalse(WidgetRuntime.canRunInWidgetExtension(widget, action: "cloud:run"))
        widget.localWidget?.hosts = ["example.org"]
        XCTAssertTrue(WidgetRuntime.canRunInWidgetExtension(widget, action: "refresh"))
        for name in ["haptics.play", "alarm.create", "device.info"] {
            widget.localWidget?.operations = [name]
            XCTAssertFalse(WidgetRuntime.canRunInWidgetExtension(widget, action: "next"))
        }
        widget.localWidget = nil
        XCTAssertFalse(WidgetRuntime.canRunInWidgetExtension(widget, action: "legacy"))
    }

    func testLocalReloadOnlySkipsOneMatchingTimeline() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = dir.appendingPathComponent("device-widget")
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        try Data().write(to: file.appendingPathExtension("lock"))
        func consume(_ family: String = "large", revision: Int = 1, after delay: Double = 0) -> Bool {
            WidgetReload.consume(for: file, revision: revision, family: family, now: now.addingTimeInterval(delay))
        }
        XCTAssertFalse(consume())
        for _ in 0..<10 {
            WidgetReload.record(for: file, revision: 1, family: "large", now: now)
            XCTAssertFalse(consume("medium"))
            XCTAssertTrue(consume(after: 0.2))
            XCTAssertFalse(consume(after: 0.3), "A subsequent push must still synchronize")
        }
        WidgetReload.record(for: file, revision: 1, family: "large", now: now)
        XCTAssertFalse(consume(revision: 2))
        XCTAssertFalse(consume())
        WidgetReload.record(for: file, revision: 1, family: nil, now: now)
        XCTAssertTrue(consume("small"))
        WidgetReload.record(for: file, revision: 1, family: "large", now: now)
        XCTAssertFalse(consume(after: 12))
        WidgetReload.record(for: file, revision: 1, family: "large", now: now)
        WidgetReload.clear(for: file)
        XCTAssertFalse(consume())
    }

    func testSurfaceCacheRechecksCredentialsAndSharedBytes() throws {
        let suite = "orbipin.tests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let vault = MemoryVault()
        let app = SharedStore(defaults: defaults, credentials: vault)
        let widget = SharedStore(defaults: defaults, credentials: vault)
        try app.saveSession(token: "test", deviceId: "one")
        var sample = surface("function render(){return Text('A')}")
        app.saveSurfaces([sample])
        XCTAssertEqual(widget.activeSurfaces(), [sample])
        XCTAssertEqual(widget.activeSurfaces(), [sample])
        sample.localWidget?.source = "function render(){return Text('B')}"
        app.upsertSurface(sample)
        XCTAssertEqual(widget.activeSurfaces(), [sample])
        vault.clear(account: "one")
        XCTAssertTrue(widget.activeSurfaces().isEmpty)
        try app.saveSession(token: "second", deviceId: "two")
        XCTAssertTrue(widget.activeSurfaces().isEmpty)
    }

    func testStateIsLocalAcrossDataReplacementAndFamilySwitch() async throws {
        var s = surface("""
        function render(ctx) {
          ctx.state.layoutOnly = 1
          return VStack([Text(ctx.data.day).color('secondary'),
            Text(ctx.family + ':' + (ctx.state.n ?? 0)).font(22).bold().contentTransition('numeric'),
            Button('Add').action('add')]).gap(2.5)
        }
        async function onAction(ctx) {
          await Promise.resolve()
          if(ctx.action === 'add') ctx.state.n = (ctx.state.n ?? 0) + Number(ctx.params.step)
        }
        """)
        let state = try await WidgetRuntime.simulate(s, action:"add", params:["step":"4"], state:[:])
        XCTAssertEqual(state,["n":.number(4)])
        s.localWidget?.data = .object(["day":.string("Mon")])
        let detail = WidgetRuntime.rendered(s,detail:true,state:state)
        XCTAssertEqual(detail.view.version,3)
        guard case .array(let nodes) = detail.view.root.widget?["children"],
              case .object(let first) = nodes.first, case .object(let second) = nodes[1] else {
            return XCTFail("missing view tree")
        }
        XCTAssertEqual(first["text"],.string("Mon"))
        XCTAssertEqual(second["text"],.string("detail:4"))
        XCTAssertEqual(detail.view.root.widget?["gap"],.number(2.5))
        XCTAssertEqual(state.count,1)
        let next = try await WidgetRuntime.simulate(s,action:"add",params:["step":"2"],state:state)
        XCTAssertEqual(next["n"],.number(6))
        let persisted = try JSONDecoder().decode(Surface.self,from:JSONEncoder().encode(s))
        XCTAssertEqual(persisted,s)
        XCTAssertEqual(persisted.view.version,2)
    }

    func testInfiniteLoopAndInvalidTreesFallBackWithoutBreakingNextRender() {
        for source in ["function render(){ while(true){} }",
                       "function render(){ return new Array(1e8).fill('abc') }",
                       "function render(){ return {type:'unsupported'} }",
                       "function render(){ return VStack([Text('a').id('a'),Text('b').id('a')]) }",
                       "function render(ctx){return ctx.system('alarm.cancel',{})}"] {
            let start = Date()
            XCTAssertEqual(WidgetRuntime.rendered(surface(source),state:[:]).view.version,2)
            XCTAssertLessThan(Date().timeIntervalSince(start),2.0)
        }
        let s = surface("function render(ctx){ return {type:'text',text:ctx.family} }")
        XCTAssertEqual(WidgetRuntime.rendered(s,state:[:]).view.variants?.widgetSmall?.widget?["text"],.string("small"))
    }

    func testPreviewCannotUseRealEffects() async {
        for effect in ["ctx.system('alarm.cancel',{})","ctx.fetch('https://example.org')"] {
            let s = surface("function render(){return Text(1)} async function onAction(ctx){await \(effect)}")
            do {
                _ = try await WidgetRuntime.simulate(s,action:"read",state:[:])
                XCTFail("accepted a real effect")
            } catch { XCTAssertEqual(error as? WidgetFailure,.denied) }
        }
    }

    func testPrivateWidgetDisallowsNetworkAndExits() throws {
        var s = surface("function render(){return VStack([Link('send','https://example.org')])}")
        s.localWidget?.operations = ["health.statistics"]
        XCTAssertEqual(WidgetRuntime.rendered(s,state:[:]).view.version,2)
        s.localWidget?.hosts = ["example.org"]
        XCTAssertThrowsError(try WidgetRuntime.restricted(XCTUnwrap(s.localWidget)))
        s.localWidget?.hosts = []
        s.localWidget?.operations = ["home.write","health.water"]
        XCTAssertThrowsError(try WidgetRuntime.restricted(XCTUnwrap(s.localWidget)))
        s.localWidget?.operations = ["home.scenes","haptics.play"]
        XCTAssertTrue(try WidgetRuntime.restricted(XCTUnwrap(s.localWidget)))
    }

    func testV3OfflineRoundTripAndDataSeparation() throws {
        let s = surface("function render(ctx){return Text(ctx.family).font(21).color('#ffee88')}")
        let rendered = WidgetRuntime.rendered(s,state:[:])
        let bytes = try JSONEncoder().encode(rendered.view)
        let doc = try JSONDecoder().decode(ViewDocument.self,from:bytes)
        XCTAssertEqual(doc.root.widget,rendered.view.root.widget)
        XCTAssertEqual(doc.variants?.widgetLarge?.widget?["text"],.string("large"))
        XCTAssertEqual(s.view.version,2)
    }

    func testRejectsUndeclaredNetworkBeforeConnecting() async {
        for url in ["http://example.org", "https://example.org:9090", "https://x.example.org",
                    "https://u:p@example.org", "https://127.0.0.1", "https://example.org.invalid"] {
            do {
                _ = try await WidgetHTTP.fetch(["url":.string(url)],hosts:["example.org"])
                XCTFail("unexpected connection")
            } catch { XCTAssertEqual(error as? WidgetFailure,.denied) }
        }
    }
}
