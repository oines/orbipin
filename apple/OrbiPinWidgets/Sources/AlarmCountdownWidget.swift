#if os(iOS) && canImport(AlarmKit)
import ActivityKit
import AlarmKit
import OrbiPinUI
import SwiftUI
import WidgetKit

/// This is AlarmKit's system-managed activity, separate from program cards.
@available(iOS 26, *)
struct AlarmCountdownWidget: Widget {
    typealias Context = ActivityViewContext<AlarmAttributes<OrbiPinAlarmMetadata>>

    var body: some WidgetConfiguration {
        ActivityConfiguration(for: AlarmAttributes<OrbiPinAlarmMetadata>.self) { context in
            HStack(spacing: 14) {
                VStack(alignment: .leading, spacing: 6) {
                    title(context)
                    clock(context).font(.title.bold())
                }
                Spacer(minLength: 0)
                actions(context)
            }
            .padding()
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.center) { title(context) }
                DynamicIslandExpandedRegion(.bottom) {
                    HStack {
                        clock(context).font(.title2.bold())
                        Spacer(minLength: 8)
                        actions(context)
                    }
                }
            } compactLeading: {
                symbol(context)
            } compactTrailing: {
                clock(context).font(.caption).frame(maxWidth: 62).minimumScaleFactor(0.65)
            } minimal: {
                symbol(context)
            }
            .contentMargins(.horizontal, OrbiActivityLayout.expandedHorizontal, for: .expanded)
            .contentMargins(.vertical, OrbiActivityLayout.expandedVertical, for: .expanded)
        }
    }

    private func title(_ context: Context) -> some View {
        HStack {
            symbol(context)
            Text(verbatim: context.attributes.metadata?.title ?? "OrbiPin").lineLimit(1)
        }
    }

    private func symbol(_ context: Context) -> some View {
        Image(systemName: context.attributes.metadata?.isTimer == true ? "timer" : "alarm.fill")
            .foregroundStyle(context.attributes.tintColor)
    }

    @ViewBuilder private func clock(_ context: Context) -> some View {
        switch context.state.mode {
        case .countdown(let countdown):
            let end = countdown.fireDate
            Text(timerInterval: min(countdown.startDate, end)...end, countsDown: true)
                .monospacedDigit().lineLimit(1)
        case .paused(let paused):
            let seconds = max(0, paused.totalCountdownDuration - paused.previouslyElapsedDuration)
            Text(Duration.seconds(seconds).formatted(.time(pattern: seconds >= 3600 ? .hourMinuteSecond : .minuteSecond)))
                .monospacedDigit().lineLimit(1)
        case .alert(let alert):
            Text(verbatim: String(format: "%02d:%02d", alert.time.hour, alert.time.minute)).monospacedDigit()
        @unknown default: EmptyView()
        }
    }

    @ViewBuilder private func actions(_ context: Context) -> some View {
        let timer = context.attributes.metadata?.isTimer == true
        switch context.state.mode {
        case .countdown:
            if timer { control(context, action: "pause", symbol: "pause.fill") }
            control(context, action: timer ? "cancel" : "stop", symbol: "stop.fill")
        case .paused:
            control(context, action: "resume", symbol: "play.fill")
            control(context, action: "cancel", symbol: "stop.fill")
        case .alert:
            control(context, action: "stop", symbol: "stop.fill")
        @unknown default: EmptyView()
        }
    }

    private func control(_ context: Context, action: String, symbol: String) -> some View {
        Button(intent: OrbiPinTimerControl(context.state.alarmID, action: action)) {
            Image(systemName: symbol).frame(width: 32, height: 32)
        }.buttonStyle(.bordered).buttonBorderShape(.circle)
    }
}
#endif
