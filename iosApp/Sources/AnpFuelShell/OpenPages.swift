import SwiftUI
import AnpFuelCore

/// Where a page lies: 0 is the tabs, and each page over them is one level higher.
struct PagePlace {
    let app: AppStateViewModel
    let level: Int
    let page: (AppModalSheet) -> AnyView

    var above: PagePlace { PagePlace(app: app, level: level + 1, page: page) }

    /// A page this screen opened by itself is gone.
    @MainActor
    func pageLeft() { app.openPages.left(level: level + 1) }
}

private struct PagePlaceKey: EnvironmentKey {
    static let defaultValue: PagePlace? = nil
}

extension EnvironmentValues {
    var pagePlace: PagePlace? {
        get { self[PagePlaceKey.self] }
        set { self[PagePlaceKey.self] = newValue }
    }
}

/// A cover hides everything under it, so only the page on the screen can open the next one. Each page carries this, and
/// the page that asked for another stays under it as it was.
private struct HoldsPages: ViewModifier {
    @Environment(\.tabOpener) private var opener
    @ObservedObject var app: AppStateViewModel
    let place: PagePlace
    @State private var id = UUID()
    @State private var shown: AppModalSheet?

    func body(content: Content) -> some View {
        content
            .environment(\.pagePlace, place)
            .fullScreenCover(item: $shown) { sheet in
                CoverPage(opener: takesWholeScreen(sheet) ? nil : opener, place: place.above) { place.page(sheet) }
            }
            .onChange(of: app.openPages.page(over: place.level), initial: true) { _, page in
                if page != nil || app.openPages.stayed(level: place.level) { shown = page }
            }
            .onChange(of: shown) { _, page in
                if page == nil, app.openPages.page(over: place.level) != nil { app.openPages.close(from: place.level + 1) }
            }
            .onAppear { app.openPages.appeared(id, at: place.level) }
            .onDisappear { app.openPages.disappeared(id) }
    }

    /// As on Android, the company takes the whole screen. It is left by its own back button.
    private func takesWholeScreen(_ sheet: AppModalSheet) -> Bool {
        sheet == .enterpriseHub && app.currentAccountIdOrNil != nil
    }
}

/// Starts a page again for another account or server. A guest who signs in over it finds it as it was.
private struct FreshForAnotherAccount: ViewModifier {
    let scope: QualityReadScope
    @State private var start = UUID()

    func body(content: Content) -> some View {
        content
            .id(start)
            .onChange(of: scope) { old, new in
                if old.origin != new.origin || !AccountChange.keepsWork(from: old.accountId, to: new.accountId) { start = UUID() }
            }
    }
}

extension View {
    func freshForAnotherAccount(_ scope: QualityReadScope) -> some View { modifier(FreshForAnotherAccount(scope: scope)) }

    /// Lets the app open its pages over this one.
    @ViewBuilder
    func holdsPages(at place: PagePlace?) -> some View {
        if let place {
            modifier(HoldsPages(app: place.app, place: place))
        } else {
            self
        }
    }
}
