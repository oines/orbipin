import OrbiPinCore
import OrbiPinUI
import SwiftUI
import WidgetKit

struct OrbiPinSurfaceWidget: Widget {
    static let kind = "OrbiPinSurface"

    var body: some WidgetConfiguration {
        AppIntentConfiguration(
            kind: Self.kind,
            intent: OrbiPinWidgetConfigurationIntent.self,
            provider: OrbiPinTimelineProvider()
        ) { entry in
            OrbiPinWidgetEntryView(entry: entry)
        }
        .configurationDisplayName("OrbiPin")
        .description("widget.gallery.description")
        .supportedFamilies(Self.supportedFamilies)
    }

    /// Home Screen widgets exist on both iOS and macOS; Lock Screen accessory families are iOS-only.
    static var supportedFamilies: [WidgetFamily] {
        #if os(iOS)
        [
            .systemSmall,
            .systemMedium,
            .systemLarge,
            .systemExtraLarge,
            .accessoryCircular,
            .accessoryRectangular,
            .accessoryInline,
        ]
        #else
        [
            .systemSmall,
            .systemMedium,
            .systemLarge,
            .systemExtraLarge,
        ]
        #endif
    }
}

struct OrbiPinWidgetEntryView: View {
    @Environment(\.widgetFamily) private var family
    let entry: OrbiPinWidgetEntry

    private var isAccessory: Bool {
        #if os(iOS)
        switch family {
        case .accessoryCircular, .accessoryRectangular, .accessoryInline:
            return true
        default:
            return false
        }
        #else
        return false
        #endif
    }

    var body: some View {
        if isAccessory {
            content
                .containerBackground(.clear, for: .widget)
        } else {
            content
                .containerBackground(.fill.tertiary, for: .widget)
        }
    }

    @ViewBuilder
    private var content: some View {
        switch entry.status {
        case .surface:
            if let surface = entry.surface {
                surfaceView(surface)
            } else {
                messageView("widget.state.ended")
            }
        case .placeholder:
            Text(verbatim: "OrbiPin")
                .font(.system(.caption, design: .default, weight: .medium))
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .center)
        case .signedOut:
            messageView("widget.state.signedOut")
        case .empty:
            messageView("widget.state.empty")
        case .ended:
            messageView("widget.state.ended")
        case .paused:
            messageView("widget.state.paused")
        case .hidden:
            messageView("widget.state.hidden")
        }
    }

    @ViewBuilder
    private func surfaceView(_ surface: Surface) -> some View {
        let tapURL = WidgetLinks.widgetURL(for: surface, variant: family.orbiVariant)
        #if os(iOS)
        if family == .accessoryInline {
            OrbiPinInlineView(document: surface.view, fallbackText: surface.title)
                .frame(maxWidth: .infinity, alignment: .leading)
                .widgetURL(tapURL)
        } else {
            standardSurfaceView(surface, alignment: family == .accessoryCircular ? .center : .topLeading)
                .widgetURL(tapURL)
        }
        #else
        standardSurfaceView(surface, alignment: .topLeading)
            .widgetURL(tapURL)
        #endif
    }

    private func standardSurfaceView(_ surface: Surface, alignment: Alignment) -> some View {
        OrbiPinFittingView(
            document: surface.view,
            variant: family.orbiVariant,
            title: surface.cardTitle ?? surface.title,
            surfaceId: surface.id,
            interaction: WidgetInteraction.make(),
            context: .widget
        )
        .frame(
            maxWidth: .infinity,
            maxHeight: .infinity,
            alignment: alignment
        )
    }

    private func messageView(_ key: String) -> some View {
        Text(LocalizedStringKey(key))
            .font(.system(.subheadline, design: .default))
            .foregroundStyle(.secondary)
            .multilineTextAlignment(.center)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .center)
    }
}

extension WidgetFamily {
    var orbiVariant: ViewVariant {
        switch self {
        case .systemSmall: return .widgetSmall
        case .systemMedium: return .widgetMedium
        case .systemLarge: return .widgetLarge
        case .systemExtraLarge: return .widgetExtraLarge
        #if os(iOS)
        case .accessoryCircular: return .lockScreenCircular
        case .accessoryRectangular: return .lockScreenRectangular
        case .accessoryInline: return .lockScreenInline
        #endif
        default: return .widgetMedium
        }
    }
}

/// Interactive widget controls backed by the generic precompiled `OrbiPinActionIntent`,
/// which executes in the widget extension process and triggers a timeline reload.
enum WidgetInteraction {
    static func make() -> OrbiPinInteraction {
        OrbiPinInteraction(
            button: { node, surfaceId in
                AnyView(
                    Button(
                        intent: OrbiPinActionIntent(
                            surfaceId: surfaceId,
                            actionId: node.actionId,
                            params: node.params
                        )
                    ) {
                        OrbiPinButtonLabel(node: node)
                    }
                    .orbiButtonStyle(node.resolvedStyle)
                )
            },
            toggle: { node, surfaceId in
                AnyView(
                    Toggle(
                        isOn: node.isOn,
                        intent: OrbiPinActionIntent(
                            surfaceId: surfaceId,
                            actionId: node.actionId,
                            params: node.params
                        )
                    ) {
                        OrbiPinToggleLabel(node: node)
                    }
                    .toggleStyle(.switch)
                    .tint(OrbiPalette.standard.brand)
                )
            }
        )
    }
}
