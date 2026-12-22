import Foundation

/// Derive a compact representation from document contents, never from the
/// program name. Keep this separate from protocol resolution and re-encoding.
public struct CompactLayout {
    private var symbol: String?
    private var texts: [TextNode] = []
    private var metric: NodeKind?
    private var controls: [ViewNode] = []

    public init(_ node: ViewNode) { collect(node) }

    private mutating func collect(_ node: ViewNode) {
        switch node.kind {
        case .symbol(let value):
            if symbol == nil { symbol = value.name }
        case .text(var value):
            guard texts.count < 2, !value.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
            value.style = texts.isEmpty ? .headline : .caption
            value.maxLines = 1
            texts.append(value)
        case .timer(var timer):
            timer.style = .subheadline
            metric = .timer(timer)
        case .progress, .gauge, .badge, .date:
            if metric == nil { metric = node.kind }
        case .button, .toggle, .link:
            controls.append(node)
        default:
            for child in node.kind.children { collect(child) }
        }
    }

    public var icon: ViewNode {
        ViewNode(kind: .symbol(SymbolNode(name: symbol ?? "rectangle.stack.fill", size: .small)))
    }

    /// Keep the narrow trailing slot single-line, including for user-provided
    /// roots with multiple rows. A timer stays live using the native Text timer.
    public var trailing: ViewNode? {
        switch metric {
        case .timer(let value): return ViewNode(kind: .timer(value))
        case .gauge(let gauge): return percentage(gauge.clampedValue)
        case .progress(let progress): return percentage(progress.clampedValue)
        case .badge(let badge): return caption(badge.text)
        default: return texts.first.map { caption($0.text) }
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
        let heading = texts.first ?? TextNode(text: title, style: .headline, maxLines: 1)
        var rows = [ViewNode(kind: .text(heading))]
        if let metric {
            rows.append(ViewNode(kind: metric))
        } else if texts.count > 1 {
            rows.append(ViewNode(kind: .text(texts[1])))
        }
        if includeControl {
            for control in controls {
                if case .link = control.kind { continue }
                rows.append(ViewNode(kind: control.kind))
                break
            }
        }
        return ViewNode(kind: .vstack(VStackNode(gap: 6, children: rows)))
    }

    /// If even tightened rows are too tall, large widgets can often fit a
    /// vertical set of controls at native size before reducing to one action.
    public func actionSummary(title: String) -> ViewNode? {
        guard controls.count > 1 else { return nil }
        let heading = texts.first ?? TextNode(text: title, style: .headline, maxLines: 1)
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
}

public extension ViewNode {
    /// A whole-card button must not contain another button, toggle or link.
    var containsControl: Bool { isControl || kind.children.contains(where: \.containsControl) }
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

    func tightened(widthScale: Double = 1, shorten: Bool = false, compactHeight: Bool = false) -> ViewNode {
        if isControl { return self }
        var copy = self
        let children = kind.children.map {
            $0.tightened(widthScale: widthScale, shorten: shorten, compactHeight: compactHeight)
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
        default: break
        }
        if let padding = common.padding { copy.common.padding = gap(padding) }
        // Preserve action targets and the boxes enclosing them. Never shrink
        // the rendered tree with scaleEffect: WidgetKit hit testing is native.
        if var frame = common.frame, !containsControl {
            if case .points(let w) = frame.width, widthScale < 1, w > 32 {
                frame.width = .points(max(32, Int(Double(w) * widthScale)))
            }
            if case .points(let h) = frame.height, shorten, h > 44 {
                frame.height = .points(max(44, h * 9 / 10))
            }
            copy.common.frame = frame
        }
        return copy
    }
}
