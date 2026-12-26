import AnpFuelCore
import CoreLocation
import MapKit
import SwiftUI

/// Chooses the points and roads of a route and calculates it (Android `NativeRouteSheet.kt`).
@MainActor
struct RouteEditorSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var coordinator: NavigationCoordinator
    @Binding var target: NavigationDestination?
    /// nil starts from the current position.
    @Binding var origin: EvRoutePoint?
    let mapCenter: CLLocationCoordinate2D?
    @State private var draft: RouteDraft
    @State private var roads: NavigationRoadChoices
    @State private var problem: String?
    @State private var locating = false
    @State private var searching = false
    @State private var savedMessage: String?
    @State private var isPlanSaved = false

    init(
        viewModel: AppStateViewModel, coordinator: NavigationCoordinator, target: Binding<NavigationDestination?>,
        origin: Binding<EvRoutePoint?>, mapCenter: CLLocationCoordinate2D?
    ) {
        self.viewModel = viewModel
        self.coordinator = coordinator
        self.mapCenter = mapCenter
        _target = target
        _origin = origin
        let place = target.wrappedValue
        let isPlanned = place != nil && coordinator.destination?.id == place?.id
        let stops = isPlanned ? coordinator.stops : place?.stops ?? []
        var draft = RouteDraft(
            origin: origin.wrappedValue, stops: stops, destination: place?.point, maximumStops: NavigationCoordinator.maximumStops
        )
        // Keep the destination when a fresh location is unavailable, including a fixed Home or company target.
        if isPlanned, draft.origin == nil, coordinator.needsOrigin {
            draft.slot = .origin
        } else if place?.staysInApp == true {
            draft.slot = .stop
        }
        _draft = State(initialValue: draft)
        _roads = State(initialValue: isPlanned ? coordinator.roads : place?.roads ?? NavigationRoadChoices())
    }

    private var hasRoute: Bool {
        guard let target, coordinator.destination?.id == target.id, coordinator.origin != nil else { return false }
        return coordinator.phase == .preview && draft.stops == coordinator.stops && roads == coordinator.roads
            && draft.origin == origin && draft.destination == target.point
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    header
                    points
                    RoutePointChooser(
                        mapCenter: mapCenter, locating: locating, searching: $searching, usePosition: usePosition
                    ) { point in
                        draft.put(point)
                        problem = nil
                    }
                    avoid
                    calculate
                    if hasRoute { result }
                }
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(16)
            }
            .scrollDismissesKeyboard(.interactively)
            .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
            .tint(AbastevoTheme.accent(scheme))
            .toolbar(.hidden, for: .navigationBar)
        }
        // The arrow of the electric trip turned blue when a sheet over it closed.
        .tint(.white)
        .presentationDetents([.fraction(0.85), .large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
        .onChange(of: coordinator.routeRevision) { _, _ in
            savedMessage = nil
            isPlanSaved = false
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Spacer(minLength: 0)
                Button(String(localized: "android.action_dismiss")) { dismiss() }
                    .buttonStyle(.abastevoText)
                    .accessibilityIdentifier("map.route.editor.close")
            }
            Text(target == nil ? String(localized: "map.route.plan") : String(localized: "android.map_route_edit"))
                .font(.titleLarge)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.map22_approximate")).font(.bodySmall)
        }
    }

    // MARK: Points

    @ViewBuilder private var points: some View {
        line(String(localized: "android.map22_origin"), draft.origin?.label ?? String(localized: "map.active.position"))
        ForEach(Array(draft.stops.enumerated()), id: \.offset) { index, stop in stopRow(index, stop) }
        line(String(localized: "android.map22_destination"), draft.destination?.label ?? String(localized: "android.map22_unselected"))
        FlowRow(spacing: 8, lineSpacing: 4) {
            slot(.origin, String(localized: "android.map22_origin"), id: "origin")
            if target?.staysInApp != true { slot(.destination, String(localized: "android.map22_destination"), id: "destination") }
            slot(.stop, String(localized: "android.map22_stop"), id: "stop").disabled(!draft.canAddStop)
        }
    }

    private func line(_ title: String, _ value: String) -> some View {
        Text(verbatim: title + ": " + value).font(.bodyLarge)
    }

    private func slot(_ slot: RouteDraft.Slot, _ title: String, id: String) -> some View {
        MapChip(title: title, isSelected: draft.slot == slot) { draft.slot = slot }
            .accessibilityIdentifier("map.route.slot." + id)
    }

    private func stopRow(_ index: Int, _ stop: EvRoutePoint) -> some View {
        HStack(spacing: 0) {
            Text(verbatim: "\(index + 1) · \(stop.label)")
                .font(.bodyLarge)
                .frame(maxWidth: .infinity, alignment: .leading)
            PlainIconButton(icon: "arrow_upward", label: String(localized: "android.map22_move_up") + " · " + stop.label) {
                draft.moveStop(index, by: -1)
            }
            .disabled(index == 0)
            PlainIconButton(icon: "arrow_downward", label: String(localized: "android.map22_move_down") + " · " + stop.label) {
                draft.moveStop(index, by: 1)
            }
            .disabled(index == draft.stops.count - 1)
            PlainIconButton(icon: "close", label: String(localized: "android.map25_delete") + " · " + stop.label) {
                draft.removeStop(index)
            }
        }
    }

    /// The start follows the driver. Any other point keeps the position of now.
    private func usePosition() {
        problem = nil
        guard draft.slot != .origin else {
            draft.origin = nil
            return
        }
        locating = true
        let slot = draft.slot
        Task {
            let fix = await viewModel.requestRouteOrigin()
            locating = false
            guard draft.slot == slot else { return }
            guard let fix else {
                problem = String(localized: "android.map22_fix_error")
                return
            }
            draft.put(EvRoutePoint(latitude: fix.latitude, longitude: fix.longitude, label: String(localized: "map.active.position")))
        }
    }

    private var avoid: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(String(localized: "android.map22_avoid")).font(.bodyLarge)
            FlowRow(spacing: 8, lineSpacing: 4) {
                MapChip(title: String(localized: "android.map22_tolls"), isSelected: roads.avoidsTolls) { roads.avoidsTolls.toggle() }
                MapChip(title: String(localized: "android.map22_motorways"), isSelected: roads.avoidsMotorways) {
                    roads.avoidsMotorways.toggle()
                }
            }
            if target?.asksForUnsupportedRoads == true {
                Text(String(localized: "map.route.avoid_unsupported")).font(.bodySmall)
            }
        }
        .accessibilityElement(children: .contain)
    }

    // MARK: Route

    private var calculate: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let problem {
                Text(problem)
                    .font(.bodyLarge)
                    .foregroundStyle(AbastevoTheme.error(scheme))
            } else if let target, coordinator.destination?.id == target.id, coordinator.phase != .preview {
                RouteStatus(viewModel: viewModel, coordinator: coordinator, destination: target)
            }
            FlowRow(spacing: 8, lineSpacing: 8) {
                Button(String(localized: "android.map22_preview"), action: preview)
                    .buttonStyle(.abastevoFilled)
                    .disabled(coordinator.phase == .planning)
                    .accessibilityIdentifier("map.route.preview")
                Button(String(localized: "android.map_cancel"), action: cancel).buttonStyle(.abastevoOutlined)
            }
        }
    }

    /// Android's button stops the route and the address search and stays here. With nothing to stop it closes the editor.
    private func cancel() {
        let planning = coordinator.phase == .planning
        guard planning || searching else {
            dismiss()
            return
        }
        searching = false
        if planning { coordinator.end() }
    }

    private func preview() {
        guard draft.canPreview, let end = draft.destination else {
            problem = String(localized: "android.map_route_invalid")
            return
        }
        problem = nil
        IosHaptics.lightTap()
        let place: NavigationDestination
        if let target, target.point == end {
            place = target
        } else {
            place = NavigationDestination(
                title: end.label, latitude: end.latitude, longitude: end.longitude, allowsWaze: true, roads: roads,
                origin: draft.origin, stops: draft.stops
            )
        }
        coordinator.prepare(destination: place)
        coordinator.visit(draft.stops)
        coordinator.avoid(roads)
        origin = draft.origin
        target = place
        coordinator.plan(destination: place, from: draft.origin) { await viewModel.requestRouteOrigin() }
    }

    @ViewBuilder private var result: some View {
        if let target, !target.staysInApp, let start = coordinator.origin {
            NavigationLink {
                EvPlannerContent(
                    app: viewModel, ev: viewModel.evCatalog,
                    preview: EvDriveRoute(
                        origin: start, waypoints: coordinator.stops, destination: target.point, roads: coordinator.roads
                    )
                )
                .pageTitle(String(localized: "android.ev_title"))
                .toolbar(.visible, for: .navigationBar)
            } label: {
                MapActionLabel(icon: "ev_station", title: String(localized: "android.ev_title"), iconSize: 20)
            }
            .buttonStyle(.abastevoWideOutlined)
            .accessibilityIdentifier("ev.fromRoute")
        }
        Text(DriveFormat.estimate(metres: coordinator.distance, seconds: coordinator.travelTime))
            .font(.titleMedium.monospacedDigit())
            .accessibilityIdentifier("map.route.editor.estimate")
        RouteStatus(viewModel: viewModel, coordinator: coordinator, destination: target)
        tolls
        ForEach(coordinator.maneuvers.indices, id: \.self) { index in
            Text(coordinator.maneuvers[index]).font(.bodyLarge)
        }
        Toggle(String(localized: "map.route.voice"), isOn: $viewModel.isVoiceGuidanceEnabled).font(.bodyLarge)
        Button(String(localized: "android.map22_show")) { dismiss() }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("map.route.show")
        if target?.staysInApp == false {
            Button(String(localized: "android.map25_save_route"), action: save)
                .buttonStyle(.abastevoWideOutlined)
                .disabled(isPlanSaved)
                .accessibilityIdentifier("map.route.save")
            if let savedMessage { Text(savedMessage).font(.bodyMedium) }
        }
    }

    private var tolls: some View { RouteTollsPanel(viewModel: viewModel) }

    private func save() {
        guard let target, let start = coordinator.origin else { return }
        let from = origin?.label ?? String(localized: "map.active.position")
        do {
            try viewModel.saveRoutePlan(
                name: String(localized: "android.map25_route_default_name") + " \(from) → \(target.title)",
                points: [start] + coordinator.stops + [target.point], roads: coordinator.roads
            )
            isPlanSaved = true
            savedMessage = String(localized: "android.map25_msg_trip_saved")
        } catch SavedMapError.invalidRecord {
            savedMessage = String(localized: "android.map25_msg_error")
        } catch {
            savedMessage = (error as? SavedMapError ?? .localStorage).savedMessage
        }
    }
}

/// The ways to give a point: map center, own position, search or coordinates.
@MainActor
private struct RoutePointChooser: View {
    @Environment(\.colorScheme) private var scheme
    let mapCenter: CLLocationCoordinate2D?
    let locating: Bool
    /// The editor sets it to false to stop the search.
    @Binding var searching: Bool
    let usePosition: () -> Void
    let chose: (EvRoutePoint) -> Void
    @State private var query = ""
    @State private var results: [EvRoutePoint] = []
    @State private var empty = false
    @State private var failed = false
    @State private var latitude = ""
    @State private var longitude = ""
    @State private var search: Task<Void, Never>?

    private var center: SavedGeoPoint? {
        mapCenter.flatMap { try? SavedGeoPoint(latitude: $0.latitude, longitude: $0.longitude) }
    }
    private var typed: SavedGeoPoint? { try? SavedGeoPoint.parse(latitude: latitude, longitude: longitude) }
    private var term: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            FlowRow(spacing: 8, lineSpacing: 4) {
                if let center {
                    Button(String(localized: "android.map22_center")) { choose(NavigationDestination.labelled(center)) }
                        .buttonStyle(.abastevoText)
                }
                Button(String(localized: "android.map22_current"), action: usePosition)
                    .buttonStyle(.abastevoText)
                    .disabled(locating)
            }
            if locating { ProgressView().progressViewStyle(.linear) }
            FormField(String(localized: "map.active.search_origin"), text: $query)
                .submitLabel(.search)
                .onSubmit(find)
                .accessibilityIdentifier("map.route.query")
            Button(String(localized: "android.map_search"), action: find)
                .buttonStyle(.abastevoFilled)
                .disabled(searching || term.count < 2)
            if searching { ProgressView().progressViewStyle(.linear) }
            if empty { Text(String(localized: "android.map_no_results")).font(.bodyLarge) }
            if failed {
                Text(String(localized: "map.search_apple_unavailable"))
                    .font(.bodyLarge)
                    .foregroundStyle(AbastevoTheme.error(scheme))
                Button(String(localized: "android.action_retry"), action: find)
                    .buttonStyle(.abastevoText)
                    .disabled(term.count < 2)
            }
            ForEach(Array(results.enumerated()), id: \.offset) { _, point in
                Button { choose(point) } label: {
                    Text(point.label).multilineTextAlignment(.leading).frame(maxWidth: .infinity, alignment: .leading)
                }
                .buttonStyle(.abastevoWideText)
            }
            MapEqualRow {
                FormField(String(localized: "android.map22_latitude"), text: $latitude).keyboardType(.numbersAndPunctuation)
                FormField(String(localized: "android.map22_longitude"), text: $longitude).keyboardType(.numbersAndPunctuation)
            }
            Button(String(localized: "android.map22_coordinates")) {
                if let typed { choose(NavigationDestination.labelled(typed)) }
            }
            .buttonStyle(.abastevoText)
            .disabled(typed == nil)
        }
        .onChange(of: searching) { _, isOn in if !isOn { search?.cancel() } }
        .onDisappear { search?.cancel() }
    }

    private func choose(_ point: EvRoutePoint) {
        IosHaptics.lightTap()
        search?.cancel()
        searching = false
        results = []
        empty = false
        failed = false
        chose(point)
    }

    private func find() {
        let wanted = term
        guard wanted.count >= 2 else { return }
        search?.cancel()
        results = []
        empty = false
        failed = false
        searching = true
        search = Task {
            // Apple reports an address it does not know as an error. Any other error is a failed search.
            var found: [EvRoutePoint]?
            do {
                found = try await Self.places(wanted)
            } catch let error as MKError where error.code == .placemarkNotFound {
                found = []
            } catch {
                found = nil
            }
            guard !Task.isCancelled else { return }
            results = found ?? []
            empty = found?.isEmpty == true
            failed = found == nil
            searching = false
        }
    }

    private static func places(_ query: String) async throws -> [EvRoutePoint] {
        let request = MKLocalSearch.Request()
        request.naturalLanguageQuery = String(query.prefix(160))
        request.resultTypes = [.address, .pointOfInterest]
        let response = try await MKLocalSearch(request: request).start()
        return response.mapItems.prefix(20).compactMap { item in
            let coordinate = item.placemark.coordinate
            let name = item.name ?? ""
            let address = item.placemark.title ?? ""
            let label = address.hasPrefix(name) ? address : [name, address].filter { !$0.isEmpty }.joined(separator: " · ")
            guard CLLocationCoordinate2DIsValid(coordinate), !label.isEmpty else { return nil }
            return EvRoutePoint(latitude: coordinate.latitude, longitude: coordinate.longitude, label: label)
        }
    }
}
