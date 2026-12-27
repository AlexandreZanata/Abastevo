import AnpFuelCore
import SwiftUI

/// Button and sheet of the cost of charging one vehicle at home (B-BR-ROAD-10). Place it wherever
/// the app talks about charging a vehicle.
struct HomeChargingAction: View {
    @ObservedObject var viewModel: AppStateViewModel
    let vehicleId: String
    @State private var isOpen = false

    var body: some View {
        Button { isOpen = true } label: {
            Text(String(localized: "android.home_charging_action")).multilineTextAlignment(.center)
        }
            .buttonStyle(.abastevoWideOutlined)
            .accessibilityIdentifier("home_charging")
            .sheet(isPresented: $isOpen) {
                HomeChargingSheet(
                    client: viewModel.vehicleReferences.homeEnergy, isOffline: viewModel.isOfflineSimulation,
                    vehicle: viewModel.snapshot.vehicles.first { $0.id == vehicleId }
                )
            }
    }
}

/// The distributor and the bill value stay on this device.
struct HomeChargingSheet: View {
    @Environment(\.colorScheme) private var scheme
    private let client: VehicleReferenceClient<HomeEnergyReference>
    private let isOffline: Bool
    private let vehicle: VehicleRecord?
    private let store: HomeEnergyChoiceStore

    @State private var state: HomeChargingState
    @State private var isPicking = false

    init(client: VehicleReferenceClient<HomeEnergyReference>, isOffline: Bool, vehicle: VehicleRecord?) {
        self.client = client
        self.isOffline = isOffline
        self.vehicle = vehicle
        let store = HomeEnergyChoiceStore()
        self.store = store
        _state = State(initialValue: HomeChargingState(choice: store.load(), locale: .current))
    }

    var body: some View {
        Group {
            if isPicking {
                DistributorPicker(state: state) { isPicking = false } pick: { id in
                    state.pick(id)
                    isPicking = false
                }
            } else {
                HomeChargingContent(state: $state, vehicle: vehicle) { isPicking = true }
            }
        }
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .abastevoDefaults()
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(28)
        .onChange(of: state.choice) { _, choice in store.save(choice) }
        .task { await load() }
    }

    /// The copy on the phone shows at once; the server's answer replaces it.
    private func load() async {
        if let local = await client.local() { state.show(local) }
        let fresh: DatedReference<HomeEnergyReference>?
        if isOffline {
            fresh = nil
        } else {
            fresh = await client.refresh()
        }
        state.show(fresh)
    }
}

private struct HomeChargingContent: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @Binding var state: HomeChargingState
    let vehicle: VehicleRecord?
    let pick: () -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                Text(String(localized: "android.home_charging_title"))
                    .font(.titleLarge)
                    .fontWeight(.bold)
                    .accessibilityAddTraits(.isHeader)
                Text(intro).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                if let price = state.price { HomeChargingCosts(price: price, vehicle: vehicle) }
                distributor
                bill
                if let day = state.reference?.checkedAt {
                    let text = day.formatted(date: .numeric, time: .omitted)
                    Text(String(format: String(localized: "android.home_charging_source"), text))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                Button(String(localized: "android.feed_close")) { dismiss() }.buttonStyle(.abastevoWideOutlined)
            }
            .padding(.horizontal, 20)
            .padding(.top, 24)
            .padding(.bottom, 16)
        }
        .scrollDismissesKeyboard(.interactively)
    }

    private var intro: String {
        [vehicle?.name ?? "", String(localized: "android.home_charging_intro")].filter { !$0.isBlank }.joined(separator: ". ")
    }

    @ViewBuilder
    private var distributor: some View {
        if state.reference != nil {
            Button(action: pick) {
                Text(state.distributor.map { String(format: String(localized: "android.home_charging_distributor"), $0.name) }
                    ?? String(localized: "android.home_charging_pick"))
                    .multilineTextAlignment(.center)
            }
            .buttonStyle(.abastevoWideOutlined)
            .accessibilityIdentifier("home_charging_distributor")
        } else if state.loading {
            SkeletonGroup { SkeletonBlock() }
        } else {
            Text(String(localized: "android.home_charging_unavailable")).font(.bodyMedium)
        }
    }

    private var bill: some View {
        VStack(alignment: .leading, spacing: 4) {
            FormField(
                String(localized: "android.home_charging_bill"),
                text: Binding(get: { state.billInput }, set: { state.type($0) })
            )
            .decimalKeyboard()
            Text(state.billInvalid
                ? String(localized: "android.home_charging_bill_invalid") : String(localized: "android.home_charging_bill_hint"))
                .font(.bodySmall)
                .foregroundStyle(state.billInvalid ? AbastevoTheme.error(scheme) : AbastevoTheme.muted(scheme))
                .padding(.horizontal, 16)
        }
    }
}

private struct HomeChargingCosts: View {
    @Environment(\.colorScheme) private var scheme
    let price: HomeEnergyPrice
    let vehicle: VehicleRecord?

    var body: some View {
        FormCard(spacing: 8) {
            Text(String(format: String(localized: "android.home_charging_price"), HomeChargingText.price(price.e4)))
                .font(.titleMediumBold)
            switch price {
            case .bill:
                Text(String(localized: "android.home_charging_from_bill")).font(.bodyMedium)
            case .reference(_, let distributor, let flag):
                HomeTariffDetail(distributor: distributor, flag: flag)
            }
            RowDivider()
            if let vehicle, vehicle.batteryCapacityWh > 0 {
                row(String(format: String(localized: "android.home_charging_full"), HomeChargingText.kwh(vehicle.batteryCapacityWh)),
                    HomeChargingRule.costCentavos(energyWh: vehicle.batteryCapacityWh, priceE4: price.e4))
            }
            if let tenths = vehicle?.consumption?.kwhPer100KmTenths {
                let energy = LedgerUnits.formatScaled(Int64(tenths), fractionDigits: 1, locale: .current)
                row(String(format: String(localized: "android.home_charging_100km"), energy),
                    HomeChargingRule.costPer100KmCentavos(kwhPer100KmTenths: tenths, priceE4: price.e4))
            } else {
                note(String(
                    format: String(localized: "android.home_charging_no_consumption"), String(localized: "android.vehicle_screen_title")
                ))
            }
            note(String(localized: "android.home_charging_losses"))
        }
    }

    private func row(_ label: String, _ centavos: Int64?) -> some View {
        HStack(spacing: 12) {
            Text(label).font(.bodyMedium).frame(maxWidth: .infinity, alignment: .leading)
            Text(LedgerFormat.money(centavos)).font(.titleMediumBold)
        }
        .accessibilityElement(children: .combine)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
    }
}

/// Where the reference price comes from, and whether it is still valid.
private struct HomeTariffDetail: View {
    @Environment(\.colorScheme) private var scheme
    let distributor: EnergyDistributor
    let flag: EnergyFlag

    var body: some View {
        Text(String(localized: "android.home_charging_reference")).font(.bodyMedium).fontWeight(.semibold)
        Text(String(
            format: String(localized: "android.home_charging_tariff"), flag.name, flag.monthLabel, HomeChargingText.price(flag.surchargeE4)
        ))
        .font(.bodySmall)
        .foregroundStyle(AbastevoTheme.muted(scheme))
        if HomeChargingRule.isLate(flag, today: HomeChargingText.today) {
            Text(String(localized: "android.home_charging_old_flag")).font(.bodyMedium)
        }
        if let act = [distributor.act, validity].compactMap({ $0 }).nonEmptyJoined {
            Text(act).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        if distributor.hasEnded(today: HomeChargingText.today) {
            Text(String(localized: "android.home_charging_expired")).font(.bodyMedium)
        }
    }

    private var validity: String? {
        guard let from = distributor.validFrom.flatMap(HomeChargingText.day),
              let to = distributor.validTo.flatMap(HomeChargingText.day) else { return nil }
        return String(format: String(localized: "android.home_charging_validity"), from, to)
    }
}

private struct DistributorPicker: View {
    @Environment(\.colorScheme) private var scheme
    let state: HomeChargingState
    let back: () -> Void
    let pick: (String) -> Void
    @State private var query = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(String(localized: "android.home_charging_pick"))
                .font(.titleLarge)
                .fontWeight(.bold)
                .accessibilityAddTraits(.isHeader)
            FormField(String(localized: "android.home_charging_search"), text: $query)
                .autocorrectionDisabled()
                .accessibilityIdentifier("home_charging_search")
            ScrollView {
                LazyVStack(spacing: 8) {
                    ForEach(state.distributors(matching: query)) { item in
                        Button { pick(item.id) } label: { row(item) }.buttonStyle(.plain)
                    }
                }
            }
            .scrollDismissesKeyboard(.interactively)
            Button(String(localized: "android.action_back"), action: back).buttonStyle(.abastevoWideFilled)
        }
        .padding(.horizontal, 20)
        .padding(.top, 24)
        .padding(.bottom, 16)
    }

    private func row(_ item: EnergyDistributor) -> some View {
        RowsCard {
            Text(item.name)
                .font(.bodyLarge)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, minHeight: 20, alignment: .leading)
                .padding(14)
        }
        .contentShape(Rectangle())
    }
}

private enum HomeChargingText {
    /// Two to four decimals: the tariff has ten-thousandths of a real.
    static func price(_ e4: Int) -> String {
        (Decimal(e4) / 10_000).formatted(.currency(code: "BRL").precision(.fractionLength(2...4)))
    }

    static func kwh(_ wattHours: Int64) -> String {
        LedgerUnits.formatScaled(wattHours, fractionDigits: 3, locale: .current)
    }

    /// `2026-06-24` in the person's short date format.
    static func day(_ iso: String) -> String? {
        let parts = iso.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3, let date = Calendar(identifier: .gregorian).date(
            from: DateComponents(year: parts[0], month: parts[1], day: parts[2])
        ) else { return nil }
        return date.formatted(date: .numeric, time: .omitted)
    }

    static var today: String {
        let parts = Calendar(identifier: .gregorian).dateComponents([.year, .month, .day], from: Date())
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }
}

private extension Array where Element == String {
    var nonEmptyJoined: String? { isEmpty ? nil : joined(separator: " · ") }
}
