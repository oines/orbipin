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

/// Keep the original intent name and parameters for previously archived buttons.
/// System operations need the app's native handlers on iOS.
struct LocalWidgetIntent: LocalIntentHost, LocalWidgetAction {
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

    func perform() async throws -> some IntentResult {
        try await runWidgetAction(requireExtensionSupport: false)
        return .result()
    }
}

/// App Intents must declare their own parameters. Both hosts bind a tap to
/// the displayed revision and recheck the signed-in device's current cache.
protocol LocalWidgetAction {
    init()
    var identifier: String { get set }
    var name: String { get set }
    var payload: String { get set }
    var family: String { get set }
    var revision: Int { get set }
}

extension LocalWidgetAction {
    init(_ surface: Surface, id: String, params: [String:String]?, variant: ViewVariant) {
        self.init()
        identifier = surface.id
        revision = surface.version
        family = WidgetRuntime.familyName(variant)
        name = id
        payload = ActionPayload.encode(params)
    }

    func runWidgetAction(requireExtensionSupport: Bool) async throws {
        guard let surface = SharedStore.shared.activeSurfaces().first(where: { $0.id == identifier }),
              surface.version == revision, surface.supportsWidget, surface.localWidget != nil,
              !requireExtensionSupport || WidgetRuntime.canRunInWidgetExtension(surface, action: name)
        else { throw IntentActionFailure() }
        do {
            try await WidgetRuntime.perform(surface, action: name, params: ActionPayload.decode(payload) ?? [:],
                                            family: family, fromWidget: true)
        } catch { throw IntentActionFailure() }
    }
}
