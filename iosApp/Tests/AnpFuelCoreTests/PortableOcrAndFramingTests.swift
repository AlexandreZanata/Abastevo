import CryptoKit
import Foundation
import XCTest
@testable import AnpFuelCore

final class PortableOcrAndFramingTests: XCTestCase {
    func testReconcileRequiresIndependentAssignmentsAndUnambiguousAmounts() {
        let gas = FuelBoardOcr.Row(product: .gasolineRegular, amountMilli: 5990)
        let other = FuelBoardOcr.Row(product: .gasolineRegular, amountMilli: 5890)
        let ethanol = FuelBoardOcr.Row(product: .ethanol, amountMilli: 5890)
        func reading(_ rows: [FuelBoardOcr.Row]) -> FuelBoardOcr.Result {
            .init(rows: rows, conditional: false, unresolved: false)
        }
        let tied = FuelBoardOcr.reconcile([reading([gas]), reading([other])])
        XCTAssertTrue(tied.rows.isEmpty)
        XCTAssertEqual(tied.orphans, [5990, 5890])
        XCTAssertTrue(FuelBoardOcr.reconcile([reading([other]), reading([ethanol])]).rows.isEmpty)
        let ambiguous = FuelBoardOcr.Result(
            rows: [], conditional: true, unresolved: true, conflictingProducts: [.gasolineRegular],
            competingAmounts: [.gasolineRegular: [5990, 5890]]
        )
        XCTAssertTrue(FuelBoardOcr.reconcile([reading([gas]), reading([gas]), ambiguous]).rows.isEmpty)
        let both = reading([gas, ethanol])
        let result = FuelBoardOcr.reconcile([both, both, ambiguous])
        XCTAssertEqual(result.rows, [gas, ethanol])
        XCTAssertTrue(result.conditional)
        XCTAssertTrue(result.unresolved)
    }

    func testPriceOcrPreservesOrderWithoutAutoMinimum() {
        let text = "GASOLINA R$ 6,199\nETANOL 4,090\nDIESEL S10 R$ 6,299"
        let candidates = PortablePriceOcr.parseCandidates(text)
        XCTAssertEqual(candidates.count, 3)
        XCTAssertEqual(candidates.map { $0.priceMilli }, [6199, 4090, 6299])
        XCTAssertFalse(PortablePriceOcr.isLowConfidence(candidates[0]))
        XCTAssertTrue(PortablePriceOcr.isLowConfidence(candidates[1]))
    }

    func testFuelBoardAssociatesRowsAndDetectsConditionalBoard() {
        let tokens = [
            FuelBoardOcr.Token(text: "GASOLINA COMUM", left: 10, top: 10, right: 200, bottom: 50),
            FuelBoardOcr.Token(text: "5,899", left: 240, top: 12, right: 340, bottom: 48),
            FuelBoardOcr.Token(text: "ETANOL", left: 10, top: 70, right: 160, bottom: 110),
            FuelBoardOcr.Token(text: "3,990", left: 240, top: 72, right: 340, bottom: 108),
            FuelBoardOcr.Token(text: "PRECO NO PIX", left: 10, top: 130, right: 220, bottom: 160),
        ]
        let result = FuelBoardOcr.associate(tokens: tokens)
        XCTAssertTrue(result.conditional)
        XCTAssertFalse(result.unresolved)
        XCTAssertEqual(result.rows.count, 2)
        XCTAssertTrue(result.rows.contains(FuelBoardOcr.Row(product: .gasolineRegular, amountMilli: 5899)))
        XCTAssertTrue(result.rows.contains(FuelBoardOcr.Row(product: .ethanol, amountMilli: 3990)))
    }

    func testBoardFramingAndLiveZoom() {
        let tokens = [
            FuelBoardOcr.Token(text: "GASOLINA", left: 100, top: 100, right: 260, bottom: 140),
            FuelBoardOcr.Token(text: "5,999", left: 300, top: 100, right: 420, bottom: 140),
        ]
        let frame = FuelBoardFraming.locate(tokens: tokens, width: 1000, height: 1000)
        XCTAssertNotNil(frame)
        if let f = frame {
            XCTAssertGreaterThan(FuelBoardFraming.zoomFor(frame: f), 1.0)
        }
        if let board = LiveBoardZoom.Board(left: 0.2, top: 0.2, right: 0.6, bottom: 0.6) {
            let s1 = LiveBoardZoom.next(state: LiveBoardZoom.State(ratio: 1.0), board: board, minRatio: 1.0, maxRatio: 5.0)
            let s2 = LiveBoardZoom.next(state: s1, board: board, minRatio: 1.0, maxRatio: 5.0)
            XCTAssertGreaterThan(s2.ratio, 1.0)
        }
    }
}

extension PortableOcrAndFramingTests {
    private func box(_ text: String, _ x: Int, _ y: Int = 0, height: Int = 32, angle: Double = 0) -> FuelBoardOcr.Token {
        FuelBoardOcr.Token(text: text, left: x, top: y, right: x + 100, bottom: y + height, angle: angle)
    }

    func testDisplayedThousandthsUseOnlyVisibleDigits() {
        let cases: [([FuelBoardOcr.Token], Int64)] = [
            ([box("5,99⁹", 180)], 5999),
            ([box("6.11²", 180)], 6112),
            ([box("5,98", 180), box("7", 282, height: 19)], 5987),
            ([box("5,98", 180), box("7", 282)], 5980),
            ([box("6 , 387/L", 180)], 6387),
        ]
        for (parts, amount) in cases {
            let result = FuelBoardOcr.associate(tokens: [box("Gasolina", 0)] + parts)
            XCTAssertEqual(result.rows, [.init(product: .gasolineRegular, amountMilli: amount)])
            XCTAssertTrue(result.orphans.isEmpty)
        }
    }

    func testTotalsDatesDiscountsAndVolumesCannotBecomeSuggestionsOrCrops() {
        let cases = [
            [box("VALOR TOTAL 7,20", 120)], [box("09.12.2026", 120)],
            [box("FONE", 120), box("5.999", 240)], [box("4,50%", 120)],
            [box("VOLUME", 120), box("6,25", 240)], [box("5,10 L", 120)],
            [box("2,50", 120), box("%", 225)], [box("Desconto R$ 1,50", 120)],
            [box("6,9999", 120)], [box("6,15 litros", 120)]
        ]
        for parts in cases {
            let tokens = [box("Gasolina", 0)] + parts
            let result = FuelBoardOcr.associate(tokens: tokens)
            XCTAssertTrue(result.rows.isEmpty && result.orphans.isEmpty)
            XCTAssertNil(FuelBoardFraming.locate(tokens: tokens, width: 640, height: 360))
        }
        let mixed = FuelBoardOcr.associate(tokens: [box("Desconto", 0), box("1,40", 110), box("Etanol", 240), box("4,50", 360)])
        XCTAssertTrue(mixed.conditional)
        XCTAssertEqual(mixed.rows, [.init(product: .ethanol, amountMilli: 4500)])
    }

    func testMeasuredTextAnglePreventsAValueMovingToAnAdjacentFuel() {
        let tokens = [
            box("ETANOL", 10, 90, angle: -9), box("4,30", 350, 36, angle: -9),
            box("GASOLINA", 10, 150, angle: -9), box("5,99", 350, 96, angle: -9)
        ]
        let result = FuelBoardOcr.associate(tokens: tokens)
        XCTAssertEqual(result.rows, [.init(product: .ethanol, amountMilli: 4300), .init(product: .gasolineRegular, amountMilli: 5990)])
        XCTAssertEqual(FuelBoardFraming.locate(tokens: tokens, width: 600, height: 300)?.angleDegrees, -9)
    }

    func testDieselGradeIsNotAPriceAndAnUnknownGradeStaysManual() {
        for (grade, fuel) in [("10", OcrFuelProduct.dieselS10), ("500", .dieselS500)] {
            let tokens = [box("DIESEL", 0), box("S", 110), box(grade, 220), box("6,55", 340)]
            XCTAssertEqual(FuelBoardOcr.associate(tokens: tokens).rows, [.init(product: fuel, amountMilli: 6550)])
        }
        XCTAssertTrue(FuelBoardOcr.associate(tokens: [box("DIESEL S50", 0), box("6,55", 140)]).rows.isEmpty)
        XCTAssertTrue(FuelBoardOcr.associate(tokens: [box("379", 190)]).orphans.isEmpty)
    }

    func testCompetingPricesNeverPickTheCheapestOrAnImplausibleValue() {
        let result = FuelBoardOcr.associate(tokens: [
            box("ETANOL", 0), box("DINHEIRO", 120), box("3,99", 235), box("CARTÃO", 360), box("4.100", 475),
            box("17,57", 600)
        ])
        XCTAssertTrue(result.rows.isEmpty && result.conditional && result.unresolved)
        XCTAssertEqual(result.conflictingProducts, [.ethanol])
        XCTAssertEqual(Set(result.orphans), [3990, 4100])
    }
}

extension PortableOcrAndFramingTests {
    func testTheFrameMovesWithTheZoomAroundTheCentreAndLeavesWithTheBoard() throws {
        let board = try XCTUnwrap(LiveBoardZoom.Board(left: 0.4, top: 0.4, right: 0.6, bottom: 0.6))
        let near = try XCTUnwrap(board.zoomed(by: 2))
        XCTAssertEqual(near.left, 0.3, accuracy: 0.000_1)
        XCTAssertEqual(near.bottom, 0.7, accuracy: 0.000_1)
        let corner = try XCTUnwrap(LiveBoardZoom.Board(left: 0, top: 0, right: 0.1, bottom: 0.1))
        XCTAssertNil(corner.zoomed(by: 3), "A board outside the picture has no frame")
    }

    func testZoomHoldsAcrossDisjointSightingsAndResetsAfterChangingTheLens() throws {
        let first = try XCTUnwrap(LiveBoardZoom.Board(left: 0.2, top: 0.2, right: 0.3, bottom: 0.3))
        let second = try XCTUnwrap(LiveBoardZoom.Board(left: 0.5, top: 0.5, right: 0.6, bottom: 0.6))
        let start = LiveBoardZoom.next(state: .init(ratio: 1), board: first, minRatio: 1, maxRatio: 5)
        let held = LiveBoardZoom.next(state: start, board: second, minRatio: 1, maxRatio: 5)
        XCTAssertEqual(held.ratio, 1)
        let zoomed = LiveBoardZoom.next(state: held, board: second, minRatio: 1, maxRatio: 5)
        XCTAssertGreaterThan(zoomed.ratio, 1)
        XCTAssertEqual(zoomed.seen, 0)
        XCTAssertNil(zoomed.previous)
        let wide = (0..<LiveBoardZoom.releaseAnalyses).reduce(zoomed) { state, _ in
            LiveBoardZoom.next(state: state, board: nil, minRatio: 1, maxRatio: 5)
        }
        XCTAssertEqual(wide.ratio, 1)
    }
}

extension PortableOcrAndFramingTests {
    func testReanalysisPreservesTypedEditsRemovedFuelsAndConditionalWarning() {
        var review = CapturePriceReview(initial: .ethanol)
        review.recordReading(conditional: true)
        review.edit(.ethanol, text: "3,895")
        XCTAssertNil(review.prices(condition: .standard))
        review.confirmOrdinary(true)
        XCTAssertEqual(review.prices(condition: .standard)?[.ethanol], 3_895)
        XCTAssertTrue(review.assign(5_993, to: .gasolineRegular))
        XCTAssertFalse(review.assign(4_100, to: .ethanol))
        XCTAssertNil(review.prices(condition: .standard))
        review.remove(.ethanol)
        review.dismiss(4_300)
        review.recordReading(conditional: false)
        XCTAssertTrue(review.conditional)
        XCTAssertEqual(review.products, [.gasolineRegular])
        XCTAssertFalse(review.available(4_300))
        XCTAssertFalse(review.available(5_993))
        review.restore()
        XCTAssertEqual(review.text(.ethanol), "3,895")
        review.confirmOrdinary(true)
        XCTAssertEqual(review.prices(condition: .standard), [.ethanol: 3_895, .gasolineRegular: 5_993])
        review.edit(.ethanol, text: "2,0001")
        review.confirmOrdinary(true)
        XCTAssertNil(review.prices(condition: .standard))
    }

    func testReviewNeverReplacesAProductWithAnExistingProductOrQueuesABlankPrice() {
        var review = CapturePriceReview(initial: .dieselS10)
        XCTAssertNil(review.prices(condition: .standard))
        review.edit(.dieselS10, text: "6,100")
        review.add(.gasolineRegular)
        XCTAssertFalse(review.reassign(.dieselS10, to: .gasolineRegular))
        XCTAssertTrue(review.reassign(.dieselS10, to: .dieselS500))
        XCTAssertEqual(review.prices(condition: .standard), [.dieselS500: 6_100])
        XCTAssertNil(review.prices(condition: .pix))
        review.remove(.dieselS500)
        XCTAssertNil(review.prices(condition: .standard))
    }
}

extension PortableOcrAndFramingTests {
    func testTextCheckpointHasOneOwnerAndOriginalDeadlineWithoutMediaOrConfirmation() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: root) }
        let store = CaptureRecoveryStore(directory: root, testKey: SymmetricKey(size: .bits256))
        let station = UUID().uuidString.lowercased()
        let id = UUID()
        let now: Int64 = 1_790_000_000_000
        var review = CapturePriceReview(initial: .ethanol)
        review.edit(.ethanol, text: "3,975")
        review.add(.gasolineRegular)
        review.edit(.gasolineRegular, text: "5,")
        review.remove(.gasolineRegular)
        review.recordReading(conditional: true)
        review.confirmOrdinary(true)
        let draft = try XCTUnwrap(CaptureRecovery(
            id: id, stationId: station, city: "3550308", captured: now,
            expires: now + 500, review: review, condition: .standard
        ))
        try store.write(draft, scope: "owner-a", now: now)
        let item = try XCTUnwrap(store.read(scope: "owner-a", now: now + 1))
        var restored = try XCTUnwrap(item.review)
        XCTAssertEqual(restored.text(.ethanol), "3,975")
        XCTAssertTrue(restored.conditional)
        XCTAssertFalse(restored.ordinaryConfirmed)
        restored.restore()
        XCTAssertEqual(restored.text(.gasolineRegular), "5,")
        XCTAssertTrue(item.matches(entry: station, city: "3550308"))
        XCTAssertFalse(item.matches(entry: UUID().uuidString, city: "3550308"))
        XCTAssertFalse(item.matches(entry: nil, city: "3304557"))
        XCTAssertNil(try store.read(scope: "owner-a", now: now + 500))
        XCTAssertNil(try store.read(scope: "owner-a", now: now + 1))
        try store.write(draft, scope: "owner-a", now: now)
        XCTAssertNil(try store.read(scope: "owner-b", now: now))
        XCTAssertNil(try store.read(scope: "owner-a", now: now))
        try store.write(draft, scope: "owner-a", now: now)
        XCTAssertNil(try store.read(scope: "owner-a", now: now - 1))
        XCTAssertThrowsError(try store.write(draft, scope: "owner-a", now: now + 500))
    }

    func testCheckpointExcludesRawOcrTextAndBoundsRetention() throws {
        let now: Int64 = 1_790_000_000_000
        let station = UUID().uuidString.lowercased()
        var review = CapturePriceReview(initial: .ethanol)
        review.edit(.ethanol, text: "private text")
        XCTAssertNil(CaptureRecovery(
            id: UUID(), stationId: station, city: "3550308", captured: now, expires: now + 50,
            review: review, condition: .standard
        ))
        review.edit(.ethanol, text: "3,990")
        let bounded = try XCTUnwrap(CaptureRecovery(
            id: UUID(), stationId: station, city: "3550308", captured: now, expires: now + 120_000_000,
            review: review, condition: .standard
        ))
        XCTAssertEqual(bounded.expires, now + PortablePhoto.transientTTLMillis)
        let contents = try XCTUnwrap(String(data: JSONEncoder().encode(bounded), encoding: .utf8))
        for denied in ["photo", "captureId", "owner", "bytes", "longitude", "latitude", "ordinaryConfirmed"] {
            XCTAssertFalse(contents.contains(denied))
        }
    }
}
