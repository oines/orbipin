import Foundation
import ImageIO
import OrbiPinCore
import OrbiPinUI
import SwiftUI
import UniformTypeIdentifiers

// The backdrop, shadows and headline are store graphics. The widget contents
// and container are rendered by the app's unmodified PreviewFrame.
extension Color {
    init(_ n: UInt32) {
        self.init(
            .sRGB, red: Double(n >> 16) / 255, green: Double(n >> 8 & 0xff) / 255, blue: Double(n & 0xff) / 255,
            opacity: 1)
    }
}

struct Flow: Shape {
    let n: Int
    func path(in bounds: CGRect) -> Path {
        let w = bounds.width
        let h = bounds.height
        func point(_ x: Double, _ y: Double) -> CGPoint { CGPoint(x: x * w, y: y * h) }
        var p = Path()
        switch n {
        case 0:
            p.move(to: point(-0.1, 0.68))
            p.addCurve(to: point(1.12, 0.03), control1: point(0.33, 0.24), control2: point(0.72, 0.91))
            p.addLine(to: point(1.1, 1.2))
            p.addLine(to: point(-0.1, 1.2))
        case 1:
            p.move(to: point(-0.1, 0.16))
            p.addCurve(to: point(1.1, 0.69), control1: point(0.27, 1.08), control2: point(0.66, 0.14))
            p.addLine(to: point(1.1, 1.2))
            p.addLine(to: point(-0.1, 1.2))
        case 2:
            p.move(to: point(-0.05, 0.98))
            p.addCurve(to: point(1.05, 0.26), control1: point(0.38, 0.32), control2: point(0.62, 1.12))
            p.addLine(to: point(1.05, 1.2))
            p.addLine(to: point(-0.05, 1.2))
        case 3:
            p.move(to: point(-0.05, 0.6))
            p.addCurve(to: point(1.05, 1.17), control1: point(0.35, 1.18), control2: point(0.63, 0.34))
            p.addLine(to: point(1.05, 1.2))
            p.addLine(to: point(-0.05, 1.2))
        case 4:
            p.move(to: point(-0.1, 0.29))
            p.addCurve(to: point(1.1, -0.24), control1: point(0.16, 0.95), control2: point(0.84, 0.19))
            p.addLine(to: point(1.1, -0.2))
            p.addLine(to: point(-0.1, -0.2))
        default: break
        }
        p.closeSubpath()
        return p
    }
}
struct Paper: View {
    let alt: Bool
    var body: some View {
        ZStack {
            LinearGradient(
                colors: [Color(0x56B0F6), Color(0xACEDF7), Color(0xEFFAFB), Color(0xABD1FC)], startPoint: .topLeading,
                endPoint: .bottomTrailing)
            RadialGradient(
                colors: [Color(0xF9FFFC), Color(0xFAF3FF).opacity(0)], center: UnitPoint(x: 0.27, y: 0.29),
                startRadius: 0, endRadius: 455)
            RadialGradient(
                colors: [Color(0xABB0FF), Color(0xDDE8FF).opacity(0)], center: UnitPoint(x: 0.92, y: 0.03),
                startRadius: 0, endRadius: 330)
            Flow(n: 4).fill(
                LinearGradient(
                    colors: [.white.opacity(0.62), .white.opacity(0.05), Color(0x9ABEFF).opacity(0.35)],
                    startPoint: .bottomLeading, endPoint: .topTrailing)
            )
            .overlay(Flow(n: 4).stroke(.white.opacity(0.45), lineWidth: 0.9))
            Flow(n: 0).fill(
                LinearGradient(
                    colors: [Color(0x86FFEB), Color(0x98F6F4).opacity(0.85), Color(0x5572F0)], startPoint: .leading,
                    endPoint: .trailing)
            )
            .shadow(color: Color(0x228BED).opacity(0.15), radius: 27, y: -16)
            .overlay(Flow(n: 0).stroke(.white.opacity(0.46), lineWidth: 1.2)).blur(radius: alt ? 3 : 1.8)
            RadialGradient(
                colors: [Color(0x8FFFEE).opacity(0.86), Color(0xA1FAFA).opacity(0.0)],
                center: UnitPoint(x: 0.16, y: 0.66), startRadius: 10, endRadius: 270)
            Flow(n: 1).fill(
                LinearGradient(
                    colors: [Color(0x72DFFF), Color(0xCEE8FF).opacity(0.56), Color(0xCDE1FA).opacity(0.35)],
                    startPoint: .leading, endPoint: .trailing)
            )
            .overlay(Flow(n: 1).stroke(.white.opacity(0.48), lineWidth: 0.8))
            .shadow(color: Color(0x4887F5).opacity(0.15), radius: 35, y: -12)
            Flow(n: 2).fill(
                LinearGradient(
                    colors: [Color(0x31A2FA), Color(0x2963E3), Color(0x7CBAFF), Color(0xB9CFFF)],
                    startPoint: .bottomLeading, endPoint: .topTrailing)
            )
            .overlay(Flow(n: 2).stroke(.white.opacity(0.5), lineWidth: 1)).shadow(
                color: Color(0x076AEF).opacity(0.26), radius: 22, y: -10
            ).blur(radius: 0.35)
            RadialGradient(
                colors: [Color(0xCDB9FE).opacity(0.67), Color(0xFEFEFF).opacity(0.0)],
                center: UnitPoint(x: 0.94, y: 0.73), startRadius: 0, endRadius: 280)
            Flow(n: 3).fill(
                LinearGradient(
                    colors: [
                        Color(0x51DFCF), Color(0x88E1FA).opacity(0.90), Color(0x568FFF).opacity(0.13),
                        .white.opacity(0.65),
                    ], startPoint: .leading, endPoint: .trailing)
            )
            .overlay(Flow(n: 3).stroke(.white.opacity(0.65), lineWidth: 0.8))
            .shadow(color: Color(0x105ED4).opacity(0.17), radius: 19, y: -9)
            RadialGradient(
                colors: [Color(0xF4FFFF).opacity(0.59), Color(0xCFDEFB).opacity(0)],
                center: UnitPoint(x: 0.50, y: 0.46), startRadius: 0, endRadius: 375)
        }.clipped()
    }
}

struct StoreArtwork: View {
    let cards: [String: Card]
    let header: Bool

    func widget(_ id: String, _ x: CGFloat, _ y: CGFloat, _ scale: CGFloat, tilt: Double = 0) -> some View {
        let card = cards[id]!
        let surface = PreviewFamily.widget.surface(in: card)!
        return PreviewFrame(card: card, surface: surface, family: .widget, size: PreviewFamily.widget.sizes[0])
            .environment(\.colorScheme, id == "uptime" ? .dark : .light)
            .compositingGroup()
            .shadow(color: Color(0x203E6F).opacity(0.1), radius: 3, y: 3)
            .shadow(color: Color(0x1F4874).opacity(id == "uptime" ? 0.2 : 0.14), radius: 17, y: 15)
            .scaleEffect(scale).rotationEffect(.degrees(tilt)).position(x: x, y: y)
    }

    var body: some View {
        ZStack {
            Paper(alt: !header)
            if header {
                widget("schedule", 327, 212, 0.77, tilt: -6)
                widget("rain", 633, 212, 0.77, tilt: 6)
                widget("uptime", 480, 201, 0.885)
            } else {
                Text(verbatim: "让 Agent 定制自动化小组件")
                    .font(.system(size: 41, weight: .semibold))
                    .tracking(-0.8).foregroundStyle(Color(0x111821))
                    .fixedSize().position(x: 480, y: 227)
                widget("schedule", 301, 358, 0.925)
                widget("rain", 659, 358, 0.925)
                widget("uptime", 480, 358, 0.925)
            }
        }.frame(width: 960, height: header ? 411.5 : 640).clipped()
    }
}

@main struct StoreExport {
    @MainActor static func export<V: View>(_ content: V, scale: CGFloat, url: URL) throws {
        let renderer = ImageRenderer(
            content:
                content
                .environment(\.locale, Locale(identifier: "zh-Hans"))
                .environment(\.dynamicTypeSize, .large)
                .environment(\.displayScale, scale)
                .environment(\.colorScheme, .light))
        renderer.isOpaque = true
        renderer.scale = scale
        guard let cg = renderer.cgImage,
            let cs = CGColorSpace(name: CGColorSpace.sRGB),
            let rgb = CGContext(
                data: nil, width: cg.width, height: cg.height, bitsPerComponent: 8,
                bytesPerRow: 0, space: cs, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)
        else { throw PreviewError("Could not create RGB canvas") }
        rgb.draw(cg, in: CGRect(x: 0, y: 0, width: cg.width, height: cg.height))
        guard let image = rgb.makeImage(),
            let target = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil)
        else { throw PreviewError("Could not create PNG") }
        CGImageDestinationAddImage(target, image, nil)
        guard CGImageDestinationFinalize(target) else { throw PreviewError("Could not encode PNG") }
        print(url.lastPathComponent, cg.width, cg.height)
    }

    @MainActor static func main() throws {
        guard CommandLine.arguments.count == 3 else {
            throw PreviewError("Usage: store-export input.json output-dir")
        }
        let data = try Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1]))
        let dir = URL(fileURLWithPath: CommandLine.arguments[2], isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let cards = try PreviewInput.decode(data)
        let matching = Dictionary(uniqueKeysWithValues: cards.map { ($0.primary.cardId ?? "", $0) })
        var keyed = [String: Card]()
        for identifier in ["schedule", "rain", "uptime"] {
            guard let item = matching["key:" + identifier], PreviewFamily.widget.surface(in: item) != nil else {
                throw PreviewError("Missing widget " + identifier)
            }
            keyed[identifier] = item
        }
        for header in [true, false] {
            let design = StoreArtwork(cards: keyed, header: header)
            let slot = header ? "header" : "search"
            try export(design, scale: 1, url: dir.appendingPathComponent("\(slot)-preview.png"))
            try export(design, scale: 4, url: dir.appendingPathComponent("OrbiPin-\(slot)-zh-Hans.png"))
        }
        for (key, card) in keyed {
            let view = PreviewFrame(
                card: card, surface: PreviewFamily.widget.surface(in: card)!,
                family: .widget, size: PreviewFamily.widget.sizes[0]
            )
            .environment(\.colorScheme, key == "uptime" ? .dark : .light)
            try export(view.background(Color(0xEBF5FF)), scale: 3, url: dir.appendingPathComponent("\(key).png"))
        }
    }
}
