import XCTest
@testable import OrbiPinCore

final class StarterCardsTests: XCTestCase {
    func testExamplesUseOneDocumentForEverySizeAndInstallOnlyTheDefinition() throws {
        XCTAssertEqual(StarterCard.Language(localization: "zh-Hans-CN"), .zh)
        XCTAssertEqual(StarterCard.Language(localization: "de-DE"), .en)
        XCTAssertEqual(StarterCard.Kind.allCases.count, 4)
        for language in [StarterCard.Language.en, .zh] {
            var keys = Set<String>()
            for id in StarterCard.Kind.allCases {
                let starter = StarterCard(id: id, language: language)
                let surface = starter.card.primary
                XCTAssertTrue(keys.insert(starter.key).inserted)
                XCTAssertNil(surface.programId)
                XCTAssertEqual(surface.presentations, [.widget])
                let payload = try JSONEncoder().encode(starter)
                let object = try XCTUnwrap(JSONSerialization.jsonObject(with: payload) as? [String: Any])
                XCTAssertEqual(Set(object.keys), ["key", "title", "cardSymbol", "script", "data"])
                XCTAssertEqual(object["script"] as? String, try XCTUnwrap(surface.script))
                let view = try WidgetRuntime.render(surface, state: [:])
                XCTAssertEqual(view.version, 2)
                for variant in [ViewVariant.widgetSmall, .widgetMedium, .widgetLarge, .widgetExtraLarge,
                                .lockScreenCircular, .lockScreenRectangular, .lockScreenInline] {
                    XCTAssertNotNil(view.node(for: variant), "\(starter.key) \(variant)")
                }
                XCTAssertTrue(view.root.containsControl)
            }
        }
    }

    func testCounterAndChecklistDoNotShareState() throws {
        let counter = StarterCard(id: .counter, language: .en).card.primary
        let list = StarterCard(id: .checklist, language: .zh).card.primary
        let first = try WidgetRuntime.simulate(counter, action: "add", state: [:])
        XCTAssertEqual(first["count"], .number(1))
        XCTAssertEqual(try WidgetRuntime.simulate(counter, action: "subtract", state: first)["count"], .number(0))
        XCTAssertEqual(try WidgetRuntime.simulate(counter, action: "reset", state: first)["count"], .number(0))
        let params = ["id": "keys", "value": "true"]
        let checked = try WidgetRuntime.simulate(list, action: "toggle", params: params, state: [:])
        XCTAssertEqual(checked, ["keys": .bool(true)])
        XCTAssertEqual(checked, try WidgetRuntime.simulate(list, action: "toggle", params: params, state: checked))
        XCTAssertTrue(try WidgetRuntime.simulate(list, action: "reset", state: checked).isEmpty)
    }

    func testFocusUsesLocalDeadlineAndPreservesPausedDuration() throws {
        let surface = StarterCard(id: .focus, language: .zh).card.primary
        let now = Date()
        let started = try WidgetRuntime.simulate(surface, action: "start", state: [:], now: now)
        let end = try XCTUnwrap(WidgetRuntime.render(surface, state: started, now: now).countdownDeadline)
        XCTAssertEqual(end.timeIntervalSince(now), 1500, accuracy: 0.01)
        let paused = try WidgetRuntime.simulate(surface, action: "pause", state: started, now: now.addingTimeInterval(30))
        XCTAssertNil(paused["end"])
        XCTAssertEqual(paused["remaining"], .number(1470))
        let resumed = try WidgetRuntime.simulate(surface, action: "resume", state: paused, now: now.addingTimeInterval(120))
        XCTAssertNotNil(resumed["end"])
        XCTAssertNil(try WidgetRuntime.render(surface, state: resumed, now: now.addingTimeInterval(1600)).countdownDeadline)
        XCTAssertTrue(try WidgetRuntime.simulate(surface, action: "reset", state: resumed).isEmpty)
    }

    func testWordCardFlipsAndShowsVocabularyAtLargeSize() throws {
        let surface = StarterCard(id: .word, language: .zh).card.primary
        let flipped = try WidgetRuntime.simulate(surface, action: "flip", state: [:])
        XCTAssertEqual(flipped["revealed"], .bool(true))
        let next = try WidgetRuntime.simulate(surface, action: "next", state: flipped)
        XCTAssertEqual(next["index"], .number(1))
        XCTAssertEqual(next["revealed"], .bool(false))
        let view = try WidgetRuntime.render(surface, state: next)
        XCTAssertNotNil(view.variants?.widgetLarge)
        XCTAssertNotEqual(view.variants?.widgetLarge, view.root)
    }
}
