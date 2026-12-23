import Combine
import Foundation

/// Shared app session. Card grouping, snapshot ordering, HTTP transport and
/// socket reconnection live outside this object and are testable independently.
@MainActor
public final class DeviceSession: ObservableObject {
    public enum Connection: Equatable, Sendable {
        case disconnected, connecting, connected, waiting
    }

    public let store: SharedStore

    @Published public private(set) var surfaces: [Surface] = []
    @Published public private(set) var device: Device?
    @Published public private(set) var management: ManagementClient?
    @Published public private(set) var managementStorageFailed = false
    @Published public private(set) var connection: Connection = .disconnected
    @Published public private(set) var lastSyncAt: Date?
    @Published public private(set) var isSignedIn: Bool = false
    @Published public private(set) var syncFailed = false
    public var cards: [Card] { Card.group(surfaces) }

    public var onSurfacesReplaced: (([Surface]) -> Void)?
    public var onRevoked: (() -> Void)?
    public var onRequestsChanged: (() -> Void)?

    private let socket = OrbiPinWebSocket()
    private let credentials: CredentialStore
    private var deviceRevision = 0
    private var terminating = false

    private var generation = UUID()
    private var refreshTask: Task<Void, Never>?
    private var needsRefresh = false
    private var state: SurfaceState
    private let snapshotLoader: (OrbiPinClient) async throws -> ActiveSurface

    public init(
        store: SharedStore = .shared,
        credentials: CredentialStore = CredentialKeychain(.management),
        snapshotLoader: @escaping (OrbiPinClient) async throws -> ActiveSurface = { try await $0.deviceState() }
    ) {
        self.store = store
        self.credentials = credentials
        self.snapshotLoader = snapshotLoader
        store.removeLegacySession(privateCredentials: credentials)
        state = SurfaceState(store.isSignedIn ? store.loadSurfaces() : [])
        surfaces = state.surfaces
        lastSyncAt = store.lastSyncAt
        isSignedIn = store.isSignedIn
        socket.onStateChange = { [weak self] status in self?.handleSocketState(status) }
        socket.onMessage = { [weak self] message in self?.handle(message) }
    }

    public func makeClient(timeout: TimeInterval = 12) -> OrbiPinClient? {
        guard let token = store.deviceToken else { return nil }
        return OrbiPinClient(baseURL: OrbiPinClient.serviceURL, token: token, timeout: timeout)
    }

    public func start() {
        guard isSignedIn else { return }
        // A returning app must reconcile ActivityKit even if the current
        // snapshot is identical to the one last displayed.
        hasPublished = false
        if connection == .disconnected { connectSocket() }
        Task { await refresh() }
    }

    /// Stop foreground presence without ending the signed-in device session.
    public func stopForegroundSync() {
        socket.stop()
    }

    /// A push can launch the process before the first unlock after a reboot.
    public func resumeAfterUnlock() {
        if !isSignedIn && store.isSignedIn {
            isSignedIn = true
        }
    }

    public func signIn(with proof: AppleProof, device: DeviceRegistration) async throws {
        guard !isSignedIn else { throw OrbiPinError.invalidResponse }
        let session = generation
        let http = OrbiPinClient(baseURL: OrbiPinClient.serviceURL)
        let response = try await http.signIn(with: proof, device: device)
        do {
            guard generation == session else { throw CancellationError() }
            try acceptSession(response)
        } catch {
            // A server-side registration exists even if the Keychain refused the write.
            let client = OrbiPinClient(baseURL: OrbiPinClient.serviceURL, token: response.token, timeout: 5)
            try? await client.signOut()
            throw error
        }
    }

    func acceptSession(_ response: AccountSession) throws {
        let id = response.device.id
        guard !isSignedIn, !response.token.isEmpty, !id.isEmpty,
              response.device.isAdmin == true, response.device.revokedAt?.isEmpty != false,
              !response.managementToken.isEmpty, response.managementToken != response.token else {
            throw OrbiPinError.invalidResponse
        }
        guard credentials.save(response.managementToken, account: id) else { throw OrbiPinError.credentialStorage }
        do {
            try store.saveSession(token: response.token, deviceId: id)
        } catch {
            credentials.clear(account: id)
            throw error
        }
        generation = UUID()
        isSignedIn = true
        applyDevice(response.device)
    }

    private func applyDevice(_ updated: Device) {
        guard updated.id == store.deviceId else { return }
        if updated.revokedAt?.isEmpty == false { revoke(); return }
        deviceRevision += 1
        device = updated
        guard updated.isAdmin == true else {
            management = nil
            return
        }
        guard management == nil else { return }
        guard let secret = credentials.read(account: updated.id), !secret.isEmpty else {
            managementStorageFailed = true
            return
        }
        managementStorageFailed = false
        management = ManagementClient(baseURL: OrbiPinClient.serviceURL, token: secret)
    }

    public func signOut() async throws {
        guard let client = makeClient(timeout: 8) else { throw OrbiPinError.missingCredentials }
        try await endSession {
            do { try await client.signOut() }
            catch OrbiPinError.server(status: 401, code: _, message: _) {
                // The server no longer accepts this device token.
            }
        }
    }

    public func deleteAccount(confirmedBy proof: AppleProof) async throws {
        guard let management else { throw OrbiPinError.missingCredentials }
        try await endSession { try await management.deleteAccount(confirmedBy: proof) }
    }

    func endSession(_ operation: () async throws -> Void) async throws {
        guard isSignedIn, !terminating else { throw OrbiPinError.missingCredentials }
        let session = generation
        terminating = true
        defer { terminating = false }
        try await operation()
        guard generation == session else { throw CancellationError() }
        disconnect()
    }

    public func refresh() async {
        guard isSignedIn, let client = makeClient() else { return }
        // A caller that joined an older pull still needs to see the result
        // of a request started after its change, even when the socket is late.
        if let refreshTask {
            needsRefresh = true
            await refreshTask.value
            return
        }
        let session = generation
        let task = Task { await pull(client: client, session: session) }
        refreshTask = task
        await task.value
    }

    private func pull(client: OrbiPinClient, session: UUID) async {
        guard generation == session else { return }
        defer { if generation == session { refreshTask = nil } }
        repeat {
            needsRefresh = false
            state.beginRefresh()
            let revision = deviceRevision
            do {
                let snapshot = try await snapshotLoader(client)
                guard generation == session else { return }
                guard snapshot.device.id == store.deviceId else { throw OrbiPinError.invalidResponse }
                // A socket demotion received during the pull takes precedence.
                if revision == deviceRevision { applyDevice(snapshot.device) }
                guard generation == session else { return }
                state.replace(with: snapshot.surfaces)
                syncFailed = false
                publishState()
            } catch {
                guard generation == session else { return }
                state.cancelRefresh()
                if case OrbiPinError.server(status: 401, code: _, message: _) = error {
                    revoke()
                    return
                }
                syncFailed = true
            }
        } while needsRefresh
    }

    /// A successful create already returned the authoritative surface. Merge
    /// it through the same ordering rules as a socket update.
    public func acceptInstalledSurface(_ surface: Surface) {
        guard isSignedIn, surface.isActive, surface.script != nil, surface.programId == nil else { return }
        if state.apply(surface) { publishState() }
    }

    @discardableResult
    public func submitAction(surfaceId: String, actionId: String, params: [String: String]? = nil) async throws -> ActionResponse {
        guard let client = makeClient(timeout: 10) else { throw OrbiPinError.missingCredentials }
        let session = generation
        let response = try await client.submitAction(
            ActionRequest(surfaceId: surfaceId, actionId: actionId, params: params, requestId: UUID().uuidString)
        )
        guard session == generation else { throw CancellationError() }
        // A 202 acknowledges the event. Reconcile the actual result via WS or a fallback pull.
        if connection != .connected {
            Task {
                try? await Task.sleep(for: .seconds(1))
                guard generation == session else { return }
                await refresh()
            }
        }
        return response
    }

    public func changeCard(id: String, change: CardChange) async throws {
        guard let client = makeClient() else { throw OrbiPinError.missingCredentials }
        let session = generation
        try await client.changeCard(id, change: change)
        guard generation == session else { throw CancellationError() }
        state.applyConfirmedChange(to: id, change: change)
        publishState()
        await refresh()
    }

    public func removeCard(id: String) async throws {
        guard let client = makeClient() else { throw OrbiPinError.missingCredentials }
        let session = generation
        try await client.removeCard(id)
        guard generation == session else { throw CancellationError() }
        state.applyConfirmedChange(to: id, change: nil)
        publishState()
        await refresh()
    }

    public func disconnect() {
        generation = UUID()
        refreshTask?.cancel()
        refreshTask = nil
        needsRefresh = false
        hasPublished = false
        socket.stop()
        if let id = store.deviceId { credentials.clear(account: id) }
        management = nil
        managementStorageFailed = false
        state = SurfaceState()
        surfaces = []
        device = nil
        connection = .disconnected
        lastSyncAt = nil
        syncFailed = false
        store.clearAll()
        isSignedIn = false
    }

    private func connectSocket() {
        guard let request = try? makeClient()?.socketRequest() else { return }
        socket.connect(request: request)
    }

    private func revoke() {
        // DELETE can revoke the old token before the HTTP
        // response arrives. Only the initiating operation may tear it down.
        guard !terminating else { return }
        disconnect()
        onRevoked?()
    }

    private func publishState() {
        let now = Date()
        lastSyncAt = now
        store.lastSyncAt = now
        guard surfaces != state.surfaces || !hasPublished else { return }
        hasPublished = true
        surfaces = state.surfaces
        store.saveSurfaces(surfaces)
        onSurfacesReplaced?(surfaces)
    }

    private var hasPublished = false

    private func handleSocketState(_ status: OrbiPinWebSocket.ConnectionState) {
        switch status {
        case .idle: connection = .disconnected
        case .connecting: connection = .connecting
        case .connected:
            connection = .connected
            Task { await refresh() }
        case .waiting:
            connection = .waiting
            // A revoked server credential can close the socket before hello.
            // The authenticated state endpoint distinguishes 401 from an outage.
            Task { await refresh() }
        }
    }

    func handle(_ message: ServerMessage) {
        guard isSignedIn else { return }
        switch message {
        case .hello, .event, .other:
            break
        case .surfaceUpdated(let surface):
            if state.apply(surface) { publishState() }
        case .surfaceEnded(let surface):
            if state.apply(surface, ended: true) { publishState() }
        case .deviceUpdated(let updated):
            applyDevice(updated)
        case .cardsChanged:
            NotificationCenter.default.post(name: .orbiProgramsChanged, object: self)
            Task { await refresh() }
        case .requestsChanged:
            onRequestsChanged?()
        }
    }
}
