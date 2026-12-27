import XCTest
@testable import AnpFuelCore

/// Every reader gives the same rows for the same file, or refuses it for the same reason (B-BR-APP-SURVEY-02 and 03).
/// Android's `SurveyFileReaderTest` reads the same files.
final class AnpSurveyFileReviewTests: XCTestCase {
    func testAStationFileGivesExactlyTheSharedRowsOrItsReason() throws {
        let week = try SharedSurveyCases.week()
        let shared = try SharedSurveyCases.rows("cases-v1.json", "rows")
        let states = Set(shared.compactMap { $0["state"] as? String }.compactMap(BrazilianState.init(rawValue:)))
        XCTAssertGreaterThan(states.count, 1)
        try each(SharedSurveyCases.stationFiles()) { file in
            for state in states {
                let detail = try AnpWeekImporter.importStations(xlsx: SharedSurveyCases.file(file), week: week, scope: state)
                XCTAssertEqual(
                    detail.stations.map { [$0.cnpj, $0.state.rawValue, $0.product.wireCode, "\($0.priceMilli)", $0.collectedOnIso] },
                    shared.filter { $0["state"] as? String == state.rawValue }.map {
                        [$0["cnpj"] as? String, state.rawValue, $0["product"] as? String, centavos($0["price_thousandths"]), $0["collected_on"] as? String]
                    }, file
                )
                XCTAssertEqual(detail.rowsByFuel.values.reduce(0, +), shared.count, "\(file) is judged with every state")
            }
        }
    }

    func testASummaryGivesExactlyTheSharedAveragesOrItsReason() throws {
        let week = try SharedSurveyCases.week()
        let shared = try SharedSurveyCases.rows("app-cases-v1.json", "summary_rows")
        try each(SharedSurveyCases.summaryFiles()) { file in
            let summary = try AnpWeekImporter.importSummary(xlsx: SharedSurveyCases.file(file), week: week)
            XCTAssertEqual(
                summary.averages.map {
                    [$0.state.rawValue, $0.municipality, $0.product.wireCode, $0.unit.flatMap(AnpSurveyNames.unit),
                     $0.stationCount.map(String.init), $0.averageMilli.map { "\($0)" }, $0.minimumMilli.map { "\($0)" }, $0.maximumMilli.map { "\($0)" }]
                },
                shared.map {
                    [$0["state"] as? String, $0["city"] as? String, $0["product"] as? String, $0["unit"] as? String,
                     ($0["stations"] as? Int).map(String.init), centavos($0["average_thousandths"]),
                     centavos($0["minimum_thousandths"]), centavos($0["maximum_thousandths"])]
                }, file
            )
            XCTAssertEqual(summary.week, week)
        }
    }

    func testAFileAskedForAnotherWeekIsRefused() throws {
        let next = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-06-14", endIso: "2026-06-20"))
        assertRefused(.otherWeek) { try AnpWeekImporter.importSummary(xlsx: SharedSurveyCases.file("summary-original.xlsx"), week: next) }
        assertRefused(.otherWeek) { try AnpWeekImporter.importStations(xlsx: SharedSurveyCases.file("original.xlsx"), week: next, scope: .PR) }
    }

    func testANewFuelHoldsTheFileWhenAKnownFuelOfTheLastStoredWeekShrank() throws {
        let week = try SharedSurveyCases.week(), stored = [FuelProduct.ethanol: 100]
        assertRefused(.tooManyLeftOut) {
            try AnpWeekImporter.importSummary(xlsx: SharedSurveyCases.file("summary-new-fuel.xlsx"), week: week, stored: stored)
        }
        assertRefused(.tooManyLeftOut) {
            try AnpWeekImporter.importStations(xlsx: SharedSurveyCases.file("stations-new-fuel.xlsx"), week: week, scope: .PR, stored: stored)
        }
    }

    func testTheLimitsOfAFileAreTheSharedOnes() throws {
        for limit in try SharedSurveyCases.rows("app-cases-v1.json", "limits") {
            let setAside = try XCTUnwrap(limit["set_aside"] as? [String: Int])
            let doubts = try setAside.map { (try XCTUnwrap(AnpSurveyFileReview.Doubt(rawValue: $0.key), $0.key), $0.value) }
            let refusal = AnpSurveyFileReview.refusal(
                kept: try XCTUnwrap(limit["kept"] as? Int), setAside: Dictionary(uniqueKeysWithValues: doubts),
                fuelsKeepTheirSize: try XCTUnwrap(limit["fuels_keep_size"] as? Bool)
            )
            XCTAssertEqual(refusal?.rawValue, limit["hold"] as? String, "\(limit)")
        }
    }

    func testTheKnownFuelsKeepTheirSizeAsInTheSharedExamples() throws {
        func rows(_ value: Any?) throws -> [FuelProduct: Int] {
            Dictionary(uniqueKeysWithValues: try XCTUnwrap(value as? [String: Int]).map {
                (try XCTUnwrap(FuelProduct.fromWireCode($0.key)), $0.value)
            })
        }
        for example in try SharedSurveyCases.rows("app-cases-v1.json", "fuel_sizes") {
            XCTAssertEqual(
                AnpSurveyFileReview.fuelsKeepTheirSize(
                    known: AnpSurveyNames.fuels, stored: try rows(example["stored"]), file: try rows(example["file"])
                ),
                example["keep"] as? Bool, "\(example)"
            )
        }
    }

    /// The numbers of Android's `SurveyNumberTest`.
    func testANumberWrittenAsTextIsReadOrRefused() {
        let written: [(String, String)] = [
            ("6.19", "6.19"), (" 6,19 ", "6.19"), ("R$ 6,19", "6.19"), ("R$ 1.234,56", "1234.56"),
            ("8.9999999999999993E-2", "0.089999999999999993"), ("12", "12"), ("1.234", "1.234"),
        ]
        for (text, number) in written {
            XCTAssertEqual(AnpSurveyNumber.parse(text), Decimal(string: number, locale: Locale(identifier: "en_US_POSIX")), text)
        }
        for text in [nil, "", "-", "#N/A", "6,19 a 6,29", "1.234.567", "-6.19", "NaN", "1E999"] {
            XCTAssertNil(AnpSurveyNumber.parse(text), text ?? "nil")
        }
    }

    /// The days of Android's `AnpDateMapperTest`.
    func testADayIsReadInEveryWrittenForm() {
        for text in ["46181", "46181.75", "2026-06-08", "2026-06-08T00:00:00", "08/06/2026", "8/6/2026 10:00"] {
            XCTAssertEqual(AnpCalendar.surveyDay(text), "2026-06-08", text)
        }
        XCTAssertEqual(AnpCalendar.surveyDay("44719", from1904: true), "2026-06-08")
        for text in [nil, "", "06/13/2026", "31/02/2026", "08-06-2026", "segunda", "-46181"] {
            XCTAssertNil(AnpCalendar.surveyDay(text), text ?? "nil")
        }
        XCTAssertEqual(AnpCalendar.monthFirstDay("06/08/2026"), "2026-06-08")
        XCTAssertNil(AnpCalendar.monthFirstDay("46181"))
    }

    func testTheNextFileIsComparedWithTheWholeFileOfTheLastKeptWeek() throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("anp-sizes-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = AnpDownloadStore(directory: directory)
        let week = try SharedSurveyCases.week()
        let next = try XCTUnwrap(AnpSurveyWeekRef(startIso: "2026-06-14", endIso: "2026-06-20"))
        let summary = try AnpWeekImporter.importSummary(xlsx: SharedSurveyCases.file("summary-original.xlsx"), week: week)
        let detail = try AnpWeekImporter.importStations(xlsx: SharedSurveyCases.file("original.xlsx"), week: week, scope: .PR)
        let source = AnpSourceFileDigest(url: "https://www.gov.br/anp/x.xlsx", sha256: String(repeating: "a", count: 64), bytes: 1)
        XCTAssertTrue(store.averageRowsByFuel(beside: next).isEmpty)
        XCTAssertTrue(store.stationRowsByFuel(beside: next).isEmpty)
        _ = try store.save(
            entry: AnpSurveyCatalogEntry(week: week, summaryUrl: source.url, stationUrl: source.url),
            summary: summary, summarySource: source, stations: detail, stationSource: source, scope: .PR
        )
        XCTAssertEqual(store.averageRowsByFuel(beside: next), summary.rowsByFuel)
        XCTAssertLessThan(detail.stations.count, detail.rowsByFuel.values.reduce(0, +), "only one state is kept")
        XCTAssertEqual(store.stationRowsByFuel(beside: next), detail.rowsByFuel)
        XCTAssertTrue(store.stationRowsByFuel(beside: week).isEmpty, "a week is not compared with itself")
        XCTAssertEqual(try store.addStationDetail(week: week, detail: detail, source: source, scope: .PR).stationRowsByFuel?.isEmpty, false)
        XCTAssertEqual(store.stationRowsByFuel(beside: next), detail.rowsByFuel)
    }

    private func each(_ cases: [SharedSurveyCases.Case], _ check: (String) throws -> Void) throws {
        for file in cases {
            if let hold = file.hold {
                XCTAssertThrowsError(try check(file.name), file.name) {
                    XCTAssertEqual(($0 as? AnpSurveyRefusal)?.rawValue, hold, file.name)
                }
            } else {
                try check(file.name)
            }
        }
    }

    private func assertRefused<T>(_ refusal: AnpSurveyRefusal, line: UInt = #line, _ read: () throws -> T) {
        XCTAssertThrowsError(try read(), line: line) { XCTAssertEqual($0 as? AnpSurveyRefusal, refusal, line: line) }
    }

    /// The app keeps centavos, half up.
    private func centavos(_ thousandths: Any?) -> String? {
        (thousandths as? Int).map { String(($0 + 5) / 10 * 10) }
    }
}
