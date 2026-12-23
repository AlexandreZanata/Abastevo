import Foundation

/// Station and charger pins of the map. Swift port of the rules of Android `MapOverlay.kt`, `MapDiscoveryViewModel.kt`
/// and `MapHost.kt`.

/// Which page of the city comes next while the map is open (Android `loadCityStations`).
public struct MapCityPages {
    public static let limit = 24
    private var read = Set<String>()

    public init() {}

    /// nil at the end of the city, for a cursor that comes back, and after the limit.
    public mutating func next(_ cursor: String?) -> String? {
        guard let cursor, !cursor.isEmpty, read.count < Self.limit, read.insert(cursor).inserted else { return nil }
        return cursor
    }
}

/// The circle around the middle of the map. It lives in memory only and is never logged or stored.
public struct MapSearchArea: Equatable, Sendable {
    public let latitude: Double
    public let longitude: Double
    public let radiusMeters: Int

    public init?(_ camera: MapTollCamera) {
        guard MapSearchPolicy.coordinate(latitude: camera.latitude, longitude: camera.longitude) != nil else { return nil }
        latitude = camera.latitude
        longitude = camera.longitude
        radiusMeters = Self.radius(zoom: camera.zoom)
    }

    /// Android `MapViewModel.radiusForZoom`.
    private static func radius(zoom: Int) -> Int {
        switch zoom {
        case 16...: return 2_000
        case 15: return 4_000
        case 14: return 7_000
        case 13: return 10_000
        default: return 15_000
        }
    }
}

/// A station or charger with a position good enough for a pin.
public struct MapPinMember: Equatable, Sendable {
    public enum Kind: String, Sendable { case station, charger }

    public let id: String
    public let kind: Kind
    public let latitude: Double
    public let longitude: Double

    public init(id: String, kind: Kind, latitude: Double, longitude: Double) {
        self.id = id
        self.kind = kind
        self.latitude = latitude
        self.longitude = longitude
    }

    /// A station and a charger may have the same number.
    public var key: String { "\(kind.rawValue)-\(id)" }

    /// Stations first, so a charger that comes into view never renames the pin of the station beside it.
    fileprivate static func comesFirst(_ lhs: Self, _ rhs: Self) -> Bool {
        lhs.kind == rhs.kind ? lhs.id < rhs.id : lhs.kind == .station
    }
}

/// Places that share one pin. It stands on the first of them and is named after it.
public struct MapPinGroup: Identifiable, Equatable, Sendable {
    public let members: [MapPinMember]
    private let first: MapPinMember

    fileprivate init(first: MapPinMember, others: [MapPinMember]) {
        self.first = first
        members = [first] + others
    }

    public var id: String { first.key }
    public var latitude: Double { first.latitude }
    public var longitude: Double { first.longitude }
    public var hasStation: Bool { first.kind == .station }

    public func holds(_ member: MapPinMember) -> Bool {
        members.contains { $0.key == member.key }
    }
}

public enum MapPinGroups {
    /// Android `prepareOverlay`. Tolls never go through here, so they never join a station.
    public static let joinMeters = 60.0
    /// Each pin is a view of its own, and a capital has more stations than a phone can move around smoothly.
    public static let maxDrawn = 400
    private static let metersPerDegree = 111_320.0

    private struct Cell: Hashable {
        let row: Int
        let column: Int
    }

    /// The same places give the same groups in the same order, whatever the order of the rows.
    public static func make(_ members: [MapPinMember]) -> [MapPinGroup] {
        var seen = Set<String>()
        let pins = members
            .filter { MapSearchPolicy.coordinate(latitude: $0.latitude, longitude: $0.longitude) != nil && seen.insert($0.key).inserted }
            .sorted(by: MapPinMember.comesFirst)
        guard !pins.isEmpty else { return [] }
        let middle = pins.map(\.latitude).reduce(0, +) / Double(pins.count)
        let height = joinMeters / metersPerDegree
        let width = joinMeters / (metersPerDegree * max(0.1, cos(middle * .pi / 180)))
        var cells: [Cell: [Int]] = [:]
        var groups: [(first: MapPinMember, others: [MapPinMember])] = []
        for pin in pins {
            let cell = Cell(row: Int((pin.latitude / height).rounded(.down)), column: Int((pin.longitude / width).rounded(.down)))
            var nearest: (index: Int, meters: Double)?
            for row in (cell.row - 1)...(cell.row + 1) {
                for column in (cell.column - 1)...(cell.column + 1) {
                    for index in cells[Cell(row: row, column: column)] ?? [] {
                        let meters = distance(pin, groups[index].first)
                        if meters <= joinMeters, meters < nearest?.meters ?? .infinity { nearest = (index, meters) }
                    }
                }
            }
            if let nearest {
                groups[nearest.index].others.append(pin)
            } else {
                cells[cell, default: []].append(groups.count)
                groups.append((pin, []))
            }
        }
        return groups.map { MapPinGroup(first: $0.first, others: $0.others) }
    }

    /// Every group, or the ones nearest to the middle of the map in a city with more than the limit.
    /// The chosen group always stays.
    public static func drawn(
        _ groups: [MapPinGroup], around middle: EvCoordinate?, keeping chosen: String?, limit: Int = maxDrawn
    ) -> [MapPinGroup] {
        guard groups.count > limit else { return groups }
        guard let middle = middle ?? groups.first.map({ EvCoordinate(latitude: $0.latitude, longitude: $0.longitude) }) else { return [] }
        let scale: Double = cos(middle.latitude * .pi / 180)
        let away = groups.map { group -> (id: String, distance: Double) in
            let north: Double = group.latitude - middle.latitude
            let east: Double = (group.longitude - middle.longitude) * scale
            return (id: group.id, distance: hypot(north, east))
        }
        let near = away.sorted { $0.distance == $1.distance ? $0.id < $1.id : $0.distance < $1.distance }
        let ids = Set(near.prefix(limit).map { $0.id })
        return groups.filter { ids.contains($0.id) || $0.id == chosen }
    }

    private static func distance(_ lhs: MapPinMember, _ rhs: MapPinMember) -> Double {
        ChargingRules.distanceMeters(
            EvCoordinate(latitude: lhs.latitude, longitude: lhs.longitude), EvCoordinate(latitude: rhs.latitude, longitude: rhs.longitude)
        )
    }
}

/// What a new selection of the map means. The map also drops its selection when the pin it knew gets another name.
public enum MapPinTap: Equatable, Sendable {
    case keep
    case close
    case open(MapPinMember)
    case list(MapPinGroup)
    /// The panel stays and its pin has this name now.
    case follow(String)

    /// `chosen` is the place whose panel is open.
    public static func answer(from old: String?, to new: String?, groups: [MapPinGroup], chosen: MapPinMember?) -> Self {
        guard let new else {
            guard let chosen else { return .close }
            guard let home = groups.first(where: { $0.holds(chosen) }) else { return .keep }
            return home.id == old ? .close : .follow(home.id)
        }
        guard let group = groups.first(where: { $0.id == new }) else { return .keep }
        if let chosen, group.holds(chosen) { return .keep }
        return group.members.count == 1 ? .open(group.members[0]) : .list(group)
    }
}

/// What the list of the map needs to know about a row (Android `overlayListItems`).
public struct MapListPlace: Equatable, Sendable {
    public let id: String
    public let title: String
    public let hasPosition: Bool

    public init(id: String, title: String, hasPosition: Bool) {
        self.id = id
        self.title = title
        self.hasPosition = hasPosition
    }

    /// By name, with the places that have no position at the end.
    public static func ordered<Row>(_ rows: [Row], by place: (Row) -> MapListPlace) -> [Row] {
        var seen = Set<String>()
        return rows
            .map { row -> (row: Row, place: MapListPlace, name: String) in
                let place = place(row)
                return (row, place, place.title.lowercased())
            }
            .filter { seen.insert($0.place.id).inserted }
            .sorted { lhs, rhs in
                if lhs.place.hasPosition != rhs.place.hasPosition { return lhs.place.hasPosition }
                return lhs.name == rhs.name ? lhs.place.id < rhs.place.id : lhs.name < rhs.name
            }
            .map(\.row)
    }
}

/// Why the map does not show the person's position yet (Android `MapHost.kt`).
public enum MapPositionNotice: Equatable, Sendable {
    public enum Access: Sendable { case undecided, denied, allowed }

    case denied
    case servicesOff
    case waiting
    /// The phone gave up. Android goes on waiting instead.
    case unavailable

    /// Android asks for the permission first. On iOS every app is refused while the location of the phone is off.
    public static func current(servicesOn: Bool, access: Access, isReading: Bool, hasFix: Bool) -> Self? {
        guard servicesOn else { return .servicesOff }
        switch access {
        case .undecided: return nil
        case .denied: return .denied
        case .allowed: return isReading ? .waiting : hasFix ? nil : .unavailable
        }
    }

    /// The person came back, maybe from the Settings app.
    public func returned(servicesOn: Bool, access: Access) -> Self? {
        self == .waiting ? self : Self.current(servicesOn: servicesOn, access: access, isReading: false, hasFix: true)
    }
}
