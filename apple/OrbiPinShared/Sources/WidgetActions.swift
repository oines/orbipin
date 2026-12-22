import OrbiPinCore
import SwiftUI

struct WidgetMenu: View {
    let card: Card
    let session: DeviceSession
    @State private var sheet: Sheet?
    @State private var confirmingDelete = false
    @State private var deleting = false
    private enum Sheet: String, Identifiable {
        case preview, install, edit
        var id: String { rawValue }
    }

    var body: some View {
        Menu {
            Button { sheet = .preview } label: {
                Label(previewText("title"), systemImage: "rectangle.on.rectangle")
            }
            #if os(iOS)
            if card.members.contains(where: { $0.presentations.contains(.widget) }) {
                Button { sheet = .install } label: {
                    Label("widgets.install", systemImage: "plus.square.on.square")
                }
            }
            #endif
            Button { sheet = .edit } label: { Label("agent.edit", systemImage: "text.bubble") }
            Divider()
            NavigationLink(value: LibraryRoute.manage(card.id)) {
                Label("widgets.manage", systemImage: "slider.horizontal.3")
            }
            Divider()
            Button(role:.destructive) { confirmingDelete = true } label: {
                Label(previewText("delete"),systemImage:"trash")
            }
            .accessibilityIdentifier("widget.delete." + card.id)
        } label: {
            Image(systemName: "ellipsis").font(.body.weight(.semibold)).frame(minWidth: 44, minHeight: 44)
        }
        .menuStyle(.borderlessButton)
        .accessibilityLabel(Text("widgets.actions \(card.title)"))
        .accessibilityIdentifier("widget.actions." + card.id)
        .disabled(deleting)
        .modifier(WidgetDeletion(card:card,session:session,confirming:$confirmingDelete,deleting:$deleting))
        .sheet(item: $sheet) { sheet in
            switch sheet {
            case .preview:
                PreviewSheet(card: card, management: session.management)
            case .install:
                WidgetInstallGuide(card: card)
            case .edit:
                AgentPromptSheet(prompt: card.editPrompt, editing: true)
            }
        }
    }
}

/// Always remove the selected widget, never its producing automation.
struct WidgetDeletion: ViewModifier {
    let card: Card
    let session: DeviceSession
    @Binding var confirming: Bool
    @Binding var deleting: Bool
    @State private var failure: String?

    func body(content: Content) -> some View {
        content
            .confirmationDialog(previewText("delete.title"),isPresented:$confirming,titleVisibility:.visible) {
                Button(previewText("delete"),role:.destructive) {
                    guard !deleting else { return }
                    deleting = true
                    Task { @MainActor in
                        defer { deleting = false }
                        do { try await session.removeCard(id:card.id) }
                        catch is CancellationError { return }
                        catch { failure = ManagementMessage.text(error) }
                    }
                }
                Button("common.cancel",role:.cancel) {}
            } message: {
                Text(verbatim:card.title + "\n" + (card.primary.programId != nil ? previewText("delete.output") :
                    card.linkedAutomationID != nil ? previewText("delete.linked") : previewText("delete.note")))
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
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("common.done") { dismiss() } }
            }
        }
        .managementSheet()
    }
}

private struct WidgetInstallGuide: View {
    let card: Card
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Form {
                Section(card.title) {
                    Label("widgets.install.open", systemImage: "1.circle")
                    Label("widgets.install.pick", systemImage: "2.circle")
                    Label("widgets.install.choose \(card.title)", systemImage: "3.circle")
                }
                if card.widget == nil {
                    Section {
                        Label("widgets.install.hidden", systemImage: "eye.slash")
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle("widgets.install")
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("common.done") { dismiss() } }
            }
        }
        .managementSheet()
    }
}
