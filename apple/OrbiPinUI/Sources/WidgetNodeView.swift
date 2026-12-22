import SwiftUI
import OrbiPinCore

typealias WidgetProps = [String:JSONValue]

extension Dictionary where Key == String, Value == JSONValue {
    func str(_ key:String, _ fallback:String = "") -> String {
        if case .string(let s) = self[key] { return s }
        return fallback
    }
    func num(_ key:String, _ fallback: Double = 0, within bounds: ClosedRange<Double> = 0...4096) -> Double {
        guard case .number(let x) = self[key], x.isFinite else { return fallback }
        return Swift.max(bounds.lowerBound, Swift.min(x, bounds.upperBound))
    }
    func obj(_ key:String) -> Self {
        if case .object(let fields) = self[key] { return fields }
        return [:]
    }
    func array(_ key:String) -> [JSONValue] {
        if case .array(let list) = self[key] { return list }
        return []
    }
    func yes(_ key:String) -> Bool { self[key] == .bool(true) }
    func doubles(_ key:String) -> [Double] {
        array(key).prefix(2048).compactMap {
            guard case .number(let value) = $0, value.isFinite else { return nil }
            return Swift.max(-1e12, Swift.min(value,1e12))
        }
    }
    var payload: [String:String] { obj("params").compactMapValues { if case .string(let x) = $0 { return x }; return nil } }
}

struct WidgetNodeView: View {
    let node: WidgetProps
    let env: NodeRenderEnvironment
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.orbiPreview) private var preview
    @ScaledMetric private var scale: CGFloat = 1
    private var type: String { node.str("type") }
    private var label: String { node.str("label",node.str("text")) }
    private var tint: Color { color(node["color"]) }
    private var gap: CGFloat { node.num("gap",6,within:0...96) }
    private var align: Alignment {
        switch node.str("alignment") {
        case "leading": return .leading
        case "topLeading": return .topLeading
        case "top": return .top
        case "topTrailing": return .topTrailing
        case "bottomLeading": return .bottomLeading
        case "bottomTrailing": return .bottomTrailing
        case "bottom": return .bottom
        case "trailing": return .trailing
        default: return .center
        }
    }
    private var font: Font {
        let weight: Font.Weight = ["bold":.bold,"semibold":.semibold,"medium":.medium,"heavy":.heavy,
                                   "light":.light,"black":.black,"thin":.thin][node.str("weight")] ?? .regular
        let design: Font.Design = ["rounded":.rounded,"serif":.serif,"monospaced":.monospaced][node.str("design")] ?? .default
        let points = node.num("font",15,within:6...120)
        return .system(size: points * scale, weight: weight, design: design)
    }
    private var padding: EdgeInsets {
        let p = node.obj("padding"), all = node.num("padding",0,within:0...128)
        return EdgeInsets(top:p.num("top",all),leading:p.num("leading",all),bottom:p.num("bottom",all),trailing:p.num("trailing",all))
    }
    private var radius: CGFloat {
        node.str("clip") == "capsule" || node.str("cornerRadius") == "full" || node.str("name") == "capsule"
            ? 2048 : node.num("cornerRadius",0,within:0...512)
    }
    private var outline: AnyShape {
        if node.str("clip") == "circle" || node.str("mask") == "circle" || node.str("name") == "circle" { return AnyShape(Circle()) }
        return AnyShape(RoundedRectangle(cornerRadius:radius,style:.continuous))
    }

    var body: some View { decorated() }

    private func color(_ value: JSONValue?, fallback: Color = .primary) -> Color {
        var raw = value
        if case .object(let pair) = value { raw = pair[scheme == .dark ? "dark":"light"] }
        guard case .string(let name) = raw else { return fallback }
        if name.hasPrefix("#"), let bits = UInt64(name.dropFirst(),radix:16), [7,9].contains(name.count) {
            let rgba = name.count == 7 ? (bits << 8) | 255 : bits
            return Color(.sRGB,red:Double((rgba>>24)&255)/255,green:Double((rgba>>16)&255)/255,
                         blue:Double((rgba>>8)&255)/255,opacity:Double(rgba&255)/255)
        }
        let p = env.palette
        return ["primary":p.text,"text":p.text,"muted":p.muted,"secondary":p.muted,"brand":p.brand,
                "accent":p.accent,"success":p.success,"warning":p.warning,"danger":p.danger,
                "red":.red,"green":.green,"blue":.blue,"orange":.orange,"purple":.purple,
                "black":.black,"white":.white,"clear":.clear,"gray":.gray,"yellow":.yellow][name] ?? fallback
    }

    private struct Child: Identifiable {
        let id: String
        let props: WidgetProps
    }
    private var children: some View {
        let items = node.array("children").enumerated().compactMap { index, value -> Child? in
            guard case .object(let props) = value else { return nil }
            let key = props["id"].map { String(describing:$0) } ?? "#\(index)"
            return Child(id:key, props:props)
        }
        return ForEach(items) { item in
            WidgetNodeView(node:item.props,env:env)
                .layoutPriority(item.props.num("layoutPriority",0,within:-10...10))
        }
    }

    private func button(_ fallback: AnyView, plain: Bool = false) -> AnyView {
        let id = node.str("actionId")
        let b = ButtonNode(label:label,actionId:id,params:node.payload,
            style: ActionButtonStyle(rawValue:node.str("style")) ?? (plain ? .plain:.secondary),
            symbol: node["symbol"] == nil ? nil : node.str("symbol"), disabled:node.yes("disabled"))
        guard env.capabilities.interactive, !id.isEmpty else { return fallback }
        if plain, let custom = env.interaction.custom { return custom(b,fallback) }
        if let builder = env.interaction.button { return builder(b,env.surfaceId) }
        return AnyView(OrbiPinButtonLabel(node:b).padding(.horizontal,8).padding(.vertical,5).background(.quaternary,in:Capsule()))
    }

    private func image(_ url: String) -> AnyView {
        guard !preview, !url.isEmpty else { return AnyView(Image(systemName:"photo")) }
        return AnyView(NodeView(node:ViewNode(kind:.image(ImageNode(source:.url(url),fit: .fit))),env:env))
    }

    // Erase only at recursive boundaries. Each data node still has stable
    // SwiftUI identity, so updating a label preserves sibling controls.
    private func content() -> AnyView {
        switch type {
        case "hstack": return AnyView(HStack(alignment:align.vertical,spacing:gap) { children })
        case "vstack","group","form","list","scrollview","section":
            let column = VStack(alignment: node["alignment"] == nil ? .leading : align.horizontal, spacing:gap) {
                if let title = node["title"], case .string(let text) = title {
                    Text(verbatim:text).font(.headline).accessibilityAddTraits(.isHeader)
                }
                children
            }
            if type == "scrollview", env.interaction.detail, node["height"] != nil {
                return AnyView(ScrollView { column })
            }
            if ["form","list"].contains(type) && env.interaction.detail {
                return AnyView(column.frame(maxWidth:.infinity,alignment:.leading).padding(12).background(.quaternary,in:RoundedRectangle(cornerRadius:14)))
            }
            return AnyView(column)
        case "wrap": return AnyView(WidgetFlow(gap:gap) { children })
        case "zstack": return AnyView(ZStack(alignment:align) { children })
        case "grid":
            let n = Int(node.num("columns",2,within:1...64))
            let columns = Array(repeating: GridItem(.flexible(minimum:0),spacing:gap,alignment:align),count:n)
            return AnyView(LazyVGrid(columns:columns,spacing:gap) { children })
        case "spacer": return AnyView(Spacer(minLength:node.num("minLength")))
        case "divider": return AnyView(Divider())
        case "text","richtext","markdown":
            var text = Text(verbatim:label)
            if type != "text", var rich = try? AttributedString(markdown:label,options:.init(interpretedSyntax:.inlineOnlyPreservingWhitespace)) {
                rich.link = nil
                text = Text(rich)
            }
            let truncation: Text.TruncationMode = node.str("truncation") == "middle" ? .middle : node.str("truncation") == "head" ? .head : .tail
            return AnyView(text.tracking(node.num("tracking",0,within:-4...20))
                .lineSpacing(node.num("lineSpacing")).truncationMode(truncation)
                .multilineTextAlignment(align.horizontal == .trailing ? .trailing : align.horizontal == .center ? .center:.leading)
                .lineLimit(node["lineLimit"] == nil ? nil : Int(node.num("lineLimit",1,within:1...64))))
        case "symbol": return AnyView(Image(systemName:OrbiSymbol.name(node.str("name"))))
        case "image": return image(node.str("url"))
        case "shape": return AnyView(outline.fill(tint))
        case "button":
            if node["children"] != nil { return button(AnyView(HStack(spacing:gap) { children }),plain:true) }
            return button(AnyView(Text(verbatim:label)))
        case "toggle":
            var payload = node.payload
            payload["value"] = node.yes("value") ? "false" : "true"
            let b = ToggleNode(label:label,isOn:node.yes("value"),actionId:node.str("actionId"),params:payload)
            if env.capabilities.interactive, let builder = env.interaction.toggle { return builder(b,env.surfaceId) }
            return AnyView(Toggle(isOn:.constant(b.isOn)) { Text(verbatim:label) }.toggleStyle(.switch).disabled(true))
        case "link":
            if let link = WidgetLinks.destination(node.str("url")), env.capabilities.links, !preview {
                return AnyView(Link(destination:link) { Text(verbatim:label) })
            }
            return AnyView(Text(verbatim:label))
        case "menu":
            if env.interaction.detail { return AnyView(Menu { children } label:{ Text(verbatim:label) }) }
            return AnyView(VStack(spacing:gap) { children })
        case "progress": return AnyView(ProgressView(value:node.num("value",0,within:0...1)).tint(tint))
        case "gauge","ring":
            return AnyView(Gauge(value:node.num("value",0,within:0...1)) {
                Text(verbatim:label)
            }.gaugeStyle(.accessoryCircularCapacity).tint(tint))
        case "timer","datetext":
            guard let date = ServerDate.parse(node.str("value")) else { return AnyView(Text("—")) }
            if type == "timer", node.str("style") == "countdown" {
                let start = min(Date(),date)
                return AnyView(Text(timerInterval:start...date, countsDown:true).monospacedDigit())
            }
            let style: Text.DateStyle = type == "timer" ? .timer : node.str("style") == "relative" ? .relative : node.str("style") == "date" ? .date : .time
            return AnyView(Text(date,style:style).monospacedDigit())
        case "badge","toast","alert":
            return AnyView(Text(verbatim:label).padding(.horizontal,9).padding(.vertical,4)
                .background(tint.opacity(0.12),in:Capsule()))
        case "skeleton": return AnyView(RoundedRectangle(cornerRadius:5).fill(.quaternary).frame(height:node.num("height",16)))
        case "loading": return AnyView(ProgressView().controlSize(.small))
        case "line","area","bar","pie","heatmap","canvas","path":
            return AnyView(WidgetPlot(node:node,tint:tint).frame(idealHeight:72))
        case "stepper","textfield","texteditor","securefield","numberfield","picker","datepicker","slider","colorpicker",
             "segmentedcontrol","calendar","imagepicker","map":
            if env.context == .app {
                return AnyView(WidgetFields(node:node,send:env.interaction.send ?? {_,_ in}).disabled(!env.interaction.detail))
            }
            return AnyView(Text(verbatim:label))
        default: return AnyView(EmptyView())
        }
    }

    private func decorated() -> AnyView {
        var view = content()
        if type != "button" && type != "toggle" && !node.str("actionId").isEmpty &&
            ["text","shape","symbol","image","hstack","vstack","zstack","grid","badge","group","wrap","canvas","heatmap"].contains(type) {
            view = button(view,plain:true)
        }
        if node["font"] != nil || node["weight"] != nil || node["design"] != nil { view = AnyView(view.font(font)) }
        if node["color"] != nil { view = AnyView(view.foregroundStyle(tint)) }
        if node["padding"] != nil { view = AnyView(view.padding(padding)) }
        if node["aspectRatio"] != nil { view = AnyView(view.aspectRatio(node.num("aspectRatio",1,within:0.01...100),contentMode:.fit)) }
        if node["width"] != nil || node["height"] != nil {
            view = AnyView(view.frame(width:dimension("width"),height:dimension("height"),alignment:align))
        }
        if node.yes("fill") || node["minWidth"] != nil || node["minHeight"] != nil || node["maxWidth"] != nil || node["maxHeight"] != nil {
            let width = node.yes("fill") || node.str("maxWidth") == "fill" ? CGFloat.infinity : dimension("maxWidth")
            let height = node.str("maxHeight") == "fill" ? CGFloat.infinity : dimension("maxHeight")
            view = AnyView(view.frame(minWidth:min(node.num("minWidth"),width ?? .infinity),maxWidth:width,
                                      minHeight:min(node.num("minHeight"),height ?? .infinity),maxHeight:height,alignment:align))
        }
        if let bg = node["background"] {
            let props = node.obj("background")
            if !props.array("colors").isEmpty {
                let gradient = LinearGradient(colors:props.array("colors").prefix(10).map { color($0) }, startPoint:.topLeading,endPoint:.bottomTrailing)
                view = AnyView(view.background(gradient,in:outline))
            } else if props["image"] != nil {
                view = AnyView(view.background(image(props.str("image"))))
            } else if bg == .string("material") {
                view = AnyView(view.background(.thinMaterial,in:outline))
            } else { view = AnyView(view.background(color(bg),in:outline)) }
        }
        if node["clip"] != nil || node["mask"] != nil || radius > 0 { view = AnyView(view.clipShape(outline)) }
        if case .object(let b) = node["border"] {
            let stroke = StrokeStyle(lineWidth:b.num("width",1,within:0...32),dash:b.doubles("dash").prefix(12).map { min(128,max(0.1,$0)) })
            view = AnyView(view.overlay(outline.stroke(color(b["color"]),style:stroke)))
        }
        if case .object(let s) = node["shadow"] {
            view = AnyView(view.shadow(color:color(s["color"],fallback:.black.opacity(0.2)),radius:s.num("radius",3,within:0...40),
                                     x:s.num("x",0,within:-200...200),y:s.num("y",0,within:-200...200)))
        }
        if node["opacity"] != nil { view = AnyView(view.opacity(node.num("opacity",1,within:0...1))) }
        if node["rotation"] != nil { view = AnyView(view.rotationEffect(.degrees(node.num("rotation",0,within:-360...360)))) }
        if node["scale"] != nil { view = AnyView(view.scaleEffect(node.num("scale",1,within:0...6))) }
        if case .object(let offset) = node["offset"] {
            view = AnyView(view.offset(x:offset.num("x",0,within:-512...512),y:offset.num("y",0,within:-512...512)))
        }
        if node.yes("skeleton") {
            view = AnyView(view.redacted(reason:.placeholder).disabled(true).accessibilityHidden(true))
            if env.context == .app && env.interaction.detail && node.str("effect") == "shimmer" && !reduceMotion {
                view = AnyView(view.modifier(WidgetShimmer()))
            }
        }
        if node.yes("loading") { view = AnyView(view.opacity(0.5).overlay(ProgressView()).disabled(true)) }
        if node.yes("disabled") { view = AnyView(view.disabled(true)) }
        if !reduceMotion {
            if node["contentTransition"] != nil {
                let transition: ContentTransition = node.str("contentTransition") == "numeric" ? .numericText() : .opacity
                view = AnyView(view.contentTransition(transition))
            }
            if node["transition"] != nil {
                let transition: AnyTransition = node.str("transition") == "slide" ? .slide : node.str("transition") == "scale" ? .scale : .opacity
                view = AnyView(view.transition(transition))
            }
            if node["animation"] != nil || node["contentTransition"] != nil {
                let animation: Animation = node.str("animation") == "spring" ? .spring(duration:0.35) : .easeInOut(duration:0.22)
                view = AnyView(view.animation(animation,value:node))
            }
        }
        if node["accessibilityLabel"] != nil { view = AnyView(view.accessibilityLabel(Text(verbatim:node.str("accessibilityLabel")))) }
        if node["accessibilityValue"] != nil { view = AnyView(view.accessibilityValue(Text(verbatim:node.str("accessibilityValue")))) }
        if env.interaction.detail, let send = env.interaction.send, case .object = node["swipe"] {
            let actions = node.obj("swipe")
            view = AnyView(view.gesture(DragGesture(minimumDistance:24).onEnded { drag in
                let x = drag.translation.width, y = drag.translation.height
                let key = abs(x) > abs(y) ? (x > 0 ? "right":"left") : (y > 0 ? "down":"up")
                if !actions.str(key).isEmpty { send(actions.str(key),[:]) }
            }))
        }
        return view
    }

    private func dimension(_ key:String) -> CGFloat? {
        if case .number = node[key] { return node.num(key) }
        return nil
    }
}

private struct WidgetShimmer: ViewModifier {
    @State private var moving = false
    func body(content:Content) -> some View {
        content.overlay {
            GeometryReader { frame in
                LinearGradient(colors:[.clear,.white.opacity(0.4),.clear],startPoint:.leading,endPoint:.trailing)
                    .offset(x:frame.size.width * (moving ? 1 : -1))
                    .onAppear { withAnimation(.linear(duration:1.3).repeatForever(autoreverses:false)) { moving = true } }
            }.mask(content)
        }
    }
}

private struct WidgetFlow: Layout {
    let gap: CGFloat
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        layout(proposal.width ?? 320, subviews, origin:nil)
    }
    func placeSubviews(in bounds:CGRect,proposal:ProposedViewSize,subviews:Subviews,cache:inout ()) {
        _ = layout(bounds.width, subviews, origin:bounds.origin)
    }
    private func layout(_ width:CGFloat,_ views:Subviews,origin:CGPoint?) -> CGSize {
        var x:CGFloat = 0, y:CGFloat = 0, height:CGFloat = 0, used:CGFloat = 0
        for view in views {
            let size = view.sizeThatFits(.unspecified)
            if x > 0 && x + size.width > width { y += height + gap; x = 0; height = 0 }
            if let origin { view.place(at:CGPoint(x:origin.x+x,y:origin.y+y),proposal:.init(size)) }
            used = max(used,x+size.width)
            x += size.width + gap
            height = max(height,size.height)
        }
        return CGSize(width:min(used,width),height:y+height)
    }
}
