import AppKit
import OrbiPinCore
import OrbiPinUI
import SwiftUI

struct MacRootView: View {
    @ObservedObject var model: MacModel

    var body: some View {
        AccountView(session: model.session, links: model.links, start: model.start, disconnect: model.disconnect)
            .frame(minWidth: 370, minHeight: 420)
    }
}

private func selectedMenuCard(_ cards: [Card], _ selection: String) -> Card? {
    cards.first { (selection.isEmpty || $0.id == selection) && $0.menuItem != nil }
}

/// Walk the resolved menu variant only. The document decoder has already
/// applied conditions, data bindings and link/button normalization.
private func menuControls(in node: ViewNode, excluding primary: URL?) -> [NodeKind] {
    switch node.kind {
    case .link(let link):
        guard let url = link.resolvedURL, url != primary else { return [] }
        return [node.kind]
    case .button, .toggle:
        return [node.kind]
    default:
        return node.kind.children.flatMap { menuControls(in: $0, excluding: primary) }
    }
}

struct MacMenuBarLabel: View {
    @ObservedObject var model: MacModel
    @AppStorage("menuBarCard") private var selection = ""

    var body: some View {
        if let card = selectedMenuCard(model.session.cards, selection), let surface = card.menuItem {
            if let node = WidgetRuntime.rendered(surface, variant: .menuBar).view.variants?.menuBar {
                OrbiPinView(node: node, variant: .menuBar, surfaceId: surface.id).lineLimit(1)
            } else {
                Label {
                    Text(verbatim: String(card.title.prefix(18)))
                } icon: {
                    Image(systemName: OrbiSymbol.name(surface.cardSymbol, fallback: "rectangle.stack"))
                }
            }
        } else {
            Image(systemName: "rectangle.stack")
                .accessibilityLabel(Text(verbatim: "OrbiPin"))
        }
    }
}

struct MacMenuBarMenu: View {
    @ObservedObject var model: MacModel
    @AppStorage("menuBarCard") private var selection = ""
    @Environment(\.openWindow) private var openWindow
    @State private var submitting = false

    var body: some View {
        let eligible = model.session.cards.filter { $0.menuItem != nil }
        if let surface = selectedMenuCard(eligible, selection)?.menuItem {
            // Opening the status menu must not itself submit a program action.
            let view = surface.view
            let primary = view.onTap?.resolvedURL
            let controls = menuControls(in: view.variants?.menuBar ?? view.root, excluding: primary)
            if let primary {
                Button("links.openCard") { open(primary) }
            } else if case .action(let id, let params)? = view.onTap {
                Button("links.runAction") { submit(surface, id, params) }.disabled(submitting)
            }
            ForEach(controls.indices, id: \.self) { index in
                control(controls[index], surface: surface)
            }
            if view.onTap != nil || !controls.isEmpty {
                if model.links.failed { Text(model.links.failureMessage) }
                Divider()
            }
        }
        if !eligible.isEmpty {
            Picker("menu.pick", selection: $selection) {
                Text("menu.auto").tag("")
                ForEach(eligible) { card in
                    Text(verbatim: card.title).tag(card.id)
                }
            }
            Divider()
        }
        Button("menu.open", action: openMainWindow)
        Button("menu.quit") { NSApp.terminate(nil) }
    }

    @ViewBuilder
    private func control(_ kind: NodeKind, surface: Surface) -> some View {
        switch kind {
        case .link(let link):
            if let target = link.resolvedURL {
                Button { open(target) } label: {
                    Label {
                        Text(verbatim: link.label)
                    } icon: {
                        Image(systemName: "arrow.up.right")
                    }
                }
            }
        case .button(let node):
            Button { submit(surface, node.actionId, node.params) } label: {
                Text(verbatim: node.label)
            }
            .disabled(node.isDisabled || submitting)
        case .toggle(let node):
            Toggle(isOn: Binding(get: { node.isOn }, set: { _ in
                submit(surface, node.actionId, node.params)
            })) { Text(verbatim: node.label) }
            .disabled(submitting)
        default:
            EmptyView()
        }
    }

    private func submit(_ surface: Surface, _ id: String, _ params: [String: String]?) {
        guard !submitting else { return }
        submitting = true
        model.links.runAction {
            defer { submitting = false }
            try await model.session.submitAction(surfaceId: surface.id, actionId: id, params: params)
        }
    }

    private func open(_ url: URL) {
        if case .surface = WidgetLinks.route(for: url) { openMainWindow() }
        model.links.open(url)
    }

    private func openMainWindow() {
        openWindow(id: "main")
        NSApp.activate(ignoringOtherApps: true)
    }
}
