import OrbiPinCore
import SwiftUI

/// WidgetKit and ActivityKit do not scroll. Prefer the requested layout, then
/// progressively tighten spacing, outer insets and typography before falling
/// back to a semantic summary or the title.
public struct OrbiPinFittingView: View {
    private let document: ViewDocument
    private let variant: ViewVariant
    private let title: String
    private let surfaceId: String
    private let interaction: OrbiPinInteraction
    private let context: OrbiRenderContext
    private let contentInsets: EdgeInsets
    @Environment(\.dynamicTypeSize) private var typeSize

    public init(
        document: ViewDocument,
        variant: ViewVariant,
        title: String,
        surfaceId: String,
        interaction: OrbiPinInteraction,
        context: OrbiRenderContext,
        contentInsets: EdgeInsets = EdgeInsets()
    ) {
        self.document = document
        self.variant = variant
        self.title = title
        self.surfaceId = surfaceId
        self.interaction = interaction
        self.context = context
        self.contentInsets = contentInsets
    }

    private var usesFixedBounds: Bool {
        switch variant {
        case .widgetSmall, .widgetMedium, .widgetLarge, .widgetExtraLarge, .lockScreenRectangular:
            return true
        default:
            return false
        }
    }

    private var isCompactHeight: Bool {
        switch variant {
        case .widgetSmall, .widgetMedium, .lockScreen, .lockScreenRectangular,
             .islandExpandedLeading, .islandExpandedTrailing, .islandExpandedCenter, .islandExpandedBottom:
            return true
        default:
            return false
        }
    }

    private var supportsWideSummary: Bool {
        switch variant {
        case .lockScreen, .widgetMedium, .widgetLarge, .widgetExtraLarge, .islandExpandedBottom:
            return true
        default:
            return false
        }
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
                render(node, compactChrome: false)
                    .lineLimit(1)
                    .minimumScaleFactor(0.78)
                    .accessibilityLabel(Text(verbatim: title))
            } else if usesFixedBounds {
                // Fixed-size widgets have known bounds from WidgetKit. Measure width
                // to reject rows that overflow horizontally before vertical fitting.
                GeometryReader { bounds in
                    let candidates = CompactLayout.fittingCandidates(
                        node,
                        width: Int(bounds.size.width),
                        allowTightening: !typeSize.isAccessibilitySize,
                        compactHeight: isCompactHeight
                    )
                    fitting(node, candidates: candidates)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                }
            } else {
                // Flexible-height presentations (such as Lock Screen Live Activities
                // mirrored to the macOS menu bar) must hug their content rather than
                // expanding inside a GeometryReader.
                let candidates = CompactLayout.fittingCandidates(
                    node,
                    width: nil,
                    allowTightening: !typeSize.isAccessibilitySize,
                    compactHeight: isCompactHeight
                )
                fitting(node, candidates: candidates)
            }
        }
    }

    private func fitting(_ node: ViewNode, candidates: [FittingCandidate]) -> some View {
        let compact = CompactLayout(node)
        let fallbackInsets = scaledInsets(0.5)
        return ViewThatFits(in: .vertical) {
            ForEach(candidates.indices, id: \.self) { index in
                let candidate = candidates[index]
                render(candidate.node, compactChrome: candidate.compactChrome)
                    .padding(scaledInsets(candidate.insetScale))
            }
            if variant == .widgetLarge || variant == .widgetExtraLarge,
               let actions = compact.actionSummary(title: title) {
                render(actions, compactChrome: true)
                    .padding(fallbackInsets)
            }
            if supportsWideSummary {
                render(compact.wideSummary(title: title, includeControl: true), compactChrome: true)
                    .padding(fallbackInsets)
            }
            render(compact.summary(title: title, includeControl: true), compactChrome: true)
                .padding(fallbackInsets)
            Text(verbatim: title)
                .font(.headline)
                .lineLimit(2)
                .minimumScaleFactor(0.8)
                .padding(fallbackInsets)
        }
    }

    private func scaledInsets(_ scale: Double) -> EdgeInsets {
        guard contentInsets != EdgeInsets() else { return contentInsets }
        let verticalScale = max(0.35, min(1, scale))
        let horizontalScale = scale < 1 ? max(0.75, scale) : 1
        func adjust(_ value: CGFloat, factor: Double, minimum: CGFloat) -> CGFloat {
            guard value > 0 else { return 0 }
            return max(min(value, minimum), (value * factor).rounded())
        }
        return EdgeInsets(
            top: adjust(contentInsets.top, factor: verticalScale, minimum: 4),
            leading: adjust(contentInsets.leading, factor: horizontalScale, minimum: 12),
            bottom: adjust(contentInsets.bottom, factor: verticalScale, minimum: 4),
            trailing: adjust(contentInsets.trailing, factor: horizontalScale, minimum: 12)
        )
    }

    private func render(_ node: ViewNode, compactChrome: Bool) -> some View {
        OrbiPinView(
            node: node,
            variant: variant,
            surfaceId: surfaceId,
            interaction: interaction,
            context: context,
            compactChrome: compactChrome
        )
    }
}
