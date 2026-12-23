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

/// One vehicle's month in Android's sentences. A number that is missing says what to record.
struct MonthlyIndicatorCard: View {
    @Environment(\.colorScheme) private var scheme
    let result: LedgerMonthlyIndicators
    let estimate: LedgerEstimatedEfficiency?

    var body: some View {
        FormCard(spacing: 4) {
            Text(result.vehicleName).font(.titleMedium).accessibilityAddTraits(.isHeader)
            line(String(format: String(localized: "android.monthly_purchase"), LedgerFormat.money(result.purchaseCentavos)))
            line(String(format: String(localized: "android.monthly_expense"), LedgerFormat.money(result.expenseCentavos)))
            if result.chargeCostCentavos > 0 || result.chargeEnergyWh > 0 { MonthlyEnergyLines(result: result) }
            if result.recordCount == 0 {
                line(String(localized: "android.monthly_empty"))
            } else {
                efficiency
                costs
                closing
            }
        }
    }

    @ViewBuilder
    private var efficiency: some View {
        if result.windowNote.hasUnverifiedOdometer {
            Text(String(localized: "android.monthly_review_required"))
        } else if result.measured.unknown.isEmpty {
            let value = LedgerRational.displayText(result.measured.kmPerUnit, fractionDigits: 2, locale: .current) ?? ""
            line(String(
                format: String(localized: "android.monthly_measured"), value, LedgerFormat.money(result.measured.eligibleCostCentavos)
            ))
        } else if let estimate {
            line(String(format: String(localized: "android.monthly_estimated"), estimate.formatted(locale: .current)))
        } else {
            line(String(format: String(localized: "android.monthly_window_unknown"), missing(result.measured.unknown)))
        }
    }

    @ViewBuilder
    private var costs: some View {
        if result.cost.unknown.isEmpty, let cost = LedgerFormat.costAmount(result.cost.centavosPerKm) {
            line(String(format: String(localized: "android.monthly_cost_per_km"), cost))
        }
        if result.combined.unknown.isEmpty, let cost = LedgerFormat.costAmount(result.combined.centavosPerKm) {
            line(String(format: String(localized: "android.monthly_combined"), cost))
        }
        if result.comparison.unknown.isEmpty {
            let change = LedgerFormat.signedNumber(result.comparison.changePercent)
            line(String(format: String(localized: "android.monthly_comparison"), change), small: true)
        } else {
            line(String(format: String(localized: "android.monthly_comparison_unknown"), missing(result.comparison.unknown)), small: true)
        }
    }

    @ViewBuilder
    private var closing: some View {
        if !result.windowNote.hasUnverifiedOdometer {
            line(String(
                format: String(localized: "android.monthly_window"), Int64(result.windowNote.recordCount),
                Int64(result.windowNote.anchorFills), LedgerFormat.shortKilometres(result.windowNote.distanceMetres)
            ), small: true, muted: true)
        }
        ForEach(LedgerExpenseCategory.allCases.filter { result.byCategory[$0] != nil }.sorted { $0.rawValue < $1.rawValue }, id: \.self) {
            line("\($0.localizedLabel): \(LedgerFormat.money(result.byCategory[$0]))", small: true, muted: true)
        }
    }

    private func missing(_ code: String) -> String { LedgerMissingBasis.of(code).localizedText }

    private func line(_ text: String, small: Bool = false, muted: Bool = false) -> some View {
        Text(text)
            .font(small ? .bodySmall : .bodyMedium)
            .foregroundStyle(muted ? AbastevoTheme.muted(scheme) : AbastevoTheme.primary(scheme))
    }
}

/// Charges of the month: what was bought, what the car used, and the consumption saved on the vehicle.
private struct MonthlyEnergyLines: View {
    @Environment(\.colorScheme) private var scheme
    let result: LedgerMonthlyIndicators

    var body: some View {
        line(String(format: String(localized: "android.monthly_charge"), LedgerFormat.money(result.chargeCostCentavos)))
        line(String(format: String(localized: "android.monthly_energy_purchased"), result.chargeEnergyWh.formatted()))
        if result.energyMeasured.unknown.isEmpty {
            line(String(format: String(localized: "android.monthly_energy_measured"), rate(result.energyMeasured.whPerKm)))
        } else {
            line(String(format: String(localized: "android.monthly_energy_unavailable"), missing(result.energyMeasured.unknown)))
        }
        if result.energyReference.unknown.isEmpty {
            line(String(format: String(localized: "android.monthly_energy_reference"), rate(result.energyReference.whPerKm)))
        } else {
            note(String(format: String(localized: "android.monthly_energy_reference_unavailable"), missing(result.energyReference.unknown)))
        }
        if result.energyComparison.unknown.isEmpty {
            let change = LedgerFormat.signedNumber(result.energyComparison.changePercent)
            line(String(format: String(localized: "android.monthly_energy_comparison"), change))
        } else {
            note(String(format: String(localized: "android.monthly_energy_comparison_unknown"), missing(result.energyComparison.unknown)))
        }
    }

    private func missing(_ code: String) -> String { LedgerMissingBasis.of(code).localizedText }

    private func rate(_ rational: String) -> String {
        LedgerRational.displayText(rational, fractionDigits: 1, locale: .current) ?? rational
    }

    private func line(_ text: String) -> some View {
        Text(text).font(.bodyMedium)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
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
