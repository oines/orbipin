import CoreBluetooth
import CoreLocation
import EventKit
import Foundation
import MediaPlayer
import OrbiPinCore
import Speech
import UIKit
import UserNotifications
#if canImport(AlarmKit)
import AlarmKit
#endif

/// Generated from server/internal/model. The app and JS host never use network
/// discovery to decide which native operations they may invoke.
struct SystemCapability: Codable, Sendable {
    let group: String
    let params: [String: String]
    let required: [String]?
    let batch: Bool
    let notes: String?
    var local: Bool
    let remote: Bool
    let foreground: Bool
    let permission: String?
    let minIOS: String
    var unavailable: String?

    var installedOS: Bool {
        let parts = minIOS.split(separator: ".").compactMap { Int($0) }
        guard let major = parts.first else { return false }
        return ProcessInfo.processInfo.isOperatingSystemAtLeast(.init(
            majorVersion: major, minorVersion: parts.dropFirst().first ?? 0, patchVersion: 0))
    }

    func validate(_ input: OperationFields) throws {
        guard input.keys.allSatisfy({ params[$0] != nil }),
              (required ?? []).allSatisfy({ input[$0] != nil && input[$0] != .null }) else {
            throw NativeOperationError.invalid
        }
        for (key, field) in input {
            if field == .null && ["recurrence", "notes", "url", "location", "timeZone", "due", "start"].contains(key) { continue }
            switch params[key] ?? "" {
            case "boolean": guard input.boolValue(key) != nil else { throw NativeOperationError.invalid }
            case "string[]": _ = try input.strings(key)
            case "integer[]", "integers 1..7 (Sunday=1)", "alert[]": _ = try input.arrayValue(key)
            case "rule or null": guard case .object = field else { throw NativeOperationError.invalid }
            case "RFC3339": _ = try input.dateValue(key)
            case "number", "positive number in meters": guard input.numericValue(key) != nil else { throw NativeOperationError.invalid }
            case let t where t.hasPrefix("integer ") || t == "nonpositive integer":
                _ = try input.intValue(key, range: Int.min...Int.max)
            default:
                guard let text = input.textValue(key), !(required?.contains(key) == true && text.isEmpty) else {
                    throw NativeOperationError.invalid
                }
                if let spec = params[key], spec.contains("|"), !spec.split(separator: "|").contains(Substring(text)) {
                    throw NativeOperationError.invalid
                }
            }
        }
    }
}

extension NativeOperations {
    nonisolated static let capabilities: [String: SystemCapability] = {
        guard let url = Bundle.main.url(forResource: "SystemCapabilities", withExtension: "json"),
              let data = try? Data(contentsOf: url),
              var table = try? JSONDecoder().decode([String: SystemCapability].self, from: data) else { return [:] }
        for (name, item) in table {
            if !item.installedOS {
                table[name]?.local = false
                table[name]?.unavailable = "iOS " + item.minIOS + "+"
            } else if ["weather", "health", "home"].contains(item.group) {
                let on = OptionalSystems.enabled(item.group)
                table[name]?.local = on
                table[name]?.unavailable = on ? nil : (item.unavailable ?? "requires signed app support")
            }
            #if targetEnvironment(simulator)
            if ["camera.capture", "phone.dial", "intelligence.generate"].contains(name)
                || ["music", "bluetooth"].contains(item.group) {
                table[name]?.local = false
                table[name]?.unavailable = "requires physical device"
            }
            #endif
        }
        return table
    }()

    nonisolated static func localCapabilities() -> JSONValue {
        guard let data = try? JSONEncoder().encode(capabilities),
              let result = try? JSONDecoder().decode(JSONValue.self, from: data) else { return .object([:]) }
        return result
    }

    /// Only the tap/intent path may call this. Never prompt from an intent or
    /// grant implicit access while building a timeline or preview.
    func executeLocal(type: String, params p: OperationFields, widgetID: String? = nil) async throws -> JSONValue {
        let result = try await runLocal(type: type, params: p, widgetID: widgetID)
        guard try JSONEncoder().encode(result).count <= 65_000 else { throw NativeOperationError.tooLarge }
        return result
    }

    private func runLocal(type: String, params p: OperationFields, widgetID: String?) async throws -> JSONValue {
        try Task.checkCancellation()
        guard let spec = Self.capabilities[type], spec.local else { throw NativeOperationError.unsupported }
        if spec.foreground && UIApplication.shared.applicationState != .active { throw NativeOperationError.foreground }
        try spec.validate(p)
        if let permission = spec.permission {
            try await OptionalSystems.prepareForTap(permission)
            let state = await SystemPermission.status(permission)
            if state == .unavailable { throw NativeOperationError.unsupported }
            guard state.permitsOperation else { throw NativeOperationError.permissions }
        }
        try Task.checkCancellation()
        if spec.foreground && UIApplication.shared.applicationState != .active { throw NativeOperationError.foreground }
        if type == "location.get" { return try await LocalPosition().read() }
        if spec.remote {
            // Reuse the original target snapshot and state checks without
            // manufacturing a remote request or asking for permission again.
            if !Self.isRead(type), p["id"] != nil {
                _ = try await performAuthorized(type, p, preview: true)
            }
            guard let result = try await performAuthorized(type, p, preview: false) else { throw NativeOperationError.save }
            return result
        }
        let file = try LocalAttachments.lookup(p, widgetID: widgetID)
        switch spec.group {
        case "device", "interaction", "maps", "notifications", "shortcuts":
            return try await LocalSystem.perform(type, p, widgetID: widgetID)
        case "files", "communication": return try await LocalPresentation.perform(type, p, owner: widgetID, file: file)
        case "music": return try LocalMedia.music(type, p)
        case "vision": return try await LocalMedia.vision(type, p, owner: widgetID, file: file)
        case "intelligence": return try await LocalIntelligence.perform(type, p, file: file)
        case "bluetooth": return try await LocalBluetooth.shared.perform(type, p, widgetID: widgetID)
        case "health", "weather", "home": return try await OptionalSystems.perform(type, p)
        default: throw NativeOperationError.unsupported
        }
    }
}
