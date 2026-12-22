import Foundation

/// Presentation variants a `ViewDocument` can describe.
public enum ViewVariant: String, CaseIterable, Hashable, Sendable {
    case widgetSmall
    case widgetMedium
    case widgetLarge
    case widgetExtraLarge
    case lockScreen
    case lockScreenCircular
    case lockScreenRectangular
    case lockScreenInline
    case islandMinimal
    case islandCompactLeading
    case islandCompactTrailing
    case islandExpandedLeading
    case islandExpandedTrailing
    case islandExpandedCenter
    case islandExpandedBottom
    case menuBar
}

public enum SemanticColor: String, Codable, Hashable, Sendable {
    case text
    case muted
    case brand
    case accent
    case success
    case warning
    case danger
}

public enum TextStyle: String, Codable, Hashable, Sendable {
    case largeTitle
    case title
    case headline
    case subheadline
    case body
    case callout
    case footnote
    case caption
    case code
}

public enum FontWeight: String, Codable, Hashable, Sendable {
    case regular
    case medium
    case semibold
    case bold
}

public enum FontDesign: String, Codable, Hashable, Sendable {
    case `default`
    case rounded
    case serif
    case monospaced
}

public enum NodeAlign: String, Codable, Hashable, Sendable {
    case leading
    case center
    case trailing
}

public enum HStackAlign: String, Codable, Hashable, Sendable {
    case top
    case center
    case bottom
}

public enum ZStackAlign: String, Codable, Hashable, Sendable {
    case topLeading
    case top
    case topTrailing
    case leading
    case center
    case trailing
    case bottomLeading
    case bottom
    case bottomTrailing
}

public enum BadgeTone: String, Codable, Hashable, Sendable {
    case neutral
    case brand
    case success
    case warning
    case danger
}

public enum SymbolSize: String, Codable, Hashable, Sendable {
    case small
    case medium
    case large
}

public enum ActionButtonStyle: String, Codable, Hashable, Sendable {
    case primary
    case secondary
    case plain
}

public enum GaugeStyle: String, Codable, Hashable, Sendable {
    case circular
    case linear
}

public enum SparklineStyle: String, Codable, Hashable, Sendable {
    case line
    case bar
}

public enum TimerDirection: String, Codable, Hashable, Sendable {
    case down
    case up
}

public enum DateFormat: String, Codable, Hashable, Sendable {
    case time
    case date
    case relative
    case offset
}

public enum ImageFit: String, Codable, Hashable, Sendable {
    case fit
    case fill
}

public enum CornerRadiusToken: String, Codable, Hashable, Sendable {
    case none
    case small
    case medium
    case large
    case full
}

public enum ShapeCornerRadius: String, Codable, Hashable, Sendable {
    case small
    case medium
    case large
}

public enum ShapeKind: String, Codable, Hashable, Sendable {
    case rectangle
    case roundedRectangle
    case circle
    case capsule
}

// MARK: - Frame & common attributes

public enum FrameDimension: Equatable, Hashable, Sendable {
    case points(Int)
    case fill
}

extension FrameDimension: Codable {
    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if let value = try? container.decode(Int.self) {
            self = .points(value)
            return
        }
        if let value = try? container.decode(String.self), value == "fill" {
            self = .fill
            return
        }
        throw DecodingError.dataCorruptedError(
            in: container,
            debugDescription: "Frame dimension must be a number or \"fill\""
        )
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .points(let value):
            try container.encode(value)
        case .fill:
            try container.encode("fill")
        }
    }
}

public struct FrameSpec: Codable, Equatable, Hashable, Sendable {
    public var width: FrameDimension?
    public var height: FrameDimension?
    public var minWidth: Int?
    public var maxWidth: Int?
    public var minHeight: Int?
    public var maxHeight: Int?

    public init(
        width: FrameDimension? = nil,
        height: FrameDimension? = nil,
        minWidth: Int? = nil,
        maxWidth: Int? = nil,
        minHeight: Int? = nil,
        maxHeight: Int? = nil
    ) {
        self.width = width
        self.height = height
        self.minWidth = minWidth
        self.maxWidth = maxWidth
        self.minHeight = minHeight
        self.maxHeight = maxHeight
    }
}

public struct NodeCommon: Equatable, Hashable, Sendable {
    public var frame: FrameSpec?
    public var padding: Int?

    public init(frame: FrameSpec? = nil, padding: Int? = nil) {
        self.frame = frame
        self.padding = padding
    }
}

// MARK: - Node payloads

public struct HStackNode: Codable, Equatable, Hashable, Sendable {
    public var gap: Int?
    public var align: HStackAlign?
    public var children: [ViewNode]

    public init(gap: Int? = nil, align: HStackAlign? = nil, children: [ViewNode] = []) {
        self.gap = gap
        self.align = align
        self.children = children
    }

    public var resolvedGap: Int { gap ?? 8 }
    public var resolvedAlign: HStackAlign { align ?? .center }
}

public struct VStackNode: Codable, Equatable, Hashable, Sendable {
    public var gap: Int?
    public var align: NodeAlign?
    public var children: [ViewNode]

    public init(gap: Int? = nil, align: NodeAlign? = nil, children: [ViewNode] = []) {
        self.gap = gap
        self.align = align
        self.children = children
    }

    public var resolvedGap: Int { gap ?? 8 }
    public var resolvedAlign: NodeAlign { align ?? .leading }
}

public struct ZStackNode: Codable, Equatable, Hashable, Sendable {
    public var align: ZStackAlign?
    public var children: [ViewNode]

    public init(align: ZStackAlign? = nil, children: [ViewNode] = []) {
        self.align = align
        self.children = children
    }

    public var resolvedAlign: ZStackAlign { align ?? .center }
}

public struct GridNode: Codable, Equatable, Hashable, Sendable {
    public var columns: Int?
    public var gap: Int?
    public var align: NodeAlign?
    public var children: [ViewNode]

    public init(columns: Int? = nil, gap: Int? = nil, align: NodeAlign? = nil, children: [ViewNode] = []) {
        self.columns = columns
        self.gap = gap
        self.align = align
        self.children = children
    }

    public var resolvedColumns: Int { min(max(columns ?? 2, 1), 4) }
    public var resolvedGap: Int { gap ?? 8 }
    public var resolvedAlign: NodeAlign { align ?? .leading }
}

public struct SpacerNode: Codable, Equatable, Hashable, Sendable {
    public var minLength: Int?

    public init(minLength: Int? = nil) {
        self.minLength = minLength
    }

    public var resolvedMinLength: Int { minLength ?? 0 }
}

public struct TextNode: Codable, Equatable, Hashable, Sendable {
    public var text: String
    public var style: TextStyle?
    public var weight: FontWeight?
    public var design: FontDesign?
    public var color: SemanticColor?
    public var align: NodeAlign?
    public var maxLines: Int?

    public init(
        text: String,
        style: TextStyle? = nil,
        weight: FontWeight? = nil,
        design: FontDesign? = nil,
        color: SemanticColor? = nil,
        align: NodeAlign? = nil,
        maxLines: Int? = nil
    ) {
        self.text = text
        self.style = style
        self.weight = weight
        self.design = design
        self.color = color
        self.align = align
        self.maxLines = maxLines
    }

    public var resolvedStyle: TextStyle { style ?? .body }
    public var resolvedColor: SemanticColor { color ?? .text }
    public var resolvedAlign: NodeAlign { align ?? .leading }
    public var resolvedMaxLines: Int? {
        guard let maxLines else { return nil }
        return min(max(maxLines, 1), 4)
    }
}

public struct SymbolNode: Codable, Equatable, Hashable, Sendable {
    public var name: String
    public var size: SymbolSize?
    public var weight: FontWeight?
    public var color: SemanticColor?

    public init(
        name: String,
        size: SymbolSize? = nil,
        weight: FontWeight? = nil,
        color: SemanticColor? = nil
    ) {
        self.name = name
        self.size = size
        self.weight = weight
        self.color = color
    }

    public var resolvedSize: SymbolSize { size ?? .medium }
    public var resolvedColor: SemanticColor { color ?? .text }
}

public enum ImageSource: Equatable, Hashable, Sendable {
    case url(String)
    case asset(String)
}

extension ImageSource: Codable {
    private enum CodingKeys: String, CodingKey {
        case kind
        case url
        case name
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let kind = try container.decode(String.self, forKey: .kind)
        switch kind {
        case "url":
            self = .url(try container.decode(String.self, forKey: .url))
        case "asset":
            self = .asset(try container.decode(String.self, forKey: .name))
        default:
            throw DecodingError.dataCorruptedError(
                forKey: .kind,
                in: container,
                debugDescription: "Unsupported image source kind: \(kind)"
            )
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        switch self {
        case .url(let url):
            try container.encode("url", forKey: .kind)
            try container.encode(url, forKey: .url)
        case .asset(let name):
            try container.encode("asset", forKey: .kind)
            try container.encode(name, forKey: .name)
        }
    }
}

public struct ImageNode: Codable, Equatable, Hashable, Sendable {
    public var source: ImageSource
    public var fit: ImageFit?
    public var cornerRadius: CornerRadiusToken?
    public var alt: String?

    public init(
        source: ImageSource,
        fit: ImageFit? = nil,
        cornerRadius: CornerRadiusToken? = nil,
        alt: String? = nil
    ) {
        self.source = source
        self.fit = fit
        self.cornerRadius = cornerRadius
        self.alt = alt
    }

    public var resolvedFit: ImageFit { fit ?? .fit }
    public var resolvedCornerRadius: CornerRadiusToken { cornerRadius ?? .none }
}

public struct ShapeNode: Codable, Equatable, Hashable, Sendable {
    public var kind: ShapeKind?
    public var color: SemanticColor?
    public var opacity: Double?
    public var cornerRadius: ShapeCornerRadius?

    public init(
        kind: ShapeKind? = nil,
        color: SemanticColor? = nil,
        opacity: Double? = nil,
        cornerRadius: ShapeCornerRadius? = nil
    ) {
        self.kind = kind
        self.color = color
        self.opacity = opacity
        self.cornerRadius = cornerRadius
    }

    public var resolvedKind: ShapeKind { kind ?? .rectangle }
    public var resolvedColor: SemanticColor { color ?? .muted }
    public var resolvedOpacity: Double { min(max(opacity ?? 1, 0), 1) }
    public var resolvedCornerRadius: ShapeCornerRadius { cornerRadius ?? .medium }
}

public struct TimerNode: Codable, Equatable, Hashable, Sendable {
    public var target: String
    public var direction: TimerDirection?
    public var style: TextStyle?
    public var weight: FontWeight?
    public var design: FontDesign?
    public var color: SemanticColor?

    public init(
        target: String,
        direction: TimerDirection? = nil,
        style: TextStyle? = nil,
        weight: FontWeight? = nil,
        design: FontDesign? = nil,
        color: SemanticColor? = nil
    ) {
        self.target = target
        self.direction = direction
        self.style = style
        self.weight = weight
        self.design = design
        self.color = color
    }

    public var resolvedDirection: TimerDirection { direction ?? .down }
    public var resolvedStyle: TextStyle { style ?? .body }
    public var resolvedColor: SemanticColor { color ?? .text }
    public var targetDate: Date? { ServerDate.parse(target) }
}

public struct DateNode: Codable, Equatable, Hashable, Sendable {
    public var date: String
    public var format: DateFormat?
    public var style: TextStyle?
    public var weight: FontWeight?
    public var design: FontDesign?
    public var color: SemanticColor?

    public init(
        date: String,
        format: DateFormat? = nil,
        style: TextStyle? = nil,
        weight: FontWeight? = nil,
        design: FontDesign? = nil,
        color: SemanticColor? = nil
    ) {
        self.date = date
        self.format = format
        self.style = style
        self.weight = weight
        self.design = design
        self.color = color
    }

    public var resolvedFormat: DateFormat { format ?? .time }
    public var resolvedStyle: TextStyle { style ?? .body }
    public var resolvedColor: SemanticColor { color ?? .text }
    public var dateValue: Date? { ServerDate.parse(date) }
}

public struct ProgressNode: Codable, Equatable, Hashable, Sendable {
    public var value: Double
    public var color: SemanticColor?

    public init(value: Double, color: SemanticColor? = nil) {
        self.value = value
        self.color = color
    }

    public var resolvedColor: SemanticColor { color ?? .brand }
    public var clampedValue: Double { min(max(value, 0), 1) }
}

public struct GaugeNode: Codable, Equatable, Hashable, Sendable {
    public var value: Double
    public var style: GaugeStyle?
    public var color: SemanticColor?

    public init(value: Double, style: GaugeStyle? = nil, color: SemanticColor? = nil) {
        self.value = value
        self.style = style
        self.color = color
    }

    public var resolvedStyle: GaugeStyle { style ?? .circular }
    public var resolvedColor: SemanticColor { color ?? .brand }
    public var clampedValue: Double { min(max(value, 0), 1) }
}

public struct SparklineNode: Codable, Equatable, Hashable, Sendable {
    public var values: [Double]
    public var style: SparklineStyle?
    public var color: SemanticColor?

    public init(values: [Double], style: SparklineStyle? = nil, color: SemanticColor? = nil) {
        self.values = values
        self.style = style
        self.color = color
    }

    public var resolvedStyle: SparklineStyle { style ?? .line }
    public var resolvedColor: SemanticColor { color ?? .brand }
}

public struct BadgeNode: Codable, Equatable, Hashable, Sendable {
    public var text: String
    public var tone: BadgeTone?

    public init(text: String, tone: BadgeTone? = nil) {
        self.text = text
        self.tone = tone
    }

    public var resolvedTone: BadgeTone { tone ?? .neutral }
}

public struct ButtonNode: Codable, Equatable, Hashable, Sendable {
    public var label: String
    public var actionId: String
    public var params: [String: String]?
    public var style: ActionButtonStyle?
    public var symbol: String?
    public var disabled: Bool?

    public init(
        label: String,
        actionId: String,
        params: [String: String]? = nil,
        style: ActionButtonStyle? = nil,
        symbol: String? = nil,
        disabled: Bool? = nil
    ) {
        self.label = label
        self.actionId = actionId
        self.params = params
        self.style = style
        self.symbol = symbol
        self.disabled = disabled
    }

    public var resolvedStyle: ActionButtonStyle { style ?? .secondary }
    public var isDisabled: Bool { disabled ?? false }
}

public struct ToggleNode: Codable, Equatable, Hashable, Sendable {
    public var label: String
    public var isOn: Bool
    public var actionId: String
    public var params: [String: String]?
    public var symbol: String?

    public init(
        label: String,
        isOn: Bool,
        actionId: String,
        params: [String: String]? = nil,
        symbol: String? = nil
    ) {
        self.label = label
        self.isOn = isOn
        self.actionId = actionId
        self.params = params
        self.symbol = symbol
    }
}

/// URLs never carry executable program actions. Only a document supplied by
/// the authenticated workspace can provide an action and its parameters.
public enum TapAction: Encodable, Equatable, Hashable, Sendable {
    case url(String)
    case action(actionId: String, params: [String: String]?)

    public init(url: String) { self = .url(url) }

    public var resolvedURL: URL? {
        guard case .url(let raw) = self else { return nil }
        return WidgetLinks.destination(raw)
    }

    init?(_ resolved: JSONValue) {
        guard case .object(let fields) = resolved else { return nil }
        if case .string(let raw)? = fields["url"], fields.count == 1 {
            self = .url(raw)
            return
        }
        guard fields.keys.allSatisfy({ $0 == "actionId" || $0 == "params" }),
              case .string(let id)? = fields["actionId"], id.utf8.count <= 80,
              !id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        var params: [String: String]?
        if let raw = fields["params"] {
            guard case .object(let values) = raw, values.count <= 16 else { return nil }
            var strings = [String: String]()
            for (key, value) in values {
                guard key.utf8.count <= 64, case .string(let s) = value, s.utf8.count <= 256 else { return nil }
                strings[key] = s
            }
            params = strings
        }
        self = .action(actionId: id, params: params)
    }

    private enum CodingKeys: String, CodingKey { case url, actionId, params }

    public func encode(to encoder: Encoder) throws {
        var out = encoder.container(keyedBy: CodingKeys.self)
        switch self {
        case .url(let raw): try out.encode(raw, forKey: .url)
        case .action(let id, let params):
            try out.encode(id, forKey: .actionId)
            try out.encodeIfPresent(params, forKey: .params)
        }
    }
}

public struct LinkNode: Codable, Equatable, Hashable, Sendable {
    public var label: String
    public var url: String
    public var symbol: String?
    public var style: ActionButtonStyle?

    public init(label: String, url: String, symbol: String? = nil, style: ActionButtonStyle? = nil) {
        self.label = label
        self.url = url
        self.symbol = symbol
        self.style = style
    }

    public var resolvedURL: URL? { WidgetLinks.destination(url) }
}

// MARK: - Node

public enum NodeKind: Equatable, Hashable, Sendable {
    case hstack(HStackNode)
    case vstack(VStackNode)
    case zstack(ZStackNode)
    case grid(GridNode)
    case spacer(SpacerNode)
    case divider
    case text(TextNode)
    case symbol(SymbolNode)
    case image(ImageNode)
    case shape(ShapeNode)
    case timer(TimerNode)
    case date(DateNode)
    case progress(ProgressNode)
    case gauge(GaugeNode)
    case sparkline(SparklineNode)
    case badge(BadgeNode)
    case button(ButtonNode)
    case toggle(ToggleNode)
    case link(LinkNode)

    public var children: [ViewNode] {
        switch self {
        case .hstack(let node): return node.children
        case .vstack(let node): return node.children
        case .zstack(let node): return node.children
        case .grid(let node): return node.children
        default: return []
        }
    }
}

public struct ViewNode: Equatable, Hashable, Sendable {
    /// Device-rendered v3 tree. The original v2 fallback remains on the wire.
    public var widget: [String: JSONValue]?
    public var common: NodeCommon
    public var kind: NodeKind

    public init(kind: NodeKind, frame: FrameSpec? = nil, padding: Int? = nil) {
        self.common = NodeCommon(frame: frame, padding: padding)
        self.kind = kind
    }
}

extension ViewNode: Codable {
    private enum CodingKeys: String, CodingKey {
        case type
        case frame
        case padding
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let type = try container.decode(String.self, forKey: .type)
        let frame = try container.decodeIfPresent(FrameSpec.self, forKey: .frame)
        let padding = try container.decodeIfPresent(Int.self, forKey: .padding)
        self.common = NodeCommon(frame: frame, padding: padding)
        switch type {
        case "hstack":
            self.kind = .hstack(try HStackNode(from: decoder))
        case "vstack":
            self.kind = .vstack(try VStackNode(from: decoder))
        case "zstack":
            self.kind = .zstack(try ZStackNode(from: decoder))
        case "grid":
            self.kind = .grid(try GridNode(from: decoder))
        case "spacer":
            self.kind = .spacer(try SpacerNode(from: decoder))
        case "divider":
            self.kind = .divider
        case "text":
            self.kind = .text(try TextNode(from: decoder))
        case "symbol":
            self.kind = .symbol(try SymbolNode(from: decoder))
        case "image":
            self.kind = .image(try ImageNode(from: decoder))
        case "shape":
            self.kind = .shape(try ShapeNode(from: decoder))
        case "timer":
            self.kind = .timer(try TimerNode(from: decoder))
        case "date":
            self.kind = .date(try DateNode(from: decoder))
        case "progress":
            self.kind = .progress(try ProgressNode(from: decoder))
        case "gauge":
            self.kind = .gauge(try GaugeNode(from: decoder))
        case "sparkline":
            self.kind = .sparkline(try SparklineNode(from: decoder))
        case "badge":
            self.kind = .badge(try BadgeNode(from: decoder))
        case "button":
            self.kind = .button(try ButtonNode(from: decoder))
        case "toggle":
            self.kind = .toggle(try ToggleNode(from: decoder))
        case "link":
            self.kind = .link(try LinkNode(from: decoder))
        default:
            throw DecodingError.dataCorruptedError(
                forKey: .type,
                in: container,
                debugDescription: "Unsupported node type: \(type)"
            )
        }
    }

    public func encode(to encoder: Encoder) throws {
        if let widget { try widget.encode(to: encoder); return }
        var container = encoder.container(keyedBy: CodingKeys.self)
        switch kind {
        case .hstack(let node):
            try container.encode("hstack", forKey: .type)
            try node.encode(to: encoder)
        case .vstack(let node):
            try container.encode("vstack", forKey: .type)
            try node.encode(to: encoder)
        case .zstack(let node):
            try container.encode("zstack", forKey: .type)
            try node.encode(to: encoder)
        case .grid(let node):
            try container.encode("grid", forKey: .type)
            try node.encode(to: encoder)
        case .spacer(let node):
            try container.encode("spacer", forKey: .type)
            try node.encode(to: encoder)
        case .divider:
            try container.encode("divider", forKey: .type)
        case .text(let node):
            try container.encode("text", forKey: .type)
            try node.encode(to: encoder)
        case .symbol(let node):
            try container.encode("symbol", forKey: .type)
            try node.encode(to: encoder)
        case .image(let node):
            try container.encode("image", forKey: .type)
            try node.encode(to: encoder)
        case .shape(let node):
            try container.encode("shape", forKey: .type)
            try node.encode(to: encoder)
        case .timer(let node):
            try container.encode("timer", forKey: .type)
            try node.encode(to: encoder)
        case .date(let node):
            try container.encode("date", forKey: .type)
            try node.encode(to: encoder)
        case .progress(let node):
            try container.encode("progress", forKey: .type)
            try node.encode(to: encoder)
        case .gauge(let node):
            try container.encode("gauge", forKey: .type)
            try node.encode(to: encoder)
        case .sparkline(let node):
            try container.encode("sparkline", forKey: .type)
            try node.encode(to: encoder)
        case .badge(let node):
            try container.encode("badge", forKey: .type)
            try node.encode(to: encoder)
        case .button(let node):
            try container.encode("button", forKey: .type)
            try node.encode(to: encoder)
        case .toggle(let node):
            try container.encode("toggle", forKey: .type)
            try node.encode(to: encoder)
        case .link(let node):
            try container.encode("link", forKey: .type)
            try node.encode(to: encoder)
        }
        try container.encodeIfPresent(common.frame, forKey: .frame)
        try container.encodeIfPresent(common.padding, forKey: .padding)
    }
}

// MARK: - Variants & document

public struct ViewVariants: Codable, Equatable, Hashable, Sendable {
    public var widgetSmall: ViewNode?
    public var widgetMedium: ViewNode?
    public var widgetLarge: ViewNode?
    public var widgetExtraLarge: ViewNode?
    public var lockScreen: ViewNode?
    public var lockScreenCircular: ViewNode?
    public var lockScreenRectangular: ViewNode?
    public var lockScreenInline: ViewNode?
    public var islandMinimal: ViewNode?
    public var islandCompactLeading: ViewNode?
    public var islandCompactTrailing: ViewNode?
    public var islandExpandedLeading: ViewNode?
    public var islandExpandedTrailing: ViewNode?
    public var islandExpandedCenter: ViewNode?
    public var islandExpandedBottom: ViewNode?
    public var menuBar: ViewNode?

    public init(
        widgetSmall: ViewNode? = nil,
        widgetMedium: ViewNode? = nil,
        widgetLarge: ViewNode? = nil,
        widgetExtraLarge: ViewNode? = nil,
        lockScreen: ViewNode? = nil,
        lockScreenCircular: ViewNode? = nil,
        lockScreenRectangular: ViewNode? = nil,
        lockScreenInline: ViewNode? = nil,
        islandMinimal: ViewNode? = nil,
        islandCompactLeading: ViewNode? = nil,
        islandCompactTrailing: ViewNode? = nil,
        islandExpandedLeading: ViewNode? = nil,
        islandExpandedTrailing: ViewNode? = nil,
        islandExpandedCenter: ViewNode? = nil,
        islandExpandedBottom: ViewNode? = nil,
        menuBar: ViewNode? = nil
    ) {
        self.widgetSmall = widgetSmall
        self.widgetMedium = widgetMedium
        self.widgetLarge = widgetLarge
        self.widgetExtraLarge = widgetExtraLarge
        self.lockScreen = lockScreen
        self.lockScreenCircular = lockScreenCircular
        self.lockScreenRectangular = lockScreenRectangular
        self.lockScreenInline = lockScreenInline
        self.islandMinimal = islandMinimal
        self.islandCompactLeading = islandCompactLeading
        self.islandCompactTrailing = islandCompactTrailing
        self.islandExpandedLeading = islandExpandedLeading
        self.islandExpandedTrailing = islandExpandedTrailing
        self.islandExpandedCenter = islandExpandedCenter
        self.islandExpandedBottom = islandExpandedBottom
        self.menuBar = menuBar
    }

    public subscript(variant: ViewVariant) -> ViewNode? {
        get {
            switch variant {
            case .widgetSmall: return widgetSmall
            case .widgetMedium: return widgetMedium
            case .widgetLarge: return widgetLarge
            case .widgetExtraLarge: return widgetExtraLarge
            case .lockScreen: return lockScreen
            case .lockScreenCircular: return lockScreenCircular
            case .lockScreenRectangular: return lockScreenRectangular
            case .lockScreenInline: return lockScreenInline
            case .islandMinimal: return islandMinimal
            case .islandCompactLeading: return islandCompactLeading
            case .islandCompactTrailing: return islandCompactTrailing
            case .islandExpandedLeading: return islandExpandedLeading
            case .islandExpandedTrailing: return islandExpandedTrailing
            case .islandExpandedCenter: return islandExpandedCenter
            case .islandExpandedBottom: return islandExpandedBottom
            case .menuBar: return menuBar
            }
        }
        set {
            switch variant {
            case .widgetSmall: widgetSmall = newValue
            case .widgetMedium: widgetMedium = newValue
            case .widgetLarge: widgetLarge = newValue
            case .widgetExtraLarge: widgetExtraLarge = newValue
            case .lockScreen: lockScreen = newValue
            case .lockScreenCircular: lockScreenCircular = newValue
            case .lockScreenRectangular: lockScreenRectangular = newValue
            case .lockScreenInline: lockScreenInline = newValue
            case .islandMinimal: islandMinimal = newValue
            case .islandCompactLeading: islandCompactLeading = newValue
            case .islandCompactTrailing: islandCompactTrailing = newValue
            case .islandExpandedLeading: islandExpandedLeading = newValue
            case .islandExpandedTrailing: islandExpandedTrailing = newValue
            case .islandExpandedCenter: islandExpandedCenter = newValue
            case .islandExpandedBottom: islandExpandedBottom = newValue
            case .menuBar: menuBar = newValue
            }
        }
    }

    public var isEmpty: Bool {
        ViewVariant.allCases.allSatisfy { self[$0] == nil }
    }

    public var hasExpandedRegions: Bool {
        islandExpandedLeading != nil || islandExpandedTrailing != nil ||
            islandExpandedCenter != nil || islandExpandedBottom != nil
    }
}

public struct ViewDocument: Equatable, Hashable, Sendable {
    public var version: Int
    public var root: ViewNode
    public var variants: ViewVariants?
    public private(set) var onTap: TapAction?

    /// Original JSON as received from the server (including `data`, `$ref` bindings
    /// and `when` conditions). Retained so re-encoding for Live Activity matches the
    /// server's 4 KB size accounting byte-for-byte instead of expanding bound values.
    private var rawJSON: JSONValue?

    public init(version: Int = 2, root: ViewNode, variants: ViewVariants? = nil, onTap: TapAction? = nil) {
        self.version = version
        self.root = root
        self.variants = variants
        self.onTap = onTap
        self.rawJSON = nil
    }

    init(version: Int, root: ViewNode, variants: ViewVariants?, onTap: TapAction?, rawJSON: JSONValue?) {
        self.version = version
        self.root = root
        self.variants = variants
        self.onTap = onTap
        self.rawJSON = rawJSON
    }

    public static func == (lhs: ViewDocument, rhs: ViewDocument) -> Bool {
        lhs.version == rhs.version && lhs.root == rhs.root && lhs.variants == rhs.variants && lhs.onTap == rhs.onTap
    }

    public func hash(into hasher: inout Hasher) {
        hasher.combine(version)
        hasher.combine(root)
        hasher.combine(variants)
        hasher.combine(onTap)
    }

    /// Returns the node to render for a presentation variant using the protocol
    /// fallback rules. Returns nil for omitted optional regions (for example
    /// `islandCompactTrailing` or an individual expanded Dynamic Island region).
    public func node(for variant: ViewVariant) -> ViewNode? {
        if let explicit = variants?[variant] {
            return explicit
        }
        switch variant {
        case .islandCompactTrailing:
            return nil
        case .islandCompactLeading:
            return variants?.islandMinimal ?? root
        case .islandExpandedLeading, .islandExpandedTrailing, .islandExpandedCenter, .islandExpandedBottom:
            if variants?.hasExpandedRegions == true {
                return nil
            }
            if variant == .islandExpandedBottom {
                return variants?.lockScreen ?? root
            }
            return nil
        default:
            return root
        }
    }

    /// Let the host refresh a finished countdown without running a background loop.
    public var countdownDeadline: Date? {
        func deadline(_ node: [String:JSONValue]) -> Date? {
            if node["type"] == .string("timer"), node["style"] == .string("countdown"),
               case .string(let text) = node["value"], let date = ServerDate.parse(text), date > Date() { return date }
            guard case .array(let children) = node["children"] else { return nil }
            return children.compactMap { child -> Date? in
                guard case .object(let fields) = child else { return nil }
                return deadline(fields)
            }.min()
        }
        return root.widget.flatMap(deadline)
    }

    /// Collects unique remote image URLs in reading order (root first, then variants).
    public func imageURLs() -> [String] {
        var ordered: [String] = []
        var seen = Set<String>()
        func images(_ fields: [String:JSONValue]) {
            if case .string(let url) = fields["url"], fields["type"] == .string("image"), seen.insert(url).inserted {
                ordered.append(url)
            }
            if case .object(let bg) = fields["background"], case .string(let url) = bg["image"], seen.insert(url).inserted {
                ordered.append(url)
            }
            if case .array(let children) = fields["children"] {
                for case .object(let child) in children { images(child) }
            }
        }
        func walk(_ node: ViewNode) {
            if let widget = node.widget { images(widget) }
            if case .image(let image) = node.kind, case .url(let url) = image.source, !seen.contains(url) {
                seen.insert(url)
                ordered.append(url)
            }
            for child in node.kind.children {
                walk(child)
            }
        }
        walk(root)
        if let variants {
            for variant in ViewVariant.allCases {
                if let node = variants[variant] {
                    walk(node)
                }
            }
        }
        return ordered
    }

    /// Returns a copy limited to `root` and the Lock Screen / Dynamic Island variants,
    /// matching the protocol's Live Activity content-state subset and 4 KB budget.
    public var liveActivityView: ViewDocument {
        let selectedVariants: ViewVariants?
        if let variants {
            let selected = ViewVariants(
                lockScreen: variants.lockScreen,
                islandMinimal: variants.islandMinimal,
                islandCompactLeading: variants.islandCompactLeading,
                islandCompactTrailing: variants.islandCompactTrailing,
                islandExpandedLeading: variants.islandExpandedLeading,
                islandExpandedTrailing: variants.islandExpandedTrailing,
                islandExpandedCenter: variants.islandExpandedCenter,
                islandExpandedBottom: variants.islandExpandedBottom
            )
            selectedVariants = selected.isEmpty ? nil : selected
        } else {
            selectedVariants = nil
        }
        return ViewDocument(
            version: version,
            root: root,
            variants: selectedVariants,
            onTap: onTap,
            rawJSON: rawJSON.flatMap(Self.liveActivityRaw)
        )
    }

    private static let liveActivityVariantNames: Set<String> = [
        "lockScreen",
        "islandMinimal", "islandCompactLeading", "islandCompactTrailing",
        "islandExpandedLeading", "islandExpandedTrailing", "islandExpandedCenter", "islandExpandedBottom",
    ]

    /// Mirrors the server's `LiveActivityView` filter on the raw JSON document.
    private static func liveActivityRaw(_ raw: JSONValue) -> JSONValue? {
        guard case .object(let document) = raw else { return nil }
        var output: [String: JSONValue] = [:]
        for key in ["version", "data", "root", "onTap"] {
            if let value = document[key] {
                output[key] = value
            }
        }
        if case .object(let variants)? = document["variants"] {
            let kept = variants.filter { liveActivityVariantNames.contains($0.key) }
            if !kept.isEmpty {
                output["variants"] = .object(kept)
            }
        }
        return .object(output)
    }
}

extension ViewDocument: Codable {
    /// Used by the device runtime and the offline Swift renderer. Normalized
    /// nodes also carry a text summary for compact and inline presentations.
    static func widgetNode(_ raw: [String:JSONValue], detail: Bool = false, title: String = "") throws -> ViewNode {
        var count = 0, points = 0
        func summary(_ node: [String:JSONValue], _ depth: Int) throws -> String? {
            count += 1
            guard depth <= 20, count <= (detail ? 1536 : 768),
                  case .string(let type) = node["type"], !type.isEmpty else {
                throw DecodingError.dataCorrupted(.init(codingPath: [],debugDescription:"Invalid widget node or layout budget"))
            }
            if case .array(let values) = node["values"] ?? node["commands"] {
                points += values.count
                guard points <= 2048 else {
                    throw DecodingError.dataCorrupted(.init(codingPath: [],debugDescription:"Widget chart budget exceeded"))
                }
            }
            var text: String?
            if case .string(let s) = node["text"] { text = s }
            if case .array(let children) = node["children"] {
                for case .object(let child) in children {
                    let next = try summary(child,depth+1)
                    if text == nil { text = next }
                }
            }
            return text
        }
        let text = try summary(raw,0) ?? title
        var node = ViewNode(kind:.text(TextNode(text:text)))
        node.widget = raw
        return node
    }

    private enum CodingKeys: String, CodingKey {
        case version
        case data
        case root
        case variants
        case onTap
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        version = try container.decode(Int.self, forKey: .version)
        if version == 3 {
            root = try Self.widgetNode(container.decode([String:JSONValue].self, forKey:.root))
            var layouts = ViewVariants()
            let raw = try container.decodeIfPresent([String:[String:JSONValue]].self,forKey:.variants) ?? [:]
            for (name,item) in raw {
                if let variant = ViewVariant(rawValue:name) { layouts[variant] = try Self.widgetNode(item) }
            }
            variants = layouts.isEmpty ? nil : layouts
            return
        }
        var data: [String: JSONValue] = [:]
        var rawDocument: [String: JSONValue] = ["version": .number(Double(version))]
        if let rawData = try container.decodeIfPresent(JSONValue.self, forKey: .data) {
            if case .object(let obj) = rawData {
                data = obj
                rawDocument["data"] = rawData
            } else if rawData != .null {
                throw DecodingError.dataCorruptedError(
                    forKey: .data,
                    in: container,
                    debugDescription: "view.data must be an object"
                )
            }
        }
        let rawRoot = try container.decode(JSONValue.self, forKey: .root)
        rawDocument["root"] = rawRoot
        guard let resolvedRoot = try ViewResolver.resolveNode(rawRoot, data: data) else {
            throw DecodingError.dataCorruptedError(
                forKey: .root,
                in: container,
                debugDescription: "view.root was hidden by a condition"
            )
        }
        root = try ViewResolver.decodeNode(resolvedRoot)

        if let raw = try container.decodeIfPresent(JSONValue.self, forKey: .onTap) {
            rawDocument["onTap"] = raw
            onTap = TapAction(try ViewResolver.resolveValue(raw, data: data))
        }

        if let rawVariants = try container.decodeIfPresent(JSONValue.self, forKey: .variants), rawVariants != .null {
            guard case .object(let obj) = rawVariants else {
                throw DecodingError.dataCorruptedError(
                    forKey: .variants,
                    in: container,
                    debugDescription: "view.variants must be an object"
                )
            }
            rawDocument["variants"] = rawVariants
            var built = ViewVariants()
            for (name, value) in obj {
                guard let variant = ViewVariant(rawValue: name) else { continue }
                if let resolved = try ViewResolver.resolveNode(value, data: data) {
                    built[variant] = try ViewResolver.decodeNode(resolved)
                }
            }
            variants = built.isEmpty ? nil : built
        } else {
            variants = nil
        }
        rawJSON = .object(rawDocument)
    }

    public func encode(to encoder: Encoder) throws {
        if let rawJSON {
            try rawJSON.encode(to: encoder)
            return
        }
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(version, forKey: .version)
        try container.encode(root, forKey: .root)
        try container.encodeIfPresent(variants, forKey: .variants)
        try container.encodeIfPresent(onTap, forKey: .onTap)
    }
}

// MARK: - Declarative binding & condition resolution

enum ViewResolver {
    private static let structuralKeys: Set<String> = [
        "type", "children", "when", "frame", "padding", "align", "gap", "columns",
        "minLength", "maxLines", "fit", "cornerRadius", "kind"
    ]

    static func resolveNode(_ raw: JSONValue, data: [String: JSONValue], isRoot: Bool = true) throws -> JSONValue? {
        guard case .object(var object) = raw else {
            throw DecodingError.dataCorrupted(
                DecodingError.Context(codingPath: [], debugDescription: "View node must be an object")
            )
        }
        if let whenValue = object["when"] {
            guard !isRoot else {
                throw DecodingError.dataCorrupted(
                    DecodingError.Context(codingPath: [], debugDescription: "A root or variant cannot have a when condition")
                )
            }
            if !evaluate(whenValue, data: data) {
                return nil
            }
            object.removeValue(forKey: "when")
        }
        if case .array(let children) = object["children"] {
            var resolvedChildren: [JSONValue] = []
            for child in children {
                if let resolved = try resolveNode(child, data: data, isRoot: false) {
                    resolvedChildren.append(resolved)
                }
            }
            object["children"] = .array(resolvedChildren)
        }
        for key in object.keys where !structuralKeys.contains(key) {
            if let value = object[key] {
                object[key] = try resolveValue(value, data: data)
            }
        }
        // The service normalizes these aliases before publication. Offline
        // previews can also receive a program's unnormalized authoring JSON.
        if case .string(let kind)? = object["type"], kind == "link" || kind == "button" {
            if let nested = object.removeValue(forKey: "onTap") {
                guard case .object(let fields) = nested, TapAction(nested) != nil,
                      object["url"] == nil, object["actionId"] == nil, object["params"] == nil else {
                    throw DecodingError.dataCorrupted(.init(codingPath: [], debugDescription: "Conflicting tap targets"))
                }
                object.merge(fields) { existing, _ in existing }
            }
            if object["url"] != nil, object["actionId"] != nil || object["params"] != nil {
                throw DecodingError.dataCorrupted(.init(codingPath: [], debugDescription: "Conflicting tap targets"))
            }
            if kind == "button", object["url"] != nil {
                object["type"] = .string("link")
                if object["style"] == nil { object["style"] = .string("secondary") }
            } else if kind == "link", object["actionId"] != nil {
                object["type"] = .string("button")
                if object["style"] == nil { object["style"] = .string("plain") }
            }
        }
        return .object(object)
    }

    static func resolveValue(_ value: JSONValue, data: [String: JSONValue]) throws -> JSONValue {
        if case .object(let object) = value, object.count == 1, let rawRef = object["$ref"] {
            guard case .string(let key) = rawRef else {
                throw DecodingError.dataCorrupted(
                    DecodingError.Context(codingPath: [], debugDescription: "$ref must be a string")
                )
            }
            guard let resolved = data[key] else {
                throw DecodingError.dataCorrupted(
                    DecodingError.Context(codingPath: [], debugDescription: "$ref \"\(key)\" not found in view.data")
                )
            }
            return resolved
        }
        switch value {
        case .array(let array):
            return .array(try array.map { try resolveValue($0, data: data) })
        case .object(let object):
            var resolved: [String: JSONValue] = [:]
            for (key, item) in object {
                resolved[key] = try resolveValue(item, data: data)
            }
            return .object(resolved)
        default:
            return value
        }
    }

    static func evaluate(_ raw: JSONValue, data: [String: JSONValue]) -> Bool {
        guard case .object(let object) = raw else { return false }
        if case .array(let items)? = object["all"] {
            return items.allSatisfy { evaluate($0, data: data) }
        }
        if case .array(let items)? = object["any"] {
            return items.contains { evaluate($0, data: data) }
        }
        if let notValue = object["not"] {
            return !evaluate(notValue, data: data)
        }
        guard case .string(let key)? = object["ref"] else { return false }
        let value = data[key]
        var op = "truthy"
        if case .string(let rawOp)? = object["op"] {
            op = rawOp
        }
        switch op {
        case "truthy":
            guard let value else { return false }
            switch value {
            case .bool(let flag): return flag
            case .number(let number): return number != 0
            case .string(let text): return !text.isEmpty
            case .array(let items): return !items.isEmpty
            default: return false
            }
        case "exists":
            guard let value else { return false }
            if case .null = value { return false }
            return true
        case "eq", "ne":
            guard let value, let target = object["value"] else { return false }
            let equal: Bool
            switch (value, target) {
            case (.bool(let lhs), .bool(let rhs)): equal = lhs == rhs
            case (.string(let lhs), .string(let rhs)): equal = lhs == rhs
            case (.number(let lhs), .number(let rhs)): equal = lhs == rhs
            default: return false
            }
            return op == "eq" ? equal : !equal
        case "gt", "gte", "lt", "lte":
            guard case .number(let lhs)? = value, case .number(let rhs)? = object["value"] else {
                return false
            }
            switch op {
            case "gt": return lhs > rhs
            case "gte": return lhs >= rhs
            case "lt": return lhs < rhs
            default: return lhs <= rhs
            }
        default:
            return false
        }
    }

    static func decodeNode(_ json: JSONValue) throws -> ViewNode {
        let data = try JSONEncoder().encode(json)
        return try JSONDecoder().decode(ViewNode.self, from: data)
    }
}
