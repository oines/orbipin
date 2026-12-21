import OrbiPinCore
import SwiftUI
import WidgetKit

/// Widget configuration has a concrete return type. Choose a bundle at launch
/// so earlier systems retain the same widget kind and saved card selections.
@main
enum OrbiPinWidgetBundle {
    @MainActor static func main() {
        #if compiler(>=6.2)
        if #available(iOS 26, *) {
            PushBundle.main()
            return
        }
        #endif
        StandardBundle.main()
    }
}

private struct StandardBundle: WidgetBundle {
    var body: some Widget {
        OrbiPinSurfaceWidget()
        OrbiPinLiveActivityWidget()
    }
}

#if compiler(>=6.2)
@available(iOS 26, *)
private struct PushBundle: WidgetBundle {
    var body: some Widget {
        PushWidget()
        OrbiPinLiveActivityWidget()
        #if canImport(AlarmKit)
        AlarmCountdownWidget()
        #endif
    }
}

@available(iOS 26, *)
private struct PushWidget: Widget {
    var body: some WidgetConfiguration {
        OrbiPinSurfaceWidget().body.pushHandler(PushHandler.self)
    }
}

@available(iOS 26, *)
private struct PushHandler: WidgetPushHandler {
    func pushTokenDidChange(_ pushInfo: WidgetPushInfo, widgets: [WidgetInfo]) {
        let store = SharedStore.shared
        guard let credential = store.deviceToken else { return }
        let token = pushInfo.token.hexString
        store.widgetPushToken = token
        Task {
            let client = OrbiPinClient(baseURL: OrbiPinClient.serviceURL, token: credential, timeout: 5)
            do {
                try await client.registerPushToken(kind: .widget, token: token)
                if store.deviceToken == credential, store.widgetPushToken == token {
                    store.uploadedWidgetPushToken = token
                }
            } catch {
                // Pending token is retried by the app on next launch.
            }
        }
    }
}
#endif
