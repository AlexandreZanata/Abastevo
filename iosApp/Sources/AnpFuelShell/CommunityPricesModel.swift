import SwiftUI
import AnpFuelCore

/// Reads the prices of the Community tab. Its fuel and order belong to the tab alone, so choosing them changes neither
/// the map nor the station pages (Android `CommunityFeedViewModel`). The rules are in `CommunityPriceList`.
@MainActor
final class CommunityPricesModel: ObservableObject {
    @Published private(set) var list = CommunityPriceList()

    private static let pause: Duration = .seconds(15)

    func select(_ fuel: FuelProduct) { change { $0.select(fuel) } }

    func select(_ order: FeedSortOrder) { change { $0.select(order) } }

    /// Keeps the list current while the tab is open.
    func follow(_ host: AppStateViewModel) async {
        change { $0.resume() }
        while !Task.isCancelled {
            await readIfDue(host)
            try? await Task.sleep(for: Self.pause)
        }
    }

    /// The person asked for the newest prices. Those on the screen stay until the answer arrives, and a gesture that
    /// ends early does not stop the request.
    func refresh(_ host: AppStateViewModel) async {
        prepare(host)
        guard !host.isOfflineSimulation else {
            change { $0.goOffline() }
            return
        }
        guard let read = change({ $0.startRead(restarting: true, at: Date()) }) else { return }
        await Task { await self.run(read, host: host) }.value
    }

    func loadMore(_ host: AppStateViewModel) async {
        guard !host.isOfflineSimulation, let read = change({ $0.startNextPage() }) else { return }
        await run(read, host: host)
    }

    /// The saved prices were deleted. The next look at the tab reads them again.
    func forget() {
        change { list in
            let place = list.place
            list.open(nil)
            list.open(place)
        }
    }

    private func readIfDue(_ host: AppStateViewModel) async {
        prepare(host)
        guard !host.isOfflineSimulation else {
            change { $0.goOffline() }
            return
        }
        let now = Date()
        guard list.isReadDue(at: now), let read = change({ $0.startRead(at: now) }) else { return }
        await run(read, host: host)
    }

    /// The prices kept on the device show before any request, for the city of the moment.
    private func prepare(_ host: AppStateViewModel) {
        let origin = host.snapshot.apiEnvironment.origin
        let place = host.selectedMunicipality.map { CommunityPriceList.Place(origin: origin, city: $0) }
        change { $0.open(place) }
        if let place, list.awaitsFirstPrices {
            let saved = host.publicReadCache.communityFeed(
                origin: place.origin, municipalityCode: place.city.ibgeCode, fuel: list.fuel, sort: list.order
            )
            if let saved { change { $0.show(saved, at: Date()) } }
        }
        change { $0.sweep(at: Date()) }
    }

    private func run(_ read: CommunityPriceList.Read, host: AppStateViewModel) async {
        do {
            let page = try await host.publicClient.fetchCommunityFeedPage(
                state: read.place.city.state, municipalityCode: read.place.city.ibgeCode, fuel: read.fuel,
                sort: read.order, after: read.cursor
            )
            guard change({ $0.finish(read, with: page, at: Date()) }), read.cursor == nil else { return }
            host.publicReadCache.saveCommunityFeed(
                origin: read.place.origin, municipalityCode: read.place.city.ibgeCode, fuel: read.fuel, sort: read.order,
                items: page.items
            )
            host.takeCommunityPrices(page.items, from: read)
        } catch {
            if Task.isCancelled {
                change { $0.cancel(read) }
            } else {
                change { $0.fail(read, at: Date()) }
            }
        }
    }

    /// Publishes only a list that really changed, so the timer does not draw the tab again for nothing.
    @discardableResult
    private func change<Answer>(_ body: (inout CommunityPriceList) -> Answer) -> Answer {
        var next = list
        let answer = body(&next)
        if next != list { list = next }
        return answer
    }
}
