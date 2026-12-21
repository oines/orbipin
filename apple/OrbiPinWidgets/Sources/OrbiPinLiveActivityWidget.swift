import ActivityKit
import OrbiPinCore
import OrbiPinUI
import SwiftUI
import WidgetKit

struct OrbiPinLiveActivityWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: OrbiPinActivityAttributes.self) { context in
            lockScreenView(state: context.state)
                .widgetURL(WidgetLinks.surfaceURL(surfaceId: context.state.surfaceId))
        } dynamicIsland: { context in
            dynamicIslandContent(state: context.state)
                .widgetURL(WidgetLinks.surfaceURL(surfaceId: context.state.surfaceId))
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
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func dynamicIslandContent(state: OrbiPinActivityAttributes.ContentState) -> DynamicIsland {
        let document = state.view
        let interaction = LiveActivityInteraction.make()
        return DynamicIsland {
            DynamicIslandExpandedRegion(.leading) {
                OrbiPinFittingView(
                    document: document,
                    variant: .islandExpandedLeading,
                    title: state.title,
                    surfaceId: state.surfaceId,
                    interaction: interaction,
                    context: .liveActivity
                )
            }
            DynamicIslandExpandedRegion(.trailing) {
                OrbiPinFittingView(
                    document: document,
                    variant: .islandExpandedTrailing,
                    title: state.title,
                    surfaceId: state.surfaceId,
                    interaction: interaction,
                    context: .liveActivity
                )
            }
            DynamicIslandExpandedRegion(.center) {
                OrbiPinFittingView(
                    document: document,
                    variant: .islandExpandedCenter,
                    title: state.title,
                    surfaceId: state.surfaceId,
                    interaction: interaction,
                    context: .liveActivity
                )
            }
            DynamicIslandExpandedRegion(.bottom) {
                OrbiPinFittingView(
                    document: document,
                    variant: .islandExpandedBottom,
                    title: state.title,
                    surfaceId: state.surfaceId,
                    interaction: interaction,
                    context: .liveActivity
                )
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
