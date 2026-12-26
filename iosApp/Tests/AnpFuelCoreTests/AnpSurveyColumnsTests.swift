import XCTest
@testable import AnpFuelCore

/// The synthetic survey files that the server and both apps are tested with: contracts/testdata/anp-source.
enum SharedSurveyCases {
    struct Case { let name: String, hold: String? }

    static let repository = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .deletingLastPathComponent().deletingLastPathComponent()

    static func contract(_ path: String) throws -> Data {
        try Data(contentsOf: repository.appendingPathComponent("contracts/testdata/anp-source/" + path))
    }

    static func file(_ name: String) throws -> Data { try contract("cases/" + name) }

    static func json(_ path: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: contract(path)) as? [String: Any])
    }

    static func week() throws -> AnpSurveyWeekRef {
        let days = try XCTUnwrap(json("cases/cases-v1.json")["week"] as? [String: String])
        return try XCTUnwrap(AnpSurveyWeekRef(startIso: XCTUnwrap(days["first_day"]), endIso: XCTUnwrap(days["last_day"])))
    }

    static func stationFiles() throws -> [Case] {
        try cases("cases-v1.json", "files") + cases("app-cases-v1.json", "station_files")
    }

    static func summaryFiles() throws -> [Case] { try cases("app-cases-v1.json", "summary_files") }

    static func rows(_ index: String, _ list: String) throws -> [[String: Any]] {
        try XCTUnwrap(json("cases/" + index)[list] as? [[String: Any]])
    }

    private static func cases(_ index: String, _ list: String) throws -> [Case] {
        try rows(index, list).map { Case(name: try XCTUnwrap($0["file"] as? String), hold: $0["hold"] as? String) }
    }
}

/// A number is read only from the column that carries its name; a file without that certainty gives no row.
/// Android's `SurveyColumnsTest` reads the same files.
final class AnpSurveyColumnsTests: XCTestCase {
    private let formReasons: Set<String> = [
        "unreadable-format", "missing-column", "ambiguous-column", "sheets-differ", "summary-instead-of-stations",
    ]

    func testTheAppCarriesAnExactCopyOfTheSharedNames() throws {
        for name in ["layout-survey-v1.json", "vocabulary-v1.json"] {
            let copy = SharedSurveyCases.repository.appendingPathComponent("iosApp/Sources/AnpFuelCore/Resources/" + name)
            XCTAssertEqual(try Data(contentsOf: copy), try SharedSurveyCases.contract(name),
                           "copy contracts/testdata/anp-source/\(name) to iosApp/Sources/AnpFuelCore/Resources")
        }
    }

    func testAStationFileInAnotherFormGivesTheRowsOfTheOriginalOneOrNone() throws {
        let original = try stationRows("original.xlsx")
        XCTAssertEqual(original.count, try SharedSurveyCases.rows("cases-v1.json", "rows").count)
        let otherValues: Set<String> = ["text-values.xlsx", "product-spellings.xlsx", "stations-new-fuel.xlsx"]
        for file in try SharedSurveyCases.stationFiles() {
            if let hold = file.hold {
                guard formReasons.contains(hold) else { continue }
                assertRefused(hold, file.name) { try stationRows(file.name) }
            } else if !otherValues.contains(file.name) {
                XCTAssertEqual(try stationRows(file.name), original, file.name)
            }
        }
    }

    func testASummaryWithMovedColumnsGivesTheSameAveragesAndOneWithoutANeededColumnGivesNone() throws {
        let original = try summaryRows("summary-original.xlsx")
        XCTAssertEqual(original.count, try SharedSurveyCases.rows("app-cases-v1.json", "summary_rows").count)
        XCTAssertEqual(original.first?["average"], "4.35")
        XCTAssertEqual(original.first?["minimum"], "4.19")
        for file in try SharedSurveyCases.summaryFiles() where file.name != "summary-new-fuel.xlsx" {
            if let hold = file.hold {
                guard formReasons.contains(hold) else { continue }
                assertRefused(hold, file.name) { try summaryRows(file.name) }
            } else {
                XCTAssertEqual(try summaryRows(file.name), original, file.name)
            }
        }
    }

    func testEveryKnownNameFindsItsColumnAndASecondOneOfANeededColumnRefusesTheSheet() throws {
        let kinds = try XCTUnwrap(SharedSurveyCases.json("layout-survey-v1.json")["kinds"] as? [String: [[String: Any]]])
        for (kind, listed) in [(AnpPriceTableKind.stationDetail, "station"), (.weeklySummary, "summary")] {
            let columns = try XCTUnwrap(kinds[listed])
            let titles = try columns.map { try XCTUnwrap(($0["names"] as? [String])?.first) }
            for (place, column) in columns.enumerated() {
                let key = try XCTUnwrap(column["key"] as? String)
                for name in try XCTUnwrap(column["names"] as? [String]) {
                    var header = titles
                    header[place] = "  " + name.lowercased().replacingOccurrences(of: " ", with: "\n ")
                    let found = try XCTUnwrap(AnpSurveyHeader.find(kind, in: [AnpSheetRow(rowNumber: 7, cells: header)]), name)
                    XCTAssertEqual(found.cell(AnpSheetRow(rowNumber: 8, cells: header.indices.map { "value \($0)" }), key), "value \(place)")

                    let twice = [AnpSheetRow(rowNumber: 7, cells: header + [titles[place]])]
                    if column["required"] as? Bool == true {
                        assertRefused("ambiguous-column", name) { try AnpSurveyHeader.find(kind, in: twice) }
                    } else {
                        let read = try XCTUnwrap(AnpSurveyHeader.find(kind, in: twice))
                        let row = AnpSheetRow(rowNumber: 8, cells: Array(repeating: "value", count: header.count + 1))
                        XCTAssertNil(read.cell(row, key), name)
                    }
                }
            }
        }
    }

    private func stationRows(_ name: String) throws -> [[String: String]] {
        try rows(["cnpj", "legal_name", "trade_name", "address", "number", "complement", "district", "city", "state",
                  "brand", "product", "unit", "price", "collected_on"], days: ["collected_on"]) {
            try AnpWeekImporter.readStations(xlsx: SharedSurveyCases.file(name), onRow: $0)
        }
    }

    private func summaryRows(_ name: String) throws -> [[String: String]] {
        try rows(["first_day", "last_day", "state", "city", "product", "stations", "unit", "average", "minimum", "maximum"],
                 days: ["first_day", "last_day"]) {
            try AnpWeekImporter.readSummary(xlsx: SharedSurveyCases.file(name), onRow: $0)
        }
    }

    /// The cells by the name of the column. A day is compared after its reading, because the workbooks write it in several forms.
    private func rows(
        _ keys: [String], days: Set<String>, read: (@escaping (AnpSurveyRow) -> Bool) throws -> Void
    ) throws -> [[String: String]] {
        var rows: [[String: String]] = []
        do {
            try read { row in
                rows.append(Dictionary(uniqueKeysWithValues: keys.compactMap { key in
                    (days.contains(key) ? row.day(key) : row.text(key)).map { (key, $0) }
                }))
                return true
            }
        } catch {
            XCTAssertTrue(rows.isEmpty, "a refused file gives no row")
            throw error
        }
        return rows
    }

    private func assertRefused<T>(_ hold: String, _ name: String, _ read: () throws -> T, line: UInt = #line) {
        XCTAssertThrowsError(try read(), name, line: line) { error in
            XCTAssertEqual((error as? AnpSurveyRefusal)?.rawValue, hold, name, line: line)
        }
    }
}
