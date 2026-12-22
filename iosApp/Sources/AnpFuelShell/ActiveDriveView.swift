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

/// A separate surface keeps the stop action reachable while large instructions scroll.
@MainActor
struct ActiveDriveView<Status: View>: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var coordinator: NavigationCoordinator
    let destination: NavigationDestination
    @Binding var voiceEnabled: Bool
    @ViewBuilder let status: () -> Status
    @State private var showSteps = false

    var body: some View {
        VStack(spacing: 8) {
            GeometryReader { frame in
                ScrollView {
                    VStack(spacing: 10) {
                        instruction
                        DrivingMap(coordinator: coordinator, destination: destination)
                        summary
                    }
                    .frame(minHeight: max(0, frame.size.height - 4))
                    .padding(.vertical, 2)
                }
                .scrollBounceBehavior(.basedOnSize)
            }
            Button(String(localized: "map.active.stop"), role: .destructive) { coordinator.end() }
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("guidance.stop")
        }
        .padding(12)
        .background(AbastevoTheme.screenBackground(scheme))
        .sheet(isPresented: $showSteps) {
            NavigationStack {
                CardPage {
                    PageSection(destination.title) {
                        let steps = coordinator.maneuvers
                        ForEach(steps.indices, id: \.self) { index in
                            if index != 0 { Divider() }
                            HStack(alignment: .firstTextBaseline) {
                                Text(verbatim: "\(index + 1)").font(.bodyMedium.monospacedDigit()).foregroundStyle(.secondary)
                                Text(steps[index]).fixedSize(horizontal: false, vertical: true)
                            }
                            .accessibilityElement(children: .combine)
                            .accessibilityIdentifier("guidance.step.\(index)")
                        }
                    }
                }
                .rootPageTitle(String(localized: "android.map_route_steps"))
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { showSteps = false }
                            .accessibilityIdentifier("guidance.closeSteps")
                    }
                }
            }
            .abastevoDefaults()
        }
        .onChange(of: coordinator.routeRevision) { _, _ in
            if coordinator.maneuvers.isEmpty { showSteps = false }
        }
    }

    private var instruction: some View {
        EnergiaCard {
            if case .active(.following) = coordinator.phase, let next = coordinator.progress?.nextManeuver {
                if let distance = coordinator.progress?.distanceToManeuverMeters, distance > 0 {
                    Label(DriveFormat.distanceText(distance), systemImage: "signpost.right.and.left.fill")
                        .font(.title2.bold().monospacedDigit())
                        .foregroundStyle(AbastevoTheme.accent(scheme))
                }
                Text(next.instruction).font(.titleMedium)
                    .accessibilityIdentifier("guidance.next")
            } else {
                Text(destination.title).font(.titleMedium)
            }
            status()
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    private var summary: some View {
        EnergiaCard {
            ViewThatFits(in: .horizontal) {
                HStack {
                    estimate.fixedSize()
                    Spacer(minLength: 6)
                    actions
                }
                VStack(alignment: .leading, spacing: 4) {
                    estimate
                    actions
                }
            }
            if let progress = coordinator.progress, coordinator.distance > 0 {
                ProgressView(value: max(0, min(1, 1 - progress.remainingMeters / coordinator.distance)))
                    .tint(AbastevoTheme.accent(scheme))
                    .accessibilityLabel(destination.title)
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    private var estimate: some View {
        Text(DriveFormat.estimate(
            metres: coordinator.progress?.remainingMeters ?? coordinator.distance,
            seconds: coordinator.progress?.remainingSeconds ?? coordinator.travelTime
        ))
        .font(.titleMedium.monospacedDigit())
        .accessibilityIdentifier("guidance.estimate")
    }

    private var actions: some View {
        HStack(spacing: 6) {
            DriveButton(
                icon: voiceEnabled && !coordinator.voiceFailed ? "speaker.wave.2.fill" : "speaker.slash.fill",
                label: voiceEnabled ? String(localized: "android.map_guidance_mute") : String(localized: "android.map_guidance_unmute"),
                id: "voice"
            ) { voiceEnabled.toggle() }
            DriveButton(icon: "list.bullet", label: String(localized: "android.map_route_steps"), id: "steps") {
                showSteps = true
            }
            .disabled(coordinator.maneuvers.isEmpty)
        }
    }
}

@MainActor
private struct DrivingMap: View {
    @ObservedObject var coordinator: NavigationCoordinator
    let destination: NavigationDestination
    @State private var camera: MapCameraPosition = .automatic
    @State private var visible: MapCamera?
    @State private var tracking = GuidanceCamera()

    var body: some View {
        VStack(spacing: 8) {
            Map(position: $camera, interactionModes: [.pan, .zoom, .rotate]) {
                Marker(destination.title, coordinate: destination.coordinate)
                ForEach(Array(coordinator.stops.enumerated()), id: \.offset) { _, stop in
                    Marker(stop.label, coordinate: CLLocationCoordinate2D(latitude: stop.latitude, longitude: stop.longitude))
                }
                ForEach(coordinator.driveLines, id: \.self) { line in
                    MapPolyline(line).stroke(AbastevoTheme.accentLight, lineWidth: 6)
                }
                if let fix = coordinator.liveFix {
                    Annotation(String(localized: "map.active.position"), coordinate: coordinate(fix.point)) {
                        Image(systemName: "circle.inset.filled")
                            .font(.title)
                            .symbolRenderingMode(.palette)
                            .foregroundStyle(.blue, .white)
                            .shadow(radius: 2)
                            .accessibilityLabel(String(localized: "map.active.position"))
                    }
                }
            }
            .mapControls {
                MapCompass()
                MapScaleView()
            }
            .frame(minHeight: 200, maxHeight: .infinity)
            .clipShape(RoundedRectangle(cornerRadius: 12))
            .onMapCameraChange(frequency: .onEnd) { change in visible = change.camera }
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
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 6) {
                    zoomButtons
                    positioning
                }.fixedSize()
                VStack(spacing: 6) {
                    HStack(spacing: 6) { zoomButtons }
                    HStack(spacing: 6) { positioning }
                }
            }
        }
    }

    @ViewBuilder private var zoomButtons: some View {
        DriveButton(icon: "minus", label: String(localized: "android.map_guidance_zoom_out"), id: "out") {
            zoom(inward: false)
        }
        DriveButton(icon: "plus", label: String(localized: "android.map_guidance_zoom_in"), id: "in") {
            zoom(inward: true)
        }
    }

    @ViewBuilder private var positioning: some View {
        DriveButton(icon: tracking.courseUp ? "location.north.fill" : "location.north",
                    label: String(localized: "android.map_guidance_orientation"), id: "orientation") {
            tracking.toggleOrientation()
            follow()
        }
        .disabled(coordinator.liveFix == nil)
        .accessibilityValue(tracking.courseUp ? String(localized: "map.active.course") : String(localized: "map.active.north"))
        DriveButton(icon: "point.topleft.down.to.point.bottomright.curvepath",
                    label: String(localized: "android.map_guidance_overview"), id: "overview", action: overview)
        DriveButton(icon: tracking.follows ? "location.fill" : "location",
                    label: String(localized: "android.map_guidance_recenter"), id: "center") {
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
        let extra = max(1, max(rect.size.width, rect.size.height) * 0.15)
        camera = .rect(rect.insetBy(dx: -extra, dy: -extra))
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

private struct DriveButton: View {
    @Environment(\.isEnabled) private var enabled
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let label: String
    let id: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: 20, weight: .semibold))
                .frame(width: 48, height: 48)
                .background(AbastevoTheme.cardBackground(scheme), in: Circle())
                .overlay(Circle().stroke(AbastevoTheme.cardBorder(scheme)))
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .opacity(enabled ? 1 : 0.45)
        .accessibilityLabel(label)
        .accessibilityIdentifier("guidance." + id)
    }
}
