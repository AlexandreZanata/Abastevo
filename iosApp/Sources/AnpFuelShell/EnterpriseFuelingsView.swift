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
    @State private var saved: EnterpriseSavedNotice?

    var body: some View {
        EnterpriseStepScroll(step: saved) {
            CardPage {
                if let held = enterprise.heldSnapshot(partition, membershipId: membershipId), let active = enterprise.active {
                    EnterpriseCompanyHeader(summary: active.summary)
                    EnterpriseFuelingNotices(enterprise: enterprise, saved: saved?.text)
                    list(held)
                } else {
                    EnterpriseRetryCard(message: String(localized: "android.enterprise_fuelings_unavailable"),
                                        retryTitle: String(localized: "android.enterprise_fuelings_retry")) { enterprise.reopen() }
                }
            }
        }
        .pageTitle(String(localized: "android.enterprise_fuelings_title"))
    }

    @ViewBuilder
    private func list(_ held: EnterprisePartitionSnapshot) -> some View {
        if enterprise.offersNewWork {
            NavigationLink(String(localized: "android.enterprise_fuelings_new")) {
                EnterpriseFuelingCapture(enterprise: enterprise, partition: partition, membershipId: membershipId) { saved = $0 }
            }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("enterprise-fueling-new")
        }
        let rows = held.queue.reversed().filter { $0.kind == .fueling }
        if rows.isEmpty {
            FormCard { Text(String(localized: "android.enterprise_fuelings_empty")) }
        }
        ForEach(rows) { row in
            if let fact = EnterpriseFuelingOperations.fact(row.operation, partition: partition) {
                card(row, fact: fact, in: held)
            } else {
                Text(String(localized: "android.enterprise_fuelings_unavailable"))
            }
        }
    }

    private func card(_ row: EnterpriseQueueItem, fact: EnterpriseFuelingFact, in held: EnterprisePartitionSnapshot) -> some View {
        let changes = held.fuelingChanges(fact)
        return FormCard(spacing: 8) {
            Text(fact.product.fieldTitle).font(.titleMedium)
            Text(EnterpriseLabels.dateTime(millis: row.createdAtMillis))
            Text(fact.product.amounts(quantityMilli: changes.quantityMilli, paidCentavos: changes.paidCentavos))
            EnterpriseSyncLines(item: row)
            if changes.isCancelled {
                Text(String(localized: "android.enterprise_fuelings_review_cancelled"))
            } else if let change = changes.rows.first, !change.isAccepted {
                Text(change.fieldTitle).font(.titleSmall)
                EnterpriseSyncLines(item: change.item)
            }
            EnterprisePhotoRows(photos: held.attachments.filter { row.ownsFuelingReceipt($0) }, orphan: row.holdsOrphanCost)
            NavigationLink(String(localized: "android.enterprise_fuelings_open")) {
                EnterpriseFuelingDetail(enterprise: enterprise, partition: partition, membershipId: membershipId, operationId: row.id)
            }
        }
    }
}

/// What the data of this company is, the lost connection and the last saved step.
struct EnterpriseFuelingNotices: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let saved: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let mode = enterprise.active?.summary.dataMode {
                EnterpriseModeNotice(mode: mode, synthetic: String(localized: "android.enterprise_fuelings_synthetic_notice"))
            }
            if enterprise.isOffline { EnterpriseLiveText(String(localized: "android.enterprise_fuelings_send_offline")) }
            if enterprise.report.delivery != nil {
                EnterpriseLiveText(String(localized: "android.enterprise_fuelings_send_failed"))
            } else if let saved {
                EnterpriseLiveText(saved).accessibilityIdentifier("enterprise-fueling-saved")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .id(EnterpriseStepTop.id)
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
        FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_agreement_card_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            if !available {
                Text(String(localized: "enterprise.fueling.authorization_after_start"))
            } else if let state {
                if let notice = state.field?.authorization {
                    TimelineView(.periodic(from: .now, by: 60)) { context in
                        EnterpriseAuthorizationNoticeView(notice: notice, nowEpochSeconds: Int64(context.date.timeIntervalSince1970))
                    }
                } else {
                    Text(String(localized: "enterprise.fueling.authorization_none"))
                }
            }
            if enterprise.isRefreshingTripField {
                ProgressView(String(localized: "enterprise.fueling.authorization_loading"))
            }
            if let error = enterprise.tripFieldError {
                EnterpriseLiveText(error).enterpriseError()
            }
            if available {
                Button(String(localized: "enterprise.fueling.authorization_refresh")) {
                    enterprise.refreshTripField(tripId: tripId, force: true)
                }
                .disabled(!enterprise.canRefreshTripField)
            }
            Text(String(localized: "enterprise.fueling.redemption_at_station")).font(.bodySmall)
            Text(String(localized: "android.enterprise_agreement_announced_source")).font(.bodySmall)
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
        VStack(alignment: .leading, spacing: 8) {
            Text(FuelProduct.fromWireCode(notice.product)?.localizedName ?? notice.product).font(.titleSmall)
            if notice.state(at: nowEpochSeconds) == .issued {
                Text(limits)
                Text(validUntil)
            } else {
                Text(stateText)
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
    let onSaved: (EnterpriseSavedNotice) -> Void

    @State private var form = EnterpriseFuelingFormInput()
    @State private var assetId: String?
    @State private var warningAccepted = false
    @State private var linkedTripId: String?
    @State private var meterId: String?
    @State private var meterText = ""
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

    /// The products of the vehicle's tanks, or every product when the company lists none.
    private func products(_ asset: EnterpriseReferenceAsset) -> [EnterpriseFuelingProduct] {
        let listed = asset.products.compactMap(EnterpriseFuelingProduct.init(rawValue:))
        return listed.isEmpty ? EnterpriseFuelingProduct.allCases : listed
    }

    private func isBlank(_ text: String) -> Bool { text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    var body: some View {
        CardPage {
            if let asset {
                fields(asset)
            } else if current {
                EnterpriseAssetPicker(enterprise: enterprise, accepts: { $0.kind != "IMPLEMENT" }, onChoose: choose)
            }
        }
        .pageTitle(String(localized: "android.enterprise_fuelings_title"))
        .onChange(of: current) { _, stillCurrent in
            if !stillCurrent {
                receipt = nil
                dismiss()
            }
        }
    }

    private func choose(_ id: String, warning: Bool) {
        assetId = id
        warningAccepted = warning
        linkedTripId = nil
        form = EnterpriseFuelingFormInput()
        form.fill = .full
        form.payment = .fuelCard
        let chosen = enterprise.findAsset(id)
        form.product = chosen.flatMap { products($0).first }
        meterId = chosen?.meters.first?.id
        meterText = ""
        reason = ""
        errorText = nil
    }

    private func fields(_ asset: EnterpriseReferenceAsset) -> some View {
        let trips = enterprise.costTrips(assetId: asset.id, partition: partition, membershipId: membershipId)
        let staleTrip = linkedTripId.map { id in !trips.contains { $0.id == id } } ?? false
        return FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_fuelings_form_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            EnterpriseChosenAsset(asset: asset, warningAccepted: warningAccepted) { assetId = nil }
            EnterpriseCostTripPicker(trips: trips, selected: $linkedTripId)
            Text(String(localized: "android.enterprise_fuelings_product")).font(.titleSmall)
            ForEach(products(asset), id: \.rawValue) { product in
                ChoiceRow(title: product.fieldTitle, selected: form.product == product) { form.product = product }
            }
            amounts
            choices
            reading(asset)
            FormField(String(localized: "android.enterprise_fuelings_place"), text: $form.place)
            if form.hasArithmeticWarning {
                Text(String(localized: "android.enterprise_fuelings_warning_arithmetic"))
            }
            if let warning = readingWarning { Text(warning.fieldTitle) }
            if enterprise.allowsCompanyPhotos {
                Text(String(localized: "android.enterprise_fuelings_receipt_optional")).font(.titleSmall)
                EnterpriseCostPhotoInput(bytes: $receipt, preparing: $preparing) { current }
            }
            if let errorText { Text(errorText).enterpriseError() }
            Button(String(localized: "android.enterprise_fuelings_save"), action: save)
                .buttonStyle(.abastevoWideFilled)
                .disabled(!current || preparing || staleTrip || isBlank(form.quantity) || isBlank(form.paid)
                          || isBlank(meterId == nil ? reason : meterText))
                .accessibilityIdentifier("enterprise-fueling-save")
            Button(String(localized: "android.enterprise_fuelings_cancel")) { dismiss() }
                .buttonStyle(.abastevoWideText)
        }
    }

    @ViewBuilder
    private var amounts: some View {
        let unit = (form.product ?? .gasolineRegular).fieldUnit
        decimal(String(localized: "android.enterprise_fuelings_quantity", defaultValue: "Quantity (\(unit))"), text: $form.quantity)
        decimal(String(localized: "android.enterprise_fuelings_paid"), text: $form.paid)
        decimal(String(localized: "android.enterprise_fuelings_unit_price", defaultValue: "Unit price (R$ per \(unit), optional)"),
                text: $form.unitPrice)
        decimal(String(localized: "android.enterprise_fuelings_discount"), text: $form.discount)
    }

    @ViewBuilder
    private var choices: some View {
        Text(String(localized: "android.enterprise_fuelings_fill")).font(.titleSmall)
        ForEach(EnterpriseFuelingFill.allCases, id: \.rawValue) { fill in
            ChoiceRow(title: fill.fieldTitle, selected: form.fill == fill) { form.fill = fill }
        }
        Text(String(localized: "android.enterprise_fuelings_payer")).font(.titleSmall)
        ForEach(EnterpriseExpensePayer.allCases, id: \.rawValue) { payer in
            ChoiceRow(title: payer.fuelingTitle, selected: form.payer == payer) { form.payer = payer }
        }
        Text(String(localized: "android.enterprise_fuelings_payment")).font(.titleSmall)
        ForEach(EnterpriseFuelingPayment.offline, id: \.rawValue) { payment in
            ChoiceRow(title: payment.fieldTitle, selected: form.payment == payment) { form.payment = payment }
        }
    }

    @ViewBuilder
    private func reading(_ asset: EnterpriseReferenceAsset) -> some View {
        Text(String(localized: "android.enterprise_fuelings_reading")).font(.titleSmall)
        if asset.meters.isEmpty {
            Text(String(localized: "android.enterprise_fuelings_no_meter"))
        }
        ForEach(asset.meters) { meter in
            ChoiceRow(title: meter.fieldTitle, selected: meterId == meter.id) { meterId = meter.id }
        }
        ChoiceRow(title: String(localized: "android.enterprise_fuelings_reading_absent"), selected: meterId == nil) { meterId = nil }
        if meterId == nil {
            FormField(String(localized: "android.enterprise_fuelings_absence_reason"), text: $reason, axis: .vertical)
        } else {
            decimal(String(localized: "android.enterprise_fuelings_reading"), text: $meterText)
        }
    }

    private var readingEvidence: EnterpriseMeterEvidence? {
        if meterId == nil {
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
        FormField(title, text: text)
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
        case .success(let result):
            let notice: String
            switch result {
            case .saved: notice = String(localized: "android.enterprise_fuelings_saved")
            case .withReceipt: notice = String(localized: "android.enterprise_fuelings_saved_with_receipt")
            case .receiptNotSaved: notice = String(localized: "android.enterprise_fuelings_saved_receipt_not_saved")
            }
            onSaved(EnterpriseSavedNotice(text: notice))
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
    @State private var changing: EnterpriseFuelingChangeRequest?

    var body: some View {
        let writable = enterprise.active?.partition == partition && enterprise.active?.summary.membershipId == membershipId
        let snapshot = writable && enterprise.snapshot?.partition == partition && enterprise.snapshot?.membershipId == membershipId
            ? enterprise.snapshot : nil
        let entry = snapshot?.queue.first { $0.id == operationId && $0.kind == .fueling }
        let current = entry?.status == .accepted ? enterprise.fuelingReviewBinding(operationId) : nil
        EnterpriseStepScroll(step: notice) {
            CardPage {
                if let entry, let fact = EnterpriseFuelingOperations.fact(entry.operation, partition: partition) {
                    let changes = snapshot?.fuelingChanges(fact)
                    let decision = changes?.current(visibleDecision(current))
                    EnterpriseFuelingNotices(enterprise: enterprise, saved: notice)
                    FormCard(spacing: 8) {
                        EnterpriseFuelingFacts(fact: fact, item: entry)
                        reviewLines(entry.status, decision: decision, changes: changes)
                        if let own = changes?.rows.first {
                            EnterpriseOwnFuelingChange(row: own, product: fact.product)
                        }
                        if let decision, let current, let changes, enterprise.offersNewWork {
                            authorActions(decision, binding: current, changes: changes)
                        }
                        reviewRefresh(entry.status, current: current, returned: decision?.state == .returned)
                        receipts(entry, changes: changes, in: snapshot, writable: writable)
                    }
                } else {
                    Text(String(localized: "android.enterprise_fuelings_unavailable"))
                }
            }
        }
        .navigationDestination(item: $changing) { request in
            EnterpriseFuelingChangeView(enterprise: enterprise, request: request) {
                notice = String(localized: "android.enterprise_fuelings_change_saved")
            }
        }
        .pageTitle(String(localized: "android.enterprise_fuelings_title"))
        // The change form covers this page; its return shows the same decision with the driver's change below.
        .onDisappear { if changing == nil { clearReview() } }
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

    /// The company's answer is shown only for the exact account, company and record that asked for it.
    private func visibleDecision(_ current: EnterpriseFuelingReviewBinding?) -> EnterpriseFuelingAuthorReview? {
        current != nil && current == lookup && phase == .active && reviewRequest == nil && !reviewFailed ? decision : nil
    }

    @ViewBuilder
    private func reviewLines(
        _ status: EnterpriseQueueStatus, decision: EnterpriseFuelingAuthorReview?, changes: EnterpriseFuelingChanges?
    ) -> some View {
        Text(changes?.isCancelled == true ? String(localized: "android.enterprise_fuelings_review_cancelled") : reviewLabel(status, state: decision?.state))
            .accessibilityIdentifier("enterprise-fueling-review")
        if let decision, let time = EnterpriseValues.parseInstantMillis(decision.recordedAt) {
            Text(String(format: String(localized: "android.enterprise_trips_review_recorded"),
                        locale: Locale.current, decision.revision, EnterpriseLabels.dateTime(millis: time)))
                .accessibilityIdentifier("enterprise-fueling-review-version")
            if !decision.reason.isEmpty {
                Text(verbatim: String(format: String(localized: "android.enterprise_fuelings_reason"),
                                      locale: Locale.current, decision.reason))
                    .privacySensitive()
                    .accessibilityIdentifier("enterprise-fueling-review-reason")
            }
            // A change on its way already says who acts next, in its own lines below.
            if let changes, !changes.rows.contains(where: { $0.isWaiting }) {
                EnterpriseNextStepLine(step: EnterpriseReviewNextStep.of(
                    decision.state, canCorrect: enterprise.offersNewWork && changes.canCorrect(decision)
                ))
            }
            if decision.revision > 1 {
                let values = decision.values
                Text(String(format: String(localized: "android.enterprise_fuelings_change_company_values"), locale: Locale.current, decision.revision,
                            values.product.amounts(quantityMilli: values.quantityMilli, paidCentavos: values.paidCentavos) + " · " + values.fill.fieldTitle))
                    .accessibilityIdentifier("enterprise-fueling-review-values")
            }
        }
    }

    @ViewBuilder
    private func authorActions(
        _ decision: EnterpriseFuelingAuthorReview, binding: EnterpriseFuelingReviewBinding, changes: EnterpriseFuelingChanges
    ) -> some View {
        if changes.canCorrect(decision) {
            Button(String(localized: "android.enterprise_fuelings_change_correct")) {
                changing = EnterpriseFuelingChangeRequest(binding: binding, decision: decision, isCancellation: false)
            }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("enterprise-fueling-correct")
        }
        if changes.canCancel(decision) {
            Button(String(localized: "android.enterprise_fuelings_change_cancel")) {
                changing = EnterpriseFuelingChangeRequest(binding: binding, decision: decision, isCancellation: true)
            }
            .accessibilityIdentifier("enterprise-fueling-author-cancel")
        }
    }

    @ViewBuilder
    private func reviewRefresh(_ status: EnterpriseQueueStatus, current: EnterpriseFuelingReviewBinding?, returned: Bool) -> some View {
        if status == .accepted {
            if current == nil || (lookup == current && reviewFailed) {
                EnterpriseLiveText(String(localized: "android.enterprise_trips_review_unavailable"))
            }
            if let current {
                if reviewRequest != nil { ProgressView() }
                let refresh = Button(String(localized: "android.enterprise_trips_review_refresh")) { checkReview(current) }
                    .disabled(enterprise.isOffline || phase != .active || reviewRequest != nil)
                    .accessibilityIdentifier("enterprise-fueling-review-refresh")
                // The correction is the main action while one is open.
                if returned { refresh.buttonStyle(.abastevoWideOutlined) } else { refresh.buttonStyle(.abastevoWideFilled) }
            }
        }
    }

    @ViewBuilder
    private func receipts(
        _ entry: EnterpriseQueueItem, changes: EnterpriseFuelingChanges?, in snapshot: EnterprisePartitionSnapshot?, writable: Bool
    ) -> some View {
        let photos = snapshot?.attachments ?? []
        EnterprisePhotoRows(photos: photos.filter { entry.ownsFuelingReceipt($0) }, orphan: entry.holdsOrphanCost)
        if snapshot?.locked == false, entry.status != .rejected, enterprise.allowsCompanyPhotos {
            Text(String(localized: "android.enterprise_fuelings_receipt_title")).font(.titleSmall)
            EnterpriseCostPhotoInput(bytes: $receipt, preparing: $preparing) { writable }
            if let receipt, !preparing {
                Button(String(localized: "android.enterprise_fuelings_add_receipt")) { attach(receipt) }
            }
        }
        let waiting = changes?.rows.filter { $0.isWaiting }.map(\.id) ?? []
        if snapshot?.locked == false, entry.canSendFueling(attachments: photos) || (!waiting.isEmpty && !entry.holdsOrphanCost) {
            Button(String(localized: "android.enterprise_fuelings_send_now")) {
                enterprise.sendRecordsNow([entry.id] + waiting, partition: partition, membershipId: membershipId)
            }
            .disabled(enterprise.isOffline || enterprise.isDelivering || reviewRequest != nil || phase != .active)
            .accessibilityIdentifier("enterprise-fueling-send")
        }
    }

    private func attach(_ photo: Data) {
        switch enterprise.attachCostReceipt(photo, kind: .fueling, operationId: operationId, partition: partition, membershipId: membershipId) {
        case .success:
            receipt = nil
            notice = String(localized: "android.enterprise_receipts_saved")
        case .failure(let failure):
            notice = failure.message
        }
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
              enterprise.fuelingReviewBinding(operationId) == binding, !enterprise.isOffline else { return }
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

extension EnterpriseFuelingProduct {
    /// Quantity and total paid on one line, as Android lists a fueling.
    func amounts(quantityMilli: Int64, paidCentavos: Int64) -> String {
        String(format: String(localized: "android.enterprise_fuelings_quantity_paid"), locale: Locale.current,
               LedgerUnits.formatScaled(quantityMilli, fractionDigits: 3, locale: .current), fieldUnit, EnterpriseLabels.reais(paidCentavos))
    }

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

extension EnterpriseFuelingFill {
    var fieldTitle: String {
        switch self {
        case .full: return String(localized: "android.enterprise_fuelings_fill_full")
        case .partial: return String(localized: "android.enterprise_fuelings_fill_partial")
        case .unknown: return String(localized: "android.enterprise_fuelings_fill_unknown")
        }
    }
}

extension EnterpriseExpensePayer {
    var fuelingTitle: String {
        switch self {
        case .company: return String(localized: "android.enterprise_fuelings_payer_company")
        case .employee: return String(localized: "android.enterprise_fuelings_payer_employee")
        }
    }
}

extension EnterpriseFuelingPayment {
    /// An agreement voucher is online only and internal stock has no mobile flow, so neither is offered (EDR-296).
    static let offline: [EnterpriseFuelingPayment] = [.fuelCard, .creditCard, .debitCard, .pix, .cash, .supplierAccount, .other]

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
