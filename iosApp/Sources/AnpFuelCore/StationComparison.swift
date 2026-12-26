import Foundation

public enum StationComparisonState: Equatable, Sendable {
    case loading, unavailable, unsurveyed
    case insufficient(String), premium(String), available(StationComparison)

    // History can rule out an analysis. Only the signed answer can confirm it.
    static func preview(_ weeks: [String], asOf today: String) -> Self {
        let dates = Set(weeks).filter { (0..<364).contains(AnpCalendar.daysBetween($0, today) ?? -1) }
        guard let latest = dates.max() else { return .unsurveyed }
        let possible = StationComparison.samples.contains { window, needed in
            dates.filter { (AnpCalendar.daysBetween($0, today) ?? 364) < 7 * window }.count >= needed
        }
        return possible ? .premium(latest) : .insufficient(latest)
    }
}

public struct StationComparison: Equatable, Sendable {
    static let samples = [(4, 2), (12, 6), (52, 13)]

    public struct Period: Equatable, Sendable {
        public let weeks: Int
        public let deviation, change: Int64?
    }

    public let day: String
    public let station: Int64
    public let week: AnpSurveyWeekRef
    public let municipality: String
    public let observations: Int
    public let mean: Int64?
    public let periods: [Period]
    public private(set) var range: ClosedRange<Int64>?

    public func offset(of price: Int64) -> Double? {
        guard let range, range.contains(price) else { return nil }
        if range.lowerBound == range.upperBound { return 0.5 }
        return Double(price - range.lowerBound) / Double(range.upperBound - range.lowerBound)
    }

    private enum Sample: String, Decodable {
        case available = "AVAILABLE", insufficient = "INSUFFICIENT_SAMPLE"
    }

    private struct Reply: Decodable {
        let source, currency: String
        let stations: [Station]
        struct Station: Decodable {
            let stationId: String
            let fuels: [Row]
        }
        struct Row: Decodable {
            let fuelProduct, unit, lastSurveyWeekStart, surveyWeekStart, surveyWeekEnd: String
            let lastAmountMilliBrl: Int64
            let windows: [Window]
            let city: City
        }
        struct Window: Decodable {
            let weeks, observedWeeks: Int
            let sample: Sample
            let deviationMilliBrl: Int64?
        }
        struct City: Decodable {
            let municipalityCode: String
            let stations: Int
            let sample: Sample
            let meanMilliBrl: Int64?
            let trend: [Trend]
        }
        struct Trend: Decodable {
            let weeks: Int
            let sample: Sample
            let changeMilliBrl: Int64?
        }
    }

    static func decode(_ data: Data, stationId: String, fuel: FuelProduct) throws -> Self? {
        let answer = try AbastevoHttpClient.publicDecoder().decode(Reply.self, from: data)
        guard answer.source == "ANP", answer.currency == "BRL",
              answer.stations.count == 1, let station = answer.stations.first, station.stationId == stationId
        else { throw HttpClientError.invalidJson }
        let fuels = station.fuels.filter { $0.fuelProduct == fuel.wireCode }
        guard let row = fuels.first else { return nil }
        let city = row.city
        let mean = city.sample == .available ? city.meanMilliBrl : nil
        guard fuels.count == 1, row.unit == fuel.unitWire, row.lastAmountMilliBrl > 0,
              let week = AnpSurveyWeekRef(startIso: row.surveyWeekStart, endIso: row.surveyWeekEnd),
              AnpCalendar.daysBetween(week.startIso, week.endIso) == 6,
              AnpCalendar.parseIsoDay(row.lastSurveyWeekStart) != nil, row.lastSurveyWeekStart <= week.startIso,
              city.sample == .insufficient || (city.stations >= 5 && (mean ?? 0) > 0)
        else { throw HttpClientError.invalidJson }
        let periods = try samples.map { weeks, needed -> Period in
            let windows = row.windows.filter { $0.weeks == weeks }
            let trends = city.trend.filter { $0.weeks == weeks }
            guard windows.count == 1, let window = windows.first, trends.count == 1, let trend = trends.first,
                  window.sample == .insufficient || ((needed...weeks).contains(window.observedWeeks) && window.deviationMilliBrl != nil),
                  trend.sample == .insufficient || (mean != nil && trend.changeMilliBrl != nil)
            else { throw HttpClientError.invalidJson }
            return Period(weeks: weeks, deviation: window.sample == .available ? window.deviationMilliBrl : nil,
                          change: trend.sample == .available ? trend.changeMilliBrl : nil)
        }
        return Self(day: row.lastSurveyWeekStart, station: row.lastAmountMilliBrl, week: week, municipality: city.municipalityCode,
                    observations: city.stations, mean: mean, periods: periods)
    }

    func withBounds(client: AbastevoHttpClient, fuel: FuelProduct, catalog: MunicipalityCatalog) async -> Self {
        guard let mean, let city = catalog.municipality(code: municipality) else { return self }
        var draft = ExploreRankDraft(fuel: fuel, metric: .municipality, ascending: true)
        draft.state = city.state
        draft.city = city
        guard let query = ExploreRankQuery(draft, week: week, catalog: catalog),
              let ranking = try? await client.explorePrices(query), ranking.areas.count == 1,
              let area = ranking.areas.first, area.observations == observations, let average = area.meanMilliBrl,
              average >= Decimal(mean) - 0.5, average < Decimal(mean) + 0.5 else { return self }
        let bounds = area.minMilliBrl...area.maxMilliBrl
        guard bounds.contains(mean), day != week.startIso || bounds.contains(station) else { return self }
        var result = self
        result.range = bounds
        return result
    }
}

public extension CommunityWriteClient {
    func stationComparison(stationId: String, fuel: FuelProduct, scope: AccountDataExportScope?,
                           client: AbastevoHttpClient, catalog: MunicipalityCatalog) async throws -> StationComparisonState {
        guard CommunityWire.isUuid(stationId) else { throw HttpClientError.invalidRequest }
        if let scope {
            guard transport.origin == scope.origin else { throw HttpClientError.invalidRequest }
            do {
                let response = try await ownerPost(path: "/v1/prices/comparison", expectedScope: scope.ownerScope,
                                                   requiresDeviceProof: true, requiresSameSessionFamily: true) { session in
                    guard scope.sessionFamilyId == session.familyId else { return nil }
                    let body: [String: Any] = ["family_id": session.familyId, "access_token": session.accessToken, "station_ids": [stationId]]
                    return try? JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
                }
                guard response.status == 200 else { throw HttpClientError.unavailable }
                guard let report = try StationComparison.decode(response.body, stationId: stationId, fuel: fuel) else { return .unsurveyed }
                if report.mean == nil && report.periods.allSatisfy({ $0.deviation == nil }) { return .insufficient(report.day) }
                return .available(await report.withBounds(client: client, fuel: fuel, catalog: catalog))
            } catch SignedTransportError.refused(status: 403, code: "official.capability-required", _) {
                // A denial says nothing about whether this fuel is surveyed.
            }
        }
        let history = try await client.fetchOfficialPriceHistory(stationId: stationId, fuel: fuel, limit: 100)
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "America/Sao_Paulo") ?? .current
        return .preview(history.map { $0.surveyWeek.startIso }, asOf: AnpCalendar.localTodayIso(calendar: calendar))
    }
}
