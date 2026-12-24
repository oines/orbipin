import AppKit
import OrbiPinCore
import OrbiPinUI
import SwiftUI
import XCTest
@testable import OrbiPinRender

final class RenderTests: XCTestCase {
    private let view = #"""
    {"version":2,"data":{"name":"写作 · Draft"},"root":{"type":"text","text":{"$ref":"name"}}}
    """#

    func testDecodePresentationDefaultsAndBindings() throws {
        let direct = try PreviewInput.decode(Data(view.utf8))
        XCTAssertEqual(direct.first?.primary.presentations, [.widget, .liveActivity])
        let single = try PreviewInput.decode(Data("{\"view\":\(view)}".utf8))
        let primary = try XCTUnwrap(single.first?.primary)
        XCTAssertEqual(primary.presentations, [.widget])
        guard case .text(let text) = primary.view.root.kind else { return XCTFail("Missing text") }
        XCTAssertEqual(text.text, "写作 · Draft")
    }

    func testGroupWidgetAndActivityInOriginalOrder() throws {
        let input = """
        {"surfaces":[{"id":"first","title":"First","view":\(view)},
                     {"id":"live","cardKey":"same","presentations":["live_activity"],"view":\(view)},
                     {"id":"widget","cardKey":"same","view":\(view)}]}
        """
        let cards = try PreviewInput.decode(Data(input.utf8))
        XCTAssertEqual(cards.map(\.primary.id), ["first", "widget"])
        XCTAssertEqual(cards.last?.members.map(\.id), ["widget", "live"])
    }

    func testMediumWidgetRetainsRightColumnBeforeFallingBackToSummary() async throws {
        // The red square on the right disappears if the three-row summary wins.
        // The uncompressed rows alone need 160 points, more than the 138 available.
        let json = #"""
        {"title":"Trading clock","presentations":["widget"],"view":{"version":2,
          "root":{"type":"text","text":"Fallback"},
          "variants":{"widgetMedium":{"type":"vstack","gap":16,"children":[
            {"type":"text","text":"Market","frame":{"height":24}},
            {"type":"hstack","frame":{"height":76},"children":[
              {"type":"text","text":"Open"},{"type":"spacer"},
              {"type":"shape","kind":"rectangle","color":"danger","frame":{"width":32,"height":32}}
            ]},
            {"type":"button","label":"Refresh","actionId":"refresh","frame":{"height":28}}
          ]}}}}
        """#
        let cards = try PreviewInput.decode(Data(json.utf8))
        let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        let output = try await MainActor.run {
            try Render.render(cards, to: dir, appearances: [.light])
        }
        let frame = try XCTUnwrap(output.images.first { $0.variant == "widgetMedium" })
        let bitmap = try XCTUnwrap(NSBitmapImageRep(data: Data(contentsOf: dir.appending(path: frame.file))))
        let rightColumn = stride(from: frame.width / 2, to: frame.width, by: 6).contains { x in
            stride(from: 0, to: frame.height, by: 6).contains { y in
                guard let pixel = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { return false }
                return pixel.alphaComponent > 0.9 && pixel.redComponent > pixel.greenComponent + 0.3
            }
        }
        XCTAssertTrue(rightColumn, "Medium widget lost the right column to the fallback")
    }

    func testShortExpandedIslandKeepsFooterInsideRoundedEnds() async throws {
        let json = #"""
        {"title":"CI","presentations":["live_activity"],"view":{"version":2,"root":{"type":"text","text":"CI"},
         "variants":{"islandExpandedLeading":{"type":"symbol","name":"clock"},
                     "islandExpandedTrailing":{"type":"text","text":"6:53","style":"caption"},
                     "islandExpandedCenter":{"type":"text","text":"CI","style":"subheadline"},
                     "islandExpandedBottom":{"type":"hstack","children":[
                        {"type":"text","text":"运行中","style":"caption","color":"brand"},
                        {"type":"spacer"},{"type":"text","text":"oines/orbipin","style":"caption"}]}}}}
        """#
        let cards = try PreviewInput.decode(Data(json.utf8))
        let directory = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: directory) }
        let output = try await MainActor.run {
            try Render.render(cards, to: directory, appearances: [.dark])
        }
        let frame = try XCTUnwrap(output.images.first { $0.variant == "islandExpandedBottom" })
        XCTAssertEqual(frame.width, 732)
        XCTAssertTrue((200...240).contains(frame.height))
        let image = try XCTUnwrap(NSBitmapImageRep(data: Data(contentsOf: directory.appending(path: frame.file))))
        var left = frame.width, right = 0
        for y in (frame.height - 68)..<frame.height {
            for x in 0..<frame.width {
                if let pixel = image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB),
                   pixel.alphaComponent > 0.1, pixel.greenComponent > 0.3 {
                    left = min(left, x)
                    right = max(right, x)
                }
            }
        }
        XCTAssertTrue((63...80).contains(left), "leading glyph at " + String(left))
        XCTAssertTrue((63...80).contains(frame.width - right), "trailing glyph at " + String(right))
        let lock = try XCTUnwrap(output.images.first { $0.variant == "lockScreen" })
        XCTAssertEqual(lock.height, 128)
    }

    @MainActor
    func testCompactMacOSLiveActivityRetainsAllRowsIn300x80PopoverAndHugsContentOnIPhone() throws {
        // Reproduce a 3-row course Live Activity: muted status header, bold course title + timer,
        // and a distinctive 3rd row marker (classroom badge). On macOS menu bar (~300x80pt),
        // progressive tightening must keep all 3 rows instead of collapsing to the 2-row summary.
        let json = #"""
        {"title":"AI大模型","presentations":["live_activity"],"view":{"version":2,
          "root":{"type":"vstack","gap":8,"children":[
            {"type":"hstack","gap":6,"children":[
              {"type":"symbol","name":"graduationcap.fill","size":"small","color":"brand"},
              {"type":"text","text":"上课中","style":"caption","color":"muted"},
              {"type":"spacer"},
              {"type":"text","text":"15:30 下课","style":"caption","color":"muted"}
            ]},
            {"type":"hstack","gap":10,"children":[
              {"type":"text","text":"AI大模型","style":"title","weight":"bold"},
              {"type":"timer","target":"2030-01-01T00:00:00Z","style":"title","color":"brand"}
            ]},
            {"type":"hstack","gap":6,"children":[
              {"type":"shape","kind":"capsule","color":"danger","frame":{"width":44,"height":18}},
              {"type":"badge","text":"综-308","tone":"brand"}
            ]}
          ]}}}
        """#
        let card = try XCTUnwrap(PreviewInput.decode(Data(json.utf8)).first)
        let surface = card.primary

        let macPopover = OrbiPinFittingView(
            document: surface.view,
            variant: .lockScreen,
            title: surface.title,
            surfaceId: surface.id,
            interaction: .none,
            context: .liveActivity,
            contentInsets: OrbiActivityLayout.lockInsets
        )
        .frame(width: 300, height: 80, alignment: .leading)
        .background(Color.black)
        .environment(\.colorScheme, .dark)
        .environment(\.orbiPreview, true)

        let macRenderer = ImageRenderer(content: macPopover.environment(\.displayScale, 2))
        macRenderer.scale = 2
        let macCG = try XCTUnwrap(macRenderer.cgImage)
        XCTAssertEqual(macCG.width, 600)
        XCTAssertEqual(macCG.height, 160)
        let macBitmap = NSBitmapImageRep(cgImage: macCG)
        let hasThirdRowMarker = stride(from: 20, to: 180, by: 4).contains { x in
            stride(from: 90, to: 156, by: 4).contains { y in
                guard let pixel = macBitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { return false }
                return pixel.alphaComponent > 0.9 && pixel.redComponent > pixel.greenComponent + 0.3
            }
        }
        XCTAssertTrue(hasThirdRowMarker, "300x80 Live Activity dropped the 3rd row instead of tightening")

        // Verify flexible iPhone Lock Screen presentation still hugs its content (not stretched to 160pt).
        let iphoneLock = OrbiPinFittingView(
            document: surface.view,
            variant: .lockScreen,
            title: surface.title,
            surfaceId: surface.id,
            interaction: .none,
            context: .liveActivity,
            contentInsets: OrbiActivityLayout.lockInsets
        )
        .frame(width: 366, alignment: .leading)
        .frame(maxHeight: 160)
        .fixedSize(horizontal: false, vertical: true)
        .background(Color.black)
        .environment(\.colorScheme, .dark)
        .environment(\.orbiPreview, true)

        let iphoneRenderer = ImageRenderer(content: iphoneLock.environment(\.displayScale, 2))
        iphoneRenderer.scale = 2
        let iphoneCG = try XCTUnwrap(iphoneRenderer.cgImage)
        XCTAssertLessThan(iphoneCG.height, 260, "iPhone Lock Screen Live Activity unexpectedly stretched toward 160pt")

        // Verify an oversized 7-row Live Activity falls back to wideSummary preserving
        // the real title and badge inside 300x80 instead of a muted eyebrow-only summary.
        let oversizedJSON = #"""
        {"title":"AI大模型","presentations":["live_activity"],"view":{"version":2,
          "root":{"type":"vstack","gap":8,"children":[
            {"type":"hstack","gap":6,"children":[
              {"type":"symbol","name":"graduationcap.fill","size":"small","color":"brand"},
              {"type":"text","text":"上课中","style":"caption","color":"muted"},
              {"type":"spacer"},
              {"type":"text","text":"15:30 下课","style":"caption","color":"muted"}
            ]},
            {"type":"text","text":"AI大模型","style":"title","weight":"bold"},
            {"type":"timer","target":"2030-01-01T00:00:00Z","style":"title","color":"brand"},
            {"type":"text","text":"第 3 行附加说明","style":"body","frame":{"height":26}},
            {"type":"text","text":"第 4 行附加说明","style":"body","frame":{"height":26}},
            {"type":"text","text":"第 5 行附加说明","style":"body","frame":{"height":26}},
            {"type":"badge","text":"综-308","tone":"danger"}
          ]}}}
        """#
        let oversizedCard = try XCTUnwrap(PreviewInput.decode(Data(oversizedJSON.utf8)).first)
        let oversizedPopover = OrbiPinFittingView(
            document: oversizedCard.primary.view,
            variant: .lockScreen,
            title: oversizedCard.primary.title,
            surfaceId: oversizedCard.primary.id,
            interaction: .none,
            context: .liveActivity,
            contentInsets: OrbiActivityLayout.lockInsets
        )
        .frame(width: 300, height: 80, alignment: .leading)
        .background(Color.black)
        .environment(\.colorScheme, .dark)
        .environment(\.orbiPreview, true)

        let oversizedRenderer = ImageRenderer(content: oversizedPopover.environment(\.displayScale, 2))
        oversizedRenderer.scale = 2
        let oversizedCG = try XCTUnwrap(oversizedRenderer.cgImage)
        let oversizedBitmap = NSBitmapImageRep(cgImage: oversizedCG)
        let hasBadgeInFallback = stride(from: 20, to: 200, by: 4).contains { x in
            stride(from: 70, to: 152, by: 4).contains { y in
                guard let pixel = oversizedBitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { return false }
                return pixel.alphaComponent > 0.9 && pixel.redComponent > pixel.greenComponent + 0.12
            }
        }
        XCTAssertTrue(hasBadgeInFallback, "Oversized Live Activity wideSummary lost the badge")
    }

    func testRejectInvalidInputs() {
        for raw in ["{}", "null", "{\"surfaces\":[]}", "{\"view\":\(view),\"presentations\":[\"unknown\"]}",
                    "{\"version\":1,\"root\":{\"type\":\"spacer\"}}"] {
            XCTAssertThrowsError(try PreviewInput.decode(Data(raw.utf8)))
        }
        XCTAssertThrowsError(try Options(["-", ".","--appearance","invalid"]))
        XCTAssertEqual(try Options(["-", "."]).appearances, [.light, .dark])
    }

    func testNativeFramesAreStandaloneAndHaveNoUnsupportedAppKitControls() async throws {
        let document = #"""
        {"id":"../escape","title":"../../bad","cardKey":"../bad","presentations":["widget","live_activity"],
         "view":{"version":2,"root":{"type":"vstack","gap":8,"children":[
          {"type":"symbol","name":"cloud.fill"},
          {"type":"progress","value":0.55},
          {"type":"gauge","style":"linear","value":0.68},
          {"type":"toggle","label":"Enabled","isOn":true,"actionId":"test"},
          {"type":"button","label":"Start","actionId":"next","style":"primary"},
          {"type":"link","label":"More","url":"https://example.invalid/private"},
          {"type":"image","source":{"kind":"url","url":"https://example.invalid/private"},
           "frame":{"width":32,"height":32}}]}}}
        """#
        let cards = try PreviewInput.decode(Data(document.utf8))
        let root = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let output = root.appending(path: "images")
        let manifest = try await MainActor.run {
            try Render.render(cards, to: output, appearances: [.light, .dark])
        }
        XCTAssertEqual(manifest.images.count, 20)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: root.path), ["images"])
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: output.path).count, 22)
        let json = try String(contentsOf: output.appending(path: "manifest.json"), encoding: .utf8)
        XCTAssertFalse(json.contains("private"))
        XCTAssertFalse(json.contains("../"))
        for entry in manifest.images {
            let image = try XCTUnwrap(NSBitmapImageRep(data: Data(contentsOf: output.appending(path: entry.file))))
            XCTAssertEqual(image.pixelsWide, entry.width)
            XCTAssertEqual(image.pixelsHigh, entry.height)
            if entry.variant == "widgetLarge" {
                XCTAssertEqual(entry.width, 720)
                XCTAssertEqual(entry.height, 752)
                // AppKit controls unsupported by ImageRenderer draw a yellow warning rectangle.
                for x in stride(from: 8, to: image.pixelsWide, by: 8) {
                    for y in stride(from: 8, to: image.pixelsHigh, by: 8) {
                        if let c = image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB),
                           c.redComponent > 0.92, c.greenComponent > 0.64, c.blueComponent < 0.1 {
                            return XCTFail("ImageRenderer warning in \(entry.file)")
                        }
                    }
                }
            }
        }
        let overview = try Data(contentsOf: output.appending(path: manifest.overview))
        XCTAssertNotNil(NSBitmapImageRep(data: overview))
    }
}
