import OrbiPinCore
import OrbiPinUI
import SwiftUI
import WidgetKit

struct InteractiveContent: View {
    let card: Card
    let session: DeviceSession
    var detail = false
    var onOpen: (() -> Void)?
    @State private var rendered: Surface?
    @State private var pending: Pending?
    @State private var revision = 0
    @Environment(\.scenePhase) private var scenePhase

    private struct Pending: Identifiable {
        let id = UUID()
        let surface: Surface
        let action: String
        let params: [String:String]?
    }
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
            if detail, WidgetRuntime.needsConsent(surface) {
                Button {
                    pending = Pending(surface: surface, action: "", params:nil)
                } label: {
                    Label("widget.enableOnly",systemImage:"hand.raised").frame(maxWidth:.infinity,minHeight:36)
                }
                .buttonStyle(.bordered)
            }
            if let feedback {
                Label(feedback, systemImage: failed ? "exclamationmark.circle" : "clock")
                    .font(.footnote)
                    .foregroundStyle(failed ? Color.red : Color.secondary)
            }
        }
        .task(id: "\(surface.id)/\(surface.version)/\(revision)") {
            guard surface.localWidget != nil else { return }
            let current = surface
            let showDetail = detail
            let result = await Task.detached {
                WidgetRuntime.rendered(current, detail: showDetail, variant: .widgetMedium)
            }.value
            guard !Task.isCancelled else { return }
            rendered = result
            if let deadline = result.view.countdownDeadline {
                try? await Task.sleep(for:.seconds(min(86400, max(0,deadline.timeIntervalSinceNow)) + 0.1))
                if !Task.isCancelled { revision += 1 }
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: WidgetRuntime.changed)) { event in
            if event.object as? String == surface.id { revision += 1 }
        }
        .onChange(of: scenePhase) { _, phase in if phase == .active { revision += 1 } }
        .alert("widget.enable", isPresented: Binding(get:{ pending != nil },set:{ if !$0 { pending = nil } }), presenting: pending) { item in
            Button(LocalizedStringKey(item.action.isEmpty ? "widget.enableOnly" : "widget.continue")) {
                guard surface == item.surface else { return }
                send(item.action, params:item.params, consent:true)
            }
            Button("widget.cancel", role:.cancel) { toggles.removeAll() }
        } message: { item in
            if let def = item.surface.localWidget {
                Text("widget.explain") + Text(verbatim:"\n\n" + ([item.surface.title] + def.operations + def.hosts).joined(separator:"\n"))
            }
        }
        .onChange(of: surface.version) { _, _ in
            toggles.removeAll()
            feedback = nil
        }
    }

    @ViewBuilder private var tappableCard: some View {
        let local = rendered?.version == surface.version && rendered?.id == surface.id ? rendered : nil
        let node = local?.view.root ?? card.appNode
        let visual = OrbiPinView(
            node: node, variant: card.appVariant, surfaceId: surface.id,
            palette: OrbiPalette(muted: .primary.opacity(0.65)), interaction: interaction, context: .app
        ).frame(maxWidth: .infinity, alignment: .leading)
        if surface.localWidget != nil {
            if local == nil {
                Text(verbatim:surface.title)
                    .font(.headline).redacted(reason:.placeholder)
                    .frame(maxWidth:.infinity,minHeight:64,alignment:.leading)
            } else if local?.view.version != 3 {
                Label("widget.invalid", systemImage:"exclamationmark.triangle").foregroundStyle(.secondary)
            } else if let onOpen {
                visual.contentShape(Rectangle()).onTapGesture(perform: onOpen)
                    .accessibilityAction(named: Text("links.openCard"), onOpen)
            } else { visual }
        } else if let tap = surface.view.onTap {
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
        } else if let onOpen {
            if node.containsControl {
                visual.contentShape(Rectangle()).onTapGesture(perform: onOpen)
                    .accessibilityAction(named: Text("links.openCard"), onOpen)
            } else {
                Button(action:onOpen) { visual.contentShape(Rectangle()) }.buttonStyle(.plain)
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
            send: { send($0,params:$1) },
            custom: { node, label in
                AnyView(Button { send(node.actionId,params:node.params) } label: { label }.buttonStyle(.plain))
            },
            detail: detail && surface.localWidget?.detail == true,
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

    private func send(_ actionId: String, params: [String: String]?, consent: Bool = false) {
        guard !sending else { return }
        if !consent && WidgetRuntime.needsConsent(surface) {
            pending = Pending(surface:surface, action:actionId, params:params)
            return
        }
        sending = true
        feedback = nil
        failed = false
        Task { @MainActor in
            defer { sending = false }
            do {
                if let def = surface.localWidget {
                    try await WidgetRuntime.perform(surface,action:actionId,params:params ?? [:],
                        family:detail && def.detail ? "detail" : "medium",consent:consent, enableOnly:consent && actionId.isEmpty)
                    if actionId.hasPrefix("cloud:") { feedback = "action.pending" }
                    toggles.removeAll()
                    WidgetCenter.shared.reloadTimelines(ofKind:"OrbiPinSurface")
                    return
                }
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
