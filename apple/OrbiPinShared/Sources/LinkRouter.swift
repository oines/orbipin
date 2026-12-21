import OrbiPinCore
import SwiftUI
#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// Explicit taps only. External URLs can never invoke the device action API.
@MainActor
final class LinkRouter: ObservableObject {
    typealias Open = (URL, @escaping @MainActor (Bool) -> Void) -> Void
    typealias Action = @MainActor () async throws -> Void

    @Published var pendingSurfaceID: String?
    @Published private(set) var failed = false
    private(set) var failureMessage: LocalizedStringKey = "links.failed"
    private var pending: URL?
    private var pendingActions: [Action] = []
    private var lastAttempt = UUID()
    private let launch: Open

    init(launch: @escaping Open) { self.launch = launch }

    convenience init() {
        self.init { url, completion in
            #if os(iOS)
            UIApplication.shared.open(url, options: [:]) { opened in completion(opened) }
            #else
            completion(NSWorkspace.shared.open(url))
            #endif
        }
    }

    func receive(_ url: URL, active: Bool) {
        if active { open(url) } else { pending = url }
    }

    func activate() {
        let actions = pendingActions
        pendingActions.removeAll()
        for action in actions { runAction(action) }
        if let pending { open(pending) }
    }

    func runAction(active: Bool = true, _ action: @escaping Action) {
        guard active else {
            pendingActions.append(action)
            return
        }
        let attempt = UUID()
        lastAttempt = attempt
        failed = false
        Task { [weak self] in
            do {
                try await action()
            } catch is CancellationError {
                return
            } catch {
                self?.showFailure(attempt, message: "links.actionFailed")
            }
        }
    }

    func open(_ url: URL) {
        pending = nil
        let attempt = UUID()
        lastAttempt = attempt
        failed = false
        switch WidgetLinks.route(for: url) {
        case .surface(let id):
            pendingSurfaceID = id
        case .external(let target):
            launch(target) { [weak self] opened in
                if !opened { self?.showFailure(attempt) }
            }
        case nil:
            showFailure(attempt)
        }
    }

    private func showFailure(_ attempt: UUID, message: LocalizedStringKey = "links.failed") {
        guard lastAttempt == attempt else { return }
        failureMessage = message
        failed = true
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(4))
            if self?.lastAttempt == attempt { self?.failed = false }
        }
    }
}
