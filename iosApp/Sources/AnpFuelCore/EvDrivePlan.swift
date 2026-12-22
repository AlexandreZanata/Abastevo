import Foundation

extension EvRoadLeg {
    /// All stretches must come from roads. A partial itinerary is not a distance estimate.
    static func join(_ roads: [EvRoadLeg]) -> EvRoadLeg {
        guard !roads.isEmpty else { return .unavailable(.noRoute) }
        var distance: Int64 = 0
        var duration: Int64? = 0
        var advisories = false
        var path: [EvRoutePoint] = []
        for road in roads {
            guard case let .ready(metres, seconds, warning, points) = road else { return road }
            guard metres > 0, metres <= EvEnergyModel.maxDistanceMetres - distance,
                  points.count >= 2, points.allSatisfy(EvChargingPlanRules.validPoint) else {
                return .unavailable(.noRoute)
            }
            if let seconds {
                guard seconds >= 0, seconds <= Int64.max - (duration ?? 0) else { return .unavailable(.noRoute) }
                duration = duration.map { $0 + seconds }
            } else {
                duration = nil
            }
            distance += metres
            advisories = advisories || warning
            if path.last?.key == points.first?.key {
                path.append(contentsOf: points.dropFirst())
            } else {
                path.append(contentsOf: points)
            }
        }
        return .ready(distanceMeters: distance, durationSeconds: duration, warnings: advisories, geometry: path)
    }
}

extension EvTripInput {
    /// Each required MapKit waypoint adds a provider call to the initial road.
    /// Keep Android's ordinary probe budget and absolute ceiling. Replacing the route is idempotent.
    public mutating func includePersonalWaypoints(_ points: [EvRoutePoint]) {
        waypoints = points
        maxRouteCalls = min(EvChargingPlanRules.maxRouteCalls, Self.defaultRouteCalls + points.count)
    }

    /// Project each personal waypoint once for this itinerary, before probing possible chargers.
    func waypointsAlong(_ geometry: [EvRoutePoint]) -> [(point: EvRoutePoint, metres: Int64)] {
        waypoints.map { waypoint in
            let position = EvCoordinate(latitude: waypoint.latitude, longitude: waypoint.longitude)
            let along = EvRouteGeometry.project(position, on: geometry)?.alongMetres ?? Int64.max
            return (waypoint, along)
        }
    }

    public func afterPrimaryFailure(in plan: EvTripPlan, at departure: Date) -> EvTripInput? {
        guard let stop = plan.stops.first, let main = plan.mainRoute,
              main.from == (initialPoint ?? origin), main.to == destination,
              !failures.contains(where: { $0.siteId == stop.candidate.siteId }) else { return nil }
        let site = stop.candidate
        let geometry = main.road.geometry
        let reached = EvRouteGeometry.project(site.point, on: geometry)?.alongMetres ?? 0
        var next = self
        next.origin = site.routePoint
        next.initialPoint = site.routePoint
        next.waypoints = waypointsAlong(geometry).filter { $0.metres > reached + 1 }.map(\.point)
        next.initialSocBp = stop.arrivalSocBp
        next.failures.append(EvFailure(scope: .site, siteId: site.siteId, equipmentId: site.equipmentId,
                                       connectorId: site.connectorId))
        next.departureAt = departure
        return next
    }
}
