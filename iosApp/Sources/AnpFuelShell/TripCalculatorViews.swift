import AnpFuelCore
import SwiftUI
import UIKit

/// The calculator over another page, as from the planned route.
struct TripCalculatorPage: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var viewModel: AppStateViewModel
    let fromRoute: Bool

    var body: some View {
        NavigationStack {
            TripCalculatorView(viewModel: viewModel, fromRoute: fromRoute)
                .environment(\.isRootPage, true)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        PageBackButton { dismiss() }
                    }
                }
        }
    }
}

/// B-BR-ROAD-05: joins every cost of a trip (Android `TripCalculatorScreen.kt`).
@MainActor
struct TripCalculatorView: View {
    private enum Door: Identifiable {
        case premium, signIn
        var id: Self { self }
    }

    private static let resultAnchor = "result"

    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var phase
    @ObservedObject var viewModel: AppStateViewModel
    @StateObject private var trip: TripCalculatorModel
    @State private var door: Door?

    init(viewModel: AppStateViewModel, fromRoute: Bool) {
        self.viewModel = viewModel
        _trip = StateObject(wrappedValue: TripCalculatorModel(host: viewModel, fromRoute: fromRoute))
    }

    var body: some View {
        ScrollViewReader { page in
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    switch trip.state.access {
                    case .checking: LoadingStateView()
                    case .allowed: calculator
                    default: TripAccessCard(trip: trip, openPremium: { door = .premium }, signIn: { door = .signIn })
                    }
                }
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
            }
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: trip.state.result) { _, result in
                guard let result else { return }
                withAnimation { page.scrollTo(Self.resultAnchor, anchor: .top) }
                Self.announce(String(localized: "android.road_result_total") + ": " + RoadCostText.money(result.cost.totalCentavos))
            }
        }
        .pageTitle(String(localized: "android.road_open_calculator"))
        .task { trip.refreshAccess() }
        .onChange(of: trip.state.problem) { _, problem in if let problem { Self.announce(Self.text(problem)) } }
        .onChange(of: trip.state.invalid) { _, invalid in
            if !invalid.isEmpty { Self.announce(String(localized: "android.road_field_invalid")) }
        }
        .onChange(of: phase) { _, now in if now == .active { trip.refreshAccess() } }
        // A purchase or a sign-in counts as soon as its page closes.
        .pageCover(item: $door, onDismiss: { trip.refreshAccess() }) { door in
            switch door {
            case .signIn: AuthSheetView(viewModel: viewModel)
            case .premium: premium
            }
        }
    }

    @ViewBuilder private var premium: some View {
        if viewModel.currentAccountIdOrNil == nil {
            PremiumGuestOverview(host: viewModel) { door = .signIn }
        } else {
            PremiumStoreSheetView(model: viewModel.premiumStore)
        }
    }

    @ViewBuilder private var calculator: some View {
        TripRoadSection(trip: trip)
        TripEnergySection(trip: trip)
        TripExtrasSection(trip: trip)
        if let problem = trip.state.problem {
            warning(Self.text(problem)).accessibilityIdentifier("trip-problem")
        }
        if !trip.state.invalid.isEmpty { warning(String(localized: "android.road_field_invalid")) }
        Button(String(localized: "android.road_calculate")) {
            IosHaptics.lightTap()
            trip.calculate()
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(trip.state.calculating)
        .accessibilityIdentifier("trip-calculate")
        if trip.state.calculating {
            ProgressView().frame(maxWidth: .infinity).accessibilityLabel(String(localized: "android.state_loading"))
        }
        if let result = trip.state.result { TripResultView(result: result).id(Self.resultAnchor) }
        RoadNote(text: String(localized: "android.road_plan_kept"))
    }

    private func warning(_ text: String) -> some View {
        Text(text)
            .font(.bodyLarge)
            .foregroundStyle(AbastevoTheme.error(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// Android reads these lines aloud as they appear.
    private static func announce(_ text: String) { UIAccessibility.post(notification: .announcement, argument: text) }

    private static func text(_ problem: TripProblem) -> String {
        switch problem {
        case .cities: return String(localized: "android.road_need_cities")
        case .noRoute: return String(localized: "android.road_no_route")
        case .unavailable: return String(localized: "android.road_unavailable")
        }
    }
}

/// Why the calculator is closed and the one way in; the free parts of the route are never touched.
private struct TripAccessCard: View {
    @ObservedObject var trip: TripCalculatorModel
    let openPremium: () -> Void
    let signIn: () -> Void

    var body: some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.road_locked_title")).font(.titleLarge).accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.road_locked_body")).font(.bodyMedium)
            if trip.state.access == .offline {
                Text(String(localized: "android.road_access_offline")).font(.bodyMedium)
                Button(String(localized: "android.driver_hub_retry")) { trip.refreshAccess() }
                    .buttonStyle(.abastevoWideFilled)
            } else {
                offer
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("trip-access")
    }

    @ViewBuilder private var offer: some View {
        if let plan = trip.teaser { Text(plan.offer.terms).font(.text(15, bold: true)) }
        Button(
            trip.teaser?.trial == true
                ? String(localized: "android.premium_offer_try_free") : String(localized: "android.vehicle_view_premium"),
            action: openPremium
        )
        .buttonStyle(.abastevoWideFilled)
        .accessibilityIdentifier("trip-open-premium")
        if trip.state.access == .signedOut {
            RoadNote(text: String(localized: "android.road_signed_out"))
            Button(String(localized: "android.driver_hub_sign_in"), action: signIn)
                .buttonStyle(.abastevoWideOutlined)
                .accessibilityIdentifier("trip-sign-in")
        }
    }
}

private struct TripSection<Content: View>: View {
    let title: String
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.titleMedium).accessibilityAddTraits(.isHeader)
            FormCard(spacing: 8, content: content)
        }
    }
}

private struct TripChip: View {
    let title: String
    let id: String
    let isSelected: Bool
    let action: () -> Void

    var body: some View {
        PillButton(title: title, selected: isSelected) {
            IosHaptics.lightTap()
            action()
        }
        .accessibilityIdentifier(id)
    }
}

/// Two short numbers share a row unless large text needs the full width.
private struct TripPair<First: View, Second: View>: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    @ViewBuilder let first: () -> First
    @ViewBuilder let second: () -> Second

    var body: some View {
        let layout = typeSize.stacksPairs
            ? AnyLayout(VStackLayout(spacing: 8)) : AnyLayout(HStackLayout(alignment: .top, spacing: 8))
        layout {
            first()
            second()
        }
    }
}

/// One number of the plan, kept as the person typed it.
private struct TripNumber: View {
    private static let maximumCharacters = 16

    @ObservedObject var trip: TripCalculatorModel
    let title: String
    let field: TripField
    let value: WritableKeyPath<TripPlan, String>

    var body: some View {
        CheckedField(
            label: title,
            text: Binding(
                get: { trip.state.plan[keyPath: value] },
                set: { typed in
                    let kept = String(typed.prefix(Self.maximumCharacters))
                    if kept != trip.state.plan[keyPath: value] { trip.edit { $0[keyPath: value] = kept } }
                }
            ),
            error: trip.state.invalid.contains(field) ? String(localized: "android.road_field_invalid") : nil
        )
        .keyboardType(.decimalPad)
        .accessibilityIdentifier("trip-" + field.rawValue)
    }
}

// MARK: - The road

private struct TripRoadSection: View {
    @ObservedObject var trip: TripCalculatorModel

    var body: some View {
        let state = trip.state
        TripSection(title: String(localized: "android.road_section_trip")) {
            if state.route != nil { sources(state.source) }
            if state.source == .route, let route = state.route {
                planned(route)
            } else {
                TripCityField(trip: trip, title: String(localized: "android.road_from"), id: "trip-from", city: \.from)
                TripCityField(trip: trip, title: String(localized: "android.road_to"), id: "trip-to", city: \.to)
                RoadNote(text: String(localized: "android.road_cities_note"))
            }
            FlowRow {
                TripChip(title: String(localized: "android.road_round_trip"), id: "trip-round", isSelected: state.plan.roundTrip) {
                    trip.edit { $0.roundTrip.toggle() }
                }
                TripChip(title: String(localized: "android.road_weekend"), id: "trip-weekend", isSelected: state.weekend) {
                    trip.setWeekend(!state.weekend)
                }
            }
            TollClassField(selected: state.plan.vehicleClass) { value in trip.edit { $0.vehicleClass = value } }
        }
    }

    private func sources(_ source: TripSource) -> some View {
        FlowRow {
            TripChip(title: String(localized: "android.road_source_route"), id: "trip-source-route", isSelected: source == .route) {
                trip.selectSource(.route)
            }
            TripChip(title: String(localized: "android.road_source_cities"), id: "trip-source-cities", isSelected: source == .cities) {
                trip.selectSource(.cities)
            }
        }
    }

    @ViewBuilder private func planned(_ route: PlannedRoute) -> some View {
        Text(verbatim: [route.from, route.to].filter { !$0.isEmpty }.joined(separator: " → ")).font(.titleMedium)
        Text(String(format: String(localized: "android.road_result_distance"), RoadCostText.kilometres(route.distanceMeters)))
            .font(.bodyLarge)
        RoadNote(text: String(localized: "android.road_private"))
    }
}

private struct TripCityField: View {
    @ObservedObject var trip: TripCalculatorModel
    let title: String
    let id: String
    let city: WritableKeyPath<TripPlan, RoadCity?>

    var body: some View {
        RoadCityField(
            title: title, chosen: trip.state.plan[keyPath: city].map { "\($0.name) - \($0.uf)" }, id: id,
            cities: trip.state.cities, failed: trip.state.citiesFailed, load: { trip.loadCities() }
        ) { chosen in trip.edit { $0[keyPath: city] = chosen } }
    }
}

/// A city from the list the server can join by road. Whoever shows the field keeps the list and loads it on the first tap.
struct RoadCityField: View {
    let title: String
    let chosen: String?
    let id: String
    let cities: [RoadCity]?
    let failed: Bool
    let load: () -> Void
    let choose: (RoadCity) -> Void
    @State private var isChoosing = false

    var body: some View {
        let label = chosen ?? String(localized: "android.road_choose_city")
        VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.labelLarge).accessibilityHidden(true)
            Button(label) {
                if cities == nil { load() }
                isChoosing = true
            }
            .buttonStyle(.abastevoWideOutlined)
            .accessibilityLabel(Text(verbatim: title + ": " + label))
            .accessibilityIdentifier(id)
        }
        .sheet(isPresented: $isChoosing) {
            RoadCitySheet(cities: cities, failed: failed, load: load) { city in
                isChoosing = false
                choose(city)
            }
            .abastevoDefaults()
        }
    }
}

/// Searches the cities the server can join by road.
private struct RoadCitySheet: View {
    private static let maximumCharacters = 80

    @Environment(\.colorScheme) private var scheme
    @Environment(\.dismiss) private var dismiss
    let cities: [RoadCity]?
    let failed: Bool
    let load: () -> Void
    let choose: (RoadCity) -> Void
    @State private var query = ""
    @State private var search: RoadCitySearch?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.road_choose_city")).font(.headlineSmall).accessibilityAddTraits(.isHeader)
            FormField(String(localized: "android.road_search_city"), text: $query)
                .autocorrectionDisabled()
                .accessibilityIdentifier("trip-city-search")
                .onChange(of: query) { _, typed in query = String(typed.prefix(Self.maximumCharacters)) }
            found
            Button(String(localized: "android.action_cancel")) { dismiss() }.buttonStyle(.abastevoWideOutlined)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(.horizontal, 24)
        .padding(.top, 24)
        .padding(.bottom, 16)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
        .onChange(of: cities, initial: true) { _, cities in search = cities.map(RoadCitySearch.init) }
    }

    @ViewBuilder private var found: some View {
        if failed {
            Text(String(localized: "android.road_unavailable")).font(.bodyMedium).foregroundStyle(AbastevoTheme.error(scheme))
            Button(String(localized: "android.driver_hub_retry"), action: load).buttonStyle(.abastevoWideFilled)
        } else if let search {
            let cities = search.find(query)
            if cities.isEmpty {
                Text(String(localized: "android.road_city_not_found")).font(.bodyMedium)
            } else {
                ScrollView {
                    LazyVStack(spacing: 4) {
                        ForEach(cities, id: \.ibge) { city in
                            Button { choose(city) } label: { Text(verbatim: "\(city.name) - \(city.uf)") }
                                .buttonStyle(.abastevoWideOutlined)
                        }
                    }
                }
                .scrollDismissesKeyboard(.immediately)
            }
        } else {
            ProgressView().frame(maxWidth: .infinity).accessibilityLabel(String(localized: "android.state_loading"))
        }
    }
}

// MARK: - Fuel and other costs

private struct TripEnergySection: View {
    @ObservedObject var trip: TripCalculatorModel

    var body: some View {
        let unit = trip.state.plan.energy.unit
        TripSection(title: String(localized: "android.road_section_energy")) {
            CardPicker(
                String(localized: "android.road_section_energy"),
                selection: Binding(get: { trip.state.plan.energy }, set: { trip.selectEnergy($0) })
            ) {
                ForEach(TripEnergy.allCases) { energy in Text(RoadCostText.energy(energy)).tag(energy) }
            }
            .accessibilityIdentifier("trip-energy")
            TripPair {
                number(String(format: String(localized: "android.road_consumption_city"), "km/" + unit), .cityConsumption, \.cityConsumption)
            } second: {
                number(
                    String(format: String(localized: "android.road_consumption_highway"), "km/" + unit),
                    .highwayConsumption, \.highwayConsumption
                )
            }
            number(String(format: String(localized: "android.road_price"), "R$/" + unit), .price, \.price)
            if let source = trip.state.prefilledFrom {
                RoadNote(text: Self.origin(source)).accessibilityIdentifier("trip-prefilled")
            }
            number(String(localized: "android.road_city_share"), .cityShare, \.cityShare)
            number(String(localized: "android.road_margin"), .margin, \.margin)
            number(String(format: String(localized: "android.road_tank"), unit), .tank, \.tank)
        }
    }

    private func number(_ title: String, _ field: TripField, _ value: WritableKeyPath<TripPlan, String>) -> TripNumber {
        TripNumber(trip: trip, title: title, field: field, value: value)
    }

    private static func origin(_ fuel: RouteFuelEstimate) -> String {
        String(
            format: String(localized: "android.road_prefilled"), fuel.vehicleName, fuel.product.localizedName,
            fuel.price.municipality, AnpWeekText.compact(fuel.price.week)
        )
    }
}

private struct TripExtrasSection: View {
    @ObservedObject var trip: TripCalculatorModel

    var body: some View {
        TripSection(title: String(localized: "android.road_section_extras")) {
            TripPair {
                number(String(localized: "android.road_parking"), .parking, \.parking)
            } second: {
                number(String(localized: "android.road_food"), .food, \.food)
            }
            TripPair {
                number(String(localized: "android.road_lodging"), .lodging, \.lodging)
            } second: {
                number(String(localized: "android.road_other"), .other, \.other)
            }
            number(String(localized: "android.road_people"), .people, \.people)
        }
    }

    private func number(_ title: String, _ field: TripField, _ value: WritableKeyPath<TripPlan, String>) -> TripNumber {
        TripNumber(trip: trip, title: title, field: field, value: value)
    }
}

// MARK: - Result

private struct TripResultView: View {
    let result: TripCalculation

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            TripTotalCard(result: result)
            if let tolls = result.cost.tolls {
                if tolls.hasFreeFlow {
                    FormCard(spacing: 8) {
                        FreeFlowNotice(
                            dueDays: result.directory?.freeFlowDueDays, operators: tolls.freeFlowOperators(result.directory)
                        )
                    }
                }
                if !tolls.charges.isEmpty { TollChargeList(charges: tolls.charges) }
            }
            if let day = result.generatedOn { RoadNote(text: RoadCostText.listDate(day)) }
            if let attribution = result.attribution { RoadNote(text: attribution) }
        }
    }
}

private struct TripTotalCard: View {
    let result: TripCalculation

    private var cost: TripCostResult { result.cost }

    var body: some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.road_result_total")).font(.titleMedium)
            Text(RoadCostText.money(cost.totalCentavos)).font(.display(30, .bold)).accessibilityIdentifier("trip-total")
            facts
            RowDivider()
            energy
            RowDivider()
            tolls
            RowDivider()
            RoadValueRow(
                label: String(localized: "android.road_extras"), value: RoadCostText.money(cost.extrasCentavos),
                detail: RoadCostText.share(cost.extrasShareBp)
            )
            RoadNote(text: String(localized: "android.road_estimate_note"))
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("trip-result")
    }

    @ViewBuilder private var facts: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(String(format: String(localized: "android.road_result_per_km"), RoadCostText.money(cost.centavosPerKm)))
            if cost.people > 1 {
                Text(String(format: String(localized: "android.road_result_per_person"), RoadCostText.money(cost.centavosPerPerson)))
            }
            Text(String(format: String(localized: "android.road_result_distance"), RoadCostText.kilometres(cost.distanceMeters)))
            if let stops = cost.refuelStops {
                Text(String(format: String(localized: "android.road_result_stops"), stops))
            }
        }
        .font(.bodyLarge)
        if !result.roads.isEmpty {
            RoadNote(text: String(
                format: String(localized: "android.road_result_roads"), result.roads.joined(separator: ", ")
            ))
        }
    }

    private var energy: some View {
        let amount = RoadCostText.decimal(thousandths: cost.energyMilliUnits)
        return RoadValueRow(
            label: RoadCostText.energy(result.energy), value: RoadCostText.money(cost.energyCentavos),
            detail: amount + " " + result.energy.unit + " · " + RoadCostText.share(cost.energyShareBp)
        )
    }

    @ViewBuilder private var tolls: some View {
        RoadValueRow(
            label: String(localized: "android.road_tolls"),
            value: cost.tolls == nil ? String(localized: "android.road_price_missing") : RoadCostText.money(cost.tollCentavos),
            detail: cost.tolls.map { _ in RoadCostText.share(cost.tollShareBp) }
        )
        if let summary = cost.tolls { TollTotalNotes(summary: summary) }
    }
}

/// The calculator among the tools of the driver page.
@MainActor
struct TripCalculatorHubGroup: View {
    @ObservedObject var viewModel: AppStateViewModel

    var body: some View {
        SettingsGroup(title: String(localized: "android.road_hub_group")) {
            NavigationLink {
                TripCalculatorView(viewModel: viewModel, fromRoute: false)
            } label: {
                ToolRowLabel(
                    icon: "calculate", title: String(localized: "android.road_open_calculator"),
                    subtitle: String(localized: "android.road_calculator_summary")
                )
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("driver-trip-calculator")
        }
        #if DEBUG && targetEnvironment(simulator)
        if InterfaceTestData.showsRoadCosts { InterfaceRoadCostDoors(viewModel: viewModel) }
        #endif
    }
}

#if DEBUG && targetEnvironment(simulator)
/// The interface tests cannot plan a route or aim at a pin, so the invented route opens the same sheets from here.
@MainActor
private struct InterfaceRoadCostDoors: View {
    @ObservedObject var viewModel: AppStateViewModel

    var body: some View {
        VStack(spacing: 8) {
            RouteTollsRow(viewModel: viewModel)
            ForEach(InterfaceTestData.tollCatalog.tolls) { toll in
                Button(RoadCostText.name(toll)) { viewModel.roadCosts.mapTolls.select(toll) }
                    .buttonStyle(.abastevoWideOutlined)
                    .accessibilityIdentifier("sample-toll-" + toll.id)
            }
        }
        .tollLayer(viewModel.roadCosts.mapTolls)
    }
}
#endif
