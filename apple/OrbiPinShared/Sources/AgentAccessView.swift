import OrbiPinCore
import SwiftUI

struct AgentAccessView: View {
    let client: ManagementClient
    @State private var agents: [AgentAccess]?
    @State private var adding = false
    @State private var revoking: AgentAccess?
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        List {
            Button { adding = true } label: { Label("agents.add", systemImage: "plus") }
            if let agents {
                if agents.isEmpty {
                    ContentUnavailableView("agents.none", systemImage: "person.crop.circle.badge.plus")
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
                    }
                    .padding(.vertical, 5)
                }
            } else { ProgressView() }
        }
        .navigationTitle("manage.agents")
        .disabled(busy)
        .task { await load() }
        .refreshable { await load() }
        .sheet(isPresented: $adding, onDismiss: { Task { await load() } }) {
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
        do { agents = try await client.agents().filter { $0.revokedAt?.isEmpty != false } }
        catch { if !Task.isCancelled { self.error = ManagementMessage.text(error) } }
    }

    private func revoke(_ id: String) async {
        busy = true
        defer { busy = false }
        do { try await client.revokeAgent(id: id); await load() }
        catch { self.error = ManagementMessage.text(error) }
    }
}

struct AgentEnrollment: View {
    let client: ManagementClient
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var prompt: String?
    @State private var busy = false
    @State private var copied = false
    @State private var error: String?
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            Form {
                if let prompt {
                    Section {
                        Label(trimmed, systemImage: "checkmark.circle.fill").foregroundStyle(AppStyle.brand)
                        DisclosureGroup("agents.preview") {
                            Text(verbatim: prompt).font(.footnote).textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, 8)
                        }
                    } footer: { Text("agents.once") }
                    Section {
                        Button {
                            Clipboard.copy(prompt, sensitive: true)
                            copied = true
                        } label: {
                            Label(LocalizedStringKey(copied ? "common.copied" : "agents.copy"),
                                  systemImage: copied ? "checkmark" : "doc.on.doc")
                                .frame(maxWidth: .infinity, minHeight: 44)
                        }
                    }
                } else {
                    Section {
                        TextField("agents.name", text: $name).focused($focused)
                            .onSubmit { focused = false }
                    } footer: { Text("agents.scope") }
                    Section {
                        Link("links.privacy", destination: OrbiPinClient.serviceURL.appending(path: "privacy"))
                    } footer: { Text("agents.trust") }
                    Section {
                        Button(action: create) {
                            if busy { ProgressView().frame(maxWidth: .infinity) }
                            else { Text("agents.generate").frame(maxWidth: .infinity, minHeight: 44) }
                        }
                        .disabled(trimmed.isEmpty)
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(LocalizedStringKey(prompt == nil ? "agents.add" : "agents.connection"))
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                if prompt == nil {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("common.cancel") { dismiss() }
                    }
                } else {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("common.done") { dismiss() }
                    }
                }
            }
        }
        .disabled(busy)
        .onAppear { focused = true }
        .interactiveDismissDisabled(busy || (prompt != nil && !copied))
        .managementError($error)
        .managementSheet()
    }

    private var trimmed: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func create() {
        guard !busy, !trimmed.isEmpty, prompt == nil else { return }
        busy = true
        focused = false
        Task { @MainActor in
            defer { busy = false }
            do { prompt = try await client.createAgent(name: trimmed) }
            catch { self.error = ManagementMessage.text(error) }
        }
    }
}
