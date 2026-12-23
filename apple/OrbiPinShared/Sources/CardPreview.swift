import OrbiPinCore
import OrbiPinUI
import SwiftUI

func previewText(_ key: String.LocalizationValue) -> String {
    String(localized: key, table: "Previews")
}

/// Reused in the card page, examples and automation history. Only the live
/// card page supplies a session. No saved sample or past layout sends actions.
struct CardStage: View {
    let card: Card
    var session: DeviceSession? = nil
    var trial: Surface? = nil
    @State private var selected = PreviewFamily.widget
    @State private var selectedSize: ViewVariant = .widgetMedium
    @State private var appearance: ColorScheme?
    @State private var width: CGFloat = 320
    @Environment(\.colorScheme) private var systemAppearance
    @Environment(\.dynamicTypeSize) private var typeSize

    private var families: [PreviewFamily] {
        PreviewFamily.allCases.filter { $0 != .menu && $0.surface(in: card) != nil }
    }

    private var family: PreviewFamily { families.contains(selected) ? selected : families.first ?? .widget }
    private var size: PreviewSize { family.sizes.first { $0.variant == selectedSize } ?? family.preferred }

    var body: some View {
        VStack(spacing: 16) {
            HStack {
                Picker(selection: Binding(get: { family }, set: { next in
                    selected = next
                    selectedSize = next.preferred.variant
                })) {
                    ForEach(families, id: \.self) { item in
                        Text(LocalizedStringKey(item.rawValue), tableName: "Previews").tag(item)
                    }
                } label: {
                    Text("location", tableName: "Previews")
                }
                .labelsHidden()
                .pickerStyle(.menu)
                .accessibilityIdentifier("preview.display")
                Spacer(minLength: 4)
                if family != .island {
                    Picker(selection: Binding(get: { appearance ?? systemAppearance }, set: { appearance = $0 })) {
                        Label(previewText("light"), systemImage: "sun.max").tag(ColorScheme.light)
                        Label(previewText("dark"), systemImage: "moon").tag(ColorScheme.dark)
                    } label: {
                        Text("appearance", tableName: "Previews")
                    }
                    .labelsHidden()
                    .labelStyle(.iconOnly)
                    .pickerStyle(.segmented)
                    .frame(width: 98)
                }
            }
            if family.sizes.count > 1 {
                let picker = Picker(selection: Binding(get: { size.variant }, set: { selectedSize = $0 })) {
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
            if let surface = family.surface(in: card) {
                let scale = min(1, width / size.width)
                let active = session != nil && !card.paused && surface.isActive && family == .widget
                Group {
                    if let session, surface.isActive {
                        ResolvedSurface(surface: surface) { snapshot in
                            if active {
                                InteractiveContent(card: card, surface: snapshot, session: session, widgetSize: size)
                            } else {
                                PreviewFrame(card: card, surface: snapshot, family: family, size: size)
                            }
                        }
                    } else {
                        PreviewFrame(card: card, surface: trial ?? surface, family: family, size: size)
                    }
                }
                .environment(\.colorScheme, appearance ?? systemAppearance)
                .frame(width: size.width, height: size.height + (active ? 30 : 0), alignment: .top)
                .scaleEffect(scale, anchor: .top)
                .frame(width: size.width * scale, height: (size.height + (active ? 30 : 0)) * scale, alignment: .top)
                if !surface.isActive {
                    Text("latest.layout", tableName: "Previews").font(.footnote).foregroundStyle(.secondary)
                } else if !active {
                    Text("readonly", tableName: "Previews").font(.footnote).foregroundStyle(.secondary)
                } else if surface.programId != nil && (surface.view.onTap != nil ||
                            surface.view.node(for: size.variant)?.containsControl == true) {
                    Text("live", tableName: "Previews").font(.footnote).foregroundStyle(.secondary)
                }
            }
        }
        .frame(maxWidth: 720)
        .frame(maxWidth: .infinity)
        .onGeometryChange(for: CGFloat.self, of: { $0.size.width }) { width = $0 }
    }
}
