import OrbiPinCore
import SwiftUI

struct CredentialList: View {
    let client: ManagementClient
    @State private var credentials: [CredentialInfo] = []
    @State private var target: String?
    @State private var showingEditor = false
    @State private var removing: String?
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        List {
            Button { target = nil; showingEditor = true } label: { Label("credentials.add", systemImage: "plus") }
            ForEach(credentials, id: \.name) { credential in
                HStack {
                    VStack(alignment: .leading, spacing: 5) {
                        Text(verbatim: credential.name).font(.headline)
                        Text("credentials.updated \(ManagementMessage.date(credential.updatedAt))")
                            .foregroundStyle(.secondary).font(.footnote)
                    }
                    Spacer()
                    Menu {
                        Button("credentials.replace") { target = credential.name; showingEditor = true }
                        Button("credentials.delete", role: .destructive) { removing = credential.name }
                    } label: {
                        Image(systemName: "ellipsis.circle").frame(width: 36, height: 36)
                    }.menuStyle(.borderlessButton).fixedSize().accessibilityLabel(Text("common.actions"))
                }.padding(.vertical, 5)
            }
            if credentials.isEmpty {
                Text("credentials.none").foregroundStyle(.secondary)
            }
        }
        .navigationTitle("manage.credentials")
        .disabled(busy)
        .task { await load() }
        .refreshable { await load() }
        .sheet(isPresented: $showingEditor, onDismiss: { Task { await load() } }) {
            CredentialEditor(client: client, replacing: target, names: Set(credentials.map(\.name)))
        }
        .confirmationDialog("credentials.delete", isPresented: Binding(
            get: { removing != nil }, set: { if !$0 { removing = nil } }
        ), titleVisibility: .visible, presenting: removing) { name in
            Button("credentials.delete", role: .destructive) { Task { await remove(name) } }
            Button("common.cancel", role: .cancel) {}
        } message: { name in Text("credentials.warning \(name)") }
        .managementError($error)
    }

    private func load() async {
        do { credentials = try await client.credentials() }
        catch { if !Task.isCancelled { self.error = ManagementMessage.text(error) } }
    }

    private func remove(_ name: String) async {
        busy = true
        defer { busy = false }
        do { try await client.deleteCredential(name: name); await load() }
        catch { self.error = ManagementMessage.text(error) }
    }
}

private struct CredentialEditor: View {
    let client: ManagementClient
    let replacing: String?
    let names: Set<String>
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var value = ""
    @State private var busy = false
    @State private var error: String?

    private var key: String { replacing ?? name.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var duplicate: Bool { replacing == nil && names.contains(key) }
    private var valid: Bool {
        !key.isEmpty && key.count <= 64 && key.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "_") }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                Text(LocalizedStringKey(replacing == nil ? "credentials.add" : "credentials.replace")).font(.title2.bold())
                if let replacing { Text(verbatim: replacing).font(.headline) }
                else {
                    TextField("credentials.name", text: $name)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                    if duplicate { Text("credentials.duplicate").foregroundStyle(.red) }
                    else if !name.isEmpty && !valid { Text("credentials.invalid").foregroundStyle(.red) }
                }
                SecureField("credentials.value", text: $value)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                Button {
                    Task { await save() }
                } label: {
                    if busy { ProgressView().frame(maxWidth: .infinity) }
                    else { Text("common.save").frame(maxWidth: .infinity) }
                }
                .buttonStyle(.borderedProminent)
                .disabled(!valid || duplicate || value.isEmpty)
                Button { dismiss() } label: {
                    Text("common.cancel").frame(maxWidth: .infinity, minHeight: 34)
                }.buttonStyle(.borderless)
            }
            .padding(26).textFieldStyle(.roundedBorder).controlSize(.large).disabled(busy)
        }
        .onDisappear { value = "" }
        .interactiveDismissDisabled(busy)
        .managementError($error)
        .managementSheet()
    }

    private func save() async {
        guard !busy, valid, !duplicate, !value.isEmpty else { return }
        busy = true
        defer { busy = false }
        do {
            try await client.saveCredential(name: key, value: value)
            value = ""
            dismiss()
        } catch { self.error = ManagementMessage.text(error) }
    }
}
