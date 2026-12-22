import OrbiPinCore
import OrbiPinUI
import SwiftUI

/// The welcome screen and the widget library share one offline playground.
/// Only an explicit Add from a signed-in device writes to the library.
struct StarterGallery: View {
    let session: DeviceSession?
    var onOpen: ((String) -> Void)? = nil
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @State private var adding: StarterCard.Kind?
    @State private var message: String?

    private var language: StarterCard.Language { .init(localization: locale.identifier) }

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 310), spacing: 16)], spacing: 16) {
                    ForEach(StarterCard.Kind.allCases, id: \.self) { kind in
                        StarterTile(example: StarterCard(id: kind, language: language),
                                    session: session, adding: $adding, open: open)
                    }
                }
                .id(locale.identifier)
                .frame(maxWidth: 800)
                .padding(.horizontal, 18)
                .padding(.vertical, 16)
                .frame(maxWidth: .infinity)
            }
            .background(AppStyle.canvas)
            .navigationTitle(Text("title", tableName: "Starters"))
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("common.done") { dismiss() }.disabled(adding != nil)
                }
            }
        }
        .interactiveDismissDisabled(adding != nil)
        .tint(AppStyle.brand)
        .managementError($message)
        .task(id: adding) {
            guard let adding, let session else { return }
            await install(StarterCard(id: adding, language: language), in: session)
        }
        #if os(macOS)
        .frame(width: 456, height: 590)
        #else
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        #endif
    }

    private func open(_ id: String) {
        onOpen?(id)
        dismiss()
    }

    @MainActor
    private func install(_ example: StarterCard, in session: DeviceSession) async {
        defer { adding = nil }
        guard let client = session.management, let device = session.store.deviceId else { return }
        var current: Bool { !Task.isCancelled && session.store.deviceId == device && session.management != nil }
        do {
            let surface = try await client.installStarter(example)
            guard current else { return }
            if !session.cards.contains(where: { $0.matches(surface.id) }) { await session.refresh() }
            guard current else { return }
            if let card = session.cards.first(where: { $0.matches(surface.id) }) {
                open(card.id)
            } else {
                message = String(localized: "sync.interrupted")
            }
        } catch {
            guard current else { return }
            if case OrbiPinError.server(409, "duplicate_key", _) = error {
                await session.refresh()
                guard current else { return }
                if let card = example.existing(in: session.cards) {
                    open(card.id)
                    return
                }
            }
            message = ManagementMessage.text(error)
        }
    }
}

private extension StarterCard {
    func existing(in cards: [Card]) -> Card? {
        cards.first {
            $0.primary.key == key && $0.primary.localWidget != nil && $0.primary.programId == nil
        }
    }
}

/// Run the bundled actions without granting system or network access. Each
/// tile owns its own temporary state, including when opening a style preview.
private struct StarterTile: View {
    let example: StarterCard
    let session: DeviceSession?
    @Binding var adding: StarterCard.Kind?
    let open: (String) -> Void
    @State private var state: WidgetRuntime.State = [:]
    @State private var running = false
    @State private var problem: String?

    var body: some View {
        let card = example.card
        let sample = WidgetRuntime.rendered(card.primary, state: state, variant: .widgetMedium)
        VStack(alignment: .leading, spacing: 10) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 12) {
                    title(card).fixedSize()
                    Spacer(minLength: 0)
                    actions.fixedSize()
                }
                VStack(alignment: .leading, spacing: 4) {
                    title(card)
                    actions
                }
            }
            OrbiPinView(document: sample.view, variant: .widgetMedium, surfaceId: sample.id,
                        interaction: interaction(card.primary), context: .app)
                .frame(maxWidth: .infinity, minHeight: 94, alignment: .leading)
                .disabled(running)
        }
        .padding(.horizontal, 18)
        .padding(.top, 8)
        .padding(.bottom, 18)
        .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
        .disabled(adding != nil)
        .managementError($problem)
    }

    private func title(_ card: Card) -> some View {
        Label {
            Text(verbatim: card.title)
        } icon: {
            Image(systemName: card.widgetSymbol).foregroundStyle(AppStyle.brand)
        }
        .font(.headline)
        .accessibilityAddTraits(.isHeader)
    }

    private var actions: some View {
        HStack(spacing: 14) {
            NavigationLink {
                CardPreview(card: example.card, previewState: state)
                    .safeAreaInset(edge: .bottom) {
                        if let session {
                            installButton(session).controlSize(.large).padding(.bottom)
                        }
                    }
            } label: {
                Text("preview", tableName: "Starters")
                    .font(.subheadline.weight(.medium))
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityValue(Text(verbatim: example.title))
            .accessibilityIdentifier("example." + example.id.rawValue)
            if let session { installButton(session) }
        }
    }

    private func installButton(_ session: DeviceSession) -> some View {
        StarterAction(session: session, example: example, adding: $adding, open: open)
    }

    private func interaction(_ surface: Surface) -> OrbiPinInteraction {
        OrbiPinInteraction(button: { node, _ in
            AnyView(Button {
                run(surface, action: node.actionId, params: node.params ?? [:])
            } label: {
                OrbiPinButtonLabel(node: node).frame(minHeight: 28).padding(.horizontal, 4)
            }
            .buttonBorderShape(.capsule)
            .orbiButtonStyle(node.resolvedStyle)
            .accessibilityIdentifier("example.\(example.id.rawValue).\(node.actionId)"))
        }, toggle: { node, _ in
            let key = node.params?["id"] ?? node.actionId
            return AnyView(Toggle(isOn: Binding(get: { node.isOn }, set: { value in
                var params = node.params ?? [:]
                params["value"] = String(value)
                run(surface, action: node.actionId, params: params)
            })) {
                OrbiPinToggleLabel(node: node)
            }
            .toggleStyle(.switch)
            .tint(AppStyle.brand)
            .accessibilityIdentifier("example.\(example.id.rawValue).\(node.actionId).\(key)"))
        })
    }

    private func run(_ surface: Surface, action: String, params: [String: String]) {
        guard !running else { return }
        running = true
        Task { @MainActor in
            defer { running = false }
            do {
                state = try await WidgetRuntime.simulate(surface, action: action, params: params, state: state)
            } catch {
                problem = String(localized: "unavailable", table: "Starters")
            }
        }
    }
}

private struct StarterAction: View {
    @ObservedObject var session: DeviceSession
    let example: StarterCard
    @Binding var adding: StarterCard.Kind?
    let open: (String) -> Void

    var body: some View {
        let card = example.existing(in: session.cards)
        Button {
            if let card { open(card.id) }
            else if adding == nil { adding = example.id }
        } label: {
            Text(LocalizedStringKey(card == nil ? "add" : "open"), tableName: "Starters")
                .fontWeight(.semibold)
                .frame(minWidth: 44)
                .opacity(adding == example.id ? 0 : 1)
                .overlay {
                    if adding == example.id { ProgressView().controlSize(.small).tint(.white) }
                }
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .disabled(adding != nil || session.management == nil)
        .accessibilityValue(Text(verbatim: example.title))
        .accessibilityIdentifier((card == nil ? "example.install." : "example.open.") + example.id.rawValue)
    }
}
