import Foundation
import XCTest
@testable import AnpFuelCore

final class CommunityPriceListTests: XCTestCase {
    private let start = Date(timeIntervalSince1970: 10_000)
    private let sorriso = CommunityPriceList.Place(
        origin: "https://example.invalid", city: Municipality(ibgeCode: "5107925", name: "Sorriso", state: .MT)
    )
    private let cuiaba = CommunityPriceList.Place(
        origin: "https://example.invalid", city: Municipality(ibgeCode: "5103403", name: "Cuiabá", state: .MT)
    )

    private func item(_ id: Int, amount: Int64 = 5_999, expiresAt: Int64 = 20_000) -> CachedCommunityItem {
        CachedCommunityItem(
            observation: CommunityPriceObservation(
                id: "station-\(id)", stationId: "station-\(id)", stationName: "Posto \(id)", municipalityCode: "5107925",
                product: .gasolineRegular, amountMilli: amount, condition: .standard, confirmations: 0, disputes: 0,
                helpfulCount: 0, notHelpfulCount: 0, observedAtLabel: "2026-12-22T10:00:00Z", observedEpochSeconds: 9_000,
                hasPhotoEvidence: false
            ),
            expiresAtEpochSeconds: expiresAt
        )
    }

    private func page(_ ids: ClosedRange<Int>, amount: Int64 = 5_999, next: String? = nil) -> CommunityFeedPage {
        CommunityFeedPage(items: ids.map { item($0, amount: amount) }, nextCursor: next)
    }

    private func saved(_ items: [CachedCommunityItem], at seconds: Int64) -> CachedCommunityFeed {
        CachedCommunityFeed(
            origin: sorriso.origin, municipalityCode: sorriso.city.ibgeCode, fuel: .gasolineRegular, sort: .recent,
            savedAtEpochSeconds: seconds, items: items
        )
    }

    private func opened() -> CommunityPriceList {
        var list = CommunityPriceList()
        list.open(sorriso)
        return list
    }

    private func ids(_ list: CommunityPriceList) -> [String] { list.prices.map(\.observation.stationId) }

    func testStartsAtRegularGasolineAndTheNewestPrices() {
        let list = CommunityPriceList()
        XCTAssertEqual(list.fuel, .gasolineRegular)
        XCTAssertEqual(list.order, .recent)
        XCTAssertTrue(list.isLoading)
        XCTAssertTrue(list.prices.isEmpty)
    }

    func testAnotherFuelOrOrderReadsOnlyThisListAndDropsTheEarlierAnswer() throws {
        var list = opened()
        let gasoline = try XCTUnwrap(list.startRead(at: start))
        list.select(.ethanol)
        XCTAssertFalse(list.finish(gasoline, with: page(1...2), at: start), "the answer is of the fuel that was left")
        XCTAssertTrue(list.prices.isEmpty)
        XCTAssertTrue(list.isLoading)
        XCTAssertTrue(list.isReadDue(at: start))
        let ethanol = try XCTUnwrap(list.startRead(at: start))
        XCTAssertEqual(ethanol.fuel, .ethanol)
        XCTAssertTrue(list.finish(ethanol, with: page(3...4), at: start))
        XCTAssertEqual(ids(list), ["station-3", "station-4"])
        list.select(.ethanol)
        XCTAssertEqual(ids(list), ["station-3", "station-4"], "the same choice changes nothing")
        list.select(.cheapest)
        XCTAssertTrue(list.prices.isEmpty)
        XCTAssertEqual(try XCTUnwrap(list.startRead(at: start)).order, .cheapest)
    }

    func testAnotherCityKeepsTheFuelAndClearsThePrices() throws {
        var list = opened()
        list.select(.dieselS10)
        let read = try XCTUnwrap(list.startRead(at: start))
        XCTAssertTrue(list.finish(read, with: page(1...3), at: start))
        list.open(sorriso)
        XCTAssertEqual(list.prices.count, 3)
        list.open(cuiaba)
        XCTAssertTrue(list.prices.isEmpty)
        XCTAssertEqual(list.fuel, .dieselS10)
        list.open(nil)
        XCTAssertNil(list.startRead(at: start), "there is nothing to read without a city")
        XCTAssertFalse(list.isLoading)
    }

    func testSavedPricesShowBeforeTheServerAnswers() throws {
        var list = opened()
        list.show(saved([item(1), item(2, expiresAt: 9_999)], at: 9_500), at: start)
        XCTAssertEqual(ids(list), ["station-1"], "an expired price never comes back")
        XCTAssertFalse(list.isLoading)
        XCTAssertFalse(list.hasFailed)
        XCTAssertNil(list.nextCursor)
        XCTAssertTrue(list.isStale(at: start), "the page says that they are saved ones")
        XCTAssertTrue(list.isReadDue(at: start))
        let read = try XCTUnwrap(list.startRead(at: start))
        XCTAssertFalse(list.isLoading, "the saved prices stay in place of a skeleton")
        XCTAssertEqual(ids(list), ["station-1"])
        XCTAssertTrue(list.finish(read, with: page(5...6, next: "next"), at: start))
        XCTAssertEqual(ids(list), ["station-5", "station-6"])
        XCTAssertEqual(list.nextCursor, "next")
        XCTAssertFalse(list.isStale(at: start))
        list.show(saved([item(1)], at: 9_500), at: start)
        XCTAssertEqual(ids(list), ["station-5", "station-6"], "saved prices never replace read ones")
    }

    func testFreshSavedPricesNeedNoReadUnlessAnotherPageMayFollow() {
        var list = opened()
        list.show(saved([item(1)], at: 9_990), at: start)
        XCTAssertFalse(list.isStale(at: start))
        XCTAssertFalse(list.isReadDue(at: start))
        XCTAssertTrue(list.isReadDue(at: start.addingTimeInterval(50)))
        var full = opened()
        full.show(saved((1...20).map { item($0) }, at: 9_990), at: start)
        XCTAssertTrue(full.isReadDue(at: start), "only a live page says whether there are more")
    }

    func testAFailedReadKeepsThePricesAndWaitsLongerEachTime() throws {
        var list = opened()
        list.show(saved([item(1)], at: 9_500), at: start)
        list.fail(try XCTUnwrap(list.startRead(at: start)), at: start)
        XCTAssertTrue(list.hasFailed)
        XCTAssertEqual(ids(list), ["station-1"])
        XCTAssertFalse(list.isReadDue(at: start.addingTimeInterval(14)))
        XCTAssertTrue(list.isReadDue(at: start.addingTimeInterval(15)))
        list.resume()
        XCTAssertTrue(list.isReadDue(at: start.addingTimeInterval(1)), "opening the tab again starts over")
        var empty = opened()
        empty.fail(try XCTUnwrap(empty.startRead(at: start)), at: start)
        XCTAssertTrue(empty.hasFailed)
        XCTAssertFalse(empty.isLoading)
    }

    func testWithoutAConnectionTheSavedPricesStayWithTheFailure() {
        var list = opened()
        list.show(saved([item(1)], at: 9_500), at: start)
        list.goOffline()
        XCTAssertTrue(list.hasFailed)
        XCTAssertFalse(list.isLoading)
        XCTAssertEqual(ids(list), ["station-1"])
    }

    func testTheReturnOfTheConnectionReadsAtOnce() throws {
        var list = opened()
        XCTAssertTrue(list.finish(try XCTUnwrap(list.startRead(at: start)), with: page(1...2), at: start))
        XCTAssertFalse(list.isReadDue(at: start.addingTimeInterval(5)))
        list.goOffline()
        XCTAssertTrue(list.isReadDue(at: start.addingTimeInterval(5)))
        let read = try XCTUnwrap(list.startRead(at: start.addingTimeInterval(5)))
        XCTAssertTrue(list.finish(read, with: page(1...2), at: start.addingTimeInterval(5)))
        XCTAssertFalse(list.hasFailed)
        XCTAssertFalse(list.isReadDue(at: start.addingTimeInterval(10)))
    }

    func testOlderPagesJoinOnceAndTheListStaysWhereThePersonReads() throws {
        var list = opened()
        XCTAssertTrue(list.finish(try XCTUnwrap(list.startRead(at: start)), with: page(1...20, next: "a"), at: start))
        let more = try XCTUnwrap(list.startNextPage())
        XCTAssertEqual(more.cursor, "a")
        XCTAssertTrue(list.isLoadingMore)
        XCTAssertNil(list.startNextPage(), "one page at a time")
        XCTAssertNil(list.startRead(at: start.addingTimeInterval(60)), "the timer waits for the page")
        XCTAssertTrue(list.finish(more, with: page(20...30, next: "a"), at: start))
        XCTAssertEqual(list.prices.count, 30)
        XCTAssertNil(list.nextCursor, "the same cursor again would never end")
        XCTAssertFalse(list.isLoadingMore)

        let later = start.addingTimeInterval(60)
        let quiet = try XCTUnwrap(list.startRead(at: later))
        XCTAssertTrue(list.finish(quiet, with: page(1...20, next: "b"), at: later))
        XCTAssertFalse(list.hasNewPrices)
        let changed = try XCTUnwrap(list.startRead(at: later))
        XCTAssertTrue(list.finish(changed, with: page(1...20, amount: 5_111, next: "b"), at: later))
        XCTAssertTrue(list.hasNewPrices)
        XCTAssertEqual(list.prices.count, 30)
        let asked = try XCTUnwrap(list.startRead(restarting: true, at: later))
        XCTAssertTrue(list.finish(asked, with: page(1...20, amount: 5_111, next: "b"), at: later))
        XCTAssertFalse(list.hasNewPrices)
        XCTAssertEqual(list.prices.count, 20)
        XCTAssertEqual(list.nextCursor, "b")
    }

    func testAShortListWithOlderRowsStaysWhereThePersonReadsToo() throws {
        var list = opened()
        XCTAssertTrue(list.finish(try XCTUnwrap(list.startRead(at: start)), with: page(1...3, next: "a"), at: start))
        XCTAssertTrue(list.finish(try XCTUnwrap(list.startNextPage()), with: page(4...5), at: start))
        let later = start.addingTimeInterval(60)
        XCTAssertTrue(list.finish(try XCTUnwrap(list.startRead(at: later)), with: page(6...8, next: "b"), at: later))
        XCTAssertEqual(list.prices.count, 5)
        XCTAssertTrue(list.hasNewPrices)
        XCTAssertTrue(list.finish(
            try XCTUnwrap(list.startRead(restarting: true, at: later)), with: page(6...8, next: "b"), at: later
        ))
        XCTAssertEqual(ids(list), ["station-6", "station-7", "station-8"])
        let last = later.addingTimeInterval(60)
        XCTAssertTrue(list.finish(try XCTUnwrap(list.startRead(at: last)), with: page(1...3), at: last))
        XCTAssertEqual(ids(list), ["station-1", "station-2", "station-3"], "one page alone follows the server")
    }

    func testAFuelChosenBeforeTheTabOpensDoesNotSayThatThereAreNoPrices() {
        var list = CommunityPriceList()
        list.select(.ethanol)
        XCTAssertTrue(list.isLoading)
        list.open(sorriso)
        XCTAssertTrue(list.isLoading)
        XCTAssertEqual(list.fuel, .ethanol)
    }

    func testARefreshByThePersonReplacesTheRequestOnItsWay() throws {
        var list = opened()
        let slow = try XCTUnwrap(list.startRead(at: start))
        let asked = try XCTUnwrap(list.startRead(restarting: true, at: start))
        XCTAssertFalse(list.finish(slow, with: page(1...1), at: start))
        list.fail(slow, at: start)
        XCTAssertFalse(list.hasFailed)
        list.cancel(slow)
        XCTAssertNil(list.startRead(at: start), "the asked read is still on its way")
        XCTAssertTrue(list.finish(asked, with: page(2...2), at: start))
        XCTAssertEqual(ids(list), ["station-2"])
    }

    func testACancelledReadLetsTheNextOneStartWithoutSayingThatThereAreNoPrices() throws {
        var list = opened()
        list.cancel(try XCTUnwrap(list.startRead(at: start)))
        XCTAssertTrue(list.isLoading)
        XCTAssertFalse(list.hasFailed)
        XCTAssertNotNil(list.startRead(at: start))
    }

    func testAPriceLeavesTheListWhenItExpires() throws {
        var list = opened()
        let answer = CommunityFeedPage(items: [item(1, expiresAt: 10_030), item(2)], nextCursor: nil)
        XCTAssertTrue(list.finish(try XCTUnwrap(list.startRead(at: start)), with: answer, at: start))
        list.sweep(at: start.addingTimeInterval(29))
        XCTAssertEqual(list.prices.count, 2)
        list.sweep(at: start.addingTimeInterval(30))
        XCTAssertEqual(ids(list), ["station-2"])
    }
}
