import Foundation
import XCTest
@testable import AnpFuelCore

/// The rules of the Android station page: a refused read keeps the last answer, an answer replaces or removes it.
final class StationPageStateTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_790_553_600)

    private func dossier() -> StationDossier {
        StationDossier(
            station: StationRecord(
                id: "d6c74c23-63db-4c24-a2e5-408cb23bad26", cnpj: "", name: "Posto Modelo", brand: "", address: "", neighborhood: "",
                municipalityCode: "5107925", latitude: 0, longitude: 0, pinTier: .cityCentroid,
                officialPricesMilli: [:], officialDateLabel: "", communityObservations: []
            ),
            legalName: nil, addressSource: nil, locationQuality: "city_centroid", revisionId: nil, officialAnchor: nil, state: .MT
        )
    }

    private func prices(expiresIn seconds: TimeInterval) -> StationDossierPrices {
        let community = StationDossierCommunityPrice(
            source: "COMMUNITY", availability: .available, amountMilliBrl: 5_990, currency: "BRL", confidence: "HIGH", freshness: "FRESH",
            independentSupporters: 3, confirmationCount: 3, representativeObservationId: nil, lastObservationReceivedAt: nil,
            expiresAt: now.addingTimeInterval(seconds).ISO8601Format(), algorithmVersion: "v1", projectionVersion: 1
        )
        let official = OfficialStationPrice(product: .ethanol, amountMilli: 4_090, collectedOn: "2026-12-14",
                                            surveyStart: "2026-12-13", surveyEnd: "2026-12-19")
        return StationDossierPrices(official: [official], community: [.ethanol: community])
    }

    private func loaded(expiresIn seconds: TimeInterval = 600) -> StationPageState {
        var page = StationPageState()
        page.confirm(dossier())
        page.fill(prices(expiresIn: seconds))
        return page
    }

    func testContributionsOpenOnlyAfterTheServerConfirmedTheStationAndThePageLoaded() {
        var page = StationPageState()
        XCTAssertFalse(page.canParticipate)
        page.confirm(dossier())
        XCTAssertFalse(page.canParticipate, "The prices are still on their way")
        page.fill(prices(expiresIn: 600))
        XCTAssertTrue(page.canParticipate)
        page.reload(at: now)
        XCTAssertFalse(page.canParticipate)
    }

    func testARefusedDirectoryKeepsThePageAndMarksItAsOld() {
        var page = loaded()
        page.reload(at: now)
        XCTAssertNotNil(page.dossier, "A reload empties nothing")
        page.refuseDirectory(at: now)
        XCTAssertNotNil(page.dossier)
        XCTAssertTrue(page.isIdentityOld)
        XCTAssertTrue(page.isOfficialOld)
        XCTAssertTrue(page.isCommunityOld(.ethanol))
        XCTAssertFalse(page.isCommunityOld(.dieselS10), "There is no old price where there was none")
        XCTAssertFalse(page.canParticipate)
        page.confirm(dossier())
        page.fill(prices(expiresIn: 600))
        XCTAssertFalse(page.isIdentityOld)
        XCTAssertFalse(page.isOfficialOld)
        XCTAssertTrue(page.canParticipate)
    }

    func testRefusedPricesKeepOnlyWhatIsStillValid() {
        var page = loaded(expiresIn: 60)
        page.confirm(dossier())
        page.refusePrices(at: now.addingTimeInterval(60))
        XCTAssertEqual(page.official?.first?.amountMilli, 4_090)
        XCTAssertTrue(page.community.isEmpty, "An expired community price never stays")
        XCTAssertTrue(page.canParticipate, "The station itself is confirmed")
    }

    func testAnExpiredCommunityPriceLeavesWhenTheReloadStarts() {
        var page = loaded(expiresIn: 60)
        page.reload(at: now.addingTimeInterval(59))
        XCTAssertFalse(page.community.isEmpty)
        page.reload(at: now.addingTimeInterval(60))
        XCTAssertTrue(page.community.isEmpty)
    }

    func testAnAnswerWithoutPricesOrWithoutTheStationRemovesThem() {
        var page = loaded()
        page.confirm(dossier())
        page.fill(StationDossierPrices(official: [], community: [:]))
        XCTAssertEqual(page.official?.isEmpty, true)
        XCTAssertTrue(page.community.isEmpty)
        page = loaded()
        page.forget()
        XCTAssertEqual(page.directory, .notFound)
        XCTAssertNil(page.dossier)
        XCTAssertNil(page.official)
        XCTAssertFalse(page.isLoading)
    }

    func testAFirstRefusalHasNothingOldToShow() {
        var page = StationPageState()
        page.refuseDirectory(at: now)
        XCTAssertFalse(page.isIdentityOld)
        XCTAssertFalse(page.isOfficialOld)
        XCTAssertEqual(page.directory, .refused)
    }
}

final class PublicReadRepetitionTests: XCTestCase {
    private let shortest: (ClosedRange<Int>) -> Int = { $0.lowerBound }

    func testOnlyPassingFailuresOfTheServerGetAnotherAttempt() {
        for status in [502, 503, 504] {
            XCTAssertEqual(PublicReadRepetition.wait(status: status, retryAfterSeconds: nil, random: shortest), 300)
        }
        for status in [200, 304, 400, 404, 408, 429, 500] {
            XCTAssertNil(PublicReadRepetition.wait(status: status, retryAfterSeconds: nil, random: shortest))
        }
    }

    func testTheWaitAddsWhatTheServerAskedUpToFiveSeconds() {
        XCTAssertEqual(PublicReadRepetition.wait(status: 503, retryAfterSeconds: 5, random: { $0.upperBound }), 6_500)
        XCTAssertNil(PublicReadRepetition.wait(status: 503, retryAfterSeconds: 6, random: shortest))
        XCTAssertEqual(PublicReadRepetition.wait(status: 503, retryAfterSeconds: -3, random: shortest), 300)
    }

    func testAPhoneWithoutNetworkFailsAtOnce() {
        XCTAssertEqual(PublicReadRepetition.wait(after: URLError(.networkConnectionLost), random: shortest), 300)
        for code in [URLError.Code.notConnectedToInternet, .cannotFindHost, .timedOut, .cancelled] {
            XCTAssertNil(PublicReadRepetition.wait(after: URLError(code), random: shortest))
        }
        XCTAssertNil(PublicReadRepetition.wait(after: HttpClientError.unavailable, random: shortest))
    }
}
