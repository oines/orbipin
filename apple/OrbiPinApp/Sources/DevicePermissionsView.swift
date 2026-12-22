import AVFoundation
import CoreBluetooth
import CoreLocation
import EventKit
import MediaPlayer
import Speech
import SwiftUI
import UserNotifications
#if canImport(AlarmKit)
import AlarmKit
#endif

func systemPermissionTitle(_ key: String) -> String {
    NSLocalizedString(key, tableName: "DevicePermissions", comment: "")
}

enum SystemPermission: String {
    case ask, denied, restricted, allowed, limited, provisional, writeOnly, full
    case precise, approximate, preciseAlways, approximateAlways, servicesOff, unavailable, healthManaged

    var permitsOperation: Bool {
        switch self {
        case .allowed, .limited, .provisional, .full, .precise, .preciseAlways, .healthManaged: true
        default: false
        }
    }

    static func calendar(_ auth: EKAuthorizationStatus) -> Self {
        switch auth {
        case .notDetermined: .ask
        case .fullAccess: .full
        case .writeOnly: .writeOnly
        case .denied: .denied
        case .restricted: .restricted
        @unknown default: .unavailable
        }
    }

    @MainActor
    static func status(_ key: String) async -> Self {
        switch key {
        case "notifications":
            switch await UNUserNotificationCenter.current().notificationSettings().authorizationStatus {
            case .notDetermined: return .ask
            case .authorized: return .allowed
            case .denied: return .denied
            case .provisional: return .provisional
            case .ephemeral: return .limited
            @unknown default: return .unavailable
            }
        case "calendar": return calendar(EKEventStore.authorizationStatus(for: .event))
        case "reminders": return calendar(EKEventStore.authorizationStatus(for: .reminder))
        case "alarms":
            #if canImport(AlarmKit)
            if #available(iOS 26, *) {
                switch AlarmManager.shared.authorizationState {
                case .notDetermined: return .ask
                case .denied: return .denied
                case .authorized: return .allowed
                @unknown default: return .unavailable
                }
            }
            #endif
            return .unavailable
        case "location":
            guard await Task.detached(operation: { CLLocationManager.locationServicesEnabled() }).value else {
                return .servicesOff
            }
            let manager = CLLocationManager()
            switch manager.authorizationStatus {
            case .notDetermined: return .ask
            case .denied: return .denied
            case .restricted: return .restricted
            case .authorizedWhenInUse: return manager.accuracyAuthorization == .fullAccuracy ? .precise : .approximate
            case .authorizedAlways: return manager.accuracyAuthorization == .fullAccuracy ? .preciseAlways : .approximateAlways
            @unknown default: return .unavailable
            }
        case "camera":
            guard UIImagePickerController.isSourceTypeAvailable(.camera) else { return .unavailable }
            switch AVCaptureDevice.authorizationStatus(for: .video) {
            case .notDetermined: return .ask
            case .denied: return .denied
            case .authorized: return .allowed
            case .restricted: return .restricted
            @unknown default: return .unavailable
            }
        case "music":
            switch MPMediaLibrary.authorizationStatus() {
            case .notDetermined: return .ask
            case .denied: return .denied
            case .authorized: return .allowed
            case .restricted: return .restricted
            @unknown default: return .unavailable
            }
        case "bluetooth":
            switch CBManager.authorization {
            case .notDetermined: return .ask
            case .denied: return .denied
            case .allowedAlways: return .allowed
            case .restricted: return .restricted
            @unknown default: return .unavailable
            }
        case "speech":
            switch SFSpeechRecognizer.authorizationStatus() {
            case .notDetermined: return .ask
            case .denied: return .denied
            case .authorized: return .allowed
            case .restricted: return .restricted
            @unknown default: return .unavailable
            }
        default: return await OptionalSystems.status(key)
        }
    }
}

@MainActor
private final class DevicePermissions: NSObject, ObservableObject, @preconcurrency CLLocationManagerDelegate {
    @Published var states: [String: SystemPermission] = [:]
    @Published var busy = false
    @Published var failed = false
    private let location = CLLocationManager()

    let entries = [
        ("notifications", "bell"), ("calendar", "calendar"), ("reminders", "checklist"),
        ("alarms", "alarm"), ("location", "location"), ("camera", "camera"),
        ("music", "music.note"), ("bluetooth", "antenna.radiowaves.left.and.right"),
        ("speech", "waveform"), ("health", "heart"), ("home", "house")
    ].filter { key, _ in
        NativeOperations.capabilities.values.contains { $0.permission == key && $0.local }
    }

    func refresh() async {
        var result: [String: SystemPermission] = [:]
        for (key, _) in entries { result[key] = await SystemPermission.status(key) }
        guard !Task.isCancelled else { return }
        states = result
    }

    func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        Task { states["location"] = await SystemPermission.status("location") }
    }

    func request(_ key: String) async {
        guard !busy, UIApplication.shared.applicationState == .active else { return }
        busy = true
        defer { busy = false }
        do {
            switch key {
            case "notifications":
                _ = try await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])
            case "calendar": _ = try await EKEventStore().requestFullAccessToEvents()
            case "reminders": _ = try await EKEventStore().requestFullAccessToReminders()
            case "alarms":
                #if canImport(AlarmKit)
                if #available(iOS 26, *) { _ = try await AlarmManager.shared.requestAuthorization() }
                #endif
            case "location":
                // The permissions page never starts a location session.
                location.delegate = self
                location.requestWhenInUseAuthorization()
            case "camera": _ = await AVCaptureDevice.requestAccess(for: .video)
            case "music": _ = await MPMediaLibrary.requestAuthorization()
            case "speech":
                await withCheckedContinuation { continuation in
                    SFSpeechRecognizer.requestAuthorization { _ in continuation.resume() }
                }
            case "bluetooth": LocalBluetooth.shared.authorize()
            default: try await OptionalSystems.request(key)
            }
        } catch {
            if await SystemPermission.status(key) == .ask { failed = true }
        }
        await refresh()
    }
}

struct DevicePermissionsView: View {
    @StateObject private var model = DevicePermissions()
    @Environment(\.scenePhase) private var phase

    var body: some View {
        Form {
            Section {
                ForEach(model.entries, id: \.0) { key, symbol in
                    LabeledContent {
                        if let state = model.states[key] {
                            control(key, state)
                        } else { ProgressView() }
                    } label: {
                        Label {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(systemPermissionTitle(key))
                                Text(systemPermissionTitle(key + ".purpose"))
                                    .font(.footnote).foregroundStyle(.secondary)
                            }
                        } icon: { Image(systemName: symbol) }
                    }
                }
            } footer: {
                Text("footer", tableName: "DevicePermissions")
                if model.states["location"] == .servicesOff { Text("location.off", tableName: "DevicePermissions") }
                if model.states.values.contains(.restricted) { Text("restricted.hint", tableName: "DevicePermissions") }
            }
            if let url = URL(string: UIApplication.openSettingsURLString) {
                Link(destination: url) {
                    Label { Text("settings", tableName: "DevicePermissions") } icon: { Image(systemName: "gearshape") }
                }
            }
        }
        .disabled(model.busy)
        .navigationTitle(Text("title", tableName: "DevicePermissions"))
        .navigationBarTitleDisplayMode(.inline)
        .task(id: phase) {
            if phase == .active { await model.refresh() }
        }
        .alert("action.failed", isPresented: $model.failed) {
            Button("common.ok", role: .cancel) {}
        } message: { Text("action.retry", tableName: "DevicePermissions") }
    }

    @ViewBuilder private func control(_ key: String, _ state: SystemPermission) -> some View {
        let label = systemPermissionTitle(key == "home" && state == .ask ? "status.check" : "status." + state.rawValue)
        switch state {
        case .ask:
            Button(label) { Task { await model.request(key) } }
                .buttonStyle(.borderless).frame(minHeight: 44)
                .accessibilityLabel(systemPermissionTitle(key) + ", " + label)
        case .denied, .approximate, .approximateAlways, .writeOnly:
            let string = key == "notifications" ? UIApplication.openNotificationSettingsURLString : UIApplication.openSettingsURLString
            if let url = URL(string: string) {
                Link(destination: url) {
                    HStack(spacing: 4) {
                        Text(label)
                        Image(systemName: "arrow.up.forward").font(.caption)
                    }
                }
                .accessibilityLabel(systemPermissionTitle(key) + ", " + label)
                .accessibilityHint(Text("settings", tableName: "DevicePermissions"))
            }
        default:
            Text(label).foregroundStyle(.secondary)
        }
    }
}
