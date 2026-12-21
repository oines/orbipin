#if os(iOS)
import EventKit
import OrbiPinCore
import XCTest
@testable import OrbiPin
#if canImport(AlarmKit)
import AlarmKit
#endif

final class NativeOperationsTests: XCTestCase {
    func testAvailabilityClipsAndMergesOverlappingAndAdjacentIntervals() {
        func range(_ seconds: Double, _ length: Double) -> DateInterval {
            DateInterval(start: Date(timeIntervalSince1970: seconds), duration: length)
        }
        let busy = [range(900, 200), range(-40, 100), range(480, 120), range(600, 100), range(180, 360)]
        let result = NativeRules.freeIntervals(busy, in: range(0, 1000), minimum: 150)
        XCTAssertEqual(result, [range(700, 200)])
        XCTAssertEqual(NativeRules.freeIntervals([], in: range(0, 1000), minimum: 1000), [range(0, 1000)])
    }

    func testTimeZoneAcrossMidnightAndAllDayReminder() throws {
        let date = try XCTUnwrap(ServerDate.parse("2026-12-21T17:00:00Z"))
        let timezone = try XCTUnwrap(TimeZone(identifier: "Asia/Shanghai"))
        let result = NativeRules.components(date, allDay: true, zone: timezone)
        XCTAssertEqual(result.day, 22)
        XCTAssertEqual(result.calendar?.identifier, .gregorian)
        XCTAssertNil(result.hour)
        XCTAssertEqual(NativeRules.date(result), ServerDate.parse("2026-12-22T00:00:00+08:00"))
    }

    func testNestedAlarmsAndRecurrenceValidation() throws {
        let rule = try NativeRules.recurrence(.object([
            "frequency": .string("weekly"), "weekdays": .array([.number(2), .number(4)]),
            "interval": .number(2), "count": .number(8)
        ]))
        XCTAssertEqual(rule.frequency, .weekly)
        XCTAssertEqual(rule.daysOfTheWeek?.map(\.dayOfTheWeek), [.monday, .wednesday])
        XCTAssertEqual(rule.recurrenceEnd?.occurrenceCount, 8)
        for input: JSONValue in [
            .object(["frequency": .string("monthly"), "interval": .number(0)]),
            .object(["frequency": .string("weekly"), "weekdays": .array([.number(8)])]),
            .object(["frequency": .string("daily"), "count": .number(0)]),
            .object(["frequency": .string("yearly"), "months": .array([.number(-1)])])
        ] { XCTAssertThrowsError(try NativeRules.recurrence(input)) }
        let a = try NativeRules.alarm(.object(["offsetMinutes": .number(-15)]))
        XCTAssertEqual(a.relativeOffset, -900)
        let geo = try NativeRules.alarm(.object(["proximity": .string("leave"), "title": .string("Office"),
                                               "radius": .number(50), "latitude": .number(0), "longitude": .number(90)]))
        XCTAssertEqual(geo.proximity, .leave)
        XCTAssertEqual(geo.structuredLocation?.radius, 50)
    }

    func testRequestedFieldsOnly() {
        let source: OperationFields = ["id": .string("a"), "title": .string("Team"), "notes": .string("Private")]
        XCTAssertEqual(source.select(fields: ["title"]), .object(["id": .string("a"), "title": .string("Team")]))
        XCTAssertFalse(NativeOperations.isRead("reminders.list.delete"))
        XCTAssertTrue(NativeOperations.isRead("calendar.availability"))
    }

    @MainActor func testEventReferencesAreOpaqueStableAndBounded() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let file = folder.appending(path: "references.json")
        let references = NativeEventReferences(file: file, limit: 2)
        let start = Date(timeIntervalSince1970: 1_800_000_000)
        let id = try references.reference(systemID: "private", start: start)
        let other = try references.reference(systemID: "private", start: start.addingTimeInterval(86400))
        XCTAssertNotEqual(id, other)
        XCTAssertNotNil(UUID(uuidString: id))
        try references.save()
        let restored = NativeEventReferences(file: file, limit: 2)
        XCTAssertEqual(try restored.reference(systemID: "private", start: start), id)
        _ = try restored.reference(systemID: "one-off", start: start)
        XCTAssertThrowsError(try restored.lookup(other))
        XCTAssertEqual(try restored.lookup(id).start, start)
        restored.clear()
        XCTAssertThrowsError(try restored.lookup(id))
    }

    @MainActor func testChangeSincePreviewBlocksMutation() async throws {
        let operations = NativeOperations()
        try operations.verifyTarget(.string("old"), type: "alarm.cancel", id: "a", preview: true)
        XCTAssertThrowsError(try operations.verifyTarget(.string("new"), type: "alarm.cancel", id: "a", preview: false))
    }

    #if canImport(AlarmKit)
    @MainActor func testAlarmDatesAndSundayBasedSchedule() async throws {
        guard #available(iOS 26, *) else { return }
        let plan: OperationFields = ["time": .string("07:30"), "weekdays": .array([.number(1), .number(2)])]
        let schedule = try NativeOperations.schedule(plan)
        XCTAssertEqual(schedule, .relative(.init(time: .init(hour: 7, minute: 30), repeats: .weekly([.sunday, .monday]))))
        XCTAssertThrowsError(try NativeOperations.schedule(["time": .string("23:60")]))
        XCTAssertThrowsError(try NativeOperations.schedule(["at": .string("2000-01-01T00:00:00Z")]))
    }
    #endif
}
#endif
