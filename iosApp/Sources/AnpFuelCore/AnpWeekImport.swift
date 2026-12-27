import Foundation

/// Imported ANP week rows. Swift port of Android `WeeklySummarySheetParser`,
/// `StationDetailSheetParser`, `SurveyFileReader` and `EntityDomainMapper` row mapping.
/// A row that is not certain is left out and counted, never guessed;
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
    /// Rows of the whole file that could be used: the size that the next file is compared with.
    public var rowsByFuel: [FuelProduct: Int] = [:]
}

public struct AnpStationImport: Equatable, Sendable {
    public let stations: [AnpStationWeekPrice]
    public let quarantinedRows: Int
    /// Rows of the whole file, with every state, that could be used.
    public var rowsByFuel: [FuelProduct: Int] = [:]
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

    /// The averages of the week that the file was downloaded for. The whole file is judged with the rows by fuel of the
    /// last `stored` week, and a file that cannot be trusted throws `AnpSurveyRefusal` (B-BR-APP-SURVEY-02 and 03).
    public static func importSummary(
        xlsx: Data, week: AnpSurveyWeekRef, stored: [FuelProduct: Int] = [:]
    ) throws -> AnpSummaryImport {
        var judged = AnpJudgedRows<AnpMunicipalityAverage>()
        try readSummary(xlsx: xlsx) { row in
            switch summaryRow(row, week: week) {
            case .leftOut(let doubt):
                judged.leaveOut(doubt)
            case .row(let average):
                judged.count(average.product)
                judged.keep(average, key: "\(average.state.rawValue)|\(average.normalizedMunicipality)|\(average.product.rawValue)")
            }
            return true
        }
        try judged.review(stored: stored)
        return AnpSummaryImport(
            week: week, averages: judged.rows, quarantinedRows: judged.leftOutCount, rowsByFuel: judged.rowsByFuel
        )
    }

    /// The station prices of one state. The whole file is judged, as in `importSummary`: the rows of the other states
    /// count too, but are not kept.
    public static func importStations(
        xlsx: Data, week: AnpSurveyWeekRef, scope: BrazilianState, stored: [FuelProduct: Int] = [:]
    ) throws -> AnpStationImport {
        var judged = AnpJudgedRows<AnpStationWeekPrice>()
        try readStations(xlsx: xlsx) { row in
            switch stationRow(row, week: week) {
            case .leftOut(let doubt):
                judged.leaveOut(doubt)
            case .row(let price):
                judged.count(price.product)
                if price.state == scope { judged.keep(price, key: "\(price.cnpj)|\(price.product.rawValue)") }
            }
            return true
        }
        try judged.review(stored: stored)
        return AnpStationImport(
            stations: judged.rows, quarantinedRows: judged.leftOutCount, rowsByFuel: judged.rowsByFuel
        )
    }

    private enum Reading<Row> {
        case leftOut(AnpSurveyFileReview.Doubt)
        case row(Row)
    }

    /// The needed price of a row, and the others that it may have.
    private struct Prices {
        let fuel: FuelProduct
        let needed: Decimal
        let others: [Decimal?]
    }

    private static func summaryRow(_ row: AnpSurveyRow, week: AnpSurveyWeekRef) -> Reading<AnpMunicipalityAverage> {
        let prices: Prices
        switch readPrices(.weeklySummary, row, needed: "average", others: ["minimum", "maximum"]) {
        case .leftOut(let doubt): return .leftOut(doubt)
        case .row(let read): prices = read
        }
        let minimum = prices.others[0], maximum = prices.others[1]
        if minimum.map({ $0 > prices.needed }) == true || maximum.map({ $0 < prices.needed }) == true {
            return .leftOut(.priceOrder)
        }
        guard let start = row.day("first_day"), let end = row.day("last_day") else { return .leftOut(.missingDate) }
        guard start == week.startIso, end == week.endIso else { return .leftOut(.outsideWeek) }
        return place(of: row) { state, city in
            AnpMunicipalityAverage(
                state: state, municipality: city, product: prices.fuel,
                stationCount: row.number("stations").map { NSDecimalNumber(decimal: $0).intValue },
                unit: trimmedOrNil(row.text("unit")), averageMilli: milli(prices.needed),
                minimumMilli: minimum.flatMap(milli), maximumMilli: maximum.flatMap(milli)
            )
        }
    }

    private static func stationRow(_ row: AnpSurveyRow, week: AnpSurveyWeekRef) -> Reading<AnpStationWeekPrice> {
        let prices: Prices
        switch readPrices(.stationDetail, row, needed: "price", others: []) {
        case .leftOut(let doubt): return .leftOut(doubt)
        case .row(let read): prices = read
        }
        guard let cnpj = AnpTextNormalizer.cnpj(row.text("cnpj") ?? "") else { return .leftOut(.unprovenCnpj) }
        guard let price = milli(prices.needed) else { return .leftOut(.missingPrice) }
        let day = row.day("collected_on")
        guard let day, week.contains(day) else {
            if AnpCalendar.monthFirstDay(row.text("collected_on")).map(week.contains) == true { return .leftOut(.dateOrder) }
            return .leftOut(day == nil ? .missingDate : .outsideWeek)
        }
        return place(of: row) { state, city in
            AnpStationWeekPrice(
                cnpj: cnpj,
                tradeName: trimmedOrNil(row.text("trade_name")),
                legalName: trimmedOrNil(row.text("legal_name")),
                brand: trimmedOrNil(row.text("brand")),
                address: formatAddress(
                    street: row.text("address"), number: row.text("number"), complement: row.text("complement"),
                    neighborhood: row.text("district")
                ),
                municipality: city, state: state, product: prices.fuel, priceMilli: price, collectedOnIso: day
            )
        }
    }

    /// The fuel and its prices, only in the unit of the fuel and inside the limits that are possible for it.
    private static func readPrices(
        _ kind: AnpPriceTableKind, _ row: AnpSurveyRow, needed: String, others: [String]
    ) -> Reading<Prices> {
        let label = row.text("product") ?? ""
        let fuel: FuelProduct
        switch AnpSurveyNames.fuel(kind, label: label) {
        case .ambiguous: return .leftOut(.ambiguousFuel)
        case .new: return .leftOut(trimmedOrNil(label) == nil ? .missingFuel : .newFuel)
        case .known(let known): fuel = known
        }
        guard let limits = AnpSurveyNames.limits(fuel), AnpSurveyNames.unit(row.text("unit") ?? "") == limits.unit else {
            return .leftOut(.unitMismatch)
        }
        guard let price = row.number(needed) else { return .leftOut(.missingPrice) }
        let rest = others.map(row.number)
        guard limits.possible.contains(price), rest.allSatisfy({ $0.map(limits.possible.contains) ?? true }) else {
            return .leftOut(.implausiblePrice)
        }
        return .row(Prices(fuel: fuel, needed: price, others: rest))
    }

    private static func place<Row>(of row: AnpSurveyRow, _ read: (BrazilianState, String) -> Row) -> Reading<Row> {
        guard let state = AnpTextNormalizer.state(anpLabel: row.text("state") ?? "") else { return .leftOut(.unknownState) }
        guard let city = trimmedOrNil(row.text("city")) else { return .leftOut(.missingCity) }
        return .row(read(state, city))
    }

    private static func milli(_ price: Decimal) -> Int64? { AnpPriceRounding.milli(fromCell: "\(price)") }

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
