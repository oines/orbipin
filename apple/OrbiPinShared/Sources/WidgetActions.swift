import OrbiPinCore
import SwiftUI

/// Always remove the selected widget, never its producing automation.
struct WidgetDeletion: ViewModifier {
    let card: Card
    let session: DeviceSession
    @Binding var confirming: Bool
    @Binding var deleting: Bool
    @State private var failure: String?

    func body(content: Content) -> some View {
        content
            .confirmationDialog(previewText("delete.title"), isPresented: $confirming, titleVisibility: .visible) {
                Button(previewText("delete"), role: .destructive) {
                    guard !deleting else { return }
                    deleting = true
                    Task { @MainActor in
                        defer { deleting = false }
                        do { try await session.removeCard(id: card.id) }
                        catch is CancellationError { return }
                        catch { failure = ManagementMessage.text(error) }
                    }
                }
                Button("common.cancel", role: .cancel) {}
            } message: {
                Text(verbatim: card.title + "\n" + previewText(card.primary.programId != nil ? "delete.output" : "delete.note"))
            }
            .managementError($failure)
    }
}

struct AgentPromptButton: View {
    let prompt: String
    @State private var showing = false

    var body: some View {
        Button { showing = true } label: {
            Label("agent.edit", systemImage: "text.bubble")
        }
        .sheet(isPresented: $showing) { AgentPromptSheet(prompt: prompt, editing: true) }
    }
}

struct AgentPromptSheet: View {
    let prompt: String
    let editing: Bool
    @Environment(\.dismiss) private var dismiss
    @State private var copied = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text(verbatim: prompt).textSelection(.enabled).padding(.vertical, 6)
                } footer: { Text("agent.instructions") }
                Section {
                    Button {
                        Clipboard.copy(prompt)
                        copied = true
                    } label: {
                        Label(LocalizedStringKey(copied ? "common.copied" : "agent.copy"),
                              systemImage: copied ? "checkmark" : "doc.on.doc")
                            .frame(maxWidth: .infinity, minHeight: 44)
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(LocalizedStringKey(editing ? "agent.edit" : "agent.create"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("common.done") { dismiss() } }
            }
        }
        .managementSheet()
    }
}
