import AppIntents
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
                surfaceView(surface).privacySensitive(surface.localWidget != nil)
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
            interaction: WidgetInteraction.make(surface: surface, variant: family.orbiVariant),
            context: .widget
        )
        .frame(
            maxWidth: .infinity,
            maxHeight: .infinity,
            alignment: alignment
        )
        .orbiCardAction(surface.view, variant: family.orbiVariant, title: surface.cardTitle ?? surface.title) { id, params in
            OrbiPinActionIntent(surfaceId: surface.id, actionId: id, params: params)
        }
    }

    private func messageView(_ key: String) -> some View {
        Text(LocalizedStringKey(key))
            .font(.system(.subheadline, design: .default))
            .foregroundStyle(.secondary)
            .multilineTextAlignment(.center)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .center)
    }
}

extension View {
    /// Use the full rendered label when possible. Keep independently interactive
    /// descendants above a separate backing target, never nested inside a button.
    @ViewBuilder func orbiCardAction<Intent: AppIntent>(
        _ document: ViewDocument, variant: ViewVariant, title: String,
        makeIntent: (String, [String: String]?) -> Intent
    ) -> some View {
        if case .action(let id, let params) = document.onTap,
           OrbiViewCapabilities.capabilities(for: variant).interactive,
           let node = document.compactNode(for: variant) {
            let intent = makeIntent(id, params)
            if node.containsControl {
                self.background {
                    Button(intent: intent) { Color.clear.contentShape(Rectangle()) }
                        .buttonStyle(.plain)
                        .accessibilityLabel(Text(verbatim: title))
                }
            } else {
                Button(intent: intent) { self.contentShape(Rectangle()) }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text(verbatim: title))
            }
        } else {
            self
        }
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

#if os(iOS)
/// Compiled only into the widget extension. Ordinary local taps can commit
/// state to the App Group without launching the host app.
struct WidgetExtensionActionIntent: AppIntent, LocalWidgetAction {
    static let title: LocalizedStringResource = "intent.action.title"
    static let isDiscoverable = false
    static let openAppWhenRun = false
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @Parameter(title: "Widget") var identifier: String
    @Parameter(title: "Action") var name: String
    @Parameter(title: "Parameters") var payload: String
    @Parameter(title: "Family") var family: String
    @Parameter(title: "Version") var revision: Int

    init() {}

    func perform() async throws -> some IntentResult {
        try await runWidgetAction(requireExtensionSupport: true)
        return .result()
    }
}
#endif

enum WidgetInteraction {
    static func make(surface: Surface, variant: ViewVariant) -> OrbiPinInteraction {
        if surface.localWidget != nil {
            let needsConsent = WidgetRuntime.needsConsent(surface)
            func intent(_ action: String, params: [String: String]?) -> any AppIntent {
                #if os(iOS)
                if WidgetRuntime.canRunInWidgetExtension(surface, action: action) {
                    return WidgetExtensionActionIntent(surface, id: action, params: params, variant: variant)
                }
                #endif
                return LocalWidgetIntent(surface, id: action, params: params, variant: variant)
            }
            func control(_ node: ButtonNode, _ label: AnyView) -> AnyView {
                if needsConsent, let url = WidgetLinks.surfaceURL(surfaceId: surface.id) {
                    return AnyView(Link(destination:url) { label })
                }
                return AnyView(Button(intent: intent(node.actionId, params: node.params)) { label }
                    .orbiButtonStyle(node.resolvedStyle))
            }
            return OrbiPinInteraction(custom: control, button: { node, _ in
                control(node, AnyView(OrbiPinButtonLabel(node:node)))
            }, toggle: { node, _ in
                if needsConsent, let url = WidgetLinks.surfaceURL(surfaceId:surface.id) {
                    return AnyView(Link(destination:url) { OrbiPinToggleLabel(node:node) })
                }
                return AnyView(Toggle(isOn: node.isOn, intent: intent(node.actionId, params: node.params)) {
                    OrbiPinToggleLabel(node:node)
                }.toggleStyle(.switch))
            })
        }
        return OrbiPinInteraction(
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
