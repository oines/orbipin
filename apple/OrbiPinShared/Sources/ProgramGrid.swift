import OrbiPinCore
import OrbiPinUI
import SwiftUI
import UniformTypeIdentifiers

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
        #if os(iOS)
        .environment(\.editMode, .constant(.active))
        #endif
        .navigationTitle("widgets.sort")
    }
}

/// A local drag never exports a surface id, contents, or credentials. Keep the
/// previous order persisted until the user actually drops the lifted tile.
private final class WidgetDragProvider: NSItemProvider {
    var onEnd: (() -> Void)?
    deinit { onEnd?() }
}

private struct WidgetMove: DropDelegate {
    static let type = "com.orbipin.widget-order"
    let destination: String
    @Binding var lifted: String?
    @Binding var draft: [String]?
    let save: () -> Void
    let reducedMotion: Bool

    func validateDrop(info: DropInfo) -> Bool { lifted != nil }

    func dropEntered(info: DropInfo) {
        guard let lifted, destination != lifted, var current = draft,
              let from = current.firstIndex(of: lifted),
              let to = current.firstIndex(of: destination) else { return }
        current.move(fromOffsets: IndexSet(integer: from), toOffset: to > from ? to + 1 : to)
        withAnimation(reducedMotion ? nil : .snappy(duration: 0.25)) { draft = current }
    }

    func dropUpdated(info: DropInfo) -> DropProposal? {
        DropProposal(operation: .move)
    }

    func performDrop(info: DropInfo) -> Bool {
        guard lifted != nil else { return false }
        save()
        lifted = nil
        draft = nil
        return true
    }
}

struct WidgetGrid: View {
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    @State private var lifted: String?
    @State private var draft: [String]?
    @State private var dragID = UUID()

    private func displayed(_ cards: [Card]) -> [Card] {
        guard let draft else { return cards }
        let ranks = Dictionary(uniqueKeysWithValues: draft.enumerated().map { ($1,$0) })
        return cards.sorted { (ranks[$0.id] ?? .max) < (ranks[$1.id] ?? .max) }
    }

    private func beginDrag(_ id: String, cards: [Card]) -> NSItemProvider {
        let provider = WidgetDragProvider()
        let key = UUID()
        dragID = key
        draft = cards.map(\.id)
        lifted = id
        provider.registerDataRepresentation(forTypeIdentifier: WidgetMove.type, visibility: .ownProcess) { finish in
            finish(Data([1]), nil)
            return nil
        }
        provider.onEnd = {
            DispatchQueue.main.async {
                if key == dragID { lifted = nil; draft = nil }
            }
        }
        return provider
    }

    @ObservedObject var session: DeviceSession
    let open: (String) -> Void
    private var order: WidgetOrder

    init(session: DeviceSession, open: @escaping (String) -> Void) {
        self.session = session
        self.open = open
        order = WidgetOrder(device: session.store.deviceId)
    }

    var body: some View {
        let cards = displayed(order.ordered(session.cards))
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
                    let tile = WidgetTile(card: card, session: session) { open(card.id) }
                    if cards.count > 1 {
                        tile
                            .contentShape(.dragPreview, RoundedRectangle(cornerRadius: 22, style: .continuous))
                            .onDrag { beginDrag(card.id, cards: cards) }
                            .opacity(lifted == card.id ? 0.42 : 1)
                            .onDrop(of: [WidgetMove.type], delegate: WidgetMove(
                                destination: card.id, lifted: $lifted, draft: $draft,
                                save: { order.save(displayed(session.cards)) }, reducedMotion: reducedMotion))
                    } else {
                        tile
                    }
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

    var linkedAutomationID: String? { primary.localWidget?.automationId ?? primary.programId }

    var editPrompt: String {
        if let program = primary.programId {
            return previewText("edit.output \(id) \(program)")
        }
        if primary.localWidget != nil {
            return previewText("edit.local \(primary.id)")
        }
        return previewText("edit.prompt \(id)")
    }
}

private struct WidgetTile: View {
    let card: Card
    let session: DeviceSession
    let open: () -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 4) {
                Button(action: open) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: card.widgetSymbol).foregroundStyle(AppStyle.brand)
                            .dynamicTypeSize(...DynamicTypeSize.xxxLarge).accessibilityHidden(true)
                        Text(verbatim: card.title).font(.headline).multilineTextAlignment(.leading)
                        if !typeSize.isAccessibilitySize {
                            Image(systemName: "chevron.forward").font(.caption.bold())
                                .foregroundStyle(.tertiary).accessibilityHidden(true)
                        }
                        Spacer(minLength: 0)
                    }
                    .frame(minHeight: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                WidgetMenu(card: card, session: session)
            }
            if card.paused {
                Label(card.primary.programDisabled == true ? previewText("program.disabled")
                      : String(localized: "card.paused"), systemImage: "pause.circle")
                    .font(.subheadline).foregroundStyle(.secondary)
            } else {
                InteractiveContent(card: card, session: session, onOpen: open)
                    .id(card.primary.id)
                    .modifier(WidgetContentFit())
            }
        }
        .padding(.leading, 16).padding(.trailing, 12).padding(.top, 6).padding(.bottom, 16)
        .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 22, style: .continuous))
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
