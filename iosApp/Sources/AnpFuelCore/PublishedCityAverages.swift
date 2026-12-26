import Foundation

/// B-BR-APP-SURVEY-07: the averages of a city that the server works out from the station prices of ANP, for a week
/// whose own averages could not be used here (Android `RankingCityAverages`).
///
/// They come from the published price ranking, one request per fuel. A server without the week costs one request.
public enum PublishedCityAverages {
    public typealias Rank = @Sendable (ExploreRankQuery) async throws -> ExploreRanking

    /// Empty without a whole answer: the last good week is on the screen anyway.
    public static func read(week: AnpSurveyWeekRef, city: Municipality, rank: @escaping Rank) async -> [AnpMunicipalityAverage] {
        let fuels = AnpOfficialRules.productDisplayOrder
        guard let first = fuels.first else { return [] }
        do {
            var found = [first: average(try await rank(query(city, first, week)), of: city)]
            try await withThrowingTaskGroup(of: (FuelProduct, AnpMunicipalityAverage?).self) { group in
                for fuel in fuels.dropFirst() {
                    group.addTask {
                        do {
                            return (fuel, average(try await rank(query(city, fuel, week)), of: city))
                        } catch HttpClientError.invalidJson {
                            // The answer is of another week or city.
                            return (fuel, nil)
                        }
                    }
                }
                for try await (fuel, price) in group { found[fuel] = price }
            }
            return fuels.compactMap { found[$0] ?? nil }
        } catch {
            return []
        }
    }

    private static func query(_ city: Municipality, _ fuel: FuelProduct, _ week: AnpSurveyWeekRef) -> ExploreRankQuery {
        ExploreRankQuery(averageOf: city, fuel: fuel, week: week)
    }

    private static func average(_ ranking: ExploreRanking, of city: Municipality) -> AnpMunicipalityAverage? {
        guard ranking.areas.count == 1, let area = ranking.areas.first, let mean = area.meanMilliBrl else { return nil }
        var cents = mean / 10, rounded = Decimal()
        NSDecimalRound(&rounded, &cents, 0, .plain)
        return AnpMunicipalityAverage(
            state: city.state, municipality: city.name, product: ranking.query.fuel, stationCount: Int(area.observations),
            unit: nil, averageMilli: NSDecimalNumber(decimal: rounded).int64Value * 10, minimumMilli: area.minMilliBrl,
            maximumMilli: area.maxMilliBrl
        )
    }
}
