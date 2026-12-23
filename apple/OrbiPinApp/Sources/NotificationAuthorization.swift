import SwiftUI
import UserNotifications

/// The system owns this choice for the installation, across sign-outs and upgrades.
@MainActor
final class NotificationAuthorization {
    static let shared = NotificationAuthorization()
    private var inFlight = false
    private let status: () async -> UNAuthorizationStatus
    private let request: (UNAuthorizationOptions) async throws -> Bool

    init(
        status: @escaping () async -> UNAuthorizationStatus = {
            await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
        },
        request: @escaping (UNAuthorizationOptions) async throws -> Bool = {
            try await UNUserNotificationCenter.current().requestAuthorization(options: $0)
        }
    ) {
        self.status = status
        self.request = request
    }

    func requestIfNeeded(while eligible: () -> Bool) async {
        guard !inFlight, eligible() else { return }
        inFlight = true
        defer { inFlight = false }

        // The app may have left the foreground or signed out during the read.
        guard await status() == .notDetermined, !Task.isCancelled, eligible() else { return }
        // A transient system failure can be retried by tapping again.
        _ = try? await request([.alert, .sound])
    }
}

/// Offer alerts in context. Reading the status never shows the system sheet.
struct NotificationSuggestion: View {
    @Environment(\.scenePhase) private var phase
    @State private var offer = false
    @State private var asking = false

    var body: some View {
        Group {
            if offer {
                Button {
                    asking = true
                    Task { @MainActor in
                        defer { asking = false }
                        await NotificationAuthorization.shared.requestIfNeeded { phase == .active }
                        offer = await SystemPermission.status("notifications") == .ask
                    }
                } label: {
                    Label("notifications.enable", systemImage: "bell.badge")
                }
                .disabled(asking)
            } else {
                Color.clear.frame(height: 0)
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
                    .accessibilityHidden(true)
            }
        }
        .task(id: phase) {
            if phase == .active { offer = await SystemPermission.status("notifications") == .ask }
        }
    }
}
