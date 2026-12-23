import Foundation

/// The pages open over the tabs, as Android's back stack: opening one keeps the page that asked for it.
///
/// A cover is shown by the page right under it, so each page has a level: 0 is the tabs. A screen also opens pages of its
/// own (a station, a claim). They are not in the list, but they say when they are on the screen, so the next page opens
/// over them and not behind.
public struct PageStack<Page: Equatable>: Equatable {
    public struct OpenPage: Equatable {
        public let page: Page
        public internal(set) var level: Int
    }

    public private(set) var pages: [OpenPage] = []
    /// Level of each page on the screen, own pages included.
    private var onScreen: [UUID: Int] = [:]
    /// The last page was asked for and has not reached the screen yet.
    private var isWaiting = false
    /// Where the last close began. The pages over that one leave with it.
    private var closedLevel = 0

    public init() {}

    public var top: Page? { pages.last?.page }

    public func page(over level: Int) -> Page? {
        pages.first { $0.level == level + 1 }?.page
    }

    /// Whether the page at this level stayed in the last close, and so must put away the one it showed. A page that is
    /// leaving takes the ones over it along: the system ignores a second dismissal during the first.
    public func stayed(level: Int) -> Bool { level < closedLevel }

    private var nextLevel: Int { max(pages.last?.level ?? 0, onScreen.values.max() ?? 0) + 1 }

    public mutating func open(_ page: Page) {
        // Of two pages asked for in one step the last one wins.
        if isWaiting { pages.removeLast() }
        let level = nextLevel
        // A double tap asks twice for the same page.
        if let last = pages.last, last.page == page, last.level == level - 1 { return }
        pages.append(OpenPage(page: page, level: level))
        isWaiting = true
    }

    public mutating func closeTop() {
        guard let last = pages.last else { return }
        close(from: last.level)
    }

    /// Closes the page at this level and everything over it.
    public mutating func close(from level: Int) {
        closedLevel = level
        if let last = pages.last, last.level >= level { isWaiting = false }
        pages.removeAll { $0.level >= level }
        onScreen = onScreen.filter { $0.value < level }
    }

    public mutating func closeAll() {
        guard let first = pages.first else { return }
        close(from: first.level)
    }

    public mutating func appeared(_ id: UUID, at level: Int) {
        onScreen[id] = level
        if pages.last?.level == level { isWaiting = false }
    }

    public mutating func disappeared(_ id: UUID) {
        onScreen[id] = nil
    }

    /// A screen closed its own page. One asked for in the same step was to open over it and takes its place instead.
    public mutating func left(level: Int) {
        onScreen = onScreen.filter { $0.value < level }
        guard let last = pages.last, last.level > level else { return }
        if isWaiting {
            pages.removeLast()
            pages.append(OpenPage(page: last.page, level: nextLevel))
        } else {
            closedLevel = level
            pages.removeAll { $0.level > level }
        }
    }
}

/// What a change of account does to the work on the screen: a guest who signs in keeps it, anyone else's is dropped.
public enum AccountChange {
    public static func keepsWork(from old: String?, to new: String?) -> Bool { old == nil || old == new }
}
