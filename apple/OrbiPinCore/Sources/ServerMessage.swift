import Foundation

/// Messages broadcast by `GET /api/v1/ws`.
public enum ServerMessage: Equatable, Sendable {
    case hello(serverTime: String?)
    case surfaceUpdated(Surface)
    case surfaceEnded(Surface)
    case event(Event)
    case deviceUpdated(Device)
    case cardsChanged
    case requestsChanged
    case other(type: String)
}

extension ServerMessage: Decodable {
    private enum CodingKeys: String, CodingKey {
        case type
        case serverTime
        case surface
        case event
        case device
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let type = try container.decode(String.self, forKey: .type)
        switch type {
        case "hello":
            self = .hello(serverTime: try container.decodeIfPresent(String.self, forKey: .serverTime))
        case "surface.updated":
            self = .surfaceUpdated(try container.decode(Surface.self, forKey: .surface))
        case "surface.ended":
            self = .surfaceEnded(try container.decode(Surface.self, forKey: .surface))
        case "cards.changed":
            self = .cardsChanged
        case "requests.changed":
            self = .requestsChanged
        case "event":
            self = .event(try container.decode(Event.self, forKey: .event))
        case "device.updated":
            self = .deviceUpdated(try container.decode(Device.self, forKey: .device))
        default:
            self = .other(type: type)
        }
    }
}
