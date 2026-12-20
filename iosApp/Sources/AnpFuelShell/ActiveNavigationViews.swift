import AnpFuelCore
import CoreLocation
import MapKit
import SwiftUI
import UIKit

@MainActor
struct ActiveNavigationSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var coordinator: NavigationCoordinator
    let destination: NavigationDestination
    @State private var camera: MapCameraPosition = .automatic
    @State private var picking: PickedPoint?
    @State private var manualOrigin: EvRoutePoint?
    @State private var mapCenter: CLLocationCoordinate2D?
    @State private var savedMessage: String?
    @State private var isPlanSaved = false

    private enum PickedPoint: Identifiable {
        case origin, stop
        var id: Self { self }
    }

    init(viewModel: AppStateViewModel, destination: NavigationDestination) {
        self.viewModel = viewModel
        self.destination = destination
        _coordinator = ObservedObject(wrappedValue: viewModel.navigation)
        let shown = viewModel.navigation
        let kept = shown.destination?.id == destination.id ? shown.origin : destination.origin
        _manualOrigin = State(initialValue: kept.flatMap { $0.label.isEmpty ? nil : $0 })
    }

    private var shownDestination: NavigationDestination {
        if coordinator.hasSession, let active = coordinator.destination { return active }
        return destination
    }

    var body: some View {
        NavigationStack {
            CardPage {
                if !coordinator.hasSession && coordinator.destination?.id != destination.id && destination.isRoutable {
                    // Another route may have just ended. Never reuse its preview for this station.
                    PageSection(String(localized: "map.route.destination")) {
                        Text(destination.title).font(.titleMedium)
                        Button(String(localized: "map.route.calculate")) {
                            coordinator.prepare(destination: destination)
                            plan()
                        }
                        .buttonStyle(.abastevoWideFilled)
                    }
                } else if shownDestination.isRoutable {
                    PageSection(String(localized: "map.route.destination")) {
                        Text(shownDestination.title).font(.titleMedium)
                        if shownDestination.approximateEntrance {
                            Label(String(localized: "android.map_route_approximate"), systemImage: "exclamationmark.triangle")
                                .font(.bodyMedium)
                        }
                        if coordinator.hasSession && shownDestination.id != destination.id {
                            Text(String(localized: "android.map_route_stop_first"))
                                .foregroundStyle(.secondary)
                        }
                        routeMap
                    }
                    PageSection {
                        status
                        if !coordinator.legs.isEmpty {
                            if let progress = coordinator.progress {
                                Text(estimate(metres: progress.remainingMeters, seconds: progress.remainingSeconds))
                                    .font(.titleMedium.monospacedDigit())
                                if let next = progress.nextManeuver {
                                    Text(next.instruction).font(.titleMedium)
                                    if let distance = progress.distanceToManeuverMeters {
                                        Text(distanceText(distance)).foregroundStyle(.secondary)
                                    }
                                }
                            } else {
                                Text(estimate(metres: coordinator.distance, seconds: coordinator.travelTime))
                                    .font(.titleMedium.monospacedDigit())
                            }
                        }
                        if coordinator.hasSession {
                            guidanceControls
                        } else {
                            previewControls
                        }
                    }
                    if !coordinator.hasSession, !coordinator.legs.isEmpty {
                        let instructions = coordinator.legs.flatMap(\.steps).map(\.instructions).filter { !$0.isEmpty }
                        PageSection(String(localized: "android.map_route_steps")) {
                            ForEach(instructions.indices, id: \.self) { index in
                                Text(instructions[index])
                            }
                        }
                    }
                    if !shownDestination.staysInApp { externalNavigation }
                } else {
                    EmptyStateCard(icon: "location_on_outlined", message: String(localized: "map.route.destination_unverified"))
                }
            }
            .rootPageTitle(String(localized: "map.route.navigation"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .task(id: destination.id) {
            let otherSession = coordinator.hasSession && coordinator.destination?.id != destination.id
            coordinator.prepare(destination: destination)
            coordinator.voiceEnabled = viewModel.isVoiceGuidanceEnabled
            if !otherSession && coordinator.phase == .idle && destination.isRoutable {
                plan()
            }
            showWholeRoute()
        }
        .onDisappear {
            if !coordinator.hasSession, coordinator.destination?.id == destination.id, coordinator.phase == .planning {
                coordinator.stop()
            }
        }
        .onChange(of: coordinator.routeRevision) { _, _ in
            savedMessage = nil
            isPlanSaved = false
            showWholeRoute()
        }
        .onChange(of: viewModel.isVoiceGuidanceEnabled) { _, enabled in coordinator.voiceEnabled = enabled }
        .sheet(item: $picking) { target in
            NavigationPointPicker(
                title: target == .origin ? String(localized: "map.active.choose_origin") : String(localized: "android.map22_stop"),
                mapCenter: mapCenter
            ) { selected in
                switch target {
                case .origin: manualOrigin = selected
                case .stop: coordinator.visit(coordinator.stops + [selected])
                }
                plan()
            }
        }
    }

    private var routeMap: some View {
        Map(position: $camera, interactionModes: [.pan, .zoom, .rotate]) {
            Marker(shownDestination.title, coordinate: shownDestination.coordinate)
            ForEach(Array(coordinator.stops.enumerated()), id: \.offset) { _, stop in
                Marker(stop.label, coordinate: CLLocationCoordinate2D(latitude: stop.latitude, longitude: stop.longitude))
            }
            ForEach(coordinator.legs, id: \.self) { leg in
                MapPolyline(leg.polyline).stroke(AbastevoTheme.accentLight, lineWidth: 6)
            }
            if let position = coordinator.currentPosition {
                Annotation(String(localized: "map.active.position"), coordinate: position) {
                    Image(systemName: "location.circle.fill")
                        .font(.title2)
                        .foregroundStyle(AbastevoTheme.ink, .white)
                        .accessibilityLabel(String(localized: "map.active.position"))
                }
            }
        }
        .frame(minHeight: 220)
        .mapControls {
            MapCompass()
            MapScaleView()
        }
        .onMapCameraChange(frequency: .onEnd) { mapCenter = $0.region.center }
        .accessibilityLabel(String(localized: "map.route.preview"))
    }

    @ViewBuilder private var status: some View {
        switch coordinator.phase {
        case .idle, .preview: EmptyView()
        case .planning: ProgressView(String(localized: "android.map_route_calculating"))
        case .originUnavailable:
            if viewModel.isRouteLocationAuthorized {
                Text(String(localized: "map.route.location_unavailable"))
            } else {
                permissionNotice
            }
        case .permissionRequested: Text(String(localized: "android.map_route_locating"))
        case .permissionDenied: permissionNotice
        case .providerFailed: Text(String(localized: "map.route.failed"))
        case .active(let state):
            switch state {
            case .waitingForFix: ProgressView(String(localized: "android.map_route_locating"))
            case .following: EmptyView()
            case .weakSignal: Text(String(localized: "map.active.weak"))
            case .offRoute: Text(String(localized: "map.active.off_route"))
            case .rerouting: ProgressView(String(localized: "map.active.rerouting"))
            case .rerouteFailed:
                Text(String(localized: "map.active.reroute_failed"))
                Button(String(localized: "map.route.calculate")) { coordinator.retry() }
            case .arrived: Text(String(localized: "android.map_route_arrived")).font(.titleMedium)
            }
        }
        if coordinator.recoveryFailed, !shownDestination.staysInApp {
            Text(String(localized: "map.active.recovery_failed")).foregroundStyle(.secondary)
        }
        if coordinator.voiceFailed {
            Text(String(localized: "map.active.voice_unavailable"))
                .foregroundStyle(.secondary)
        }
    }

    private var permissionNotice: some View {
        Group {
            Text(String(localized: "map.active.permission"))
            Button(String(localized: "map.active.open_settings")) {
                if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
            }
        }
    }

    private var guidanceControls: some View {
        Group {
            Text(String(localized: "map.active.background_notice"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
            Toggle(String(localized: "map.route.voice"), isOn: $viewModel.isVoiceGuidanceEnabled)
            Button(String(localized: "android.map_guidance_overview"), action: showWholeRoute)
            if let position = coordinator.currentPosition {
                Button(String(localized: "android.map_guidance_recenter")) {
                    camera = .region(MKCoordinateRegion(
                        center: position,
                        span: MKCoordinateSpan(latitudeDelta: 0.008, longitudeDelta: 0.008)
                    ))
                }
            }
            Button(String(localized: "map.active.stop"), role: .destructive) { coordinator.end() }
        }
    }

    private var previewControls: some View {
        Group {
            Text(String(localized: "android.map22_origin") + ": " + (manualOrigin?.label ?? String(localized: "map.active.position")))
            stopList
            Button(String(localized: "map.active.choose_origin")) { picking = .origin }
            if manualOrigin != nil {
                Button(String(localized: "map.active.position")) {
                    manualOrigin = nil
                    plan()
                }
            }
            Button(String(localized: "android.map22_stop")) { picking = .stop }
                .disabled(coordinator.stops.count >= NavigationCoordinator.maximumStops)
            roadChoices
            Button(String(localized: "map.route.calculate"), action: plan)
                .disabled(coordinator.phase == .planning)
            if !coordinator.legs.isEmpty {
                if !shownDestination.staysInApp {
                    Button(String(localized: "android.map25_save_route"), action: savePlan)
                        .disabled(isPlanSaved)
                    if let savedMessage { Text(savedMessage) }
                }
                Text(String(localized: "map.active.background_notice"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
                Button(String(localized: "map.active.start")) {
                    if let scope = viewModel.currentSavedMapScope { coordinator.start(in: scope) }
                }
                .buttonStyle(.abastevoWideFilled)
                .disabled(viewModel.currentSavedMapScope == nil)
            }
        }
    }

    private var stopList: some View {
        ForEach(Array(coordinator.stops.enumerated()), id: \.offset) { index, stop in
            HStack(spacing: 0) {
                Text(verbatim: "\(index + 1) · \(stop.label)").frame(maxWidth: .infinity, alignment: .leading)
                stopButton("arrow.up", label: String(localized: "android.map22_move_up"), stop: stop) { move(index, by: -1) }
                    .disabled(index == 0)
                stopButton("arrow.down", label: String(localized: "android.map22_move_down"), stop: stop) { move(index, by: 1) }
                    .disabled(index == coordinator.stops.count - 1)
                stopButton("xmark", label: String(localized: "android.map25_delete"), stop: stop) {
                    var stops = coordinator.stops
                    stops.remove(at: index)
                    visit(stops)
                }
            }
            .buttonStyle(.plain)
        }
    }

    private func stopButton(
        _ symbol: String, label: String, stop: EvRoutePoint, action: @escaping () -> Void
    ) -> some View {
        Button(action: action) { Image(systemName: symbol).frame(width: 44, height: 44) }
            .accessibilityLabel(label + " · " + stop.label)
    }

    private func move(_ index: Int, by offset: Int) {
        var stops = coordinator.stops
        guard stops.indices.contains(index), stops.indices.contains(index + offset) else { return }
        stops.swapAt(index, index + offset)
        visit(stops)
    }

    private func visit(_ stops: [EvRoutePoint]) {
        coordinator.visit(stops)
        plan()
    }

    private func savePlan() {
        guard let start = manualOrigin ?? coordinator.origin else { return }
        let origin = manualOrigin?.label ?? String(localized: "map.active.position")
        do {
            try viewModel.saveRoutePlan(
                name: String(localized: "android.map25_route_default_name") + " \(origin) → \(shownDestination.title)",
                points: [start] + coordinator.stops + [shownDestination.point], roads: coordinator.roads
            )
            isPlanSaved = true
            savedMessage = String(localized: "android.map25_msg_trip_saved")
        } catch SavedMapError.invalidRecord {
            savedMessage = String(localized: "android.map25_msg_error")
        } catch {
            savedMessage = (error as? SavedMapError ?? .localStorage).savedMessage
        }
    }

    private var roadChoices: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(String(localized: "android.map22_avoid")).font(.labelLarge).foregroundStyle(.secondary)
            FlowRow {
                PillButton(title: String(localized: "android.map22_tolls"), selected: coordinator.roads.avoidsTolls) {
                    var roads = coordinator.roads
                    roads.avoidsTolls.toggle()
                    choose(roads)
                }
                PillButton(title: String(localized: "android.map22_motorways"), selected: coordinator.roads.avoidsMotorways) {
                    var roads = coordinator.roads
                    roads.avoidsMotorways.toggle()
                    choose(roads)
                }
            }
            if shownDestination.asksForUnsupportedRoads {
                Text(String(localized: "map.route.avoid_unsupported")).font(.bodySmall).foregroundStyle(.secondary)
            }
        }
        .accessibilityElement(children: .contain)
    }

    private func choose(_ roads: NavigationRoadChoices) {
        IosHaptics.lightTap()
        coordinator.avoid(roads)
        plan()
    }

    private var externalNavigation: some View {
        PageSection {
            Button(String(localized: "map.route.open_apple_maps")) {
                NavigationCoordinator.mapItem(shownDestination.point).openInMaps(
                    launchOptions: [MKLaunchOptionsDirectionsModeKey: MKLaunchOptionsDirectionsModeDriving]
                )
            }
            if shownDestination.allowsWaze,
               let url = URL(string: "https://waze.com/ul?ll=\(shownDestination.latitude),\(shownDestination.longitude)&navigate=yes") {
                Link(String(localized: "map.route.open_waze"), destination: url)
            }
        }
    }

    private func plan() {
        coordinator.plan(destination: destination, from: manualOrigin) {
            await viewModel.requestRouteOrigin()
        }
    }

    private func showWholeRoute() {
        if let rect = coordinator.routeRect {
            camera = .rect(rect)
        } else if shownDestination.isRoutable {
            camera = .region(MKCoordinateRegion(
                center: shownDestination.coordinate,
                span: MKCoordinateSpan(latitudeDelta: 0.03, longitudeDelta: 0.03)
            ))
        }
    }

    private func estimate(metres: Double, seconds: TimeInterval) -> String {
        let distance = distanceText(metres)
        let time = Measurement(value: seconds / 60, unit: UnitDuration.minutes)
            .formatted(.measurement(width: .abbreviated, usage: .asProvided, numberFormatStyle: .number.precision(.fractionLength(0))))
        return String(localized: "android.map_route_estimate", defaultValue: "\(distance) · \(time)")
    }

    private func distanceText(_ metres: Double) -> String {
        Measurement(value: metres >= 1000 ? metres / 1000 : metres,
                    unit: metres >= 1000 ? UnitLength.kilometers : UnitLength.meters)
            .formatted(.measurement(width: .abbreviated, usage: .asProvided, numberFormatStyle: .number.precision(.fractionLength(0...1))))
    }
}

@MainActor
struct ActiveNavigationResumeButton: View {
    @ObservedObject var navigation: NavigationCoordinator
    let scope: SavedMapScope?
    let resume: (NavigationDestination) -> Void
    @State private var deciding = false

    var body: some View {
        if navigation.hasSession, let destination = navigation.destination {
            Button {
                resume(destination)
            } label: {
                Label(String(localized: "map.active.open"), systemImage: "location.north.line.fill")
            }
            .buttonStyle(.abastevoOutlined)
        } else if let scope, navigation.recovery != nil || navigation.recoveryFailed {
            Button { deciding = true } label: {
                if navigation.recoveryFailed {
                    Label(String(localized: "map.active.recovery_failed"), systemImage: "exclamationmark.triangle")
                } else {
                    Label(String(localized: "android.map23_resume"), systemImage: "arrow.clockwise.circle")
                }
            }
            .buttonStyle(.abastevoOutlined)
            .accessibilityIdentifier("map.guidance.recovery")
            .confirmationDialog(
                Text(navigation.recovery?.destination.label ?? String(localized: "map.active.recovery_failed")),
                isPresented: $deciding, titleVisibility: .visible
            ) {
                if navigation.recovery != nil {
                    Button(String(localized: "map.route.calculate")) {
                        if let target = navigation.resumeDestination(in: scope) { resume(target) }
                    }
                }
                Button(String(localized: "android.map25_record_discard"), role: .destructive) {
                    navigation.discardRecovery(in: scope)
                }
                Button(String(localized: "android.action_cancel"), role: .cancel) {}
            }
            .onChange(of: scope) { _, _ in deciding = false }
        }
    }
}

@MainActor
private struct NavigationPointPicker: View {
    @Environment(\.dismiss) private var dismiss
    let title: String
    let mapCenter: CLLocationCoordinate2D?
    let chose: (EvRoutePoint) -> Void
    @State private var latitude = ""
    @State private var longitude = ""
    @State private var query = ""
    @State private var results: [EvRoutePoint] = []
    @State private var loading = false
    @State private var unavailable = false

    private var term: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        NavigationStack {
            CardPage {
                if loading { ProgressView() }
                if unavailable {
                    Text(String(localized: "map.active.origin_failed"))
                }
                ForEach(Array(results.enumerated()), id: \.offset) { _, point in
                    Button {
                        chose(point)
                        dismiss()
                    } label: {
                        SelectorCard(title: point.label) { AbIcon("location_on_outlined") }
                    }
                    .buttonStyle(.plain)
                }
                if let mapCenter, let point = try? SavedGeoPoint(latitude: mapCenter.latitude, longitude: mapCenter.longitude) {
                    Button(String(localized: "android.map22_center")) { choose(point) }
                }
                FormField(String(localized: "android.map22_latitude"), text: $latitude)
                    .keyboardType(.numbersAndPunctuation)
                FormField(String(localized: "android.map22_longitude"), text: $longitude)
                    .keyboardType(.numbersAndPunctuation)
                Button(String(localized: "android.map22_coordinates")) {
                    if let typed { choose(typed) }
                }
                .disabled(typed == nil)
            }
            .rootPageTitle(title)
            .searchable(text: $query, prompt: String(localized: "map.active.search_origin"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
            .task(id: term) {
                await search(term)
            }
        }
    }

    private var typed: SavedGeoPoint? { try? SavedGeoPoint.parse(latitude: latitude, longitude: longitude) }

    private func choose(_ point: SavedGeoPoint) {
        chose(NavigationDestination.labelled(point))
        dismiss()
    }

    private func search(_ submitted: String) async {
        results = []
        unavailable = false
        loading = submitted.count >= 2
        guard loading else { return }
        defer { if submitted == term { loading = false } }
        do {
            try await Task.sleep(for: .milliseconds(300))
            let request = MKLocalSearch.Request()
            request.naturalLanguageQuery = String(submitted.prefix(160))
            request.resultTypes = [.address, .pointOfInterest]
            let response = try await MKLocalSearch(request: request).start()
            guard !Task.isCancelled, submitted == term else { return }
            results = response.mapItems.prefix(20).compactMap { item in
                let coordinate = item.placemark.coordinate
                let name = item.name ?? ""
                let address = item.placemark.title ?? ""
                let label = address.hasPrefix(name) ? address : [name, address].filter { !$0.isEmpty }.joined(separator: " · ")
                guard CLLocationCoordinate2DIsValid(coordinate), !label.isEmpty else { return nil }
                return EvRoutePoint(latitude: coordinate.latitude, longitude: coordinate.longitude, label: label)
            }
            unavailable = results.isEmpty
        } catch {
            if !Task.isCancelled && submitted == term { unavailable = true }
        }
    }
}
