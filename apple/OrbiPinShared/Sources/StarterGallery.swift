import OrbiPinCore
import OrbiPinUI
import SwiftUI

/// Both the welcome screen and the library display the same bundled examples.
/// Browsing does not need a session or touch the account's saved cards.
struct StarterGallery: View {
    let session: DeviceSession?
    var onOpen: ((String) -> Void)? = nil
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @State private var examples: [StarterCard] = []
    @State private var loadFailed = false
    @State private var addingWord = false
    @State private var adding: StarterCard.Kind?
    @State private var message: String?

    var body: some View {
        NavigationStack {
            GeometryReader { bounds in
                ScrollView {
                    VStack(spacing: 22) {
                        WordStarterTile(language: StarterCard.Language(localization: locale.identifier),
                                        session: session, adding: $addingWord, open: open)
                            .frame(maxWidth: min(360, max(1, bounds.size.width - 36)))
                            .disabled(adding != nil)
                            .id(locale.identifier)
                        if loadFailed {
                            ContentUnavailableView {
                                Label {
                                    Text("unavailable", tableName: "Starters")
                                } icon: { Image(systemName: "rectangle.stack.badge.minus") }
                            }
                        } else {
                            ForEach(examples) { example in
                                tile(example, width: max(1, bounds.size.width - 36))
                            }
                        }
                    }
                    .padding(.vertical, 16)
                    .frame(maxWidth: .infinity)
                }
            }
            .background(AppStyle.canvas)
            .navigationTitle(Text("title", tableName: "Starters"))
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("common.done") { dismiss() }.disabled(addingWord || adding != nil)
                }
            }
        }
        .interactiveDismissDisabled(addingWord || adding != nil)
        .tint(AppStyle.brand)
        .managementError($message)
        .task(id: locale.identifier) { loadExamples() }
        .task(id: adding) {
            guard let adding, let session, let example = examples.first(where: { $0.id == adding }) else { return }
            await install(example, in: session)
        }
        #if os(macOS)
        .frame(width: 456, height: 590)
        #else
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        #endif
    }

    private func tile(_ example: StarterCard, width: CGFloat) -> some View {
        let size = PreviewFamily.widget.preferred
        let scale = min(1, width / size.width)
        return VStack(spacing: 4) {
            NavigationLink {
                detail(example)
            } label: {
                PreviewFrame(card: example.card, surface: example.card.primary, family: .widget, size: size)
                    .scaleEffect(scale)
                    .frame(width: size.width * scale, height: size.height * scale)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text(verbatim: example.card.title))
            .accessibilityHint(Text("preview", tableName: "Starters"))
            .accessibilityIdentifier("example.\(example.id.rawValue)")

            if let session {
                HStack {
                    NavigationLink {
                        detail(example)
                    } label: {
                        Label {
                            Text("preview", tableName: "Starters")
                        } icon: {
                            Image(systemName: "rectangle.stack")
                        }
                        .font(.subheadline)
                        .frame(minHeight: 44)
                    }
                    .buttonStyle(.borderless)
                    Spacer()
                    action(example, in: session)
                }
                .padding(.horizontal, 6)
            }
        }
        .frame(width: size.width * scale)
        .disabled(adding != nil || addingWord)
    }

    private func detail(_ example: StarterCard) -> some View {
        CardPreview(card: example.card)
            .safeAreaInset(edge: .bottom) {
                if let session {
                    action(example, in: session)
                        .controlSize(.large)
                        .padding(.bottom)
                }
            }
    }

    private func action(_ example: StarterCard, in session: DeviceSession) -> some View {
        StarterAction(session: session, example: example, adding: adding, open: open) {
            if adding == nil { adding = example.id }
        }
    }

    private func open(_ id: String) {
        onOpen?(id)
        dismiss()
    }

    private func loadExamples() {
        do {
            guard let url = Bundle.main.url(forResource: "StarterCards", withExtension: "json") else {
                throw OrbiPinError.invalidResponse
            }
            let language = StarterCard.Language(localization: locale.identifier)
            examples = try StarterCard.load(Data(contentsOf: url), language: language)
            loadFailed = false
        } catch {
            loadFailed = true
        }
    }

    @MainActor
    private func install(_ example: StarterCard, in session: DeviceSession) async {
        defer { adding = nil }
        guard let client = session.management, let device = session.store.deviceId else { return }
        do {
            let receipt = try await client.installStarter(example.id, language: example.language)
            // Wait briefly for WebSocket delivery before pulling a snapshot.
            // A queued job is not proof that a card exists.
            for delay in [200, 500, 1_000, 2_000] {
                try await Task.sleep(for: .milliseconds(delay))
                guard session.store.deviceId == device, session.management != nil else { return }
                if let id = receipt.cardID(in: session.cards) { open(id); return }
                await session.refresh()
                guard !Task.isCancelled, session.store.deviceId == device, session.management != nil else { return }
                if let id = receipt.cardID(in: session.cards) { open(id); return }
                if session.syncFailed { break }
            }
            if receipt.jobId != nil, let events = try? await client.events(programID: receipt.programId),
               receipt.failed(in: events) {
                message = String(localized: "failed", table: "Starters")
            } else {
                message = String(localized: "pending", table: "Starters")
            }
        } catch {
            guard !Task.isCancelled, session.store.deviceId == device else { return }
            message = installError(error)
        }
    }

    private func installError(_ error: Error) -> String {
        guard case let OrbiPinError.server(_, code, _) = error else { return ManagementMessage.text(error) }
        switch code {
        case "card_paused": return String(localized: "paused", table: "Starters")
        case "program_disabled": return String(localized: "disabled", table: "Starters")
        case "name_taken": return String(localized: "conflict", table: "Starters")
        case "program_limit": return String(localized: "limit", table: "Starters")
        case "queue_full": return String(localized: "busy", table: "Starters")
        default: return ManagementMessage.text(error)
        }
    }
}

private struct StarterAction: View {
    @ObservedObject var session: DeviceSession
    let example: StarterCard
    let adding: StarterCard.Kind?
    let open: (String) -> Void
    let install: () -> Void

    private var existing: Card? {
        guard let name = example.card.primary.programName else { return nil }
        return session.cards.first {
            $0.primary.programName == name && $0.primary.key == example.card.primary.key
        }
    }

    var body: some View {
        let card = existing
        let title: LocalizedStringKey = card != nil ? "open" : example.id == .focus ? "start" : "add"
        Button {
            if let card { open(card.id) } else { install() }
        } label: {
            Text(title, tableName: "Starters")
                .fontWeight(.semibold)
                .frame(minWidth: 60)
                .opacity(adding == example.id ? 0 : 1)
                .overlay {
                    if adding == example.id {
                        ProgressView().controlSize(.small).tint(.white)
                    }
                }
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .disabled(adding != nil || session.management == nil)
        .accessibilityValue(Text(verbatim: example.card.title))
    }
}

/// Actions are real, but state stays in the sheet and the runtime denies
/// system and network access. Installing doesn't copy the guest's progress.
private struct WordStarterTile: View {
    let language: StarterCard.Language
    let session: DeviceSession?
    @Binding var adding: Bool
    let open: (String) -> Void

    @State private var state: WidgetRuntime.State = [:]
    @State private var running = false
    @State private var problem: String?

    var body: some View {
        let starter = WordStarter(language: language)
        let card = starter.card
        let sample = WidgetRuntime.rendered(card.primary, state: state, variant: .widgetMedium)
        VStack(spacing: 4) {
            VStack(alignment: .leading, spacing: 12) {
                Label(card.title, systemImage: card.widgetSymbol)
                    .font(.headline)
                OrbiPinView(document: sample.view, variant: .widgetMedium, surfaceId: sample.id,
                            interaction: interaction(card.primary), context: .app)
                    .disabled(running)
            }
            .padding(16)
            .frame(maxWidth: .infinity, minHeight: 170, alignment: .leading)
            .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
            HStack {
                NavigationLink {
                    CardPreview(card: card, previewState: state)
                } label: {
                    Label { Text("preview", tableName: "Starters") } icon: { Image(systemName: "rectangle.stack") }
                        .font(.subheadline)
                        .frame(minHeight: 44)
                }
                .buttonStyle(.borderless)
                .accessibilityIdentifier("example.word")
                Spacer()
                if let session {
                    let existing = session.cards.first { $0.primary.localWidget != nil && $0.primary.key == WordStarter.widgetKey }
                    Button {
                        if let existing { open(existing.id) }
                        else { install(starter, in: session) }
                    } label: {
                        if adding { ProgressView() }
                        else { Text(LocalizedStringKey(existing == nil ? "add" : "open"), tableName: "Starters") }
                    }
                    .buttonStyle(.borderedProminent)
                    .buttonBorderShape(.capsule)
                }
            }
            .padding(.horizontal, 6)
        }
        .disabled(adding)
        .managementError($problem)
    }

    private func interaction(_ surface: Surface) -> OrbiPinInteraction {
        OrbiPinInteraction(button: { button, _ in
            AnyView(Button {
                guard !running else { return }
                running = true
                Task { @MainActor in
                    defer { running = false }
                    do {
                        state = try await WidgetRuntime.simulate(surface, action: button.actionId,
                                                                 params: button.params ?? [:], state: state)
                    } catch {
                        problem = String(localized: "unavailable", table: "Starters")
                    }
                }
            } label: {
                OrbiPinButtonLabel(node: button).frame(minHeight: 28)
            }
            .buttonBorderShape(.capsule)
            .orbiButtonStyle(button.resolvedStyle)
            .accessibilityIdentifier("example.word." + button.actionId))
        })
    }

    private func install(_ starter: WordStarter, in session: DeviceSession) {
        guard !adding, let client = session.management, let device = session.store.deviceId else { return }
        adding = true
        Task { @MainActor in
            defer { adding = false }
            do {
                let surface = try await client.installWordWidget(starter)
                guard session.store.deviceId == device else { return }
                await session.refresh()
                guard session.store.deviceId == device else { return }
                if let card = session.cards.first(where: { $0.matches(surface.id) }) {
                    open(card.id)
                } else {
                    problem = String(localized: "sync.interrupted")
                }
            } catch {
                guard session.store.deviceId == device else { return }
                if case OrbiPinError.server(409, "duplicate_key", _) = error {
                    await session.refresh()
                    if let card = session.cards.first(where: {
                        $0.primary.localWidget != nil && $0.primary.key == WordStarter.widgetKey
                    }), session.store.deviceId == device {
                        open(card.id)
                        return
                    }
                }
                problem = ManagementMessage.text(error)
            }
        }
    }
}
