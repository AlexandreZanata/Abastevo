import XCTest
@testable import AnpFuelCore

/// Where the survey is and what its page lists, with the examples that Android and the server read
/// (B-BR-APP-SURVEY-06).
final class AnpSurveyListingTests: XCTestCase {
    private var directory = FileManager.default.temporaryDirectory

    override func setUp() {
        super.setUp()
        directory = FileManager.default.temporaryDirectory.appendingPathComponent("anp-listing-\(UUID().uuidString)")
    }

    override func tearDown() {
        try? FileManager.default.removeItem(at: directory)
        super.tearDown()
    }

    // MARK: The page

    func testEveryPageGivesExactlyItsWeeksAndFiles() throws {
        let pages = try sharedPages()
        XCTAssertEqual(pages.count, 5)
        for page in pages {
            let base = page.isSecond ? AnpEndpoints.secondListingPageUrl : AnpEndpoints.listingPageUrl
            let listed = AnpListingParser.parseCatalog(html: page.html, baseUrl: base)
            XCTAssertEqual(listed.map { "\($0.id) \($0.summaryUrl ?? "-") \($0.stationUrl ?? "-")" }, page.weeks, page.id)
        }
    }

    // MARK: The address

    func testTheAddressesAreTheOnesOfTheContract() throws {
        let contract = try sharedSource()
        let listing = try text(contract, "listing_url"), root = try text(contract, "price_root")
        let second = try text(contract, "second_root")
        XCTAssertEqual(AnpEndpoints.listingPageUrl, listing)
        XCTAssertEqual(AnpEndpoints.secondListingPageUrl, listing.replacingOccurrences(of: root, with: second))
        XCTAssertEqual(AnpEndpoints.approvedHosts, [try text(contract, "host")])
        XCTAssertEqual(AnpEndpoints.approvedPathPrefixes, [root, second])

        let retired = try XCTUnwrap(contract["retired_roots"] as? [[String: Any]]).map { try text($0, "root") }
        for address in retired + ["/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/outros-precos/"] {
            let file = "https://www.gov.br\(address)arquivos-lpc/2026/revendas_lpc_2026-10-04_2026-10-10.xlsx"
            XCTAssertEqual(AnpEndpoints.isApprovedUrl(file), address == second, address)
        }
    }

    func testEveryObservedFileNameGivesItsWeekAndKind() throws {
        let contract = try sharedSource()
        let base = try text(contract, "files_base")
        let names = try XCTUnwrap(contract["file_names"] as? [[String: Any]])
        XCTAssertFalse(names.isEmpty)
        for name in names {
            let id = try text(name, "id"), url = try base + text(name, "year") + "/" + text(name, "file")
            XCTAssertTrue(AnpEndpoints.isApprovedUrl(url) && AnpPriceTableUrl.isPriceTableUrl(url), id)
            let parsed = AnpPriceTableUrl.parse(url)
            XCTAssertEqual(parsed?.kind.rawValue.lowercased(), try text(name, "kind"), id)
            XCTAssertEqual(parsed?.week.id, try "\(text(name, "start"))_\(text(name, "end"))", id)
        }
    }

    // MARK: The second address (Android `AnpSecondListingTest`)

    func testAPageThatIsGoneLeadsToTheSecondAddress() async throws {
        let second = try XCTUnwrap(sharedPages().first(where: \.isSecond))
        for status in [404, 410] {
            let source = SurveyFiles()
            source.pages = [
                AnpEndpoints.listingPageUrl: .failure(.httpStatus(status)), AnpEndpoints.secondListingPageUrl: .success(second.html),
            ]
            let weeks = try await service(source).discoverCatalog(automatic: false)
            XCTAssertEqual(weeks.map(\.id), ["2026-06-07_2026-06-13"], "\(status)")
            XCTAssertTrue(weeks.first?.summaryUrl?.contains("/arquivos-precos/arquivos-lpc/") == true)
            XCTAssertEqual(source.asked, [AnpEndpoints.listingPageUrl, AnpEndpoints.secondListingPageUrl])
        }
    }

    func testAnyOtherAnswerOfTheFirstPageStaysThere() async throws {
        let second = try XCTUnwrap(sharedPages().first(where: \.isSecond))
        let answers: [(Result<String, AnpSurveyClientError>, AnpSurveyClientError)] = [
            (.failure(.httpStatus(503)), .httpStatus(503)), (.failure(.transport), .transport),
            (.success("<h1>Página em manutenção</h1>"), .emptyCatalog),
        ]
        for (answer, expected) in answers {
            let source = SurveyFiles()
            source.pages = [AnpEndpoints.listingPageUrl: answer, AnpEndpoints.secondListingPageUrl: .success(second.html)]
            let failure = await failure(of: source)
            XCTAssertEqual(failure, expected)
            XCTAssertEqual(source.asked, [AnpEndpoints.listingPageUrl])
        }
    }

    func testASecondPageWithoutWeeksTellsTheFailureOfTheFirstOne() async {
        let answers: [Result<String, AnpSurveyClientError>] = [
            .success("<h1>Página em manutenção</h1>"), .failure(.httpStatus(503)),
        ]
        for answer in answers {
            let source = SurveyFiles()
            source.pages = [AnpEndpoints.listingPageUrl: .failure(.httpStatus(404)), AnpEndpoints.secondListingPageUrl: answer]
            let failure = await failure(of: source)
            XCTAssertEqual(failure, .httpStatus(404))
        }
    }

    // MARK: Helpers

    private struct Page {
        let id: String
        let html: String
        let isSecond: Bool
        /// Week, summary and stations, as one line each.
        let weeks: [String]
    }

    private func sharedPages() throws -> [Page] {
        let root = try SharedSurveyCases.json("listing-v1.json")
        return try XCTUnwrap(root["pages"] as? [[String: Any]]).map { page in
            let weeks = try XCTUnwrap(page["weeks"] as? [[String: Any]]).map { week in
                let files = ["summary", "stations"].map { (week[$0] as? String).map { "https://www.gov.br" + $0 } ?? "-" }
                return try "\(text(week, "start"))_\(text(week, "end")) " + files.joined(separator: " ")
            }
            return Page(
                id: try text(page, "id"), html: try text(page, "html"), isSecond: page["second_root"] as? Bool == true, weeks: weeks
            )
        }
    }

    private func sharedSource() throws -> [String: Any] { try SharedSurveyCases.json("source-v1.json") }

    private func text(_ object: [String: Any], _ key: String) throws -> String { try XCTUnwrap(object[key] as? String, key) }

    private func service(_ source: SurveyFiles) -> AnpSurveyService {
        AnpSurveyService(store: AnpDownloadStore(directory: directory), client: source)
    }

    private func failure(of source: SurveyFiles) async -> AnpSurveyClientError? {
        do {
            _ = try await service(source).discoverCatalog(automatic: false)
            return nil
        } catch {
            return error as? AnpSurveyClientError
        }
    }
}
