import OrbiPinCore
import SwiftUI

struct AutomationLibrary: View {
    let client: ManagementClient
    @ObservedObject var catalog: AutomationRequest<[AutomationProgram]>
    @EnvironmentObject private var session: DeviceSession
    @State private var creating = false

    var body: some View {
        AutomationPage(request: catalog, refresh: refresh) { programs in
            if programs.isEmpty {
                ContentUnavailableView {
                    Label(automationText("empty"), systemImage: "bolt")
                } actions: {
                    Button("agent.create") { creating = true }.buttonStyle(.borderedProminent)
                }
            } else {
                List(programs) { program in
                    NavigationLink(value: LibraryRoute.program(program.id)) {
                        HStack(spacing: 12) {
                            Image(systemName: program.icon(in: session.cards))
                                .foregroundStyle(program.enabled ? AppStyle.brand : Color.secondary)
                                .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                                .frame(width: 32, height: 32)
                                .background((program.enabled ? AppStyle.brand : Color.secondary).opacity(0.12),
                                            in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                                .accessibilityHidden(true)
                            VStack(alignment: .leading, spacing: 4) {
                                Text(verbatim: program.title(in: session.cards)).font(.headline)
                                Text(verbatim: program.schedule).font(.subheadline).foregroundStyle(.secondary)
                            }
                            if !program.enabled {
                                Spacer()
                                Text("disabled", tableName: "Automations").font(.footnote).foregroundStyle(.secondary)
                            }
                        }
                        .padding(.vertical, 5)
                    }
                }
            }
        }
        .navigationTitle(automationText("list.title"))
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button { creating = true } label: {
                    Label(automationText("add"), systemImage: "plus")
                }
            }
        }
        .sheet(isPresented: $creating) {
            AgentPromptSheet(prompt: automationText("create.prompt"), editing: false)
        }
    }

    private func refresh() async {
        await catalog.load { try await client.programs() }
    }
}
