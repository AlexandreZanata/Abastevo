import Foundation

/// Which fixes a trip recording keeps (Android `TrackRecordingPolicy`, B-BR-MAP25-05).
public enum SavedTrackPolicy {
    /// A parked phone must not fill the point limit.
    public static let minimumStepMeters = 10.0

    /// The admitted fix already has good accuracy and a recent time.
    public static func point(
        from fix: NavigationGuidanceFix, altitudeMeters: Double?, previous: SavedMapTripPoint?
    ) -> SavedMapTripPoint? {
        guard let position = try? SavedGeoPoint(latitude: fix.point.latitude, longitude: fix.point.longitude) else { return nil }
        if let last = previous?.point,
           EvRouteGeometry.distanceMeters(last.latitude, last.longitude, position.latitude, position.longitude) < minimumStepMeters {
            return nil
        }
        let height = altitudeMeters.flatMap { metres -> Int? in
            guard metres.isFinite, (-10_000...100_000).contains(metres) else { return nil }
            return Int((metres * 100).rounded(.towardZero))
        }
        return try? SavedMapTripPoint(point: position, elevationCm: height,
                                      timeMillis: Int64(fix.timestamp.timeIntervalSince1970 * 1_000))
    }
}

/// A trip being recorded: one heading line and one line for each kept point, so a new point only adds to the file.
public struct SavedTrackRecording: Equatable, Sendable {
    public let id: String
    public let name: String
    public let startedAtMillis: Int64
    public let points: [SavedMapTripPoint]

    private struct Heading: Codable {
        let id: String
        let name: String
        let startedAtMillis: Int64
    }

    init(id: String, name: String, startedAtMillis: Int64, points: [SavedMapTripPoint]) {
        self.id = id
        self.name = name
        self.startedAtMillis = startedAtMillis
        self.points = points
    }

    /// A line cut short by a closed app or a full disk is left out; the points before it stay.
    init(file: Data) throws {
        let lines = file.split(separator: 10)
        guard let first = lines.first else { throw SavedMapError.localStorage }
        let heading = try JSONDecoder().decode(Heading.self, from: Data(first))
        self.init(id: heading.id, name: heading.name, startedAtMillis: heading.startedAtMillis,
                  points: lines.dropFirst().prefix(SavedMapBounds.trackPoints).compactMap { Self.point(Data($0)) })
    }

    func header() throws -> Data {
        try JSONEncoder().encode(Heading(id: id, name: name, startedAtMillis: startedAtMillis)) + Data([10])
    }

    static func line(_ point: SavedMapTripPoint) -> Data {
        let values = [String(point.point.latitudeMicro), String(point.point.longitudeMicro),
                      point.elevationCm.map { String($0) } ?? "", point.timeMillis.map { String($0) } ?? ""]
        return Data((values.joined(separator: ",") + ";\n").utf8)
    }

    private static func point(_ line: Data) -> SavedMapTripPoint? {
        let text = String(decoding: line, as: UTF8.self)
        guard text.hasSuffix(";") else { return nil }
        let values = text.dropLast().split(separator: ",", omittingEmptySubsequences: false).map { String($0) }
        guard values.count == 4, let latitude = Int64(values[0]), let longitude = Int64(values[1]),
              values[2].isEmpty || Int(values[2]) != nil, values[3].isEmpty || Int64(values[3]) != nil,
              let position = try? SavedGeoPoint(latitudeMicro: latitude, longitudeMicro: longitude) else { return nil }
        return try? SavedMapTripPoint(point: position, elevationCm: Int(values[2]), timeMillis: Int64(values[3]))
    }
}
