import AnpFuelCore
import MapKit
import SwiftUI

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
    @ObservedObject private var session: MapSessionModel
    @StateObject private var search = MapSearchSession()
    @State private var query: String
    @State private var cameraPosition: MapCameraPosition
    /// The camera keeps the stations in view until the person or a choice moves it. MapKit's automatic camera would also
    /// make room for tolls, and each wider view brings more of them.
    @State private var framesStations: Bool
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
    @State private var expanded: Bool
    @State private var picker: MapPickerList?
    @State private var chosen: MapSearchSelection?
    @State private var route: StationRecord?
    @State private var planning = false
    @State private var suggesting = false
    @State private var recentering = false
    @State private var notice: MapPositionNotice?
    @AppStorage("map-offline-dismissed") private var dismissedRegions = ""
    @ScaledMetric(relativeTo: .body) private var controlsInset: CGFloat = 124
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase

    /// Coming back from another tab continues where the map was (Android keeps its map above the tabs).
    init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        let tolls = viewModel.roadCosts.mapTolls
        let session = viewModel.mapSession
        let kept = session.keptView(for: viewModel)
        _tolls = ObservedObject(wrappedValue: tolls)
        _session = ObservedObject(wrappedValue: session)
        _filters = State(initialValue: session.filters ?? MapFilters(tolls: tolls.state.isShown))
        _query = State(initialValue: kept?.query ?? "")
        _framesStations = State(initialValue: kept?.framesStations ?? true)
        _visibleCamera = State(initialValue: kept?.camera)
        _visibleRegion = State(initialValue: kept?.region)
        _comparison = State(initialValue: kept?.station)
        _selectedEvPlace = State(initialValue: kept?.charger)
        _expanded = State(initialValue: kept?.isExpanded ?? false)
        if let kept, !kept.framesStations, let camera = kept.camera {
            _cameraPosition = State(initialValue: .camera(camera))
        } else {
            _cameraPosition = State(initialValue: Self.brazil)
        }
    }

    private var source: MapStationSource { filters.source }
    private var hasPanel: Bool { comparison != nil || selectedEvPlace != nil }

    public var body: some View {
        let places = shownPlaces()
        let groups = pinGroups(places)
        let framed = cityPins()
        let missing = viewModel.stations.filter { MapStationRoute.pin(for: $0) == nil }.count
        NavigationStack(path: $viewModel.mapPath) {
            GeometryReader { proxy in
                mapSurface(groups: groups)
                    .overlay(alignment: .bottomTrailing) { floatingButtons }
                    .safeAreaInset(edge: .bottom, spacing: 0) {
                        bottomPanel(proxy.size, places: places)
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
            // Only the stations of the city: the ones around the camera would move the view that asked for them.
            .onChange(of: framed.map(\.id), initial: true) { _, _ in
                if framesStations, let all = MapPlaceGroup.frame(framed) { cameraPosition = all }
            }
            .modifier(MapResetTriggers(viewModel: viewModel, reset: resetMap))
            .modifier(MapVisit(viewModel: viewModel, leave: leaveMap))
            .onChange(of: scenePhase, initial: true) { _, phase in sceneChanged(phase) }
            .sheet(isPresented: $showFilters, onDismiss: leaveFilters) {
                filterSheet(chargingGap: viewModel.evCatalog.snapshot != nil && !places.contains { $0.symbol == .charging })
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
    private func bottomPanel(_ size: CGSize, places: [MapSearchSelection]) -> some View {
        let space = StationPanelSpace(
            height: size.height, compact: size.width < 360 || size.height < 440 || typeSize >= .xxxLarge
        )
        let openList = { showList(places) }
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

    private func showList(_ places: [MapSearchSelection]) {
        picker = MapPickerList(
            title: String(localized: "android.vehicle_select_station"), rows: .places(MapSearchSelection.ordered(places))
        )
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
            if !hasPanel { selectedPin = nil }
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
            select(charger, preserveScale: false)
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
        cameraPosition = MapPlaceGroup.frame(cityPins()) ?? Self.brazil
        visibleCamera = nil
        visibleRegion = nil
        query = ""
        search.cancel()
        picker = nil
        chosen = nil
        route = nil
        planning = false
        notice = nil
        session.open(on: viewModel)
    }

    private func leaveMap() {
        session.leave(
            MapKeptView(
                query: query, camera: visibleCamera, region: visibleRegion, framesStations: framesStations,
                station: comparison, charger: selectedEvPlace, isExpanded: expanded
            ),
            filters: filters, on: viewModel
        )
    }

    private func select(_ station: StationRecord, preserveScale: Bool = true) {
        if comparison?.id != station.id { focusedPrice = nil }
        chargerPrice = nil
        selectedEvPlace = nil
        comparison = station
        // Without a position the panel is the whole answer, so it opens in full.
        guard MapStationRoute.pin(for: station) != nil else {
            expanded = true
            return
        }
        expanded = false
        selectedPin = chosenPin(pinGroups(shownPlaces()))
        if preserveScale { center(on: EvCoordinate(latitude: station.latitude, longitude: station.longitude)) }
    }

    private func select(_ charger: ChargingPlace, preserveScale: Bool = true) {
        if selectedEvPlace?.id != charger.id { chargerPrice = nil }
        focusedPrice = nil
        comparison = nil
        selectedEvPlace = charger
        expanded = false
        guard let point = charger.coordinate else { return }
        selectedPin = chosenPin(pinGroups(shownPlaces()))
        if preserveScale { center(on: point) }
    }

    private func center(on point: EvCoordinate) {
        guard let camera = visibleCamera else { return }
        look(at: .camera(MapCamera(
            centerCoordinate: CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude),
            distance: camera.distance, heading: camera.heading, pitch: camera.pitch
        )))
    }

    /// The place whose panel is open, with or without a pin.
    private var chosenPlace: MapPinMember? {
        if let comparison {
            return MapPinMember(id: comparison.id, kind: .station, latitude: comparison.latitude, longitude: comparison.longitude)
        }
        return selectedEvPlace.map { place in
            MapPinMember(
                id: place.id, kind: .charger, latitude: place.coordinate?.latitude ?? 0, longitude: place.coordinate?.longitude ?? 0
            )
        }
    }

    private func chosenPin(_ groups: [MapPlaceGroup]) -> String? {
        guard let chosenPlace else { return nil }
        return groups.first { $0.pin.holds(chosenPlace) }?.id
    }

    private func pinChanged(from old: String?, to new: String?, groups: [MapPlaceGroup]) {
        switch MapPinTap.answer(from: old, to: new, groups: groups.map(\.pin), chosen: chosenPlace) {
        case .keep: break
        case .close: clearSelection()
        case .follow(let pin): selectedPin = pin
        case .open, .list:
            guard let group = groups.first(where: { $0.id == new }) else { return }
            open(group)
        }
    }

    private func open(_ group: MapPlaceGroup) {
        if group.places.count == 1, let only = group.places.first {
            switch only {
            case .station(let station): select(station)
            case .charging(let charger): select(charger)
            case .apple: break
            }
        } else {
            comparison = nil
            selectedEvPlace = nil
            picker = MapPickerList(title: group.title, rows: .places(group.places))
        }
    }

    // MARK: Places

    /// Everything the map and its list hold now, also the stations without a position.
    private func shownPlaces() -> [MapSearchSelection] {
        var stations = filtered(viewModel.stations)
        var known = Set(stations.map(\.id))
        // The next city belongs to the map as well, like on Android.
        for station in filtered(session.nearby) where known.insert(station.id).inserted { stations.append(station) }
        // A search result can be outside of the pages read so far.
        if let comparison, filters.services.showsFuel, known.insert(comparison.id).inserted { stations.append(comparison) }
        let chargers = filters.services.showsCharging ? evPinsForMap(stations) : []
        return stations.map(MapSearchSelection.station) + chargers.map { MapSearchSelection.charging($0.place) }
    }

    private func filtered(_ rows: [StationRecord]) -> [StationRecord] {
        guard filters.services.showsFuel else { return [] }
        guard filters.communityOnly else { return rows }
        let fuel = viewModel.snapshot.selectedFuel
        return rows.filter { viewModel.communityObservation(stationId: $0.id, product: fuel) != nil }
    }

    private func cityPins() -> [StationRecord] {
        filtered(viewModel.stations).filter { MapStationRoute.pin(for: $0) != nil }
    }

    private func pinGroups(_ places: [MapSearchSelection]) -> [MapPlaceGroup] {
        let middle = visibleRegion.map { EvCoordinate(latitude: $0.center.latitude, longitude: $0.center.longitude) }
        return MapPlaceGroup.make(places, around: middle, chosen: chosenPlace)
    }

    /// Admitted charger coordinates inside the visible map region (Android `ChargingMarkersSource`).
    private func evPinsForMap(_ stations: [StationRecord]) -> [ChargingMapPoint] {
        let center: EvCoordinate
        var latitudeDelta = 0.3
        var longitudeDelta = 0.3
        if let region = visibleRegion {
            center = EvCoordinate(latitude: region.center.latitude, longitude: region.center.longitude)
            latitudeDelta = region.span.latitudeDelta
            longitudeDelta = region.span.longitudeDelta
        } else if let device = viewModel.recentMapCoordinate(at: .now) {
            center = EvCoordinate(latitude: device.latitude, longitude: device.longitude)
        } else if let station = stations.first(where: { MapStationRoute.pin(for: $0) != nil }) {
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

    private func mapSurface(groups: [MapPlaceGroup]) -> some View {
        Map(position: $cameraPosition, selection: $selectedPin) {
            // Never before the recenter button, and it never asks for the permission by itself.
            if session.showsPosition, viewModel.isRouteLocationAuthorized { UserAnnotation() }
            MapTollMarkers(tolls: tolls.state.pins, selected: tolls.state.selection?.id) { toll in
                clearSelection()
                tolls.select(toll)
            }
            ForEach(groups) { group in
                Annotation(group.title, coordinate: group.coordinate, anchor: .bottom) { mapPin(group) }
                    .tag(group.id)
            }
            .annotationTitles(.hidden)
        }
        .tollLayer(tolls, isActive: isInFront)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .onMapCameraChange(frequency: .onEnd) { context in
            visibleCamera = context.camera
            visibleRegion = context.region
            tolls.show(context.region)
            // The first view holds the whole city already.
            if !framesStations { session.search(context.region, width: tolls.width, on: viewModel) }
        }
        .onChange(of: cameraPosition.positionedByUser) { _, moved in
            if moved { framesStations = false }
        }
        // The route moved the shared toll layer to its own view.
        .onChange(of: isInFront) { _, front in
            if front, let visibleRegion { tolls.show(visibleRegion) }
        }
        .onChange(of: selectedPin) { old, new in pinChanged(from: old, to: new, groups: groups) }
        // More stations can give the group of the open panel another name.
        .onChange(of: chosenPin(groups), initial: true) { _, pin in if let pin { selectedPin = pin } }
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

    /// The chosen place stands for its whole group until its panel closes.
    private func mapPin(_ group: MapPlaceGroup) -> some View {
        let chosen: MapSearchSelection? = group.places.first { $0.id == comparison?.id ?? selectedEvPlace?.id }
        let price: String? = chosen == nil ? nil : (comparison == nil ? chargerPrice : visiblePrice)
        let kind: MapPinImage.Kind = chosen?.symbol ?? (group.pin.hasStation ? .fuel : .charging)
        let title: String = chosen.map { StationText.display($0.title) } ?? group.title
        return MapPin(kind: kind, isSelected: chosen != nil, price: price, count: chosen == nil ? group.places.count : 1)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(title)
            .accessibilityValue(price ?? "")
            .accessibilityAddTraits(chosen == nil ? [.isButton] : [.isSelected, .isButton])
            .accessibilityAction { selectedPin = group.id }
    }

    // MARK: Buttons

    private var floatingButtons: some View {
        VStack(alignment: .trailing, spacing: 10) {
            if !hasPanel {
                MapRoundButton(icon: "layers", label: String(localized: "android.map_filters")) { showFilters = true }
                    .accessibilityIdentifier("map.layers")
            }
            if let notice { MapPositionPill(notice: notice) }
            MapRoundButton(icon: "my_location", label: String(localized: "android.map_recenter"), action: recenter)
                .disabled(recentering)
                .accessibilityIdentifier("map.recenter")
        }
        .padding(16)
    }

    private func recenter() {
        guard let request = viewModel.mapLocationRequest else { return }
        recentering = true
        let city = viewModel.selectedMunicipality?.ibgeCode
        Task {
            defer { recentering = false }
            let servicesOn = await IosLocationManager.servicesEnabled()
            guard viewModel.mapLocationRequest == request else { return }
            notice = positionNotice(servicesOn, isReading: true)
            // With the switch of the phone off nobody answers the question for the permission.
            guard servicesOn else { return }
            await viewModel.requestMapLocation()
            guard !Task.isCancelled, viewModel.mapLocationRequest == request,
                  viewModel.selectedMunicipality?.ibgeCode == city else {
                notice = nil
                return
            }
            let position = viewModel.recentMapCoordinate(at: .now)
            notice = positionNotice(servicesOn, isReading: false, hasFix: position != nil)
            guard let position else { return }
            session.showsPosition = true
            look(at: .region(MKCoordinateRegion(
                center: position, span: MKCoordinateSpan(latitudeDelta: 0.04, longitudeDelta: 0.04)
            )))
        }
    }

    private func positionNotice(_ servicesOn: Bool, isReading: Bool, hasFix: Bool = false) -> MapPositionNotice? {
        MapPositionNotice.current(servicesOn: servicesOn, access: viewModel.mapLocationAccess, isReading: isReading, hasFix: hasFix)
    }

    /// Android reads the permission and the switch of the phone again on every return, and stops its marker in the background.
    private func sceneChanged(_ phase: ScenePhase) {
        if phase == .background { session.showsPosition = false }
        guard phase == .active else { return }
        Task {
            let servicesOn = await IosLocationManager.servicesEnabled()
            if recentering {
                notice = positionNotice(servicesOn, isReading: true)
            } else if let shown = notice {
                notice = shown.returned(servicesOn: servicesOn, access: viewModel.mapLocationAccess)
            } else if !servicesOn {
                notice = .servicesOff
            }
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

    let home: StationRouteCover.HomeSelection?

    init(
        viewModel: AppStateViewModel, station: StationRecord, source: MapStationSource = .anp,
        home: StationRouteCover.HomeSelection? = nil
    ) {
        self.viewModel = viewModel
        self.station = station
        self.source = source
        self.home = home
    }

    public var body: some View {
        Group {
            if let destination {
                ActiveNavigationSheetView(viewModel: viewModel, destination: destination, automaticOrigin: home != .restored)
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
                allowsWaze: home == nil, approximateEntrance: entrance == nil, staysInApp: home != nil
            )
        }
        .onChange(of: viewModel.snapshot.apiEnvironment) { _, _ in dismiss() }
        .onChange(of: viewModel.currentAccountIdOrNil) { _, _ in dismiss() }
    }
}
