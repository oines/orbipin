import OrbiPinCore
import SwiftUI

struct RequestValues: View {
    let values: DeviceRequest.Parameters

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(values.keys.sorted(), id: \.self) { key in
                if let text = values.describe(key) {
                    LabeledContent(RequestSummary.label(key)) {
                        Text(verbatim: text).textSelection(.enabled)
                    }
                }
            }
        }.font(.subheadline)
    }
}

struct RequestParameterView: View {
    let request: DeviceRequest
    @Binding var input: DeviceRequest.Parameters
    let original: DeviceRequest.Parameters
    let destinations: [(id: String, name: String)]

    private var entry: DeviceRequest.Parameters { original.merging(input) { _, new in new } }
    private var isEvent: Bool { request.type.hasPrefix("calendar.event.") }
    private var destinationKey: String { isEvent ? "calendarId" : "listId" }
    private var isReminder: Bool { request.type.hasPrefix("reminder.") }
    private var zone: TimeZone { entry.textValue("timeZone").flatMap(TimeZone.init(identifier:)) ?? .current }

    private func string(_ key: String) -> Binding<String> {
        Binding(get: { entry.textValue(key) ?? "" }, set: { input[key] = .string($0) })
    }

    private func date(_ key: String) -> Binding<Date> {
        Binding(get: { entry.textValue(key).flatMap(ServerDate.parse) ?? .now }, set: { date in
            if key == "start", isEvent, let end = entry.textValue("end").flatMap(ServerDate.parse),
               let previous = entry.textValue("start").flatMap(ServerDate.parse), date >= end {
                input["end"] = .string(ServerDate.string(from: date.addingTimeInterval(end.timeIntervalSince(previous))))
            }
            input[key] = .string(ServerDate.string(from: date))
        })
    }

    private var time: Binding<Date> {
        Binding(get: {
            let parts = entry.textValue("time")?.split(separator: ":").compactMap { Int($0) } ?? []
            guard parts.count == 2 else { return .now }
            return Calendar.current.date(bySettingHour: parts[0], minute: parts[1], second: 0, of: Date()) ?? Date()
        }, set: { date in
            let calendar = Calendar.current
            input["time"] = .string(String(format: "%02d:%02d", calendar.component(.hour, from: date),
                                            calendar.component(.minute, from: date)))
        })
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 13) {
            if input["id"] != nil {
                VStack(alignment: .leading, spacing: 5) {
                    if let old = original.textValue("title") { Text(old).font(.headline) }
                    if !original.scheduleText.isEmpty {
                        Text(original.scheduleText).foregroundStyle(.secondary).font(.subheadline)
                    }
                    if let state = original.describe("state") {
                        Text(state).font(.subheadline).foregroundStyle(.secondary)
                    }
                }
                if request.isEditor { Divider() }
            }
            if request.isEditor {
                TextField(requestText("field.title"), text: string("title"), axis: .vertical)
                    .font(.headline).textFieldStyle(.roundedBorder)
                if isEvent || isReminder { calendarFields }
                if request.isClock { clockFields }
            }
            if isEvent && input["id"] != nil && (original["recurrence"] != nil || input["scope"] != nil) {
                Picker(requestText("field.scope"), selection: Binding(
                    get: { input.textValue("scope") ?? "this" },
                    set: { input["scope"] = .string($0) }
                )) {
                    Text(requestText("this")).tag("this")
                    Text(requestText("future")).tag("future")
                }.pickerStyle(.segmented)
            }
            if request.type == "reminder.complete" {
                Toggle(requestText("field.completed"), isOn: Binding(
                    get: { input.boolValue("completed") ?? true },
                    set: { input["completed"] = .bool($0) }
                ))
            }
            if !extra.isEmpty { RequestValues(values: extra) }
        }
        .padding(14)
        .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
    }

    private var extra: DeviceRequest.Parameters {
        var covered = ["id", "title", "calendarId", "listId", "start", "end", "at", "time", "due",
                       "durationSeconds", "scope", "completed", "allDay", "location", "notes", "priority"]
        if !request.isEditor { covered = ["id", "scope", "completed"] }
        return input.filter { !covered.contains($0.key) }
    }

    @ViewBuilder private var calendarFields: some View {
        if !destinations.isEmpty {
            LabeledContent(RequestSummary.label(destinationKey)) {
                Picker(RequestSummary.label(destinationKey), selection: string(destinationKey)) {
                    ForEach(destinations, id: \.id) { destination in
                        Text(destination.name).tag(destination.id)
                    }
                }
                .labelsHidden()
            }
        }
        if isEvent || entry["due"] != nil || entry["start"] != nil {
            Toggle(requestText("field.allDay"), isOn: Binding(
                get: { entry.boolValue("allDay") == true },
                set: { input["allDay"] = .bool($0) }
            ))
        }
        ForEach(["start", "end", "due"], id: \.self) { key in
            if entry.textValue(key).flatMap(ServerDate.parse) != nil {
                DatePicker(RequestSummary.label(key), selection: date(key),
                           displayedComponents: entry.boolValue("allDay") == true ? [.date] : [.date, .hourAndMinute])
                    .environment(\.timeZone, zone)
            } else if input[key] == .null {
                LabeledContent(RequestSummary.label(key), value: requestText("clear"))
            }
        }
        if isReminder {
            if entry["due"] == nil {
                Button(requestText("addDue")) {
                    input["due"] = .string(ServerDate.string(from: .now.addingTimeInterval(3600)))
                }
            }
            Stepper(value: Binding(get: { Int(exactly: entry.numericValue("priority") ?? 0) ?? 0 },
                                   set: { input["priority"] = .number(Double($0)) }), in: 0...9) {
                LabeledContent(requestText("field.priority"), value: entry.describe("priority") ?? "0")
            }
        }
        if input["location"] != nil || original["location"] != nil {
            TextField(requestText("field.location"), text: string("location"), axis: .vertical)
                .textFieldStyle(.roundedBorder)
        }
        if input["notes"] != nil || original["notes"] != nil {
            TextField(requestText("field.notes"), text: string("notes"), axis: .vertical)
                .textFieldStyle(.roundedBorder)
        }
    }

    @ViewBuilder private var clockFields: some View {
        if request.type == "timer.start" {
            let duration = Int(exactly: input.numericValue("durationSeconds") ?? 0) ?? 0
            Stepper(value: Binding(get: { duration }, set: { input["durationSeconds"] = .number(Double($0)) }),
                    in: 1...31_536_000, step: duration < 60 ? 1 : 60) {
                LabeledContent(requestText("field.durationSeconds"), value: RequestSummary.duration(Double(duration)))
            }
        } else if input["time"] != nil || (input["at"] == nil && original["time"] != nil) {
            DatePicker(requestText("field.time"), selection: time, displayedComponents: .hourAndMinute)
        } else {
            DatePicker(requestText("field.at"), selection: date("at"))
        }
    }
}
