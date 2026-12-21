import OrbiPinCore
import OrbiPinUI
import SwiftUI

struct InteractiveContent: View {
    let card: Card
    let session: DeviceSession
    @EnvironmentObject private var links: LinkRouter
    private var surface: Surface { card.primary }
    @State private var sending = false
    @State private var feedback: LocalizedStringKey?
    @State private var failed = false
    @State private var toggles: [String: Bool] = [:]

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            tappableCard
                .environment(\.openURL, OpenURLAction { url in
                    links.open(url)
                    return .handled
                })
                .disabled(sending)
            if let feedback {
                Label(feedback, systemImage: failed ? "exclamationmark.circle" : "clock")
                    .font(.footnote)
                    .foregroundStyle(failed ? Color.red : Color.secondary)
            }
        }
        .onChange(of: surface.version) { _, _ in
            toggles.removeAll()
            feedback = nil
        }
    }

    @ViewBuilder private var tappableCard: some View {
        let node = card.appNode
        let visual = OrbiPinView(
            node: node, variant: card.appVariant, surfaceId: surface.id,
            palette: OrbiPalette(muted: .primary.opacity(0.65)), interaction: interaction, context: .app
        ).frame(maxWidth: .infinity, alignment: .leading)
        if let tap = surface.view.onTap {
            let label = Text(tap.resolvedURL == nil ? "links.runAction" : "links.openCard")
            if node.containsControl {
                // A separate background target preserves the controls' own taps.
                visual.background {
                    Button { perform(tap) } label: { Color.clear.contentShape(Rectangle()) }
                        .buttonStyle(.plain)
                        .accessibilityLabel(label)
                }
            } else {
                Button { perform(tap) } label: { visual.contentShape(Rectangle()) }
                    .buttonStyle(.plain)
                    .accessibilityHint(label)
            }
        } else {
            visual
        }
    }

    private func perform(_ tap: TapAction) {
        switch tap {
        case .url:
            if let url = tap.resolvedURL { links.open(url) }
        case .action(let id, let params):
            send(id, params: params)
        }
    }

    private var interaction: OrbiPinInteraction {
        OrbiPinInteraction(
            button: { node, _ in
                AnyView(
                    Button {
                        send(node.actionId, params: node.params)
                    } label: {
                        OrbiPinButtonLabel(node: node)
                            .frame(minHeight: 27)
                            .padding(.horizontal, 4)
                    }
                    .buttonBorderShape(.capsule)
                    .orbiButtonStyle(node.resolvedStyle)
                )
            },
            toggle: { node, _ in
                let key = node.actionId + ":" + ActionPayload.encode(node.params)
                return AnyView(
                    Toggle(isOn: Binding(
                        get: { toggles[key] ?? node.isOn },
                        set: { newValue in
                            toggles[key] = newValue
                            send(node.actionId, params: node.params)
                        }
                    )) {
                        OrbiPinToggleLabel(node: node)
                    }
                    .toggleStyle(.switch)
                    .tint(AppStyle.brand)
                )
            }
        )
    }

    private func send(_ actionId: String, params: [String: String]?) {
        guard !sending else { return }
        sending = true
        feedback = nil
        failed = false
        Task { @MainActor in
            defer { sending = false }
            do {
                let response = try await session.submitAction(surfaceId: surface.id, actionId: actionId, params: params)
                guard session.surfaces.first(where: { $0.id == surface.id })?.version == surface.version else { return }
                feedback = response.triggered == true ? "action.pending" : "action.recorded"
                try? await Task.sleep(for: .seconds(2))
                toggles.removeAll()
                feedback = nil
            } catch {
                toggles.removeAll()
                feedback = "action.retry"
                failed = true
            }
        }
    }
}
