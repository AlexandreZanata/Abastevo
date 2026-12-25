import AnpFuelCore
import SwiftUI

/// The month of the indicators, moved one at a time between 2000 and 2100.
struct LedgerMonth: Hashable {
    private(set) var year: Int
    private(set) var month: Int

    static var current: LedgerMonth {
        let now = Calendar(identifier: .gregorian).dateComponents([.year, .month], from: Date())
        return LedgerMonth(year: now.year ?? 2000, month: now.month ?? 1)
    }

    mutating func move(by delta: Int) {
        let index = year * 12 + month - 1 + delta
        guard (2000...2100).contains(index / 12) else { return }
        year = index / 12
        month = index % 12 + 1
    }
}

struct LedgerMonthStepper: View {
    @Binding var month: LedgerMonth

    var body: some View {
        HStack {
            arrow("arrow_back", String(localized: "android.monthly_previous"), -1)
            Spacer()
            Text(LedgerFormat.monthLabel(year: month.year, month: month.month)).font(.titleMedium)
            Spacer()
            arrow("arrow_forward", String(localized: "android.monthly_next"), 1)
        }
    }

    private func arrow(_ icon: String, _ label: String, _ delta: Int) -> some View {
        Button { month.move(by: delta) } label: {
            AbIcon(icon).frame(width: 48, height: 48).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

/// One sentence of a vehicle's month.
struct MonthlySentence: Equatable {
    enum Tone { case body, small, muted }

    let text: String
    var tone = Tone.body
}

/// B-BR-PR26: a vehicle's month in Android's sentences. The card on the screen and the shared
/// report take them from here, so they never say different things. A number that is missing
/// says what to record.
struct MonthlySentences {
    let result: LedgerMonthlyIndicators
    let estimate: LedgerEstimatedEfficiency?

    var all: [MonthlySentence] {
        var lines = [
            say(String(localized: "android.monthly_purchase"), LedgerFormat.money(result.purchaseCentavos)),
            say(String(localized: "android.monthly_expense"), LedgerFormat.money(result.expenseCentavos))
        ]
        if result.chargeCostCentavos > 0 || result.chargeEnergyWh > 0 { lines += charges }
        guard result.recordCount > 0 else { return lines + [say(String(localized: "android.monthly_empty"))] }
        lines.append(efficiency)
        lines += costs
        return lines + closing
    }

    /// Every vehicle of one month as text for a message. A vehicle without entries says so.
    static func report(year: Int, month: Int, vehicles: [MonthlySentences]) -> String {
        let title = String(localized: "android.garage_name") + "\n" + LedgerFormat.monthLabel(year: year, month: month)
        return ([title] + vehicles.map { vehicle in
            ([LedgerMonthlyCSV.label(vehicle.result.vehicleName)] + vehicle.all.map(\.text)).joined(separator: "\n")
        }).joined(separator: "\n\n")
    }

    private var efficiency: MonthlySentence {
        if result.windowNote.hasUnverifiedOdometer { return say(String(localized: "android.monthly_review_required")) }
        if result.measured.unknown.isEmpty {
            let value = LedgerRational.displayText(result.measured.kmPerUnit, fractionDigits: 2, locale: .current) ?? ""
            return say(String(localized: "android.monthly_measured"), value, LedgerFormat.money(result.measured.eligibleCostCentavos))
        }
        if let estimate { return say(String(localized: "android.monthly_estimated"), estimate.formatted(locale: .current)) }
        return say(String(localized: "android.monthly_window_unknown"), missing(result.measured.unknown))
    }

    private var costs: [MonthlySentence] {
        var lines: [MonthlySentence] = []
        if result.cost.unknown.isEmpty, let cost = LedgerFormat.costAmount(result.cost.centavosPerKm) {
            lines.append(say(String(localized: "android.monthly_cost_per_km"), cost))
        }
        if result.combined.unknown.isEmpty, let cost = LedgerFormat.costAmount(result.combined.centavosPerKm) {
            lines.append(say(String(localized: "android.monthly_combined"), cost))
        }
        if result.comparison.unknown.isEmpty {
            lines.append(say(String(localized: "android.monthly_comparison"), LedgerFormat.signedNumber(result.comparison.changePercent), tone: .small))
        } else {
            lines.append(say(String(localized: "android.monthly_comparison_unknown"), missing(result.comparison.unknown), tone: .small))
        }
        return lines
    }

    private var closing: [MonthlySentence] {
        var lines: [MonthlySentence] = []
        if !result.windowNote.hasUnverifiedOdometer {
            let text = String(
                format: String(localized: "android.monthly_window"), Int64(result.windowNote.recordCount),
                Int64(result.windowNote.anchorFills), LedgerFormat.shortKilometres(result.windowNote.distanceMetres)
            )
            lines.append(MonthlySentence(text: text, tone: .muted))
        }
        let categories = LedgerExpenseCategory.allCases.filter { result.byCategory[$0] != nil }.sorted { $0.rawValue < $1.rawValue }
        return lines + categories.map {
            MonthlySentence(text: "\($0.localizedLabel): \(LedgerFormat.money(result.byCategory[$0]))", tone: .muted)
        }
    }

    /// Charges of the month: what was bought, what the car used, and the consumption saved on the vehicle.
    private var charges: [MonthlySentence] {
        var lines = [
            say(String(localized: "android.monthly_charge"), LedgerFormat.money(result.chargeCostCentavos)),
            say(String(localized: "android.monthly_energy_purchased"), result.chargeEnergyWh.formatted())
        ]
        if result.energyMeasured.unknown.isEmpty {
            lines.append(say(String(localized: "android.monthly_energy_measured"), rate(result.energyMeasured.whPerKm)))
        } else {
            lines.append(say(String(localized: "android.monthly_energy_unavailable"), missing(result.energyMeasured.unknown)))
        }
        if result.energyReference.unknown.isEmpty {
            lines.append(say(String(localized: "android.monthly_energy_reference"), rate(result.energyReference.whPerKm)))
        } else {
            lines.append(say(String(localized: "android.monthly_energy_reference_unavailable"), missing(result.energyReference.unknown), tone: .muted))
        }
        if result.energyComparison.unknown.isEmpty {
            let change = LedgerFormat.signedNumber(result.energyComparison.changePercent)
            lines.append(say(String(localized: "android.monthly_energy_comparison"), change))
        } else {
            lines.append(say(String(localized: "android.monthly_energy_comparison_unknown"), missing(result.energyComparison.unknown), tone: .muted))
        }
        return lines
    }

    private func missing(_ code: String) -> String { LedgerMissingBasis.of(code).localizedText }

    private func rate(_ rational: String) -> String {
        LedgerRational.displayText(rational, fractionDigits: 1, locale: .current) ?? rational
    }

    private func say(_ format: String, _ values: String..., tone: MonthlySentence.Tone = .body) -> MonthlySentence {
        MonthlySentence(text: values.isEmpty ? format : String(format: format, arguments: values), tone: tone)
    }
}

/// One vehicle's month, as Android's card shows it.
struct MonthlyIndicatorCard: View {
    @Environment(\.colorScheme) private var scheme
    let result: LedgerMonthlyIndicators
    let estimate: LedgerEstimatedEfficiency?

    var body: some View {
        FormCard(spacing: 4) {
            Text(result.vehicleName).font(.titleMedium).accessibilityAddTraits(.isHeader)
            ForEach(Array(MonthlySentences(result: result, estimate: estimate).all.enumerated()), id: \.offset) { _, line in
                Text(line.text)
                    .font(line.tone == .body ? .bodyMedium : .bodySmall)
                    .foregroundStyle(line.tone == .muted ? AbastevoTheme.muted(scheme) : AbastevoTheme.primary(scheme))
            }
        }
    }
}

extension LedgerFormat {
    /// Money for one kilometre, rounded to the centavo only here.
    static func costAmount(_ centavosPerKm: String) -> String? {
        guard var reais = LedgerRational.decimal(centavosPerKm, fractionDigits: 6) else { return nil }
        reais /= 100
        var rounded = Decimal()
        NSDecimalRound(&rounded, &reais, 2, .plain)
        return rounded.formatted(.currency(code: "BRL"))
    }

    /// A change without its percent sign, which the sentence already has.
    static func signedNumber(_ rational: String) -> String {
        guard var value = LedgerRational.decimal(rational, fractionDigits: 6) else { return rational }
        var rounded = Decimal()
        NSDecimalRound(&rounded, &value, 1, .plain)
        return rounded.formatted(.number.precision(.fractionLength(0...1)))
    }

    static func shortKilometres(_ metres: Int64) -> String {
        (Double(metres) / 1_000).formatted(.number.precision(.fractionLength(0...1)))
    }
}
