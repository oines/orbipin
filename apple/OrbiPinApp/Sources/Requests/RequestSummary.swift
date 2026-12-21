import Foundation
import OrbiPinCore
import SwiftUI

func requestText(_ key: String) -> String {
    NSLocalizedString(key, tableName: "Requests", comment: "")
}

func requestFormat(_ key: String, _ values: CVarArg...) -> String {
    String(format: requestText(key), locale: Locale.current, arguments: values)
}

extension DeviceRequest {
    var isLocation: Bool { type == "location.get" }
    var isQuery: Bool { NativeOperations.isRead(type) }
    var isDestructive: Bool { type.hasSuffix(".delete") || type.hasSuffix(".cancel") }
    var isClock: Bool { type.hasPrefix("alarm") || type.hasPrefix("timer") }
    var isEditor: Bool { type.hasSuffix(".create") || type.hasSuffix(".update") || type == "timer.start" }
    var symbol: String {
        if isLocation { return "location.fill" }
        if isClock { return type.hasPrefix("timer") ? "timer" : "alarm" }
        return type.hasPrefix("calendar") ? "calendar" : "list.bullet.circle"
    }
    var color: Color {
        if isLocation { return .purple }
        if isClock { return .orange }
        return type.hasPrefix("calendar") ? .blue : .teal
    }
    var sourceLabel: String {
        requestFormat(sourceType == "program" ? "fromProgram" : "fromAgent", source)
    }
    var action: String {
        if type == "reminder.complete", params?.boolValue("completed") == false { return requestText("reopen") }
        return requestText(type)
    }
    var headline: String {
        if let items { return batchLabel(items.count) }
        if type == "alarm.create", let params, let time = params.dateText("at") ?? params.textValue("time") {
            return requestFormat("alarmAt", time)
        }
        if type == "timer.start", let seconds = params?.numericValue("durationSeconds") {
            return requestFormat("timerFor", RequestSummary.duration(seconds))
        }
        if let title = params?.textValue("title"), !title.isEmpty { return requestFormat("named", action, title) }
        return action
    }
    func batchLabel(_ count: Int) -> String {
        if type == "calendar.event.create" || type == "reminder.create" || type == "alarm.create" {
            return requestFormat(type + ".count", count)
        }
        return requestFormat("actionCount", action, count)
    }
    var unavailableMessage: String {
        if status == "cancelled" { return requestFormat("cancelled", source) }
        if status == "expired" || status == "pending" && !isPending { return requestText("expired") }
        if status == "executing" { return requestText("unknown") }
        return requestText("unavailable")
    }
}

enum RequestSummary {
    static func duration(_ seconds: Double) -> String {
        let formatter = DateComponentsFormatter()
        formatter.unitsStyle = .short
        formatter.allowedUnits = [.day, .hour, .minute, .second]
        return formatter.string(from: abs(seconds)) ?? seconds.formatted()
    }

    static func list(_ items: [String?]) -> String {
        items.compactMap { $0?.isEmpty == false ? $0 : nil }.joined(separator: " · ")
    }

    static func label(_ field: String) -> String {
        let key = "field." + field
        let result = requestText(key)
        return result == key ? field : result
    }

    static func alert(_ data: JSONValue) -> String {
        guard case .object(let alarm) = data else { return "" }
        if let minutes = alarm.numericValue("offsetMinutes") {
            return minutes == 0 ? requestText("atStart") : requestFormat("before", duration(minutes * 60))
        }
        if let date = alarm.dateText("at") { return date }
        let place = alarm.textValue("title")
        let region = alarm.numericValue("radius").map { requestFormat("meters", $0.formatted()) }
        let coordinate = list([alarm.describe("latitude"), alarm.describe("longitude")])
        return list([requestText(alarm.textValue("proximity") == "leave" ? "leave" : "enter"),
                     place, coordinate, region])
    }

    static func recurrence(_ rule: DeviceRequest.Parameters) -> String {
        let frequency = requestText(rule.textValue("frequency") ?? "repeat")
        let interval = Int(exactly: rule.numericValue("interval") ?? 1) ?? 1
        var summary: [String?] = [interval > 1 ? requestFormat("interval", frequency, interval) : frequency,
                                  rule.describe("weekdays")]
        for key in ["monthDays", "months", "weeksOfYear", "daysOfYear", "setPositions", "weekNumbers"] {
            if let data = rule.describe(key) { summary.append(label(key) + " " + data) }
        }
        if let until = rule.dateText("until") { summary.append(requestFormat("until", until)) }
        if let count = rule.numericValue("count") { summary.append(requestFormat("occurrences", count.formatted())) }
        return list(summary)
    }

    static func describe(_ value: JSONValue, key: String) -> String {
        switch value {
        case .null: return requestText("clear")
        case .bool(let flag): return requestText(flag ? "yes" : "no")
        case .number(let n):
            if key == "durationSeconds" || key == "remainingSeconds" { return duration(n) }
            if key == "snoozeMinutes" || key == "minMinutes" { return duration(n * 60) }
            if key == "latitude" || key == "longitude" { return n.formatted(.number.precision(.fractionLength(5))) }
            return n.formatted()
        case .string(let text):
            if let date = ServerDate.parse(text) { return date.formatted(date: .abbreviated, time: .shortened) }
            if ["availability", "state", "scope", "status"].contains(key) {
                return requestText(["cancelled", "unavailable"].contains(text) ? "value." + text : text)
            }
            return text.isEmpty ? requestText("clear") : text
        case .array(let rows):
            if rows.isEmpty { return requestText("none") }
            return rows.map { element -> String in
                if key == "alerts" { return alert(element) }
                if key == "weekdays", case .number(let n) = element, let i = Int(exactly: n), (1...7).contains(i) {
                    return Calendar.current.shortWeekdaySymbols[i - 1]
                }
                if key == "fields", case .string(let field) = element { return label(field) }
                return describe(element, key: key)
            }.joined(separator: ", ")
        case .object(let fields):
            if key == "recurrence" { return recurrence(fields) }
            return fields.keys.sorted().compactMap { fields.describe($0) }.joined(separator: " · ")
        }
    }
}

extension Dictionary where Key == String, Value == JSONValue {
    func dateText(_ key: String) -> String? {
        guard let date = textValue(key).flatMap(ServerDate.parse) else { return nil }
        return date.formatted(date: .abbreviated, time: boolValue("allDay") == true ? .omitted : .shortened)
    }

    func describe(_ key: String) -> String? {
        self[key].map { RequestSummary.describe($0, key: key) }
    }

    var scheduleText: String {
        var pieces: [String?] = []
        if let from = dateText("start"), let end = dateText("end"),
           let startDate = textValue("start").flatMap(ServerDate.parse),
           let endDate = textValue("end").flatMap(ServerDate.parse) {
            let compact = Calendar.current.isDate(startDate, inSameDayAs: endDate) && boolValue("allDay") != true
            pieces.append(from + " – " + (compact ? endDate.formatted(date: .omitted, time: .shortened) : end))
        } else {
            pieces += [dateText("start"), dateText("due")]
        }
        if boolValue("allDay") == true { pieces.append(requestText("field.allDay")) }
        pieces += [dateText("at"), textValue("time"), describe("weekdays"), describe("durationSeconds"),
                   textValue("calendarName") ?? textValue("listName"), textValue("location"),
                   describe("alerts"), describe("recurrence")]
        return RequestSummary.list(pieces)
    }
}
