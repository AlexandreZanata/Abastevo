import Foundation
import XCTest
@testable import AnpFuelCore

final class CommunityPriceActionsTests: XCTestCase {
    private func tally(
        helpful: Int64 = 3, notHelpful: Int64 = 1, choice: CommunityHelpfulnessChoice? = nil, own: Bool? = nil
    ) throws -> CommunityHelpfulnessTally {
        CommunityHelpfulnessTally(
            reference: try XCTUnwrap(CommunityContributionReference(
                observationId: "d6c74c23-63db-4c24-a2e5-408cb23bad26", decisionSequence: 7
            )),
            helpful: helpful, notHelpful: notHelpful, total: helpful + notHelpful, helpfulBasisPoints: nil,
            myChoice: choice, underReview: false, ownContribution: own
        )
    }

    private func refused(_ code: String) -> SignedTransportError {
        .refused(status: 409, code: code, retryAfterSeconds: nil)
    }

    func testTheRowKeepsItsNumbersWhileAnActionIsSent() throws {
        var state = CommunityPriceActions()
        XCTAssertEqual(state.display, .loading)
        state.loaded(try tally())
        XCTAssertEqual(state.display, .votes(try tally(), enabled: true))
        state.began()
        XCTAssertEqual(state.display, .votes(try tally(), enabled: false))
        state.accepted(.helpfulness(try tally(helpful: 4, choice: .helpful)))
        XCTAssertEqual(state.display, .votes(try tally(helpful: 4, choice: .helpful), enabled: true))
        XCTAssertFalse(state.received)
    }

    func testConfirmationAndReportAreSaidOnceAndMarkTheirIcon() throws {
        var state = CommunityPriceActions()
        state.loaded(try tally())
        state.began()
        state.accepted(.confirmation(id: "a"))
        XCTAssertTrue(state.confirmed)
        XCTAssertTrue(state.received)
        XCTAssertFalse(state.reported)
        state.began()
        XCTAssertFalse(state.received)
        state.accepted(.dispute(id: "b"))
        XCTAssertTrue(state.reported)
        XCTAssertTrue(state.confirmed)
        XCTAssertTrue(state.received)
    }

    func testOwnPriceIsReadOnlyEvenWhenOnlyTheVoteRevealsIt() throws {
        var state = CommunityPriceActions()
        state.loaded(try tally(own: true))
        XCTAssertEqual(state.display, .own(try tally(own: true)))
        state = CommunityPriceActions()
        state.loaded(try tally())
        state.began()
        state.failed(refused("community.self-vote"))
        XCTAssertEqual(state.display, .own(try tally()))
    }

    func testARefusalReplacesTheRowUntilItIsReadAgain() throws {
        var state = CommunityPriceActions()
        state.loaded(try tally())
        state.began()
        state.failed(SignedTransportError.offline)
        XCTAssertEqual(state.display, .rejected)
        state.began()
        XCTAssertEqual(state.display, .loading)
        state.loaded(try tally())
        XCTAssertEqual(state.display, .votes(try tally(), enabled: true))
    }

    func testAPriceAlreadyConfirmedOnlyFillsTheIcon() throws {
        var state = CommunityPriceActions()
        state.loaded(try tally())
        state.began()
        state.failed(refused("community.already-confirmed"))
        XCTAssertTrue(state.confirmed)
        XCTAssertEqual(state.display, .votes(try tally(), enabled: true))
    }
}
