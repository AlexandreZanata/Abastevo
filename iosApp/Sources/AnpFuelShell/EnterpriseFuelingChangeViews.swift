import AnpFuelCore
import SwiftUI

/// The exact company version the author is about to correct or cancel.
struct EnterpriseFuelingChangeRequest: Identifiable, Hashable {
    let id = UUID()
    let binding: EnterpriseFuelingReviewBinding
    let decision: EnterpriseFuelingAuthorReview
    let isCancellation: Bool

    static func == (left: Self, right: Self) -> Bool { left.id == right.id }
    func hash(into hasher: inout Hasher) { hasher.combine(id) }
}

/// The original entry. A later correction is shown apart and never rewrites it.
struct EnterpriseFuelingFacts: View {
    let fact: EnterpriseFuelingFact
    let item: EnterpriseQueueItem

    var body: some View {
        Text(fact.product.fieldTitle).font(.titleMedium).accessibilityAddTraits(.isHeader)
        Text(EnterpriseLabels.dateTime(millis: item.createdAtMillis))
        if fact.linkedTripId != nil && !item.holdsOrphanCost {
            Text(String(localized: "android.enterprise_cost_trip_requested"))
        }
        money
        Text(fact.fill.fieldTitle)
        Text(fact.payer.fuelingTitle + " · " + fact.payment.fieldTitle)
        Text(reading)
        if let place = fact.placeName {
            Text(String(localized: "android.enterprise_fuelings_place_value", defaultValue: "Place: \(place)"))
        }
        EnterpriseSyncLines(item: item)
    }

    @ViewBuilder
    private var money: some View {
        let quantity = LedgerUnits.formatScaled(fact.quantityMilli, fractionDigits: 3, locale: .current)
        let unit = fact.product.fieldUnit
        Text(String(localized: "android.enterprise_fuelings_quantity_value", defaultValue: "\(quantity) \(unit)"))
        let paid = EnterpriseLabels.reais(fact.paidCentavos)
        Text(String(localized: "android.enterprise_fuelings_paid_value", defaultValue: "Total paid: R$ \(paid)"))
        if let discount = fact.discountCentavos {
            let value = EnterpriseLabels.reais(discount)
            Text(String(localized: "android.enterprise_fuelings_discount_value", defaultValue: "Discount: R$ \(value)"))
        }
        if let price = fact.unitPriceMilli {
            let value = LedgerUnits.formatScaled(price, fractionDigits: 3, locale: .current)
            Text(String(localized: "android.enterprise_fuelings_price_value", defaultValue: "Unit price: R$ \(value) per \(unit)"))
        }
    }

    private var reading: String {
        switch fact.reading {
        case .missing(let reason):
            return String(localized: "android.enterprise_fuelings_reading_absent_reason", defaultValue: "No reading: \(reason)")
        case .reading(_, _, .odometer, _, let value, _):
            let text = LedgerUnits.formatScaled(value, fractionDigits: 3, locale: .current)
            return String(localized: "android.enterprise_fuelings_reading_km", defaultValue: "Reading: \(text) km")
        case .reading(_, _, .hourMeter, _, let value, _):
            // Hundredths of an hour, rounded down as on Android.
            let text = LedgerUnits.formatScaled(value / 36, fractionDigits: 2, locale: .current)
            return String(localized: "android.enterprise_fuelings_reading_hours", defaultValue: "Reading: \(text) h")
        }
    }
}

extension EnterpriseFuelingChangeRow {
    var fieldTitle: String {
        change.isCancellation ? String(localized: "android.enterprise_fuelings_change_cancellation_label")
            : String(localized: "android.enterprise_fuelings_change_correction_label")
    }

    /// A delivery is never shown as a company decision.
    var fieldState: String {
        if isWaiting {
            return change.isCancellation ? String(localized: "android.enterprise_fuelings_change_cancellation_waiting")
                : String(localized: "android.enterprise_fuelings_change_correction_waiting")
        }
        if isAccepted {
            return change.isCancellation ? String(localized: "android.enterprise_fuelings_change_cancellation_accepted")
                : String(localized: "android.enterprise_fuelings_change_correction_accepted")
        }
        return item.status == .inReview ? String(localized: "android.enterprise_fuelings_change_held")
            : String(localized: "android.enterprise_fuelings_change_refused")
    }
}

/// The author's latest change with its own delivery state.
struct EnterpriseOwnFuelingChange: View {
    let row: EnterpriseFuelingChangeRow
    let product: EnterpriseFuelingProduct

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(row.fieldTitle).font(.titleSmall).accessibilityAddTraits(.isHeader)
            switch row.change.content {
            case .correction(let quantity, let paid, let fill):
                Text(product.amounts(quantityMilli: quantity, paidCentavos: paid) + " · " + fill.fieldTitle)
            case .cancellation(let reason):
                if !reason.isEmpty {
                    Text(String(localized: "android.enterprise_fuelings_reason", defaultValue: "Reason: \(reason)"))
                }
            }
            EnterpriseSyncLines(item: row.item)
            Text(row.fieldState)
        }
        .privacySensitive()
        .accessibilityIdentifier("enterprise-fueling-change")
    }
}

/// The correction starts from the company's current values, never from an older local copy (UC-FUEL-03).
@MainActor
struct EnterpriseFuelingChangeView: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var enterprise: EnterpriseCoordinator
    let request: EnterpriseFuelingChangeRequest
    let onSaved: () -> Void
    @State private var quantity: String
    @State private var paid: String
    @State private var fill: EnterpriseFuelingFill
    @State private var reason = ""
    @State private var error: String?

    init(enterprise: EnterpriseCoordinator, request: EnterpriseFuelingChangeRequest, onSaved: @escaping () -> Void) {
        self.enterprise = enterprise
        self.request = request
        self.onSaved = onSaved
        let values = request.decision.values
        // The edit format has no thousands separator, so the field can be parsed again.
        _quantity = State(initialValue: LedgerUnits.formatScaled(
            values.quantityMilli, fractionDigits: 3, separator: Locale.current.decimalSeparator == "," ? "," : "."
        ))
        _paid = State(initialValue: EnterpriseLabels.reais(values.paidCentavos))
        _fill = State(initialValue: values.fill)
    }

    var body: some View {
        CardPage {
            FormCard(spacing: 8) {
                if request.isCancellation { cancellation } else { correction }
                Button(String(localized: "android.enterprise_fuelings_change_back")) { dismiss() }
                    .buttonStyle(.abastevoWideText)
            }
        }
        .privacySensitive()
        .pageTitle(String(localized: "android.enterprise_fuelings_title"))
    }

    @ViewBuilder
    private var correction: some View {
        Text(String(localized: "android.enterprise_fuelings_change_correction_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
        let why = request.decision.reason
        Text(String(localized: "android.enterprise_fuelings_reason", defaultValue: "Reason: \(why)"))
        Text(String(localized: "android.enterprise_fuelings_change_correction_copy"))
        let unit = request.decision.values.product.fieldUnit
        FormField(String(localized: "android.enterprise_fuelings_quantity", defaultValue: "Quantity (\(unit))"), text: $quantity)
            .keyboardType(.decimalPad)
        FormField(String(localized: "android.enterprise_fuelings_paid"), text: $paid)
            .keyboardType(.decimalPad)
        Text(String(localized: "android.enterprise_fuelings_fill")).font(.titleSmall)
        ForEach(EnterpriseFuelingFill.allCases, id: \.rawValue) { option in
            ChoiceRow(title: option.fieldTitle, selected: fill == option) { fill = option }
        }
        if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
        Button(String(localized: "android.enterprise_fuelings_change_sign_correction")) {
            sign(.correction(quantity: quantity, paid: paid, fill: fill))
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(quantity.trimmingCharacters(in: .whitespaces).isEmpty || paid.trimmingCharacters(in: .whitespaces).isEmpty)
        .accessibilityIdentifier("enterprise-fueling-correction-sign")
    }

    @ViewBuilder
    private var cancellation: some View {
        Text(String(localized: "android.enterprise_fuelings_change_cancellation_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
        Text(String(localized: "android.enterprise_fuelings_change_cancellation_copy"))
        FormField(String(localized: "android.enterprise_fuelings_change_cancellation_reason"), text: $reason)
        if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
        Button(String(localized: "android.enterprise_fuelings_change_sign_cancellation")) { sign(.cancellation(reason: reason)) }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("enterprise-fueling-cancellation-sign")
    }

    private func sign(_ form: EnterpriseFuelingChangeForm) {
        switch enterprise.changeFueling(request.binding, decision: request.decision, form: form) {
        case .success:
            onSaved()
            dismiss()
        case .failure(let failure): error = failure.message
        }
    }
}
