import Foundation

/// Driving camera state is local to the active map. Only the guidance engine supplies positions.
public struct GuidanceCamera: Equatable, Sendable {
    public struct Target: Equatable, Sendable {
        public let point: EvRoutePoint
        public let heading: Double
        public let distance: Double
    }

    public enum Mode: Equatable, Sendable { case follow, overview, free }

    public private(set) var mode: Mode = .follow
    public private(set) var courseUp = false
    public var follows: Bool { mode == .follow }
    private var followDistance = 850.0

    public init() {}

    public func target(for fix: NavigationGuidanceFix?) -> Target? {
        guard follows, let fix else { return nil }
        return Target(point: fix.point, heading: courseUp ? fix.courseDegrees ?? 0 : 0, distance: followDistance)
    }

    public mutating func pan() { mode = .free }
    public mutating func overview() { mode = .overview }
    public mutating func recenter() { mode = .follow }

    public mutating func toggleOrientation() {
        courseUp.toggle()
        recenter()
    }

    /// Use the visible region when exploring. Preserve the driver's chosen follow scale.
    public mutating func zoom(inward: Bool, visibleDistance: Double) -> Double {
        let current = follows || !visibleDistance.isFinite || visibleDistance <= 0 ? followDistance : visibleDistance
        let distance = max(60, min(40_000_000, current * (inward ? 0.5 : 2)))
        if follows { followDistance = distance } else { pan() }
        return distance
    }
}

public enum GuidanceEstimate {
    public static func minutes(seconds: TimeInterval) -> Int? {
        guard seconds.isFinite, seconds >= 0 else { return nil }
        return Int(exactly: (seconds / 60).rounded(.up))
    }
}
