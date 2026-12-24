import AnpFuelCore
import MapKit
import SwiftUI

/// The view of the map when its tab closed. Android keeps its map alive above the tabs.
struct MapKeptView {
    var query: String
    var camera: MapCamera?
    var region: MKCoordinateRegion?
    var framesStations: Bool
    var station: StationRecord?
    var charger: ChargingPlace?
    var isExpanded: Bool
}

/// What the map knows beyond the stations of the city. Memory only: where a person looked is never stored or logged.
@MainActor
final class MapSessionModel: ObservableObject {
    /// Android asks for this many stations around the middle of the map.
    private static let areaLimit = 100

    /// The stations around the middle of the map, also of the next city.
    @Published private(set) var nearby: [StationRecord] = []
    /// The recenter button was used, so the map may show the person's own position.
    @Published var showsPosition = false

    private struct Scope: Equatable {
        let city: String?
        let account: String?
        let origin: ApiEnvironment

        @MainActor
        init(_ host: AppStateViewModel) {
            city = host.selectedMunicipality?.ibgeCode
            account = host.currentAccountIdOrNil
            origin = host.snapshot.apiEnvironment
        }
    }

    /// Which pins are shown is the person's choice in any city, so it outlives the view.
    private(set) var filters: MapFilters?
    private let area = MapAreaSearch()
    private var reader: AbastevoHttpClient?
    private var scope: Scope?
    private var kept: MapKeptView?

    init() {
        area.onChange = { [weak self] rows in self?.nearby = rows }
    }

    /// nil on the first visit, and after another city, account or server was chosen on another tab.
    func keptView(for host: AppStateViewModel) -> MapKeptView? {
        scope == Scope(host) ? kept : nil
    }

    /// The map is on screen. Stations of an earlier city, account or server leave.
    func open(on host: AppStateViewModel) {
        let now = Scope(host)
        guard scope != now else { return }
        scope = now
        kept = nil
        showsPosition = false
        area.clear()
    }

    /// The missions map changes the same choice.
    func choose(_ services: MapServiceChoice) {
        var changed = filters ?? MapFilters()
        changed.services = services
        filters = changed
    }

    /// The person opened another tab.
    func leave(_ view: MapKeptView, filters: MapFilters, on host: AppStateViewModel) {
        scope = Scope(host)
        kept = view
        self.filters = filters
        showsPosition = false
        area.stop()
    }

    /// The map stopped here. At most one read runs, 300 ms after the last movement.
    func search(_ region: MKCoordinateRegion, width: CGFloat, on host: AppStateViewModel) {
        open(on: host)
        let origin = host.snapshot.apiEnvironment
        guard !host.isOfflineSimulation, origin != .preview else { return }
        let camera = MapTollCamera(
            latitude: region.center.latitude, longitude: region.center.longitude,
            longitudeSpan: region.span.longitudeDelta, viewWidth: Double(width)
        )
        guard let center = MapSearchArea(camera) else { return }
        let api = client(for: origin)
        area.show(center) { place in
            let matches = try await api.nearbyStations(
                latitude: place.latitude, longitude: place.longitude, radiusMeters: place.radiusMeters, limit: Self.areaLimit
            )
            return matches.map(\.station)
        }
    }

    private func client(for origin: ApiEnvironment) -> AbastevoHttpClient {
        if let reader, reader.environment == origin { return reader }
        let fresh = AbastevoHttpClient(environment: origin)
        reader = fresh
        return fresh
    }
}

/// Reads the rest of the city while the map is on screen and keeps the view for the next visit.
struct MapVisit: ViewModifier {
    @ObservedObject var viewModel: AppStateViewModel
    let leave: () -> Void

    private struct Read: Equatable {
        let city: String?
        let state: PublicReadState
        let offline: Bool
    }

    private var read: Read {
        Read(
            city: viewModel.selectedMunicipality?.ibgeCode, state: viewModel.stationReadState, offline: viewModel.isOfflineSimulation
        )
    }

    func body(content: Content) -> some View {
        content
            .onAppear { viewModel.mapSession.open(on: viewModel) }
            .onDisappear {
                // A page over the map may also end up here.
                if viewModel.selectedTab != .map { leave() }
            }
            .task(id: read) {
                if viewModel.stationReadState == .loaded { await viewModel.loadWholeCity() }
            }
    }
}
