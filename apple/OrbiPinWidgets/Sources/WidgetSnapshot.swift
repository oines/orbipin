import Foundation
import OrbiPinCore

/// Widgets can read the app's cache, but must not overwrite a newer socket
/// update or a subsequent sign-in while an extension request is in flight.
struct WidgetSnapshot {
    let surfaces: [Surface]
    let confirmed: Bool

    static func load(timeout: TimeInterval, store: SharedStore = .shared) async -> Self? {
        guard let token = store.deviceToken, let id = store.deviceId else { return nil }
        let client = OrbiPinClient(baseURL: OrbiPinClient.serviceURL, token: token, timeout: timeout)
        let started = Date()
        do {
            let response = try await client.deviceState()
            guard response.device.id == id, store.deviceId == id, store.deviceToken == token else { return nil }
            if let lastSync = store.lastSyncAt, lastSync > started {
                return Self(surfaces: store.activeSurfaces(), confirmed: false)
            }
            // Keep local intents on the same definition as the visible timeline.
            if response.surfaces.contains(where: { $0.localWidget != nil }) || store.loadSurfaces().contains(where: { $0.localWidget != nil }) {
                store.saveSurfaces(response.surfaces)
                store.lastSyncAt = started
            }
            return Self(surfaces: response.surfaces, confirmed: true)
        } catch OrbiPinError.server(status: 401, code: _, message: _) {
            return nil
        } catch {
            guard store.deviceId == id, store.deviceToken == token else { return nil }
            return Self(surfaces: store.activeSurfaces(), confirmed: false)
        }
    }
}
