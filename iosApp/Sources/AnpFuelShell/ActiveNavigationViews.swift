import AnpFuelCore
import CoreLocation
import MapKit
import SwiftUI
import UIKit

/// A route over the map: its preview, the guidance and the editor (Android `MapRouteOverlay.kt`).
@MainActor
struct ActiveNavigationSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var coordinator: NavigationCoordinator
    /// nil opens the editor to choose every point.
    @State private var target: NavigationDestination?
    @State private var manualOrigin: EvRoutePoint?
    @State private var camera: MapCameraPosition = .automatic
    @State private var mapCenter: CLLocationCoordinate2D?
    @State private var isEditing: Bool
    @State private var showsSteps = false

    private let automaticOrigin: Bool

    /// `region` is what the map showed, for a route that has no point yet.
    init(
        viewModel: AppStateViewModel, destination: NavigationDestination?,
        region: MKCoordinateRegion? = nil, automaticOrigin: Bool = true
    ) {
        self.viewModel = viewModel
        self.automaticOrigin = automaticOrigin
        let shown = viewModel.navigation
        _coordinator = ObservedObject(wrappedValue: shown)
        _target = State(initialValue: destination)
        let kept = shown.destination?.id == destination?.id ? shown.origin : destination?.origin
        _manualOrigin = State(initialValue: kept.flatMap { $0.label.isEmpty ? nil : $0 })
        if let region {
            _camera = State(initialValue: .region(region))
            _mapCenter = State(initialValue: region.center)
        }
        _isEditing = State(initialValue: !shown.hasSession && destination?.opensEditor ?? true)
    }

    private var shown: NavigationDestination? {
        if coordinator.hasSession, let active = coordinator.destination { return active }
        return target
    }

    var body: some View {
        Group {
            if coordinator.hasSession, let shown {
                ActiveDriveView(
                    coordinator: coordinator, tolls: viewModel.roadCosts.mapTolls, destination: shown,
                    voiceEnabled: $viewModel.isVoiceGuidanceEnabled, isOtherRoute: target.map { $0.id != shown.id } ?? true, close: close
                )
            } else {
                preview
            }
        }
        .statusBarStrip()
        .task(id: target?.id) { open() }
        .onDisappear {
            if !coordinator.hasSession, coordinator.destination?.id == target?.id, coordinator.phase == .planning {
                coordinator.stop()
            }
        }
        .onChange(of: coordinator.routeRevision) { _, _ in showWholeRoute() }
        .onChange(of: coordinator.hasSession) { _, active in
            guard !active else { return }
            if target == nil { target = coordinator.destination }
            showWholeRoute()
        }
        .onChange(of: viewModel.isVoiceGuidanceEnabled) { _, enabled in coordinator.voiceEnabled = enabled }
        .sheet(isPresented: $isEditing, onDismiss: { if target == nil, !coordinator.hasSession { close() } }) {
            RouteEditorSheet(
                viewModel: viewModel, coordinator: coordinator, target: $target, origin: $manualOrigin, mapCenter: mapCenter
            )
            .abastevoDefaults()
        }
        .sheet(isPresented: $showsSteps) { RouteStepsSheet(steps: coordinator.maneuvers).abastevoDefaults() }
    }

    private var preview: some View {
        RoutePreviewMap(
            coordinator: coordinator, tolls: viewModel.roadCosts.mapTolls, destination: target,
            showsPosition: viewModel.mapSession.showsPosition && viewModel.isRouteLocationAuthorized,
            camera: $camera, center: $mapCenter
        )
            .safeAreaInset(edge: .top, spacing: 0) {
                RoutePreviewHeader(coordinator: coordinator, destination: target, origin: manualOrigin, close: close)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                RoutePreviewFooter(
                    viewModel: viewModel, coordinator: coordinator, destination: target, origin: manualOrigin,
                    plan: plan, edit: { isEditing = true }, steps: { showsSteps = true }, close: close
                )
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
            }
    }

    private func open() {
        guard let target else { return }
        let otherSession = coordinator.hasSession && coordinator.destination?.id != target.id
        coordinator.prepare(destination: target)
        coordinator.voiceEnabled = viewModel.isVoiceGuidanceEnabled
        if automaticOrigin && !otherSession && coordinator.phase == .idle && target.isRoutable { plan() }
        showWholeRoute()
    }

    private func plan() {
        guard let target else { return }
        coordinator.prepare(destination: target)
        coordinator.plan(destination: target, from: manualOrigin) { await viewModel.requestRouteOrigin() }
    }

    /// Android removes the route from the same map, so this page leaves without an animation.
    private func close() {
        var instant = Transaction()
        instant.disablesAnimations = true
        withTransaction(instant) { dismiss() }
    }

    private func showWholeRoute() {
        if let rect = coordinator.routeRect {
            camera = .framing(rect)
        } else if let target, target.isRoutable {
            camera = .region(MKCoordinateRegion(
                center: target.coordinate, span: MKCoordinateSpan(latitudeDelta: 0.03, longitudeDelta: 0.03)
            ))
        }
    }
}

private struct RoutePreviewMap: View {
    @ObservedObject var coordinator: NavigationCoordinator
    @ObservedObject var tolls: MapTollsModel
    let destination: NavigationDestination?
    /// The marker of the map stays while its route is planned.
    let showsPosition: Bool
    @Binding var camera: MapCameraPosition
    @Binding var center: CLLocationCoordinate2D?

    var body: some View {
        Map(position: $camera, interactionModes: [.pan, .zoom, .rotate]) {
            if showsPosition { UserAnnotation() }
            RouteLineContent(
                lines: coordinator.driveLines, stops: coordinator.stops, destination: destination,
                origin: coordinator.legs.isEmpty ? nil : coordinator.origin
            )
            MapTollMarkers(tolls: tolls.state.pins, selected: tolls.state.selection?.id) { tolls.select($0) }
        }
        .tollLayer(tolls, isActive: !coordinator.hasSession)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .onMapCameraChange(frequency: .onEnd) { change in
            center = change.region.center
            tolls.show(change.region)
        }
        .accessibilityLabel(String(localized: "map.route.preview"))
    }
}

/// The road, its stops and its end.
struct RouteLineContent: MapContent {
    let lines: [MKPolyline]
    let stops: [EvRoutePoint]
    let destination: NavigationDestination?
    var origin: EvRoutePoint?

    var body: some MapContent {
        ForEach(lines, id: \.self) { line in
            // The blue of Android's map, with its darker edge.
            MapPolyline(line).stroke(Color(hex: 0x055FCD), style: StrokeStyle(lineWidth: 9, lineCap: .round, lineJoin: .round))
            MapPolyline(line).stroke(Color(hex: 0x0087FF), style: StrokeStyle(lineWidth: 6, lineCap: .round, lineJoin: .round))
        }
        if let origin {
            Annotation(origin.label, coordinate: place(origin)) {
                Circle().fill(.white).frame(width: 14, height: 14)
                    .overlay { Circle().strokeBorder(AbastevoTheme.ink, lineWidth: 3) }
            }
            .annotationTitles(.hidden)
        }
        ForEach(Array(stops.enumerated()), id: \.offset) { index, stop in
            Marker(stop.label, monogram: Text((index + 1).formatted()), coordinate: place(stop)).tint(AbastevoTheme.ink)
        }
        if let destination {
            Marker(destination.title, coordinate: destination.coordinate).tint(AbastevoTheme.accentLight)
        }
    }

    private func place(_ point: EvRoutePoint) -> CLLocationCoordinate2D {
        CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude)
    }
}

/// Where the route goes, over the map.
private struct RoutePreviewHeader: View {
    @ObservedObject var coordinator: NavigationCoordinator
    let destination: NavigationDestination?
    let origin: EvRoutePoint?
    let close: () -> Void

    var body: some View {
        let title = destination?.title ?? String(localized: "android.map22_destination")
        if coordinator.phase == .active(.arrived), coordinator.destination?.id == destination?.id {
            RouteHeaderCard(title: String(localized: "android.map_route_arrived"), detail: title, close: close)
        } else {
            RouteHeaderCard(
                title: title,
                detail: String(localized: "android.map22_origin") + ": " + (origin?.label ?? String(localized: "map.active.position")),
                close: close
            )
        }
    }
}

private struct RouteHeaderCard: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let detail: String?
    let close: () -> Void

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.titleLarge)
                    .lineLimit(2)
                    .accessibilityAddTraits(.isHeader)
                if let detail { Text(detail).font(.bodySmall).lineLimit(2) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            PlainIconButton(icon: "close", label: String(localized: "android.action_dismiss"), action: close)
                .accessibilityIdentifier("map.route.close")
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.leading, 16)
        .padding([.trailing, .vertical], 8)
        .routeCard(scheme, shadow: 4)
    }
}

/// The route page while the entrance of a station is checked, or when its position is not good enough for a route.
struct RouteCheckView: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    /// nil when there is no position to go to.
    let point: CLLocationCoordinate2D?
    let close: () -> Void
    @State private var camera: MapCameraPosition = .automatic

    var body: some View {
        Map(position: $camera) {
            if let point { Marker(title, coordinate: point).tint(AbastevoTheme.accentLight) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .safeAreaInset(edge: .top, spacing: 0) {
            RouteHeaderCard(title: title, detail: nil, close: close).padding(.horizontal, 12).padding(.vertical, 8)
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            status
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(16)
                .routeCard(scheme, shadow: 6)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
        }
        .statusBarStrip()
        .onAppear {
            guard let point else { return }
            camera = .region(MKCoordinateRegion(center: point, span: MKCoordinateSpan(latitudeDelta: 0.03, longitudeDelta: 0.03)))
        }
    }

    @ViewBuilder private var status: some View {
        if point == nil {
            Text(String(localized: "map.route.destination_unverified")).font(.bodyLarge).foregroundStyle(AbastevoTheme.error(scheme))
        } else {
            VStack(alignment: .leading, spacing: 8) {
                Text(String(localized: "android.map_route_checking_entrance")).font(.bodyLarge)
                ProgressView().progressViewStyle(.linear)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .accessibilityElement(children: .combine)
        }
    }
}

extension MapCameraPosition {
    /// `rect` with some road around it. `margin` counts in map points and keeps a single place from filling the screen.
    static func framing(_ rect: MKMapRect, margin: Double = 1) -> MapCameraPosition {
        let extra = max(margin, max(rect.size.width, rect.size.height) * 0.15)
        return .rect(rect.insetBy(dx: -extra, dy: -extra))
    }
}

extension View {
    /// Android's `surfaceContainerHigh`: white, and one step lighter than a card in the dark theme.
    func routeCard(_ scheme: ColorScheme, shadow: CGFloat, dark: UInt32 = 0x26272A) -> some View {
        let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
        return frame(maxWidth: .infinity)
            .background(scheme == .dark ? Color(hex: dark) : AbastevoTheme.paper, in: shape)
            .clipShape(shape)
            .shadow(color: .black.opacity(0.2), radius: shadow, y: 2)
    }
}

/// Estimate and actions of the preview. It scrolls past Android's 320 points.
@MainActor
private struct RoutePreviewFooter: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var coordinator: NavigationCoordinator
    let destination: NavigationDestination?
    let origin: EvRoutePoint?
    let plan: () -> Void
    let edit: () -> Void
    let steps: () -> Void
    let close: () -> Void
    @State private var choosesApp = false

    /// Another route may have just ended. Its preview is never this one's.
    private var isCurrent: Bool { destination != nil && coordinator.destination?.id == destination?.id }
    private var hasRoute: Bool { isCurrent && coordinator.origin != nil && coordinator.phase != .active(.arrived) }
    private var isWaiting: Bool {
        guard isCurrent else { return false }
        return coordinator.phase == .planning || coordinator.phase == .permissionRequested
    }

    var body: some View {
        BoundedColumn(limit: typeSize.isAccessibilitySize ? 420 : 320) {
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    if isCurrent, coordinator.phase == .active(.arrived) {
                        Button(String(localized: "android.action_dismiss"), action: close).buttonStyle(.abastevoWideFilled)
                            .accessibilityIdentifier("map.route.done")
                    } else {
                        content
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(16)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .routeCard(scheme, shadow: 6)
    }

    @ViewBuilder private var content: some View {
        if hasRoute {
            Text(DriveFormat.estimate(metres: coordinator.distance, seconds: coordinator.travelTime))
                .font(.titleLarge.monospacedDigit())
                .accessibilityIdentifier("map.route.estimate")
        }
        RouteStatus(viewModel: viewModel, coordinator: coordinator, destination: destination, isCurrent: isCurrent)
        if hasRoute {
            tolls
            startButton
        } else if destination?.isRoutable == true, !isWaiting {
            Button(String(localized: "map.route.calculate"), action: plan)
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("map.route.calculate")
        }
        if let destination, destination.isRoutable, !destination.staysInApp { externalButton(destination) }
        actions
        if hasRoute {
            Text(String(localized: "map.active.background_notice"))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }

    /// It follows the planned route by itself and opens the full list.
    private var tolls: some View { RouteTollsRow(viewModel: viewModel) }

    private var startButton: some View {
        Button(String(localized: "android.map23_start")) {
            if let scope = viewModel.currentSavedMapScope { coordinator.start(in: scope) }
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(viewModel.currentSavedMapScope == nil)
        .accessibilityIdentifier("map.route.start")
    }

    private var actions: some View {
        FlowRow(spacing: 8, lineSpacing: 8) {
            Button(String(localized: "android.map_route_edit"), action: edit)
                .buttonStyle(.abastevoOutlined)
                .accessibilityIdentifier("map.route.edit")
            if hasRoute, !coordinator.maneuvers.isEmpty {
                Button(String(localized: "android.map_route_steps"), action: steps)
                    .buttonStyle(.abastevoText)
                    .accessibilityIdentifier("map.route.steps")
            }
        }
    }

    // MARK: Other maps app

    private func externalButton(_ destination: NavigationDestination) -> some View {
        Button(String(localized: "android.map_route_external")) {
            if waze(destination) == nil { openAppleMaps(destination) } else { choosesApp = true }
        }
        .buttonStyle(.abastevoWideOutlined)
        .accessibilityIdentifier("map.route.external")
        .confirmationDialog(
            Text(String(localized: "android.map_route_external")), isPresented: $choosesApp, titleVisibility: .visible
        ) {
            Button(String(localized: "map.route.open_apple_maps")) { openAppleMaps(destination) }
            if let url = waze(destination) {
                Button(String(localized: "map.route.open_waze")) { UIApplication.shared.open(url) }
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        }
    }

    private func waze(_ destination: NavigationDestination) -> URL? {
        guard destination.allowsWaze else { return nil }
        return URL(string: "https://waze.com/ul?ll=\(destination.latitude),\(destination.longitude)&navigate=yes")
    }

    private func openAppleMaps(_ destination: NavigationDestination) {
        NavigationCoordinator.mapItem(destination.point).openInMaps(
            launchOptions: [MKLaunchOptionsDirectionsModeKey: MKLaunchOptionsDirectionsModeDriving]
        )
    }
}

/// What the preview waits for, what went wrong and what the driver has to check.
@MainActor
struct RouteStatus: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var coordinator: NavigationCoordinator
    let destination: NavigationDestination?
    var isCurrent = true

    var body: some View {
        if let destination, !destination.isRoutable {
            failure(String(localized: "map.route.destination_unverified"))
        } else if isCurrent {
            phase
            if destination != nil, coordinator.needsOrigin {
                note(String(localized: "android.map_route_choose_origin"))
            }
            if coordinator.recoveryFailed, destination?.staysInApp == false {
                failure(String(localized: "map.active.recovery_failed"))
            }
            if destination?.approximateEntrance == true { note(String(localized: "android.map_route_approximate")) }
            if coordinator.hasRoadNotices { note(String(localized: "ev.trip.road_warning")) }
            if destination?.asksForUnsupportedRoads == true { note(String(localized: "map.route.avoid_unsupported")) }
        }
    }

    @ViewBuilder private var phase: some View {
        switch coordinator.phase {
        case .planning: waiting(String(localized: "android.map_route_calculating"))
        case .permissionRequested: waiting(String(localized: "android.map_route_locating"))
        case .originUnavailable:
            if viewModel.isRouteLocationAuthorized {
                failure(String(localized: "android.map22_fix_error"))
            } else {
                denied
            }
        case .permissionDenied: denied
        case .providerFailed: failure(String(localized: "map.route.failed"))
        case .idle, .preview, .active: EmptyView()
        }
    }

    @ViewBuilder private var denied: some View {
        failure(String(localized: "android.map_route_denied"))
        Button(String(localized: "map.active.open_settings")) {
            if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
        }
        .buttonStyle(.abastevoText)
    }

    private func waiting(_ text: String) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(text).font(.bodyLarge)
            ProgressView().progressViewStyle(.linear)
        }
        .accessibilityElement(children: .combine)
    }

    private func failure(_ text: String) -> some View {
        Text(text)
            .font(.bodyLarge)
            .foregroundStyle(AbastevoTheme.error(scheme))
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityAddTraits(.updatesFrequently)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodySmall).fixedSize(horizontal: false, vertical: true)
    }
}

/// Every instruction of the route, over the map. Closing it keeps the destination.
struct RouteStepsSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    let steps: [String]

    var body: some View {
        VStack(spacing: 0) {
            MapSheetHeader(
                title: String(localized: "android.map_route_steps"), closeLabel: String(localized: "android.feed_close"),
                closeIdentifier: "guidance.closeSteps"
            ) { dismiss() }
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    if steps.isEmpty { Text(String(localized: "android.map_no_results")).font(.bodyLarge) }
                    ForEach(steps.indices, id: \.self) { index in
                        Text(verbatim: "\(index + 1). \(steps[index])")
                            .font(.bodyLarge)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .accessibilityIdentifier("guidance.step.\(index)")
                    }
                }
                .padding(.horizontal, 24)
                .padding(.vertical, 12)
            }
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.height(480), .large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
    }
}

/// Guidance that runs or was cut off, as a pill over the map.
struct ActiveNavigationResumeButton: View {
    @ObservedObject var navigation: NavigationCoordinator
    let scope: SavedMapScope?
    let resume: (NavigationDestination) -> Void
    @State private var deciding = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        if navigation.hasSession, let destination = navigation.destination {
            Button {
                resume(destination)
            } label: {
                MapPillLabel(title: String(localized: "map.active.open")) {
                    AbIcon("navigation", size: 20).foregroundStyle(AbastevoTheme.accent(scheme))
                }
            }
            .buttonStyle(.plain)
        } else if let scope, navigation.recovery != nil || navigation.recoveryFailed {
            Button { deciding = true } label: {
                if navigation.recoveryFailed {
                    MapPillLabel(title: String(localized: "map.active.recovery_failed")) {
                        AbIcon("warning_amber_outlined", size: 20).foregroundStyle(AbastevoTheme.error(scheme))
                    }
                } else {
                    MapPillLabel(title: String(localized: "android.map23_resume")) {
                        AbIcon("restore", size: 20).foregroundStyle(AbastevoTheme.accent(scheme))
                    }
                }
            }
            .buttonStyle(.plain)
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
