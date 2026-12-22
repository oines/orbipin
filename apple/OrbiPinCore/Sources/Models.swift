import Foundation

// MARK: - Surface

public enum Presentation: String, Codable, Hashable, Sendable {
    case widget
    case liveActivity = "live_activity"
}

public enum SurfaceStatus: String, Codable, Hashable, Sendable {
    case active
    case ended
}

public struct LocalWidgetDefinition: Codable, Hashable, Sendable {
    public var source: String
    public var data: JSONValue
    public var hosts: [String]
    public var operations: [String]
    public var detail: Bool
    public var automationId: String?

    public init(source: String, data: JSONValue = .object([:]), hosts: [String] = [],
                operations: [String] = [], detail: Bool = false, automationId: String? = nil) {
        self.source = source
        self.data = data
        self.hosts = hosts
        self.operations = operations
        self.detail = detail
        self.automationId = automationId
    }
}

public struct Surface: Codable, Equatable, Hashable, Identifiable, Sendable {
    public var id: String
    public var localWidget: LocalWidgetDefinition?
    public var programId: String?
    public var key: String?
    public var title: String
    public var presentations: [Presentation]
    public var view: ViewDocument
    public var status: SurfaceStatus
    public var version: Int
    public var expiresAt: String?
    public var createdAt: String
    public var updatedAt: String
    public var endedAt: String?
    /// Optional so existing servers and cached snapshots can be read without a migration.
    public var cardId: String?
    public var cardTitle: String?
    public var cardSymbol: String?
    public var removed: Bool?
    public var paused: Bool?
    public var programDisabled: Bool?
    public var locations: [String]?
    public var rule: String?
    public var permissions: CardPermissions?
    public var programName: String?

    public init(
        id: String,
        programId: String? = nil,
        key: String? = nil,
        title: String,
        presentations: [Presentation],
        view: ViewDocument,
        status: SurfaceStatus,
        version: Int,
        expiresAt: String? = nil,
        createdAt: String,
        updatedAt: String,
        endedAt: String? = nil
    ) {
        self.id = id
        self.programId = programId
        self.key = key
        self.title = title
        self.presentations = presentations
        self.view = view
        self.status = status
        self.version = version
        self.expiresAt = expiresAt
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.endedAt = endedAt
    }

    public var supportsWidget: Bool { isVisible(in: .widget) && presentations.contains(.widget) }
    public var supportsLiveActivity: Bool { isVisible(in: .liveActivity) && presentations.contains(.liveActivity) }
    public var hasLiveActivityVariants: Bool {
        guard let v = view.variants else { return false }
        return v.lockScreen != nil || v.islandMinimal != nil ||
            v.islandCompactLeading != nil || v.islandCompactTrailing != nil ||
            v.islandExpandedLeading != nil || v.islandExpandedTrailing != nil ||
            v.islandExpandedCenter != nil || v.islandExpandedBottom != nil
    }

    /// The server serializes absent timestamps as either `null` or an empty string.
    public var expiresAtDate: Date? { Self.nonEmpty(expiresAt).flatMap(ServerDate.parse) }
    public var endedAtDate: Date? { Self.nonEmpty(endedAt).flatMap(ServerDate.parse) }
    public var updatedAtDate: Date? { ServerDate.parse(updatedAt) }

    public var isExpired: Bool {
        guard let expiresAtDate else { return false }
        return expiresAtDate <= Date()
    }

    public var isActive: Bool { status == .active && !isExpired && removed != true }

    private static func nonEmpty(_ value: String?) -> String? {
        guard let value else { return nil }
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }
}

// MARK: - Device

public struct DeviceCapabilities: Codable, Equatable, Hashable, Sendable {
    public var widgets: Bool?
    public var liveActivities: Bool?
    public var dynamicIsland: Bool?
    public var lockScreen: Bool?
    public var menuBar: Bool?

    public init(
        widgets: Bool? = nil,
        liveActivities: Bool? = nil,
        dynamicIsland: Bool? = nil,
        lockScreen: Bool? = nil,
        menuBar: Bool? = nil
    ) {
        self.widgets = widgets
        self.liveActivities = liveActivities
        self.dynamicIsland = dynamicIsland
        self.lockScreen = lockScreen
        self.menuBar = menuBar
    }
}

public struct DevicePush: Codable, Equatable, Hashable, Sendable {
    public var app: Bool?
    public var widget: Bool?
    public var liveActivityStart: Bool?
    public var updatedAt: String?

    public init(app: Bool? = nil, widget: Bool? = nil, liveActivityStart: Bool? = nil, updatedAt: String? = nil) {
        self.app = app
        self.widget = widget
        self.liveActivityStart = liveActivityStart
        self.updatedAt = updatedAt
    }
}

public struct Device: Codable, Equatable, Hashable, Identifiable, Sendable {
    public var id: String
    public var name: String
    public var platform: String
    public var model: String?
    public var osVersion: String?
    public var capabilities: DeviceCapabilities?
    public var online: Bool?
    public var lastSeenAt: String?
    public var createdAt: String?
    public var revokedAt: String?
    public var push: DevicePush?
    public var isAdmin: Bool?
    public var canManage: Bool?

    public init(
        id: String,
        name: String,
        platform: String,
        model: String? = nil,
        osVersion: String? = nil,
        capabilities: DeviceCapabilities? = nil,
        online: Bool? = nil,
        lastSeenAt: String? = nil,
        createdAt: String? = nil,
        revokedAt: String? = nil,
        push: DevicePush? = nil,
        isAdmin: Bool? = nil,
        canManage: Bool? = nil
    ) {
        self.id = id
        self.name = name
        self.platform = platform
        self.model = model
        self.osVersion = osVersion
        self.capabilities = capabilities
        self.online = online
        self.lastSeenAt = lastSeenAt
        self.createdAt = createdAt
        self.revokedAt = revokedAt
        self.push = push
        self.isAdmin = isAdmin
        self.canManage = canManage
    }
}

// MARK: - Device state snapshot

/// Snapshot returned by `GET /api/v1/device/state`.
public struct ActiveSurface: Codable, Equatable, Hashable, Sendable {
    public var device: Device
    public var surfaces: [Surface]
    public var serverTime: String?

    public init(device: Device, surfaces: [Surface], serverTime: String? = nil) {
        self.device = device
        self.surfaces = surfaces
        self.serverTime = serverTime
    }
}

// MARK: - Event

public struct Event: Codable, Equatable, Hashable, Identifiable, Sendable {
    public var id: String
    public var type: String
    public var level: String?
    public var programId: String?
    public var surfaceId: String?
    public var deviceId: String?
    public var message: String?
    public var data: JSONValue?
    public var createdAt: String?

    public init(
        id: String,
        type: String,
        level: String? = nil,
        programId: String? = nil,
        surfaceId: String? = nil,
        deviceId: String? = nil,
        message: String? = nil,
        data: JSONValue? = nil,
        createdAt: String? = nil
    ) {
        self.id = id
        self.type = type
        self.level = level
        self.programId = programId
        self.surfaceId = surfaceId
        self.deviceId = deviceId
        self.message = message
        self.data = data
        self.createdAt = createdAt
    }
}

// MARK: - Requests & responses

public enum PushTokenKind: String, Codable, Hashable, Sendable {
    case app
    case widget
    case liveActivityStart = "live_activity_start"
}

public struct PushTokenRequest: Codable, Equatable, Sendable {
    public var kind: PushTokenKind
    public var token: String

    public init(kind: PushTokenKind, token: String) {
        self.kind = kind
        self.token = token
    }
}

/// How the current process learned about an activity. An observed activity
/// may have been started remotely or by an earlier app process.
public enum ActivityOrigin: String, Codable, Sendable {
    case local, observed
}

public struct LiveActivityRegistration: Codable, Equatable, Sendable {
    public var surfaceId: String
    public var activityId: String
    public var pushToken: String
    public var origin: ActivityOrigin?

    public init(surfaceId: String, activityId: String, pushToken: String, origin: ActivityOrigin? = nil) {
        self.surfaceId = surfaceId
        self.activityId = activityId
        self.pushToken = pushToken
        self.origin = origin
    }
}

public struct ActionRequest: Codable, Equatable, Sendable {
    public var widgetVersion: Int?
    public var surfaceId: String
    public var actionId: String
    public var params: [String: String]?
    public var requestId: String?

    public init(surfaceId: String, actionId: String, params: [String: String]? = nil, requestId: String? = nil) {
        self.surfaceId = surfaceId
        self.actionId = actionId
        self.params = params
        self.requestId = requestId
    }
}

public struct ActionResponse: Codable, Equatable, Sendable {
    public var eventId: String
    public var jobId: String?
    public var triggered: Bool?

    public init(eventId: String, jobId: String? = nil, triggered: Bool? = nil) {
        self.eventId = eventId
        self.jobId = jobId
        self.triggered = triggered
    }
}

public struct APIErrorEnvelope: Codable, Equatable, Sendable {
    public struct Payload: Codable, Equatable, Sendable {
        public var code: String
        public var message: String

        public init(code: String, message: String) {
            self.code = code
            self.message = message
        }
    }

    public var error: Payload

    public init(error: Payload) {
        self.error = error
    }
}
