#if os(iOS)
import CoreLocation
import OrbiPinCore
import UserNotifications
import UIKit
import XCTest
@testable import OrbiPin

@MainActor
final class DeviceRequestTests: XCTestCase {
    func testUIKitNotificationCompletionIsOnMainThreadEvenFromBackgroundWorker() async {
        let delegate = AppDelegate()
        let result = expectation(description: "response callback")
        result.assertForOverFulfill = true
        await Task.detached {
            delegate.completeResponse(nil) {
                XCTAssertTrue(Thread.isMainThread)
                result.fulfill()
            }
        }.value
        await fulfillment(of: [result], timeout: 2)
    }

    func testSharingSelectionDropsHiddenRowsAndFieldsAndChecksWireLimit() throws {
        let rows: [DeviceRequest.Parameters] = [
            ["title": .string("Excluded")],
            ["title": .string("Meeting"), "id": .string("id"), "notes": .string("Private")]
        ]
        let selection = RequestSubmission.sharedRows(rows, selected: [1], omitted: ["notes"])
        XCTAssertEqual(selection, .array([.object(["title": .string("Meeting"), "id": .string("id")])]))
        XCTAssertTrue(RequestSubmission.fits(selection))
        XCTAssertFalse(RequestSubmission.fits(.string(String(repeating: "中", count: 350_000))))
        XCTAssertFalse(RequestSubmission.fits(.string(String(repeating: "a", count: (1 << 20) - 20))))
    }

    private func item(type: String, inputs: String) throws -> DeviceRequest {
        let raw = #"{"id":"5e9a943c-8355-4fbd-8242-990cd877fafb","type":"\#(type)","source":"Agent","sourceType":"agent","status":"pending","reason":"plan","expiresAt":"2099-12-22T08:00:00Z",\#(inputs)}"#
        return try JSONDecoder().decode(DeviceRequest.self, from: Data(raw.utf8))
    }

    func testBatchNeverRunsSkippedRowsAndPreservesIndicesAndEditedParameters() async throws {
        let request = try item(type: "reminder.create", inputs: #""items":[{"title":"a"},{"title":"b"},{"title":"c"}]"#)
        var params = request.inputs
        params[0]["title"] = .string("edited")
        let submission = RequestSubmission(request: request, selection: .write(params, [0, 2]))
        var calls = [String]()
        let result = await submission.run(claimID: "claim") { type, data in
            XCTAssertEqual(type, "reminder.create")
            let title = try XCTUnwrap(data.textValue("title"))
            calls.append(title)
            if title == "c" { throw NativeOperationError.readOnly }
            return .object(["id": .string("created")])
        }
        XCTAssertEqual(calls, ["edited", "c"])
        XCTAssertEqual(result.status, "partial")
        XCTAssertEqual(result.data, .array([
            .object(["index": .number(0), "status": .string("completed"), "data": .object(["id": .string("created")])]),
            .object(["index": .number(1), "status": .string("skipped")]),
            .object(["index": .number(2), "status": .string("failed"), "error": .string("readOnly")])
        ]))
    }

    func testQueriesAreNotRunAgainAfterPreview() async throws {
        let request = try item(type: "reminders.query", inputs: #""params":{}"#)
        let submission = RequestSubmission(request: request, selection: .read(.array([])))
        let result = await submission.run(claimID: "claim") { _, _ in
            XCTFail("must never include new unreviewed results")
            return .null
        }
        XCTAssertEqual(result, DeviceReceipt(claimId: "claim", status: "completed", data: .array([])))
    }

    func testProtectedJournalSeparatesDevicesAndRecoversOnlyReceipts() throws {
        let directory = URL.temporaryDirectory.appending(path: UUID().uuidString)
        let journal = RequestJournal(directory: directory)
        defer { journal.clear() }
        let id = UUID().uuidString.lowercased()
        var record = RequestJournal.Entry(deviceID: "first", requestID: id, until: Date().addingTimeInterval(300))
        try journal.record(record)
        let reopened = RequestJournal(directory: directory)
        XCTAssertTrue(try reopened.contains(id))
        XCTAssertEqual(reopened.pending(deviceID: "first"), [record])
        XCTAssertNil(reopened.pending(deviceID: "first").first?.receipt)
        record.receipt = DeviceReceipt(claimId: "claim", status: "completed", data: .array([]))
        try journal.record(record)
        XCTAssertEqual(reopened.pending(deviceID: "first").first?.receipt, record.receipt)
        XCTAssertTrue(reopened.pending(deviceID: "second").isEmpty)
        XCTAssertFalse(try reopened.contains(id))
        try journal.record(record)
        XCTAssertTrue(reopened.pending(deviceID: "first", now: record.until).isEmpty)
        XCTAssertThrowsError(try journal.contains("../invalid"))
    }

    func testOnlyFreshPreciseReadingsCanBeOfferedForSharing() {
        let time = Date()
        let fix = CLLocation(coordinate: .init(latitude: 31, longitude: 120), altitude: 0,
                             horizontalAccuracy: 10, verticalAccuracy: 3, timestamp: time)
        XCTAssertTrue(RequestLocation.canShare(fix, accuracy: .fullAccuracy, now: time))
        XCTAssertFalse(RequestLocation.canShare(fix, accuracy: .reducedAccuracy, now: time))
        XCTAssertFalse(RequestLocation.canShare(fix, accuracy: .fullAccuracy, now: time.addingTimeInterval(61)))
    }

    func testApprovalRequiresAuthenticatedShapeAndReviewedFields() throws {
        let request = try item(type: "timer.start", inputs: #""params":{"durationSeconds":60}"#)
        func decision(_ action: String, category: String = RequestNotifications.quick, remote: Bool = true,
                      arguments: [String] = ["Agent", "60"]) -> RequestNotificationDecision? {
            RequestNotificationDecision(action: action, remote: remote, payload: [
                "aps": ["alert": ["loc-key": "request.quick.timer", "loc-args": arguments], "category": category],
                "orbipin": ["onTap": ["requestId": request.id]]
            ])
        }
        XCTAssertNil(decision(UNNotificationDismissActionIdentifier))
        XCTAssertNil(decision(UNNotificationDefaultActionIdentifier))
        XCTAssertNil(decision(RequestNotifications.approve, category: RequestNotifications.review))
        XCTAssertNil(decision(RequestNotifications.approve, remote: false))
        XCTAssertTrue(try XCTUnwrap(decision(RequestNotifications.reject, category: RequestNotifications.review)).declined)
        let approve = try XCTUnwrap(decision(RequestNotifications.approve))
        XCTAssertTrue(approve.matches(request))
        XCTAssertFalse(try XCTUnwrap(decision(RequestNotifications.approve, arguments: ["Agent", "90"])).matches(request))
        XCTAssertFalse(approve.matches(try item(type: "timer.start", inputs: #""items":[{"durationSeconds":60}]"#)))
        XCTAssertFalse(approve.matches(try item(type: "timer.start", inputs: #""params":{"durationSeconds":60,"extra":"hidden"}"#)))
        XCTAssertFalse(approve.matches(try item(type: "location.get", inputs: #""params":{}"#)))
        XCTAssertFalse(approve.matches(try item(type: "reminder.delete", inputs: #""params":{"id":"x"}"#)))
    }

    func testLocationIncludesOnlyPreparedOptionalContextWithinWireLimit() throws {
        let point = CLLocation(latitude: 31, longitude: 120)
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        let bytes = UIGraphicsImageRenderer(size: CGSize(width: 48, height: 32), format: format)
            .jpegData(withCompressionQuality: 0.8) { _ in }
        let result = RequestLocation.payload(point, place: ["address": .string("Apple Park")], image: bytes)
        guard case let .object(fields) = result, case let .object(map) = fields["mapSnapshot"] else {
            return XCTFail("Expected snapshot")
        }
        XCTAssertTrue(RequestSubmission.fits(result))
        XCTAssertEqual(fields["placemark"], .object(["address": .string("Apple Park")]))
        XCTAssertEqual(map["mimeType"], .string("image/jpeg"))
        XCTAssertEqual(map["width"], .number(48))
        XCTAssertEqual(map["height"], .number(32))
        XCTAssertEqual(map["base64"], .string(bytes.base64EncodedString()))
        let large = Data(repeating: 0, count: 321 * 1024)
        guard case let .object(basic) = RequestLocation.payload(point, place: [:], image: large) else {
            return XCTFail("Expected coordinates")
        }
        XCTAssertEqual(Set(basic.keys), ["latitude", "longitude", "timestamp", "horizontalAccuracy"])
    }

    func testOpaqueRequestTapNeverTriggersProgramOrURL() throws {
        let id = UUID()
        func tap(_ details: [String: String]) -> NotificationTap? {
            NotificationTap(action: UNNotificationDefaultActionIdentifier, remote: true, id: "push",
                            payload: ["aps": ["alert": ["title": "Private"]], "orbipin": ["onTap": details]])
        }
        XCTAssertNil(tap(["requestId": "bad"]))
        XCTAssertNil(tap(["requestId": id.uuidString, "url": "https://example.org"]))
        let item = try XCTUnwrap(tap(["requestId": id.uuidString]))
        var handler = NotificationTapHandler()
        let links = LinkRouter { _, _ in XCTFail("must not open link") }
        var ids: [UUID] = []
        for _ in 0..<2 {
            handler.handle(item, active: true, links: links, openRequest: { ids.append($0) }) { _ in
                XCTFail("must not submit program")
            }
        }
        XCTAssertEqual(ids, [id])
    }

    func testExternalCINotificationWaitsForSceneOnColdAndWarmStart() async throws {
        let url = "https://example.org/build/123?run=1&tab=summary"
        let linksOpened = expectation(description: "one URL per distinct tap")
        linksOpened.expectedFulfillmentCount = 3
        linksOpened.assertForOverFulfill = true
        var opened: [URL] = []
        let links = LinkRouter { target, completion in
            opened.append(target)
            completion(true)
            linksOpened.fulfill()
        }
        var taps = NotificationTapHandler()
        for (index, mode) in ["cold", "background", "foreground"].enumerated() {
            if mode != "foreground" { links.deactivate() }
            let tap = try XCTUnwrap(NotificationTap(action: UNNotificationDefaultActionIdentifier,
                remote: true, id: mode, payload: ["aps": ["alert": ["title": "CI"]],
                                                 "orbipin": ["onTap": ["url": url]]]))
            for _ in 0...1 {
                taps.handle(tap, active: mode == "foreground", links: links) { _ in XCTFail("unexpected program") }
            }
            XCTAssertEqual(opened.count, index, "never launch a URL inside a delegate callback")
            if mode != "foreground" {
                await Task.yield()
                XCTAssertEqual(opened.count, index, "no URL opens before the scene is active")
                links.activate()
            }
            try await Task.sleep(for: .milliseconds(40))
        }
        await fulfillment(of: [linksOpened], timeout: 2)
        XCTAssertEqual(opened.map(\.absoluteString), [url, url, url])
        XCTAssertFalse(links.failed)
    }
}
#endif
