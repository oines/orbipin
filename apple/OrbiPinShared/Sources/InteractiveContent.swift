import OrbiPinCore
import OrbiPinUI
import SwiftUI
import WidgetKit

/// Read the same local snapshot as the widget extension, also after returning
/// from the Home Screen. Changing sizes or appearance never re-runs a script.
struct ResolvedSurface<Content: View>: View {
    let surface: Surface
    @ViewBuilder let content: (Surface) -> Content
    @Environment(\.scenePhase) private var scenePhase
    @State private var resolved: Surface?
    @State private var revision = 0
    @State private var failed = false

    var body: some View {
        if surface.script == nil {
            content(surface)
        } else {
            Group {
                if let resolved, resolved.id == surface.id, resolved.version == surface.version {
                    content(resolved)
                } else if failed {
                    Label("widget.invalid", systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.secondary)
                } else {
                    ProgressView().frame(minHeight: 64)
                }
            }
            .task(id: "\(surface.id)/\(surface.version)/\(revision)") {
                let source = surface
                do {
                    let snapshot = try await Task.detached { [source] in
                        try WidgetRuntime.resolve(source)
                    }.value
                    guard !Task.isCancelled else { return }
                    failed = false
                    resolved = snapshot
                    if let deadline = snapshot.view.countdownDeadline {
                        try await Task.sleep(for: .seconds(min(86400, max(0, deadline.timeIntervalSinceNow)) + 0.1))
                        revision += 1
                    }
                } catch {
                    if !Task.isCancelled { failed = true }
                }
            }
            .onReceive(NotificationCenter.default.publisher(for: WidgetRuntime.changed)) { event in
                if event.object as? String == surface.id { revision += 1 }
            }
            .onChange(of: scenePhase) { _, phase in if phase == .active { revision += 1 } }
        }
    }
}

struct InteractiveContent: View {
    let card: Card
    let surface: Surface
    let session: DeviceSession
    var onOpen: (() -> Void)?
    var widgetSize: PreviewSize?
    @EnvironmentObject private var links: LinkRouter
    @State private var sending = false
    @State private var feedback: LocalizedStringKey?
    @State private var feedbackRevision = 0
    @State private var failed = false
    @State private var toggles: [String: Bool] = [:]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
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
        .task(id: feedbackRevision) {
            guard feedback != nil, !failed else { return }
            do { try await Task.sleep(for: .seconds(2)) } catch { return }
            toggles.removeAll()
            feedback = nil
        }
    }

    @ViewBuilder private var visual: some View {
        if let widgetSize {
            PreviewFrame(card: card, surface: surface, family: .widget, size: widgetSize, interaction: interaction)
        } else {
            let node = surface.script == nil ? card.appNode : surface.view.node(for: card.appVariant) ?? surface.view.root
            OrbiPinView(node: node, variant: card.appVariant, surfaceId: surface.id,
                        palette: OrbiPalette(muted: .primary.opacity(0.65)), interaction: interaction, context: .app)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    @ViewBuilder private var tappableCard: some View {
        let controls = surface.view.node(for: widgetSize?.variant ?? card.appVariant)?.containsControl == true
        if let tap = surface.view.onTap {
            let label = Text(tap.resolvedURL == nil ? "links.runAction" : "links.openCard")
            if controls {
                // Keep the background target separate from the nested controls.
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
        } else if let onOpen {
            if controls {
                visual.contentShape(Rectangle()).onTapGesture(perform: onOpen)
                    .accessibilityAction(named: Text("widgets.open"), onOpen)
            } else {
                Button(action: onOpen) { visual.contentShape(Rectangle()) }.buttonStyle(.plain)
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
                    Button { send(node.actionId, params: node.params) } label: {
                        OrbiPinButtonLabel(node: node)
                            .frame(minHeight: widgetSize == nil ? 27 : nil)
                            .padding(.horizontal, widgetSize == nil ? 4 : 0)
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
                            guard !sending else { return }
                            toggles[key] = newValue
                            if surface.script != nil {
                                var params = node.params ?? [:]
                                params["value"] = String(newValue)
                                send(node.actionId, params: params)
                            } else {
                                send(node.actionId, params: node.params)
                            }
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
        feedbackRevision += 1
        feedback = nil
        failed = false
        Task { @MainActor in
            defer { sending = false }
            do {
                if surface.script != nil {
                    try await Task.detached { [surface] in
                        try WidgetRuntime.perform(surface, action: actionId, params: params ?? [:])
                    }.value
                    toggles.removeAll()
                    WidgetCenter.shared.reloadTimelines(ofKind: "OrbiPinSurface")
                    return
                }
                let response = try await session.submitAction(surfaceId: surface.id, actionId: actionId, params: params)
                guard session.surfaces.first(where: { $0.id == surface.id })?.version == surface.version else { return }
                feedback = response.triggered == true ? "action.pending" : "action.recorded"
                feedbackRevision += 1
            } catch {
                toggles.removeAll()
                feedback = surface.script == nil ? "action.retry" : "widget.invalid"
                failed = true
            }
        }
    }
}
