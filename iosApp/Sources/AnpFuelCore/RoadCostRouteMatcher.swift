import Foundation

/// Tolls of a route, found on the device (B-BR-ROAD-03). Swift port of Android `TollRouteMatcher.kt` and
/// `FindRouteTollsUseCase.kt`. Zero postfix unwrap operators anywhere in this file.

/// One pass through `toll`, `alongMeters` after the start of the route.
public struct TollPass: Equatable, Sendable {
    public let toll: Toll
    public let alongMeters: Int64
}

/// The charging points are indexed once in a grid, so a match costs one lookup per route segment instead of
/// one scan of the catalog.
public final class TollRouteMatcher: Sendable {
    private struct IndexedPoint: Sendable {
        let number: Int
        let toll: Int
        let point: TollPoint
    }

    /// Closest approach of the route to one point, within one pass.
    private struct Approach {
        let along: Double
        let offset: Double
        let aligned: Bool
    }

    private struct Segment {
        let aLat: Double
        let aLon: Double
        let bLat: Double
        let bLon: Double
        let start: Double
        let length: Double
    }

    private static let reachMeters = 60.0
    private static let maxBearingDifference = 60.0
    private static let fullTurn = 360.0
    /// Joints of the polyline this close to the nearest point count as the same place.
    private static let samePlaceMeters = 5.0
    /// Coming back to one point after this much road is another approach, with its own bearing.
    private static let sameApproachMeters = 1_000.0
    /// Points of one toll are up to 2.5 km apart (B-BR-ROAD-01); further than this is another pass.
    private static let samePassMeters = 3_000.0
    private static let cellDegrees = 0.02
    private static let pieceMeters = 2_000.0
    private static let metersPerDegree = 111_195.0
    private static let minCosine = 0.05

    private let tolls: [Toll]
    private let grid: [Int64: [IndexedPoint]]

    public init(tolls: [Toll]) {
        var cells: [Int64: [IndexedPoint]] = [:]
        var number = 0
        for (index, toll) in tolls.enumerated() {
            for point in toll.points {
                let key = Self.cell(Self.row(point.latitude), Self.row(point.longitude))
                cells[key, default: []].append(IndexedPoint(number: number, toll: index, point: point))
                number += 1
            }
        }
        self.tolls = tolls
        self.grid = cells
    }

    /// Passes in travel order. The return leg is `match(route.reversed())`.
    public func match(_ route: [EvRoutePoint]) -> [TollPass] {
        guard route.count >= 2, !grid.isEmpty else { return [] }
        var approaches: [Int: (toll: Int, found: [Approach])] = [:]
        var travelled = 0.0
        for index in 0..<(route.count - 1) {
            let a = route[index]
            let b = route[index + 1]
            let length = EvRouteGeometry.distanceMeters(a.latitude, a.longitude, b.latitude, b.longitude)
            guard length.isFinite, length > 0 else { continue }
            // Long straight segments are walked in pieces so each looks at few cells.
            let pieces = max(1, Int((length / Self.pieceMeters).rounded(.up)))
            for piece in 0..<pieces {
                let from = Double(piece) / Double(pieces)
                let to = Double(piece + 1) / Double(pieces)
                collect(
                    Segment(
                        aLat: a.latitude + (b.latitude - a.latitude) * from,
                        aLon: a.longitude + (b.longitude - a.longitude) * from,
                        bLat: a.latitude + (b.latitude - a.latitude) * to,
                        bLon: a.longitude + (b.longitude - a.longitude) * to,
                        start: travelled + length * from, length: length / Double(pieces)
                    ),
                    into: &approaches
                )
            }
            travelled += length
        }
        return passes(approaches)
    }

    private func collect(_ segment: Segment, into approaches: inout [Int: (toll: Int, found: [Approach])]) {
        let latPad = Self.reachMeters / Self.metersPerDegree
        let steepest = max(abs(segment.aLat), abs(segment.bLat)) * .pi / 180.0
        let lonPad = latPad / max(Self.minCosine, cos(steepest))
        let rows = Self.row(min(segment.aLat, segment.bLat) - latPad)...Self.row(max(segment.aLat, segment.bLat) + latPad)
        let columns = Self.row(min(segment.aLon, segment.bLon) - lonPad)...Self.row(max(segment.aLon, segment.bLon) + lonPad)
        for row in rows {
            for column in columns {
                guard let near = grid[Self.cell(row, column)] else { continue }
                for indexed in near {
                    guard let approach = Self.approach(indexed.point, segment) else { continue }
                    approaches[indexed.number, default: (indexed.toll, [])].found.append(approach)
                }
            }
        }
    }

    private static func approach(_ point: TollPoint, _ segment: Segment) -> Approach? {
        let lonScale = metersPerDegree * cos(point.latitude * .pi / 180.0)
        let ax = (segment.aLon - point.longitude) * lonScale
        let ay = (segment.aLat - point.latitude) * metersPerDegree
        let dx = (segment.bLon - segment.aLon) * lonScale
        let dy = (segment.bLat - segment.aLat) * metersPerDegree
        let squared = dx * dx + dy * dy
        let t = squared <= 0 ? 0.0 : min(1.0, max(0.0, (-ax * dx - ay * dy) / squared))
        let offset = hypot(ax + t * dx, ay + t * dy)
        guard offset <= reachMeters else { return nil }
        return Approach(along: segment.start + t * segment.length, offset: offset, aligned: aligned(point.bearing, dx, dy))
    }

    private static func aligned(_ bearing: Int?, _ dx: Double, _ dy: Double) -> Bool {
        guard let bearing else { return true }
        let heading = atan2(dx, dy) * 180.0 / .pi
        let difference = abs(heading - Double(bearing)).truncatingRemainder(dividingBy: fullTurn)
        return min(difference, fullTurn - difference) <= maxBearingDifference
    }

    private func passes(_ approaches: [Int: (toll: Int, found: [Approach])]) -> [TollPass] {
        var hits: [Int: [Double]] = [:]
        for (_, entry) in approaches {
            for near in Self.split(entry.found, gapMeters: Self.sameApproachMeters, along: \.along) {
                // The bearing that counts is the one where the route is closest.
                let closest = near.map(\.offset).min() ?? 0
                if let hit = near.first(where: { $0.aligned && $0.offset <= closest + Self.samePlaceMeters }) {
                    hits[entry.toll, default: []].append(hit.along)
                }
            }
        }
        let found = hits.flatMap { index, alongs in
            Self.split(alongs.sorted(), gapMeters: Self.samePassMeters, along: \.self).map { group in
                TollPass(toll: tolls[index], alongMeters: Int64(group.first ?? 0))
            }
        }
        return found.sorted { ($0.alongMeters, $0.toll.id) < ($1.alongMeters, $1.toll.id) }
    }

    /// Splits a list ordered along the route where the vehicle left and came back.
    private static func split<Item>(_ items: [Item], gapMeters: Double, along: (Item) -> Double) -> [[Item]] {
        var groups: [[Item]] = []
        for item in items {
            if let last = groups.last?.last, along(item) - along(last) <= gapMeters {
                groups[groups.count - 1].append(item)
            } else {
                groups.append([item])
            }
        }
        return groups
    }

    private static func row(_ degrees: Double) -> Int { Int((degrees / cellDegrees).rounded(.down)) }

    private static func cell(_ row: Int, _ column: Int) -> Int64 { (Int64(row) << 32) ^ (Int64(column) & 0xFFFF_FFFF) }
}

/// Tolls of a route in travel order; `returning` is the same road driven back.
public struct RouteTolls: Equatable, Sendable {
    public let outbound: [Toll]
    public let returning: [Toll]
    public let generatedOn: String?
    public let attribution: String?
    /// False when the device has no catalog, which is not a route without tolls.
    public let catalogAvailable: Bool

    public init(
        outbound: [Toll], returning: [Toll] = [], generatedOn: String? = nil, attribution: String? = nil,
        catalogAvailable: Bool = true
    ) {
        self.outbound = outbound
        self.returning = returning
        self.generatedOn = generatedOn
        self.attribution = attribution
        self.catalogAvailable = catalogAvailable
    }
}

/// Matches on the device; the route is never sent anywhere. The index is kept while the catalog is the same.
public actor RouteTollFinder {
    private let repository: any RoadCostReading
    private var index: (catalog: TollCatalog, matcher: TollRouteMatcher)?

    public init(repository: any RoadCostReading) {
        self.repository = repository
    }

    public func find(_ route: [EvRoutePoint]) async -> RouteTolls {
        let catalog = await repository.tolls()
        let matcher: TollRouteMatcher
        if let index, index.catalog.generatedOn == catalog.generatedOn, index.catalog.tolls == catalog.tolls {
            matcher = index.matcher
        } else {
            matcher = TollRouteMatcher(tolls: catalog.tolls)
            index = (catalog, matcher)
        }
        return RouteTolls(
            outbound: matcher.match(route).map(\.toll), returning: matcher.match(route.reversed()).map(\.toll),
            generatedOn: catalog.generatedOn, attribution: catalog.attribution, catalogAvailable: !catalog.tolls.isEmpty
        )
    }
}
