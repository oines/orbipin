import SwiftUI
import OrbiPinCore

/// Render dense plots with a single Canvas instead of one SwiftUI view per point.
struct WidgetPlot: View {
    let node: WidgetProps
    let tint: Color

    var body: some View {
        Canvas { ctx, size in
            guard size.width > 0, size.height > 0 else { return }
            let type = node.str("type")
            let w = size.width, h = size.height
            if type == "canvas" || type == "path" {
                var path = Path()
                for case .object(let item) in node.array("commands").prefix(512) {
                    func point(_ key:String = "") -> CGPoint {
                        CGPoint(x:item.num("x"+key,0,within:-2...2)*w, y:item.num("y"+key,0,within:-2...2)*h)
                    }
                    let rect = CGRect(origin:point(),size:CGSize(width:item.num("width",0,within:0...2)*w,
                                                               height:item.num("height",0,within:0...2)*h))
                    switch item.str("op") {
                    case "move": path.move(to:point())
                    case "line": path.addLine(to:point())
                    case "curve": path.addCurve(to:point(),control1:point("1"),control2:point("2"))
                    case "rect": path.addRect(rect)
                    case "ellipse": path.addEllipse(in:rect)
                    case "close": path.closeSubpath()
                    case "fill": ctx.fill(path,with:.color(tint)); path = Path()
                    case "stroke": ctx.stroke(path,with:.color(tint),lineWidth:item.num("width",1,within:0.1...32)); path = Path()
                    default: break
                    }
                }
                if !path.isEmpty { ctx.stroke(path,with:.color(tint),lineWidth:1) }
                return
            }
            let values = node.doubles("values")
            guard !values.isEmpty else { return }
            let low = min(values.min() ?? 0,0), high = max(values.max() ?? 1,0)
            let range = max(high-low,0.000001)
            let n = CGFloat(values.count)
            if type == "heatmap" {
                let columns = Int(node.num("columns",14,within:1...128))
                let rows = (values.count+columns-1)/columns
                let dx = w/CGFloat(columns), dy = h/CGFloat(rows)
                let gap = min(node.num("gap",2),min(dx,dy)*0.6)
                for (i,x) in values.enumerated() {
                    let cell = CGRect(x:CGFloat(i%columns)*dx,y:CGFloat(i/columns)*dy,width:dx-gap,height:dy-gap)
                    ctx.fill(Path(roundedRect:cell,cornerRadius:min(dx,dy)*0.22),
                             with:.color(x == 0 ? .secondary.opacity(0.12) : tint.opacity(0.2+0.8*(x-low)/range)))
                }
            } else if type == "pie" {
                let total = values.reduce(0) { $0+max($1,0) }
                guard total > 0 else { return }
                let center = CGPoint(x:w/2,y:h/2)
                var start = -90.0
                for (i,x) in values.enumerated() where x > 0 {
                    let end = start+360*x/total
                    var slice = Path()
                    slice.move(to:center)
                    slice.addArc(center:center,radius:min(w,h)/2,startAngle:.degrees(start),endAngle:.degrees(end),clockwise:false)
                    slice.closeSubpath()
                    ctx.fill(slice,with:.color(tint.opacity(1-0.8*Double(i)/Double(n))))
                    start = end
                }
            } else {
                let zero = h*high/range
                var plot = Path()
                for (i,value) in values.enumerated() {
                    let x = CGFloat(i), y = (high-value)/range*h
                    if type == "bar" {
                        let rect = CGRect(x:x*w/n, y:min(y,zero), width:w/n*0.8, height:abs(zero-y))
                        ctx.fill(Path(roundedRect:rect,cornerRadius:2),with:.color(tint))
                    } else {
                        let point = CGPoint(x:w*x/max(1,n-1),y:y)
                        if i == 0 { plot.move(to:point) } else { plot.addLine(to:point) }
                    }
                }
                if type == "area" {
                    plot.addLine(to:CGPoint(x:w,y:zero))
                    plot.addLine(to:CGPoint(x:0,y:zero))
                    plot.closeSubpath()
                    ctx.fill(plot,with:.color(tint.opacity(0.25)))
                } else if type == "line" { ctx.stroke(plot,with:.color(tint),lineWidth:2) }
            }
        }.clipped()
    }
}
