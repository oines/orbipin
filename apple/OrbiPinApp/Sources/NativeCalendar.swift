import EventKit
import Foundation
import OrbiPinCore

/// EventKit occurrences in one series can share the same system ID. Keep
/// their timestamps only on this device, including when callers request an
/// ID without the start date. Evicted references require an explicit requery.
@MainActor
final class NativeEventReferences {
    struct Entry: Codable {
        let id: UUID
        let systemID: String
        let start: Date
    }

    static let shared = NativeEventReferences(
        file: URL.applicationSupportDirectory.appendingPathComponent("CalendarReferences/entries.json")
    )
    let file: URL
    private let limit: Int
    private var cached: [Entry]?
    private var dirty = false

    init(file: URL, limit: Int = 4096) {
        self.file = file
        self.limit = limit
    }

    private func load() throws -> [Entry] {
        if let cached { return cached }
        if FileManager.default.fileExists(atPath: file.path) {
            cached = try JSONDecoder().decode([Entry].self, from: Data(contentsOf: file))
        } else { cached = [] }
        return cached ?? []
    }

    func reference(systemID: String, start: Date) throws -> String {
        let existing = try load().first { $0.systemID == systemID && $0.start == start }
        let entry = existing ?? Entry(id: UUID(), systemID: systemID, start: start)
        if let existing {
            cached?.removeAll(where: { $0.id == existing.id })
        } else if (cached?.count ?? 0) >= limit { cached?.removeFirst() }
        cached?.append(entry)
        dirty = true
        return entry.id.uuidString
    }

    func lookup(_ id: String) throws -> Entry {
        guard let uuid = UUID(uuidString: id), let entry = try load().first(where: { $0.id == uuid }) else {
            throw NativeOperationError.missing
        }
        return entry
    }

    func save() throws {
        guard let cached, dirty else { return }
        var directory = file.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var options = URLResourceValues()
        options.isExcludedFromBackup = true
        try directory.setResourceValues(options)
        try JSONEncoder().encode(cached).write(to: file, options: [.atomic, .completeFileProtection])
        dirty = false
    }

    func clear() {
        cached = nil
        dirty = false
        try? FileManager.default.removeItem(at: file)
    }
}

extension NativeOperations {
    func destinations(type: String) -> [(id: String, name: String)] {
        guard type.hasPrefix("calendar.event.") || type.hasPrefix("reminder.") else { return [] }
        return store.calendars(for: type.hasPrefix("calendar.") ? .event : .reminder)
            .filter(\.allowsContentModifications)
            .map { ($0.calendarIdentifier, $0.title) }
    }

    func performCalendar(_ type: String, _ p: OperationFields, preview: Bool) async throws -> JSONValue? {
        switch type {
        case "calendar.list", "reminders.lists":
            return .array(store.calendars(for: type == "calendar.list" ? .event : .reminder).map(calendarInfo))
        case "calendar.events.query", "calendar.availability":
            return try queryEvents(p, availability: type == "calendar.availability")
        case "reminders.query": return try await queryReminders(p)
        case "reminders.list.create", "reminders.list.update", "reminders.list.delete":
            return try changeList(type, p, preview: preview)
        default:
            // Neither a failed validation nor a failed save may leave an EKObject with pending
            // edits that a subsequent item in a batch could commit.
            defer { if !preview { store.reset() } }
            if type.hasPrefix("calendar.event.") { return try changeEvent(type, p, preview: preview) }
            return try changeReminder(type, p, preview: preview)
        }
    }

    private func calendarInfo(_ calendar: EKCalendar) -> JSONValue {
        .object(["id": .string(calendar.calendarIdentifier), "title": .string(calendar.title),
                 "writable": .bool(calendar.allowsContentModifications)])
    }

    private func selectedCalendars(_ p: OperationFields, entity: EKEntityType) throws -> [EKCalendar]? {
        let key = entity == .event ? "calendarIds" : "listIds"
        guard p[key] != nil else { return nil }
        let ids = Set(try p.strings(key))
        let matching = store.calendars(for: entity).filter { ids.contains($0.calendarIdentifier) }
        // EventKit can interpret [] as "every calendar". Refuse an invalid subset.
        guard !ids.isEmpty, matching.count == ids.count else { throw NativeOperationError.missing }
        return matching
    }

    private func destination(_ p: OperationFields, entity: EKEntityType, existing: EKCalendar? = nil) throws -> EKCalendar {
        let key = entity == .event ? "calendarId" : "listId"
        let calendar: EKCalendar?
        if p[key] != nil {
            let id = try p.requiredText(key)
            calendar = store.calendars(for: entity).first { $0.calendarIdentifier == id }
        } else {
            calendar = existing ?? (entity == .event ? store.defaultCalendarForNewEvents : store.defaultCalendarForNewReminders())
        }
        guard let calendar else { throw NativeOperationError.missing }
        guard calendar.allowsContentModifications else { throw NativeOperationError.readOnly }
        return calendar
    }

    private func eventID(_ event: EKEvent) throws -> String {
        guard let id = event.eventIdentifier, !id.isEmpty, let start = event.startDate else {
            throw NativeOperationError.missing
        }
        return try NativeEventReferences.shared.reference(systemID: id, start: start)
    }

    private func findEvent(_ reference: String) throws -> EKEvent {
        let entry = try NativeEventReferences.shared.lookup(reference)
        let predicate = store.predicateForEvents(withStart: entry.start.addingTimeInterval(-1),
                                                 end: entry.start.addingTimeInterval(1), calendars: nil)
        let matches = store.events(matching: predicate).filter {
            $0.eventIdentifier == entry.systemID && $0.startDate == entry.start
        }
        guard matches.count == 1, let event = matches.first else { throw NativeOperationError.missing }
        return event
    }

    private func itemInfo(_ item: EKCalendarItem) throws -> OperationFields {
        var values: OperationFields = ["title": .string(item.title ?? "")]
        if let text = item.notes { values["notes"] = .string(text) }
        if let value = item.url { values["url"] = .string(value.absoluteString) }
        if let value = item.location { values["location"] = .string(value) }
        if let zone = item.timeZone { values["timeZone"] = .string(zone.identifier) }
        if let modified = item.lastModifiedDate { values["lastModified"] = .string(ServerDate.string(from: modified)) }
        if let rule = item.recurrenceRules?.first { values["recurrence"] = NativeRules.recurrenceFields(rule) }
        if let alarms = item.alarms { values["alerts"] = .array(alarms.map(NativeRules.alarmFields)) }
        if let event = item as? EKEvent {
            guard let start = event.startDate, let end = event.endDate else { throw NativeOperationError.missing }
            values["id"] = .string(try eventID(event))
            values["start"] = .string(ServerDate.string(from: start))
            values["end"] = .string(ServerDate.string(from: end))
            values["allDay"] = .bool(event.isAllDay)
            values["calendarId"] = .string(event.calendar.calendarIdentifier)
            values["calendarName"] = .string(event.calendar.title)
            if let name = NativeRules.availabilities.first(where: { $0.value == event.availability })?.key {
                values["availability"] = .string(name)
            }
            switch event.status {
            case .confirmed: values["status"] = .string("confirmed")
            case .tentative: values["status"] = .string("tentative")
            case .canceled: values["status"] = .string("cancelled")
            default: values["status"] = .string("none")
            }
            if let point = event.structuredLocation?.geoLocation?.coordinate {
                values["latitude"] = .number(point.latitude)
                values["longitude"] = .number(point.longitude)
            }
            if let names = event.attendees?.compactMap(\.name) {
                values["attendees"] = .array(names.map(JSONValue.string))
            }
            if let organizer = event.organizer?.name { values["organizer"] = .string(organizer) }
        } else if let reminder = item as? EKReminder {
            values["id"] = .string(reminder.calendarItemIdentifier)
            values["listId"] = .string(reminder.calendar.calendarIdentifier)
            values["listName"] = .string(reminder.calendar.title)
            values["completed"] = .bool(reminder.isCompleted)
            values["priority"] = .number(Double(reminder.priority))
            let date = reminder.dueDateComponents ?? reminder.startDateComponents
            values["allDay"] = .bool(date != nil && date?.hour == nil)
            if let start = NativeRules.date(reminder.startDateComponents) { values["start"] = .string(ServerDate.string(from: start)) }
            if let due = NativeRules.date(reminder.dueDateComponents) { values["due"] = .string(ServerDate.string(from: due)) }
            if let end = reminder.completionDate { values["completionDate"] = .string(ServerDate.string(from: end)) }
        }
        return values
    }

    private func queryEvents(_ p: OperationFields, availability: Bool) throws -> JSONValue {
        let start = try p.dateValue("from")
        let end = try p.dateValue("to")
        guard start < end, end.timeIntervalSince(start) <= 4 * 365 * 86400 else { throw NativeOperationError.invalid }
        let calendars = try selectedCalendars(p, entity: .event)
        let predicate = store.predicateForEvents(withStart: start, end: end, calendars: calendars)
        let events = store.events(matching: predicate).filter {
            $0.startDate != nil && $0.endDate != nil && $0.startDate < end && $0.endDate >= start && $0.calendar != nil
        }
        if availability {
            let minMinutes = p["minMinutes"] == nil ? 1 : try p.intValue("minMinutes", range: 1...525600)
            let intervals = events.compactMap { event -> DateInterval? in
                guard event.status != .canceled, event.availability != .free, event.endDate > event.startDate else { return nil }
                return DateInterval(start: event.startDate, end: event.endDate)
            }
            let free = NativeRules.freeIntervals(intervals, in: DateInterval(start: start, end: end),
                                                 minimum: Double(minMinutes) * 60)
            return .array(free.map {
                .object(["start": .string(ServerDate.string(from: $0.start)), "end": .string(ServerDate.string(from: $0.end))])
            })
        }
        let result = try selectItems(events.sorted { $0.startDate < $1.startDate }, p, defaults: ["title", "start", "end", "allDay"])
        try NativeEventReferences.shared.save()
        return result
    }

    private func queryReminders(_ p: OperationFields) async throws -> JSONValue {
        let calendars = try selectedCalendars(p, entity: .reminder)
        let predicate = store.predicateForReminders(in: calendars)
        let fetched: [EKReminder]? = await withCheckedContinuation { continuation in
            store.fetchReminders(matching: predicate) { continuation.resume(returning: $0) }
        }
        guard let reminders = fetched else { throw NativeOperationError.missing }
        let from = p["from"] == nil ? nil : try p.dateValue("from")
        let to = p["to"] == nil ? nil : try p.dateValue("to")
        let selected = reminders.filter { value in
            if value.calendar == nil { return false }
            if let completed = p.boolValue("completed"), completed != value.isCompleted { return false }
            if from == nil && to == nil { return true }
            guard let due = NativeRules.date(value.dueDateComponents) else { return false }
            return due >= (from ?? .distantPast) && due < (to ?? .distantFuture)
        }.sorted {
            (NativeRules.date($0.dueDateComponents) ?? .distantFuture) < (NativeRules.date($1.dueDateComponents) ?? .distantFuture)
        }
        return try selectItems(selected, p, defaults: ["title", "due", "completed"])
    }

    private func selectItems(_ items: [EKCalendarItem], _ p: OperationFields, defaults: [String]) throws -> JSONValue {
        let query = p.textValue("query") ?? ""
        let fields = Set(p["fields"] == nil ? defaults : try p.strings("fields"))
        let limit = p["limit"] == nil ? 50 : try p.intValue("limit", range: 1...100)
        return .array(try items.lazy.filter { item in
            query.isEmpty || [item.title, item.location, item.notes].compactMap { $0 }.contains { $0.localizedCaseInsensitiveContains(query) }
        }.prefix(limit).map { try self.itemInfo($0).select(fields: fields) })
    }

    private func changeList(_ type: String, _ p: OperationFields, preview: Bool) throws -> JSONValue? {
        let list: EKCalendar
        defer { if !preview { store.reset() } }
        if type == "reminders.list.create" {
            if preview { return nil }
            guard let source = store.defaultCalendarForNewReminders()?.source else { throw NativeOperationError.missing }
            list = EKCalendar(for: .reminder, eventStore: store)
            list.source = source
        } else {
            let id = try p.requiredText("id")
            guard let value = store.calendars(for: .reminder).first(where: { $0.calendarIdentifier == id }) else {
                throw NativeOperationError.missing
            }
            guard !value.isImmutable, value.allowsContentModifications else { throw NativeOperationError.readOnly }
            list = value
            let info = calendarInfo(value)
            try verifyTarget(info, type: type, id: id, preview: preview)
            if preview { return info }
            if type == "reminders.list.delete" {
                try store.removeCalendar(list, commit: true)
                return .object(["id": .string(id)])
            }
        }
        list.title = try p.requiredText("title")
        try store.saveCalendar(list, commit: true)
        return .object(["id": .string(list.calendarIdentifier)])
    }

    private func changeEvent(_ type: String, _ p: OperationFields, preview: Bool) throws -> JSONValue? {
        let event: EKEvent
        let span: EKSpan = p.textValue("scope") == "future" ? .futureEvents : .thisEvent
        if type == "calendar.event.create" {
            let calendar = try destination(p, entity: .event)
            if preview { return .object(["calendarName": .string(calendar.title), "calendarId": .string(calendar.calendarIdentifier)]) }
            event = EKEvent(eventStore: store)
            event.calendar = calendar
        } else {
            let id = try p.requiredText("id")
            event = try findEvent(id)
            guard event.calendar?.allowsContentModifications == true else { throw NativeOperationError.readOnly }
            let original = JSONValue.object(try itemInfo(event))
            try verifyTarget(original, type: type, id: id, preview: preview)
            if preview { return original }
            if type == "calendar.event.delete" {
                try store.remove(event, span: span)
                return .object(["id": .string(id)])
            }
            if p["calendarId"] != nil { event.calendar = try destination(p, entity: .event) }
        }
        if p["allDay"] != nil { event.isAllDay = p.boolValue("allDay") == true }
        if p["start"] != nil { event.startDate = try p.dateValue("start") }
        if p["end"] != nil { event.endDate = try p.dateValue("end") }
        guard let start = event.startDate, let end = event.endDate, end > start else { throw NativeOperationError.invalid }
        if let value = p.textValue("availability") {
            guard let availability = NativeRules.availabilities[value] else { throw NativeOperationError.invalid }
            event.availability = availability
        }
        try NativeRules.apply(p, to: event)
        try store.save(event, span: span)
        // An IO error after a successful EventKit commit must not prompt a
        // caller to repeat the write. A fresh query can recover a reference.
        do {
            let id = try eventID(event)
            try NativeEventReferences.shared.save()
            return savedItem(id, item: event, input: p)
        } catch { return .object(["warning": .string("reference_unavailable")]) }
    }

    private func changeReminder(_ type: String, _ p: OperationFields, preview: Bool) throws -> JSONValue? {
        let reminder: EKReminder
        if type == "reminder.create" {
            let list = try destination(p, entity: .reminder)
            if preview { return .object(["listName": .string(list.title), "listId": .string(list.calendarIdentifier)]) }
            reminder = EKReminder(eventStore: store)
            reminder.calendar = list
        } else {
            let id = try p.requiredText("id")
            guard let value = store.calendarItem(withIdentifier: id) as? EKReminder else { throw NativeOperationError.missing }
            guard value.calendar?.allowsContentModifications == true else { throw NativeOperationError.readOnly }
            reminder = value
            let original = JSONValue.object(try itemInfo(value))
            try verifyTarget(original, type: type, id: id, preview: preview)
            if preview { return original }
            if type == "reminder.delete" {
                try store.remove(value, commit: true)
                return .object(["id": .string(id)])
            }
            if type == "reminder.complete" {
                value.isCompleted = p.boolValue("completed") ?? true
                try store.save(value, commit: true)
                return .object(["id": .string(id), "completed": .bool(value.isCompleted)])
            }
            if p["listId"] != nil { reminder.calendar = try destination(p, entity: .reminder) }
        }
        try NativeRules.apply(p, to: reminder)
        if p["priority"] != nil { reminder.priority = try p.intValue("priority", range: 0...9) }
        if ["start", "due", "timeZone", "allDay"].contains(where: { p[$0] != nil }) {
            let zone = reminder.timeZone ?? reminder.dueDateComponents?.timeZone ?? reminder.startDateComponents?.timeZone
            func components(_ key: String, existing: DateComponents?) throws -> DateComponents? {
                if p[key] == .null { return nil }
                if p[key] == nil && p["allDay"] == nil && p["timeZone"] == nil { return existing }
                let date = p[key] == nil ? NativeRules.date(existing) : try p.dateValue(key)
                let allDay = p.boolValue("allDay") ?? (existing != nil && existing?.hour == nil)
                return date.map { NativeRules.components($0, allDay: allDay, zone: zone) }
            }
            let due = try components("due", existing: reminder.dueDateComponents)
            // EventKit requires a start date on iOS when a due date is supplied.
            reminder.startDateComponents = try components("start", existing: reminder.startDateComponents) ?? due
            reminder.dueDateComponents = due
        }
        guard !reminder.hasRecurrenceRules || reminder.dueDateComponents != nil else { throw NativeOperationError.invalid }
        try store.save(reminder, commit: true)
        return savedItem(reminder.calendarItemIdentifier, item: reminder, input: p)
    }

    private func savedItem(_ id: String, item: EKCalendarItem, input: OperationFields) -> JSONValue {
        var result: OperationFields = ["id": .string(id)]
        if case let .array(expected) = input["alerts"], (item.alarms?.count ?? 0) != expected.count {
            result["warning"] = .string("alert_count_changed")
            result["savedAlertCount"] = .number(Double(item.alarms?.count ?? 0))
        }
        return .object(result)
    }
}
