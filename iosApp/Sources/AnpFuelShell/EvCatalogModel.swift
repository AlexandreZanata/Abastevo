import Foundation
import Combine
import MapKit
import AnpFuelCore

public enum EvCatalogScope: String, CaseIterable, Identifiable {
    case city
    case state
    case country

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .city: return String(localized: "android.map_city_label")
        case .state: return String(localized: "android.location_state_label")
        case .country: return String(localized: "region.brazil")
        }
    }
}

public struct EvRefreshProgress: Equatable {
    public let pages: Int
    public let expectedPages: Int?
}

/// Admitted charging catalog snapshot for Explore, map pins and the trip planner.
/// Android references: `ChargingExploreViewModel`, `ChargingDiscoveryRepository`,
/// `ChargingMarkersSource` and `RoomEvCandidateSource`.
@MainActor
public final class EvCatalogModel: ObservableObject {
    @Published public private(set) var snapshot: EvCatalogSnapshot?
    @Published public private(set) var isLoading = false
    @Published public private(set) var refreshProgress: EvRefreshProgress?
    @Published public private(set) var errorMessage: String?
    @Published public var filter = ChargingFilter()
    @Published public var scope: EvCatalogScope = .city

    let service: EvCatalogService
    private weak var host: AppStateViewModel?
    private var refreshTask: Task<Void, Never>?
    private var activeRefresh: UUID?
    private var activeLoad: UUID?
    private var loaded = false
    private var openingVehicleId: String?

    init(service: EvCatalogService = EvCatalogService()) {
        self.service = service
    }

    func attach(_ host: AppStateViewModel) {
        self.host = host
        loadIfNeeded()
    }

    /// The charging page opens next for this vehicle, with only the filter of its plug, as from Android's garage.
    func prepare(for vehicle: VehicleRecord) {
        filter = ChargingFilter(connector: vehicle.chargeConnector)
        openingVehicleId = vehicle.id
    }

    /// The page takes the vehicle once, so a later visit from another place starts without it.
    func takeOpeningVehicle() -> String? {
        defer { openingVehicleId = nil }
        return openingVehicleId
    }

    public var isRefreshing: Bool { refreshProgress != nil }

    public var places: [ChargingPlace] { snapshot?.places ?? [] }

    public var age: EvSnapshotAge {
        ChargingRules.age(nowEpochSeconds: Int64(Date().timeIntervalSince1970), savedAtEpochSeconds: snapshot?.savedAtEpochSeconds)
    }

    public var savedAt: Date? {
        snapshot.map { Date(timeIntervalSince1970: TimeInterval($0.savedAtEpochSeconds)) }
    }

    public var storedBytes: Int64 { service.store.storedBytes() }

    func loadIfNeeded() {
        guard !loaded, !isLoading else { return }
        isLoading = true
        let read = UUID()
        activeLoad = read
        let store = service.store
        Task { [weak self] in
            let stored = await Task.detached(priority: .utility) { store.load() }.value
            guard let self, self.activeLoad == read else { return }
            self.activeLoad = nil
            self.loaded = true
            self.isLoading = false
            self.apply(stored)
        }
    }

    /// A snapshot pulled from another API origin is never shown as this origin's catalog.
    func originChanged() {
        refreshTask?.cancel()
        activeRefresh = nil
        isLoading = false
        errorMessage = nil
        loaded = false
        snapshot = nil
        host?.evMapPoints = []
        loadIfNeeded()
    }

    private func apply(_ stored: EvCatalogSnapshot?) {
        guard let host else { return }
        if let stored, stored.origin == host.snapshot.apiEnvironment.origin {
            snapshot = stored
        } else {
            snapshot = nil
        }
        host.evMapPoints = ChargingRules.mapPoints(snapshot?.places ?? [])
    }

    /// Without a saved catalog there is nothing to show, so the first visit downloads it.
    func refreshIfMissing() {
        guard loaded, !isLoading, snapshot == nil, errorMessage == nil, host?.isOfflineSimulation == false else { return }
        refresh()
    }

    /// Single-flight manual refresh; the saved catalog stays until a new one is complete.
    public func refresh() {
        guard let host, refreshTask == nil else { return }
        guard !host.isOfflineSimulation else {
            errorMessage = String(localized: "android.charging_explore_offline")
            return
        }
        errorMessage = nil
        refreshProgress = EvRefreshProgress(pages: 0, expectedPages: nil)
        let client = AbastevoHttpClient(environment: host.snapshot.apiEnvironment)
        let service = self.service
        let transfer = UUID()
        activeRefresh = transfer
        let update: @Sendable (Int, Int?) -> Void = { [weak self] pages, expected in
            Task { @MainActor [weak self] in
                guard let self, self.activeRefresh == transfer else { return }
                self.refreshProgress = EvRefreshProgress(pages: pages, expectedPages: expected)
            }
        }
        refreshTask = Task { [weak self] in
            defer {
                self?.activeRefresh = nil
                self?.refreshTask = nil
                self?.refreshProgress = nil
            }
            do {
                let fresh = try await service.refresh(client: client, progress: update)
                guard let self, self.activeRefresh == transfer, !Task.isCancelled else { return }
                // A slow disk read started before this refresh must not replace the new catalog.
                self.activeLoad = nil
                self.isLoading = false
                self.loaded = true
                self.apply(fresh)
            } catch {
                guard let self, self.activeRefresh == transfer, !Task.isCancelled else { return }
                if !(error is CancellationError) {
                    self.errorMessage = String(localized: "ev.catalog.refresh_failed")
                }
            }
        }
    }

    public func cancelRefresh() {
        refreshTask?.cancel()
    }

    public func filteredPlaces(city: Municipality?, near: EvCoordinate?) -> [ChargingPlace] {
        let currentScope = scope
        let currentFilter = filter
        let matching = places.filter { place in
            guard ChargingRules.matches(place, filter: currentFilter) else { return false }
            switch currentScope {
            case .city:
                guard let city else { return true }
                return ChargingRules.isInCity(place, city: city)
            case .state:
                guard let city else { return true }
                return place.uf?.uppercased() == city.state.rawValue
            case .country:
                return true
            }
        }
        guard let near else {
            return matching.sorted { $0.displayName.localizedCaseInsensitiveCompare($1.displayName) == .orderedAscending }
        }
        return matching.sorted { lhs, rhs in
            let left = lhs.coordinate.map { ChargingRules.distanceMeters($0, near) } ?? Double.greatestFiniteMagnitude
            let right = rhs.coordinate.map { ChargingRules.distanceMeters($0, near) } ?? Double.greatestFiniteMagnitude
            return left < right
        }
    }

    /// Planner candidates around the road geometry (Android `RoomEvCandidateSource`).
    /// The returned source captures the snapshot by value and never touches this model.
    func candidateSource(connector: ChargingConnector) -> @Sendable ([EvRoutePoint]) -> EvCandidateResult {
        guard let snapshot else {
            return { _ in EvCandidateResult(candidates: [], coverage: .missing) }
        }
        let places = snapshot.places
        let revision = snapshot.sourceRevision
        return { route in
            let candidates = EvCandidateMapper.candidates(
                places: places, connector: connector, sourceRevision: revision,
                route: route, corridorRadiusMeters: 25_000, limit: 200
            )
            return EvCandidateResult(candidates: candidates, coverage: .present, sourceRevision: revision)
        }
    }
}

/// MapKit road legs for the EV planner; a failed request is "no route", never a straight line.
struct MapKitEvRouter: EvRoadRouter {
    static let maxGeometryPoints = 1_500
    var roads = NavigationRoadChoices()

    func leg(points: [EvRoutePoint]) async -> EvRoadLeg {
        guard points.count == 2, let first = points.first, let last = points.last else { return .unavailable(.noRoute) }
        let request = Task { @MainActor () -> EvRoadLeg in
            let directions = MKDirections.Request()
            directions.source = MKMapItem(placemark: MKPlacemark(coordinate: CLLocationCoordinate2D(latitude: first.latitude, longitude: first.longitude)))
            directions.destination = MKMapItem(placemark: MKPlacemark(coordinate: CLLocationCoordinate2D(latitude: last.latitude, longitude: last.longitude)))
            directions.transportType = .automobile
            directions.tollPreference = roads.avoidsTolls ? .avoid : .any
            directions.highwayPreference = roads.avoidsMotorways ? .avoid : .any
            do {
                let response = try await MKDirections(request: directions).calculate()
                try Task.checkCancellation()
                guard let route = response.routes.first, route.distance >= 1,
                      let distance = Int64(exactly: route.distance.rounded()),
                      (2...200_000).contains(route.polyline.pointCount) else { return .unavailable(.noRoute) }
                let duration = route.expectedTravelTime >= 1 ? Int64(exactly: route.expectedTravelTime.rounded()) : nil
                return .ready(
                    distanceMeters: distance,
                    durationSeconds: duration,
                    warnings: !route.advisoryNotices.isEmpty,
                    geometry: MapKitEvRouter.geometry(route.polyline)
                )
            } catch {
                if Task.isCancelled { return .unavailable(.cancelled) }
                return .unavailable(.noRoute)
            }
        }
        return await withTaskCancellationHandler {
            await request.value
        } onCancel: {
            request.cancel()
        }
    }

    private static func geometry(_ polyline: MKPolyline) -> [EvRoutePoint] {
        let count = polyline.pointCount
        guard count >= 2 else { return [] }
        let points = polyline.points()
        let step = max(1, count / maxGeometryPoints)
        var result: [EvRoutePoint] = []
        var index = 0
        while index < count {
            let coordinate = points[index].coordinate
            result.append(EvRoutePoint(latitude: coordinate.latitude, longitude: coordinate.longitude))
            index += step
        }
        let lastCoordinate = points[count - 1].coordinate
        if result.last.map({ $0.latitude != lastCoordinate.latitude || $0.longitude != lastCoordinate.longitude }) ?? true {
            result.append(EvRoutePoint(latitude: lastCoordinate.latitude, longitude: lastCoordinate.longitude))
        }
        return result
    }
}
