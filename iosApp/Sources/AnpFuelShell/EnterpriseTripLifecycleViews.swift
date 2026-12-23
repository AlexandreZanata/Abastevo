import AnpFuelCore
import SwiftUI

@MainActor
struct EnterpriseTripLifecycleControls: View {
    @ObservedObject var enterprise: EnterpriseCoordinator
    let trip: EnterpriseTripRecord
    /// The steps offered at this position of the page. Android keeps the cancellation apart from the pause.
    let actions: [EnterpriseTripTransitionAction]
    let onSaved: () -> Void
    @State private var choice: Choice?
    @State private var reason = ""
    @State private var error: String?

    private struct Choice: Identifiable {
        let id = UUID()
        let action: EnterpriseTripTransitionAction
        let partition: EnterprisePartition
        let tripId: String
    }

    private var currentTrip: EnterpriseTripRecord? {
        enterprise.snapshot?.trips.first { $0.id == trip.id }
    }

    var body: some View {
        if let currentTrip {
            Group {
                ForEach(actions.filter { currentTrip.admits($0) }, id: \.self) { action in
                    Button(EnterpriseTripLifecycleLabels.action(action)) { select(action) }
                }
                if let error {
                    Text(error).font(.bodySmall).foregroundStyle(AbastevoTheme.errorRed)
                }
            }
            .sheet(item: $choice) { selected in
                NavigationStack {
                    CardPage {
                        FormCard(spacing: 8) {
                            Text(EnterpriseTripLifecycleLabels.action(selected.action))
                                .font(.titleMedium)
                                .accessibilityAddTraits(.isHeader)
                            FormField(
                                selected.action == .cancel ? String(localized: "android.enterprise_missions_reason_cancel")
                                    : String(localized: "android.enterprise_missions_reason_optional"),
                                text: $reason, axis: .vertical
                            )
                            if let error { Text(error).foregroundStyle(AbastevoTheme.errorRed) }
                            Button(EnterpriseTripLifecycleLabels.save(selected.action)) { commit(selected) }
                                .buttonStyle(.abastevoWideFilled)
                                .disabled(selected.action == .cancel && reason.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                            Button(String(localized: "android.enterprise_trips_cancel")) { choice = nil }
                        }
                    }
                    .rootPageTitle(String(localized: "android.enterprise_trips_title"))
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            PageBackButton { choice = nil }
                        }
                    }
                }
            }
        }
    }

    private func select(_ action: EnterpriseTripTransitionAction) {
        guard let partition = enterprise.snapshot?.partition else { return }
        reason = ""
        error = nil
        choice = Choice(action: action, partition: partition, tripId: trip.id)
    }

    private func commit(_ chosen: Choice) {
        switch enterprise.transitionTrip(
            chosen.action, tripId: chosen.tripId, reasonText: reason, expectedPartition: chosen.partition
        ) {
        case .success:
            choice = nil
            onSaved()
        case .failure(let failure):
            error = failure.message
        }
    }
}

enum EnterpriseTripLifecycleLabels {
    static func action(_ action: EnterpriseTripTransitionAction) -> String {
        switch action {
        case .pause: return String(localized: "android.enterprise_missions_pause")
        case .resume: return String(localized: "android.enterprise_missions_resume")
        case .cancel: return String(localized: "android.enterprise_missions_cancel_trip")
        }
    }

    static func save(_ action: EnterpriseTripTransitionAction) -> String {
        switch action {
        case .pause: return String(localized: "android.enterprise_missions_save_pause")
        case .resume: return String(localized: "android.enterprise_missions_save_resume")
        case .cancel: return String(localized: "android.enterprise_missions_save_cancel")
        }
    }

    static func record(_ action: EnterpriseTripTransitionAction) -> String {
        switch action {
        case .pause: return String(localized: "android.enterprise_missions_record_pause")
        case .resume: return String(localized: "android.enterprise_missions_record_resume")
        case .cancel: return String(localized: "android.enterprise_missions_record_cancel")
        }
    }

    static func state(_ state: EnterpriseTripLocalState) -> String {
        switch state {
        case .running: return String(localized: "android.enterprise_trips_in_progress")
        case .paused: return String(localized: "android.enterprise_missions_paused")
        case .cancelled: return String(localized: "android.enterprise_missions_cancelled_local")
        case .finished: return String(localized: "android.enterprise_trips_finished_local")
        }
    }
}
