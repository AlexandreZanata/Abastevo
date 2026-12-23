import AnpFuelCore
import MapKit
import SwiftUI

enum MapSearchSelection: Identifiable {
    case station(StationRecord)
    case charging(ChargingPlace)
    case apple(title: String, coordinate: EvCoordinate)

    var id: String {
        switch self {
        case .station(let station): return station.id
        case .charging(let place): return place.id
        case .apple(let title, let point): return "\(title)|\(point.latitude)|\(point.longitude)"
        }
    }

    var title: String {
        switch self {
        case .station(let station): return station.name
        case .charging(let place): return place.displayName
        case .apple(let title, _): return title
        }
    }

    var coordinate: EvCoordinate? {
        switch self {
        case .station(let station): return MapSearchPolicy.pin(for: station)
        case .charging(let place): return place.coordinate
        case .apple(_, let coordinate): return coordinate
        }
    }
}

struct ApplePlaceMatch: Identifiable {
    let id = UUID()
    let title: String
    let address: String?
    let coordinate: EvCoordinate
}

@MainActor
final class MapPlaceSearchModel: ObservableObject {
    enum Phase {
        case idle
        case loading
        case loaded([ApplePlaceMatch])
        case failed
    }

    @Published private(set) var phase = Phase.idle
    private var scope: StationCatalogSearchModel.Scope?
    private var search: MKLocalSearch?
    private var generation = UUID()

    func phase(for scope: StationCatalogSearchModel.Scope) -> Phase {
        self.scope == scope ? phase : .idle
    }

    func cancel() {
        generation = UUID()
        search?.cancel()
        search = nil
        scope = nil
        phase = .idle
    }

    func load(scope: StationCatalogSearchModel.Scope, city: Municipality?) async {
        cancel()
        self.scope = scope
        guard !scope.offline, scope.origin != ApiEnvironment.preview.origin,
              let query = MapSearchPolicy.appleQuery(scope.query, in: city) else {
            phase = .failed
            return
        }
        let token = generation
        phase = .loading
        do {
            try await Task.sleep(for: .milliseconds(300))
            guard active(token) else { return }
            let request = MKLocalSearch.Request()
            request.naturalLanguageQuery = query
            request.resultTypes = [.address, .pointOfInterest]
            let search = MKLocalSearch(request: request)
            self.search = search
            let response = try await search.start()
            guard active(token) else { return }
            let matches = response.mapItems.prefix(MapSearchPolicy.directoryPageSize).compactMap { item -> ApplePlaceMatch? in
                let point = item.placemark.coordinate
                let address = item.placemark.title
                guard let title = item.name ?? address, !title.isEmpty,
                      let coordinate = MapSearchPolicy.coordinate(latitude: point.latitude, longitude: point.longitude) else {
                    return nil
                }
                return ApplePlaceMatch(title: String(title.prefix(512)), address: address, coordinate: coordinate)
            }
            phase = .loaded(matches)
        } catch let error as MKError where error.code == .placemarkNotFound {
            if active(token) { phase = .loaded([]) }
        } catch {
            if active(token) { phase = .failed }
        }
        if generation == token { search = nil }
    }

    private func active(_ token: UUID) -> Bool { token == generation && !Task.isCancelled }
}

@MainActor
struct MapDiscoverySearchSheet: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    let showStations: Bool
    let showCharging: Bool
    let onFocus: (MapSearchSelection?) -> Void
    let onSelect: (MapSearchSelection) -> Void
    /// A destination already written for the driver to confirm: of a company trip, or of a station without a verified
    /// position. Only places are searched for it.
    var destination: String?

    @StateObject private var stations = StationCatalogSearchModel(pageSize: MapSearchPolicy.directoryPageSize)
    @StateObject private var apple = MapPlaceSearchModel()
    @State private var text = ""
    @State private var submittedQuery: String?
    @State private var refreshID = UUID()

    private struct Request: Hashable {
        let scope: StationCatalogSearchModel.Scope?
        let refreshID: UUID
    }

    private var activeScope: StationCatalogSearchModel.Scope? {
        submittedQuery.map { stations.activeScope(for: $0, on: viewModel) }
    }

    var body: some View {
        NavigationStack {
            CardPage {
                if let scope = activeScope, destination != nil || scope.municipalityCode == viewModel.selectedMunicipality?.ibgeCode {
                    let chargers = chargingMatches(scope: scope, city: viewModel.selectedMunicipality)
                    MapSearchResults(
                        viewModel: viewModel, stations: stations, apple: apple, scope: scope,
                        showStations: showStations && destination == nil,
                        chargers: showCharging && destination == nil ? chargers : nil, retry: submit, onSelect: onSelect
                    )
                } else {
                    EmptyStateCard(icon: "search", message: String(localized: "android.search_min_chars_hint"))
                }
            }
            .rootPageTitle(String(localized: "android.map_search"))
            .searchable(text: $text, placement: .navigationBarDrawer(displayMode: .always),
                        prompt: String(localized: "map.search_prompt"))
            .onSubmit(of: .search, submit)
            .onChange(of: text) { _, new in
                if StationDossierCodec.normalizedSearch(new) != submittedQuery {
                    submittedQuery = nil
                    stations.cancel()
                    apple.cancel()
                    onFocus(nil)
                }
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
                ToolbarItem(placement: .primaryAction) {
                    Button(String(localized: "android.map_search"), action: submit)
                        .disabled(StationDossierCodec.normalizedSearch(text).isEmpty)
                }
            }
            .onAppear {
                // A written address is searched at once, as on Android. The driver still picks the place.
                if text.isEmpty, let destination {
                    text = destination
                    submittedQuery = StationDossierCodec.normalizedSearch(destination)
                }
            }
            .task(id: Request(scope: activeScope, refreshID: refreshID)) {
                if let scope = activeScope, destination != nil {
                    await apple.load(scope: scope, city: nil)
                    return
                }
                let city = viewModel.selectedMunicipality
                guard let scope = activeScope, scope.municipalityCode == city?.ibgeCode else {
                    apple.cancel()
                    return
                }
                async let local: Void = apple.load(scope: scope, city: city)
                if showStations, city != nil {
                    await stations.load(scope, host: viewModel, reset: true, debounce: true)
                }
                if !Task.isCancelled, scope == activeScope {
                    focusSingleMatch(scope: scope, city: city)
                }
                await local
            }
            .onDisappear {
                stations.cancel()
                apple.cancel()
            }
        }
    }

    private func submit() {
        let clean = StationDossierCodec.normalizedSearch(text)
        guard !clean.isEmpty else { return }
        submittedQuery = clean
        refreshID = UUID()
    }

    private func chargingMatches(scope: StationCatalogSearchModel.Scope, city: Municipality?) -> [ChargingPlace] {
        guard showCharging else { return [] }
        return MapSearchPolicy.chargingMatches(
            viewModel.evCatalog.places, query: scope.query, municipality: city, filter: viewModel.evCatalog.filter
        )
    }

    private func focusSingleMatch(scope: StationCatalogSearchModel.Scope, city: Municipality?) {
        if showStations, city != nil {
            guard stations.isCurrent(scope), stations.failure == nil || stations.showsLoadedFallback, stations.cursor == nil else { return }
        }
        let fuelMatches = showStations ? stations.rows : []
        let chargers = chargingMatches(scope: scope, city: city)
        guard fuelMatches.count + chargers.count == 1 else { return }
        let selection = fuelMatches.first.map(MapSearchSelection.station) ?? chargers.first.map(MapSearchSelection.charging)
        if let selection, selection.coordinate != nil { onFocus(selection) }
    }
}
