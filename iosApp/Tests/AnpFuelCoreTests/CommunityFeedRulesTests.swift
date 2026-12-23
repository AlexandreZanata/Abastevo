import Foundation
import XCTest
@testable import AnpFuelCore

final class CommunityFeedRulesTests: XCTestCase {
    private func layout(
        city: Bool = true, items: Int = 0, loading: Bool = false, failed: Bool = false, stale: Bool = false
    ) -> CommunityFeedLayout {
        CommunityFeedLayout(hasCity: city, itemCount: items, loading: loading, failed: failed, stale: stale)
    }

    func testAFailedReadIsSaidAlsoAboveTheSavedPrices() {
        XCTAssertEqual(layout(items: 2, failed: true).failure, .savedPrices)
        XCTAssertNil(layout(items: 2, failed: true).placeholder)
        XCTAssertFalse(layout(items: 40, failed: true, stale: true).showsCachedHint)
        XCTAssertEqual(layout(failed: true).failure, .nothingToShow)
        XCTAssertNil(layout(failed: true).placeholder)
    }

    func testTheHintAboutEarlierPricesNeedsALongOrOldList() {
        XCTAssertFalse(layout(items: 20).showsCachedHint)
        XCTAssertTrue(layout(items: 21).showsCachedHint)
        XCTAssertTrue(layout(items: 1, stale: true).showsCachedHint)
    }

    func testPlaceholderFollowsCityLoadingAndEmptyList() {
        XCTAssertEqual(layout(city: false).placeholder, .chooseCity)
        XCTAssertNil(layout(city: false, failed: true).failure)
        XCTAssertEqual(layout(loading: true).placeholder, .loading)
        XCTAssertNil(layout(items: 3, loading: true).placeholder)
        XCTAssertEqual(layout().placeholder, .empty)
        XCTAssertNil(layout(items: 1).placeholder)
    }

    func testTheListKeepsItsNewestTwoHundredRows() {
        let first = CommunityFeedWindow.appending(Array(181...210), to: Array(1...190), id: { $0 })
        XCTAssertEqual(first.items.count, 200)
        XCTAssertEqual(first.items.first, 11)
        XCTAssertEqual(first.items.last, 210)
        XCTAssertTrue(first.trimmed)
        let short = CommunityFeedWindow.appending([3, 4], to: [1, 2, 3], id: { $0 })
        XCTAssertEqual(short.items, [1, 2, 3, 4])
        XCTAssertFalse(short.trimmed)
    }

    func testPriceShowsTwoOrThreeDecimals() {
        XCTAssertEqual(CommunityFeedText.price(milli: 6_090), "R$\u{A0}6,09")
        XCTAssertEqual(CommunityFeedText.price(milli: 6_099), "R$\u{A0}6,099")
        XCTAssertEqual(CommunityFeedText.price(milli: 6_000), "R$\u{A0}6,00")
        XCTAssertEqual(CommunityFeedText.price(milli: 1_234_567), "R$\u{A0}1.234,567")
        XCTAssertEqual(CommunityFeedText.price(milli: 7), "R$\u{A0}0,007")
    }

    func testThePriceSaysItsDayAndHour() throws {
        let zone = try XCTUnwrap(TimeZone(secondsFromGMT: -3 * 3_600))
        let text = CommunityFeedText.observedAt(epochSeconds: 1_766_000_000, locale: Locale(identifier: "en_US_POSIX"), timeZone: zone)
        XCTAssertEqual(text, "17 Dec · 16:33")
    }

    func testAReadIsOldAfterOneMinute() {
        let start = Date(timeIntervalSince1970: 1_000)
        var refresh = CommunityFeedRefresh()
        XCTAssertFalse(refresh.isStale(at: start))
        refresh.succeeded(at: start)
        XCTAssertFalse(refresh.isStale(at: start.addingTimeInterval(59)))
        XCTAssertTrue(refresh.isStale(at: start.addingTimeInterval(60)))
        refresh.failed(at: start.addingTimeInterval(60))
        XCTAssertTrue(refresh.isStale(at: start.addingTimeInterval(61)))
    }
}
