#if canImport(AlarmKit)
import AlarmKit
import OrbiPinCore
import SwiftUI

private func clockText(_ key: String.LocalizationValue) -> String {
    String(localized: key, table: "Clocks")
}

@available(iOS 26, *)
struct ClockLibrary: View {
    @Environment(\.scenePhase) private var phase
    @State private var operations = NativeOperations()
    @State private var access = AlarmManager.shared.authorizationState
    @State private var clocks: [ManagedClock] = []
    @State private var editing: ManagedClock?
    @State private var cancelling: ManagedClock?
    @State private var busy = false
    @State private var loadFailed = false
    @State private var problem: String?

    var body: some View {
        Group {
            if access != .authorized {
                ContentUnavailableView {
                    Label(clockText("access"), systemImage: "alarm")
                } description: {
                    Text(clockText(access == .notDetermined ? "request" : "denied"))
                } actions: {
                    if access == .notDetermined {
                        Button(clockText("allow")) { requestAccess() }.buttonStyle(.borderedProminent)
                    } else if let url = URL(string: UIApplication.openSettingsURLString) {
                        Link(clockText("settings"), destination: url)
                    }
                }
            } else if loadFailed {
                ContentUnavailableView {
                    Label(clockText("unavailable"), systemImage: "exclamationmark.triangle")
                } actions: {
                    Button("common.refresh", action: refresh)
                }
            } else {
                List {
                    Section(clockText("alarms")) {
                        entries(timer: false)
                    }
                    Section {
                        entries(timer: true)
                    } header: {
                        Text(clockText("timers"))
                    } footer: {
                        Text(clockText("scope"))
                    }
                }
                .refreshable { refresh() }
            }
        }
        .disabled(busy)
        .navigationTitle(clockText("title"))
        .navigationBarTitleDisplayMode(.inline)
        .task(id: phase) {
            guard phase == .active else { return }
            refresh()
            for await _ in AlarmManager.shared.authorizationUpdates {
                guard !Task.isCancelled else { return }
                refresh()
            }
        }
        .task(id: phase == .active && access == .authorized) {
            guard phase == .active, access == .authorized else { return }
            for await _ in AlarmManager.shared.alarmUpdates {
                guard !Task.isCancelled else { return }
                refresh()
            }
        }
        .sheet(item: $editing, onDismiss: refresh) { item in
            ClockEditor(clock: item) { operation, changes in
                try await operations.changeClock(item, type: operation, changes: changes)
            }
        }
        .confirmationDialog(clockText(cancelling?.isTimer == true ? "timer.confirm" : "alarm.confirm"),
                            isPresented: Binding(get: { cancelling != nil }, set: { if !$0 { cancelling = nil } }),
                            titleVisibility: .visible, presenting: cancelling) { item in
            Button(item.cancelLabel, role: .destructive) { act(item, item.cancelAction) }
            Button("common.cancel", role: .cancel) {}
        } message: { item in
            Text(verbatim: RequestSummary.list([item.title, item.fields.scheduleText]))
        }
        .managementError($problem)
    }

    @ViewBuilder private func entries(timer: Bool) -> some View {
        let items = clocks.filter { $0.isTimer == timer }
        if items.isEmpty {
            Text(clockText(timer ? "timers.empty" : "alarms.empty")).foregroundStyle(.secondary)
        }
        ForEach(items) { item in
            if !timer, item.alarm.state == .scheduled, item.date != nil {
                Button { editing = item } label: {
                    HStack {
                        clockLabel(item)
                        Spacer()
                        Image(systemName: "chevron.forward").font(.footnote.bold()).foregroundStyle(.tertiary)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityHint(clockText("edit"))
                .swipeActions(allowsFullSwipe: false) {
                    Button(item.cancelLabel, role: .destructive) { cancelling = item }
                }
            } else {
                HStack {
                    clockLabel(item)
                    Spacer(minLength: 4)
                    if item.alarm.state == .alerting {
                        if !timer, item.alarm.countdownDuration?.postAlert != nil {
                            control(item, "alarm.snooze", "zzz")
                        }
                        control(item, timer ? "timer.stop" : "alarm.stop", "stop.fill")
                    } else {
                        if timer, item.alarm.state == .paused {
                            control(item, "timer.resume", "play.fill")
                        } else if timer, item.alarm.state == .countdown {
                            control(item, "timer.pause", "pause.fill")
                        }
                        Button(role: .destructive) { cancelling = item } label: {
                            Image(systemName: "xmark").frame(width: 44, height: 44)
                        }
                        .accessibilityLabel(item.cancelLabel)
                    }
                }
                .buttonStyle(.borderless)
            }
        }
    }

    private func clockLabel(_ item: ManagedClock) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            if let date = item.date {
                Text(date, style: .time).font(.largeTitle).monospacedDigit()
                    .environment(\.timeZone, item.timeZone)
            }
            Text(verbatim: item.title)
            let state = item.fields.describe("state")
            if item.isTimer {
                // AlarmKit exposes the original duration, not the remaining time.
                let duration = item.fields.describe("durationSeconds").map { clockText("total \($0)") }
                Text(RequestSummary.list([state, duration])).font(.subheadline).foregroundStyle(.secondary)
            } else {
                let schedule = item.fixedDate?.formatted(date: .abbreviated, time: .omitted) ?? repeatText(item.days)
                Text(RequestSummary.list([schedule, item.alarm.state == .scheduled ? nil : state]))
                    .font(.subheadline).foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 5)
        .accessibilityElement(children: .combine)
    }

    private func control(_ clock: ManagedClock, _ operation: String, _ icon: String) -> some View {
        Button { act(clock, operation) } label: {
            Image(systemName: icon).frame(width: 44, height: 44)
        }
        .accessibilityLabel(requestText(operation))
    }

    private func refresh() {
        access = AlarmManager.shared.authorizationState
        guard access == .authorized else {
            clocks = []
            editing = nil
            cancelling = nil
            return
        }
        do {
            clocks = try operations.managedClocks().sorted {
                if $0.alarm.state != $1.alarm.state {
                    if $0.alarm.state == .alerting { return true }
                    if $1.alarm.state == .alerting { return false }
                }
                return $0.sortTime < $1.sortTime
            }
            loadFailed = false
        } catch {
            clocks = []
            loadFailed = true
        }
    }

    private func requestAccess() {
        guard !busy else { return }
        busy = true
        Task {
            defer { busy = false; refresh() }
            do { _ = try await operations.authorizeAlarms() }
            catch { problem = clockText("unavailable") }
        }
    }

    private func act(_ item: ManagedClock, _ type: String) {
        guard !busy else { return }
        busy = true
        Task {
            defer { busy = false; refresh() }
            do { try await operations.changeClock(item, type: type, changes: [:]) }
            catch { problem = clockError(error) }
        }
    }
}

private func clockError(_ error: Error) -> String {
    (error as? NativeOperationError)?.localizedDescription ?? String(localized: "manage.failed")
}

@available(iOS 26, *)
private extension ManagedClock {
    var cancelAction: String { isTimer ? "timer.cancel" : "alarm.cancel" }
    var cancelLabel: String { isTimer ? requestText("timer.cancel") : clockText("delete") }
    var fixedDate: Date? {
        if case .fixed(let date) = alarm.schedule { return date }
        return nil
    }
    // A relative alarm stores a wall time, not a date. Anchor the picker to a day
    // in GMT so a daylight-saving transition today can't alter the scheduled hour.
    var date: Date? {
        if case .relative(let schedule) = alarm.schedule {
            let time = schedule.time
            return Date(timeIntervalSinceReferenceDate: Double(time.hour * 3600 + time.minute * 60))
        }
        return fixedDate
    }
    var timeZone: TimeZone { fixedDate == nil ? .gmt : .current }
    var sortTime: Int {
        guard let date else { return 0 }
        var calendar = Calendar.current
        calendar.timeZone = timeZone
        return calendar.component(.hour, from: date) * 60 + calendar.component(.minute, from: date)
    }
    var days: Set<Int> {
        Set((try? NativeRules.integers(fields, "weekdays", range: 1...7)) ?? [])
    }
}

private func repeatText(_ days: Set<Int>) -> String {
    if days.isEmpty { return clockText("once") }
    if days.count == 7 { return requestText("daily") }
    if days == [2, 3, 4, 5, 6] { return clockText("weekdays") }
    if days == [1, 7] { return clockText("weekends") }
    return days.sorted().map { Calendar.current.shortWeekdaySymbols[$0 - 1] }.formatted()
}

@available(iOS 26, *)
private struct ClockEditor: View {
    let clock: ManagedClock
    let commit: (String, OperationFields) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var name: String
    @State private var date: Date
    @State private var days: Set<Int>
    @State private var confirmingDelete = false
    @State private var saving = false
    @State private var problem: String?

    init(clock: ManagedClock, commit: @escaping (String, OperationFields) async throws -> Void) {
        self.clock = clock
        self.commit = commit
        _name = State(initialValue: clock.title)
        _date = State(initialValue: clock.date ?? .now)
        _days = State(initialValue: clock.days)
    }

    private var changes: OperationFields {
        var fields = OperationFields()
        if name != clock.title { fields["title"] = .string(name) }
        if date != clock.date {
            if clock.fixedDate != nil {
                fields["at"] = .string(ServerDate.string(from: date))
            } else {
                var calendar = Calendar.current
                calendar.timeZone = clock.timeZone
                fields["time"] = .string(String(format: "%02d:%02d", calendar.component(.hour, from: date),
                                                calendar.component(.minute, from: date)))
            }
        }
        if days != clock.days {
            fields["weekdays"] = .array(days.sorted().map { .number(Double($0)) })
        }
        return fields
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if clock.fixedDate != nil {
                        DatePicker(requestText("field.at"), selection: $date, in: Date.now...)
                    } else {
                        DatePicker(requestText("field.time"), selection: $date, displayedComponents: .hourAndMinute)
                            .environment(\.timeZone, clock.timeZone)
                        NavigationLink {
                            List {
                                ForEach(0..<7, id: \.self) { offset in
                                    let day = (Calendar.current.firstWeekday - 1 + offset) % 7 + 1
                                    Button {
                                        if !days.insert(day).inserted { days.remove(day) }
                                    } label: {
                                        HStack {
                                            Text(Calendar.current.weekdaySymbols[day - 1]).foregroundStyle(.primary)
                                            Spacer()
                                            if days.contains(day) { Image(systemName: "checkmark") }
                                        }
                                    }
                                    .accessibilityAddTraits(days.contains(day) ? .isSelected : [])
                                }
                            }
                            .navigationTitle(requestText("repeat"))
                        } label: {
                            LabeledContent(requestText("repeat"), value: repeatText(days))
                        }
                    }
                    LabeledContent(clockText("label")) {
                        TextField(clockText("label"), text: $name).multilineTextAlignment(.trailing)
                    }
                    if let snooze = clock.fields.describe("snoozeMinutes") {
                        LabeledContent(requestText("field.snoozeMinutes"), value: snooze)
                    }
                }
                Section {
                    Button(clock.cancelLabel, role: .destructive) { confirmingDelete = true }
                        .confirmationDialog(clockText("alarm.confirm"), isPresented: $confirmingDelete,
                                            titleVisibility: .visible) {
                            Button(clock.cancelLabel, role: .destructive) { submit(clock.cancelAction, [:]) }
                            Button("common.cancel", role: .cancel) {}
                        } message: { Text(verbatim: clock.title) }
                }
            }
            .navigationTitle(clockText("edit"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("common.cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("common.save") { submit("alarm.update", changes) }
                        .disabled(changes.isEmpty || name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                                  || name.utf8.count > 512 || (clock.fixedDate != nil && date <= .now))
                }
            }
            .managementError($problem)
        }
        .disabled(saving)
        .interactiveDismissDisabled(saving)
    }

    private func submit(_ operation: String, _ fields: OperationFields) {
        guard !saving else { return }
        saving = true
        Task {
            defer { saving = false }
            do { try await commit(operation, fields); dismiss() }
            catch { problem = clockError(error) }
        }
    }
}
#endif
