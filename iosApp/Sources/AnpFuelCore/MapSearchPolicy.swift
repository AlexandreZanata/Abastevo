import Foundation

public enum MapSearchPolicy {
    public static let directoryPageSize = 50

    public enum Outcome: Equatable, Sendable { case empty, route, choose }

    /// Android opens the route of the only match. A match without a position, or more than one, needs a choice.
    /// `matches` says whether each station or charger can be routed; `places` counts the other addresses.
    public static func outcome(matches: [Bool], places: Int) -> Outcome {
        if matches == [true] { return .route }
        return matches.isEmpty && places == 0 ? .empty : .choose
    }

    /// A trip's destination names its own city, so it is searched without one.
    public static func appleQuery(_ query: String, in municipality: Municipality?) -> String? {
        let clean = StationDossierCodec.normalizedSearch(query)
        guard !clean.isEmpty else { return nil }
        guard let municipality else { return "\(clean), Brasil" }
        // Only the manually selected public municipality is sent with the search text.
        return "\(clean), \(municipality.displayTitle), Brasil"
    }

    public static func pin(for station: StationRecord) -> EvCoordinate? {
        guard station.pinTier.allowsMapPin else { return nil }
        return coordinate(latitude: station.latitude, longitude: station.longitude)
    }

    public static func coordinate(latitude: Double, longitude: Double) -> EvCoordinate? {
        guard (-90...90).contains(latitude), (-180...180).contains(longitude) else { return nil }
        return EvCoordinate(latitude: latitude, longitude: longitude)
    }

    /// Android searches the whole catalog of the device. The chosen city only comes first.
    public static func chargingMatches(
        _ places: [ChargingPlace], query: String, municipality: Municipality?, filter: ChargingFilter
    ) -> [ChargingPlace] {
        let clean = StationDossierCodec.normalizedSearch(query)
        guard !clean.isEmpty else { return [] }
        var activeFilters = filter
        activeFilters.query = clean
        let matches = places.filter { ChargingRules.matches($0, filter: activeFilters) }
        guard let municipality else { return Array(matches.prefix(directoryPageSize)) }
        let local = matches.filter { ChargingRules.isInCity($0, city: municipality) }
        let others = matches.lazy.filter { !ChargingRules.isInCity($0, city: municipality) }
        return Array((local + others.prefix(max(0, directoryPageSize - local.count))).prefix(directoryPageSize))
    }
}
