import Foundation

/// Pure official-data rules shared by the Explore card, history and alerts.
/// Swift port of Android `ActiveSurveyWeekRule`, `DefaultSurveyWeekRule`, `NewerSurveyWeekRule`,
/// `DataReadinessRule`, `SurveyWeekFreshnessRule`, `PriceHistoryAvailabilityRule`,
/// `PriceHistoryOrderingRule`, `PriceHistoryTrendChart` bar scaling,
/// `PreviousSurveyWeekRule`, `PriceDropDetectionRule` (cheapest-station mode)
/// and the seven-day periodic `SyncWorkScheduler` cadence.
/// Zero postfix unwrap operators anywhere in this file.

public enum AnpDataReadiness: String, Equatable, Sendable {
    case empty
    case partial
    case ready
    case stale
}

public enum AnpCityAvailability: String, Equatable, Sendable {
    case hasData
    case noDataThisWeek
    case neverInAnp
}

public struct AnpCityHistoryEntry: Equatable, Identifiable, Sendable {
    public let week: AnpSurveyWeekRef
    public let averageMilli: Int64?
    public let minimumMilli: Int64?
    public let maximumMilli: Int64?
    public let stationCount: Int?

    public var id: String { week.id }

    public init(week: AnpSurveyWeekRef, averageMilli: Int64?, minimumMilli: Int64?, maximumMilli: Int64?, stationCount: Int?) {
        self.week = week
        self.averageMilli = averageMilli
        self.minimumMilli = minimumMilli
        self.maximumMilli = maximumMilli
        self.stationCount = stationCount
    }
}

public enum AnpCityHistory: Equatable, Sendable {
    /// Fewer than two imported weeks for this city and fuel (UC-006).
    case insufficient(weeks: Int)
    /// Newest week first.
    case available([AnpCityHistoryEntry])
}

public struct AnpWeekRows: Sendable {
    public let week: AnpSurveyWeekRef
    public let averages: [AnpMunicipalityAverage]
    public let stations: [AnpStationWeekPrice]

    public init(week: AnpSurveyWeekRef, averages: [AnpMunicipalityAverage], stations: [AnpStationWeekPrice] = []) {
        self.week = week
        self.averages = averages
        self.stations = stations
    }
}

public struct AnpPriceDrop: Equatable, Sendable {
    public let alertKey: String
    public let product: FuelProduct
    public let weekId: String
    public let currentMilli: Int64
    public let previousMilli: Int64
}

/// B-BR-APP-SURVEY-05: a week after the averages on the screen, and why its averages are not the ones shown.
public struct NewerSurveyWeek: Equatable, Sendable {
    public enum Reason: Sendable {
        /// Its file could not be downloaded or used.
        case unreadable
        /// Only the station prices of the week are on the device.
        case onlyStations
    }

    public let week: AnpSurveyWeekRef
    public let reason: Reason
}

public enum AnpOfficialRules {
    /// Nil means the week has not been read. An empty set means it was read without a price for this state.
    public static func pricedCities(in state: BrazilianState, rows: [AnpMunicipalityAverage]?) -> Set<String>? {
        guard let rows else { return nil }
        return Set(rows.lazy.filter { $0.state == state && $0.averageMilli != nil }.map(\.normalizedMunicipality))
    }

    public static let staleThresholdDays = 8
    public static let minimumHistoryWeeks = 2
    public static let periodicCheckSeconds: Int64 = 24 * 60 * 60

    /// Android `FuelProduct` declaration order, used to list averages.
    public static let productDisplayOrder: [FuelProduct] = [
        .ethanol, .gasolineRegular, .gasolinePremium, .dieselS500, .dieselS10, .cng, .lpgP13, .gasolinePremiumGrade,
    ]

    /// The kept weeks that have averages; a week may have only its stations (B-BR-APP-SURVEY-04).
    public static func averageWeeks(_ manifests: [AnpWeekManifest]) -> [AnpSurveyWeekRef] {
        manifests.filter(\.hasAverages).map(\.week)
    }

    /// BR-006: the newest downloaded week with averages, by end date.
    public static func latestWeek(_ manifests: [AnpWeekManifest]) -> AnpSurveyWeekRef? {
        averageWeeks(manifests).max()
    }

    /// A specific week stays pinned even when it is the only local download.
    public static func followsLatest(_ mode: Bool?, selected: String, latest: AnpSurveyWeekRef?) -> Bool {
        selected.isEmpty || (mode ?? (selected == latest?.id))
    }

    /// BR-019: the chosen week while its averages are downloaded, otherwise the newest one that has them.
    public static func displayWeek(activeWeekId: String, manifests: [AnpWeekManifest]) -> AnpSurveyWeekRef? {
        averageWeeks(manifests).first { $0.id == activeWeekId } ?? latestWeek(manifests)
    }

    /// B-BR-APP-SURVEY-04: the week of the station prices. A chosen week stays, also without stations, while there is a
    /// newer one: the driver went back on purpose. The newest week gives way to the last one that has its stations.
    public static func stationWeek(activeWeekId: String, manifests: [AnpWeekManifest]) -> AnpSurveyWeekRef? {
        let newest = manifests.map(\.week).max()
        if let chosen = manifests.first(where: { $0.id == activeWeekId }), chosen.hasStationData || chosen.week != newest {
            return chosen.week
        }
        return manifests.filter(\.hasStationData).map(\.week).max() ?? displayWeek(activeWeekId: activeWeekId, manifests: manifests)
    }

    /// B-BR-APP-SURVEY-04: what an update brings, the newest week last: the newest averages and the newest stations. They
    /// are of two weeks while ANP has only one file of the newest one, and the older week gives only the other file
    /// (Android `PriceTableSyncPlanner.selectLatestTables`).
    public static func newestFiles(_ catalog: [AnpSurveyCatalogEntry], stations: Bool) -> [AnpSurveyCatalogEntry] {
        let averages = catalog.filter { $0.summaryUrl != nil }.max { $0.week < $1.week }
        let detail = stations ? catalog.filter { $0.stationUrl != nil }.max { $0.week < $1.week } : nil
        guard let averages, let detail, averages.week != detail.week else { return [averages ?? detail].compactMap { $0 } }
        let (older, newer) = averages.week < detail.week ? (averages, detail) : (detail, averages)
        let otherFile = AnpSurveyCatalogEntry(
            week: older.week, summaryUrl: older == averages ? older.summaryUrl : nil,
            stationUrl: older == averages ? nil : older.stationUrl,
            publishedOnIso: older.publishedOnIso, operationalNote: older.operationalNote
        )
        return [otherFile, newer]
    }

    /// The week that the map asks the server for. A chosen week without any file on the device gives way to the one of
    /// the averages: when a file cannot be used here, the server may not have the week either.
    public static func mapWeek(activeWeekId: String, manifests: [AnpWeekManifest]) -> AnpSurveyWeekRef? {
        manifests.first { $0.id == activeWeekId }?.week
            ?? displayWeek(activeWeekId: activeWeekId, manifests: manifests)
            ?? AnpSurveyWeekRef(id: activeWeekId)
    }

    /// B-BR-APP-SURVEY-05: what the driver is told while the last good week stays on the screen. Nothing is said when
    /// the driver went back to an older week, nor before the first week is kept.
    public static func newerWeek(
        activeWeekId: String, manifests: [AnpWeekManifest], refused: [AnpRefusedFile]
    ) -> NewerSurveyWeek? {
        guard let shown = latestWeek(manifests),
              displayWeek(activeWeekId: activeWeekId, manifests: manifests) == shown else { return nil }
        let unreadable = refused.filter { $0.kind == .weeklySummary }.map { NewerSurveyWeek(week: $0.week, reason: .unreadable) }
        let onlyStations = manifests.filter { !$0.hasAverages }.map { NewerSurveyWeek(week: $0.week, reason: .onlyStations) }
        let neverArrived = AnpSurveyWeekRef(id: activeWeekId).map { [NewerSurveyWeek(week: $0, reason: .unreadable)] } ?? []
        // For one week the first reason counts.
        return (unreadable + onlyStations + neverArrived)
            .filter { $0.week.endIso > shown.endIso }
            .reduce(nil) { newest, week in newest.map { $0.week.endIso >= week.week.endIso } == true ? newest : week }
    }

    /// Data older than eight days after the survey end is stale.
    public static func isStale(weekEndIso: String, todayIso: String) -> Bool {
        guard let days = AnpCalendar.daysBetween(weekEndIso, todayIso) else { return false }
        return days >= staleThresholdDays
    }

    /// Readiness of the newest week with averages. Station detail counts only for the selected state.
    public static func readiness(manifests: [AnpWeekManifest], scope: BrazilianState?, todayIso: String) -> AnpDataReadiness {
        guard let latest = manifests.filter(\.hasAverages).max(by: { $0.week < $1.week }) else { return .empty }
        if !latest.hasStationData || (scope != nil && latest.stationScope != scope) { return .partial }
        if isStale(weekEndIso: latest.week.endIso, todayIso: todayIso) { return .stale }
        return .ready
    }

    public static func productOrder(_ product: FuelProduct) -> Int {
        productDisplayOrder.firstIndex(of: product) ?? productDisplayOrder.count
    }

    /// UC-005: one city's averages for a week, in product order.
    public static func cityAverages(_ averages: [AnpMunicipalityAverage], city: Municipality) -> [AnpMunicipalityAverage] {
        averages.filter { $0.matches(city) }.sorted { productOrder($0.product) < productOrder($1.product) }
    }

    public static func availability(
        displayWeek: AnpWeekRows,
        otherWeeks: [AnpWeekRows],
        city: Municipality
    ) -> AnpCityAvailability {
        if !cityAverages(displayWeek.averages, city: city).isEmpty { return .hasData }
        let seen = otherWeeks.contains { !cityAverages($0.averages, city: city).isEmpty }
        return seen ? .noDataThisWeek : .neverInAnp
    }

    /// UC-006 / BR-003: city history for one fuel, newest survey first.
    public static func history(weeks: [AnpWeekRows], city: Municipality, product: FuelProduct) -> AnpCityHistory {
        var entries: [AnpCityHistoryEntry] = []
        var seen = Set<String>()
        for rows in weeks {
            guard !seen.contains(rows.week.id),
                  let row = cityAverages(rows.averages, city: city).first(where: { $0.product == product }) else { continue }
            seen.insert(rows.week.id)
            entries.append(AnpCityHistoryEntry(
                week: rows.week,
                averageMilli: row.averageMilli,
                minimumMilli: row.minimumMilli,
                maximumMilli: row.maximumMilli,
                stationCount: row.stationCount
            ))
        }
        guard entries.count >= minimumHistoryWeeks else { return .insufficient(weeks: entries.count) }
        return .available(entries.sorted { $0.week.startIso > $1.week.startIso })
    }

    /// Android `PriceHistoryTrendChart`: 0.15 + 0.85 x (value - min) / range,
    /// with the range rounded half-up to four decimals and one real when flat.
    public static func trendBarFractions(_ values: [Int64]) -> [Double] {
        guard let minimum = values.min(), let maximum = values.max() else { return [] }
        let range = maximum > minimum ? maximum - minimum : 1_000
        return values.map { value in
            let scaled = (value - minimum) * 10_000
            let normalized = Double((scaled * 2 + range) / (range * 2)) / 10_000.0
            return 0.15 + min(1.0, max(0.0, normalized)) * 0.85
        }
    }

    /// Android `PreviousSurveyWeekRule`.
    public static func previousWeek(current: AnpSurveyWeekRef, weeks: [AnpSurveyWeekRef]) -> AnpSurveyWeekRef? {
        let ordered = Array(Set(weeks)).sorted(by: >)
        if let index = ordered.firstIndex(of: current), index + 1 < ordered.count {
            return ordered[index + 1]
        }
        return ordered.filter { $0.endIso < current.startIso }.max()
    }

    /// BR-025 cheapest-station price: the cheapest station of the city, else the city minimum.
    public static func comparisonPrice(rows: AnpWeekRows, city: Municipality, product: FuelProduct) -> Int64? {
        let cheapest = rows.stations
            .filter { $0.product == product && $0.matches(city) }
            .map(\.priceMilli)
            .min()
        if let cheapest { return cheapest }
        return cityAverages(rows.averages, city: city).first { $0.product == product }?.minimumMilli
    }

    public static func shouldNotify(current: Int64?, previous: Int64?) -> Bool {
        guard let current, let previous else { return false }
        return current < previous
    }

    public static func alertKey(_ product: FuelProduct) -> String {
        "price-drop:\(product.rawValue)"
    }

    /// UC-014: drops for the enabled fuels, once per alert and survey week.
    public static func priceDrops(
        products: [FuelProduct],
        city: Municipality,
        current: AnpWeekRows,
        previous: AnpWeekRows?,
        notifiedWeekByAlert: [String: String]
    ) -> [AnpPriceDrop] {
        guard let previous else { return [] }
        var drops: [AnpPriceDrop] = []
        for product in products {
            let key = alertKey(product)
            guard notifiedWeekByAlert[key] != current.week.id else { continue }
            let currentPrice = comparisonPrice(rows: current, city: city, product: product)
            let previousPrice = comparisonPrice(rows: previous, city: city, product: product)
            guard shouldNotify(current: currentPrice, previous: previousPrice),
                  let currentMilli = currentPrice, let previousMilli = previousPrice else { continue }
            drops.append(AnpPriceDrop(
                alertKey: key, product: product, weekId: current.week.id,
                currentMilli: currentMilli, previousMilli: previousMilli
            ))
        }
        return drops
    }

    /// Check the weekly publication once per day, including first use and clock rollback.
    public static func shouldRunAutomaticCheck(lastCheckEpochSeconds: Int64?, nowEpochSeconds: Int64) -> Bool {
        guard let last = lastCheckEpochSeconds else { return true }
        let delta = nowEpochSeconds.subtractingReportingOverflow(last)
        return nowEpochSeconds < last || delta.overflow || delta.partialValue >= periodicCheckSeconds
    }

    /// Downloaded station rows as dated official prices (collection date falls back to the week start).
    public static func officialPrices(_ rows: [AnpStationWeekPrice], week: AnpSurveyWeekRef) -> [OfficialStationPrice] {
        rows.map { row in
            OfficialStationPrice(
                product: row.product,
                amountMilli: row.priceMilli,
                collectedOn: row.collectedOnIso ?? week.startIso,
                surveyStart: week.startIso,
                surveyEnd: week.endIso
            )
        }
    }

    /// Official station prices for a directory station from a downloaded week, matched by CNPJ.
    public static func stationPrices(rows: AnpWeekRows, cnpj: String) -> [AnpStationWeekPrice] {
        guard let station = AnpTextNormalizer.cnpj(cnpj) else { return [] }
        return rows.stations
            .filter { $0.cnpj == station }
            .sorted { productOrder($0.product) < productOrder($1.product) }
    }
}
