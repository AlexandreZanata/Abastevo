import Foundation

/// Imported ANP week rows. Swift port of Android `WeeklySummarySheetParser`,
/// `StationDetailSheetParser` and `EntityDomainMapper` row mapping.
/// Unknown product or state labels are quarantined (counted, never guessed);
/// prices use Android `PriceAmount` half-up centavo rounding in integer milli-BRL.
/// Zero postfix unwrap operators anywhere in this file.

/// One municipality average from the weekly summary sheet ("MUNICIPIOS").
public struct AnpMunicipalityAverage: Codable, Equatable, Sendable {
    public let state: BrazilianState
    public let municipality: String
    public let normalizedMunicipality: String
    public let product: FuelProduct
    public let stationCount: Int?
    public let unit: String?
    public let averageMilli: Int64?
    public let minimumMilli: Int64?
    public let maximumMilli: Int64?

    public init(
        state: BrazilianState,
        municipality: String,
        product: FuelProduct,
        stationCount: Int?,
        unit: String?,
        averageMilli: Int64?,
        minimumMilli: Int64?,
        maximumMilli: Int64?
    ) {
        self.state = state
        self.municipality = municipality
        self.normalizedMunicipality = AnpTextNormalizer.municipality(municipality)
        self.product = product
        self.stationCount = stationCount
        self.unit = unit
        self.averageMilli = averageMilli
        self.minimumMilli = minimumMilli
        self.maximumMilli = maximumMilli
    }

    public func matches(_ city: Municipality) -> Bool {
        state == city.state && normalizedMunicipality == AnpTextNormalizer.municipality(city.name)
    }
}

/// One station price from the station detail sheet ("POSTOS REVENDEDORES").
public struct AnpStationWeekPrice: Codable, Equatable, Sendable {
    public let cnpj: String
    public let tradeName: String?
    public let legalName: String?
    public let brand: String?
    public let address: String
    public let municipality: String
    public let normalizedMunicipality: String
    public let state: BrazilianState
    public let product: FuelProduct
    public let priceMilli: Int64
    public let collectedOnIso: String?

    public init(
        cnpj: String,
        tradeName: String?,
        legalName: String?,
        brand: String?,
        address: String,
        municipality: String,
        state: BrazilianState,
        product: FuelProduct,
        priceMilli: Int64,
        collectedOnIso: String?
    ) {
        self.cnpj = cnpj
        self.tradeName = tradeName
        self.legalName = legalName
        self.brand = brand
        self.address = address
        self.municipality = municipality
        self.normalizedMunicipality = AnpTextNormalizer.municipality(municipality)
        self.state = state
        self.product = product
        self.priceMilli = priceMilli
        self.collectedOnIso = collectedOnIso
    }

    public var displayName: String {
        let trade = tradeName?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !trade.isEmpty { return trade }
        let legal = legalName?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return legal.isEmpty ? cnpj : legal
    }

    /// The registered name, only when it says something the shown name does not.
    public var secondaryLegalName: String? {
        StationDossier.secondaryLegalName(legalName?.trimmingCharacters(in: .whitespacesAndNewlines), displayName: displayName)
    }

    public func matches(_ city: Municipality) -> Bool {
        state == city.state && normalizedMunicipality == AnpTextNormalizer.municipality(city.name)
    }
}

public struct AnpSummaryImport: Equatable, Sendable {
    public let week: AnpSurveyWeekRef
    public let averages: [AnpMunicipalityAverage]
    public let quarantinedRows: Int
}

public struct AnpStationImport: Equatable, Sendable {
    public let stations: [AnpStationWeekPrice]
    public let quarantinedRows: Int
}

public enum AnpWeekImporter {
    /// The sheet of the capitals has the same columns, so only the name tells them apart.
    private static let summarySheet = "MUNICIPIOS"
    private static let maxSummaryRows = 200_000
    private static let maxStationRows = 400_000

    /// Gives the rows of every sheet that has the columns of the stations. A file whose columns are not certain is
    /// refused with `AnpSurveyRefusal` before any row is given. Beside a sheet of stations, only another one matters.
    static func readStations(xlsx: Data, onRow: @escaping (AnpSurveyRow) -> Bool) throws {
        try read(xlsx) { workbook in
            var found: [(sheet: String, header: AnpSurveyHeader)] = []
            var refusals: [AnpSurveyRefusal] = []
            for sheet in workbook.sheetNames {
                do {
                    let rows = try workbook.firstRows(of: sheet, limit: AnpSurveyNames.headerScanRows)
                    if let header = try AnpSurveyHeader.find(.stationDetail, in: rows) { found.append((sheet, header)) }
                } catch let refusal as AnpSurveyRefusal {
                    refusals.append(refusal)
                }
            }
            guard let first = found.first else {
                // Both say more about the file than a missing column does.
                throw [.summaryFile, .ambiguousColumn].first(where: refusals.contains) ?? refusals.first ?? .missingColumn
            }
            guard found.allSatisfy({ $0.header.hasTheColumns(of: first.header) }),
                  refusals.allSatisfy({ $0 == .summaryFile }) else { throw AnpSurveyRefusal.sheetsDiffer }
            for (sheet, header) in found { try readRows(workbook, sheet, header, limit: maxStationRows, onRow) }
        }
    }

    /// Gives the averages by city. The columns are found as in `readStations`.
    static func readSummary(xlsx: Data, onRow: @escaping (AnpSurveyRow) -> Bool) throws {
        try read(xlsx) { workbook in
            guard let sheet = workbook.sheetNames.first(where: { AnpSurveyNames.fold($0) == summarySheet }),
                  // Only the sheets of larger areas have neither a state nor a city.
                  let header = try AnpSurveyHeader.find(
                      .weeklySummary, in: workbook.firstRows(of: sheet, limit: AnpSurveyNames.headerScanRows),
                      alsoRequired: ["state", "city"]
                  ) else { throw AnpSurveyRefusal.missingColumn }
            try readRows(workbook, sheet, header, limit: maxSummaryRows, onRow)
        }
    }

    private static func readRows(
        _ workbook: AnpWorkbook, _ sheet: String, _ header: AnpSurveyHeader, limit: Int,
        _ onRow: @escaping (AnpSurveyRow) -> Bool
    ) throws {
        var count = 0
        try workbook.readRows(of: sheet, after: header.rowNumber) { cells in
            count += 1
            guard count <= limit else { return false }
            return header.isBlank(cells) || onRow(AnpSurveyRow(header: header, cells: cells, usesDates1904: workbook.usesDates1904))
        }
        if count > limit { throw AnpXlsxError.limitExceeded("rows") }
    }

    /// A page, another format or a damaged workbook is a refusal, never a lost connection.
    private static func read(_ xlsx: Data, _ body: (AnpWorkbook) throws -> Void) throws {
        do {
            try body(AnpWorkbook(xlsx: xlsx))
        } catch let refusal as AnpSurveyRefusal {
            throw refusal
        } catch {
            throw AnpSurveyRefusal.unreadableFormat
        }
    }

    /// Imports the weekly summary. The first data row fixes the survey week and must
    /// match the catalog week the file was downloaded for.
    public static func importSummary(xlsx: Data, expectedWeek: AnpSurveyWeekRef) throws -> AnpSummaryImport {
        var week: AnpSurveyWeekRef?
        var mismatch = false
        var quarantined = 0
        var byKey: [String: AnpMunicipalityAverage] = [:]
        var order: [String] = []
        try readSummary(xlsx: xlsx) { row in
            switch summaryRow(row) {
            case .skipped:
                return true
            case .quarantined:
                quarantined += 1
                return true
            case .average(let rowWeek, let average):
                if week == nil {
                    week = rowWeek
                    if rowWeek != expectedWeek {
                        mismatch = true
                        return false
                    }
                }
                guard rowWeek == week else {
                    quarantined += 1
                    return true
                }
                let key = "\(average.state.rawValue)|\(average.normalizedMunicipality)|\(average.product.rawValue)"
                if byKey[key] == nil { order.append(key) }
                byKey[key] = average
                return true
            }
        }
        if mismatch { throw AnpXlsxError.weekMismatch }
        guard let importedWeek = week, !order.isEmpty else { throw AnpXlsxError.noDataRows }
        return AnpSummaryImport(
            week: importedWeek,
            averages: order.compactMap { byKey[$0] },
            quarantinedRows: quarantined
        )
    }

    /// Imports station prices of one state only (the downloaded scope).
    public static func importStations(xlsx: Data, scope: BrazilianState) throws -> AnpStationImport {
        var quarantined = 0
        var byKey: [String: AnpStationWeekPrice] = [:]
        var order: [String] = []
        try readStations(xlsx: xlsx) { row in
            switch stationRow(row, scope: scope) {
            case .outOfScope:
                return true
            case .quarantined:
                quarantined += 1
                return true
            case .price(let price):
                let key = "\(price.cnpj)|\(price.product.rawValue)"
                if byKey[key] == nil { order.append(key) }
                byKey[key] = price
                return true
            }
        }
        return AnpStationImport(stations: order.compactMap { byKey[$0] }, quarantinedRows: quarantined)
    }

    enum SummaryRowOutcome: Equatable {
        case skipped
        case quarantined
        case average(AnpSurveyWeekRef, AnpMunicipalityAverage)
    }

    static func summaryRow(_ row: AnpSurveyRow) -> SummaryRowOutcome {
        guard let label = row.text("product"), let start = row.day("first_day"), let end = row.day("last_day") else {
            return .skipped
        }
        guard let week = AnpSurveyWeekRef(startIso: start, endIso: end),
              let state = AnpTextNormalizer.state(anpLabel: row.text("state") ?? ""),
              let product = AnpTextNormalizer.fuelProduct(anpLabel: label) else {
            return .quarantined
        }
        let municipality = (row.text("city") ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !municipality.isEmpty else { return .quarantined }
        let unit = row.text("unit")?.trimmingCharacters(in: .whitespacesAndNewlines)
        let average = AnpMunicipalityAverage(
            state: state,
            municipality: municipality,
            product: product,
            stationCount: row.text("stations").flatMap { Int($0.trimmingCharacters(in: .whitespacesAndNewlines)) },
            unit: unit?.isEmpty == true ? nil : unit,
            averageMilli: AnpPriceRounding.milli(fromCell: row.text("average")),
            minimumMilli: AnpPriceRounding.milli(fromCell: row.text("minimum")),
            maximumMilli: AnpPriceRounding.milli(fromCell: row.text("maximum"))
        )
        return .average(week, average)
    }

    enum StationRowOutcome: Equatable {
        case outOfScope
        case quarantined
        case price(AnpStationWeekPrice)
    }

    static func stationRow(_ row: AnpSurveyRow, scope: BrazilianState) -> StationRowOutcome {
        guard let state = AnpTextNormalizer.state(anpLabel: row.text("state") ?? "") else { return .quarantined }
        guard state == scope else { return .outOfScope }
        guard let product = AnpTextNormalizer.fuelProduct(anpLabel: row.text("product") ?? ""),
              let price = AnpPriceRounding.milli(fromCell: row.text("price")) else {
            return .quarantined
        }
        let cnpj = AnpTextNormalizer.cnpjDigits(row.text("cnpj") ?? "")
        let municipality = (row.text("city") ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard cnpj != String(repeating: "0", count: 14), !municipality.isEmpty else { return .quarantined }
        return .price(AnpStationWeekPrice(
            cnpj: cnpj,
            tradeName: trimmedOrNil(row.text("trade_name")),
            legalName: trimmedOrNil(row.text("legal_name")),
            brand: trimmedOrNil(row.text("brand")),
            address: formatAddress(
                street: row.text("address"), number: row.text("number"), complement: row.text("complement"),
                neighborhood: row.text("district")
            ),
            municipality: municipality,
            state: state,
            product: product,
            priceMilli: price,
            collectedOnIso: row.day("collected_on")
        ))
    }

    /// Android `EntityDomainMapper.formatStationAddress`.
    static func formatAddress(street: String?, number: String?, complement: String?, neighborhood: String?) -> String {
        var parts = [(street ?? "").trimmingCharacters(in: .whitespacesAndNewlines)]
        if let number = trimmedOrNil(number) { parts.append("nº \(number)") }
        if let complement = trimmedOrNil(complement) { parts.append(complement) }
        if let neighborhood = trimmedOrNil(neighborhood) { parts.append(neighborhood) }
        return parts.filter { !$0.isEmpty }.joined(separator: ", ")
    }

    private static func trimmedOrNil(_ text: String?) -> String? {
        guard let value = text?.trimmingCharacters(in: .whitespacesAndNewlines), !value.isEmpty else { return nil }
        return value
    }
}
