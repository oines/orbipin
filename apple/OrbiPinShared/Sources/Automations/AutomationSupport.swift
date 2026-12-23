import OrbiPinCore
import OrbiPinUI
import SwiftUI

func automationText(_ key: String.LocalizationValue) -> String {
    String(localized: key, table: "Automations")
}

func automationDate(_ timestamp: String?) -> String {
    guard let date = timestamp.flatMap(ServerDate.parse) else { return "—" }
    return date.formatted(date: .abbreviated, time: .shortened)
}

enum AutomationFailure {
    static func changed(_ error: Error) -> Bool {
        if case OrbiPinError.server(_, "version_changed", _) = error { return true }
        return false
    }

    static func describe(_ error: Error) -> String {
        if changed(error) { return automationText("error.changed") }
        switch error {
        case OrbiPinError.server(_, "invalid_grant", _):
            return automationText("error.grant")
        case OrbiPinError.server(_, "program_disabled", _):
            return automationText("error.disabled")
        case OrbiPinError.missingCredentials:
            return automationText("error.admin")
        default:
            return ManagementMessage.text(error)
        }
    }
}

/// Only the newest read can update the page. A write invalidates any older
/// in-flight read so a late refresh cannot undo a change on screen.
@MainActor
final class AutomationRequest<Value>: ObservableObject {
    @Published private(set) var value: Value?
    @Published private(set) var loading = false
    @Published private(set) var saving = false
    @Published private(set) var loadError: String?
    @Published var alert: String?
    private var generation = 0

    func load(_ request: () async throws -> Value) async {
        guard !saving else { return }
        generation += 1
        let current = generation
        loading = true
        defer { if current == generation { loading = false } }
        do {
            let response = try await request()
            guard current == generation, !Task.isCancelled else { return }
            value = response
            loadError = nil
        } catch {
            guard current == generation, !Task.isCancelled else { return }
            if case OrbiPinError.server(let status, _, _) = error,
               [401, 403, 404].contains(status) {
                value = nil
            }
            loadError = AutomationFailure.describe(error)
        }
    }

    func change(_ operation: () async throws -> Void, refresh: () async -> Void,
                onSuccess: (() -> Void)? = nil) async {
        guard !saving else { return }
        saving = true
        generation += 1
        loading = false
        do {
            try await operation()
            saving = false
            if let onSuccess { onSuccess() } else { await refresh() }
        } catch {
            saving = false
            guard !Task.isCancelled else { return }
            alert = AutomationFailure.describe(error)
            if case OrbiPinError.server(let status, _, _) = error, [401, 403, 404, 409].contains(status) {
                await refresh()
            }
        }
    }
}

struct AutomationPage<Value, Content: View>: View {
    @ObservedObject var request: AutomationRequest<Value>
    let refresh: () async -> Void
    @ViewBuilder let content: (Value) -> Content

    var body: some View {
        Group {
            if let value = request.value {
                VStack(spacing: 0) {
                    if let issue = request.loadError {
                        Label(issue, systemImage: "exclamationmark.triangle")
                            .font(.footnote).foregroundStyle(.secondary).padding(8)
                    }
                    content(value)
                }
                .disabled(request.saving)
            } else if let issue = request.loadError {
                ContentUnavailableView {
                    Label(issue, systemImage: "exclamationmark.triangle")
                } actions: {
                    Button(automationText("retry")) { Task { await refresh() } }
                }
            } else {
                ProgressView()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button {
                    Task { await refresh() }
                } label: {
                    Label(automationText("refresh"), systemImage: "arrow.clockwise")
                }
                .disabled(request.loading || request.saving)
            }
        }
        .task { await refresh() }
        .refreshable { await refresh() }
        .alert(automationText("error.title"), isPresented: Binding(
            get: { request.alert != nil }, set: { if !$0 { request.alert = nil } }
        )) {
            Button(automationText("ok"), role: .cancel) {}
        } message: {
            Text(verbatim: request.alert ?? "")
        }
        .navigationBarTitleDisplayMode(.inline)
    }
}

extension AutomationTrigger {
    var summary: String {
        switch kind {
        case "interval":
            if case .number(let seconds) = config["everySeconds"], seconds > 0 {
                let format = DateComponentsFormatter()
                format.unitsStyle = .short
                format.allowedUnits = [.day, .hour, .minute, .second]
                if let duration = format.string(from: seconds) {
                    return automationText("every \(duration)")
                }
            }
            return automationText("schedule")
        case "cron":
            if case .string(let expression) = config["expr"],
               let schedule = ScheduleDescription.cron(expression) {
                return schedule
            }
            return automationText("schedule")
        case "action": return automationText("button")
        case "webhook": return automationText("webhook")
        default: return kind
        }
    }
}

extension AutomationProgram {
    func title(in allCards: [Card]) -> String {
        if let displayName, !displayName.isEmpty { return displayName }
        // Older starter programs have no display name and may be between runs.
        switch name {
        case "starter-focus": return automationText("starter.focus")
        case "starter-counter": return automationText("starter.counter")
        case "starter-checklist": return automationText("starter.checklist")
        default:
            let outputs = cards(in: allCards)
            return outputs.count == 1 ? outputs[0].title : name
        }
    }

    func icon(in allCards: [Card]) -> String {
        let fallback: String
        switch name {
        case "starter-focus": fallback = "timer"
        case "starter-counter": fallback = "number"
        case "starter-checklist": fallback = "checklist"
        default: fallback = permissions.notifications == true ? "bell" : "bolt.fill"
        }
        let cardIcon = cards(in: allCards).first?.primary.cardSymbol
        return OrbiSymbol.name(symbol, fallback: OrbiSymbol.name(cardIcon, fallback: fallback))
    }

    var schedule: String {
        var rules: [String] = []
        for trigger in triggers where trigger.enabled {
            let text = trigger.summary
            if !rules.contains(text) { rules.append(text) }
        }
        return rules.isEmpty ? automationText("manual") : rules.joined(separator: " · ")
    }
}
