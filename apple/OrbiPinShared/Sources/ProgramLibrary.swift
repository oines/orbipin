import OrbiPinCore
import OrbiPinUI
import SwiftUI

enum LibraryRoute: Hashable {
    case settings, automations, clocks, sort
    case program(String), card(String), manage(String)
}

struct ProgramLibrary: View {
    @ObservedObject var session: DeviceSession
    let disconnect: () async -> Void
    @Binding var pendingSurfaceID: String?
    #if os(iOS)
    @EnvironmentObject private var requests: RequestInbox
    #endif

    @StateObject private var catalog = AutomationRequest<[AutomationProgram]>()
    @State private var path: [LibraryRoute] = []
    @State private var enrolling = false
    @State private var browsing = false
    @State private var creating = false
    @State private var selectedExample: String?
    @State private var enrollmentRevision = 0

    private var interrupted: Bool {
        session.syncFailed || session.connection == .waiting || catalog.loadError != nil
    }

    var body: some View {
        NavigationStack(path: $path) {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    #if os(iOS)
                    Text(verbatim: "OrbiPin").font(.largeTitle.bold()).accessibilityAddTraits(.isHeader)
                    #endif
                    if interrupted { warning }
                    #if os(iOS)
                    RequestQueue()
                    #endif
                    shortcuts
                    library
                }
                .padding(.horizontal, 18)
                .padding(.top, 12)
                .padding(.bottom, 30)
                .frame(maxWidth: 1120)
                .frame(maxWidth: .infinity)
            }
            .background(AppStyle.canvas)
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #else
            .navigationTitle(Text(verbatim: "OrbiPin"))
            #endif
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
        .task { await loadPrograms() }
        .onAppear { openPendingSurface() }
        .onChange(of: pendingSurfaceID) { _, _ in openPendingSurface() }
        .onChange(of: session.cards) { _, _ in openPendingSurface() }
        .onChange(of: session.lastSyncAt) { _, _ in openPendingSurface() }
        .onChange(of: session.connection) { _, status in
            if status == .connected { Task { await loadPrograms() } }
        }
        .onReceive(NotificationCenter.default.publisher(for: .orbiProgramsChanged)) { _ in
            Task { await loadPrograms() }
        }
        .sheet(isPresented: $browsing, onDismiss: openExample) {
            StarterGallery(session: session.management == nil ? nil : session) { selectedExample = $0 }
        }
        .sheet(isPresented: $enrolling, onDismiss: { enrollmentRevision += 1 }) {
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
        case .automations:
            if let client = session.management { AutomationLibrary(client: client, catalog: catalog) }
        case .clocks:
            #if os(iOS) && canImport(AlarmKit)
            if #available(iOS 26, *) { ClockLibrary() }
            #else
            EmptyView()
            #endif
        case .sort:
            WidgetOrderList(session: session)
        case .program(let id):
            if let client = session.management { AutomationDetail(client: client, programID: id) }
        case .card(let id):
            CardDetail(session: session, id: id)
        case .manage(let id):
            WidgetManagement(session: session, id: id, programs: catalog.value ?? [])
        }
    }

    private var shortcuts: some View {
        VStack(spacing: 0) {
            if session.management != nil {
                shortcut(.automations, automationText("list.title"), "bolt.fill", .orange, catalog.value?.count)
                    .accessibilityIdentifier("home.automations")
            }
            #if os(iOS) && canImport(AlarmKit)
            if #available(iOS 26, *) {
                if session.management != nil { Divider().padding(.leading, 58) }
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
            WidgetGrid(session: session) { path.append(.card($0)) }
        } else if !interrupted {
            if session.lastSyncAt == nil {
                ProgressView().padding(.top, 70).frame(maxWidth: .infinity)
            } else {
                FirstWidget(client: session.management, enroll: { enrolling = true },
                            create: { creating = true }, browse: { browsing = true })
                    .id(enrollmentRevision)
            }
        }
    }

    private var addMenu: some View {
        Menu {
            Button { creating = true } label: { Label("agent.create", systemImage: "text.bubble") }
            Button { browsing = true } label: {
                Label { Text("title", tableName: "Starters") } icon: { Image(systemName: "square.grid.2x2") }
            }
            Divider()
            Button { enrolling = true } label: { Label("agents.add", systemImage: "person.badge.plus") }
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
        path.append(.card(id))
        Task { await loadPrograms() }
    }

    private func openPendingSurface() {
        guard let target = pendingSurfaceID else { return }
        if let card = session.cards.first(where: { $0.matches(target) }) {
            pendingSurfaceID = nil
            if path.last != .card(card.id) { path = [.card(card.id)] }
        } else if session.lastSyncAt != nil {
            pendingSurfaceID = nil
        }
    }

    private func refresh() async {
        await session.refresh()
        #if os(iOS)
        await requests.refresh()
        #endif
        await loadPrograms()
    }

    private func loadPrograms() async {
        guard let client = session.management else { return }
        await catalog.load { try await client.programs() }
    }
}

private struct FirstWidget: View {
    let client: ManagementClient?
    let enroll: () -> Void
    let create: () -> Void
    let browse: () -> Void
    @State private var hasAgent = false

    var body: some View {
        VStack(spacing: 18) {
            Image(systemName: "square.grid.2x2")
                .font(.system(size: 44, weight: .medium))
                .foregroundStyle(AppStyle.brand).accessibilityHidden(true)
            Text("empty.create").font(.title2.bold()).multilineTextAlignment(.center)
            if client != nil {
                Button(action: hasAgent ? create : enroll) {
                    Label(LocalizedStringKey(hasAgent ? "agent.create" : "agents.add"),
                          systemImage: hasAgent ? "text.bubble" : "person.badge.plus")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent).controlSize(.large)
            }
            Button(action: browse) {
                Text("browse", tableName: "Starters").frame(minHeight: 44)
            }.buttonStyle(.borderless)
        }
        .padding(.horizontal, 24).padding(.top, 48)
        .frame(maxWidth: 360).frame(maxWidth: .infinity)
        .task {
            if let client, let agents = try? await client.agents() {
                hasAgent = agents.contains { $0.revokedAt?.isEmpty != false }
            }
        }
    }
}
