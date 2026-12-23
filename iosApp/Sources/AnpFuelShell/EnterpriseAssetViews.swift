import AnpFuelCore
import SwiftUI

// MARK: - Labels

enum EnterpriseAssetLabels {
    static func kind(_ asset: EnterpriseReferenceAsset) -> String {
        switch asset.kind {
        case "MACHINE": return String(localized: "android.enterprise_assets_kind_machine")
        case "IMPLEMENT": return String(localized: "android.enterprise_assets_kind_implement")
        default: return String(localized: "android.enterprise_assets_kind_vehicle")
        }
    }

    static func state(_ asset: EnterpriseReferenceAsset) -> String {
        switch asset.state {
        case "DRAFT": return String(localized: "android.enterprise_assets_state_draft")
        case "ACTIVE": return String(localized: "android.enterprise_assets_state_active")
        case "INACTIVE": return String(localized: "android.enterprise_assets_state_inactive")
        case "DISPOSED": return String(localized: "android.enterprise_assets_state_disposed")
        case "ARCHIVED": return String(localized: "android.enterprise_assets_state_archived")
        default: return asset.state
        }
    }

    static func usage(_ asset: EnterpriseReferenceAsset) -> String {
        asset.usageBasis == "DISTANCE" ? String(localized: "android.enterprise_assets_usage_distance")
            : String(localized: "android.enterprise_assets_usage_hours")
    }

    static func assignment(_ asset: EnterpriseReferenceAsset) -> String {
        switch asset.assignmentKind {
        case "TEMPORARY": return String(localized: "android.enterprise_assets_assignment_temporary")
        case "ADDITIONAL": return String(localized: "android.enterprise_assets_assignment_additional")
        default: return String(localized: "android.enterprise_assets_assignment_primary")
        }
    }

    /// A catalog code this version does not know is shown as it came.
    static func product(_ code: String) -> String {
        switch code {
        case "ELECTRICITY": return String(localized: "android.enterprise_assets_product_electricity")
        case "ARLA_32": return String(localized: "android.enterprise_assets_product_arla")
        default: return FuelProduct.fromWireCode(code)?.localizedName ?? code
        }
    }
}

// MARK: - Vehicle facts

/// Name, identifiers, assignment and what the company has not confirmed. Every fact is text, never only a color.
private struct EnterpriseAssetFacts: View {
    let asset: EnterpriseReferenceAsset
    let confirmed: Bool

    var body: some View {
        Text(asset.name).font(.titleMedium)
        EnterpriseAssetIdentifiers(asset: asset)
        Text(EnterpriseAssetLabels.kind(asset))
        EnterpriseAssetAssignment(asset: asset)
        if !asset.isActive {
            let state = EnterpriseAssetLabels.state(asset)
            Text(String(localized: "android.enterprise_assets_unavailable_state", defaultValue: "Not available: \(state)"))
        }
        EnterpriseEndedAssignment(asset: asset)
        if !confirmed {
            Text(String(localized: "android.enterprise_assets_row_not_confirmed"))
        }
    }
}

private struct EnterpriseAssetIdentifiers: View {
    let asset: EnterpriseReferenceAsset

    var body: some View {
        if !asset.fleetNumber.isEmpty {
            let number = asset.fleetNumber
            Text(String(localized: "android.enterprise_assets_fleet_number", defaultValue: "Fleet number \(number)"))
        }
        if !asset.plate.isEmpty {
            let plate = asset.plate
            Text(String(localized: "android.enterprise_assets_plate", defaultValue: "Plate \(plate)"))
        }
    }
}

private struct EnterpriseAssetAssignment: View {
    let asset: EnterpriseReferenceAsset

    var body: some View {
        Text(EnterpriseAssetLabels.assignment(asset))
        if let validTo = asset.assignmentValidTo, let end = EnterpriseValues.parseInstantMillis(validTo) {
            let time = EnterpriseLabels.dateTime(millis: end)
            Text(String(localized: "android.enterprise_assets_assignment_until", defaultValue: "Until \(time)"))
        }
    }
}

private struct EnterpriseEndedAssignment: View {
    let asset: EnterpriseReferenceAsset

    var body: some View {
        if asset.assignmentEnded(nowMillis: EnterpriseLabels.nowMillis()), let validTo = asset.assignmentValidTo,
           let end = EnterpriseValues.parseInstantMillis(validTo) {
            let time = EnterpriseLabels.dateTime(millis: end)
            Text(String(localized: "android.enterprise_assets_assignment_ended",
                        defaultValue: "The assigned period ended on \(time); the company confirms it when your records arrive."))
        }
    }
}

/// When the company last confirmed the list, or why there is none yet.
private struct EnterpriseAssetListStatus: View {
    @ObservedObject var enterprise: EnterpriseCoordinator

    var body: some View {
        let offline = enterprise.isOffline
        if let reference = enterprise.snapshot?.reference {
            if let confirmed = EnterpriseValues.parseInstantMillis(reference.confirmedAt) {
                let time = EnterpriseLabels.dateTime(millis: confirmed)
                Text(String(localized: "android.enterprise_assets_confirmed_at", defaultValue: "Updated on \(time)"))
            }
            if !enterprise.assetsConfirmed {
                Text(String(localized: "android.enterprise_assets_not_confirmed"))
            }
            if enterprise.assetsRefreshFailed {
                EnterpriseLiveText(String(localized: "android.enterprise_assets_refresh_failed"))
            }
            if offline {
                Text(String(localized: "android.enterprise_assets_offline"))
            }
        } else if !enterprise.isRefreshingAssets {
            Text(offline ? String(localized: "android.enterprise_assets_needs_connection")
                 : String(localized: "android.enterprise_assets_refresh_failed_empty"))
        }
        if enterprise.isRefreshingAssets {
            ProgressView(String(localized: "android.enterprise_assets_loading"))
        }
    }
}

/// Why the list shows no vehicle, when the company did answer.
private struct EnterpriseAssetListNotice: View {
    let reference: EnterpriseReferenceCache
    let isEmpty: Bool

    var body: some View {
        if reference.forbidden {
            FormCard(spacing: 8) {
                Text(String(localized: "android.enterprise_assets_forbidden_title")).font(.titleMedium)
                Text(String(localized: "android.enterprise_assets_forbidden"))
            }
        } else if isEmpty {
            FormCard(spacing: 8) {
                Text(String(localized: "android.enterprise_assets_empty")).font(.titleMedium)
                Text(String(localized: "android.enterprise_assets_empty_who"))
            }
        }
    }
}

// MARK: - Picker

/// The company's vehicles for a new record. It needs no network. A vehicle that is unavailable, unassigned or not
/// confirmed is chosen only after the warning (B-BR-EMP-352).
struct EnterpriseAssetPicker: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    var accepts: (EnterpriseReferenceAsset) -> Bool = { _ in true }
    let onChoose: (_ assetId: String, _ warningAccepted: Bool) -> Void
    @State private var warning: EnterpriseReferenceAsset?

    var body: some View {
        let rows = enterprise.assets.filter(accepts)
        Group {
            Text(String(localized: "android.enterprise_assets_pick_title"))
                .font(.headlineSmall)
                .accessibilityAddTraits(.isHeader)
            EnterpriseAssetListStatus(enterprise: enterprise)
            if let reference = enterprise.snapshot?.reference {
                EnterpriseAssetListNotice(reference: reference, isEmpty: rows.isEmpty)
            }
            ForEach(rows) { asset in
                Button {
                    if enterprise.needsReview(asset) { warning = asset } else { onChoose(asset.id, false) }
                } label: {
                    FormCard(spacing: 6) { EnterpriseAssetFacts(asset: asset, confirmed: enterprise.assetsConfirmed) }
                }
                .buttonStyle(.plain)
            }
        }
        .alert(
            String(localized: "android.enterprise_assets_warning_title"),
            isPresented: Binding(get: { warning != nil }, set: { if !$0 { warning = nil } }), presenting: warning
        ) { asset in
            Button(String(localized: "android.enterprise_assets_warning_confirm")) { onChoose(asset.id, true) }
            Button(String(localized: "android.enterprise_assets_pick_cancel"), role: .cancel) {}
        } message: { _ in
            Text(String(localized: "android.enterprise_assets_warning_copy"))
        }
    }
}

extension EnterpriseCoordinator {
    /// The company reviews a record of a vehicle that is unavailable, no longer assigned or not confirmed lately.
    func needsReview(_ asset: EnterpriseReferenceAsset) -> Bool {
        !asset.isActive || asset.assignmentEnded(nowMillis: EnterpriseLabels.nowMillis()) || !assetsConfirmed
    }
}

/// The chosen vehicle at the top of a form and the way back to the list.
struct EnterpriseChosenAsset: View {
    let asset: EnterpriseReferenceAsset
    let warningAccepted: Bool
    let change: () -> Void

    var body: some View {
        let label = EnterpriseCoordinator.assetLabel(asset)
        Text(String(localized: "android.enterprise_trips_asset_chosen", defaultValue: "Asset: \(label)"))
        if warningAccepted {
            Text(String(localized: "android.enterprise_trips_asset_warning_recorded"))
        }
        Button(String(localized: "android.enterprise_trips_change_asset"), action: change)
            .buttonStyle(.abastevoWideText)
    }
}

// MARK: - My vehicles

@MainActor
struct EnterpriseAssetsView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String

    var body: some View {
        CardPage {
            if let held = enterprise.heldSnapshot(partition, membershipId: membershipId), !held.locked {
                if let active = enterprise.active { EnterpriseCompanyHeader(summary: active.summary) }
                EnterpriseAssetListStatus(enterprise: enterprise)
                Button(String(localized: "android.enterprise_assets_refresh")) { enterprise.refreshAssets() }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(enterprise.isRefreshingAssets || enterprise.isOffline)
                if let reference = held.reference {
                    EnterpriseAssetListNotice(reference: reference, isEmpty: enterprise.assets.isEmpty)
                }
                ForEach(enterprise.assets) { asset in
                    NavigationLink {
                        EnterpriseAssetDetailView(enterprise: enterprise, partition: partition, membershipId: membershipId, assetId: asset.id)
                    } label: {
                        FormCard(spacing: 6) { EnterpriseAssetFacts(asset: asset, confirmed: enterprise.assetsConfirmed) }
                    }
                    .buttonStyle(.plain)
                }
            } else {
                EnterpriseRetryCard(message: String(localized: "android.enterprise_assets_unavailable"),
                                    retryTitle: String(localized: "android.enterprise_assets_retry")) { enterprise.reopen() }
            }
        }
        .pageTitle(String(localized: "android.enterprise_assets_title"))
    }
}

/// Only what the company's list carries: no company reading and no tank capacity.
@MainActor
private struct EnterpriseAssetDetailView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    let assetId: String

    var body: some View {
        CardPage {
            if enterprise.heldSnapshot(partition, membershipId: membershipId)?.locked == false, let asset = enterprise.findAsset(assetId) {
                FormCard(spacing: 8) {
                    Text(asset.name).font(.titleLarge).accessibilityAddTraits(.isHeader)
                    EnterpriseAssetIdentifiers(asset: asset)
                    Text(EnterpriseAssetLabels.kind(asset))
                    let state = EnterpriseAssetLabels.state(asset)
                    Text(String(localized: "android.enterprise_assets_state", defaultValue: "Situation: \(state)"))
                    Text(EnterpriseAssetLabels.usage(asset))
                    EnterpriseAssetAssignment(asset: asset)
                    EnterpriseEndedAssignment(asset: asset)
                    if !enterprise.assetsConfirmed {
                        Text(String(localized: "android.enterprise_assets_row_not_confirmed"))
                    }
                    equipment(asset)
                    Text(String(localized: "android.enterprise_assets_offline_limits")).font(.bodySmall)
                }
                EnterpriseReadingCard(enterprise: enterprise, partition: partition, membershipId: membershipId, asset: asset)
            } else {
                Text(String(localized: "android.enterprise_assets_unavailable"))
            }
        }
        .pageTitle(String(localized: "android.enterprise_assets_detail_title"))
    }

    @ViewBuilder
    private func equipment(_ asset: EnterpriseReferenceAsset) -> some View {
        if asset.products.isEmpty {
            Text(String(localized: "android.enterprise_assets_products_none"))
        } else {
            let names = asset.products.map(EnterpriseAssetLabels.product).joined(separator: ", ")
            Text(String(localized: "android.enterprise_assets_products", defaultValue: "Accepted products: \(names)"))
        }
        if asset.meters.isEmpty {
            Text(String(localized: "android.enterprise_assets_meters_none"))
        }
        ForEach(asset.meters) { meter in
            Text(installed(meter))
        }
    }

    private func installed(_ meter: EnterpriseReferenceMeter) -> String {
        let time = EnterpriseValues.parseInstantMillis(meter.installedAt).map(EnterpriseLabels.dateTime(millis:)) ?? meter.installedAt
        switch meter.kind {
        case .odometer: return String(localized: "android.enterprise_assets_meter_odometer", defaultValue: "Odometer installed on \(time)")
        case .hourMeter: return String(localized: "android.enterprise_assets_meter_hour", defaultValue: "Hour meter installed on \(time)")
        }
    }
}

// MARK: - Meter reading

/// The reading form of one vehicle and what this device already kept for it (B-BR-EMP-643).
@MainActor
private struct EnterpriseReadingCard: View {
    private static let shownReadings = 5

    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    let asset: EnterpriseReferenceAsset
    @State private var meterId: String?
    @State private var raw = ""
    @State private var message: String?

    var body: some View {
        let held = enterprise.heldSnapshot(partition, membershipId: membershipId)
        let readings = held?.meterReadings(assetId: asset.id) ?? []
        let meter = asset.meters.first { $0.id == meterId } ?? asset.meters.first
        let offersNew = enterprise.offersNewWork && held != nil
        if (offersNew && meter != nil) || !readings.isEmpty {
            FormCard(spacing: 8) {
                Text(String(localized: "android.enterprise_readings_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                if offersNew, let meter {
                    form(meter, isBelow: held?.isBelowLastReading(raw, assetId: asset.id, meter: meter) ?? false)
                }
                if !readings.isEmpty {
                    Text(String(localized: "android.enterprise_readings_recent")).font(.titleSmall).accessibilityAddTraits(.isHeader)
                    ForEach(readings.prefix(Self.shownReadings)) { EnterpriseReadingRow(reading: $0) }
                    let waiting = readings.filter { !$0.item.status.isFinal }.map(\.id)
                    if !waiting.isEmpty {
                        Button(String(localized: "android.enterprise_expenses_send_now")) {
                            enterprise.sendRecordsNow(waiting, partition: partition, membershipId: membershipId)
                        }
                        .disabled(enterprise.isOffline || enterprise.isDelivering)
                    }
                    if enterprise.report.delivery != nil {
                        EnterpriseLiveText(String(localized: "android.enterprise_expenses_send_failed"))
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func form(_ meter: EnterpriseReferenceMeter, isBelow: Bool) -> some View {
        Text(String(localized: "android.enterprise_readings_copy"))
        if asset.meters.count > 1 {
            ForEach(asset.meters) { option in
                ChoiceRow(title: EnterpriseLabels.meter(option.kind), selected: option.id == meter.id) { meterId = option.id }
            }
        }
        FormField(EnterpriseLabels.meter(meter.kind), text: $raw)
            .keyboardType(.decimalPad)
            .accessibilityIdentifier("enterprise-reading-value")
            // A refusal stays while it is corrected; "saved" does not speak for the next value.
            .onChange(of: raw) { _, text in
                if !text.isEmpty, message == String(localized: "android.enterprise_readings_saved") { message = nil }
            }
        if isBelow {
            Text(String(localized: "android.enterprise_readings_below"))
        }
        if enterprise.needsReview(asset) {
            Text(String(localized: "android.enterprise_assets_warning_title")).font(.bodySmall)
        }
        if let message { Text(message) }
        Button(String(localized: "android.enterprise_readings_save")) { save(meter) }
            .buttonStyle(.abastevoWideFilled)
            .disabled(raw.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .accessibilityIdentifier("enterprise-reading-save")
    }

    /// A durable save empties the field; a refusal keeps what was typed.
    private func save(_ meter: EnterpriseReferenceMeter) {
        switch enterprise.saveReading(assetId: asset.id, meterId: meter.id, raw: raw, expectedPartition: partition) {
        case .success:
            raw = ""
            message = String(localized: "android.enterprise_readings_saved")
        case .failure(let failure):
            message = failure.message
        }
    }
}

private struct EnterpriseReadingRow: View {
    let reading: EnterpriseMeterReadingRow

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            RowDivider()
            Text(EnterpriseLabels.reading(reading.fact.kind, value: reading.fact.value)).font(.titleMedium)
            if let time = EnterpriseValues.parseInstantMillis(reading.fact.occurredAt) {
                Text(EnterpriseLabels.dateTime(millis: time))
            }
            EnterpriseSyncLines(item: reading.item)
        }
    }
}
