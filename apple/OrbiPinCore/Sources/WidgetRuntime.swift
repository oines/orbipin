import CryptoKit
import Foundation
internal import OrbiVM

public enum WidgetFailure: Error, LocalizedError, Sendable {
    case script(String), invalid(String), unavailable, changed

    public var errorDescription: String? {
        switch self {
        case .script(let message), .invalid(let message): return message
        case .unavailable: return "Local widget storage is unavailable."
        case .changed: return "The displayed widget has changed."
        }
    }
}

/// A local surface has a single action owner. There is no network or native
/// operation path in the VM. An action and its resulting view commit together.
public enum WidgetRuntime {
    public typealias State = [String: JSONValue]
    public static let changed = Notification.Name("OrbiPin.WidgetStateChanged")

    // Framework resources work in the app and widget extension. The server
    // preview engine embeds this same file, keeping both call contracts aligned.
    private final class Resources {}
    private static let bridge = Bundle(for: Resources.self).url(forResource: "invoke", withExtension: "js")
        .flatMap { try? String(contentsOf: $0, encoding: .utf8) }

    static func encode<T: Encodable>(_ value: T) throws -> Data {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return try encoder.encode(value)
    }

    struct Result {
        let state: State
        let view: ViewDocument
    }

    static func evaluate(_ surface: Surface, state: State, action: String? = nil,
                         params: [String: String] = [:], now: Date) throws -> Result {
        guard let source = surface.script, !source.isEmpty, !source.contains("\0"),
              source.utf8.count <= 32 * 1024, surface.programId == nil,
              !surface.presentations.contains(.liveActivity) else {
            throw WidgetFailure.invalid("Invalid local surface definition")
        }
        let data = surface.data ?? .object([:])
        guard case .object = data, try encode(data).count <= 65536, try encode(state).count <= 65536 else {
            throw WidgetFailure.invalid("data and state must be objects of at most 64 KiB")
        }
        var input: State = ["state": .object(state), "data": data,
                            "now": .number(floor(now.timeIntervalSince1970 * 1000))]
        if let action {
            guard !action.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, action.utf8.count <= 80,
                  params.count <= 16 || (params.count == 17 && params["value"] != nil),
                  params.allSatisfy({ $0.key.utf8.count <= 64 && $0.value.utf8.count <= 256 }) else {
                throw WidgetFailure.invalid("Invalid action identifier or parameters")
            }
            input["action"] = .string(action)
            input["params"] = .object(params.mapValues(JSONValue.string))
        }
        guard let bridge else { throw WidgetFailure.unavailable }
        let code = source + "\n;({render:typeof render === 'function' ? render : null," +
            "onAction:typeof onAction === 'function' ? onAction : null})"
        let json = String(decoding: try encode(input), as: UTF8.self)
        var failure: UnsafeMutablePointer<CChar>?
        defer { free(failure) }
        guard let output = orbi_run(code, bridge, json, &failure) else {
            throw WidgetFailure.script(failure.map { String(cString: $0) } ?? "Unable to run script")
        }
        defer { free(output) }
        let raw = Data(bytes: output, count: strlen(output))
        let result = try JSONDecoder().decode(State.self, from: raw)
        guard case .object(let next) = result["state"], try encode(next).count <= 65536,
              let document = result["view"] else {
            throw WidgetFailure.invalid("Invalid script result or state over 64 KiB")
        }
        return Result(state: next, view: try WidgetValidation.decode(document))
    }

    /// Offline sample and test entry points never touch durable device state.
    public static func render(_ surface: Surface, state: State, now: Date = Date()) throws -> ViewDocument {
        try evaluate(surface, state: state, now: now).view
    }

    public static func simulate(_ surface: Surface, action: String, params: [String: String] = [:],
                                state: State, now: Date = Date()) throws -> State {
        try evaluate(surface, state: state, action: action, params: params, now: now).state
    }

    public static func trial(_ surface: Surface, action: String, params: [String: String] = [:],
                             state: State, now: Date = Date()) throws -> (state: State, view: ViewDocument) {
        let result = try evaluate(surface, state: state, action: action, params: params, now: now)
        return (result.state, result.view)
    }

    public static func rendered(_ surface: Surface, state: State? = nil, now: Date = Date()) -> Surface {
        guard surface.script != nil else { return surface }
        if let state {
            var sample = surface
            if let view = try? render(surface, state: state, now: now) { sample.view = view }
            return sample
        }
        return (try? resolve(surface, now: now)) ?? surface
    }

    public static func resolve(_ surface: Surface, now: Date = Date()) throws -> Surface {
        guard surface.script != nil else { return surface }
        var resolved = surface
        resolved.view = try cache(for: surface).read(surface, now: now)
        return resolved
    }

    public static func perform(_ surface: Surface, action: String, params: [String: String] = [:],
                               fromWidget: Bool = false) throws {
        guard surface.script != nil, surface.isActive, !surface.isPaused,
              !fromWidget || surface.supportsWidget else { throw WidgetFailure.unavailable }
        let cache = try cache(for: surface, forAction: true, fromWidget: fromWidget)
        try cache.commit(surface, action: action, params: params, now: Date())
        DispatchQueue.main.async {
            NotificationCenter.default.post(name: changed, object: surface.id)
        }
    }

    // A tap can refresh several sizes. The timestamp is shared by every
    // presentation and expires, so a later periodic sync can fetch new data.
    public static func prefersLocalTimeline(_ surface: Surface, now: Date = Date()) -> Bool {
        guard surface.script != nil, let cache = try? cache(for: surface) else { return false }
        return cache.needsLocalTimeline(now: now)
    }

    private static var root: URL? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: SharedStore.appGroupIdentifier)?
            .appendingPathComponent("SurfaceViews", isDirectory: true)
    }

    private static func cache(for surface: Surface, forAction: Bool = false, fromWidget: Bool = false) throws -> WidgetCache {
        let store = SharedStore.shared
        guard let root, let device = store.deviceId, store.isSignedIn else { throw WidgetFailure.unavailable }
        return WidgetCache(root: root, device: device, id: surface.id) {
            guard store.deviceId == device,
                  let current = store.activeSurfaces().first(where: { $0.id == surface.id }),
                  current.version == surface.version, current.script == surface.script, current.data == surface.data,
                  current.programId == nil, !forAction || !current.isPaused,
                  !fromWidget || current.supportsWidget else { throw WidgetFailure.changed }
        }
    }

    static func discard(_ id: String, device: String) {
        guard let root else { return }
        WidgetCache(root: root, device: device, id: id).discard()
    }

    static func clear() {
        guard let root else { return }
        try? FileManager.default.removeItem(at: root)
        // Sign-out also clears progress from previously installed builds.
        let previous = root.deletingLastPathComponent().appendingPathComponent("LocalWidgets", isDirectory: true)
        try? FileManager.default.removeItem(at: previous)
    }
}

/// An atomic file is both the durable state and the last validated presentation.
/// Only writers take the per-surface lock. Never suspend while holding it.
struct WidgetCache {
    private struct Snapshot: Codable {
        let state: WidgetRuntime.State
        let view: ViewDocument
        let inputs: Data
        let deadline: Date?
        let lastAction: Date?
    }

    private struct SavedState: Decodable {
        let state: WidgetRuntime.State
    }

    // Picking a timeline policy must not decode and resolve the entire view
    // before the provider actually asks to display it.
    private struct Timing: Decodable {
        let deadline: Date?
        let lastAction: Date?
    }

    private let url: URL
    private let verify: () throws -> Void

    init(root: URL, device: String, id: String, verify: @escaping () throws -> Void = {}) {
        let name = Data(SHA256.hash(data: Data((device + "/" + id).utf8))).hexString
        url = root.appendingPathComponent(name)
        self.verify = verify
    }

    private func fingerprint(_ surface: Surface) throws -> Data {
        var hash = SHA256()
        hash.update(data: Data((surface.script ?? "").utf8))
        hash.update(data: Data([0]))
        hash.update(data: try WidgetRuntime.encode(surface.data ?? .object([:])))
        return Data(hash.finalize())
    }

    private func snapshot() throws -> Snapshot? {
        guard FileManager.default.fileExists(atPath: url.path) else { return nil }
        let data = try Data(contentsOf: url)
        return try JSONDecoder().decode(Snapshot.self, from: data)
    }

    func needsLocalTimeline(now: Date) -> Bool {
        guard let bytes = try? Data(contentsOf: url, options: .mappedIfSafe),
              let saved = try? JSONDecoder().decode(Timing.self, from: bytes) else { return false }
        if let deadline = saved.deadline, deadline <= now { return true }
        if let last = saved.lastAction, (0..<10).contains(now.timeIntervalSince(last)) { return true }
        return false
    }

    func read(_ surface: Surface, now: Date) throws -> ViewDocument {
        let key = try fingerprint(surface)
        if let saved = try? snapshot(), saved.inputs == key, (saved.deadline ?? .distantFuture) > now {
            return saved.view
        }
        return try commit(surface, now: now)
    }

    private func withLock<T>(_ body: () throws -> T) throws -> T {
        var directory = url.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var flags = URLResourceValues()
        flags.isExcludedFromBackup = true
        try directory.setResourceValues(flags)
        let fd = open(url.appendingPathExtension("lock").path, O_CREAT | O_RDWR, 0o600)
        guard fd >= 0 else { throw WidgetFailure.unavailable }
        defer { close(fd) }
        // A suspended sibling process must not indefinitely stall an extension.
        let end = DispatchTime.now() + .milliseconds(500)
        while flock(fd, LOCK_EX | LOCK_NB) != 0 {
            guard errno == EWOULDBLOCK, DispatchTime.now() < end else { throw WidgetFailure.unavailable }
            usleep(1_000)
        }
        return try body()
    }

    @discardableResult
    func commit(_ surface: Surface, action: String? = nil, params: [String: String] = [:],
                now: Date) throws -> ViewDocument {
        try withLock {
            try verify()
            let key = try fingerprint(surface)
            var state: WidgetRuntime.State = [:]
            do {
                if let previous = try snapshot() {
                    if action == nil, previous.inputs == key, (previous.deadline ?? .distantFuture) > now {
                        return previous.view
                    }
                    state = previous.state
                }
            } catch is DecodingError {
                // If a cache schema or a view changed, never throw away a
                // separately decodable counter, checklist or timer.
                let raw = try Data(contentsOf: url)
                state = (try? JSONDecoder().decode(SavedState.self, from: raw))?.state ?? [:]
            }
            let result = try WidgetRuntime.evaluate(surface, state: state, action: action, params: params, now: now)
            let next = Snapshot(state: result.state, view: result.view, inputs: key,
                                deadline: result.view.countdownDeadline(after: now),
                                lastAction: action == nil ? nil : now)
            let bytes = try JSONEncoder().encode(next)
            try verify()
            try bytes.write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            return next.view
        }
    }

    func discard() {
        try? withLock { try FileManager.default.removeItem(at: url) }
    }
}
