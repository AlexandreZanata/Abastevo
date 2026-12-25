import Foundation

/// The latest published ANP survey for a fuel in a city (B-BR-NOTIF-11). Anyone can read it, without an account.
public struct RadarSurvey: Equatable, Sendable {
    public let week: AnpSurveyWeekRef
    /// Every station with a price. `stations` holds at most the 20 cheapest of them, the cheapest first.
    public let stationsWithPrice: Int64
    public let stations: [RadarStation]

    init(week: AnpSurveyWeekRef, stationsWithPrice: Int64, stations: [RadarStation]) {
        self.week = week
        self.stationsWithPrice = stationsWithPrice
        self.stations = stations
    }

    /// Without a week, the server answers for the latest one. Neither the limit nor the account is asked about.
    static func query(city: Municipality, fuel: FuelProduct) -> [URLQueryItem] {
        QualityWire.query([
            ("source", "ANP_WEEKLY"), ("fuel", fuel.wireCode), ("unit", fuel.unitWire), ("condition", "STANDARD"),
            ("geography", "MUNICIPALITY"), ("uf", city.state.rawValue), ("ibge_code", city.ibgeCode),
            ("metric", "OBSERVATION_PRICE"), ("group_by", "STATION"), ("sort", "ASC"), ("limit", "20"),
        ])
    }

    /// The answer names its survey. From there it passes the checks of a ranking that asked for that week.
    init(data: Data, city: Municipality, fuel: FuelProduct) throws {
        struct Answer: Decodable {
            struct Source: Decodable { let surveyWeekStart, surveyWeekEnd: String }
            let source: Source
        }
        let source = try AbastevoHttpClient.publicDecoder().decode(Answer.self, from: data).source
        guard let week = AnpSurveyWeekRef(startIso: source.surveyWeekStart, endIso: source.surveyWeekEnd) else {
            throw HttpClientError.invalidJson
        }
        let ranking = try ExploreRanking(data: data, query: ExploreRankQuery(cheapestIn: city, fuel: fuel, week: week), previous: nil)
        self.week = week
        stationsWithPrice = ranking.coverage.stationsWithPrice
        stations = try ranking.stations.map { row in
            guard let name = RadarStation.usableName(row.name) else { throw HttpClientError.invalidJson }
            return RadarStation(id: row.stationId, name: name, amountMilli: row.amountMilliBrl, seen: .collected(on: row.collectedOn))
        }
    }
}

public extension AbastevoHttpClient {
    func latestSurvey(of fuel: FuelProduct, in city: Municipality) async throws -> RadarSurvey {
        let data = try await publicRead(path: ExploreRanking.path, query: RadarSurvey.query(city: city, fuel: fuel))
        return try RadarSurvey(data: data, city: city, fuel: fuel)
    }
}
