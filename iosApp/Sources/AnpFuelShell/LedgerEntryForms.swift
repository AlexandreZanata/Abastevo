import AnpFuelCore
import SwiftUI

/// Android's entry card: amount and quantity, then the state and its actions.
struct VehicleEntryCard: View {
    @Environment(\.colorScheme) private var scheme
    let entry: LedgerEntryRecord
    let status: LedgerRecordSyncStatus
    let queue: () -> Void
    let edit: () -> Void
    let delete: () -> Void
    let gap: () -> Void

    var body: some View {
        PlainCard {
            HStack(spacing: 12) {
                TonalBadge(icon: entry.kind.icon)
                Text(LedgerFormat.amount(entry)).font(.titleMedium).frame(maxWidth: .infinity, alignment: .leading)
            }
            VStack(alignment: .leading, spacing: 4) {
                Text(LedgerFormat.details(entry)).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
                Text(entry.kind == .odometer ? String(localized: "ledger.odometer_legacy_local") : LedgerCoordinator.statusLabel(status))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                actions
            }
        }
        .accessibilityElement(children: .contain)
    }

    private var actions: some View {
        FlowRow(spacing: 4) {
            if entry.kind != .odometer {
                if status == .localOnly || status == .conflict {
                    Button(String(localized: "android.ledger_entry_queue"), action: queue).buttonStyle(.abastevoText)
                }
                icon("edit", String(localized: "android.ledger_entry_edit"), edit)
            }
            icon("delete", String(localized: "android.vehicle_delete"), delete)
            if entry.kind != .odometer {
                Button(String(localized: "android.ledger_entry_gap"), action: gap).buttonStyle(.abastevoText)
            }
        }
    }

    private func icon(_ name: String, _ label: String, _ run: @escaping () -> Void) -> some View {
        Button(action: run) {
            AbIcon(name).frame(width: 44, height: 44).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

extension LedgerEntryKind {
    var icon: String {
        switch self {
        case .refuel: return "local_gas_station"
        case .charge: return "ev_station"
        case .expense: return "receipt_long"
        case .odometer: return "update"
        }
    }
}

extension LedgerFormat {
    /// "R$ 230,00 • 40 L", the title of Android's entry card. A charge may miss either value.
    static func amount(_ entry: LedgerEntryRecord) -> String {
        switch entry.kind {
        case .refuel: return "\(money(entry.totalCentavos)) • \(quantity(entry.quantityMilli, unit: entry.fuel?.unit ?? .litre))"
        case .expense: return money(entry.totalCentavos)
        case .charge:
            let total = entry.totalCentavos.map { money($0) } ?? "?"
            return "\(total) • \(entry.energyWh.map { kwh($0) } ?? "?")"
        case .odometer: return kilometres(entry.odometerMetres)
        }
    }

    /// When it happened and what it was, so that two entries of the same amount can be told apart.
    static func details(_ entry: LedgerEntryRecord) -> String {
        let when = dateTime(millis: entry.occurredAtMillis, timeZone: TimeZone(identifier: entry.timezone) ?? .gmt)
        let what: String = entry.kind == .expense ? entry.category?.localizedLabel ?? "" : entry.kind.localizedLabel
        return what.isEmpty ? when : "\(when) · \(what)"
    }
}

/// The message of the refused field, shown under it as Android's supporting text.
struct LedgerFieldErrors {
    let refused: LedgerFormError?

    func text(_ fields: LedgerFormError...) -> String? {
        refused.flatMap { fields.contains($0) ? $0.localizedMessage : nil }
    }
}

struct RefuelQuantityFields: View {
    @Binding var form: LedgerEntryForm
    let unit: LedgerUnit
    let errors: LedgerFieldErrors

    var body: some View {
        CheckedField(label: label, text: $form.quantityText, error: errors.text(.quantityInvalid), suffix: unit.shortLabel)
            .decimalKeyboard()
        FlowRow {
            ForEach(LedgerFill.allCases, id: \.self) { fill in
                PillButton(title: fill.localizedLabel, selected: form.fill == fill) { form.fill = fill }
            }
        }
    }

    private var label: String {
        if unit == .litre { return String(localized: "android.ledger_entry_quantity") }
        let name = unit.shortLabel
        return String(localized: "ledger.quantity", defaultValue: "Quantity (\(name), e.g. \((40.5).formatted(.number)))")
    }
}

/// Energy, tariff simulation, fees, battery and place of a charge, in Android's order.
struct ChargeFields: View {
    @Environment(\.colorScheme) private var scheme
    @Binding var form: LedgerEntryForm
    let errors: LedgerFieldErrors

    var body: some View {
        CheckedField(
            label: String(localized: "android.ledger_entry_charge_energy"), text: $form.energyKwhText, error: errors.text(.energyInvalid)
        ).decimalKeyboard()
        CheckedField(
            label: String(localized: "android.ledger_entry_charge_rate"), text: $form.rateText, error: errors.text(.rateInvalid)
        ).decimalKeyboard()
        if let total = form.simulatedChargeCentavos {
            let amount = LedgerUnits.formatScaled(total, fractionDigits: 2, locale: .current)
            Text(String(format: String(localized: "android.ledger_entry_charge_simulated"), amount))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
        }
        CheckedField(
            label: String(localized: "android.ledger_entry_charge_fees"), text: $form.feesText, error: errors.text(.feesInvalid)
        ).decimalKeyboard()
        ChargeBatteryFields(form: $form, errors: errors)
        Text(String(localized: "android.ledger_entry_charge_context")).font(.titleSmall)
        FlowRow {
            ForEach(LedgerChargeContext.allCases, id: \.self) { place in
                PillButton(title: place.localizedLabel, selected: form.chargeContext == place) {
                    form.chargeContext = form.chargeContext == place ? nil : place
                }
            }
        }
    }
}

private struct ChargeBatteryFields: View {
    @Binding var form: LedgerEntryForm
    let errors: LedgerFieldErrors

    var body: some View {
        CheckedField(
            label: String(localized: "android.ledger_entry_charge_soc_start"), text: $form.socStartText, error: errors.text(.socInvalid)
        ).decimalKeyboard()
        CheckedField(
            label: String(localized: "android.ledger_entry_charge_soc_end"), text: $form.socEndText, error: errors.text(.socInvalid)
        ).decimalKeyboard()
        CheckedField(
            label: String(localized: "android.ledger_entry_charge_tariff"), text: $form.tariffIdText, error: errors.text(.tariffInvalid)
        ).identifierKeyboard()
        CheckedField(
            label: String(localized: "android.ledger_entry_charge_tariff_revision"), text: $form.tariffRevisionText,
            error: errors.text(.tariffInvalid)
        ).identifierKeyboard()
    }
}

/// Total, unit price, odometer, station and note close every kind of entry.
struct LedgerCommonFields: View {
    @Binding var form: LedgerEntryForm
    let errors: LedgerFieldErrors

    var body: some View {
        CheckedField(
            label: String(localized: "android.ledger_entry_total"), text: $form.totalText, error: errors.text(.totalInvalid), prefix: "R$"
        ).decimalKeyboard()
        if form.kind == .refuel {
            CheckedField(
                label: String(localized: "android.ledger_entry_unit_price"), text: $form.unitPriceText, error: errors.text(.unitPriceInvalid)
            ).decimalKeyboard()
        }
        CheckedField(
            label: String(localized: "android.ledger_entry_odometer"), text: $form.odometerKmText, error: errors.text(.odometerInvalid)
        ).decimalKeyboard()
        if form.kind == .refuel {
            CheckedField(
                label: String(localized: "android.ledger_entry_station"), text: $form.stationText, error: errors.text(.stationInvalid)
            ).identifierKeyboard()
        }
        CheckedField(label: String(localized: "android.ledger_entry_note"), text: $form.note, error: errors.text(.noteInvalid))
    }
}

/// Save at the right of cancel, as in Android's form; one under the other when the text is large.
struct EntryFormActions: View {
    let isDisabled: Bool
    let save: () -> Void
    let cancel: () -> Void

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 8) {
                Spacer(minLength: 0)
                cancelButton
                saveButton
            }
            VStack(alignment: .trailing, spacing: 8) {
                saveButton
                cancelButton
            }
            .frame(maxWidth: .infinity, alignment: .trailing)
        }
    }

    private var saveButton: some View {
        Button(action: save) { IconLabel(title: String(localized: "android.vehicle_save"), icon: "check", size: 18) }
            .buttonStyle(.abastevoFilled)
            .disabled(isDisabled)
    }

    private var cancelButton: some View {
        Button(String(localized: "android.action_cancel"), action: cancel).buttonStyle(.abastevoText)
    }
}

private extension View {
    /// Identifiers are typed as they are: no capital, no correction.
    func identifierKeyboard() -> some View {
        #if os(iOS)
        self.textInputAutocapitalization(.never).autocorrectionDisabled()
        #else
        self.autocorrectionDisabled()
        #endif
    }
}
