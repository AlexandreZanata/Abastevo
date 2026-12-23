import Foundation

/// The prices of the Community tab, with a fuel and an order of their own (Android `CommunityFeedViewModel`): choosing here
/// changes neither the map nor the station pages. Saved prices show first, and only the last request may change the list.
public struct CommunityPriceList: Equatable, Sendable {
    public struct Place: Hashable, Sendable {
        public let origin: String
        public let city: Municipality

        public init(origin: String, city: Municipality) {
            self.origin = origin
            self.city = city
        }
    }

    /// A request on its way, with everything its answer belongs to.
    public struct Read: Equatable, Sendable {
        public let place: Place
        public let fuel: FuelProduct
        public let order: FeedSortOrder
        /// Nil for the first page.
        public let cursor: String?
        fileprivate let number: Int
        fileprivate let restarts: Bool
    }

    public private(set) var place: Place?
    public private(set) var fuel = FuelProduct.gasolineRegular
    public private(set) var order = FeedSortOrder.recent
    public private(set) var prices: [CachedCommunityItem] = []
    public private(set) var nextCursor: String?
    public private(set) var isLoading = true
    public private(set) var isLoadingMore = false
    /// The last read failed. The prices on the screen stay.
    public private(set) var hasFailed = false
    /// The oldest rows left a very long list. Only the first page brings them back.
    public private(set) var isTrimmed = false
    /// The first page changed while later pages are on the screen. The list stays where the person is reading.
    public private(set) var hasNewPrices = false

    private var head: [CommunityPriceObservation] = []
    /// The person asked for older rows, so the list is more than its first page.
    private var holdsOlderRows = false
    private var refresh = CommunityFeedRefresh()
    /// The next look reads at once: a full saved page cannot say whether there are more, and the connection may be back.
    private var needsRead = false
    private var lastNumber = 0
    private var active: Int?

    public init() {}

    // MARK: - What to show

    /// Nil without a city.
    public mutating func open(_ next: Place?) {
        if next != place {
            place = next
            clear()
        }
        if next == nil { isLoading = false }
    }

    public mutating func select(_ next: FuelProduct) {
        guard next != fuel else { return }
        fuel = next
        clear()
    }

    public mutating func select(_ next: FeedSortOrder) {
        guard next != order else { return }
        order = next
        clear()
    }

    private mutating func clear() {
        prices = []
        head = []
        nextCursor = nil
        holdsOlderRows = false
        isLoading = true
        isLoadingMore = false
        hasFailed = false
        isTrimmed = false
        hasNewPrices = false
        refresh = CommunityFeedRefresh()
        needsRead = false
        active = nil
    }

    /// Nothing was shown or read for this city, fuel and order yet.
    public var awaitsFirstPrices: Bool { prices.isEmpty && refresh.lastRead == nil }

    /// Prices kept on the device, while nothing newer is on the screen.
    public mutating func show(_ saved: CachedCommunityFeed, at now: Date) {
        guard awaitsFirstPrices else { return }
        prices = Self.live(saved.items, at: now)
        head = prices.map(\.observation)
        needsRead = prices.count >= CommunityFeedWindow.page
        refresh.showedSaved(from: Date(timeIntervalSince1970: TimeInterval(saved.savedAtEpochSeconds)))
        isLoading = false
        hasFailed = false
    }

    /// A price leaves the list at the end of its validity, with or without a connection.
    public mutating func sweep(at now: Date) {
        let live = Self.live(prices, at: now)
        if live.count != prices.count { prices = live }
    }

    /// Old prices keep a hint until the next good read.
    public func isStale(at now: Date) -> Bool { refresh.isStale(at: now) }

    private static func live(_ items: [CachedCommunityItem], at now: Date) -> [CachedCommunityItem] {
        let seconds = Int64(now.timeIntervalSince1970)
        return items.filter { $0.isLive(nowEpochSeconds: seconds) }
    }

    // MARK: - Reads

    /// The tab is open again or the connection is back: earlier failures no longer hold the next read.
    public mutating func resume() { refresh.resume() }

    public func isReadDue(at now: Date) -> Bool {
        refresh.isDue(at: now) || (needsRead && refresh.failures == 0)
    }

    /// The first page. With `restarting` the person asked for it: it takes the place of any request on its way and of the
    /// longer list. Otherwise it waits for the request in progress.
    public mutating func startRead(restarting: Bool = false, at now: Date) -> Read? {
        guard restarting || active == nil else { return nil }
        if restarting { refresh.resume() }
        sweep(at: now)
        isLoadingMore = false
        guard let read = begin(cursor: nil, restarts: restarting) else { return nil }
        isLoading = prices.isEmpty
        return read
    }

    public mutating func startNextPage() -> Read? {
        guard active == nil, let cursor = nextCursor, let read = begin(cursor: cursor, restarts: false) else { return nil }
        isLoadingMore = true
        return read
    }

    private mutating func begin(cursor: String?, restarts: Bool) -> Read? {
        guard let place else { return nil }
        lastNumber += 1
        active = lastNumber
        return Read(place: place, fuel: fuel, order: order, cursor: cursor, number: lastNumber, restarts: restarts)
    }

    /// False when another request or choice came after this one; its answer then changes nothing.
    public mutating func finish(_ read: Read, with page: CommunityFeedPage, at now: Date) -> Bool {
        guard end(read) else { return false }
        hasFailed = false
        let fresh = Self.live(page.items, at: now)
        if let cursor = read.cursor {
            let longer = CommunityFeedWindow.appending(fresh, to: Self.live(prices, at: now), id: \.observation.stationId)
            prices = longer.items
            isTrimmed = isTrimmed || longer.trimmed
            holdsOlderRows = true
            nextCursor = page.nextCursor == cursor ? nil : page.nextCursor
            return true
        }
        refresh.succeeded(at: now)
        needsRead = false
        let first = fresh.map(\.observation)
        if holdsOlderRows, !read.restarts {
            hasNewPrices = first != head
            sweep(at: now)
        } else {
            prices = fresh
            head = first
            holdsOlderRows = false
            nextCursor = page.nextCursor
            isTrimmed = false
            hasNewPrices = false
        }
        return true
    }

    public mutating func fail(_ read: Read, at now: Date) {
        guard end(read) else { return }
        if read.cursor == nil { refresh.failed(at: now) }
        hasFailed = true
        sweep(at: now)
    }

    /// The page went away before the answer. The next read starts at once and the list does not claim to be empty.
    public mutating func cancel(_ read: Read) {
        let wasLoading = isLoading
        if end(read) { isLoading = wasLoading }
    }

    /// Nothing can be read. The saved prices stay with the message.
    public mutating func goOffline() {
        active = nil
        isLoading = false
        isLoadingMore = false
        hasFailed = place != nil
        needsRead = true
    }

    private mutating func end(_ read: Read) -> Bool {
        guard active == read.number else { return false }
        active = nil
        isLoading = false
        isLoadingMore = false
        return true
    }
}
