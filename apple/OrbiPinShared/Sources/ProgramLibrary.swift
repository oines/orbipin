import OrbiPinCore
import OrbiPinUI
import SwiftUI

struct ProgramLibrary: View {
    @ObservedObject var session: DeviceSession
    let disconnect: () async -> Void
    @Binding var pendingSurfaceID: String?

    private enum Route: Hashable {
        case settings
        case program(String)
        case card(String)
    }

    @StateObject private var catalog = AutomationRequest<[AutomationProgram]>()
    @State private var path: [Route] = []
    @State private var enrolling = false
    @State private var browsing = false
    @State private var selectedExample: String?
    @State private var enrollmentRevision = 0
    @State private var copied = false

    private var interrupted: Bool {
        session.syncFailed || session.connection == .waiting || catalog.loadError != nil
    }

    var body: some View {
        NavigationStack(path: $path) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    if interrupted { warning }
                    library
                }
                .padding(.horizontal, 18)
                .padding(.top, 12)
                .padding(.bottom, 30)
                .frame(maxWidth: 1120)
                .frame(maxWidth: .infinity)
            }
            .background(AppStyle.canvas)
            .navigationTitle(automationText("list.title"))
            .toolbar {
                ToolbarItemGroup(placement: .primaryAction) {
                    if session.management != nil { addMenu }
                    Button { path.append(.settings) } label: {
                        Label("device.settings", systemImage: "gearshape")
                    }
                }
            }
            .refreshable { await refresh() }
            .navigationDestination(for: Route.self) { route in
                switch route {
                case .settings:
                    DeviceSettings(session: session, disconnect: disconnect)
                case .program(let id):
                    if let client = session.management {
                        AutomationDetail(client: client, programID: id)
                    }
                case .card(let id):
                    CardDetail(session: session, id: id)
                }
            }
            .overlay(alignment: .bottom) {
                if copied {
                    Label("common.copied", systemImage: "checkmark")
                        .font(.callout.weight(.medium))
                        .padding(.horizontal, 18).padding(.vertical, 12)
                        .background(.regularMaterial, in: Capsule())
                        .padding(.bottom).allowsHitTesting(false)
                        .task {
                            try? await Task.sleep(for: .seconds(2))
                            if !Task.isCancelled { copied = false }
                        }
                }
            }
        }
        .environmentObject(session)
        .environment(\.openURL, OpenURLAction { url in
            if case .surface(let id) = WidgetLinks.route(for: url) {
                pendingSurfaceID = id
                return .handled
            }
            return .systemAction
        })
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
    }

    @ViewBuilder private var library: some View {
        let cards = session.cards
        let programs = catalog.value ?? []
        if !cards.isEmpty || !programs.isEmpty {
            ProgramGrid(programs: programs, cards: cards, session: session,
                        openProgram: { path.append(.program($0)) },
                        openCard: { path.append(.card($0)) })
        } else if !interrupted {
            if session.lastSyncAt == nil || (session.management != nil && catalog.value == nil) {
                ProgressView().padding(.top, 70).frame(maxWidth: .infinity)
            } else {
                FirstProgram(client: session.management, enroll: { enrolling = true },
                             copy: copyPrompt, browse: { browsing = true })
                    .id(enrollmentRevision)
            }
        }
    }

    private var addMenu: some View {
        Menu {
            Button { enrolling = true } label: { Label("agents.add", systemImage: "person.badge.plus") }
            Button(action: copyPrompt) { Label("create.prepare", systemImage: "doc.on.doc") }
            Button { browsing = true } label: {
                Label { Text("title", tableName: "Starters") } icon: { Image(systemName: "square.grid.2x2") }
            }
        } label: {
            Label("create.title", systemImage: "plus")
        }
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

    private func copyPrompt() {
        Clipboard.copy(String(localized: "create.prompt"))
        copied = true
    }

    private func openExample() {
        defer { selectedExample = nil }
        guard let id = selectedExample, let card = session.cards.first(where: { $0.id == id }) else { return }
        if let programID = card.primary.programId, session.management != nil {
            path.append(.program(programID))
        } else {
            path.append(.card(id))
        }
        Task { await loadPrograms() }
    }

    private func openPendingSurface() {
        guard let target = pendingSurfaceID else { return }
        if let card = session.cards.first(where: { $0.id == target || $0.members.contains { $0.id == target } }) {
            pendingSurfaceID = nil
            if path.last != .card(card.id) {
                path = [.card(card.id)]
            }
        } else if session.lastSyncAt != nil {
            pendingSurfaceID = nil
        }
    }

    private func refresh() async {
        await session.refresh()
        await loadPrograms()
    }

    private func loadPrograms() async {
        guard let client = session.management else { return }
        await catalog.load { try await client.programs() }
    }
}

private struct FirstProgram: View {
    let client: ManagementClient?
    let enroll: () -> Void
    let copy: () -> Void
    let browse: () -> Void
    @State private var hasAgent = false

    var body: some View {
        VStack(spacing: 18) {
            Image(systemName: "square.grid.2x2")
                .font(.system(size: 44, weight: .medium))
                .foregroundStyle(AppStyle.brand).accessibilityHidden(true)
            Text("empty.create").font(.title2.bold()).multilineTextAlignment(.center)
            if client != nil {
                Button(action: hasAgent ? copy : enroll) {
                    Label(LocalizedStringKey(hasAgent ? "create.prepare" : "agents.add"),
                          systemImage: hasAgent ? "doc.on.doc" : "person.badge.plus")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent).controlSize(.large)
            }
            Button(action: browse) {
                Text("title", tableName: "Starters").frame(minHeight: 44)
            }.buttonStyle(.borderless)
        }
        .padding(.horizontal, 24).padding(.top, 68)
        .frame(maxWidth: 360).frame(maxWidth: .infinity)
        .task {
            if let client, let agents = try? await client.agents() {
                hasAgent = agents.contains { $0.revokedAt?.isEmpty != false }
            }
        }
    }
}
