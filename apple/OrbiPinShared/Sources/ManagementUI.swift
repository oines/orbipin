import OrbiPinCore
import SwiftUI

/// Server errors may contain submitted values. Present only known, localized messages.
enum ManagementMessage {
    static func text(_ error: Error) -> String {
        guard let api = error as? OrbiPinError else { return String(localized: "manage.failed") }
        switch api {
        case .server(401, _, _), .server(403, _, _): return String(localized: "manage.denied")
        case .server(404, _, _): return String(localized: "manage.notFound")
        case .server(409, _, _): return String(localized: "manage.conflict")
        case .server(400, _, _), .server(422, _, _): return String(localized: "manage.invalid")
        case .transport: return String(localized: "account.offline")
        default: return String(localized: "manage.failed")
        }
    }

    static func date(_ raw: String) -> String {
        ServerDate.parse(raw)?.formatted(date: .abbreviated, time: .shortened) ?? raw
    }
}

extension View {
    func managementError(_ message: Binding<String?>) -> some View {
        alert("action.failed", isPresented: Binding(
            get: { message.wrappedValue != nil },
            set: { if !$0 { message.wrappedValue = nil } }
        )) {
            Button("common.ok", role: .cancel) {}
        } message: { Text(message.wrappedValue ?? "") }
    }

    func managementSheet() -> some View {
        self.tint(AppStyle.brand)
            .presentationDetents([.medium, .large])
            .presentationDragIndicator(.visible)
    }
}
