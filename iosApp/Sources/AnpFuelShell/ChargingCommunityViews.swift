import SwiftUI
import AnpFuelCore

/// Community reports about one charging place (Android `ChargingCommunityScreen`, B-BR-IOS-EV).
struct ChargingCommunityView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var scenePhase
    @ObservedObject var app: AppStateViewModel
    @StateObject private var model: ChargingCommunityModel
    @State private var discarding: ChargingReportCommand?
    @State private var flagging: ChargingReport?

    private struct Input: Equatable {
        let scope: AccountDataExportScope?
        let offline: Bool
        let active: Bool
    }

    init(app: AppStateViewModel, place: ChargingPlace) {
        self.app = app
        _model = StateObject(wrappedValue: ChargingCommunityModel(place: place))
    }

    private var input: Input {
        Input(scope: app.privateAccountScope, offline: app.isOfflineSimulation, active: scenePhase == .active)
    }

    var body: some View {
        let signedIn = input.scope != nil
        CardPage {
            notices
            VStack(alignment: .leading, spacing: 4) {
                Text(String(localized: "android.charging_community_share_title"))
                    .font(.titleMedium)
                    .accessibilityAddTraits(.isHeader)
                Text(String(localized: "android.charging_community_share_copy"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
            ChargingReportForm(app: app, model: model, signedIn: signedIn)
            if !model.pending.isEmpty { pendingSection }
            if !model.mine.isEmpty {
                GroupTitle(text: String(localized: "android.charging_community_mine"))
                ForEach(model.mine) { report in
                    ChargingReportCard(report: report) {
                        textButton(String(localized: "android.charging_community_edit")) { model.edit(report) }
                        textButton(String(localized: "android.charging_community_withdraw")) {
                            Task { await model.withdraw(report, on: app) }
                        }
                    }
                    .disabled(model.isBusy)
                }
            }
            GroupTitle(text: String(localized: "android.charging_community_reports"))
            if let history = model.history {
                if history.isEmpty { Text(String(localized: "android.charging_community_empty")) }
                ForEach(history) { report in
                    ChargingReportCard(report: report) {
                        textButton(String(localized: "android.charging_community_helpful")) { vote(.helpful, report) }
                        textButton(String(localized: "android.charging_community_not_helpful")) { vote(.notHelpful, report) }
                        textButton(String(localized: "android.charging_community_report")) { flagging = report }
                    }
                    .disabled(!signedIn || model.isBusy)
                }
            } else if model.isLoading {
                Text(String(localized: "android.charging_community_loading"))
            }
        }
        .pageTitle(String(localized: "android.charging_community_title"))
        .lightsTab(app.selectedTab == .map ? .map : nil)
        .task(id: input) {
            if input.active { await model.load(app) }
        }
        .confirmationDialog(
            String(localized: "android.charging_community_report_title"), isPresented: isPresented($flagging),
            titleVisibility: .visible, presenting: flagging
        ) { report in
            ForEach(ChargingReportReason.allCases, id: \.self) { reason in
                Button(ChargingReportText.reason(reason)) { Task { await model.flag(report, reason: reason, on: app) } }
            }
            Button(String(localized: "android.action_back"), role: .cancel) {}
        }
        .alert(
            String(localized: "android.map21_discard"), isPresented: isPresented($discarding), presenting: discarding
        ) { command in
            Button(String(localized: "android.map21_discard"), role: .destructive) {
                Task { await model.discard(command, on: app) }
            }
            Button(String(localized: "android.action_back"), role: .cancel) {}
        } message: { _ in
            Text(String(localized: "android.map21_discard_warning"))
        }
    }

    @ViewBuilder
    private var notices: some View {
        if let notice = model.notice {
            NoticeRow(text: ChargingReportText.notice(notice), actionLabel: String(localized: "android.action_back")) {
                model.dismissNotice()
            }
        } else if model.isUnavailable {
            PageNotice(text: String(localized: "android.charging_community_offline"), isError: true)
        }
    }

    @ViewBuilder
    private var pendingSection: some View {
        GroupTitle(text: String(
            format: String(localized: "android.charging_community_pending"), locale: Locale.current, Int64(model.pending.count)
        ))
        ForEach(model.pending) { command in
            FormCard(spacing: 4) {
                Text(ChargingReportText.waiting(command.change)).font(.bodySmall)
                if let reason = ChargingReportText.failure(command.lastError) {
                    Text(reason).font(.bodySmall).foregroundStyle(AbastevoTheme.errorRed)
                }
                FlowRow {
                    textButton(String(localized: "android.map21_retry")) { Task { await model.retry(app) } }
                    textButton(String(localized: "android.map21_discard")) { discarding = command }
                }
            }
            .disabled(model.isBusy)
        }
    }

    private func vote(_ vote: ChargingReportVote, _ report: ChargingReport) {
        Task { await model.vote(vote, for: report, on: app) }
    }

    private func textButton(_ title: String, action: @escaping () -> Void) -> some View {
        Button(title, action: action).buttonStyle(.abastevoText)
    }

    private func isPresented<Item>(_ item: Binding<Item?>) -> Binding<Bool> {
        Binding(get: { item.wrappedValue != nil }, set: { if !$0 { item.wrappedValue = nil } })
    }
}

private struct ChargingReportForm: View {
    let app: AppStateViewModel
    @ObservedObject var model: ChargingCommunityModel
    let signedIn: Bool

    var body: some View {
        let editing = model.form.editing != nil
        FormCard {
            Text(editing ? String(localized: "android.charging_community_edit_report") : String(localized: "android.charging_community_new"))
                .font(.titleSmall)
                .accessibilityAddTraits(.isHeader)
            ChipPicker(
                title: String(localized: "android.charging_community_connector"),
                values: ChargingConnector.allCases.filter(\.acceptsReports),
                selection: Binding(get: { model.form.connector }, set: { model.choose($0) })
            ) { $0.label }
            chips(ChargingReportCondition.allCases, selected: model.form.condition, title: ChargingReportText.condition) {
                model.form.condition = $0
            }
            Text(String(localized: "android.map21_dated"))
            chips([nil] + ChargingObservedStatus.allCases.map(Optional.some), selected: model.form.status) { status in
                status.map(ChargingReportText.status) ?? String(localized: "android.map21_no_event")
            } choose: {
                model.form.status = $0
            }
            if model.form.status != nil { observation }
            FormField(String(localized: "android.charging_community_price"), text: $model.form.price)
                .keyboardType(.decimalPad)
            Text(String(localized: "android.charging_community_price_hint"))
                .font(.bodySmall)
                .foregroundStyle(.secondary)
            FormField(String(localized: "android.charging_community_day"), text: $model.form.day)
                .keyboardType(.numbersAndPunctuation)
            FormField(String(localized: "android.charging_community_note"), text: $model.form.note, axis: .vertical)
            if model.formRefused {
                Text(String(localized: "android.charging_community_form_error"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.errorRed)
            }
            FlowRow(spacing: 8, lineSpacing: 8) {
                Button(editing
                    ? String(localized: "android.charging_community_update") : String(localized: "android.charging_community_save")) {
                    Task { await model.save(app) }
                }
                .buttonStyle(.abastevoFilled)
                .disabled(!signedIn || model.isBusy)
                if editing {
                    Button(String(localized: "android.action_back")) { model.cancelEdit() }.buttonStyle(.abastevoOutlined)
                }
            }
            if !signedIn {
                Text(String(localized: "android.charging_community_sign_in")).font(.bodySmall)
            }
        }
    }

    @ViewBuilder
    private var observation: some View {
        FormField(String(localized: "android.map21_time"), text: $model.form.seenAt)
            .textInputAutocapitalization(.characters)
            .autocorrectionDisabled()
        chips(ChargingObservedScope.allCases, selected: model.form.scope, title: ChargingReportText.scope) { model.choose($0) }
        if model.form.scope != .site {
            Text(String(localized: "android.map21_reference"))
            let groups = model.eligibleGroups
            if groups.isEmpty { Text(String(localized: "android.map21_no_target")) }
            FlowRow {
                ForEach(Array(groups.enumerated()), id: \.element.id) { index, group in
                    PillButton(
                        title: "\(index + 1) · \(group.connector.label) · \(group.externalId)", selected: group.id == model.form.groupId
                    ) {
                        model.choose(group)
                    }
                }
            }
        }
    }

    private func chips<Value: Hashable>(
        _ values: [Value], selected: Value, title: @escaping (Value) -> String, choose: @escaping (Value) -> Void
    ) -> some View {
        FlowRow {
            ForEach(values, id: \.self) { value in
                PillButton(title: title(value), selected: value == selected) {
                    IosHaptics.lightTap()
                    choose(value)
                }
            }
        }
    }
}

/// One report as a dated claim: what, when, the price, what was seen and the votes.
private struct ChargingReportCard<Actions: View>: View {
    let report: ChargingReport
    @ViewBuilder let actions: () -> Actions

    var body: some View {
        FormCard(spacing: 4) {
            Text("\(report.connector.label) · \(ChargingReportText.condition(report.condition)) · \(QualityDisplay.date(report.observedDay))")
            if let price = report.priceMilliBrlPerKwh {
                Text(String(
                    format: String(localized: "android.charging_community_price_value"), locale: Locale.current,
                    ChargingReportText.price(price)
                ))
            }
            if let seen = report.operational {
                Text([
                    ChargingReportText.status(seen.event), ChargingReportText.scope(seen.targetScope),
                    seen.observedDate?.formatted(date: .abbreviated, time: .shortened) ?? seen.observedAt,
                ].joined(separator: " · "))
                Text(String(localized: "android.map21_dated")).font(.bodySmall)
            }
            if let note = report.note, !note.isEmpty { Text(note) }
            if let helpful = report.helpful, let notHelpful = report.notHelpful {
                Text(String(
                    format: String(localized: "android.charging_community_tally"), locale: Locale.current, helpful, notHelpful
                ))
                .font(.bodySmall)
            }
            FlowRow { actions() }
        }
    }
}

enum ChargingReportText {
    static func price(_ milli: Int64, grouped: Bool = true) -> String {
        (Decimal(milli) / 1_000).formatted(
            .number.precision(.fractionLength(2...3)).grouping(grouped ? .automatic : .never)
        )
    }

    static func condition(_ condition: ChargingReportCondition) -> String {
        switch condition {
        case .standard: return String(localized: "android.charging_community_condition_standard")
        case .offPeak: return String(localized: "android.charging_community_condition_off_peak")
        case .peak: return String(localized: "android.charging_community_condition_peak")
        case .member: return String(localized: "android.charging_community_condition_member")
        case .unknown: return String(localized: "android.charging_community_condition_unknown")
        }
    }

    static func status(_ status: ChargingObservedStatus) -> String {
        switch status {
        case .worked: return String(localized: "android.map21_worked")
        case .didNotWork: return String(localized: "android.map21_did_not_work")
        case .inUse: return String(localized: "android.map21_in_use")
        case .accessRestricted: return String(localized: "android.map21_restricted")
        }
    }

    static func scope(_ scope: ChargingObservedScope) -> String {
        switch scope {
        case .site: return String(localized: "android.map21_site")
        case .equipment: return String(localized: "android.map21_equipment")
        case .connector: return String(localized: "android.map21_connector")
        }
    }

    static func reason(_ reason: ChargingReportReason) -> String {
        switch reason {
        case .inaccurate: return String(localized: "android.charging_community_reason_inaccurate")
        case .spam: return String(localized: "android.charging_community_reason_spam")
        case .privateData: return String(localized: "android.charging_community_reason_private")
        case .other: return String(localized: "android.charging_community_reason_other")
        }
    }

    static func waiting(_ change: ChargingReportCommand.Change) -> String {
        switch change {
        case .submit: return String(localized: "android.charging_community_pending_submit")
        case .correct: return String(localized: "android.charging_community_pending_correct")
        case .withdraw: return String(localized: "android.charging_community_pending_withdraw")
        }
    }

    /// Why the first command stopped. One that only lacks a connection needs no explanation.
    static func failure(_ error: ChargingReportError?) -> String? {
        switch error {
        case .conflict: return notice(.conflict)
        case .refused, .invalid: return notice(.refused)
        case .signedOut, .offline, nil: return nil
        }
    }

    static func notice(_ notice: ChargingCommunityModel.Notice) -> String {
        switch notice {
        case .saved: return String(localized: "android.charging_community_saved")
        case .withdrawn: return String(localized: "android.charging_community_withdrawn")
        case .conflict: return String(localized: "android.charging_community_conflict")
        case .refused: return String(localized: "android.charging_community_refused")
        case .queueFull: return String(localized: "android.map21_full")
        case .storageFailed: return String(localized: "enterprise.queue.save_failed")
        case .voted: return String(localized: "android.charging_community_voted")
        case .reported: return String(localized: "android.charging_community_reported")
        case .ownReport: return String(localized: "android.charging_community_self")
        case .signIn: return String(localized: "android.charging_community_sign_in")
        case .offline: return String(localized: "android.charging_community_offline")
        }
    }
}
