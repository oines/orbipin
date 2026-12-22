import CryptoKit
import Foundation
internal import OrbiVM

public enum WidgetFailure: Error, Equatable {
    case script, unavailable, denied, invalid, busy, changed
}

private final class WidgetVM {
    private let vm: OpaquePointer
    private static let sdk = ["ui","widget"].compactMap { name in
        Bundle(for: WidgetVM.self).url(forResource: name, withExtension: "js")
            .flatMap { try? String(contentsOf: $0, encoding: .utf8) }
    }.joined(separator: "\n")

    init(_ definition: LocalWidgetDefinition) throws {
        guard definition.source.utf8.count <= 32768, !definition.source.contains("\0"),
              let vm = orbi_vm_new() else { throw WidgetFailure.invalid }
        self.vm = vm
        _ = try evaluate(Self.sdk + "\n" + definition.source + "\n;void 0")
    }

    deinit { orbi_vm_destroy(vm) }

    @discardableResult func evaluate(_ code: String) throws -> Data {
        guard let ptr = orbi_eval(vm, code) else { throw WidgetFailure.script }
        defer { free(ptr) }
        return Data(bytes: ptr, count: strlen(ptr))
    }

    func call(_ name: String, _ input: [String: JSONValue]) throws -> Data {
        let data = try JSONEncoder().encode(input)
        // Always parse JSON as data (including __proto__ keys).
        let quoted = try JSONEncoder().encode(String(decoding: data, as: UTF8.self))
        return try evaluate(name + "(JSON.parse(" + String(decoding: quoted, as: UTF8.self) + "))")
    }
}

public enum WidgetRuntime {
    public typealias State = [String: JSONValue]
    public typealias Operation = @MainActor (String, State, String) async throws -> JSONValue
    @MainActor public static var native: Operation?
    public static let changed = Notification.Name("OrbiPin.WidgetStateChanged")
    private static let families: [ViewVariant: String] = [
        .widgetSmall: "small", .widgetMedium: "medium", .widgetLarge: "large",
        .widgetExtraLarge: "extraLarge", .lockScreenCircular: "circular",
        .lockScreenRectangular: "rectangular", .lockScreenInline: "inline", .menuBar: "menuBar"
    ]

    private static func hash(_ text: String) -> String {
        SHA256.hash(data: Data(text.utf8)).map { String(format: "%02x", $0) }.joined()
    }

    private static var root: URL? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: SharedStore.appGroupIdentifier)?
            .appendingPathComponent("LocalWidgets", isDirectory: true)
    }

    static func discard(_ id:String) {
        if let url = file(id) {
            WidgetReload.clear(for: url)
            try? FileManager.default.removeItem(at:url)
            try? FileManager.default.removeItem(at:url.appendingPathExtension("lock"))
        }
    }

    static func clear() {
        if let root { try? FileManager.default.removeItem(at: root) }
    }

    private static func file(_ id: String) -> URL? {
        guard let root, let device = SharedStore.shared.deviceId else { return nil }
        return root.appendingPathComponent(hash(device + "/" + id))
    }

    private struct Snapshot: Codable {
        var state: State = [:]
        var receipt: String?
        var scope: String?

        mutating func prepare(_ definition: LocalWidgetDefinition) {
            let current = WidgetRuntime.scope(definition)
            // Never give a less privileged or differently networked revision
            // data that a prior script acquired under a different grant.
            if current != scope && receipt != nil { state = [:] }
            scope = current
        }
    }

    private static func snapshot(_ url: URL?) throws -> Snapshot {
        guard let url, FileManager.default.fileExists(atPath: url.path) else { return Snapshot() }
        return try JSONDecoder().decode(Snapshot.self, from: Data(contentsOf: url))
    }

    private static func scope(_ definition: LocalWidgetDefinition) -> String {
        hash((definition.hosts.sorted() + [""] + definition.operations.sorted()).joined(separator: "\0"))
    }

    static func restricted(_ definition: LocalWidgetDefinition) throws -> Bool {
        let ops = definition.operations
        let health = ops.contains { $0.hasPrefix("health.") }
        let home = ops.contains { $0.hasPrefix("home.") }
        if !health && !home && !ops.contains("device.storage") { return false }
        let safe = ["device.info","device.network","device.battery","device.storage","haptics.play"]
        guard definition.hosts.isEmpty, !(health && home), ops.allSatisfy({
            safe.contains($0) || $0.hasPrefix("health.") || $0.hasPrefix("home.")
        }) else { throw WidgetFailure.denied }
        return true
    }

    private static func receipt(_ definition: LocalWidgetDefinition) -> String? {
        if definition.hosts.isEmpty && definition.operations.isEmpty { return nil }
        return hash(([definition.source] + definition.hosts.sorted() + [""] + definition.operations.sorted()).joined(separator: "\0"))
    }

    public static func familyName(_ variant: ViewVariant) -> String { families[variant] ?? "medium" }

    public static func canRunInWidgetExtension(_ surface: Surface, action: String) -> Bool {
        surface.localWidget?.operations.isEmpty == true && !action.hasPrefix("cloud:")
    }

    public static func consumeLocalReload(_ surface: Surface, variant: ViewVariant) -> Bool {
        guard surface.supportsWidget, surface.localWidget != nil,
              let url = file(surface.id), let family = families[variant] else { return false }
        return WidgetReload.consume(for: url, revision: surface.version, family: family)
    }

    public static func needsConsent(_ surface: Surface) -> Bool {
        guard let def = surface.localWidget, let required = receipt(def) else { return false }
        return (try? snapshot(file(surface.id)).receipt) != required
    }

    public static func rendered(_ surface: Surface, detail: Bool = false, state: State? = nil,
                                variant: ViewVariant? = nil) -> Surface {
        guard let def = surface.localWidget, !surface.isPaused else { return surface }
        do {
            let protect = try restricted(def)
            let existing = try state == nil ? snapshot(file(surface.id)) : Snapshot()
            let hasConsent = receipt(def) == existing.receipt
            let saved = state ?? (hasConsent ? existing.state : [:])
            let vm = try WidgetVM(def)
            // Strip fetchable image URLs before any prefetch, including in
            // previews. A render must never be an implicit network grant.
            let allowImages = state == nil && hasConsent && !protect
            func safeContent(_ fields: State) throws -> State {
                if protect, case .string(let id) = fields["actionId"], id.hasPrefix("cloud:") { throw WidgetFailure.denied }
                if protect && (fields["type"] == .string("link") || fields["type"] == .string("map") || fields["type"] == .string("image")) {
                    throw WidgetFailure.denied
                }
                if protect, case .object(let bg) = fields["background"], bg["image"] != nil { throw WidgetFailure.denied }
                var result = fields
                if fields["type"] == .string("image") { result.removeValue(forKey:"url") }
                if case .object(let bg) = fields["background"], bg["image"] != nil {
                    result.removeValue(forKey:"background")
                }
                if case .array(let children) = fields["children"] {
                    result["children"] = .array(try children.map {
                        if case .object(let child) = $0 { return .object(try safeContent(child)) }
                        return $0
                    })
                }
                return result
            }
            func render(_ family: String) throws -> ViewNode {
                let input: State = ["state": .object(saved), "data":def.data, "family":.string(family)]
                let data = try vm.call("orbiRender", input)
                guard data.count <= (family == "detail" ? 262144 : 131072) else { throw WidgetFailure.invalid }
                let raw = try JSONDecoder().decode(State.self, from: data)
                var node = try ViewDocument.widgetNode(raw,detail:family == "detail",title:surface.title)
                if !allowImages { node.widget = try safeContent(raw) }
                return node
            }
            let primary = detail && def.detail ? "detail" : families[variant ?? .widgetMedium] ?? "medium"
            let root = try render(primary)
            var variants = ViewVariants()
            if !detail {
                for (key, family) in families where variant == nil || variant == key {
                    variants[key] = primary == family ? root : (try? render(family))
                }
            }
            var result = surface
            result.view = ViewDocument(version:3, root:root, variants:variants)
            for address in result.view.imageURLs() {
                guard let url = URL(string:address), url.scheme == "https", let host = url.host?.lowercased(),
                      def.hosts.contains(host), url.user == nil, url.password == nil, url.port == nil || url.port == 443
                else { throw WidgetFailure.denied }
            }
            return result
        } catch {
            var plain = surface
            plain.view = ViewDocument(root: ViewNode(kind:.text(TextNode(text:surface.title))))
            return plain
        }
    }

    public static func simulate(_ surface: Surface, action: String, params: [String:String] = [:],
                                state: State, family: String = "medium") async throws -> State {
        guard let def = surface.localWidget else { throw WidgetFailure.invalid }
        return try await run(def, action, params, state, family) { _,_ in throw WidgetFailure.denied }
    }

    public static func perform(_ surface: Surface, action: String, params: [String:String] = [:],
                               family: String = "medium", consent: Bool = false, enableOnly: Bool = false,
                               fromWidget: Bool = false) async throws {
        guard let def = surface.localWidget, let url = file(surface.id), surface.isActive, !surface.isPaused
        else { throw WidgetFailure.unavailable }
        let protect = try restricted(def)
        var directory = url.deletingLastPathComponent()
        try FileManager.default.createDirectory(at:directory,withIntermediateDirectories:true)
        var flags = URLResourceValues()
        flags.isExcludedFromBackup = true
        try directory.setResourceValues(flags)
        let fd = open(url.appendingPathExtension("lock").path, O_CREAT | O_RDWR, 0o600)
        guard fd >= 0 else { throw WidgetFailure.unavailable }
        defer { close(fd) }
        // The lock is per widget and process-independent. Never suspend the UI
        // thread while another tap, picker or network call is running.
        for i in 0...100 {
            if flock(fd, LOCK_EX | LOCK_NB) == 0 { break }
            if i == 100 { throw WidgetFailure.busy }
            try await Task.sleep(for:.milliseconds(10))
        }
        func verify() throws {
            guard url == file(surface.id), let current = SharedStore.shared.activeSurfaces().first(where: { $0.id == surface.id }),
                  !current.isPaused, !fromWidget || (current.supportsWidget && current.version == surface.version),
                  current.localWidget?.source == def.source,
                  current.localWidget?.hosts == def.hosts, current.localWidget?.operations == def.operations
            else { throw WidgetFailure.changed }
        }
        try verify()
        var saved = try snapshot(url)
        let required = receipt(def)
        if required != nil && !consent && saved.receipt != required { throw WidgetFailure.denied }
        saved.prepare(def)
        saved.receipt = required
        if !enableOnly, action.hasPrefix("cloud:") {
            guard !protect, let id = def.automationId, !id.isEmpty, action.utf8.count > 6,
                  let token = SharedStore.shared.deviceToken else { throw WidgetFailure.denied }
            let client = OrbiPinClient(baseURL: OrbiPinClient.serviceURL,token:token,timeout:8)
            var request = ActionRequest(surfaceId:surface.id,actionId:String(action.dropFirst(6)),
                                        params:params,requestId:UUID().uuidString)
            request.widgetVersion = surface.version
            WidgetReload.clear(for: url)
            let ack = try await client.submitAction(request)
            guard ack.triggered == true else { throw WidgetFailure.unavailable }
            if consent {
                try verify()
                try JSONEncoder().encode(saved).write(to:url, options:[.atomic,.completeFileProtectionUntilFirstUserAuthentication])
                await MainActor.run { NotificationCenter.default.post(name: changed, object: surface.id) }
            }
            return
        }
        let state = try await enableOnly ? saved.state : run(def,action,params,saved.state,family) { op, fields in
            try verify()
            if op == "http.fetch" { return try await WidgetHTTP.fetch(fields, hosts: def.hosts) }
            guard def.operations.contains(op), let native = await native else { throw WidgetFailure.denied }
            return try await native(op,fields,surface.id)
        }
        try verify()
        saved.state = state
        try JSONEncoder().encode(saved).write(to:url, options:[.atomic,.completeFileProtectionUntilFirstUserAuthentication])
        // The app requests a reload for every size. An intent targets its own size.
        WidgetReload.record(for: url, revision: surface.version, family: fromWidget ? family : nil)
        await MainActor.run { NotificationCenter.default.post(name: changed, object: surface.id) }
    }

    private static func run(_ def: LocalWidgetDefinition, _ action: String, _ params: [String:String],
                            _ state: State, _ family: String,
                            effect: (String, State) async throws -> JSONValue) async throws -> State {
        let vm = try WidgetVM(def)
        _ = try vm.call("orbiAction",["data":def.data,"state":.object(state),"family":.string(family),
                                       "action":.string(action),"params":.object(params.mapValues(JSONValue.string))])
        for i in 0...12 {
            try Task.checkCancellation()
            let raw = try vm.evaluate("orbiRead()")
            let msg = try JSONDecoder().decode(State.self, from:raw)
            if case .object(let result) = msg["state"] {
                guard raw.count <= 65536 else { throw WidgetFailure.invalid }
                return result
            }
            guard i < 12, case .string(let type) = msg["type"], case .object(let fields) = msg["params"],
                  raw.count <= 65536 else { throw WidgetFailure.script }
            let reply: State
            do {
                let value = try await effect(type, fields)
                reply = ["result":value]
            } catch WidgetFailure.denied { throw WidgetFailure.denied }
            catch { reply = ["error":.string(error.localizedDescription)] }
            _ = try vm.call("orbiStep",reply)
        }
        throw WidgetFailure.invalid
    }
}

/// WidgetKit does not identify the reason for a timeline refresh. Hand the
/// next matching timeline one local read after a successful state commit.
/// A later push or scheduled refresh must be able to fetch cloud changes.
enum WidgetReload {
    private struct Ticket: Codable {
        let revision: Int
        let family: String?
        let date: Date
    }

    // The state URL already includes the device and surface. Writers hold
    // its existing lock. Keep this hint separate from the durable JS state.
    static func record(for url: URL, revision: Int, family: String?, now: Date = Date()) {
        let ticket = Ticket(revision: revision, family: family, date: now)
        do {
            try JSONEncoder().encode(ticket).write(to: url.appendingPathExtension("reload"), options: .atomic)
        } catch {
            clear(for: url)
        }
    }

    static func clear(for url: URL) {
        try? FileManager.default.removeItem(at: url.appendingPathExtension("reload"))
    }

    static func consume(for url: URL, revision: Int, family: String, now: Date = Date()) -> Bool {
        let fd = open(url.appendingPathExtension("lock").path, O_RDWR)
        guard fd >= 0 else { return false }
        defer { close(fd) }
        guard flock(fd, LOCK_EX | LOCK_NB) == 0,
              let data = try? Data(contentsOf: url.appendingPathExtension("reload")) else { return false }
        guard let ticket = try? JSONDecoder().decode(Ticket.self, from: data),
              ticket.revision == revision, (0..<10).contains(now.timeIntervalSince(ticket.date)) else {
            clear(for: url)
            return false
        }
        guard ticket.family == nil || ticket.family == family else { return false }
        clear(for: url)
        return true
    }
}
