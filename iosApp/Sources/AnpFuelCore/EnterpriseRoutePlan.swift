import Foundation

/// One point of the company's route plan (Android `RouteWaypoint`). A text-only stop has no coordinates.
public struct EnterpriseRouteStop: Codable, Equatable, Sendable, Identifiable, CustomStringConvertible {
    public enum Source: String, Codable, Sendable {
        case organizationPlace = "ORGANIZATION_PLACE"
        case stationCatalog = "STATION_CATALOG"
        case offlineMapSearch = "OFFLINE_MAP_SEARCH"
        case coordinates = "COORDINATES"
        case textOnly = "TEXT_ONLY"
    }

    public let sequence: Int64
    public let label: String
    public let source: Source
    public let point: EvCoordinate?

    public var id: Int64 { sequence }
    public var description: String { "EnterpriseRouteStop(redacted)" }
}

/// What the company asked the route to avoid (BR-ROUTE-004).
public struct EnterpriseRouteOptions: Codable, Equatable, Sendable {
    public let avoidToll: Bool
    public let avoidMotorway: Bool
    public let avoidFerry: Bool
    public let avoidUnpaved: Bool
}

/// The open trip's route plan, read with the trip field (Android `TripFieldWire.plan`). The one that the driver follows is
/// kept in the protected copy of the company; a newer one stays in memory until it is accepted.
/// Zero postfix unwrap operators anywhere in this file.
public struct EnterpriseRoutePlan: Codable, Equatable, Sendable, CustomStringConvertible {
    public enum Owner: String, Codable, Sendable {
        case mission = "MISSION"
        case trip = "TRIP"
    }

    public static let maxStops = 102

    public let id: String
    public let revision: Int64
    public let ownerKind: Owner
    public let ownerId: String
    public let stops: [EnterpriseRouteStop]
    public let options: EnterpriseRouteOptions
    public let warnsHeavyVehicle: Bool

    public var description: String { "EnterpriseRoutePlan(redacted)" }

    init(_ plan: [String: Any], tripId: String) throws {
        guard Set(plan.keys) == [
            "id", "revision", "owner_kind", "owner_id", "waypoints", "avoid_toll", "avoid_motorway", "avoid_ferry",
            "avoid_unpaved", "heavy_asset_notice", "planned_distance_metres", "planned_distance_source", "updated_at",
        ],
            let id = plan["id"] as? String, EnterpriseValues.isId(id),
            let revision = EnterpriseTripFieldWire.counter(plan["revision"]), revision >= 1,
            let rawOwner = plan["owner_kind"] as? String, let ownerKind = Owner(rawValue: rawOwner),
            let owner = plan["owner_id"] as? String, EnterpriseValues.isId(owner), ownerKind == .mission || owner == tripId,
            let toll = Self.flag(plan["avoid_toll"]), let motorway = Self.flag(plan["avoid_motorway"]),
            let ferry = Self.flag(plan["avoid_ferry"]), let unpaved = Self.flag(plan["avoid_unpaved"]),
            let heavy = Self.flag(plan["heavy_asset_notice"]),
            let updated = plan["updated_at"] as? String,
            updated.range(of: #"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?(Z|[+-]\d{2}:\d{2})$"#, options: .regularExpression) != nil,
            let raw = plan["waypoints"] as? [[String: Any]], raw.count >= 2, raw.count <= Self.maxStops else {
            throw EnterpriseProtocolFailure.invalid
        }
        var stops: [EnterpriseRouteStop] = []
        for (index, item) in raw.enumerated() {
            let stop = try Self.stop(item)
            guard stop.sequence == Int64(index + 1),
                  stop.point == nil || !stops.contains(where: { $0.point == stop.point }) else {
                throw EnterpriseProtocolFailure.invalid
            }
            stops.append(stop)
        }
        self.id = id
        self.revision = revision
        self.ownerKind = ownerKind
        self.ownerId = owner
        self.stops = stops
        self.options = EnterpriseRouteOptions(avoidToll: toll, avoidMotorway: motorway, avoidFerry: ferry, avoidUnpaved: unpaved)
        self.warnsHeavyVehicle = heavy
    }

    private static func stop(_ item: [String: Any]) throws -> EnterpriseRouteStop {
        guard let sequence = EnterpriseTripFieldWire.counter(item["sequence"]), let rawLabel = item["label"] as? String,
              let label = cleanLabel(rawLabel), let rawSource = item["source"] as? String,
              let source = EnterpriseRouteStop.Source(rawValue: rawSource) else {
            throw EnterpriseProtocolFailure.invalid
        }
        let place = try text(item["place_id"])
        let station = try text(item["station_id"])
        guard place.map(EnterpriseValues.isId) ?? true, station.map(EnterpriseValues.isId) ?? true,
              source != .organizationPlace || place != nil, source != .stationCatalog || station != nil else {
            throw EnterpriseProtocolFailure.invalid
        }
        if source == .textOnly {
            return EnterpriseRouteStop(sequence: sequence, label: label, source: source, point: nil)
        }
        guard let latitude = EnterpriseTripFieldWire.counter(item["lat_e7"]), let longitude = EnterpriseTripFieldWire.counter(item["lon_e7"]),
              (-900_000_000...900_000_000).contains(latitude), (-1_800_000_000...1_800_000_000).contains(longitude) else {
            throw EnterpriseProtocolFailure.invalid
        }
        let point = EvCoordinate(latitude: Double(latitude) / 10_000_000, longitude: Double(longitude) / 10_000_000)
        return EnterpriseRouteStop(sequence: sequence, label: label, source: source, point: point)
    }

    /// Android `validateRouteText`: no control or text-direction characters, at most 160 code points.
    private static func cleanLabel(_ raw: String) -> String? {
        let hidden = raw.unicodeScalars.contains { scalar in
            scalar.properties.generalCategory == .control || (0x202A...0x202E).contains(scalar.value) || (0x2066...0x2069).contains(scalar.value)
        }
        let clean = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return hidden || clean.isEmpty || clean.unicodeScalars.count > 160 ? nil : clean
    }

    private static func text(_ value: Any?) throws -> String? {
        guard let value, !(value is NSNull) else { return nil }
        guard let text = value as? String else { throw EnterpriseProtocolFailure.invalid }
        return text
    }

    private static func flag(_ value: Any?) -> Bool? {
        guard let number = value as? NSNumber, CFGetTypeID(number) == CFBooleanGetTypeID() else { return nil }
        return number.boolValue
    }
}

/// The plan that an open trip follows, and the newer one that waits for its driver (BR-ROUTE-006, Android `RouteHandover`).
public struct EnterpriseRouteHandover: Equatable, Sendable, CustomStringConvertible {
    public let active: EnterpriseRoutePlan
    public let pending: EnterpriseRoutePlan?

    public var description: String { "EnterpriseRouteHandover(redacted)" }

    /// The logbook note that accepts exactly this revision, the same as on Android.
    public static func acknowledgement(_ plan: EnterpriseRoutePlan) -> String { "ROUTE/\(plan.id)/\(plan.revision)/ACK" }

    /// The revision that a logbook note accepted, or nil for what a driver wrote.
    public static func acknowledgedRevision(_ text: String) -> Int64? {
        let parts = text.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        guard parts.count == 4, parts[0] == "ROUTE", EnterpriseValues.isId(parts[1]), parts[3] == "ACK",
              let revision = Int64(parts[2]), revision >= 1, String(revision) == parts[2] else { return nil }
        return revision
    }
}

public extension EnterprisePartitionSnapshot {
    /// The plan kept for an open trip stays until its driver accepts the one the server sends now. Revisions of different
    /// plans are independent: a plan of the trip replaces the one of its own mission only through an accepted start.
    /// Without an answer of the server (`incoming` nil) the kept plan is the only one.
    func routeHandover(tripId: String, incoming: EnterpriseRoutePlan?) -> EnterpriseRouteHandover? {
        guard let trip = openTrip(id: tripId) else { return nil }
        guard let incoming else { return trip.routePlan.map { EnterpriseRouteHandover(active: $0, pending: nil) } }
        let start = queue.first { $0.id == trip.startOperationId }
        let isStarted = start == nil || start?.status == .accepted
        func replaces(_ mission: EnterpriseRoutePlan, _ own: EnterpriseRoutePlan) -> Bool {
            isStarted && mission.ownerKind == .mission && mission.ownerId == trip.missionId && own.ownerKind == .trip && own.ownerId == trip.id
        }
        func isSameOwner(_ left: EnterpriseRoutePlan, _ right: EnterpriseRoutePlan) -> Bool {
            left.ownerKind == right.ownerKind && left.ownerId == right.ownerId
        }
        guard let kept = trip.routePlan, isSameOwner(kept, incoming) || replaces(kept, incoming) || replaces(incoming, kept) else {
            return EnterpriseRouteHandover(active: incoming, pending: nil)
        }
        let isNewer = replaces(kept, incoming) || (isSameOwner(kept, incoming) && incoming.revision > kept.revision)
        guard isNewer else { return EnterpriseRouteHandover(active: kept, pending: nil) }
        let acknowledgement = EnterpriseRouteHandover.acknowledgement(incoming)
        let isAccepted = (trip.events ?? []).contains { event in
            event.type == .note && event.text == acknowledgement && queue.first { $0.id == event.operationId }?.status != .rejected
        }
        return isAccepted ? EnterpriseRouteHandover(active: incoming, pending: nil) : EnterpriseRouteHandover(active: kept, pending: incoming)
    }

    /// Keeps the plan that an open trip follows, across restarts and with the other data of this company. A closed trip keeps none.
    mutating func keepRoutePlan(_ plan: EnterpriseRoutePlan, tripId: String) {
        for index in trips.indices {
            if trips[index].id == tripId, trips[index].isOpen {
                trips[index].routePlan = plan
            } else if !trips[index].isOpen {
                trips[index].routePlan = nil
            }
        }
    }
}

/// Which destination of the member's own mission or trip the app's route may open (B-BR-EMP-532 and 533,
/// Android `TripNavigation`). It opens, records and sends nothing.
public enum EnterpriseTripDestination: Equatable, Sendable, CustomStringConvertible {
    public enum Missing: Sendable {
        case notOwn, noMission, missionNotInCopy, noPlan, companyUnit
    }

    /// The text the driver looks up and confirms before any route.
    case search(String)
    case missing(Missing)

    public var description: String { "EnterpriseTripDestination(redacted)" }

    public static func mission(_ id: String, in missions: [EnterpriseMissionRow]) -> EnterpriseTripDestination {
        guard let row = missions.first(where: { $0.id == id }) else { return .missing(.notOwn) }
        guard let item = row.item else { return .missing(.missionNotInCopy) }
        return destination(of: item)
    }

    public static func trip(_ id: String, trips: [EnterpriseTripRecord], missions: [EnterpriseMissionRow]) -> EnterpriseTripDestination {
        guard let trip = trips.first(where: { $0.id == id }) else { return .missing(.notOwn) }
        guard let mission = trip.missionId else { return .missing(.noMission) }
        guard let item = missions.first(where: { $0.id == mission })?.item else { return .missing(.missionNotInCopy) }
        return destination(of: item)
    }

    private static func destination(of item: EnterpriseMissionItem) -> EnterpriseTripDestination {
        guard let plan = item.plan else { return .missing(.noPlan) }
        guard let text = plan.destinationText else { return .missing(.companyUnit) }
        return .search(text)
    }
}
