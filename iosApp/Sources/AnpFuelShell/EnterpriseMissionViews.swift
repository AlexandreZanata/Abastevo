import AnpFuelCore
import SwiftUI

/// The missions the company assigned, shown above the trips as on Android.
@MainActor
struct EnterpriseMissionSections: View {
    @ObservedObject var enterprise: EnterpriseCoordinator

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
            if let error = enterprise.missionAccessError {
                Text(EnterpriseCoordinator.accessMessage(error)).foregroundStyle(AbastevoTheme.errorRed)
                if enterprise.missionsLoaded {
                    Text(String(localized: "android.enterprise_missions_refresh_failed"))
                }
            }
            if enterprise.isRefreshingMissions {
                ProgressView().accessibilityLabel(String(localized: "android.enterprise_missions_refresh"))
            }
            Button(String(localized: "android.enterprise_missions_refresh")) { enterprise.refreshMissions() }
                .disabled(!enterprise.canRefreshMissions)
            if enterprise.isOfflineProbe() {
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
                        EnterpriseMissionDetailView(enterprise: enterprise, id: row.id)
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
        if millis >= 86_400_000 {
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

    @State private var decline = false
    @State private var reason = ""
    @State private var refusal: String?

    private var row: EnterpriseMissionRow? { enterprise.missionRows.first { $0.id == id } }

    var body: some View {
        CardPage {
            if let row {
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
                    actions(row)
                }
            } else {
                Text(String(localized: "android.enterprise_missions_refusal_unknown"))
            }
        }
        .pageTitle(String(localized: "android.enterprise_trips_title"))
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
        if row.state == .assigned, row.response == .saved, row.queuedResponse == .accept {
            Text(String(localized: "android.enterprise_missions_start_not_confirmed"))
        }
        if row.canAnswer && enterprise.offersNewWork {
            Button(String(localized: "android.enterprise_missions_accept")) { respond(.accept) }
                .buttonStyle(.abastevoWideFilled)
            Button(String(localized: "android.enterprise_missions_decline")) { decline.toggle() }
            if decline {
                FormField(String(localized: "android.enterprise_missions_decline_reason"), text: $reason, axis: .vertical)
                Button(String(localized: "android.enterprise_missions_save_decline")) { respond(.decline) }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(!EnterpriseValues.isValidText(reason, maxScalars: EnterpriseValues.maxReasonScalars))
            }
        }
        if row.canStartTrip && enterprise.offersNewWork {
            NavigationLink(String(localized: "android.enterprise_missions_start")) {
                EnterpriseTripStartView(enterprise: enterprise, missionId: id)
            }
            .buttonStyle(.abastevoWideFilled)
        }
        if let tripId = row.tripId, let active = enterprise.active {
            NavigationLink(String(localized: "android.enterprise_missions_open_trip")) {
                EnterpriseTripDetailView(enterprise: enterprise, partition: active.partition,
                                         membershipId: active.summary.membershipId, tripId: tripId)
            }
        }
        EnterpriseTripDestinationAction(destination: .mission(id, in: enterprise.missionRows))
        if let refusal { Text(refusal).foregroundStyle(AbastevoTheme.errorRed) }
    }

    private func assetName(_ id: String?) -> String {
        guard let id else { return String(localized: "android.enterprise_missions_vehicle_any") }
        guard let asset = enterprise.findAsset(id) else { return String(localized: "android.enterprise_missions_vehicle_unknown") }
        let label = EnterpriseCoordinator.assetLabel(asset)
        return String(localized: "android.enterprise_missions_vehicle", defaultValue: "Vehicle: \(label)")
    }

    private func respond(_ value: EnterpriseMissionResponse) {
        switch enterprise.respondToMission(id, response: value, reason: value == .decline ? reason : nil) {
        case .success:
            reason = ""
            decline = false
            refusal = nil
        case .failure(let error):
            refusal = error.localizedDescription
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
