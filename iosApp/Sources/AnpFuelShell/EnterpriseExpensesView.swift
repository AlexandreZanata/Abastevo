import Foundation
import SwiftUI
import AnpFuelCore

private extension EnterpriseCoordinator {
    func expenseSnapshot(_ company: EnterpriseActiveCompany) -> EnterprisePartitionSnapshot? {
        // The company status may change while a page is open; the account, company and device may not.
        guard let active, active.partition == company.partition, active.enrollment == company.enrollment,
              active.summary.membershipId == company.summary.membershipId, active.locked == company.locked,
              company.partition.accountId == accountId, company.partition.origin == origin,
              let snapshot, snapshot.partition == company.partition, snapshot.enrollment == company.enrollment,
              snapshot.membershipId == company.summary.membershipId,
              snapshot.membershipId == company.enrollment.membershipId else { return nil }
        return snapshot
    }
}

@MainActor
struct EnterpriseExpensesView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    @State private var company: EnterpriseActiveCompany

    init(enterprise: EnterpriseCoordinator, company: EnterpriseActiveCompany) {
        self.enterprise = enterprise
        _company = State(initialValue: company)
    }

    var body: some View {
        CardPage {
            if let snapshot = enterprise.expenseSnapshot(company) {
                EnterpriseCompanyHeader(summary: enterprise.active?.summary ?? company.summary)
                EnterpriseExpenseNotices(enterprise: enterprise, saved: nil)
                if enterprise.offersNewWork {
                    NavigationLink(String(localized: "android.enterprise_expenses_new")) {
                        EnterpriseExpenseView(enterprise: enterprise, company: company, operationId: nil)
                    }
                    .buttonStyle(.abastevoWideFilled)
                    .accessibilityIdentifier("enterprise-expense-new")
                }
                let items = snapshot.queue.reversed().filter { $0.kind == .expense }
                if items.isEmpty {
                    FormCard { Text(String(localized: "android.enterprise_expenses_empty")) }
                }
                LongRows {
                    ForEach(items) { item in
                        if let fact = item.expenseFact(partition: company.partition, enrollment: company.enrollment) {
                            FormCard(spacing: 8) {
                                Text(EnterpriseCoordinator.categoryLabel(fact.values.category)).font(.titleMedium)
                                EnterpriseExpenseTime(fact: fact)
                                Text(String(format: String(localized: "android.enterprise_expenses_amounts"), locale: Locale.current,
                                            EnterpriseLabels.reais(fact.values.paid), EnterpriseLabels.reais(fact.values.company)))
                                EnterpriseSyncLines(item: item)
                                EnterprisePhotoRows(photos: snapshot.attachments.filter { item.ownsExpenseReceipt($0) },
                                                    orphan: item.holdsOrphanCost)
                                NavigationLink(String(localized: "android.enterprise_expenses_open")) {
                                    EnterpriseExpenseView(enterprise: enterprise, company: company, operationId: item.id)
                                }
                            }
                            .privacySensitive()
                        } else {
                            Text(String(localized: "android.enterprise_expenses_unavailable"))
                        }
                    }
                }
            } else {
                EnterpriseRetryCard(message: String(localized: "android.enterprise_expenses_unavailable"),
                                    retryTitle: String(localized: "android.enterprise_expenses_retry")) { enterprise.reopen() }
            }
        }
        .pageTitle(String(localized: "android.enterprise_expenses_title"))
    }
}

/// What the data of this company is, the lost connection and the last saved step.
private struct EnterpriseExpenseNotices: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let saved: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let mode = enterprise.active?.summary.dataMode {
                EnterpriseModeNotice(mode: mode, synthetic: String(localized: "android.enterprise_expenses_synthetic_notice"))
            }
            if enterprise.isOffline { EnterpriseLiveText(String(localized: "android.enterprise_expenses_send_offline")) }
            if enterprise.report.delivery != nil {
                EnterpriseLiveText(String(localized: "android.enterprise_expenses_send_failed"))
            } else if let saved {
                EnterpriseLiveText(saved).accessibilityIdentifier("enterprise-expense-saved")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .id(EnterpriseStepTop.id)
    }
}

private struct EnterpriseExpenseDraft {
    var category: String?
    var payer: EnterpriseExpensePayer?
    var paid = ""
    var company = ""

    var hasAmounts: Bool {
        !paid.trimmingCharacters(in: .whitespaces).isEmpty && !company.trimmingCharacters(in: .whitespaces).isEmpty
    }

    init(_ values: EnterpriseExpenseValues? = nil) {
        guard let values else { return }
        category = values.category
        payer = values.payer
        paid = EnterpriseLabels.reais(values.paid)
        company = EnterpriseLabels.reais(values.company)
    }

    var values: EnterpriseExpenseValues? {
        guard let category, let payer else { return nil }
        return EnterpriseExpenseValues.entry(category: category, payer: payer, paid: paid, company: company)
    }
}

@MainActor
private struct EnterpriseExpenseFields: View {
    @Binding var draft: EnterpriseExpenseDraft

    var body: some View {
        Text(String(localized: "android.enterprise_expenses_category")).font(.titleSmall)
        ForEach(["TOLL", "PARKING", "MAINTENANCE", "LEASE", "INSURANCE", "FINE", "OTHER"], id: \.self) { code in
            ChoiceRow(title: EnterpriseCoordinator.categoryLabel(code), selected: draft.category == code) { draft.category = code }
        }
        FormField(String(localized: "android.enterprise_expenses_paid"), text: $draft.paid)
            .keyboardType(.decimalPad)
            .accessibilityIdentifier("enterprise-expense-paid")
        FormField(String(localized: "android.enterprise_expenses_company"), text: $draft.company)
            .keyboardType(.decimalPad)
            .accessibilityIdentifier("enterprise-expense-company")
        Text(String(localized: "android.enterprise_expenses_company_hint")).font(.bodySmall).foregroundStyle(.secondary)
        Text(String(localized: "android.enterprise_expenses_payer")).font(.titleSmall)
        ForEach(EnterpriseExpensePayer.allCases, id: \.rawValue) { payer in
            ChoiceRow(title: Self.title(payer), selected: draft.payer == payer) { draft.payer = payer }
        }
    }

    static func title(_ payer: EnterpriseExpensePayer) -> String {
        switch payer {
        case .company: return String(localized: "android.enterprise_expenses_payer_company")
        case .employee: return String(localized: "android.enterprise_expenses_payer_employee")
        }
    }
}

private struct EnterpriseExpenseTime: View {
    let fact: EnterpriseExpenseFact

    var body: some View {
        if let time = EnterpriseValues.parseInstantMillis(fact.occurredAt) {
            Text(EnterpriseLabels.dateTime(millis: time))
        }
    }
}

@MainActor
private struct EnterpriseExpenseView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let company: EnterpriseActiveCompany
    @State private var operationId: String?
    @State private var assetId: String?
    @State private var warningAccepted = false
    @State private var linkedTripId: String?
    @State private var draft = EnterpriseExpenseDraft()
    @State private var receipt: Data?
    @State private var preparing = false
    @State private var notice: String?
    @Environment(\.dismiss) private var dismiss

    init(enterprise: EnterpriseCoordinator, company: EnterpriseActiveCompany, operationId: String?) {
        self.enterprise = enterprise
        self.company = company
        _operationId = State(initialValue: operationId)
    }

    var body: some View {
        Group {
            if let snapshot = enterprise.expenseSnapshot(company) {
                if let operationId {
                    EnterpriseExpenseDetail(enterprise: enterprise, company: company, operationId: operationId,
                                            receipt: $receipt, notice: $notice)
                } else if !snapshot.locked {
                    form
                } else {
                    Text(String(localized: "enterprise.custody.locked_new"))
                }
            } else {
                Text(String(localized: "android.enterprise_expenses_unavailable"))
            }
        }
        .pageTitle(String(localized: "android.enterprise_expenses_title"))
        .onChange(of: enterprise.active) { _, _ in
            if enterprise.expenseSnapshot(company) == nil {
                draft = EnterpriseExpenseDraft()
                receipt = nil
                notice = nil
                linkedTripId = nil
            }
        }
    }

    private var form: some View {
        CardPage {
            if let asset = assetId.flatMap({ enterprise.findAsset($0) }) {
                fields(asset)
            } else {
                EnterpriseAssetPicker(enterprise: enterprise, accepts: { $0.kind != "IMPLEMENT" }, onChoose: { id, accepted in
                    assetId = id
                    warningAccepted = accepted
                    linkedTripId = nil
                })
            }
        }
        .privacySensitive()
    }

    private func fields(_ asset: EnterpriseReferenceAsset) -> some View {
        let trips = enterprise.costTrips(assetId: asset.id, partition: company.partition, membershipId: company.summary.membershipId)
        let stale = linkedTripId.map { id in !trips.contains { $0.id == id } } ?? false
        return FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_expenses_form_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            EnterpriseChosenAsset(asset: asset, warningAccepted: warningAccepted) { assetId = nil }
            EnterpriseCostTripPicker(trips: trips, selected: $linkedTripId)
            EnterpriseExpenseFields(draft: $draft)
            if enterprise.allowsCompanyPhotos {
                Text(String(localized: "android.enterprise_expenses_receipt_optional")).font(.titleSmall)
                EnterpriseCostPhotoInput(bytes: $receipt, preparing: $preparing) {
                    enterprise.expenseSnapshot(company)?.locked == false
                }
            }
            if let notice { Text(notice).enterpriseError() }
            Button(String(localized: "android.enterprise_expenses_save"), action: save)
                .buttonStyle(.abastevoWideFilled)
                .disabled(preparing || stale || draft.category == nil || draft.payer == nil || !draft.hasAmounts)
                .accessibilityIdentifier("enterprise-expense-save")
            Button(String(localized: "android.enterprise_expenses_cancel")) { dismiss() }
                .buttonStyle(.abastevoWideText)
        }
    }

    private func save() {
        guard operationId == nil, let assetId, !preparing, enterprise.expenseSnapshot(company)?.locked == false else { return }
        guard let values = draft.values else {
            notice = String(localized: "android.enterprise_expenses_capture_invalid")
            return
        }
        switch enterprise.submitExpense(partition: company.partition, membershipId: company.summary.membershipId,
                                        assetId: assetId, values: values, linkedTripId: linkedTripId) {
        case .success(let id):
            operationId = id
            draft = EnterpriseExpenseDraft()
            notice = String(localized: "android.enterprise_expenses_saved")
            if let receipt {
                switch enterprise.attachCostReceipt(receipt, kind: .expense, operationId: id, partition: company.partition,
                                                      membershipId: company.summary.membershipId) {
                case .success:
                    self.receipt = nil
                    notice = String(localized: "android.enterprise_expenses_saved_with_receipt")
                case .failure:
                    notice = String(localized: "android.enterprise_expenses_saved_receipt_not_saved")
                }
            }
        case .failure(let failure):
            notice = failure.message
        }
    }
}

@MainActor
private struct EnterpriseExpenseDetail: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let company: EnterpriseActiveCompany
    let operationId: String
    @Binding var receipt: Data?
    @Binding var notice: String?
    @Environment(\.scenePhase) private var phase
    @State private var preparing = false
    @State private var lookup: EnterpriseExpenseReviewBinding?
    @State private var decision: EnterpriseExpenseAuthorReview?
    @State private var correction = EnterpriseExpenseDraft()
    @State private var pending: EnterpriseExpenseCorrection?
    @State private var request: Task<Void, Never>?
    @State private var error: String?
    @State private var failed = false

    var body: some View {
        let snapshot = enterprise.expenseSnapshot(company)
        let current = snapshot == nil ? nil : enterprise.expenseReviewBinding(operationId)
        let visible = phase == .active && lookup != nil && lookup == current && !failed ? decision : nil
        let correcting = visible?.state == .returned && enterprise.allowsExpenseCorrection
        EnterpriseStepScroll(step: notice) {
            CardPage {
                if let snapshot, let item = snapshot.queue.first(where: { $0.id == operationId && $0.kind == .expense }),
                   let fact = item.expenseFact(partition: company.partition, enrollment: company.enrollment) {
                    EnterpriseExpenseNotices(enterprise: enterprise, saved: notice)
                    FormCard(spacing: 8) {
                        facts(fact, item: item, visible: visible)
                        reviewRefresh(item, current: current, correcting: correcting)
                        receipts(item, snapshot: snapshot)
                        if correcting, let current {
                            correctionFields(current)
                        } else if !snapshot.locked, item.canSendExpense(attachments: snapshot.attachments) {
                            Button(String(localized: "android.enterprise_expenses_send_now")) { send(item) }
                                .disabled(enterprise.isOffline || enterprise.isDelivering)
                                .accessibilityIdentifier("enterprise-expense-send")
                        }
                    }
                } else {
                    Text(String(localized: "android.enterprise_expenses_unavailable"))
                }
            }
        }
        .privacySensitive()
        .onDisappear { clearReview() }
        // A call or Control Center only hides the decision; what the driver typed stays until the app is left.
        .onChange(of: phase) { _, value in if value == .background { clearReview() } }
        .onChange(of: current) { _, value in if lookup != value { clearReview() } }
    }

    @ViewBuilder
    private func facts(_ fact: EnterpriseExpenseFact, item: EnterpriseQueueItem, visible: EnterpriseExpenseAuthorReview?) -> some View {
        let values = visible?.values ?? fact.values
        Text(EnterpriseCoordinator.categoryLabel(values.category)).font(.titleMedium).accessibilityAddTraits(.isHeader)
        EnterpriseExpenseTime(fact: fact)
        if item.requestedCostTrip {
            Text(String(localized: "android.enterprise_cost_trip_requested"))
        }
        EnterpriseSyncLines(item: item)
        Text(label(item.status, state: visible?.state)).accessibilityIdentifier("enterprise-expense-review")
        if let visible {
            Text(String(format: String(localized: "android.enterprise_expenses_review_version"), locale: Locale.current, visible.revision))
            if !visible.reason.isEmpty {
                Text(verbatim: String(format: String(localized: "android.enterprise_expenses_reason"), locale: Locale.current, visible.reason))
                    .privacySensitive()
                    .accessibilityIdentifier("enterprise-expense-review-reason")
            }
            EnterpriseNextStepLine(step: EnterpriseReviewNextStep.of(visible.state, canCorrect: enterprise.allowsExpenseCorrection))
        } else if item.status == .accepted {
            Text(String(localized: "android.enterprise_expenses_review_original")).font(.bodySmall)
        }
        let paid = EnterpriseLabels.reais(values.paid)
        Text(String(localized: "android.enterprise_expenses_paid_value", defaultValue: "Total paid: R$ \(paid)"))
        let share = EnterpriseLabels.reais(values.company)
        Text(String(localized: "android.enterprise_expenses_company_value", defaultValue: "Amount for the company: R$ \(share)"))
        Text(EnterpriseExpenseFields.title(values.payer))
        Text(String(localized: "android.enterprise_expenses_decided_by_company")).font(.bodySmall)
        if let error { Text(error).enterpriseError() }
    }

    @ViewBuilder
    private func reviewRefresh(_ item: EnterpriseQueueItem, current: EnterpriseExpenseReviewBinding?, correcting: Bool) -> some View {
        if item.status == .accepted {
            if let current {
                if request != nil { ProgressView() }
                let refresh = Button(String(localized: "android.enterprise_trips_review_refresh")) { check(current, values: nil) }
                    .disabled(enterprise.isOffline || phase != .active || preparing || request != nil)
                    .accessibilityIdentifier("enterprise-expense-review-refresh")
                // The correction is the main action while one is open.
                if correcting { refresh.buttonStyle(.abastevoWideOutlined) } else { refresh.buttonStyle(.abastevoWideFilled) }
            } else {
                Text(String(localized: "android.enterprise_trips_review_unavailable"))
            }
        }
    }

    @ViewBuilder
    private func receipts(_ item: EnterpriseQueueItem, snapshot: EnterprisePartitionSnapshot) -> some View {
        EnterprisePhotoRows(photos: snapshot.attachments.filter { item.ownsExpenseReceipt($0) }, orphan: item.holdsOrphanCost)
        if !snapshot.locked, item.status != .rejected, enterprise.allowsCompanyPhotos {
            Group {
                Text(String(localized: "android.enterprise_expenses_receipt_title")).font(.titleSmall)
                EnterpriseCostPhotoInput(bytes: $receipt, preparing: $preparing) {
                    enterprise.expenseSnapshot(company)?.locked == false
                }
                if let receipt, !preparing {
                    Button(String(localized: "android.enterprise_expenses_add_receipt")) { attach(receipt) }
                        .accessibilityIdentifier("enterprise-expense-add-receipt")
                }
            }
            .disabled(request != nil || phase != .active)
        }
    }

    @ViewBuilder
    private func correctionFields(_ current: EnterpriseExpenseReviewBinding) -> some View {
        Text(String(localized: "android.enterprise_expenses_review_correct")).font(.titleMedium).accessibilityAddTraits(.isHeader)
        EnterpriseExpenseFields(draft: $correction).disabled(request != nil)
        Button(String(localized: "android.enterprise_trips_review_resubmit")) {
            guard let values = correction.values else {
                error = String(localized: "android.enterprise_expenses_capture_invalid")
                return
            }
            check(current, values: values)
        }
        .buttonStyle(.abastevoWideFilled)
        .disabled(enterprise.isOffline || preparing || request != nil || correction.values == nil)
        .accessibilityIdentifier("enterprise-expense-resubmit")
    }

    private func send(_ item: EnterpriseQueueItem) {
        do {
            try enterprise.sendCostNow(item, partition: company.partition, membershipId: company.summary.membershipId)
            notice = nil
        } catch {
            notice = String(localized: "android.enterprise_expenses_send_failed")
        }
    }

    private func attach(_ photo: Data) {
        switch enterprise.attachCostReceipt(photo, kind: .expense, operationId: operationId, partition: company.partition,
                                            membershipId: company.summary.membershipId) {
        case .success:
            receipt = nil
            notice = String(localized: "android.enterprise_receipts_saved")
        case .failure(let failure):
            notice = failure.message
        }
    }

    private func label(_ status: EnterpriseQueueStatus, state: EnterpriseExpenseAuthorReview.State?) -> String {
        switch status {
        case .pending, .exhausted: return String(localized: "android.enterprise_expenses_review_not_sent")
        case .inReview: return String(localized: "android.enterprise_expenses_review_needs")
        case .rejected: return String(localized: "android.enterprise_expenses_review_refused")
        case .accepted:
            switch state {
            case .none, .submitted: return String(localized: "android.enterprise_expenses_review_awaiting")
            case .inReview: return String(localized: "android.enterprise_trips_review_checking")
            case .returned: return String(localized: "android.enterprise_trips_review_returned")
            case .approved: return String(localized: "android.enterprise_expenses_review_approved")
            case .rejected: return String(localized: "android.enterprise_expenses_review_rejected")
            }
        }
    }

    private func check(_ binding: EnterpriseExpenseReviewBinding, values: EnterpriseExpenseValues?) {
        guard request == nil, phase == .active, !enterprise.isOffline, enterprise.expenseSnapshot(company) != nil,
              binding.operationId == operationId, enterprise.expenseReviewBinding(operationId) == binding else { return }
        if lookup != binding { clearReview() }
        lookup = binding
        let command: EnterpriseExpenseCorrection?
        if let values {
            guard !failed, let decision, enterprise.allowsExpenseCorrection,
                  let prepared = EnterpriseExpenseCorrection.prepare(decision, values: values, retry: pending) else { return }
            pending = prepared
            command = prepared
        } else {
            command = nil
        }
        error = nil
        request = Task { @MainActor in
            defer { if !Task.isCancelled { request = nil } }
            do {
                let result = try await enterprise.checkExpenseReview(binding, previous: decision, correction: command)
                guard !Task.isCancelled, phase != .background, lookup == binding,
                      enterprise.expenseReviewBinding(operationId) == binding else { return }
                if result.decision != decision {
                    pending = nil
                    correction = EnterpriseExpenseDraft(result.decision.state == .returned ? result.decision.values : nil)
                }
                decision = result.decision
                failed = false
                if result.changed { error = String(localized: "android.enterprise_expenses_review_conflict") }
            } catch {
                guard !Task.isCancelled, lookup == binding else { return }
                let failure = EnterpriseCoordinator.accessError(error)
                let uncertain = failure == .offline || failure == .unavailable
                failed = !uncertain || decision?.state != .returned
                if !uncertain {
                    pending = nil
                    decision = nil
                    correction = EnterpriseExpenseDraft()
                }
                self.error = failure == .conflict ? String(localized: "android.enterprise_expenses_review_conflict")
                    : String(localized: "android.enterprise_trips_review_unavailable")
            }
        }
    }

    private func clearReview() {
        request?.cancel()
        request = nil
        lookup = nil
        decision = nil
        pending = nil
        correction = EnterpriseExpenseDraft()
        error = nil
        failed = false
    }
}
