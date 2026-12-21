import CoreLocation
import EventKit
import Foundation
import OrbiPinCore

// EventKit raises Obj-C exceptions for some invalid recurrence parameters.
// Check them on the device before constructing Foundation/EventKit objects.
enum NativeRules {
    static let frequencies: [String: EKRecurrenceFrequency] = [
        "daily": .daily, "weekly": .weekly, "monthly": .monthly, "yearly": .yearly
    ]
    static let availabilities: [String: EKEventAvailability] = [
        "busy": .busy, "free": .free, "tentative": .tentative, "unavailable": .unavailable
    ]

    static func integers(_ fields: OperationFields, _ key: String, range: ClosedRange<Int>) throws -> [Int]? {
        guard fields[key] != nil else { return nil }
        let values = try fields.arrayValue(key).map { value -> Int in
            guard case let .number(n) = value, let number = Int(exactly: n), number != 0,
                  range.contains(number) else { throw NativeOperationError.invalid }
            return number
        }
        guard Set(values).count == values.count else { throw NativeOperationError.invalid }
        return values.isEmpty ? nil : values
    }

    static func recurrence(_ object: JSONValue) throws -> EKRecurrenceRule {
        guard case let .object(fields) = object,
              let frequency = frequencies[try fields.requiredText("frequency")],
              fields["count"] == nil || fields["until"] == nil else { throw NativeOperationError.invalid }
        let interval = fields["interval"] == nil ? 1 : try fields.intValue("interval", range: 1...9999)
        let end: EKRecurrenceEnd?
        if fields["count"] != nil {
            end = EKRecurrenceEnd(occurrenceCount: try fields.intValue("count", range: 1...1_000_000))
        } else if fields["until"] != nil {
            end = EKRecurrenceEnd(end: try fields.dateValue("until"))
        } else { end = nil }
        let weekdays = try integers(fields, "weekdays", range: 1...7)?.map { day -> EKRecurrenceDayOfWeek in
            guard let v = EKWeekday(rawValue: day) else { throw NativeOperationError.invalid }
            return EKRecurrenceDayOfWeek(v)
        }
        func numbers(_ key: String, _ range: ClosedRange<Int>) throws -> [NSNumber]? {
            try integers(fields, key, range: range)?.map { NSNumber(value: $0) }
        }
        let days = try numbers("monthDays", -31...31)
        let months = try numbers("months", 1...12)
        let weeks = try numbers("weeksOfYear", -53...53)
        let yearDays = try numbers("daysOfYear", -366...366)
        let positions = try numbers("setPositions", -366...366)
        guard weekdays == nil || frequency != .daily, days == nil || frequency == .monthly,
              (months == nil && weeks == nil && yearDays == nil) || frequency == .yearly,
              positions == nil || weekdays != nil || days != nil || months != nil || weeks != nil || yearDays != nil
        else { throw NativeOperationError.invalid }
        return EKRecurrenceRule(recurrenceWith: frequency, interval: interval, daysOfTheWeek: weekdays,
                                daysOfTheMonth: days, monthsOfTheYear: months, weeksOfTheYear: weeks,
                                daysOfTheYear: yearDays, setPositions: positions, end: end)
    }

    static func recurrenceFields(_ rule: EKRecurrenceRule) -> JSONValue {
        var result: OperationFields = [
            "frequency": .string(frequencies.first { $0.value == rule.frequency }?.key ?? "unknown"),
            "interval": .number(Double(rule.interval))
        ]
        if let days = rule.daysOfTheWeek {
            result["weekdays"] = .array(days.map { .number(Double($0.dayOfTheWeek.rawValue)) })
            if days.contains(where: { $0.weekNumber != 0 }) {
                result["weekNumbers"] = .array(days.map { .number(Double($0.weekNumber)) })
            }
        }
        for (key, values) in [("monthDays", rule.daysOfTheMonth), ("months", rule.monthsOfTheYear),
                              ("weeksOfYear", rule.weeksOfTheYear), ("daysOfYear", rule.daysOfTheYear),
                              ("setPositions", rule.setPositions)] {
            if let values { result[key] = .array(values.map { .number($0.doubleValue) }) }
        }
        if let end = rule.recurrenceEnd {
            if let until = end.endDate { result["until"] = .string(ServerDate.string(from: until)) }
            else { result["count"] = .number(Double(end.occurrenceCount)) }
        }
        return .object(result)
    }

    static func location(_ fields: OperationFields, title: String) throws -> EKStructuredLocation {
        guard let lat = fields.numericValue("latitude"), let lng = fields.numericValue("longitude"),
              (-90...90).contains(lat), (-180...180).contains(lng) else { throw NativeOperationError.invalid }
        let location = EKStructuredLocation(title: title)
        location.geoLocation = CLLocation(latitude: lat, longitude: lng)
        if let radius = fields.numericValue("radius") {
            guard radius > 0 else { throw NativeOperationError.invalid }
            location.radius = radius
        }
        return location
    }

    static func alarm(_ object: JSONValue) throws -> EKAlarm {
        guard case let .object(fields) = object,
              ["offsetMinutes", "at", "proximity"].filter({ fields[$0] != nil }).count == 1 else {
            throw NativeOperationError.invalid
        }
        if fields["offsetMinutes"] != nil {
            let minutes = try fields.intValue("offsetMinutes", range: -5_256_000...0)
            return EKAlarm(relativeOffset: Double(minutes) * 60)
        }
        if fields["at"] != nil { return EKAlarm(absoluteDate: try fields.dateValue("at")) }
        let alarm = EKAlarm()
        switch fields.textValue("proximity") {
        case "enter": alarm.proximity = .enter
        case "leave": alarm.proximity = .leave
        default: throw NativeOperationError.invalid
        }
        alarm.structuredLocation = try location(fields, title: fields.textValue("title") ?? "")
        return alarm
    }

    static func alarmFields(_ alarm: EKAlarm) -> JSONValue {
        if alarm.proximity != .none, let location = alarm.structuredLocation {
            var fields: OperationFields = [
                "title": .string(location.title ?? ""), "radius": .number(location.radius),
                "proximity": .string(alarm.proximity == .enter ? "enter" : "leave")
            ]
            if let coordinate = location.geoLocation?.coordinate {
                fields["latitude"] = .number(coordinate.latitude)
                fields["longitude"] = .number(coordinate.longitude)
            }
            return .object(fields)
        }
        if let date = alarm.absoluteDate { return .object(["at": .string(ServerDate.string(from: date))]) }
        return .object(["offsetMinutes": .number(alarm.relativeOffset / 60)])
    }

    static func apply(_ p: OperationFields, to item: EKCalendarItem) throws {
        if p["title"] != nil { item.title = try p.requiredText("title") }
        if p["notes"] != nil { item.notes = p.textValue("notes") }
        if p["timeZone"] != nil {
            if let id = p.textValue("timeZone") {
                guard let zone = TimeZone(identifier: id) else { throw NativeOperationError.invalid }
                item.timeZone = zone
            } else { item.timeZone = nil }
        }
        if p["location"] != nil { item.location = p.textValue("location") }
        if let event = item as? EKEvent, p["latitude"] != nil || p["longitude"] != nil {
            event.structuredLocation = try location(p, title: event.location ?? "")
        }
        if p["url"] != nil {
            if let text = p.textValue("url"), !text.isEmpty {
                guard let url = URL(string: text), let scheme = url.scheme?.lowercased(),
                      ["https", "http"].contains(scheme), url.host != nil else { throw NativeOperationError.invalid }
                item.url = url
            } else { item.url = nil }
        }
        if let recurrence = p["recurrence"] {
            item.recurrenceRules = recurrence == .null ? nil : [try self.recurrence(recurrence)]
        }
        if p["alerts"] != nil { item.alarms = try p.arrayValue("alerts").map(alarm) }
    }

    static func components(_ date: Date, allDay: Bool, zone: TimeZone?) -> DateComponents {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = zone ?? .current
        let components: Set<Calendar.Component> = allDay
            ? [.year, .month, .day] : [.year, .month, .day, .hour, .minute, .second]
        var result = cal.dateComponents(components, from: date)
        result.calendar = cal
        result.timeZone = zone
        return result
    }

    static func date(_ components: DateComponents?) -> Date? {
        guard let components else { return nil }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = components.timeZone ?? .current
        return calendar.date(from: components)
    }

    static func freeIntervals(_ busy: [DateInterval], in range: DateInterval, minimum: TimeInterval) -> [DateInterval] {
        var cursor = range.start
        var gaps: [DateInterval] = []
        func append(before end: Date) {
            if end > cursor && end.timeIntervalSince(cursor) >= minimum {
                gaps.append(DateInterval(start: cursor, end: end))
            }
        }
        for event in busy.sorted(by: { $0.start < $1.start }) {
            if event.start >= range.end { break }
            if event.end <= cursor { continue }
            append(before: event.start)
            cursor = max(cursor, event.end)
        }
        append(before: range.end)
        return gaps
    }
}
