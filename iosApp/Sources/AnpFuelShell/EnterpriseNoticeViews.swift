import AnpFuelCore
import SwiftUI

/// B-BR-EMP-844: the own notices of one company. The app writes each sentence from the kind that the server registered.
/// A notice opens nothing by itself, so the text says where to look.
struct EnterpriseNoticesView: View {
    typealias List = EnterpriseNoticeBoard.List

    @ObservedObject var enterprise: EnterpriseCoordinator
    let company: EnterpriseActiveCompany
    @Environment(\.scenePhase) private var scene
    @StateObject private var connection = EnterpriseConnection()
    @State private var board = EnterpriseNoticeBoard()
    @State private var binding: EnterpriseMemberListBinding?
    @State private var work: Task<Void, Never>?

    private var list: List { board.list }
    private var isReady: Bool { connection.isConnected && !list.isBusy }

    var body: some View {
        CardPage {
            EnterpriseCompanyHeader(summary: enterprise.active?.summary ?? company.summary)
            EnterpriseModeNotice(mode: company.summary.dataMode, synthetic: String(localized: "android.enterprise_expenses_synthetic_notice"))
            Text(String(localized: "android.enterprise_notices_copy"))
            states
            Button(String(localized: "android.enterprise_notices_refresh")) {
                // Without an owner only a new opening can ask again.
                if list.isOpen { ask(board.refresh(unreadOnly: list.filter)) } else { open() }
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(!isReady)
            .accessibilityIdentifier("enterprise-notice-refresh")
            if let page = list.page { rows(page) }
        }
        .pageTitle(String(localized: "android.enterprise_notices_title"))
        .onAppear {
            connection.watch()
            if !list.isOpen { open() }
        }
        .onDisappear { close() }
        .onChange(of: scene) { _, phase in
            if phase == .background { close() } else if phase == .active, !list.isOpen { connection.watch(); open() }
        }
    }

    @ViewBuilder
    private var states: some View {
        if !connection.isConnected {
            EnterpriseLiveText(list.page == nil ? String(localized: "android.enterprise_notices_offline")
                                                : String(localized: "android.enterprise_notices_offline_kept"))
        }
        if let error = list.error { EnterpriseLiveText(message(error)) }
        if list.isBusy { ProgressView().frame(minHeight: 44) }
        if let checked = list.checkedAtMillis {
            Text(String(format: String(localized: "android.enterprise_notices_checked"), locale: Locale.current,
                        EnterpriseLabels.dateTime(millis: checked)))
                .font(.bodySmall)
        }
    }

    private func message(_ error: EnterpriseAccessError) -> String {
        if error == .accessDenied { return String(localized: "android.enterprise_notices_denied") }
        if board.unconfirmed != nil { return String(localized: "android.enterprise_notices_unconfirmed") }
        return list.page == nil ? String(localized: "android.enterprise_notices_failed") : String(localized: "android.enterprise_notices_failed_kept")
    }

    @ViewBuilder
    private func rows(_ page: EnterpriseNoticePage) -> some View {
        EnterpriseCheckRow(title: String(localized: "android.enterprise_notices_unread_only"), isOn: list.filter) { unread in
            ask(board.refresh(unreadOnly: unread))
        }
        .disabled(!isReady)
        if page.items.isEmpty {
            FormCard {
                Text(list.filter ? String(localized: "android.enterprise_notices_empty_unread") : String(localized: "android.enterprise_notices_empty"))
            }
        }
        ForEach(page.items) { notice in
            EnterpriseNoticeCard(notice: notice, isUnconfirmed: board.unconfirmed == notice.id) { mark(notice.id) }
                .disabled(!isReady)
        }
        if page.next != nil {
            Button(String(localized: "android.enterprise_notices_more")) { ask(board.more()) }
                .disabled(!isReady)
        }
    }

    private func open() {
        work?.cancel()
        work = Task {
            let isOnline = await EnterpriseConnection.current()
            guard !Task.isCancelled else { return }
            guard let owner = enterprise.memberListBinding(), owner.partition == company.partition,
                  owner.membershipId == company.summary.membershipId else { return board.withdraw(.stale) }
            binding = owner
            if let request = board.open(online: isOnline) { await load(request, owner) }
        }
    }

    private func ask(_ request: List.Request?) {
        guard let request, let binding else { return }
        work = Task { await load(request, binding) }
    }

    private func load(_ request: List.Request, _ owner: EnterpriseMemberListBinding) async {
        let answer: Result<EnterpriseNoticePage, Error>
        do { answer = .success(try await enterprise.ownNotices(owner, request)) } catch { answer = .failure(error) }
        board.settle(request, answer, nowMillis: EnterpriseLabels.nowMillis())
    }

    private func mark(_ id: String) {
        guard let binding, let mark = board.markRead(id) else { return }
        work = Task {
            let answer: Result<EnterpriseNotice, Error>
            do { answer = .success(try await enterprise.markNoticeRead(binding, mark)) } catch { answer = .failure(error) }
            board.settle(mark, answer)
        }
    }

    private func close() {
        work?.cancel()
        connection.stop()
        board.withdraw()
        binding = nil
    }
}

private struct EnterpriseNoticeCard: View {
    let notice: EnterpriseNotice
    let isUnconfirmed: Bool
    let read: () -> Void

    var body: some View {
        FormCard {
            VStack(alignment: .leading, spacing: 8) {
                Text(EnterpriseNoticeLabels.title(notice.subject)).font(.titleMedium)
                Text(EnterpriseNoticeLabels.sentence(notice.subject))
                Text(EnterpriseLabels.dateTime(millis: notice.createdAtMillis)).font(.bodySmall)
                Text(notice.isUnread ? String(localized: "android.enterprise_notices_state_new") : String(localized: "android.enterprise_notices_state_read"))
                    .font(.labelLarge)
            }
            .accessibilityElement(children: .combine)
            if notice.isUnread {
                Button(action: read) {
                    Text(isUnconfirmed ? String(localized: "android.enterprise_notices_read_again")
                         : String(localized: "android.enterprise_notices_read"))
                        .multilineTextAlignment(.center)
                }
                    .accessibilityIdentifier("enterprise-notice-read")
            }
        }
    }
}

@MainActor
enum EnterpriseNoticeLabels {
    static func title(_ subject: EnterpriseNoticeSubject) -> String {
        switch subject {
        case .closure: return String(localized: "android.enterprise_notices_closure_title")
        case .suspension: return String(localized: "android.enterprise_notices_suspension_title")
        case .invitationLocked: return String(localized: "android.enterprise_notices_invitation_title")
        case .reimbursement: return String(localized: "android.enterprise_notices_reimbursement_title")
        case .advance: return String(localized: "android.enterprise_notices_advance_title")
        case .delegation: return String(localized: "android.enterprise_notices_delegation_title")
        case .decision(_, let isRejected):
            return isRejected ? String(localized: "android.enterprise_notices_rejected_title") : String(localized: "android.enterprise_notices_returned_title")
        case .findings: return String(localized: "android.enterprise_notices_findings_title")
        case .fleet(.tenureEnded, _): return String(localized: "android.enterprise_notices_tenure_title")
        case .fleet(.serviceOverdue, _): return String(localized: "android.enterprise_notices_service_title")
        case .fleet(.readingMissing, _): return String(localized: "android.enterprise_notices_reading_title")
        case .prices: return String(localized: "android.enterprise_notices_prices_title")
        case .other: return String(localized: "android.enterprise_notices_other_title")
        }
    }

    static func sentence(_ subject: EnterpriseNoticeSubject) -> String {
        switch subject {
        case .closure(let day): return fill(String(localized: "android.enterprise_notices_closure"), EnterpriseLabels.day(day))
        case .suspension(let reason, let isEnded):
            return isEnded ? String(localized: "android.enterprise_notices_reactivated")
                           : fill(String(localized: "android.enterprise_notices_suspended"), EnterpriseStatusLabels.reason(reason))
        case .invitationLocked: return String(localized: "android.enterprise_notices_invitation")
        case .reimbursement(let isReversed):
            return isReversed ? String(localized: "android.enterprise_notices_reimbursement_reversed")
                              : String(localized: "android.enterprise_notices_reimbursement_paid")
        case .advance(let change): return advance(change)
        case .delegation(let role, let isEnded):
            return fill(isEnded ? String(localized: "android.enterprise_notices_delegation_ended")
                                : String(localized: "android.enterprise_notices_delegation_given"), EnterpriseCoordinator.roleLabel(role))
        case .decision(let record, let isRejected): return decision(record, isRejected: isRejected)
        case .findings(let count): return fill(String(localized: "android.enterprise_notices_findings"), String(count))
        case .fleet(.tenureEnded, let count): return fill(String(localized: "android.enterprise_notices_tenure"), String(count))
        case .fleet(.serviceOverdue, let count): return fill(String(localized: "android.enterprise_notices_service"), String(count))
        case .fleet(.readingMissing, let count): return fill(String(localized: "android.enterprise_notices_reading"), String(count))
        case .prices(let rose, let day):
            return fill(rose ? String(localized: "android.enterprise_notices_prices_up") : String(localized: "android.enterprise_notices_prices_down"),
                        EnterpriseLabels.day(day))
        case .other: return String(localized: "android.enterprise_notices_other")
        }
    }

    private static func advance(_ change: EnterpriseNoticeSubject.AdvanceChange) -> String {
        switch change {
        case .given: return String(localized: "android.enterprise_notices_advance_given")
        case .settlement: return String(localized: "android.enterprise_notices_advance_settled")
        case .returned: return String(localized: "android.enterprise_notices_advance_returned")
        case .reversal: return String(localized: "android.enterprise_notices_advance_reversed")
        }
    }

    private static func decision(_ record: EnterpriseNoticeSubject.Record, isRejected: Bool) -> String {
        switch record {
        case .fueling:
            return isRejected ? String(localized: "android.enterprise_notices_rejected_fueling") : String(localized: "android.enterprise_notices_returned_fueling")
        case .expense:
            return isRejected ? String(localized: "android.enterprise_notices_rejected_expense") : String(localized: "android.enterprise_notices_returned_expense")
        case .trip:
            return isRejected ? String(localized: "android.enterprise_notices_rejected_trip") : String(localized: "android.enterprise_notices_returned_trip")
        }
    }

    private static func fill(_ format: String, _ value: String) -> String {
        String(format: format, locale: Locale.current, value)
    }
}
