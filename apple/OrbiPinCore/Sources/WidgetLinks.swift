import Foundation

public enum OrbiPinDeepLink: Equatable, Sendable {
    case external(URL)
    case surface(String)
}

/// For explicit user taps only. Never feed these targets to image loaders,
/// credential handling or HTTP clients. The OS decides which app can open them.
public enum WidgetLinks {
    private static let surfacePathAllowed = CharacterSet.urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))
    private static let unsupported: Set<String> = ["file", "data", "javascript", "vbscript", "about", "blob"]
    private static let unsafe = CharacterSet.controlCharacters
        .union(.illegalCharacters).union(CharacterSet(charactersIn: "\\\u{2028}\u{2029}"))
    private static let unescaped = CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "\"<>^`{|}"))
    private static let suffixAllowed = CharacterSet.urlFragmentAllowed.union(CharacterSet(charactersIn: "%"))

    public static func surfaceURL(surfaceId: String) -> URL? {
        let trimmed = surfaceId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty,
              let encoded = trimmed.addingPercentEncoding(withAllowedCharacters: surfacePathAllowed) else {
            return nil
        }
        var components = URLComponents()
        components.scheme = "orbipin"
        components.host = "surface"
        components.percentEncodedPath = "/" + encoded
        return components.url
    }

    /// Preserve existing escapes when a URL also contains Unicode or brackets.
    /// Foundation's automatic repair can otherwise turn "%20" into "%2520".
    public static func destination(_ raw: String) -> URL? {
        guard raw.utf8.count <= 4096, raw.rangeOfCharacter(from: unescaped) == nil,
              let colon = raw.firstIndex(of: ":") else { return nil }
        let tail = raw[raw.index(after: colon)...]
        let suffix = tail.hasPrefix("//")
            ? tail.dropFirst(2).firstIndex(where: { "/?#".contains($0) }) ?? raw.endIndex
            : tail.startIndex
        let parts = raw[suffix...].split(separator: "#", maxSplits: 1, omittingEmptySubsequences: false)
        let encoded = parts.compactMap { $0.addingPercentEncoding(withAllowedCharacters: suffixAllowed) }
        guard parts.count == encoded.count, let decoded = raw.removingPercentEncoding,
              decoded.rangeOfCharacter(from: unsafe) == nil,
              let url = URL(string: String(raw[..<suffix]) + encoded.joined(separator: "#")),
              route(for: url) != nil else { return nil }
        return url
    }

    public static func route(for url: URL) -> OrbiPinDeepLink? {
        let raw = url.absoluteString
        guard let scheme = url.scheme?.lowercased(), !scheme.isEmpty, !unsupported.contains(scheme),
              raw.utf8.count > scheme.utf8.count + 1, url.password == nil,
              let decoded = raw.removingPercentEncoding,
              decoded.rangeOfCharacter(from: unsafe) == nil else { return nil }
        switch scheme {
        case "orbipin":
            guard raw.lowercased().hasPrefix("orbipin://surface/"), url.user == nil, url.port == nil,
                  url.query == nil, url.fragment == nil,
                  let parts = URLComponents(url: url, resolvingAgainstBaseURL: false),
                  parts.percentEncodedPath.hasPrefix("/") else { return nil }
            let segment = parts.percentEncodedPath.dropFirst()
            guard !segment.contains("/"), let id = segment.removingPercentEncoding,
                  !id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
            return .surface(id)
        case "http", "https":
            let authority = raw.dropFirst(scheme.count + 3).prefix { !"/?#".contains($0) }
            let host = authority.split(separator: "@", omittingEmptySubsequences: false).last ?? ""
            guard url.host?.isEmpty == false, !host.hasSuffix(":") else { return nil }
            if host.contains(":"), !host.hasSuffix("]") {
                guard let port = url.port, (1...65535).contains(port) else { return nil }
            }
            return .external(url)
        default:
            return .external(url)
        }
    }

    public static func links(in node: ViewNode) -> [LinkNode] {
        if case .link(let link) = node.kind, link.resolvedURL != nil { return [link] }
        return node.kind.children.flatMap { links(in: $0) }
    }

    /// Returns the first valid link URL in depth-first traversal of a node tree.
    public static func firstLinkURL(in node: ViewNode) -> URL? {
        if case .link(let link) = node.kind, let url = link.resolvedURL { return url }
        for child in node.kind.children {
            if let url = firstLinkURL(in: child) { return url }
        }
        return nil
    }

    public static func primaryLinkURL(in document: ViewDocument, variant: ViewVariant) -> URL? {
        document.node(for: variant).flatMap(firstLinkURL(in:))
    }

    /// The host receives widgetURL and Link destinations via onOpenURL.
    /// Small and rectangular widgets have a legacy fallback to their first link.
    public static func widgetURL(for surface: Surface, variant: ViewVariant) -> URL? {
        if let tap = surface.view.onTap {
            // If WidgetKit cannot host the intent, opening the original
            // card is safe. Never turn an action into a URL command.
            return tap.resolvedURL ?? surfaceURL(surfaceId: surface.id)
        }
        switch variant {
        case .widgetSmall, .lockScreenRectangular:
            if let link = primaryLinkURL(in: surface.view, variant: variant) { return link }
        default:
            break
        }
        return surfaceURL(surfaceId: surface.id)
    }

    public static func liveActivityURL(for view: ViewDocument, surfaceId: String) -> URL? {
        view.onTap?.resolvedURL ?? surfaceURL(surfaceId: surfaceId)
    }
}
