import Foundation

/// One layout candidate evaluated by `ViewThatFits` before falling back to a summary.
public struct FittingCandidate: Equatable, Sendable {
    public var node: ViewNode
    public var insetScale: Double
    public var compactChrome: Bool

    public init(node: ViewNode, insetScale: Double = 1, compactChrome: Bool = false) {
        self.node = node
        self.insetScale = insetScale
        self.compactChrome = compactChrome
    }
}

/// Derive a compact representation from document contents, never from the
/// program name. Keep this separate from protocol resolution and re-encoding.
public struct CompactLayout {
    private struct CollectedText {
        let index: Int
        let node: TextNode
        let score: Int
    }

    private var symbol: SymbolNode?
    private var texts: [CollectedText] = []
    private var timer: TimerNode?
    private var secondaryMetric: NodeKind?
    private var badge: BadgeNode?
    private var controls: [ViewNode] = []

    public init(_ node: ViewNode) { collect(node) }

    private mutating func collect(_ node: ViewNode) {
        switch node.kind {
        case .symbol(let value):
            if symbol == nil { symbol = value }
        case .text(let value):
            let trimmed = value.text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard texts.count < 16, !trimmed.isEmpty else { return }
            texts.append(CollectedText(index: texts.count, node: value, score: Self.prominenceScore(for: value)))
        case .timer(var value):
            value.style = .subheadline
            timer = value
        case .badge(let value):
            if badge == nil { badge = value }
        case .progress, .gauge, .date:
            if secondaryMetric == nil { secondaryMetric = node.kind }
        case .button, .toggle, .link:
            controls.append(node)
        default:
            for child in node.kind.children { collect(child) }
        }
    }

    private static func prominenceScore(for text: TextNode) -> Int {
        let colorScore = text.resolvedColor == .muted ? 0 : 20
        let styleScore: Int
        switch text.resolvedStyle {
        case .largeTitle: styleScore = 24
        case .title: styleScore = 20
        case .headline: styleScore = 16
        case .body: styleScore = 12
        case .callout, .subheadline, .code: styleScore = 8
        case .footnote: styleScore = 4
        case .caption: styleScore = 0
        }
        let weightScore: Int
        switch text.weight {
        case .bold: weightScore = 3
        case .semibold: weightScore = 2
        case .medium: weightScore = 1
        case .regular, nil: weightScore = 0
        }
        return colorScore + styleScore + weightScore
    }

    private var metric: NodeKind? {
        if let timer { return .timer(timer) }
        if let secondaryMetric { return secondaryMetric }
        if let badge { return .badge(badge) }
        return nil
    }

    private func resolvedTexts(title: String) -> (heading: TextNode, secondary: TextNode?) {
        let trimmedTitle = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let best = texts.max(by: { lhs, rhs in
            lhs.score != rhs.score ? lhs.score < rhs.score : lhs.index > rhs.index
        }) else {
            return (TextNode(text: title, style: .headline, maxLines: 1), nil)
        }
        if best.node.resolvedColor == .muted, !trimmedTitle.isEmpty, best.node.text != trimmedTitle {
            var secondary = best.node
            secondary.style = .caption
            secondary.maxLines = 1
            return (TextNode(text: trimmedTitle, style: .headline, weight: .semibold, maxLines: 1), secondary)
        }
        var heading = best.node
        heading.style = .headline
        heading.maxLines = 1
        if heading.resolvedColor == .muted {
            heading.color = .text
        }
        let secondaryCandidate = texts
            .filter { $0.index != best.index && $0.node.text != heading.text }
            .max(by: { lhs, rhs in
                lhs.score != rhs.score ? lhs.score < rhs.score : lhs.index > rhs.index
            })
        var secondary = secondaryCandidate?.node
        secondary?.style = .caption
        secondary?.maxLines = 1
        return (heading, secondary)
    }

    private var primaryControl: ViewNode? {
        for control in controls {
            if case .link = control.kind { continue }
            return ViewNode(kind: control.kind)
        }
        return nil
    }

    public var icon: ViewNode {
        ViewNode(kind: .symbol(SymbolNode(name: symbol?.name ?? "rectangle.stack.fill", size: .small, color: symbol?.color)))
    }

    /// Keep the narrow trailing slot single-line, including for user-provided
    /// roots with multiple rows. A timer stays live using the native Text timer.
    public var trailing: ViewNode? {
        switch metric {
        case .timer(let value): return ViewNode(kind: .timer(value))
        case .gauge(let gauge): return percentage(gauge.clampedValue)
        case .progress(let progress): return percentage(progress.clampedValue)
        case .badge(let badge): return caption(badge.text)
        default:
            guard !texts.isEmpty else { return nil }
            return caption(resolvedTexts(title: "").heading.text)
        }
    }

    public var circular: ViewNode {
        switch metric {
        case .gauge(var gauge):
            gauge.style = .circular
            return ViewNode(kind: .gauge(gauge))
        case .progress(let progress):
            return ViewNode(kind: .gauge(GaugeNode(value: progress.clampedValue, color: progress.color)))
        default: return icon
        }
    }

    /// A small widget or lock screen can still offer the original action and
    /// parameters when the full document overflows. Do not invent new actions.
    public func summary(title: String, includeControl: Bool) -> ViewNode {
        let (heading, secondary) = resolvedTexts(title: title)
        var rows = [ViewNode(kind: .text(heading))]
        if let metric {
            rows.append(ViewNode(kind: metric))
        } else if let secondary {
            rows.append(ViewNode(kind: .text(secondary)))
        }
        if includeControl, let control = primaryControl {
            rows.append(control)
        }
        return ViewNode(kind: .vstack(VStackNode(gap: 6, children: rows)))
    }

    /// Wide banners (such as a Live Activity in a compact macOS popover or a medium widget)
    /// can preserve the icon, main title, live metric and badge in two horizontal rows.
    public func wideSummary(title: String, includeControl: Bool) -> ViewNode {
        let (heading, secondary) = resolvedTexts(title: title)
        var topChildren: [ViewNode] = []
        if let symbol {
            topChildren.append(ViewNode(kind: .symbol(SymbolNode(name: symbol.name, size: .small, color: symbol.color))))
        }
        topChildren.append(ViewNode(kind: .text(heading)))

        let inlineMetric: NodeKind?
        var bodyMetric: NodeKind?
        var trailingBadge: BadgeNode? = badge
        if let timer {
            inlineMetric = .timer(timer)
            if case .progress = secondaryMetric { bodyMetric = secondaryMetric }
            else if case .gauge = secondaryMetric { bodyMetric = secondaryMetric }
        } else if case .date = secondaryMetric {
            inlineMetric = secondaryMetric
        } else if let badge {
            inlineMetric = .badge(badge)
            trailingBadge = nil
            bodyMetric = secondaryMetric
        } else {
            inlineMetric = nil
            bodyMetric = secondaryMetric
        }

        if let inlineMetric {
            topChildren.append(ViewNode(kind: .spacer(SpacerNode(minLength: 4))))
            let metricNode: ViewNode
            if case .timer = inlineMetric {
                metricNode = ViewNode(kind: inlineMetric, frame: FrameSpec(minWidth: 48))
            } else {
                metricNode = ViewNode(kind: inlineMetric)
            }
            topChildren.append(metricNode)
        }

        var rows: [ViewNode] = [
            ViewNode(kind: .hstack(HStackNode(gap: 6, align: .center, children: topChildren)))
        ]

        var bottomChildren: [ViewNode] = []
        if let trailingBadge {
            bottomChildren.append(ViewNode(kind: .badge(trailingBadge)))
        }
        if let secondary {
            bottomChildren.append(ViewNode(kind: .text(secondary)))
        }
        if includeControl, let control = primaryControl {
            if !bottomChildren.isEmpty {
                bottomChildren.append(ViewNode(kind: .spacer(SpacerNode(minLength: 4))))
            }
            bottomChildren.append(control)
        }

        if !bottomChildren.isEmpty {
            rows.append(ViewNode(kind: .hstack(HStackNode(gap: 6, align: .center, children: bottomChildren))))
        } else if let bodyMetric {
            rows.append(ViewNode(kind: bodyMetric))
        }

        return ViewNode(kind: .vstack(VStackNode(gap: 4, children: rows)))
    }

    /// If even tightened rows are too tall, large widgets can often fit a
    /// vertical set of controls at native size before reducing to one action.
    public func actionSummary(title: String) -> ViewNode? {
        guard controls.count > 1 else { return nil }
        let (heading, _) = resolvedTexts(title: title)
        return ViewNode(kind: .vstack(VStackNode(gap: 8, children: [ViewNode(kind: .text(heading))] + controls)))
    }

    private func percentage(_ value: Double) -> ViewNode {
        caption(value.formatted(.percent.precision(.fractionLength(0))))
    }

    private func caption(_ value: String) -> ViewNode {
        ViewNode(kind: .text(TextNode(text: value, style: .caption, weight: .semibold, maxLines: 1)))
    }
}

public extension ViewDocument {
    /// Explicit island regions take precedence. If the author provides none,
    /// give the system a single icon and a bounded metric instead of a full card.
    func compactNode(for variant: ViewVariant) -> ViewNode? {
        if let explicit = variants?[variant] { return explicit }
        let layout = CompactLayout(root)
        switch variant {
        case .islandMinimal: return layout.icon
        case .islandCompactLeading: return variants?.islandMinimal ?? layout.icon
        case .islandCompactTrailing:
            guard variants?.islandCompactLeading == nil, variants?.islandMinimal == nil else { return nil }
            return layout.trailing
        case .lockScreenCircular: return layout.circular
        case .lockScreenRectangular: return layout.summary(title: "", includeControl: false)
        default: return node(for: variant)
        }
    }
}

public extension CompactLayout {
    /// SwiftUI measures the true height of each candidate. Reject rows that
    /// exceed the horizontal budget even before text and controls are measured.
    static func widgetCandidates(_ node: ViewNode, width: Int, allowTightening: Bool,
                                 compactHeight: Bool = false) -> [ViewNode] {
        var candidates: [ViewNode] = []
        func include(_ candidate: ViewNode) {
            if candidate.reservedWidth <= width, candidates.last != candidate { candidates.append(candidate) }
        }
        include(node)
        guard allowTightening, width > 0 else { return candidates }

        // First sacrifice only whitespace. Narrow fixed columns only if the
        // tighter row still cannot fit, leaving the full row height intact.
        let packed = node.tightened()
        let needed = packed.reservedWidth
        let scale = needed > width ? max(0.85, Double(width) / Double(needed)) : 1
        let narrow = scale < 1 ? node.tightened(widthScale: scale) : packed
        include(narrow)
        // On medium widgets even a few nested 4 pt gaps can displace a
        // complete row. Keep all columns, controls and text at native size.
        if compactHeight {
            include(node.tightened(widthScale: scale, compactHeight: true))
        }
        // Fixed heights can make the row fail the vertical fit test even
        // after the gaps were reduced. Keep the typography at its native size.
        include(node.tightened(widthScale: scale, shorten: true, compactHeight: compactHeight))
        return candidates
    }

    /// Unified progressive candidates for both fixed-size widgets (`width != nil`)
    /// and flexible-height Live Activities (`width == nil`):
    /// original -> tighter whitespace/insets -> stepped-down typography -> single-line wrap guard.
    static func fittingCandidates(
        _ node: ViewNode,
        width: Int? = nil,
        allowTightening: Bool,
        compactHeight: Bool = false
    ) -> [FittingCandidate] {
        var candidates: [FittingCandidate] = []
        func include(_ candidate: FittingCandidate) {
            if let width, width > 0, candidate.node.reservedWidth > width { return }
            if !candidates.contains(candidate) { candidates.append(candidate) }
        }

        if let width {
            guard width > 0 else { return [] }
            let whitespace = widgetCandidates(node, width: width, allowTightening: allowTightening,
                                              compactHeight: compactHeight)
            for (index, item) in whitespace.enumerated() {
                let insetScale: Double = index == 0 ? 1 : (index == 1 ? 0.7 : 0.5)
                include(FittingCandidate(node: item, insetScale: insetScale, compactChrome: false))
            }
            guard allowTightening else { return candidates }
            let packed = node.tightened()
            let scale = packed.reservedWidth > width ? max(0.85, Double(width) / Double(packed.reservedWidth)) : 1
            include(FittingCandidate(
                node: node.tightened(widthScale: scale, shorten: true, compactHeight: true, typographySteps: 1),
                insetScale: 0.45,
                compactChrome: true
            ))
            include(FittingCandidate(
                node: node.tightened(widthScale: scale, shorten: true, compactHeight: true, typographySteps: 2),
                insetScale: 0.35,
                compactChrome: true
            ))
            include(FittingCandidate(
                node: node.tightened(widthScale: scale, shorten: true, compactHeight: true,
                                     typographySteps: 2, capWrappingLines: true),
                insetScale: 0.35,
                compactChrome: true
            ))
            return candidates
        }

        include(FittingCandidate(node: node, insetScale: 1, compactChrome: false))
        guard allowTightening else { return candidates }

        include(FittingCandidate(node: node.tightened(), insetScale: 0.7, compactChrome: false))
        if compactHeight {
            include(FittingCandidate(node: node.tightened(compactHeight: true), insetScale: 0.5, compactChrome: false))
        }
        include(FittingCandidate(node: node.tightened(shorten: true, compactHeight: compactHeight),
                                 insetScale: 0.5, compactChrome: false))
        include(FittingCandidate(
            node: node.tightened(shorten: true, compactHeight: true, typographySteps: 1),
            insetScale: 0.45,
            compactChrome: true
        ))
        include(FittingCandidate(
            node: node.tightened(shorten: true, compactHeight: true, typographySteps: 2),
            insetScale: 0.35,
            compactChrome: true
        ))
        include(FittingCandidate(
            node: node.tightened(shorten: true, compactHeight: true, typographySteps: 2, capWrappingLines: true),
            insetScale: 0.35,
            compactChrome: true
        ))
        return candidates
    }
}

public extension ViewNode {
    /// A whole-card button must not contain another button, toggle or link.
    var containsControl: Bool { isControl || kind.children.contains(where: \.containsControl) }
}

private extension TextStyle {
    func steppedDown(by steps: Int) -> TextStyle {
        guard steps > 0 else { return self }
        var current = self
        for _ in 0..<steps {
            switch current {
            case .largeTitle: current = .title
            case .title: current = .headline
            case .headline, .body: current = .subheadline
            case .callout, .subheadline, .code: current = .footnote
            case .footnote, .caption: return .caption
            }
        }
        return current
    }
}

private extension SymbolSize {
    func steppedDown(by steps: Int) -> SymbolSize {
        guard steps > 0 else { return self }
        var current = self
        for _ in 0..<steps {
            switch current {
            case .large: current = .medium
            case .medium, .small: return .small
            }
        }
        return current
    }
}

private extension ViewNode {
    var reservedWidth: Int {
        let children = kind.children
        let space: Int
        switch kind {
        case .hstack(let row):
            space = children.reduce(0) { $0 + $1.reservedWidth } + row.resolvedGap * max(0, children.count - 1)
        case .grid(let grid):
            let columns = grid.resolvedColumns
            space = columns * (children.map(\.reservedWidth).max() ?? 0) + grid.resolvedGap * (columns - 1)
        default:
            space = children.map(\.reservedWidth).max() ?? 0
        }
        let minimum = max(space + 2 * (common.padding ?? 0), common.frame?.minWidth ?? 0)
        if case let .points(width) = common.frame?.width { return max(minimum, width) }
        return minimum
    }

    var isControl: Bool {
        switch kind {
        case .button, .toggle, .link: return true
        default: return false
        }
    }

    func tightened(
        widthScale: Double = 1,
        shorten: Bool = false,
        compactHeight: Bool = false,
        typographySteps: Int = 0,
        capWrappingLines: Bool = false
    ) -> ViewNode {
        if isControl { return self }
        var copy = self
        let children = kind.children.map {
            $0.tightened(
                widthScale: widthScale,
                shorten: shorten,
                compactHeight: compactHeight,
                typographySteps: typographySteps,
                capWrappingLines: capWrappingLines
            )
        }
        let controlRow = children.contains(where: \.isControl)
        func gap(_ value: Int) -> Int { controlRow ? value : min(value, max(2, value / 2)) }
        switch kind {
        case .hstack(var row):
            row.children = children
            row.gap = gap(row.resolvedGap)
            copy.kind = .hstack(row)
        case .vstack(var stack):
            stack.children = children
            // A single footer button can sit closer to the data above it.
            // Preserve separation between adjacent interactive rows.
            if compactHeight {
                let adjacentControls = zip(children, children.dropFirst()).contains {
                    $0.0.containsControl && $0.1.containsControl
                }
                if !adjacentControls { stack.gap = min(2, stack.resolvedGap) }
            } else {
                stack.gap = gap(stack.resolvedGap)
            }
            copy.kind = .vstack(stack)
        case .grid(var grid):
            grid.children = children
            grid.gap = gap(grid.resolvedGap)
            copy.kind = .grid(grid)
        case .zstack(var stack):
            stack.children = children
            copy.kind = .zstack(stack)
        case .spacer(var spacer) where compactHeight:
            if let minLength = spacer.minLength {
                spacer.minLength = min(minLength, 2)
                copy.kind = .spacer(spacer)
            }
        case .text(var text) where typographySteps > 0 || capWrappingLines:
            if typographySteps > 0 {
                let original = text.resolvedStyle
                if original == .code, text.design == nil {
                    text.design = .monospaced
                }
                let stepped = original.steppedDown(by: typographySteps)
                if original == .headline, stepped != .headline, text.weight == nil {
                    text.weight = .semibold
                }
                text.style = stepped
            }
            if capWrappingLines {
                text.maxLines = 1
            }
            copy.kind = .text(text)
        case .timer(var timer) where typographySteps > 0:
            let original = timer.resolvedStyle
            let stepped = original.steppedDown(by: typographySteps)
            if original == .headline, stepped != .headline, timer.weight == nil {
                timer.weight = .semibold
            }
            timer.style = stepped
            copy.kind = .timer(timer)
        case .date(var date) where typographySteps > 0:
            let original = date.resolvedStyle
            let stepped = original.steppedDown(by: typographySteps)
            if original == .headline, stepped != .headline, date.weight == nil {
                date.weight = .semibold
            }
            date.style = stepped
            copy.kind = .date(date)
        case .symbol(var symbol) where typographySteps > 0:
            symbol.size = symbol.resolvedSize.steppedDown(by: typographySteps)
            copy.kind = .symbol(symbol)
        default: break
        }
        if let padding = common.padding {
            copy.common.padding = typographySteps > 0 ? min(padding, 2) : gap(padding)
        }
        // Preserve action targets and the boxes enclosing them. Never shrink
        // the rendered tree with scaleEffect: WidgetKit hit testing is native.
        if var frame = common.frame, !containsControl {
            if case .points(let w) = frame.width, widthScale < 1, w > 32 {
                frame.width = .points(max(32, Int(Double(w) * widthScale)))
            }
            if shorten {
                let floor = typographySteps >= 2 ? 22 : (typographySteps == 1 ? 28 : 44)
                let num = typographySteps >= 2 ? 7 : (typographySteps == 1 ? 8 : 9)
                if case .points(let h) = frame.height, h > floor {
                    frame.height = .points(max(floor, h * num / 10))
                }
                if let minH = frame.minHeight, minH > floor {
                    frame.minHeight = max(floor, minH * num / 10)
                }
            }
            copy.common.frame = frame
        }
        return copy
    }
}
