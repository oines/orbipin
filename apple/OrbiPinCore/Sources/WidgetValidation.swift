import Foundation

/// The server validates the initial render. A later local tap can return an
/// entirely different tree, including previously hidden conditional branches.
/// Use the same View v2 decoding and binding rules, then enforce its budgets.
enum WidgetValidation {
    private typealias Object = [String: JSONValue]
    private static let fields: [String: Set<String>] = [
        "hstack": ["children", "gap", "align"], "vstack": ["children", "gap", "align"],
        "zstack": ["children", "align"], "grid": ["children", "columns", "gap", "align"],
        "spacer": ["minLength"], "divider": [],
        "text": ["text", "style", "weight", "design", "color", "align", "maxLines"],
        "symbol": ["name", "size", "weight", "color"],
        "image": ["source", "fit", "cornerRadius", "alt"],
        "shape": ["kind", "color", "opacity", "cornerRadius"],
        "timer": ["target", "direction", "style", "weight", "design", "color"],
        "date": ["date", "format", "style", "weight", "design", "color"],
        "progress": ["value", "color"], "gauge": ["value", "style", "color"],
        "sparkline": ["values", "style", "color"], "badge": ["text", "tone"],
        "button": ["label", "actionId", "params", "style", "symbol", "disabled"],
        "toggle": ["label", "isOn", "actionId", "params", "symbol"],
        "link": ["label", "url", "symbol", "style"]
    ]

    static func decode(_ document: JSONValue) throws -> ViewDocument {
        let bytes = try WidgetRuntime.encode(document)
        guard bytes.count <= 32768, case .object(let raw) = document,
              raw["version"] == .number(2), let root = raw["root"],
              raw.keys.allSatisfy({ ["version", "data", "root", "variants", "onTap"].contains($0) }) else {
            throw WidgetFailure.invalid("Expected a complete View v2 document of at most 32 KiB")
        }
        let data = try optionalObject(raw["data"])
        let variants = try optionalObject(raw["variants"])
        guard data.count <= 32 else { throw WidgetFailure.invalid("view.data exceeds 32 keys") }
        for (key, item) in data {
            guard validKey(key) else { throw WidgetFailure.invalid("Invalid view.data key") }
            switch item {
            case .string(let value) where value.unicodeScalars.count <= 512: break
            case .bool: break
            case .number(let number) where abs(number) <= 1e9: break
            case .array(let values) where values.count <= 60 && values.allSatisfy(validNumber): break
            default: throw WidgetFailure.invalid("Invalid value in view.data.\(key)")
            }
        }
        var count = 0
        try validate(root, data: data, depth: 0, count: &count)
        for (name, layout) in variants {
            guard ViewVariant(rawValue: name) != nil else {
                throw WidgetFailure.invalid("Unknown variant \(name)")
            }
            try validate(layout, data: data, depth: 0, count: &count)
        }
        let view = try JSONDecoder().decode(ViewDocument.self, from: bytes)
        if raw["onTap"] != nil {
            guard let target = view.onTap else { throw WidgetFailure.invalid("Invalid view.onTap") }
            if case .url = target, target.resolvedURL == nil { throw WidgetFailure.invalid("Invalid view.onTap URL") }
        }
        return view
    }

    private static func optionalObject(_ value: JSONValue?) throws -> Object {
        switch value {
        case nil, .null: return [:]
        case .object(let dictionary): return dictionary
        default: throw WidgetFailure.invalid("Invalid view.data or view.variants")
        }
    }

    private static func validNumber(_ value: JSONValue) -> Bool {
        if case .number(let number) = value { return abs(number) <= 1e9 }
        return false
    }

    private static func validKey(_ key: String) -> Bool {
        key.range(of: #"^[a-zA-Z_][a-zA-Z0-9_]{0,31}\z"#, options: .regularExpression) != nil
    }

    private static func validate(_ raw: JSONValue, data: Object, depth: Int, count: inout Int) throws {
        count += 1
        guard count <= 256, depth <= 12, case .object(var object) = raw else {
            throw WidgetFailure.invalid("Expected a node within the View v2 depth and node limits")
        }
        if let condition = object.removeValue(forKey: "when") {
            var leaves = 0
            guard depth > 0, validCondition(condition, data: data, depth: 1, leaves: &leaves) else {
                throw WidgetFailure.invalid("Invalid when condition")
            }
        }
        // Validate each node once, including invisible children. Resolve tap
        // aliases before checking the set of allowed fields.
        if let children = object["children"] {
            guard case .array(let items) = children, items.count <= 24 else {
                throw WidgetFailure.invalid("Expected at most 24 children")
            }
            object["children"] = .array([])
            for item in items { try validate(item, data: data, depth: depth + 1, count: &count) }
        }
        guard case .object(let resolved) = try ViewResolver.resolveNode(.object(object), data: data),
              case .string(let type) = resolved["type"], let allowed = fields[type],
              resolved.keys.allSatisfy({ $0 == "type" || $0 == "padding" || $0 == "frame" || allowed.contains($0) })
        else { throw WidgetFailure.invalid("Unknown View v2 node or property") }
        let node = try ViewResolver.decodeNode(.object(resolved))
        if let frame = resolved["frame"] {
            guard case .object(let values) = frame, values.keys.allSatisfy({
                ["width", "height", "minWidth", "minHeight", "maxWidth", "maxHeight"].contains($0)
            }), let spec = node.common.frame,
                  validAxis(spec.width, spec.minWidth, spec.maxWidth),
                  validAxis(spec.height, spec.minHeight, spec.maxHeight)
            else { throw WidgetFailure.invalid("Invalid \(type).frame") }
        }
        let hasSize = node.common.frame?.width != nil && node.common.frame?.height != nil
        let spacings = [0, 4, 8, 12, 16, 20, 24]
        guard spacings.contains(node.common.padding ?? 0) else { throw WidgetFailure.invalid("Invalid padding") }
        func text(_ value: String, _ limit: Int) -> Bool { (1...limit).contains(value.unicodeScalars.count) }
        func action(_ id: String, _ params: [String: String]?) -> Bool {
            id.utf8.count <= 80 && !id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                (params?.count ?? 0) <= 16 && (params ?? [:]).allSatisfy {
                    $0.key.utf8.count <= 64 && $0.value.utf8.count <= 256
                }
        }
        let valid: Bool
        switch node.kind {
        case .hstack(let stack): valid = spacings.contains(stack.resolvedGap)
        case .vstack(let stack): valid = spacings.contains(stack.resolvedGap)
        case .grid(let grid): valid = spacings.contains(grid.resolvedGap) && (1...4).contains(grid.columns ?? 2)
        case .spacer(let spacer): valid = (0...200).contains(spacer.resolvedMinLength)
        case .text(let label): valid = text(label.text, 240) && (1...4).contains(label.maxLines ?? 1)
        case .symbol(let symbol): valid = text(symbol.name, 80)
        case .image(let image):
            guard case .asset(let name) = image.source, case .object(let source) = resolved["source"],
                  source.count == 2 else { throw WidgetFailure.invalid("Local images must use bundled assets") }
            valid = hasSize && name.range(of: #"^[A-Za-z0-9_.-]{1,80}\z"#, options: .regularExpression) != nil &&
                (image.alt.map { text($0, 80) } ?? true)
        case .shape(let shape): valid = hasSize && (0.05...1).contains(shape.opacity ?? 1)
        case .timer(let timer): valid = timer.targetDate != nil
        case .date(let date): valid = date.dateValue != nil
        case .progress(let progress): valid = (0...1).contains(progress.value)
        case .gauge(let gauge): valid = (0...1).contains(gauge.value)
        case .sparkline(let plot): valid = (1...60).contains(plot.values.count) && plot.values.allSatisfy { abs($0) <= 1e9 }
        case .badge(let badge): valid = text(badge.text, 40)
        case .button(let button):
            valid = text(button.label, 40) && action(button.actionId, button.params) &&
                (button.symbol.map { text($0, 80) } ?? true)
        case .toggle(let toggle):
            valid = text(toggle.label, 40) && action(toggle.actionId, toggle.params) &&
                (toggle.symbol.map { text($0, 80) } ?? true)
        case .link(let link):
            valid = text(link.label, 40) && link.resolvedURL != nil && (link.symbol.map { text($0, 80) } ?? true)
        case .divider, .zstack: valid = true
        }
        if !valid { throw WidgetFailure.invalid("Invalid \(type) properties") }
    }

    private static func validAxis(_ dimension: FrameDimension?, _ min: Int?, _ max: Int?) -> Bool {
        if case .points(let points) = dimension {
            return (8...400).contains(points) && min == nil && max == nil
        }
        return (min ?? 0) >= 0 && (max ?? 400) <= 400 && (min ?? 0) <= (max ?? 400)
    }

    private static func validCondition(_ raw: JSONValue, data: Object, depth: Int, leaves: inout Int) -> Bool {
        guard depth <= 4, case .object(let fields) = raw else { return false }
        if let group = fields["all"] ?? fields["any"] {
            guard fields.count == 1, case .array(let items) = group, (1...8).contains(items.count) else { return false }
            return items.allSatisfy { validCondition($0, data: data, depth: depth + 1, leaves: &leaves) }
        }
        if let child = fields["not"] {
            return fields.count == 1 && validCondition(child, data: data, depth: depth + 1, leaves: &leaves)
        }
        leaves += 1
        guard leaves <= 16, fields.keys.allSatisfy({ ["ref", "op", "value"].contains($0) }),
              case .string(let ref) = fields["ref"], validKey(ref),
              case .string(let op) = fields["op"] ?? .string("truthy") else { return false }
        switch (op, fields["value"]) {
        case ("truthy", nil), ("exists", nil): return true
        case ("eq", .string), ("ne", .string):
            if case .string = data[ref] { return true }
        case ("eq", .bool), ("ne", .bool):
            if case .bool = data[ref] { return true }
        case ("eq", .number), ("ne", .number), ("gt", .number), ("gte", .number), ("lt", .number), ("lte", .number):
            if case .number(let n) = fields["value"], abs(n) > 1e18 { return false }
            if case .number = data[ref] { return true }
        default: return false
        }
        return data[ref] == nil
    }
}
