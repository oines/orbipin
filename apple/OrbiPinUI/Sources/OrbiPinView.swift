import OrbiPinCore
import SwiftUI

/// Injected interaction builders. The renderer itself never performs network calls or
/// embeds App Intents; widget / Live Activity / app callers decide how a `button` or
/// `toggle` node executes.
public struct OrbiPinInteraction {
    public var send: ((String, [String:String]) -> Void)?
    public var custom: ((ButtonNode, AnyView) -> AnyView)?
    public var detail = false
    public var button: ((ButtonNode, String) -> AnyView)?
    public var toggle: ((ToggleNode, String) -> AnyView)?

    public init(
        send: ((String,[String:String]) -> Void)? = nil,
        custom: ((ButtonNode, AnyView) -> AnyView)? = nil,
        detail: Bool = false,
        button: ((ButtonNode, String) -> AnyView)? = nil,
        toggle: ((ToggleNode, String) -> AnyView)? = nil
    ) {
        self.custom = custom
        self.send = send
        self.detail = detail
        self.button = button
        self.toggle = toggle
    }

    public static let none = OrbiPinInteraction()
}

/// Renders a `ViewDocument` node tree with native SwiftUI components.
public struct OrbiPinView: View {
    private let node: ViewNode?
    private let variant: ViewVariant
    private let surfaceId: String
    private let palette: OrbiPalette
    private let interaction: OrbiPinInteraction
    private let capabilities: OrbiViewCapabilities
    private let context: OrbiRenderContext

    public init(
        document: ViewDocument,
        variant: ViewVariant,
        surfaceId: String,
        palette: OrbiPalette = .standard,
        interaction: OrbiPinInteraction = .none,
        context: OrbiRenderContext = .widget,
        capabilities: OrbiViewCapabilities? = nil
    ) {
        self.node = document.node(for: variant)
        self.variant = variant
        self.surfaceId = surfaceId
        self.palette = palette
        self.interaction = interaction
        self.context = context
        self.capabilities = capabilities ?? .capabilities(for: variant, context: context)
    }

    public init(
        node: ViewNode,
        variant: ViewVariant,
        surfaceId: String,
        palette: OrbiPalette = .standard,
        interaction: OrbiPinInteraction = .none,
        context: OrbiRenderContext = .widget,
        capabilities: OrbiViewCapabilities? = nil
    ) {
        self.node = node
        self.variant = variant
        self.surfaceId = surfaceId
        self.palette = palette
        self.interaction = interaction
        self.context = context
        self.capabilities = capabilities ?? .capabilities(for: variant, context: context)
    }

    public var body: some View {
        Group {
            if let node {
                NodeView(
                    node: node,
                    env: NodeRenderEnvironment(
                        surfaceId: surfaceId,
                        variant: variant,
                        palette: palette,
                        interaction: interaction,
                        capabilities: capabilities,
                        context: context
                    )
                )
            } else {
                EmptyView()
            }
        }
    }
}

/// Flattens a node tree into the single-line `Text`/`Label` form required by the
/// `accessoryInline` lock screen widget family.
public struct OrbiPinInlineView: View {
    private let node: ViewNode?
    private let palette: OrbiPalette
    private let fallbackText: String

    public init(
        document: ViewDocument,
        palette: OrbiPalette = .standard,
        fallbackText: String
    ) {
        self.node = document.node(for: .lockScreenInline)
        self.palette = palette
        self.fallbackText = fallbackText
    }

    public var body: some View {
        if let node {
            inlineContent(from: node)
        } else {
            Text(fallbackText)
        }
    }

    private enum InlineBlock {
        case text(String)
        case timer(TimerNode)
        case date(DateNode)
    }

    @ViewBuilder
    private func inlineContent(from node: ViewNode) -> some View {
        let summary = summarize(node)
        switch summary.block {
        case .some(.timer(let timer)):
            TimerView(node: timer, palette: palette)
        case .some(.date(let date)):
            DateView(node: date, palette: palette)
        case .some(.text(let text)):
            if let symbol = summary.symbol {
                Label {
                    Text(text)
                } icon: {
                    Image(systemName: OrbiSymbol.name(symbol))
                }
            } else {
                Text(text)
            }
        case .none:
            if let symbol = summary.symbol {
                Label {
                    Text(fallbackText)
                } icon: {
                    Image(systemName: OrbiSymbol.name(symbol))
                }
            } else {
                Text(fallbackText)
            }
        }
    }

    private func summarize(_ node: ViewNode) -> (symbol: String?, block: InlineBlock?) {
        var symbol: String?
        var block: InlineBlock?
        collect(from: node, symbol: &symbol, block: &block)
        return (symbol, block)
    }

    private func collect(from node: ViewNode, symbol: inout String?, block: inout InlineBlock?) {
        if symbol != nil && block != nil { return }
        if symbol == nil {
            switch node.kind {
            case .symbol(let symbolNode):
                symbol = symbolNode.name
            case .button(let button):
                symbol = button.symbol
            case .toggle(let toggle):
                symbol = toggle.symbol
            case .link(let link):
                symbol = link.symbol
            default:
                break
            }
        }
        if block == nil {
            switch node.kind {
            case .text(let text):
                block = .text(text.text)
            case .badge(let badge):
                block = .text(badge.text)
            case .button(let button):
                block = .text(button.label)
            case .toggle(let toggle):
                block = .text(toggle.label)
            case .link(let link):
                block = .text(link.label)
            case .timer(let timer):
                block = .timer(timer)
            case .date(let date):
                block = .date(date)
            default:
                break
            }
        }
        for child in node.kind.children {
            collect(from: child, symbol: &symbol, block: &block)
        }
    }
}
