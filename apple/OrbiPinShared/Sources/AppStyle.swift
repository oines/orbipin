import OrbiPinCore
import OrbiPinUI
import SwiftUI

enum AppStyle {
    static let brand = OrbiPalette.standard.brand
    static let surface = OrbiPalette.cardBackground
    static let canvas = Color(.systemGroupedBackground)
}

enum Clipboard {
    static func copy(_ text: String, sensitive: Bool = false) {
        if sensitive {
            UIPasteboard.general.setItems([["public.utf8-plain-text": text]],
                                          options: [.expirationDate: Date().addingTimeInterval(600)])
        } else {
            UIPasteboard.general.string = text
        }
    }
}
