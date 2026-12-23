import OrbiPinCore
import OrbiPinUI
import SwiftUI

private struct ProgramSnapshot {
    let program: AutomationProgram
    let lastRun: Event?
    let grants: CredentialGrants?
    let previewCards: [Card]
}

struct AutomationDetail: View {
    @EnvironmentObject private var session: DeviceSession
    let client: ManagementClient
    let programID: String
    @Environment(\.dismiss) private var dismiss
    @StateObject private var request = AutomationRequest<ProgramSnapshot>()
    @State private var confirmingDelete = false
    @State private var pendingEnabled: Bool?
    @State private var pendingJob: String?

    var body: some View {
        AutomationPage(request: request, refresh: refresh) { snapshot in
            let program = snapshot.program
            let outputs = program.cards(in: session.cards)
            let historical = snapshot.previewCards.filter { card in !outputs.contains { $0.id == card.id } }
            Form {
                controls(program, lastRun: snapshot.lastRun)
                if program.enabled && (program.permissions.notifications == true || program.permissions.requests == true) {
                    NotificationSuggestion()
                }
                triggers(program)
                if !outputs.isEmpty {
                    cards(outputs)
                }
                if !historical.isEmpty { previewSection(historical) }
                notes(program, outputs: outputs)
                access(snapshot)
                Section {
                    AgentPromptButton(prompt: automationText("edit.prompt \(program.id)"))
                }
                Section {
                    Button(automationText("delete"), role: .destructive) { confirmingDelete = true }
                }
            }
            .formStyle(.grouped)
        }
        .navigationTitle(request.value?.program.title(in: session.cards) ?? automationText("detail.title"))
        .task(id: pendingJob) {
            if let pendingJob { await followRun(pendingJob) }
        }
        .confirmationDialog(automationText("delete.title"), isPresented: $confirmingDelete,
                            titleVisibility: .visible) {
            Button(automationText("delete"), role: .destructive) {
                Task {
                    await request.change({
                        try await client.deleteProgram(id: programID)
                        await syncLibrary()
                    }, refresh: refresh, onSuccess: { dismiss() })
                }
            }
            Button(automationText("cancel"), role: .cancel) {}
        } message: {
            Text("delete.note", tableName: "Automations")
        }
    }

    private func controls(_ program: AutomationProgram, lastRun: Event?) -> some View {
        Section {
            Toggle(isOn: Binding(get: { pendingEnabled ?? program.enabled }, set: { enabled in
                pendingEnabled = enabled
                Task {
                    defer { pendingEnabled = nil }
                    await request.change({
                        try await client.setEnabled(id: program.id, enabled: enabled, expectedUpdatedAt: program.updatedAt)
                        await syncLibrary()
                    }, refresh: refresh)
                }
            })) {
                Text("enabled", tableName: "Automations")
            }
            .toggleStyle(.switch)
            .disabled(pendingEnabled != nil)
            NavigationLink {
                RunHistory(client: client, programID: program.id)
            } label: {
                VStack(alignment: .leading, spacing: 4) {
                    Label(automationText("history.title"), systemImage: "clock.arrow.circlepath")
                    if let lastRun {
                        Text(verbatim: [lastRun.title, automationDate(lastRun.createdAt)].joined(separator: " · "))
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                }
            }
            Button {
                Task {
                    await request.change({
                        pendingJob = try await client.run(id: program.id)
                    }, refresh: refresh)
                }
            } label: {
                Label(pendingJob == nil ? automationText("run.now") : automationText("run.queued"),
                      systemImage: pendingJob == nil ? "play.fill" : "clock")
            }
            .disabled(!program.enabled || pendingEnabled != nil || pendingJob != nil)
        }
    }

    private func triggers(_ program: AutomationProgram) -> some View {
        Section(automationText("rule")) {
            if !program.triggers.contains(where: \.enabled) { Text(automationText("manual")) }
            ForEach(program.triggers) { trigger in
                VStack(alignment: .leading, spacing: 5) {
                    HStack {
                        Text(verbatim: trigger.summary)
                        if !trigger.enabled {
                            Spacer()
                            Text(automationText("disabled")).foregroundStyle(.secondary)
                        }
                    }
                    if case .string(let id) = trigger.config["actionId"], trigger.kind == "action" {
                        Text(verbatim: program.actions?[id] ?? id).font(.footnote).foregroundStyle(.secondary)
                    }
                    if trigger.kind == "cron", case .string(let expression) = trigger.config["expr"],
                       ScheduleDescription.cron(expression) == nil {
                        Text(verbatim: expression).font(.footnote.monospaced()).textSelection(.enabled)
                    }
                    if trigger.enabled, program.enabled,
                       let date = trigger.nextRunAt.flatMap(ServerDate.parse), ["cron", "interval"].contains(trigger.kind) {
                        LabeledContent(automationText("next"), value: date.formatted(date: .abbreviated, time: .shortened))
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                }
                if trigger.kind == "webhook", trigger.enabled, let url = trigger.webhookUrl, !url.isEmpty {
                    CopyActionRow(title: automationText("copy.webhook"), symbol: "link", value: url)
                }
            }
        }
    }

    private func cards(_ outputs: [Card]) -> some View {
        Section(automationText("cards")) {
            ForEach(outputs) { card in
                NavigationLink(value: LibraryRoute.card(card.id)) {
                    Label(card.title, systemImage: card.widgetSymbol)
                }
            }
        }
    }

    private func previewSection(_ cards: [Card]) -> some View {
        Section(previewText("title")) {
            ForEach(cards) { card in
                NavigationLink {
                    ScrollView { CardStage(card: card).padding() }
                        .background(AppStyle.canvas)
                        .navigationTitle(Text(verbatim: card.title))
                } label: {
                    Label(card.title, systemImage: card.widgetSymbol)
                }
            }
        }
    }

    @ViewBuilder
    private func notes(_ program: AutomationProgram, outputs: [Card]) -> some View {
        let behaviors = program.behaviors ?? []
        let actions = program.actionNotes(in: outputs)
        if !behaviors.isEmpty || !actions.isEmpty {
            Section(automationText("author.notes")) {
                ForEach(behaviors.indices, id: \.self) { index in
                    Text(verbatim: behaviors[index])
                }
                ForEach(actions) { action in
                    if let name = action.label, name != action.text {
                        LabeledContent(name, value: action.text)
                    } else {
                        Text(verbatim: action.text)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func access(_ snapshot: ProgramSnapshot) -> some View {
        let program = snapshot.program
        let permissions = program.permissions
        if !permissions.isEmpty {
            Section(automationText("permissions")) {
                PermissionRows(permissions: permissions)
                if let names = permissions.secrets, !names.isEmpty {
                    LabeledContent(automationText("permissions.secrets"), value: names.joined(separator: ", "))
                        .textSelection(.enabled)
                }
            }
        }
        if let names = permissions.secrets, !names.isEmpty {
            Section {
                NavigationLink {
                    CredentialApproval(client: client, programID: program.id)
                } label: {
                    LabeledContent(automationText("approval.title")) {
                        if let grants = snapshot.grants, grants.version == program.latestVersion {
                            let count = names.filter { grants.secrets.contains($0) }.count
                            Text(verbatim: "\(count) / \(names.count)").monospacedDigit()
                        }
                    }
                }
            } footer: {
                Text("approval.scope", tableName: "Automations")
            }
        }
    }

    private func refresh() async {
        await request.load {
            async let history = try? client.events(programID: programID, limit: 30)
            async let surfaceHistory = try? client.surfaces(programID: programID, limit: 20)
            let program = try await client.program(id: programID)
            var grants: CredentialGrants?
            if program.permissions.secrets?.isEmpty == false {
                grants = try? await client.grants(id: program.id)
            }
            return await ProgramSnapshot(
                program: program,
                lastRun: history?.first(where: \.isRun),
                grants: grants,
                previewCards: Card.previewCards(from: surfaceHistory ?? [])
            )
        }
    }

    @MainActor
    private func syncLibrary() async {
        NotificationCenter.default.post(name: .orbiProgramsChanged, object: nil)
        await session.refresh()
    }

    /// The job ID is an acknowledgement. Wait for its outcome, not another
    /// program's activity, before refreshing the cards after a manual run.
    private func followRun(_ id: String) async {
        for _ in 0..<6 {
            do {
                try await Task.sleep(for: .seconds(1))
                let events = try await client.events(programID: programID, limit: 15)
                guard !Task.isCancelled, pendingJob == id else { return }
                if events.contains(where: { $0.isRun && $0.jobID == id && $0.message != "retry scheduled" }) {
                    break
                }
            } catch { break }
        }
        guard !Task.isCancelled, pendingJob == id else { return }
        await syncLibrary()
        await refresh()
        pendingJob = nil
    }
}

struct CopyActionRow: View {
    let title: String
    let symbol: String
    let value: String
    @State private var copied = false

    var body: some View {
        Button {
            Clipboard.copy(value, sensitive: true)
            copied = true
        } label: {
            Label(copied ? automationText("copied") : title, systemImage: copied ? "checkmark" : symbol)
        }
        .task(id: copied) {
            guard copied else { return }
            try? await Task.sleep(for: .seconds(3))
            if !Task.isCancelled { copied = false }
        }
    }
}
