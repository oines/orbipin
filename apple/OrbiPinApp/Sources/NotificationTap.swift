import OrbiPinCore
import UserNotifications

/// Delivery alone must never open a URL or invoke a program. Accept only an
/// explicit default tap on an ordinary remote alert, never a dismissal.
struct NotificationTap: Sendable {
    enum Target: Equatable, Sendable {
        case url(URL)
        case notification(UUID)
        case request(UUID)
    }

    let id: String
    let target: Target

    init?(_ response: UNNotificationResponse) {
        let request = response.notification.request
        self.init(action: response.actionIdentifier, remote: request.trigger is UNPushNotificationTrigger,
                  id: request.identifier, payload: request.content.userInfo)
    }

    init?(action: String, remote: Bool, id: String, payload: [AnyHashable: Any]) {
        guard remote,
              let aps = payload["aps"] as? [String: Any], aps["alert"] is [String: Any], aps["event"] == nil,
              let details = payload["orbipin"] as? [String: Any],
              let tap = details["onTap"] as? [String: Any], tap.count == 1 else { return nil }
        if action != UNNotificationDefaultActionIdentifier {
            guard action == RequestNotifications.inspect, tap["requestId"] != nil,
                  let category = aps["category"] as? String,
                  category == RequestNotifications.quick || category == RequestNotifications.review else { return nil }
        }
        if let raw = tap["url"] as? String, let url = WidgetLinks.destination(raw) {
            target = .url(url)
        } else if let raw = (tap["notificationId"] ?? tap["requestId"]) as? String,
                  raw != "00000000-0000-0000-0000-000000000000",
                  let uuid = UUID(uuidString: raw),
                  uuid.uuidString.lowercased() == raw.lowercased() {
            target = tap["requestId"] == nil ? .notification(uuid) : .request(uuid)
        } else {
            return nil
        }
        self.id = id
    }
}

/// The notification center and scene connection can deliver the same tap in
/// either order. Keep recent identities only in memory, across both callbacks.
@MainActor
struct NotificationTapHandler {
    private var recent: [String] = []

    mutating func handle(_ tap: NotificationTap, active: Bool, links: LinkRouter,
                         openRequest: @escaping @MainActor (UUID) -> Void = { _ in },
                         submit: @escaping @MainActor (UUID) async throws -> Void) {
        let key: String
        switch tap.target {
        case .url: key = "request/" + tap.id
        case .notification(let uuid): key = "notification/" + uuid.uuidString
        case .request(let uuid): key = "requestID/" + uuid.uuidString
        }
        guard !recent.contains(key) else { return }
        if recent.count == 32 { recent.removeFirst() }
        recent.append(key)

        switch tap.target {
        case .url(let url):
            links.receiveNotification(url)
        case .notification(let uuid):
            links.runAction(active: active) { try await submit(uuid) }
        case .request(let uuid):
            openRequest(uuid)
        }
    }
}
