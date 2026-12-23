import AppIntents
import Foundation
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
                surfaceView(surface).privacySensitive(surface.script != nil)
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

    @ViewBuilder
    private func standardSurfaceView(_ surface: Surface, alignment: Alignment) -> some View {
        let content = OrbiPinFittingView(
            document: surface.view,
            variant: family.orbiVariant,
            title: surface.cardTitle ?? surface.title,
            surfaceId: surface.id,
            interaction: WidgetInteraction.make(surface: surface),
            context: .widget
        )
        .frame(
            maxWidth: .infinity,
            maxHeight: .infinity,
            alignment: alignment
        )
        let title = surface.cardTitle ?? surface.title
        if surface.script != nil {
            content.orbiCardAction(surface.view, variant: family.orbiVariant, title: title) { id, params in
                WidgetExtensionActionIntent(surface, id: id, params: params)
            }
        } else {
            content.orbiCardAction(surface.view, variant: family.orbiVariant, title: title) { id, params in
                OrbiPinActionIntent(surfaceId: surface.id, actionId: id, params: params)
            }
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

private enum LocalActionFailure: LocalizedError {
    case changed, failed

    var errorDescription: String? {
        switch self {
        case .changed: return String(localized: "widget.action.changed")
        case .failed: return String(localized: "widget.action.failed")
        }
    }
}

/// Only compiled into the widget extension. A local tap never needs a host
/// app, network connection, or per-family execution of the script.
struct WidgetExtensionActionIntent: AppIntent {
    static let title: LocalizedStringResource = "intent.action.title"
    static let isDiscoverable = false
    static let openAppWhenRun = false
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @Parameter(title: "Widget") var identifier: String
    @Parameter(title: "Action") var name: String
    @Parameter(title: "Parameters") var payload: String
    @Parameter(title: "Version") var revision: Int

    init() {}

    init(_ surface: Surface, id: String, params: [String: String]?) {
        identifier = surface.id
        revision = surface.version
        name = id
        payload = ActionPayload.encode(params)
    }

    func perform() async throws -> some IntentResult {
        guard let surface = SharedStore.shared.activeSurfaces().first(where: { $0.id == identifier }),
              surface.version == revision, surface.supportsWidget, surface.script != nil
        else { throw LocalActionFailure.changed }
        do {
            try WidgetRuntime.perform(surface, action: name, params: ActionPayload.decode(payload) ?? [:],
                                      fromWidget: true)
        } catch WidgetFailure.changed {
            throw LocalActionFailure.changed
        } catch {
            throw LocalActionFailure.failed
        }
        return .result()
    }
}

enum WidgetInteraction {
    static func make(surface: Surface) -> OrbiPinInteraction {
        func intent(_ id: String, params: [String: String]?) -> any AppIntent {
            if surface.script != nil { return WidgetExtensionActionIntent(surface, id: id, params: params) }
            return OrbiPinActionIntent(surfaceId: surface.id, actionId: id, params: params)
        }
        return OrbiPinInteraction(
            button: { node, _ in
                AnyView(
                    Button(intent: intent(node.actionId, params: node.params)) {
                        OrbiPinButtonLabel(node: node)
                    }
                    .orbiButtonStyle(node.resolvedStyle)
                )
            },
            toggle: { node, _ in
                var params = node.params ?? [:]
                if surface.script != nil { params["value"] = String(!node.isOn) }
                return AnyView(
                    Toggle(isOn: node.isOn, intent: intent(node.actionId, params: params)) {
                        OrbiPinToggleLabel(node: node)
                    }
                    .toggleStyle(.switch)
                    .tint(OrbiPalette.standard.brand)
                )
            }
        )
    }
}
