import AnpFuelCore
import MapKit
import SwiftUI

private struct StationMapGroup: Identifiable {
    let id: String
    let coordinate: CLLocationCoordinate2D
    let stations: [StationRecord]

    var title: String {
        guard stations.count != 1 else { return StationText.display(stations[0].name) }
        return String(localized: "android.map_cluster_title", defaultValue: "Cluster (\(stations.count) stations)")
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

    /// Room for every station, about 1.5 km for a single one.
    static func frame(_ groups: [Self]) -> MapCameraPosition? {
        let points = groups.map { MKMapPoint($0.coordinate) }
        guard let left = points.map(\.x).min(), let right = points.map(\.x).max(),
              let top = points.map(\.y).min(), let bottom = points.map(\.y).max() else { return nil }
        return .framing(MKMapRect(x: left, y: top, width: right - left, height: bottom - top), margin: 5_000)
    }
}

/// A list to choose a station from: the answer of a search, a group on the map or everything in view.
private struct MapPickerList: Identifiable {
    enum Rows {
        case search
        case places([MapSearchSelection])
    }

    let id = UUID()
    let title: String
    let rows: Rows
}

/// Map tab (Android `MapScreen.kt`): search and filters over Apple's map, the station panel and the way to a route.
@MainActor
public struct MapRootView: View {
    @ObservedObject var viewModel: AppStateViewModel
    /// Without a pin, automatic framing follows the phone's region, which may be another country.
    private static let brazil = MapCameraPosition.region(MKCoordinateRegion(
        center: CLLocationCoordinate2D(latitude: -14.2, longitude: -52.0),
        span: MKCoordinateSpan(latitudeDelta: 42, longitudeDelta: 42)
    ))
    @ObservedObject private var tolls: MapTollsModel
    @StateObject private var search = MapSearchSession()
    @State private var query = ""
    @State private var cameraPosition = Self.brazil
    /// The camera keeps the stations in view until the person or a choice moves it. MapKit's automatic camera would also
    /// make room for tolls, and each wider view brings more of them.
    @State private var framesStations = true
    @State private var visibleCamera: MapCamera?
    @State private var visibleRegion: MKCoordinateRegion?
    @State private var filters: MapFilters
    @State private var showFilters = false
    @State private var filterExit: MapFilterExit?
    /// Filters left open for a new city.
    @State private var heldFilters: (filters: MapFilters, fuel: FuelProduct)?
    @State private var selectedPin: String?
    @State private var comparison: StationRecord?
    @State private var selectedEvPlace: ChargingPlace?
    @State private var focusedPrice: FocusedStationPrice?
    @State private var chargerPrice: String?
    @State private var expanded = false
    @State private var picker: MapPickerList?
    @State private var chosen: MapSearchSelection?
    @State private var route: StationRecord?
    @State private var planning = false
    @State private var suggesting = false
    @State private var recentering = false
    @State private var locationUnavailable = false
    @AppStorage("map-offline-dismissed") private var dismissedRegions = ""
    @ScaledMetric(relativeTo: .body) private var controlsInset: CGFloat = 124
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme

    init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        let tolls = viewModel.roadCosts.mapTolls
        _tolls = ObservedObject(wrappedValue: tolls)
        _filters = State(initialValue: MapFilters(tolls: tolls.state.isShown))
    }

    private var source: MapStationSource { filters.source }
    private var hasPanel: Bool { comparison != nil || selectedEvPlace != nil }

    public var body: some View {
        let rows = viewModel.sortedStations
        let stations = visibleStations(rows)
        let groups = StationMapGroup.group(stations)
        let chargers = filters.services.showsCharging ? evPinsForMap(stations) : []
        let missing = rows.filter { MapStationRoute.pin(for: $0) == nil }.count
        NavigationStack(path: $viewModel.mapPath) {
            GeometryReader { proxy in
                mapSurface(groups: groups, chargers: chargers)
                    .overlay(alignment: .bottomTrailing) { floatingButtons }
                    .safeAreaInset(edge: .bottom, spacing: 0) {
                        bottomPanel(proxy.size, stations: stations, chargers: chargers)
                    }
                    // A fixed place for the controls: opening their details never moves the map.
                    .safeAreaInset(edge: .top, spacing: 0) {
                        Color.clear.frame(height: hasPanel ? 0 : controlsInset).allowsHitTesting(false)
                    }
                    .overlay(alignment: .top) {
                        if !hasPanel { controls(missing: missing, maxHeight: proxy.size.height * 0.45) }
                    }
            }
            .ignoresSafeArea(.keyboard, edges: .bottom)
            .toolbar(.hidden, for: .navigationBar)
            .onChange(of: groups.map(\.id), initial: true) { _, _ in
                if framesStations, let all = StationMapGroup.frame(groups) { cameraPosition = all }
            }
            .modifier(MapResetTriggers(viewModel: viewModel, reset: resetMap))
            .sheet(isPresented: $showFilters, onDismiss: leaveFilters) {
                filterSheet(chargingGap: viewModel.evCatalog.snapshot != nil && chargers.isEmpty)
            }
            .sheet(item: $picker, onDismiss: finishChoice) { list in pickerSheet(list) }
            .fullScreenCover(item: $route) { station in
                NativeRouteSheetView(viewModel: viewModel, station: station, source: source).abastevoDefaults()
            }
            .fullScreenCover(isPresented: $planning) {
                ActiveNavigationSheetView(viewModel: viewModel, destination: nil, region: visibleRegion).abastevoDefaults()
            }
            .pageCover(isPresented: $suggesting) { SuggestStationSheetView(viewModel: viewModel, chargingSite: true) }
            .onChange(of: viewModel.activeSheet == nil) { _, closed in if closed { reopenFilters() } }
        }
    }

    // MARK: Controls

    private func controls(missing: Int, maxHeight: CGFloat) -> some View {
        VStack(spacing: 0) {
            MapControlsCard(
                viewModel: viewModel, survey: viewModel.anpSurvey, search: search, text: $query, source: $filters.source,
                missing: missing, maxHeight: maxHeight, submit: submitSearch, planRoute: { planning = true }
            ) {
                ActiveNavigationResumeButton(navigation: viewModel.navigation, scope: viewModel.currentSavedMapScope) {
                    viewModel.navigationDestination = $0
                }
                if viewModel.tripRecording.isCollecting {
                    Button { viewModel.activeSheet = .savedPlaces } label: {
                        MapPillLabel(title: String(localized: "android.map25_recording_notification")) {
                            AbIcon("radio_button_checked", size: 20).foregroundStyle(AbastevoTheme.error(scheme))
                        }
                    }
                    .buttonStyle(.plain)
                }
            }
            if let city = offeredCity {
                MapRegionSuggestionCard(region: city.name) {
                    dismissOffer(city)
                    viewModel.activeSheet = .mapDownloads
                } dismiss: {
                    dismissOffer(city)
                }
            }
        }
        .onChange(of: query) { _, _ in search.cancel() }
    }

    /// Android offers the map of the opened city until the person takes it or says no.
    private var offeredCity: Municipality? {
        guard search.scope == nil, let city = viewModel.selectedMunicipality,
              !dismissedRegions.split(separator: ",").contains(Substring(city.ibgeCode)) else { return nil }
        return city
    }

    private func dismissOffer(_ city: Municipality) {
        dismissedRegions = (dismissedRegions.split(separator: ",").map(String.init) + [city.ibgeCode]).joined(separator: ",")
    }

    private func submitSearch() {
        let scope = filters
        Task {
            switch await search.submit(query, on: viewModel, services: scope.services, charging: scope.charging) {
            case .open(let match): openRoute(to: match)
            case .choose: picker = MapPickerList(title: String(localized: "android.vehicle_select_station"), rows: .search)
            case nil: break
            }
        }
    }

    private func openRoute(to match: MapSearchSelection) {
        var instant = Transaction()
        instant.disablesAnimations = true
        withTransaction(instant) {
            if case .station(let station) = match {
                route = station
            } else if let point = match.coordinate {
                viewModel.navigationDestination = NavigationDestination(
                    title: MapPlaceChoice(match).title, latitude: point.latitude, longitude: point.longitude, allowsWaze: true
                )
            }
        }
    }

    // MARK: Panels

    @ViewBuilder
    private func bottomPanel(_ size: CGSize, stations: [StationRecord], chargers: [ChargingMapPoint]) -> some View {
        let space = StationPanelSpace(
            height: size.height, compact: size.width < 360 || size.height < 440 || typeSize >= .xxxLarge
        )
        let openList = { showList(stations: stations, chargers: chargers) }
        if let comparison {
            StationMapPanel(
                viewModel: viewModel, survey: viewModel.anpSurvey, seed: comparison, space: space,
                source: $filters.source, expanded: $expanded, focusedPrice: $focusedPrice, openList: openList, close: clearSelection
            )
            .id(comparison.id)
            .mapPanel(scheme)
        } else if let place = selectedEvPlace {
            ChargingMapPanel(
                app: viewModel, place: place, space: space, connector: filters.charging.connector, source: $filters.source,
                expanded: $expanded, focusedAmount: $chargerPrice, openList: openList, close: clearSelection
            )
            .id(place.id)
            .mapPanel(scheme)
        } else {
            MapBottomControls(filters: { showFilters = true }, downloads: { viewModel.activeSheet = .mapDownloads })
        }
    }

    private func showList(stations: [StationRecord], chargers: [ChargingMapPoint]) {
        let places = stations.map(MapSearchSelection.station) + chargers.map { MapSearchSelection.charging($0.place) }
        picker = MapPickerList(title: String(localized: "android.vehicle_select_station"), rows: .places(places))
    }

    private func pickerSheet(_ list: MapPickerList) -> some View {
        MapPlacePicker(title: list.title, close: { picker = nil }) {
            switch list.rows {
            case .search:
                if let scope = search.scope {
                    MapSearchResults(
                        viewModel: viewModel, stations: search.stations, apple: search.apple, scope: scope,
                        showStations: filters.services.showsFuel, chargers: filters.services.showsCharging ? search.chargers : nil,
                        retry: retrySearch, onSelect: choose
                    )
                }
            case .places(let places):
                let current = comparison?.id ?? selectedEvPlace?.id
                ForEach(places) { place in
                    MapPlaceRow(choice: MapPlaceChoice(place), isSelected: place.id == current) { choose(place) }
                }
            }
        }
        .abastevoDefaults()
    }

    private func retrySearch() {
        picker = nil
        submitSearch()
    }

    private func choose(_ place: MapSearchSelection) {
        chosen = place
        picker = nil
    }

    private func finishChoice() {
        guard let place = chosen else {
            if comparison == nil { selectedPin = nil }
            return
        }
        chosen = nil
        clearSelection()
        focus(place)
        switch place {
        case .station(let station):
            if !filters.services.showsFuel { filters.services.fuel = true }
            select(station, preserveScale: false)
        case .charging(let charger):
            if !filters.services.showsCharging { filters.services.charging = true }
            selectedEvPlace = charger
        case .apple:
            openRoute(to: place)
        }
    }

    // MARK: Filters

    private func filterSheet(chargingGap: Bool) -> some View {
        MapFiltersSheet(
            viewModel: viewModel, applied: heldFilters?.filters ?? filters,
            fuel: heldFilters?.fuel ?? viewModel.snapshot.selectedFuel, chargingGap: chargingGap, exit: $filterExit
        ) { chosen, fuel in
            if chosen.communityOnly != filters.communityOnly || chosen.services != filters.services { clearSelection() }
            filters = chosen
            tolls.setShown(chosen.tolls)
            viewModel.selectFuel(fuel)
        }
        .abastevoDefaults()
    }

    /// The root owns the next page, so the filters have to be gone before it opens.
    private func leaveFilters() {
        heldFilters = nil
        guard let exit = filterExit else { return }
        filterExit = nil
        switch exit {
        case .city(let draft, let fuel):
            heldFilters = (draft, fuel)
            viewModel.activeSheet = .locationPicker
        case .page(let page): viewModel.activeSheet = page
        case .addChargingSite: suggesting = true
        }
    }

    private func reopenFilters() {
        guard heldFilters != nil else { return }
        Task {
            // The city page is still sliding away, and nothing can open over it.
            try? await Task.sleep(for: .milliseconds(600))
            if heldFilters != nil, viewModel.activeSheet == nil { showFilters = true }
        }
    }

    // MARK: Selection

    private func look(at position: MapCameraPosition) {
        framesStations = false
        cameraPosition = position
    }

    private func focus(_ place: MapSearchSelection) {
        guard let point = place.coordinate else { return }
        look(at: .region(MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude),
            latitudinalMeters: 1000, longitudinalMeters: 1000
        )))
    }

    private func clearSelection() {
        focusedPrice = nil
        chargerPrice = nil
        selectedEvPlace = nil
        selectedPin = nil
        comparison = nil
        expanded = false
    }

    private func resetMap() {
        clearSelection()
        tolls.clearSelection()
        framesStations = true
        cameraPosition = StationMapGroup.frame(StationMapGroup.group(visibleStations(viewModel.sortedStations))) ?? Self.brazil
        visibleCamera = nil
        visibleRegion = nil
        query = ""
        search.cancel()
        picker = nil
        chosen = nil
        route = nil
        planning = false
        locationUnavailable = false
    }

    private func select(_ station: StationRecord, preserveScale: Bool = true) {
        if comparison?.id != station.id { focusedPrice = nil }
        selectedEvPlace = nil
        comparison = station
        // Without a position the panel is the whole answer, so it opens in full.
        guard MapStationRoute.pin(for: station) != nil else {
            expanded = true
            return
        }
        selectedPin = StationMapGroup.key(station)
        expanded = false
        if preserveScale, let camera = visibleCamera {
            look(at: .camera(MapCamera(
                centerCoordinate: CLLocationCoordinate2D(latitude: station.latitude, longitude: station.longitude),
                distance: camera.distance, heading: camera.heading, pitch: camera.pitch
            )))
        }
    }

    // MARK: Places

    private func visibleStations(_ rows: [StationRecord]) -> [StationRecord] {
        guard filters.services.showsFuel else { return [] }
        var pins = rows.filter { row in
            MapStationRoute.pin(for: row) != nil && (!filters.communityOnly ||
                viewModel.communityObservation(stationId: row.id, product: viewModel.snapshot.selectedFuel) != nil)
        }
        // A search result or an in-progress city page refresh can leave the explicit pin outside the loaded page.
        if let comparison, MapStationRoute.pin(for: comparison) != nil, !pins.contains(where: { $0.id == comparison.id }) {
            pins.append(comparison)
        }
        return pins
    }

    /// Admitted charger coordinates inside the visible map region (Android `ChargingMarkersSource`).
    private func evPinsForMap(_ pinStations: [StationRecord]) -> [ChargingMapPoint] {
        let center: EvCoordinate
        var latitudeDelta = 0.3
        var longitudeDelta = 0.3
        if let region = visibleRegion {
            center = EvCoordinate(latitude: region.center.latitude, longitude: region.center.longitude)
            latitudeDelta = region.span.latitudeDelta
            longitudeDelta = region.span.longitudeDelta
        } else if let device = viewModel.recentMapCoordinate(at: .now) {
            center = EvCoordinate(latitude: device.latitude, longitude: device.longitude)
        } else if let station = pinStations.first {
            center = EvCoordinate(latitude: station.latitude, longitude: station.longitude)
        } else {
            return []
        }
        let wanted = filters.charging
        let points = wanted == ChargingFilter()
            ? viewModel.evMapPoints : viewModel.evMapPoints.filter { ChargingRules.matches($0.place, filter: wanted) }
        var pins = ChargingRules.pins(
            points, center: center, latitudeDelta: latitudeDelta, longitudeDelta: longitudeDelta, limit: 150
        )
        if let place = selectedEvPlace, let point = place.coordinate, !pins.contains(where: { $0.place.id == place.id }) {
            pins.append(ChargingMapPoint(place: place, coordinate: point))
        }
        return pins
    }

    // MARK: Map

    private func mapSurface(groups: [StationMapGroup], chargers: [ChargingMapPoint]) -> some View {
        Map(position: $cameraPosition, selection: $selectedPin) {
            MapTollMarkers(tolls: tolls.state.pins, selected: tolls.state.selection?.id) { toll in
                clearSelection()
                tolls.select(toll)
            }
            ForEach(groups) { group in
                Annotation(group.title, coordinate: group.coordinate, anchor: .bottom) { stationMapPin(group) }
                    .tag(group.id)
            }
            .annotationTitles(.hidden)
            ForEach(chargers) { point in
                Annotation(
                    point.place.displayName,
                    coordinate: CLLocationCoordinate2D(latitude: point.coordinate.latitude, longitude: point.coordinate.longitude),
                    anchor: .bottom
                ) { chargerPin(point.place) }
            }
            .annotationTitles(.hidden)
        }
        .tollLayer(tolls, isActive: isInFront)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .onMapCameraChange(frequency: .onEnd) { context in
            visibleCamera = context.camera
            visibleRegion = context.region
            tolls.show(context.region)
        }
        .onChange(of: cameraPosition.positionedByUser) { _, moved in
            if moved { framesStations = false }
        }
        // The route moved the shared toll layer to its own view.
        .onChange(of: isInFront) { _, front in
            if front, let visibleRegion { tolls.show(visibleRegion) }
        }
        .onChange(of: selectedPin) { _, id in
            guard let id, let group = groups.first(where: { $0.id == id }) else {
                let isListed = comparison.map { MapStationRoute.pin(for: $0) == nil } ?? false
                if selectedEvPlace == nil, tolls.state.selection == nil, !isListed { clearSelection() }
                return
            }
            selectedEvPlace = nil
            if let comparison, group.stations.contains(where: { $0.id == comparison.id }) { return }
            if group.stations.count == 1 {
                select(group.stations[0])
            } else {
                comparison = nil
                picker = MapPickerList(title: group.title, rows: .places(group.stations.map(MapSearchSelection.station)))
            }
        }
    }

    /// A route draws the same tolls on its own map. Only one of the two may open their sheet.
    private var isInFront: Bool {
        route == nil && !planning && !hasPanel && viewModel.selectedStation == nil
            && viewModel.navigationDestination == nil && viewModel.activeSheet == nil
    }

    private var visiblePrice: String? {
        guard let focusedPrice, focusedPrice.station == comparison?.id, focusedPrice.source == source,
              focusedPrice.fuel == viewModel.snapshot.selectedFuel else { return nil }
        return focusedPrice.amount
    }

    private func stationMapPin(_ group: StationMapGroup) -> some View {
        let selected = selectedPin == group.id && comparison.map { station in group.stations.contains { $0.id == station.id } } == true
        let price = selected ? visiblePrice : nil
        return MapPin(kind: .fuel, isSelected: selected, price: price, count: selected ? 1 : group.stations.count)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(selected ? comparison.map { StationText.display($0.name) } ?? group.title : group.title)
            .accessibilityValue(price ?? "")
            .accessibilityAddTraits(selected ? [.isSelected, .isButton] : [.isButton])
            .accessibilityAction { selectedPin = group.id }
    }

    private func chargerPin(_ place: ChargingPlace) -> some View {
        let selected = selectedEvPlace?.id == place.id
        return Button {
            clearSelection()
            selectedEvPlace = place
        } label: {
            MapPin(kind: .charging, isSelected: selected, price: selected ? chargerPrice : nil)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(StationText.display(place.displayName))
        .accessibilityValue(selected ? chargerPrice ?? "" : "")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    // MARK: Buttons

    private var floatingButtons: some View {
        VStack(alignment: .trailing, spacing: 10) {
            if locationUnavailable {
                Text(String(localized: "map.station.location_missing"))
                    .font(.bodySmall)
                    .padding(10)
                    .floatingMapCard(scheme, radius: 12)
            }
            if !hasPanel {
                MapRoundButton(icon: "layers", label: String(localized: "android.map_filters")) { showFilters = true }
                    .accessibilityIdentifier("map.layers")
            }
            MapRoundButton(icon: "my_location", label: String(localized: "android.map_recenter"), action: recenter)
                .disabled(recentering)
                .accessibilityIdentifier("map.recenter")
        }
        .padding(16)
    }

    private func recenter() {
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
            look(at: .region(MKCoordinateRegion(
                center: coord, span: MKCoordinateSpan(latitudeDelta: 0.04, longitudeDelta: 0.04)
            )))
        }
    }
}

/// A new city or server starts the map again, and so does an account that leaves.
private struct MapResetTriggers: ViewModifier {
    @ObservedObject var viewModel: AppStateViewModel
    let reset: () -> Void

    func body(content: Content) -> some View {
        content
            .onChange(of: viewModel.selectedMunicipality?.ibgeCode) { _, _ in reset() }
            .onChange(of: viewModel.snapshot.apiEnvironment) { _, _ in reset() }
            .onChange(of: viewModel.currentAccountIdOrNil) { old, new in
                // The sign-in may lie over a page of the map.
                if !AccountChange.keepsWork(from: old, to: new) { reset() }
            }
    }
}

/// Android's station symbol. The chosen one is a green disc with its price above it.
struct MapPin: View {
    let kind: MapPinImage.Kind
    let isSelected: Bool
    var price: String?
    /// Stations that share this position.
    var count = 1

    var body: some View {
        VStack(spacing: 4) {
            if let price {
                Text(price)
                    .font(.titleMedium.monospacedDigit())
                    .foregroundStyle(.white)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 5)
                    .background(AbastevoTheme.ink, in: Capsule())
                    .overlay { Capsule().strokeBorder(.white, lineWidth: 2) }
                    .fixedSize()
            }
            MapPinImage(kind: kind, isSelected: isSelected, side: isSelected ? 48 : 30)
                .overlay(alignment: .topTrailing) { if count > 1 { badge } }
        }
        .frame(minWidth: 44, minHeight: 44, alignment: .bottom)
        .contentShape(Rectangle())
    }

    private var badge: some View {
        Text(count.formatted())
            .font(.labelSmall)
            .foregroundStyle(.white)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .background(AbastevoTheme.ink, in: Capsule())
            .offset(x: 8, y: -6)
    }
}

/// Checks the reviewed entrance of a station, then opens the route to it.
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
                RouteCheckView(
                    title: StationText.display(station.name),
                    point: MapStationRoute.pin(for: station).map {
                        CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude)
                    }
                ) { dismiss() }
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
                title: StationText.display(station.name), latitude: point.latitude, longitude: point.longitude,
                allowsWaze: true, approximateEntrance: entrance == nil
            )
        }
        .onChange(of: viewModel.snapshot.apiEnvironment) { _, _ in dismiss() }
        .onChange(of: viewModel.currentAccountIdOrNil) { _, _ in dismiss() }
    }
}
