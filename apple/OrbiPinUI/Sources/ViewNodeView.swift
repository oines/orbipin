import OrbiPinCore
import SwiftUI
#if os(iOS) && !ORBIPIN_OFFLINE_RENDERER
import WidgetKit
#endif
#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

struct NodeRenderEnvironment {
    let surfaceId: String
    let variant: ViewVariant
    let palette: OrbiPalette
    let interaction: OrbiPinInteraction
    let capabilities: OrbiViewCapabilities
    let context: OrbiRenderContext
    let compactChrome: Bool
}

struct NodeView: View {
    let node: ViewNode
    let env: NodeRenderEnvironment
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.orbiPreview) private var preview

    private var reflow: Bool { env.context == .app && typeSize.isAccessibilitySize }

    // The app reuses widget documents. Their fixed text boxes should not cap
    // the height of a wrapped label or a row that now spans several lines.
    private var frameSpec: FrameSpec? {
        guard reflow else { return node.common.frame }
        switch node.kind {
        case .hstack, .vstack, .text, .timer, .date, .badge, .button, .toggle, .link: return nil
        default: return node.common.frame
        }
    }

    var body: some View {
        content
            .padding(CGFloat(node.common.padding ?? 0))
            .modifier(FrameModifier(spec: frameSpec, alignment: frameAlignment))
    }

    private var frameAlignment: Alignment {
        switch node.kind {
        case .text(let text):
            return OrbiTypography.alignment(text.resolvedAlign)
        case .vstack(let stack):
            return OrbiTypography.alignment(stack.resolvedAlign)
        case .grid(let grid):
            return OrbiTypography.alignment(grid.resolvedAlign)
        case .hstack(let stack):
            switch stack.resolvedAlign {
            case .top: return Alignment(horizontal: .center, vertical: .top)
            case .center: return Alignment(horizontal: .center, vertical: .center)
            case .bottom: return Alignment(horizontal: .center, vertical: .bottom)
            }
        case .zstack(let stack):
            return OrbiTypography.zStackAlignment(stack.resolvedAlign)
        default:
            return .center
        }
    }

    @ViewBuilder
    private var content: some View {
        switch node.kind {
        case .hstack(let stack):
            hStackView(stack)
        case .vstack(let stack):
            vStackView(stack)
        case .zstack(let stack):
            zStackView(stack)
        case .grid(let grid):
            gridView(grid)
        case .spacer(let spacer):
            Spacer(minLength: CGFloat(spacer.resolvedMinLength))
        case .divider:
            Divider()
        case .text(let text):
            textView(text)
        case .symbol(let symbol):
            symbolView(symbol)
        case .image(let image):
            imageView(image)
        case .shape(let shape):
            shapeView(shape)
        case .timer(let timer):
            TimerView(node: timer, palette: env.palette)
        case .date(let date):
            DateView(node: date, palette: env.palette)
        case .progress(let progress):
            progressView(progress)
        case .gauge(let gauge):
            gaugeView(gauge)
        case .sparkline(let sparkline):
            sparklineView(sparkline, hasExplicitHeight: hasExplicitHeight)
        case .badge(let badge):
            badgeView(badge)
        case .button(let button):
            buttonView(button).environment(\.orbiWrapControls, reflow)
        case .toggle(let toggle):
            toggleView(toggle).environment(\.orbiWrapControls, reflow)
        case .link(let link):
            linkView(link)
        }
    }

    // MARK: - Layout

    @ViewBuilder
    private func hStackView(_ stack: HStackNode) -> some View {
        if reflow {
            ViewThatFits(in: .horizontal) {
                horizontalRow(stack)
                VStack(alignment: .leading, spacing: CGFloat(stack.resolvedGap)) {
                    ForEach(Array(stack.children.enumerated()), id: \.offset) { _, child in
                        if case .spacer = child.kind {
                            EmptyView()
                        } else {
                            NodeView(node: child, env: env)
                        }
                    }
                }
            }
        } else {
            horizontalRow(stack)
        }
    }

    private func horizontalRow(_ stack: HStackNode) -> some View {
        HStack(alignment: OrbiTypography.verticalAlignment(stack.resolvedAlign), spacing: CGFloat(stack.resolvedGap)) {
            ForEach(Array(stack.children.enumerated()), id: \.offset) { _, child in
                if case .spacer(let spacer) = child.kind, child.common == NodeCommon() {
                    // A wrapped Spacer competes for an equal share of the row.
                    // Give intrinsic text and control widths priority.
                    Spacer(minLength: CGFloat(spacer.resolvedMinLength)).layoutPriority(-1)
                } else {
                    NodeView(node: child, env: env)
                        .layoutPriority(horizontalPriority(child))
                }
            }
        }
    }

    private func horizontalPriority(_ node: ViewNode) -> Double {
        switch node.kind {
        case .spacer: return -1
        case .symbol, .badge, .button: return 2
        case .text, .date: return 1
        default: return 0
        }
    }

    private func vStackView(_ stack: VStackNode) -> some View {
        VStack(alignment: OrbiTypography.horizontalAlignment(stack.resolvedAlign), spacing: CGFloat(stack.resolvedGap)) {
            ForEach(Array(stack.children.enumerated()), id: \.offset) { _, child in
                NodeView(node: child, env: env)
            }
        }
    }

    private func zStackView(_ stack: ZStackNode) -> some View {
        ZStack(alignment: OrbiTypography.zStackAlignment(stack.resolvedAlign)) {
            ForEach(Array(stack.children.enumerated()), id: \.offset) { _, child in
                NodeView(node: child, env: env)
            }
        }
    }

    private func gridView(_ grid: GridNode) -> some View {
        let gap = CGFloat(grid.resolvedGap)
        let columns = Array(repeating: GridItem(.flexible(minimum: 0), spacing: gap), count: grid.resolvedColumns)
        return LazyVGrid(
            columns: columns,
            alignment: OrbiTypography.horizontalAlignment(grid.resolvedAlign),
            spacing: gap
        ) {
            ForEach(Array(grid.children.enumerated()), id: \.offset) { _, child in
                NodeView(node: child, env: env)
                    .frame(maxWidth: .infinity, alignment: OrbiTypography.alignment(grid.resolvedAlign))
            }
        }
    }

    // MARK: - Text & symbols

    private func textView(_ text: TextNode) -> some View {
        let lineLimit = env.capabilities.singleLine ? 1 : text.resolvedMaxLines
        let minScale: CGFloat = reflow ? 1 : (env.context == .app ? 0.9 : (env.compactChrome ? 0.75 : 0.8))
        return Text(text.text)
            .font(OrbiTypography.font(style: displayStyle(text), weight: text.weight, design: text.design))
            .foregroundStyle(paletteColor(text.resolvedColor))
            .multilineTextAlignment(OrbiTypography.textAlignment(text.resolvedAlign))
            .lineLimit(reflow ? nil : lineLimit)
            .minimumScaleFactor(minScale)
    }

    private func displayStyle(_ text: TextNode) -> OrbiPinCore.TextStyle {
        guard env.context == .app else { return text.resolvedStyle }
        switch text.resolvedStyle {
        case .title: return .title
        case .headline: return .title
        case .caption: return .footnote
        default: return text.resolvedStyle
        }
    }

    private func symbolView(_ symbol: SymbolNode) -> some View {
        Image(systemName: OrbiSymbol.name(symbol.name))
            .font(OrbiTypography.symbolFont(symbol.resolvedSize, weight: symbol.weight))
            .foregroundStyle(paletteColor(symbol.resolvedColor))
            .accessibilityHidden(true)
    }

    // MARK: - Image & shape

    @ViewBuilder
    private func imageView(_ image: ImageNode) -> some View {
        let radius = image.resolvedCornerRadius
        Group {
            #if ORBIPIN_OFFLINE_RENDERER
            // The standalone renderer has no bundle assets, cache or network client.
            imagePlaceholder
            #else
            switch image.source {
            case .asset(let name):
                if let assetImage = platformAssetImage(named: name) {
                    styledImage(assetImage, fit: image.resolvedFit)
                } else {
                    imagePlaceholder
                }
            case .url(let urlString):
                if let cached = ImageCache.shared.cachedImage(for: urlString) {
                    styledImage(platformImage(cached), fit: image.resolvedFit)
                } else if env.capabilities.asyncImageLoading {
                    RemoteImage(url: urlString) { loaded in
                        if let loaded { styledImage(platformImage(loaded), fit: image.resolvedFit) }
                        else { imagePlaceholder }
                    }
                    .id(urlString)
                } else {
                    imagePlaceholder
                }
            }
            #endif
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .clipShape(OrbiClipShape(token: radius))
        .accessibilityLabel(Text(image.alt ?? ""))
    }

    private var imagePlaceholder: some View {
        ZStack {
            env.palette.muted.opacity(0.16)
            Image(systemName: "photo")
                .font(.system(.body, design: .default, weight: .medium))
                .foregroundStyle(env.palette.muted)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityHidden(true)
    }

    #if !ORBIPIN_OFFLINE_RENDERER
    @ViewBuilder
    private func styledImage(_ image: Image, fit: ImageFit) -> some View {
        #if os(iOS)
        if #available(iOS 18.0, *), env.context == .widget {
            image
                .resizable()
                .widgetAccentedRenderingMode(.desaturated)
                .aspectRatio(contentMode: fit == .fill ? .fill : .fit)
        } else {
            image
                .resizable()
                .aspectRatio(contentMode: fit == .fill ? .fill : .fit)
        }
        #else
        image
            .resizable()
            .aspectRatio(contentMode: fit == .fill ? .fill : .fit)
        #endif
    }

    private func platformImage(_ image: PlatformImage) -> Image {
        #if canImport(UIKit)
        return Image(uiImage: image)
        #else
        return Image(nsImage: image)
        #endif
    }

    private func platformAssetImage(named name: String) -> Image? {
        #if canImport(UIKit)
        guard let image = UIImage(named: name) else { return nil }
        return Image(uiImage: image)
        #else
        guard let image = NSImage(named: name) else { return nil }
        return Image(nsImage: image)
        #endif
    }

    #endif

    @ViewBuilder
    private func shapeView(_ shape: ShapeNode) -> some View {
        let color = paletteColor(shape.resolvedColor).opacity(shape.resolvedOpacity)
        switch shape.resolvedKind {
        case .rectangle:
            Rectangle().fill(color)
        case .roundedRectangle:
            RoundedRectangle(cornerRadius: OrbiRadius.points(for: shape.resolvedCornerRadius), style: .continuous)
                .fill(color)
        case .circle:
            Circle().fill(color)
        case .capsule:
            Capsule().fill(color)
        }
    }

    // MARK: - Progress, gauge & sparkline

    private func previewBar(_ progress: Double, color: Color) -> some View {
        Capsule().fill(env.palette.muted.opacity(0.18))
            .overlay {
                GeometryReader { bounds in
                    Capsule().fill(color).frame(width: bounds.size.width * progress)
                }
            }
            .frame(height: 6)
    }

    @ViewBuilder
    private func progressView(_ node: ProgressNode) -> some View {
        if preview {
            previewBar(node.clampedValue, color: paletteColor(node.resolvedColor))
        } else {
            ProgressView(value: node.clampedValue)
                .progressViewStyle(.linear)
                .tint(paletteColor(node.resolvedColor))
        }
    }

    private func gaugeView(_ node: GaugeNode) -> some View {
        let percent = Text("\(Int((node.clampedValue * 100).rounded()))%")
        return Group {
            switch node.resolvedStyle {
            case .circular:
                Gauge(value: node.clampedValue) {
                    EmptyView()
                } currentValueLabel: {
                    percent
                }
                .gaugeStyle(.accessoryCircularCapacity)
                .tint(paletteColor(node.resolvedColor))
            case .linear where preview:
                HStack(spacing: 8) {
                    previewBar(node.clampedValue, color: paletteColor(node.resolvedColor))
                    percent.font(.caption.monospacedDigit()).fixedSize()
                }
            case .linear:
                Gauge(value: node.clampedValue) {
                    EmptyView()
                } currentValueLabel: {
                    percent
                }
                .gaugeStyle(.linearCapacity)
                .tint(paletteColor(node.resolvedColor))
            }
        }
    }

    private var hasExplicitHeight: Bool {
        let frame = node.common.frame
        return frame?.height != nil || frame?.minHeight != nil || frame?.maxHeight != nil
    }

    private func sparklineView(_ node: SparklineNode, hasExplicitHeight: Bool) -> some View {
        let color = paletteColor(node.resolvedColor)
        return Group {
            switch node.resolvedStyle {
            case .line:
                SparklineLineShape(values: node.values)
                    .stroke(color, style: StrokeStyle(lineWidth: 2, lineCap: .round, lineJoin: .round))
            case .bar:
                SparklineBarsShape(values: node.values)
                    .fill(color)
            }
        }
        .frame(height: hasExplicitHeight ? nil : (env.compactChrome ? 18 : 24))
        .frame(maxWidth: .infinity)
        .accessibilityHidden(true)
    }

    // MARK: - Badge

    private func badgeView(_ node: BadgeNode) -> some View {
        let tone = node.resolvedTone
        let tint = env.palette.color(for: tone)
        return Text(node.text)
            .font(.system(.caption, design: .default, weight: .medium))
            .lineLimit(reflow ? nil : 1)
            .foregroundStyle(tone == .neutral ? env.palette.text : tint)
            .padding(.horizontal, env.compactChrome ? 6 : 8)
            .padding(.vertical, env.compactChrome ? 1.5 : 3)
            .background(tint.opacity(0.15), in: Capsule())
    }

    // MARK: - Interactive primitives

    @ViewBuilder
    private func buttonView(_ node: ButtonNode) -> some View {
        if env.capabilities.interactive, let builder = env.interaction.button {
            builder(node, env.surfaceId)
                .controlSize(env.compactChrome ? .small : .regular)
                .disabled(node.isDisabled)
                .opacity(node.isDisabled ? 0.45 : 1)
        } else if preview {
            let primary = node.resolvedStyle == .primary
            let plain = node.resolvedStyle == .plain
            OrbiPinButtonLabel(node: node, palette: env.palette)
                .foregroundStyle(primary ? Color.white : env.palette.brand)
                .padding(.horizontal, plain ? 0 : (env.compactChrome ? 10 : 12))
                .padding(.vertical, plain ? 0 : (env.compactChrome ? 4 : 6))
                .background(env.palette.brand.opacity(primary ? 1 : (plain ? 0 : 0.13)), in: Capsule())
                .opacity(node.isDisabled ? 0.45 : 1)
        } else {
            OrbiPinButtonLabel(node: node, palette: env.palette)
                .orbiButtonStyle(node.resolvedStyle, palette: env.palette)
                .controlSize(env.compactChrome ? .small : .regular)
                .opacity(node.isDisabled ? 0.45 : 1)
                .allowsHitTesting(false)
        }
    }

    @ViewBuilder
    private func toggleView(_ node: ToggleNode) -> some View {
        if env.capabilities.interactive, let builder = env.interaction.toggle {
            builder(node, env.surfaceId)
                .controlSize(env.compactChrome ? .small : .regular)
        } else if preview {
            HStack(spacing: 8) {
                OrbiPinToggleLabel(node: node, palette: env.palette)
                Capsule().fill(node.isOn ? env.palette.brand : env.palette.muted.opacity(0.35))
                    .frame(width: 34, height: 21)
                    .overlay(alignment: node.isOn ? .trailing : .leading) {
                        Circle().fill(Color.white).padding(2)
                    }
            }
        } else {
            Toggle(isOn: .constant(node.isOn)) {
                OrbiPinToggleLabel(node: node, palette: env.palette)
            }
            .toggleStyle(.switch)
            .controlSize(env.compactChrome ? .small : .regular)
            .tint(env.palette.brand)
            .allowsHitTesting(false)
        }
    }

    @ViewBuilder
    private func linkView(_ node: LinkNode) -> some View {
        if preview {
            linkLabel(node, active: env.capabilities.links && node.resolvedURL != nil)
        } else if env.capabilities.links, let url = node.resolvedURL {
            // WidgetKit decides whether this family supports separate tap
            // targets. On single-target surfaces the widgetURL still applies.
            Link(destination: url) {
                linkLabel(node, active: true)
            }
            .buttonStyle(.plain)
        } else {
            linkLabel(node, active: false)
        }
    }

    private func linkLabel(_ node: LinkNode, active: Bool) -> some View {
        let primary = active && node.style == .primary
        let bordered = active && (primary || node.style == .secondary)
        return HStack(spacing: 4) {
            if let symbol = node.symbol, !symbol.isEmpty {
                Image(systemName: OrbiSymbol.name(symbol))
                    .accessibilityHidden(true)
            }
            Text(node.label)
                .lineLimit(reflow ? nil : 1)
        }
        .font(.system(.subheadline, design: .default, weight: .medium))
        .foregroundStyle(primary ? Color.white : active ? env.palette.brand : env.palette.muted)
        .padding(.horizontal, bordered ? (env.compactChrome ? 10 : 12) : 0)
        .padding(.vertical, bordered ? (env.compactChrome ? 3 : 6) : 0)
        .background(env.palette.brand.opacity(primary ? 1 : bordered ? 0.13 : 0), in: Capsule())
    }

    private func paletteColor(_ color: SemanticColor) -> Color {
        env.palette.color(for: color)
    }
}

// MARK: - Frame, clipping & sparkline shapes

private struct FrameModifier: ViewModifier {
    let spec: FrameSpec?
    let alignment: Alignment

    @ViewBuilder
    func body(content: Content) -> some View {
        if let spec {
            let fixedWidth = points(spec.width)
            let fixedHeight = points(spec.height)
            let fillWidth = isFill(spec.width)
            let fillHeight = isFill(spec.height)
            content
                .frame(width: fixedWidth, height: fixedHeight, alignment: alignment)
                .frame(
                    minWidth: spec.minWidth.map { CGFloat($0) },
                    maxWidth: fillWidth ? .infinity : spec.maxWidth.map { CGFloat($0) },
                    minHeight: spec.minHeight.map { CGFloat($0) },
                    maxHeight: fillHeight ? .infinity : spec.maxHeight.map { CGFloat($0) },
                    alignment: alignment
                )
        } else {
            content
        }
    }

    private func points(_ dimension: FrameDimension?) -> CGFloat? {
        guard case .points(let value)? = dimension else { return nil }
        return CGFloat(value)
    }

    private func isFill(_ dimension: FrameDimension?) -> Bool {
        if case .fill? = dimension { return true }
        return false
    }
}

struct OrbiClipShape: Shape {
    let token: CornerRadiusToken

    func path(in rect: CGRect) -> Path {
        switch token {
        case .full:
            return Path(roundedRect: rect, cornerRadius: min(rect.width, rect.height) / 2, style: .continuous)
        default:
            return Path(roundedRect: rect, cornerRadius: OrbiRadius.points(for: token), style: .continuous)
        }
    }
}

private enum SparklineGeometry {
    static func normalized(_ values: [Double]) -> [Double] {
        guard let minValue = values.min(), let maxValue = values.max() else { return [0.5] }
        let span = maxValue - minValue
        if span == 0 { return values.map { _ in 0.5 } }
        return values.map { ($0 - minValue) / span }
    }
}

struct SparklineLineShape: Shape {
    let values: [Double]

    func path(in rect: CGRect) -> Path {
        var path = Path()
        let inset: CGFloat = 1
        let minX = rect.minX + inset
        let maxX = max(rect.maxX - inset, minX)
        let minY = rect.minY + inset
        let maxY = max(rect.maxY - inset, minY)
        let usableH = max(maxY - minY, 0.1)
        let normalized = SparklineGeometry.normalized(values.isEmpty ? [0.5] : values)
        if normalized.count == 1 {
            let y = maxY - usableH * 0.5
            path.move(to: CGPoint(x: minX, y: y))
            path.addLine(to: CGPoint(x: maxX, y: y))
            return path
        }
        let usableW = max(maxX - minX, 0.1)
        let step = usableW / CGFloat(normalized.count - 1)
        for (index, value) in normalized.enumerated() {
            let point = CGPoint(
                x: minX + CGFloat(index) * step,
                y: maxY - usableH * CGFloat(value)
            )
            if index == 0 {
                path.move(to: point)
            } else {
                path.addLine(to: point)
            }
        }
        return path
    }
}

struct SparklineBarsShape: Shape {
    let values: [Double]

    func path(in rect: CGRect) -> Path {
        var path = Path()
        let inset: CGFloat = 1
        let minX = rect.minX + inset
        let maxX = max(rect.maxX - inset, minX)
        let minY = rect.minY + inset
        let maxY = max(rect.maxY - inset, minY)
        let usableW = max(maxX - minX, 0.1)
        let usableH = max(maxY - minY, 0.1)
        let normalized = SparklineGeometry.normalized(values.isEmpty ? [0.5] : values)
        let slot = usableW / CGFloat(normalized.count)
        let barWidth = max(1, slot * 0.6)
        for (index, value) in normalized.enumerated() {
            let height = max(2, usableH * CGFloat(value))
            let x = minX + CGFloat(index) * slot + (slot - barWidth) / 2
            let barRect = CGRect(x: x, y: maxY - height, width: barWidth, height: height)
            let radius = min(1.5, barWidth / 2, height / 2)
            path.addRoundedRect(in: barRect, cornerSize: CGSize(width: radius, height: radius))
        }
        return path
    }
}

// MARK: - System timer & date

struct TimerView: View {
    let node: TimerNode
    let palette: OrbiPalette

    var body: some View {
        Group {
            if let target = node.targetDate {
                timerText(target: target)
            } else {
                Text(verbatim: "--:--")
                    .foregroundStyle(palette.muted)
            }
        }
        .font(OrbiTypography.font(style: node.resolvedStyle, weight: node.weight, design: node.design))
        .foregroundStyle(palette.color(for: node.resolvedColor))
        .monospacedDigit()
    }

    @ViewBuilder
    private func timerText(target: Date) -> some View {
        let now = Date()
        if node.resolvedDirection == .down {
            if target <= now {
                Text(verbatim: "0:00")
            } else {
                Text(
                    timerInterval: now...target,
                    pauseTime: nil,
                    countsDown: true,
                    showsHours: target.timeIntervalSince(now) >= 3600
                )
            }
        } else {
            let lower = min(target, now)
            Text(
                timerInterval: lower...Date.distantFuture,
                pauseTime: nil,
                countsDown: false,
                showsHours: true
            )
        }
    }
}

struct DateView: View {
    let node: DateNode
    let palette: OrbiPalette

    var body: some View {
        Group {
            if let date = node.dateValue {
                Text(date, style: dateStyle(node.resolvedFormat))
            } else {
                Text(verbatim: "—")
                    .foregroundStyle(palette.muted)
            }
        }
        .font(OrbiTypography.font(style: node.resolvedStyle, weight: node.weight, design: node.design))
        .foregroundStyle(palette.color(for: node.resolvedColor))
    }

    private func dateStyle(_ format: DateFormat) -> Text.DateStyle {
        switch format {
        case .time: return .time
        case .date: return .date
        case .relative: return .relative
        case .offset: return .offset
        }
    }
}

#if !ORBIPIN_OFFLINE_RENDERER
private struct RemoteImage<Content: View>: View {
    let url: String
    @ViewBuilder let content: (PlatformImage?) -> Content
    @State private var loaded: PlatformImage?

    var body: some View {
        content(loaded).task {
            let image = await ImageCache.shared.load(url)
            if !Task.isCancelled { loaded = image }
        }
    }
}
#endif
