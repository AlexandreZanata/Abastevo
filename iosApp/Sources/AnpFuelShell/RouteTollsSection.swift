import AnpFuelCore
import SwiftUI

/// Where the tolls of a route lead. Opening the expense form never saves by itself.
enum RouteTollsExit: Identifiable, Equatable {
    case calculator
    case garage
    case expense(vehicleId: String, centavos: Int64)

    var id: String {
        switch self {
        case .calculator: return "calculator"
        case .garage: return "garage"
        case .expense(let vehicleId, _): return "expense-" + vehicleId
        }
    }
}

/// One line on the route card with the toll total; it opens the full list (B-BR-MAP-ROUTE-TOLL-01).
/// Nothing shows before the tolls of the route are known.
@MainActor
struct RouteTollsRow: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var tolls: RouteTollsModel
    @State private var showsList = false
    @State private var next: RouteTollsExit?
    @State private var page: RouteTollsExit?

    init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        _tolls = ObservedObject(wrappedValue: viewModel.roadCosts.routeTolls)
    }

    var body: some View {
        if let summary = tolls.state.summary {
            Button { showsList = true } label: { Text(label(summary)).multilineTextAlignment(.center) }
                .buttonStyle(.abastevoWideOutlined)
                .accessibilityIdentifier("map-route-tolls")
                // The list has to be gone before the page over it can open.
                .sheet(isPresented: $showsList, onDismiss: { page = next; next = nil }) {
                    RouteTollsSheet(tolls: tolls) { exit in
                        next = exit
                        showsList = false
                    }
                    .abastevoDefaults()
                }
                .modifier(RouteTollsPages(viewModel: viewModel, page: $page))
        }
    }

    private func label(_ summary: RouteTollSummary) -> String {
        if tolls.state.tolls?.catalogAvailable != true { return String(localized: "android.road_route_title") }
        if summary.charges.isEmpty { return String(localized: "android.road_route_button_none") }
        let total = summary.priced == 0
            ? String(localized: "android.road_price_missing") : RoadCostText.money(summary.totalCentavos)
        return String(format: String(localized: "android.road_route_button"), summary.charges.count, total)
    }
}

/// The full list inside another page, as in the route editor.
@MainActor
struct RouteTollsPanel: View {
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject private var tolls: RouteTollsModel
    @State private var page: RouteTollsExit?

    init(viewModel: AppStateViewModel) {
        self.viewModel = viewModel
        _tolls = ObservedObject(wrappedValue: viewModel.roadCosts.routeTolls)
    }

    var body: some View {
        RouteTollsSection(state: tolls.state, onSelectClass: { tolls.selectClass($0) }, open: { page = $0 })
            .modifier(RouteTollsPages(viewModel: viewModel, page: $page))
    }
}

@MainActor
private struct RouteTollsSheet: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var tolls: RouteTollsModel
    let open: (RouteTollsExit) -> Void

    var body: some View {
        ScrollView {
            RouteTollsSection(state: tolls.state, onSelectClass: { tolls.selectClass($0) }, open: open)
                .padding(.horizontal, 16)
                .padding(.top, 24)
                .padding(.bottom, 16)
        }
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
    }
}

/// Pages over the route, so the way back returns to it.
private struct RouteTollsPages: ViewModifier {
    @ObservedObject var viewModel: AppStateViewModel
    @Binding var page: RouteTollsExit?

    func body(content: Content) -> some View {
        content.pageCover(item: $page) { exit in
            switch exit {
            case .calculator: TripCalculatorPage(viewModel: viewModel, fromRoute: true)
            case .garage: VehiclesAndLedgerSheetView(viewModel: viewModel)
            case .expense(let vehicleId, let centavos):
                RouteTollExpensePage(viewModel: viewModel, vehicleId: vehicleId, centavos: centavos)
            }
        }
    }
}

private struct RouteTollExpensePage: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    let vehicleId: String
    let centavos: Int64

    var body: some View {
        NavigationStack {
            TollExpenseView(viewModel: viewModel, vehicleId: vehicleId, centavos: centavos)
                .environment(\.isRootPage, true)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                }
        }
    }
}

/// Tolls, total and known fuel of the planned route, worked out on the device.
struct RouteTollsSection: View {
    @Environment(\.colorScheme) private var scheme
    let state: RouteTollsState
    let onSelectClass: (TollVehicleClass) -> Void
    let open: (RouteTollsExit) -> Void

    var body: some View {
        if let tolls = state.tolls, let summary = state.summary {
            VStack(alignment: .leading, spacing: 12) {
                Text(String(localized: "android.road_route_title")).font(.titleLarge).accessibilityAddTraits(.isHeader)
                if tolls.catalogAvailable {
                    known(summary)
                } else {
                    Text(String(localized: "android.road_route_no_catalog")).font(.bodyLarge)
                }
                RouteTollActions(total: summary.totalCentavos, vehicles: state.vehicles, open: open)
                RoadNote(text: String(localized: "android.road_private"))
                if let day = tolls.generatedOn { RoadNote(text: RoadCostText.listDate(day)) }
                if let attribution = tolls.attribution { RoadNote(text: attribution) }
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("route-tolls")
        }
    }

    @ViewBuilder private func known(_ summary: RouteTollSummary) -> some View {
        TollClassField(selected: state.vehicleClass, onSelect: onSelectClass)
        FormCard(spacing: 8) {
            if summary.charges.isEmpty {
                Text(String(localized: "android.road_route_none")).font(.bodyLarge)
            } else {
                Text(String(format: String(localized: "android.road_total"), RoadCostText.money(summary.totalCentavos)))
                    .font(.titleLarge)
                    .accessibilityIdentifier("route-tolls-total")
                TollTotalNotes(summary: summary)
            }
            if let fuel = state.fuel { RouteFuelRows(fuel: fuel, tollCentavos: summary.totalCentavos) }
        }
        if summary.hasFreeFlow {
            FormCard(spacing: 8) {
                FreeFlowNotice(dueDays: state.directory?.freeFlowDueDays, operators: summary.freeFlowOperators(state.directory))
            }
        }
        if !summary.charges.isEmpty { TollChargeList(charges: summary.charges) }
    }
}

/// Fuel with every fact it came from.
private struct RouteFuelRows: View {
    let fuel: RouteFuelEstimate
    let tollCentavos: Int64

    var body: some View {
        Text(String(format: String(localized: "android.road_fuel"), RoadCostText.money(fuel.centavos)))
            .font(.titleMedium)
            .accessibilityIdentifier("route-fuel")
        RoadNote(text: String(
            format: String(localized: "android.road_fuel_basis"), fuel.vehicleName, consumption,
            fuel.product.localizedName, RoadCostText.unitPrice(fuel.price.unitMilli), fuel.price.municipality,
            AnpWeekText.compact(fuel.price.week)
        ))
        if tollCentavos > 0 {
            Text(String(format: String(localized: "android.road_trip_sum"), RoadCostText.money(fuel.centavos + tollCentavos)))
                .font(.titleMediumBold)
                .accessibilityIdentifier("route-fuel-and-tolls")
        }
    }

    /// Says which of the car's two published values was used; a measured one stands alone.
    private var consumption: String {
        let value = RoadCostText.number(fuel.kmPerLitre) + " km/" + (fuel.product == .cng ? "m³" : "L")
        switch fuel.basis {
        case .measured: return value
        case .city: return String(format: String(localized: "android.road_used_city"), value)
        case .highway: return String(format: String(localized: "android.road_used_highway"), value)
        }
    }
}

/// The calculator and, once a total and the garage are known, the expense.
private struct RouteTollActions: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    let total: Int64
    let vehicles: [ExpenseVehicle]?
    let open: (RouteTollsExit) -> Void
    @State private var choosesVehicle = false

    private var owned: [ExpenseVehicle]? { total > 0 ? vehicles : nil }

    var body: some View {
        let layout = typeSize.stacksPairs ? AnyLayout(VStackLayout(spacing: 12)) : AnyLayout(HStackLayout(spacing: 8))
        layout {
            Button { open(.calculator) } label: {
                Text(String(localized: "android.road_open_calculator")).multilineTextAlignment(.center)
            }
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("route-open-calculator")
            if let owned { expense(owned) }
        }
        if owned?.isEmpty == false { RoadNote(text: String(localized: "android.road_add_expense_note")) }
    }

    private func expense(_ owned: [ExpenseVehicle]) -> some View {
        Button {
            switch owned.count {
            case 0: open(.garage)
            case 1: open(.expense(vehicleId: owned[0].id, centavos: total))
            default: choosesVehicle = true
            }
        } label: {
            Text(owned.isEmpty ? String(localized: "android.driver_hub_add_vehicle") : String(localized: "android.road_add_expense"))
                .multilineTextAlignment(.center)
        }
        .buttonStyle(.abastevoWideOutlined)
        .accessibilityIdentifier("route-add-expense")
        .confirmationDialog(
            Text(String(localized: "android.road_choose_vehicle")), isPresented: $choosesVehicle, titleVisibility: .visible
        ) {
            ForEach(owned) { vehicle in
                Button(vehicle.name) { open(.expense(vehicleId: vehicle.id, centavos: total)) }
            }
            Button(String(localized: "android.action_cancel"), role: .cancel) {}
        }
    }
}
