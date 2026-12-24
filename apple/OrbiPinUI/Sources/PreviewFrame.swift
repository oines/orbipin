import OrbiPinCore
import SwiftUI

// AppKit-backed controls cannot be snapshotted by ImageRenderer. Both the
// app and the CLI use these same read-only SwiftUI representations.
extension EnvironmentValues {
    @Entry public var orbiPreview = false
}

/// WidgetKit owns the outer mask. Keep the same content rectangle in the
/// extension and previews; a short Dynamic Island has near-semicircular ends.
public enum OrbiActivityLayout {
    public static let expandedHorizontal: CGFloat = 32
    public static let expandedVertical: CGFloat = 16
    public static let lockHorizontal: CGFloat = 16
    public static let lockVertical: CGFloat = 12
    public static let lockInsets = EdgeInsets(
        top: lockVertical,
        leading: lockHorizontal,
        bottom: lockVertical,
        trailing: lockHorizontal
    )
    static let expandedCenter: CGFloat = 134
    static let cameraHeight: CGFloat = 22
}

/// Shared point sizes and layout for in-app previews and offline snapshots.
public struct PreviewSize {
    public let variant: ViewVariant
    public let width, height, radius, padding: CGFloat

    var horizontal: CGFloat {
        switch variant {
        case .islandExpandedBottom: OrbiActivityLayout.expandedHorizontal
        case .lockScreen: OrbiActivityLayout.lockHorizontal
        default: padding
        }
    }

    var minimumHeight: CGFloat {
        switch variant {
        case .islandExpandedBottom: 100
        case .lockScreen: 64
        default: height
        }
    }

    init(_ variant: ViewVariant, _ width: CGFloat, _ height: CGFloat, radius: CGFloat, padding: CGFloat) {
        self.variant = variant
        self.width = width
        self.height = height
        self.radius = radius
        self.padding = padding
    }
}

public enum PreviewFamily: String, CaseIterable {
    case widget, accessory, activity, island, menu

    /// WidgetKit and ActivityKit may each receive their own document. Choose
    /// by the authored presentation, independently of the current visibility.
    public func surface(in card: Card) -> Surface? {
        switch self {
        case .widget, .accessory:
            card.members.first { $0.presentations.contains(.widget) }
        case .activity, .island:
            card.members.first { $0.presentations.contains(.liveActivity) }
                ?? card.members.first { $0.hasLiveActivityVariants }
        case .menu:
            card.members.first { $0.view.variants?.menuBar != nil } ?? card.primary
        }
    }

    var context: OrbiRenderContext {
        switch self {
        case .widget, .accessory: .widget
        case .activity, .island: .liveActivity
        case .menu: .menuBar
        }
    }

    // Lay out at representative point sizes before scaling down for a small
    // screen. A wide widget stays wide instead of reflowing like a small one.
    public var sizes: [PreviewSize] {
        switch self {
        case .widget:
            [
                PreviewSize(.widgetSmall, 170, 170, radius: 24, padding: 15),
                PreviewSize(.widgetMedium, 360, 170, radius: 24, padding: 16),
                PreviewSize(.widgetLarge, 360, 376, radius: 26, padding: 16),
                PreviewSize(.widgetExtraLarge, 720, 344, radius: 28, padding: 18),
            ]
        case .accessory:
            [
                PreviewSize(.lockScreenCircular, 80, 80, radius: 40, padding: 12),
                PreviewSize(.lockScreenRectangular, 170, 78, radius: 15, padding: 8),
                PreviewSize(.lockScreenInline, 288, 36, radius: 18, padding: 6),
            ]
        case .activity:
            [PreviewSize(.lockScreen, 360, 160, radius: 24, padding: OrbiActivityLayout.lockVertical)]
        case .island:
            [
                PreviewSize(.islandMinimal, 42, 42, radius: 21, padding: 7),
                PreviewSize(.islandCompactLeading, 286, 40, radius: 20, padding: 8),
                PreviewSize(.islandExpandedBottom, 366, 160, radius: 50, padding: OrbiActivityLayout.expandedVertical),
            ]
        case .menu:
            [PreviewSize(.menuBar, 310, 32, radius: 7, padding: 4)]
        }
    }

    public var preferred: PreviewSize { sizes.count > 1 ? sizes[1] : sizes[0] }
}

public struct PreviewFrame: View {
    let card: Card
    let surface: Surface
    let family: PreviewFamily
    let size: PreviewSize
    let interaction: OrbiPinInteraction?
    @Environment(\.colorScheme) private var colorScheme

    public init(card: Card, surface: Surface, family: PreviewFamily, size: PreviewSize,
                interaction: OrbiPinInteraction? = nil) {
        self.card = card
        self.surface = surface
        self.family = family
        self.size = size
        self.interaction = interaction
    }

    public var body: some View {
        if interaction == nil {
            frame
                .environment(\.openURL, OpenURLAction { _ in .discarded })
                .environment(\.orbiPreview, true)
                .allowsHitTesting(false)
                .disabled(true)
                .accessibilityElement(children: .combine)
        } else {
            frame
        }
    }

    private var frame: some View {
        content
            .padding(.horizontal, size.variant == .lockScreen ? 0 : size.horizontal)
            .padding(.vertical, size.variant == .lockScreen ? 0 : size.padding)
            .frame(width: size.width)
            .frame(minHeight: size.minimumHeight, maxHeight: size.height)
            .fixedSize(horizontal: false, vertical: true)
            .background(family == .island ? Color.black : OrbiPalette.cardBackground)
            .clipShape(RoundedRectangle(cornerRadius: size.radius, style: .continuous))
            .environment(\.colorScheme, family == .island ? .dark : colorScheme)
    }

    @ViewBuilder
    private var content: some View {
        switch size.variant {
        case .lockScreenInline:
            OrbiPinInlineView(document: surface.view, fallbackText: surface.title)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
        case .islandCompactLeading:
            HStack(spacing: 0) {
                render(.islandCompactLeading).frame(maxWidth: .infinity, alignment: .leading)
                Color.clear.frame(width: 104)
                render(.islandCompactTrailing).frame(maxWidth: .infinity, alignment: .trailing)
            }
        case .islandExpandedBottom:
            VStack(spacing: 4) {
                // The side slots flank the camera; center starts below it.
                // They share a band instead of stacking three full-width rows.
                ZStack(alignment: .top) {
                    if surface.view.variants?.islandExpandedLeading != nil || surface.view.variants?.islandExpandedTrailing != nil {
                        HStack(alignment: .top, spacing: 0) {
                            render(.islandExpandedLeading)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Color.clear.frame(width: OrbiActivityLayout.expandedCenter, height: 0)
                            render(.islandExpandedTrailing)
                                .frame(maxWidth: .infinity, alignment: .trailing)
                        }
                    }
                    if surface.view.variants?.islandExpandedCenter != nil {
                        render(.islandExpandedCenter)
                            .frame(maxWidth: OrbiActivityLayout.expandedCenter)
                            .padding(.top, OrbiActivityLayout.cameraHeight)
                    }
                }
                .frame(minHeight: OrbiActivityLayout.cameraHeight, alignment: .top)
                if surface.view.node(for: .islandExpandedBottom) != nil {
                    render(.islandExpandedBottom)
                }
            }
        case .menuBar where surface.view.variants?.menuBar == nil:
            Label(String(card.title.prefix(18)),
                  systemImage: OrbiSymbol.name(surface.cardSymbol, fallback: "rectangle.stack"))
                .lineLimit(1)
        case .lockScreen:
            render(.lockScreen, contentInsets: OrbiActivityLayout.lockInsets)
                .frame(maxWidth: .infinity, alignment: .leading)
        case .islandMinimal, .lockScreenCircular, .menuBar:
            render(size.variant)
        default:
            render(size.variant)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }

    private func render(_ variant: ViewVariant, contentInsets: EdgeInsets = EdgeInsets()) -> some View {
        OrbiPinFittingView(document: surface.view, variant: variant,
                           title: surface.cardTitle ?? surface.title, surfaceId: surface.id,
                           interaction: interaction ?? .none, context: family.context,
                           contentInsets: contentInsets)
    }
}
