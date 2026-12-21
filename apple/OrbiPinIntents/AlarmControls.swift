#if os(iOS) && canImport(AlarmKit)
import AlarmKit
import AppIntents
import Foundation

@available(iOS 26, *)
struct OrbiPinAlarmMetadata: AlarmMetadata {
    let title: String
    let isTimer: Bool
}

@available(iOS 26, *)
struct OrbiPinTimerControl: LiveActivityIntent {
    static let title: LocalizedStringResource = "Timer"
    static let isDiscoverable = false
    static let openAppWhenRun = false

    @Parameter(title: "ID") var identifier: String
    @Parameter(title: "Action") var action: String

    init() {}

    init(_ id: UUID, action: String) {
        self.identifier = id.uuidString
        self.action = action
    }

    func perform() async throws -> some IntentResult {
        guard let id = UUID(uuidString: identifier) else { return .result() }
        let manager = AlarmManager.shared
        switch action {
        case "pause": try manager.pause(id: id)
        case "resume": try manager.resume(id: id)
        case "cancel": try manager.cancel(id: id)
        case "stop": try manager.stop(id: id)
        default: break
        }
        return .result()
    }
}
#endif
