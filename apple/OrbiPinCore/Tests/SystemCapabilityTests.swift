#if os(iOS)
import EventKit
import OrbiPinCore
import XCTest
@testable import OrbiPin

final class SystemCapabilityTests: XCTestCase {
    func testAvailableRequestTypesMatchSystemSupport() {
        let supported = NativeOperations.supportedTypes
        XCTAssertEqual(Set(supported).count, supported.count)
        XCTAssertTrue(supported.contains("reminders.query"))
        XCTAssertTrue(supported.contains("calendar.event.create"))
        if #available(iOS 26, *) {
            XCTAssertEqual(supported.count, 27)
            XCTAssertTrue(supported.contains("timer.start"))
            XCTAssertTrue(supported.contains("alarms.list"))
        } else {
            XCTAssertEqual(supported.count, 15)
            XCTAssertFalse(supported.contains("timer.start"))
        }
        // Precise location has a separate map review and registration path.
        XCTAssertFalse(supported.contains("location.get"))
    }

    func testAgentRequiresFirstUseAndAnActiveGrant() throws {
        let created = "2026-03-11T10:00:00Z"
        func agent(lastUsed: String? = nil, revoked: Bool = false) throws -> AgentAccess {
            var fields = ["id": "demo", "name": "Example", "createdAt": created]
            fields["lastUsedAt"] = lastUsed
            if revoked { fields["revokedAt"] = created }
            return try JSONDecoder().decode(AgentAccess.self, from: JSONEncoder().encode(fields))
        }
        XCTAssertFalse(try agent().hasConnected)
        XCTAssertFalse(try agent(lastUsed: "").hasConnected)
        XCTAssertTrue(try agent(lastUsed: created).hasConnected)
        XCTAssertFalse(try agent(lastUsed: created, revoked: true).hasConnected)
        XCTAssertEqual(AgentConnection([]), .none)
        XCTAssertEqual(try AgentConnection([agent(revoked: true)]), .none)
        XCTAssertEqual(try AgentConnection([agent(), agent(lastUsed: created, revoked: true)]), .pending)
        XCTAssertEqual(try AgentConnection([agent(), agent(lastUsed: created)]), .connected)
    }

    func testCalendarPermissionsDistinguishWriteOnlyAccess() {
        XCTAssertEqual(SystemPermission.calendar(.fullAccess), .full)
        XCTAssertEqual(SystemPermission.calendar(.writeOnly), .writeOnly)
        XCTAssertEqual(SystemPermission.calendar(.notDetermined), .ask)
    }
}
#endif
