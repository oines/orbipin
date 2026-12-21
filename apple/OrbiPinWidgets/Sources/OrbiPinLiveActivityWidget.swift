import ActivityKit
import OrbiPinCore
import OrbiPinUI
import SwiftUI
import WidgetKit

struct OrbiPinLiveActivityWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: OrbiPinActivityAttributes.self) { context in
            lockScreenView(state: context.state)
                .widgetURL(WidgetLinks.liveActivityURL(for: context.state.view, surfaceId: context.state.surfaceId))
        } dynamicIsland: { context in
            dynamicIslandContent(state: context.state)
                .widgetURL(WidgetLinks.liveActivityURL(for: context.state.view, surfaceId: context.state.surfaceId))
        }
    }

    private func lockScreenView(state: OrbiPinActivityAttributes.ContentState) -> some View {
        OrbiPinFittingView(
            document: state.view,
            variant: .lockScreen,
            title: state.title,
            surfaceId: state.surfaceId,
            interaction: LiveActivityInteraction.make(),
            context: .liveActivity
        )
        .padding(.horizontal, OrbiActivityLayout.lockHorizontal)
        .padding(.vertical, OrbiActivityLayout.lockVertical)
        .frame(maxWidth: .infinity, alignment: .leading)
        .orbiCardAction(state.view, variant: .lockScreen, title: state.title) { id, params in
            OrbiPinLiveActivityIntent(surfaceId: state.surfaceId, actionId: id, params: params)
        }
    }

    /// Only the Lock Screen and expanded regions host interactive controls.
    /// Compact and minimal presentations retain their surface or URL handoff.
    private func expanded(_ state: OrbiPinActivityAttributes.ContentState, _ variant: ViewVariant) -> some View {
        OrbiPinFittingView(
            document: state.view, variant: variant, title: state.title, surfaceId: state.surfaceId,
            interaction: LiveActivityInteraction.make(), context: .liveActivity
        )
        .orbiCardAction(state.view, variant: variant, title: state.title) { id, params in
            OrbiPinLiveActivityIntent(surfaceId: state.surfaceId, actionId: id, params: params)
        }
    }

    private func dynamicIslandContent(state: OrbiPinActivityAttributes.ContentState) -> DynamicIsland {
        let document = state.view
        let interaction = LiveActivityInteraction.make()
        return DynamicIsland {
            DynamicIslandExpandedRegion(.leading) {
                expanded(state, .islandExpandedLeading)
            }
            DynamicIslandExpandedRegion(.trailing) {
                expanded(state, .islandExpandedTrailing)
            }
            DynamicIslandExpandedRegion(.center) {
                expanded(state, .islandExpandedCenter)
            }
            DynamicIslandExpandedRegion(.bottom) {
                expanded(state, .islandExpandedBottom)
            }
        } compactLeading: {
            OrbiPinFittingView(
                document: document,
                variant: .islandCompactLeading,
                title: state.title,
                surfaceId: state.surfaceId,
                interaction: interaction,
                context: .liveActivity
            )
        } compactTrailing: {
            OrbiPinFittingView(
                document: document,
                variant: .islandCompactTrailing,
                title: state.title,
                surfaceId: state.surfaceId,
                interaction: interaction,
                context: .liveActivity
            )
        } minimal: {
            OrbiPinFittingView(
                document: document,
                variant: .islandMinimal,
                title: state.title,
                surfaceId: state.surfaceId,
                interaction: interaction,
                context: .liveActivity
            )
        }
        .contentMargins(.horizontal, OrbiActivityLayout.expandedHorizontal, for: .expanded)
        .contentMargins(.vertical, OrbiActivityLayout.expandedVertical, for: .expanded)
    }
}

/// Live Activity buttons and toggles use `LiveActivityIntent`, which the system runs
/// in the app process. Unsupported regions degrade to static controls in the renderer.
enum LiveActivityInteraction {
    static func make() -> OrbiPinInteraction {
        OrbiPinInteraction(
            button: { node, surfaceId in
                AnyView(
                    Button(
                        intent: OrbiPinLiveActivityIntent(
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
                        intent: OrbiPinLiveActivityIntent(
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
