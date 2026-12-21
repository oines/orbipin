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
    private var registered = false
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
        registered = false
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

    func monitor(deviceID: String) async {
        if let owner, owner != deviceID { reset() }
        owner = deviceID
        while !Task.isCancelled {
            await refresh()
            try? await Task.sleep(for: .seconds(opened == nil ? 60 : 10))
        }
    }

    func background() { registered = false }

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
        if !registered {
            do {
                try await client.registerRequests(kinds: NativeOperations.supportedTypes + ["location.get"])
                guard valid(deviceID, generation) else { return }
                registered = true
            } catch {
                if target != nil { notice = AppMessage.forError(error) }
                return
            }
        }
        await retryReceipts(client: client, owner: deviceID, generation: generation)
        guard valid(deviceID, generation), !submitting else { return }
        do {
            let requests = try await client.pendingRequests()
            guard valid(deviceID, generation), !submitting else { return }
            pending = requests.filter { $0.isPending }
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

    func afterDismissal() {
        if target != nil { receive() }
    }

    func reject(_ request: DeviceRequest) async {
        guard let client = session.management, let deviceID = owner, !submitting, opened?.id == request.id else { return }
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

    func confirm(_ submission: RequestSubmission, using operations: NativeOperations, success: String) async {
        let item = submission.request
        guard !submitting, let client = session.management, let deviceID = owner, opened == item,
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
            guard claimed.id == item.id, claimed.status == "executing", claimed.type == item.type,
                  claimed.params == item.params, claimed.items == item.items else {
                finish(item, message: claimed.unavailableMessage)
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
                guard self.valid(deviceID, generation), self.opened == item, claimed.deadline > .now,
                      UIApplication.shared.applicationState == .active else { throw CancellationError() }
                return try await operations.execute(type: type, params: fields)
            }
            guard valid(deviceID, generation) else { return }
            entry.receipt = receipt
            // If persisting fails after a system write, still try delivery now.
            let stored = (try? journal.record(entry)) != nil
            do {
                let result = try await client.resolveRequest(id: item.id, receipt: receipt)
                guard valid(deviceID, generation) else { return }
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
        guard UIDevice.current.userInterfaceIdiom == .phone, phase == .active,
              session.isSignedIn, session.management != nil else { return nil }
        return session.store.deviceId
    }

    func body(content: Content) -> some View {
        content
            .environmentObject(inbox)
            .task(id: activeDevice) {
                if let id = activeDevice { await inbox.monitor(deviceID: id) }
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
                HStack(spacing: 7) {
                    Text(requestText("pending")).font(.headline)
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
                }.padding(.horizontal, 4)
                VStack(spacing: 0) {
                    ForEach(inbox.pending.prefix(expanded ? inbox.pending.count : 2)) { item in
                        if item.id != inbox.pending.first?.id { Divider().padding(.leading, 64) }
                        Button { inbox.open(item) } label: {
                            HStack(spacing: 12) {
                                Image(systemName: item.symbol)
                                    .font(.title3).foregroundStyle(item.color)
                                    .frame(width: 38, height: 38)
                                    .background(item.color.opacity(0.12), in: RoundedRectangle(cornerRadius: 12))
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
                .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 20))
            }
            .onChange(of: inbox.pending.count) { _, count in if count <= 2 { expanded = false } }
        }
    }
}
