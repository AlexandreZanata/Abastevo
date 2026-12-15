import SwiftUI
import MapKit
import AnpFuelCore
#if os(iOS) && canImport(UIKit)
import UIKit
#endif

private struct StationMapGroup: Identifiable {
    let id: String
    let coordinate: CLLocationCoordinate2D
    let stations: [StationRecord]

    var title: String {
        guard stations.count != 1 else { return stations[0].name }
        return String(localized: "android.map_cluster_title", defaultValue: "Cluster (\(stations.count.formatted()) stations)")
    }

    static func key(_ station: StationRecord) -> String {
        "\(station.latitude),\(station.longitude)"
    }

    static func group(_ rows: [StationRecord]) -> [Self] {
        Dictionary(grouping: rows, by: key).compactMap { key, rows -> Self? in
            guard let point = rows.first else { return nil }
            return Self(
                id: key, coordinate: CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude),
                stations: rows
            )
        }.sorted { $0.id < $1.id }
    }
}

/// Map tab with station pins, route preview, EV trip planner and saved places.
@MainActor
public struct MapRootView: View {
    @ObservedObject var viewModel: AppStateViewModel
    /// Without a pin, automatic framing follows the phone's region, which may be another country.
    private static let brazil = MapCameraPosition.region(MKCoordinateRegion(
        center: CLLocationCoordinate2D(latitude: -14.2, longitude: -52.0),
        span: MKCoordinateSpan(latitudeDelta: 42, longitudeDelta: 42)
    ))
    @State private var cameraPosition = Self.brazil
    @State private var visibleCamera: MapCamera?
    @State private var showEvSites = true
    @State private var showCombustionStations = true
    @State private var communityOnly = false
    @State private var source: MapStationSource = .anp
    @State private var visibleRegion: MKCoordinateRegion?
    @State private var selectedEvPlace: ChargingPlace?
    @State private var showSearch = false
    @State private var searchSelection: MapSearchSelection?
    @State private var searchFocus: MapSearchSelection?
    @State private var selectedPin: String?
    @State private var comparison: StationRecord?
    @State private var groupChoice: StationMapGroup?
    @State private var expanded = false
    @State private var recentering = false
    @State private var locationUnavailable = false
    @State private var showFilters = false
    @State private var pageAfterFilters: AppModalSheet?
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme

    public var body: some View {
        let rows = viewModel.sortedStations
        let stations = visibleStations(rows)
        let groups = StationMapGroup.group(stations)
        let chargers = showEvSites ? evPinsForMap(stations) : []
        let missing = rows.filter { MapStationRoute.pin(for: $0) == nil }.count
        NavigationStack(path: $viewModel.mapPath) {
            GeometryReader { proxy in
                mapSurface(stations: stations, groups: groups, chargers: chargers)
                    .overlay(alignment: .bottomTrailing) { floatingButtons }
                    .safeAreaInset(edge: .top, spacing: 0) { floatingSearch }
                    .safeAreaInset(edge: .bottom, spacing: 0) {
                        if let comparison {
                            StationMapPanel(
                                viewModel: viewModel, survey: viewModel.anpSurvey, seed: comparison,
                                source: $source, expanded: $expanded, close: clearSelection
                            )
                            .id(comparison.id)
                            .frame(height: panelHeight(proxy.size.height))
                            .mapPanel(scheme)
                        } else {
                            mapActions(missing: missing)
                        }
                    }
            }
            .onChange(of: viewModel.selectedMunicipality?.ibgeCode) { _, _ in resetMap() }
            .onChange(of: viewModel.snapshot.apiEnvironment) { _, _ in resetMap() }
            .onChange(of: viewModel.currentAccountIdOrNil) { _, _ in resetMap() }
            .onChange(of: groups.map(\.id), initial: true) { _, pins in
                if !pins.isEmpty && cameraPosition == Self.brazil { cameraPosition = .automatic }
            }
            .toolbar(.hidden, for: .navigationBar)
            .onChange(of: showCombustionStations) { _, enabled in if !enabled { clearSelection() } }
            .onChange(of: communityOnly) { _, _ in clearSelection() }
            .sheet(item: $groupChoice, onDismiss: {
                if comparison == nil { selectedPin = nil }
            }) { group in
                NavigationStack {
                    CardPage {
                        ForEach(group.stations) { station in
                            Button {
                                select(station)
                                groupChoice = nil
                            } label: {
                                FormCard(spacing: 2) {
                                    Text(station.name).font(.titleMedium)
                                    Text(station.address).font(.bodySmall).foregroundStyle(.secondary)
                                }
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .rootPageTitle(group.title)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            PageBackButton { groupChoice = nil }
                        }
                    }
                }
            }
            .sheet(item: $selectedEvPlace) { place in
                EvPlaceDetailSheet(app: viewModel, place: place, snapshot: viewModel.evCatalog.snapshot)
            }
            .sheet(isPresented: $showFilters, onDismiss: {
                // The root owns the next page, so the filters have to be gone before it opens.
                guard let page = pageAfterFilters else { return }
                pageAfterFilters = nil
                viewModel.activeSheet = page
            }) {
                MapFiltersSheet(
                    viewModel: viewModel,
                    applied: MapFilters(
                        source: source, stations: showCombustionStations, charging: showEvSites,
                        communityOnly: communityOnly, fuel: viewModel.snapshot.selectedFuel
                    ),
                    nextPage: $pageAfterFilters
                ) { filters in
                    source = filters.source
                    showCombustionStations = filters.stations
                    showEvSites = filters.charging
                    communityOnly = filters.communityOnly
                    viewModel.selectFuel(filters.fuel)
                }
                .abastevoDefaults()
            }
            .fullScreenCover(isPresented: $showSearch, onDismiss: completeMapSearchSelection) {
                MapDiscoverySearchSheet(
                    viewModel: viewModel, showStations: showCombustionStations || !showEvSites,
                    showCharging: showEvSites || !showCombustionStations,
                    onFocus: focusMapSearchResult, onSelect: { result in
                        searchSelection = result
                        showSearch = false
                    }
                )
            }
        }
    }

    private func isVisible(_ match: MapSearchSelection, stations: [StationRecord], chargers: [ChargingMapPoint]) -> Bool {
        switch match {
        case .station(let station):
            return stations.contains { $0.id == station.id }
        case .charging(let place):
            return chargers.contains { $0.place.id == place.id }
        case .apple:
            return false
        }
    }

    private func focusMapSearchResult(_ result: MapSearchSelection?) {
        searchFocus = result
        guard let point = result?.coordinate else { return }
        cameraPosition = .region(MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude),
            latitudinalMeters: 1000, longitudinalMeters: 1000
        ))
    }

    private func completeMapSearchSelection() {
        guard let result = searchSelection else { return }
        searchSelection = nil
        showMapSearchSelection(result)
    }

    private func showMapSearchSelection(_ result: MapSearchSelection) {
        clearSelection()
        focusMapSearchResult(result)
        switch result {
        case .station(let station):
            showCombustionStations = true
            select(station, preserveScale: false)
        case .charging(let place):
            selectedEvPlace = place
        case .apple(let title, let point):
            viewModel.navigationDestination = NavigationDestination(
                title: title, latitude: point.latitude, longitude: point.longitude
            )
        }
    }

    /// Admitted charger coordinates inside the visible map region (Android `ChargingMarkersSource`).
    private func evPinsForMap(_ pinStations: [StationRecord]) -> [ChargingMapPoint] {
        let center: EvCoordinate
        let latitudeDelta: Double
        let longitudeDelta: Double
        if let region = visibleRegion {
            center = EvCoordinate(latitude: region.center.latitude, longitude: region.center.longitude)
            latitudeDelta = region.span.latitudeDelta
            longitudeDelta = region.span.longitudeDelta
        } else if let device = viewModel.recentMapCoordinate(at: .now) {
            center = EvCoordinate(latitude: device.latitude, longitude: device.longitude)
            latitudeDelta = 0.3
            longitudeDelta = 0.3
        } else if let station = pinStations.first {
            center = EvCoordinate(latitude: station.latitude, longitude: station.longitude)
            latitudeDelta = 0.3
            longitudeDelta = 0.3
        } else {
            return []
        }
        return ChargingRules.pins(
            viewModel.evMapPoints, center: center, latitudeDelta: latitudeDelta, longitudeDelta: longitudeDelta, limit: 150
        )
    }

    private var floatingSearch: some View {
        VStack(alignment: .leading, spacing: 4) {
            Button { showSearch = true } label: {
                HStack(spacing: 14) {
                    AbIcon("search")
                    Text(String(localized: "android.map_search_hint")).font(.bodyLarge)
                    Spacer(minLength: 0)
                }
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .padding(.horizontal, 20)
                .frame(minHeight: 52)
                .background(AbastevoTheme.cardBackground(scheme), in: Capsule())
                .shadow(color: .black.opacity(0.18), radius: 4, y: 2)
                .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(String(localized: "android.map_search"))
            FlowRow(spacing: 8, lineSpacing: 4) {
                Button { viewModel.activeSheet = .locationPicker } label: {
                    floatingChip(viewModel.selectedMunicipality?.name.uppercased() ?? String(localized: "android.map_city_label")) {
                        AbIcon("location_on", size: 20).foregroundStyle(AbastevoTheme.accent(scheme))
                    }
                }
                .buttonStyle(.plain)
                Menu {
                    Picker(String(localized: "android.map_filter_source"), selection: $source) {
                        Text(String(localized: "android.map_source_anp")).tag(MapStationSource.anp)
                        Text(String(localized: "android.map_source_community")).tag(MapStationSource.community)
                    }
                } label: {
                    floatingChip(source == .anp ? String(localized: "android.map_source_anp") : String(localized: "android.map_source_community")) {
                        FuelIcon(viewModel.snapshot.selectedFuel, size: 22)
                    }
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.map_filter_source"))
                ActiveNavigationResumeButton(navigation: viewModel.navigation) {
                    viewModel.navigationDestination = $0
                }
                if viewModel.tripRecording.isCollecting {
                    Button { viewModel.activeSheet = .savedPlaces } label: {
                        Label(String(localized: "android.map25_recording_notification"), systemImage: "record.circle")
                    }
                    .buttonStyle(.abastevoOutlined)
                }
            }
        }
        .padding(.horizontal, 12)
        .padding(.top, 8)
    }

    private func floatingChip<Icon: View>(_ title: String, @ViewBuilder icon: () -> Icon) -> some View {
        HStack(spacing: 8) {
            icon()
            Text(title).font(.labelLarge).lineLimit(1)
            AbIcon("keyboard_arrow_down", size: 20)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 12)
        .frame(minHeight: 44)
        .background(AbastevoTheme.cardBackground(scheme), in: Capsule())
        .shadow(color: .black.opacity(0.18), radius: 4, y: 2)
        .contentShape(Capsule())
    }

    private func mapActions(missing: Int) -> some View {
        VStack(spacing: 8) {
            if missing > 0 { listOnlyNotice(missing) }
            HStack(spacing: 10) {
                Button { showFilters = true } label: {
                    HStack(spacing: 8) {
                        AbIcon("filter_alt", size: 20)
                        Text(String(localized: "android.map_filters")).lineLimit(1).minimumScaleFactor(0.6)
                    }
                    .frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoFilled)
                Button { viewModel.activeSheet = .mapDownloads } label: {
                    HStack(spacing: 8) {
                        AbIcon("download", size: 20)
                        Text(String(localized: "android.map_download")).lineLimit(1).minimumScaleFactor(0.6)
                    }
                    .frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOutlined)
            }
        }
        .padding(16)
        .mapPanel(scheme)
    }

    private func visibleStations(_ rows: [StationRecord]) -> [StationRecord] {
        guard showCombustionStations else { return [] }
        var pins = rows.filter { row in
            MapStationRoute.pin(for: row) != nil && (!communityOnly ||
                viewModel.communityObservation(stationId: row.id, product: viewModel.snapshot.selectedFuel) != nil)
        }
        // A search result or an in-progress city page refresh can leave the explicit pin outside the loaded page.
        if let comparison, !pins.contains(where: { $0.id == comparison.id }) {
            pins.append(comparison)
        }
        return pins
    }

    private func panelHeight(_ height: CGFloat) -> CGFloat {
        let fraction: CGFloat = expanded ? 0.78 : (height < 500 || typeSize.isAccessibilitySize ? 0.68 : 0.60)
        let requested = min(height * fraction, height - min(96, height / 3))
        return expanded || typeSize.isAccessibilitySize ? requested : min(requested, 315)
    }

    private func clearSelection() {
        selectedPin = nil
        comparison = nil
        groupChoice = nil
        expanded = false
    }

    private func resetMap() {
        clearSelection()
        cameraPosition = viewModel.sortedStations.contains { MapStationRoute.pin(for: $0) != nil } ? .automatic : Self.brazil
        visibleCamera = nil
        visibleRegion = nil
        searchFocus = nil
        searchSelection = nil
        selectedEvPlace = nil
        locationUnavailable = false
    }

    private func select(_ station: StationRecord, preserveScale: Bool = true) {
        guard MapStationRoute.pin(for: station) != nil else {
            clearSelection()
            viewModel.selectedStation = station
            return
        }
        comparison = station
        selectedPin = StationMapGroup.key(station)
        expanded = false
        if preserveScale, let camera = visibleCamera {
            cameraPosition = .camera(MapCamera(
                centerCoordinate: CLLocationCoordinate2D(latitude: station.latitude, longitude: station.longitude),
                distance: camera.distance, heading: camera.heading, pitch: camera.pitch
            ))
        }
    }

    private func mapSurface(
        stations: [StationRecord], groups: [StationMapGroup], chargers: [ChargingMapPoint]
    ) -> some View {
        Map(position: $cameraPosition, selection: $selectedPin) {
            ForEach(groups) { group in
                Annotation(group.title, coordinate: group.coordinate, anchor: .bottom) {
                    stationMapPin(group)
                }
                .tag(group.id)
            }
            ForEach(chargers) { point in
                Annotation(
                    point.place.displayName,
                    coordinate: CLLocationCoordinate2D(latitude: point.coordinate.latitude, longitude: point.coordinate.longitude)
                ) {
                    Button {
                        clearSelection()
                        selectedEvPlace = point.place
                    } label: {
                        VStack(spacing: 2) {
                            AbIcon("ev_station", size: 26)
                                .foregroundStyle(AbastevoTheme.accentLight)
                                .shadow(color: .white, radius: 1)
                            Text(point.place.maxPowerW.map(EvText.power) ?? String(localized: "map.electric"))
                                .font(.labelSmall)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 2)
                                .background(.ultraThinMaterial)
                                .clipShape(Capsule())
                        }
                    }
                    .accessibilityLabel(point.place.displayName)
                }
            }
            if let focus = searchFocus, let coordinate = focus.coordinate,
               !isVisible(focus, stations: stations, chargers: chargers) {
                let point = CLLocationCoordinate2D(latitude: coordinate.latitude, longitude: coordinate.longitude)
                Annotation(focus.title, coordinate: point) {
                    Button { showMapSearchSelection(focus) } label: {
                        Image(systemName: focus.icon)
                            .padding(9)
                            .background(.regularMaterial, in: Circle())
                    }
                    .accessibilityLabel(focus.title)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .onMapCameraChange(frequency: .onEnd) { context in
            visibleCamera = context.camera
            visibleRegion = context.region
        }
        .onChange(of: selectedPin) { _, id in
            guard let id, let group = groups.first(where: { $0.id == id }) else {
                clearSelection()
                return
            }
            if let comparison, group.stations.contains(where: { $0.id == comparison.id }) { return }
            if group.stations.count == 1 {
                select(group.stations[0])
            } else {
                comparison = nil
                groupChoice = group
            }
        }
    }

    private var floatingButtons: some View {
        VStack(alignment: .trailing, spacing: 12) {
            if locationUnavailable {
                Text(String(localized: "map.station.location_missing"))
                    .font(.bodySmall)
                    .padding(10)
                    .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 12))
            }
            Button { showFilters = true } label: { floatingIcon("layers") }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.map_filters"))
            Button {
                guard let request = viewModel.mapLocationRequest else { return }
                recentering = true
                locationUnavailable = false
                let city = viewModel.selectedMunicipality?.ibgeCode
                Task {
                    defer { recentering = false }
                    guard viewModel.mapLocationRequest == request else { return }
                    await viewModel.requestMapLocation()
                    guard !Task.isCancelled, viewModel.mapLocationRequest == request,
                          viewModel.selectedMunicipality?.ibgeCode == city else { return }
                    guard let coord = viewModel.recentMapCoordinate(at: .now) else {
                        locationUnavailable = true
                        return
                    }
                    cameraPosition = .region(MKCoordinateRegion(
                        center: coord, span: MKCoordinateSpan(latitudeDelta: 0.04, longitudeDelta: 0.04)
                    ))
                }
            } label: {
                floatingIcon("my_location")
            }
            .buttonStyle(.plain)
            .disabled(recentering)
            .accessibilityLabel(String(localized: "android.map_guidance_recenter"))
        }
        .padding(16)
    }

    private func floatingIcon(_ name: String) -> some View {
        AbIcon(name)
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(16)
            .background(AbastevoTheme.cardBackground(scheme), in: Circle())
            .shadow(color: .black.opacity(0.2), radius: 4, y: 2)
            .contentShape(Circle())
    }

    private func listOnlyNotice(_ count: Int) -> some View {
        Button { viewModel.activeSheet = .stations } label: {
            HStack(spacing: 8) {
                AbIcon("info", size: 18)
                Text(String(localized: "map.stations_without_pin", defaultValue: "Stations without a map pin: \(count.formatted()). Find them in the list."))
                    .font(.bodySmall)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("chevron_right", size: 20)
            }
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(String(localized: "map.show_list"))
    }

    private func stationMapPin(_ group: StationMapGroup) -> some View {
        let selected = selectedPin == group.id
        return ZStack(alignment: .topTrailing) {
            FuelIcon(viewModel.snapshot.selectedFuel, size: selected ? 40 : 28)
                .padding(selected ? 6 : 2)
                .background {
                    if selected {
                        Circle().fill(.white).overlay { Circle().strokeBorder(AbastevoTheme.ink, lineWidth: 2) }
                    }
                }
            if group.stations.count > 1 {
                Text(group.stations.count.formatted())
                    .font(.labelSmall)
                    .foregroundStyle(.white)
                    .padding(.horizontal, 5)
                    .padding(.vertical, 1)
                    .background(AbastevoTheme.ink, in: Capsule())
                    .offset(x: 8, y: -6)
            }
        }
        .shadow(color: .white, radius: 1)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(group.title)
        .accessibilityAddTraits(selected ? [.isSelected, .isButton] : [.isButton])
        .accessibilityAction { selectedPin = group.id }
    }
}

private extension View {
    /// White panel with rounded top corners over the map.
    func mapPanel(_ scheme: ColorScheme) -> some View {
        let shape = UnevenRoundedRectangle(topLeadingRadius: 28, topTrailingRadius: 28, style: .continuous)
        return frame(maxWidth: .infinity)
            .background(AbastevoTheme.cardBackground(scheme), in: shape)
            .clipShape(shape)
            .shadow(color: .black.opacity(0.15), radius: 6, y: -2)
    }
}

/// ANP or community, as two pills.
private struct StationSourcePills: View {
    @Binding var source: MapStationSource

    var body: some View {
        FlowRow {
            PillButton(title: String(localized: "android.map_source_anp"), selected: source == .anp) { source = .anp }
            PillButton(title: String(localized: "android.map_source_community"), selected: source == .community) { source = .community }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(String(localized: "android.map_filter_source"))
    }
}

private struct MapFilters {
    var source: MapStationSource
    var stations: Bool
    var charging: Bool
    var communityOnly: Bool
    var fuel: FuelProduct
}

/// What the map shows. Nothing changes until Apply.
private struct MapFiltersSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @State private var draft: MapFilters
    @Binding private var nextPage: AppModalSheet?
    let apply: (MapFilters) -> Void

    init(viewModel: AppStateViewModel, applied: MapFilters, nextPage: Binding<AppModalSheet?>, apply: @escaping (MapFilters) -> Void) {
        self.viewModel = viewModel
        _nextPage = nextPage
        _draft = State(initialValue: applied)
        self.apply = apply
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text(String(localized: "android.map_filters"))
                    .font(.titleLarge)
                    .accessibilityAddTraits(.isHeader)
                Spacer()
                Button { dismiss() } label: {
                    AbIcon("close").frame(minWidth: 48, minHeight: 48).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.action_dismiss"))
            }
            .padding(.leading, 24)
            .padding(.trailing, 12)
            .padding(.top, 20)
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    section(String(localized: "android.map_city_label")) {
                        Button { leave(for: .locationPicker) } label: {
                            SelectorCard(title: viewModel.municipalityLabel) {
                                AbIcon("search").foregroundStyle(AbastevoTheme.muted(scheme))
                            }
                        }
                        .buttonStyle(.plain)
                    }
                    section(String(localized: "android.map_filter_source")) {
                        StationSourcePills(source: $draft.source)
                        PillButton(
                            title: String(localized: "map.station.community_only"), icon: draft.communityOnly ? "check" : nil,
                            selected: draft.communityOnly
                        ) { draft.communityOnly.toggle() }
                    }
                    section(String(localized: "android.map_filter_service")) {
                        FlowRow {
                            PillButton(title: String(localized: "android.map_filter_fuel"), icon: "local_gas_station", selected: draft.stations) {
                                draft.stations.toggle()
                            }
                            PillButton(title: String(localized: "android.map_filter_charging"), icon: "ev_station", selected: draft.charging) {
                                draft.charging.toggle()
                            }
                        }
                    }
                    if draft.stations {
                        section(String(localized: "android.history_fuel_product_label")) {
                            FuelSelectorMenu(selected: draft.fuel) { draft.fuel = $0 }
                        }
                    }
                    RowDivider()
                    FlowRow {
                        PillButton(title: String(localized: "map.saved"), icon: "bookmark_border") { leave(for: .savedPlaces) }
                        PillButton(title: String(localized: "ev.catalog.title"), icon: "ev_station") { leave(for: .evExplore) }
                        PillButton(title: String(localized: "map.ev_route"), icon: "route_outlined") { leave(for: .evTripPlanner) }
                    }
                }
                .padding(.horizontal, 24)
                .padding(.vertical, 12)
            }
            RowDivider()
            HStack(spacing: 12) {
                Button { dismiss() } label: {
                    Text(String(localized: "android.action_cancel")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoOutlined)
                Button {
                    apply(draft)
                    dismiss()
                } label: {
                    Text(String(localized: "android.map_apply")).frame(maxWidth: .infinity)
                }
                .buttonStyle(.abastevoFilled)
            }
            .padding(.horizontal, 24)
            .padding(.vertical, 12)
        }
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
    }

    private func section<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
                .font(.titleSmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .accessibilityAddTraits(.isHeader)
            content()
        }
    }

    private func leave(for page: AppModalSheet) {
        nextPage = page
        dismiss()
    }
}

/// Non-modal station comparison. A single dossier read supplies all products and both sources.
@MainActor
private struct StationMapPanel: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var survey: AnpSurveyModel
    let seed: StationRecord
    @Binding var source: MapStationSource
    @Binding var expanded: Bool
    let close: () -> Void
    @StateObject private var dossier = StationDossierModel()
    @State private var retry = UUID()
    @State private var route: StationRecord?
    @State private var report: StationRecord?
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme

    private struct Read: Equatable {
        let origin: String
        let stationId: String
        let offline: Bool
        let retry: UUID
    }

    private struct Row: Identifiable {
        let product: FuelProduct
        let price: MapStationPrice
        let cached: Date?
        let downloaded: Bool

        var id: FuelProduct { product }
    }

    private var read: Read {
        Read(origin: viewModel.snapshot.apiEnvironment.origin, stationId: seed.id,
             offline: viewModel.isOfflineSimulation, retry: retry)
    }

    private var station: StationRecord { dossier.canonicalStation ?? seed }
    private var fuel: FuelProduct { viewModel.snapshot.selectedFuel }
    private var notFound: Bool { dossier.identityState == .notFound }
    private var canRoute: Bool { !notFound && MapStationRoute.pin(for: station) != nil }
    private var canContribute: Bool { !notFound && CommunityWire.isUuid(station.id) }
    private var saved: Bool { viewModel.visibleSavedMap.hasStation(station.id) }
    private var brand: String {
        let name = station.brand.trimmingCharacters(in: .whitespacesAndNewlines)
        return name.isEmpty ? String(localized: "android.station_brand_unknown") : name
    }
    private var address: String {
        let text = station.address.split(separator: ",").map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }.joined(separator: ", ")
        return text.isEmpty ? String(localized: "android.station_missing_address") : text
    }

    var body: some View {
        let local = survey.stationWeekPrices(cnpj: station.cnpj)
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                header
                TimelineView(.periodic(from: .now, by: 1)) { tick in
                    let now = max(tick.date, Date())
                    let rows = prices(local: local, now: now)
                    let current = rows.first { $0.product == fuel }
                    VStack(alignment: .leading, spacing: 10) {
                        VStack(alignment: .leading, spacing: 4) {
                            if let legal = dossier.identity?.secondaryLegalName { Text(legal) }
                            Text(address)
                            Text(([brand] + [distance(at: now)].compactMap { $0 }.map {
                                String(localized: "android.station_straight_line", defaultValue: "\($0.formatted()) m straight-line distance")
                            }).joined(separator: " · "))
                        }
                        .font(.bodyMedium)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        VStack(alignment: .leading, spacing: 8) {
                            Text(String(localized: "android.map_sheet_price_source"))
                                .font(.titleSmall)
                                .foregroundStyle(AbastevoTheme.muted(scheme))
                            StationSourcePills(source: $source)
                            primaryPrice(current, now: now)
                        }
                        .padding(12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
                        HStack(alignment: .top, spacing: 8) {
                            AbIcon("location_on", size: 18)
                            Text(canRoute ? station.pinTier.localizedLabel : String(localized: "map.route.destination_unverified"))
                        }
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        actions
                        details(rows, current: current)
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.bottom, 16)
        }
        .scrollBounceBehavior(.basedOnSize)
        .accessibilityAction(.escape) {
            if expanded { expanded = false } else { close() }
        }
        .task(id: seed.id) { await viewModel.refreshAuthorizedMapLocation() }
        .task(id: read) {
            do { try await Task.sleep(for: .milliseconds(100)) } catch { return }
            guard !Task.isCancelled else { return }
            await dossier.load(seed, on: viewModel)
        }
        .pageCover(item: $route) { target in
            NativeRouteSheetView(viewModel: viewModel, station: target, source: source)
        }
        .pageCover(item: $report, onDismiss: { retry = UUID() }) { target in
            CapturePriceSheetView(viewModel: viewModel, station: target)
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button { expanded.toggle() } label: {
                Capsule()
                    .fill(AbastevoTheme.muted(scheme))
                    .frame(width: 32, height: 4)
                    .frame(maxWidth: .infinity, minHeight: 28)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(expanded ? String(localized: "android.station_collapse") : String(localized: "android.station_expand"))
            HStack(spacing: 12) {
                AbIcon("local_gas_station", size: 20)
                    .foregroundStyle(AbastevoTheme.accent(scheme))
                    .padding(9)
                    .background(
                        scheme == .dark ? Color(red: 0.071, green: 0.2, blue: 0.122) : Color(red: 0.867, green: 0.961, blue: 0.902),
                        in: RoundedRectangle(cornerRadius: 12, style: .continuous)
                    )
                Text(String(localized: "android.map_filter_fuel"))
                    .font(.titleSmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                    .frame(maxWidth: .infinity, alignment: .leading)
                Button(action: close) {
                    AbIcon("close").frame(minWidth: 48, minHeight: 48).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.feed_close"))
            }
            Text(station.name)
                .font(.titleLarge)
                .accessibilityAddTraits(.isHeader)
        }
        .contentShape(Rectangle())
        .simultaneousGesture(DragGesture(minimumDistance: 24).onEnded { drag in
            if abs(drag.translation.height) > abs(drag.translation.width) {
                expanded = drag.translation.height < 0
            }
        })
    }

    private func distance(at now: Date) -> Int? {
        guard canRoute, let fix = viewModel.recentMapCoordinate(at: now) else { return nil }
        let start = CLLocation(latitude: fix.latitude, longitude: fix.longitude)
        let metres = start.distance(from: CLLocation(latitude: station.latitude, longitude: station.longitude))
        guard metres.isFinite, metres >= 0 else { return nil }
        return Int(metres)
    }

    private func prices(local: [AnpStationWeekPrice], now: Date) -> [Row] {
        guard !notFound, dossier.matches(seed: seed, origin: read.origin) else { return [] }
        return FuelProduct.allCases.compactMap { product in
            switch source {
            case .anp:
                if let week = survey.displayWeek,
                   let price = MapStationPrice.downloaded(local, product: product, week: week) {
                    return Row(product: product, price: price, cached: nil, downloaded: true)
                }
                guard let official = dossier.officialRead,
                      let price = MapStationPrice.official(official.prices, product: product, week: survey.displayWeek)
                else { return nil }
                switch official.source {
                case .live: return Row(product: product, price: price, cached: nil, downloaded: false)
                case .cached(let date): return Row(product: product, price: price, cached: date, downloaded: false)
                case .anpDownload: return nil
                }
            case .community:
                guard let price = MapStationPrice.community(dossier.community[product], now: now) else { return nil }
                return Row(product: product, price: price, cached: nil, downloaded: false)
            }
        }
    }

    @ViewBuilder
    private func primaryPrice(_ row: Row?, now: Date) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(fuel.localizedName).font(.titleSmall)
            if let row {
                Text(amount(row)).font(.headlineSmall)
                dateAndCondition(row)
            } else if dossier.priceState == .loading {
                ProgressView(String(localized: "android.map_sheet_loading_price"))
            } else if notFound {
                Text(String(localized: "station.dossier.not_found"))
            } else if dossier.priceState == .unavailable {
                Text(String(localized: "android.map_sheet_price_load_failed"))
                Button(String(localized: "android.feed_retry")) { retry = UUID() }.buttonStyle(.abastevoText)
            } else if source == .community, let quote = dossier.community[fuel], quote.availability == .disputed {
                Text(String(localized: "station.dossier.community_disputed"))
            } else if source == .community, let quote = dossier.community[fuel],
                      quote.freshness == "STALE" || quote.expiryDate.map({ $0 <= now }) == true {
                Text(String(localized: "station.dossier.community_expired"))
            } else {
                Text(String(localized: "android.map_sheet_no_price"))
            }
        }
    }

    private func amount(_ row: Row) -> String {
        let unit = row.product == .cng ? "m³" : row.product.shortUnitLabel
        return AbastevoTheme.formatBrlMilli(row.price.amountMilli) + " / " + unit
    }

    private func dateAndCondition(_ row: Row) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text([row.price.observedDay.map(AnpWeekText.day) ?? String(localized: "android.station_date_unknown"),
                  PriceConditionKind.standard.localizedLabel].joined(separator: " · "))
            if let date = row.cached {
                Text(viewModel.cachedLabel(date))
            }
            if let week = row.price.week {
                if row.downloaded { Text(String(localized: "map.station.downloaded")) }
                if week.endIso < AnpCalendar.localTodayIso() {
                    Text(String(localized: "android.station_past_survey")).bold()
                }
                Text(String(format: String(localized: "android.prices_survey_week_label"), AnpWeekText.range(week)))
            }
        }
        .font(.bodySmall)
        .foregroundStyle(.secondary)
    }

    private var actions: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: 8)) : AnyLayout(HStackLayout(spacing: 8))
        return VStack(spacing: 8) {
            Button { route = station } label: {
                actionLabel("navigation", String(localized: "android.map_route_go"))
            }
            .buttonStyle(.abastevoFilled)
            .disabled(!canRoute)
            layout {
                Button { viewModel.selectedStation = station } label: {
                    actionLabel("storefront_outlined", String(localized: "android.map_sheet_profile"))
                }
                .buttonStyle(.abastevoOutlined)
                Button { report = station } label: {
                    actionLabel("edit", String(localized: "android.map_sheet_report"))
                }
                .buttonStyle(.abastevoOutlined)
                .disabled(!canContribute)
            }
            Button { viewModel.toggleSavedStation(station) } label: {
                HStack(spacing: 8) {
                    AbIcon(saved ? "bookmark" : "bookmark_border", size: 20)
                    Text(saved ? String(localized: "android.map25_favorite_remove") : String(localized: "android.map25_favorite_add"))
                        .font(.labelLarge)
                }
                .foregroundStyle(AbastevoTheme.accent(scheme))
                .frame(maxWidth: .infinity, minHeight: 48)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(!canRoute || viewModel.currentSavedMapScope == nil)
            if let message = viewModel.savedMapMessage {
                Text(message).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
    }

    private func actionLabel(_ icon: String, _ title: String) -> some View {
        HStack(spacing: 8) {
            AbIcon(icon, size: 20)
            Text(title)
        }
        .frame(maxWidth: .infinity)
    }

    @ViewBuilder
    private func details(_ rows: [Row], current: Row?) -> some View {
        RowDivider()
        if let current { tankCost(current) }
        Text(String(localized: "android.station_more_prices")).font(.titleMedium).accessibilityAddTraits(.isHeader)
        let others = rows.filter { $0.product != fuel }
        if others.isEmpty {
            if dossier.priceState == .loading {
                ProgressView(String(localized: "android.map_sheet_loading_price"))
            } else if dossier.priceState == .unavailable && current == nil {
                Text(String(localized: "android.map_sheet_price_load_failed"))
            } else {
                Text(String(localized: "android.station_no_other_prices"))
            }
        }
        ForEach(others) { row in
            Button { viewModel.selectFuel(row.product) } label: {
                VStack(alignment: .leading) {
                    Text(row.product.localizedName).font(.titleSmall)
                    Text(amount(row)).font(.bodyLarge)
                    dateAndCondition(row)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .buttonStyle(.plain)
            Divider()
        }
    }

    private func tankCost(_ row: Row) -> some View {
        ForEach(viewModel.snapshot.vehicles) { vehicle in
            if let total = MapStationPrice.tankMilli(vehicle: vehicle, product: row.product, unitMilli: row.price.amountMilli) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(String(localized: "android.home_tank_fill_cost_title")).font(.titleSmall)
                    let capacity = (Decimal(vehicle.tankCapacityMilliLiters) / 1_000).formatted()
                    Text(String(format: String(localized: "android.home_tank_fill_cost_vehicle_format"), vehicle.name, capacity))
                    Text((Decimal(total) / 1_000).formatted(.currency(code: "BRL").precision(.fractionLength(3))))
                        .font(.titleMedium.monospacedDigit())
                }
                .accessibilityElement(children: .combine)
            }
        }
    }
}

@MainActor
public struct NativeRouteSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    let station: StationRecord
    let source: MapStationSource
    @State private var destination: NavigationDestination?

    init(viewModel: AppStateViewModel, station: StationRecord, source: MapStationSource = .anp) {
        self.viewModel = viewModel
        self.station = station
        self.source = source
    }

    public var body: some View {
        Group {
            if let destination {
                ActiveNavigationSheetView(viewModel: viewModel, destination: destination)
            } else {
                NavigationStack {
                    Group {
                        if station.pinTier.allowsMapPin, MapStationRoute.pin(for: station) != nil {
                            ProgressView(String(localized: "android.map_route_checking_entrance"))
                        } else {
                            ContentUnavailableView(
                                String(localized: "map.route.destination_unverified"), systemImage: "location.slash"
                            )
                        }
                    }
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            PageBackButton { dismiss() }
                        }
                    }
                }
            }
        }
        .task(id: station.id) {
            guard let pin = MapStationRoute.pin(for: station), destination == nil else { return }
            let origin = viewModel.snapshot.apiEnvironment
            let owner = viewModel.currentAccountIdOrNil
            let entrance = try? await viewModel.socialReadClient().reviewedEntrance(for: station, source: source)
            guard !Task.isCancelled, viewModel.snapshot.apiEnvironment == origin,
                  owner == viewModel.currentAccountIdOrNil else { return }
            let point = entrance ?? pin
            destination = NavigationDestination(
                title: station.name, latitude: point.latitude, longitude: point.longitude,
                allowsWaze: true, approximateEntrance: entrance == nil
            )
        }
        .onChange(of: viewModel.snapshot.apiEnvironment) { _, _ in dismiss() }
        .onChange(of: viewModel.currentAccountIdOrNil) { _, _ in dismiss() }
    }
}
