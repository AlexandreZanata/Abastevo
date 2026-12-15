import Foundation
import SwiftUI
import AnpFuelCore

private extension EnterpriseCoordinator {
    func expenseSnapshot(_ company: EnterpriseActiveCompany) -> EnterprisePartitionSnapshot? {
        guard active == company, company.partition.accountId == accountId, company.partition.origin == origin,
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
        List {
            if let snapshot = enterprise.expenseSnapshot(company) {
                Section {
                    Text(String(localized: "android.enterprise_expenses_home_copy"))
                    if !snapshot.locked {
                        NavigationLink {
                            EnterpriseExpenseView(enterprise: enterprise, company: company, operationId: nil)
                        } label: {
                            Label(String(localized: "android.enterprise_expenses_new"), systemImage: "plus.circle.fill")
                                .frame(minHeight: 44)
                        }
                        .accessibilityIdentifier("enterprise-expense-new")
                    }
                } footer: {
                    Text(String(localized: "android.enterprise_expenses_synthetic_notice"))
                }
                let items = snapshot.queue.reversed().filter { $0.kind == .expense }
                if items.isEmpty {
                    Text(String(localized: "android.enterprise_expenses_empty")).foregroundStyle(.secondary)
                }
                ForEach(items) { item in
                    if let fact = item.expenseFact(partition: company.partition, enrollment: company.enrollment) {
                        NavigationLink {
                            EnterpriseExpenseView(enterprise: enterprise, company: company, operationId: item.id)
                        } label: {
                            VStack(alignment: .leading, spacing: 5) {
                                EnterpriseExpenseSummary(fact: fact, values: fact.values)
                                Text(EnterpriseCoordinator.statusLabel(item)).font(.bodySmall)
                                ForEach(snapshot.attachments.filter { item.ownsExpenseReceipt($0) }) { photo in
                                    Text(EnterpriseCoordinator.attachmentLabel(photo, orphan: item.holdsOrphanCost))
                                        .font(.bodySmall).foregroundStyle(.secondary)
                                }
                            }
                        }
                        .privacySensitive()
                    } else {
                        Text(String(localized: "android.enterprise_expenses_unavailable")).foregroundStyle(.secondary)
                    }
                }
            } else {
                Text(String(localized: "android.enterprise_expenses_unavailable")).foregroundStyle(.secondary)
            }
        }
        .pageTitle(String(localized: "android.enterprise_expenses_title"))
    }
}

private extension EnterpriseExpenseValues {
    static func reais(_ cents: Int64) -> String {
        let separator = Locale.current.decimalSeparator == "," ? "," : "."
        let fraction = cents % 100
        return String(cents / 100) + separator + (fraction < 10 ? "0" : "") + String(fraction)
    }
}

private struct EnterpriseExpenseDraft {
    var category: String?
    var payer: EnterpriseExpensePayer?
    var paid = ""
    var company = ""

    init(_ values: EnterpriseExpenseValues? = nil) {
        guard let values else { return }
        category = values.category
        payer = values.payer
        paid = EnterpriseExpenseValues.reais(values.paid)
        company = EnterpriseExpenseValues.reais(values.company)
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
        Picker(String(localized: "android.enterprise_expenses_category"), selection: $draft.category) {
            Text(verbatim: "—").tag(nil as String?)
            ForEach(["TOLL", "PARKING", "MAINTENANCE", "LEASE", "INSURANCE", "FINE", "OTHER"], id: \.self) { code in
                Text(EnterpriseCoordinator.categoryLabel(code)).tag(Optional(code))
            }
        }
        TextField(String(localized: "android.enterprise_expenses_paid"), text: $draft.paid)
            .keyboardType(.decimalPad)
            .accessibilityIdentifier("enterprise-expense-paid")
        TextField(String(localized: "android.enterprise_expenses_company"), text: $draft.company)
            .keyboardType(.decimalPad)
            .accessibilityIdentifier("enterprise-expense-company")
        Text(String(localized: "android.enterprise_expenses_company_hint")).font(.bodySmall).foregroundStyle(.secondary)
        Picker(String(localized: "android.enterprise_expenses_payer"), selection: $draft.payer) {
            Text(verbatim: "—").tag(nil as EnterpriseExpensePayer?)
            Text(String(localized: "android.enterprise_expenses_payer_company")).tag(Optional(EnterpriseExpensePayer.company))
            Text(String(localized: "android.enterprise_expenses_payer_employee")).tag(Optional(EnterpriseExpensePayer.employee))
        }
    }
}

@MainActor
private struct EnterpriseExpenseSummary: View {
    let fact: EnterpriseExpenseFact
    let values: EnterpriseExpenseValues

    var body: some View {
        Text(EnterpriseCoordinator.categoryLabel(values.category)).font(.titleMedium)
        if let time = EnterpriseValues.parseInstantMillis(fact.occurredAt) {
            Text(EnterpriseLabels.dateTime(millis: time)).font(.bodyMedium).foregroundStyle(.secondary)
        }
        Text(String(format: String(localized: "android.enterprise_expenses_amounts"), locale: Locale.current,
                    EnterpriseExpenseValues.reais(values.paid),
                    EnterpriseExpenseValues.reais(values.company)))
    }
}

@MainActor
private struct EnterpriseExpenseView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let company: EnterpriseActiveCompany
    @State private var operationId: String?
    @State private var assetId: String?
    @State private var linkedTripId: String?
    @State private var draft = EnterpriseExpenseDraft()
    @State private var receipt: Data?
    @State private var preparing = false
    @State private var notice: String?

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
        .pageTitle(operationId == nil ? String(localized: "android.enterprise_expenses_form_title")
                         : String(localized: "android.enterprise_expenses_open"))
        .onChange(of: enterprise.active) { _, active in
            if active != company {
                draft = EnterpriseExpenseDraft()
                receipt = nil
                notice = nil
                linkedTripId = nil
            }
        }
    }

    private var form: some View {
        let trip = enterprise.costTrip(assetId: assetId, partition: company.partition, membershipId: company.summary.membershipId)
        let stale = linkedTripId != nil && linkedTripId != trip?.id
        return Form {
            Section {
                Picker(String(localized: "enterprise.assets.asset"), selection: $assetId) {
                    Text(String(localized: "android.enterprise_assets_pick_title")).tag(nil as String?)
                    ForEach(enterprise.assets) { item in
                        Text(EnterpriseCoordinator.assetLabel(item)).tag(Optional(item.id))
                    }
                }
                EnterpriseCostTripPicker(trip: trip, selected: $linkedTripId)
                EnterpriseExpenseFields(draft: $draft)
            }
            Section {
                EnterpriseCostPhotoInput(bytes: $receipt, preparing: $preparing) {
                    enterprise.expenseSnapshot(company)?.locked == false
                }
            } header: {
                Text(String(localized: "android.enterprise_expenses_receipt_optional"))
            } footer: {
                Text(String(localized: "android.enterprise_expenses_synthetic_notice"))
            }
            Section {
                Button(String(localized: "android.enterprise_expenses_save"), action: save)
                    .buttonStyle(.abastevoFilled)
                    .disabled(assetId == nil || preparing || stale)
                if let notice { Text(notice).foregroundStyle(AbastevoTheme.errorRed) }
            }
        }
        .privacySensitive()
        .onChange(of: assetId) { _, _ in linkedTripId = nil }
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
        Form {
            if let snapshot, let item = snapshot.queue.first(where: { $0.id == operationId && $0.kind == .expense }),
               let fact = item.expenseFact(partition: company.partition, enrollment: company.enrollment) {
                Section {
                    if let notice { Text(notice).font(.bodySmall) }
                    EnterpriseExpenseSummary(fact: fact, values: visible?.values ?? fact.values)
                    let payer = visible?.values.payer ?? fact.values.payer
                    Text(payer == .company ? String(localized: "android.enterprise_expenses_payer_company")
                         : String(localized: "android.enterprise_expenses_payer_employee"))
                    if item.requestedCostTrip { Text(String(localized: "android.enterprise_cost_trip_requested")).font(.bodySmall) }
                    Text(EnterpriseCoordinator.statusLabel(item)).font(.bodySmall).foregroundStyle(.secondary)
                }
                reviewSection(item, current: current, visible: visible, correcting: correcting)
                receiptSection(item, snapshot: snapshot, correcting: correcting)
                if correcting, let current {
                    Section(String(localized: "android.enterprise_expenses_review_correct")) {
                        EnterpriseExpenseFields(draft: $correction)
                        Button {
                            guard let values = correction.values else {
                                error = String(localized: "android.enterprise_expenses_capture_invalid")
                                return
                            }
                            check(current, values: values)
                        } label: {
                            Text(String(localized: "android.enterprise_trips_review_resubmit"))
                                .frame(maxWidth: .infinity, minHeight: 44)
                        }
                        .buttonStyle(.abastevoFilled)
                        .disabled(enterprise.isOfflineProbe() || preparing)
                        .accessibilityIdentifier("enterprise-expense-resubmit")
                    }
                    .disabled(request != nil)
                }
                if let error {
                    Section { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
                }
            } else {
                Text(String(localized: "android.enterprise_expenses_unavailable"))
            }
        }
        .privacySensitive()
        .onDisappear { clearReview() }
        .onChange(of: phase) { _, value in if value != .active { clearReview() } }
        .onChange(of: current) { _, value in if lookup != value { clearReview() } }
    }

    @ViewBuilder
    private func reviewSection(
        _ item: EnterpriseQueueItem, current: EnterpriseExpenseReviewBinding?,
        visible: EnterpriseExpenseAuthorReview?, correcting: Bool
    ) -> some View {
        Section {
            Text(label(item.status, state: visible?.state))
                .font(.titleMedium).accessibilityIdentifier("enterprise-expense-review")
            if let visible {
                Text(String(format: String(localized: "android.enterprise_expenses_review_version"),
                            locale: Locale.current, visible.revision))
                if !visible.reason.isEmpty {
                    Text(verbatim: String(format: String(localized: "android.enterprise_expenses_reason"),
                                          locale: Locale.current, visible.reason))
                        .privacySensitive()
                        .accessibilityIdentifier("enterprise-expense-review-reason")
                }
            } else if item.status == .accepted {
                Text(String(localized: "android.enterprise_expenses_review_original")).font(.bodySmall)
            }
            Text(String(localized: "android.enterprise_expenses_decided_by_company")).font(.bodySmall).foregroundStyle(.secondary)
            if item.status == .accepted {
                if let current {
                    if enterprise.isOfflineProbe() {
                        Text(String(localized: "android.enterprise_trips_review_not_received")).foregroundStyle(.secondary)
                    }
                    if request != nil {
                        ProgressView(String(localized: "android.enterprise_trips_review_refresh"))
                    } else {
                        let action = Button {
                            check(current, values: nil)
                        } label: {
                            Text(String(localized: "android.enterprise_trips_review_refresh"))
                                .frame(maxWidth: .infinity, minHeight: 44)
                        }
                        .disabled(enterprise.isOfflineProbe() || phase != .active || preparing)
                        .accessibilityIdentifier("enterprise-expense-review-refresh")
                        if correcting { action.buttonStyle(.abastevoOutlined) } else { action.buttonStyle(.abastevoFilled) }
                    }
                } else {
                    Text(String(localized: "android.enterprise_trips_review_unavailable")).foregroundStyle(.secondary)
                }
            }
        }
    }

    @ViewBuilder
    private func receiptSection(
        _ item: EnterpriseQueueItem, snapshot: EnterprisePartitionSnapshot, correcting: Bool
    ) -> some View {
        Section {
            ForEach(snapshot.attachments.filter { item.ownsExpenseReceipt($0) }) { photo in
                Text(EnterpriseCoordinator.attachmentLabel(photo, orphan: item.holdsOrphanCost))
            }
            if !snapshot.locked, item.status != .rejected {
                EnterpriseCostPhotoInput(bytes: $receipt, preparing: $preparing) {
                    enterprise.expenseSnapshot(company)?.locked == false
                }
                if let receipt, !preparing {
                    Button(String(localized: "android.enterprise_expenses_add_receipt")) {
                        switch enterprise.attachCostReceipt(receipt, kind: .expense, operationId: operationId,
                                                             partition: company.partition, membershipId: company.summary.membershipId) {
                        case .success:
                            self.receipt = nil
                            notice = String(localized: "android.enterprise_receipts_label_saved")
                        case .failure(let failure):
                            notice = failure.message
                        }
                    }
                    .accessibilityIdentifier("enterprise-expense-add-receipt")
                }
                if !correcting, item.canSendExpense(attachments: snapshot.attachments) {
                    Button(String(localized: "android.enterprise_expenses_send_now")) {
                        do {
                            try enterprise.sendCostNow(item, partition: company.partition, membershipId: company.summary.membershipId)
                            notice = nil
                        } catch {
                            notice = String(localized: "android.enterprise_expenses_send_failed")
                        }
                    }
                    .disabled(enterprise.isOfflineProbe() || enterprise.isDelivering)
                    .accessibilityIdentifier("enterprise-expense-send")
                }
            }
        } header: {
            Text(String(localized: "android.enterprise_expenses_receipt_title"))
        } footer: {
            Text(String(localized: "android.enterprise_expenses_synthetic_notice"))
        }
        .disabled(request != nil || phase != .active)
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
        guard request == nil, phase == .active, !enterprise.isOfflineProbe(), enterprise.expenseSnapshot(company) != nil,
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
                guard !Task.isCancelled, phase == .active, lookup == binding,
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
