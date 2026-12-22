#if os(iOS)
import EventKit
import OrbiPinCore
import XCTest
@testable import OrbiPin

final class SystemCapabilityTests: XCTestCase {
    func testRegistryAndRemoteScope() throws {
        let all = NativeOperations.capabilities
        XCTAssertEqual(all.count, 78)
        XCTAssertEqual(all.values.filter(\.remote).count, 28)
        XCTAssertEqual(Set(NativeOperations.supportedTypes + ["location.get"]),
                       Set(all.filter { $0.value.remote && $0.value.installedOS }.keys))
        for (name, spec) in all {
            if !spec.local { XCTAssertNotNil(spec.unavailable, name) }
            XCTAssertFalse(spec.group.isEmpty)
            for key in spec.required ?? [] { XCTAssertNotNil(spec.params[key]) }
        }
        XCTAssertEqual(all["files.pick"]?.foreground, true)
        XCTAssertEqual(all["location.get"]?.foreground, true)
        XCTAssertEqual(all["timer.start"]?.minIOS, "26")
        XCTAssertEqual(all["timers.list"]?.permission, all["alarms.list"]?.permission)
        XCTAssertEqual(all["photos.pick"]?.permission, nil)
    }

    func testValidationBeforeAuthorization() throws {
        let all = NativeOperations.capabilities
        try XCTUnwrap(all["calendar.event.create"]).validate([
            "title": .string("Review"), "start": .string("2027-01-01T00:00:00Z"),
            "end": .string("2027-01-01T00:30:00Z"), "allDay": .bool(false)
        ])
        let query = try XCTUnwrap(all["calendar.events.query"])
        XCTAssertThrowsError(try query.validate([:]))
        let app = try XCTUnwrap(all["device.info"])
        XCTAssertThrowsError(try app.validate(["includeSecret": .bool(true)]))
        let timer = try XCTUnwrap(all["timer.start"])
        XCTAssertThrowsError(try timer.validate(["durationSeconds": .string("600")]))
        XCTAssertThrowsError(try timer.validate(["durationSeconds": .number(0.8)]))
        let location: OperationFields = ["latitude": .number(0), "longitude": .number(181)]
        XCTAssertThrowsError(try location.coordinate())
        XCTAssertFalse(SystemPermission.calendar(.writeOnly).permitsOperation)
        XCTAssertFalse(SystemPermission.approximate.permitsOperation)
        XCTAssertFalse(SystemPermission.denied.permitsOperation)
        XCTAssertTrue(SystemPermission.precise.permitsOperation)
    }

    func testSignedSystemCatalogUsesAppBuildAndDeviceAvailability() throws {
        let catalog = NativeOperations.capabilities
        let gated = catalog.values.filter { ["health", "home", "weather"].contains($0.group) }
        XCTAssertEqual(gated.count, 12)
        for operation in gated {
            XCTAssertFalse(operation.remote)
            XCTAssertEqual(operation.local, OptionalSystems.enabled(operation.group))
            XCTAssertEqual(operation.unavailable == nil, operation.local)
            if operation.group != "weather" {
                XCTAssertTrue(operation.foreground)
                XCTAssertEqual(operation.permission, operation.group)
            }
        }
        if OptionalSystems.enabled("weather") {
            for key in ["NSHealthShareUsageDescription", "NSHealthUpdateUsageDescription", "NSHomeKitUsageDescription"] {
                let usage = try XCTUnwrap(Bundle.main.infoDictionary?[key] as? String)
                XCTAssertFalse(usage.isEmpty)
            }
        }
    }

    @MainActor func testScopedAttachmentsAndNotificationIDs() async throws {
        let bytes = Data(repeating: 1, count: 50 * 1024)
        let blob = try LocalAttachments.save(bytes, owner: "A", filename: "test.bin")
        guard case let .object(output) = blob else { return XCTFail("missing output") }
        XCTAssertNil(output["base64"])
        let input: OperationFields = ["reference": try XCTUnwrap(output["reference"])]
        XCTAssertEqual(try LocalAttachments.lookup(input, widgetID: "A"), bytes)
        XCTAssertThrowsError(try LocalAttachments.lookup(input, widgetID: "B"))
        XCTAssertThrowsError(try LocalAttachments.save(Data(repeating: 0, count: 2_097_153), owner: "A"))
        XCTAssertThrowsError(try LocalPresentation.exportName(["filename": .string("../x")]))
        XCTAssertNotEqual(LocalSystem.notificationID(widgetID: "a:b", id: "c"),
                          LocalSystem.notificationID(widgetID: "a", id: "b:c"))
    }

    @MainActor func testBoundedNativeInputAndQRCode() async throws {
        XCTAssertThrowsError(try LocalBluetooth.bluetoothID("not a service"))
        XCTAssertEqual(try LocalBluetooth.bytes("abcdef"), Data([171,205,239]))
        XCTAssertThrowsError(try LocalBluetooth.bytes("abc"))
        let png = try await NativeOperations().executeLocal(type: "vision.qr",
                                                           params: ["text": .string("hello")], widgetID: "example")
        guard case let .object(values) = png else { return XCTFail("missing QR") }
        let data = try values.boundedData()
        XCTAssertTrue(data.starts(with: [137,80,78,71,13,10,26,10]))
        do {
            _ = try await NativeOperations().executeLocal(type: "unregistered", params: [:])
            XCTFail("unknown operation was not rejected")
        } catch { XCTAssertEqual(error as? NativeOperationError, .unsupported) }
    }
}
#endif
