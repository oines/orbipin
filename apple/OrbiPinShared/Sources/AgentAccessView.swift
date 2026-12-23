import OrbiPinCore
import SwiftUI

struct AgentAccessView: View {
    let client: ManagementClient
    @Environment(\.scenePhase) private var phase
    @State private var agents: [AgentAccess]?
    @State private var adding = false
    @State private var revoking: AgentAccess?
    @State private var busy = false
    @State private var error: String?

    private var checking: Bool { phase == .active && !adding && !busy }

    var body: some View {
        List {
            Button { adding = true } label: { Label("agents.add", systemImage: "plus") }
            if let agents {
                if agents.isEmpty {
                    ContentUnavailableView("agents.none", systemImage: "person.crop.circle.badge.plus")
                }
                if agents.contains(where: { !$0.hasConnected }) {
                    Text("agents.recovery").font(.footnote).foregroundStyle(.secondary)
                }
                ForEach(agents, id: \.id) { agent in
                    HStack {
                        VStack(alignment: .leading, spacing: 5) {
                            Text(verbatim: agent.name).font(.headline)
                            if let last = agent.lastUsedAt, !last.isEmpty {
                                Text("agents.last \(ManagementMessage.date(last))").font(.footnote).foregroundStyle(.secondary)
                            } else {
                                Text("agents.created \(ManagementMessage.date(agent.createdAt))").font(.footnote).foregroundStyle(.secondary)
                            }
                        }
                        Spacer()
                        Button("agents.revoke", role: .destructive) { revoking = agent }
                            .buttonStyle(.borderless)
                            .accessibilityLabel(Text("agents.revoke \(agent.name)"))
                    }
                    .padding(.vertical, 5)
                }
            } else { ProgressView() }
        }
        .navigationTitle("manage.agents")
        .disabled(busy)
        .task(id: checking) {
            guard checking else { return }
            repeat {
                await load()
                guard error == nil, agents?.contains(where: { !$0.hasConnected }) == true else { return }
                do { try await Task.sleep(for: .seconds(10)) } catch { return }
            } while !Task.isCancelled
        }
        .refreshable { await load() }
        .sheet(isPresented: $adding) {
            AgentEnrollment(client: client)
        }
        .confirmationDialog("agents.confirm", isPresented: Binding(
            get: { revoking != nil }, set: { if !$0 { revoking = nil } }
        ), titleVisibility: .visible, presenting: revoking) { agent in
            Button("agents.revoke", role: .destructive) { Task { await revoke(agent.id) } }
            Button("common.cancel", role: .cancel) {}
        } message: { agent in Text("agents.warning \(agent.name)") }
        .managementError($error)
    }

    private func load() async {
        do {
            let grants = try await client.agents()
            guard !Task.isCancelled, checking else { return }
            agents = grants.filter { $0.revokedAt?.isEmpty != false }
        }
        catch { if !Task.isCancelled { self.error = ManagementMessage.text(error) } }
    }

    private func revoke(_ id: String) async {
        busy = true
        defer { busy = false }
        do {
            try await client.revokeAgent(id: id)
            agents?.removeAll { $0.id == id }
        }
        catch { self.error = ManagementMessage.text(error) }
    }
}

enum AgentConnection {
    case none, pending, connected

    init(_ agents: [AgentAccess]) {
        if agents.contains(where: \.hasConnected) {
            self = .connected
        } else if agents.contains(where: { $0.revokedAt?.isEmpty != false }) {
            self = .pending
        } else {
            self = .none
        }
    }
}

extension AgentAccess {
    var hasConnected: Bool {
        revokedAt?.isEmpty != false && lastUsedAt?.isEmpty == false
    }
}

struct AgentEnrollment: View {
    let client: ManagementClient
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @State private var name = ""
    @State private var grant: (id: String, prompt: String)?
    @State private var busy = false
    @State private var copied = false
    @State private var connected = false
    @State private var confirmDiscard = false
    @State private var error: String?
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            Form {
                if let grant {
                    if connected {
                        Section {
                            Label("agents.connected \(trimmed)", systemImage: "checkmark.circle.fill")
                                .foregroundStyle(AppStyle.brand)
                            NotificationSuggestion()
                        }
                        AgentIdeas()
                    } else {
                        Section {
                            Label("agents.generated \(trimmed)", systemImage: "key.fill")
                            DisclosureGroup("agents.preview") {
                                Text(verbatim: grant.prompt).font(.footnote).textSelection(.enabled)
                                    .frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, 8)
                            }
                        } footer: { Text("agents.once") }
                        Section {
                            Button {
                                Clipboard.copy(grant.prompt, sensitive: true)
                                copied = true
                            } label: {
                                Label(LocalizedStringKey(copied ? "common.copied" : "agents.copy"),
                                      systemImage: copied ? "checkmark" : "doc.on.doc")
                                    .frame(maxWidth: .infinity, minHeight: 44)
                            }
                        } footer: {
                            if copied { Text("agents.waiting") }
                        }
                    }
                } else {
                    Section {
                        TextField("agents.name", text: $name).focused($focused)
                            .onSubmit { focused = false }
                        HStack {
                            ForEach(["Claude", "ChatGPT"], id: \.self) { preset in
                                Button { name = preset; focused = false } label: {
                                    Text(verbatim: preset)
                                }
                                .buttonStyle(.bordered)
                                .buttonBorderShape(.capsule)
                            }
                        }
                    } footer: { Text("agents.scope") }
                    Section {
                        Link("links.privacy", destination: OrbiPinClient.serviceURL.appending(path: "privacy"))
                    } footer: { Text("agents.trust") }
                    Section {
                        Button(action: create) {
                            if busy { ProgressView().frame(maxWidth: .infinity) }
                            else { Text("agents.generate").frame(maxWidth: .infinity, minHeight: 44) }
                        }
                        .disabled(trimmed.isEmpty || trimmed.count > 64)
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(LocalizedStringKey(grant == nil ? "agents.add" : "agents.connection"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if grant == nil {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("common.cancel") { dismiss() }
                    }
                } else if !copied && !connected {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("common.cancel") { confirmDiscard = true }
                    }
                } else {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("common.done") { dismiss() }
                    }
                }
            }
        }
        .disabled(busy)
        .interactiveDismissDisabled(busy || (grant != nil && !connected && !copied))
        .confirmationDialog("agents.discard", isPresented: $confirmDiscard, titleVisibility: .visible) {
            Button("agents.revoke", role: .destructive) { Task { await discard() } }
            Button("common.cancel", role: .cancel) {}
        }
        .task(id: phase == .active ? grant?.id : nil) {
            guard phase == .active, let grant else { return }
            while !Task.isCancelled && !connected {
                if let agents = try? await client.agents(), !Task.isCancelled, !busy,
                   let current = agents.first(where: { $0.id == grant.id }) {
                    if current.revokedAt?.isEmpty == false {
                        self.grant = nil
                        copied = false
                        error = String(localized: "agents.revoked")
                        return
                    }
                    if current.hasConnected {
                        connected = true
                        return
                    }
                }
                do { try await Task.sleep(for: .seconds(5)) } catch { return }
            }
        }
        .managementError($error)
        .tint(AppStyle.brand)
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
    }

    private var trimmed: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func create() {
        guard !busy, !trimmed.isEmpty, grant == nil else { return }
        busy = true
        focused = false
        Task { @MainActor in
            defer { busy = false }
            do { grant = try await client.createAgentEnrollment(name: trimmed) }
            catch { self.error = ManagementMessage.text(error) }
        }
    }

    private func discard() async {
        guard let grant, !busy else { return }
        busy = true
        defer { busy = false }
        do { try await client.revokeAgent(id: grant.id); dismiss() }
        catch { self.error = ManagementMessage.text(error) }
    }
}

struct AgentIdeas: View {
    @State private var copied: String?
    private let prompts = ["agents.idea.focus", "agents.idea.schedule", "agents.idea.reminder"]

    var body: some View {
        Section {
            ForEach(prompts, id: \.self) { key in
                Button {
                    Clipboard.copy(NSLocalizedString(key, comment: ""))
                    copied = key
                } label: {
                    HStack(spacing: 12) {
                        Text(LocalizedStringKey(key)).multilineTextAlignment(.leading)
                        Spacer(minLength: 0)
                        Image(systemName: copied == key ? "checkmark" : "doc.on.doc")
                    }
                }
                .accessibilityHint(Text("agent.copy"))
            }
        } header: {
            Text("agents.ideas")
        }
    }
}
