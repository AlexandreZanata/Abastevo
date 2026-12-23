import Foundation

/// Tolls of the map (B-BR-MAP-TOLL-01). Swift port of Android `MapTollLayer.kt` and of the toll part of
/// `MapDiscoveryViewModel.kt`. Zero postfix unwrap operators anywhere in this file.

/// Where the map looks. `zoom` counts like Android's engine: 256 points hold the world at zoom 0.
public struct MapTollCamera: Equatable, Sendable {
    /// The zoom used while the map reports no size yet.
    public static let fallbackZoom = 13
    public let latitude: Double
    public let longitude: Double
    public let zoom: Int

    public init(latitude: Double, longitude: Double, zoom: Int = MapTollCamera.fallbackZoom) {
        self.latitude = latitude
        self.longitude = longitude
        self.zoom = zoom
    }

    /// MapKit reports how much of the world is visible instead of a zoom.
    public init(latitude: Double, longitude: Double, longitudeSpan: Double, viewWidth: Double) {
        let world = 360.0 * viewWidth / 256.0
        let known = longitudeSpan.isFinite && longitudeSpan > 0 && viewWidth.isFinite && viewWidth > 0
        self.init(
            latitude: latitude, longitude: longitude,
            zoom: known ? max(0, Int(log2(world / longitudeSpan).rounded(.down))) : Self.fallbackZoom
        )
    }
}

public enum MapTollLayer {
    /// Below this zoom a state is on screen and the pins would only hide the roads.
    public static let minZoom = 9
    /// Pins drawn at once around the camera.
    public static let maxInView = 150
    /// Half the diagonal of a phone screen at zoom 0, in metres; it halves with every zoom step.
    private static let viewRadiusAtZoomZero = 74_000_000.0
    private static let metersPerDegree = 111_195.0

    /// The nearest tolls the camera can show, or none while the map is too far out.
    public static func tolls(_ tolls: [Toll], in camera: MapTollCamera) -> [Toll] {
        guard camera.zoom >= minZoom else { return [] }
        let radius = viewRadiusAtZoomZero / Double(1 << min(camera.zoom, 20))
        let lonScale = metersPerDegree * cos(camera.latitude * .pi / 180.0)
        return tolls
            .map { toll -> (toll: Toll, distance: Double) in
                (toll, hypot((toll.longitude - camera.longitude) * lonScale, (toll.latitude - camera.latitude) * metersPerDegree))
            }
            .filter { $0.distance <= radius }
            .sorted { $0.distance < $1.distance }
            .prefix(maxInView)
            .map(\.toll)
    }
}

/// The toll whose sheet is open. `roadOperator` arrives after the toll and may be unknown.
public struct MapTollSelection: Identifiable, Equatable, Sendable {
    public var id: String { toll.id }
    public let toll: Toll
    public let roadOperator: RoadOperator?
    public let attribution: String?
    public let freeFlowDueDays: Int?

    public init(toll: Toll, roadOperator: RoadOperator? = nil, attribution: String? = nil, freeFlowDueDays: Int? = nil) {
        self.toll = toll
        self.roadOperator = roadOperator
        self.attribution = attribution
        self.freeFlowDueDays = freeFlowDueDays
    }
}

public struct MapTollsState: Equatable, Sendable {
    public internal(set) var isShown = true
    /// Tolls of the planned route first, then the nearest ones of the view.
    public internal(set) var pins: [Toll] = []
    public internal(set) var selection: MapTollSelection?

    public init() {}
}

/// The toll layer is an extra of the map: when it fails, the stations stay as they are.
@MainActor
public final class MapTollsEngine {
    public private(set) var state = MapTollsState() {
        didSet { if state != oldValue { onChange?(state) } }
    }
    public var onChange: ((MapTollsState) -> Void)?

    private let repository: any RoadCostReading
    private var camera: MapTollCamera?
    private var nearby: [Toll] = []
    private var onRoute: [Toll] = []
    private var reading: Task<Void, Never>?
    private var refresh: Task<Void, Never>?
    private var detail: Task<Void, Never>?

    public init(repository: any RoadCostReading) {
        self.repository = repository
    }

    /// The map stopped moving here.
    public func show(_ camera: MapTollCamera) {
        self.camera = camera
        load()
    }

    /// The toll layer is its own choice and never hides stations.
    public func setShown(_ shown: Bool) {
        guard state.isShown != shown else { return }
        state.isShown = shown
        if shown {
            load()
        } else {
            state.selection = nil
            draw(nearby: [])
        }
    }

    /// Tolls of the planned route stay on the map at any zoom while the route is open.
    public func setRouteTolls(_ tolls: [Toll]) {
        guard tolls != onRoute else { return }
        onRoute = tolls
        draw(nearby: nearby)
    }

    public func select(_ toll: Toll) {
        detail?.cancel()
        state.selection = MapTollSelection(toll: toll)
        detail = Task { [weak self, repository] in
            let directory = await repository.operators()
            let attribution = await repository.tolls().attribution
            guard let self, !Task.isCancelled, self.state.selection?.toll == toll else { return }
            self.state.selection = MapTollSelection(
                toll: toll, roadOperator: directory.operatorOf(toll), attribution: attribution,
                freeFlowDueDays: directory.freeFlowDueDays
            )
        }
    }

    public func clearSelection() {
        detail?.cancel()
        state.selection = nil
    }

    private func load() {
        guard state.isShown, camera != nil else { return }
        reading?.cancel()
        reading = Task { [weak self, repository] in
            let catalog = await repository.tolls()
            guard !Task.isCancelled else { return }
            self?.drawInView(catalog.tolls)
        }
        // Moving the map again must not restart a download that is already on its way.
        guard refresh == nil else { return }
        refresh = Task { [weak self, repository] in
            if await repository.refreshIfDue() {
                let catalog = await repository.tolls()
                self?.drawInView(catalog.tolls)
            }
            self?.refresh = nil
        }
    }

    private func drawInView(_ tolls: [Toll]) {
        guard state.isShown, let camera else { return }
        draw(nearby: MapTollLayer.tolls(tolls, in: camera))
    }

    private func draw(nearby tolls: [Toll]) {
        nearby = tolls
        guard state.isShown else {
            state.pins = []
            return
        }
        var seen = Set<String>()
        state.pins = (onRoute + tolls).filter { seen.insert($0.id).inserted }
    }

    /// Everything already asked has an answer.
    func settle() async {
        await reading?.value
        await refresh?.value
        await detail?.value
    }
}
