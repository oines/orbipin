import Foundation
import OrbiPinCore
import WidgetKit

struct OrbiPinWidgetEntry: TimelineEntry {
    enum Status: Equatable {
        case surface
        case placeholder
        case signedOut
        case empty
        case ended
        case paused
        case hidden
    }

    let date: Date
    let surface: Surface?
    let status: Status
}

struct OrbiPinTimelineProvider: AppIntentTimelineProvider {
    func placeholder(in context: Context) -> OrbiPinWidgetEntry {
        OrbiPinWidgetEntry(date: Date(), surface: nil, status: .placeholder)
    }

    func snapshot(for configuration: OrbiPinWidgetConfigurationIntent, in context: Context) async -> OrbiPinWidgetEntry {
        let targetId = configuration.surface?.id
        let cached = SharedStore.shared.activeSurfaces()
        if context.isPreview || Card.resolveWidget(targetId, in: cached)?.script != nil {
            return resolve(surfaces: cached, targetId: targetId,
                           serverConfirmed: false, isPreview: context.isPreview)
        }
        return await syncedEntry(targetId: targetId, timeout: 3)
    }

    func timeline(for configuration: OrbiPinWidgetConfigurationIntent, in context: Context) async -> Timeline<OrbiPinWidgetEntry> {
        let store = SharedStore.shared
        let deviceID = store.deviceId
        let target = configuration.surface?.id
        let entry: OrbiPinWidgetEntry
        let regular = Date().addingTimeInterval(15 * 60)
        if let local = Card.resolveWidget(target, in: store.activeSurfaces()),
           WidgetRuntime.prefersLocalTimeline(local) {
            entry = OrbiPinWidgetEntry(date: Date(), surface: WidgetRuntime.rendered(local), status: .surface)
        } else {
            // Periodic pulls still receive script and data changes while the
            // main app is closed. Interaction reloads never wait for a pull.
            entry = await syncedEntry(targetId: target, timeout: 6)
            if let deviceID, let surface = entry.surface, surface.script == nil {
                await ImageCache.shared.prefetch(urls: surface.view.imageURLs(), deviceID: deviceID, timeout: 2.5)
            }
        }
        if SharedStore.shared.deviceId != deviceID {
            let empty = OrbiPinWidgetEntry(date: Date(), surface: nil, status: .signedOut)
            return Timeline(entries: [empty], policy: .after(Date().addingTimeInterval(60)))
        }
        let next = min(entry.surface?.view.countdownDeadline ?? regular, regular)
        if let expiry = entry.surface?.expiresAtDate, expiry < next {
            let expired = OrbiPinWidgetEntry(date: expiry, surface: nil, status: .ended)
            return Timeline(entries: [entry, expired], policy: .after(expiry))
        }
        return Timeline(entries: [entry], policy: .after(next))
    }

    private func syncedEntry(targetId: String?, timeout: TimeInterval) async -> OrbiPinWidgetEntry {
        guard let snapshot = await WidgetSnapshot.load(timeout: timeout) else {
            return OrbiPinWidgetEntry(date: Date(), surface: nil, status: .signedOut)
        }
        return resolve(surfaces: snapshot.surfaces, targetId: targetId, serverConfirmed: snapshot.confirmed, isPreview: false)
    }

    private func resolve(
        surfaces: [Surface],
        targetId: String?,
        serverConfirmed: Bool,
        isPreview: Bool
    ) -> OrbiPinWidgetEntry {
        let now = Date()
        if let surface = Card.resolveWidget(targetId, in: surfaces) {
            return OrbiPinWidgetEntry(date: now, surface: WidgetRuntime.rendered(surface), status: .surface)
        }
        if let targetId {
            if let card = Card.group(surfaces).first(where: { $0.matches(targetId) }) {
                return OrbiPinWidgetEntry(date: now, surface: nil, status: card.paused ? .paused : .hidden)
            }
            if serverConfirmed { return OrbiPinWidgetEntry(date: now, surface: nil, status: .ended) }
        }
        return OrbiPinWidgetEntry(date: now, surface: nil, status: isPreview ? .placeholder : .empty)
    }
}
