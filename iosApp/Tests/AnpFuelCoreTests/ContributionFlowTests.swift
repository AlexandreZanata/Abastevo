import Foundation
import XCTest
@testable import AnpFuelCore

/// The cases of Android's `ReviewPricesTest`, `BoardFramingTest` and `ContributionOutcomeTextTest`, plus the review
/// and queue rules both apps share.
final class ContributionFlowTests: XCTestCase {
    private let board: [FuelProduct: Int64] = [
        .gasolineRegular: 6_650, .gasolinePremium: 6_890, .ethanol: 4_350, .dieselS10: 6_590,
    ]

    private func missing(_ known: [FuelProduct: Int64]) -> [FuelProduct] {
        FuelProduct.allCases.filter { known[$0] == nil }
    }

    func testStepsAreReachedInOrder() {
        XCTAssertEqual(ContributionStep.allCases.map(\.number), [1, 2, 3])
        XCTAssertTrue(ContributionStep.station.reached(from: .photo))
        XCTAssertFalse(ContributionStep.review.reached(from: .photo))
    }

    func testAZeroThirdDecimalIsHiddenAndNothingElseChanges() {
        for (raw, shown) in [
            ("6,650", "6,65"), ("6.650", "6.65"), ("6,659", "6,659"), ("6,60", "6,60"), ("6,6000", "6,6000"),
            ("", ""), ("abc0", "abc0"), ("6,650\n", "6,650\n"),
        ] {
            XCTAssertEqual(ContributionPrices.shown(raw), shown)
        }
    }

    func testUnnamedPricesSuggestTheUsualFuels() {
        XCTAssertEqual(
            ContributionPrices.likelyFuels(amountMilli: 8_390, known: board, options: missing(board)),
            [.gasolinePremiumGrade, .dieselS500]
        )
        let gasoline: [FuelProduct: Int64] = [.gasolineRegular: 6_290]
        XCTAssertEqual(
            ContributionPrices.likelyFuels(amountMilli: 4_390, known: gasoline, options: missing(gasoline)).first, .ethanol
        )
        let again = ContributionPrices.likelyFuels(amountMilli: 6_650, known: board, options: missing(board))
        XCTAssertFalse(again.contains { board[$0] != nil })
        XCTAssertEqual(ContributionPrices.likelyFuels(amountMilli: 6_650, known: board, options: []), [])
    }

    func testWithoutANamedPriceTheCommonFuelsComeInBoardOrder() {
        let common: [FuelProduct] = [.gasolineRegular, .ethanol, .gasolinePremium]
        XCTAssertEqual(ContributionPrices.likelyFuels(amountMilli: 6_650, known: [:], options: FuelProduct.allCases), common)
        XCTAssertEqual(
            ContributionPrices.likelyFuels(amountMilli: nil, known: [.cng: 4_500], options: FuelProduct.allCases), common
        )
        let known: [FuelProduct: Int64] = [.lpgP13: 110_000, .dieselS500: 6_100]
        XCTAssertEqual(
            ContributionPrices.likelyFuels(amountMilli: 8_390, known: known, options: missing(known)).first, .gasolinePremiumGrade
        )
    }

    // MARK: Review rows

    private func reading(
        _ rows: [(OcrFuelProduct, Int64)], orphans: [Int64] = [], conditional: Bool = false
    ) -> FuelBoardOcr.Result {
        FuelBoardOcr.Result(
            rows: rows.map { FuelBoardOcr.Row(product: $0.0, amountMilli: $0.1) }, conditional: conditional,
            unresolved: false, orphans: orphans
        )
    }

    func testAReadingFillsTheRowsInBoardOrder() {
        var review = CapturePriceReview()
        XCTAssertEqual(review.rows, [])
        XCTAssertFalse(review.hasEdits)
        review.read(reading([(.ethanol, 4_350), (.gasolineRegular, 6_659)], orphans: [8_390, 4_350, 8_390]))
        XCTAssertEqual(review.rows, [.gasolineRegular, .ethanol])
        XCTAssertEqual(review.filled, 2)
        XCTAssertEqual(review.prices(condition: .standard), [.gasolineRegular: 6_659, .ethanol: 4_350])
        XCTAssertEqual(review.unnamed, [8_390])
    }

    func testAnotherReadingKeepsWhatTheDriverChanged() {
        var review = CapturePriceReview()
        review.read(reading([(.gasolineRegular, 6_650), (.ethanol, 4_350), (.dieselS10, 6_590)], conditional: true))
        review.edit(.gasolineRegular, text: "6,77")
        review.remove(.ethanol)
        review.read(reading([(.gasolineRegular, 6_111), (.ethanol, 4_111), (.dieselS500, 6_111)], orphans: [6_770, 9_000]))
        XCTAssertEqual(review.rows, [.gasolineRegular, .dieselS500])
        XCTAssertEqual(review.amount(.gasolineRegular), 6_770)
        XCTAssertEqual(review.unnamed, [9_000])
        XCTAssertTrue(review.conditional)
        XCTAssertFalse(review.ordinaryConfirmed)
    }

    func testAnUnnamedPriceIsNamedOnceOrIgnored() {
        var review = CapturePriceReview()
        review.read(reading([(.gasolineRegular, 6_650)], orphans: [8_390, 4_990]))
        XCTAssertFalse(review.name(8_390, as: .gasolineRegular))
        XCTAssertTrue(review.name(8_390, as: .gasolinePremiumGrade))
        XCTAssertFalse(review.name(8_390, as: .ethanol))
        XCTAssertEqual(review.amount(.gasolinePremiumGrade), 8_390)
        review.ignoreUnnamed(4_990)
        XCTAssertEqual(review.unnamed, [])
        XCTAssertEqual(review.filled, 2)
    }

    func testOnlyWrongRowsAreMarkedUntilTheyAreFixed() {
        var review = CapturePriceReview()
        review.read(reading([(.gasolineRegular, 6_650)]))
        review.add(.ethanol)
        XCTAssertTrue(review.check(), "a blank row is not an error")
        review.edit(.ethanol, text: "4,3x")
        review.add(.cng)
        review.edit(.cng, text: "0")
        XCTAssertFalse(review.check())
        XCTAssertEqual(review.marked, [.ethanol, .cng])
        review.edit(.ethanol, text: "4,35")
        review.remove(.cng)
        XCTAssertEqual(review.marked, [])
    }

    // MARK: Result

    private func item(
        _ id: String, _ status: CommunityItemStatus, attempts: Int = 0, receipt: String? = nil, state: String? = nil, code: String? = nil
    ) -> CommunityOutboxItem {
        CommunityOutboxItem(
            id: id, kind: .priceObservation, ownerScope: "device", origin: "https://api.example", createdAtMillis: 1,
            status: status, attempts: attempts, receiptId: receipt, serverState: state, lastCode: code
        )
    }

    func testEveryQueueStateHasOneMeaning() {
        XCTAssertEqual(ContributionState(item("a", .pending)), .queued)
        XCTAssertEqual(ContributionState(item("a", .draft)), .queued)
        XCTAssertEqual(ContributionState(item("a", .pending, attempts: 2)), .retrying)
        XCTAssertEqual(ContributionState(item("a", .accepted, state: "RECEIVED")), .pending)
        XCTAssertEqual(ContributionState(item("a", .accepted, state: "VALIDATING")), .pending)
        XCTAssertEqual(ContributionState(item("a", .accepted, state: "VALIDATED")), .accepted)
        XCTAssertEqual(ContributionState(item("a", .accepted, state: "DISPUTED")), .disputed)
        XCTAssertEqual(ContributionState(item("a", .accepted, state: "REJECTED")), .rejected)
        XCTAssertEqual(ContributionState(item("a", .refused)), .rejected)
        XCTAssertEqual(ContributionState(item("a", .expired)), .rejected)
        XCTAssertEqual(ContributionState(item("a", .cancelled)), .cancelled)
    }

    func testTheResultIsFinalOnlyWithAnAnswerForEveryPrice() {
        let waiting = [item("a", .accepted, state: "RECEIVED"), item("b", .pending, attempts: 1), item("z", .refused)]
        XCTAssertEqual(ContributionOutcome.resolve(["a", "b"], in: waiting), .queued(count: 2, retrying: true))
        XCTAssertFalse(ContributionOutcome.resolve(["a", "b"], in: waiting).isFinal)
        XCTAssertEqual(ContributionOutcome.resolve(["a", "missing"], in: waiting), .queued(count: 2, retrying: false))
        let sent = [item("a", .accepted, state: "RECEIVED"), item("b", .accepted, state: "VALIDATED")]
        XCTAssertEqual(ContributionOutcome.resolve(["a", "b"], in: sent), .sent(count: 2, pendingValidation: true))
        XCTAssertEqual(ContributionOutcome.resolve(["b"], in: sent), .sent(count: 1, pendingValidation: false))
        let partial = [item("a", .accepted, state: "RECEIVED"), item("b", .expired, code: "contribution.photo-expired")]
        XCTAssertEqual(ContributionOutcome.resolve(["a", "b"], in: partial), .partial(sent: 1, advice: .photoExpired))
        XCTAssertEqual(ContributionOutcome.resolve(["b"], in: partial), .partial(sent: 0, advice: .photoExpired))
    }

    /// B-BR-COIN-08: the first validated price of a receipt makes the visit.
    @MainActor
    func testOneValidatedPriceIsEnoughAndAWaitingOneIsAskedOnce() async {
        var server: [String: String] = [:]
        var asked: [String] = []
        func isConfirmed(_ ids: [String], _ items: [CommunityOutboxItem]) async -> Bool {
            asked = []
            return await ContributionValidation.isConfirmed(ids, in: items) { receipt in
                asked.append(receipt)
                guard let state = server[receipt] else { throw URLError(.notConnectedToInternet) }
                return state
            }
        }
        let a = item("a", .accepted, receipt: "ra", state: "RECEIVED"), b = item("b", .accepted, receipt: "rb", state: "VALIDATING")
        server = ["ra": "VALIDATED", "rb": "VALIDATED"]
        var answer = await isConfirmed(["a", "b"], [b, a])
        XCTAssertTrue(answer)
        XCTAssertEqual(asked, ["ra"])
        answer = await isConfirmed(["a"], [item("a", .accepted, receipt: "ra", state: "VALIDATED")])
        XCTAssertTrue(answer)
        XCTAssertEqual(asked, [], "the phone knows it already")

        server = ["ra": "VALIDATING", "rb": "VALIDATED"]
        answer = await isConfirmed(["a", "b"], [a, b])
        XCTAssertFalse(answer, "the prices of one photo are decided together")
        XCTAssertEqual(asked, ["ra"])
        server["ra"] = "REJECTED"
        answer = await isConfirmed(["a", "b"], [a, b])
        XCTAssertTrue(answer, "a refused price leaves the word to the next")
        server["ra"] = nil
        answer = await isConfirmed(["a", "b"], [a, b])
        XCTAssertFalse(answer, "a failure is no validation")

        answer = await isConfirmed(["x", "y", "z"], [item("x", .pending), item("y", .refused)])
        XCTAssertFalse(answer)
        XCTAssertEqual(asked, [])
    }

    func testRefusalsGiveAdviceAndHideTheirCode() {
        XCTAssertEqual(ContributionRefusalAdvice(code: "contribution.photo-rejected"), .photoRejected)
        XCTAssertEqual(ContributionRefusalAdvice(code: "community.owner-or-origin-changed"), .check)
        XCTAssertEqual(ContributionRefusalAdvice(code: nil), .check)
    }

    func testOnlyAWaitingCommandIsCancelledAndItStaysInTheList() {
        let items = [item("a", .pending, attempts: 1, code: "community.offline"), item("b", .accepted, state: "RECEIVED")]
        let next = CommunityOutbox.cancel(CommunityOutbox.cancel(items, id: "a"), id: "b")
        XCTAssertEqual(next.map(\.status), [.cancelled, .accepted])
        XCTAssertNil(next[0].lastCode)
        XCTAssertTrue(next[0].status.isTerminal)
        XCTAssertNil(CommunityOutbox.nextEligible(next, nowMillis: .max))
    }

    // MARK: Photo

    private func frame(_ left: Double, _ top: Double, _ right: Double, _ bottom: Double) throws -> LiveBoardZoom.Board {
        try XCTUnwrap(LiveBoardZoom.Board(left: left, top: top, right: right, bottom: bottom))
    }

    func testTheFoundBoardFillsTheCropFrame() throws {
        let centred = try XCTUnwrap(BoardPhotoViewport.framing(
            frame(0.375, 0.375, 0.625, 0.625), imageWidth: 800, imageHeight: 600, width: 800, height: 600))
        XCTAssertEqual(centred.scale, 0.85 / 0.25 * 0.96, accuracy: 0.001)
        XCTAssertEqual(centred.x, 0, accuracy: 0.001)
        let side = try XCTUnwrap(BoardPhotoViewport.framing(
            frame(0.6, 0.2, 0.8, 0.4), imageWidth: 800, imageHeight: 600, width: 800, height: 600))
        XCTAssertEqual(side.x, -160 * side.scale, accuracy: 0.01)
        XCTAssertEqual(side.y, 120 * side.scale, accuracy: 0.01)
        let upright = try XCTUnwrap(BoardPhotoViewport.framing(
            frame(0.3, 0.25, 0.7, 0.75), imageWidth: 600, imageHeight: 800, width: 600, height: 800))
        XCTAssertEqual(upright.scale, min(510.0 / 240, 680.0 / 400) * 0.96, accuracy: 0.001)
    }

    func testZoomAndPanStayInsideTheGestureLimits() throws {
        let tiny = try XCTUnwrap(BoardPhotoViewport.framing(
            frame(0, 0, 0.02, 0.02), imageWidth: 800, imageHeight: 600, width: 800, height: 600))
        XCTAssertEqual(tiny, BoardPhotoViewport(scale: 5, x: 1_600, y: 1_200))
        let whole = try XCTUnwrap(BoardPhotoViewport.framing(
            frame(0, 0, 1, 1), imageWidth: 800, imageHeight: 600, width: 800, height: 600))
        XCTAssertEqual(whole.scale, 1)
        XCTAssertEqual(whole.x, 0, accuracy: 0.001)
        XCTAssertNil(BoardPhotoViewport.framing(
            try frame(0.1, 0.1, 0.9, 0.9), imageWidth: 800, imageHeight: 600, width: 0, height: 0))
        XCTAssertEqual(
            BoardPhotoViewport(scale: 9, x: -9_000, y: 40).limited(width: 100, height: 50),
            BoardPhotoViewport(scale: 5, x: -200, y: 40)
        )
    }

    func testTheCropMatchesTheFrameAndRefusesATinyCut() throws {
        let whole = try XCTUnwrap(BoardPhotoViewport().crop(imageWidth: 800, imageHeight: 600, width: 400, height: 300))
        XCTAssertEqual([whole.left, whole.top, whole.width, whole.height], [60, 45, 680, 510])
        let moved = try XCTUnwrap(BoardPhotoViewport(scale: 2, x: 200, y: 0)
            .crop(imageWidth: 800, imageHeight: 600, width: 400, height: 300))
        XCTAssertEqual([moved.left, moved.top, moved.width, moved.height], [30, 173, 340, 255])
        XCTAssertNil(BoardPhotoViewport(scale: 5).crop(imageWidth: 400, imageHeight: 300, width: 400, height: 300))
    }
}
