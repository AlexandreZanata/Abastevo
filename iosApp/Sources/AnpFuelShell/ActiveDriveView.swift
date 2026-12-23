import AnpFuelCore
import MapKit
import SwiftUI

enum DriveFormat {
    static func estimate(metres: Double, seconds: TimeInterval) -> String {
        let distance = distanceText(metres)
        guard let minutes = GuidanceEstimate.minutes(seconds: seconds) else { return distance }
        let time = minutes < 60
            ? String(localized: "android.map_route_minutes", defaultValue: "\(minutes) min")
            : String(localized: "android.map_route_hours_minutes", defaultValue: "\(minutes / 60) h \(minutes % 60) min")
        return String(localized: "android.map_route_estimate", defaultValue: "\(time) · \(distance)")
    }

    static func distanceText(_ metres: Double) -> String {
        let kilometres = metres >= 1_000
        return Measurement(value: kilometres ? metres / 1_000 : metres,
                           unit: kilometres ? UnitLength.kilometers : UnitLength.meters)
            .formatted(.measurement(width: .abbreviated, usage: .asProvided,
                                    numberFormatStyle: .number.precision(.fractionLength(0...(kilometres ? 1 : 0)))))
    }
}

/// Guidance over the map: the next turn, the camera buttons and what is left (Android `ActiveGuidancePanel`).
@MainActor
struct ActiveDriveView: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var coordinator: NavigationCoordinator
    let tolls: MapTollsModel
    let destination: NavigationDestination
    @Binding var voiceEnabled: Bool
    /// This guidance goes somewhere else than the place the driver just chose.
    let isOtherRoute: Bool
    let close: () -> Void
    @State private var showSteps = false

    var body: some View {
        DrivingMap(coordinator: coordinator, tolls: tolls, destination: destination)
            .safeAreaInset(edge: .top, spacing: 0) {
                DriveHeader(coordinator: coordinator, destination: destination, close: close)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                footer.padding(.horizontal, 12).padding(.vertical, 8)
            }
            .sheet(isPresented: $showSteps) { RouteStepsSheet(steps: coordinator.maneuvers).abastevoDefaults() }
            .onChange(of: coordinator.routeRevision) { _, _ in
                if coordinator.maneuvers.isEmpty { showSteps = false }
            }
    }

    private var footer: some View {
        VStack(spacing: 8) {
            HStack(spacing: 6) {
                BoundedColumn(limit: 90) {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 4) {
                            estimate
                            messages
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .scrollBounceBehavior(.basedOnSize)
                }
                DriveButton(
                    icon: voiceEnabled && !coordinator.voiceFailed ? "volume_up" : "volume_off",
                    label: voiceEnabled ? String(localized: "android.map_guidance_mute") : String(localized: "android.map_guidance_unmute"),
                    id: "voice"
                ) { voiceEnabled.toggle() }
                DriveButton(icon: "list", label: String(localized: "android.map_route_steps"), id: "steps") { showSteps = true }
                    .disabled(coordinator.maneuvers.isEmpty)
            }
            // Android closes the route with the guidance, and the map is back.
            Button(String(localized: "android.map23_stop")) {
                coordinator.stop()
                close()
            }
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("guidance.stop")
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .routeCard(scheme, shadow: 6)
    }

    private var estimate: some View {
        Text(DriveFormat.estimate(
            metres: coordinator.progress?.remainingMeters ?? coordinator.distance,
            seconds: coordinator.progress?.remainingSeconds ?? coordinator.travelTime
        ))
        .font(.titleLarge.monospacedDigit())
        .accessibilityIdentifier("guidance.estimate")
    }

    @ViewBuilder private var messages: some View {
        if isOtherRoute { note(String(localized: "android.map_route_stop_first")) }
        if let message { note(message) }
        if coordinator.phase == .active(.rerouteFailed), coordinator.liveFix != nil {
            Button(String(localized: "map.route.calculate")) { coordinator.retry() }.buttonStyle(.abastevoText)
        }
        if coordinator.voiceFailed { note(String(localized: "android.map23_voice_unavailable")) }
        if coordinator.recoveryFailed, !destination.staysInApp { note(String(localized: "map.active.recovery_failed")) }
    }

    private var message: String? {
        guard case .active(let state) = coordinator.phase else { return nil }
        switch state {
        case .waitingForFix, .following, .arrived: return nil
        case .weakSignal:
            return coordinator.liveFix == nil ? String(localized: "android.map23_gps_lost") : String(localized: "android.map23_gps_poor")
        case .offRoute: return String(localized: "map.active.off_route")
        case .rerouting: return String(localized: "android.map23_recalculating")
        case .rerouteFailed: return String(localized: "android.map23_reroute_failed")
        }
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.bodySmall)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityAddTraits(.updatesFrequently)
    }
}

/// The next turn: its arrow, how far it is and what to do there.
@MainActor
private struct DriveHeader: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    @ObservedObject var coordinator: NavigationCoordinator
    let destination: NavigationDestination
    let close: () -> Void

    private var next: NavigationGuidanceManeuver? {
        coordinator.phase == .active(.following) ? coordinator.progress?.nextManeuver : nil
    }

    var body: some View {
        HStack(spacing: 12) {
            AbIcon(turnIcon, size: 42).dynamicTypeSize(...DynamicTypeSize.xxLarge)
            VStack(alignment: .leading, spacing: 2) {
                Text(headline).font(.titleLarge.monospacedDigit())
                if let next {
                    Text(next.instruction)
                        .font(.bodyLarge)
                        .lineLimit(typeSize.isAccessibilitySize ? 4 : 2)
                        .accessibilityIdentifier("guidance.next")
                } else {
                    Text(destination.title).font(.bodyLarge).lineLimit(2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            // Android leaves with the system's back button and guidance goes on. The iPhone needs one of its own.
            PlainIconButton(icon: "expand_more", label: String(localized: "android.action_dismiss"), action: close)
                .accessibilityIdentifier("guidance.leave")
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.leading, 16)
        .padding([.trailing, .vertical], 8)
        .routeCard(scheme, shadow: 4, dark: 0x2F3033)
    }

    private var headline: String {
        if next != nil, let distance = coordinator.progress?.distanceToManeuverMeters, distance > 0 {
            return DriveFormat.distanceText(distance)
        }
        return coordinator.progress == nil
            ? String(localized: "android.map_host_waiting_fix") : String(localized: "android.map23_next")
    }

    private var turnIcon: String {
        guard next != nil else { return "straight" }
        switch coordinator.nextTurn {
        case .left: return "turn_left"
        case .right: return "turn_right"
        case .uTurn: return "u_turn_left"
        case .arrive: return "flag"
        case .straight, nil: return "straight"
        }
    }
}

@MainActor
private struct DrivingMap: View {
    @ObservedObject var coordinator: NavigationCoordinator
    @ObservedObject var tolls: MapTollsModel
    let destination: NavigationDestination
    @State private var camera: MapCameraPosition = .automatic
    @State private var visible: MapCamera?
    @State private var tracking = GuidanceCamera()

    var body: some View {
        Map(position: $camera, interactionModes: [.pan, .zoom, .rotate]) {
            RouteLineContent(lines: coordinator.driveLines, stops: coordinator.stops, destination: destination)
            // Nothing opens over the map while driving, so these pins cannot be chosen.
            MapTollMarkers(tolls: tolls.state.pins)
            if let fix = coordinator.liveFix {
                Annotation(String(localized: "map.active.position"), coordinate: coordinate(fix.point)) { position }
                    .annotationTitles(.hidden)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .onMapCameraChange(frequency: .onEnd) { change in visible = change.camera }
        // The automatic camera would also make room for tolls far from the route.
        .onAppear {
            if coordinator.liveFix == nil, let rect = coordinator.routeRect { camera = .framing(rect) }
        }
        .onChange(of: camera.positionedByUser) { _, manual in
            if manual { tracking.pan() }
        }
        .onChange(of: coordinator.liveFix, initial: true) { _, _ in follow() }
        .onChange(of: coordinator.routeRevision) { _, _ in
            switch tracking.mode {
            case .overview: overview()
            case .follow: follow()
            case .free: break
            }
        }
        .overlay(alignment: .bottomTrailing) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 6) {
                    zoomButtons
                    positioning
                }
                .fixedSize()
                VStack(alignment: .trailing, spacing: 6) {
                    HStack(spacing: 6) { zoomButtons }
                    HStack(spacing: 6) { positioning }
                }
            }
            .padding(.horizontal, 12)
        }
    }

    private var position: some View {
        Circle()
            .fill(Color(hex: 0x0087FF))
            .frame(width: 20, height: 20)
            .overlay { Circle().strokeBorder(.white, lineWidth: 3) }
            .shadow(radius: 2)
            .accessibilityLabel(String(localized: "map.active.position"))
    }

    @ViewBuilder private var zoomButtons: some View {
        DriveButton(icon: "remove", label: String(localized: "android.map_guidance_zoom_out"), id: "out") {
            zoom(inward: false)
        }
        DriveButton(icon: "add", label: String(localized: "android.map_guidance_zoom_in"), id: "in") {
            zoom(inward: true)
        }
    }

    @ViewBuilder private var positioning: some View {
        DriveButton(icon: "explore", label: String(localized: "android.map_guidance_orientation"), id: "orientation") {
            tracking.toggleOrientation()
            follow()
        }
        .disabled(coordinator.liveFix == nil)
        .accessibilityValue(tracking.courseUp ? String(localized: "map.active.course") : String(localized: "map.active.north"))
        DriveButton(icon: "route", label: String(localized: "android.map_guidance_overview"), id: "overview", action: overview)
        DriveButton(icon: "my_location", label: String(localized: "android.map_guidance_recenter"), id: "center") {
            tracking.recenter()
            follow()
        }
        .accessibilityValue(tracking.follows ? String(localized: "map.active.follow") : String(localized: "map.active.browse"))
    }

    private func coordinate(_ point: EvRoutePoint) -> CLLocationCoordinate2D {
        CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude)
    }

    private func follow() {
        guard let target = tracking.target(for: coordinator.liveFix) else { return }
        camera = .camera(MapCamera(centerCoordinate: coordinate(target.point), distance: target.distance,
                                   heading: target.heading, pitch: 0))
    }

    private func overview() {
        tracking.overview()
        guard let rect = coordinator.routeRect else {
            camera = .automatic
            return
        }
        camera = .framing(rect)
    }

    private func zoom(inward: Bool) {
        let source = camera.camera ?? visible
        let distance = tracking.zoom(inward: inward, visibleDistance: source?.distance ?? 0)
        if tracking.follows && coordinator.liveFix != nil {
            follow()
        } else if let source {
            camera = .camera(MapCamera(centerCoordinate: source.centerCoordinate, distance: distance,
                                       heading: source.heading, pitch: source.pitch))
        }
    }
}

/// Android's tonal icon button.
private struct DriveButton: View {
    @Environment(\.isEnabled) private var enabled
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let label: String
    let id: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            // The bar has a fixed size, so the icon does not grow with the text.
            AbIcon(icon)
                .dynamicTypeSize(.large)
                .foregroundStyle(AbastevoTheme.onAccentContainer(scheme))
                .frame(width: 48, height: 48)
                .background(AbastevoTheme.accentContainer(scheme), in: Circle())
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .opacity(enabled ? 1 : 0.45)
        .accessibilityLabel(label)
        .accessibilityIdentifier("guidance." + id)
    }
}
