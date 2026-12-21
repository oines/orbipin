import OrbiPinCore
import UIKit
import WidgetKit

@MainActor
final class AppModel {
    let session: DeviceSession
    let requests: RequestInbox
    private let liveActivities = LiveActivityManager()
    private let notifications = NotificationAuthorization()

    init() {
        let session = DeviceSession()
        self.session = session
        requests = RequestInbox(session: session)
        session.onRequestsChanged = { [weak self] in self?.requests.receive() }

        session.onSurfacesReplaced = { [weak self] surfaces in
            WidgetCenter.shared.reloadTimelines(ofKind: "OrbiPinSurface")
            self?.liveActivities.reconcile(activeSurfaces: surfaces)
        }
        session.onRevoked = { [weak self] in
            self?.requests.reset()
            WidgetCenter.shared.reloadTimelines(ofKind: "OrbiPinSurface")
            Task { await self?.liveActivities.stopAndEndAll() }
        }
        PushRegistrar.shared.onToken = { [weak self] hex in
            Task { @MainActor [weak self] in
                await self?.handleAppPushToken(hex)
            }
        }
    }

    // MARK: - Lifecycle

    func observeActivityTokens() {
        guard session.isSignedIn else { return }
        liveActivities.start()
    }

    func start() async {
        guard session.isSignedIn else { return }
        observeActivityTokens()
        guard UIApplication.shared.applicationState == .active else { return }
        liveActivities.enterForeground()
        session.start()
        PushRegistrar.shared.register()
        // Alert authorization must never gate widget or Live Activity registration.
        Task {
            await notifications.requestIfNeeded {
                session.isSignedIn && UIApplication.shared.applicationState == .active
            }
        }
        await uploadPendingPushTokens()
    }

    func enterBackground() {
        // Resident token observers remain useful. A connected WebSocket,
        // however, tells the service a foreground start is still possible.
        liveActivities.enterBackground()
        session.stopForegroundSync()
    }

    func disconnect() async {
        requests.reset()
        if session.isSignedIn { session.disconnect() }
        WidgetCenter.shared.reloadTimelines(ofKind: "OrbiPinSurface")
        await liveActivities.stopAndEndAll()
    }

    // MARK: - Push tokens

    private func handleAppPushToken(_ hex: String) async {
        guard session.isSignedIn else { return }
        session.store.appPushToken = hex
        await uploadPendingPushTokens()
    }

    private func uploadPendingPushTokens() async {
        let store = session.store
        guard let client = session.makeClient(timeout: 10) else { return }

        let device = store.deviceId
        if let token = store.pendingAppPushToken() {
            do {
                try await client.registerPushToken(kind: .app, token: token)
                guard store.deviceId == device else { return }
                store.uploadedAppPushToken = token
            } catch {
                // Retried on next connect / start.
            }
        }

        guard store.deviceId == device else { return }
        #if compiler(>=6.2)
        if #available(iOS 26, *), let info = await WidgetCenter.shared.currentPushInfo {
            guard store.deviceId == device else { return }
            store.widgetPushToken = info.token.hexString
        }
        #endif
        if let token = store.pendingWidgetPushToken() {
            do {
                try await client.registerPushToken(kind: .widget, token: token)
                guard store.deviceId == device else { return }
                store.uploadedWidgetPushToken = token
            } catch {
                // Retried on next connect / start.
            }
        }
    }
}
