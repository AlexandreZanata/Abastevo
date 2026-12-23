import SwiftUI
import AnpFuelCore

/// Which fuel pays off in the person's own car, for these prices.
struct OwnCarAnswer {
    let vehicleName: String
    let parity: OwnCarParity
    /// The Inmetro model behind the numbers; nil when the person typed them.
    let official: OfficialModel?

    init?(_ vehicle: VehicleRecord, _ prices: ParityPrices) {
        guard let parity = OwnCarParityRule.evaluate(prices, consumption: vehicle.consumption) else { return nil }
        vehicleName = vehicle.name
        self.parity = parity
        official = vehicle.consumption?.official
    }

    /// The selected car answers, or no car does. Only when none runs on the displayed fuel does the first car with both
    /// consumptions stand in: a flex car may be registered with the other fuel.
    static func of(_ garage: [VehicleRecord], active: VehicleRecord?, _ prices: ParityPrices?) -> OwnCarAnswer? {
        guard let prices else { return nil }
        if let active { return OwnCarAnswer(active, prices) }
        for vehicle in garage {
            if let found = OwnCarAnswer(vehicle, prices) { return found }
        }
        return nil
    }
}

/// "Is the detour worth it?": the answer on top, the prices of the city already filled in, the rest up to the driver.
struct DetourSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    private let survey: PublicSurvey
    private let averages: [AnpMunicipalityAverage]
    private let garage: [VehicleRecord]
    /// Those that burn the displayed fuel and have a tank to fill in.
    private let vehicles: [VehicleRecord]
    private let viewStations: () -> Void
    @State private var near: String
    @State private var other: String
    @State private var volume: String
    @State private var efficiency = ""
    @State private var distance = ""
    @State private var selected = 0
    @State private var explains = false

    private static let explanation = "detour.explanation"

    init(
        survey: PublicSurvey, averages: [AnpMunicipalityAverage], garage: [VehicleRecord], viewStations: @escaping () -> Void
    ) {
        self.survey = survey
        self.averages = averages
        self.garage = garage
        self.viewStations = viewStations
        vehicles = garage.filter {
            $0.propulsion.supportsFuel && $0.primaryFuel == survey.saving.product && $0.tankCapacityMilliLiters > 0
        }
        _near = State(initialValue: Self.input(survey.saving.averageMilli))
        _other = State(initialValue: Self.input(survey.saving.lowestMilli))
        _volume = State(initialValue: String(survey.saving.litres))
    }

    private static func input(_ milli: Int64) -> String {
        let number = NSDecimalNumber(decimal: Decimal(milli) / 1_000).stringValue
        return Locale.current.decimalSeparator == "," ? number.replacingOccurrences(of: ".", with: ",") : number
    }

    private var active: VehicleRecord? { vehicles.indices.contains(selected) ? vehicles[selected] : vehicles.first }

    var body: some View {
        let answer = OwnCarAnswer.of(garage, active: active, CitySavingsRule.parityPrices(averages))
        ScrollViewReader { page in
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    DetourResultCard(result: DetourSavings.compare(near, other, volume, efficiency, distance))
                    fuelRow
                    pair {
                        field(String(localized: "android.detour_near_short"), String(localized: "android.detour_near"),
                              $near, "near", prefix: "R$", suffix: "/L")
                        field(String(localized: "android.detour_other_short"), String(localized: "android.detour_other"),
                              $other, "other", prefix: "R$", suffix: "/L")
                    }
                    RowDivider()
                    if let active { vehicleRow(active) }
                    pair {
                        field(String(localized: "android.detour_volume_short"), String(localized: "android.detour_volume"),
                              $volume, "volume", suffix: "L")
                        field(String(localized: "android.detour_consumption_short"), String(localized: "android.detour_consumption"),
                              $efficiency, "efficiency", suffix: "km/L")
                    }
                    field(String(localized: "android.detour_distance_short"), String(localized: "android.detour_distance"),
                          $distance, "distance", suffix: "km")
                    if let answer { OwnCarParityCard(answer: answer) }
                    RowDivider()
                    explanation(ownCar: answer != nil).id(Self.explanation)
                    stationsButton
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 12)
            }
            .scrollDismissesKeyboard(.interactively)
            // The way out stays in reach while the fields scroll under the keyboard.
            .safeAreaInset(edge: .top, spacing: 0) { header(page) }
        }
        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .presentationDetents([.large])
        .presentationCornerRadius(28)
        .abastevoDefaults()
    }

    private func header(_ page: ScrollViewProxy) -> some View {
        HStack(spacing: 4) {
            Button { dismiss() } label: { headerIcon("arrow_back") }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.feed_close"))
                .accessibilityIdentifier("detour.close")
            Text(String(localized: "android.detour_title"))
                .font(.titleLarge)
                .minimumScaleFactor(0.7)
                .lineLimit(2)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.isHeader)
            Button {
                withAnimation {
                    explains = true
                    page.scrollTo(Self.explanation, anchor: .top)
                }
            } label: { headerIcon("help_outline") }
                .buttonStyle(.plain)
                .accessibilityLabel(String(localized: "android.detour_help"))
        }
        .padding(.horizontal, 12)
        .padding(.top, 12)
        .padding(.bottom, 8)
        .background(AbastevoTheme.screenBackground(scheme))
    }

    private func headerIcon(_ name: String) -> some View {
        AbIcon(name).frame(minWidth: 48, minHeight: 48).contentShape(Rectangle())
    }

    private var fuelRow: some View {
        HStack(spacing: 8) {
            AbIcon("local_gas_station_outlined", size: 20)
            Text(survey.saving.product.localizedName)
                .font(.titleMediumBold)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(String(format: String(localized: "android.detour_basis_short"), survey.week))
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .accessibilityElement(children: .combine)
    }

    /// Two fields side by side, or one above the other when large text would cut their values.
    private func pair<Fields: View>(@ViewBuilder _ fields: () -> Fields) -> some View {
        let layout = typeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 14)) : AnyLayout(HStackLayout(alignment: .bottom, spacing: 12))
        return layout { fields() }
    }

    private func field(
        _ title: String, _ label: String, _ value: Binding<String>, _ id: String, prefix: String? = nil, suffix: String
    ) -> some View {
        UnitField(title: title, label: label, text: value, prefix: prefix, suffix: suffix, identifier: "detour." + id)
    }

    @ViewBuilder
    private func vehicleRow(_ vehicle: VehicleRecord) -> some View {
        if vehicles.count > 1 {
            Menu {
                ForEach(Array(vehicles.enumerated()), id: \.element.id) { index, option in
                    Button(String(format: String(localized: "detour.tank"), option.name, Self.input(option.tankCapacityMilliLiters))) {
                        fill(option, at: index)
                    }
                }
            } label: { vehicleLabel(vehicle, opensMenu: true) }
                .buttonStyle(.plain)
        } else {
            Button { fill(vehicle, at: 0) } label: { vehicleLabel(vehicle, opensMenu: false) }
                .buttonStyle(.plain)
        }
    }

    private func fill(_ vehicle: VehicleRecord, at index: Int) {
        selected = index
        volume = Self.input(vehicle.tankCapacityMilliLiters)
    }

    private func vehicleLabel(_ vehicle: VehicleRecord, opensMenu: Bool) -> some View {
        let tank: String = " · " + Self.input(vehicle.tankCapacityMilliLiters) + " L"
        return HStack(spacing: 8) {
            AbIcon("directions_car_outlined", size: 20)
            (Text(verbatim: vehicle.name).font(.titleMediumBold)
                + Text(verbatim: tank).font(.titleMedium).foregroundStyle(AbastevoTheme.muted(scheme)))
                .multilineTextAlignment(.leading)
            if opensMenu { AbIcon("keyboard_arrow_down", size: 20).foregroundStyle(AbastevoTheme.muted(scheme)) }
            Spacer(minLength: 0)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .frame(minHeight: 44)
        .contentShape(Rectangle())
    }

    private func explanation(ownCar: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Button { withAnimation { explains.toggle() } } label: {
                HStack(spacing: 8) {
                    Text(String(localized: "android.detour_how_it_works"))
                        .font(.titleMediumBold)
                        .multilineTextAlignment(.leading)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    AbIcon(explains ? "keyboard_arrow_up" : "keyboard_arrow_down").foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .frame(minHeight: 48)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if explains {
                VStack(alignment: .leading, spacing: 6) {
                    Text(survey.detail)
                    Text(survey.source)
                    if !ownCar, let parity = CitySavingsRule.ethanolParity(averages) { generalParity(parity) }
                    Text(String(localized: "android.detour_hint"))
                    Text(String(localized: "android.detour_missing"))
                }
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
    }

    @ViewBuilder
    private func generalParity(_ parity: EthanolParity) -> some View {
        Text(String(format: String(localized: "android.home_savings_ethanol_ratio"), parity.wholePercent))
            .font(.titleSmall)
            .foregroundStyle(AbastevoTheme.primary(scheme))
        Text(String(format: comparison(parity.position)))
        Text(String(format: String(localized: "android.own_parity_general"), String(localized: "android.vehicle_screen_title")))
    }

    private func comparison(_ position: EthanolParityPosition) -> String {
        switch position {
        case .below: return String(localized: "android.home_savings_ethanol_below")
        case .even: return String(localized: "android.home_savings_ethanol_even")
        case .above: return String(localized: "android.home_savings_ethanol_above")
        }
    }

    private var stationsButton: some View {
        Button {
            viewStations()
            dismiss()
        } label: {
            IconLabel(title: String(localized: "android.detour_stations"), icon: "location_on_outlined")
        }
        .buttonStyle(HeroActionStyle(minHeight: 52))
        // The card under the sheet has a button of the same name.
        .accessibilityIdentifier("detour.stations")
    }
}

/// Live answer. Its colors say at a glance whether the detour pays off.
private struct DetourResultCard: View {
    let result: DetourSavings?

    private var look: (hero: HeroLook, icon: String, title: String) {
        guard let result else {
            return (.status(start: 0x0D0E0F, middle: 0x16181A, end: 0x1F2326, border: 0x2F3438, accent: 0xB8C0C4),
                    "info", String(localized: "android.detour_status_incomplete"))
        }
        if result.net > 0 {
            return (.status(start: 0x080D0B, middle: 0x061810, end: 0x022A19, border: 0x1A382A, accent: 0x51F898),
                    "check_circle", String(localized: "android.detour_status_positive"))
        }
        if result.net < 0 {
            return (.status(start: 0x0D0909, middle: 0x1E0B0D, end: 0x310B10, border: 0x441D21, accent: 0xFF6B6B),
                    "cancel", String(localized: "android.detour_status_negative"))
        }
        return (.status(start: 0x0D0B07, middle: 0x1E190A, end: 0x2E2408, border: 0x433716, accent: 0xFACC15),
                "remove_circle", String(localized: "android.detour_status_neutral"))
    }

    var body: some View {
        let look = self.look
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                AbIcon(look.icon, size: 22).foregroundStyle(look.hero.accent)
                Text(look.title).font(.titleMediumBold)
            }
            if let result {
                HeroAmount(line: line(result.net), accent: look.hero.accent, textSize: 18, currencySize: 24, digitsSize: 32)
                    .accessibilityIdentifier("detour.result")
            } else {
                Text(String(localized: "android.detour_incomplete_hint")).font(.bodyMedium).foregroundStyle(Color(hex: 0xBDC6C2))
            }
            separator.frame(height: 1)
            HStack(spacing: 12) {
                figure(String(localized: "android.detour_gross_label"), result?.gross)
                separator.frame(width: 1, height: 36)
                figure(String(localized: "android.detour_fuel_cost_label"), result?.fuel)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .heroSurface(look.hero)
        .animation(.default, value: result?.net)
    }

    private var separator: some View { Rectangle().fill(Color.white.opacity(0.14)) }

    private func figure(_ title: String, _ cents: Int64?) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.bodySmall).foregroundStyle(Color(hex: 0xBDC6C2))
            Text(cents.map(money) ?? "—").font(.titleLarge)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    private func line(_ net: Int64) -> AmountHeadline {
        let amount: String = money(abs(net))
        let suffix: String = net > 0 ? String(localized: "android.detour_net_saving_suffix")
            : net < 0 ? String(localized: "android.detour_net_loss_suffix") : String(localized: "android.detour_net_tie_suffix")
        return AmountHeadline(amount + " " + suffix, amount: amount)
    }

    private func money(_ cents: Int64) -> String {
        (Decimal(cents) / 100).formatted(.currency(code: "BRL").precision(.fractionLength(2)))
    }
}

/// Number with its unit inside the field, as in "R$ 6,32 /L".
private struct UnitField: View {
    @Environment(\.colorScheme) private var scheme
    @FocusState private var focused: Bool
    let title: String
    /// Longer name with the unit, for VoiceOver.
    let label: String
    @Binding var text: String
    let prefix: String?
    let suffix: String
    let identifier: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
                .font(.bodySmall)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .accessibilityHidden(true)
            HStack(spacing: 4) {
                if let prefix { Text(verbatim: prefix).font(.titleMediumBold).accessibilityHidden(true) }
                TextField(label, text: $text, prompt: Text(verbatim: ""))
                    .textFieldStyle(.plain)
                    .font(.titleMediumBold)
                    .keyboardType(.decimalPad)
                    .focused($focused)
                    .accessibilityLabel(Text(label))
                    .accessibilityIdentifier(identifier)
                Text(verbatim: suffix)
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                    .accessibilityHidden(true)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.horizontal, 16)
            .frame(minHeight: 56)
            .background(AbastevoTheme.cardBackground(scheme), in: shape)
            .overlay {
                shape.strokeBorder(focused ? AbastevoTheme.primary(scheme) : AbastevoTheme.divider(scheme), lineWidth: focused ? 2 : 1)
                    .allowsHitTesting(false)
            }
            // The unit and the borders belong to the field for a finger too.
            .contentShape(shape)
            .onTapGesture { focused = true }
        }
    }

    private var shape: RoundedRectangle { RoundedRectangle(cornerRadius: 12, style: .continuous) }
}

/// B-BR-ROAD-07: the answer for this car, the limits it comes from and whose numbers they are.
struct OwnCarParityCard: View {
    @Environment(\.colorScheme) private var scheme
    let answer: OwnCarAnswer

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(String(format: String(localized: "android.own_parity_title"), answer.vehicleName))
                .font(.titleSmall)
                .accessibilityAddTraits(.isHeader)
            Text(verdict).font(.titleMediumBold)
            Text(String(format: String(localized: "android.own_parity_ratio"), percent(answer.parity.ratioTenths))).font(.bodyMedium)
            if let city = answer.parity.city {
                Text(String(format: String(localized: "android.own_parity_city"), percent(city.thresholdTenths))).font(.bodyMedium)
            }
            if let highway = answer.parity.highway {
                Text(String(format: String(localized: "android.own_parity_highway"), percent(highway.thresholdTenths))).font(.bodyMedium)
            }
            Text(basis).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
        .privacySensitive()
    }

    private var verdict: String {
        switch answer.parity.verdict {
        case .ethanol: return String(localized: "android.own_parity_ethanol")
        case .gasoline: return String(localized: "android.own_parity_gasoline")
        case .even: return String(localized: "android.own_parity_even")
        case nil: return String(localized: "android.own_parity_split")
        }
    }

    private var basis: String {
        guard let official = answer.official else { return String(localized: "android.own_parity_basis_typed") }
        return String(format: String(localized: "android.own_parity_basis_official"), official.label, official.edition)
    }

    private func percent(_ tenths: Int) -> String {
        (Decimal(tenths) / 1_000).formatted(.percent.precision(.fractionLength(1)))
    }
}
