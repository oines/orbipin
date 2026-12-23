import EventKit
import Foundation
import OrbiPinCore

typealias OperationFields = [String: JSONValue]

enum NativeOperationError: String, LocalizedError {
    case unsupported, permissions, invalid, missing, readOnly, conflict, save, reschedule, invalidState
    var errorDescription: String? { nativeString(rawValue) }
}

func nativeString(_ key: String) -> String {
    NSLocalizedString(key, tableName: "DeviceOperations", comment: "")
}

extension Dictionary where Key == String, Value == JSONValue {
    func textValue(_ key: String) -> String? {
        if case let .string(value) = self[key] { return value }
        return nil
    }

    func requiredText(_ key: String) throws -> String {
        guard let value = textValue(key), !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            throw NativeOperationError.invalid
        }
        return value
    }

    func numericValue(_ key: String) -> Double? {
        if case let .number(value) = self[key], value.isFinite { return value }
        return nil
    }

    func intValue(_ key: String, range: ClosedRange<Int>) throws -> Int {
        guard let n = numericValue(key), let value = Int(exactly: n), range.contains(value) else {
            throw NativeOperationError.invalid
        }
        return value
    }

    func boolValue(_ key: String) -> Bool? {
        if case let .bool(value) = self[key] { return value }
        return nil
    }

    func arrayValue(_ key: String) throws -> [JSONValue] {
        guard case let .array(values) = self[key] else { throw NativeOperationError.invalid }
        return values
    }

    func strings(_ key: String) throws -> [String] {
        try arrayValue(key).map {
            guard case let .string(value) = $0, !value.isEmpty else { throw NativeOperationError.invalid }
            return value
        }
    }

    func dateValue(_ key: String) throws -> Date {
        guard let date = try ServerDate.parse(requiredText(key)) else { throw NativeOperationError.invalid }
        return date
    }

    func select(fields: Set<String>) -> JSONValue {
        .object(filter { $0.key == "id" || fields.contains($0.key) })
    }
}

// The UI is the only confirmation surface. Preview may query the system or
// request permission but must never write. Only the selected rows leave iOS.
@MainActor
final class NativeOperations {
    let store = EKEventStore()
    private var reviewed: [String: JSONValue] = [:]

    nonisolated static var supportedTypes: [String] {
        var types = [
            "calendar.list", "calendar.events.query", "calendar.availability",
            "calendar.event.create", "calendar.event.update", "calendar.event.delete",
            "reminders.lists", "reminders.list.create", "reminders.list.update", "reminders.list.delete",
            "reminders.query", "reminder.create", "reminder.update", "reminder.complete", "reminder.delete"
        ]
        #if canImport(AlarmKit)
        if #available(iOS 26, *) {
            types += ["alarms.list", "alarm.create", "alarm.update", "alarm.cancel", "alarm.stop",
                      "alarm.snooze", "timers.list", "timer.start", "timer.pause", "timer.resume",
                      "timer.cancel", "timer.stop"]
        }
        #endif
        return types
    }

    nonisolated static func isRead(_ type: String) -> Bool {
        ["calendar.list", "calendar.events.query", "calendar.availability", "reminders.lists",
         "reminders.query", "alarms.list", "timers.list", "location.get"].contains(type)
    }

    private func authorize(_ type: String) async throws {
        guard Self.supportedTypes.contains(type) else { throw NativeOperationError.unsupported }
        let allowed: Bool
        if type.hasPrefix("calendar.") {
            allowed = try await store.requestFullAccessToEvents()
        } else if type.hasPrefix("reminder") {
            allowed = try await store.requestFullAccessToReminders()
        } else {
            #if canImport(AlarmKit)
            if #available(iOS 26, *) {
                allowed = try await authorizeAlarms()
            } else { throw NativeOperationError.unsupported }
            #else
            throw NativeOperationError.unsupported
            #endif
        }
        guard allowed else { throw NativeOperationError.permissions }
    }

    private func perform(_ type: String, _ params: OperationFields, preview: Bool) async throws -> JSONValue? {
        try await authorize(type)
        return try await performAuthorized(type, params, preview: preview)
    }

    /// RequestInbox verifies the signed-in installation, locked-screen action,
    /// claim and displayed fields. Notification execution can't open a prompt.
    func executeApprovedNotification(type: String, params: OperationFields) async throws -> JSONValue {
        guard !ProcessInfo.processInfo.isiOSAppOnMac,
              RequestNotifications.authorizedKinds.contains(type) else { throw NativeOperationError.permissions }
        guard let result = try await performAuthorized(type, params, preview: false) else {
            throw NativeOperationError.save
        }
        return result
    }

    private func performAuthorized(_ type: String, _ params: OperationFields, preview: Bool) async throws -> JSONValue? {
        try Task.checkCancellation()
        if type.hasPrefix("calendar.") || type.hasPrefix("reminder") {
            return try await performCalendar(type, params, preview: preview)
        }
        #if canImport(AlarmKit)
        if #available(iOS 26, *) { return try await performClock(type, params, preview: preview) }
        #endif
        throw NativeOperationError.unsupported
    }

    func preview(type: String, params: OperationFields) async throws -> JSONValue? {
        try await perform(type, params, preview: true)
    }

    func execute(type: String, params: OperationFields) async throws -> JSONValue {
        guard let result = try await perform(type, params, preview: false) else {
            throw NativeOperationError.save
        }
        return result
    }

    // Match again immediately before applying edits. Never guess a replacement
    // if an identifier has disappeared during a calendar sync.
    func verifyTarget(_ record: JSONValue, type: String, id: String, preview: Bool) throws {
        let key = type + "/" + id
        if preview { reviewed[key] = record }
        else if reviewed.removeValue(forKey: key) != record { throw NativeOperationError.conflict }
    }
}
