#if canImport(AlarmKit)
import ActivityKit
import AlarmKit
import Foundation
import OrbiPinCore
import SwiftUI

@available(iOS 26, *)
struct ManagedClock: Identifiable {
    let alarm: Alarm
    let fields: OperationFields

    var id: UUID { alarm.id }
    var isTimer: Bool { alarm.schedule == nil }
    var title: String { fields.textValue("title") ?? nativeString(isTimer ? "timer" : "alarm") }
}

@available(iOS 26, *)
extension NativeOperations {
    func authorizeAlarms() async throws -> Bool {
        try await AlarmManager.shared.requestAuthorization() == .authorized
    }

    // Reading the clock tab must never bring up a permission prompt.
    func managedClocks() throws -> [ManagedClock] {
        let manager = AlarmManager.shared
        guard manager.authorizationState == .authorized else { throw NativeOperationError.permissions }
        let alarms = try manager.alarms
        let titles = labels(for: alarms)
        return alarms.map { ManagedClock(alarm: $0, fields: record($0, labels: titles)) }
    }

    func changeClock(_ clock: ManagedClock, type: String, changes: OperationFields) async throws {
        guard AlarmManager.shared.authorizationState == .authorized else { throw NativeOperationError.permissions }
        let id = clock.id.uuidString
        var params = changes
        params["id"] = .string(id)
        // Match the exact record the person saw, even if another client changed it while editing.
        try verifyTarget(.object(clock.fields), type: type, id: id, preview: true)
        _ = try await performClock(type, params, preview: false)
    }

    // AlarmKit returns state and schedule but not the display title. Keep only
    // local labels for currently scheduled IDs, using a protected non-backup file.
    private var titleFile: URL {
        URL.applicationSupportDirectory.appendingPathComponent("active-alarm-labels.json")
    }

    private func labels(for alarms: [Alarm]) -> [String: String] {
        guard let data = try? Data(contentsOf: titleFile),
              let saved = try? JSONDecoder().decode([String: String].self, from: data) else { return [:] }
        let active = Set(alarms.map { $0.id.uuidString })
        let current = saved.filter { active.contains($0.key) }
        if current.count != saved.count { writeLabels(current) }
        return current
    }

    private func writeLabels(_ titles: [String: String]) {
        var file = titleFile
        try? FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        guard let data = try? JSONEncoder().encode(titles) else { return }
        try? data.write(to: file, options: [.atomic, .completeFileProtection])
        var options = URLResourceValues()
        options.isExcludedFromBackup = true
        try? file.setResourceValues(options)
    }

    static var weekdays: [Locale.Weekday] {
        [.sunday, .monday, .tuesday, .wednesday, .thursday, .friday, .saturday]
    }

    static func schedule(_ p: OperationFields, now: Date = Date()) throws -> Alarm.Schedule {
        if p["at"] != nil {
            let date = try p.dateValue("at")
            guard date > now, p["time"] == nil, p["weekdays"] == nil else { throw NativeOperationError.invalid }
            return .fixed(date)
        }
        let text = try p.requiredText("time")
        let parts = text.split(separator: ":", omittingEmptySubsequences: false)
        guard parts.count == 2, parts.allSatisfy({ $0.count == 2 && $0.allSatisfy(\.isNumber) }),
              let hour = Int(parts[0]), let minute = Int(parts[1]), hour < 24, minute < 60 else {
            throw NativeOperationError.invalid
        }
        let repeatDays = try NativeRules.integers(p, "weekdays", range: 1...7)?.map { weekdays[$0 - 1] }
        return .relative(.init(time: .init(hour: hour, minute: minute),
                               repeats: repeatDays.map { .weekly($0) } ?? .never))
    }

    private func record(_ alarm: Alarm, labels: [String: String]) -> OperationFields {
        let id = alarm.id.uuidString
        var result: OperationFields = [
            "id": .string(id), "title": .string(labels[id] ?? nativeString(alarm.schedule == nil ? "timer" : "alarm"))
        ]
        switch alarm.state {
        case .scheduled: result["state"] = .string("scheduled")
        case .countdown: result["state"] = .string("countdown")
        case .paused: result["state"] = .string("paused")
        case .alerting: result["state"] = .string("alerting")
        @unknown default: result["state"] = .string("unknown")
        }
        switch alarm.schedule {
        case .fixed(let date): result["at"] = .string(ServerDate.string(from: date))
        case .relative(let relative):
            result["time"] = .string(String(format: "%02d:%02d", relative.time.hour, relative.time.minute))
            if case let .weekly(days) = relative.repeats {
                result["weekdays"] = .array(days.compactMap { day in
                    Self.weekdays.firstIndex(of: day).map { .number(Double($0 + 1)) }
                })
            }
        case nil:
            if let duration = alarm.countdownDuration?.preAlert { result["durationSeconds"] = .number(duration) }
        @unknown default: break
        }
        if let snooze = alarm.countdownDuration?.postAlert {
            result["snoozeMinutes"] = .number(snooze / 60)
        }
        return result
    }

    private func scheduleClock(_ p: OperationFields, timer: Bool, replacing: UUID?) async throws -> JSONValue {
        let title = timer ? (p.textValue("title") ?? nativeString("timer")) : try p.requiredText("title")
        guard !title.isEmpty && title.utf8.count <= 512 else { throw NativeOperationError.invalid }
        let duration = timer ? try p.intValue("durationSeconds", range: 1...31_536_000) : nil
        let snooze = p["snoozeMinutes"] != nil ? try p.intValue("snoozeMinutes", range: 0...1440) : 0
        let schedule = timer ? nil : try Self.schedule(p)
        let id = UUID()
        let metadata = OrbiPinAlarmMetadata(title: title, isTimer: timer)
        let presentation = Self.presentation(title: title, snooze: snooze > 0, timer: timer)
        let config = AlarmManager.AlarmConfiguration(
            countdownDuration: timer || snooze > 0
                ? .init(preAlert: duration.map { Double($0) }, postAlert: snooze > 0 ? Double(snooze) * 60 : nil) : nil,
            schedule: schedule,
            attributes: AlarmAttributes(presentation: presentation, metadata: metadata, tintColor: .green)
        )
        let manager = AlarmManager.shared
        var current = labels(for: try manager.alarms)
        let created = try await manager.schedule(id: id, configuration: config)
        current[created.id.uuidString] = title
        // No in-place update API. Keep the previous alarm intact if scheduling
        // fails, and compensate if removal of the original fails.
        if let replacing {
            do {
                try manager.cancel(id: replacing)
                current[replacing.uuidString] = nil
            } catch {
                do { try manager.cancel(id: created.id) }
                catch {
                    writeLabels(current)
                    throw NativeOperationError.reschedule
                }
                throw NativeOperationError.invalidState
            }
        }
        writeLabels(current)
        return .object(["id": .string(created.id.uuidString)])
    }

    private static func presentation(title: String, snooze: Bool, timer: Bool) -> AlarmPresentation {
        func button(_ key: String, _ icon: String) -> AlarmButton {
            AlarmButton(text: "\(nativeString(key))", textColor: .white, systemImageName: icon)
        }
        let label: LocalizedStringResource = "\(title)"
        let secondary = snooze ? button("snooze", "zzz") : nil
        let behavior: AlarmPresentation.Alert.SecondaryButtonBehavior? = snooze ? .countdown : nil
        let alert: AlarmPresentation.Alert
        if #available(iOS 26.1, *) {
            alert = .init(title: label, secondaryButton: secondary, secondaryButtonBehavior: behavior)
        } else {
            alert = .init(title: label, stopButton: button("stop", "stop.fill"),
                          secondaryButton: secondary, secondaryButtonBehavior: behavior)
        }
        let countdown: AlarmPresentation.Countdown? = timer || snooze
            ? .init(title: label, pauseButton: timer ? button("pause", "pause.fill") : nil) : nil
        return AlarmPresentation(alert: alert, countdown: countdown, paused: timer
            ? .init(title: label, resumeButton: button("resume", "play.fill")) : nil)
    }

    func performClock(_ type: String, _ p: OperationFields, preview: Bool) async throws -> JSONValue? {
        let timer = type.hasPrefix("timer")
        switch type {
        case "alarm.create", "timer.start":
            if preview { return nil }
            return try await scheduleClock(p, timer: timer, replacing: nil)
        default: break
        }
        let manager = AlarmManager.shared
        let all = try manager.alarms
        let titles = labels(for: all)
        let alarms = all.filter { ($0.schedule == nil) == timer }
        if Self.isRead(type) {
            return .array(alarms.map { .object(record($0, labels: titles)) })
        }
        let raw = try p.requiredText("id")
        guard let id = UUID(uuidString: raw), let alarm = alarms.first(where: { $0.id == id }) else {
            throw NativeOperationError.missing
        }
        let old = record(alarm, labels: titles)
        try verifyTarget(.object(old), type: type, id: raw, preview: preview)
        if preview { return .object(old) }
        switch type {
        case "timer.cancel", "alarm.cancel":
            try manager.cancel(id: id)
            var updated = titles
            updated[id.uuidString] = nil
            writeLabels(updated)
        case "timer.pause" where alarm.state == .countdown: try manager.pause(id: id)
        case "timer.resume" where alarm.state == .paused: try manager.resume(id: id)
        case "alarm.snooze" where alarm.state == .alerting && alarm.countdownDuration?.postAlert != nil:
            try manager.countdown(id: id)
        case "alarm.stop", "timer.stop":
            guard alarm.state == .alerting else { throw NativeOperationError.invalidState }
            try manager.stop(id: id)
        case "alarm.update" where alarm.state == .scheduled:
            var changes = old.merging(p) { _, value in value }
            if p["at"] != nil { changes["time"] = nil; changes["weekdays"] = nil }
            if p["time"] != nil { changes["at"] = nil }
            return try await scheduleClock(changes, timer: false, replacing: id)
        default: throw NativeOperationError.invalidState
        }
        return .object(["id": .string(id.uuidString)])
    }
}
#endif
