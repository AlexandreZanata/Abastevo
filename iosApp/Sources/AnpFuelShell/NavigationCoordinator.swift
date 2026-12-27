import AnpFuelCore
import CoreLocation
import MapKit
import SwiftUI

/// Roads the driver or the company asked to avoid. MapKit offers these two; it has no choice for ferries or unpaved roads.
struct NavigationRoadChoices: Equatable {
    var avoidsTolls = false
    var avoidsMotorways = false

    /// The names a saved route plan and its file use.
    var names: Set<String> {
        var names: Set<String> = []
        if avoidsTolls { names.insert("TOLL") }
        if avoidsMotorways { names.insert("MOTORWAY") }
        return names
    }
}

public struct NavigationDestination: Identifiable {
    public let id = UUID()
    public let title: String
    public let latitude: Double
    public let longitude: Double
    let allowsWaze: Bool
    let approximateEntrance: Bool
    let roads: NavigationRoadChoices
    /// Company trips and station handoffs from Home offer no other maps app and are never saved.
    let staysInApp: Bool
    /// A company trip leaves the plan of the person's own interrupted trip alone.
    let isCompanyTrip: Bool
    /// A saved route brings its own start and stops; nil starts from the current position.
    let origin: EvRoutePoint?
    let stops: [EvRoutePoint]
    /// The saved route also asked to avoid ferries or unpaved roads.
    let asksForUnsupportedRoads: Bool
    /// A saved route opens in the editor first, as on Android.
    let opensEditor: Bool

    public init(title: String, latitude: Double, longitude: Double) {
        self.init(title: title, latitude: latitude, longitude: longitude, allowsWaze: false)
    }

    init(
        title: String, latitude: Double, longitude: Double, allowsWaze: Bool, approximateEntrance: Bool = false,
        roads: NavigationRoadChoices = NavigationRoadChoices(), staysInApp: Bool = false, isCompanyTrip: Bool = false,
        origin: EvRoutePoint? = nil, stops: [EvRoutePoint] = [], asksForUnsupportedRoads: Bool = false,
        opensEditor: Bool = false
    ) {
        self.title = title
        self.latitude = latitude
        self.longitude = longitude
        self.allowsWaze = allowsWaze
        self.approximateEntrance = approximateEntrance
        self.roads = roads
        self.staysInApp = staysInApp
        self.isCompanyTrip = isCompanyTrip
        self.origin = origin
        self.stops = stops
        self.asksForUnsupportedRoads = asksForUnsupportedRoads
        self.opensEditor = opensEditor
    }

    /// A saved plan opens as a new route: only its points and roads to avoid were kept.
    init?(plan: SavedMapTrip) {
        guard plan.kind == .routePlan, let first = plan.points.first?.point, let last = plan.points.last?.point else { return nil }
        self.init(
            title: plan.name, latitude: last.latitude, longitude: last.longitude, allowsWaze: false,
            roads: NavigationRoadChoices(avoidsTolls: plan.avoid.contains("TOLL"), avoidsMotorways: plan.avoid.contains("MOTORWAY")),
            origin: Self.labelled(first), stops: plan.points.dropFirst().dropLast().map { Self.labelled($0.point) },
            asksForUnsupportedRoads: !plan.avoid.isDisjoint(with: ["FERRY", "UNPAVED"]), opensEditor: true
        )
    }

    /// A point without a name shows its coordinates.
    static func labelled(_ point: SavedGeoPoint) -> EvRoutePoint {
        EvRoutePoint(latitude: point.latitude, longitude: point.longitude,
                     label: String(format: "%.5f, %.5f", point.latitude, point.longitude))
    }

    var coordinate: CLLocationCoordinate2D { CLLocationCoordinate2D(latitude: latitude, longitude: longitude) }
    var isRoutable: Bool { !title.isEmpty && CLLocationCoordinate2DIsValid(coordinate) && (latitude != 0 || longitude != 0) }
    var point: EvRoutePoint { EvRoutePoint(latitude: latitude, longitude: longitude, label: title) }
}

@MainActor
final class NavigationCoordinator: ObservableObject {
    enum Phase: Equatable {
        case idle, planning, preview, originUnavailable, permissionRequested, permissionDenied, providerFailed
        case active(NavigationGuidanceState)
    }

    var needsOrigin: Bool { phase == .originUnavailable || phase == .permissionDenied || phase == .idle }

    @Published private(set) var phase: Phase = .idle
    @Published private(set) var destination: NavigationDestination?
    @Published private(set) var roads = NavigationRoadChoices()
    @Published private(set) var stops: [EvRoutePoint] = []
    /// One MapKit route for each stretch between two points.
    @Published private(set) var legs: [MKRoute] = []
    @Published private(set) var routeRevision = UUID()
    @Published private(set) var progress: NavigationGuidanceProgress?
    @Published private(set) var liveFix: NavigationGuidanceFix?
    @Published private(set) var hasSession = false
    @Published private(set) var voiceFailed = false

    @Published private(set) var recovery: GuidanceRecovery?
    @Published private(set) var recoveryFailed = false
    private var recoveryScope: SavedMapScope?
    private var manualOrigin: EvRoutePoint?
    private let store: SavedMapStore
    private let location: ActiveNavigationLocation
    private let voice = IosVoiceGuidance()
    private var guidance: NavigationGuidance?
    private var routed: NavigationGuidanceRoute?
    private var previewTask: Task<Void, Never>?
    private var rerouteTask: Task<Void, Never>?
    private var rerouteID: UUID?
    private var timer: Task<Void, Never>?
    private var ownerFence = UUID()

    static let maximumStops = 100

    init(location: ActiveNavigationLocation, store: SavedMapStore) {
        self.store = store
        self.location = location
    }

    /// Rehydrate only the private plan. A launch must not contact directions, location or speech.
    func refreshRecovery(in scope: SavedMapScope?) {
        if let previous = recoveryScope, previous != scope {
            stop()
            discardRecovery(in: previous)
        }
        recoveryScope = scope
        guard !hasSession else { return }
        recovery = nil
        recoveryFailed = false
        guard let scope else { return }
        do {
            recovery = try store.guidance(in: scope)
        } catch {
            recoveryFailed = true
        }
    }

    func resumeDestination(in scope: SavedMapScope) -> NavigationDestination? {
        guard !hasSession, scope == recoveryScope, let retained = recovery else { return nil }
        refreshRecovery(in: scope)
        guard retained == recovery else { return nil }
        return NavigationDestination(
            title: retained.destination.label, latitude: retained.destination.latitude,
            longitude: retained.destination.longitude, allowsWaze: false,
            approximateEntrance: retained.approximateEntrance,
            roads: NavigationRoadChoices(avoidsTolls: retained.avoidsTolls, avoidsMotorways: retained.avoidsMotorways),
            origin: retained.manualOrigin, stops: retained.stops, asksForUnsupportedRoads: retained.unsupportedRoads
        )
    }

    func discardRecovery(in scope: SavedMapScope) {
        guard !hasSession, scope == recoveryScope else { return }
        recovery = nil
        do {
            try store.setGuidance(nil, in: scope)
            recoveryFailed = false
        } catch {
            recoveryFailed = true
        }
    }

    private func remember(_ request: GuidanceRecovery?, companyTrip: Bool = false, in scope: SavedMapScope) -> Bool {
        guard scope == recoveryScope else { return false }
        do {
            recovery = try store.replaceGuidance(with: request, companyTrip: companyTrip, in: scope)
            recoveryFailed = false
            return true
        } catch {
            recovery = nil
            recoveryFailed = true
            return false
        }
    }

    private func retireStops(_ pending: [EvRoutePoint], rerouted: Bool) {
        guard destination?.staysInApp == false, let scope = recoveryScope, let recovery,
              rerouted || pending.count < recovery.stops.count,
              let remaining = try? recovery.remaining(pending, rerouted: rerouted), remaining != recovery else { return }
        if !remember(remaining, in: scope) {
            // A write failure must not silently send the next drive back through completed stops.
            self.recovery = nil
            try? store.setGuidance(nil, in: scope)
        }
    }

    /// Where the calculated route starts, or nil before there is one.
    var origin: EvRoutePoint? { routed?.input.origin }
    var distance: Double { routed?.distanceMeters ?? 0 }
    var travelTime: TimeInterval { routed?.expectedTravelTime ?? 0 }

    /// The turn at the start of each step of the route, read from the shape of its road.
    private var turns: [NavigationTurn?] = []

    var nextTurn: NavigationTurn? {
        guard let index = progress?.nextManeuver?.index, turns.indices.contains(index) else { return nil }
        return turns[index]
    }

    /// Apple Maps wrote a notice about the roads of this route.
    var hasRoadNotices: Bool { legs.contains { !$0.advisoryNotices.isEmpty } }

    var maneuvers: [String] {
        routed?.steps.map(\.instruction).filter { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty } ?? []
    }

    #if DEBUG && targetEnvironment(simulator)
    /// No provider, location manager, recovery file, speech or network request for this UI journey.
    private var interfaceLine: MKPolyline?

    /// `driving` is false for the preview of the same route.
    func startInterfaceDrive(weakSignal: Bool, driving: Bool = true) -> NavigationDestination? {
        guard InterfaceTestData.isActive, !hasSession else { return nil }
        let start = EvRoutePoint(latitude: -15.60, longitude: -56.10)
        let bend = EvRoutePoint(latitude: -15.60, longitude: -56.096)
        let end = NavigationDestination(title: "Destino exemplo", latitude: -15.598, longitude: -56.096)
        let input = NavigationGuidanceInput(origin: start, destination: end.point)
        let path = [start, bend, end.point]
        guard let route = NavigationGuidanceRoute(
            input: input, geometry: path, distanceMeters: 650, expectedTravelTime: 185,
            steps: [
                NavigationGuidanceStep(instruction: "", distanceMeters: 390),
                NavigationGuidanceStep(instruction: "Vire à esquerda na Rua Exemplo", distanceMeters: 260),
                NavigationGuidanceStep(instruction: "Chegue ao destino", distanceMeters: 0)
            ]
        ), var run = NavigationGuidance(route: route, input: input) else { return nil }
        let now = Date()
        let time = DispatchTime.now().uptimeNanoseconds
        let fix = NavigationGuidanceFix(point: start, accuracyMeters: 5, timestamp: now, receivedAt: now,
                                        receivedUptimeNanos: time, courseDegrees: 90, courseAccuracy: 2)
        let update = run.ingest(fix, nowNanos: time)
        let coordinates = path.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
        interfaceLine = MKPolyline(coordinates: coordinates, count: coordinates.count)
        destination = end
        if ProcessInfo.processInfo.arguments.contains("-AbastevoElectricDrive") {
            stops = [EvRoutePoint(latitude: bend.latitude, longitude: bend.longitude, label: "Parada elétrica")]
            roads = NavigationRoadChoices(avoidsTolls: true)
        }
        install(route, legs: [])
        turns = [nil, .left, .arrive]
        guard driving else {
            phase = .preview
            return end
        }
        guidance = run
        hasSession = true
        consume(update)
        if weakSignal, let loss = guidance?.ingest(nil, nowNanos: time + 1) { consume(loss) }
        return end
    }
    #endif

    var driveLines: [MKPolyline] {
        #if DEBUG && targetEnvironment(simulator)
        if let interfaceLine { return [interfaceLine] }
        #endif
        return legs.map(\.polyline)
    }

    var routeRect: MKMapRect? {
        let lines = driveLines
        guard let first = lines.first else { return nil }
        return lines.dropFirst().reduce(first.boundingMapRect) { $0.union($1.boundingMapRect) }
    }

    var voiceEnabled = true {
        didSet {
            if !voiceEnabled {
                voice.stop()
                voiceFailed = false
            }
        }
    }

    func prepare(destination: NavigationDestination) {
        if hasSession { return }
        guard self.destination?.id != destination.id else { return }
        stop()
        self.destination = destination
        roads = destination.roads
        stops = destination.stops
    }

    /// The next preview goes through these stops; a running route keeps the ones it started with.
    func visit(_ stops: [EvRoutePoint]) {
        if !hasSession { self.stops = Array(stops.prefix(Self.maximumStops)) }
    }

    /// The next preview uses the new choice; a running route keeps the one it started with.
    func avoid(_ choice: NavigationRoadChoices) {
        if !hasSession { roads = choice }
    }

    func plan(
        destination: NavigationDestination, from manual: EvRoutePoint? = nil,
        requestOrigin: @escaping () async -> CLLocationCoordinate2D?
    ) {
        guard !hasSession, destination.isRoutable else {
            if !hasSession { phase = .providerFailed }
            return
        }
        previewTask?.cancel()
        ownerFence = UUID()
        let token = ownerFence
        self.destination = destination
        manualOrigin = manual
        phase = .planning
        routed = nil
        legs = []
        previewTask = Task { [weak self] in
            let origin: EvRoutePoint?
            if let manual {
                origin = manual
            } else if let fix = await requestOrigin() {
                origin = EvRoutePoint(latitude: fix.latitude, longitude: fix.longitude)
            } else {
                origin = nil
            }
            guard let self, ownerFence == token, !Task.isCancelled else { return }
            guard let origin else {
                phase = .originUnavailable
                return
            }
            let input = NavigationGuidanceInput(origin: origin, destination: destination.point)
            do {
                let (route, native) = try await Self.plan(input, stops: stops, roads: roads)
                guard ownerFence == token, !Task.isCancelled else { return }
                install(route, legs: native)
                phase = .preview
            } catch {
                guard ownerFence == token, !Task.isCancelled else { return }
                phase = .providerFailed
            }
        }
    }

    func start(in scope: SavedMapScope) {
        guard !hasSession, scope == recoveryScope, let routed, let destination,
              routed.input.destination.latitude == destination.latitude,
              routed.input.destination.longitude == destination.longitude,
              let run = NavigationGuidance(route: routed, input: routed.input) else { return }
        let personal = GuidanceRecovery(
            manualOrigin: manualOrigin, stops: stops, destination: destination.point,
            avoidsTolls: roads.avoidsTolls, avoidsMotorways: roads.avoidsMotorways,
            approximateEntrance: destination.approximateEntrance,
            unsupportedRoads: destination.asksForUnsupportedRoads, company: destination.staysInApp
        )
        guard destination.staysInApp || personal != nil else {
            phase = .providerFailed
            return
        }
        guidance = run
        hasSession = true
        let token = ownerFence
        location.start { [weak self] event in
            guard let self, ownerFence == token, hasSession else { return }
            switch event {
            case .requestingPermission: phase = .permissionRequested
            case .active:
                if !remember(personal, companyTrip: destination.isCompanyTrip, in: scope), personal != nil {
                    end()
                    recoveryFailed = true
                    return
                }
                phase = .active(.waitingForFix)
                startTimer(token)
            case .permissionDenied:
                end()
                phase = .permissionDenied
            case .serviceUnavailable:
                end()
                phase = .providerFailed
            case .weakSignal:
                if let update = guidance?.ingest(nil, nowNanos: DispatchTime.now().uptimeNanoseconds) {
                    consume(update)
                }
            case .fix(let fix):
                let uptime = DispatchTime.now().uptimeNanoseconds
                let input = NavigationGuidanceFix(
                    point: EvRoutePoint(latitude: fix.coordinate.latitude, longitude: fix.coordinate.longitude),
                    accuracyMeters: fix.horizontalAccuracy, timestamp: fix.timestamp, receivedAt: Date(),
                    receivedUptimeNanos: uptime, courseDegrees: fix.course, courseAccuracy: fix.courseAccuracy
                )
                if let update = guidance?.ingest(input, nowNanos: uptime) { consume(update) }
            }
        }
    }

    func foregrounded() {
        location.foregrounded()
    }

    func retry() {
        let uptime = DispatchTime.now().uptimeNanoseconds
        if let update = guidance?.retryReroute(nowNanos: uptime) { consume(update) }
    }

    func end() {
        ownerFence = UUID()
        let finished = hasSession ? destination : nil
        guidance = nil
        hasSession = false
        #if DEBUG && targetEnvironment(simulator)
        interfaceLine = nil
        #endif
        if let finished, let scope = recoveryScope {
            _ = remember(nil, companyTrip: finished.isCompanyTrip, in: scope)
        }
        progress = nil
        liveFix = nil
        voiceFailed = false
        previewTask?.cancel()
        previewTask = nil
        cancelReroute()
        timer?.cancel()
        timer = nil
        location.stop()
        voice.stop()
        phase = routed == nil ? .idle : .preview
    }

    func stop() {
        end()
        destination = nil
        manualOrigin = nil
        stops = []
        routed = nil
        legs = []
        routeRevision = UUID()
        phase = .idle
    }

    private func startTimer(_ token: UUID) {
        timer?.cancel()
        timer = Task { [weak self] in
            while !Task.isCancelled {
                do { try await Task.sleep(for: .seconds(1)) } catch { return }
                guard let self, ownerFence == token, hasSession else { return }
                if let update = guidance?.advance(nowNanos: DispatchTime.now().uptimeNanoseconds) {
                    consume(update)
                }
            }
        }
    }

    private func consume(_ update: NavigationGuidanceUpdate) {
        if phase != .active(update.state) { phase = .active(update.state) }
        if progress != update.progress { progress = update.progress }
        if liveFix != guidance?.liveFix { liveFix = guidance?.liveFix }
        if update.state == .arrived {
            end()
            phase = .active(.arrived)
            return
        }

        if let remaining = update.progress?.remainingMeters, let route = guidance?.route,
           recovery?.stops.isEmpty == false {
            retireStops(route.pendingStops(stops, remainingMeters: remaining), rerouted: false)
        }
        if let command = update.reroute {
            reroute(command)
        } else if let rerouteID, guidance?.pendingReroute?.id != rerouteID {
            cancelReroute()
        }
        if let speech = update.speech, voiceEnabled {
            let appLanguage = Bundle.main.preferredLocalizations.first ?? "en"
            if let language = NavigationGuidancePolicy.nativeLocaleFor(appLanguage) {
                voiceFailed = !voice.speak(instruction: speech.instruction, localeCode: language)
            }
        }
    }

    private func reroute(_ command: NavigationGuidanceReroute) {
        cancelReroute()
        rerouteID = command.id
        let token = ownerFence
        let roads = self.roads
        let calculated = guidance?.route.pendingStops(stops, remainingMeters: progress?.remainingMeters) ?? []
        let pending: [EvRoutePoint]
        if destination?.staysInApp == false, let recovery, recovery.stops.count < calculated.count {
            pending = recovery.stops
        } else {
            pending = calculated
        }
        rerouteTask = Task { [weak self] in
            let result = try? await Self.plan(command.input, stops: pending, roads: roads)
            guard let self, !Task.isCancelled, ownerFence == token, rerouteID == command.id,
                  guidance?.pendingReroute?.id == command.id else { return }
            rerouteTask = nil
            rerouteID = nil
            let update = guidance?.completeReroute(command, route: result?.0, nowNanos: DispatchTime.now().uptimeNanoseconds)
            if let result, guidance?.route == result.0 {
                stops = pending
                manualOrigin = nil
                retireStops(pending, rerouted: true)
                install(result.0, legs: result.1)
            }
            if let update { consume(update) }
        }
    }

    private func cancelReroute() {
        rerouteTask?.cancel()
        rerouteTask = nil
        rerouteID = nil
    }

    private func install(_ route: NavigationGuidanceRoute, legs: [MKRoute]) {
        routed = route
        self.legs = legs
        turns = legs.flatMap(Self.turns)
        routeRevision = UUID()
    }

    private static func turns(_ leg: MKRoute) -> [NavigationTurn?] {
        let shapes = leg.steps.map { ends($0.polyline) }
        return shapes.indices.map { index in
            if index == shapes.count - 1 { return .arrive }
            return index == 0 ? nil : NavigationTurn.between(shapes[index - 1].last, shapes[index].first)
        }
    }

    /// Only the two ends of a step show its turns, and a long road has thousands of points.
    private static func ends(_ line: MKPolyline) -> (first: [EvRoutePoint], last: [EvRoutePoint]) {
        let points = line.points()
        let count = line.pointCount
        func read(_ range: Range<Int>) -> [EvRoutePoint] {
            range.map { index in
                let place = points[index].coordinate
                return EvRoutePoint(latitude: place.latitude, longitude: place.longitude)
            }
        }
        return (read(0..<min(8, count)), read(max(0, count - 8)..<count))
    }

    private enum ProviderError: Error { case noRoute }

    private static func plan(
        _ input: NavigationGuidanceInput, stops: [EvRoutePoint], roads: NavigationRoadChoices
    ) async throws -> (NavigationGuidanceRoute, [MKRoute]) {
        let points = [input.origin] + stops + [input.destination]
        guard Set(points.map { [$0.latitude, $0.longitude] }).count == points.count else { throw ProviderError.noRoute }
        var native: [MKRoute] = []
        for (from, to) in zip(points, points.dropFirst()) {
            native.append(try await leg(from, to, roads: roads))
            guard native.reduce(0, { $0 + $1.polyline.pointCount }) <= 200_000 else { throw ProviderError.noRoute }
        }
        guard let route = NavigationGuidanceRoute(input: input, legs: native.map { guidanceLeg($0) }) else { throw ProviderError.noRoute }
        return (route, native)
    }

    private static func guidanceLeg(_ native: MKRoute) -> NavigationGuidanceLeg {
        var coordinates = [CLLocationCoordinate2D](repeating: .init(latitude: 0, longitude: 0), count: native.polyline.pointCount)
        native.polyline.getCoordinates(&coordinates, range: NSRange(location: 0, length: coordinates.count))
        return NavigationGuidanceLeg(
            geometry: coordinates.map { EvRoutePoint(latitude: $0.latitude, longitude: $0.longitude) },
            distanceMeters: native.distance, expectedTravelTime: native.expectedTravelTime,
            steps: native.steps.map { NavigationGuidanceStep(instruction: $0.instructions, distanceMeters: $0.distance) }
        )
    }

    private static func leg(
        _ from: EvRoutePoint, _ to: EvRoutePoint, roads: NavigationRoadChoices
    ) async throws -> MKRoute {
        let request = MKDirections.Request()
        request.source = mapItem(from)
        request.destination = mapItem(to)
        request.transportType = .automobile
        request.tollPreference = roads.avoidsTolls ? .avoid : .any
        request.highwayPreference = roads.avoidsMotorways ? .avoid : .any
        let directions = MKDirections(request: request)
        // The result is checked against the session again when the provider returns.
        let response = try await directions.calculate()
        try Task.checkCancellation()
        guard let native = response.routes.first, (2...200_000).contains(native.polyline.pointCount) else {
            throw ProviderError.noRoute
        }
        return native
    }

    static func mapItem(_ point: EvRoutePoint) -> MKMapItem {
        let coordinate = CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude)
        let item = MKMapItem(placemark: MKPlacemark(coordinate: coordinate))
        if !point.label.isEmpty { item.name = point.label }
        return item
    }
}
