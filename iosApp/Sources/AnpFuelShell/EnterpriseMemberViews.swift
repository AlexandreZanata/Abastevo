import AnpFuelCore
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

// What the company keeps for this member: own balances and own notices. Both are read when the page opens and are never saved.

/// Android's checkbox row. VoiceOver reads it as a native switch.
struct EnterpriseCheckRow: View {
    @Environment(\.isEnabled) private var isEnabled
    let title: String
    let isOn: Bool
    let change: (Bool) -> Void

    var body: some View {
        Button { change(!isOn) } label: {
            HStack(spacing: 12) {
                AbIcon(isOn ? "check_box" : "check_box_outline_blank")
                Text(title).multilineTextAlignment(.leading).frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .opacity(isEnabled ? 1 : 0.45)
        .accessibilityRepresentation {
            Toggle(title, isOn: Binding(get: { isOn }, set: { change($0) }))
        }
    }
}

/// A sentence that VoiceOver also announces when it appears.
struct EnterpriseLiveText: View {
    let text: String

    init(_ text: String) { self.text = text }

    var body: some View {
        Text(text)
            .onAppear { announce(text) }
            .onChange(of: text) { _, next in announce(next) }
    }

    private func announce(_ words: String) {
        guard UIAccessibility.isVoiceOverRunning else { return }
        UIAccessibility.post(notification: .announcement, argument: words)
    }
}

extension EnterpriseLabels {
    /// A company calendar day, `YYYY-MM-DD`, in the reader's own format.
    static func day(_ value: String) -> String {
        let parser = DateFormatter()
        parser.calendar = Calendar(identifier: .gregorian)
        parser.locale = Locale(identifier: "en_US_POSIX")
        parser.timeZone = TimeZone(secondsFromGMT: 0)
        parser.dateFormat = "yyyy-MM-dd"
        guard let date = parser.date(from: value) else { return value }
        var style = Date.FormatStyle(date: .abbreviated, time: .omitted)
        style.timeZone = TimeZone(secondsFromGMT: 0) ?? .current
        return date.formatted(style)
    }

    /// The whole-list total can pass a signed 64-bit number; it is shown exactly, like every other amount.
    static func reais(total: UInt64) -> String {
        let separator = Locale.current.decimalSeparator == "," ? "," : "."
        let fraction = total % 100
        return String(total / 100) + separator + (fraction < 10 ? "0" : "") + String(fraction)
    }
}

// MARK: - Reimbursements

/// B-BR-EMP-780: what the company still owes the member. Every amount is the server's own answer with the time of the
/// consultation; nothing here is added up or estimated.
struct EnterpriseReimbursementsView: View {
    typealias List = EnterpriseOwnList<EnterpriseReimbursementPage>

    @ObservedObject var enterprise: EnterpriseCoordinator
    let company: EnterpriseActiveCompany
    @Environment(\.scenePhase) private var scene
    @StateObject private var connection = EnterpriseConnection()
    @State private var list = List()
    @State private var binding: EnterpriseMemberListBinding?
    @State private var work: Task<Void, Never>?

    private var isReady: Bool { connection.isConnected && !list.isBusy }

    var body: some View {
        CardPage {
            EnterpriseCompanyHeader(summary: enterprise.active?.summary ?? company.summary)
            EnterpriseModeNotice(mode: company.summary.dataMode, synthetic: String(localized: "android.enterprise_expenses_synthetic_notice"))
            Text(String(localized: "android.enterprise_reimbursements_copy"))
            notices
            if let page = list.page { total(page) }
            Button(String(localized: "android.enterprise_reimbursements_refresh")) {
                // Without an owner only a new opening can ask again.
                if list.isOpen { ask(list.refresh(filter: list.filter)) } else { open() }
            }
            .buttonStyle(.abastevoWideFilled)
            .disabled(!isReady)
            .accessibilityIdentifier("enterprise-reimbursement-refresh")
            if let page = list.page { costs(page) }
        }
        .pageTitle(String(localized: "android.enterprise_reimbursements_title"))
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
    private var notices: some View {
        let isKept = list.page != nil
        if !connection.isConnected {
            EnterpriseLiveText(isKept ? String(localized: "android.enterprise_reimbursements_offline_kept")
                                      : String(localized: "android.enterprise_reimbursements_offline"))
        }
        if let error = list.error {
            EnterpriseLiveText(error == .accessDenied ? String(localized: "android.enterprise_reimbursements_denied")
                               : isKept ? String(localized: "android.enterprise_reimbursements_failed_kept")
                               : String(localized: "android.enterprise_reimbursements_failed"))
        }
        if list.isBusy { ProgressView().frame(minHeight: 44) }
    }

    private func total(_ page: EnterpriseReimbursementPage) -> some View {
        FormCard {
            Text(String(localized: "android.enterprise_reimbursements_total")).font(.titleMedium)
            Text(money(String(localized: "android.enterprise_reimbursements_money"), EnterpriseLabels.reais(total: page.openTotal)))
                .font(.headlineSmall)
            if let checked = list.checkedAtMillis {
                Text(money(String(localized: "android.enterprise_reimbursements_checked"), EnterpriseLabels.dateTime(millis: checked)))
                    .font(.bodySmall)
            }
        }
        .accessibilityIdentifier("enterprise-reimbursement-total")
    }

    @ViewBuilder
    private func costs(_ page: EnterpriseReimbursementPage) -> some View {
        EnterpriseCheckRow(title: String(localized: "android.enterprise_reimbursements_history"), isOn: list.filter) { history in
            ask(list.refresh(filter: history))
        }
        .disabled(!isReady)
        if page.items.isEmpty {
            FormCard {
                Text(list.filter ? String(localized: "android.enterprise_reimbursements_empty_history")
                                 : String(localized: "android.enterprise_reimbursements_empty"))
            }
        }
        ForEach(page.items) { EnterpriseReimbursementRow(cost: $0) }
        if page.next != nil {
            Button(String(localized: "android.enterprise_reimbursements_more")) { ask(list.more()) }
                .disabled(!isReady)
        }
    }

    private func money(_ format: String, _ value: String) -> String {
        String(format: format, locale: Locale.current, value)
    }

    private func open() {
        work?.cancel()
        work = Task {
            let isOnline = await EnterpriseConnection.current()
            guard !Task.isCancelled else { return }
            guard let owner = enterprise.memberListBinding(), owner.partition == company.partition,
                  owner.membershipId == company.summary.membershipId else { return list.withdraw(.stale) }
            binding = owner
            if let request = list.open(online: isOnline) { await load(request, owner) }
        }
    }

    private func ask(_ request: List.Request?) {
        guard let request, let binding else { return }
        work = Task { await load(request, binding) }
    }

    private func load(_ request: List.Request, _ owner: EnterpriseMemberListBinding) async {
        let answer: Result<EnterpriseReimbursementPage, Error>
        do { answer = .success(try await enterprise.ownReimbursements(owner, request)) } catch { answer = .failure(error) }
        list.settle(request, answer, nowMillis: EnterpriseLabels.nowMillis())
    }

    private func close() {
        work?.cancel()
        connection.stop()
        list.withdraw()
        binding = nil
    }
}

private struct EnterpriseReimbursementRow: View {
    let cost: EnterpriseReimbursement

    var body: some View {
        FormCard {
            Text(cost.category == EnterpriseReimbursement.fuel ? String(localized: "android.enterprise_reimbursements_fuel")
                                                               : EnterpriseCoordinator.categoryLabel(cost.category))
                .font(.titleMedium)
            Text(EnterpriseLabels.day(cost.reportingDay))
            Text(state).font(.labelLarge)
            Text(amount(String(localized: "android.enterprise_reimbursements_due"), cost.due))
            Text(amount(String(localized: "android.enterprise_reimbursements_paid"), cost.paid))
            switch cost.state {
            case .open, .partlyPaid:
                Text(amount(String(localized: "android.enterprise_reimbursements_remaining"), cost.remaining)).font(.titleSmall)
            case .overpaid:
                Text(amount(String(localized: "android.enterprise_reimbursements_to_return"), cost.toReturn))
            case .settled:
                EmptyView()
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var state: String {
        switch cost.state {
        case .open: return String(localized: "android.enterprise_reimbursements_state_open")
        case .partlyPaid: return String(localized: "android.enterprise_reimbursements_state_part")
        case .settled: return String(localized: "android.enterprise_reimbursements_state_settled")
        case .overpaid: return String(localized: "android.enterprise_reimbursements_state_overpaid")
        }
    }

    private func amount(_ format: String, _ cents: Int64) -> String {
        String(format: format, locale: Locale.current, EnterpriseLabels.reais(cents))
    }
}
