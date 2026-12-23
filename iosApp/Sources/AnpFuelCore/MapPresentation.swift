import Foundation

/// Which places the map shows. With neither service chosen it shows both, as on Android.
public struct MapServiceChoice: Equatable, Sendable {
    public var fuel: Bool
    public var charging: Bool

    public init(fuel: Bool = true, charging: Bool = true) {
        self.fuel = fuel
        self.charging = charging
    }

    public var showsFuel: Bool { fuel || !charging }
    public var showsCharging: Bool { charging || !fuel }
}

/// Height of the station panel over the map (Android `StationPanel.kt`).
public enum MapPanelLayout {
    public static func limit(height: Double, expanded: Bool, compact: Bool, routable: Bool) -> Double {
        let preferred = height * (expanded ? 0.78 : compact ? 0.68 : 0.60)
        guard routable else { return preferred }
        // A full pin stays in view above the panel.
        return min(preferred, max(176, height - 96))
    }
}

/// The turn drawn beside the next instruction. MapKit gives only text, so it comes from the shape of the route.
public enum NavigationTurn: Equatable, Sendable {
    case left, right, uTurn, straight, arrive

    /// The angle between the end of one stretch and the start of the next.
    public static func between(_ previous: [EvRoutePoint], _ next: [EvRoutePoint]) -> Self? {
        guard let from = bearing(Array(previous.reversed())), let to = bearing(next) else { return nil }
        // The first bearing was read backwards, away from the corner.
        var angle = to - from - 180
        while angle <= -180 { angle += 360 }
        while angle > 180 { angle -= 360 }
        switch abs(angle) {
        case ..<25: return .straight
        case 160...: return .uTurn
        default: return angle < 0 ? .left : .right
        }
    }

    /// Compass direction from the first point to the next different one.
    private static func bearing(_ points: [EvRoutePoint]) -> Double? {
        guard let start = points.first,
              let end = points.first(where: { $0.latitude != start.latitude || $0.longitude != start.longitude }) else { return nil }
        let north = end.latitude - start.latitude
        let east = (end.longitude - start.longitude) * cos(start.latitude * .pi / 180)
        guard north.isFinite, east.isFinite else { return nil }
        return atan2(east, north) * 180 / .pi
    }
}

/// The points chosen in the route editor, before anything is calculated.
public struct RouteDraft: Equatable, Sendable {
    public enum Slot: CaseIterable, Sendable { case origin, destination, stop }

    /// nil starts from the current position.
    public var origin: EvRoutePoint?
    public private(set) var stops: [EvRoutePoint]
    public private(set) var destination: EvRoutePoint?
    /// Where the next chosen point goes.
    public var slot: Slot = .destination
    public let maximumStops: Int

    public init(
        origin: EvRoutePoint? = nil, stops: [EvRoutePoint] = [], destination: EvRoutePoint? = nil, maximumStops: Int = 100
    ) {
        self.origin = origin
        self.stops = Array(stops.prefix(maximumStops))
        self.destination = destination
        self.maximumStops = maximumStops
    }

    public var canAddStop: Bool { stops.count < maximumStops }

    public var canPreview: Bool {
        guard let destination else { return false }
        guard let origin else { return true }
        return origin.latitude != destination.latitude || origin.longitude != destination.longitude
    }

    public mutating func put(_ point: EvRoutePoint) {
        switch slot {
        case .origin: origin = point
        case .destination: destination = point
        case .stop: if canAddStop { stops.append(point) }
        }
    }

    public mutating func moveStop(_ index: Int, by offset: Int) {
        guard stops.indices.contains(index), stops.indices.contains(index + offset) else { return }
        stops.swapAt(index, index + offset)
    }

    public mutating func removeStop(_ index: Int) {
        if stops.indices.contains(index) { stops.remove(at: index) }
    }
}

/// The community price in the charger panel (Android `RealSheetPriceSource.lookupCommunity`).
public enum MapChargingPrice {
    private static let order: [ChargingReportCondition] = [.standard, .offPeak, .peak, .member]

    /// The server sends the newest first, so that order decides between equal conditions.
    public static func best(_ reports: [ChargingReport], connector: ChargingConnector?) -> ChargingReport? {
        let known = reports.filter {
            $0.priceMilliBrlPerKwh != nil && $0.connector != .unknown && (connector == nil || $0.connector == connector)
        }
        return order.lazy.compactMap { condition in known.first { $0.condition == condition } }.first
    }
}
