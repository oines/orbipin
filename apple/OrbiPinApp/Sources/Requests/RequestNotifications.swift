#if canImport(AlarmKit)
import AlarmKit
#endif
import EventKit
import OrbiPinCore
import SwiftUI
import UserNotifications

/// Only the notification response delegate can authorize a quick action.
enum RequestNotifications {
    static let review = "orbipin.request.review"
    static let quick = "orbipin.request.quick"
    static let approve = "orbipin.request.approve"
    static let reject = "orbipin.request.reject"
    static let inspect = "orbipin.request.inspect"

    static func register() {
        let open = UNNotificationAction(identifier: inspect, title: requestText("inspect"), options: [.foreground])
        let accept = UNNotificationAction(identifier: approve, title: requestText("approve"),
                                          options: [.authenticationRequired])
        let decline = UNNotificationAction(identifier: reject, title: requestText("reject"),
                                           options: [.destructive, .authenticationRequired])
        UNUserNotificationCenter.current().setNotificationCategories([
            UNNotificationCategory(identifier: quick, actions: [accept, decline, open],
                                   intentIdentifiers: [], options: []),
            UNNotificationCategory(identifier: review, actions: [open, decline],
                                   intentIdentifiers: [], options: [])
        ])
    }

    @MainActor static var authorizedKinds: [String] {
        var kinds: [String] = []
        if EKEventStore.authorizationStatus(for: .event) == .fullAccess { kinds.append("calendar.event.create") }
        if EKEventStore.authorizationStatus(for: .reminder) == .fullAccess { kinds.append("reminder.create") }
        #if canImport(AlarmKit)
        if #available(iOS 26, *), AlarmManager.shared.authorizationState == .authorized {
            kinds += ["alarm.create", "timer.start"]
        }
        #endif
        return kinds
    }

    @MainActor static func enabledKinds() async -> [String] {
        let settings = await UNUserNotificationCenter.current().notificationSettings()
        switch settings.authorizationStatus {
        case .authorized, .provisional, .ephemeral: return authorizedKinds
        default: return []
        }
    }

    /// Snapshot identifiers before fetching the inbox so a newly arrived
    /// notification isn't accidentally removed by an older response.
    static func delivered() async -> [String: String] {
        let notifications = await UNUserNotificationCenter.current().deliveredNotifications()
        var ids: [String: String] = [:]
        for n in notifications {
            let request = n.request
            let tap = NotificationTap(action: UNNotificationDefaultActionIdentifier,
                                      remote: request.trigger is UNPushNotificationTrigger,
                                      id: request.identifier, payload: request.content.userInfo)
            if case let .request(id) = tap?.target { ids[request.identifier] = id.uuidString.lowercased() }
        }
        return ids
    }

    static func clear(_ delivered: [String: String], keeping pending: Set<String> = []) {
        let ids = delivered.compactMap { pending.contains($0.value) ? nil : $0.key }
        if !ids.isEmpty { UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: ids) }
    }
}

struct RequestNotificationDecision: Sendable {
    let id: String
    let declined: Bool
    private let key: String
    private let arguments: [String]

    init?(_ response: UNNotificationResponse) {
        let request = response.notification.request
        self.init(action: response.actionIdentifier, remote: request.trigger is UNPushNotificationTrigger,
                  payload: request.content.userInfo)
    }

    init?(action: String, remote: Bool, payload: [AnyHashable: Any]) {
        guard let aps = payload["aps"] as? [String: Any], let category = aps["category"] as? String,
              category == RequestNotifications.review || category == RequestNotifications.quick,
              let alert = aps["alert"] as? [String: Any],
              let tap = NotificationTap(action: UNNotificationDefaultActionIdentifier, remote: remote,
                                        id: "", payload: payload),
              case .request(let requestID) = tap.target else { return nil }
        id = requestID.uuidString.lowercased()
        declined = action == RequestNotifications.reject
        key = alert["loc-key"] as? String ?? ""
        arguments = alert["loc-args"] as? [String] ?? []
        guard declined || (action == RequestNotifications.approve && category == RequestNotifications.quick)
        else { return nil }
    }

    private static func canDisplay(_ text: String, limit: Int) -> Bool {
        !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && text.unicodeScalars.count <= limit
            && text.rangeOfCharacter(from: .controlCharacters.union(.newlines)) == nil
    }

    // The payload can never supply parameters to execute. Match everything
    // shown to the user against a fresh authenticated read, then claim by ID.
    func matches(_ item: DeviceRequest) -> Bool {
        guard item.id == id, item.isPending, !declined, item.items == nil, let p = item.params else { return false }
        let title = p.textValue("title")
        guard Self.canDisplay(item.source, limit: 32) else { return false }
        if let title, !Self.canDisplay(title, limit: 40) { return false }
        var values = [item.source]
        if let title { values.append(title) }
        let suffix: String
        switch item.type {
        case "timer.start":
            guard let seconds = try? p.intValue("durationSeconds", range: 1...31_536_000),
                  p.count == (title == nil ? 1 : 2) else { return false }
            suffix = title == nil ? "timer" : "namedTimer"
            values.append(String(seconds))
        case "alarm.create":
            guard title != nil, p.count == 2 else { return false }
            if let time = p.textValue("time") {
                let parts = time.split(separator: ":")
                guard parts.count == 2, parts.allSatisfy({ $0.count == 2 && $0.allSatisfy(\.isNumber) }),
                      let hour = Int(parts[0]), hour < 24, let minute = Int(parts[1]), minute < 60 else { return false }
                suffix = "alarmTime"
                values.append(time)
            } else if let at = p.textValue("at"), let date = ServerDate.parse(at), date > .now {
                suffix = "alarmAt"
                values.append(at)
            } else { return false }
        case "calendar.event.create":
            guard title != nil, p.count == 3, let start = p.textValue("start"), let end = p.textValue("end"),
                  let a = ServerDate.parse(start), let b = ServerDate.parse(end), b > a else { return false }
            suffix = "event"
            values += [start, end]
        case "reminder.create":
            guard title != nil else { return false }
            if let due = p.textValue("due"), p.count == 2, ServerDate.parse(due) != nil {
                suffix = "reminderDue"
                values.append(due)
            } else if p.count == 1 {
                suffix = "reminder"
            } else { return false }
        default:
            return false
        }
        return key == "request.quick." + suffix && arguments == values
    }
}

struct RequestNotificationSettings: View {
    @EnvironmentObject private var inbox: RequestInbox

    var body: some View {
        Section {
            Toggle(requestText("quick"), isOn: Binding(get: { inbox.quickEnabled }, set: inbox.setQuickEnabled))
            if inbox.quickSyncFailed {
                Button(requestText("quickRetry")) { inbox.receive() }
            }
        } footer: {
            Text(verbatim: requestText("quickExplanation"))
        }
        .onAppear { inbox.receive() }
    }
}
