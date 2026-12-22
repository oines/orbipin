import OrbiPinCore
import SwiftUI

/// WidgetKit and ActivityKit do not scroll. Prefer the requested layout, then
/// a shorter, interactive version, then one essential line at large type sizes.
public struct OrbiPinFittingView: View {
    private let document: ViewDocument
    private let variant: ViewVariant
    private let title: String
    private let surfaceId: String
    private let interaction: OrbiPinInteraction
    private let context: OrbiRenderContext
    @Environment(\.dynamicTypeSize) private var typeSize

    public init(
        document: ViewDocument, variant: ViewVariant, title: String, surfaceId: String,
        interaction: OrbiPinInteraction, context: OrbiRenderContext
    ) {
        self.document = document
        self.variant = variant
        self.title = title
        self.surfaceId = surfaceId
        self.interaction = interaction
        self.context = context
    }

    public var body: some View {
        if let node = document.compactNode(for: variant) {
            if variant == .islandCompactTrailing, case .timer(let timer) = node.kind {
                // Time-interval Text expands to fill its proposal. Align the
                // digits themselves, not just the enclosing SwiftUI frame.
                TimerView(node: timer, palette: .standard)
                    .lineLimit(1)
                    .minimumScaleFactor(0.75)
                    .multilineTextAlignment(.trailing)
                    .frame(maxWidth: 66, alignment: .trailing)
            } else if OrbiViewCapabilities.capabilities(for: variant).singleLine {
                render(node)
                    .lineLimit(1)
                    .minimumScaleFactor(0.78)
                    .accessibilityLabel(Text(verbatim: title))
            } else if variant == .widgetLarge || variant == .widgetExtraLarge ||
                        (variant == .widgetMedium && document.version == 2) {
                // A medium widget has the width of a large widget but far
                // less height. Try the whole layout with reduced whitespace
                // before dropping the user's data in favor of a summary.
                GeometryReader { bounds in
                    let candidates = CompactLayout.widgetCandidates(
                        node, width: Int(bounds.size.width), allowTightening: !typeSize.isAccessibilitySize,
                        compactHeight: variant == .widgetMedium
                    )
                    fitting(node, candidates: candidates)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                }
            } else {
                fitting(node, candidates: [node])
            }
        }
    }

    private func fitting(_ node: ViewNode, candidates: [ViewNode]) -> some View {
        let compact = CompactLayout(node)
        return ViewThatFits(in: .vertical) {
            ForEach(candidates.indices, id: \.self) { index in render(candidates[index]) }
            if variant == .widgetLarge || variant == .widgetExtraLarge,
               let actions = compact.actionSummary(title: title) {
                render(actions)
            }
            render(compact.summary(title: title, includeControl: true))
            Text(verbatim: title)
                .font(.headline)
                .lineLimit(2)
                .minimumScaleFactor(0.8)
        }
    }

    private func render(_ node: ViewNode) -> some View {
        OrbiPinView(node: node, variant: variant, surfaceId: surfaceId, interaction: interaction, context: context)
    }
}
