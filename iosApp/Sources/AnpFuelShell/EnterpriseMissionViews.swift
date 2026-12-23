import AnpFuelCore
import SwiftUI

/// The missions the company assigned, shown above the trips as on Android.
@MainActor
struct EnterpriseMissionSections: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    /// A trip that started from a mission also counts as a step of the list behind it.
    let onSaved: () -> Void

    var body: some View {
        FormCard(spacing: 8) {
            Text(String(localized: "android.enterprise_missions_section_title")).font(.titleMedium).accessibilityAddTraits(.isHeader)
            if enterprise.missionsLoaded {
                ageNotice
                if enterprise.missionsTruncated {
                    Text(String(localized: "android.enterprise_missions_truncated"))
                }
            } else {
                Text(String(localized: "android.enterprise_missions_never"))
            }
            if enterprise.missionsRefreshed { EnterpriseLiveText(String(localized: "android.enterprise_missions_refreshed")) }
            if let error = enterprise.missionAccessError {
                // Without an earlier copy there is no list to keep, so the page says why instead.
                EnterpriseLiveText(enterprise.missionsLoaded ? String(localized: "android.enterprise_missions_refresh_failed")
                                   : EnterpriseCoordinator.accessMessage(error))
            }
            if enterprise.isRefreshingMissions {
                ProgressView().accessibilityLabel(String(localized: "android.enterprise_missions_refresh"))
            }
            Button(String(localized: "android.enterprise_missions_refresh")) { enterprise.refreshMissions() }
                .disabled(!enterprise.canRefreshMissions)
            if enterprise.isOffline {
                Text(String(localized: "android.enterprise_missions_refresh_offline"))
            }
        }
        if enterprise.missionsLoaded {
            if enterprise.missionRows.isEmpty {
                FormCard { Text(String(localized: "android.enterprise_missions_empty")) }
            }
            ForEach(enterprise.missionRows) { row in
                FormCard(spacing: 8) {
                    EnterpriseMissionSummary(row: row)
                    NavigationLink(String(localized: "android.enterprise_missions_open")) {
                        EnterpriseMissionDetailView(enterprise: enterprise, id: row.id, onSaved: onSaved)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var ageNotice: some View {
        if let age = enterprise.missionAgeMillis {
            if age < 60_000 {
                Text(String(localized: "android.enterprise_missions_age_now"))
            } else {
                let duration = elapsed(age)
                Text(String(localized: "android.enterprise_missions_age", defaultValue: "Updated \(duration) ago"))
            }
            if age >= EnterpriseMissionInbox.staleAfterMillis {
                Text(String(localized: "android.enterprise_missions_stale"))
            }
        } else {
            Text(String(localized: "android.enterprise_missions_age_unknown"))
            Text(String(localized: "android.enterprise_missions_stale"))
        }
    }

    private func elapsed(_ millis: Int64) -> String {
        // Android counts hours up to two days.
        if millis >= 2 * 86_400_000 {
            let days = millis / 86_400_000
            return String(localized: "android.enterprise_missions_age_days", defaultValue: "\(days) d")
        }
        if millis >= 3_600_000 {
            let hours = millis / 3_600_000
            return String(localized: "android.enterprise_missions_age_hours", defaultValue: "\(hours) h")
        }
        let minutes = millis / 60_000
        return String(localized: "android.enterprise_missions_age_minutes", defaultValue: "\(minutes) min")
    }
}

/// Title, planned window, state and the answer this device gave, shared by the list and the detail.
private struct EnterpriseMissionSummary: View {
    let row: EnterpriseMissionRow

    var body: some View {
        if let item = row.item {
            Text(item.title).font(.titleSmall)
            if let start = EnterpriseValues.parseInstantMillis(item.startsAt), let end = EnterpriseValues.parseInstantMillis(item.endsAt) {
                let windowStart = EnterpriseLabels.dateTime(millis: start)
                let windowEnd = EnterpriseLabels.dateTime(millis: end)
                Text(String(localized: "android.enterprise_missions_window", defaultValue: "Planned: \(windowStart) – \(windowEnd)"))
            }
        }
        VStack(alignment: .leading, spacing: 0) {
            if let state = row.state { Text(EnterpriseMissionText.state(state)).font(.labelLarge) }
            if let status = EnterpriseMissionText.answer(row.response) { Text(status) }
            if let code = row.refusalCode, row.response == .refused {
                let reason = EnterpriseCoordinator.codeLabel(code)
                Text(String(localized: "android.enterprise_trips_reason", defaultValue: "Reason: \(reason)"))
            }
        }
        .accessibilityElement(children: .combine)
    }
}

@MainActor
private struct EnterpriseMissionDetailView: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let id: String
    let onSaved: () -> Void

    @State private var declines = false
    @State private var saved: EnterpriseSavedNotice?
    @State private var refusal: String?

    private var row: EnterpriseMissionRow? { enterprise.missionRows.first { $0.id == id } }

    var body: some View {
        EnterpriseStepScroll(step: saved) {
            CardPage {
                EnterpriseTripPageNotices(isOffline: enterprise.isOffline, sendFailed: enterprise.report.delivery != nil, saved: saved)
                if let refusal { EnterpriseLiveText(refusal) }
                if let row {
                    detail(row)
                } else {
                    Text(String(localized: "android.enterprise_missions_refusal_unknown"))
                }
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
        .sheet(isPresented: $declines) {
            EnterpriseMissionDeclineForm(enterprise: enterprise, id: id) { saved = .record }
        }
    }

    private func detail(_ row: EnterpriseMissionRow) -> some View {
        FormCard(spacing: 8) {
            EnterpriseMissionSummary(row: row)
            if let item = row.item {
                Text(assetName(item.assetId))
                if let plan = item.plan {
                    planDetails(plan)
                } else {
                    Text(String(localized: "android.enterprise_missions_no_plan"))
                }
            }
            if let blocked = row.startBlocked {
                EnterpriseLiveText(EnterpriseCoordinator.missionValidation(blocked).message)
            }
            actions(row)
        }
    }

    @ViewBuilder
    private func planDetails(_ plan: EnterpriseMissionPlan) -> some View {
        if let destination = plan.destinationText {
            Text(String(localized: "android.enterprise_missions_destination", defaultValue: "Destination: \(destination)"))
        } else {
            Text(String(localized: "android.enterprise_missions_destination_unit"))
        }
        Text(String(localized: "android.enterprise_missions_reason", defaultValue: "Reason: \(plan.reason)"))
        switch plan.load {
        case .none:
            Text(String(localized: "android.enterprise_missions_load_none"))
        case .cargo:
            if let cargo = plan.cargo {
                Text(String(localized: "android.enterprise_missions_load_cargo", defaultValue: "Cargo: \(cargo)"))
            }
        case .passengers:
            if let count = plan.passengers {
                Text(String(localized: "android.enterprise_missions_load_passengers", defaultValue: "Passengers: \(count)"))
            }
        }
    }

    @ViewBuilder
    private func actions(_ row: EnterpriseMissionRow) -> some View {
        if row.canAnswer && enterprise.offersNewWork {
            Button(String(localized: "android.enterprise_missions_accept"), action: accept)
                .buttonStyle(.abastevoWideFilled)
                .accessibilityIdentifier("enterprise-mission-accept")
            Button(String(localized: "android.enterprise_missions_decline")) {
                refusal = nil
                declines = true
            }
            .accessibilityIdentifier("enterprise-mission-decline")
        }
        if row.canStartTrip && enterprise.offersNewWork {
            NavigationLink(String(localized: "android.enterprise_missions_start")) {
                EnterpriseTripStartView(enterprise: enterprise, missionId: id) {
                    saved = .record
                    onSaved()
                }
            }
            .buttonStyle(.abastevoWideFilled)
            .accessibilityIdentifier("enterprise-mission-start")
        }
        if let tripId = row.tripId, let active = enterprise.active {
            NavigationLink(String(localized: "android.enterprise_missions_open_trip")) {
                EnterpriseTripDetailView(enterprise: enterprise, partition: active.partition,
                                         membershipId: active.summary.membershipId, tripId: tripId)
            }
        }
        EnterpriseTripDestinationAction(destination: .mission(id, in: enterprise.missionRows))
    }

    private func assetName(_ id: String?) -> String {
        guard let id else { return String(localized: "android.enterprise_missions_vehicle_any") }
        guard let asset = enterprise.findAsset(id) else { return String(localized: "android.enterprise_missions_vehicle_unknown") }
        let label = EnterpriseCoordinator.assetLabel(asset)
        return String(localized: "android.enterprise_missions_vehicle", defaultValue: "Vehicle: \(label)")
    }

    private func accept() {
        refusal = nil
        switch enterprise.respondToMission(id, response: .accept, reason: nil) {
        case .success: saved = .record
        case .failure(let failure): refusal = failure.message
        }
    }
}

/// A decline needs a reason, on a page of its own (Android `ReasonForm`).
@MainActor
private struct EnterpriseMissionDeclineForm: View {
    @Environment(\.dismiss) private var dismiss
    @ObservedObject var enterprise: EnterpriseCoordinator
    let id: String
    let onSaved: () -> Void
    @State private var reason = ""
    @State private var error: String?

    var body: some View {
        NavigationStack {
            CardPage {
                FormCard(spacing: 8) {
                    Text(String(localized: "android.enterprise_missions_decline")).font(.titleMedium).accessibilityAddTraits(.isHeader)
                    FormField(String(localized: "android.enterprise_missions_decline_reason"), text: $reason, axis: .vertical)
                    if let error { EnterpriseLiveText(error).enterpriseError() }
                    Button(String(localized: "android.enterprise_missions_save_decline"), action: save)
                        .buttonStyle(.abastevoWideFilled)
                        .disabled(reason.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        .accessibilityIdentifier("enterprise-mission-save-decline")
                    Button(String(localized: "android.enterprise_trips_cancel")) { dismiss() }
                }
            }
            .rootPageTitle(String(localized: "android.enterprise_trips_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    PageBackButton { dismiss() }
                }
            }
        }
        .abastevoDefaults()
    }

    private func save() {
        switch enterprise.respondToMission(id, response: .decline, reason: reason.trimmingCharacters(in: .whitespacesAndNewlines)) {
        case .success:
            onSaved()
            dismiss()
        case .failure(let failure):
            error = failure.message
        }
    }
}

private enum EnterpriseMissionText {
    static func state(_ state: EnterpriseMissionState) -> String {
        switch state {
        case .draft, .planned: return String(localized: "android.enterprise_missions_state_planning")
        case .assigned: return String(localized: "android.enterprise_missions_state_assigned")
        case .accepted: return String(localized: "android.enterprise_missions_state_accepted")
        case .declined: return String(localized: "android.enterprise_missions_state_declined")
        case .inProgress: return String(localized: "android.enterprise_missions_state_in_progress")
        case .completed: return String(localized: "android.enterprise_missions_state_completed")
        case .cancelled: return String(localized: "android.enterprise_missions_state_cancelled")
        }
    }

    static func answer(_ status: EnterpriseMissionAnswerStatus) -> String? {
        switch status {
        case .none: return nil
        case .saved: return String(localized: "android.enterprise_missions_answer_saved")
        case .accepted: return String(localized: "android.enterprise_missions_answer_accepted")
        case .declined: return String(localized: "android.enterprise_missions_answer_declined")
        case .refused: return String(localized: "android.enterprise_missions_answer_refused")
        case .changed: return String(localized: "android.enterprise_missions_answer_changed")
        case .missing: return String(localized: "android.enterprise_missions_answer_removed")
        case .outsidePage: return String(localized: "enterprise.missions_answer_outside_page")
        }
    }
}
