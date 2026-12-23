import OrbiPinCore
import OrbiPinUI
import SwiftUI

enum LibraryRoute: Hashable {
    case settings, automations, clocks, sort, agents
    case program(String), card(String)
}

struct ProgramLibrary: View {
    @ObservedObject var session: DeviceSession
    let disconnect: () async -> Void
    @Binding var pendingSurfaceID: String?
    @EnvironmentObject private var requests: RequestInbox

    @StateObject private var catalog = AutomationRequest<[AutomationProgram]>()
    @State private var path: [LibraryRoute] = []
    @State private var enrolling = false
    @State private var browsing = false
    @State private var creating = false
    @State private var selectedExample: String?
    @State private var agentConnection: AgentConnection = .none
    @State private var awaitingFirstCard = false
    @State private var suggestedCard: String?
    @Environment(\.scenePhase) private var phase

    private var showAutomations: Bool {
        session.management != nil && (!session.cards.isEmpty || catalog.value?.isEmpty == false || catalog.loadError != nil)
    }

    private var interrupted: Bool {
        session.syncFailed || session.connection == .waiting || catalog.loadError != nil
    }

    private var checkingAgents: Bool {
        phase == .active && session.management != nil && session.cards.isEmpty &&
            path.isEmpty && !enrolling && !browsing && !creating
    }

    var body: some View {
        NavigationStack(path: $path) {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    Text(verbatim: "OrbiPin").font(.largeTitle.bold()).accessibilityAddTraits(.isHeader)
                    if interrupted { warning }
                    RequestQueue()
                    if let suggestedCard, let card = session.cards.first(where: { $0.id == suggestedCard }) {
                        Button {
                            openCard(card.id)
                        } label: {
                            Label("widgets.new \(card.title)", systemImage: "checkmark.circle")
                        }
                    }
                    if session.cards.isEmpty && !showAutomations {
                        library
                        shortcuts
                    } else {
                        shortcuts
                        library
                    }
                }
                .padding(.horizontal, 18)
                .padding(.top, 12)
                .padding(.bottom, 30)
                .frame(maxWidth: 1120)
                .frame(maxWidth: .infinity)
            }
            .background(AppStyle.canvas)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItemGroup(placement: .primaryAction) {
                    Button { path.append(.settings) } label: {
                        Label("device.settings", systemImage: "gearshape")
                    }
                    .accessibilityIdentifier("home.settings")
                    if session.management != nil { addMenu }
                }
            }
            .refreshable { await refresh() }
            .navigationDestination(for: LibraryRoute.self, destination: destination)
        }
        .environmentObject(session)
        .tint(AppStyle.brand)
        .task(id: checkingAgents) {
            guard checkingAgents, let client = session.management else { return }
            repeat {
                guard let agents = try? await client.agents(), !Task.isCancelled else { return }
                agentConnection = AgentConnection(agents)
                if agentConnection != .pending { return }
                do { try await Task.sleep(for: .seconds(10)) } catch { return }
            } while !Task.isCancelled
        }
        .task(id: session.management != nil) {
            if session.management != nil {
                await loadPrograms()
            } else {
                path.removeAll { route in
                    switch route {
                    case .automations, .program, .agents: true
                    default: false
                    }
                }
            }
        }
        .task(id: pendingSurfaceID) {
            guard let target = pendingSurfaceID else { return }
            openPendingSurface()
            guard pendingSurfaceID == target else { return }
            // A previous session's timestamp doesn't prove the link is stale.
            await session.refresh()
            guard !Task.isCancelled, pendingSurfaceID == target else { return }
            openPendingSurface()
            if pendingSurfaceID == target && !session.syncFailed { pendingSurfaceID = nil }
        }
        .onChange(of: session.cards) { previous, current in
            if pendingSurfaceID != nil { openPendingSurface(); return }
            guard awaitingFirstCard, previous.isEmpty, let first = current.first else { return }
            awaitingFirstCard = false
            guard !browsing, selectedExample == nil else { return }
            if path.isEmpty, !enrolling, !creating, phase == .active, requests.opened == nil {
                openCard(first.id)
            } else {
                suggestedCard = first.id
            }
        }
        .onChange(of: session.connection) { _, status in
            if status == .connected { Task { await loadPrograms() } }
        }
        .onReceive(NotificationCenter.default.publisher(for: .orbiProgramsChanged)) { _ in
            Task { await loadPrograms() }
        }
        .sheet(isPresented: $browsing, onDismiss: openExample) {
            StarterGallery(session: session.management == nil ? nil : session, onOpen: { selectedExample = $0 })
        }
        .sheet(isPresented: $enrolling) {
            if let client = session.management { AgentEnrollment(client: client) }
        }
        .sheet(isPresented: $creating) {
            AgentPromptSheet(prompt: String(localized: "create.prompt"), editing: false)
        }
    }

    @ViewBuilder private func destination(_ route: LibraryRoute) -> some View {
        switch route {
        case .settings:
            DeviceSettings(session: session, disconnect: disconnect)
        case .agents:
            if let client = session.management { AgentAccessView(client: client) }
        case .automations:
            if let client = session.management { AutomationLibrary(client: client, catalog: catalog) }
        case .clocks:
            #if canImport(AlarmKit)
            if #available(iOS 26, *), !ProcessInfo.processInfo.isiOSAppOnMac { ClockLibrary() }
            #else
            EmptyView()
            #endif
        case .sort:
            WidgetOrderList(session: session)
        case .program(let id):
            if let client = session.management { AutomationDetail(client: client, programID: id) }
        case .card(let id):
            CardPage(session: session, id: id, programs: catalog.value ?? [])
        }
    }

    private var shortcuts: some View {
        VStack(spacing: 0) {
            if showAutomations {
                shortcut(.automations, automationText("list.title"), "bolt.fill", .orange, catalog.value?.count)
                    .accessibilityIdentifier("home.automations")
            }
            #if canImport(AlarmKit)
            if #available(iOS 26, *), !ProcessInfo.processInfo.isiOSAppOnMac {
                if showAutomations { Divider().padding(.leading, 58) }
                shortcut(.clocks, String(localized: "title", table: "Clocks"), "alarm.fill", .indigo)
                    .accessibilityIdentifier("home.clock")
            }
            #endif
        }
        .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    private func shortcut(_ route: LibraryRoute, _ title: String, _ icon: String, _ color: Color,
                          _ count: Int? = nil) -> some View {
        NavigationLink(value: route) {
            HStack(spacing: 12) {
                Image(systemName: icon).font(.body.weight(.medium)).foregroundStyle(color)
                    .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                    .frame(width: 32, height: 32)
                    .background(color.opacity(0.12), in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                    .accessibilityHidden(true)
                Text(verbatim: title)
                Spacer()
                if let count { Text(count, format: .number).foregroundStyle(.secondary) }
                Image(systemName: "chevron.forward").font(.footnote.bold()).foregroundStyle(.tertiary)
                    .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
            }
            .padding(.horizontal, 14).padding(.vertical, 11).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder private var library: some View {
        let cards = session.cards
        if !cards.isEmpty {
            WidgetGrid(session: session, open: openCard)
        } else if !interrupted {
            if session.lastSyncAt == nil {
                ProgressView().padding(.top, 70).frame(maxWidth: .infinity)
            } else {
                FirstWidget(connection: session.management == nil ? nil : agentConnection, enroll: { enrolling = true },
                            create: { creating = true }, browse: { browsing = true })
                    .task(id: session.management != nil) { awaitingFirstCard = session.management != nil }
            }
        }
    }

    private var addMenu: some View {
        Menu {
            if !session.cards.isEmpty || agentConnection == .connected {
                Button { creating = true } label: { Label("agent.create", systemImage: "text.bubble") }
            }
            if !showAutomations {
                Button { path.append(.automations) } label: {
                    Label(automationText("add"), systemImage: "bolt")
                }
            }
            Button { browsing = true } label: {
                Label { Text("title", tableName: "Starters") } icon: { Image(systemName: "square.grid.2x2") }
            }
            Divider()
            if session.cards.isEmpty && agentConnection == .pending {
                Button { path.append(.agents) } label: { Label("agents.status", systemImage: "clock") }
            } else {
                Button { enrolling = true } label: { Label("agents.add", systemImage: "person.badge.plus") }
            }
        } label: {
            Label("create.title", systemImage: "plus")
        }
        .accessibilityIdentifier("home.add")
    }

    private var warning: some View {
        HStack {
            Image(systemName: "wifi.exclamationmark").foregroundStyle(.orange)
            VStack(alignment: .leading, spacing: 3) {
                Text(catalog.loadError ?? String(localized: "sync.interrupted"))
                if let date = session.lastSyncAt {
                    Text("sync.last \(date.formatted(date: .abbreviated, time: .shortened))")
                        .foregroundStyle(.secondary)
                }
            }
            Spacer()
            Button("common.refresh") { Task { await refresh() } }.buttonStyle(.borderless)
        }.font(.footnote)
    }

    private func openExample() {
        defer { selectedExample = nil }
        guard let id = selectedExample, session.cards.contains(where: { $0.id == id }) else { return }
        openCard(id)
    }

    private func openCard(_ id: String) {
        suggestedCard = nil
        if path.last != .card(id) { path.append(.card(id)) }
    }

    private func openPendingSurface() {
        guard let target = pendingSurfaceID else { return }
        if let card = session.cards.first(where: { $0.matches(target) }) {
            pendingSurfaceID = nil
            suggestedCard = nil
            awaitingFirstCard = false
            if path.last != .card(card.id) { path = [.card(card.id)] }
        }
    }

    private func refresh() async {
        await session.refresh()
        await requests.refresh()
        await loadPrograms()
    }

    private func loadPrograms() async {
        guard let client = session.management else { return }
        await catalog.load { try await client.programs() }
    }
}

private struct FirstWidget: View {
    let connection: AgentConnection?
    let enroll: () -> Void
    let create: () -> Void
    let browse: () -> Void

    var body: some View {
        VStack(spacing: 18) {
            Image(systemName: "square.grid.2x2")
                .font(.system(size: 44, weight: .medium))
                .foregroundStyle(AppStyle.brand).accessibilityHidden(true)
            Text("empty.create").font(.title2.bold()).multilineTextAlignment(.center)
            if connection == .pending {
                Text("agents.waiting").foregroundStyle(.secondary)
                    .font(.subheadline).multilineTextAlignment(.center)
            }
            if let connection {
                Group {
                    switch connection {
                    case .none:
                        Button(action: enroll) {
                            Label("agents.add", systemImage: "person.badge.plus").frame(maxWidth: .infinity)
                        }
                    case .pending:
                        NavigationLink(value: LibraryRoute.agents) {
                            Label("agents.status", systemImage: "clock").frame(maxWidth: .infinity)
                        }
                    case .connected:
                        Button(action: create) {
                            Label("agent.create", systemImage: "text.bubble").frame(maxWidth: .infinity)
                        }
                    }
                }
                .buttonStyle(.borderedProminent).controlSize(.large)
            }
            Button(action: browse) {
                Text("browse", tableName: "Starters").frame(minHeight: 44)
            }.buttonStyle(.borderless)
            if connection == .connected { NotificationSuggestion() }
        }
        .padding(.horizontal, 24).padding(.vertical, 44)
        .frame(maxWidth: 360).frame(maxWidth: .infinity)
    }
}
