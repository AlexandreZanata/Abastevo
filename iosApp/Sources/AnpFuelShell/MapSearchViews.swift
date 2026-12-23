import AnpFuelCore
import SwiftUI

/// The search field over the map (Android `MapDiscoveryViewModel.search`): stations, chargers and Apple's places.
@MainActor
final class MapSearchSession: ObservableObject {
    @Published private(set) var scope: StationCatalogSearchModel.Scope?
    @Published private(set) var isSearching = false
    /// Why there is nothing to choose.
    @Published private(set) var status: String?
    @Published private(set) var chargers: [ChargingPlace] = []
    let stations = StationCatalogSearchModel(pageSize: MapSearchPolicy.directoryPageSize)
    let apple = MapPlaceSearchModel()

    enum Answer {
        case open(MapSearchSelection)
        case choose
    }

    func cancel() {
        scope = nil
        isSearching = false
        status = nil
        chargers = []
        stations.cancel()
        apple.cancel()
    }

    /// nil when the search found nothing or another one replaced it.
    func submit(
        _ text: String, on host: AppStateViewModel, services: MapServiceChoice, charging: ChargingFilter
    ) async -> Answer? {
        cancel()
        let request = stations.activeScope(for: text, on: host)
        guard !request.query.isEmpty else { return nil }
        scope = request
        isSearching = true
        let city = host.selectedMunicipality
        async let places: Void = apple.load(scope: request, city: city)
        if services.showsFuel { await stations.load(request, host: host, reset: true) }
        await places
        guard !Task.isCancelled, scope == request else { return nil }
        isSearching = false
        if services.showsCharging {
            chargers = MapSearchPolicy.chargingMatches(
                host.evCatalog.places, query: request.query, municipality: city, filter: charging
            )
        }
        let matches = stations.rows.map(MapSearchSelection.station) + chargers.map(MapSearchSelection.charging)
        var others = 0
        if case .loaded(let found) = apple.phase(for: request) { others = found.count }
        switch MapSearchPolicy.outcome(matches: matches.map { $0.coordinate != nil }, places: others) {
        case .route: return matches.first.map(Answer.open)
        case .choose: return .choose
        case .empty:
            status = stations.failure == nil
                ? String(localized: "android.map_no_results") : String(localized: "android.map_station_search_failed")
            return nil
        }
    }
}

/// What a search found, one row per place (Android `MapOverlayList`).
@MainActor
struct MapSearchResults: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var stations: StationCatalogSearchModel
    @ObservedObject var apple: MapPlaceSearchModel
    let scope: StationCatalogSearchModel.Scope
    let showStations: Bool
    /// nil leaves the chargers out.
    let chargers: [ChargingPlace]?
    let retry: () -> Void
    let onSelect: (MapSearchSelection) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // Stations are searched inside of a city.
            if showStations, scope.municipalityCode != nil { stationRows }
            if let chargers {
                ForEach(chargers) { place in
                    MapPlaceRow(choice: MapPlaceChoice(charger: place)) { onSelect(.charging(place)) }
                }
                if viewModel.evCatalog.snapshot == nil { note(String(localized: "android.charging_catalog_unavailable")) }
            }
            SectionTitle(text: String(localized: "map.search_apple_maps"))
                .padding(.horizontal, 16)
                .padding(.top, 12)
            appleRows
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private var stationRows: some View {
        if stations.isCurrent(scope) {
            if stations.showsLoadedFallback {
                note(String(localized: "android.server_station_cached"))
            } else if stations.failure != nil {
                note(String(localized: "android.map_station_search_failed"))
                retryButton
            }
            ForEach(stations.rows) { station in
                MapPlaceRow(choice: MapPlaceChoice(station: station)) { onSelect(.station(station)) }
            }
            if stations.isLoading {
                loading
            } else if stations.cursor != nil {
                Button(String(localized: "android.feed_load_more")) {
                    Task { await stations.load(scope, host: viewModel, reset: false) }
                }
                .buttonStyle(.abastevoWideText)
            } else if stations.rows.isEmpty, stations.failure == nil, chargers?.isEmpty ?? true {
                note(String(localized: "android.map_no_results"))
            }
        } else {
            loading
        }
    }

    @ViewBuilder private var appleRows: some View {
        switch apple.phase(for: scope) {
        case .idle, .loading: loading
        case .failed:
            note(String(localized: "map.search_apple_unavailable"))
            if !scope.offline { retryButton }
        case .loaded(let places):
            if places.isEmpty { note(String(localized: "android.map_no_results")) }
            ForEach(places) { place in
                MapPlaceRow(choice: MapPlaceChoice(place: place)) {
                    onSelect(.apple(title: place.title, coordinate: place.coordinate))
                }
            }
        }
    }

    private var retryButton: some View {
        Button(String(localized: "android.action_retry"), action: retry)
            .buttonStyle(.abastevoText)
            .padding(.horizontal, 16)
    }

    private var loading: some View {
        ProgressView()
            .frame(maxWidth: .infinity, minHeight: 48)
            .accessibilityLabel(String(localized: "android.map_search"))
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.bodyMedium)
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
    }
}

/// One row of a list of places.
struct MapPlaceChoice: Identifiable {
    let id: String
    let icon: Icon
    let title: String
    var address: String?
    let detail: String

    enum Icon {
        case station, charger, place
    }

    init(station: StationRecord) {
        id = station.id
        icon = .station
        title = StationText.display(station.name)
        address = StationText.address(station.address)?.street
        let known = MapStationRoute.pin(for: station) != nil
        let position = known ? MapPanelText.quality(station.pinTier) : String(localized: "android.map_location_unknown")
        detail = String(localized: "android.map_filter_fuel") + " - " + position
    }

    init(charger place: ChargingPlace) {
        id = place.id
        icon = .charger
        title = StationText.display(place.displayName)
        address = place.addressLine.flatMap { StationText.address($0)?.street }
        let position = place.coordinate == nil
            ? String(localized: "android.map_location_unknown") : String(localized: "android.map_location_charging_source")
        let kind = place.confirmedByTwoSources
            ? String(localized: "android.map_filter_charging") + " · " + String(localized: "android.charging_place_two_sources")
            : String(localized: "android.map_filter_charging")
        detail = kind + " - " + position
    }

    init(place: ApplePlaceMatch) {
        id = place.id.uuidString
        icon = .place
        title = place.title
        detail = place.address.flatMap { $0 == place.title ? nil : $0 } ?? String(localized: "map.search_apple_maps")
    }

    init(_ selection: MapSearchSelection) {
        switch selection {
        case .station(let station): self.init(station: station)
        case .charging(let place): self.init(charger: place)
        case .apple(let title, let point): self.init(place: ApplePlaceMatch(title: title, address: nil, coordinate: point))
        }
    }
}

/// Icon, name and what is known about the position. The chosen one is filled and has a check mark.
struct MapPlaceRow: View {
    @Environment(\.colorScheme) private var scheme
    let choice: MapPlaceChoice
    var isSelected = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(alignment: .top, spacing: 16) {
                icon.padding(.top, 2)
                VStack(alignment: .leading, spacing: 2) {
                    Text(choice.title).font(.bodyLarge).foregroundStyle(main)
                    if let address = choice.address {
                        Text(address).font(.bodySmall).foregroundStyle(support)
                    }
                    Text(choice.detail).font(.bodyMedium).foregroundStyle(support)
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                if isSelected { AbIcon("check").foregroundStyle(main) }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            .frame(minHeight: 48)
            .background(isSelected ? AbastevoTheme.accentContainer(scheme) : .clear)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(isSelected ? [.isButton, .isSelected] : .isButton)
    }

    private var main: Color { isSelected ? AbastevoTheme.onAccentContainer(scheme) : AbastevoTheme.primary(scheme) }
    private var support: Color { isSelected ? AbastevoTheme.onAccentContainer(scheme) : AbastevoTheme.muted(scheme) }

    @ViewBuilder private var icon: some View {
        switch choice.icon {
        case .station: MapPinImage(kind: .fuel, side: 24)
        case .charger: MapPinImage(kind: .charging, side: 24)
        case .place: AbIcon("location_on_outlined").foregroundStyle(support)
        }
    }
}

/// Bottom sheet with the stations to choose from (Android `MapStationPicker`).
struct MapPlacePicker<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let close: () -> Void
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(spacing: 8) {
            MapSheetHeader(title: title, close: close)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0, content: content)
                    .padding(.bottom, 16)
            }
        }
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.fraction(0.7), .large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
    }
}

/// The station symbols of Android's map.
struct MapPinImage: View {
    enum Kind { case fuel, charging }

    let kind: Kind
    var isSelected = false
    @ScaledMetric private var side: CGFloat

    init(kind: Kind, isSelected: Bool = false, side: CGFloat) {
        self.kind = kind
        self.isSelected = isSelected
        _side = ScaledMetric(wrappedValue: side)
    }

    var body: some View {
        Image(decorative: name)
            .resizable()
            .scaledToFit()
            .frame(width: side, height: side)
    }

    private var name: String {
        let base = kind == .fuel ? "ic_map_station_combustion" : "ic_map_station_electric"
        return isSelected ? base + "_selected" : base
    }
}
