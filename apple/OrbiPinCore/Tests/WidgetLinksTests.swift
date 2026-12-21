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

extension WidgetLinksTests {
    func testExplicitTapsSupportDeviceAppsAndWebDestinations() throws {
        for raw in [
            "weixin://", "app+foo.v1://screen?id=1", "My-App:///path?x=1#anchor", "myapp:perform",
            "http://localhost:8080/任务?room=A%203", "https://192.168.1.11:8443", "http://[::1]:65535",
            "https://user@example.org/path?a=1&b=2", "HTTP://nas.local:80/admin", "https://例子.测试/今日",
            "tel:+123", "mailto:me@example.org?subject=hello%20there", "myapp:" + String(repeating: "a", count: 4090)
        ] {
            let url = try XCTUnwrap(WidgetLinks.destination(raw), raw)
            XCTAssertEqual(WidgetLinks.route(for: url), .external(url))
            XCTAssertEqual(LinkNode(label: "Go", url: raw).resolvedURL, url)
            XCTAssertEqual(TapAction(url: raw).resolvedURL, url)
        }
        let query = try XCTUnwrap(WidgetLinks.destination("example://go/任务%20A?tag[]=1%202&tag[]=上海#图"))
        XCTAssertEqual(query.path(percentEncoded: false), "/任务 A")
        XCTAssertEqual(query.query(percentEncoded: false), "tag[]=1 2&tag[]=上海")
        XCTAssertEqual(query.fragment(percentEncoded: false), "图")
        XCTAssertEqual(WidgetLinks.destination("orbipin://SURFACE/card%2Fwidget").flatMap(WidgetLinks.route),
                       .surface("card/widget"))
    }

    func testMalformedOrNonNavigationalTapsAreInert() {
        for raw in [
            "", "x:", "no-scheme", "//github.com", ":bad", "1bad:app", "ht tps://example.org",
            "https:", "https://", "http:/path", "https://:443/", "https://a:", "https://host:0",
            "https://host:65536", "https://host:999999999999999999999",
            "javascript:alert(0)", "FiLe:///private", "data:text/plain,x", "blob:foo", "ABOUT:blank", "vbscript:run",
            "app://user:password@target", "https://host/a%", "app://abc?bad=%FF", "https://host/<script>",
            "https://bad\n.example", "http://a/%0D", "abc://?z=%5c", "https://host/\u{202e}", "abc://?x=%E2%80%AE",
            "orbipin://open/target", "orbipin://surface", "orbipin://surface/%20", "orbipin://surface/a/b",
            "orbipin://surface/a?exit=1", "orbipin://surface/a#fragment", "orbipin://user@surface/a",
            "app:" + String(repeating: "子", count: 1500)
        ] {
            XCTAssertNil(WidgetLinks.destination(raw), String(raw.prefix(80)))
        }
    }

    func testCardTapAndStyledLinksResolveAndSurviveLiveActivityFiltering() throws {
        let json = #"""
        {
          "version": 2,
          "data": {"jump": "shortcuts://run-shortcut?name=Timer", "style": "primary"},
          "onTap": {"url": {"$ref":"jump"}},
          "root": {"type":"vstack","children":[
            {"type":"link","label":"Web","url":"http://nas.local:8080","style":{"$ref":"style"}},
            {"type":"button","label":"Run","actionId":"run"},
            {"type":"link","label":"Other","url":"weixin://"},
            {"type":"link","label":"Hidden","url":"tel:111","when":{"ref":"absent"}}
          ]},
          "variants":{"menuBar":{"type":"text","text":"Mac"}}
        }
        """#
        let view = try JSONDecoder().decode(ViewDocument.self, from: Data(json.utf8))
        let jump = try XCTUnwrap(WidgetLinks.destination("shortcuts://run-shortcut?name=Timer"))
        XCTAssertEqual(view.onTap?.resolvedURL, jump)
        let links = WidgetLinks.links(in: view.root)
        XCTAssertEqual(links.map(\.label), ["Web", "Other"])
        XCTAssertEqual(links.first?.style, .primary)
        XCTAssertNil(links.last?.style)
        let surface = Surface(id: "release", title: "Release", presentations: [.widget], view: view,
                              status: .active, version: 1, createdAt: "", updatedAt: "")
        for variant in ViewVariant.allCases {
            XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: variant), jump)
        }
        let activity = view.liveActivityView
        XCTAssertEqual(WidgetLinks.liveActivityURL(for: activity, surfaceId: "release"), jump)
        let encoded = try JSONEncoder().encode(activity)
        let result = try XCTUnwrap(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        let tap = try XCTUnwrap(result["onTap"] as? [String: [String: String]])
        XCTAssertEqual(tap["url"]?["$ref"], "jump")
        XCTAssertNil(result["variants"])
        XCTAssertEqual(try JSONDecoder().decode(ViewDocument.self, from: encoded), activity)
        let plain = ViewDocument(root: view.root)
        XCTAssertNotEqual(plain, activity)
        XCTAssertEqual(WidgetLinks.liveActivityURL(for: plain, surfaceId: "release"),
                       WidgetLinks.surfaceURL(surfaceId: "release"))
        let local = ViewDocument(root: view.root, onTap: TapAction(url: jump.absoluteString))
        XCTAssertEqual(try JSONDecoder().decode(ViewDocument.self, from: JSONEncoder().encode(local)), local)
    }
}

extension WidgetLinksTests {
    func testDefaultProgramActionIsNeverEncodedAsAnExecutableURL() throws {
        let raw = #"""
        {
          "version":2,
          "data":{"action":"confirm","station":"S8","page":"myapp://rail"},
          "onTap":{"actionId":{"$ref":"action"},"params":{"id":{"$ref":"station"}}},
          "root":{"type":"vstack","children":[
            {"type":"button","onTap":{"url":{"$ref":"page"}},"label":"Show"},
            {"type":"link","onTap":{"actionId":"retry","params":{"id":"S9"}},"label":"Retry"},
            {"type":"toggle","actionId":"switch","label":"On","isOn":true}
          ]}
        }
        """#
        let view = try JSONDecoder().decode(ViewDocument.self, from: Data(raw.utf8))
        XCTAssertEqual(view.onTap, .action(actionId: "confirm", params: ["id": "S8"]))
        XCTAssertNil(view.onTap?.resolvedURL)
        guard case .vstack(let stack) = view.root.kind,
              case .link(let link) = stack.children[0].kind,
              case .button(let button) = stack.children[1].kind,
              case .toggle(let toggle) = stack.children[2].kind else {
            return XCTFail("wrong card controls")
        }
        XCTAssertEqual(link.style, .secondary)
        XCTAssertEqual(link.resolvedURL?.absoluteString, "myapp://rail")
        XCTAssertEqual(button.style, .plain)
        XCTAssertEqual(button.actionId, "retry")
        XCTAssertEqual(button.params, ["id": "S9"])
        XCTAssertEqual(toggle.actionId, "switch")
        let reduced = view.liveActivityView
        let encoded = try JSONEncoder().encode(reduced)
        XCTAssertEqual(try JSONDecoder().decode(ViewDocument.self, from: encoded).onTap, view.onTap)
        let surface = Surface(id: "train", title: "Train", presentations: [.widget], view: view,
                              status: .active, version: 1, createdAt: "", updatedAt: "")
        let detail = WidgetLinks.surfaceURL(surfaceId: surface.id)
        for variant in [ViewVariant.widgetSmall, .lockScreenRectangular, .lockScreenInline] {
            XCTAssertEqual(WidgetLinks.widgetURL(for: surface, variant: variant), detail)
        }
        XCTAssertEqual(WidgetLinks.liveActivityURL(for: view, surfaceId: surface.id), detail)
        XCTAssertNil(WidgetLinks.destination("orbipin://action/confirm"))
        XCTAssertNil(WidgetLinks.destination("orbipin://surface/train?actionId=confirm"))
        let local = ViewDocument(root: view.root, onTap: view.onTap)
        XCTAssertEqual(try JSONDecoder().decode(ViewDocument.self, from: JSONEncoder().encode(local)), local)
    }

    func testConflictingAndMalformedTapActionsCannotDispatch() throws {
        for raw in [
            #"{"actionId":"","url":"myapp://"}"#, #"{"actionId":"x","url":"myapp://"}"#,
            #"{"actionId":"x","params":{"id":3}}"#, #"{"actionId":"x","code":"ignored"}"#,
            #"{"actionId":"   "}"#, #"{"actionId":"x","params":"unauthorized"}"#
        ] {
            let rawJSON = try JSONDecoder().decode(JSONValue.self, from: Data(raw.utf8))
            XCTAssertNil(TapAction(rawJSON))
        }
        let conflict = #"{"version":2,"root":{"type":"button","actionId":"open","label":"Go","url":"weixin://"}}"#
        XCTAssertThrowsError(try JSONDecoder().decode(ViewDocument.self, from: Data(conflict.utf8)))
    }
}
