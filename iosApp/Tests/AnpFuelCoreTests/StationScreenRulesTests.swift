import CryptoKit
import Foundation
import XCTest
@testable import AnpFuelCore

/// What the station pages show and keep, decided as Android's view models decide it.
final class StationScreenRulesTests: XCTestCase {
    private let city = Municipality(ibgeCode: "5107925", name: "Sorriso", state: .MT)
    private static let canonicalId = "d6c74c23-63db-4c24-a2e5-408cb23bad26"

    private func station(
        id: String = StationScreenRulesTests.canonicalId, cnpj: String = "", name: String = "Posto Modelo",
        address: String = "", neighborhood: String = "", pinned: Bool = false
    ) -> StationRecord {
        StationRecord(
            id: id, cnpj: cnpj, name: name, brand: "", address: address, neighborhood: neighborhood,
            municipalityCode: "5107925", latitude: pinned ? -12.5 : 0, longitude: pinned ? -55.7 : 0,
            pinTier: pinned ? .reviewed : .cityCentroid,
            officialPricesMilli: [:], officialDateLabel: "", communityObservations: []
        )
    }

    // MARK: - Lists

    func testDirectoryLeavesOutTheStationsThatTheSurveyRowsAlreadyShow() {
        let shown = station(id: "1", cnpj: "04218406000104")
        let other = station(id: "2", cnpj: "04218406000105")
        let unknown = station(id: "3")
        let directory = [shown, other, unknown]
        XCTAssertEqual(
            StationDirectoryVisibility.additional(directory, besides: ["04218406000104"]).map(\.id), ["2", "3"]
        )
        XCTAssertEqual(StationDirectoryVisibility.additional(directory, besides: []).map(\.id), ["1", "2", "3"])
        XCTAssertEqual(
            StationDirectoryVisibility.additional([unknown], besides: [""]).map(\.id), ["3"],
            "A record without a CNPJ says nothing about another one"
        )
    }

    func testSurveySearchReadsNamesBrandAndAddressFromTwoCharactersOn() {
        func row(_ cnpj: String, trade: String?, legal: String?, brand: String?, address: String) -> AnpStationWeekPrice {
            AnpStationWeekPrice(
                cnpj: cnpj, tradeName: trade, legalName: legal, brand: brand, address: address,
                municipality: "SORRISO", state: .MT, product: .ethanol, priceMilli: 4_000, collectedOnIso: nil
            )
        }
        let rows = [
            row("1", trade: "Posto Ação", legal: "Comercial Silva Ltda", brand: "BANDEIRA AZUL", address: "AVENIDA BRASIL, 10"),
            row("2", trade: nil, legal: "Rede do Norte", brand: nil, address: "RUA DAS FLORES, 20"),
        ]
        func found(_ query: String) -> [String] { NearbySurveyRule.filtered(rows, query: query).map(\.cnpj) }
        XCTAssertEqual(found("acao"), ["1"])
        XCTAssertEqual(found("silva"), ["1"], "The registered name counts even when another name is shown")
        XCTAssertEqual(found("bandeira azul"), ["1"])
        XCTAssertEqual(found(" flores "), ["2"])
        XCTAssertEqual(found("r"), ["1", "2"], "One character is no search yet")
        XCTAssertEqual(found("  "), ["1", "2"])
        XCTAssertEqual(found("zz"), [])
    }

    func testDirectoryRowCarriesTheRegisteredNameOnlyWhenItSaysMore() throws {
        func page(_ legal: String) -> Data {
            Data(#"{"items":[{"station_id":"\#(Self.canonicalId)","display_name":"Posto Modelo","municipality_code":"5107925","#.utf8)
                + Data(#""state":"MT","location_quality":"city_centroid"\#(legal)}],"next_cursor":null}"#.utf8)
        }
        func record(_ legal: String) throws -> StationRecord {
            try XCTUnwrap(AbastevoHttpClient.decodeStations(page(legal), in: city).stations.first)
        }
        XCTAssertEqual(try record(#","legal_name":"Comercial Silva Ltda""#).secondaryLegalName, "Comercial Silva Ltda")
        XCTAssertNil(try record(#","legal_name":"POSTO MODELO""#).secondaryLegalName)
        XCTAssertNil(try record(#","legal_name":null"#).secondaryLegalName)
        XCTAssertNil(try record("").secondaryLegalName)

        let saved = try JSONDecoder().decode(StationRecord.self, from: JSONEncoder().encode(station()))
        XCTAssertNil(saved.legalName, "A copy saved by an earlier version still opens")
    }

    // MARK: - Route

    func testRouteUsesTheVerifiedPinElseAPlaceSearchFromTheAddress() {
        let pinned = station(address: "AVENIDA BRASIL, 10", pinned: true)
        XCTAssertEqual(MapStationRoute.target(for: pinned, in: city), .pin)
        XCTAssertEqual(
            MapStationRoute.target(for: station(address: " AVENIDA  BRASIL, 10 "), in: city),
            .search("Posto Modelo, AVENIDA BRASIL, 10, Sorriso - MT")
        )
        XCTAssertEqual(
            MapStationRoute.target(for: station(address: "Avenida Brasil, 10 – Centro, Sorriso/MT"), in: city),
            .search("Posto Modelo, Avenida Brasil, 10 – Centro, Sorriso/MT")
        )
        XCTAssertEqual(
            MapStationRoute.target(for: station(address: "Rua 1", neighborhood: "Centro"), in: nil),
            .search("Posto Modelo, Rua 1, Centro")
        )
        XCTAssertNil(MapStationRoute.target(for: station(), in: city), "Neither a pin nor an address")
        XCTAssertNil(MapStationRoute.target(for: station(address: "  "), in: city))
    }

    func testRouteSearchKeepsTheCityInsideTheLimitOfThePlaceSearch() throws {
        let long = station(name: String(repeating: "Nome comprido ", count: 5), address: "AVENIDA PRESIDENTE JUSCELINO KUBITSCHEK, 1000")
        let target = try XCTUnwrap(MapStationRoute.target(for: long, in: city))
        XCTAssertEqual(target, .search("AVENIDA PRESIDENTE JUSCELINO KUBITSCHEK, 1000, Sorriso - MT"))
        guard case .search(let text) = target else { return XCTFail("Expected a search") }
        XCTAssertEqual(StationDossierCodec.normalizedSearch(text), text)
    }

    // MARK: - Community price of another fuel

    func testFeedPageAnswersForOneStationUntilThePriceExpires() {
        let other = "a0000000-0000-4000-8000-000000000001"
        func item(_ id: String, expires: Int64) -> CachedCommunityItem {
            CachedCommunityItem(
                observation: CommunityPriceObservation(
                    id: id, stationId: id, stationName: "Posto Modelo", municipalityCode: "5107925", product: .ethanol,
                    amountMilli: 4_100, condition: .standard, confirmations: 1, disputes: 0, helpfulCount: 0, notHelpfulCount: 0,
                    observedAtLabel: "", observedEpochSeconds: 100, hasPhotoEvidence: false
                ),
                expiresAtEpochSeconds: expires
            )
        }
        let page = CommunityFeedPage(items: [item(other, expires: 900), item(Self.canonicalId, expires: 500)], nextCursor: nil)
        XCTAssertEqual(page.price(of: Self.canonicalId.uppercased())?.expiresAtEpochSeconds, 500)
        XCTAssertNil(page.price(of: "c0000000-0000-4000-8000-000000000001"))
        XCTAssertEqual(page.price(of: Self.canonicalId)?.isLive(nowEpochSeconds: 499), true)
        XCTAssertEqual(page.price(of: Self.canonicalId)?.isLive(nowEpochSeconds: 500), false)
    }

    // MARK: - Forms

    func testARefusedSuggestionGivesTheFormBack() {
        let reopened = [CommunityItemStatus.refused, .expired, .cancelled]
        let kept = [CommunityItemStatus.draft, .pending, .unconfirmed, .accepted]
        XCTAssertTrue(reopened.allSatisfy(\.reopensForm))
        XCTAssertFalse(kept.contains(where: \.reopensForm))
    }

    func testAGuestCanCompleteACorrectionBeforeSigningIn() {
        typealias Submission = StationCorrection.Submission
        let id = Self.canonicalId
        XCTAssertTrue(Submission.isComplete(stationId: id, field: .displayName, input: " Novo nome ", municipalityCode: "", state: nil))
        XCTAssertFalse(Submission.isComplete(stationId: id, field: .displayName, input: "  ", municipalityCode: "", state: nil))
        XCTAssertFalse(Submission.isComplete(stationId: id, field: .displayName, input: "<b>", municipalityCode: "", state: nil))
        XCTAssertTrue(Submission.isComplete(stationId: id, field: .address, input: "Rua 1", municipalityCode: "5107925", state: .MT))
        XCTAssertFalse(Submission.isComplete(stationId: id, field: .address, input: "Rua 1", municipalityCode: "5107925", state: nil))
        XCTAssertTrue(Submission.isComplete(stationId: id, field: .operatingStatus, input: "", municipalityCode: "", state: nil))
        XCTAssertFalse(Submission.isComplete(stationId: "04218406000104", field: .operatingStatus, input: "", municipalityCode: "", state: nil))
    }

    func testReportPageKeepsTheTextOfTheSameReaderOnly() throws {
        let owner = try XCTUnwrap(QualityReportScope(
            origin: "https://abastevo.com.br", ownerScope: "account:fixture:fp", familyId: "11111111-1111-4111-8111-111111111111"
        ))
        let other = try XCTUnwrap(QualityReportScope(
            origin: owner.origin, ownerScope: "account:fixture:fp", familyId: "11111111-1111-4111-8111-111111111112"
        ))
        XCTAssertEqual(QualityReportResume(shown: owner, current: owner, isActive: false), .hide)
        XCTAssertEqual(QualityReportResume(shown: owner, current: nil, isActive: false), .hide, "Nothing is decided in the background")
        XCTAssertEqual(QualityReportResume(shown: owner, current: owner, isActive: true), .keep)
        XCTAssertEqual(QualityReportResume(shown: owner, current: other, isActive: true), .clear)
        XCTAssertEqual(QualityReportResume(shown: owner, current: nil, isActive: true), .clear)
        XCTAssertEqual(QualityReportResume(shown: nil, current: owner, isActive: true), .clear)
    }

    // MARK: - Official pages

    func testOccurrenceNoticeSpeaksOnlyWhenThePageHasNoRecords() {
        typealias Notice = OccurrenceNotice
        XCTAssertEqual(Notice(failure: .unavailable, isSourceAvailable: true, hasRecords: false, isLoading: false), .unavailable)
        XCTAssertNil(Notice(failure: .unavailable, isSourceAvailable: true, hasRecords: true, isLoading: false),
                     "The records stay and are marked as old")
        XCTAssertEqual(Notice(failure: .invalid, isSourceAvailable: nil, hasRecords: false, isLoading: false), .unsupportedFilter)
        XCTAssertEqual(Notice(failure: nil, isSourceAvailable: false, hasRecords: false, isLoading: false), .unavailable)
        XCTAssertEqual(Notice(failure: nil, isSourceAvailable: true, hasRecords: false, isLoading: false), .empty)
        XCTAssertNil(Notice(failure: nil, isSourceAvailable: nil, hasRecords: false, isLoading: true))
        XCTAssertNil(Notice(failure: nil, isSourceAvailable: true, hasRecords: true, isLoading: false))
    }

    func testVerifiedBadgeNeedsAPermittedSourceAndACurrentRead() {
        func profile(source: String?, badge: Bool = true) -> StationBusinessProfile {
            StationBusinessProfile(stationId: Self.canonicalId, displayName: "Posto Modelo", revision: 1, business: [:],
                                   operatorSource: source, hasBadge: badge)
        }
        XCTAssertTrue(profile(source: "registry").showsVerifiedBadge(isOld: false))
        XCTAssertFalse(profile(source: "registry").showsVerifiedBadge(isOld: true))
        XCTAssertFalse(profile(source: "other").showsVerifiedBadge(isOld: false))
        XCTAssertFalse(profile(source: nil).showsVerifiedBadge(isOld: false))
        XCTAssertFalse(profile(source: "review", badge: false).showsVerifiedBadge(isOld: false))
    }
}

/// A copy that can never be read is removed; one that cannot be read now stays for the next try.
final class QualityReportJournalReadTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private let key = SymmetricKey(size: .bits256)

    private func setUpJournal() throws -> (journal: QualityReportJournal, file: URL, scope: QualityReportScope) {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
        let scope = try XCTUnwrap(QualityReportScope(
            origin: "https://abastevo.com.br", ownerScope: "account:fixture:fp", familyId: "11111111-1111-4111-8111-111111111111"
        ))
        let folder = directory.appendingPathComponent("pending-quality-reports")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        return (QualityReportJournal(directory: directory, testKey: key), folder.appendingPathComponent(scope.key), scope)
    }

    func testADamagedRecordIsRemovedSoThatANewReportCanBeSent() throws {
        let damaged = [
            Data("not a sealed record".utf8), Data(repeating: 7, count: 20 * 1_024),
            try XCTUnwrap(AES.GCM.seal(Data("{}".utf8), using: SymmetricKey(size: .bits256), authenticating: Data()).combined),
        ]
        for bytes in damaged {
            let (journal, file, scope) = try setUpJournal()
            try bytes.write(to: file)
            XCTAssertNil(try journal.pending(scope: scope, now: now))
            XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
            XCTAssertNil(try journal.retryAvailableAt(scope: scope, now: now))
        }
    }

    func testARecordThatCannotBeReadNowStays() throws {
        let (journal, file, scope) = try setUpJournal()
        // Stands in for a protected file: it exists and reading it fails.
        try FileManager.default.createDirectory(at: file, withIntermediateDirectories: true)
        XCTAssertThrowsError(try journal.pending(scope: scope, now: now)) { error in
            XCTAssertEqual(error as? QualityReportError, .unavailable(retryAfterSeconds: nil))
        }
        XCTAssertTrue(FileManager.default.fileExists(atPath: file.path))
    }
}
