import AppIntents
import Foundation
import OrbiPinCore

/// Generic precompiled intent for interactive widget buttons and toggles. It runs in
/// the widget extension process, posts `POST /api/v1/actions` and returns; WidgetKit
/// reloads the timeline after `perform()` completes.
struct OrbiPinActionIntent: AppIntent {
    static let title: LocalizedStringResource = LocalizedStringResource("intent.action.title")
    static let openAppWhenRun: Bool = false

    @Parameter(title: LocalizedStringResource("intent.parameter.surface"))
    var surfaceId: String
    @Parameter(title: LocalizedStringResource("intent.parameter.action"))
    var actionId: String
    @Parameter(title: LocalizedStringResource("intent.parameter.payload"))
    var payload: String

    init() {}

    init(surfaceId: String, actionId: String, params: [String: String]? = nil) {
        self.surfaceId = surfaceId
        self.actionId = actionId
        self.payload = ActionPayload.encode(params)
    }

    func perform() async throws -> some IntentResult {
        do {
            try await OrbiPinActionRunner.submit(surfaceId: surfaceId, actionId: actionId, payload: payload)
        } catch {
            throw IntentActionFailure()
        }
        return .result()
    }
}

/// Intent for buttons and toggles inside Live Activities. Per Apple's interactivity
/// documentation it conforms to `LiveActivityIntent` and executes in the app process.
#if os(iOS)
struct OrbiPinLiveActivityIntent: LiveActivityIntent {
    static let title: LocalizedStringResource = LocalizedStringResource("intent.action.title")
    static let openAppWhenRun: Bool = false

    @Parameter(title: LocalizedStringResource("intent.parameter.surface"))
    var surfaceId: String
    @Parameter(title: LocalizedStringResource("intent.parameter.action"))
    var actionId: String
    @Parameter(title: LocalizedStringResource("intent.parameter.payload"))
    var payload: String

    init() {}

    init(surfaceId: String, actionId: String, params: [String: String]? = nil) {
        self.surfaceId = surfaceId
        self.actionId = actionId
        self.payload = ActionPayload.encode(params)
    }

    func perform() async throws -> some IntentResult {
        do {
            try await OrbiPinActionRunner.submit(surfaceId: surfaceId, actionId: actionId, payload: payload)
        } catch {
            throw IntentActionFailure()
        }
        return .result()
    }
}
#endif


/// Let the host fail the intent and roll back any optimistic system toggle.
private struct IntentActionFailure: LocalizedError {
    var errorDescription: String? { String(localized: "action.retry") }
}
