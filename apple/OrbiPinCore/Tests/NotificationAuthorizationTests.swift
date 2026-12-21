#if os(iOS)
import UserNotifications
import XCTest
@testable import OrbiPin

@MainActor
final class NotificationAuthorizationTests: XCTestCase {
    func testReturningUserReceivesOnlyOnePromptEvenWithTwoScenes() async {
        var status = UNAuthorizationStatus.notDetermined
        var requests: [UNAuthorizationOptions] = []
        weak var secondScene: NotificationAuthorization?
        let authorization = NotificationAuthorization(status: { status }, request: { options in
            requests.append(options)
            if requests.count == 1 { await secondScene?.requestIfNeeded { true } }
            status = .denied
            return false
        })
        secondScene = authorization
        await authorization.requestIfNeeded { true }
        await authorization.requestIfNeeded { true }
        XCTAssertEqual(requests, [[.alert, .sound]])
    }

    func testPreservesExistingUserChoices() async {
        for status in [UNAuthorizationStatus.denied, .authorized, .provisional, .ephemeral] {
            let authorization = NotificationAuthorization(status: { status }, request: { _ in
                XCTFail("already determined")
                return false
            })
            await authorization.requestIfNeeded { true }
        }
    }

    func testBackgroundLaunchAndSignOutDuringCheckDoNotPrompt() async {
        var eligible = false
        var reads = 0
        let authorization = NotificationAuthorization(status: {
            reads += 1
            eligible = false
            return .notDetermined
        }, request: { _ in
            XCTFail("no eligible session")
            return false
        })
        await authorization.requestIfNeeded { eligible }
        XCTAssertEqual(reads, 0)
        eligible = true
        await authorization.requestIfNeeded { eligible }
        XCTAssertEqual(reads, 1)
    }
}
#endif

#if os(iOS)
extension NotificationAuthorizationTests {
    func testOnlyDefaultRemoteAlertTapRoutesAnExplicitTarget() throws {
        let aps = ["alert": ["title": "Build", "body": "Done"]]
        let details = ["onTap": ["url": "myapp://build/43"]]
        let payload: [AnyHashable: Any] = ["aps": aps, "orbipin": details]
        func tap(_ data: [AnyHashable: Any], remote: Bool = true,
                 action: String = UNNotificationDefaultActionIdentifier) -> NotificationTap? {
            NotificationTap(action: action, remote: remote, id: "test", payload: data)
        }
        XCTAssertEqual(tap(payload)?.target, .url(try XCTUnwrap(URL(string: "myapp://build/43"))))
        XCTAssertNil(tap(payload, action: UNNotificationDismissActionIdentifier))
        XCTAssertNil(tap(payload, action: "unknown"))
        XCTAssertNil(tap(payload, remote: false))
        XCTAssertNil(tap(["aps": aps, "url": "myapp://build/43"]))
        XCTAssertNil(tap(["aps": ["content-available": 1], "orbipin": details]))
        XCTAssertNil(tap(["aps": aps, "orbipin": ["onTap": ["url": "javascript:alert(1)"]]]))
        XCTAssertNil(tap(["aps": aps, "orbipin": ["onTap": ["url": "foo://", "extra": true]]]))
    }

    func testNotificationActionRequiresOnlyAnOpaqueIDAndUserTap() throws {
        let id = UUID()
        let action = ["notificationId": id.uuidString.lowercased()]
        func tap(_ target: [String: Any], remote: Bool = true,
                 action: String = UNNotificationDefaultActionIdentifier) -> NotificationTap? {
            NotificationTap(action: action, remote: remote, id: "apns",
                            payload: ["aps": ["alert": ["title": "Check"]], "orbipin": ["onTap": target]])
        }
        XCTAssertEqual(tap(action)?.target, .notification(id))
        XCTAssertNil(tap(action, remote: false))
        XCTAssertNil(tap(action, action: UNNotificationDismissActionIdentifier))
        XCTAssertNil(tap(action, action: "server-action"))
        XCTAssertNil(tap(["notificationId": "not-a-uuid"]))
        XCTAssertNil(tap(["notificationId": "00000000-0000-0000-0000-000000000000"]))
        XCTAssertNil(tap(["notificationId": id.uuidString, "url": "myapp://"]))
        XCTAssertNil(tap(["notificationId": id.uuidString, "actionId": "untrusted"]))
        XCTAssertNil(tap(["actionId": "untrusted", "params": ["arg": "x"]]))
    }

    func testColdNotificationActionIsSubmittedOnceAndNeverFromURL() async throws {
        let id = UUID()
        let payload: [AnyHashable: Any] = ["aps": ["alert": ["title": "Check"]],
                                           "orbipin": ["onTap": ["notificationId": id.uuidString]]]
        let tap = try XCTUnwrap(NotificationTap(action: UNNotificationDefaultActionIdentifier,
                                                remote: true, id: "apns", payload: payload))
        let router = LinkRouter { _, _ in XCTFail("a program action must not open an external app") }
        var handler = NotificationTapHandler()
        let submitted = expectation(description: "one authenticated notification action")
        submitted.assertForOverFulfill = true
        var received: [UUID] = []
        handler.handle(tap, active: false, links: router) { uuid in
            received.append(uuid)
            submitted.fulfill()
        }
        handler.handle(tap, active: false, links: router) { _ in XCTFail("duplicate scene callback") }
        await Task.yield()
        XCTAssertTrue(received.isEmpty)
        router.activate()
        router.activate()
        await fulfillment(of: [submitted], timeout: 2)
        XCTAssertEqual(received, [id])
        handler.handle(tap, active: true, links: router) { _ in XCTFail("duplicate foreground callback") }
        let external = try XCTUnwrap(URL(string: "orbipin://notification-actions/\(id.uuidString)"))
        router.receive(external, active: true)
        XCTAssertTrue(router.failed)
        XCTAssertNil(router.pendingSurfaceID)
        XCTAssertEqual(received, [id])
    }

    func testFailedNotificationActionDoesNotExposeTheTargetOrAutomaticallyRetry() async throws {
        let payload: [AnyHashable: Any] = ["aps": ["alert": ["title": "Check"]],
                                           "orbipin": ["onTap": ["notificationId": UUID().uuidString]]]
        let tap = try XCTUnwrap(NotificationTap(action: UNNotificationDefaultActionIdentifier,
                                                remote: true, id: "apns", payload: payload))
        let router = LinkRouter { _, _ in XCTFail("a failed action must not open an external app") }
        var handler = NotificationTapHandler()
        let attempted = expectation(description: "attempted to submit")
        attempted.assertForOverFulfill = true
        handler.handle(tap, active: true, links: router) { _ in
            attempted.fulfill()
            throw URLError(.notConnectedToInternet)
        }
        await fulfillment(of: [attempted], timeout: 2)
        XCTAssertTrue(router.failed)
        router.activate()
        XCTAssertNil(router.pendingSurfaceID)
    }

    func testApplicationDefersExternalOpenUntilActiveAndDoesNotReplay() throws {
        var opened: [URL] = []
        let router = LinkRouter { url, completion in
            opened.append(url)
            completion(url.scheme == "https")
        }
        let missing = try XCTUnwrap(URL(string: "unsupported://open"))
        router.receive(missing, active: false)
        XCTAssertTrue(opened.isEmpty)
        router.activate()
        router.activate()
        XCTAssertEqual(opened, [missing])
        XCTAssertTrue(router.failed)
        let web = try XCTUnwrap(URL(string: "https://example.org/"))
        router.receive(web, active: true)
        XCTAssertEqual(opened, [missing, web])
        XCTAssertFalse(router.failed)
        router.open(try XCTUnwrap(URL(string: "orbipin://surface/counter")))
        XCTAssertEqual(router.pendingSurfaceID, "counter")
        router.open(try XCTUnwrap(URL(string: "orbipin://open?url=https://example.org/")))
        XCTAssertTrue(router.failed)
        XCTAssertEqual(opened, [missing, web])
    }
}
#endif
