import Foundation

/// Widgets can read the device credential through the App Group Keychain.
/// Preferences contain cached content and a device ID, never a bearer token.
public final class SharedStore: @unchecked Sendable {
    public static let appGroupIdentifier = "group.com.orbipin.app"
    public static let shared: SharedStore = SharedStore(
        defaults: UserDefaults(suiteName: appGroupIdentifier) ?? .standard,
        credentials: CredentialKeychain(.device), images: .shared
    )

    private enum Keys {
        static let deviceId = "orbipin.account.deviceId"
        static let surfaces = "orbipin.cachedSurfaces"
        static let lastSyncAt = "orbipin.lastSyncAt"
        static let appPushToken = "orbipin.appPushToken"
        static let uploadedAppPushToken = "orbipin.uploadedAppPushToken"
        static let widgetPushToken = "orbipin.widgetPushToken"
        static let uploadedWidgetPushToken = "orbipin.uploadedWidgetPushToken"
    }

    private let defaults: UserDefaults
    private let lock = NSLock()
    // Reuse the last decode across action checks. Always re-read the shared
    // bytes, since another process can change them without changing lastSyncAt.
    private var decoded: (data: Data, surfaces: [Surface])?

    private let credentials: CredentialStore
    private let images: ImageCache?

    init(defaults: UserDefaults, credentials: CredentialStore, images: ImageCache? = nil) {
        self.images = images
        self.defaults = defaults
        self.credentials = credentials
    }

    // Old self-hosted credentials belong to a different authority. Never send
    // them to the hosted service, even if that instance used the same domain.
    func removeLegacySession(privateCredentials: CredentialStore) {
        guard let server = defaults.string(forKey: "orbipin.serverURL") else { return }
        if let id = defaults.string(forKey: "orbipin.deviceId") {
            privateCredentials.clear(account: server + "#" + id)
        }
        defaults.removeObject(forKey: "orbipin.serverURL")
        defaults.removeObject(forKey: "orbipin.deviceId")
        defaults.removeObject(forKey: "orbipin.deviceToken")
        if deviceId == nil { clearAll() }
    }

    public var deviceId: String? { defaults.string(forKey: Keys.deviceId) }
    public var deviceToken: String? { deviceId.flatMap { credentials.read(account: $0) } }
    public var isSignedIn: Bool { deviceToken?.isEmpty == false }

    func saveSession(token: String, deviceId: String) throws {
        guard !token.isEmpty, !deviceId.isEmpty else { throw OrbiPinError.invalidResponse }
        if self.deviceId == deviceId, deviceToken == token { return }
        clearAll()
        guard credentials.save(token, account: deviceId) else { throw OrbiPinError.credentialStorage }
        // Publish the ID last so a widget can never use a new credential with old content.
        defaults.set(deviceId, forKey: Keys.deviceId)
    }

    // MARK: - Push tokens (pending upload state)

    public var appPushToken: String? {
        get { defaults.string(forKey: Keys.appPushToken) }
        set { setOrRemove(newValue, forKey: Keys.appPushToken) }
    }

    public var uploadedAppPushToken: String? {
        get { defaults.string(forKey: Keys.uploadedAppPushToken) }
        set { setOrRemove(newValue, forKey: Keys.uploadedAppPushToken) }
    }

    public var widgetPushToken: String? {
        get { defaults.string(forKey: Keys.widgetPushToken) }
        set { setOrRemove(newValue, forKey: Keys.widgetPushToken) }
    }

    public var uploadedWidgetPushToken: String? {
        get { defaults.string(forKey: Keys.uploadedWidgetPushToken) }
        set { setOrRemove(newValue, forKey: Keys.uploadedWidgetPushToken) }
    }

    public func pendingAppPushToken() -> String? {
        guard let token = appPushToken, token != uploadedAppPushToken else { return nil }
        return token
    }

    public func pendingWidgetPushToken() -> String? {
        guard let token = widgetPushToken, token != uploadedWidgetPushToken else { return nil }
        return token
    }

    // MARK: - Cached surfaces

    public var lastSyncAt: Date? {
        get { defaults.object(forKey: Keys.lastSyncAt) as? Date }
        set {
            if let newValue {
                defaults.set(newValue, forKey: Keys.lastSyncAt)
            } else {
                defaults.removeObject(forKey: Keys.lastSyncAt)
            }
        }
    }

    public func saveSurfaces(_ surfaces: [Surface]) {
        guard let data = try? JSONEncoder().encode(surfaces) else { return }
        lock.lock()
        let previous = decodeLocked()
        let device = deviceId
        defaults.set(data, forKey: Keys.surfaces)
        decoded = (data, surfaces)
        lock.unlock()
        guard self === SharedStore.shared, let device else { return }

        let scripts = surfaces.filter { $0.script != nil }
        let ids = Set(scripts.map(\.id))
        let old = Dictionary(previous.filter { $0.script != nil }.map { ($0.id, $0) },
                             uniquingKeysWith: { _, last in last })
        for id in old.keys where !ids.contains(id) {
            WidgetRuntime.discard(id, device: device)
        }

        // Precompute new or changed definitions off the UI thread. Concurrent
        // first reads coalesce under the same per-surface file lock.
        let changed = scripts.filter {
            $0.isActive && !$0.isPaused && (old[$0.id]?.script != $0.script ||
                old[$0.id]?.data != $0.data || old[$0.id]?.isPaused == true)
        }
        guard !changed.isEmpty else { return }
        Task.detached(priority: .utility) {
            for surface in changed where SharedStore.shared.deviceId == device {
                _ = try? WidgetRuntime.resolve(surface)
            }
        }
    }

    public func loadSurfaces() -> [Surface] {
        lock.lock()
        defer { lock.unlock() }
        return decodeLocked()
    }

    public func activeSurfaces() -> [Surface] {
        guard isSignedIn else { return [] }
        return loadSurfaces().filter { $0.isActive }
    }

    public func upsertSurface(_ surface: Surface) {
        lock.lock()
        defer { lock.unlock() }
        var list = decodeLocked()
        if let index = list.firstIndex(where: { $0.id == surface.id }) {
            list[index] = surface
        } else {
            list.append(surface)
        }
        encodeLocked(list)
    }

    public func removeSurface(id: String) {
        lock.lock()
        var list = decodeLocked()
        let device = deviceId
        list.removeAll { $0.id == id }
        encodeLocked(list)
        lock.unlock()
        if self === SharedStore.shared, let device { WidgetRuntime.discard(id, device: device) }
    }

    // MARK: - Lifecycle

    private func clearCredentials() {
        let previous = deviceId
        defaults.removeObject(forKey: Keys.deviceId)
        if let previous { credentials.clear(account: previous) }
        appPushToken = nil
        uploadedAppPushToken = nil
        widgetPushToken = nil
        uploadedWidgetPushToken = nil
    }

    public func clearAll() {
        clearCredentials()
        if self === SharedStore.shared { WidgetRuntime.clear() }
        images?.clear()
        lock.lock()
        defer { lock.unlock() }
        defaults.removeObject(forKey: Keys.surfaces)
        decoded = nil
        defaults.removeObject(forKey: Keys.lastSyncAt)
    }

    // MARK: - Private

    private func setOrRemove(_ value: String?, forKey key: String) {
        if let value, !value.isEmpty {
            defaults.set(value, forKey: key)
        } else {
            defaults.removeObject(forKey: key)
        }
    }

    private func decodeLocked() -> [Surface] {
        guard let data = defaults.data(forKey: Keys.surfaces) else {
            decoded = nil
            return []
        }
        if let decoded, decoded.data == data { return decoded.surfaces }
        decoded = nil
        guard let list = try? JSONDecoder().decode([Surface].self, from: data) else { return [] }
        decoded = (data, list)
        return list
    }

    private func encodeLocked(_ surfaces: [Surface]) {
        if let data = try? JSONEncoder().encode(surfaces) {
            defaults.set(data, forKey: Keys.surfaces)
        }
    }
}
