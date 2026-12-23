import OrbiPinCore
import OrbiPinUI
import SwiftUI

/// Presentation order belongs to the device. Keep unknown widgets in the
/// server's order, after those the user explicitly positioned.
private struct WidgetOrder: DynamicProperty {
    @AppStorage private var data: Data

    init(device: String?) {
        _data = AppStorage(wrappedValue: Data(), "home.widgetOrder." + (device ?? "local"))
    }

    func ordered(_ cards: [Card]) -> [Card] {
        guard let ids = try? JSONDecoder().decode([String].self, from: data), !ids.isEmpty else { return cards }
        var remaining = Dictionary(uniqueKeysWithValues: cards.map { ($0.id, $0) })
        return ids.compactMap { remaining.removeValue(forKey: $0) } + cards.filter { remaining[$0.id] != nil }
    }

    func save(_ cards: [Card]) {
        if let encoded = try? JSONEncoder().encode(cards.map(\.id)) { data = encoded }
    }
}

struct WidgetOrderList: View {
    @ObservedObject var session: DeviceSession
    private var order: WidgetOrder

    init(session: DeviceSession) {
        self.session = session
        order = WidgetOrder(device: session.store.deviceId)
    }

    var body: some View {
        let cards = order.ordered(session.cards)
        List {
            ForEach(cards) { card in
                Label(card.title, systemImage: card.widgetSymbol)
            }
            .onMove { positions, destination in
                var arranged = cards
                arranged.move(fromOffsets: positions, toOffset: destination)
                order.save(arranged)
            }
        }
        .environment(\.editMode, .constant(.active))
        .navigationTitle("widgets.sort")
    }
}

struct WidgetGrid: View {
    @ObservedObject var session: DeviceSession
    let open: (String) -> Void
    private var order: WidgetOrder

    init(session: DeviceSession, open: @escaping (String) -> Void) {
        self.session = session
        self.open = open
        order = WidgetOrder(device: session.store.deviceId)
    }

    var body: some View {
        let cards = order.ordered(session.cards)
        VStack(spacing: 10) {
            HStack {
                Text("widgets.all").font(.title2.bold()).accessibilityAddTraits(.isHeader)
                Spacer()
                if cards.count > 1 {
                    NavigationLink(value: LibraryRoute.sort) {
                        Label("widgets.sort", systemImage: "arrow.up.arrow.down")
                            .labelStyle(.iconOnly).frame(minWidth: 44, minHeight: 44)
                    }
                    .accessibilityIdentifier("widgets.sort")
                    .buttonStyle(.borderless)
                }
            }
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 278), spacing: 16, alignment: .top)], spacing: 16) {
                ForEach(cards) { card in
                    WidgetTile(card: card, session: session) { open(card.id) }
                }
            }
        }
    }
}

extension Card {
    var widgetSymbol: String {
        OrbiSymbol.name(primary.cardSymbol, fallback: primary.presentations.contains(.widget)
                        ? "square.grid.2x2" : "waveform.path.ecg")
    }

    var editPrompt: String {
        if let program = primary.programId {
            return previewText("edit.output \(id) \(program)")
        }
        return previewText("edit.prompt \(primary.id)")
    }
}

private struct WidgetTile: View {
    let card: Card
    let session: DeviceSession
    let open: () -> Void
    @State private var confirmingDelete = false
    @State private var deleting = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: open) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Image(systemName: card.widgetSymbol).foregroundStyle(AppStyle.brand)
                        .dynamicTypeSize(...DynamicTypeSize.xxxLarge).accessibilityHidden(true)
                    Text(verbatim: card.title).font(.headline).multilineTextAlignment(.leading)
                    Spacer(minLength: 0)
                    Image(systemName: "chevron.forward").font(.caption.bold())
                        .foregroundStyle(.tertiary).accessibilityHidden(true)
                }
                .frame(minHeight: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("widget.open." + card.id)
            if card.paused {
                Label(card.primary.programDisabled == true ? previewText("program.disabled")
                      : String(localized: "card.paused"), systemImage: "pause.circle")
                    .font(.subheadline).foregroundStyle(.secondary)
            } else {
                ResolvedSurface(surface: card.primary) { surface in
                    InteractiveContent(card: card, surface: surface, session: session, onOpen: open)
                }
                .id(card.primary.id)
                .modifier(WidgetContentFit())
            }
        }
        .padding(.horizontal, 16).padding(.top, 6).padding(.bottom, 16)
        .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 22, style: .continuous))
        .contentShape(.contextMenuPreview, RoundedRectangle(cornerRadius: 22, style: .continuous))
        .contextMenu {
            Button(action: open) { Label("widgets.open", systemImage: "rectangle.on.rectangle") }
            Button(role: .destructive) { confirmingDelete = true } label: {
                Label(previewText("delete"), systemImage: "trash")
            }
            .accessibilityIdentifier("widget.delete." + card.id)
        }
        .disabled(deleting)
        .modifier(WidgetDeletion(card: card, session: session, confirming: $confirmingDelete, deleting: $deleting))
    }
}

/// Legacy layouts such as a contribution grid can have a hard minimum width.
/// Keep the chrome and its hit targets aligned. Only scale the overflowing body.
struct WidgetContentFit: ViewModifier {
    @State private var extent: CGSize = .zero
    @State private var available: CGFloat = 0

    func body(content: Content) -> some View {
        let factor = available > 0 && extent.width > available ? available / extent.width : 1
        content
            .fixedSize(horizontal: false, vertical: true)
            .onGeometryChange(for: CGSize.self, of: { $0.size }) { extent = $0 }
            .scaleEffect(factor, anchor: .top)
            .frame(height: factor < 1 ? extent.height * factor : nil, alignment: .top)
            .frame(minWidth: 0, maxWidth: .infinity)
            .onGeometryChange(for: CGFloat.self, of: { $0.size.width }) { available = $0 }
    }
}
