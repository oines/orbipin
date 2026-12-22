import XCTest
@testable import OrbiPinCore

final class StarterCardsTests: XCTestCase {
    func testEveryExampleIsOfflineAndInstallsItsOwnDefinition() throws {
        XCTAssertEqual(StarterCard.Language(localization:"zh-Hans-CN"),.zh)
        XCTAssertEqual(StarterCard.Language(localization:"de-DE"),.en)
        XCTAssertEqual(StarterCard.Kind.allCases.count,4)
        for language in [StarterCard.Language.en,.zh] {
            var keys = Set<String>()
            for id in StarterCard.Kind.allCases {
                let starter = StarterCard(id:id,language:language)
                let surface = starter.card.primary
                let def = try XCTUnwrap(surface.localWidget)
                XCTAssertTrue(keys.insert(starter.key).inserted)
                XCTAssertNil(surface.programId)
                XCTAssertNil(def.automationId)
                XCTAssertTrue(def.hosts.isEmpty)
                XCTAssertTrue(def.operations.isEmpty)
                XCTAssertFalse(def.source.contains("cloud:"))
                XCTAssertEqual(surface.presentations,[.widget])
                let payload = try JSONEncoder().encode(starter)
                XCTAssertEqual(try JSONDecoder().decode(LocalWidgetDefinition.self,from:payload),def)
                let object = try XCTUnwrap(JSONSerialization.jsonObject(with:payload) as? [String:Any])
                XCTAssertEqual(Set(object.keys),["key","title","symbol","source","hosts","operations","detail","data","fallback"])
                let rendered = WidgetRuntime.rendered(surface,state:[:])
                XCTAssertEqual(rendered.view.version,3)
                for family in [ViewVariant.widgetSmall,.widgetMedium,.widgetLarge,.widgetExtraLarge,.menuBar,
                               .lockScreenCircular,.lockScreenRectangular,.lockScreenInline] {
                    XCTAssertNotNil(rendered.view.variants?[family]?.widget,"\(starter.key) \(family)")
                }
                let detail = WidgetRuntime.rendered(surface,detail:true,state:[:])
                XCTAssertNotNil(detail.view.root.widget)
                XCTAssertNotEqual(rendered.view.root.widget,detail.view.root.widget)
            }
        }
    }

    func testCounterAndChecklistDoNotShareState() async throws {
        let counter = StarterCard(id:.counter,language:.en).card.primary
        let list = StarterCard(id:.checklist,language:.zh).card.primary
        let first = try await WidgetRuntime.simulate(counter,action:"add",state:[:])
        XCTAssertEqual(first["count"],.number(1))
        let second = try await WidgetRuntime.simulate(counter,action:"plusTen",state:first,family:"detail")
        XCTAssertEqual(second["count"],.number(11))
        let reset = try await WidgetRuntime.simulate(counter,action:"reset",state:second)
        XCTAssertEqual(reset["count"],.number(0))
        let checked = try await WidgetRuntime.simulate(list,action:"toggle",params:["id":"keys","value":"true"],state:[:])
        XCTAssertEqual(checked,["keys":.bool(true)])
        let duplicate = try await WidgetRuntime.simulate(list,action:"toggle",params:["id":"keys","value":"true"],state:checked)
        XCTAssertEqual(checked,duplicate)
        let cleared = try await WidgetRuntime.simulate(list,action:"reset",state:checked)
        XCTAssertTrue(cleared.isEmpty)
    }

    func testFocusUsesLocalDeadlineAndPreservesPausedDuration() async throws {
        let surface = StarterCard(id:.focus,language:.zh).card.primary
        let started = try await WidgetRuntime.simulate(surface,action:"start",state:[:])
        let doc = WidgetRuntime.rendered(surface,state:started).view
        let end = try XCTUnwrap(doc.countdownDeadline)
        XCTAssertEqual(end.timeIntervalSinceNow,1500,accuracy:4)
        let paused = try await WidgetRuntime.simulate(surface,action:"pause",state:started)
        XCTAssertNil(paused["end"])
        guard case .number(let seconds) = paused["remaining"] else { return XCTFail("missing duration") }
        XCTAssertEqual(seconds,1500,accuracy:4)
        let resumed = try await WidgetRuntime.simulate(surface,action:"resume",state:paused)
        XCTAssertNotNil(resumed["end"])
        let reset = try await WidgetRuntime.simulate(surface,action:"reset",state:resumed)
        XCTAssertTrue(reset.isEmpty)
    }

    func testWordCardFlipsAndOpensDetail() async throws {
        let surface = StarterCard(id:.word,language:.zh).card.primary
        let flipped = try await WidgetRuntime.simulate(surface,action:"flip",state:[:])
        XCTAssertEqual(flipped["revealed"],.bool(true))
        let next = try await WidgetRuntime.simulate(surface,action:"next",state:flipped)
        XCTAssertEqual(next["index"],.number(1))
        XCTAssertEqual(next["revealed"],.bool(false))
        let detail = WidgetRuntime.rendered(surface,detail:true,state:next)
        XCTAssertEqual(detail.view.root.widget?["type"],.string("vstack"))
    }
}
