import OrbiPinCore
import SwiftUI
import UIKit
import UserNotifications

@main
struct OrbiPinApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @Environment(\.scenePhase) private var scenePhase

    private var model: AppModel { appDelegate.model }

    var body: some Scene {
        WindowGroup {
            AccountView(session: model.session, links: appDelegate.links, start: model.start, disconnect: model.disconnect)
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .background { model.enterBackground() }
        }
    }
}

/// Receives the APNs device token from UIKit and hands it to `PushRegistrar`.
@MainActor
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    // A push-to-start wake can launch the process without creating a window.
    let model = AppModel()
    let links = LinkRouter()
    private var taps = NotificationTapHandler()

    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        model.observeActivityTokens()
        return true
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse
    ) async {
        if let tap = NotificationTap(response) { await handle(tap) }
    }

    func application(_ application: UIApplication, configurationForConnecting session: UISceneSession,
                     options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        if let response = options.notificationResponse, let tap = NotificationTap(response) {
            handle(tap)
        }
        // Do not hand SwiftUI its own AppSceneDelegate as a second delegate.
        // It installs the scene owner around the configuration we return.
        return UISceneConfiguration(name: nil, sessionRole: session.role)
    }

    private func handle(_ tap: NotificationTap) {
        let session = model.session
        taps.handle(tap, active: UIApplication.shared.applicationState == .active, links: links) { id in
            session.resumeAfterUnlock()
            guard session.isSignedIn, let client = session.makeClient(timeout: 10) else {
                throw OrbiPinError.missingCredentials
            }
            try await client.submitNotificationAction(notificationId: id)
        }
    }

    func applicationProtectedDataDidBecomeAvailable(_ application: UIApplication) {
        model.session.resumeAfterUnlock()
        model.observeActivityTokens()
    }

    func applicationDidEnterBackground(_ application: UIApplication) {
        model.enterBackground()
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        PushRegistrar.shared.didRegister(token: deviceToken)
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {
        PushRegistrar.shared.didFail()
    }
}

/// Bridges UIKit remote-notification registration to the app model.
final class PushRegistrar {
    static let shared = PushRegistrar()

    var onToken: ((String) -> Void)?
    private(set) var token: String?

    private init() {}

    func register() {
        DispatchQueue.main.async {
            UIApplication.shared.registerForRemoteNotifications()
        }
    }

    func didRegister(token data: Data) {
        let hex = data.hexString
        self.token = hex
        onToken?(hex)
    }

    func didFail() {
        // Registration can fail on simulators or without a push-capable profile.
    }
}
