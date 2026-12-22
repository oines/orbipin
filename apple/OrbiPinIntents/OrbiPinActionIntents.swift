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

#if os(iOS)
typealias LocalIntentHost = LiveActivityIntent
#else
typealias LocalIntentHost = AppIntent
#endif

/// No user-configurable shortcuts, URL dispatch or remote action endpoint can
/// invoke this path. Changes to the displayed definition invalidate old taps.
struct LocalWidgetIntent: LocalIntentHost {
    static let title: LocalizedStringResource = "intent.action.title"
    static let isDiscoverable = false
    static let openAppWhenRun = false
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @Parameter(title: "Widget") var identifier: String
    @Parameter(title: "Action") var name: String
    @Parameter(title: "Parameters") var payload: String
    @Parameter(title: "Family") var family: String
    @Parameter(title: "Version") var revision: Int

    init() {}
    init(_ surface: Surface, id: String, params: [String:String]?, variant: ViewVariant) {
        identifier = surface.id
        revision = surface.version
        family = WidgetRuntime.familyName(variant)
        name = id
        payload = ActionPayload.encode(params)
    }

    func perform() async throws -> some IntentResult {
        guard let surface = SharedStore.shared.activeSurfaces().first(where: { $0.id == identifier }),
              surface.version == revision, surface.supportsWidget, surface.localWidget != nil else { throw IntentActionFailure() }
        do {
            try await WidgetRuntime.perform(surface, action:name, params: ActionPayload.decode(payload) ?? [:], family:family)
        } catch { throw IntentActionFailure() }
        return .result()
    }
}
