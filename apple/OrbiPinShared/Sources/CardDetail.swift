import OrbiPinCore
import SwiftUI

/// The widget's own content is interactive. Management and read-only style
/// previews remain available even when the widget has no custom detail layout.
struct CardDetail: View {
    @ObservedObject var session: DeviceSession
    let id: String
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        if let card = session.cards.first(where: { $0.id == id }) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    if card.paused {
                        Text(card.primary.programDisabled == true ? previewText("program.disabled")
                             : String(localized: "card.paused")).foregroundStyle(.secondary)
                        NavigationLink(value: LibraryRoute.manage(id)) {
                            Label("widgets.manage", systemImage: "slider.horizontal.3")
                        }
                    } else {
                        InteractiveContent(card: card, session: session, detail: true)
                            .id(card.primary.id)
                            .modifier(WidgetContentFit())
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(18)
                .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 22, style: .continuous))
                .frame(maxWidth: 680)
                .padding()
            }
            .background(AppStyle.canvas)
            .navigationTitle(Text(verbatim: card.title))
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .primaryAction) {
                    NavigationLink(value: LibraryRoute.manage(card.id)) {
                        Label("widgets.manage", systemImage: "slider.horizontal.3")
                    }
                }
            }
        } else {
            Color.clear.onAppear { dismiss() }
        }
    }
}

struct WidgetManagement: View {
    @ObservedObject var session: DeviceSession
    let id: String
    let programs: [AutomationProgram]
    @Environment(\.dismiss) private var dismiss
    @State private var pending: CardChange?
    @State private var history: [Surface] = []
    @State private var confirmingDelete = false
    @State private var deleting = false
    @State private var errorMessage: String?

    var body: some View {
        Group {
            if let card = session.cards.first(where: { $0.id == id }) {
                let previewCard = card.withPreviewHistory(history)
                Form {
                    Section(card.title) {
                        PreviewButton(card: previewCard, management: session.management)
                        if card.primary.programDisabled == true {
                            Label(previewText("program.disabled"), systemImage: "pause.fill")
                                .foregroundStyle(.secondary)
                        } else if card.paused && card.canManage {
                            Button {
                                update(CardChange(paused: false))
                            } label: {
                                Label(previewText("resume"), systemImage: "play.fill")
                            }
                        }
                    }
                    if card.canManage { locations(previewCard) }
                    if let programID = card.linkedAutomationID, session.management != nil {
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
                    access(card)
                    Section {
                        AgentPromptButton(prompt: card.editPrompt)
                        if session.cards.count > 1 {
                            NavigationLink(value: LibraryRoute.sort) {
                                Label("widgets.sort", systemImage: "arrow.up.arrow.down")
                            }
                        }
                    }
                    if card.primary.programId == nil && card.canManage {
                        Section {
                            Button(previewText("delete"), role: .destructive) {
                                confirmingDelete = true
                            }
                            .confirmationDialog(previewText("delete.title"), isPresented: $confirmingDelete,
                                                titleVisibility: .visible) {
                                Button(previewText("delete"), role: .destructive) { deleteCard() }
                                Button("common.cancel", role: .cancel) {}
                            } message: {
                                Text(LocalizedStringKey(card.linkedAutomationID == nil ? "delete.note" : "delete.linked"),
                                     tableName: "Previews")
                            }
                        }
                    }
                }
                .formStyle(.grouped)
                .disabled(deleting || pending != nil)
            } else {
                Color.clear.onAppear { dismiss() }
            }
        }
        .navigationTitle("widgets.manage")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .task(id: id) {
            guard let client = session.management else { return }
            if let loaded = try? await client.surfaces(cardID: id, limit: 20) {
                history = loaded
            }
        }
        .managementError($errorMessage)
    }

    @ViewBuilder private func access(_ card: Card) -> some View {
        if let definition = card.primary.localWidget {
            Section(previewText("access")) {
                if definition.operations.isEmpty && definition.hosts.isEmpty {
                    Text(previewText("access.none")).foregroundStyle(.secondary)
                }
                if !definition.operations.isEmpty {
                    #if os(iOS)
                    let specs = definition.operations.compactMap { NativeOperations.capabilities[$0] }
                    let permissions = Set(specs.compactMap(\.permission))
                    if !permissions.isEmpty {
                        LabeledContent(previewText("access.system"),
                                       value: permissions.sorted().map(systemPermissionTitle).formatted())
                    }
                    let groups = Set(specs.map(\.group))
                    let summary = groups.sorted().map(systemPermissionTitle).formatted()
                    #else
                    let summary = ""
                    #endif
                    DisclosureGroup {
                        ForEach(definition.operations, id: \.self) { operation in
                            Text(verbatim: operation).font(.callout.monospaced()).textSelection(.enabled)
                        }
                    } label: {
                        LabeledContent(previewText("access.operations"), value: summary)
                    }
                }
                if !definition.hosts.isEmpty {
                    LabeledContent(automationText("permissions.hosts"), value: definition.hosts.joined(separator: ", "))
                        .textSelection(.enabled)
                }
            }
        } else if let permissions = card.primary.permissions, !permissions.isEmpty {
            Section(automationText("permissions")) {
                PermissionRows(permissions: permissions)
                if let names = permissions.secrets, !names.isEmpty {
                    LabeledContent(automationText("permissions.secrets"), value: names.joined(separator: ", "))
                }
            }
        }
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

    private func deleteCard() {
        guard pending == nil, !deleting else { return }
        deleting = true
        Task {
            defer { deleting = false }
            do { try await session.removeCard(id: id) }
            catch { self.errorMessage = ManagementMessage.text(error) }
        }
    }
}

private extension CardLocation {
    func supports(_ card: Card) -> Bool {
        switch self {
        case .widget: card.members.contains { $0.presentations.contains(.widget) }
        case .liveActivity: card.members.contains { $0.presentations.contains(.liveActivity) }
        case .menuBar: true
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
