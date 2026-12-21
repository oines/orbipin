import Foundation

/// Parsed target delivered to the app from a widget, Live Activity or in-app `Link`.
public enum OrbiPinDeepLink: Equatable, Sendable {
    case external(URL)
    case surface(String)
}

/// Shared URL construction and validation for WidgetKit / ActivityKit link handoff.
///
/// WidgetKit extensions cannot open Safari or external apps directly: tapping a
/// `Link` or `.widgetURL(_:)` wakes OrbiPin and delivers the URL to `.onOpenURL`.
/// Small and Lock Screen widgets ignore inline `Link` controls and rely on `.widgetURL(_:)`.
public enum WidgetLinks {
    private static let surfacePathAllowed = CharacterSet.urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))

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

    /// Returns the first valid link URL in depth-first traversal of a node tree.
    public static func firstLinkURL(in node: ViewNode) -> URL? {
        if case .link(let link) = node.kind, let url = link.resolvedURL {
            return url
        }
        for child in node.kind.children {
            if let url = firstLinkURL(in: child) {
                return url
            }
        }
        return nil
    }

    public static func primaryLinkURL(in document: ViewDocument, variant: ViewVariant) -> URL? {
        document.node(for: variant).flatMap(firstLinkURL(in:))
    }

    /// Chooses the whole-widget tap URL.
    ///
    /// Families that cannot host inline `Link` targets (`widgetSmall` and Lock Screen
    /// accessories) elevate their primary `link` node to `.widgetURL(_:)`, falling back
    /// to opening the card inside OrbiPin. Larger families keep individual `Link` taps
    /// and open the card when tapping elsewhere on the widget.
    public static func widgetURL(for surface: Surface, variant: ViewVariant) -> URL? {
        switch variant {
        case .widgetSmall, .lockScreenRectangular:
            if let link = primaryLinkURL(in: surface.view, variant: variant) {
                return link
            }
        default:
            break
        }
        return surfaceURL(surfaceId: surface.id)
    }

    public static func route(for url: URL) -> OrbiPinDeepLink? {
        guard let scheme = url.scheme?.lowercased() else { return nil }
        switch scheme {
        case "orbipin":
            guard url.host?.lowercased() == "surface",
                  let components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
                return nil
            }
            let encoded = components.percentEncodedPath.split(separator: "/", omittingEmptySubsequences: true)
            guard encoded.count == 1,
                  let decoded = String(encoded[0]).removingPercentEncoding else {
                return nil
            }
            let surfaceId = decoded.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !surfaceId.isEmpty else { return nil }
            return .surface(surfaceId)
        case "https", "http":
            guard let host = url.host, !host.isEmpty else { return nil }
            return .external(url)
        case "mailto", "tel":
            let remainder = url.absoluteString.dropFirst(scheme.count + 1)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            guard !remainder.isEmpty else { return nil }
            return .external(url)
        default:
            return nil
        }
    }
}
