import Foundation

/// The names that ANP gives to the columns of the weekly survey, and the row of a sheet that carries them.
/// Swift port of Android `SurveyNames` and `SurveyHeader` (B-BR-APP-SURVEY-01). The resource is a copy of
/// contracts/testdata/anp-source, which the server and the Android app read too.
/// Zero postfix unwrap operators anywhere in this file.

/// Why nothing of a survey file may be used. The codes are the ones of contracts/testdata/anp-source.
public enum AnpSurveyRefusal: String, Error, Codable, Sendable {
    case unreadableFormat = "unreadable-format"
    case missingColumn = "missing-column"
    case ambiguousColumn = "ambiguous-column"
    case sheetsDiffer = "sheets-differ"
    case summaryFile = "summary-instead-of-stations"
}

enum AnpSurveyNames {
    struct Column: Decodable {
        let key: String
        let required: Bool
        let names: [String]
    }

    private struct Layout: Decodable {
        let headerScanRows: Int
        let kinds: [String: [Column]]

        private enum CodingKeys: String, CodingKey {
            case headerScanRows = "header_scan_rows"
            case kinds
        }
    }

    private static let layout: Layout? = resource("layout-survey-v1")
    private static let columnKeys: [String: [String: String]] = (layout?.kinds ?? [:]).mapValues { columns in
        Dictionary(columns.flatMap { column in column.names.map { ($0, column.key) } }, uniquingKeysWith: { first, _ in first })
    }

    /// How many rows from the top the header may be.
    static var headerScanRows: Int { layout?.headerScanRows ?? 0 }

    static func columns(_ kind: AnpPriceTableKind) -> [Column] { layout?.kinds[key(kind)] ?? [] }

    /// The column that a header cell names, or nil for a name that is in no list.
    static func columnKey(_ kind: AnpPriceTableKind, title: String) -> String? { columnKeys[key(kind)]?[fold(title)] }

    /// The form in which names are compared: upper case, no accents and one space between words.
    static func fold(_ text: String) -> String {
        var plain = String.UnicodeScalarView()
        for scalar in text.uppercased().decomposedStringWithCanonicalMapping.unicodeScalars
        where scalar.properties.generalCategory != .nonspacingMark {
            plain.append(scalar)
        }
        return String(plain).split(whereSeparator: \.isWhitespace).joined(separator: " ")
    }

    private static func key(_ kind: AnpPriceTableKind) -> String { kind == .stationDetail ? "station" : "summary" }

    /// Without its names the app reads no file, and the last good week stays.
    private static func resource<T: Decodable>(_ name: String) -> T? {
        CoreLocalization.bundle.url(forResource: name, withExtension: "json")
            .flatMap { try? Data(contentsOf: $0) }
            .flatMap { try? JSONDecoder().decode(T.self, from: $0) }
    }
}

/// The row that names the columns of a sheet. Each column keeps the place where its exact name was found, so a column
/// that moved, a new one or an empty one never changes what a number means.
struct AnpSurveyHeader: Equatable {
    /// How many known names make a row a header. Fewer may be a title or a row of data.
    private static let minNames = 3

    let rowNumber: Int
    /// Place of each known column, by its key.
    private let places: [String: Int]

    func hasTheColumns(of other: AnpSurveyHeader) -> Bool { places == other.places }

    /// The text of a column, or nil when it is empty or the sheet does not have the column.
    func cell(_ row: AnpSheetRow, _ key: String) -> String? {
        guard let text = places[key].flatMap(row.cell), !Self.isBlank(text) else { return nil }
        return text
    }

    func isBlank(_ row: AnpSheetRow) -> Bool { places.values.allSatisfy { row.cell($0).map(Self.isBlank) ?? true } }

    /// Finds the header in the first rows of a sheet. A sheet without one gives nil. A header with a needed column that
    /// is missing, or that two columns name, refuses the sheet.
    static func find(
        _ kind: AnpPriceTableKind, in rows: [AnpSheetRow], alsoRequired: [String] = []
    ) throws -> AnpSurveyHeader? {
        var lacksColumn = false
        for row in rows {
            do {
                if let header = try match(kind, row, alsoRequired) { return header }
            } catch AnpSurveyRefusal.missingColumn {
                lacksColumn = true // The real header may still come.
            }
        }
        if lacksColumn { throw AnpSurveyRefusal.missingColumn }
        return nil
    }

    private static func match(
        _ kind: AnpPriceTableKind, _ row: AnpSheetRow, _ alsoRequired: [String]
    ) throws -> AnpSurveyHeader? {
        let names = row.cells.enumerated().compactMap { place, text in text.map { (place: place, title: $0) } }
        if kind == .stationDetail, isSummary(names.map(\.title)) { throw AnpSurveyRefusal.summaryFile }
        var found: [String: [Int]] = [:]
        for name in names {
            if let key = AnpSurveyNames.columnKey(kind, title: name.title) { found[key, default: []].append(name.place) }
        }
        guard found.count >= minNames else { return nil }
        let required = AnpSurveyNames.columns(kind).filter(\.required).map(\.key) + alsoRequired
        if required.contains(where: { (found[$0]?.count ?? 0) > 1 }) { throw AnpSurveyRefusal.ambiguousColumn }
        if required.contains(where: { found[$0] == nil }) { throw AnpSurveyRefusal.missingColumn }
        // An optional column that two columns name is not read.
        return AnpSurveyHeader(rowNumber: row.rowNumber, places: found.compactMapValues { $0.count == 1 ? $0.first : nil })
    }

    private static func isSummary(_ titles: [String]) -> Bool {
        let found = Set(titles.compactMap { AnpSurveyNames.columnKey(.weeklySummary, title: $0) })
        let columns = AnpSurveyNames.columns(.weeklySummary)
        return !columns.isEmpty && columns.allSatisfy { !$0.required || found.contains($0.key) }
    }

    private static func isBlank(_ text: String) -> Bool { text.allSatisfy(\.isWhitespace) }
}

/// One row of data, read by the names of its columns.
struct AnpSurveyRow {
    let header: AnpSurveyHeader
    let cells: AnpSheetRow
    let usesDates1904: Bool

    func text(_ key: String) -> String? { header.cell(cells, key) }

    func day(_ key: String) -> String? { AnpCalendar.excelSerialToIso(text(key), from1904: usesDates1904) }
}
