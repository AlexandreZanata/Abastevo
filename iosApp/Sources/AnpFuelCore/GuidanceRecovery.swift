import Foundation

/// The personal plan that may be offered after process death. No sampled origin or route geometry belongs here.
public struct GuidanceRecovery: Equatable, Sendable {
    public let manualOrigin: EvRoutePoint?
    public let stops: [EvRoutePoint]
    public let destination: EvRoutePoint
    public let avoidsTolls: Bool
    public let avoidsMotorways: Bool
    public let approximateEntrance: Bool
    public let unsupportedRoads: Bool

    public init?(
        manualOrigin: EvRoutePoint?, stops: [EvRoutePoint], destination: EvRoutePoint,
        avoidsTolls: Bool, avoidsMotorways: Bool, approximateEntrance: Bool,
        unsupportedRoads: Bool, company: Bool
    ) {
        guard !company, stops.count <= SavedMapBounds.routePoints - 2,
              !destination.label.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              destination.latitude != 0 || destination.longitude != 0 else { return nil }
        let points = [manualOrigin].compactMap { $0 } + stops + [destination]
        guard points.allSatisfy({ abs($0.latitude) <= 90 && abs($0.longitude) <= 180 && $0.label.utf16.count <= 512 }),
              Set(points.map { [$0.latitude, $0.longitude] }).count == points.count else { return nil }
        self.manualOrigin = manualOrigin
        self.stops = stops
        self.destination = destination
        self.avoidsTolls = avoidsTolls
        self.avoidsMotorways = avoidsMotorways
        self.approximateEntrance = approximateEntrance
        self.unsupportedRoads = unsupportedRoads
    }

    /// A fix can move backwards. A retired leg must never reappear in a recovery file.
    public func remaining(_ pending: [EvRoutePoint], rerouted: Bool) throws -> Self {
        guard stops.suffix(pending.count).elementsEqual(pending),
              let result = Self(
                manualOrigin: rerouted || pending != stops ? nil : manualOrigin,
                stops: pending, destination: destination, avoidsTolls: avoidsTolls,
                avoidsMotorways: avoidsMotorways, approximateEntrance: approximateEntrance,
                unsupportedRoads: unsupportedRoads, company: false
              ) else { throw SavedMapError.invalidRecord }
        return result
    }

    // Keep the wire types private. Every read goes through the same bounds and point checks as a new request.
    private struct Point: Codable {
        let latitude: Double
        let longitude: Double
        let label: String

        init(_ point: EvRoutePoint) {
            latitude = point.latitude
            longitude = point.longitude
            label = point.label
        }

        var routePoint: EvRoutePoint { EvRoutePoint(latitude: latitude, longitude: longitude, label: label) }
    }

    private struct File: Codable {
        let scopeKey: String
        let version: Int
        let manualOrigin: Point?
        let stops: [Point]
        let destination: Point
        let avoidsTolls: Bool
        let avoidsMotorways: Bool
        let approximateEntrance: Bool
        let unsupportedRoads: Bool
    }

    static let maximumBytes = 384 * 1024

    func encoded(scopeKey: String) throws -> Data {
        try JSONEncoder().encode(File(
            scopeKey: scopeKey, version: 1, manualOrigin: manualOrigin.map(Point.init),
            stops: stops.map(Point.init), destination: Point(destination),
            avoidsTolls: avoidsTolls, avoidsMotorways: avoidsMotorways,
            approximateEntrance: approximateEntrance, unsupportedRoads: unsupportedRoads
        ))
    }

    static func decode(_ bytes: Data, scopeKey: String) throws -> Self {
        guard bytes.count <= maximumBytes else { throw SavedMapError.fileTooLarge }
        let file = try JSONDecoder().decode(File.self, from: bytes)
        guard file.version == 1, file.scopeKey == scopeKey,
              let request = Self(
                manualOrigin: file.manualOrigin?.routePoint, stops: file.stops.map(\.routePoint),
                destination: file.destination.routePoint, avoidsTolls: file.avoidsTolls,
                avoidsMotorways: file.avoidsMotorways, approximateEntrance: file.approximateEntrance,
                unsupportedRoads: file.unsupportedRoads, company: false
              ) else { throw SavedMapError.invalidRecord }
        return request
    }
}
