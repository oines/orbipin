import OrbiPinCore
import SwiftUI

struct PermissionRows: View {
    let permissions: CardPermissions

    var body: some View {
        if permissions.state == true {
            Label(automationText("permissions.state"), systemImage: "internaldrive")
        }
        if permissions.surfaces == true {
            Label(automationText("permissions.cards"), systemImage: "rectangle.stack")
        }
        if permissions.notifications == true {
            Label(automationText("permissions.notifications"), systemImage: "bell")
        }
        if permissions.requests == true {
            Label(automationText("permissions.requests"), systemImage: "iphone.badge.checkmark")
        }
        if let hosts = permissions.http, !hosts.isEmpty {
            LabeledContent(automationText("permissions.hosts"), value: hosts.joined(separator: ", "))
                .textSelection(.enabled)
        }
    }
}

private struct ApprovalSnapshot {
    let program: AutomationProgram
    let grants: CredentialGrants
    let available: Set<String>

    var names: [String] { program.permissions.secrets ?? [] }
    var granted: Set<String> { Set(grants.secrets) }
}

/// The editor's identity is the reviewed version. A conflict refreshes the
/// program and discards selections made against different code or permissions.
struct CredentialApproval: View {
    let client: ManagementClient
    let programID: String
    @StateObject private var request = AutomationRequest<ApprovalSnapshot>()
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        AutomationPage(request: request, refresh: refresh) { snapshot in
            ApprovalEditor(snapshot: snapshot) { selection in
                Task {
                    await request.change({
                        try await client.saveGrants(id: programID,
                                                    version: snapshot.program.latestVersion,
                                                    secrets: selection.sorted())
                    }, refresh: refresh, onSuccess: {
                        NotificationCenter.default.post(name: .orbiProgramsChanged, object: nil)
                        dismiss()
                    })
                }
            }
            .id(snapshot.program.latestVersion)
        }
        .navigationTitle(automationText("approval.title"))
    }

    private func refresh() async {
        await request.load {
            async let program = client.program(id: programID)
            async let grants = client.grants(id: programID)
            async let credentials = client.credentials()
            let snapshot = try await ApprovalSnapshot(program: program, grants: grants,
                                                      available: Set(credentials.map(\.name)))
            guard snapshot.program.latestVersion == snapshot.grants.version else {
                throw OrbiPinError.server(status: 409, code: "version_changed", message: "")
            }
            return snapshot
        }
    }
}

private struct ApprovalEditor: View {
    let snapshot: ApprovalSnapshot
    let save: (Set<String>) -> Void
    @State private var edited: Set<String>?
    private var selection: Set<String> { edited ?? snapshot.granted }

    var body: some View {
        Form {
            if let hosts = snapshot.program.permissions.http, !hosts.isEmpty {
                Section {
                    LabeledContent(automationText("permissions.hosts"), value: hosts.joined(separator: ", "))
                        .textSelection(.enabled)
                } footer: {
                    Text("approval.scope", tableName: "Automations")
                }
            }
            Section {
                if snapshot.names.isEmpty {
                    Text("approval.empty", tableName: "Automations")
                        .foregroundStyle(.secondary)
                }
                ForEach(snapshot.names, id: \.self) { name in
                    let available = snapshot.available.contains(name)
                    Toggle(isOn: Binding(get: { selection.contains(name) }, set: { checked in
                        var next = selection
                        if checked { next.insert(name) } else { next.remove(name) }
                        edited = next
                    })) {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(verbatim: name).font(.system(.body, design: .monospaced))
                            if !available {
                                Text("approval.missing", tableName: "Automations")
                                    .font(.footnote).foregroundStyle(.secondary)
                            }
                        }
                    }
                    .toggleStyle(.switch)
                    .disabled(!available && !selection.contains(name))
                }
            } header: {
                Text("approval.allow", tableName: "Automations")
            }
            if !snapshot.names.isEmpty {
                Section {
                    Button(automationText("approval.save")) { save(selection) }
                        .disabled(selection == snapshot.granted || !selection.isSubset(of: snapshot.available))
                }
            }
        }
        .formStyle(.grouped)
        .onChange(of: snapshot.grants) { _, _ in edited = nil }
    }
}
