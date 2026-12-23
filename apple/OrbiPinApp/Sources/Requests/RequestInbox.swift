import OrbiPinCore
import SwiftUI

@MainActor
final class RequestInbox: ObservableObject {
    @Published private(set) var pending: [DeviceRequest] = []
    @Published var opened: DeviceRequest?
    @Published var notice: String?
    @Published var submitting = false
    @Published var problem: String?

    private let session: DeviceSession
    private let journal: RequestJournal
    private var target: String?
    private var loading = false
    private var refreshAgain = false
    private var registeredQuick: [String]?
    @Published private(set) var quickEnabled = false
    @Published private(set) var quickSyncFailed = false
    private static let quickKey = "OrbiPin.quickRequestApproval.device"
    private var owner: String?
    private var revision = UUID()

    init(session: DeviceSession, journal: RequestJournal = RequestJournal()) {
        self.session = session
        self.journal = journal
    }

    func reset() {
        revision = UUID()
        owner = nil
        pending = []
        target = nil
        opened = nil
        submitting = false
        notice = nil
        problem = nil
        registeredQuick = nil
        quickEnabled = false
        quickSyncFailed = false
        UserDefaults.standard.removeObject(forKey: Self.quickKey)
        Task {
            let old = await RequestNotifications.delivered()
            if owner == nil { RequestNotifications.clear(old) }
        }
        journal.clear()
        NativeEventReferences.shared.clear()
    }

    private func valid(_ deviceID: String, _ generation: UUID) -> Bool {
        revision == generation && owner == deviceID && session.store.deviceId == deviceID
            && session.isSignedIn && session.management != nil
    }

    /// In the foreground a delivery only refreshes the inbox. A notification
    /// tap can arrive before the first authenticated device snapshot.
    func receive(_ id: String? = nil) {
        if let id, opened?.id != id { target = id }
        Task { await refresh() }
    }

    private func bind(to deviceID: String) {
        if let owner, owner != deviceID { reset() }
        owner = deviceID
        quickEnabled = UserDefaults.standard.string(forKey: Self.quickKey) == deviceID
    }

    func setQuickEnabled(_ enabled: Bool) {
        guard let owner, valid(owner, revision) else { return }
        quickEnabled = enabled
        UserDefaults.standard.set(enabled ? owner : nil, forKey: Self.quickKey)
        registeredQuick = nil
        receive()
    }

    func monitor(deviceID: String) async {
        guard !Task.isCancelled, session.store.deviceId == deviceID else { return }
        bind(to: deviceID)
        while !Task.isCancelled, session.store.deviceId == deviceID {
            await refresh()
            try? await Task.sleep(for: .seconds(opened == nil ? 60 : 10))
        }
    }

    func background() { registeredQuick = nil }

    func refresh() async {
        guard let deviceID = owner, let client = session.management, valid(deviceID, revision),
              UIApplication.shared.applicationState == .active, !submitting else { return }
        guard !loading else { refreshAgain = true; return }
        loading = true
        defer {
            loading = false
            if refreshAgain {
                refreshAgain = false
                receive()
            }
        }
        let generation = revision
        let quick = quickEnabled ? await RequestNotifications.enabledKinds() : []
        guard valid(deviceID, generation), !Task.isCancelled, !submitting else { return }
        if !quickEnabled && !quick.isEmpty { refreshAgain = true; return }
        if registeredQuick != quick {
            let kinds = NativeOperations.supportedTypes + ["location.get"]
            do {
                do {
                    try await client.registerRequests(kinds: kinds, quick: quick)
                    guard valid(deviceID, generation) else { return }
                    registeredQuick = quick
                    quickSyncFailed = false
                } catch OrbiPinError.server(409, "no_compatible_device", _) where UIDevice.current.userInterfaceIdiom == .phone {
                    // A v1 server only accepts iPhones and has no quick approvals.
                    guard valid(deviceID, generation) else { return }
                    try await client.registerRequests(kinds: kinds)
                    guard valid(deviceID, generation) else { return }
                    registeredQuick = []
                    quickSyncFailed = quickEnabled
                }
            } catch {
                guard valid(deviceID, generation) else { return }
                quickSyncFailed = true
                if target != nil { notice = AppMessage.forError(error) }
                // A registration failure must not block existing receipts
                // or the original pending inbox during a rolling upgrade.
            }
        }
        await retryReceipts(client: client, owner: deviceID, generation: generation)
        guard valid(deviceID, generation), !submitting else { return }
        do {
            let delivered = await RequestNotifications.delivered()
            guard valid(deviceID, generation), !submitting else { return }
            let requests = try await client.pendingRequests()
            guard valid(deviceID, generation), !submitting else { return }
            pending = requests.filter { $0.isPending }
            RequestNotifications.clear(delivered, keeping: Set(pending.map(\.id)))
            if let current = opened, !pending.contains(where: { $0.id == current.id }) {
                let remote = try await client.deviceRequest(id: current.id)
                guard valid(deviceID, generation), opened?.id == current.id, !submitting else { return }
                if !remote.isPending { finish(current, message: remote.unavailableMessage) }
            }
            guard let id = target, opened == nil, !submitting else { return }
            let item = try await client.deviceRequest(id: id)
            guard valid(deviceID, generation), id == target, !submitting, item.id == id else { return }
            target = nil
            if item.isPending {
                problem = nil
                opened = item
            } else {
                finish(item, message: item.unavailableMessage)
            }
        } catch {
            guard valid(deviceID, generation), !submitting else { return }
            if case OrbiPinError.server(status: 404, code: _, message: _) = error {
                if let current = opened { finish(current, message: requestText("unavailable")) }
                else if target != nil { target = nil; notice = requestText("unavailable") }
            } else if target != nil {
                target = nil
                notice = AppMessage.forError(error)
            }
        }
    }

    func open(_ request: DeviceRequest) {
        guard !submitting, opened == nil else { return }
        guard request.isPending else { finish(request, message: requestText("expired")); return }
        problem = nil
        opened = request
        receive()
    }

    func expire(_ request: DeviceRequest) {
        guard !submitting, opened?.id == request.id else { return }
        finish(request, message: requestText("expired"))
    }

    func expirePending() {
        if let opened, !opened.isPending { expire(opened) }
        pending.removeAll { !$0.isPending }
        receive()
    }

    func afterDismissal() {
        if target != nil { receive() }
    }

    /// An authenticated notification action can start the app with no scene.
    /// Re-fetch over the installation's management session. No notification
    /// field is used to perform a write, and a failure never replays a write.
    func respond(to decision: RequestNotificationDecision) async {
        guard !ProcessInfo.processInfo.isiOSAppOnMac else { return }
        session.resumeAfterUnlock()
        guard session.isSignedIn, let deviceID = session.store.deviceId else { return }
        if session.management == nil { await session.refresh() }
        guard session.store.deviceId == deviceID, let client = session.management else { return }
        if owner != deviceID { bind(to: deviceID) }
        let generation = revision
        guard valid(deviceID, generation), !submitting else { return }
        do {
            let item = try await client.deviceRequest(id: decision.id)
            guard valid(deviceID, generation), !submitting, item.id == decision.id else { return }
            guard item.isPending else { finish(item, message: item.unavailableMessage); return }
            if decision.declined {
                await reject(item, notification: true)
            } else if opened == nil, quickEnabled, UIApplication.shared.isProtectedDataAvailable,
                      decision.matches(item), RequestNotifications.authorizedKinds.contains(item.type) {
                let submission = RequestSubmission(request: item, selection: .write(item.inputs, [0]))
                await confirm(submission, using: NativeOperations(), success: requestFormat("done", item.action),
                              notification: true)
            }
            if valid(deviceID, generation) { receive(item.id) }
        } catch {
            if valid(deviceID, generation) { receive(decision.id) }
        }
    }

    func reject(_ request: DeviceRequest, notification: Bool = false) async {
        guard let client = session.management, let deviceID = owner, !submitting,
              notification || opened?.id == request.id, valid(deviceID, revision) else { return }
        let generation = revision
        submitting = true
        problem = nil
        defer { if generation == revision { submitting = false } }
        do {
            let item = try await client.resolveRequest(id: request.id, receipt: DeviceReceipt(status: "rejected"))
            guard valid(deviceID, generation) else { return }
            finish(request, message: item.status == "rejected" ? requestText("rejected") : item.unavailableMessage)
        } catch {
            if valid(deviceID, generation) { failed(error, request: request) }
        }
    }

    func confirm(_ submission: RequestSubmission, using operations: NativeOperations, success: String,
                 notification: Bool = false) async {
        let item = submission.request
        guard !submitting, let client = session.management, let deviceID = owner, notification ? opened == nil : opened == item,
              valid(deviceID, revision) else { return }
        guard item.isPending else { expire(item); return }
        let generation = revision
        submitting = true
        problem = nil
        defer { if generation == revision { submitting = false } }
        let claimID = UUID().uuidString.lowercased()
        do {
            guard try !journal.contains(item.id) else { finish(item, message: requestText("unknown")); return }
            let claimed = try await client.claimRequest(id: item.id, claimId: claimID)
            guard valid(deviceID, generation) else { return }
            guard claimed.id == item.id, claimed.status == "executing" else {
                finish(item, message: claimed.unavailableMessage)
                return
            }
            guard claimed.type == item.type, claimed.params == item.params, claimed.items == item.items,
                  claimed.source == item.source, claimed.sourceType == item.sourceType,
                  claimed.reason == item.reason, claimed.deadline > .now else {
                // A renamed requester or changed prompt isn't what the user
                // reviewed. Report that no operation ran instead of executing it.
                _ = try? await client.resolveRequest(id: item.id,
                    receipt: DeviceReceipt(claimId: claimID, status: "failed", error: "conflict"))
                if valid(deviceID, generation) { finish(item, message: requestText("unavailable")) }
                return
            }
            var entry = RequestJournal.Entry(deviceID: deviceID, requestID: item.id,
                                             until: claimed.deadline)
            do {
                // A durable marker is required before the first external write.
                try journal.record(entry)
            } catch {
                _ = try? await client.resolveRequest(id: item.id,
                    receipt: DeviceReceipt(claimId: claimID, status: "failed", error: "storage"))
                if valid(deviceID, generation) { finish(item, message: requestText("storage")) }
                return
            }
            let receipt = await submission.run(claimID: claimID) { type, fields in
                // Once claimed, the receipt deadline supersedes the review deadline.
                guard self.valid(deviceID, generation), claimed.deadline > .now else { throw CancellationError() }
                if notification {
                    guard self.quickEnabled, UIApplication.shared.isProtectedDataAvailable,
                          RequestNotifications.authorizedKinds.contains(type) else {
                        throw NativeOperationError.permissions
                    }
                    return try await operations.executeApprovedNotification(type: type, params: fields)
                }
                guard self.opened == item, UIApplication.shared.applicationState == .active else {
                    throw CancellationError()
                }
                return try await operations.execute(type: type, params: fields)
            }
            guard valid(deviceID, generation) else { return }
            entry.receipt = receipt
            // If persisting fails after a system write, still try delivery now.
            let stored = (try? journal.record(entry)) != nil
            do {
                let result = try await client.resolveRequest(id: item.id, receipt: receipt)
                guard valid(deviceID, generation), result.id == item.id else { return }
                journal.discard(item.id)
                guard result.status == receipt.status else { finish(item, message: result.unavailableMessage); return }
                finish(item, message: receipt.completionMessage(success: success))
            } catch {
                guard valid(deviceID, generation) else { return }
                finish(item, message: requestText(stored ? "delayed" : "unknown"))
            }
        } catch {
            if valid(deviceID, generation) { failed(error, request: item) }
        }
    }

    private func failed(_ error: Error, request: DeviceRequest) {
        switch error {
        case OrbiPinError.server(404, _, _), OrbiPinError.server(409, _, _), OrbiPinError.server(410, _, _):
            finish(request, message: requestText("unavailable"))
        default:
            problem = AppMessage.forError(error)
        }
    }

    private func finish(_ request: DeviceRequest, message: String) {
        revision = UUID()
        submitting = false
        pending.removeAll { $0.id == request.id }
        if target == request.id { target = nil }
        Task {
            let notifications = await RequestNotifications.delivered()
            RequestNotifications.clear(notifications.filter { $0.value == request.id })
        }
        if opened?.id == request.id { opened = nil }
        notice = message
    }

    private func retryReceipts(client: ManagementClient, owner: String, generation: UUID) async {
        for entry in journal.pending(deviceID: owner) {
            guard valid(owner, generation), !submitting, !Task.isCancelled else { return }
            guard let receipt = entry.receipt else { continue }
            do {
                let result = try await client.resolveRequest(id: entry.requestID, receipt: receipt)
                guard valid(owner, generation), result.id == entry.requestID else { return }
                journal.discard(entry.requestID)
            } catch OrbiPinError.server(let status, _, _) where [404, 409, 410].contains(status) {
                guard valid(owner, generation) else { return }
                journal.discard(entry.requestID)
            } catch { return }
        }
    }
}

private extension DeviceReceipt {
    func completionMessage(success: String) -> String {
        if status == "failed" {
            return error.flatMap(NativeOperationError.init(rawValue:))?.localizedDescription ?? requestText("failed")
        }
        if status == "partial", case .array(let items) = data {
            let status = items.compactMap { row -> String? in
                guard case .object(let fields) = row else { return nil }
                return fields.textValue("status")
            }
            if status.contains("partial") { return requestText("alertsChanged") }
            return requestFormat("partial", status.filter { $0 == "completed" }.count,
                                 status.filter { $0 == "skipped" }.count, status.filter { $0 == "failed" }.count)
        }
        if status == "partial" { return requestText("alertsChanged") }
        return success
    }
}

struct RequestHost: ViewModifier {
    @ObservedObject var session: DeviceSession
    @ObservedObject var inbox: RequestInbox
    @Environment(\.scenePhase) private var phase

    private var activeDevice: String? {
        guard !ProcessInfo.processInfo.isiOSAppOnMac, [.phone, .pad].contains(UIDevice.current.userInterfaceIdiom), phase == .active,
              session.isSignedIn, session.management != nil else { return nil }
        return session.store.deviceId
    }

    func body(content: Content) -> some View {
        content
            .environmentObject(inbox)
            .task(id: activeDevice) {
                if let id = activeDevice { await inbox.monitor(deviceID: id) }
            }
            .task(id: inbox.pending.map(\.deadline).min()) {
                guard let earliest = inbox.pending.map(\.deadline).min() else { return }
                try? await Task.sleep(for: .seconds(max(0, earliest.timeIntervalSinceNow)))
                if !Task.isCancelled { inbox.expirePending() }
            }
            .onChange(of: session.isSignedIn) { _, signedIn in
                if !signedIn { inbox.reset() }
            }
            .onChange(of: phase) { _, phase in
                if phase == .background { inbox.background() }
            }
            .sheet(item: $inbox.opened, onDismiss: inbox.afterDismissal) { item in
                RequestSheet(request: item, inbox: inbox)
                    .presentationDragIndicator(.visible)
                    .presentationDetents([.fraction(item.items != nil || (item.isQuery && !item.isLocation) ? 0.81 : 0.65), .large])
                    .interactiveDismissDisabled(inbox.submitting)
                    .tint(AppStyle.brand)
            }
            .overlay(alignment: .bottom) {
                if let notice = inbox.notice {
                    Text(notice).font(.callout.weight(.medium))
                        .padding(.horizontal, 18).padding(.vertical, 12)
                        .background(.regularMaterial, in: Capsule())
                        .padding().allowsHitTesting(false)
                        .task(id: notice) {
                            try? await Task.sleep(for: .seconds(3))
                            if !Task.isCancelled { inbox.notice = nil }
                        }
                }
            }
    }
}

struct RequestQueue: View {
    @EnvironmentObject var inbox: RequestInbox
    @State private var expanded = false

    var body: some View {
        if !inbox.pending.isEmpty {
            VStack(spacing: 9) {
                if inbox.pending.count > 1 {
                    HStack(spacing: 7) {
                        Text(requestText("pending")).font(.title2.bold()).accessibilityAddTraits(.isHeader)
                        Text(String(inbox.pending.count)).foregroundStyle(.secondary)
                        Spacer()
                        if inbox.pending.count > 2 {
                            Button {
                                withAnimation { expanded.toggle() }
                            } label: {
                                Label(expanded ? requestText("collapse") : requestFormat("more", inbox.pending.count - 2),
                                      systemImage: expanded ? "chevron.up" : "chevron.down")
                            }
                            .font(.subheadline)
                        }
                    }
                }
                VStack(spacing: 0) {
                    ForEach(inbox.pending.prefix(expanded ? inbox.pending.count : 2)) { item in
                        if item.id != inbox.pending.first?.id { Divider().padding(.leading, 58) }
                        Button { inbox.open(item) } label: {
                            HStack(spacing: 12) {
                                Image(systemName: item.symbol)
                                    .font(.body.weight(.medium)).foregroundStyle(item.color)
                                    .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                                    .frame(width: 32, height: 32)
                                    .background(item.color.opacity(0.12), in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                                VStack(alignment: .leading, spacing: 4) {
                                    Text(item.headline).font(.headline).lineLimit(2)
                                    Text(item.source + " · " + item.reason).font(.subheadline)
                                        .foregroundStyle(.secondary).lineLimit(2)
                                }
                                Spacer(minLength: 0)
                                Image(systemName: "chevron.right").font(.caption.bold()).foregroundStyle(.tertiary)
                            }
                            .contentShape(Rectangle()).padding(.horizontal, 14).padding(.vertical, 12)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
            }
            .onChange(of: inbox.pending.count) { _, count in if count <= 2 { expanded = false } }
        }
    }
}
