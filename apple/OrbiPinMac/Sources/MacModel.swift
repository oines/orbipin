import Combine
import Foundation
import OrbiPinCore
import WidgetKit

@MainActor
final class MacModel: ObservableObject {
    let session: DeviceSession
    let links = LinkRouter()
    private var cancellables = Set<AnyCancellable>()

    init() {
        let session = DeviceSession()
        self.session = session
        links.objectWillChange
            .sink { [weak self] _ in self?.objectWillChange.send() }
            .store(in: &cancellables)
        session.objectWillChange
            .sink { [weak self] _ in
                self?.objectWillChange.send()
            }
            .store(in: &cancellables)
        session.onSurfacesReplaced = { _ in WidgetCenter.shared.reloadTimelines(ofKind: "OrbiPinSurface") }
        session.onRevoked = {
            UserDefaults.standard.removeObject(forKey: "menuBarCard")
            WidgetCenter.shared.reloadTimelines(ofKind: "OrbiPinSurface")
        }
    }

    func start() {
        guard session.isSignedIn else { return }
        session.start()
    }

    func disconnect() async {
        if session.isSignedIn { session.disconnect() }
        UserDefaults.standard.removeObject(forKey: "menuBarCard")
        WidgetCenter.shared.reloadTimelines(ofKind: "OrbiPinSurface")
    }
}
