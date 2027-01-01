import AnpFuelCore
import SwiftUI

/// What a mission or trip hands to the app's own route. It records, queues and sends nothing to the company.
struct EnterpriseNavigationRequest: Identifiable {
    enum Target {
        case stop(label: String, point: EvCoordinate, roads: NavigationRoadChoices)
        /// The driver confirms a result of this text before any route.
        case search(String)
    }

    let id = UUID()
    let target: Target
}

private struct EnterpriseNavigatorKey: EnvironmentKey {
    static let defaultValue: ((EnterpriseNavigationRequest) -> Void)? = nil
}

private struct EnterpriseGuidingKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    /// Opens the app's route over the company pages, so closing it returns to the same trip.
    var enterpriseNavigator: ((EnterpriseNavigationRequest) -> Void)? {
        get { self[EnterpriseNavigatorKey.self] }
        set { self[EnterpriseNavigatorKey.self] = newValue }
    }

    /// The app is guiding somebody now. Its speed is not known here, so nothing that needs a stopped vehicle is offered.
    var enterpriseGuiding: Bool {
        get { self[EnterpriseGuidingKey.self] }
        set { self[EnterpriseGuidingKey.self] = newValue }
    }
}

/// What the company tells the driver of the open trip: its route and the state of documents and maintenance.
struct EnterpriseTripFieldCards: View {
    @Environment(\.enterpriseNavigator) private var navigate
    @Environment(\.enterpriseGuiding) private var isGuiding
    /// Nil before the company answers on this opening; then only the kept route is shown.
    let field: EnterpriseTripField?
    let route: EnterpriseRouteHandover?
    /// Nil while this driver cannot write in the trip.
    let accept: ((EnterpriseRoutePlan) -> Void)?

    var body: some View {
        if let route { card(route.active, pending: route.pending) }
        if let field { management(field) }
    }

    private func card(_ plan: EnterpriseRoutePlan, pending: EnterpriseRoutePlan?) -> some View {
        FormCard(spacing: 8) {
            title(String(localized: "android.enterprise_route_card_title"))
            if field == nil {
                Text(String(localized: "android.enterprise_work_route_offline")).font(.bodySmall)
            }
            if let pending { revision(pending) }
            Text(String(format: String(localized: "android.enterprise_route_waypoints_summary"), locale: Locale.current,
                        Int64(1), Int64(plan.stops.count)))
            if plan.warnsHeavyVehicle {
                Text(String(localized: "android.enterprise_route_heavy_vehicle_warning"))
            }
            if plan.options.avoidFerry || plan.options.avoidUnpaved {
                Text(String(localized: "enterprise.route.avoid_unsupported"))
            }
            ForEach(plan.stops.dropFirst()) { stop in
                if let point = stop.point {
                    Button(stop.label) {
                        navigate?(EnterpriseNavigationRequest(target: .stop(
                            label: stop.label, point: point,
                            roads: NavigationRoadChoices(avoidsTolls: plan.options.avoidToll, avoidsMotorways: plan.options.avoidMotorway)
                        )))
                    }
                    .accessibilityIdentifier("enterprise-route-stop-\(stop.sequence)")
                } else {
                    Text(String(format: String(localized: "android.enterprise_route_text_stop_prompt"), locale: Locale.current, stop.label))
                }
            }
        }
        .privacySensitive()
    }

    /// BR-ROUTE-006: the trip goes on with its plan until the driver, stopped, takes the new one.
    @ViewBuilder
    private func revision(_ pending: EnterpriseRoutePlan) -> some View {
        Text(String(format: String(localized: "android.enterprise_route_pending_revision"), locale: Locale.current, pending.revision))
            .accessibilityIdentifier("enterprise-trip-route-pending-revision")
        if let accept {
            if isGuiding {
                Text(String(localized: "android.enterprise_work_speed_missing"))
            } else {
                Button(String(localized: "android.enterprise_route_apply_revision")) { accept(pending) }
                    .accessibilityIdentifier("enterprise-trip-route-apply-revision")
            }
        }
    }

    private func management(_ field: EnterpriseTripField) -> some View {
        FormCard(spacing: 8) {
            title(String(localized: "android.enterprise_mgmt_card_title"))
            if field.expiredDocuments > 0 {
                Text(String(format: String(localized: "android.enterprise_mgmt_compliance_expired"), locale: Locale.current,
                            field.expiredDocuments))
            } else if let days = field.nearestDueDays {
                Text(String(format: String(localized: "android.enterprise_mgmt_compliance_due_soon"), locale: Locale.current,
                            field.documentsDueSoon, days))
            } else {
                Text(String(localized: "android.enterprise_mgmt_compliance_ok")).font(.bodySmall)
            }
            if field.openMaintenanceRequests > 0 {
                Text(String(format: String(localized: "android.enterprise_mgmt_maint_requests_open"), locale: Locale.current,
                            field.openMaintenanceRequests))
            }
        }
    }

    private func title(_ text: String) -> some View {
        Text(text).font(.titleMedium).accessibilityAddTraits(.isHeader)
    }
}

/// "Navigate" to the approved destination of this mission or trip, or why there is none (Android `TripNavigationAction`).
struct EnterpriseTripDestinationAction: View {
    @Environment(\.enterpriseNavigator) private var navigate
    let destination: EnterpriseTripDestination

    var body: some View {
        switch destination {
        case .search(let text):
            Text(String(localized: "android.enterprise_route_not_recorded"))
            Button(String(localized: "android.enterprise_route_navigate")) {
                navigate?(EnterpriseNavigationRequest(target: .search(text)))
            }
            .accessibilityIdentifier("enterprise-route-navigate")
        case .missing(let reason):
            if let message = message(reason) { Text(message) }
        }
    }

    private func message(_ reason: EnterpriseTripDestination.Missing) -> String? {
        switch reason {
        case .companyUnit: return String(localized: "android.enterprise_route_unsupported_unit")
        case .noPlan: return String(localized: "android.enterprise_route_unsupported_no_plan")
        case .noMission: return String(localized: "android.enterprise_route_unsupported_no_mission")
        case .missionNotInCopy: return String(localized: "android.enterprise_route_unsupported_not_in_copy")
        case .notOwn: return nil
        }
    }
}

/// The app's own place search and route, kept away from other maps apps (B-BR-EMP-535).
@MainActor
struct EnterpriseNavigationCover: View {
    @ObservedObject var viewModel: AppStateViewModel
    let request: EnterpriseNavigationRequest
    @State private var destination: NavigationDestination?

    init(viewModel: AppStateViewModel, request: EnterpriseNavigationRequest) {
        self.viewModel = viewModel
        self.request = request
        if case .stop(let label, let point, let roads) = request.target {
            _destination = State(initialValue: Self.destination(label, at: point, roads: roads))
        }
    }

    var body: some View {
        Group {
            if let destination {
                ActiveNavigationSheetView(viewModel: viewModel, destination: destination)
            } else if case .search(let text) = request.target {
                MapDiscoverySearchSheet(
                    viewModel: viewModel, showStations: false, showCharging: false, onFocus: { _ in },
                    onSelect: { result in
                        guard let point = result.coordinate else { return }
                        destination = Self.destination(result.title, at: point)
                    },
                    destination: text
                )
            }
        }
        .abastevoDefaults()
    }

    private static func destination(
        _ title: String, at point: EvCoordinate, roads: NavigationRoadChoices = NavigationRoadChoices()
    ) -> NavigationDestination {
        NavigationDestination(
            title: title, latitude: point.latitude, longitude: point.longitude, allowsWaze: false, roads: roads,
            staysInApp: true, isCompanyTrip: true
        )
    }
}
