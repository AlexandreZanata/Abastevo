import SwiftUI

/// What failed away from the page on screen: private data that could not be erased, a station that cannot open.
/// The tabs and the pages the app opens draw it, because a page covers what is under it. It stays until it is dismissed,
/// so a page that a screen opened by itself shows it after closing.
struct AppNotice: ViewModifier {
    @ObservedObject var viewModel: AppStateViewModel

    func body(content: Content) -> some View {
        content.overlay(alignment: .bottom) {
            if let message = viewModel.bannerMessage {
                NoticeRow(text: message, actionLabel: String(localized: "android.action_dismiss")) {
                    viewModel.bannerMessage = nil
                }
                .shadow(color: .black.opacity(0.25), radius: 5, y: 3)
                .padding(12)
                .accessibilityIdentifier("app_notice")
            }
        }
    }

    /// Called once by the root view, since several pages may draw the same notice.
    @MainActor
    static func announce(_ message: String?) {
        #if canImport(UIKit)
        guard let message else { return }
        UIAccessibility.post(notification: .announcement, argument: message)
        #endif
    }
}

/// Runs once, when the page opens. `onAppear` also runs when a page above it closes.
private struct FirstAppearance: ViewModifier {
    let action: () -> Void
    @State private var isOpen = false

    func body(content: Content) -> some View {
        content.onAppear {
            guard !isOpen else { return }
            isOpen = true
            action()
        }
    }
}

extension View {
    func onFirstAppear(_ action: @escaping () -> Void) -> some View { modifier(FirstAppearance(action: action)) }
}
