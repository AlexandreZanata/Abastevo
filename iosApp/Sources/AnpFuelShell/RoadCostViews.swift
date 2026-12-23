import AnpFuelCore
import SwiftUI

// Texts and pieces shared by the toll sheet, the route tolls and the trip calculator (Android `RoadCostComponents.kt`
// and `RoadCostFormat.kt`).

enum RoadCostText {
    static func money(_ centavos: Int64) -> String { AbastevoTheme.formatCentavos(centavos) }

    static func unitPrice(_ milli: Int64) -> String {
        (Decimal(milli) / 1_000).formatted(.currency(code: "BRL").precision(.fractionLength(2)))
    }

    static func day(_ iso: String) -> String {
        guard let date = AnpCalendar.parseIsoDay(iso) else { return iso }
        return date.formatted(Date.FormatStyle(date: .abbreviated, time: .omitted, timeZone: .gmt))
    }

    static func name(_ toll: Toll) -> String {
        let name = toll.name.trimmingCharacters(in: .whitespacesAndNewlines)
        return name.isEmpty ? String(localized: "android.road_toll_unnamed") : name
    }

    static func vehicleClass(_ value: TollVehicleClass) -> String {
        switch value {
        case .motorcycle: return String(localized: "android.road_class_motorcycle")
        case .car: return String(localized: "android.road_class_car")
        case .carTrailer3Axles, .carTrailer4Axles:
            return String(format: String(localized: "android.road_class_trailer"), value.axles)
        default: return String(format: String(localized: "android.road_class_commercial"), value.axles)
        }
    }

    static func kind(_ kind: TollKind) -> String {
        kind == .freeFlow ? String(localized: "android.road_kind_free_flow") : String(localized: "android.road_kind_plaza")
    }

    static func status(_ status: TollPriceStatus) -> String {
        switch status {
        case .official: return String(localized: "android.road_status_official")
        case .community: return String(localized: "android.road_status_community")
        case .unconfirmed: return String(localized: "android.road_status_unconfirmed")
        case .unknown: return String(localized: "android.road_status_unknown")
        }
    }

    /// Source and date of a price, or nil when there is no price to explain.
    static func source(_ toll: Toll) -> String? {
        guard let source = toll.priceSource else { return nil }
        let name = source == "OSM" ? "OpenStreetMap" : source
        guard let date = toll.priceDate else { return String(format: String(localized: "android.road_source_no_date"), name) }
        return String(format: String(localized: "android.road_source_date"), name, day(date))
    }

    static func energy(_ energy: TripEnergy) -> String {
        switch energy {
        case .gasoline: return String(localized: "android.road_energy_gasoline")
        case .ethanol: return String(localized: "android.road_energy_ethanol")
        case .diesel: return String(localized: "android.road_energy_diesel")
        case .cng: return String(localized: "android.road_energy_cng")
        case .electric: return String(localized: "android.road_energy_electric")
        }
    }

    /// Metres as kilometres with one decimal at most, without the unit.
    static func kilometres(_ meters: Int64) -> String { decimal(thousandths: meters) }

    static func decimal(thousandths: Int64) -> String {
        (Decimal(thousandths) / 1_000)
            .formatted(.number.precision(.fractionLength(0...1)).rounded(rule: .toNearestOrAwayFromZero))
    }

    /// Hundredths of a percent as a whole percent.
    static func share(_ basisPoints: Int) -> String {
        (Decimal(basisPoints) / 10_000).formatted(.percent.precision(.fractionLength(0)))
    }

    /// A plain decimal ("12.5") in the way the person writes it.
    static func number(_ plain: String) -> String {
        plain.replacingOccurrences(of: ".", with: Locale.current.decimalSeparator ?? ".")
    }

    static func listDate(_ iso: String) -> String {
        String(format: String(localized: "android.road_list_date"), day(iso))
    }
}

extension DynamicTypeSize {
    /// From here two short things side by side no longer fit, as Android's font scale above 1.3.
    var stacksPairs: Bool { self >= .xxxLarge }
}

struct RoadNote: View {
    @Environment(\.colorScheme) private var scheme
    let text: String

    var body: some View {
        Text(text)
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.muted(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct RoadValueRow: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    let label: String
    let value: String
    var detail: String?

    var body: some View {
        let layout = typeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4)) : AnyLayout(HStackLayout(spacing: 12))
        layout {
            VStack(alignment: .leading, spacing: 0) {
                Text(label).font(.bodyMedium).frame(maxWidth: .infinity, alignment: .leading)
                if let detail { RoadNote(text: detail) }
            }
            Text(value).font(.titleMedium).layoutPriority(1)
        }
        .accessibilityElement(children: .combine)
    }
}

struct TollClassField: View {
    let selected: TollVehicleClass
    let onSelect: (TollVehicleClass) -> Void

    var body: some View {
        CardPicker(
            String(localized: "android.road_class"), selection: Binding(get: { selected }, set: { onSelect($0) })
        ) {
            ForEach(TollVehicleClass.allCases) { value in
                Text(RoadCostText.vehicleClass(value)).tag(value)
            }
        }
        .accessibilityIdentifier("road-toll-class")
    }
}

/// No booth, the deadline and only the operator's own payment page: Abastevo never takes the payment (B-BR-ROAD-08).
struct FreeFlowNotice: View {
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    let dueDays: Int?
    let operators: [RoadOperator]
    @State private var openFailed = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(String(localized: "android.road_free_flow_title")).font(.titleSmall)
            Text(deadline).font(.bodyMedium)
            ForEach(operators, id: \.id) { company in
                if let address = company.paymentUrl, let page = URL(string: address) {
                    Button {
                        openURL(page) { accepted in openFailed = !accepted }
                    } label: {
                        Text(String(format: String(localized: "android.road_free_flow_pay"), company.name))
                    }
                    .buttonStyle(.abastevoWideOutlined)
                    .accessibilityIdentifier("road-pay-\(company.id)")
                }
            }
            if openFailed { RoadOpenFailure() }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("road-free-flow")
    }

    private var deadline: String {
        guard let dueDays else { return String(localized: "android.road_free_flow_body_no_days") }
        return String(format: String(localized: "android.road_free_flow_body"), dueDays)
    }
}

/// The phone has no app for the page or the call.
struct RoadOpenFailure: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Text(String(localized: "android.road_open_failed"))
            .font(.bodySmall)
            .foregroundStyle(AbastevoTheme.error(scheme))
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// What the total leaves out or includes without confirmation (B-BR-ROAD-02).
struct TollTotalNotes: View {
    let summary: RouteTollSummary

    var body: some View {
        if summary.unknown > 0 {
            RoadNote(text: String(format: String(localized: "android.road_total_unknown"), summary.unknown))
        }
        if summary.byDistance > 0 {
            RoadNote(text: String(format: String(localized: "android.road_total_by_distance"), summary.byDistance))
        }
        if summary.unconfirmed > 0 {
            RoadNote(text: String(format: String(localized: "android.road_total_unconfirmed"), summary.unconfirmed))
        }
        if summary.charges.contains(where: { $0.weekendPrice }) {
            RoadNote(text: String(localized: "android.road_weekend_used"))
        }
    }
}

/// Every toll of a route in the order the car meets them.
struct TollChargeList: View {
    let charges: [TollCharge]

    var body: some View {
        FormCard(spacing: 8) {
            // The way back can meet the same toll again.
            ForEach(Array(charges.enumerated()), id: \.offset) { _, charge in
                RoadValueRow(label: RoadCostText.name(charge.toll), value: value(charge), detail: detail(charge.toll))
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("road-toll-list")
    }

    private func value(_ charge: TollCharge) -> String {
        if charge.toll.byDistance { return "—" }
        guard let centavos = charge.centavos else { return String(localized: "android.road_price_missing") }
        return centavos == 0 ? String(localized: "android.road_price_exempt") : RoadCostText.money(centavos)
    }

    private func detail(_ toll: Toll) -> String {
        var lines: [String] = []
        if let road = toll.road { lines.append(road) }
        if toll.kind == .freeFlow { lines.append(RoadCostText.kind(.freeFlow)) }
        if toll.byDistance {
            lines.append(String(localized: "android.road_by_distance"))
        } else if toll.priceStatus != .unknown {
            lines.append(RoadCostText.status(toll.priceStatus))
        }
        if let source = RoadCostText.source(toll) { lines.append(source) }
        return lines.joined(separator: "\n")
    }
}

extension RouteTollSummary {
    /// The companies to pay, one time each.
    func freeFlowOperators(_ directory: RoadOperatorDirectory?) -> [RoadOperator] {
        var seen = Set<String>()
        return charges.filter { $0.toll.kind == .freeFlow }
            .compactMap { directory?.operatorOf($0.toll) }
            .filter { seen.insert($0.id).inserted }
    }
}
