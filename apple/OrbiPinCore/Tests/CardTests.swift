import XCTest
@testable import OrbiPinCore

final class CardTests: XCTestCase {
    private let address = URL(string: "https://api.example.org/base")!

    private func sample(id: String = "widget-1", card: String? = "one", version: Int = 1, widget: Bool = true) -> Surface {
        var item = Surface(
            id: id, programId: "shared", title: "Content",
            presentations: [widget ? .widget : .liveActivity],
            view: ViewDocument(root: ViewNode(kind: .text(TextNode(text: "Headline")))),
            status: .active, version: version,
            createdAt: "2026-06-12T12:00:00Z", updatedAt: "2026-06-12T12:00:00Z"
        )
        item.cardId = card
        item.cardTitle = "Card title"
        return item
    }

    func testGroupingPreservesActionTargetsAndLegacyWidgetSelections() throws {
        let widget = sample()
        let live = sample(id: "live", widget: false)
        let another = sample(id: "widget-2", card: "two")
        let all = [live, another, widget]
        let cards = Card.group(all)
        XCTAssertEqual(cards.map(\.id), ["one", "two"])
        XCTAssertEqual(cards.first?.primary.id, widget.id)
        XCTAssertEqual(cards.first?.members.count, 2)
        XCTAssertEqual(cards.first?.title, "Card title")
        XCTAssertEqual(Card.resolveWidget(nil, in: all), widget)
        XCTAssertEqual(Card.resolveWidget("one", in: all), widget)
        XCTAssertEqual(Card.resolveWidget(widget.id, in: all), widget)
        XCTAssertNil(Card.resolveWidget("no-longer-present", in: all))
        XCTAssertNil(Card.resolveWidget(nil, in: [live]))
    }

    func testOldCacheDecodesWithoutCardMetadata() throws {
        var old = sample(card: nil)
        old.cardTitle = nil
        let encoded = try JSONEncoder().encode(old)
        let decoded = try JSONDecoder().decode(Surface.self, from: encoded)
        let card = try XCTUnwrap(Card.group([decoded]).first)
        XCTAssertEqual(card.id, old.id)
        XCTAssertEqual(card.title, old.title)
        XCTAssertFalse(card.canManage)
        XCTAssertTrue(decoded.supportsWidget)
    }

    func testPresentationFiltersAndRemoval() throws {
        var item = sample()
        item.presentations = [.widget, .liveActivity]
        item.locations = []
        XCTAssertFalse(item.supportsWidget)
        XCTAssertFalse(item.supportsLiveActivity)
        XCTAssertNil(Card.group([item]).first?.menuItem)
        let appOnly = try XCTUnwrap(Card.group([item]).first)
        XCTAssertEqual(appOnly.changing(.widget, to: true).locations, ["widget"])
        item.locations = ["widget", "live_activity", "menu_bar"]
        XCTAssertEqual(Card.group([item]).first?.menuItem, item)
        item.paused = true
        XCTAssertEqual(Card.group([item]).count, 1)
        XCTAssertNil(Card.resolveWidget("one", in: [item]))
        XCTAssertFalse(item.supportsLiveActivity)
        XCTAssertNil(Card.group([item]).first?.menuItem)
        item.paused = false
        item.programDisabled = true
        XCTAssertTrue(item.isPaused)
        XCTAssertNil(Card.resolveWidget(nil, in: [item]))
        item.removed = true
        XCTAssertTrue(Card.group([item]).isEmpty)
    }

    func testPartialChangesOmitUnchangedPreferences() throws {
        let pause = try JSONSerialization.jsonObject(with: JSONEncoder().encode(CardChange(paused: false)))
        XCTAssertEqual(pause as? [String: Bool], ["paused": false])
        let locations = try JSONSerialization.jsonObject(with: JSONEncoder().encode(CardChange(locations: [])))
        XCTAssertEqual(locations as? [String: [String]], ["locations": []])
        let message = try JSONDecoder().decode(ServerMessage.self, from: Data(#"{"type":"cards.changed"}"#.utf8))
        XCTAssertEqual(message, .cardsChanged)
    }

    func testNewerUpdatesDuringSnapshotWinOverOlderValuesAndAbsences() {
        var state = SurfaceState([sample()])
        state.beginRefresh()
        let updated = sample(version: 2)
        let extra = sample(id: "new", card: "new")
        XCTAssertTrue(state.apply(updated))
        XCTAssertTrue(state.apply(extra))
        state.replace(with: [sample()])
        XCTAssertEqual(state.surfaces, [updated, extra])
        XCTAssertFalse(state.apply(sample()))
        state.beginRefresh()
        state.replace(with: [updated])
        XCTAssertEqual(state.surfaces, [updated])
        XCTAssertFalse(state.apply(extra))
    }

    func testAnEndDuringRefreshCannotBeUndoneByAStaleSnapshot() {
        var state = SurfaceState([sample()])
        state.beginRefresh()
        XCTAssertTrue(state.apply(sample(version: 2), ended: true))
        state.replace(with: [sample()])
        XCTAssertTrue(state.surfaces.isEmpty)
        XCTAssertFalse(state.apply(sample(version: 2)))
        XCTAssertTrue(state.apply(sample(version: 3)))
        XCTAssertFalse(state.apply(sample(version: 2), ended: true))
        XCTAssertEqual(state.surfaces, [sample(version: 3)])
    }

    func testCardPreferencesCanChangeWithoutContentVersion() {
        var state = SurfaceState([sample()])
        var paused = sample()
        paused.paused = true
        state.beginRefresh()
        XCTAssertTrue(state.apply(paused))
        state.replace(with: [sample()])
        XCTAssertEqual(state.surfaces, [paused])
        state.beginRefresh()
        state.replace(with: [sample()])
        XCTAssertEqual(state.surfaces, [sample()])
    }

    func testSocketUsesBearerHeaderAndPreservesBasePath() throws {
        let client = OrbiPinClient(baseURL: address, token: "device")
        let request = try client.socketRequest()
        XCTAssertEqual(request.url?.absoluteString, "wss://api.example.org/base/api/v1/ws")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer device")
    }

    func testDenseWidgetPrefersWhitespaceAndProtectsControlFrames() throws {
        let text = TextNode(text: "Sample", style: .caption, maxLines: 2)
        let cell = ViewNode(kind: .text(text), frame: FrameSpec(width: .points(64), height: .points(60)), padding: 4)
        let row = ViewNode(kind: .hstack(HStackNode(gap: 8, children: Array(repeating: cell, count: 4))))
        let actions = [
            ViewNode(kind: .button(ButtonNode(label: "Next", actionId: "go", params: ["step": "1"])),
                     frame: FrameSpec(width: .points(72), height: .points(48))),
            ViewNode(kind: .toggle(ToggleNode(label: "Pinned", isOn: true, actionId: "pin")),
                     frame: FrameSpec(width: .points(125), height: .points(48)))
        ]
        let footer = ViewNode(kind: .hstack(HStackNode(gap: 8, children: actions)))
        let root = ViewNode(kind: .vstack(VStackNode(gap: 8, children: [row, row, footer])))

        let roomy = CompactLayout.widgetCandidates(root, width: 280, allowTightening: true)
        XCTAssertEqual(roomy.first, root)
        let tight = CompactLayout.widgetCandidates(root, width: 270, allowTightening: true)
        let first = try XCTUnwrap(tight.first?.kind.children.first?.kind.children.first)
        XCTAssertEqual(first.common.frame, cell.common.frame)
        XCTAssertLessThan(first.common.padding ?? 0, 4)

        let narrow = CompactLayout.widgetCandidates(root, width: 250, allowTightening: true)
        XCTAssertEqual(narrow.count, 2)
        for candidate in narrow {
            let rows = candidate.kind.children
            XCTAssertEqual(rows.count, 3)
            XCTAssertEqual(rows.last, footer)
            for row in rows.dropLast() {
                guard case .hstack(let stack) = row.kind else { return XCTFail("Missing row") }
                XCTAssertEqual(stack.children.count, 4)
                for node in stack.children {
                    guard case .points(let width) = node.common.frame?.width else { return XCTFail("Missing width") }
                    XCTAssertLessThanOrEqual(width * 4 + stack.resolvedGap * 3, 250)
                    XCTAssertEqual(node.kind, cell.kind)
                }
            }
        }
        let final = try XCTUnwrap(narrow.last?.kind.children.first?.kind.children.first)
        XCTAssertEqual(final.common.frame?.height, .points(54))
        XCTAssertTrue(CompactLayout.widgetCandidates(root, width: 130, allowTightening: true).isEmpty)
        XCTAssertTrue(CompactLayout.widgetCandidates(root, width: 250, allowTightening: false).isEmpty)
        XCTAssertEqual(CompactLayout(root).actionSummary(title: "Actions")?.kind.children.dropFirst().map { $0 }, actions)
    }

    func testMediumClockUsesCompactSpacingBeforeDroppingTheSecondColumn() throws {
        let value = ViewNode(kind: .text(TextNode(text: "GDP", style: .footnote)))
        let column = ViewNode(kind: .vstack(VStackNode(gap: 8, children: [value, value, value, value])))
        let body = ViewNode(kind: .hstack(HStackNode(gap: 8, children: [column, column])))
        let refresh = ViewNode(kind: .button(ButtonNode(label: "刷新", actionId: "refresh")),
                               frame: FrameSpec(width: .points(70), height: .points(44)))
        let footer = ViewNode(kind: .hstack(HStackNode(gap: 8, children: [value, refresh])))
        let root = ViewNode(kind: .vstack(VStackNode(gap: 12, children: [value, body, footer])))
        let choices = CompactLayout.widgetCandidates(root, width: 328, allowTightening: true, compactHeight: true)
        XCTAssertEqual(choices.first, root)
        guard case .vstack(let last) = choices.last?.kind else { return XCTFail("Missing compact layout") }
        XCTAssertEqual(last.resolvedGap, 2)
        XCTAssertEqual(last.children.last, footer)
        let columns = last.children[1].kind.children
        XCTAssertEqual(columns.count, 2)
        guard case .vstack(let details) = columns[1].kind else { return XCTFail("Missing second column") }
        XCTAssertEqual(details.resolvedGap, 2)
        XCTAssertEqual(details.children, Array(repeating: value, count: 4))
        XCTAssertEqual(CompactLayout.widgetCandidates(root, width: 328, allowTightening: false,
                                                     compactHeight: true), [root])
    }

    func testCompactSummarySkipsWhitespaceFillers() throws {
        let nodes = [" ", "Heading", "\n", "Value"].map { ViewNode(kind: .text(TextNode(text: $0))) }
        let compact = CompactLayout(ViewNode(kind: .vstack(VStackNode(children: nodes))))
        let summary = compact.summary(title: "Untitled", includeControl: true)
        let labels = summary.kind.children.compactMap { node -> String? in
            if case .text(let text) = node.kind { return text.text }
            return nil
        }
        XCTAssertEqual(labels, ["Heading", "Value"])
        XCTAssertNil(compact.actionSummary(title: "Actions"))
    }

    func testCompactLayoutUsesSingleSymbolAndLiveMetricAndKeepsAction() throws {
        let button = ButtonNode(label: "Update", actionId: "refresh", params: ["key": "value"])
        let document = ViewDocument(root: ViewNode(kind: .vstack(VStackNode(children: [
            ViewNode(kind: .text(TextNode(text: String(repeating: "Long text", count: 40)))),
            ViewNode(kind: .symbol(SymbolNode(name: "flag"))),
            ViewNode(kind: .timer(TimerNode(target: "2030-01-01T00:00:00Z"))),
            ViewNode(kind: .button(button))
        ]))))
        guard case .symbol(let symbol) = document.compactNode(for: .islandMinimal)?.kind else {
            return XCTFail("Minimal mode must not return a full stack")
        }
        XCTAssertEqual(symbol.name, "flag")
        guard case .timer = document.compactNode(for: .islandCompactTrailing)?.kind else {
            return XCTFail("Keep the live timer in the trailing slot")
        }
        let summary = CompactLayout(document.root).summary(title: "Card", includeControl: true)
        XCTAssertEqual(summary.kind.children.last?.kind, .button(button))
        var explicit = document
        let text = ViewNode(kind: .text(TextNode(text: "Explicit")))
        explicit.variants = ViewVariants(islandCompactLeading: text)
        XCTAssertEqual(explicit.compactNode(for: .islandCompactLeading), text)
        XCTAssertNil(explicit.compactNode(for: .islandCompactTrailing))
    }

    func testCompactSummaryPrioritizesMainTitleOverMutedEyebrowAndKeepsBadgeInWideSummary() throws {
        let root = ViewNode(kind: .vstack(VStackNode(gap: 8, children: [
            ViewNode(kind: .hstack(HStackNode(gap: 6, children: [
                ViewNode(kind: .symbol(SymbolNode(name: "graduationcap.fill", size: .small, color: .brand))),
                ViewNode(kind: .text(TextNode(text: "上课中", style: .caption, color: .muted))),
                ViewNode(kind: .spacer(SpacerNode())),
                ViewNode(kind: .text(TextNode(text: "15:30 下课", style: .caption, color: .muted))),
            ]))),
            ViewNode(kind: .hstack(HStackNode(gap: 10, children: [
                ViewNode(kind: .text(TextNode(text: "AI大模型", style: .title, weight: .bold))),
                ViewNode(kind: .timer(TimerNode(target: "2030-01-01T00:00:00Z", style: .title, color: .brand))),
            ]))),
            ViewNode(kind: .badge(BadgeNode(text: "综-308", tone: .brand))),
        ])))

        let compact = CompactLayout(root)
        let summary = compact.summary(title: "AI大模型", includeControl: true)
        guard case .text(let heading) = summary.kind.children.first?.kind else {
            return XCTFail("Missing summary heading")
        }
        XCTAssertEqual(heading.text, "AI大模型")
        XCTAssertNotEqual(heading.resolvedColor, .muted)
        guard case .timer = summary.kind.children.last?.kind else {
            return XCTFail("Expected live timer in summary")
        }

        let wide = compact.wideSummary(title: "AI大模型", includeControl: true)
        XCTAssertEqual(wide.kind.children.count, 2)
        let topRow = wide.kind.children[0].kind.children
        let bottomRow = wide.kind.children[1].kind.children
        XCTAssertTrue(topRow.contains {
            if case .symbol(let symbol) = $0.kind { return symbol.name == "graduationcap.fill" && symbol.color == .brand }
            return false
        })
        XCTAssertTrue(topRow.contains {
            if case .text(let text) = $0.kind { return text.text == "AI大模型" }
            return false
        })
        XCTAssertTrue(topRow.contains {
            if case .timer = $0.kind { return true }
            return false
        })
        XCTAssertTrue(bottomRow.contains {
            if case .badge(let badge) = $0.kind { return badge.text == "综-308" }
            return false
        })

        // When every text node in the body is muted, prefer the surface title as heading.
        let mutedOnly = ViewNode(kind: .vstack(VStackNode(children: [
            ViewNode(kind: .text(TextNode(text: "上课中", style: .caption, color: .muted))),
            ViewNode(kind: .text(TextNode(text: "15:30 下课", style: .caption, color: .muted))),
        ])))
        let mutedSummary = CompactLayout(mutedOnly).summary(title: "AI大模型", includeControl: false)
        guard case .text(let promoted) = mutedSummary.kind.children.first?.kind else {
            return XCTFail("Missing promoted heading")
        }
        XCTAssertEqual(promoted.text, "AI大模型")
    }

    func testFittingCandidatesProgressivelyTightenFlexibleAndFixedLayouts() throws {
        let root = ViewNode(kind: .vstack(VStackNode(gap: 8, children: [
            ViewNode(kind: .symbol(SymbolNode(name: "graduationcap.fill", size: .medium, color: .brand))),
            ViewNode(kind: .text(TextNode(text: "AI大模型", style: .title, weight: .bold))),
            ViewNode(kind: .text(TextNode(text: "教室通知", style: .headline))),
            ViewNode(kind: .timer(TimerNode(target: "2030-01-01T00:00:00Z", style: .title, color: .brand))),
        ])))

        let flexible = CompactLayout.fittingCandidates(root, width: nil, allowTightening: true, compactHeight: true)
        XCTAssertEqual(flexible.first, FittingCandidate(node: root, insetScale: 1, compactChrome: false))
        XCTAssertGreaterThanOrEqual(flexible.count, 5)
        XCTAssertTrue(flexible.contains { !$0.compactChrome && $0.insetScale < 1 })
        let stepped = try XCTUnwrap(flexible.first { $0.compactChrome })
        guard case .text(let steppedTitle) = stepped.node.kind.children[1].kind,
              case .text(let steppedHeadline) = stepped.node.kind.children[2].kind,
              case .symbol(let steppedSymbol) = stepped.node.kind.children[0].kind else {
            return XCTFail("Missing stepped nodes")
        }
        XCTAssertEqual(steppedTitle.style, .headline)
        XCTAssertEqual(steppedHeadline.style, .subheadline)
        XCTAssertEqual(steppedHeadline.weight, .semibold)
        XCTAssertEqual(steppedSymbol.size, .small)

        let last = try XCTUnwrap(flexible.last)
        guard case .text(let cappedTitle) = last.node.kind.children[1].kind else {
            return XCTFail("Missing capped title")
        }
        XCTAssertEqual(cappedTitle.maxLines, 1)

        XCTAssertEqual(
            CompactLayout.fittingCandidates(root, width: nil, allowTightening: false, compactHeight: true),
            [FittingCandidate(node: root, insetScale: 1, compactChrome: false)]
        )
    }

    func testViewRejectsRootConditionsEvenWhenTrue() {
        let root = #"{"version":2,"data":{"visible":true},"root":{"type":"text","text":"x","when":{"ref":"visible"}}}"#
        let variant = #"{"version":2,"data":{"visible":true},"root":{"type":"text","text":"x"},"variants":{"widgetSmall":{"type":"text","text":"x","when":{"ref":"visible"}}}}"#
        for document in [root, variant] {
            XCTAssertThrowsError(try JSONDecoder().decode(ViewDocument.self, from: Data(document.utf8)))
        }
    }

    @MainActor
    func testOtherDeviceUpdatesCannotReplaceOrRevokeTheCurrentSession() async throws {
        let store = try signedInStore()
        defer { store.clearAll() }
        let other = Device(id: "other", name: "Another device", platform: "ios", revokedAt: "2026-06-12T12:00:00Z")
        let session = DeviceSession(store: store) { _ in ActiveSurface(device: other, surfaces: []) }
        session.handle(.deviceUpdated(other))
        XCTAssertTrue(session.isSignedIn)
        XCTAssertNil(session.device)
        await session.refresh()
        XCTAssertTrue(session.syncFailed)
        XCTAssertTrue(session.isSignedIn)
        session.handle(.deviceUpdated(Device(id: "local", name: "This device", platform: "ios", revokedAt: "2026-06-12T12:00:00Z")))
        XCTAssertFalse(session.isSignedIn)
        XCTAssertFalse(store.isSignedIn)
    }

    @MainActor
    func testOldSnapshotAfterDisconnectCannotPublishOrRefillTheCache() async throws {
        let store = try signedInStore()
        defer { store.clearAll() }
        var pending: CheckedContinuation<ActiveSurface, Never>?
        let session = DeviceSession(store: store) { _ in
            await withCheckedContinuation { pending = $0 }
        }
        let task = Task { await session.refresh() }
        while pending == nil { await Task.yield() }
        session.disconnect()
        pending?.resume(returning: ActiveSurface(
            device: Device(id: "local", name: "This device", platform: "ios"), surfaces: [sample()]
        ))
        await task.value
        XCTAssertTrue(session.surfaces.isEmpty)
        XCTAssertTrue(store.loadSurfaces().isEmpty)
        XCTAssertNil(session.device)
        XCTAssertNil(session.lastSyncAt)
    }

    func testReplacingSessionDropsPriorCacheAndPushRegistration() throws {
        let store = try signedInStore()
        defer { store.clearAll() }
        store.saveSurfaces([sample()])
        store.uploadedAppPushToken = "previous"
        try store.saveSession(token: "replacement", deviceId: "different")
        XCTAssertTrue(store.isSignedIn)
        XCTAssertTrue(store.loadSurfaces().isEmpty)
        XCTAssertNil(store.uploadedAppPushToken)
        store.clearAll()
        XCTAssertFalse(store.isSignedIn)
    }

    func testConfirmedPreferencesAffectEveryVariantDespiteOldInFlightSnapshot() {
        let items = [sample(), sample(id: "live", widget: false)]
        var state = SurfaceState(items)
        state.beginRefresh()
        state.applyConfirmedChange(to: "one", change: CardChange(paused: true, locations: []))
        state.replace(with: items)
        XCTAssertEqual(state.surfaces.count, 2)
        XCTAssertTrue(state.surfaces.allSatisfy { $0.isPaused && $0.locations == [] })
        state.beginRefresh()
        state.applyConfirmedChange(to: "one", change: nil)
        state.replace(with: items)
        XCTAssertTrue(state.surfaces.isEmpty)
    }

    func testDuplicateHeadingIsRemovedOnlyFromAppPreview() throws {
        var item = sample()
        let action = ViewNode(kind: .button(ButtonNode(label: "Refresh", actionId: "update")))
        item.view = ViewDocument(root: ViewNode(kind: .vstack(VStackNode(children: [
            ViewNode(kind: .text(TextNode(text: "Card title"))), action
        ]))))
        let card = try XCTUnwrap(Card.group([item]).first)
        XCTAssertEqual(card.appNode.kind.children, [action])
        XCTAssertEqual(card.primary.view.root.kind.children.count, 2)
    }

    func testFallbackRequiresAStillVisibleActivityAndAnActiveApp() {
        var plan = ActivityReconciliation()
        var surface = sample(id: "course", widget: false)
        plan.refresh([surface])
        XCTAssertNil(plan.fallback("course", foreground: false, alreadyRunning: false))
        XCTAssertNil(plan.fallback("course", foreground: true, alreadyRunning: true))
        surface.version = 2
        plan.refresh([surface])
        XCTAssertEqual(plan.fallback("course", foreground: true, alreadyRunning: false)?.version, 2)
        surface.paused = true
        plan.refresh([surface])
        XCTAssertNil(plan.fallback("course", foreground: true, alreadyRunning: false))
        surface.paused = false
        surface.expiresAt = "2000-01-01T00:00:00Z"
        plan.refresh([surface])
        XCTAssertNil(plan.fallback("course", foreground: true, alreadyRunning: false))
    }

    func testInitialMissingSnapshotDoesNotEndNewPushToStart() {
        var plan = ActivityReconciliation()
        plan.refresh([])
        XCTAssertFalse(plan.shouldEnd(activityID: "pushed", surfaceID: "s", version: 2))
        plan.refresh([sample(id: "s", version: 2, widget: false)])
        for id in ["confirmed", "newer"] {
            XCTAssertFalse(plan.shouldEnd(activityID: id, surfaceID: "s", version: 2))
        }
        plan.refresh([])
        XCTAssertTrue(plan.shouldEnd(activityID: "confirmed", surfaceID: "s", version: 2))
        XCTAssertFalse(plan.shouldEnd(activityID: "newer", surfaceID: "s", version: 3))
        XCTAssertFalse(plan.shouldEnd(activityID: "replacement", surfaceID: "s", version: 3))
    }

    func testColdLaunchRemovalNeedsFreshAbsenceAndUnchangedActivity() {
        var plan = ActivityReconciliation()
        let live = sample(id: "s", version: 2, widget: false)
        plan.refresh([])
        XCTAssertTrue(plan.verifiedRemoval(surfaceID: "s", missingVersion: 2, currentVersion: 2, snapshot: []))
        XCTAssertFalse(plan.verifiedRemoval(surfaceID: "s", missingVersion: 2, currentVersion: 3, snapshot: []))
        XCTAssertFalse(plan.verifiedRemoval(surfaceID: "s", missingVersion: 2, currentVersion: 2, snapshot: [live]))
        plan.refresh([live])
        XCTAssertFalse(plan.verifiedRemoval(surfaceID: "s", missingVersion: 2, currentVersion: 2, snapshot: []))
    }

    @MainActor
    func testActivityTokenUploadRetriesOnlyTransientFailures() async throws {
        var calls = 0
        try await ActivityRegistrations.send {
            calls += 1
            if calls == 1 { throw OrbiPinError.transport("transient") }
        }
        XCTAssertEqual(calls, 2)
        do {
            try await ActivityRegistrations.send {
                calls += 1
                throw OrbiPinError.server(status: 401, code: "unauthorized", message: "")
            }
            XCTFail("Expected a revoked device to be rejected")
        } catch {
            XCTAssertEqual(calls, 3)
        }
    }

    @MainActor
    func testBackgroundRetainsDeviceCredentialsAndReconcilesOnReturn() async throws {
        let store = try signedInStore()
        defer { store.clearAll() }
        let latest = ActiveSurface(device: Device(id: "local", name: "Phone", platform: "ios"),
                                   surfaces: [sample(id: "live", widget: false)])
        let session = DeviceSession(store: store) { _ in latest }
        await session.refresh()
        let published = expectation(description: "Same snapshot is reconciled after foregrounding")
        session.onSurfacesReplaced = { _ in published.fulfill() }
        session.start()
        // Stop before the connection loop runs, as in a quick background transition.
        session.stopForegroundSync()
        XCTAssertEqual(session.connection, .disconnected)
        XCTAssertTrue(session.isSignedIn)
        XCTAssertNotNil(session.makeClient())
        XCTAssertEqual(store.loadSurfaces(), latest.surfaces)
        await fulfillment(of: [published], timeout: 2)
        XCTAssertEqual(session.connection, .disconnected)
    }

    func testActivityTokensAreRegisteredOncePerActivityAndRetriedAfterFailure() {
        var registration = ActivityRegistrations()
        XCTAssertFalse(registration.claim("activity-1", token: ""))
        XCTAssertTrue(registration.claim("activity-1", token: "initial"))
        XCTAssertFalse(registration.claim("activity-1", token: "initial"))
        XCTAssertTrue(registration.claim("activity-1", token: "rotated"))
        registration.release("activity-1", failedToken: "initial")
        XCTAssertFalse(registration.claim("activity-1", token: "rotated"))
        registration.release("activity-1", failedToken: "rotated")
        XCTAssertTrue(registration.claim("activity-1", token: "rotated"))
        XCTAssertTrue(registration.claim("activity-2", token: "rotated"))
    }

    func testLiveCardsPrecedeOrdinaryCardsWithoutReorderingEveryUpdate() {
        let regular = sample(id: "regular", card: "a")
        var live = sample(id: "live", card: "z", widget: false)
        XCTAssertEqual(Card.group([regular, live]).map(\.id), ["z", "a"])
        live.version += 1
        live.updatedAt = "2026-06-12T14:00:00Z"
        XCTAssertEqual(Card.group([live, regular]).map(\.id), ["z", "a"])
    }

    func testPreviewHistoryIncludesEndedLiveActivityWithoutMarkingCardLive() throws {
        let widget = sample(id: "widget-1", card: "schedule", widget: true)
        var endedLive = sample(id: "live-old", card: "schedule", widget: false)
        endedLive.status = .ended
        endedLive.updatedAt = "2026-06-12T13:00:00Z"
        var unrelated = sample(id: "other-live", card: "other", widget: false)
        unrelated.status = .ended

        let card = try XCTUnwrap(Card.group([widget]).first)
        XCTAssertEqual(card.members.count, 1)
        let preview = card.withPreviewHistory([endedLive, unrelated])
        XCTAssertEqual(preview.members.map(\.id), ["widget-1", "live-old"])
        XCTAssertFalse(preview.isLive)

        let idlePreviews = Card.previewCards(from: [endedLive])
        XCTAssertEqual(idlePreviews.count, 1)
        XCTAssertEqual(idlePreviews[0].primary.id, "live-old")
        XCTAssertFalse(idlePreviews[0].isLive)

        var withVariants = widget
        withVariants.view.variants = ViewVariants(islandMinimal: ViewNode(kind: .symbol(SymbolNode(name: "timer"))))
        XCTAssertFalse(widget.hasLiveActivityVariants)
        XCTAssertTrue(withVariants.hasLiveActivityVariants)
    }

    @MainActor
    func testUnauthorizedStateAfterSocketLossClearsTheDeviceAndCache() async throws {
        let store = try signedInStore()
        store.saveSurfaces([sample()])
        let session = DeviceSession(store: store) { _ in
            throw OrbiPinError.server(status: 401, code: "unauthorized", message: "Revoked")
        }
        var revoked = false
        session.onRevoked = { revoked = true }
        await session.refresh()
        XCTAssertTrue(revoked)
        XCTAssertFalse(store.isSignedIn)
        XCTAssertTrue(store.loadSurfaces().isEmpty)
        XCTAssertTrue(session.surfaces.isEmpty)
    }

    @MainActor
    func testConcurrentRefreshWaitsForTheNextPullAndKeepsConfirmedInstall() async throws {
        let store = try signedInStore()
        defer { store.clearAll() }
        let device = Device(id: "local", name: "Phone", platform: "ios")
        var slot: CheckedContinuation<ActiveSurface, Never>?
        var calls = 0
        let session = DeviceSession(store: store) { _ in
            calls += 1
            return await withCheckedContinuation { slot = $0 }
        }
        let first = Task { await session.refresh() }
        while calls < 1 { await Task.yield() }
        let added = StarterCard(id: .counter, language: .en).card.primary
        session.acceptInstalledSurface(added)
        XCTAssertEqual(store.loadSurfaces(), [added])

        let ready = Task { @MainActor in
            slot?.resume(returning: ActiveSurface(device: device, surfaces: []))
            while calls < 2 { await Task.yield() }
            XCTAssertEqual(session.surfaces, [added])
            let latest = self.sample(id: "new")
            slot?.resume(returning: ActiveSurface(device: device, surfaces: [added, latest]))
        }
        await session.refresh()
        XCTAssertEqual(session.surfaces.map(\.id), [added.id, "new"])
        await ready.value
        await first.value
    }

    private func signedInStore() throws -> SharedStore {
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "test.orbipin.\(UUID().uuidString)"))
        let store = SharedStore(defaults: defaults, credentials: MemoryVault())
        try store.saveSession(token: "token", deviceId: "local")
        return store
    }
}
