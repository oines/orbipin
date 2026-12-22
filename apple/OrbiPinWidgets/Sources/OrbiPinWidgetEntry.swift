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
        if context.isPreview || Card.resolveWidget(targetId, in: cached)?.localWidget != nil {
            // Snapshots don't consume the intent's pending timeline reload.
            return resolve(variant: context.family.orbiVariant, surfaces: cached, targetId: targetId,
                           serverConfirmed: false, isPreview: context.isPreview)
        }
        return await syncedEntry(variant: context.family.orbiVariant, targetId: targetId, timeout: 3)
    }

    func timeline(for configuration: OrbiPinWidgetConfigurationIntent, in context: Context) async -> Timeline<OrbiPinWidgetEntry> {
        let store = SharedStore.shared
        let deviceID = store.deviceId
        let variant = context.family.orbiVariant
        let target = configuration.surface?.id
        let entry: OrbiPinWidgetEntry
        var regular = Date().addingTimeInterval(15 * 60)
        if let local = Card.resolveWidget(target, in: store.activeSurfaces()),
           WidgetRuntime.consumeLocalReload(local, variant: variant) {
            let rendered = WidgetRuntime.rendered(local, variant: variant)
            entry = OrbiPinWidgetEntry(date: Date(), surface: rendered, status: .surface)
            // Never wait for downloads on an interaction. Allow an earlier
            // reconciliation for linked data or images absent from the cache.
            if local.localWidget?.automationId != nil || !rendered.view.imageURLs().isEmpty {
                regular = Date().addingTimeInterval(60)
            }
        } else {
            entry = await syncedEntry(variant: variant, targetId: target, timeout: 6)
            if let deviceID, let surface = entry.surface {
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

    private func syncedEntry(variant: ViewVariant, targetId: String?, timeout: TimeInterval) async -> OrbiPinWidgetEntry {
        guard let snapshot = await WidgetSnapshot.load(timeout: timeout) else {
            return OrbiPinWidgetEntry(date: Date(), surface: nil, status: .signedOut)
        }
        return resolve(variant: variant, surfaces: snapshot.surfaces, targetId: targetId, serverConfirmed: snapshot.confirmed, isPreview: false)
    }

    private func resolve(
        variant: ViewVariant,
        surfaces: [Surface],
        targetId: String?,
        serverConfirmed: Bool,
        isPreview: Bool
    ) -> OrbiPinWidgetEntry {
        let now = Date()
        if let surface = Card.resolveWidget(targetId, in: surfaces) {
            return OrbiPinWidgetEntry(date: now, surface: WidgetRuntime.rendered(surface, variant: variant), status: .surface)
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
