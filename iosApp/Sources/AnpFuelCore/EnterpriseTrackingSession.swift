import Foundation

/// B-BR-EMP-421...427. A session describes transitions, never a location or an OS permission grant.
public struct EnterpriseTrackingSession: Equatable, Sendable, CustomStringConvertible {
    public enum Failure: String, Error, CaseIterable, Sendable {
        case invalid = "INVALID", scope = "SCOPE", forbidden = "FORBIDDEN", trackingOff = "TRACKING_OFF"
        case personalTrip = "PERSONAL_TRIP", implicitStart = "IMPLICIT_START", sessionExists = "SESSION_EXISTS"
        case invalidTransition = "INVALID_TRANSITION", tripState = "TRIP_STATE", outOfOrder = "OUT_OF_ORDER"
    }

    public enum State: String, Sendable {
        case notStarted = "NOT_STARTED", recording = "RECORDING", suspended = "SUSPENDED"
        case interrupted = "INTERRUPTED", ended = "ENDED"
        public var terminal: Bool { self == .ended }
    }

    public enum Permission: String, Sendable {
        case precise = "PRECISE", approximate = "APPROXIMATE", denied = "NONE"
    }

    public enum Origin: String, Sendable {
        case tripScreen = "TRIP_SCREEN", notification = "NOTIFICATION", personal = "PERSONAL", boot = "BOOT"
        case worker = "WORKER", push = "PUSH", geofence = "GEOFENCE", server = "SERVER"
    }

    public enum Cause: String, Sendable {
        case notStarted = "NOT_STARTED", permissionDenied = "PERMISSION_DENIED", notificationBlocked = "NOTIFICATION_BLOCKED"
        case tripPaused = "TRIP_PAUSED", longStationary = "LONG_STATIONARY", permissionRevoked = "PERMISSION_REVOKED"
        case processStopped = "PROCESS_STOPPED", deviceRestarted = "DEVICE_RESTARTED", stoppedByDriver = "STOPPED_BY_DRIVER"
        case ownerChanged = "OWNER_CHANGED", precisionReduced = "PRECISION_REDUCED", tripCompleted = "TRIP_COMPLETED"
        case tripCancelled = "TRIP_CANCELLED", membershipEnded = "MEMBERSHIP_ENDED", deviceRevoked = "DEVICE_REVOKED"
    }

    public enum Actor: String, Sendable {
        case driver = "DRIVER", device = "DEVICE", trip = "TRIP", server = "SERVER"
    }

    public enum Quality: String, Sendable {
        case precise = "PRECISE", approximate = "APPROXIMATE", insufficient = "INSUFFICIENT"
    }

    public enum Event: String, Sendable {
        case suspend = "SUSPEND", interrupt = "INTERRUPT", reduce = "REDUCE", end = "END"
    }

    public enum TripState: String, Sendable {
        case planned = "PLANNED", assigned = "ASSIGNED", accepted = "ACCEPTED", inProgress = "IN_PROGRESS"
        case paused = "PAUSED", completed = "COMPLETED", cancelled = "CANCELLED"
    }

    public struct Reference: Codable, Equatable, Sendable, CustomStringConvertible {
        public let organization: String
        public let id: String
        public var description: String { "EnterpriseTrackingSession.Reference(redacted)" }

        public init(organization: String, id: String) throws {
            guard EnterpriseValues.isId(organization) else { throw Failure.scope }
            guard EnterpriseValues.isId(id) else { throw Failure.invalid }
            self.organization = organization
            self.id = id
        }
    }

    public struct Trip: Equatable, Sendable {
        public let reference: Reference?
        public let driver: Reference?
        public let state: TripState?

        public init(reference: Reference?, driver: Reference?, state: TripState?) {
            self.reference = reference
            self.driver = driver
            self.state = state
        }

        fileprivate func checked(_ scope: String) throws -> (reference: Reference, driver: Reference, state: TripState) {
            let trip = try owned(reference, scope)
            let driver = try owned(driver, scope)
            guard let state else { throw Failure.invalid }
            return (trip, driver, state)
        }
    }

    public struct Transition: Equatable, Sendable {
        public let state: State
        public let cause: Cause?
        public let actor: Actor
        public let permission: Permission?
        public let at: String
    }

    public struct Period: Equatable, Sendable {
        public let start: String
        public let end: String?
        public let precision: Permission
    }

    public let reference: Reference
    public let trip: Reference
    public let owner: Reference
    public let policy: EnterpriseTrackingPolicy.Mode
    public private(set) var history: [Transition]
    public var description: String { "EnterpriseTrackingSession(redacted)" }
    public var state: State { history.last?.state ?? .notStarted }
    public var precision: Permission? { state == .recording ? history.last?.permission : nil }
    public var coarse: Bool { history.contains { $0.state == .recording && $0.permission == .approximate } }

    public var periods: [Period] {
        history.indices.compactMap { index in
            let entry = history[index]
            guard entry.state == .recording, let precision = entry.permission else { return nil }
            let end = index + 1 < history.count ? history[index + 1].at : nil
            return Period(start: entry.at, end: end, precision: precision)
        }
    }

    private init(reference: Reference, trip: Reference, owner: Reference, policy: EnterpriseTrackingPolicy.Mode, at: String) {
        self.reference = reference
        self.trip = trip
        self.owner = owner
        self.policy = policy
        history = [Transition(state: .notStarted, cause: .notStarted, actor: .driver, permission: nil, at: at)]
    }

    private static func owned(_ reference: Reference?, _ scope: String) throws -> Reference {
        guard let reference else { throw Failure.invalid }
        guard reference.organization == scope else { throw Failure.scope }
        return reference
    }

    private static func instant(_ value: String?) throws -> String {
        guard let value, value != "0001-01-01T00:00:00Z",
              EnterpriseValues.isCanonicalInstant(value) else { throw Failure.invalid }
        return value
    }

    private static func explicit(_ origin: Origin) throws {
        guard origin != .personal else { throw Failure.personalTrip }
        guard origin == .tripScreen else { throw Failure.implicitStart }
    }

    public static func open(scope: String, session: Reference?, trip: Trip, author: Reference?, origin: Origin?,
                            policy: EnterpriseTrackingPolicy.Mode?, at: String?, existing: Self?) throws -> Self {
        guard EnterpriseValues.isId(scope) else { throw Failure.scope }
        let session = try owned(session, scope)
        let facts = try trip.checked(scope)
        let author = try owned(author, scope)
        guard let origin, let policy else { throw Failure.invalid }
        let at = try instant(at)
        if let existing, existing.trip != facts.reference { throw Failure.scope }
        try explicit(origin)
        guard author == facts.driver else { throw Failure.forbidden }
        guard policy != .off else { throw Failure.trackingOff }
        guard facts.state == .inProgress else { throw Failure.tripState }
        guard existing == nil else { throw Failure.sessionExists }
        return Self(reference: session, trip: facts.reference, owner: author, policy: policy, at: at)
    }

    private func check(_ scope: String, _ current: Trip) throws -> (driver: Reference, state: TripState) {
        guard reference.organization == scope else { throw Failure.scope }
        let facts = try current.checked(scope)
        guard facts.reference == trip else { throw Failure.scope }
        return (facts.driver, facts.state)
    }

    private func recording(_ entry: Transition) throws -> Self {
        // Canonical UTC without the trailing Z sorts even fractional seconds at nanosecond resolution.
        if let last = history.last, entry.at.dropLast() < last.at.dropLast() { throw Failure.outOfOrder }
        var copy = self
        copy.history.append(entry)
        return copy
    }

    public func request(resume: Bool, scope: String, trip: Trip, author: Reference?, origin: Origin?,
                        permission: Permission?, visible: Bool, at: String?) throws -> Self {
        let facts = try check(scope, trip)
        let author = try Self.owned(author, scope)
        guard let origin, let permission else { throw Failure.invalid }
        let at = try Self.instant(at)
        try Self.explicit(origin)
        guard author == owner, facts.driver == owner else { throw Failure.forbidden }
        guard resume ? (state == .suspended || state == .interrupted) : state == .notStarted else {
            throw Failure.invalidTransition
        }
        guard facts.state == .inProgress else { throw Failure.tripState }
        let cause: Cause? = permission == .denied ? .permissionDenied : (visible ? nil : .notificationBlocked)
        return try recording(Transition(state: cause == nil ? .recording : state, cause: cause, actor: .driver,
                                        permission: permission, at: at))
    }

    private struct Rule {
        let event: Event
        let next: State
        let actor: Actor
        let trips: [TripState]

        init(_ event: Event, _ next: State, _ actor: Actor, _ trips: [TripState] = [.inProgress]) {
            self.event = event
            self.next = next
            self.actor = actor
            self.trips = trips
        }

        static func forCause(_ cause: Cause) throws -> Self {
            switch cause {
            case .tripPaused: return Self(.suspend, .suspended, .trip, [.paused])
            case .longStationary: return Self(.suspend, .suspended, .device)
            case .stoppedByDriver: return Self(.interrupt, .interrupted, .driver)
            case .permissionRevoked, .notificationBlocked, .processStopped, .deviceRestarted, .ownerChanged:
                return Self(.interrupt, .interrupted, .device)
            case .precisionReduced: return Self(.reduce, .recording, .device)
            case .tripCompleted: return Self(.end, .ended, .trip, [.completed])
            case .tripCancelled: return Self(.end, .ended, .trip, [.cancelled])
            case .membershipEnded, .deviceRevoked:
                return Self(.end, .ended, .server, [.inProgress, .paused, .completed, .cancelled])
            case .notStarted, .permissionDenied: throw Failure.invalid
            }
        }
    }

    public func event(_ command: Event, scope: String, trip: Trip, cause: Cause?, author: Reference?, at: String?) throws -> Self {
        let facts = try check(scope, trip)
        guard let cause else { throw Failure.invalid }
        let at = try Self.instant(at)
        let rule = try Rule.forCause(cause)
        guard command == rule.event else { throw Failure.invalid }
        if rule.actor == .driver, try Self.owned(author, scope) != owner { throw Failure.forbidden }
        switch command {
        case .end: guard !state.terminal else { throw Failure.invalidTransition }
        case .reduce: guard precision == .precise else { throw Failure.invalidTransition }
        case .interrupt, .suspend: guard state == .recording else { throw Failure.invalidTransition }
        }
        guard rule.trips.contains(facts.state) else { throw Failure.tripState }
        return try recording(Transition(state: rule.next, cause: cause, actor: rule.actor,
                                        permission: command == .reduce ? .approximate : nil, at: at))
    }

    public func follow(scope: String, trip: Trip, at: String?) throws -> Self {
        let facts = try check(scope, trip)
        let at = try Self.instant(at)
        switch facts.state {
        case .inProgress: return self
        case .paused:
            guard state == .recording else { return self }
            return try event(.suspend, scope: scope, trip: trip, cause: .tripPaused, author: nil, at: at)
        case .completed, .cancelled:
            guard !state.terminal else { return self }
            return try event(.end, scope: scope, trip: trip,
                             cause: facts.state == .completed ? .tripCompleted : .tripCancelled, author: nil, at: at)
        default: throw Failure.tripState
        }
    }

    public func collecting(scope: String, trip: Trip) throws -> Permission? {
        let facts = try check(scope, trip)
        return facts.driver == owner && facts.state == .inProgress ? precision : nil
    }

    public static func classify(expected: Int64, gap: Int64, fixes: Int64, coarse: Bool) throws -> (quality: Quality, coverage: Int64?) {
        guard (0...1_000_000_000_000).contains(expected), (0...expected).contains(gap), fixes >= 0 else {
            throw Failure.invalid
        }
        guard expected > 0 else { return (.insufficient, nil) }
        let coverage = (expected - gap) * 1_000 / expected
        if fixes < 2 || coverage < 500 { return (.insufficient, coverage) }
        return (coarse || coverage < 900 ? .approximate : .precise, coverage)
    }
}
