import OrbiPinCore
import OrbiPinUI
import SwiftUI

func previewText(_ key: String.LocalizationValue) -> String {
    String(localized: key, table: "Previews")
}

struct PreviewButton: View {
    let card: Card
    let management: ManagementClient?
    var label: String? = nil
    @State private var presenting = false

    var body: some View {
        Button { presenting = true } label: {
            Label(label ?? previewText("title"), systemImage: "rectangle.on.rectangle")
        }
        .sheet(isPresented: $presenting) { PreviewSheet(card: card, management: management) }
    }
}

struct PreviewSheet: View {
    let card: Card
    let management: ManagementClient?

    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            CardPreview(card: card, management: management)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) { Button("common.done") { dismiss() } }
                }
        }
        #if os(macOS)
        .frame(width: 540, height: 610)
        #else
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        #endif
    }
}

/// A preview is an inert snapshot. Keep action closures, intents and deep links
/// out of it even when a local widget has a richer layout inside OrbiPin.
struct CardPreview: View {
    let card: Card
    var management: ManagementClient? = nil
    var previewState: WidgetRuntime.State? = nil
    @State private var history: [Surface] = []
    @State private var selected = PreviewFamily.widget.rawValue
    @State private var selectedSize: ViewVariant = .widgetMedium
    @State private var appearance: ColorScheme?
    @State private var rendered: Surface?
    @State private var detail: Surface?
    @Environment(\.colorScheme) private var systemAppearance
    @Environment(\.dynamicTypeSize) private var typeSize

    private var displayedCard: Card { card.withPreviewHistory(history) }
    private var families: [String] {
        var names = PreviewFamily.allCases.filter { $0.surface(in: displayedCard) != nil }.map(\.rawValue)
        if card.primary.localWidget?.detail == true { names.append("detail") }
        return names
    }

    private var selection: String { families.contains(selected) ? selected : families.first ?? "menu" }
    private var family: PreviewFamily? { PreviewFamily(rawValue: selection) }
    private var scheme: ColorScheme { appearance ?? systemAppearance }

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                VStack(spacing: 20) {
                    controls.frame(maxWidth: 480)
                    sample(width: max(1, geometry.size.width - 32))
                    Text("readonly", tableName: "Previews").font(.footnote).foregroundStyle(.secondary)
                    if family != .island {
                        Picker(previewText("appearance"), selection: Binding(get: { scheme }, set: { appearance = $0 })) {
                            Text("light", tableName: "Previews").tag(ColorScheme.light)
                            Text("dark", tableName: "Previews").tag(ColorScheme.dark)
                        }
                        .pickerStyle(.segmented)
                        .frame(maxWidth: 320)
                    }
                }
                .frame(maxWidth: .infinity)
                .padding(.horizontal, 16)
                .padding(.vertical, 20)
            }
        }
        .background(AppStyle.canvas)
        .navigationTitle(Text("title", tableName: "Previews"))
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .task(id: card.primary) {
            guard let widget = card.primary.localWidget else { return }
            var source = card.primary
            // Pausing delivery must not erase the authored layout in the preview.
            source.paused = false
            source.programDisabled = false
            rendered = WidgetRuntime.rendered(source, state: previewState)
            if widget.detail { detail = WidgetRuntime.rendered(source, detail: true, state: previewState) }
        }
        .task(id: card.id) {
            guard let management else { return }
            let missingLive = !card.members.contains { $0.presentations.contains(.liveActivity) }
            let missingWidget = !card.members.contains { $0.presentations.contains(.widget) }
            guard missingLive || missingWidget else { return }
            if let loaded = try? await management.surfaces(cardID: card.id, limit: 20) {
                history = loaded
            }
        }
    }

    @ViewBuilder private func sample(width: CGFloat) -> some View {
        if let family, let surface = family.surface(in: displayedCard) {
            let size = family.sizes.first { $0.variant == selectedSize } ?? family.preferred
            let scale = min(1, width / size.width)
            PreviewFrame(card: displayedCard, surface: surface.id == rendered?.id ? (rendered ?? surface) : surface,
                         family: family, size: size)
                .environment(\.colorScheme, scheme)
                .id(size.variant)
                .scaleEffect(scale)
                .frame(width: size.width * scale, height: size.height * scale)
                .frame(minHeight: 190)
                .padding(.vertical, 10)
            if !surface.isActive {
                Text("latest.layout", tableName: "Previews").font(.footnote).foregroundStyle(.secondary)
            }
        } else if let detail {
            OrbiPinView(node: detail.view.root, variant: .widgetMedium, surfaceId: detail.id,
                        interaction: OrbiPinInteraction(detail: true), context: .app)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(18)
                .background(AppStyle.surface, in: RoundedRectangle(cornerRadius: 22, style: .continuous))
                .frame(maxWidth: 680)
                .environment(\.colorScheme, scheme)
                .environment(\.openURL, OpenURLAction { _ in .discarded })
                .environment(\.orbiPreview, true)
                .allowsHitTesting(false)
                .disabled(true)
        }
    }

    private var controls: some View {
        VStack(spacing: 12) {
            if families.count > 1 {
                Picker(selection: Binding(get: { selection }, set: { next in
                    selected = next
                    if let value = PreviewFamily(rawValue: next) { selectedSize = value.preferred.variant }
                })) {
                    ForEach(families, id: \.self) { item in
                        Text(LocalizedStringKey(item), tableName: "Previews").tag(item)
                    }
                } label: {
                    Text("location", tableName: "Previews")
                }
                .labelsHidden()
                .pickerStyle(.menu)
                .buttonStyle(.bordered)
                .accessibilityIdentifier("preview.display")
            }
            if let family, family.sizes.count > 1 {
                let variant = family.sizes.first { $0.variant == selectedSize }?.variant ?? family.preferred.variant
                let picker = Picker(selection: Binding(get: { variant }, set: { selectedSize = $0 })) {
                    ForEach(family.sizes, id: \.variant) { option in
                        Text(LocalizedStringKey(option.variant.rawValue), tableName: "Previews").tag(option.variant)
                    }
                } label: {
                    Text("size", tableName: "Previews")
                }
                if typeSize.isAccessibilitySize {
                    picker.pickerStyle(.menu)
                } else {
                    picker.pickerStyle(.segmented)
                }
            }
        }
    }
}
