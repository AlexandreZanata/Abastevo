import AnpFuelCore
import Foundation
import PhotosUI
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

@MainActor
struct EnterpriseFuelingsView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String

    var body: some View {
        let held = currentSnapshot
        CardPage {
            Group {
                if held?.locked == false {
                    NavigationLink(String(localized: "android.enterprise_fuelings_new")) {
                        EnterpriseFuelingCapture(enterprise: enterprise, partition: partition, membershipId: membershipId)
                    }
                    .buttonStyle(.abastevoWideFilled)
                }
                if let held {
                    let rows = held.queue.reversed().filter { $0.kind == .fueling }
                    if rows.isEmpty {
                        EmptyStateCard(icon: "local_gas_station", message: String(localized: "android.enterprise_fuelings_empty"))
                    }
                    ForEach(rows) { row in
                        if let fact = EnterpriseFuelingOperations.fact(row.operation, partition: partition) {
                            LinkCard {
                                EnterpriseFuelingDetail(enterprise: enterprise, partition: partition,
                                                        membershipId: membershipId, operationId: row.id)
                            } label: {
                                VStack(alignment: .leading, spacing: 4) {
                                    Text(fact.product.fieldTitle).font(.titleMedium)
                                    Text(fact.fieldQuantity).font(.bodyMedium)
                                    Text(EnterpriseCoordinator.statusLabel(row)).font(.bodySmall).foregroundStyle(.secondary)
                                }
                            }
                        } else {
                            Text(String(localized: "android.enterprise_fuelings_unavailable")).foregroundStyle(.secondary)
                        }
                    }
                } else {
                    Text(String(localized: "android.enterprise_fuelings_unavailable")).foregroundStyle(.secondary)
                }
            }
            if let trip = held?.openTrip, held?.locked == false {
                EnterpriseTripAuthorizationSection(enterprise: enterprise, tripId: trip.id)
            } else {
                PageSection(String(localized: "enterprise.fueling.authorization_title")) {
                    Text(String(localized: "enterprise.fueling.authorization_no_trip")).foregroundStyle(.secondary)
                    Text(String(localized: "enterprise.fueling.redemption_at_station")).foregroundStyle(.secondary)
                }
            }
        }
        .pageTitle(String(localized: "android.enterprise_fuelings_title"))
    }

    private var currentSnapshot: EnterprisePartitionSnapshot? {
        guard enterprise.active?.partition == partition, enterprise.active?.summary.membershipId == membershipId,
              let snapshot = enterprise.snapshot, snapshot.partition == partition else { return nil }
        return snapshot
    }
}

/// The open trip's fueling authorization notice from the signed trip field read: product, limits,
/// validity and state only. Redemption stays with the partner station; no code exists in this app.
@MainActor
struct EnterpriseTripAuthorizationSection: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let tripId: String

    private struct ReadKey: Equatable {
        let tripId: String
        let available: Bool
    }

    var body: some View {
        let available = enterprise.tripFieldAvailable(tripId: tripId)
        let state = enterprise.tripFieldState(tripId: tripId)
        PageSection {
            if !available {
                Text(String(localized: "enterprise.fueling.authorization_after_start")).foregroundStyle(.secondary)
            } else if let state {
                if let notice = state.field?.authorization {
                    TimelineView(.periodic(from: .now, by: 60)) { context in
                        EnterpriseAuthorizationNoticeView(notice: notice, nowEpochSeconds: Int64(context.date.timeIntervalSince1970))
                    }
                } else {
                    Text(String(localized: "enterprise.fueling.authorization_none")).foregroundStyle(.secondary)
                }
            }
            if enterprise.isRefreshingTripField {
                ProgressView(String(localized: "enterprise.fueling.authorization_loading"))
            }
            if let error = enterprise.tripFieldError {
                Text(error).font(.bodySmall).foregroundStyle(AbastevoTheme.errorRed)
            }
            if available {
                Button(String(localized: "enterprise.fueling.authorization_refresh")) {
                    enterprise.refreshTripField(tripId: tripId, force: true)
                }
                .disabled(!enterprise.canRefreshTripField)
            }
            Text(String(localized: "enterprise.fueling.redemption_at_station")).font(.bodySmall).foregroundStyle(.secondary)
        } header: {
            Text(String(localized: "enterprise.fueling.authorization_title"))
        }
        .task(id: ReadKey(tripId: tripId, available: available)) {
            if available { enterprise.refreshTripField(tripId: tripId) }
        }
    }
}

private struct EnterpriseAuthorizationNoticeView: View {
    let notice: EnterpriseFuelingAuthorizationNotice
    let nowEpochSeconds: Int64

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(FuelProduct.fromWireCode(notice.product)?.localizedName ?? notice.product).font(.titleMedium)
            if notice.state(at: nowEpochSeconds) == .issued {
                Text(limits)
                Text(validUntil).font(.bodySmall).foregroundStyle(.secondary)
            } else {
                Text(stateText).foregroundStyle(.secondary)
            }
        }
    }

    private var limits: String {
        let quantity = LedgerUnits.formatScaled(notice.maximumQuantityMilli, fractionDigits: 3, locale: .current)
        let unit: String
        switch notice.unit {
        case "M3": unit = String(localized: "android.enterprise_fuelings_unit_m3")
        case "KG_13": unit = String(localized: "enterprise.fueling.unit_cylinder")
        default: unit = String(localized: "android.enterprise_fuelings_unit_l")
        }
        let amount = AbastevoTheme.formatCentavos(notice.maximumCentavos)
        return String(localized: "enterprise.fueling.authorization_limits", defaultValue: "Up to \(quantity) \(unit) and \(amount)")
    }

    private var validUntil: String {
        let until = EnterpriseLabels.dateTime(millis: notice.validUntilEpochSeconds * 1_000)
        return String(localized: "enterprise.fueling.authorization_valid_until", defaultValue: "Valid until \(until)")
    }

    private var stateText: String {
        switch notice.state(at: nowEpochSeconds) {
        case .issued: return validUntil
        case .expired: return String(localized: "enterprise.fueling.authorization_expired")
        case .redeemed: return String(localized: "enterprise.fueling.authorization_redeemed")
        case .cancelled: return String(localized: "enterprise.fueling.authorization_cancelled")
        case .locked: return String(localized: "enterprise.fueling.authorization_locked")
        }
    }
}

@MainActor
private struct EnterpriseFuelingCapture: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String

    @State private var form = EnterpriseFuelingFormInput()
    @State private var assetId: String?
    @State private var linkedTripId: String?
    @State private var meterId: String?
    @State private var meterText = ""
    @State private var withoutReading = false
    @State private var reason = ""
    @State private var receipt: Data?
    @State private var preparing = false
    @State private var errorText: String?

    private var current: Bool {
        enterprise.active?.partition == partition && enterprise.active?.summary.membershipId == membershipId
    }

    private var asset: EnterpriseReferenceAsset? {
        guard current, let assetId else { return nil }
        return enterprise.findAsset(assetId)
    }

    private var meter: EnterpriseReferenceMeter? {
        guard let meterId else { return nil }
        return asset?.meters.first { $0.id == meterId }
    }

    var body: some View {
        let trip = enterprise.costTrip(assetId: assetId, partition: partition, membershipId: membershipId)
        let staleTrip = linkedTripId != nil && linkedTripId != trip?.id
        CardPage {
            PageSection {
                CardPicker(String(localized: "enterprise.assets.asset"), selection: $assetId) {
                    Text(String(localized: "android.enterprise_assets_pick_title")).tag(nil as String?)
                    if current {
                        ForEach(enterprise.assets) { asset in
                            Text(EnterpriseCoordinator.assetLabel(asset)).tag(Optional(asset.id))
                        }
                    }
                }
                EnterpriseCostTripPicker(trip: trip, selected: $linkedTripId)
                CardPicker(String(localized: "android.enterprise_fuelings_product"), selection: $form.product) {
                    Text(String(localized: "enterprise.fueling.select_product")).tag(nil as EnterpriseFuelingProduct?)
                    ForEach(EnterpriseFuelingProduct.allCases, id: \.rawValue) { product in
                        Text(product.fieldTitle).tag(Optional(product))
                    }
                }
                if let product = form.product {
                    let unit = product.fieldUnit
                    decimal(String(localized: "android.enterprise_fuelings_quantity", defaultValue: "Quantity (\(unit))"),
                            text: $form.quantity)
                    decimal(String(localized: "android.enterprise_fuelings_unit_price", defaultValue: "Unit price (R$ per \(unit), optional)"),
                            text: $form.unitPrice)
                }
                decimal(String(localized: "android.enterprise_fuelings_paid"), text: $form.paid)
                decimal(String(localized: "android.enterprise_fuelings_discount"), text: $form.discount)
                CardPicker(String(localized: "android.enterprise_fuelings_fill"), selection: $form.fill) {
                    ForEach(EnterpriseFuelingFill.allCases, id: \.rawValue) { fill in
                        Text(fill.fieldTitle).tag(fill)
                    }
                }
                if form.hasArithmeticWarning {
                    Text(String(localized: "android.enterprise_fuelings_warning_arithmetic"))
                        .font(.bodySmall).foregroundStyle(.secondary)
                }
            }
            PageSection {
                CardPicker(String(localized: "android.enterprise_fuelings_payer"), selection: $form.payer) {
                    Text(String(localized: "android.enterprise_fuelings_payer_company")).tag(EnterpriseExpensePayer.company)
                    Text(String(localized: "android.enterprise_fuelings_payer_employee")).tag(EnterpriseExpensePayer.employee)
                }
                CardPicker(String(localized: "android.enterprise_fuelings_payment"), selection: $form.payment) {
                    ForEach(EnterpriseFuelingPayment.allCases, id: \.rawValue) { payment in
                        Text(payment.fieldTitle).tag(payment)
                    }
                }
                TextField(String(localized: "android.enterprise_fuelings_place"), text: $form.place)
            }
            if let asset {
                PageSection(String(localized: "android.enterprise_fuelings_reading")) {
                    if asset.meters.isEmpty {
                        Text(String(localized: "android.enterprise_fuelings_no_meter")).foregroundStyle(.secondary)
                    } else {
                        Toggle(String(localized: "android.enterprise_fuelings_reading_absent"), isOn: $withoutReading)
                    }
                    if withoutReading || asset.meters.isEmpty {
                        TextField(String(localized: "android.enterprise_fuelings_absence_reason"), text: $reason)
                    } else {
                        CardPicker(String(localized: "android.enterprise_fuelings_reading"), selection: $meterId) {
                            Text(String(localized: "enterprise.fueling.select_meter")).tag(nil as String?)
                            ForEach(asset.meters) { meter in
                                Text(meter.fieldTitle).tag(Optional(meter.id))
                            }
                        }
                        if let meter {
                            decimal(meter.fieldTitle, text: $meterText)
                            if let warning = readingWarning {
                                Text(warning.fieldTitle).font(.bodySmall).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
            PageSection(String(localized: "android.enterprise_fuelings_receipt_optional")) {
                EnterpriseCostPhotoInput(bytes: $receipt, preparing: $preparing) { current }
            }
            PageSection {
                Button(String(localized: "android.enterprise_fuelings_save"), action: save)
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(!current || assetId == nil || form.product == nil || preparing || staleTrip)
                if let errorText { Text(errorText).font(.bodySmall).foregroundStyle(.secondary) }
            }
        }
        .pageTitle(String(localized: "android.enterprise_fuelings_form_title"))
        .onChange(of: assetId) { _, _ in
            linkedTripId = nil
            meterId = asset?.meters.first?.id
            meterText = ""
            withoutReading = false
            reason = ""
        }
        .onChange(of: current) { _, stillCurrent in
            if !stillCurrent {
                receipt = nil
                dismiss()
            }
        }
    }

    private var readingEvidence: EnterpriseMeterEvidence? {
        if withoutReading || asset?.meters.isEmpty == true {
            return .missing(reason: reason.trimmingCharacters(in: .whitespacesAndNewlines))
        }
        guard let meter else { return nil }
        let value: Int64?
        switch meter.kind {
        case .odometer: value = EnterpriseValues.parseKilometres(meterText)
        case .hourMeter: value = EnterpriseValues.parseHours(meterText)
        }
        guard let value else { return nil }
        return .reading(meterId: meter.id, segmentId: meter.segmentId, kind: meter.kind,
                        readingId: EnterpriseValues.newId(), value: value, modulus: meter.modulus)
    }

    private var readingWarning: EnterpriseFuelingReadingWarning? {
        guard let currentReading = readingEvidence, let meter, let assetId else { return nil }
        let now = Int64(Date().timeIntervalSince1970 * 1_000)
        let past = (enterprise.snapshot?.queue ?? []).reversed()
        for item in past where item.kind == .fueling {
            guard let fact = EnterpriseFuelingOperations.fact(item.operation, partition: partition), fact.assetId == assetId,
                  case .reading(let id, let segment, let kind, _, _, _) = fact.reading,
                  id == meter.id, segment == meter.segmentId, kind == meter.kind else { continue }
            guard item.createdAtMillis < now else { return nil }
            return EnterpriseFuelingReadingWarning.compare(
                current: currentReading, previous: fact.reading, elapsedMillis: now - item.createdAtMillis
            )
        }
        return nil
    }

    private func decimal(_ title: String, text: Binding<String>) -> some View {
        TextField(title, text: text)
            #if os(iOS)
            .keyboardType(.decimalPad)
            #endif
    }

    private func save() {
        guard let assetId, let readingEvidence else {
            errorText = String(localized: "android.enterprise_fuelings_capture_invalid")
            return
        }
        switch enterprise.submitFueling(partition: partition, membershipId: membershipId, assetId: assetId,
                                        form: form, evidence: readingEvidence, receipt: receipt, linkedTripId: linkedTripId) {
        case .success:
            receipt = nil
            dismiss()
        case .failure(let failure):
            errorText = failure.message
        }
    }
}

@MainActor
private struct EnterpriseFuelingDetail: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let partition: EnterprisePartition
    let membershipId: String
    let operationId: String

    @Environment(\.scenePhase) private var phase
    @State private var lookup: EnterpriseFuelingReviewBinding?
    @State private var decision: EnterpriseFuelingAuthorReview?
    @State private var reviewRequest: Task<Void, Never>?
    @State private var reviewFailed = false
    @State private var receipt: Data?
    @State private var preparing = false
    @State private var notice: String?

    var body: some View {
        let writable = enterprise.active?.partition == partition && enterprise.active?.summary.membershipId == membershipId
        let snapshot = writable && enterprise.snapshot?.partition == partition && enterprise.snapshot?.membershipId == membershipId
            ? enterprise.snapshot : nil
        let entry = snapshot?.queue.first { $0.id == operationId && $0.kind == .fueling }
        let current = entry?.status == .accepted ? enterprise.fuelingReviewBinding(operationId) : nil
        CardPage {
            if let entry, let fact = EnterpriseFuelingOperations.fact(entry.operation, partition: partition) {
                PageSection {
                    LabeledContent(String(localized: "android.enterprise_fuelings_product"), value: fact.product.fieldTitle)
                    LabeledContent(String(localized: "android.enterprise_fuelings_fill"), value: fact.fill.fieldTitle)
                    Text(fact.fieldQuantity)
                    LabeledContent(String(localized: "android.enterprise_fuelings_paid"), value: AbastevoTheme.formatCentavos(fact.paidCentavos))
                    if let discount = fact.discountCentavos {
                        LabeledContent(String(localized: "android.enterprise_fuelings_discount"), value: AbastevoTheme.formatCentavos(discount))
                    }
                    if let price = fact.unitPriceMilli {
                        let value = LedgerUnits.formatScaled(price, fractionDigits: 3, locale: .current)
                        let unit = fact.product.fieldUnit
                        Text(String(localized: "android.enterprise_fuelings_price_value", defaultValue: "Unit price: R$ \(value) per \(unit)"))
                    }
                    if let place = fact.placeName {
                        Text(String(localized: "android.enterprise_fuelings_place_value", defaultValue: "Place: \(place)"))
                    }
                    Text(EnterpriseCoordinator.statusLabel(entry))
                    if fact.linkedTripId != nil && !entry.holdsOrphanCost {
                        Text(String(localized: "android.enterprise_cost_trip_requested")).font(.bodySmall)
                    }
                }
                reviewSection(entry.status, current: current)
                PageSection(String(localized: "android.enterprise_fuelings_receipt_title")) {
                    ForEach(snapshot?.attachments.filter { entry.ownsFuelingReceipt($0) } ?? []) {
                        Text(EnterpriseCoordinator.attachmentLabel($0, orphan: entry.holdsOrphanCost))
                    }
                    if let snapshot, !snapshot.locked, entry.canSendFueling(attachments: snapshot.attachments) {
                        Button(String(localized: "android.enterprise_fuelings_send_now")) {
                            do {
                                try enterprise.sendCostNow(entry, partition: partition, membershipId: membershipId)
                                notice = nil
                            } catch {
                                notice = String(localized: "android.enterprise_fuelings_unavailable")
                            }
                        }
                        .buttonStyle(.abastevoWideOutlined)
                        .disabled(enterprise.isOfflineProbe() || enterprise.isDelivering || reviewRequest != nil || phase != .active)
                        .accessibilityIdentifier("enterprise-fueling-send")
                    }
                    if snapshot?.locked == false, entry.status != .rejected {
                        EnterpriseCostPhotoInput(bytes: $receipt, preparing: $preparing) { writable }
                        if let receipt, !preparing {
                            Button(String(localized: "android.enterprise_fuelings_add_receipt")) {
                                switch enterprise.attachCostReceipt(receipt, kind: .fueling, operationId: operationId,
                                                                        partition: partition, membershipId: membershipId) {
                                case .success:
                                    self.receipt = nil
                                    notice = String(localized: "android.enterprise_receipts_label_saved")
                                case .failure(let failure):
                                    notice = failure.message
                                }
                            }
                        }
                    }
                    if let notice { Text(notice).font(.bodySmall).foregroundStyle(.secondary) }
                }
            } else {
                Text(String(localized: "android.enterprise_fuelings_unavailable")).foregroundStyle(.secondary)
            }
        }
        .pageTitle(String(localized: "android.enterprise_fuelings_open"))
        .onDisappear { clearReview() }
        .onChange(of: phase) { _, value in
            if value != .active { clearReview() }
        }
        .onChange(of: current) { _, value in
            if lookup != value { clearReview() }
        }
        .onChange(of: writable) { _, value in
            if !value { receipt = nil }
        }
    }

    @ViewBuilder
    private func reviewSection(_ status: EnterpriseQueueStatus, current: EnterpriseFuelingReviewBinding?) -> some View {
        let visible = current != nil && current == lookup && phase == .active && reviewRequest == nil && !reviewFailed ? decision : nil
        PageSection {
            Text(reviewLabel(status, state: visible?.state))
                .font(.titleMedium)
                .accessibilityIdentifier("enterprise-fueling-review")
            if let visible, let time = EnterpriseValues.parseInstantMillis(visible.recordedAt) {
                Text(String(format: String(localized: "android.enterprise_trips_review_recorded"),
                            locale: Locale.current, visible.revision, EnterpriseLabels.dateTime(millis: time)))
                    .font(.bodyMedium).foregroundStyle(.secondary)
                    .accessibilityIdentifier("enterprise-fueling-review-version")
                if !visible.reason.isEmpty {
                    Text(verbatim: String(format: String(localized: "android.enterprise_fuelings_reason"),
                                          locale: Locale.current, visible.reason))
                        .privacySensitive()
                        .accessibilityIdentifier("enterprise-fueling-review-reason")
                }
            }
            if status == .accepted {
                if current == nil || (lookup == current && reviewFailed) {
                    Text(String(localized: "android.enterprise_trips_review_unavailable")).foregroundStyle(.secondary)
                } else if enterprise.isOfflineProbe() {
                    Text(String(localized: "android.enterprise_trips_review_not_received")).foregroundStyle(.secondary)
                }
                if let current {
                    if reviewRequest != nil {
                        ProgressView(String(localized: "android.enterprise_trips_review_refresh"))
                    } else {
                        Button {
                            checkReview(current)
                        } label: {
                            Text(String(localized: "android.enterprise_trips_review_refresh"))
                                .frame(maxWidth: .infinity, minHeight: 44)
                        }
                        .buttonStyle(.abastevoWideFilled)
                        .disabled(enterprise.isOfflineProbe() || phase != .active)
                        .accessibilityIdentifier("enterprise-fueling-review-refresh")
                    }
                }
            }
        }
        .privacySensitive()
    }

    private func reviewLabel(_ status: EnterpriseQueueStatus, state: EnterpriseFuelingAuthorReview.State?) -> String {
        switch status {
        case .pending, .exhausted: return String(localized: "android.enterprise_fuelings_review_not_sent")
        case .inReview: return String(localized: "android.enterprise_fuelings_review_needs")
        case .rejected: return String(localized: "android.enterprise_fuelings_review_refused")
        case .accepted:
            switch state {
            case .none, .submitted: return String(localized: "android.enterprise_fuelings_review_awaiting")
            case .inReview: return String(localized: "android.enterprise_trips_review_checking")
            case .approved: return String(localized: "android.enterprise_fuelings_review_approved")
            case .returned: return String(localized: "android.enterprise_fuelings_review_returned")
            case .rejected: return String(localized: "android.enterprise_fuelings_review_rejected")
            case .cancelled: return String(localized: "android.enterprise_fuelings_review_cancelled")
            }
        }
    }

    private func checkReview(_ binding: EnterpriseFuelingReviewBinding) {
        guard reviewRequest == nil, phase == .active, binding.operationId == operationId,
              binding.partition == partition, binding.enrollment.membershipId == membershipId,
              enterprise.fuelingReviewBinding(operationId) == binding, !enterprise.isOfflineProbe() else { return }
        if lookup != binding { decision = nil }
        lookup = binding
        reviewFailed = false
        reviewRequest = Task { @MainActor in
            defer { if !Task.isCancelled { reviewRequest = nil } }
            do {
                let answer = try await enterprise.checkFuelingReview(binding)
                try Task.checkCancellation()
                guard lookup == binding, phase == .active, enterprise.fuelingReviewBinding(operationId) == binding,
                      answer.canReplace(decision) else { throw EnterpriseAccessError.stale }
                decision = answer
            } catch {
                guard !Task.isCancelled, lookup == binding else { return }
                // Hide the last decision but retain its revision guard until this binding ends.
                reviewFailed = true
            }
        }
    }

    private func clearReview() {
        reviewRequest?.cancel()
        reviewRequest = nil
        lookup = nil
        decision = nil
        reviewFailed = false
    }
}

@MainActor
struct EnterpriseCostPhotoInput: View {
    @Binding var bytes: Data?
    @Binding var preparing: Bool
    let isCurrent: () -> Bool

    @State private var item: PhotosPickerItem?
    @State private var showCamera = false
    @State private var errorText: String?
    @State private var request: Task<Void, Never>?

    var body: some View {
        Group {
            if preparing {
                ProgressView(String(localized: "enterprise.receipt.preparing"))
            } else if let bytes {
                let size = ByteCountFormatStyle(style: .file).format(Int64(bytes.count))
                #if canImport(UIKit)
                if let image = UIImage(data: bytes) {
                    Image(uiImage: image)
                        .resizable()
                        .scaledToFit()
                        .frame(maxHeight: 180)
                        .privacySensitive()
                        .accessibilityHidden(true)
                }
                #endif
                Text(String(localized: "enterprise.receipt.ready", defaultValue: "Photo ready (\(size)). Location and metadata removed."))
                    .font(.bodySmall).foregroundStyle(.secondary)
                Button(String(localized: "android.vehicle_remove_photo"), role: .destructive) { self.bytes = nil }
            } else {
                PhotosPicker(selection: $item, matching: .images) {
                    Label(String(localized: "enterprise.receipt.choose_photo"), systemImage: "photo")
                }
                #if canImport(UIKit)
                Button { showCamera = true } label: {
                    Label(String(localized: "enterprise.receipt.take_photo"), systemImage: "camera")
                }
                #endif
            }
            if let errorText { Text(errorText).font(.bodySmall).foregroundStyle(.secondary) }
        }
        .onChange(of: item) { _, selection in
            guard let selection else { return }
            begin { try? await selection.loadTransferable(type: Data.self) }
            item = nil
        }
        #if canImport(UIKit)
        .sheet(isPresented: $showCamera) {
            IosCameraCaptureView { data in begin { data } }
        }
        #endif
        .onDisappear {
            request?.cancel()
            preparing = false
        }
    }

    private func begin(_ load: @escaping () async -> Data?) {
        request?.cancel()
        preparing = true
        errorText = nil
        request = Task {
            guard let raw = await load() else {
                if !Task.isCancelled, isCurrent() {
                    errorText = String(localized: "enterprise.receipt.read_failed")
                    preparing = false
                }
                return
            }
            let encoded = await EnterpriseReceiptEncoder.prepare(raw)
            guard !Task.isCancelled, isCurrent() else { return }
            preparing = false
            if let encoded {
                bytes = encoded
            } else {
                errorText = String(localized: "enterprise.receipt.prepare_failed")
            }
        }
    }
}

private extension EnterpriseFuelingFact {
    var fieldQuantity: String {
        let value = LedgerUnits.formatScaled(quantityMilli, fractionDigits: 3, locale: .current)
        let unit = product.fieldUnit
        return String(localized: "android.enterprise_fuelings_quantity_value", defaultValue: "\(value) \(unit)")
    }
}

private extension EnterpriseReferenceMeter {
    var fieldTitle: String {
        switch kind {
        case .odometer: return String(localized: "android.enterprise_fuelings_meter_odometer")
        case .hourMeter: return String(localized: "android.enterprise_fuelings_meter_hours")
        }
    }
}

private extension EnterpriseFuelingReadingWarning {
    var fieldTitle: String {
        switch self {
        case .belowPrevious: return String(localized: "android.enterprise_fuelings_warning_below")
        case .unusualRate: return String(localized: "android.enterprise_fuelings_warning_rate")
        }
    }
}

private extension EnterpriseFuelingProduct {
    var fieldTitle: String {
        switch self {
        case .ethanol: return String(localized: "android.enterprise_fuelings_product_ethanol")
        case .gasolineRegular: return String(localized: "android.enterprise_fuelings_product_gasoline_regular")
        case .gasolineAdditived: return String(localized: "android.enterprise_fuelings_product_gasoline_additived")
        case .gasolinePremiumGrade: return String(localized: "android.enterprise_fuelings_product_gasoline_premium")
        case .dieselS10: return String(localized: "android.enterprise_fuelings_product_diesel_s10")
        case .dieselS500: return String(localized: "android.enterprise_fuelings_product_diesel_s500")
        case .cng: return String(localized: "android.enterprise_fuelings_product_cng")
        case .electricity: return String(localized: "android.enterprise_fuelings_product_electricity")
        case .arla: return String(localized: "android.enterprise_fuelings_product_arla")
        }
    }

    var fieldUnit: String {
        switch self {
        case .cng: return String(localized: "android.enterprise_fuelings_unit_m3")
        case .electricity: return String(localized: "android.enterprise_fuelings_unit_kwh")
        default: return String(localized: "android.enterprise_fuelings_unit_l")
        }
    }
}

private extension EnterpriseFuelingFill {
    var fieldTitle: String {
        switch self {
        case .full: return String(localized: "android.enterprise_fuelings_fill_full")
        case .partial: return String(localized: "android.enterprise_fuelings_fill_partial")
        case .unknown: return String(localized: "android.enterprise_fuelings_fill_unknown")
        }
    }
}

private extension EnterpriseFuelingPayment {
    var fieldTitle: String {
        switch self {
        case .cash: return String(localized: "android.enterprise_fuelings_payment_cash")
        case .pix: return String(localized: "android.enterprise_fuelings_payment_pix")
        case .debitCard: return String(localized: "android.enterprise_fuelings_payment_debit")
        case .creditCard: return String(localized: "android.enterprise_fuelings_payment_credit")
        case .fuelCard: return String(localized: "android.enterprise_fuelings_payment_fuel_card")
        case .supplierAccount: return String(localized: "android.enterprise_fuelings_payment_supplier")
        case .agreementVoucher: return String(localized: "enterprise.fueling.payment_agreement")
        case .internalStock: return String(localized: "enterprise.fueling.payment_stock")
        case .other: return String(localized: "android.enterprise_fuelings_payment_other")
        }
    }
}
