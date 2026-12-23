import AppIntents
import Foundation
import OrbiPinCore

struct SurfaceEntity: AppEntity {
    let id: String
    let title: String

    static let typeDisplayRepresentation: TypeDisplayRepresentation = TypeDisplayRepresentation(
        name: LocalizedStringResource("entity.card.type")
    )

    static var defaultQuery = SurfaceEntityQuery()

    var displayRepresentation: DisplayRepresentation {
        DisplayRepresentation(title: "\(title)")
    }

    init(id: String, title: String) {
        self.id = id
        self.title = title
    }
}

struct SurfaceEntityQuery: EntityQuery {
    func entities(for identifiers: [String]) async throws -> [SurfaceEntity] {
        // WidgetKit may resolve the selection again after a tap. Only the
        // configuration picker needs to fetch the catalog from the server.
        let cards = Card.group(SharedStore.shared.activeSurfaces())
        // Keep the configured ID, including legacy surface IDs. Pausing must never
        // silently retarget someone's widget to the first unrelated card.
        return identifiers.map { id in
            let title = cards.first { $0.matches(id) }?.title ?? String(localized: "widget.state.ended")
            return SurfaceEntity(id: id, title: title)
        }
    }

    func suggestedEntities() async throws -> [SurfaceEntity] {
        guard let snapshot = await WidgetSnapshot.load(timeout: 3) else { return [] }
        return Card.group(snapshot.surfaces).compactMap { card in
            guard card.widget != nil else { return nil }
            return SurfaceEntity(id: card.id, title: card.title)
        }
    }
}
