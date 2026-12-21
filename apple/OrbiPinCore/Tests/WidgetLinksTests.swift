import Foundation
import XCTest
@testable import OrbiPinCore

final class WidgetLinksTests: XCTestCase {
    func testSurfaceURLRoundTripsIdentifiers() {
        let ids = ["ai-class-next", "card:focus/2026", "hello world"]
        for id in ids {
            let url = WidgetLinks.surfaceURL(surfaceId: id)
            XCTAssertNotNil(url, id)
            XCTAssertEqual(url.flatMap(WidgetLinks.route(for:)), .surface(id))
        }
        XCTAssertNil(WidgetLinks.surfaceURL(surfaceId: ""))
        XCTAssertNil(WidgetLinks.surfaceURL(surfaceId: "   "))
    }

    func testRouteValidatesExternalAndInternalSchemes() {
        let validExternal = [
            "https://example.com/path?q=1#top",
            "http://example.com",
            "mailto:lky02@icloud.com",
            "tel:+1234567890",
        ]
        for raw in validExternal {
            let url = URL(string: raw)!
            XCTAssertEqual(WidgetLinks.route(for: url), .external(url), raw)
        }

        let rejected = [
            "file:///etc/passwd",
            "javascript:alert(1)",
            "https://",
            "orbipin://open?url=https://example.com",
            "orbipin://surface/",
            "orbipin://surface/a/b",
            "mailto:",
            "tel:",
        ]
        for raw in rejected {
            if let url = URL(string: raw) {
                XCTAssertNil(WidgetLinks.route(for: url), raw)
            }
        }
    }

    func testWidgetURLElevatesPrimaryLinkForSmallAndLockScreenRectangular() {
        let external = URL(string: "https://github.com/oines/orbipin")!
        let doc = ViewDocument(
            root: ViewNode(kind: .vstack(VStackNode(children: [
                ViewNode(kind: .text(TextNode(text: "Release"))),
                ViewNode(kind: .link(LinkNode(label: "Open", url: external.absoluteString))),
            ])))
        )
        let surface = Surface(
            id: "gh-release",
            title: "Release",
            presentations: [.widget],
            view: doc,
            status: .active,
            version: 1,
            createdAt: "2026-12-21T00:00:00Z",
            updatedAt: "2026-12-21T00:00:00Z"
        )

        XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: .widgetSmall), external)
        XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: .lockScreenRectangular), external)
        XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: .widgetMedium),
                       WidgetLinks.surfaceURL(surfaceId: "gh-release"))
        XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: .widgetLarge),
                       WidgetLinks.surfaceURL(surfaceId: "gh-release"))
        XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: .lockScreenCircular),
                       WidgetLinks.surfaceURL(surfaceId: "gh-release"))
        XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: .lockScreenInline),
                       WidgetLinks.surfaceURL(surfaceId: "gh-release"))
    }

    func testWidgetURLFallsBackToSurfaceWhenNoLinkPresent() {
        let surface = Surface(
            id: "counter-1",
            title: "Counter",
            presentations: [.widget],
            view: ViewDocument(root: ViewNode(kind: .text(TextNode(text: "42")))),
            status: .active,
            version: 1,
            createdAt: "2026-12-21T00:00:00Z",
            updatedAt: "2026-12-21T00:00:00Z"
        )
        XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: .widgetSmall),
                       WidgetLinks.surfaceURL(surfaceId: "counter-1"))
    }
}
