import OrbiPinCore
import SwiftUI

struct CardPage: View {
    @ObservedObject var session: DeviceSession
    let id: String
    let programs: [AutomationProgram]
    @Environment(\.dismiss) private var dismiss
    @State private var pending: CardChange?
    @State private var history: [Surface] = []
    @State private var confirmingDelete = false
    @State private var deleting = false
    @State private var errorMessage: String?
    @State private var copied = false

    var body: some View {
        Group {
            if let card = session.cards.first(where: { $0.id == id }) {
                let previewCard = card.withPreviewHistory(history)
                Form {
                    CardStage(card: previewCard, session: session)
                        .listRowBackground(Color.clear)
                        .listRowInsets(EdgeInsets())
                        .buttonStyle(.borderless)
                    if card.members.contains(where: { $0.presentations.contains(.widget) }) {
                        Section {
                            if ProcessInfo.processInfo.isiOSAppOnMac {
                                Label("widgets.install.mac", systemImage: "iphone")
                                    .font(.subheadline)
                            } else if card.widget != nil {
                                VStack(alignment: .leading, spacing: 12) {
                                    Label("widgets.install.open", systemImage: "1.circle")
                                    Label("widgets.install.pick", systemImage: "2.circle")
                                    Label("widgets.install.choose \(card.title)", systemImage: "3.circle")
                                }
                                .font(.subheadline)
                                .padding(.vertical, 6)
                                .accessibilityIdentifier("widget.install.steps")
                            } else {
                                Label(installHint(card), systemImage: "eye.slash")
                                    .font(.subheadline).foregroundStyle(.secondary)
                            }
                        } header: {
                            Text("widgets.install")
                        }
                    }
                    if card.canManage { locations(previewCard) }
                    if let programID = card.primary.programId, session.management != nil {
                        let program = programs.first { $0.id == programID }
                        Section(automationText("linked")) {
                            NavigationLink(value: LibraryRoute.program(programID)) {
                                HStack {
                                    Label(program?.title(in: session.cards) ?? card.primary.programName
                                          ?? automationText("detail.title"),
                                          systemImage: program?.icon(in: session.cards) ?? "bolt.fill")
                                    if program?.enabled == false {
                                        Spacer()
                                        Text(automationText("disabled")).foregroundStyle(.secondary)
                                    }
                                }
                            }
                        }
                    }
                    Section {
                        Button {
                            Clipboard.copy(card.editPrompt)
                            copied = true
                        } label: {
                            Label(LocalizedStringKey(copied ? "common.copied" : "agent.edit.copy"),
                                  systemImage: copied ? "checkmark" : "doc.on.doc")
                        }
                        .task(id: copied) {
                            guard copied else { return }
                            do { try await Task.sleep(for: .seconds(3)) } catch { return }
                            copied = false
                        }
                        if card.primary.programDisabled == true {
                            Label(previewText("program.disabled"), systemImage: "pause.fill")
                                .foregroundStyle(.secondary)
                        } else if card.canManage {
                            Button { update(CardChange(paused: !card.paused)) } label: {
                                Label(card.paused ? previewText("resume") : previewText("pause"),
                                      systemImage: card.paused ? "play.fill" : "pause.fill")
                            }
                            .accessibilityIdentifier("widget.pause")
                        }
                    } footer: {
                        Text("agent.instructions")
                    }
                    Section {
                        Button(role: .destructive) { confirmingDelete = true } label: {
                            Label(previewText("delete"), systemImage: "trash")
                        }
                        .modifier(WidgetDeletion(card: card, session: session, confirming: $confirmingDelete, deleting: $deleting))
                    }
                }
                .formStyle(.grouped)
                .navigationTitle(Text(verbatim: card.title))
                .disabled(deleting || pending != nil)
            } else {
                Color.clear.onAppear { dismiss() }
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .task(id: session.management != nil) {
            guard let client = session.management else { return }
            if let loaded = try? await client.surfaces(cardID: id, limit: 20) {
                history = loaded
            }
        }
        .managementError($errorMessage)
    }

    private func installHint(_ card: Card) -> LocalizedStringKey {
        if card.primary.programDisabled == true { return "widgets.install.disabled" }
        if card.paused { return "widgets.install.paused" }
        return "widgets.install.hidden"
    }

    private func locations(_ card: Card) -> some View {
        Section(previewText("locations")) {
            ForEach(CardLocation.allCases, id: \.self) { location in
                if location.supports(card) {
                    Toggle(isOn: Binding(
                        get: { (pending?.locations ?? card.locations).contains(location.rawValue) },
                        set: { update(card.changing(location, to: $0)) }
                    )) {
                        Label(location.title, systemImage: location.symbol)
                    }
                    .toggleStyle(.switch)
                }
            }
        }
    }

    private func update(_ change: CardChange) {
        guard pending == nil, !deleting else { return }
        pending = change
        Task {
            defer { pending = nil }
            do { try await session.changeCard(id: id, change: change) }
            catch { self.errorMessage = ManagementMessage.text(error) }
        }
    }

}

private extension CardLocation {
    func supports(_ card: Card) -> Bool {
        switch self {
        case .widget: card.members.contains { $0.presentations.contains(.widget) }
        case .liveActivity: card.members.contains { $0.presentations.contains(.liveActivity) }
        case .menuBar: false
        }
    }

    var title: String {
        switch self {
        case .widget: previewText("locations.widget")
        case .liveActivity: previewText("locations.activity")
        case .menuBar: previewText("menu")
        }
    }

    var symbol: String {
        switch self {
        case .widget: "square.grid.2x2"
        case .liveActivity: "waveform.path.ecg"
        case .menuBar: "menubar.rectangle"
        }
    }
}
