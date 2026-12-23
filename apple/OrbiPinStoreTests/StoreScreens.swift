import XCTest

/// Opt-in screenshot scheme. Only run this on a fresh simulator. The journey
/// never signs in, installs examples, or needs a special build of the app.
final class StoreScreens: XCTestCase {
    @MainActor
    func testEnglish() throws {
        try record(language: "en", locale: "en_US")
    }

    @MainActor
    func testChinese() throws {
        try record(language: "zh-Hans", locale: "zh_CN")
    }

    @MainActor
    private func record(language: String, locale: String) throws {
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(\(language))", "-AppleLocale", locale]
        app.launch()
        defer { app.terminate() }
        let zh = language == "zh-Hans"
        func element(_ name: String) -> XCUIElement {
            app.descendants(matching: .any).matching(identifier: name).firstMatch
        }
        func tap(_ name: String) {
            let target = element(name)
            XCTAssertTrue(target.waitForExistence(timeout: 8), name)
            target.tap()
        }
        func capture(_ name: String) {
            let attachment = XCTAttachment(data: XCUIScreen.main.screenshot().pngRepresentation, uniformTypeIdentifier: "public.png")
            attachment.name = "\(language)-\(name)"
            attachment.lifetime = .keepAlways
            add(attachment)
        }
        XCTAssertTrue(element("welcome.examples").waitForExistence(timeout: 8))
        XCTAssertFalse(element("welcome.permissions").exists)
        tap("welcome.examples")
        XCTAssertTrue(element("example.focus.start").waitForExistence(timeout: 8))
        XCTAssertEqual(element("example.focus.start").label, zh ? "开始" : "Start")
        XCTAssertFalse(element("example.install.focus").exists)
        XCTAssertTrue(element("example.login.focus").exists)
        capture("01-examples")

        tap("example.focus.start")
        tap("example.focus.pause")
        tap("example.focus.resume")
        tap("example.focus.reset")
        XCTAssertTrue(element("example.focus.start").waitForExistence(timeout: 5))

        tap("example.counter.add")
        XCTAssertTrue(app.staticTexts["1"].waitForExistence(timeout: 5))
        tap("example.counter.subtract")
        XCTAssertTrue(app.staticTexts["0"].waitForExistence(timeout: 5))

        let keys = element("example.checklist.toggle.keys")
        if !keys.isHittable { app.swipeUp() }
        XCTAssertTrue(keys.waitForExistence(timeout: 5))
        XCTAssertEqual(keys.value as? String, "0")
        keys.coordinate(withNormalizedOffset: CGVector(dx: 0.92, dy: 0.5)).tap()
        let checked = expectation(for: NSPredicate(format: "value == %@", "1"), evaluatedWith: keys)
        wait(for: [checked], timeout: 5)

        if !element("example.word.flip").isHittable { app.swipeUp() }
        tap("example.word.flip")
        XCTAssertTrue(app.staticTexts[zh ? "微风" : "a light wind"].waitForExistence(timeout: 5))
        tap("example.word.next")
        XCTAssertTrue(app.staticTexts["glimpse"].waitForExistence(timeout: 5))

        tap("example.word")
        tap("preview.display")
        XCTAssertFalse(element(zh ? "灵动岛" : "Dynamic Island").exists)
        XCTAssertFalse(element(zh ? "实时活动" : "Live Activity").exists)
        tap(zh ? "桌面小组件" : "Home Screen widget")
        tap(zh ? "大号" : "Large")
        XCTAssertTrue(app.staticTexts[zh ? "今日词表" : "Today’s words"].waitForExistence(timeout: 5))
        let dark = zh ? "深色" : "Dark"
        tap(dark)
        XCTAssertTrue(element(dark).isSelected)
        capture("02-preview")
    }
}
